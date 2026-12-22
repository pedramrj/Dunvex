package server

// Point-in-time recovery from the panel (Settings › Backup): the window
// pgBackRest can restore to, a backup now, and a restore to a moment. The
// restore needs PostgreSQL stopped, so it is staged (pitr.pending) and done
// at the restart that follows, before the panel opens the database
// (cmd/dunvex: momentRestore); a pg_dump copy of the database as it was is
// kept first, and the outcome is in the setting pitr_last.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/pedramrj/dunvex/internal/pglocal"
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
	From     int64                `json:"from"` // the earliest moment a restore can reach
	To       int64                `json:"to"`   // now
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
	info, err := c.PITRInfo()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	if now := time.Now().Unix(); info.From == 0 || in.To < info.From || in.To > now {
		fail(w, 400, fmt.Sprintf("choose a moment from %s to now", time.Unix(info.From, 0).UTC().Format("2006-01-02 15:04:05 UTC")))
		return
	}
	if ok, failed := c.LastArchived(); failed.After(ok) {
		fail(w, 409, "WAL archiving fails now, so a restore could lose the changes since: see /var/log/pgbackrest on the server")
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
	if s.Jobs != nil {
		if err := s.Jobs.Enqueue(r.Context(), "pitr.backup", pitrBackupJob{Type: in.Type}); err != nil {
			fail(w, 500, err.Error())
			return
		}
	} else {
		go c.Backup(in.Type)
	}
	s.St.Log("settings", "%s started a %s point-in-time backup", adminOf(r).Username, in.Type)
	writeJSON(w, 202, map[string]bool{"ok": true})
}

type pitrBackupJob struct {
	Type string `json:"type"`
}

// PITRTick takes the scheduled pgBackRest backup when one is due.
func (s *Server) PITRTick(context.Context) error {
	c, reason := s.pitrCluster()
	if reason != "" {
		return nil
	}
	kind, err := c.BackupTick(time.Now())
	if err != nil {
		s.St.Log("settings", "the scheduled %s point-in-time backup failed: %v", kind, err)
	}
	return err
}
