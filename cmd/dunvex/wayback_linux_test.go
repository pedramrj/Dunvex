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
// (then), and what it was before the restore when it has put those back (back), or those of a backup
// alone (alone). After that the stand-in does what a test put into at-time, at-default or at-immediate.
func (m *momentServer) moment(then, back func(), alone ...func()) {
	m.t.Helper()
	m.put("always-restore", "touch $S/now-$type; until [ -e $S/done-$type ]; do sleep 0.02; done; rm -f $S/done-$type; at $type\n")
	end := make(chan struct{})
	m.t.Cleanup(func() { close(end) })
	go func() {
		for {
			for kind, fs := range map[string][]func(){"time": {then}, "default": {back}, "immediate": alone} {
				if os.Remove(filepath.Join(m.dir, "now-"+kind)) == nil {
					for _, f := range fs {
						f()
					}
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

// The way back breaks off half way each time (a damaged file in that backup, a disk without room for
// all of the WAL), so that PostgreSQL has no files to start with. Then it gets those of the newest
// backup that can be put back, and the copy takes the place of what is in them.
func TestTheCopyWhereTheWayBackBreaksOff(t *testing.T) {
	m := newMomentServer(t)
	m.has(kept{"old", 7200, 1, 2}, kept{"full", 3600, 1, 5})
	shut := m.through()
	m.moment(m.sql(`UPDATE admins SET role='reseller'`, `DELETE FROM users`), func() { shut.Store(true) }, func() { shut.Store(false) })
	const damaged = "echo 'ERROR: [082]: a file of the backup is damaged' >&2; exit 82\n"
	m.put("always-default", damaged)
	m.put("always-immediate", "[ $set = old ] || { "+strings.TrimSpace(damaged)+"; }\n")
	(&pglocal.Pending{To: m.to}).Save(m.home)
	starts, want := 0, "time full current\n"
	for ; starts < 9 && pglocal.ReadPending(m.home) != nil; starts++ {
		want += "default full current\n"
		out, err := m.run("service")
		if back := pglocal.ReadPending(m.home) == nil; (err == nil) != back || !back && !strings.Contains(out, "/before-restore-pitr-") {
			t.Errorf("start %d: %v\n%s", starts+1, err, out)
		}
	}
	if ways := m.ways(); ways != want+"immediate full current\nimmediate old current" || starts != pglocal.MaxTries+2 { // an unusable moment counts for the first three
		t.Errorf("%d starts of the service, and the ways:\n%s", starts, ways)
	}
	m.ended(nobody)
	m.ended("a file of the backup is damaged")
	m.ended("the copy from before it is in place now")
	m.whole()
}

// It is cut off right there: PostgreSQL runs with a backup's files, and the panel could work with them. But
// they are older than what the database was, and must not pass for that, also not where the owner chooses
// another moment then, and that one is refused.
func TestABackupAloneIsNotTheDatabaseFromBefore(t *testing.T) {
	for _, next := range []string{"service", "command"} {
		t.Run(next, func(t *testing.T) {
			m := newMomentServer(t)
			shut := m.through()
			m.moment(m.sql(`UPDATE admins SET role='reseller'`), func() { shut.Store(true) }, func() {
				m.sql(`UPDATE admins SET role='owner'`, `UPDATE users SET name='older'`)()
				shut.Store(false)
			})
			m.put("always-default", "echo 'ERROR: [082]: a file of the backup is damaged' >&2; exit 82\n")
			m.put("always-ended", "if grep -q immediate $S/way; then rm $S/always-ended; kill -KILL $PPID; kill -KILL $$; fi\n")
			(&pglocal.Pending{To: m.to}).Save(m.home)
			for range pglocal.MaxTries + 2 {
				m.run("service")
			}
			if ways := m.ways(); !strings.HasSuffix(ways, "\nimmediate full current") || pglocal.ReadPending(m.home) == nil || !has(m.st, "older") {
				t.Fatalf("it was not cut off there: %s", ways)
			}
			if next == "command" {
				m.to -= 9000
				if out, err := m.run("command"); err == nil || !strings.Contains(out, "the earliest moment a restore can reach is ") || pglocal.ReadPending(m.home) == nil {
					t.Errorf("%v\n%s", err, out)
				}
			}
			for i := 0; i < 9 && pglocal.ReadPending(m.home) != nil; i++ {
				m.run("service")
			}
			m.ended("the copy from before it is in place now")
			m.whole()
		})
	}
}

// A disk that is full keeps no note of what a restore does, so what is noted may be older than what is on
// the disk: here it still says that the files are those of the end of the WAL before the moment.
func (m *momentServer) staleNote() {
	m.t.Helper()
	p := pglocal.ReadPending(m.home)
	if p == nil {
		m.t.Fatal("nothing waits")
	}
	p.AtEnd, p.Failed = true, ""
	p.Save(m.home)
}

const cutAfter = "if grep -q '%s' $S/way; then rm $S/always-ended; kill -KILL $PPID; kill -KILL $$; fi\n"

// The moment is on an older timeline and after its last change, and PostgreSQL goes down on the way there,
// also in the replay to its end. The way back is there when the server goes down: those files are not the
// moment's, and nobody is told that the restore went through before it did.
func TestTheWayBackIsNotTakenForTheMoment(t *testing.T) {
	for _, stale := range []bool{false, true} {
		m := newMomentServer(t)
		m.undid(kept{"daily", 2000, 1, 8}, kept{"after", 990, 2, 8})
		m.to = time.Now().Unix() - 1010
		m.moment(m.sql(`UPDATE users SET name='then'`), func() {
			if strings.HasSuffix(m.read("way"), "default after current") {
				m.sql(`UPDATE users SET name='mine'`)()
			}
		})
		m.put("always-start", "grep -q 'default after' $S/way || rm -f $S/online\n")
		m.put("always-ended", fmt.Sprintf(cutAfter, "default after"))
		(&pglocal.Pending{To: m.to}).Save(m.home)
		if out, err := m.run("service"); err == nil || !strings.Contains(err.Error(), "killed") {
			t.Fatalf("it was not cut off: %v\n%s", err, out)
		}
		if p := pglocal.ReadPending(m.home); p == nil || p.Failed == "" || !strings.Contains(unfinishedMoment(p), "the database is not back to what it was before yet") {
			t.Errorf("nobody is told why it goes back: %+v", p)
		}
		if stale {
			m.staleNote()
		}
		const first = "time daily current\ndefault daily current\ndefault after current"
		if ways := m.ways(); ways != first {
			t.Fatalf("the ways of the first one:\n%s", ways)
		}
		m.put("way", first+"\n") // PostgreSQL stays up now
		if out, err := m.run("service"); err != nil {
			t.Errorf("%v\n%s", err, out)
		}
		if ways := m.ways(); ways != first+"\ntime daily current" || !has(m.st, "then") {
			t.Errorf("stale note %v: the database is at the moment: %v, the ways:\n%s", stale, has(m.st, "then"), ways)
		}
		m.ended("")
	}
}

// The same in the end, where no way leads back either: PostgreSQL has the files of a backup alone, and the
// copy from before the restore is not in place yet (the server goes down, or the copy cannot be put back at
// once). A moment near the end of the WAL is no reason to take that older database for it.
func TestABackupAloneIsNotTheMoment(t *testing.T) {
	for _, how := range []string{"cut off", "cut off, with an old note", "the copy does not go in"} {
		t.Run(how, func(t *testing.T) {
			m := newMomentServer(t)
			m.archived("0000000100000000/000000010000000000000009-0a1b.zst", 5, "")
			m.to = time.Now().Unix() - 30
			shut := m.through()
			m.moment(func() { shut.Store(true) }, func() { shut.Store(true) }, func() {
				m.sql(`UPDATE users SET name='older'`)()
				shut.Store(false)
			})
			m.put("always-start", "grep -q immediate $S/data/postgresql.auto.conf || rm -f $S/online\n")
			if how != "the copy does not go in" {
				m.put("always-ended", fmt.Sprintf(cutAfter, "immediate"))
			}
			(&pglocal.Pending{To: m.to}).Save(m.home)
			for range 2 * pglocal.MaxTries {
				m.run("service")
			}
			p := pglocal.ReadPending(m.home)
			if p == nil || strings.Contains(m.read("way"), "immediate") {
				t.Fatalf("waiting: %+v, the ways:\n%s", p, m.read("way"))
			}
			if how == "the copy does not go in" {
				os.Rename(p.Safety, p.Safety+".away")
				cmd := m.command("service")
				if err := cmd.Start(); err != nil {
					t.Fatal(err)
				}
				m.until("it tried the copy", func() bool { now := pglocal.ReadPending(m.home); return now == nil || now.Tries > p.Tries+1 })
				os.Rename(p.Safety+".away", p.Safety)
				cmd.Wait()
			} else if out, err := m.run("service"); err == nil || !strings.Contains(err.Error(), "killed") || !has(m.st, "older") {
				t.Fatalf("it was not cut off there: %v\n%s", err, out)
			}
			if how == "cut off, with an old note" {
				m.staleNote()
			}
			for i := 0; i < 5 && pglocal.ReadPending(m.home) != nil; i++ {
				m.run("service")
			}
			m.ended("the copy from before it is in place now")
			m.whole()
		})
	}
}

// The replay fills the disk each time, to its last byte: nothing can be noted then, until pgBackRest has taken
// that WAL away. The tries are counted all the same, and the copy takes its place after them.
func TestADiskThatIsFullTakesNoNote(t *testing.T) {
	m := newMomentServer(t)
	shut := m.through()
	m.moment(func() { shut.Store(true) }, func() { shut.Store(true) }, func() { shut.Store(false) })
	m.put("always-begin", "rmdir $H/pitr.pending.part 2>/dev/null\n")
	m.put("always-start", "grep -q immediate $S/data/postgresql.auto.conf || { rm -f $S/online; mkdir -p $H/pitr.pending.part; }\n")
	(&pglocal.Pending{To: m.to}).Save(m.home)
	starts := 0
	for ; starts < 9 && pglocal.ReadPending(m.home) != nil; starts++ {
		m.run("service")
	}
	if ways := m.ways(); starts != 2*pglocal.MaxTries+1 || strings.Count(ways, "time") != 1 || !strings.HasSuffix(ways, "\nimmediate full current") {
		t.Errorf("%d starts of the service, and the ways:\n%s", starts, ways)
	}
	m.ended("the copy from before it is in place now")
	m.whole()
}

// Its own way back is there, and the server goes down before anybody has said so. What comes next is refused
// before it touches anything: the same restore, or one to another moment. No restore went through here.
func TestARefusalAfterItsOwnWayBack(t *testing.T) {
	for _, next := range []string{"service", "command"} {
		m := newMomentServer(t)
		m.moment(m.sql(`UPDATE users SET name='then'`), m.sql(`UPDATE users SET name='mine'`))
		m.put("at-time", "echo 'ERROR: [082]: No space left on device' >&2; exit 82\n")
		m.put("always-ended", fmt.Sprintf(cutAfter, "default"))
		(&pglocal.Pending{To: m.to}).Save(m.home)
		if out, err := m.run("service"); err == nil || !strings.Contains(err.Error(), "killed") {
			t.Fatalf("it was not cut off: %v\n%s", err, out)
		}
		m.ways()
		why := "WAL archiving does not work"
		if next == "service" {
			m.put("at-check", "echo 'ERROR: [082]: WAL segment was not archived' >&2; exit 82\n")
		} else {
			m.to -= 9000
			why = "the earliest moment a restore can reach is "
		}
		out, _ := m.run(next)
		if !strings.Contains(out, why) || !strings.Contains(out, "The database is back to what it was before") || strings.Contains(out, "went through") || m.ways() != "" {
			t.Errorf("%s:\n%s", next, out)
		}
		m.ended(why)
		m.whole()
	}
}

// A try that failed was undone, and the next one brings the moment. That one is cut off in its look, and what
// waits says nothing of the failure any more: a database without an answer would be undone for it.
func TestALaterTryForgetsWhyTheOneBeforeItFailed(t *testing.T) {
	m := newMomentServer(t)
	m.moment(func() {}, func() {})
	m.put("at-time", "echo 'ERROR: [082]: No space left on device' >&2; exit 82\n")
	m.put("always-ended", fmt.Sprintf(cutAfter, "default"))
	(&pglocal.Pending{To: m.to}).Save(m.home)
	if out, err := m.run("service"); err == nil || !strings.Contains(err.Error(), "killed") {
		t.Fatalf("it was not cut off: %v\n%s", err, out)
	}
	if p := pglocal.ReadPending(m.home); p == nil || !strings.Contains(p.Failed, "No space left on device") {
		t.Errorf("the first one: %+v", p)
	}
	m.ways()
	m.cutInTheLook("service")
	if p := pglocal.ReadPending(m.home); p == nil || p.Failed != "" || p.Tries != 2 {
		t.Errorf("the second one: %+v", p)
	}
	if out, err := m.run("service"); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
	if ways := m.ways(); ways != "time full current" {
		t.Errorf("the ways:\n%s", ways)
	}
	m.ended("")
}

// The restore before this one brought a good moment, only nobody had looked at it to its end. When another
// moment is refused then, the database stays at the first one: it is not what it was before the two, and
// that is said.
func TestARefusalAfterAGoodMoment(t *testing.T) {
	m := newMomentServer(t)
	m.moment(m.sql(`UPDATE users SET name='then'`), func() { t.Error("it went back") })
	m.cutInTheLook("command")
	m.ways()
	m.to -= 9000
	const first = "The restore before this one went through"
	if out, err := m.run("command"); err == nil || !strings.Contains(out, "the earliest moment a restore can reach is ") || !strings.Contains(out, first) || !strings.Contains(out, "/before-restore-pitr-") {
		t.Errorf("%v\n%s", err, out)
	}
	if ways := m.ways(); ways != "" || !has(m.st, "then") {
		t.Errorf("the database is at the first moment: %v, the ways:\n%s", has(m.st, "then"), ways)
	}
	m.ended(first)
}

// The same, and the second moment is after the last change of an older timeline. pgBackRest does not begin (another
// one is at work): that is no replay that found no change after the moment, and its end is not asked for.
func TestAPgBackRestThatDoesNotBeginAfterAGoodMoment(t *testing.T) {
	m := newMomentServer(t)
	m.undid(kept{"daily", 2000, 1, 8}, kept{"after", 990, 2, 8})
	m.to = time.Now().Unix() - 1010
	m.moment(m.sql(`UPDATE users SET name='then'`), func() { t.Error("it went on to the end of the WAL") })
	m.cutInTheLook("command")
	m.ways()
	m.to++
	m.put("at-begin", "echo 'ERROR: [050]: unable to acquire lock on file' >&2; exit 50\n")
	const first = "The restore before this one went through"
	if out, err := m.run("command"); err == nil || !strings.Contains(out, "unable to acquire lock") || !strings.Contains(out, first) {
		t.Errorf("%v\n%s", err, out)
	}
	if ways := m.ways(); ways != "time daily current" || !has(m.st, "then") {
		t.Errorf("the database is at the first moment: %v, the ways:\n%s", has(m.st, "then"), ways)
	}
	m.ended(first)
}

// The first try failed half way, and so did going back (the disk was full). The second one goes
// through: that the database does not answer at once then is no reason to undo it.
func TestAGoodSecondTryThatDoesNotAnswerYet(t *testing.T) {
	m := newMomentServer(t)
	shut := m.through()
	var tries atomic.Int32
	m.moment(func() { shut.Store(tries.Add(1) > 1) }, func() {})
	for _, at := range []string{"at-time", "at-default"} {
		m.put(at, "echo 'ERROR: [082]: No space left on device' >&2; exit 82\n")
	}
	(&pglocal.Pending{To: m.to}).Save(m.home)
	hold, _ := lockWork(m.home, io.Discard)
	_, err := momentRestore(m.home, hold, io.Discard)
	hold.Close()
	if p := pglocal.ReadPending(m.home); err == nil || p == nil || p.Failed == "" || m.is("data/global/pg_control") {
		t.Fatalf("the first try: %v, waiting: %+v", err, p)
	}
	m.ways()
	cmd := m.command("service")
	said, _ := cmd.StdoutPipe()
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	m.until("it looks once more", func() bool { p := pglocal.ReadPending(m.home); return p == nil || p.Tries > 2 })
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

// PostgreSQL was down, and the moment is after its last change: then its files are those of the end of
// the WAL, and they do not say which moment they are for. A database that does not answer at once is
// looked at again all the same, and not restored once more.
func TestTheEndOfTheWALThatDoesNotAnswerYet(t *testing.T) {
	m := newMomentServer(t)
	m.archived("0000000100000000/000000010000000000000009-0a1b.zst", 430, "")
	m.to = time.Now().Unix() - 400
	m.down("damaged")
	shut := m.through()
	m.put("always-start", "grep -q recovery_target_time $S/data/postgresql.auto.conf && rm -f $S/online\n")
	m.moment(func() {}, func() { shut.Store(true) })
	(&pglocal.Pending{To: m.to}).Save(m.home)
	cmd := m.command("service")
	said, _ := cmd.StdoutPipe()
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	m.until("the third look", func() bool { p := pglocal.ReadPending(m.home); return p == nil || p.Tries > 2 })
	shut.Store(false)
	text, _ := io.ReadAll(said)
	if err := cmd.Wait(); err != nil {
		t.Errorf("%v\n%s", err, text)
	}
	if ways := m.ways(); ways != "time full current\ndefault full current" {
		t.Errorf("the ways:\n%s", ways)
	}
	m.ended("")
}

// The panel is on its way back to a database that nobody can use for now. Moved to an empty one meanwhile
// it would start empty there, and the way back would be forgotten.
func TestNoMoveToAnEmptyDatabaseWhileARestoreIsOwed(t *testing.T) {
	m := newMomentServer(t)
	here, there := os.Getenv("DUNVEX_DB"), pgtest.DSN(t)
	t.Setenv("DUNVEX_DB", "")
	writeDSN(m.home, here)
	m.empty()
	m.put("always-begin", noWayBack)
	if out, err := m.run("command"); err == nil || !strings.Contains(out, "unable to acquire lock") {
		t.Fatalf("%v\n%s", err, out)
	}
	if err := migrateToPostgres(m.home, there, false); err == nil || !strings.Contains(err.Error(), "a restore to ") || dbTarget(m.home) != here {
		t.Errorf("%v; the panel's database is the old one: %v", err, dbTarget(m.home) == here)
	}
	os.Remove(filepath.Join(m.dir, "always-begin"))
	if out, err := m.run("service"); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
	m.ended(nobody)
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
	m.ended("the panel could not look at the database as it was at that moment") // it is not said that the moment is a bad one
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
	lets(l, dsn.Host, shut)
	m.answersAt(l.Addr().String())
	return shut
}

// lets has whoever comes to l talk to the server, while that is not shut.
func lets(l net.Listener, server string, shut *atomic.Bool) {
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
}

// answersAt has the panel look for its PostgreSQL at another address.
func (m *momentServer) answersAt(address string) {
	dsn, _ := url.Parse(os.Getenv("DUNVEX_DB"))
	_, door, _ := net.SplitHostPort(address)
	tools, _ := filepath.Glob(filepath.Join(m.dir, "bin", "*"))
	for _, f := range tools {
		b, _ := os.ReadFile(f)
		os.WriteFile(f, []byte(strings.Replace(string(b), " PORT="+dsn.Port()+"\n", " PORT="+door+"\n", 1)), 0o755)
	}
	dsn.Host = address
	m.t.Setenv("DUNVEX_DB", dsn.String())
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
// that: the way back has then lost the last changes. The copy from before the restore has them, and takes
// the place of that database at once. Where it does not go in, the panel runs on without them, and says so.
func TestAWayBackThatEndsTooEarly(t *testing.T) {
	const whole, copied, partly = "The database is back to what it was before", "the copy from before it is in place now", "but not with all of it"
	for _, c := range []struct{ name, left, does, says string }{
		{"it has all", `1\t0/8000000`, "", whole},
		{"its end is missing", `1\t0/6000000`, "", copied},
		{"it left another timeline", `2\t0/8000000`, "", copied},
		{"the copy does not go in", `1\t0/6000000`, "for f in $H/backups/*.dump; do : >$f; done", partly},
		{"it is cut off before the copy is there", `1\t0/6000000`, "", copied},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newMomentServer(t)
			back := []string{`UPDATE admins SET role='owner'`}
			if c.says != whole {
				back = append(back, `UPDATE users SET name='older'`)
			}
			m.moment(m.sql(`UPDATE admins SET role='reseller'`), m.sql(back...))
			m.put("lsn", "0/7000148")
			m.put("always-last", `mkdir -p $S/data/pg_wal; printf '`+c.left+`\tno recovery target specified\n' >$S/data/pg_wal/0000000$n.history`+"\n"+c.does+"\n")
			if strings.HasPrefix(c.name, "it is cut off") {
				m.put("always-ended", fmt.Sprintf(cutAfter, "default"))
				if out, err := m.run("command"); err == nil || !strings.Contains(err.Error(), "killed") || !has(m.st, "older") {
					t.Fatalf("it was not cut off there: %v\n%s", err, out)
				}
			}
			if out, err := m.run("command"); err == nil || !strings.Contains(out, c.says) || strings.Contains(out, partly) && c.says == whole {
				t.Errorf("%v\n%s", err, out)
			}
			m.ended(nobody)
			m.ended(c.says)
			if c.says == partly {
				if !has(m.st, "older") {
					t.Error("the panel lost what came back")
				}
				return
			}
			m.whole()
		})
	}
}

// Nobody can say which timeline a database was on that was down before the restore had begun: then the end
// of the newest one is what it was.
func TestTheWayBackOfADatabaseThatWasDown(t *testing.T) {
	m := newMomentServer(t)
	m.down("")
	m.put("always-last", `mkdir -p $S/data/pg_wal; printf '2\t0/8000000\tno recovery target specified\n' >$S/data/pg_wal/0000000$n.history`+"\n")
	m.to -= 9000                                        // out of reach
	(&pglocal.Pending{To: m.to, Tries: 1}).Save(m.home) // cut off before it touched anything
	if out, err := m.run("service"); err != nil || strings.Contains(out, "but not with all of it") {
		t.Errorf("%v\n%s", err, out)
	}
	if ways := m.ways(); ways != "default full current" {
		t.Errorf("the ways:\n%s", ways)
	}
	m.ended("The database is back to what it was before")
	m.whole()
}

// PostgreSQL had stopped before the moment for another reason, and with all of the WAL it is past it. The way
// back from that does not begin, and PostgreSQL starts anew meanwhile, so that it does not know any more how far
// it is: its files do not pass for those of the moment all the same.
func TestTheEndOfTheWALThatIsNotTheMoment(t *testing.T) {
	m := newMomentServer(t)
	m.undid(kept{"daily", 2000, 1, 8}, kept{"after", 990, 2, 8})
	m.to = time.Now().Unix() - 1010
	m.put("goes-on", "")
	m.put("always-start", "grep -q default $S/way || rm -f $S/online\n")
	m.put("always-begin", "[ $set != after ] || { echo 'ERROR: [050]: unable to acquire lock on file' >&2; exit 50; }\n")
	if out, err := m.run("command"); err == nil || !strings.Contains(out, "PostgreSQL did not stop at that moment") || !strings.Contains(out, "unable to acquire lock") {
		t.Fatalf("%v\n%s", err, out)
	}
	if ways := m.ways(); ways != "time daily current\ndefault daily current\ndefault after current" {
		t.Fatalf("the ways:\n%s", ways)
	}
	m.put("way", "default\n") // PostgreSQL stays up now
	os.Remove(filepath.Join(m.dir, "goes-on"))
	os.Remove(filepath.Join(m.dir, "always-begin"))
	if out, err := m.run("service"); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
	if ways := m.ways(); ways != "default\ntime daily current" {
		t.Errorf("the ways:\n%s", ways)
	}
	m.ended("")
}

// A backup that was taken while PostgreSQL was down does not say which timeline it is on: that is no reason
// to refuse every restore. Nor is what comes back taken for what was there, where nobody says it at all.
func TestABackupWithoutATimeline(t *testing.T) {
	for _, down := range []bool{false, true} {
		m := newMomentServer(t)
		if down {
			m.down("")
		}
		at := time.Now().Unix() - 3600
		m.put("info", fmt.Sprintf(`[{"archive":[{"id":"17-1"}],"backup":[{"archive":{"start":null,"stop":null},"label":"offline","lsn":null,"timestamp":{"start":%d,"stop":%d},"type":"full"}],"status":{"code":0,"message":"ok"}}]`, at, at))
		(&pglocal.Pending{To: m.to}).Save(m.home)
		if out, err := m.run("service"); err != nil {
			t.Errorf("down %v: %v\n%s", down, err, out)
		}
		if ways := m.ways(); ways != "time offline current" {
			t.Errorf("down %v: the ways:\n%s", down, ways)
		}
		m.ended("")
	}
}

// The archive knows nothing of the timeline that the database is on (its history did not get there): the
// way back that it knows of leads to what the database was before an earlier restore. That is none.
func TestNoWayBackToAnotherTimeline(t *testing.T) {
	m := newMomentServer(t)
	m.undid(kept{"after", 990, 2, 8})
	m.on(3)
	(&pglocal.Pending{To: m.to}).Save(m.home)
	if out, err := m.run("service"); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
	if did := m.did(); did != "check\nbackup incr\npg start" {
		t.Errorf("done:\n%s", did)
	}
	m.ended("no backup leads to what the database is now")
	m.whole()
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
