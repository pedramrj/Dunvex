package server

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/pglocal"
	"github.com/pedramrj/dunvex/internal/store"
)

// momentsHere gives the panel point-in-time recovery, with a backup from an hour ago: stand-ins
// for the commands of PostgreSQL and pgBackRest, in the folder that it returns.
func momentsHere(t *testing.T, st *store.Store) (dir string) {
	t.Helper()
	dir = t.TempDir()
	dsn, err := url.Parse(st.DSN())
	if err != nil {
		t.Fatal(err)
	}
	ago := time.Now().Unix() - 3600
	for name, content := range map[string]string{
		"bin/pg_lsclusters": "#!/bin/sh\necho '17 main " + dsn.Port() + " online postgres " + dir + "/data " + dir + "/log'\n",
		"bin/runuser":       "#!/bin/sh\nshift 3; exec \"$@\"\n",
		"bin/psql":          "#!/bin/sh\ncat >/dev/null\n",
		"bin/pgbackrest":    "#!/bin/sh\ncase \"$*\" in *info*) cat " + dir + "/info ;; *) echo '{}' ;; esac\n",
		"info": fmt.Sprintf(`[{"archive":[{"id":"17-1"}],"backup":[{"archive":{"start":"000000010000000000000005"},"label":"full","timestamp":{"start":%d,"stop":%d},"type":"full"}],"status":{"code":0,"message":"ok"}}]`,
			ago, ago),
		"pgbackrest.conf":                      "",
		"data/pg_wal/000000010000000000000006": "",
	} {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", filepath.Join(dir, "bin")+":"+os.Getenv("PATH"))
	root, conf := pglocal.Root, pglocal.ConfDir
	pglocal.Root, pglocal.ConfDir = func() bool { return true }, dir
	t.Cleanup(func() { pglocal.Root, pglocal.ConfDir = root, conf })
	return dir
}

// The page does not stage a restore to a moment that the disk has no room for: the panel
// would restart for nothing.
func TestTheDiskHasNoRoomForThatMoment(t *testing.T) {
	srv, st, owner, _ := safetyServer(t)
	dir, now := momentsHere(t, st), time.Now().Unix()
	for _, c := range []struct {
		segment int64 // the size of one of the WAL's
		code    int
		waits   bool
	}{{1 << 40, 409, false}, {1 << 10, 200, true}} {
		if err := os.Truncate(filepath.Join(dir, "data/pg_wal/000000010000000000000006"), c.segment); err != nil {
			t.Fatal(err)
		}
		code, out := owner.do("POST", "/backups/pitr/restore", map[string]any{"to": now - 60})
		msg, _ := out["error"].(string)
		if code != c.code || (pglocal.ReadPending(srv.Home) != nil) != c.waits || strings.Contains(msg, " more on the disk of ") == c.waits {
			t.Errorf("%d: %d %q, waiting: %v", c.segment, code, msg, pglocal.ReadPending(srv.Home))
		}
	}
}

// The owner hears that the archive stopped, once, and that it goes on: in the panel, and in
// Telegram, which passes on what has to do with backups.
func TestTheOwnerIsToldOfAnArchiveThatStopped(t *testing.T) {
	srv, st, owner, _ := safetyServer(t)
	dir := momentsHere(t, st)
	put := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	ready := "data/pg_wal/archive_status/000000010000000000000006.ready"
	os.MkdirAll(filepath.Join(dir, "data/pg_wal/archive_status"), 0o755)
	put(ready, "")
	at := time.Now().Add(-time.Hour)
	os.Chtimes(filepath.Join(dir, ready), at, at)
	put("bin/psql", "#!/bin/sh\ncase \"$(cat)\" in *postmaster_start_time*) echo 'f|1000|0|pgbackrest --config="+dir+"/pgbackrest.conf --stanza=dunvex archive-push %p' ;; esac\n")
	put("bin/pgbackrest", "#!/bin/sh\ncase \"$*\" in *info*) cat "+dir+"/info ;; *archive-push*) echo 'ERROR: [039]: something is wrong'; exit 39 ;; esac\n")
	told := func() (news []string) {
		for _, e := range st.Events(100) {
			if strings.Contains(e.Message, "WAL archiving") || strings.Contains(e.Message, "point-in-time backup") {
				news = append(news, e.Kind+": "+e.Message)
			}
		}
		return news
	}
	for range 3 {
		if err := srv.PITRTick(t.Context()); err != nil {
			t.Error(err)
		}
		srv.PITRWatch()
	}
	if news := told(); len(news) != 1 || !strings.HasPrefix(news[0], "backup: WAL archiving does not work: pgbackrest archive-push: exit status 39: [039]: something is wrong. ") {
		t.Errorf("the owner is told:\n%s", strings.Join(news, "\n"))
	}
	_, page := owner.do("GET", "/backups/pitr", nil)
	if why, _ := page["why"].(string); page["state"] != "fails" || !strings.Contains(why, "something is wrong") {
		t.Errorf("the page: %v", page)
	}
	for _, path := range []string{"/backups/pitr/restore", "/backups/pitr/backup"} {
		if code, out := owner.do("POST", path, map[string]any{"to": time.Now().Unix() - 60}); code != 409 || pglocal.ReadPending(srv.Home) != nil {
			t.Errorf("%s: %d %v", path, code, out)
		}
	}
	// pgBackRest itself may say nothing any more: the page says why all the same
	tool, _ := os.ReadFile(filepath.Join(dir, "bin/pgbackrest"))
	put("bin/pgbackrest", "#!/bin/sh\necho 'ERROR: [041]: closed'; exit 41\n")
	if _, page := owner.do("GET", "/backups/pitr", nil); page["state"] != "fails" || !strings.Contains(fmt.Sprint(page["why"]), "something is wrong") || page["reason"] == nil {
		t.Errorf("the page without pgBackRest: %v", page)
	}
	if code, out := owner.do("POST", "/backups/pitr/restore", map[string]any{"to": time.Now().Unix() - 60}); code != 409 {
		t.Errorf("a restore without pgBackRest: %d %v", code, out)
	}
	put("bin/pgbackrest", string(tool))
	os.Remove(filepath.Join(dir, ready))
	srv.PITRWatch()
	if news := told(); len(news) != 2 || !strings.HasPrefix(news[0], "backup: WAL archiving works again") {
		t.Errorf("then the owner is told:\n%s", strings.Join(news, "\n"))
	}
	if _, page := owner.do("GET", "/backups/pitr", nil); page["state"] != "on" {
		t.Errorf("the page: %v", page)
	}
}

// What the owner is told when the state of the archive changes.
func TestNewsOfTheArchive(t *testing.T) {
	on, fails := pglocal.Archive{State: "on"}, pglocal.Archive{State: "fails", Why: "x", Waits: 3 << 20, Free: 5 << 30}
	stopped, off, begun := pglocal.Archive{State: "paused", Why: "x"}, pglocal.Archive{State: "off"}, pglocal.Archive{State: "on", Begun: true}
	others := pglocal.Archive{State: "others"}
	for _, c := range []struct {
		was, now pglocal.Archive
		want     string // what it begins with
	}{
		{pglocal.Archive{}, on, ""}, {on, on, ""}, {fails, fails, ""}, {stopped, stopped, ""}, {on, pglocal.Archive{}, ""},
		{on, fails, "WAL archiving does not work: x. PostgreSQL keeps the WAL for it (3.00 MiB now, 5.00 GiB free)"},
		{pglocal.Archive{}, fails, "WAL archiving does not work: x."},
		{fails, stopped, "WAL archiving is paused, so that the WAL does not fill the disk: x."},
		{fails, on, "WAL archiving works again"},
		{stopped, begun, "WAL archiving works now, from a new backup on"},
		{pglocal.Archive{}, begun, "WAL archiving works now, from a new backup on"},
		{stopped, on, "WAL archiving works now, from a new backup on"}, // dunvex db pitr enable had it go on
		{off, on, "WAL archiving works now, from a new backup on"}, {on, off, ""}, {pglocal.Archive{}, off, ""},
		{others, on, "WAL archiving works now, from a new backup on"}, {on, others, ""}, {pglocal.Archive{}, others, ""},
	} {
		got := archiveNews(c.was, c.now)
		if !strings.HasPrefix(got, c.want) || (got == "") != (c.want == "") {
			t.Errorf("%s to %s: %q, want %q", c.was.State, c.now.State, got, c.want)
		}
		if strings.Contains(got, "nothing is missing") { // it may have been switched off and on meanwhile
			t.Errorf("%s to %s: the panel does not know that: %q", c.was.State, c.now.State, got)
		}
	}
}

// A restore to a moment would not reach the changes since the archive let go of them.
func TestNoRestoreWhileTheArchiveIsPaused(t *testing.T) {
	srv, st, owner, _ := safetyServer(t)
	dir := momentsHere(t, st)
	os.WriteFile(filepath.Join(dir, "bin/psql"), []byte("#!/bin/sh\ncase \"$(cat)\" in *postmaster_start_time*) echo 'f|1000|0|/bin/true # Dunvex: paused' ;; esac\n"), 0o755)
	for _, path := range []string{"/backups/pitr/restore", "/backups/pitr/backup"} {
		if code, out := owner.do("POST", path, map[string]any{"to": time.Now().Unix() - 60}); code != 409 || pglocal.ReadPending(srv.Home) != nil {
			t.Errorf("%s: %d %v", path, code, out)
		}
	}
	if _, page := owner.do("GET", "/backups/pitr", nil); page["state"] != "paused" {
		t.Errorf("the page: %v", page)
	}
	// archive_mode is off: there is nothing to restore from, whatever the config says
	os.WriteFile(filepath.Join(dir, "bin/psql"), []byte("#!/bin/sh\ncase \"$(cat)\" in *postmaster_start_time*) echo 'f|1000|0|(disabled)' ;; esac\n"), 0o755)
	if _, page := owner.do("GET", "/backups/pitr", nil); page["enabled"] != false || !strings.HasPrefix(fmt.Sprint(page["reason"]), "off: ") {
		t.Errorf("the page of one that is off: %v", page)
	}
	// or it is on, in a way of the owner's own: then there is nothing to turn on
	os.WriteFile(filepath.Join(dir, "bin/psql"), []byte("#!/bin/sh\ncase \"$(cat)\" in *postmaster_start_time*) echo 'f|1000|0|wal-g wal-push %p' ;; *archive_mode*) echo on ;; *archive_command*) echo 'wal-g wal-push %p' ;; esac\n"), 0o755)
	if _, page := owner.do("GET", "/backups/pitr", nil); page["enabled"] != false || !strings.HasPrefix(fmt.Sprint(page["reason"]), "PostgreSQL archives its WAL in a way of its own") {
		t.Errorf("the page of one with an archive of its own: %v", page)
	}
}
