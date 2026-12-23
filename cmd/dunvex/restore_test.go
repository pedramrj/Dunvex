package main

import (
	"bufio"
	"bytes"
	"cmp"
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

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
	// its backups say which release made them (store.Newer), whatever the restored one said
	if got := st3.GetSetting(store.KeyRelease, ""); got != Version {
		t.Errorf("the release that runs: %q, want %q", got, Version)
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
		if err := dbRestore(home, c.file, false); err == nil || !strings.Contains(err.Error(), c.want) {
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
	if err := dbRestore(home, oldDatabase(t, theirs...), false); err != nil {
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
	if err := dbRestore(home, safety[0], false); err != nil {
		t.Fatal(err)
	}
	if !has(st, "mine") || has(st, "theirs") {
		t.Error("the safety copy does not bring the panel back")
	}
}

// No copy of a damaged database can be kept first. The refusal names the way on, which
// is taken only when it is asked for.
func TestDBRestoreOfADamagedDatabase(t *testing.T) {
	home, st := workingPanel(t)
	if err := st.CheckTools(); err != nil {
		t.Skip("no pg_dump / pg_restore here (embedded PostgreSQL has none): ", err)
	}
	pgtest.Damage(t, st.DSN(), "events")
	file := oldDatabase(t, theirs...)
	err := dbCmd(home, []string{"restore", file})
	if err == nil || !strings.HasPrefix(err.Error(), "no restore: the database is damaged: ERROR: invalid page") || !strings.Contains(err.Error(), "dunvex db restore --no-copy <file>") {
		t.Errorf("it says %v", err)
	}
	if !has(st, "mine") || has(st, "theirs") {
		t.Error("the refused restore changed the panel")
	}
	if err := dbCmd(home, []string{"restore", "--no-copy", file}); err != nil {
		t.Fatal(err)
	}
	if has(st, "mine") || !has(st, "theirs") || st.Damaged() != nil {
		t.Errorf("not restored: %v", st.Damaged())
	}
	if left, _ := filepath.Glob(filepath.Join(home, "backups", "*")); len(left) != 0 {
		t.Errorf("left in the backups: %v", left)
	}
	// it is sound again: the next one keeps a copy
	if err := dbCmd(home, []string{"restore", oldDatabase(t, theirs[0])}); err != nil {
		t.Fatal(err)
	}
	if kept, _ := filepath.Glob(filepath.Join(home, "backups", "before-restore-*.dump")); len(kept) != 1 {
		t.Errorf("copies: %v", kept)
	}
}

// Where PostgreSQL looks first is damaged: the database does not open, and no backup can go
// into it, with a copy or without. The refusal names what still helps.
func TestDBRestoreOfADatabaseThatDoesNotOpen(t *testing.T) {
	home, st := workingPanel(t)
	var version string
	if err := st.DB.QueryRow(`SELECT current_setting('data_directory') || '/base/' || oid || '/PG_VERSION' FROM pg_database WHERE datname = current_database()`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(version); err != nil {
		t.Skip("the test server keeps its files elsewhere: ", err)
	}
	file := oldDatabase(t, theirs...)
	for _, args := range [][]string{{"restore", file}, {"restore", "--no-copy", file}} {
		err := dbCmd(home, args)
		if err == nil || !strings.Contains(err.Error(), "is not a valid data directory") || !strings.Contains(err.Error(), "dunvex db pitr restore --to <moment>") {
			t.Errorf("%s: it says %v", args[1], err)
		}
	}
}

// The service is stopped while `dunvex db restore` works. Losing the SSH
// connection then must not end the command there: the panel would stay down. A
// phone that is put away hangs up on it. Without a terminal (`ssh server "dunvex
// db restore …"`, or `| tee`) there is nobody to read what it prints any more.
func TestDBRestoreOutlivesItsTerminal(t *testing.T) {
	if home := os.Getenv("DUNVEX_TEST_RESTORE_HOME"); home != "" { // the command, in a process of its own
		if err := dbRestore(home, os.Getenv("DUNVEX_TEST_RESTORE_FILE"), false); err != nil {
			t.Fatal(err)
		}
		return
	}
	for _, c := range []struct {
		name, stop string // what happens while it stops the service
		unread     bool   // the other end of its output goes away
	}{
		{"the terminal hangs up, and Ctrl+C", "kill -HUP $PPID; kill -INT $PPID; sleep 0.2", false},
		{"the other end of a pipe goes away", "sleep 0.2", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			home, st, env, did := withService(t, c.stop)
			cmd := restoreCommand(env, home, oldDatabase(t, theirs...))
			var out bytes.Buffer
			if c.unread {
				pipe, err := cmd.StdoutPipe()
				if err != nil {
					t.Fatal(err)
				}
				cmd.Stderr = cmd.Stdout
				if err := cmd.Start(); err != nil {
					t.Fatal(err)
				}
				r := bufio.NewReader(pipe)
				for !strings.Contains(out.String(), "A copy of the database") { // what it says before it stops the service
					line, err := r.ReadString('\n')
					if out.WriteString(line); err != nil {
						t.Fatalf("%v\n%s", err, &out)
					}
				}
				pipe.Close()
			} else {
				cmd.Stdout, cmd.Stderr = &out, &out
				if err := cmd.Start(); err != nil {
					t.Fatal(err)
				}
			}
			if err := cmd.Wait(); err != nil {
				t.Errorf("the command: %v\n%s", err, &out)
			}
			if b, _ := os.ReadFile(did); string(b) != "stop\nstart\n" {
				t.Errorf("the service: %q", b)
			}
			if has(st, "mine") || !has(st, "theirs") {
				t.Error("not restored")
			}
		})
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
is-active) [ "$(tail -n 1 %[2]s 2>/dev/null)" != stop ] && echo active || { echo inactive; exit 3; } ;;
show) echo DUNVEX_HOME=%[1]s ;;
stop) echo stop >>%[2]s; %[3]s ;;
*) echo "$1" >>%[2]s ;;
esac
`, home, did, stop), 0o755)
	return home, st, []string{"PATH=" + bin + ":" + os.Getenv("PATH")}, did
}

// restoreCommand is `dunvex db restore <file>` in a process of its own. It is
// this test program, which would begin with a PostgreSQL server of its own, and
// leave that behind when it is killed: it is told of the one that runs.
func restoreCommand(env []string, home, file string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], "-test.run=^TestDBRestoreOutlivesItsTerminal$")
	cmd.Env = append(append(os.Environ(), env...), "DUNVEX_TEST_POSTGRES="+pgtest.Server(), "DUNVEX_TEST_RESTORE_HOME="+home, "DUNVEX_TEST_RESTORE_FILE="+file)
	return cmd
}

func runRestore(t *testing.T, env []string, home, file string) ([]byte, error) {
	t.Helper()
	return restoreCommand(env, home, file).CombinedOutput()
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

// A command that was killed had stopped the service, and nobody started it: the
// same command again does, when it is done. That holds for one killed before
// anything was staged too (the kernel ends it when the memory runs out).
func TestADBRestoreRunAgainStartsTheServiceAKilledOneStopped(t *testing.T) {
	home, st, env, did := withService(t, `[ -e "$KILLED" ] || { : >"$KILLED"; kill -KILL $PPID; sleep 0.2; }`)
	env = append(env, "KILLED="+filepath.Join(t.TempDir(), "killed"))
	file := oldDatabase(t, theirs...)
	if out, err := runRestore(t, env, home, file); err == nil || !strings.Contains(err.Error(), "killed") {
		t.Fatalf("the first one: %v\n%s", err, out)
	}
	if out, err := runRestore(t, env, home, file); err != nil {
		t.Fatalf("the second one: %v\n%s", err, out)
	}
	if b, _ := os.ReadFile(did); !strings.HasPrefix(string(b), "stop\n") || !strings.HasSuffix(string(b), "start\n") {
		t.Errorf("the service: %q", b)
	}
	if has(st, "mine") || !has(st, "theirs") {
		t.Error("not restored")
	}
	// a service that the owner stopped himself stays stopped
	os.WriteFile(did, []byte("stop\n"), 0o600)
	if out, err := runRestore(t, env, home, file); err != nil {
		t.Fatalf("the third one: %v\n%s", err, out)
	}
	if b, _ := os.ReadFile(did); string(b) != "stop\n" {
		t.Errorf("the service of an owner who had stopped it: %q", b)
	}
}

// Moving data.db stops the service too, and a lost connection must not leave it
// stopped.
func TestMovingTheOldDatabaseOutlivesItsTerminal(t *testing.T) {
	if home := os.Getenv("DUNVEX_TEST_MOVE_HOME"); home != "" { // the command, in a process of its own
		if err := migrateToPostgres(home, "", true); err != nil {
			t.Fatal(err)
		}
		return
	}
	home, st, env, did := withService(t, "kill -HUP $PPID; kill -INT $PPID; sleep 0.2")
	old, err := os.ReadFile(oldDatabase(t, theirs...))
	if err != nil {
		t.Fatal(err)
	}
	db, _, _ := paths(home)
	os.WriteFile(db, old, 0o600)
	cmd := exec.Command(os.Args[0], "-test.run=^TestMovingTheOldDatabaseOutlivesItsTerminal$")
	cmd.Env = append(append(os.Environ(), env...), "DUNVEX_TEST_POSTGRES="+pgtest.Server(), "DUNVEX_TEST_MOVE_HOME="+home)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("the command: %v\n%s", err, out)
	}
	if b, _ := os.ReadFile(did); string(b) != "stop\nstart\n" {
		t.Errorf("the service: %q", b)
	}
	if !has(st, "theirs") {
		t.Error("not moved")
	}
}

// A panel that is on PostgreSQL already and is given the address of another, empty database would start
// empty there, and its setup link would belong to whoever opens it first.
func TestMovingToAnotherPostgres(t *testing.T) {
	home, st := workingPanel(t)
	here, there := os.Getenv("DUNVEX_DB"), pgtest.DSN(t)
	t.Setenv("DUNVEX_DB", "")
	writeDSN(home, here)
	if err := migrateToPostgres(home, there, false); err == nil || !strings.Contains(err.Error(), "it would start empty there") || dbTarget(home) != here {
		t.Errorf("to an empty one: %v; the panel's database is the old one: %v", err, dbTarget(home) == here)
	}
	if err := st.CheckTools(); err != nil {
		t.Skip("no pg_dump / pg_restore here (embedded PostgreSQL has none): ", err)
	}
	file := filepath.Join(t.TempDir(), "move.dump") // as the refusal says
	if err := dbBackup(home, file); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DUNVEX_DB", there)
	if err := dbRestore(home, file, false); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DUNVEX_DB", "")
	if err := migrateToPostgres(home, there, false); err != nil || dbTarget(home) != there {
		t.Errorf("with the panel in it: %v", err)
	}
	st2, err := openStore(home)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	if !has(st2, "mine") {
		t.Error("the users did not come along")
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
	if err := dbRestore(home, oldDatabase(t, theirs[0], strings.ReplaceAll(theirs[1], "'theirs'", "'tuesdays'")), false); err != nil {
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

// A backup can load and still be of no use to this version. When the server
// stops while the database from before goes back, the backup's tables are the
// ones that are here, and no start gets past them, unless what is staged comes
// first.
func TestARestoreGetsPastTablesThisVersionCannotUse(t *testing.T) {
	tuesday := oldDatabase(t, theirs[0], strings.ReplaceAll(theirs[1], "'theirs'", "'tuesdays'"))
	for _, c := range []struct {
		name    string
		staged  bool // by a start that was killed
		restore func(home, safety string) error
		want    string // the user that is there
		works   bool   // the restore asked for last
	}{
		{"the next start", true, nil, "mine", false},
		{"dunvex db restore, before that start", true, func(home, _ string) error { return dbRestore(home, tuesday, false) }, "tuesdays", true},
		{"dunvex db restore, with nothing staged", false, func(home, safety string) error {
			if err := dbRestore(home, tuesday, false); err == nil || !strings.Contains(err.Error(), store.ErrMigrate.Error()) {
				return fmt.Errorf("rows alone do not mend the tables, but it says %v", err)
			}
			return dbRestore(home, safety, false)
		}, "mine", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			home, st := workingPanel(t)
			if err := st.CheckTools(); err != nil {
				t.Skip("no pg_dump / pg_restore here (embedded PostgreSQL has none): ", err)
			}
			copyTo := func(name string) string {
				file := filepath.Join(home, "backups", name)
				os.MkdirAll(filepath.Dir(file), 0o700)
				if err := st.Backup(file); err != nil {
					t.Fatal(err)
				}
				return file
			}
			safety := copyTo("before-restore-1.dump")
			for _, q := range []string{`UPDATE users SET name='theirs'`, `DROP INDEX sub_aliases_user`, `ALTER TABLE sub_aliases DROP COLUMN user_id`} {
				if _, err := st.DB.Exec(q); err != nil {
					t.Fatal(err)
				}
			}
			if c.staged {
				odd, err := os.ReadFile(copyTo("odd.dump"))
				if err != nil {
					t.Fatal(err)
				}
				if err := backup.Stage(home, odd, "odd.dump", safety); err != nil {
					t.Fatal(err)
				}
				pending := filepath.Join(home, "restore.pending")
				b, _ := os.ReadFile(pending)
				os.WriteFile(pending, bytes.Replace(b, []byte("{"), []byte(`{"tries":1,`), 1), 0o600)
			}
			if c.restore != nil {
				if err := c.restore(home, safety); err != nil {
					t.Fatal(err)
				}
			}
			st2, err := openService(home)
			if err != nil {
				t.Fatal(err)
			}
			defer st2.Close()
			if us, err := st2.Users(); err != nil || len(us) != 1 || us[0].Name != c.want {
				t.Errorf("the users: %+v %v", us, err)
			}
			if o := backup.LastRestore(st2); o == nil || o.Broken || (o.Error == "") != c.works {
				t.Errorf("%+v", o)
			}
			if left, _ := filepath.Glob(filepath.Join(home, "restore*")); len(left) != 0 {
				t.Errorf("still staged: %v", left)
			}
		})
	}
}

// Two at once (the first one's connection was lost, and the owner asks for
// another backup): one after the other, each with the service stopped, and each
// says how its own went.
func TestTwoDBRestoresAtOnce(t *testing.T) {
	home, st, env, did := withService(t, `while [ -e "$HOLD" ]; do sleep 0.05; done`)
	hold := filepath.Join(t.TempDir(), "hold")
	os.WriteFile(hold, nil, 0o600)
	monday := filepath.Join(filepath.Dir(hold), "monday.db")
	tuesday := filepath.Join(filepath.Dir(hold), "tuesday.db")
	os.Rename(oldDatabase(t, theirs...), monday)
	os.Rename(oldDatabase(t, theirs[0], strings.ReplaceAll(theirs[1], "'theirs'", "'tuesdays'")), tuesday)

	until := func(what string, is func() bool) {
		t.Helper()
		for end := time.Now().Add(30 * time.Second); !is(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("no end of waiting: ", what)
			}
		}
	}
	type result struct {
		out []byte
		err error
	}
	run := func(env []string, file string) chan result {
		ch := make(chan result, 1)
		go func() { out, err := runRestore(t, env, home, file); ch <- result{out, err} }()
		return ch
	}
	first := run(append(env, "HOLD="+hold), monday)
	until("the first stops the service", func() bool { b, _ := os.ReadFile(did); return len(b) > 0 })
	second := run(env, tuesday)
	until("the second waits for the first", func() bool {
		var n int
		st.DB.QueryRow(`SELECT COUNT(*) FROM pg_locks WHERE locktype='advisory' AND NOT granted`).Scan(&n)
		return n > 0 || len(second) > 0
	})
	if len(second) > 0 {
		t.Error("the second did not wait")
	}
	os.Remove(hold)
	for file, ch := range map[string]chan result{"monday.db": first, "tuesday.db": second} {
		if r := <-ch; r.err != nil || !strings.Contains(string(r.out), "✓ restored") || !strings.Contains(string(r.out), file+": 2 rows") {
			t.Errorf("%s: %v\n%s", file, r.err, r.out)
		}
	}
	if b, _ := os.ReadFile(did); string(b) != "stop\nstart\nstop\nstart\n" {
		t.Errorf("the service: %q", b)
	}
	if !has(st, "tuesdays") || has(st, "theirs") {
		t.Error("the one asked for last is not the one that is there")
	}
	// the second one's copy is the panel as the first one left it
	copies, _ := filepath.Glob(filepath.Join(home, "backups", "before-restore-*.dump"))
	if len(copies) != 2 {
		t.Fatalf("safety copies: %v", copies)
	}
	made := func(file string) int64 { fi, _ := os.Stat(file); return fi.ModTime().UnixNano() }
	slices.SortFunc(copies, func(a, b string) int { return cmp.Compare(made(a), made(b)) })
	if err := dbRestore(home, copies[1], false); err != nil || !has(st, "theirs") || has(st, "tuesdays") {
		t.Errorf("the second one's safety copy: %v", err)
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
