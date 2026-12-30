package server

// Point-in-time recovery from the panel (Settings › Backup): the window
// pgBackRest can restore to, a backup now, and a restore to a moment. The
// restore needs PostgreSQL stopped, so it is staged (pitr.pending) and done
// at the restart that follows, before the panel opens the database
// (cmd/dunvex: momentRestore); a pg_dump copy of the database as it was is
// kept first, and the outcome is in the setting pitr_last.

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pedramrj/dunvex/internal/pglocal"
	"github.com/pedramrj/dunvex/internal/util"
)

const keyPITRLast = "pitr_last"

// pitrCluster is the PostgreSQL here that point-in-time recovery covers, or
// why there is none.
func (s *Server) pitrCluster() (pglocal.Cluster, string) {
	if !pglocal.Root() {
		return pglocal.Cluster{}, "the panel does not run as root on Linux here"
	}
	c, ok := pglocal.ForDSN(s.St.DSN())
	if !ok {
		return c, "the database is not on this server: its own server keeps its backups"
	}
	if !c.PITREnabled() {
		return c, "off: run dunvex db pitr enable on the server"
	}
	return c, ""
}

type pitrView struct {
	Enabled  bool                 `json:"enabled"`
	Reason   string               `json:"reason,omitempty"`
	Cluster  string               `json:"cluster,omitempty"`
	State    string               `json:"state,omitempty"` // of the archive: on, fails or paused (pglocal.Archive)
	Why      string               `json:"why,omitempty"`   // it does not work
	From     int64                `json:"from"`            // the earliest moment a restore can reach
	To       int64                `json:"to"`              // and the latest: now, or where a paused archive ends
	Status   string               `json:"status,omitempty"`
	Archived int64                `json:"archived"` // WAL last archived
	Failed   int64                `json:"failed"`   // the last archiving failure
	Every    int                  `json:"every"`    // WAL is archived at least this often (seconds)
	Backups  []pglocal.PITRBackup `json:"backups"`
	Pending  int64                `json:"pending"` // a restore waits for the restart
	Last     json.RawMessage      `json:"last,omitempty"`
}

func (s *Server) getPITR(w http.ResponseWriter, r *http.Request) {
	v := pitrView{Backups: []pglocal.PITRBackup{}, Every: int(pglocal.ArchiveTimeout.Seconds()), Last: s.lastMoment()}
	if p := pglocal.ReadPending(s.Home); p != nil {
		v.Pending = p.To
	}
	c, reason := s.pitrCluster()
	if reason != "" {
		v.Reason = reason
		writeJSON(w, 200, v)
		return
	}
	a := c.Archive(time.Now())
	switch a.State {
	case "off":
		v.Reason = "off: PostgreSQL does not archive its WAL: run dunvex db pitr enable on the server"
	case "others":
		v.Reason = "PostgreSQL archives its WAL in a way of its own (archive_command), and Dunvex keeps out of that"
	}
	if v.Reason != "" {
		writeJSON(w, 200, v)
		return
	}
	if v.State = a.State; a.State == "fails" || a.State == "paused" {
		v.Why = s.archive.last().Why
	}
	info, err := c.PITRInfo()
	if err != nil {
		v.Reason = err.Error()
		writeJSON(w, 200, v)
		return
	}
	v.Enabled, v.Cluster, v.From, v.To, v.Status, v.Backups = true, c.String(), info.From, time.Now().Unix(), info.Status, info.Backups
	if ok, failed := c.LastArchived(); !ok.IsZero() || !failed.IsZero() {
		v.Archived, v.Failed = unixOr0(ok), unixOr0(failed)
	}
	if end := c.ArchiveEnd(info); a.State == "paused" && end > 0 {
		v.To = end
	}
	writeJSON(w, 200, v)
}

// lastMoment is how the last restore to a moment went (nil: there was none).
func (s *Server) lastMoment() json.RawMessage {
	if last := s.St.GetSetting(keyPITRLast, ""); json.Valid([]byte(last)) {
		return json.RawMessage(last)
	}
	return nil
}

func unixOr0(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

// restorePITR stages a restore to the moment given and restarts the panel.
func (s *Server) restorePITR(w http.ResponseWriter, r *http.Request) {
	s.restoring.Add(1)
	defer s.restoring.Add(-1)
	var in struct {
		To int64 `json:"to"`
	}
	if err := readJSON(r, &in); err != nil || in.To <= 0 {
		fail(w, 400, "the moment to restore to (to: Unix seconds)")
		return
	}
	c, reason := s.pitrCluster()
	if reason != "" {
		fail(w, 400, "point-in-time recovery: "+reason)
		return
	}
	ok, failed := c.LastArchived()
	if why := s.archiveStopped(c); why != "" || failed.After(ok) {
		fail(w, 409, "WAL archiving fails now, so a restore could lose the changes since: "+cmp.Or(why, "PostgreSQL's log says why")+". dunvex db pitr enable on the server tries it again")
		return
	}
	info, err := c.PITRInfo()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	if now := time.Now().Unix(); info.From == 0 || in.To < info.From || in.To > now {
		fail(w, 400, fmt.Sprintf("choose a moment from %s to now", time.Unix(info.From, 0).UTC().Format("2006-01-02 15:04:05 UTC")))
		return
	}
	if err := c.Room(in.To); err != nil {
		fail(w, 409, err.Error())
		return
	}
	if err := (&pglocal.Pending{To: in.To}).Save(s.Home); err != nil {
		fail(w, 500, err.Error())
		return
	}
	s.St.Log("settings", "%s asked to put the database back to %s (point-in-time recovery); the panel restarts", adminOf(r).Username,
		time.Unix(in.To, 0).UTC().Format("2006-01-02 15:04:05 UTC"))
	writeJSON(w, 200, map[string]bool{"ok": true})
	if s.Restart != nil {
		go func() { time.Sleep(time.Second); s.Restart() }()
	}
}

// backupPITR takes a pgBackRest backup now (in the background).
func (s *Server) backupPITR(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Type string `json:"type"`
	}
	readJSON(r, &in)
	if in.Type == "" {
		in.Type = "incr"
	}
	if in.Type != "full" && in.Type != "diff" && in.Type != "incr" {
		fail(w, 400, "a backup is full, diff or incr")
		return
	}
	c, reason := s.pitrCluster()
	if reason != "" {
		fail(w, 400, "point-in-time recovery: "+reason)
		return
	}
	if why := s.archiveStopped(c); why != "" {
		fail(w, 409, "WAL archiving fails now, and a backup needs it: "+why)
		return
	}
	if s.Jobs != nil {
		if err := s.Jobs.Enqueue(r.Context(), "pitr.backup", pitrBackupJob{Type: in.Type}); err != nil {
			fail(w, 500, err.Error())
			return
		}
	} else {
		go s.pitrBackup(c, in.Type)
	}
	s.St.Log("settings", "%s started a %s point-in-time backup", adminOf(r).Username, in.Type)
	writeJSON(w, 202, map[string]bool{"ok": true})
}

// pitrBackup takes a point-in-time backup; an update waits until it is done.
func (s *Server) pitrBackup(c pglocal.Cluster, kind string) error {
	s.pitrRuns.Add(1)
	defer s.pitrRuns.Add(-1)
	return c.Backup(kind)
}

type pitrBackupJob struct {
	Type string `json:"type"`
}

// PITRTick takes the scheduled pgBackRest backup when one is due, where the archive works: a
// backup needs the WAL that is written meanwhile.
func (s *Server) PITRTick(context.Context) error {
	if !s.PITRWatch() {
		return nil // the archive just begins again, with a backup of its own
	}
	c, reason := s.pitrCluster()
	if reason != "" || s.archive.last().State != "on" {
		return nil
	}
	s.pitrRuns.Add(1)
	defer s.pitrRuns.Add(-1)
	_, err := c.BackupTick(time.Now())
	what := ""
	if err != nil {
		what = err.Error()
	}
	if was := s.archive.failed.Swap(&what); what != "" && (was == nil || *was != what) { // it is tried every hour
		s.St.Log("backup", "the scheduled point-in-time backup failed: %s", what)
	}
	return err
}

// walArchive is what the panel knows of the archive of the WAL.
type walArchive struct {
	busy   sync.Mutex // a look is at work
	watch  pglocal.Watch
	now    atomic.Pointer[pglocal.Archive]
	failed atomic.Pointer[string] // why the last scheduled backup failed ("": it did not)
}

func (a *walArchive) last() pglocal.Archive {
	if now := a.now.Load(); now != nil {
		return *now
	}
	return pglocal.Archive{}
}

// archiveStopped is why nothing gets into the archive now ("": it does).
func (s *Server) archiveStopped(c pglocal.Cluster) string {
	switch c.Archive(time.Now()).State {
	case "fails":
		return cmp.Or(s.archive.last().Why, "PostgreSQL's log says why")
	case "paused":
		return cmp.Or(s.archive.last().Why, "it is paused, so that the WAL does not fill the disk")
	}
	return ""
}

// RunArchive looks after the archive of the WAL until stop. That is no job of the queue: a backup
// that takes hours, or a job that was cut off, must not keep it from its rounds.
func (s *Server) RunArchive(stop <-chan struct{}) {
	for {
		s.PITRWatch()
		select {
		case <-stop:
			return
		case <-time.After(pglocal.ArchiveTimeout):
		}
	}
}

// PITRWatch looks once, and tells the owner when the archive stops and when it goes on. Nobody
// else would: PostgreSQL keeps the WAL without a word until the disk is full. It says false when
// another look is still at work.
func (s *Server) PITRWatch() bool {
	if !s.archive.busy.TryLock() {
		return false
	}
	defer s.archive.busy.Unlock()
	c, ok := pglocal.ForDSN(s.St.DSN())
	if !ok || !pglocal.Root() {
		return true
	}
	was, now := s.archive.last(), s.archive.watch.Look(c, time.Now())
	s.archive.now.Store(&now)
	if news := archiveNews(was, now); news != "" {
		s.St.Log("backup", "%s", news)
	}
	return true
}

// archiveNews is what the owner is told when the archive goes from one state to the next
// ("": nothing).
func archiveNews(was, now pglocal.Archive) string {
	switch {
	case now.Begun, now.State == "on" && (was.State == "paused" || was.State == "off" || was.State == "others"): // or the owner had it go on
		return "WAL archiving works now, from a new backup on: a restore to a moment does not reach the changes right before it"
	case now.State == was.State:
	case now.State == "fails":
		return fmt.Sprintf("WAL archiving does not work: %s. PostgreSQL keeps the WAL for it (%s now, %s free), and the panel tries again every hour",
			now.Why, util.HumanBytes(now.Waits), util.HumanBytes(now.Free))
	case now.State == "paused":
		return fmt.Sprintf("WAL archiving is paused, so that the WAL does not fill the disk: %s. A restore to a moment does not reach the changes from now on; the panel tries again every hour", now.Why)
	case now.State == "on" && was.State != "":
		return "WAL archiving works again"
	}
	return ""
}
