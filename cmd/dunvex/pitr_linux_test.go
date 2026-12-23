package main

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	"github.com/pedramrj/dunvex/internal/util"
)

// momentServer is a panel whose PostgreSQL runs on the same server, as a restore
// to a moment sees it: stand-ins for systemd, for the commands of PostgreSQL's
// clusters and for pgBackRest, which leave the cluster's files as the real ones
// do. pgBackRest takes pg_control away first and puts it back last, PostgreSQL
// does not start without it, and recovery.signal is there until the WAL is
// replayed. The checkpoint after that begins a new timeline: pg_control holds its
// number here. (The panel's own database is the tests' one: it answers all the time.)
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
start) rm -f $S/data/postmaster.pid
	case "$(cat $S/data/global/pg_control)" in ''|*[!0-9]*) echo 'incorrect checksum in control file' >&2; exit 1 ;; esac
	touch $S/online
	at start
	[ -e $S/online ] && [ -e $S/data/recovery.signal ] || exit 0
	n=$(($(cat $S/newest)+1)) wal=$S/repo/archive/dunvex/17-1
	echo $n >$S/newest
	mkdir -p $wal; printf '1\t0/7000000\tbefore\n' >$wal/0000000$n.history
	rm $S/data/recovery.signal
	at last
	echo $n >$S/data/global/pg_control
	at ended ;;
stop) at stop; rm -f $S/online ;;
esac`,
	"runuser": `shift 3; exec "$@"`,
	"psql": `q=$(cat)
[ -e $S/online ] && [ ! -e $S/deaf ] || { echo 'connection refused' >&2; exit 2; }
case "$q" in
*pg_is_in_recovery*) [ -e $S/data/recovery.signal ] && echo t || echo f ;;
*pg_control_checkpoint*) cat $S/data/global/pg_control ;;
*'ALTER SYSTEM RESET'*) [ ! -e $S/full ] || { echo 'No space left on device' >&2; exit 1; }
	: >$S/left; while IFS= read -r l; do case "$q" in *"RESET ${l%% =*};"*) ;; *) echo "$l" >>$S/left ;; esac; done <$S/data/postgresql.auto.conf
	cat $S/left >$S/data/postgresql.auto.conf ;;
*max_wal_size*) [ ! -e $S/max_wal_size ] || cat $S/max_wal_size ;;
*pg_current_wal_lsn*) [ ! -e $S/lsn ] || cat $S/lsn ;;
*pg_last_xact_replay_timestamp*) [ ! -e $S/goes-on ] || echo t ;;
esac`,
	"pgbackrest": `type= target= set= line= option= cmd= path= more=
for a; do case "$a" in
--type=*) type=${a#*=} ;; --target=*) target=${a#*=} ;; --set=*) set=${a#*=} ;; --target-timeline=*) line=${a#*=} ;;
--recovery-option=recovery_target_timeline=*) line=${a##*=}; option=yes ;;
--recovery-option=*) more=${a#*=} ;;
--*) ;; *) [ -z "$cmd" ] && cmd=$a || path=$a ;; esac; done
case "$cmd" in
info) cat $S/info ;;
repo-ls) at ls
	printf '{".":{"type":"path"}'
	for f in $S/repo/$path/*; do
		if [ -d "$f" ]; then printf ',"%s":{"type":"path"}' "${f##*/}"
		elif [ -e "$f" ]; then printf ',"%s":{"type":"file","size":1,"time":%s}' "${f##*/}" "$(stat -c %Y "$f")"; fi
	done
	echo '}' ;;
repo-get) cat "$S/repo/$path" || exit 55 ;;
check) did check; [ -e $S/online ] && [ ! -e $S/deaf ] || exit 56; at check ;;
backup) did backup $type; at backup ;;
restore) [ $type != immediate ] || [ -n "$option" ] || { echo "ERROR: [031]: option 'target-timeline' not valid without option 'type' in ('default', 'lsn', 'name', 'standby', 'time', 'xid')" >&2; exit 31; }
	[ ! -e $S/online ] && [ ! -e $S/data/postmaster.pid ] || { echo 'ERROR: [038]: unable to restore while PostgreSQL is running' >&2; exit 38; }
	exec 8>$S/restoring; flock -n 8 || { echo 'ERROR: [050]: unable to acquire lock on file' >&2; exit 50; }
	did restore $type $target
	echo "$type $set $line" >>$S/way
	at begin
	rm -f $S/data/global/pg_control
	at restore
	echo "restore_command = 'x'" >$S/data/postgresql.auto.conf
	[ $type != time ] || echo "recovery_target_time = '$target'" >>$S/data/postgresql.auto.conf
	[ $type != immediate ] || echo "recovery_target = 'immediate'" >>$S/data/postgresql.auto.conf
	[ -z "$more" ] || echo "${more%%=*} = '${more#*=}'" >>$S/data/postgresql.auto.conf
	touch $S/data/recovery.signal; echo 1 >$S/data/global/pg_control ;; # the backup's timeline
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
S=%s H=%s PORT=%s
did() { echo "$*" >>$S/did; }
at() { if [ -e $S/always-$1 ]; then . $S/always-$1; elif [ -e $S/at-$1 ]; then mv $S/at-$1 $S/was-$1; . $S/was-$1; fi; }
`, m.dir, home, db.Port())
	for _, d := range []string{"bin", "data/global"} {
		os.MkdirAll(filepath.Join(m.dir, d), 0o755)
	}
	for name, body := range momentTools {
		os.WriteFile(filepath.Join(m.dir, "bin", name), []byte(head+body+"\n"), 0o755)
	}
	for _, f := range []string{"online", "active", "did", "data/postgresql.auto.conf", "pgbackrest.conf"} {
		m.put(f, "")
	}
	m.on(1)
	os.WriteFile(extrasMark(home), nil, 0o600) // set up long ago
	m.has(kept{"full", 3600, 1, 5})
	t.Setenv("PATH", filepath.Join(m.dir, "bin")+":"+os.Getenv("PATH"))
	asRootWith(t, m.dir)
	return m
}

// on says which timeline the database is on, the newest one there is.
func (m *momentServer) on(line int) {
	for _, f := range []string{"data/global/pg_control", "newest"} {
		m.put(f, strconv.Itoa(line))
	}
}

// kept is a backup in the repository: when it ended (seconds ago), on which
// timeline, and in which segment of the WAL.
type kept struct {
	label          string
	ago, line, seg int
}

// has says which backups there are.
func (m *momentServer) has(backups ...kept) {
	var list []string
	for _, b := range backups {
		at := time.Now().Unix() - int64(b.ago)
		list = append(list, fmt.Sprintf(`{"archive":{"start":"%08X00000000%08X"},"label":"%s","lsn":{"stop":"0/%X000148"},"timestamp":{"start":%d,"stop":%d},"type":"full"}`,
			b.line, b.seg, b.label, b.seg, at, at))
	}
	m.put("info", `[{"archive":[{"id":"17-1"}],"backup":[`+strings.Join(list, ",")+`],"status":{"code":0,"message":"ok"}}]`)
}

// archived puts a file into the archive, as it was put there that long ago.
func (m *momentServer) archived(file string, ago int, content string) {
	m.t.Helper()
	p := filepath.Join(m.dir, "repo/archive/dunvex/17-1", file)
	at := time.Now().Add(-time.Duration(ago) * time.Second)
	if err := errors.Join(os.MkdirAll(filepath.Dir(p), 0o755), os.WriteFile(p, []byte(content), 0o644), os.Chtimes(p, at, at)); err != nil {
		m.t.Fatal(err)
	}
}

// ways are the backup and the timeline of each restore of the files, in order
// (and forgets them).
func (m *momentServer) ways() string {
	defer os.Remove(filepath.Join(m.dir, "way"))
	return m.read("way")
}

// asRootWith is a root process with the stand-ins' pgBackRest config.
func asRootWith(t *testing.T, conf string) {
	root, dir, repo := pglocal.Root, pglocal.ConfDir, pglocal.RepoDir
	pglocal.Root, pglocal.ConfDir, pglocal.RepoDir = func() bool { return true }, conf, conf+"/repo"
	t.Cleanup(func() { pglocal.Root, pglocal.ConfDir, pglocal.RepoDir = root, dir, repo })
}

func (m *momentServer) put(file, content string) {
	m.t.Helper()
	if err := os.WriteFile(filepath.Join(m.dir, file), []byte(content), 0o644); err != nil {
		m.t.Fatal(err)
	}
}

func (m *momentServer) read(file string) string {
	b, _ := os.ReadFile(filepath.Join(m.dir, file))
	return strings.TrimSpace(string(b))
}

func (m *momentServer) is(file string) bool {
	_, err := os.Stat(filepath.Join(m.dir, file))
	return err == nil
}

// did is what was done on the server, in order (and forgets it).
func (m *momentServer) did() string {
	did := m.read("did")
	m.put("did", "")
	return strings.ReplaceAll(did, time.Unix(m.to, 0).UTC().Format(" 2006-01-02 15:04:05-07"), "")
}

// TestMomentRestoreProcess is `dunvex db pitr restore`, or the start of the
// service, in a process of its own (see run): the tests below cut it off.
func TestMomentRestoreProcess(t *testing.T) {
	what, home := os.Getenv("DUNVEX_TEST_MOMENT"), os.Getenv("DUNVEX_TEST_MOMENT_HOME")
	if what == "" {
		t.Skip("run by the tests below")
	}
	asRootWith(t, os.Getenv("DUNVEX_TEST_MOMENT_CONF"))
	again, lookFor = 300*time.Millisecond, 0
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
	out, err := m.command(what).CombinedOutput()
	return string(out), err
}

func (m *momentServer) command(what string) *exec.Cmd {
	if what == "command" {
		what = strconv.FormatInt(m.to, 10)
	}
	ctx, stop := context.WithTimeout(context.Background(), 3*time.Minute) // one that tries for ever ends too
	m.t.Cleanup(stop)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestMomentRestoreProcess$")
	cmd.Env = append(os.Environ(), "DUNVEX_TEST_POSTGRES="+pgtest.Server(), "DUNVEX_TEST_MOMENT="+what, "DUNVEX_TEST_MOMENT_HOME="+m.home, "DUNVEX_TEST_MOMENT_CONF="+m.dir)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = 5 * time.Second
	return cmd
}

// ended checks that the server came through: PostgreSQL has its files and runs,
// nothing waits for a later start, and the panel says how it went (an error that
// holds failed, or none).
func (m *momentServer) ended(failed string) {
	m.t.Helper()
	if !m.is("data/global/pg_control") || m.is("data/recovery.signal") || !m.is("online") {
		m.t.Errorf("PostgreSQL: pg_control %v, recovery.signal %v, online %v", m.is("data/global/pg_control"), m.is("data/recovery.signal"), m.is("online"))
	}
	if line, newest := m.read("data/global/pg_control"), m.read("newest"); line != newest {
		m.t.Errorf("the database is on timeline %s, and the newest is %s", line, newest)
	}
	if b, err := os.ReadFile(pglocal.PendingFile(m.home)); err == nil {
		m.t.Errorf("still waiting: %s", b)
	}
	if set := m.read("data/postgresql.auto.conf"); set != "" {
		m.t.Errorf("the settings of the recovery stay: %s", set)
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
		{"before PostgreSQL stops", "command", "at-check", both, "command", wholeMomentRestore + "\nstart"},
		{"while PostgreSQL replays the WAL", "command", "at-start", "kill -KILL $PPID\n", "command", "pg start\nbackup diff\nstart"},
		{"in the backup after it", "service", "at-backup", both, "service", ""}, // it is over by then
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

// PostgreSQL removes recovery.signal when it has replayed the WAL, and the checkpoint
// after that begins the new timeline. Where the server goes down between the two,
// PostgreSQL comes up on the timeline it followed, with all the WAL that lay there:
// the database is then neither what it was at the moment nor what it was before the
// restore, which begins again.
func TestAMomentRestoreThatIsCutOffInItsLastCheckpoint(t *testing.T) {
	const again = "pg stop\nrestore time\npg start\nbackup diff"
	for _, c := range []struct {
		name    string
		undid   bool   // an earlier restore went back already: this one follows an older timeline
		between string // what happens before the next one
		next    string
		later   int64 // how much later the moment is that the next one goes to
		ways    string
	}{
		{"then the service starts", false, "", "service", 0, "time full current\ntime full current"},
		{"then the same command", false, "", "command", 0, "time full current\ntime full current"},
		{"then another moment", false, "", "command", 20, "time full current\ntime full current"},
		{"PostgreSQL's own service was first", false, "$S/bin/pg_ctlcluster 17 main start", "service", 0, "time full current\ntime full current"},
		{"after an earlier restore", true, "", "service", 0, "time daily current\ntime daily current"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newMomentServer(t)
			if c.undid {
				m.undid(kept{"daily", 2000, 1, 8}, kept{"after", 990, 2, 8})
				m.to = time.Now().Unix() - 1500
			}
			m.put("at-last", "rm -f $S/online; kill -KILL $PPID; kill -KILL $$\n")
			if out, err := m.run("command"); err == nil || !strings.Contains(err.Error(), "killed") {
				t.Fatalf("the first one: %v\n%s", err, out)
			}
			if c.between != "" {
				m.put("between", c.between)
				exec.Command("sh", "-c", "S="+m.dir+"; . $S/between").Run()
			}
			m.did()
			m.to += c.later
			if out, err := m.run(c.next); err != nil {
				t.Errorf("the next one: %v\n%s", err, out)
			}
			want := "pg start\n" + again
			if c.next == "command" {
				want += "\nstart"
			}
			if did := m.did(); did != want {
				t.Errorf("the next one did:\n%s\nwant:\n%s", did, want)
			}
			if ways := m.ways(); ways != c.ways {
				t.Errorf("the ways there:\n%s\nwant:\n%s", ways, c.ways)
			}
			m.ended("")
		})
	}
}

// The same where PostgreSQL alone goes down there (a full disk): the restore is
// undone, to the end of the timeline that the database was on, not of the one that
// was only begun. When it goes down after that checkpoint, all is done.
func TestPostgreSQLGoesDownAtTheEndOfAMomentRestore(t *testing.T) {
	for _, c := range []struct{ name, at, does, ways, failed string }{
		{"before its last checkpoint", "at-last", "rm -f $S/online; exit 0\n", "time full current\ndefault full current", "stopped while it replayed the WAL"},
		{"after it", "at-ended", "rm -f $S/online\n", "time full current", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newMomentServer(t)
			m.put(c.at, c.does)
			if out, err := m.run("command"); (err != nil) != (c.failed != "") {
				t.Errorf("%v\n%s", err, out)
			}
			if ways := m.ways(); ways != c.ways {
				t.Errorf("the ways:\n%s\nwant:\n%s", ways, c.ways)
			}
			m.ended(c.failed)
		})
	}
}

// A restore that waits since v1.46.0 says neither what leads back to the database from before it, nor
// where the last change on that was: it goes on from the files as that version did.
func TestAWaitingMomentRestoreOfAnOlderVersion(t *testing.T) {
	m := newMomentServer(t)
	m.put("at-start", "rm -f $S/online; kill -KILL $PPID; kill -KILL $$\n")
	if out, err := m.run("command"); err == nil {
		t.Fatalf("it was not cut off:\n%s", out)
	}
	p := pglocal.ReadPending(m.home)
	if p == nil || p.Safety == "" {
		t.Fatalf("waiting: %+v", p)
	}
	os.WriteFile(pglocal.PendingFile(m.home), []byte(fmt.Sprintf(`{"to":%d,"tries":1,"safety":%q,"line":1}`, p.To, p.Safety)), 0o600)
	m.did()
	if out, err := m.run("service"); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
	if did := m.did(); did != "pg start\nbackup diff" {
		t.Errorf("done:\n%s", did)
	}
	m.ended("")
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
	if err := dbRestore(m.home, oldDatabase(t, theirs...), false); err != nil {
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

// But not one that pgBackRest has begun: PostgreSQL may run with what is neither the
// moment nor what was there before, and its archive takes nothing from that one any
// more. The service brings that to its end first.
func TestNoDBRestoreIntoAnUnfinishedMoment(t *testing.T) {
	m := newMomentServer(t)
	m.put("at-last", "rm -f $S/online; kill -KILL $PPID; kill -KILL $$\n")
	if out, err := m.run("command"); err == nil {
		t.Fatalf("it was not cut off:\n%s", out)
	}
	m.put("online", "") // PostgreSQL's own service
	m.did()
	err := dbRestore(m.home, oldDatabase(t, theirs...), false)
	if err == nil || !strings.Contains(err.Error(), "is at work, or was cut off: the service goes on with it when it starts") {
		t.Errorf("%v", err)
	}
	if did := m.did(); did != "start" || pglocal.ReadPending(m.home) == nil {
		t.Errorf("done:\n%s", did)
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

// undid makes the server one whose database went back once already: 1000 seconds
// ago, to 3000 seconds ago. What it undid is on timeline 1, and the last of it was
// archived when PostgreSQL stopped. (The panel's database does not know: the note
// on that restore is gone when a backup from before it was restored since.)
func (m *momentServer) undid(backups ...kept) {
	m.has(append([]kept{{"full", 3600, 1, 5}}, backups...)...)
	m.archived("0000000100000000/000000010000000000000009-0a1b.zst", 1030, "")
	m.archived("0000000100000000/000000010000000000000009.00000028.backup", 900, "")
	m.archived("0000000200000000/000000020000000000000008-0a1b.zst", 5, "")
	m.archived("00000002.history", 1000, "1\t0/7000000\tbefore 2026-12-01 10:00:00+00\n")
	m.on(2)
}

// down is PostgreSQL gone down with damaged files (its control file holds what is
// given; "": there is none).
func (m *momentServer) down(control string) {
	os.Remove(filepath.Join(m.dir, "online"))
	m.put("data/global/pg_control", control)
	if control == "" {
		os.Remove(filepath.Join(m.dir, "data/global/pg_control"))
	}
	m.put("data/postmaster.pid", "4711\n")
}

// shut is a PostgreSQL that runs with damaged files and lets nobody in, until pgBackRest puts
// them back.
func (m *momentServer) shut() {
	m.t.Helper()
	db, err := sql.Open("pgx", pgtest.Server())
	if err != nil {
		m.t.Fatal(err)
	}
	m.t.Cleanup(func() { db.Close() })
	dsn, _ := url.Parse(m.st.DSN())
	let := func(in bool) error {
		_, err := db.Exec(fmt.Sprintf(`ALTER DATABASE "%s" ALLOW_CONNECTIONS %v`, strings.TrimPrefix(dsn.Path, "/"), in))
		return err
	}
	if err := let(false); err != nil {
		m.t.Fatal(err)
	}
	m.put("deaf", "")
	m.repairs(func() {
		os.Remove(filepath.Join(m.dir, "deaf"))
		let(true)
	})
}

// repairs has f run while pgBackRest puts the files back.
func (m *momentServer) repairs(f func()) {
	m.put("at-restore", "touch $S/now; until [ -e $S/repaired ]; do sleep 0.02; done\n")
	go func() {
		for !m.is("now") {
			time.Sleep(20 * time.Millisecond)
		}
		f()
		os.WriteFile(filepath.Join(m.dir, "repaired"), nil, 0o600)
	}()
}

// noted is what the panel says of the last restore, beside an error.
func (m *momentServer) noted() string {
	var how struct{ Note string }
	json.Unmarshal([]byte(m.st.GetSetting(keyPITRLast, "")), &how)
	return how.Note
}

// A damaged database is what a restore to a moment can repair: its archive is whole.
// pg_dump makes no copy of such a one, and where PostgreSQL does not start any more
// nothing is left to be archived. The restore goes on without, and says so.
func TestAMomentRestoreOfADamagedDatabase(t *testing.T) {
	const down = "restore time\npg start\nbackup diff"
	for _, c := range []struct {
		name   string
		damage func(m *momentServer)
		did    string
		note   string
	}{
		{"a page of a table", func(m *momentServer) {
			file, size := pgtest.Damage(m.t, m.st.DSN(), "events")
			m.put("at-restore", fmt.Sprintf("truncate -s %d '%s'\n", size, file))
		}, wholeMomentRestore, "the database is damaged: ERROR: invalid page"},
		{"it was damaged at that moment already", func(m *momentServer) { pgtest.Damage(m.t, m.st.DSN(), "events") },
			wholeMomentRestore, "choose an earlier moment: at this one too, the database is damaged"},
		{"its control file", func(m *momentServer) { m.down("damaged") }, "pg start\n" + down, "PostgreSQL does not start"},
		{"its control file is empty", func(m *momentServer) { m.down("\n") }, "pg start\n" + down, "PostgreSQL does not start"},
		{"its control file is gone", func(m *momentServer) { m.down("") }, down, "PostgreSQL does not start"},
	} {
		for _, what := range []string{"command", "service"} {
			t.Run(c.name+", "+what, func(t *testing.T) {
				m := newMomentServer(t)
				m.t = t
				c.damage(m)
				if what == "service" { // as the page asks for it
					(&pglocal.Pending{To: m.to}).Save(m.home)
				}
				out, err := m.run(what)
				if err != nil {
					t.Errorf("%v\n%s", err, out)
				}
				want := c.did
				if what == "command" {
					want = "stop\n" + want + "\nstart"
				}
				if did := m.did(); did != want {
					t.Errorf("done:\n%s\nwant:\n%s", did, want)
				}
				if copies, _ := filepath.Glob(filepath.Join(m.home, "backups", "*")); len(copies) != 0 {
					t.Errorf("copies of a damaged database: %v", copies)
				}
				m.ended("")
				if note := m.noted(); !strings.Contains(note, c.note) || !strings.Contains(out, c.note) {
					t.Errorf("the panel says %q, the command:\n%s\nwant %q", note, out, c.note)
				}
			})
		}
	}
}

// PostgreSQL may run with damaged files and still let nobody in: one of its own is gone, and
// it crashes over and over. Then nothing can be copied or archived either, and it must end
// for the restore: it does not stop when it is asked to.
func TestAMomentRestoreOfADatabaseThatLetsNobodyIn(t *testing.T) {
	m := newMomentServer(t)
	m.put("postgres", "#!/bin/sh\nwhile :; do sleep 0.1; done\n")
	os.Chmod(filepath.Join(m.dir, "postgres"), 0o755)
	server := exec.Command(filepath.Join(m.dir, "postgres"))
	server.Dir = filepath.Join(m.dir, "data")
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	go server.Wait()
	defer server.Process.Kill()
	m.put("data/postmaster.pid", fmt.Sprintf("%d\n%s\n", server.Process.Pid, server.Dir))
	m.put("at-stop", "[ ! -e /proc/$(head -1 $S/data/postmaster.pid)/cwd ] || { echo 'server does not shut down' >&2; exit 1; }\nrm $S/data/postmaster.pid\n")
	m.shut()
	if out, err := m.run("command"); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
	if did := m.did(); did != "stop\n"+wholeMomentRestore+"\nstart" {
		t.Errorf("done:\n%s", did)
	}
	m.ended("")
	if note := m.noted(); !strings.Contains(note, "it does not open") {
		t.Errorf("the panel says %q", note)
	}
}

// Cut off before pgBackRest began, it has changed nothing yet: the next one does not wait for
// a PostgreSQL that never answers.
func TestAMomentRestoreThatIsCutOffBeforeItsFiles(t *testing.T) {
	m := newMomentServer(t)
	m.shut()
	m.put("at-begin", "kill -KILL $PPID; kill -KILL $$\n")
	if out, err := m.run("command"); err == nil {
		t.Fatalf("it was not cut off:\n%s", out)
	}
	m.put("online", "") // PostgreSQL's own service
	cmd := m.command("service")
	late := time.AfterFunc(40*time.Second, func() { syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) })
	if out, err := cmd.CombinedOutput(); err != nil || !late.Stop() {
		t.Errorf("%v\n%s", err, out)
	}
	m.ended("")
}

// PostgreSQL does not start any more, and it had not archived all of its WAL (the archive
// was full, say): the restore cannot reach a moment from after the archive's end, and must
// not say that it did. For an earlier one that WAL is not needed.
func TestAMomentAfterTheArchivesEnd(t *testing.T) {
	for _, c := range []struct {
		ago  int
		want string
	}{{1000, "Choose a moment before that"}, {2500, ""}} {
		m := newMomentServer(t)
		m.archived("0000000100000000/000000010000000000000009-0a1b.zst", 2000, "")
		os.MkdirAll(filepath.Join(m.dir, "data/pg_wal/archive_status"), 0o755)
		for _, f := range []string{"00000001000000000000000A", "archive_status/00000001000000000000000A.ready", "archive_status/000000010000000000000009.done"} {
			m.put("data/pg_wal/"+f, "")
		}
		m.to = time.Now().Unix() - int64(c.ago)
		m.down("damaged")
		out, err := m.run("command")
		if (err != nil) != (c.want != "") || !strings.Contains(out, c.want) || strings.Contains(out, "it is not in the archive") == (c.want != "") {
			t.Errorf("%d s ago: %v\n%s", c.ago, err, out)
		}
		if ways := m.ways(); (ways != "") == (c.want != "") {
			t.Errorf("%d s ago, the ways there: %s", c.ago, ways)
		}
		if util.FileExists(pglocal.PendingFile(m.home)) {
			t.Errorf("%d s ago: it still waits", c.ago)
		}
	}
}

// Nothing was begun for a moment that cannot be reached, so nothing is undone either, also
// when PostgreSQL has not all of its files to begin with: they stay as they are.
func TestNoMomentThereForADamagedDatabase(t *testing.T) {
	m := newMomentServer(t)
	m.to = time.Now().Unix() - 5000
	m.down("")
	out, err := m.run("command")
	if err == nil || !strings.Contains(out, "the earliest moment a restore can reach is ") {
		t.Errorf("%v\n%s", err, out)
	}
	if did := m.did(); did != "stop\npg start\nstart" || util.FileExists(pglocal.PendingFile(m.home)) {
		t.Errorf("done:\n%s", did)
	}
}

// Only damage does that. Any other reason for which the copy cannot be made (no room on
// the disk, no pg_dump) goes away, and the copy is the way back.
func TestNoMomentRestoreWithoutItsCopy(t *testing.T) {
	for want, with := range map[string]func(m *momentServer){
		"No space left on device": func(m *momentServer) {
			bin := t.TempDir()
			os.WriteFile(filepath.Join(bin, "pg_dump"), []byte("#!/bin/sh\necho 'pg_dump: error: could not write to output file: No space left on device' >&2\nexit 1\n"), 0o755)
			t.Setenv("DUNVEX_PG_BIN", bin)
		},
		"password authentication failed": func(m *momentServer) { // the address in db.dsn is wrong, and the database is sound
			dsn, _ := url.Parse(m.st.DSN())
			dsn.User = url.UserPassword(dsn.User.Username(), "another")
			t.Setenv("DUNVEX_DB", dsn.String())
		},
	} {
		m := newMomentServer(t)
		with(m)
		out, err := m.run("command")
		if err == nil || !strings.Contains(out, "no restore: ") || !strings.Contains(out, want) {
			t.Errorf("%s: %v\n%s", want, err, out)
		}
		if did := m.did(); did != "stop\nstart" || util.FileExists(pglocal.PendingFile(m.home)) {
			t.Errorf("%s, done:\n%s", want, did)
		}
	}
}

// segment is the size of one in the database's WAL (it lies there, and takes no room).
func (m *momentServer) segment(size int64) {
	m.t.Helper()
	file := "data/pg_wal/000000010000000000000006"
	os.MkdirAll(filepath.Dir(filepath.Join(m.dir, file)), 0o755)
	m.put(file, "")
	if err := os.Truncate(filepath.Join(m.dir, file), size); err != nil {
		m.t.Fatal(err)
	}
}

// PostgreSQL keeps most of the WAL that it replays, and a disk that is full by that stops it
// for good: such a restore does not begin, and it says how much room it needs. One that was
// cut off has put half of the files back already, and goes on.
func TestNoMomentRestoreThatFillsTheDisk(t *testing.T) {
	const small = "no restore: the replay of the WAL up to that moment needs about "
	t.Run("command", func(t *testing.T) {
		m := newMomentServer(t)
		m.segment(1 << 40) // 1 TB each: no disk has room for ten
		out, err := m.run("command")
		if err == nil || !strings.Contains(out, small) || !strings.Contains(out, " is free: ") {
			t.Errorf("%v\n%s", err, out)
		}
		if did := m.did(); did != "" || util.FileExists(pglocal.PendingFile(m.home)) {
			t.Errorf("done:\n%s", did)
		}
	})
	t.Run("service", func(t *testing.T) { // as the page asks for it, and the disk filled up since
		m := newMomentServer(t)
		m.segment(1 << 40)
		(&pglocal.Pending{To: m.to}).Save(m.home)
		if out, err := m.run("service"); err != nil {
			t.Errorf("%v\n%s", err, out)
		}
		if did := m.did(); strings.Contains(did, "pg stop") || strings.Contains(did, "restore") {
			t.Errorf("done:\n%s", did)
		}
		m.ended(small)
	})
	t.Run("cut off", func(t *testing.T) {
		m := newMomentServer(t)
		m.put("at-restore", "kill -KILL $PPID; kill -KILL $$\n")
		if out, err := m.run("command"); err == nil {
			t.Fatalf("it was not cut off:\n%s", out)
		}
		m.segment(1 << 40)
		if out, err := m.run("command"); err != nil {
			t.Errorf("%v\n%s", err, out)
		}
		m.ended("")
	})
	t.Run("room", func(t *testing.T) {
		m := newMomentServer(t)
		m.segment(1 << 10)
		if out, err := m.run("command"); err != nil {
			t.Errorf("%v\n%s", err, out)
		}
		m.ended("")
	})
}

// The tables may be another version's, after an update that was taken back: their copy is
// made all the same.
func TestAMomentRestoreOverTablesOfAnotherVersion(t *testing.T) {
	m := newMomentServer(t)
	sql := func(q string) {
		if _, err := m.st.DB.Exec(q); err != nil {
			t.Error(err)
		}
	}
	sql("DROP INDEX sub_aliases_user")
	sql("ALTER TABLE sub_aliases RENAME COLUMN user_id TO theirs")
	m.repairs(func() { sql("ALTER TABLE sub_aliases RENAME COLUMN theirs TO user_id") })
	if out, err := m.run("command"); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
	m.ended("")
	if made, _ := filepath.Glob(filepath.Join(m.home, "backups", "before-restore-pitr-*.dump")); len(made) != 1 || m.noted() != "" {
		t.Errorf("copies: %v, and the panel says %q", made, m.noted())
	}
}

// What the database was goes along when such a restore is cut off: that there is no copy
// of it, and which timeline it was on, though PostgreSQL could not tell. But a PostgreSQL
// that is only down is started first: it has WAL that is not archived.
func TestAMomentRestoreOfADamagedDatabaseThatIsCutOff(t *testing.T) {
	dead := func(m *momentServer) { m.down("damaged") }
	page := func(m *momentServer) {
		file, size := pgtest.Damage(m.t, m.st.DSN(), "events")
		m.put("at-restore", fmt.Sprintf("truncate -s %d '%s'\n", size, file))
	}
	for _, c := range []struct {
		name          string
		damage        func(m *momentServer)
		at, next, did string
		note          string
	}{
		{"half way", dead, "at-restore", "service", "restore time\npg start\nbackup diff", "PostgreSQL does not start"},
		{"half way, then another moment", dead, "at-restore", "command", "restore time\npg start\nbackup diff\nstart", "PostgreSQL does not start"},
		{"in the last checkpoint", dead, "at-last", "service", "pg start\npg stop\nrestore time\npg start\nbackup diff", "PostgreSQL does not start"},
		{"before PostgreSQL stops", page, "at-check", "service", "pg start\n" + wholeMomentRestore, "the database is damaged"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newMomentServer(t)
			m.undid(kept{"daily", 2000, 1, 8}, kept{"after", 990, 2, 8})
			m.to = time.Now().Unix() - 1500
			c.damage(m)
			m.put(c.at, "rm -f $S/online; kill -KILL $PPID; kill -KILL $$\n")
			if out, err := m.run("command"); err == nil || !strings.Contains(err.Error(), "killed") {
				t.Fatalf("%v\n%s", err, out)
			}
			m.did()
			if c.next == "command" {
				m.to -= 100
			}
			if out, err := m.run(c.next); err != nil {
				t.Errorf("%v\n%s", err, out)
			}
			if did := m.did(); did != c.did {
				t.Errorf("the next one did:\n%s\nwant:\n%s", did, c.did)
			}
			m.ended("")
			if note := m.noted(); !strings.Contains(note, "there is no copy of the database from before this restore: "+c.note) {
				t.Errorf("the panel says %q", note)
			}
		})
	}
}

// A PostgreSQL that does not start, or lets nobody in, makes no last change, as one that is
// stopped for a restore does. What it did in the minutes before its last WAL was archived may all be
// in there with nothing after it: the replay then finds no place to stop, and fails.
func TestAMomentInTheLastMinutesOfADamagedDatabase(t *testing.T) {
	down := func(m *momentServer) { m.down("damaged") }
	for _, c := range []struct {
		ago          int
		damage       func(m *momentServer)
		ways, failed string
	}{
		{400, down, "time full current\ndefault full current", ""},
		{400, (*momentServer).shut, "time full current\ndefault full current", ""},
		{600, down, "time full current\ndefault full current", "replay"}, // there the WAL goes on: it is another failure, and undone
	} {
		m := newMomentServer(t)
		m.archived("0000000100000000/000000010000000000000009-0a1b.zst", 200, "")
		m.to = time.Now().Unix() - int64(c.ago)
		c.damage(m)
		m.put("always-start", "grep -q default $S/way || rm -f $S/online\n")
		out, err := m.run("command")
		if (err != nil) != (c.failed != "") || strings.Contains(out, "The archive has no change from after that moment") != (c.failed == "") {
			t.Errorf("%d s ago: %v\n%s", c.ago, err, out)
		}
		if ways := m.ways(); ways != c.ways {
			t.Errorf("%d s ago, the ways there:\n%s\nwant:\n%s", c.ago, ways, c.ways)
		}
		m.ended(c.failed)
	}
}

// A restore to a moment leaves what it undid within reach: whoever chose the wrong
// moment chooses the right one after it. PostgreSQL followed the newest timeline
// alone, which has none of that: it stopped at the first moment again and said
// that it was the second one, or, with a backup from the undone part, did not
// start at all.
func TestAMomentThatARestoreUndid(t *testing.T) {
	daily, after := kept{"daily", 2000, 1, 8}, kept{"after", 990, 2, 8}
	for _, c := range []struct {
		name    string
		backups []kept
		ago     int
		way     string // what pgBackRest is asked for: type, backup, timeline
	}{
		{"a moment it undid", []kept{after}, 1500, "time full current"},
		{"with the daily backup in between", []kept{daily, after}, 1500, "time daily current"},
		{"a moment from before the one it went back to", []kept{daily, after}, 3300, "time full current"},
		{"a moment after it", []kept{daily, after}, 500, "time after current"},
		{"after it, and the backup after it failed", []kept{daily}, 500, "time full 2"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newMomentServer(t)
			m.undid(c.backups...)
			m.to = time.Now().Unix() - int64(c.ago)
			if out, err := m.run("command"); err != nil {
				t.Errorf("%v\n%s", err, out)
			}
			if way := m.ways(); way != c.way {
				t.Errorf("the way there: %q, want %q", way, c.way)
			}
			m.ended("")
		})
	}
}

// The same where the first restore was cut off as soon as PostgreSQL had come to
// its moment: nothing but the archive knows of it.
func TestAMomentThatACutOffRestoreUndid(t *testing.T) {
	m := newMomentServer(t)
	m.has(kept{"full", 3600, 1, 5}, kept{"daily", 2000, 1, 8})
	m.archived("0000000100000000/000000010000000000000009-0a1b.zst", 0, "")
	wrong, right := time.Now().Unix()-3000, time.Now().Unix()-1500
	m.to = wrong
	m.put("at-ended", "kill -KILL $PPID\n")
	if out, err := m.run("command"); err == nil {
		t.Fatalf("it was not cut off:\n%s", out)
	}
	m.ways()
	m.to = right
	if out, err := m.run("command"); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
	if way := m.ways(); way != "time daily current" {
		t.Errorf("the way there: %q", way)
	}
	m.ended("")
}

// Nothing was changed any more on the first timeline after the database had gone
// down for that restore: PostgreSQL finds no place to stop at a moment from then,
// and fails. The end of that timeline is what the database was. Any other failure
// is one.
func TestAMomentWhileTheDatabaseWasDown(t *testing.T) {
	for _, c := range []struct {
		name         string
		ago          int
		at, do       string // what happens on the way
		ways, failed string
	}{
		{"it was down", 1010, "", "", "time daily current\ndefault daily current", ""},
		{"it was down, and the restore is cut off", 1010, "start", "rm -f $S/online; kill -KILL $PPID", "time daily current\ntime daily current\ndefault daily current", ""},
		{"it was down, but pgBackRest fails", 1010, "restore", "exit 41", "time daily current\ndefault after current", "41"},
		{"it was not", 1100, "", "", "time daily current\ndefault after current", "replay"},
		{"it was not, but nearly", 1010, "goes-on", "", "time daily current\ndefault daily current\ndefault after current", "PostgreSQL did not stop at that moment"},
		{"it was not, but nearly, and the restore is cut off", 1010, "goes-on", "kill -KILL $PPID; kill -KILL $$", "time daily current\ndefault daily current\ndefault after current", "PostgreSQL did not stop at that moment"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newMomentServer(t)
			m.undid(kept{"daily", 2000, 1, 8}, kept{"after", 990, 2, 8})
			m.to = time.Now().Unix() - int64(c.ago)
			switch c.at {
			case "":
			case "goes-on": // PostgreSQL finds changes from after the moment: something else had ended its replay
				m.put("goes-on", "")
			default:
				m.put("at-"+c.at, c.do+"\n")
			}
			if c.at == "start" {
				m.run("command")
			}
			m.put("always-start", "grep -q default $S/way || rm -f $S/online\n")
			if c.at == "goes-on" && c.do != "" {
				m.put("always-ended", "if grep -q default $S/way; then rm $S/always-ended; "+c.do+"; fi\n")
				if out, err := m.run("command"); err == nil || !strings.Contains(err.Error(), "killed") {
					t.Fatalf("it was not cut off: %v\n%s", err, out)
				}
			}
			if out, err := m.run("command"); (err != nil) != (c.failed != "") {
				t.Errorf("%v\n%s", err, out)
			}
			if ways := m.ways(); ways != c.ways {
				t.Errorf("the ways there:\n%s\nwant:\n%s", ways, c.ways)
			}
			m.ended(c.failed)
		})
	}
}

// Undoing one that fails goes to the end of the timeline the database was on, and
// a backup from the undone part does not lead there: PostgreSQL would not start
// any more.
func TestAFailedMomentRestoreAfterAnotherOne(t *testing.T) {
	for _, c := range []struct {
		name  string
		ahead bool // the clock was, by an hour, in the earlier restore
		ls    string
		ways  string
	}{
		{"the repository can be listed", false, "", "time full 2\ndefault full 2"},
		{"the clock was ahead", true, "", "time daily current\ndefault full 2"},
		// then only the backups say where the timelines are, and pgBackRest finds the one to go back with
		{"the repository cannot be listed", false, "echo 'ERROR: [031]: invalid command' >&2; exit 31\n", "time daily current\ndefault  2"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newMomentServer(t)
			m.undid(kept{"daily", 2000, 1, 8})
			if at := time.Now().Add(time.Hour); c.ahead {
				for _, f := range []string{"0000000100000000/000000010000000000000009-0a1b.zst", "00000002.history"} {
					os.Chtimes(filepath.Join(m.dir, "repo/archive/dunvex/17-1", f), at, at)
				}
			}
			m.to = time.Now().Unix() - 500
			if c.ls != "" {
				m.put("always-ls", c.ls)
			}
			m.put("at-start", "rm -f $S/online\n")
			if out, err := m.run("command"); err == nil {
				t.Errorf("it went through:\n%s", out)
			}
			if ways := m.ways(); ways != c.ways {
				t.Errorf("the ways there and back:\n%s\nwant:\n%s", ways, c.ways)
			}
			m.ended("replay")
		})
	}
}

// waits starts what run runs, and comes back when that says that it waits for
// another one (or has ended). ended gives what it says after that.
func (m *momentServer) waits(what string) (cmd *exec.Cmd, ended func() (string, error)) {
	m.t.Helper()
	cmd = m.command(what)
	out, err := cmd.StdoutPipe()
	cmd.Stderr = cmd.Stdout
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		m.t.Fatal(err)
	}
	r := bufio.NewReader(out)
	for line := ""; err == nil && !strings.Contains(line, "waits for it"); {
		line, err = r.ReadString('\n')
	}
	return cmd, func() (string, error) {
		kill := time.AfterFunc(time.Minute, func() { cmd.Process.Kill() })
		defer kill.Stop()
		rest, _ := io.ReadAll(r)
		return string(rest), cmd.Wait()
	}
}

// other is another restore, at work until it is closed.
func (m *momentServer) other() *os.File {
	m.t.Helper()
	f, err := util.LockFile(filepath.Join(m.home, "service.lock"))
	if err != nil {
		m.t.Fatal(err)
	}
	m.t.Cleanup(func() { f.Close() })
	return f
}

// A command that is killed (kill -9) leaves its pgBackRest behind. That one goes on by
// itself, and holds the lock until it is done: whoever comes next would work on the
// files under it.
func TestTheNextOneWaitsForAPgBackRestLeftBehind(t *testing.T) {
	m := newMomentServer(t)
	m.put("at-restore", "kill -KILL $PPID; while [ ! -e $S/go ]; do sleep 0.1; done\n")
	if out, err := m.run("command"); err == nil || !strings.Contains(err.Error(), "killed") {
		t.Fatalf("the first one: %v\n%s", err, out)
	}
	m.did()
	_, ended := m.waits("service")
	m.put("go", "")
	if out, err := ended(); err != nil {
		t.Errorf("the next one: %v\n%s", err, out)
	}
	if did := m.did(); did != "pg start\nbackup diff" {
		t.Errorf("the next one did:\n%s", did)
	}
	m.ended("")
}

// A command that only waits for another one can be given up: it has not begun.
func TestAWaitingMomentRestoreCanBeGivenUp(t *testing.T) {
	m := newMomentServer(t)
	m.other()
	cmd, ended := m.waits("command")
	syscall.Kill(-cmd.Process.Pid, syscall.SIGINT)
	if out, err := ended(); err == nil || strings.Contains(err.Error(), "killed") {
		t.Errorf("Ctrl+C: %v\n%s", err, out)
	}
	if did := m.did(); did != "" || !m.is("active") || util.FileExists(pglocal.PendingFile(m.home)) {
		t.Errorf("it did something: %q", did)
	}
}

// The one it waited for may have been a restore of a backup that was cut off: that
// one waits for the service's next start, and would come over the moment there.
func TestNoMomentRestoreAfterABackupThatWasCutOff(t *testing.T) {
	m := newMomentServer(t)
	other := m.other()
	_, ended := m.waits("command")
	if err := backup.Stage(m.home, []byte("a backup"), "monday.db", ""); err != nil {
		t.Fatal(err)
	}
	other.Close()
	if out, err := ended(); err == nil || !strings.Contains(out, "a restore of a backup is at work") {
		t.Errorf("%v\n%s", err, out)
	}
	if did := m.did(); did != "stop\nstart" || util.FileExists(pglocal.PendingFile(m.home)) {
		t.Errorf("done:\n%s", did)
	}
}
