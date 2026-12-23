package main

import (
	"encoding/json"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/pglocal"
)

// byHand is what a restore that somebody has made with pgBackRest himself, long ago, has left in
// PostgreSQL's settings: of the files of a backup alone, or of all of the WAL.
var byHand = []string{"restore_command = 'x'\nrecovery_target = 'immediate'\n", "restore_command = 'x'\n"}

// A restore that is refused has not touched the database, whatever stands in its settings: nobody puts
// that one back for it, least of all from an archive that does not work. Nor does the panel stay down.
func TestARefusedMomentTouchesNothing(t *testing.T) {
	for why, refuse := range map[string]func(m *momentServer){
		"WAL archiving does not work": func(m *momentServer) {
			m.put("always-check", "echo 'ERROR: [082]: WAL segment was not archived' >&2; exit 82\n")
		},
		"that moment is in the future":            func(m *momentServer) { m.to += 3600 },
		"the earliest moment a restore can reach": func(m *momentServer) { m.to -= 9000 },
	} {
		for tries, left := range byHand { // at once, and after one that was cut off while it made its copy
			m := newMomentServer(t)
			m.put("data/postgresql.auto.conf", left)
			refuse(m)
			(&pglocal.Pending{To: m.to, Tries: tries}).Save(m.home)
			if out, err := m.run("service"); err != nil || !strings.Contains(out, why) || strings.Contains(out, "back to what it was") {
				t.Errorf("%s, try %d: %v\n%s", why, tries+1, err, out)
			}
			if ways, did := m.ways(), m.did(); ways != "" || strings.Contains(did, "pg stop") {
				t.Errorf("%s, try %d: it did\n%s\nand restored\n%s", why, tries+1, did, ways)
			}
			if set := m.read("data/postgresql.auto.conf"); set != strings.TrimSpace(left) {
				t.Errorf("%s, try %d: PostgreSQL's settings are\n%s", why, tries+1, set)
			}
			var how pitrResult
			json.Unmarshal([]byte(m.st.GetSetting(keyPITRLast, "")), &how)
			if p := pglocal.ReadPending(m.home); p != nil || !strings.Contains(how.Error, why) {
				t.Errorf("%s, try %d: waiting: %+v, and the panel says %+v", why, tries+1, p, how)
			}
			m.whole()
		}
	}
}

// Nor is a database put back when pgBackRest does not begin at all: another one is at work. Nor one with
// which PostgreSQL does not start any more, or lets nobody in: its files stay what they are, and the panel
// does not ask for them again by itself.
func TestAPgBackRestThatDoesNotBeginTouchesNothing(t *testing.T) {
	for state, get := range map[string]func(m *momentServer, p *pglocal.Pending){
		"it runs":           func(*momentServer, *pglocal.Pending) {},
		"it does not start": func(m *momentServer, _ *pglocal.Pending) { m.down("x") },
		"it lets nobody in": func(m *momentServer, p *pglocal.Pending) { m.put("deaf", ""); p.NoCopy = "it lets nobody in" },
	} {
		for i, left := range append([]string{""}, byHand...) {
			m, p := newMomentServer(t), &pglocal.Pending{}
			m.put("data/postgresql.auto.conf", left)
			m.put("at-begin", "echo 'ERROR: [050]: unable to acquire lock on file' >&2; exit 50\n")
			get(m, p)
			control := m.read("data/global/pg_control")
			p.To = m.to
			p.Save(m.home)
			out, err := m.run("service")
			if err != nil || !strings.Contains(out, "unable to acquire lock") || strings.Contains(out, "back to what it was") {
				t.Errorf("%s, %d: %v\n%s", state, i, err, out)
			}
			if ways, now := m.ways(), m.read("data/global/pg_control"); ways != "time full current" || now != control {
				t.Errorf("%s, %d: the control file is %q, and the ways:\n%s", state, i, now, ways)
			}
			if set := m.read("data/postgresql.auto.conf"); state != "it runs" && set != strings.TrimSpace(left) {
				t.Errorf("%s, %d: PostgreSQL's settings are\n%s", state, i, set)
			}
			if state != "it runs" { // it does not answer, so those of the one by hand stay
				m.put("data/postgresql.auto.conf", "")
			}
			if state != "it does not start" { // that one has no panel to say it to
				m.ended("unable to acquire lock")
			} else if p := pglocal.ReadPending(m.home); p != nil {
				t.Errorf("%s, %d: it still waits: %+v", state, i, p)
			}
			m.whole()
		}
	}
}

// The disk is full: neither do the settings of the one by hand go out of PostgreSQL's, nor can the restore
// be noted. It has not begun then.
func TestARestoreThatCannotBeNotedTouchesNothing(t *testing.T) {
	for i, left := range byHand {
		m := newMomentServer(t)
		m.put("data/postgresql.auto.conf", left)
		(&pglocal.Pending{To: m.to}).Save(m.home)
		m.put("always-check", "mkdir -p $H/pitr.pending.part; touch $S/full\n")
		out, _ := m.run("service")
		if !strings.Contains(out, "no restore: ") || strings.Contains(out, "back to what it was") {
			t.Errorf("%d:\n%s", i, out)
		}
		if ways, did := m.ways(), m.did(); ways != "" || strings.Contains(did, "pg stop") {
			t.Errorf("%d: it did\n%s\nand restored\n%s", i, did, ways)
		}
		m.whole()
	}
}

// The moment is the very second that somebody has once gone back to by hand. It is not there already for
// that.
func TestAMomentThatWasRestoredByHandOnce(t *testing.T) {
	m := newMomentServer(t)
	m.put("data/postgresql.auto.conf", "restore_command = 'x'\nrecovery_target_time = '"+time.Unix(m.to, 0).UTC().Format("2006-01-02 15:04:05-07")+"'\n")
	(&pglocal.Pending{To: m.to, Tries: 1}).Save(m.home) // cut off while it made its copy
	if out, err := m.run("service"); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
	if ways := m.ways(); ways != "time full current" {
		t.Errorf("the ways:\n%s", ways)
	}
	m.ended("")
}

// A command waits until PostgreSQL answers, while a restore replays the WAL. What answers then is the
// database of the moment, which may be thrown away yet: the command does not get it.
func TestACommandThatWaitsForTheMoment(t *testing.T) {
	m := newMomentServer(t)
	dsn, _ := url.Parse(os.Getenv("DUNVEX_DB"))
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	door, server := l.Addr().String(), dsn.Host
	l.Close() // nobody answers there
	m.answersAt(door)
	(&pglocal.Pending{To: m.to, Tries: 1}).Save(m.home) // it makes its copy
	time.AfterFunc(time.Second, func() {
		(&pglocal.Pending{To: m.to, Tries: 1, Line: 1}).Save(m.home)
		m.put("data/postgresql.auto.conf", "restore_command = 'x'\n")
		if l, err := net.Listen("tcp", door); err != nil {
			t.Error(err)
		} else {
			t.Cleanup(func() { l.Close() })
			lets(l, server, &atomic.Bool{})
		}
	})
	if st, err := openStore(m.home); err == nil || !strings.Contains(err.Error(), "a restore to ") {
		t.Errorf("a command opens it: %v", err)
		if err == nil {
			st.Close()
		}
	}
	os.Remove(filepath.Join(m.home, "pitr.pending"))
}
