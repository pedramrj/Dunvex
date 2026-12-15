package backup

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/store"
	_ "modernc.org/sqlite"
)

func openStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

// oldPanel is a Dunvex database from before PostgreSQL (the kind of backup a
// restore takes without pg_restore) holding the rows given.
func oldPanel(t *testing.T, rows ...string) []byte {
	t.Helper()
	file := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(file))
	if err != nil {
		t.Fatal(err)
	}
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
	db.Close()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

const (
	theirOwner = `INSERT INTO admins(username,password_hash,created_at) VALUES('their-boss','h',1)`
	theirUser  = `INSERT INTO users(name,uuid,password,sub_token,created_at) VALUES('theirs','u','p','t',1)`
)

// myPanel is a working panel with files of its own.
func myPanel(t *testing.T) (st *store.Store, home string) {
	t.Helper()
	st, home = openStore(t), t.TempDir()
	st.UpsertAdmin("boss", "hash")
	st.SetSetting("setup_token", "")
	if err := st.CreateUser(&store.User{Name: "mine", UUID: "m", SubToken: "m"}); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(home, "certs"), 0o700)
	os.WriteFile(filepath.Join(home, "certs", "panel-client.crt"), []byte("MY IDENTITY"), 0o600)
	return st, home
}

func countAdmins(st *store.Store) int { as, _ := st.Admins(); return len(as) }

// untouched fails the test when the panel of myPanel is not as it was.
func untouched(t *testing.T, what string, st *store.Store, home string) {
	t.Helper()
	if a, err := st.AdminByName("boss"); err != nil || a.Role != store.RoleOwner || countAdmins(st) != 1 {
		t.Errorf("%s: the owner is gone: %v", what, err)
	}
	if _, err := st.UserByName("mine"); err != nil {
		t.Errorf("%s: the user is gone: %v", what, err)
	}
	if b, _ := os.ReadFile(filepath.Join(home, "certs", "panel-client.crt")); string(b) != "MY IDENTITY" {
		t.Errorf("%s: the identity nodes pin was changed to %q", what, b)
	}
	if left, _ := filepath.Glob(filepath.Join(home, "certs", "*")); len(left) != 1 {
		t.Errorf("%s: files left behind: %v", what, left)
	}
	if left, _ := filepath.Glob(filepath.Join(home, "receipts", "*")); len(left) != 0 {
		t.Errorf("%s: receipts left behind: %v", what, left)
	}
}

func bundleOf(t *testing.T, db []byte) []byte {
	t.Helper()
	src := t.TempDir()
	for name, text := range map[string]string{"certs/panel-client.crt": "THEIR IDENTITY", "certs/their.example.com.crt": "CERT", "receipts/r1.jpg": "JPEG"} {
		os.MkdirAll(filepath.Dir(filepath.Join(src, name)), 0o700)
		os.WriteFile(filepath.Join(src, name), []byte(text), 0o600)
	}
	b, _, err := makeBundle(db, map[string]string{DirCerts: filepath.Join(src, "certs"), DirReceipts: filepath.Join(src, "receipts")}, true, "", time.Unix(1, 0))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// A full backup's files (the identity nodes pin among them) and its database
// go in together, or not at all.
func TestRestoreBundleIsAllOrNothing(t *testing.T) {
	st, home := myPanel(t)
	for _, c := range []struct {
		name string
		db   []byte
		want string
	}{
		{"no owner in it", oldPanel(t, theirUser), store.ErrNoOwner.Error()},
		{"a row that does not load", oldPanel(t, theirOwner, theirUser, `INSERT INTO inbounds(preset,port,created_at) VALUES('x','not a number',1)`), "not a number"},
	} {
		up, err := Unpack(bundleOf(t, c.db), "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := up.Restore(st, Dirs(home)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
		untouched(t, c.name, st, home)
	}

	up, err := Unpack(bundleOf(t, oldPanel(t, theirOwner, theirUser)), "")
	if err != nil {
		t.Fatal(err)
	}
	if err := up.Check(st); err != nil {
		t.Fatal(err)
	}
	untouched(t, "only checked", st, home)
	if _, err := up.Restore(st, Dirs(home)); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UserByName("theirs"); err != nil || countAdmins(st) != 1 {
		t.Error("the database was not restored", err)
	}
	if b, _ := os.ReadFile(filepath.Join(home, "certs", "panel-client.crt")); string(b) != "THEIR IDENTITY" {
		t.Errorf("the identity was not restored: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(home, "receipts", "r1.jpg")); string(b) != "JPEG" {
		t.Error("the receipt was not restored")
	}
}

func lastRestore(t *testing.T, st *store.Store) Outcome {
	t.Helper()
	o := LastRestore(st)
	if o == nil {
		t.Fatal("the restore left no word of how it went")
	}
	return *o
}

func leftovers(t *testing.T, home string) {
	t.Helper()
	if left, _ := filepath.Glob(filepath.Join(home, "restore*")); len(left) != 0 {
		t.Errorf("left in the panel's folder: %v", left)
	}
	if left, _ := filepath.Glob(filepath.Join(home, "backups", "restore*")); len(left) != 0 {
		t.Errorf("left in the backups: %v", left)
	}
}

// The panel stages a restore and the next start does it: it says how it went,
// and runs once.
func TestStagedRestore(t *testing.T) {
	st, home := myPanel(t)
	if RestoreStaged(home, st) != nil || LastRestore(st) != nil {
		t.Fatal("nothing was staged")
	}

	// it fails: everything stays, and the panel can say why
	if err := Stage(home, bundleOf(t, oldPanel(t, theirUser)), "sunday.tar", ""); err != nil {
		t.Fatal(err)
	}
	if o := RestoreStaged(home, st); o == nil || o.Error == "" {
		t.Fatalf("%+v", o)
	}
	untouched(t, "a staged restore that fails", st, home)
	if o := lastRestore(t, st); o.From != "sunday.tar" || o.Error != store.ErrNoOwner.Error() || time.Since(time.Unix(o.At, 0)) > time.Minute {
		t.Errorf("%+v", o)
	}
	leftovers(t, home)

	// a start that died in the middle is tried again, but not for ever
	Stage(home, bundleOf(t, oldPanel(t, theirOwner, theirUser)), "monday.tar", "")
	pending := filepath.Join(home, pendingName)
	for i := 0; i < maxTries; i++ {
		if sg, err := begin(home); err != nil || sg == nil {
			t.Fatalf("try %d: %+v %v", i+1, sg, err)
		}
	}
	if o := RestoreStaged(home, st); o == nil || !strings.Contains(o.Error, "interrupted") {
		t.Fatalf("after %d starts that died: %+v", maxTries, o)
	}
	untouched(t, "a restore that kept dying", st, home)
	leftovers(t, home)

	// it works
	Stage(home, bundleOf(t, oldPanel(t, theirOwner, theirUser)), "monday.tar", "")
	if o := RestoreStaged(home, st); o == nil || o.Error != "" || o.Rows != 2 {
		t.Fatalf("%+v", o)
	}
	if _, err := st.UserByName("theirs"); err != nil {
		t.Fatal(err)
	}
	if o := lastRestore(t, st); o.From != "monday.tar" || o.Error != "" {
		t.Errorf("%+v", o)
	}
	leftovers(t, home)
	if _, err := os.Stat(pending); !errors.Is(err, os.ErrNotExist) {
		t.Error("it would run again at the next start")
	}
}

// A start that is killed in the middle leaves its copies of the database in the
// temporary folder: the start that tries again removes them.
func TestARetryCleansUpAfterTheKilledStart(t *testing.T) {
	st, home := myPanel(t)
	tmp := t.TempDir()
	for _, v := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(v, tmp)
	}
	left := filepath.Join(tmp, "dunvex-restore-1")
	for _, killed := range []bool{false, true} {
		os.MkdirAll(left, 0o700)
		os.WriteFile(filepath.Join(left, "before.dump"), []byte("the whole database"), 0o600)
		Stage(home, bundleOf(t, oldPanel(t, theirOwner, theirUser)), "monday.tar", "")
		if killed {
			begin(home)
		}
		if o := RestoreStaged(home, st); o == nil || o.Error != "" {
			t.Fatalf("%+v", o)
		}
		// without a killed start it is another restore's, which may still run
		if _, err := os.Stat(left); errors.Is(err, os.ErrNotExist) != killed {
			t.Errorf("after a killed start: %v, the folder: %v", killed, err)
		}
	}
}

// A start that was killed had the backup's database in place already, and the
// restore cannot be finished after it: the database from before goes back, so
// that "nothing was changed" is true. When it cannot, nobody is told so.
func TestAFailedRetryGoesBack(t *testing.T) {
	for _, c := range []struct {
		name  string
		kept  bool // the copy from before is still there
		tries int  // starts that were killed
	}{{"the backup went bad", true, 1}, {"the copy from before is gone", false, 1}, {"every start is killed", true, maxTries}} {
		st, home := myPanel(t)
		staged := filepath.Join(home, "backups", "restore-staged")
		safety := filepath.Join(home, "backups", "before-restore-1.db")
		if err := Stage(home, bundleOf(t, oldPanel(t, theirOwner, theirUser)), "monday.tar", safety); err != nil {
			t.Fatal(err)
		}
		if c.kept {
			os.WriteFile(safety, oldPanel(t,
				`INSERT INTO admins(username,password_hash,created_at) VALUES('boss','h',1)`,
				`INSERT INTO users(name,uuid,password,sub_token,created_at) VALUES('mine','m','p','m',1)`), 0o600)
		}
		// the starts that were killed
		for range c.tries {
			begin(home)
		}
		up, err := Unpack(oldPanel(t, theirOwner, theirUser), "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := up.Restore(st, nil); err != nil {
			t.Fatal(err)
		}
		// the one after them
		if c.tries < maxTries {
			os.Truncate(staged, 100)
		}
		o := RestoreStaged(home, st)
		if o == nil || o.Error == "" || o.Broken == c.kept {
			t.Fatalf("%s: %+v", c.name, o)
		}
		if c.kept {
			untouched(t, c.name, st, home)
		} else if !strings.Contains(o.Error, safety) {
			t.Errorf("%s: it does not say where the copy should be: %s", c.name, o.Error)
		}
		leftovers(t, home)
	}
}

// Two that would do the same restore (`dunvex db restore`, and the service that
// somebody starts by hand meanwhile): the second waits, and finds it done.
func TestOneRestoreAtATime(t *testing.T) {
	st, home := myPanel(t)
	if err := Stage(home, oldPanel(t, theirOwner, theirUser), "monday.db", ""); err != nil {
		t.Fatal(err)
	}
	done, err := st.LockRestore()
	if err != nil {
		t.Fatal(err)
	}
	second := make(chan *Outcome, 1)
	go func() { second <- RestoreStaged(home, st) }()
	select {
	case o := <-second:
		t.Fatalf("it did not wait for the first: %+v", o)
	case <-time.After(500 * time.Millisecond):
	}
	os.Remove(filepath.Join(home, pendingName)) // the first is through
	done()
	select {
	case o := <-second:
		if o != nil {
			t.Errorf("done twice: %+v", o)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("it waits for ever")
	}
	untouched(t, "by the second", st, home)
}

// A restore staged by a version before this one: the path of a database.
func TestStagedByAnOlderVersion(t *testing.T) {
	st, home := myPanel(t)
	os.MkdirAll(filepath.Join(home, "backups"), 0o700)
	file := filepath.Join(home, "backups", "restore-upload.db")
	os.WriteFile(file, oldPanel(t, theirOwner, theirUser), 0o600)
	os.WriteFile(filepath.Join(home, pendingName), []byte(file), 0o600)
	if o := RestoreStaged(home, st); o == nil || o.Error != "" {
		t.Fatalf("%+v", o)
	}
	if _, err := st.UserByName("theirs"); err != nil {
		t.Fatal(err)
	}
	leftovers(t, home)
}

// A panel nobody has set up has nothing to back up: an automatic backup of it
// was listed beside the good ones, and restoring it emptied the panel.
func TestNoScheduledBackupBeforeThereIsAnOwner(t *testing.T) {
	st := openStore(t)
	s := &Service{St: st, Dir: filepath.Join(t.TempDir(), "backups")}
	s.ready = time.Now().Add(-time.Minute)
	if err := s.Tick(); err != nil || len(s.Runs()) != 0 || len(s.List()) != 0 {
		t.Fatalf("a backup of an empty panel: %v %+v %+v", err, s.Runs(), s.List())
	}
	if s.Next() != 0 {
		t.Error("a backup is announced for a panel without an owner")
	}
	st.UpsertAdmin("boss", "hash")
	s.Tick() // (without pg_dump here it fails, and is recorded all the same)
	if len(s.Runs()) != 1 {
		t.Fatalf("with an owner: %+v", s.Runs())
	}
}

func TestOutcomeIsJSON(t *testing.T) {
	st := openStore(t)
	st.SetSetting(keyLast, "not json")
	if o := LastRestore(st); o != nil {
		t.Errorf("%+v", o)
	}
	b, _ := json.Marshal(Outcome{At: 5, From: "a", Error: "e"})
	st.SetSetting(keyLast, string(b))
	if o := LastRestore(st); o == nil || o.At != 5 || o.From != "a" || o.Error != "e" {
		t.Errorf("%+v", o)
	}
}

// When even the old database did not go back, nobody is told that nothing
// was changed.
func TestABrokenRestoreSaysSo(t *testing.T) {
	st := openStore(t)
	said := func() string {
		t.Helper()
		evs := st.Events(1)
		if len(evs) != 1 {
			t.Fatal("no event")
		}
		return evs[0].Message
	}
	if o := Record(st, "a.tar", nil, store.ErrNoOwner); o.Broken || !strings.Contains(said(), "nothing was changed") {
		t.Errorf("%+v: %s", o, said())
	}
	if o := Record(st, "a.tar", nil, fmt.Errorf("the disk is full; and %w (it is in /tmp/x)", store.ErrNotPutBack)); !o.Broken || !LastRestore(st).Broken || strings.Contains(said(), "nothing was changed") {
		t.Errorf("%+v: %s", o, said())
	}
}
