package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/pglocal"
	"github.com/pedramrj/dunvex/internal/pgtest"
)

// moment has the database become what it was at the moment when pgBackRest has put those files back
// (then), and what it was before the restore when it has put those back (back). After that the
// stand-in does what a test put into at-time or at-default.
func (m *momentServer) moment(then, back func()) {
	m.t.Helper()
	m.put("always-restore", "touch $S/now-$type; until [ -e $S/done-$type ]; do sleep 0.02; done; rm -f $S/done-$type; at $type\n")
	end := make(chan struct{})
	m.t.Cleanup(func() { close(end) })
	go func() {
		for {
			for kind, f := range map[string]func(){"time": then, "default": back} {
				if os.Remove(filepath.Join(m.dir, "now-"+kind)) == nil {
					f()
					os.WriteFile(filepath.Join(m.dir, "done-"+kind), nil, 0o600)
				}
			}
			select {
			case <-end:
				return
			case <-time.After(20 * time.Millisecond):
			}
		}
	}()
}

// until waits until something is so, a minute at most.
func (m *momentServer) until(what string, so func() bool) {
	m.t.Helper()
	for end := time.Now().Add(time.Minute); !so(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			m.t.Fatalf("a minute is over, and still not: %s", what)
		}
	}
}

// sql runs statements on the panel's database.
func (m *momentServer) sql(statements ...string) func() {
	return func() {
		for _, q := range statements {
			if _, err := m.st.DB.Exec(q); err != nil {
				m.t.Errorf("%s: %v", q, err)
			}
		}
	}
}

// empty is a moment from before somebody had set the panel up.
func (m *momentServer) empty() {
	m.moment(m.sql(`UPDATE admins SET role='reseller'`), m.sql(`UPDATE admins SET role='owner'`))
}

const (
	nobody    = "nobody had set the panel up by then"
	andBack   = "check\npg stop\nrestore time\npg start\npg stop\nrestore default\npg start"
	noWayBack = "[ $type = time ] || { echo 'ERROR: [050]: unable to acquire lock on file' >&2; exit 50; }\n"
)

// whole checks that the panel is what it was before the restore.
func (m *momentServer) whole() {
	m.t.Helper()
	var owners int
	m.st.DB.QueryRow(`SELECT COUNT(*) FROM admins WHERE username='boss' AND role='owner'`).Scan(&owners)
	if owners != 1 || !has(m.st, "mine") || m.st.GetSetting("setup_token", "") != "" {
		m.t.Errorf("the panel is not what it was: owners %d, its user %v, setup token %v", owners, has(m.st, "mine"), m.st.GetSetting("setup_token", "") != "")
	}
}

// A restore to a moment goes through, and the panel cannot use what it brings back: nobody had set
// it up by then, or the tables are not those of this version. It would be down for good, or empty,
// and belong to whoever opens the setup link first. So the database goes back to what it was before,
// and the panel says why.
func TestAMomentThatThePanelCannotUse(t *testing.T) {
	for _, c := range []struct {
		name, says string
		then, back []string
	}{
		{"nobody had set it up", nobody, []string{`UPDATE admins SET role='reseller'`}, []string{`UPDATE admins SET role='owner'`}},
		{"it had no tables yet", nobody, []string{`ALTER TABLE admins RENAME TO admins_away`}, []string{`DROP TABLE admins`, `ALTER TABLE admins_away RENAME TO admins`}},
		{"its tables are not of this version", "the tables of the database cannot be brought up to this version",
			[]string{`DROP INDEX sub_aliases_user`, `ALTER TABLE sub_aliases RENAME COLUMN user_id TO theirs`}, []string{`ALTER TABLE sub_aliases RENAME COLUMN theirs TO user_id`}},
		{"it lets nobody in", "not currently accepting connections", nil, nil},
	} {
		for _, what := range []string{"command", "service"} {
			t.Run(c.name+", "+what, func(t *testing.T) {
				m := newMomentServer(t)
				if c.then != nil {
					m.moment(m.sql(c.then...), m.sql(c.back...))
				} else {
					let := m.lets()
					m.moment(func() { let(false) }, func() { let(true) })
				}
				want := andBack
				if what == "service" { // as the page asks for it
					(&pglocal.Pending{To: m.to}).Save(m.home)
				} else {
					want = "stop\n" + want + "\nstart"
				}
				out, err := m.run(what)
				if (err != nil) != (what == "command") || !strings.Contains(out, c.says) || !strings.Contains(out, "The database is back to what it was before") {
					t.Errorf("%v\n%s", err, out)
				}
				if did := m.did(); did != want {
					t.Errorf("done:\n%s\nwant:\n%s", did, want)
				}
				if ways := m.ways(); ways != "time full current\ndefault full current" {
					t.Errorf("the ways there and back:\n%s", ways)
				}
				m.ended("the panel cannot use the database as it was at that moment: ")
				m.ended(c.says)
				m.whole()
			})
		}
	}
}

// lets has the panel's database let connections in, or refuse them.
func (m *momentServer) lets() func(in bool) {
	db, err := sql.Open("pgx", pgtest.Server())
	if err != nil {
		m.t.Fatal(err)
	}
	m.t.Cleanup(func() { db.Close() })
	dsn, _ := url.Parse(m.st.DSN())
	return func(in bool) {
		if _, err := db.Exec(fmt.Sprintf(`ALTER DATABASE "%s" ALLOW_CONNECTIONS %v`, strings.TrimPrefix(dsn.Path, "/"), in)); err != nil {
			m.t.Error(err)
		}
	}
}

// The way back is cut off too: the next start of the service goes on with that alone, and does not
// restore the moment again. When it had come to its end already, nothing is restored any more.
func TestTheWayBackThatIsCutOff(t *testing.T) {
	for _, c := range []struct{ name, at, cut, ways string }{
		{"half way", "at-default", "kill -KILL $PPID; kill -KILL $$\n", "\ndefault full current"},
		{"right after its end", "always-ended", "if grep -q default $S/way; then rm $S/always-ended; kill -KILL $PPID; kill -KILL $$; fi\n", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newMomentServer(t)
			m.empty()
			m.put(c.at, c.cut)
			if out, err := m.run("command"); err == nil || !strings.Contains(err.Error(), "killed") {
				t.Fatalf("it was not cut off: %v\n%s", err, out)
			}
			if out, err := m.run("service"); err != nil {
				t.Errorf("%v\n%s", err, out)
			}
			if ways := m.ways(); ways != "time full current\ndefault full current"+c.ways {
				t.Errorf("the ways:\n%s", ways)
			}
			m.ended(nobody)
			m.whole()
		})
	}
}

// The way back was looked for before anything was touched: it is there also when the archive says nothing
// any more by the time it is needed.
func TestTheWayBackIsKnownBefore(t *testing.T) {
	m := newMomentServer(t)
	m.empty()
	m.put("at-time", "echo 'exit 31' >$S/always-ls; echo 'not JSON' >$S/info\n")
	if out, err := m.run("command"); err == nil || !strings.Contains(out, "The database is back to what it was before") {
		t.Errorf("%v\n%s", err, out)
	}
	if ways := m.ways(); ways != "time full current\ndefault full current" {
		t.Errorf("the ways:\n%s", ways)
	}
	m.ended(nobody)
	m.whole()
}

// Going back fails as well (another pgBackRest is at work, say). PostgreSQL runs with a database that
// is not the panel's then: nobody opens it, and nobody gets a setup link. The service tries again
// until it is back, without ending: an update that is not proven yet would be taken back by that.
func TestTheWayBackThatDoesNotBegin(t *testing.T) {
	m := newMomentServer(t)
	m.empty()
	m.put("always-begin", noWayBack)
	out, err := m.run("command")
	if err == nil || !strings.Contains(out, nobody) || !strings.Contains(out, "unable to acquire lock") || !strings.Contains(out, "the service goes on with it when it starts") {
		t.Errorf("%v\n%s", err, out)
	}
	if did := m.did(); did != "stop\n"+andBack+"\nstart" || !m.is("online") {
		t.Errorf("done:\n%s", did)
	}
	if p := pglocal.ReadPending(m.home); p == nil || p.Failed == "" || p.Line != 1 {
		t.Errorf("waiting: %+v", p)
	}

	if st, err := openStore(m.home); err == nil || !strings.Contains(err.Error(), "a restore to ") {
		t.Errorf("a command opens it: %v", err)
		if err == nil {
			st.Close()
		}
	}
	if err := pitrCmd(m.home, []string{"backup", "full"}, func(string) bool { return false }, func(string) string { return "" }); err == nil || !strings.Contains(err.Error(), "a restore to ") {
		t.Errorf("a backup of it: %v", err)
	}
	if err := dbRestore(m.home, oldDatabase(t, theirs...), false); err == nil || !strings.Contains(err.Error(), "a restore to ") {
		t.Errorf("a restore into it: %v", err)
	}
	if m.st.GetSetting("setup_token", "") != "" {
		t.Error("there is a setup link")
	}

	m.did()
	m.ways()
	cmd := m.command("service")
	said, _ := cmd.StdoutPipe()
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	m.until("it tries a second time", func() bool { return strings.Count(m.read("way"), "default") > 1 })
	os.Remove(filepath.Join(m.dir, "always-begin"))
	text, _ := io.ReadAll(said)
	if err := cmd.Wait(); err != nil {
		t.Errorf("%v\n%s", err, text)
	}
	if did := m.did(); strings.Contains(did, "restore time") {
		t.Errorf("done:\n%s", did)
	}
	m.ended(nobody)
	m.whole()
}

// The archive does not bring it back, however often the service tries: then the copy from before the
// restore does. The panel is up again, without its analytics, and says so.
func TestTheCopyWhereTheWayBackKeepsFailing(t *testing.T) {
	m := newMomentServer(t)
	m.moment(m.sql(`UPDATE admins SET role='reseller'`, `DELETE FROM users`), func() { t.Error("it went back by the archive") })
	m.put("always-begin", noWayBack)
	(&pglocal.Pending{To: m.to}).Save(m.home)
	out, err := m.run("service")
	if err != nil || strings.Count(m.read("way"), "default") < 3 || strings.Count(m.read("way"), "time") != 1 {
		t.Errorf("%v\n%s\nthe ways:\n%s", err, out, m.read("way"))
	}
	m.ended(nobody)
	m.ended("unable to acquire lock")
	m.ended("the copy from before it is in place now")
	m.whole()
}

// Somebody chooses another moment after one that the panel could not use, while the way back from that
// is still owed, or after a look at it that was cut off. What the database was before is what it was
// before the first one: another failure goes back to there, never to the first moment.
func TestAnotherMomentAfterOneThatThePanelCannotUse(t *testing.T) {
	for _, c := range []struct {
		name         string
		looks        bool // the first one was cut off in the look at it
		to           int64
		does         string
		ways, failed string
	}{
		{"it is a good one", false, -100, "", "time full current", ""},
		{"it fails half way", false, -100, "echo 'ERROR: [082]: No space left on device' >&2; exit 82\n", "time full current\ndefault full current", "No space left on device"},
		{"it is out of reach", false, -9000, "", "default full current", "the earliest moment a restore can reach"},
		{"the first one was cut off", true, -100, "echo 'ERROR: [082]: No space left on device' >&2; exit 82\n", "time full current\ndefault full current", "No space left on device"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newMomentServer(t)
			var second atomic.Bool
			m.moment(func() {
				if second.Load() {
					m.sql(`UPDATE admins SET role='owner'`)()
				} else {
					m.sql(`UPDATE admins SET role='reseller'`)()
				}
			}, m.sql(`UPDATE admins SET role='owner'`))
			if c.looks {
				m.cutInTheLook("command")
			} else {
				m.put("always-begin", noWayBack)
				if out, err := m.run("command"); err == nil || !strings.Contains(out, "unable to acquire lock") {
					t.Fatalf("the first one: %v\n%s", err, out)
				}
				os.Remove(filepath.Join(m.dir, "always-begin"))
			}
			m.ways()
			second.Store(true)
			m.to += c.to
			if c.does != "" {
				m.put("at-time", c.does)
			}
			if out, err := m.run("command"); (err != nil) != (c.failed != "") || !strings.Contains(out, c.failed) {
				t.Errorf("%v\n%s", err, out)
			}
			if ways := m.ways(); ways != c.ways {
				t.Errorf("the ways:\n%s\nwant:\n%s", ways, c.ways)
			}
			m.ended(c.failed)
			m.whole()
		})
	}
}

// cutInTheLook starts a restore, and cuts it off while it looks at what came back.
func (m *momentServer) cutInTheLook(what string) {
	m.t.Helper()
	db, err := sql.Open("pgx", m.st.DSN())
	if err != nil {
		m.t.Fatal(err)
	}
	defer db.Close()
	cmd := m.command(what)
	if err := cmd.Start(); err != nil {
		m.t.Fatal(err)
	}
	m.until("PostgreSQL runs with the moment", func() bool { return m.read("way") != "" && m.is("online") })
	tx, err := db.Begin()
	if err == nil {
		defer tx.Rollback()
		_, err = tx.Exec(`LOCK TABLE admins IN ACCESS EXCLUSIVE MODE`)
	}
	if err != nil {
		m.t.Fatal(err)
	}
	m.until("it looks", m.waiting)
	syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	if err := cmd.Wait(); err == nil {
		m.t.Fatal("it was not cut off in its look")
	}
	m.until("PostgreSQL finds out that nobody is there any more", func() bool {
		m.st.DB.Exec(`SELECT pg_terminate_backend(pid) FROM pg_locks WHERE NOT granted AND relation = 'admins'::regclass`)
		return !m.waiting()
	})
}

func (m *momentServer) waiting() bool {
	var n int
	m.st.DB.QueryRow(`SELECT COUNT(*) FROM pg_locks WHERE NOT granted AND relation = 'admins'::regclass`).Scan(&n)
	return n > 0
}

// The look at what came back is cut off (an impatient restart of the service, a panel that runs out of
// memory there). The next start only looks again. But one that ends each time does not go on for ever:
// the database goes back.
func TestAMomentRestoreThatIsCutOffInItsLook(t *testing.T) {
	m := newMomentServer(t)
	m.moment(func() {}, func() {})
	m.cutInTheLook("command")
	m.did()
	if out, err := m.run("service"); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
	if did := m.did(); did != "pg start\nbackup diff" {
		t.Errorf("done:\n%s", did)
	}
	m.ended("")

	m = newMomentServer(t)
	m.moment(func() {}, func() {})
	(&pglocal.Pending{To: m.to}).Save(m.home)
	for range 2 * pglocal.MaxTries {
		m.cutInTheLook("service")
	}
	m.did()
	m.ways()
	if out, err := m.run("service"); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
	if ways := m.ways(); ways != "default full current" {
		t.Errorf("the ways:\n%s", ways)
	}
	m.ended("the look at it was cut off 6 times")
	m.whole()
}

// through has the panel reach its database through a door that a test can shut.
func (m *momentServer) through() (shut *atomic.Bool) {
	m.t.Helper()
	dsn, _ := url.Parse(os.Getenv("DUNVEX_DB"))
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		m.t.Fatal(err)
	}
	m.t.Cleanup(func() { l.Close() })
	shut = &atomic.Bool{}
	server := dsn.Host
	go func() {
		for {
			in, err := l.Accept()
			if err != nil {
				return
			}
			out, err := net.Dial("tcp", server)
			if err != nil || shut.Load() {
				in.Close()
				continue
			}
			go func() { io.Copy(in, out); in.Close() }()
			go func() { io.Copy(out, in); out.Close() }()
		}
	}()
	tools, _ := filepath.Glob(filepath.Join(m.dir, "bin", "*"))
	door := strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
	for _, f := range tools {
		b, _ := os.ReadFile(f)
		os.WriteFile(f, []byte(strings.Replace(string(b), " PORT="+dsn.Port()+"\n", " PORT="+door+"\n", 1)), 0o755)
	}
	dsn.Host = "127.0.0.1:" + door
	m.t.Setenv("DUNVEX_DB", dsn.String())
	return shut
}

// The database does not answer right after the restore (a busy disk, a full one, too many connections):
// that says nothing about the moment. It is neither taken nor thrown away: the service looks again.
func TestAMomentThatDoesNotAnswerYet(t *testing.T) {
	m := newMomentServer(t)
	shut := m.through()
	m.moment(func() { shut.Store(true) }, func() { t.Error("it went back") })
	(&pglocal.Pending{To: m.to}).Save(m.home)
	cmd := m.command("service")
	said, _ := cmd.StdoutPipe()
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	m.until("it looks a second time", func() bool { return strings.Count(m.read("did"), "pg start") > 1 })
	shut.Store(false)
	text, _ := io.ReadAll(said)
	if err := cmd.Wait(); err != nil {
		t.Errorf("%v\n%s", err, text)
	}
	if ways := m.ways(); ways != "time full current" {
		t.Errorf("the ways:\n%s", ways)
	}
	m.ended("")
}

// A moment soon after a backup needs little room on the disk, and the way back from it may need the WAL
// of a whole day: with the disk full half way the panel would stay down. A small backup right before the
// restore makes that way short. Where the disk has no room even then, nothing is touched.
func TestTheRoomForTheWayBack(t *testing.T) {
	for _, c := range []struct {
		name, backup string
		want, says   string
	}{
		{"a backup makes it short", "cp $S/fresh $S/info\n",
			"check\nbackup incr\npg stop\nrestore time\npg start\nbackup diff", ""},
		{"it fails", "echo 'ERROR: [082]: No space left on device' >&2; exit 82\n", "check\nbackup incr\npg start", "No space left on device"},
		{"it does not help", "", "check\nbackup incr\npg start", "going back to what the database is now, if the restore fails, needs about "},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newMomentServer(t)
			var fs syscall.Statfs_t
			if err := syscall.Statfs(m.dir, &fs); err != nil {
				t.Fatal(err)
			}
			size := int64(fs.Bavail) * int64(fs.Frsize) / 20 >> 20 << 20 // a segment: 20 of them fill the disk
			m.segment(size)
			m.put("max_wal_size", strconv.FormatInt(1<<40, 10))
			m.to = time.Now().Unix() - 3500
			for i := 6; i < 30; i++ { // the backup is in the 5th, and one was archived every two minutes since
				m.archived(fmt.Sprintf("0000000100000000/00000001%016X-0a1b.zst", i), 3600-(i-5)*120, "")
			}
			m.archived("0000000100000000/000000010000000000000005-0a1b.zst", 3590, "")
			m.has(kept{"full", 3600, 1, 5}, kept{"fresh", 0, 1, 29})
			os.Rename(filepath.Join(m.dir, "info"), filepath.Join(m.dir, "fresh"))
			m.has(kept{"full", 3600, 1, 5})
			m.put("at-backup", c.backup)
			(&pglocal.Pending{To: m.to}).Save(m.home)
			if out, err := m.run("service"); err != nil || !strings.Contains(out, c.says) {
				t.Errorf("%v\n%s", err, out)
			}
			if did := m.did(); did != c.want {
				t.Errorf("done:\n%s\nwant:\n%s", did, c.want)
			}
			m.ended(c.says)
			m.whole()
		})
	}
}

// PostgreSQL takes a segment that the archive cannot give for the end of the WAL, and is content with
// that: the way back has then lost the last changes. It must not say that the database is what it was.
func TestAWayBackThatEndsTooEarly(t *testing.T) {
	for at, want := range map[string]string{"0/6000000": "but not with all of it", "0/8000000": "The database is back to what it was before"} {
		m := newMomentServer(t)
		m.empty()
		m.put("lsn", "0/7000148")
		m.put("always-last", `mkdir -p $S/data/pg_wal; printf '1\t`+at+`\tno recovery target specified\n' >$S/data/pg_wal/0000000$n.history`+"\n")
		if out, err := m.run("command"); err == nil || !strings.Contains(out, want) || strings.Contains(out, "but not with all of it") != strings.HasPrefix(want, "but") {
			t.Errorf("at %s: %v\n%s", at, err, out)
		}
		m.ended(want)
	}
}

// v1.46.0 had begun the restore and was cut off, and this version goes on with it. That one had not noted
// the way back: it follows the timeline from before the restore all the same, also where the archive cannot
// be listed any more. The newest timeline is the one of the moment.
func TestAnUnusableMomentThatAnOlderVersionBegan(t *testing.T) {
	for ls, ways := range map[string]string{"": "time full current\ndefault full current", "echo 'ERROR: [031]: invalid command' >&2; exit 31\n": "time full current\ndefault  1"} {
		m := newMomentServer(t)
		m.empty()
		m.put("at-begin", "kill -KILL $PPID; kill -KILL $$\n")
		if out, err := m.run("command"); err == nil {
			t.Fatalf("it was not cut off:\n%s", out)
		}
		p := pglocal.ReadPending(m.home)
		b, _ := json.Marshal(map[string]any{"to": p.To, "tries": p.Tries, "safety": p.Safety, "line": p.Line})
		os.WriteFile(pglocal.PendingFile(m.home), b, 0o600)
		os.Remove(filepath.Join(m.dir, "data/global/pg_control"))
		m.ways()
		if ls != "" {
			m.put("always-ls", ls)
		}
		if out, err := m.run("service"); err != nil {
			t.Errorf("%v\n%s", err, out)
		}
		if got := m.ways(); got != ways {
			t.Errorf("the ways:\n%s\nwant:\n%s", got, ways)
		}
		m.ended(nobody)
		m.whole()
	}
}
