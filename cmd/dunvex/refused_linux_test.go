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

// Nor is a database put back when pgBackRest does not begin at all: another one is at work.
func TestAPgBackRestThatDoesNotBeginTouchesNothing(t *testing.T) {
	for _, left := range byHand {
		m := newMomentServer(t)
		m.put("data/postgresql.auto.conf", left)
		m.put("at-begin", "echo 'ERROR: [050]: unable to acquire lock on file' >&2; exit 50\n")
		(&pglocal.Pending{To: m.to}).Save(m.home)
		if out, err := m.run("service"); err != nil {
			t.Errorf("%v\n%s", err, out)
		}
		if ways := m.ways(); ways != "time full current" {
			t.Errorf("the ways:\n%s", ways)
		}
		m.ended("unable to acquire lock")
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
