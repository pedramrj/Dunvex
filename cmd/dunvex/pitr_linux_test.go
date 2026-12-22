package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/backup"
	"github.com/pedramrj/dunvex/internal/pglocal"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/store"
)

// momentServer is a panel whose PostgreSQL runs on the same server, as a restore
// to a moment sees it: stand-ins for systemd, for the commands of PostgreSQL's
// clusters and for pgBackRest, which leave the cluster's files as the real ones
// do. pgBackRest takes pg_control away first and puts it back last, PostgreSQL
// does not start without it, and recovery.signal is there until the WAL is
// replayed. (The panel's own database is the tests' one: it answers all the time.)
type momentServer struct {
	t    *testing.T
	home string // the panel's folder
	dir  string // the server's files: data/, online, active (the service), did
	st   *store.Store
	to   int64 // the moment
}

// The stand-ins, in sh. `at x` runs what a test put into at-x, once (always-x:
// each time): there it cuts them off, or has them fail.
var momentTools = map[string]string{
	"systemctl": `[ "$2" = dunvex ] || exit 0
case "$1" in
is-active) [ -e $S/active ] && echo active || { echo inactive; exit 3; } ;;
show) echo DUNVEX_HOME=$H ;;
stop) did stop; rm -f $S/active ;;
start) did start; touch $S/active ;;
esac`,
	"pg_lsclusters": `[ -e $S/online ] && is=online || is=down
echo "17 main $PORT $is postgres $S/data $S/log"`,
	"pg_ctlcluster": `did pg "$3"
case "$3" in
start) [ -e $S/data/global/pg_control ] || { echo 'could not open file "global/pg_control"' >&2; exit 1; }
	touch $S/online
	at start
	[ ! -e $S/online ] || rm -f $S/data/recovery.signal ;;
stop) rm -f $S/online ;;
esac`,
	"runuser": `shift 3; exec "$@"`,
	"psql": `q=$(cat)
[ -e $S/online ] || { echo 'connection refused' >&2; exit 2; }
case "$q" in
*pg_is_in_recovery*) [ -e $S/data/recovery.signal ] && echo t || echo f ;;
*'RESET recovery_target_time'*) : >$S/data/postgresql.auto.conf ;;
esac`,
	"pgbackrest": `type= target=
for a; do case "$a" in --type=*) type=${a#*=} ;; --target=*) target=${a#*=} ;; esac; done
case "$a" in
info) echo '[{"backup":[{"label":"20261201-000000F","type":"full","timestamp":{"start":'$BACKUP',"stop":'$BACKUP'}}],"status":{"code":0,"message":"ok"}}]' ;;
check) did check; [ -e $S/online ] || exit 56; at check ;;
backup) did backup $type; at backup ;;
restore) [ ! -e $S/online ] || { echo 'ERROR: [038]: unable to restore while PostgreSQL is running' >&2; exit 38; }
	exec 8>$S/restoring; flock -n 8 || { echo 'ERROR: [050]: unable to acquire lock on file' >&2; exit 50; }
	did restore $type $target
	at begin
	rm -f $S/data/global/pg_control
	at restore
	echo "restore_command = 'x'" >$S/data/postgresql.auto.conf
	[ $type != time ] || echo "recovery_target_time = '$target'" >>$S/data/postgresql.auto.conf
	touch $S/data/recovery.signal $S/data/global/pg_control ;;
esac`,
}

func newMomentServer(t *testing.T) *momentServer {
	t.Helper()
	home, st := workingPanel(t)
	if err := st.CheckTools(); err != nil {
		t.Skip("no pg_dump / pg_restore here (embedded PostgreSQL has none): ", err)
	}
	db, err := url.Parse(os.Getenv("DUNVEX_DB"))
	if err != nil {
		t.Fatal(err)
	}
	m := &momentServer{t: t, home: home, dir: t.TempDir(), st: st, to: time.Now().Unix() - 60}
	head := fmt.Sprintf(`#!/bin/sh
S=%s H=%s PORT=%s BACKUP=%d
did() { echo "$*" >>$S/did; }
at() { if [ -e $S/always-$1 ]; then . $S/always-$1; elif [ -e $S/at-$1 ]; then mv $S/at-$1 $S/was-$1; . $S/was-$1; fi; }
`, m.dir, home, db.Port(), time.Now().Unix()-3600)
	for _, d := range []string{"bin", "data/global"} {
		os.MkdirAll(filepath.Join(m.dir, d), 0o755)
	}
	for name, body := range momentTools {
		os.WriteFile(filepath.Join(m.dir, "bin", name), []byte(head+body+"\n"), 0o755)
	}
	for _, f := range []string{"online", "active", "did", "data/global/pg_control", "data/postgresql.auto.conf", "pgbackrest.conf"} {
		m.put(f, "")
	}
	os.WriteFile(extrasMark(home), nil, 0o600) // set up long ago
	t.Setenv("PATH", filepath.Join(m.dir, "bin")+":"+os.Getenv("PATH"))
	asRootWith(t, m.dir)
	return m
}

// asRootWith is a root process with the stand-ins' pgBackRest config.
func asRootWith(t *testing.T, conf string) {
	root, dir := pglocal.Root, pglocal.ConfDir
	pglocal.Root, pglocal.ConfDir = func() bool { return true }, conf
	t.Cleanup(func() { pglocal.Root, pglocal.ConfDir = root, dir })
}

func (m *momentServer) put(file, content string) {
	m.t.Helper()
	if err := os.WriteFile(filepath.Join(m.dir, file), []byte(content), 0o644); err != nil {
		m.t.Fatal(err)
	}
}

func (m *momentServer) is(file string) bool {
	_, err := os.Stat(filepath.Join(m.dir, file))
	return err == nil
}

// did is what was done on the server, in order (and forgets it).
func (m *momentServer) did() string {
	b, _ := os.ReadFile(filepath.Join(m.dir, "did"))
	m.put("did", "")
	return strings.ReplaceAll(strings.TrimSpace(string(b)), time.Unix(m.to, 0).UTC().Format(" 2006-01-02 15:04:05-07"), "")
}

// TestMomentRestoreProcess is `dunvex db pitr restore`, or the start of the
// service, in a process of its own (see run): the tests below cut it off.
func TestMomentRestoreProcess(t *testing.T) {
	what, home := os.Getenv("DUNVEX_TEST_MOMENT"), os.Getenv("DUNVEX_TEST_MOMENT_HOME")
	if what == "" {
		t.Skip("run by the tests below")
	}
	asRootWith(t, os.Getenv("DUNVEX_TEST_MOMENT_CONF"))
	if what != "service" {
		if err := pitrRestore(home, what, true); err != nil {
			t.Fatal(err)
		}
		return
	}
	st, err := openService(home)
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
}

// run is the command to the moment, or with "service" the start of the service.
// It leads a process group of its own, as in a terminal: what the terminal sends
// goes to all of the group.
func (m *momentServer) run(what string) (string, error) {
	if what == "command" {
		what = strconv.FormatInt(m.to, 10)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestMomentRestoreProcess$")
	cmd.Env = append(os.Environ(), "DUNVEX_TEST_POSTGRES="+pgtest.Server(), "DUNVEX_TEST_MOMENT="+what, "DUNVEX_TEST_MOMENT_HOME="+m.home, "DUNVEX_TEST_MOMENT_CONF="+m.dir)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// ended checks that the server came through: PostgreSQL has its files and runs,
// nothing waits for a later start, and the panel says how it went (an error that
// holds failed, or none).
func (m *momentServer) ended(failed string) {
	m.t.Helper()
	if !m.is("data/global/pg_control") || m.is("data/recovery.signal") || !m.is("online") {
		m.t.Errorf("PostgreSQL: pg_control %v, recovery.signal %v, online %v", m.is("data/global/pg_control"), m.is("data/recovery.signal"), m.is("online"))
	}
	if b, err := os.ReadFile(pglocal.PendingFile(m.home)); err == nil {
		m.t.Errorf("still waiting: %s", b)
	}
	if b, _ := os.ReadFile(filepath.Join(m.dir, "data/postgresql.auto.conf")); len(b) > 0 {
		m.t.Errorf("the settings of the recovery stay: %s", b)
	}
	var how pitrResult
	json.Unmarshal([]byte(m.st.GetSetting(keyPITRLast, "")), &how)
	if how.Target != m.to || how.At == 0 || (how.Error == "") != (failed == "") || !strings.Contains(how.Error, failed) {
		m.t.Errorf("the panel says %+v, want the error %q", how, failed)
	}
}

const wholeMomentRestore = "check\npg stop\nrestore time\npg start\nbackup diff"

// Losing the SSH connection, or Ctrl+C, must not end a restore to a moment half
// way: PostgreSQL has no files to start with then, and the service is stopped.
func TestAMomentRestoreOutlivesItsTerminal(t *testing.T) {
	m := newMomentServer(t)
	m.put("at-restore", "kill -HUP -$PPID; kill -INT -$PPID; sleep 0.3\n")
	out, err := m.run("command")
	if err != nil {
		t.Errorf("the command: %v\n%s", err, out)
	}
	if did := m.did(); did != "stop\n"+wholeMomentRestore+"\nstart" {
		t.Errorf("done:\n%s", did)
	}
	m.ended("")
	if !m.is("active") {
		t.Error("the service is stopped")
	}
}

// What nothing can catch (kill -9, the power goes, systemd stops the service in
// the middle of the page's restore) is finished by whoever comes next: a start of
// the service, or the same command, which also starts the service again that the
// first one had stopped.
func TestAMomentRestoreThatIsCutOffIsFinished(t *testing.T) {
	both := "kill -KILL $PPID; kill -KILL $$\n"
	for _, c := range []struct {
		name, first string // the one that is cut off
		at, cut     string // where, and how
		next        string // who comes next
		did         string // what that one does
	}{
		{"the power goes, then the service starts", "command", "at-restore", both, "service", "restore time\npg start\nbackup diff"},
		{"the power goes, then the same command", "command", "at-restore", both, "command", "restore time\npg start\nbackup diff\nstart"},
		{"the service is stopped in the page's restore", "service", "at-restore", both, "service", "restore time\npg start\nbackup diff"},
		{"the page's restore, then the command", "service", "at-restore", both, "command", "stop\nrestore time\npg start\nbackup diff\nstart"},
		{"kill -9, and pgBackRest goes on by itself", "command", "at-restore", "kill -KILL $PPID; sleep 1\n", "service", "pg start\nbackup diff"},
		{"before PostgreSQL stops", "command", "at-check", both, "command", wholeMomentRestore + "\nstart"},
		{"while PostgreSQL replays the WAL", "command", "at-start", "kill -KILL $PPID\n", "command", "pg start\nbackup diff\nstart"},
		{"in the backup after it", "service", "at-backup", both, "service", "pg start\nbackup diff"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newMomentServer(t)
			m.put(c.at, c.cut)
			if c.first == "service" {
				os.WriteFile(pglocal.PendingFile(m.home), []byte(strconv.FormatInt(m.to, 10)), 0o600)
			}
			if out, err := m.run(c.first); err == nil || !strings.Contains(err.Error(), "killed") {
				t.Fatalf("the first one: %v\n%s", err, out)
			}
			m.did()
			if out, err := m.run(c.next); err != nil {
				t.Errorf("the next one: %v\n%s", err, out)
			}
			if did := m.did(); did != c.did {
				t.Errorf("the next one did:\n%s\nwant:\n%s", did, c.did)
			}
			m.ended("")
			if c.next == "command" && !m.is("active") {
				t.Error("the service is stopped")
			}
			if copies, _ := filepath.Glob(filepath.Join(m.home, "backups", "before-restore-pitr-*.dump")); len(copies) != 1 {
				t.Errorf("copies of the database from before: %v", copies)
			}
		})
	}
}

// A restore that fails half way is undone, from the same archive: the panel comes
// back as it was, and says why.
func TestAMomentRestoreThatFailsIsUndone(t *testing.T) {
	undone := "\npg stop\nrestore time\nrestore default\npg start"
	for _, c := range []struct{ name, at, does, did, says string }{
		{"pgBackRest fails half way", "at-restore", "echo 'ERROR: [082]: No space left on device' >&2; exit 82\n", undone, "No space left on device"},
		{"the WAL does not reach the moment", "at-start", "rm -f $S/online\n", "\npg stop\nrestore time\npg start\nrestore default\npg start", "replay"},
		{"pgBackRest does not begin", "at-begin", "echo 'ERROR: [050]: unable to acquire lock' >&2; exit 50\n", "\npg stop\nrestore time\npg start", "unable to acquire lock"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newMomentServer(t)
			m.put(c.at, c.does)
			out, err := m.run("command")
			if err == nil || !strings.Contains(out, c.says) {
				t.Errorf("the command: %v\n%s", err, out)
			}
			if did := m.did(); did != "stop\ncheck"+c.did+"\nstart" {
				t.Errorf("done:\n%s", did)
			}
			m.ended(c.says)
		})
	}
}

// Where not even that works (the disk stays full), the restore waits for the
// next start, or the next command.
func TestAMomentRestoreThatCannotBeUndoneWaits(t *testing.T) {
	for _, next := range []string{"service", "command"} {
		m := newMomentServer(t)
		m.put("always-restore", "echo 'ERROR: [082]: No space left on device' >&2; exit 82\n")
		if out, err := m.run("command"); err == nil || !strings.Contains(out, "No space left on device") {
			t.Errorf("the command: %v\n%s", err, out)
		}
		if _, err := os.Stat(pglocal.PendingFile(m.home)); err != nil || !m.is("active") {
			t.Errorf("nothing waits (%v), or the service is stopped", err)
		}
		os.Remove(filepath.Join(m.dir, "always-restore"))
		if out, err := m.run(next); err != nil {
			t.Errorf("the next one: %v\n%s", err, out)
		}
		m.ended("")
	}
}

// One that is cut off each time (it takes the server down, say) is not begun for
// ever: after three times the database goes back to what it was.
func TestAMomentRestoreIsNotBegunForEver(t *testing.T) {
	m := newMomentServer(t)
	os.WriteFile(pglocal.PendingFile(m.home), []byte(strconv.FormatInt(m.to, 10)), 0o600)
	m.put("always-restore", "kill -KILL $PPID; kill -KILL $$\n")
	for i := range 3 {
		if out, err := m.run("service"); err == nil {
			t.Fatalf("start %d was not cut off:\n%s", i+1, out)
		}
	}
	os.Remove(filepath.Join(m.dir, "always-restore"))
	m.did()
	if out, err := m.run("service"); err != nil {
		t.Errorf("the start after them: %v\n%s", err, out)
	}
	if did := m.did(); did != "restore default\npg start" {
		t.Errorf("done:\n%s", did)
	}
	m.ended("cut off 3 times")
}

// One that was not cut off, but failed each time, says why when it is given up.
func TestAMomentRestoreThatKeepsFailingSaysWhy(t *testing.T) {
	m := newMomentServer(t)
	m.put("always-restore", "echo 'ERROR: [082]: No space left on device' >&2; exit 82\n")
	if out, err := m.run("command"); err == nil {
		t.Fatalf("the command:\n%s", out)
	}
	os.Remove(filepath.Join(m.dir, "always-restore"))
	p := pglocal.ReadPending(m.home)
	if p == nil {
		t.Fatal("nothing waits")
	}
	p.Tries = pglocal.MaxTries
	p.Save(m.home)
	m.did()
	if out, err := m.run("service"); err != nil {
		t.Errorf("the start after them: %v\n%s", err, out)
	}
	if did := m.did(); did != "restore default\npg start" {
		t.Errorf("done:\n%s", did)
	}
	m.ended("No space left on device")
}

// Only the service goes on with a restore that waits, as for a backup: another
// command (the SSH menu opening) would work under the panel. One that the panel
// of an older version asked for is the moment alone.
func TestOnlyThePanelDoesAWaitingMomentRestore(t *testing.T) {
	m := newMomentServer(t)
	os.WriteFile(pglocal.PendingFile(m.home), []byte(strconv.FormatInt(m.to, 10)), 0o600)
	st, err := openStore(m.home)
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
	if did := m.did(); did != "" {
		t.Errorf("a command did:\n%s", did)
	}
	if out, err := m.run("service"); err != nil {
		t.Errorf("the service: %v\n%s", err, out)
	}
	if did := m.did(); did != wholeMomentRestore {
		t.Errorf("the service did:\n%s", did)
	}
	m.ended("")
}

// Of two restores asked for, the last one counts: a backup that is restored after
// a restore to a moment was cut off is not undone by it at the next start.
func TestDBRestoreReplacesAWaitingMomentRestore(t *testing.T) {
	m := newMomentServer(t)
	os.WriteFile(pglocal.PendingFile(m.home), []byte(strconv.FormatInt(m.to, 10)), 0o600)
	if err := dbRestore(m.home, oldDatabase(t, theirs...)); err != nil {
		t.Fatal(err)
	}
	m.did()
	st, err := openService(m.home)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if did := m.did(); did != "" || !has(st, "theirs") {
		t.Errorf("the next start did:\n%s", did)
	}
}

// And the other way round: a backup that waits for the service's next start would
// come over the moment that is asked for after it.
func TestNoMomentRestoreUnderAWaitingBackup(t *testing.T) {
	m := newMomentServer(t)
	data, err := os.ReadFile(oldDatabase(t, theirs...))
	if err == nil {
		err = backup.Stage(m.home, data, "monday.db", "")
	}
	if err != nil {
		t.Fatal(err)
	}
	err = pitrRestore(m.home, strconv.FormatInt(m.to, 10), true)
	if did := m.did(); did != "" || err == nil || !strings.Contains(err.Error(), "a restore of a backup is at work") {
		t.Errorf("%v; done:\n%s", err, did)
	}
}
