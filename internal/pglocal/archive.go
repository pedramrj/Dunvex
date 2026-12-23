package pglocal

// The archive of the WAL, and the disk. PostgreSQL keeps each segment of its WAL until
// archive_command has taken it, and it tries for ever: an archive that does not work fills
// the disk, and then PostgreSQL goes down and does not start any more. So archiving is on
// only where it works (start), and the panel looks after it (Watch). What counts is always
// what PostgreSQL has been told, not what pgBackRest's files say.

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pedramrj/dunvex/internal/util"
)

// paused is what PostgreSQL runs while the archive does not work: it keeps no WAL for it.
const paused = "/bin/true # Dunvex: paused"

// pace is how often something that PostgreSQL does by itself is looked at (a test does not
// wait that long).
var pace = time.Second

// ours says whether that is the archive_command of Dunvex. Its config is in pgBackRest's own place,
// which a command of somebody else's may name as well, but not with this stanza.
func (c Cluster) ours(command string) bool {
	return strings.Contains(command, "--config="+ConfPath(c)+" ") && strings.Contains(command, " --stanza="+Stanza+" ")
}

// archives says whether PostgreSQL gives its WAL to the archive of Dunvex.
func (c Cluster) archives() bool { return c.ours(c.Setting("archive_command")) }

// asked says whether PostgreSQL has been told to give its WAL to the archive of Dunvex, now or
// from its next start on: that stands in its own file, whatever became of pgBackRest since.
func (c Cluster) asked() bool {
	b, _ := os.ReadFile(filepath.Join(c.Data, "postgresql.auto.conf"))
	for line := range strings.Lines(string(b)) {
		if strings.HasPrefix(line, "archive_command ") && (c.ours(line) || strings.Contains(line, paused)) {
			return true
		}
	}
	return false
}

// Paused says whether PostgreSQL keeps no WAL for the archive, since that did not work.
func (c Cluster) Paused() bool { return c.Setting("archive_command") == paused }

// anothers says whether PostgreSQL archives its WAL in a way that somebody else has set up.
func (c Cluster) anothers() bool {
	if on := c.Setting("archive_mode"); on == "" || on == "off" {
		return false
	}
	cmd := c.Setting("archive_command")
	return c.Setting("archive_library") != "" || cmd != "" && !strings.HasPrefix(cmd, "/bin/true") && !c.archives()
}

// readable has PostgreSQL's user read pgBackRest's config, as he runs it: v1.46 and older left
// it closed where the shell that set it up keeps new files to their owner. It may hold the
// key of a bucket by now: so it is opened to him, not to everybody.
func (c Cluster) readable() error {
	if !exists(ConfPath(c)) {
		return fmt.Errorf("pgBackRest's config %s is gone (dunvex db pitr enable writes it again, and dunvex db pitr disable turns the archive off)", ConfPath(c))
	}
	may := func() error { return AsPostgres("test", "-r", ConfPath(c)).Run() }
	if may() == nil {
		return nil
	}
	exec.Command("chgrp", "postgres", ConfPath(c)).Run()
	os.Chmod(ConfDir, 0o755)
	os.Chmod(ConfPath(c), 0o640)
	if err := may(); err != nil {
		return fmt.Errorf("PostgreSQL's user cannot read %s", ConfPath(c))
	}
	return nil
}

// mend has PostgreSQL's user reach what pgBackRest needs: its config, and the repository, where
// a pgBackRest that root has called leaves files of root's.
func (c Cluster) mend() error {
	for _, dir := range []string{RepoPath(c), LogDir + c.suffix()} {
		if exists(dir) {
			chown(dir)
		}
	}
	return c.readable()
}

// stanza has pgBackRest take the database into its archive.
func (c Cluster) stanza() error {
	out, err := c.pgbackrest("stanza-create")
	if err != nil && strings.Contains(string(out), "[028]") {
		// The archive there is that of another database: PostgreSQL was set up anew, or has a
		// new version. pgBackRest drops the old backups as new ones come.
		if !c.own() {
			return fmt.Errorf("%w. The archive there belongs to another database. When another server still uses it, give this one a folder of its own (repo1-path in %s); when it is an earlier one of this server, take it over: sudo -u postgres pgbackrest --config=%s --stanza=%s stanza-upgrade",
				err, ConfPath(c), ConfPath(c), Stanza)
		}
		out, err = c.pgbackrest("stanza-upgrade")
	}
	if err != nil && !strings.Contains(string(out), "already exists") {
		return err
	}
	return nil
}

// own says whether the archive is in the folder of this server that Dunvex gave it. One in another place,
// such as a bucket, may be that of another server, which somebody took the config from.
func (c Cluster) own() bool {
	conf, _ := os.ReadFile(ConfPath(c))
	return c.repo() == RepoPath(c) && !regexp.MustCompile(`(?m)^\s*repo([2-9]|\d\d)`).Match(conf)
}

// kept says whether there is a good backup, for which the WAL is worth keeping.
func (c Cluster) kept() bool {
	info, err := c.PITRInfo()
	return err != nil || info.From > 0 // nobody can tell: then rather too much of it
}

// waits is the WAL that waits for its archiving: how much, and since when.
func (c Cluster) waits() (segments int, size int64, since time.Time) {
	dir := filepath.Join(c.Data, "pg_wal")
	ready, _ := filepath.Glob(filepath.Join(dir, "archive_status", strings.Repeat("?", 24)+".ready"))
	for _, f := range ready {
		at, gone := os.Stat(f)
		seg, err := os.Stat(filepath.Join(dir, strings.TrimSuffix(filepath.Base(f), ".ready")))
		if gone != nil || err != nil {
			continue
		}
		segments, size = segments+1, size+seg.Size()
		if t := at.ModTime(); since.IsZero() || t.Before(since) {
			since = t
		}
	}
	return segments, size, since
}

// drained waits until the archive has all the WAL that waits, as long as that goes on.
// PostgreSQL tries again within a minute where it has failed.
func (c Cluster) drained() bool {
	least, _, _ := c.waits()
	for left := 90; least > 0 && left > 0; left-- {
		time.Sleep(pace)
		if n, _, _ := c.waits(); n < least {
			least, left = n, 90
		}
	}
	return least == 0
}

// start turns archiving on, checks that the WAL arrives, and takes the backup that a restore
// starts from. Where PostgreSQL did not archive until now it has to start again for that: only
// with restarts. When something fails, PostgreSQL keeps no WAL for the archive, unless it
// archived until now, for backups that are there, or another pgBackRest is at work.
func (c *Cluster) start(out io.Writer, restarts bool) (err error) {
	on, kept, told := c.archives(), exists(ConfPath(*c)), false
	defer func() {
		if err != nil && !atWork(err) && !(on && kept) && (told || c.archives()) {
			c.letGo()
		}
	}()
	if err := c.readable(); err != nil {
		return err
	}
	kept = c.kept()
	if err := c.stanza(); err != nil {
		return err
	}
	kept = kept && c.kept() // the archive may have been that of another database until now
	if on && !kept {
		c.letGo() // no restore needs it, and the check would wait behind it
	}
	told = true
	restart, err := c.archiving()
	if err != nil {
		return fmt.Errorf("WAL archiving: %w", err)
	}
	if restart && !restarts {
		return errors.New("PostgreSQL has to start again for it, and dunvex db pitr enable does that")
	}
	if restart {
		fmt.Fprintf(out, "  restarting PostgreSQL %s for WAL archiving ...\n", c)
		if err := c.Ctl("restart"); err != nil {
			return err
		}
		if err := c.WaitReady(false, time.Minute); err != nil {
			return err
		}
	}
	c.drained()
	if err := c.CheckArchive(); err != nil {
		return err
	}
	if on && kept {
		return nil
	}
	if !kept {
		fmt.Fprintln(out, "  the first full backup ...")
	}
	return c.Backup("diff") // where there is no full one, pgBackRest takes that
}

// letGo has PostgreSQL keep no WAL for the archive any more, until start: the database loses
// nothing by that, and the archive what waited for it.
func (c Cluster) letGo() error {
	if err := c.PSQL("postgres", alterSystem("archive_command", paused)+"SELECT pg_reload_conf();\n"); err != nil {
		return err
	}
	if !c.drained() {
		return errors.New("PostgreSQL does not let go of the WAL that waits: its log says why")
	}
	return c.PSQL("postgres", "CHECKPOINT;\n") // that clears it away
}

// off ends the archiving. PostgreSQL turns archive_mode off at its next start: until then a
// command that keeps nothing.
func (c Cluster) off() error {
	if err := c.PSQL("postgres", alterSystem("archive_command", "/bin/true", "archive_mode", "off")+
		"ALTER SYSTEM RESET archive_timeout;\nSELECT pg_reload_conf();\n"); err != nil {
		return fmt.Errorf("WAL archiving: %w", err)
	}
	return nil
}

// push gives the archive the segment that has waited longest, as PostgreSQL does, and has
// PostgreSQL go on. What it says is why the archive does not work: PostgreSQL has that in its
// log only.
func (c Cluster) push() error {
	dir := filepath.Join(c.Data, "pg_wal")
	ready, _ := filepath.Glob(filepath.Join(dir, "archive_status", strings.Repeat("?", 24)+".ready"))
	if len(ready) == 0 {
		return nil
	}
	oldest := slices.Min(ready)
	if _, err := c.pgbackrest("archive-push", filepath.Join(dir, strings.TrimSuffix(filepath.Base(oldest), ".ready"))); err != nil {
		return err
	}
	c.PSQL("postgres", "SELECT pg_reload_conf();\n") // that wakes it up: after a failure it waits for a minute
	for range 90 {
		if !exists(oldest) {
			return nil
		}
		time.Sleep(pace)
	}
	return errors.New("PostgreSQL does not go on with it: its log says why")
}

// Archive is how the archiving of the WAL goes.
type Archive struct {
	State string    // "on", "fails" (PostgreSQL keeps the WAL), "paused" (it does not), "off" (it was set up, but PostgreSQL does not archive), "others" (nor for it, but in a way that somebody else has set up), or "": there is none
	Since time.Time // when it stopped working
	Why   string    // and what pgBackRest says about it
	Waits int64     // how much WAL PostgreSQL keeps for it
	Free  int64     // the room on that disk
	Begun bool      // it has just begun, with a new backup: a restore does not reach the changes right before that
}

// Watch looks after the archive. This is what it knows from one look to the next.
type Watch struct {
	last  Archive
	tried time.Time // to make it work again
}

const (
	late  = 3 * ArchiveTimeout // WAL that waits for longer does not get into the archive
	again = time.Hour          // between two tries
	spare = 1 << 30            // for a new backup, beside the size of the databases: five hours of WAL
)

// Look says how the archiving goes, and has it go on where it can. As long as there is room,
// the WAL that waits stays: when the cause is gone, nothing is missing. Before the disk is
// full PostgreSQL lets go of it: the database loses nothing then, but a restore to a moment
// does not reach the changes since, until the archive begins again with a new backup. (Where there
// is no backup that needs it, it goes at once.)
func (w *Watch) Look(c Cluster, now time.Time) Archive {
	if a, ok := w.look(c, now); ok { // else PostgreSQL does not answer, which says nothing about its archive
		w.last = a
	}
	return w.last
}

// Archive says how the archiving goes, and does nothing about it.
func (c Cluster) Archive(now time.Time) Archive {
	a, _, _ := c.archive(now)
	return a
}

// archive is Archive, and whether the WAL that waits is about to fill the disk (ok: PostgreSQL
// answers).
func (c Cluster) archive(now time.Time) (a Archive, full, ok bool) {
	says, err := c.Query("postgres", "SELECT pg_is_in_recovery(), extract(epoch FROM pg_postmaster_start_time())::bigint, "+
		"coalesce(extract(epoch FROM last_archived_time)::bigint, 0), current_setting('archive_command') FROM pg_stat_archiver")
	f := strings.SplitN(says, "|", 4)
	if err != nil || len(f) < 4 {
		return a, false, false
	}
	free, known := freeRoom(filepath.Join(c.Data, "pg_wal"))
	switch {
	case f[0] == "t": // it follows another server, which has an archive of its own
		return a, false, true
	case f[3] == paused:
		return Archive{State: "paused", Free: free}, false, true
	case !c.ours(f[3]):
		if c.configured() {
			if a.State = "off"; c.anothers() {
				a.State = "others"
			}
		}
		return a, false, true
	}
	long := func(epoch string) bool {
		n, _ := strconv.ParseInt(epoch, 10, 64)
		return now.Sub(time.Unix(n, 0)) > late
	}
	n, size, since := c.waits()
	a = Archive{State: "on", Waits: size, Free: free}
	stopped := n > 0 && now.Sub(since) > late && long(f[1]) && long(f[2])
	if stopped {
		a.State, a.Since = "fails", since
	}
	// the WAL has taken a fifth of the room there was, or a third where it is still being archived
	return a, known && (size > free/2 || stopped && size > free/4), true
}

func (w *Watch) look(c Cluster, now time.Time) (a Archive, ok bool) {
	a, full, ok := c.archive(now)
	switch {
	case !ok, a.State == "", a.State == "off", a.State == "others", a.State == "on" && !full:
		return a, ok
	case a.State == "paused":
		return w.resume(c, now, a.Free), true
	}
	a.Why = w.last.Why
	if w.last.State == "fails" && !full && now.Sub(w.tried) < again {
		return a, true
	}
	w.tried = now
	err := c.mend()
	if err == nil && c.kept() {
		err = c.stanza()
	}
	if !c.kept() { // no backup needs what waits: it goes, and the archive begins from here, if there is room
		if err = c.letGo(); err == nil {
			a.Free, _ = freeRoom(filepath.Join(c.Data, "pg_wal"))
			w.tried = time.Time{}
			return w.resume(c, now, a.Free), true
		}
	} else {
		if err == nil || atWork(err) {
			err = c.push()
		}
		if err == nil && full && !c.drained() {
			err = errors.New("the WAL comes faster than the archive takes it")
		}
		if err != nil && full {
			err = errors.Join(err, c.letGo())
		}
	}
	_, a.Waits, _ = c.waits()
	if err == nil {
		a.State, a.Since, a.Why = "on", time.Time{}, ""
		return a, true
	}
	a.State, a.Why = "fails", err.Error()
	if c.Paused() {
		a.State = "paused"
	}
	return a, true
}

// resume tries once an hour whether the archive works again.
func (w *Watch) resume(c Cluster, now time.Time, free int64) Archive {
	a := w.last
	a.State, a.Waits, a.Free, a.Begun = "paused", 0, free, false
	if a.Since.IsZero() {
		a.Since = now
	}
	if now.Sub(w.tried) < again {
		return a
	}
	w.tried = now
	if why := c.noRoom(); why != "" {
		a.Why = why
		return a
	}
	switch err := c.start(io.Discard, false); {
	case err == nil:
		return Archive{State: "on", Free: free, Begun: true}
	case atWork(err):
		w.tried = time.Time{} // it is worth another try soon
		a.Why = cmp.Or(a.Why, err.Error())
	default:
		a.Why = err.Error()
	}
	return a
}

// noRoom is why there is no room for a new backup ("": there is, or nobody can tell). It lies on
// the disk of the repository, and PostgreSQL's own disk needs some to spare.
func (c Cluster) noRoom() string {
	lack := func(dir string, need int64) string {
		free, ok := freeRoom(dir)
		if !ok || free >= need {
			return ""
		}
		return fmt.Sprintf("the disk of %s has no room for a new backup: %s is free, and it takes %s", dir, util.HumanBytes(free), util.HumanBytes(need))
	}
	why := lack(filepath.Join(c.Data, "pg_wal"), spare)
	if dir := c.repo(); why == "" && dir != "" {
		why = lack(dir, c.takes()+spare)
	}
	return why
}

// repo is the folder that pgBackRest keeps the backups in ("": none on this server). The owner may
// have given it another one, a bucket or another server.
func (c Cluster) repo() string {
	conf, _ := os.ReadFile(ConfPath(c))
	says := func(option string) string {
		m := regexp.MustCompile(`(?m)^\s*` + option + `\s*=\s*(.*?)\s*$`).FindSubmatch(conf)
		if m == nil {
			return ""
		}
		return string(m[1])
	}
	if kind := says("repo1-type"); kind != "" && kind != "posix" && kind != "cifs" || says("repo1-host") != "" {
		return ""
	}
	dir := cmp.Or(says("repo1-path"), RepoPath(c))
	for !exists(dir) && dir != filepath.Dir(dir) {
		dir = filepath.Dir(dir)
	}
	return dir
}

// takes is how much room a new backup needs at most: as much as the last full one, and where
// there is none as much as the databases.
func (c Cluster) takes() (size int64) {
	info, _ := c.PITRInfo()
	for _, b := range info.Backups {
		size = max(size, b.Repo)
	}
	if size == 0 {
		all, _ := c.Query("postgres", "SELECT sum(pg_database_size(oid))::bigint FROM pg_database")
		size, _ = strconv.ParseInt(all, 10, 64)
	}
	return size
}

// atWork says whether pgBackRest did not begin since another one is at work.
func atWork(err error) bool { return err != nil && strings.Contains(err.Error(), "[050]") }
