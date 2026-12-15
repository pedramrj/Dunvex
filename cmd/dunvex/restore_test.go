package main

import (
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/backup"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/store"
	_ "modernc.org/sqlite"
)

// workingPanel is a panel with an owner and a user, as `dunvex` commands find it.
func workingPanel(t *testing.T) (home string, st *store.Store) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("DUNVEX_DB", pgtest.DSN(t))
	st, err := openStore(home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	st.UpsertAdmin("boss", "hash")
	if err := st.CreateUser(&store.User{Name: "mine", UUID: "m", SubToken: "m"}); err != nil {
		t.Fatal(err)
	}
	return home, st
}

// oldDatabase is a Dunvex database from before PostgreSQL with these rows.
func oldDatabase(t *testing.T, rows ...string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(file))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range append([]string{
		`CREATE TABLE settings(key TEXT PRIMARY KEY, value TEXT NOT NULL)`,
		`CREATE TABLE admins(id INTEGER PRIMARY KEY AUTOINCREMENT, username TEXT NOT NULL UNIQUE, password_hash TEXT NOT NULL, created_at INTEGER NOT NULL)`,
		`CREATE TABLE users(id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL UNIQUE, uuid TEXT NOT NULL, password TEXT NOT NULL, sub_token TEXT NOT NULL UNIQUE, created_at INTEGER NOT NULL)`,
		`CREATE TABLE inbounds(id INTEGER PRIMARY KEY AUTOINCREMENT, preset TEXT NOT NULL, port INTEGER NOT NULL, created_at INTEGER NOT NULL)`,
	}, rows...) {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	return file
}

var theirs = []string{`INSERT INTO admins(username,password_hash,created_at) VALUES('their-boss','h',1)`,
	`INSERT INTO users(name,uuid,password,sub_token,created_at) VALUES('theirs','u','p','t',1)`}

func has(st *store.Store, user string) bool { _, err := st.UserByName(user); return err == nil }

// The service's own start does a restore staged for it, once it has stopped. Any
// other command (the SSH menu opening at that moment) must not: the panel would
// still be writing to the database it replaces.
func TestOnlyThePanelDoesAStagedRestore(t *testing.T) {
	home, st := workingPanel(t)
	data, err := os.ReadFile(oldDatabase(t, theirs...))
	if err != nil {
		t.Fatal(err)
	}
	if err := backup.Stage(home, data, "monday.db", ""); err != nil {
		t.Fatal(err)
	}
	st2, err := openStore(home)
	if err != nil {
		t.Fatal(err)
	}
	st2.Close()
	if !has(st, "mine") || has(st, "theirs") {
		t.Fatal("a command did the restore")
	}
	st3, err := openService(home)
	if err != nil {
		t.Fatal(err)
	}
	defer st3.Close()
	if has(st3, "mine") || !has(st3, "theirs") {
		t.Fatal("the panel started without the restore")
	}
	if o := backup.LastRestore(st3); o == nil || o.Error != "" || o.From != "monday.db" {
		t.Errorf("%+v", o)
	}
}

// What `dunvex db restore` cannot restore, it refuses before it copies, stops
// or changes anything, and it says what the file is.
func TestDBRestoreRefuses(t *testing.T) {
	home, st := workingPanel(t)
	dir := t.TempDir()
	photo := filepath.Join(dir, "photo.jpg")
	os.WriteFile(photo, []byte("\xff\xd8\xff\xe0 not a backup"), 0o600)
	for _, c := range []struct{ file, want string }{
		{"../../internal/migrate/testdata/hiddify-full.json", "backup of Hiddify Manager, not of Dunvex: bring its 12 users"},
		{oldDatabase(t, theirs[1]), store.ErrNoOwner.Error()},
		{photo, store.ErrNotDunvex.Error()},
		{filepath.Join(dir, "missing.tar"), "missing.tar"},
	} {
		if err := dbRestore(home, c.file); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", filepath.Base(c.file), err, c.want)
		}
		if left, _ := filepath.Glob(filepath.Join(home, "backups", "*")); len(left) != 0 {
			t.Errorf("%s: copies made for nothing: %v", filepath.Base(c.file), left)
		}
	}
	if !has(st, "mine") || st.NoAdmin() || setupLink(st, "x") != "" {
		t.Error("the panel changed")
	}
}

func TestDBRestore(t *testing.T) {
	home, st := workingPanel(t)
	if err := st.CheckTools(); err != nil {
		t.Skip("no pg_dump / pg_restore here (embedded PostgreSQL has none): ", err)
	}
	if err := dbRestore(home, oldDatabase(t, theirs...)); err != nil {
		t.Fatal(err)
	}
	if has(st, "mine") || !has(st, "theirs") {
		t.Error("not restored")
	}
	safety, _ := filepath.Glob(filepath.Join(home, "backups", "before-restore-*.dump"))
	if len(safety) != 1 {
		t.Fatalf("safety copies: %v", safety)
	}
	// and back again, from the copy it made
	if err := dbRestore(home, safety[0]); err != nil {
		t.Fatal(err)
	}
	if !has(st, "mine") || has(st, "theirs") {
		t.Error("the safety copy does not bring the panel back")
	}
}

// The service is stopped while `dunvex db restore` works. The SSH connection of
// a phone that is put away then, or Ctrl+C, must not end the command there: the
// panel would stay down.
func TestDBRestoreOutlivesItsTerminal(t *testing.T) {
	if home := os.Getenv("DUNVEX_TEST_RESTORE_HOME"); home != "" { // the command, in a process of its own
		if err := dbRestore(home, os.Getenv("DUNVEX_TEST_RESTORE_FILE")); err != nil {
			t.Fatal(err)
		}
		return
	}
	home, st, env, did := withService(t, "kill -HUP $PPID; kill -INT $PPID; sleep 0.2") // loses the terminal while it stops the service
	out, err := runRestore(t, env, home, oldDatabase(t, theirs...))
	if err != nil {
		t.Errorf("the command: %v\n%s", err, out)
	}
	if b, _ := os.ReadFile(did); string(b) != "stop\nstart\n" {
		t.Errorf("the service: %q", b)
	}
	if has(st, "mine") || !has(st, "theirs") {
		t.Error("not restored")
	}
}

// withService is workingPanel as a service that runs: stop is what `systemctl
// stop` does (in sh), and the file did notes each stop and start.
func withService(t *testing.T, stop string) (home string, st *store.Store, env []string, did string) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("only Linux has the service")
	}
	home, st = workingPanel(t)
	if err := st.CheckTools(); err != nil {
		t.Skip("no pg_dump / pg_restore here (embedded PostgreSQL has none): ", err)
	}
	bin := t.TempDir()
	did = filepath.Join(bin, "did")
	os.WriteFile(filepath.Join(bin, "systemctl"), fmt.Appendf(nil, `#!/bin/sh
case "$1" in
is-active) echo active ;;
show) echo DUNVEX_HOME=%s ;;
stop) echo stop >>%[2]s; %[3]s ;;
*) echo "$1" >>%[2]s ;;
esac
`, home, did, stop), 0o755)
	return home, st, []string{"PATH=" + bin + ":" + os.Getenv("PATH")}, did
}

// runRestore is `dunvex db restore <file>` in a process of its own.
func runRestore(t *testing.T, env []string, home, file string) ([]byte, error) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestDBRestoreOutlivesItsTerminal$")
	cmd.Env = append(append(os.Environ(), env...), "DUNVEX_TEST_RESTORE_HOME="+home, "DUNVEX_TEST_RESTORE_FILE="+file)
	return cmd.CombinedOutput()
}

// A service that does not stop still writes to the database: nothing is
// restored under it.
func TestNoDBRestoreUnderARunningService(t *testing.T) {
	home, st, env, did := withService(t, "echo 'Job for dunvex.service canceled.' >&2; exit 1")
	out, err := runRestore(t, env, home, oldDatabase(t, theirs...))
	if err == nil || !strings.Contains(string(out), "nothing was changed") || !strings.Contains(string(out), "canceled") {
		t.Errorf("the command: %v\n%s", err, out)
	}
	if b, _ := os.ReadFile(did); string(b) != "stop\nstart\n" {
		t.Errorf("the service: %q", b)
	}
	if !has(st, "mine") || has(st, "theirs") {
		t.Error("restored all the same")
	}
	st2, err := openService(home)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	if !has(st2, "mine") || has(st2, "theirs") {
		t.Error("the next start does the restore that was called off")
	}
}

// A command that is killed in the middle (the server loses power, say) leaves
// the restore to the next start of the service.
func TestAKilledDBRestoreIsFinishedByTheNextStart(t *testing.T) {
	home, st, env, _ := withService(t, "true")
	file := filepath.Join(t.TempDir(), "monday.dump")
	if err := st.Backup(file); err != nil {
		t.Fatal(err)
	}
	st.CreateUser(&store.User{Name: "later", UUID: "l", SubToken: "l"})
	// a pg_restore that kills the command where the load should begin
	bin := t.TempDir()
	os.WriteFile(filepath.Join(bin, "pg_restore"), []byte(`#!/bin/sh
case " $* " in *" --single-transaction "*) kill -KILL $PPID; exit 1 ;; esac
for d in /usr/lib/postgresql/*/bin /usr/pgsql-*/bin; do [ -x "$d/pg_restore" ] && real="$d/pg_restore"; done
exec "${real:-pg_restore}" "$@"
`), 0o755)
	out, err := runRestore(t, append(env, "DUNVEX_PG_BIN="+bin), home, file)
	if err == nil || !strings.Contains(err.Error(), "killed") {
		t.Fatalf("the command: %v\n%s", err, out)
	}
	if !has(st, "later") {
		t.Fatal("the database changed before the load")
	}
	st2, err := openService(home)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	if !has(st2, "mine") || has(st2, "later") {
		t.Error("the next start did not finish the restore")
	}
	if o := backup.LastRestore(st2); o == nil || o.Error != "" || o.From != "monday.dump" {
		t.Errorf("%+v", o)
	}
}

// Of two restores asked for, the last one counts: what the panel had staged
// before must not go on top of it at the next start.
func TestDBRestoreReplacesAStagedOne(t *testing.T) {
	home, st := workingPanel(t)
	if err := st.CheckTools(); err != nil {
		t.Skip("no pg_dump / pg_restore here (embedded PostgreSQL has none): ", err)
	}
	monday, err := os.ReadFile(oldDatabase(t, theirs...))
	if err != nil {
		t.Fatal(err)
	}
	if err := backup.Stage(home, monday, "monday.db", ""); err != nil {
		t.Fatal(err)
	}
	if err := dbRestore(home, oldDatabase(t, theirs[0], strings.ReplaceAll(theirs[1], "'theirs'", "'tuesdays'"))); err != nil {
		t.Fatal(err)
	}
	st2, err := openService(home)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	if !has(st2, "tuesdays") || has(st2, "theirs") {
		t.Error("the next start put the older one on top")
	}
}

// The setup link hands the panel to whoever opens it: no link while the
// database cannot say whether there is an owner.
func TestNoSetupLinkWithoutAnAnswer(t *testing.T) {
	_, st := workingPanel(t)
	st.SetSetting("setup_token", "the-token")
	st.DB.Exec(`ALTER TABLE admins RENAME TO admins_away`)
	if l := setupLink(st, "http://panel/"); l != "" {
		t.Error("a setup link for a panel that may have an owner")
	}
	st.SetSetting("setup_token", "")
	if _, _, created := ensureDefaults(st); created || st.GetSetting("setup_token", "") != "" {
		t.Error("first-run setup was opened for a panel that may have an owner")
	}
}
