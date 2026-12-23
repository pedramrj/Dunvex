package pglocal

// Point-in-time recovery with pgBackRest: every WAL segment is archived (at
// least every 5 minutes), a full backup is taken weekly and a differential
// daily, and the database can be put back to any second between the oldest
// backup and now. The repository is on this server; two full backups (and the
// WAL after the older one) are kept.

import (
	"bytes"
	"cmp"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/pedramrj/dunvex/internal/show"
	"github.com/pedramrj/dunvex/internal/util"
)

//go:embed pitr.go
var pitrSource string // for the installer's screen

// Stanza is pgBackRest's name for the database.
const Stanza = "dunvex"

// ArchiveTimeout is the longest a change waits before its WAL is archived.
const ArchiveTimeout = 5 * time.Minute

// ConfDir is where pgBackRest's config is.
var ConfDir = "/etc/pgbackrest"

// ConfPath is pgBackRest's config for the cluster (one per cluster, so two
// clusters on one server do not share a repository).
func ConfPath(c Cluster) string {
	if c.Name == "main" {
		return ConfDir + "/pgbackrest.conf"
	}
	return ConfDir + "/pgbackrest-" + c.Name + ".conf"
}

// RepoDir is where pgBackRest keeps what it has.
var RepoDir = "/var/lib/pgbackrest"

// LogDir is where pgBackRest writes what it did.
var LogDir = "/var/log/pgbackrest"

// RepoPath is where the cluster's backups and archived WAL are kept.
func RepoPath(c Cluster) string { return RepoDir + c.suffix() }

func (c Cluster) suffix() string {
	if c.Name == "main" {
		return ""
	}
	return "-" + c.Name
}

// archiveCommand is what PostgreSQL runs for each finished WAL segment.
func (c Cluster) archiveCommand() string {
	return fmt.Sprintf("pgbackrest --config=%s --stanza=%s archive-push %%p", ConfPath(c), Stanza)
}

// PITREnabled says whether pgBackRest is set up for the cluster.
func (c Cluster) PITREnabled() bool {
	return Command("pgbackrest") != "" && c.configured()
}

// configured says whether pgBackRest's config for the cluster is there. One that does not name
// Dunvex's database is no such one, but theirs: that of a pgBackRest which the owner has set up,
// and it has the same place.
func (c Cluster) configured() bool { return exists(ConfPath(c)) && !c.theirs() }

func (c Cluster) theirs() bool {
	b, err := os.ReadFile(ConfPath(c))
	return err == nil && len(bytes.TrimSpace(b)) > 0 && !bytes.Contains(b, []byte("["+Stanza+"]"))
}

func (c Cluster) conf() string {
	return fmt.Sprintf(`# Dunvex: point-in-time recovery for PostgreSQL %s (dunvex db pitr)
[global]
repo1-path=%s
repo1-retention-full=2
start-fast=y
compress-type=zst
compress-level=3
process-max=2
log-level-console=warn
log-level-file=info
log-path=%s
lock-path=/tmp/pgbackrest%s

[%s]
pg1-path=%s
pg1-port=%d
pg1-socket-path=/var/run/postgresql
`, c, RepoPath(c), LogDir+c.suffix(), c.suffix(), Stanza, c.Data, c.Port)
}

// pgbackrest runs a pgBackRest command for the cluster as postgres.
func (c Cluster) pgbackrest(args ...string) ([]byte, error) {
	base := []string{"--config=" + ConfPath(c), "--stanza=" + Stanza}
	if show.On {
		base = append(base, "--log-level-console=info")
	}
	cmd := AsPostgres("pgbackrest", append(base, args...)...)
	if c.hold != nil {
		// it goes on when this process is killed, and holds the lock until it is done
		ownSession(cmd)
		cmd.ExtraFiles = []*os.File{c.hold}
	}
	out, err := show.Run(cmd)
	if err != nil {
		command := args[slices.IndexFunc(args, func(a string) bool { return !strings.HasPrefix(a, "--") })]
		return out, fmt.Errorf("pgbackrest %s: %v: %s", command, err, complaint(out))
	}
	return out, nil
}

// ask runs a pgBackRest command that only reads, and gives what it says.
func (c Cluster) ask(command string, args ...string) ([]byte, error) {
	cmd := AsPostgres("pgbackrest", append([]string{"--config=" + ConfPath(c), "--stanza=" + Stanza, command}, args...)...)
	ownSession(cmd)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("pgbackrest %s: %v", command, err)
	}
	return out, nil
}

// complaint is the line in which pgBackRest says what is wrong: hints and the
// end of the command may come after it.
func complaint(out []byte) string {
	lines := strings.Split(string(out), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if _, what, ok := strings.Cut(lines[i], "ERROR: "); ok {
			return strings.TrimSpace(what)
		}
	}
	return LastLine(out)
}

// AddPgBackRest installs pgBackRest.
func AddPgBackRest() error {
	if Command("pgbackrest") != "" {
		return nil
	}
	switch {
	case Command("apt-get") != "":
		err := Apt("install", "pgbackrest")
		if err != nil && !errors.Is(err, ErrBusy) {
			Apt("update")
			err = Apt("install", "pgbackrest")
		}
		return err
	case Command("dnf", "yum") != "":
		if o, err := exec.Command(Command("dnf", "yum"), "install", "-y", "-q", "pgbackrest").CombinedOutput(); err != nil {
			return fmt.Errorf("installing pgbackrest: %v %s", err, LastLine(o))
		}
		return nil
	}
	return errors.New("no apt-get, dnf or yum to install pgbackrest with")
}

// place are the lines of the config that say which database it is about; the first one is a
// comment that names it.
var place = regexp.MustCompile(`(?m)^(# .*|pg1-(?:path|port)=.*)$`)

// changed says whether the owner has changed something else in the config, which is old.
func (c Cluster) changed(old []byte) bool {
	return len(old) > 0 && place.ReplaceAllString(string(old), "") != place.ReplaceAllString(c.conf(), "")
}

// aside is the name of a config that the owner has changed while it is not in use.
const aside = ".off"

// WritePITRConf writes pgBackRest's config and makes its folders. What the owner has changed in
// it since (a bucket, a key, how long backups are kept) stays: there only the place of the
// database is brought up to date.
func (c Cluster) WritePITRConf() error {
	if err := openDir(ConfDir); err != nil {
		return err
	}
	if c.theirs() {
		return fmt.Errorf("pgBackRest's config %s is not that of Dunvex, which leaves it as it is", ConfPath(c))
	}
	if !exists(ConfPath(c)) && exists(ConfPath(c)+aside) {
		if err := os.Rename(ConfPath(c)+aside, ConfPath(c)); err != nil {
			return err
		}
	}
	conf := c.conf()
	if old, err := os.ReadFile(ConfPath(c)); err == nil && c.changed(old) {
		now := old
		for _, key := range []string{"pg1-path", "pg1-port"} {
			line := regexp.MustCompile("(?m)^" + key + "=.*$")
			now = line.ReplaceAllLiteral(now, []byte(line.FindString(conf)))
		}
		if !bytes.Equal(now, old) { // the key in it may be nowhere else: it is never half there
			was, err := os.Stat(ConfPath(c))
			if err == nil {
				err = util.ReplaceFile(ConfPath(c), now)
			}
			if err != nil {
				return err
			}
			os.Chmod(ConfPath(c), was.Mode().Perm())
		}
	} else if err := writeOpen(ConfPath(c), []byte(conf)); err != nil {
		return err
	}
	for _, d := range []string{RepoPath(c), LogDir + c.suffix()} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			return err
		}
		if err := chown(d); err != nil {
			return fmt.Errorf("chown %s: %w", d, err)
		}
	}
	return nil
}

// archiving turns WAL archiving on; restart says when it needs a restart.
func (c Cluster) archiving() (restart bool, err error) {
	set := []string{"archive_command", c.archiveCommand(), "archive_timeout", strconv.Itoa(int(ArchiveTimeout.Seconds())), "archive_mode", "on"}
	if on := c.Setting("archive_mode"); on != "on" && on != "always" {
		restart = true
	}
	if c.Setting("wal_level") == "minimal" {
		set = append(set, "wal_level", "replica")
		restart = true
	}
	if n, _ := strconv.Atoi(c.Setting("max_wal_senders")); n < 4 {
		set = append(set, "max_wal_senders", "10")
		restart = true
	}
	if err := c.PSQL("postgres", alterSystem(set...)+"SELECT pg_reload_conf();\n"); err != nil {
		return false, err
	}
	return restart, nil
}

// EnablePITR sets point-in-time recovery up for the cluster: pgBackRest and
// its config, the stanza, WAL archiving (PostgreSQL restarts when it was off), a
// check that WAL arrives, and the first full backup. When that fails, PostgreSQL keeps
// no WAL for it, which would fill the disk, and the panel tries again (Watch); where
// PostgreSQL has not been told of it yet, all is as it was before.
func (c *Cluster) EnablePITR(out io.Writer) error {
	show.Source("pitr.go", pitrSource, "EnablePITR")
	if err := c.Ensure(); err != nil {
		return err
	}
	if c.anothers() {
		return errAnothers
	}
	if err := AddPgBackRest(); err != nil {
		return err
	}
	was := exists(ConfPath(*c))
	if err := c.WritePITRConf(); err != nil {
		return err
	}
	err := c.start(out, true)
	if err != nil && !was && !c.asked() {
		c.putAway()
	}
	return err
}

var errAnothers = errors.New("this PostgreSQL archives its WAL already, in a way of its own (archive_command, archive_library): it keeps that")

// Backup takes a backup: full, diff (what changed since the last full) or
// incr (since the last backup). Backups past the retention go after it.
func (c Cluster) Backup(kind string) error {
	switch kind {
	case "full", "diff", "incr":
	default:
		return fmt.Errorf("a backup is full, diff or incr, not %q", kind)
	}
	_, err := c.pgbackrest("--type="+kind, "backup")
	return err
}

// PITRBackup is one backup in the repository.
type PITRBackup struct {
	Label string `json:"label"`
	Type  string `json:"type"` // full, diff, incr
	Start int64  `json:"start"`
	Stop  int64  `json:"stop"`
	Size  int64  `json:"size"`  // the database
	Repo  int64  `json:"repo"`  // in the repository (compressed)
	Error bool   `json:"error"` // pgBackRest found a problem in it

	first string // the segment of the WAL that it began in
	line  uint64 // the timeline it was taken on
	end   uint64 // where in the WAL it ended
}

// PITRInfo is what point-in-time recovery can do now.
type PITRInfo struct {
	Backups []PITRBackup `json:"backups"`
	From    int64        `json:"from"` // the earliest moment a restore can reach (the second after the oldest backup's end)
	Status  string       `json:"status"`
	WALMin  string       `json:"walMin"`
	WALMax  string       `json:"walMax"`

	wal string // the folder of this database's WAL in the repository
}

// PITRInfo reads the repository (pgbackrest info). One that is away for a while, such as a bucket,
// is an error, and not one without a backup.
func (c Cluster) PITRInfo() (PITRInfo, error) {
	out, err := c.ask("info", "--output=json")
	if err != nil {
		return PITRInfo{}, err
	}
	type status struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	var raw []struct {
		Archive []struct {
			ID, Min, Max string
			Database     struct{ ID int }
		} `json:"archive"`
		Backup []struct {
			Database  struct{ ID int }
			Label     string `json:"label"`
			Type      string `json:"type"`
			Error     bool   `json:"error"`
			Timestamp struct{ Start, Stop int64 }
			Archive   struct{ Start string }
			LSN       struct{ Stop string }
			Info      struct {
				Size       int64 `json:"size"`
				Repository struct {
					Delta int64 `json:"delta"`
				} `json:"repository"`
			} `json:"info"`
		} `json:"backup"`
		Status status `json:"status"`
		Repo   []struct {
			Status status `json:"status"`
		} `json:"repo"`
	}
	if err := json.Unmarshal(out, &raw); err != nil || len(raw) == 0 {
		return PITRInfo{}, fmt.Errorf("pgbackrest info: %v", err)
	}
	r := raw[0]
	if r.Status.Code == 99 { // "other"; the repository itself says what
		for _, repo := range r.Repo {
			r.Status = repo.Status
		}
		return PITRInfo{}, fmt.Errorf("pgbackrest info: %s", r.Status.Message)
	}
	info := PITRInfo{Status: r.Status.Message, Backups: []PITRBackup{}}
	db := 0 // the last one: before it there may be those that were here earlier (see stanza)
	for _, a := range r.Archive {
		info.WALMin, info.WALMax, info.wal, db = a.Min, a.Max, "archive/"+Stanza+"/"+a.ID, a.Database.ID
	}
	for _, b := range r.Backup {
		if b.Database.ID != db {
			continue
		}
		info.Backups = append(info.Backups, PITRBackup{Label: b.Label, Type: b.Type, Start: b.Timestamp.Start, Stop: b.Timestamp.Stop,
			Size: b.Info.Size, Repo: b.Info.Repository.Delta, Error: b.Error, first: b.Archive.Start, line: timeline(b.Archive.Start), end: lsn(b.LSN.Stop)})
		if !b.Error && (info.From == 0 || b.Timestamp.Stop < info.From) {
			info.From = b.Timestamp.Stop + 1 // it ended somewhere in that second, and is no use for a moment before that
		}
	}
	sort.Slice(info.Backups, func(i, j int) bool { return info.Backups[i].Stop < info.Backups[j].Stop })
	return info, nil
}

// newest is the newest timeline that the archive knows (wal is what is in the folder of
// its WAL: the name of each begins with one).
func (info PITRInfo) newest(wal map[string]int64) (line uint64) {
	for name := range wal {
		line = max(line, timeline(name))
	}
	for _, b := range info.Backups {
		line = max(line, b.line)
	}
	return line
}

// PITRSetUp says whether point-in-time recovery was set up here, also where pgBackRest or its
// config is gone since: then all of the WAL waits for it.
func (c Cluster) PITRSetUp() bool { return c.configured() || c.asked() }

// DisablePITR turns point-in-time recovery off again. What the archive has stays, and so does a
// config that the owner has changed, as the file that it names: without its key nobody may be able
// to read the backups any more.
func (c Cluster) DisablePITR() (kept string, err error) {
	if c.anothers() {
		return "", errAnothers
	}
	if err := c.off(); err != nil {
		return "", err
	}
	return c.putAway()
}

// putAway takes pgBackRest's config away, or puts it aside where the owner has changed it.
func (c Cluster) putAway() (kept string, err error) {
	old, err := os.ReadFile(ConfPath(c))
	switch {
	case err != nil && !errors.Is(err, os.ErrNotExist): // nobody can tell whose it is
		return "", err
	case c.theirs():
		return "", nil
	case c.changed(old):
		kept = ConfPath(c) + aside
		return kept, os.Rename(ConfPath(c), kept)
	}
	return "", removed(ConfPath(c))
}

func removed(file string) error {
	if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// DropPITR turns it off and deletes its archive too. v1.42 to v1.45 set it up on nodes, where
// nobody takes the backups that clear old WAL away: it grew there until the disk was full.
func (c Cluster) DropPITR() error {
	if !c.anothers() {
		if err := c.off(); err != nil {
			return err
		}
	}
	for _, kind := range []string{"archive", "backup"} {
		if err := os.RemoveAll(filepath.Join(RepoPath(c), kind, Stanza)); err != nil {
			return err
		}
	}
	if c.theirs() {
		return nil
	}
	return removed(ConfPath(c))
}

// BackupTick takes the scheduled backup when one is due: a full one when the
// last is a week old (or there is none), else a differential one a day after
// the last backup, or at once where the archive lacks some of the WAL since (no
// moment after that is within reach until there is one). It says which it took (""
// for none).
func (c Cluster) BackupTick(now time.Time) (string, error) {
	if !c.PITREnabled() {
		return "", nil
	}
	info, err := c.PITRInfo()
	if err != nil {
		return "", err
	}
	var lastFull, last int64
	for _, b := range info.Backups { // also one in which pgBackRest found a damaged page: the next one has it too, and the good ones would go for it
		if b.Type == "full" && b.Stop > lastFull {
			lastFull = b.Stop
		}
		if b.Stop > last {
			last = b.Stop
		}
	}
	lost := func() bool {
		wal, _ := c.files(info.wal)
		size, _ := c.segment()
		return c.missing(info, wal, size) > 0
	}
	kind := ""
	switch {
	case lastFull == 0 || now.Sub(time.Unix(lastFull, 0)) >= 7*24*time.Hour-time.Hour:
		kind = "full"
	case now.Sub(time.Unix(last, 0)) >= 24*time.Hour-time.Hour, lost():
		kind = "diff"
	default:
		return "", nil
	}
	return kind, c.Backup(kind)
}

// timeline reads the timeline from the name of a file in the archive: its first
// eight digits. lsn reads a place in the WAL, like 8/20000148.
func timeline(name string) uint64 {
	n, _ := strconv.ParseUint(name[:min(8, len(name))], 16, 32)
	return n
}

func lsn(s string) uint64 {
	high, low, _ := strings.Cut(s, "/")
	h, _ := strconv.ParseUint(high, 16, 32)
	l, _ := strconv.ParseUint(low, 16, 32)
	return h<<32 | l
}

// files lists a folder of the repository: what is in it, and when each file came
// there (0 for a folder).
func (c Cluster) files(folder string) (map[string]int64, error) {
	out, err := c.ask("repo-ls", "--output=json", folder)
	if err != nil {
		return nil, err
	}
	var list map[string]struct{ Time int64 }
	err = json.Unmarshal(out, &list)
	files := map[string]int64{}
	for name, f := range list {
		files[name] = f.Time
	}
	return files, err
}

// way is how a restore gets to a moment: the backup it starts from ("" when none
// leads there) and the timeline it follows, as pgBackRest names it, and its number (on; 0: a
// backup taken while PostgreSQL was down does not say). wal is what is in the folder of the
// WAL (nothing: then the backups alone say which timelines there are). last says that the moment may be from after the last change on that
// timeline, when the database was down: from then on, or up to slack seconds before the
// last of its WAL was archived. An error says why nobody can tell.
func (c Cluster) way(at, slack int64, info PITRInfo, wal map[string]int64) (set, follow string, on uint64, last bool, err error) {
	began, newest := map[uint64]int64{}, uint64(0)
	for name, t := range wal {
		if strings.HasSuffix(name, ".history") {
			began[timeline(name)], newest = t, max(newest, timeline(name))
		}
	}
	var unread error
	b, line := pick(at, info.Backups, began, func(line uint64) string {
		out, err := c.ask("repo-get", fmt.Sprintf("%s/%08X.history", info.wal, line))
		unread = err
		return string(out)
	})
	if b == nil {
		return "", "", 0, false, unread
	}
	follow = "current" // the one of the backup
	if b.line != line {
		follow = strconv.FormatUint(line, 10)
	}
	if line < newest || len(wal) > 0 && (c.dead || c.Unfinished() || !c.Online) {
		stopped, err := c.lastWAL(line, info, wal)
		last = err == nil && at >= stopped-slack
	}
	return b.Label, follow, line, last, nil
}

// lastWAL is when the last segment of a timeline was archived (0: there is none).
func (c Cluster) lastWAL(line uint64, info PITRInfo, wal map[string]int64) (at int64, err error) {
	folder := "" // the last one of the timeline: 16 digits of its segments' 24
	for name := range wal {
		if len(name) == 16 && timeline(name) == line {
			folder = max(folder, name)
		}
	}
	if folder == "" {
		return 0, nil
	}
	files, err := c.files(info.wal + "/" + folder)
	for name, t := range files {
		if len(name) > 24 && name[24] == '-' { // a segment and its checksum; the others are notes on backups
			at = max(at, t)
		}
	}
	return at, err
}

// ArchiveEnd is when the last of the WAL was archived: no restore gets further than that
// (0: nobody can tell).
func (c Cluster) ArchiveEnd(info PITRInfo) int64 {
	wal, _ := c.files(info.wal)
	end, _ := c.lastWAL(info.newest(wal), info, wal)
	return end
}

// pick finds the backup that a restore to a moment starts from (nil: there is
// none) and the timeline the database was on then. began says when the timelines
// after the first one began; history is the file that PostgreSQL wrote for one.
//
// A restore to a moment begins a new timeline and leaves the one before it as it
// was, with all that it undid. So a moment from before that restore is on the older
// one. And a backup of the undone part does not lead to the newer one: a moment
// after the restore starts from the backup that was taken after it, or, when that
// failed, from one before the undone part.
func pick(at int64, backups []PITRBackup, began map[uint64]int64, history func(line uint64) string) (*PITRBackup, uint64) {
	line := uint64(0)
	for n, t := range began {
		if t <= at {
			line = max(line, n)
		}
	}
	for _, b := range backups {
		if b.Stop <= at && !b.Error {
			line = max(line, b.line)
		}
	}
	var left map[uint64]uint64               // where in the WAL that one left each of those it comes from
	for i := len(backups) - 1; i >= 0; i-- { // the newest first
		b := &backups[i]
		if b.Stop >= at || b.Error {
			continue
		}
		if b.line == line {
			return b, line
		}
		if left == nil {
			left = map[uint64]uint64{}
			for _, l := range strings.Split(history(line), "\n") { // its number, the place, why
				if f := strings.Fields(l); len(f) > 1 {
					n, _ := strconv.ParseUint(f[0], 10, 32)
					left[n] = lsn(f[1])
				}
			}
		}
		if place, ok := left[b.line]; ok && b.end <= place {
			return b, line
		}
	}
	return nil, line
}

// CheckArchive switches to a new WAL segment and waits until it is archived:
// after it, a restore can reach the present.
func (c Cluster) CheckArchive() error {
	_, err := c.pgbackrest("check")
	return err
}

// ParseTarget reads a moment to restore to: a Unix time, RFC 3339, or
// "2006-01-02 15:04[:05]" in this server's time zone.
func ParseTarget(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if n, err := strconv.ParseInt(s, 10, 64); err == nil && n > 1e9 {
		return time.Unix(n, 0), nil
	}
	for _, f := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02T15:04", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(f, s, time.Local); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("a moment like 2026-12-02 14:30 (this server's time), 2026-12-02T14:30:00Z or Unix seconds, not %q", s)
}

// RestorePITR puts the cluster back to the moment p asks for. The WAL up to now
// is archived first (a moment of the last few minutes may be in WAL not yet
// archived); then the cluster stops, its files come back from the last backup
// before the moment (only those that differ), it starts and replays the
// archived WAL up to the moment, and becomes a primary on a new timeline. What it
// undid stays within reach of a later one (pick).
//
// It is all or nothing. One that fails half way is undone, from the same archive,
// and so is one with whose database the panel cannot work; with an error the
// cluster is what it was, unless it is Unfinished or Unjudged: then that is still
// to be done, and p says so. (One that is refused may come after one that nobody had
// judged yet. When that was a good one the cluster stays there, and the error says so.
// Where pgBackRest has not begun for either, nothing is touched, but for the settings that a
// restore by hand has left long ago.) look is what the panel says to a database that came
// back: why it cannot use it (nil: it can), and whether it is sure of that, for a
// database that does not answer yet may still be a good one. A restore that was
// cut off (p, kept in home, counts them) goes on with the files it left. hold is
// the lock its caller holds: pgBackRest, which goes on by itself when this process
// is killed, keeps it until it is done.
func (c *Cluster) RestorePITR(home string, p *Pending, hold *os.File, out io.Writer, look func() (sure bool, why error)) error {
	if !c.PITREnabled() {
		return errors.New("point-in-time recovery is not set up here (dunvex db pitr enable)")
	}
	c.hold, c.note, c.was = hold, p, p.Line
	defer func() { c.hold, c.note = nil, nil }()
	target := time.Unix(p.To, 0)
	when := target.UTC().Format("2006-01-02 15:04:05-07")
	var err error
	goesOn := p.Tries > 1 && p.Line > 0 && (c.wrote(ofMoment+when+"'") || p.AtEnd && c.wrote(ofEnd))
	if goesOn {
		fmt.Fprintln(out, "• Its files are back already: PostgreSQL goes on from them ...")
	}
	other := !goesOn && p.Line > 0 && c.Unjudged() // those of the one that this one replaces, or of the way back
	if goesOn || other {
		err = c.replay()
	}
	switch {
	case target.After(time.Now()):
		err = errors.New("that moment is in the future")
	case goesOn && (err == nil || p.Tries > MaxTries):
	case p.Tries > MaxTries && p.Failed != "":
		err = errors.New(p.Failed)
	case p.Tries > MaxTries:
		err = fmt.Errorf("the restore was cut off %d times (the service or the server stopped in the middle of it)", MaxTries)
	default:
		err = c.restoreTo(home, p, when, out)
	}
	if err == nil && c.wrote(ofEnd) && c.passed(p.To) { // something else had ended the replay before that
		err, c.lost = errors.New("PostgreSQL did not stop at that moment, and the WAL goes on after it: its log says why"), true
		c.PSQL("postgres", "ALTER SYSTEM RESET recovery_target_inclusive;\n") // these files do not pass for those of the moment any more
	}
	undo := err != nil && c.Unfinished() && p.Begun()
	if err != nil && !undo && c.Ctl("start") == nil { // it may have been stopped for it
		c.Online = true
	}
	if p.Line > 0 && c.Unjudged() { // else the settings are of a restore that somebody made by hand
		sure, why, cannot := true, fmt.Errorf("the look at it was cut off %d times (the service or the server stopped in the middle of it)", p.Tries-1), "look at"
		if c.wrote(ofBackup) { // it may well be able to, but that is not what the database was
			why = errors.New("it is that of a backup")
		} else if p.Failed != "" || p.Tries <= 2*MaxTries {
			fmt.Fprintln(out, "• Can the panel work with it? ...")
			if sure, why = look(); sure {
				cannot = "use"
			}
		}
		switch {
		case why == nil && err != nil && !c.wrote(ofMoment) && !c.wrote(ofEnd): // the way back had come to its end before it was cut off
			err = c.isBack(p, err)
		case why == nil && other && err != nil:
			err = fmt.Errorf("%w. The restore before this one went through, and the database stays at its moment (the copy from before that is %s)", err, cmp.Or(p.Safety, "missing"))
		case why == nil:
		case !sure && p.Failed == "" && p.Tries < 2*MaxTries:
			return fmt.Errorf("the database does not answer after the restore: %w", why)
		default:
			if err == nil {
				err = fmt.Errorf("the panel cannot use the database as it was at that moment: %w", why)
				if cannot != "use" {
					err = fmt.Errorf("the panel could not look at the database as it was at that moment: %w", why)
				}
			}
			undo, c.dead = true, !sure
			p.Tries = max(p.Tries, MaxTries) // from here on there is only the way back
		}
	}
	if undo {
		fmt.Fprintln(out, "  !", err)
		fmt.Fprintln(out, "• The database goes back to what it was before ...")
		p.Failed = err.Error()
		p.Save(home)
		if e := c.putBack(c.back(p)...); e != nil {
			if !c.Unfinished() && c.Ctl("start") == nil {
				c.Online = true
			}
			return fmt.Errorf("%w; and going back to what it was failed too: %w", err, e)
		}
		err = c.isBack(p, err)
	}
	if errors.As(err, new(Short)) && p.Safety != "" { // the copy has the rest, and takes its place before anybody works with it
		return err
	}
	if undo || p.Line > 0 {
		c.Settle()
	}
	return err
}

// Settle ends a restore: the recovery settings that pgBackRest wrote must not reach a later
// standby, nor pass for those of a later restore.
func (c Cluster) Settle() {
	c.PSQL("postgres", "ALTER SYSTEM RESET restore_command;\nALTER SYSTEM RESET recovery_target_time;\n"+
		"ALTER SYSTEM RESET recovery_target;\nALTER SYSTEM RESET recovery_target_action;\nALTER SYSTEM RESET recovery_target_timeline;\n"+
		"ALTER SYSTEM RESET recovery_target_inclusive;\nSELECT pg_reload_conf();\n")
}

// Short is why a restore failed, where the way back ended before the last change of the
// database from before it.
type Short struct{ Why error }

func (s Short) Error() string {
	return s.Why.Error() + ". The database is back to what it was before, but not with all of it: the archive did not give its last changes. A restore to right before this one tries that again (dunvex db pitr restore)"
}

func (s Short) Unwrap() error { return s.Why }

// isBack adds to why a restore failed that the database is what it was before it. PostgreSQL
// takes a segment that the archive cannot give for the end of the WAL, and is content with
// that: where the new timeline left the old one before the last change on it, or left another
// one, some of it is missing (Short).
func (c Cluster) isBack(p *Pending, err error) error {
	b, _ := os.ReadFile(filepath.Join(c.Data, "pg_wal", fmt.Sprintf("%08X.history", c.line())))
	rows := strings.Split(strings.TrimSpace(string(b)), "\n")
	last := strings.Fields(rows[len(rows)-1]) // the timeline before, the place, why
	if p.Line > 0 && len(last) > 1 && (last[0] != strconv.FormatUint(p.Line, 10) || lsn(last[1]) < lsn(p.End)) {
		return Short{err}
	}
	return fmt.Errorf("%w. The database is back to what it was before", err)
}

// StartingPoint takes the differential backup after a restore: a later one starts
// from it. hold is as for RestorePITR.
func (c Cluster) StartingPoint(hold *os.File, out io.Writer) {
	c.hold = hold
	fmt.Fprintln(out, "• A differential backup: the starting point after the restore ...")
	if err := c.Backup("diff"); err != nil {
		fmt.Fprintln(out, "  ! that backup failed (the scheduled one tries again):", err)
	}
}

// Unfinished says whether a restore of the cluster's files stopped half way.
// pgBackRest takes pg_control away first and puts it back last, and PostgreSQL
// (which does not start without it) removes recovery.signal once it has
// replayed the WAL. One that was lost after that looks finished: only replay
// finds out.
func (c Cluster) Unfinished() bool {
	return c.lost || !exists(filepath.Join(c.Data, "global", "pg_control")) || exists(filepath.Join(c.Data, "recovery.signal"))
}

// Unjudged says whether PostgreSQL has the files of a restore, and nobody has said yet that they
// will do (Settle): until then nobody but the restore may work with that database.
func (c Cluster) Unjudged() bool { return !c.Unfinished() && c.wrote(ofRestore) }

// The settings that pgBackRest writes for PostgreSQL when it is done with the files: they are there until the
// restore is over (Settle), and say which files these are. Pending says it too, but it may be older: it is
// written before that. Those of the way back have the first one only. (recovery_target_inclusive means nothing
// where there is no target: it is written to tell the end of the WAL from the way back.)
const (
	ofRestore = "restore_command = "
	ofMoment  = "recovery_target_time = '"
	ofEnd     = "recovery_target_inclusive = " // the end of the WAL, where the moment is after it
	ofBackup  = "recovery_target = "           // a backup alone
)

// wrote says whether pgBackRest is done with the files and has written this for them.
func (c Cluster) wrote(set string) bool {
	b, _ := os.ReadFile(filepath.Join(c.Data, "postgresql.auto.conf"))
	return strings.Contains("\n"+string(b), "\n"+set) && exists(filepath.Join(c.Data, "global", "pg_control"))
}

// restoreTo is a restore to a moment from its beginning, also over the files of
// one that was cut off (PostgreSQL does not start with those, and the WAL up to
// then was archived before it), and over damaged ones.
func (c *Cluster) restoreTo(home string, p *Pending, when string, out io.Writer) error {
	end := ""
	switch {
	case c.Unfinished():
		c.dead = !p.Begun()
	case !c.Online && (c.dead || c.Ensure() != nil):
	default:
		fmt.Fprintln(out, "• Archiving the WAL up to now ...")
		// a change after the moment: the replay stops at the first one, and it fails
		// where the WAL has none
		end, _ = c.Query("postgres", "SELECT pg_current_wal_lsn() FROM txid_current()")
		if err := c.CheckArchive(); err != nil {
			if _, e := c.Query("postgres", "SELECT 1"); e == nil || p.NoCopy == "" {
				return fmt.Errorf("WAL archiving does not work, so no restore: %w", err)
			}
			c.dead = true // it runs, but it lets nobody in
		}
	}
	info, err := c.PITRInfo()
	if err != nil {
		return err
	}
	wal, _ := c.files(info.wal)
	if c.dead {
		at := "the last of its WAL was archived"
		if end, _ := c.lastWAL(info.newest(wal), info, wal); end > 0 {
			at = time.Unix(end, 0).Format("2006-01-02 15:04:05 MST")
			if p.To > end && c.waiting() {
				return fmt.Errorf("the archive ends at %s: there is WAL from after that, but PostgreSQL does not start, or lets nobody in. Choose a moment before that", at)
			}
		}
		fmt.Fprintf(out, "  ! What changed after %s is lost: it is not in the archive\n", at)
	}
	// A change is made right before PostgreSQL stops for a restore, and archived some
	// seconds later (a minute is enough for a slow server). One that did not start any
	// more has made none, and its last WAL may have waited for its archiving.
	slack := time.Minute
	if p.NoCopy != "" {
		slack += ArchiveTimeout
	}
	set, follow, _, last, err := c.way(p.To, int64(slack/time.Second), info, wal)
	switch {
	case set != "":
	case err != nil:
		return fmt.Errorf("no restore: the archive does not say which backup leads to that moment: %w", err)
	case info.From == 0:
		return errors.New("there is no backup to restore from yet")
	case p.To < info.From:
		return fmt.Errorf("the earliest moment a restore can reach is %s", time.Unix(info.From, 0).Format("2006-01-02 15:04:05 MST"))
	default:
		return errors.New("no backup leads to that moment: an earlier restore undid the ones from before it. Choose another moment")
	}
	if !c.Unfinished() || !p.Begun() {
		if err := c.room(p.To, set, follow, info, wal); err != nil {
			return err
		}
	}
	line, back := p.Line, p.Back
	if line == 0 || !c.Unfinished() && !c.wrote(ofRestore) { // else what is there is not what it was
		if line, back = c.line(), nil; line == 0 { // PostgreSQL is down: it was on the newest one
			line = max(info.newest(wal), 1) // none says that pgBackRest has not begun
		}
	} else {
		end = p.End
	}
	if len(back) == 0 { // looked for before anything is touched
		if back, err = c.wayBack(line, info, wal, out); err != nil {
			return fmt.Errorf("no restore: %w", err)
		}
	}
	if p.Line == 0 && c.wrote(ofRestore) { // of one that somebody made by hand, long ago: from here on they say what this one has left
		c.Settle()
	}
	was := p.Line
	p.Line, p.Back, p.End, p.AtEnd, p.Failed = line, back, end, false, ""
	if err := p.Save(home); err != nil {
		p.Line = was
		return fmt.Errorf("no restore: %w", err)
	}
	c.was = p.Line
	args := []string{"--set=" + set, "--target-timeline=" + follow}
	fmt.Fprintf(out, "• PostgreSQL %s stops: restoring backup %s and replaying the WAL to %s ...\n", c, set, when)
	if err := c.fetch(append(args, "--type=time", "--target="+when, "--target-action=promote")...); err != nil {
		if !c.Unfinished() { // pgBackRest has not begun: the files are what they were, and so are their settings
			p.Line = was
		}
		return err
	}
	if err = c.replay(); err != nil && last && !c.lost {
		// It stops at the first change after the moment, and fails where there is none:
		// then the end of that timeline is what the database was.
		fmt.Fprintln(out, "• The archive has no change from after that moment (the database was down): replaying the WAL to its end ...")
		p.AtEnd = true
		p.Save(home)
		err = c.putBack(append(args, "--type=default", "--recovery-option=recovery_target_inclusive=true")...)
	}
	return err
}

// Alone has PostgreSQL run with the files of a backup and nothing else, the newest one that can be put
// back: where the way back breaks off half way each time (a damaged file, a disk without room for all of
// the WAL) it has none to start with. What is in that database does not matter: the copy from before the
// restore takes its place.
func (c *Cluster) Alone(p *Pending, hold *os.File, out io.Writer) error {
	c.hold, c.note, c.was = hold, p, p.Line
	defer func() { c.hold, c.note = nil, nil }()
	info, err := c.PITRInfo()
	if err != nil {
		return err
	}
	err = errors.New("there is no backup")
	for _, b := range slices.Backward(info.Backups) {
		if b.Error {
			continue
		}
		fmt.Fprintf(out, "• PostgreSQL gets the files of backup %s, for the copy from before the restore ...\n", b.Label)
		if err = c.putBack("--set="+b.Label, "--type=immediate", "--target-action=promote", "--recovery-option=recovery_target_timeline=current"); err == nil {
			return nil
		}
		fmt.Fprintln(out, "  !", err)
	}
	return err
}

// waiting says whether WAL of the cluster waits for its archiving.
func (c Cluster) waiting() bool {
	n, _, _ := c.waits()
	return n > 0
}

// back is how the database gets back to what it was: to the end of the timeline
// it was on (else of the newest one), from a backup that leads there. pgBackRest by
// itself takes the newest backup, and that may be one of the part that an earlier
// restore undid; and PostgreSQL the newest timeline, which may be the one that the
// restore to be undone has begun.
func (c Cluster) back(p *Pending) []string {
	way := p.Back
	if len(way) == 0 { // begun by a version that did not note it, or the archive could not be listed
		if info, err := c.PITRInfo(); err == nil {
			wal, _ := c.files(info.wal)
			way, _, _, _ = c.leads(p.Line, info, wal)
		}
	}
	if len(way) == 0 && p.Line > 0 {
		way = []string{"--target-timeline=" + strconv.FormatUint(p.Line, 10)}
	}
	return append([]string{"--type=default"}, way...)
}

// leads finds the backup that leads to the end of a timeline (0: of the newest one), and how much
// room on the disk it takes to get there. None is no error where the archive cannot be listed:
// pgBackRest finds one by itself.
func (c Cluster) leads(line uint64, info PITRInfo, wal map[string]int64) (way []string, need, free int64, err error) {
	if wal == nil {
		return nil, 0, 0, nil
	}
	upTo := map[string]int64{}
	for name, t := range wal {
		if line == 0 || timeline(name) <= line {
			upTo[name] = t
		}
	}
	info.Backups = slices.DeleteFunc(slices.Clone(info.Backups), func(b PITRBackup) bool { return line > 0 && b.line > line })
	set, follow, on, _, err := c.way(math.MaxInt64, 0, info, upTo)
	if set == "" || line > 0 && on > 0 && on != line { // the archive may know nothing of that timeline
		return nil, 0, 0, cmp.Or(err, errors.New("no backup leads to what the database is now"))
	}
	need, free = c.needs(math.MaxInt64, set, follow, info, upTo)
	return []string{"--set=" + set, "--target-timeline=" + follow}, need, free, nil
}

// wayBack is how the database gets back to the end of its timeline, should the restore fail. That
// may take the WAL of a whole day, and where the disk has no room for it the panel would stay
// down: a small backup right before the restore makes it short.
func (c Cluster) wayBack(line uint64, info PITRInfo, wal map[string]int64, out io.Writer) ([]string, error) {
	way, need, free, err := c.leads(line, info, wal)
	if err == nil && need <= free || c.dead || c.Unfinished() || !c.Online {
		return way, nil
	}
	fmt.Fprintln(out, "• A small backup first: the way back is short then, should the restore fail ...")
	if err := c.Backup("incr"); err != nil {
		return nil, fmt.Errorf("the backup right before it failed, and without one the disk has no room for the way back: %w", err)
	}
	if info, err = c.PITRInfo(); err != nil {
		return nil, err
	}
	wal, _ = c.files(info.wal)
	if way, need, free, err = c.leads(line, info, wal); err == nil && need > free {
		err = fmt.Errorf("going back to what the database is now, if the restore fails, needs about %s more on the disk of %s, and %s is free: make room there",
			util.HumanBytes(need), filepath.Join(c.Data, "pg_wal"), util.HumanBytes(free))
	}
	return way, err
}

// putBack has pgBackRest put the cluster's files back, and PostgreSQL replay the
// archived WAL on them.
func (c *Cluster) putBack(args ...string) error {
	if err := c.fetch(args...); err != nil {
		return err
	}
	return c.replay()
}

// fetch is pgBackRest's part of it: PostgreSQL stops, and gets the files.
func (c *Cluster) fetch(args ...string) error {
	pid := filepath.Join(c.Data, "postmaster.pid")
	if c.dead { // one that crashes over and over does not stop when it is asked to
		b, _ := os.ReadFile(pid)
		first, _, _ := strings.Cut(string(b), "\n")
		if server, _ := strconv.Atoi(first); slices.Contains(c.processes(), server) {
			endNow(server)
			for i := 0; i < 100 && len(c.processes()) > 0; i++ {
				time.Sleep(100 * time.Millisecond)
			}
		}
	}
	if now, ok := ByPort(c.Port); ok {
		c.Online = now.Online
	}
	if c.Online || len(c.processes()) > 0 {
		if err := c.Ctl("stop"); err != nil {
			return err
		}
		c.Online = false
	} else if exists("/proc/self") { // one that crashed leaves this behind, and pgBackRest takes it for one that runs
		os.Remove(pid)
	}
	_, err := c.pgbackrest(append(append([]string{"--delta"}, args...), "restore")...)
	if c.note != nil { // WAL that filled the disk is gone now, and there was no room to note anything before
		c.note.Save(c.note.home)
	}
	if err == nil {
		c.lost, c.dead = false, false
	}
	return err
}

// processes are those of PostgreSQL that work on the cluster's files, also when it answers
// nobody: each has their folder as its own. Its name does not tell, for a PostgreSQL in a
// container on this server has one of the same name.
func (c Cluster) processes() (pids []int) {
	data, err := os.Stat(c.Data)
	procs, _ := filepath.Glob("/proc/[0-9]*")
	for _, proc := range procs {
		if at, gone := os.Stat(proc + "/cwd"); err == nil && gone == nil && os.SameFile(at, data) {
			name, _ := os.ReadFile(proc + "/comm")
			if n := strings.TrimSpace(string(name)); n == "postgres" || n == "postmaster" {
				pid, _ := strconv.Atoi(filepath.Base(proc))
				pids = append(pids, pid)
			}
		}
	}
	return pids
}

// replay has PostgreSQL replay the archived WAL on restored files. The checkpoint
// after that begins a new timeline, and recovery.signal is gone by then. If it goes
// down between the two, it comes up on the timeline that it followed, with all the
// WAL that lay there: what the database was at the moment is lost, and it is not
// what it was before either.
func (c *Cluster) replay() error {
	err := c.up()
	if c.was == 0 || c.Unfinished() {
		return err
	}
	if err != nil { // down after the WAL: before that checkpoint, or after it?
		c.up()
	}
	if c.line() > c.was {
		return nil
	}
	c.lost = true
	if err == nil {
		err = fmt.Errorf("PostgreSQL %s went down right before the end of the restore", c)
	}
	return err
}

// passed says whether PostgreSQL has replayed a change from after a moment (it does not know that any
// more after a start of its own).
func (c Cluster) passed(at int64) bool {
	v, _ := c.Query("postgres", fmt.Sprintf("SELECT extract(epoch FROM pg_last_xact_replay_timestamp()) > %d", at))
	return v == "t"
}

// line is the timeline that the database is on (0: PostgreSQL does not say).
func (c Cluster) line() uint64 {
	v, _ := c.Query("postgres", "SELECT timeline_id FROM pg_control_checkpoint()")
	n, _ := strconv.ParseUint(v, 10, 32)
	return n
}

// up starts PostgreSQL and waits until it takes writes. As long as it says that it
// replays the archived WAL, it has its time.
func (c *Cluster) up() error {
	if err := c.Ctl("start"); err != nil {
		return err
	}
	c.Online = true
	var err error
	for last, down := time.Now(), 0; time.Since(last) < 30*time.Minute; time.Sleep(time.Second) {
		var at bool
		if at, err = c.InRecovery(); err == nil && !at {
			return nil
		} else if err == nil {
			last, down = time.Now(), 0
		} else if now, ok := ByPort(c.Port); !ok || now.Online {
			down = 0
		} else if down++; down == 5 {
			c.Online = false
			return fmt.Errorf("PostgreSQL %s stopped while it replayed the WAL: its log says why (pg_lsclusters names it)", c)
		}
	}
	return fmt.Errorf("PostgreSQL %s does not answer after the restore: %w", c, err)
}

// LastArchived is when PostgreSQL last archived a WAL segment, and the last
// failure (zero times when there was none).
func (c Cluster) LastArchived() (ok, failed time.Time) {
	v, _ := c.Query("postgres", "SELECT coalesce(extract(epoch FROM last_archived_time)::bigint, 0) || '|' || coalesce(extract(epoch FROM last_failed_time)::bigint, 0) FROM pg_stat_archiver")
	a, b, _ := strings.Cut(v, "|")
	if n, _ := strconv.ParseInt(a, 10, 64); n > 0 {
		ok = time.Unix(n, 0)
	}
	if n, _ := strconv.ParseInt(b, 10, 64); n > 0 {
		failed = time.Unix(n, 0)
	}
	return ok, failed
}
