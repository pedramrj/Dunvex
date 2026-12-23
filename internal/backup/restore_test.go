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

func unlisted([]placed) error { return nil }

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
		if _, err := up.restore(st.RestoreTemp(), st.RestoreFileThen, Dirs(home), unlisted); err == nil || !strings.Contains(err.Error(), c.want) {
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
	if _, err := up.restore(st.RestoreTemp(), st.RestoreFileThen, Dirs(home), unlisted); err != nil {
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
	left := filepath.Join(tmp, st.RestoreTemp()+"1")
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

// Everything on a server shares one temporary folder. A start that tries again
// removes what its own killed one left there, and nothing that somebody else is at
// work on: another panel that restores, or the check of a backup.
func TestARetryLeavesTheOthersAtWork(t *testing.T) {
	st, home := myPanel(t)
	other, theirs := myPanel(t)
	tmp := t.TempDir()
	for _, v := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(v, tmp)
	}
	backup := bundleOf(t, oldPanel(t, theirOwner, theirUser))
	up, err := Unpack(backup, "")
	if err != nil {
		t.Fatal(err)
	}
	retry := func(during string) {
		t.Helper()
		inUse, _ := filepath.Glob(filepath.Join(tmp, "dunvex-*"))
		if len(inUse) == 0 {
			t.Fatalf("%s: no folder of its own to be seen", during)
		}
		Stage(home, backup, "monday.tar", "")
		begin(home)
		if o := RestoreStaged(home, st); o == nil || o.Error != "" {
			t.Errorf("%s: %+v", during, o)
		}
		for _, dir := range inUse {
			if fs, _ := os.ReadDir(dir); len(fs) == 0 {
				t.Errorf("%s: a retry of another panel removed %s", during, filepath.Base(dir))
			}
		}
	}
	if _, err := up.restore(other.RestoreTemp(), other.RestoreFileThen, Dirs(theirs), func([]placed) error { retry("in the middle of a restore"); return nil }); err != nil {
		t.Error(err)
	}
	if err := up.withDB(store.CheckTemp, func(string) error { retry("while a backup is checked"); return nil }); err != nil {
		t.Error(err)
	}
	if left, _ := os.ReadDir(tmp); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

// cutOff is a start that is killed right before its end: the database and the
// files of the backup are in, and it is still staged.
func cutOff(t *testing.T, st *store.Store, home string) {
	t.Helper()
	sg, err := begin(home)
	if err != nil || sg == nil {
		t.Fatalf("%+v %v", sg, err)
	}
	if sg.Tries > 1 { // as doStaged begins a second one
		if err := sg.goBack(st); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := sg.restore(home, st); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UserByName("theirs"); err != nil {
		t.Fatal(err)
	}
}

// copyOfMine is a copy of myPanel's database, as a restore makes one first.
func copyOfMine(t *testing.T, home string) (path string) {
	t.Helper()
	path = filepath.Join(home, "backups", "before-restore-1.db")
	os.MkdirAll(filepath.Dir(path), 0o700)
	if err := os.WriteFile(path, oldPanel(t,
		`INSERT INTO admins(username,password_hash,created_at) VALUES('boss','h',1)`,
		`INSERT INTO users(name,uuid,password,sub_token,created_at) VALUES('mine','m','p','m',1)`), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// A start that was killed had the backup's database and files in place already,
// and the restore cannot be finished after it: all of it goes back to what it
// was before, so that "nothing was changed" is true. When it cannot, nobody is
// told so.
func TestAFailedRetryGoesBack(t *testing.T) {
	for _, c := range []struct {
		name  string
		kept  bool // the copy from before is still there
		tries int  // starts that were killed
	}{{"the backup went bad", true, 1}, {"the copy from before is gone", false, 1}, {"every start is killed", true, maxTries}} {
		st, home := myPanel(t)
		safety := copyOfMine(t, home)
		if err := Stage(home, bundleOf(t, oldPanel(t, theirOwner, theirUser)), "monday.tar", safety); err != nil {
			t.Fatal(err)
		}
		for range c.tries {
			cutOff(t, st, home)
		}
		if !c.kept {
			os.Remove(safety)
		}
		if c.tries < maxTries {
			os.Truncate(filepath.Join(home, "backups", "restore-staged"), 100)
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

// The file that a start was writing when the power went is empty or cut short:
// the next start writes it again, instead of keeping it as one that was there
// before.
func TestARetryWritesCutOffFilesAgain(t *testing.T) {
	st, home := myPanel(t)
	mine := filepath.Join(home, "receipts", "mine.jpg")
	os.MkdirAll(filepath.Dir(mine), 0o700)
	os.WriteFile(mine, nil, 0o600) // cut short long ago: not the restore's
	if err := Stage(home, bundleOf(t, oldPanel(t, theirOwner, theirUser)), "monday.tar", copyOfMine(t, home)); err != nil {
		t.Fatal(err)
	}
	cutOff(t, st, home)
	for name, size := range map[string]int64{"certs/their.example.com.crt": 0, "certs/panel-client.crt": 5, "receipts/r1.jpg": 2} {
		if err := os.Truncate(filepath.Join(home, name), size); err != nil {
			t.Fatal(err)
		}
	}
	if o := RestoreStaged(home, st); o == nil || o.Error != "" {
		t.Fatalf("%+v", o)
	}
	for name, want := range map[string]string{"certs/their.example.com.crt": "CERT", "certs/panel-client.crt": "THEIR IDENTITY", "receipts/r1.jpg": "JPEG", "receipts/mine.jpg": ""} {
		if b, err := os.ReadFile(filepath.Join(home, name)); err != nil || string(b) != want {
			t.Errorf("%s: %q %v", name, b, err)
		}
	}
	// the identity from before is kept once, not the one that was cut short
	kept, _ := filepath.Glob(filepath.Join(home, "certs", "panel-client.crt.before-restore-*"))
	if len(kept) != 1 {
		t.Fatalf("kept: %v", kept)
	}
	if b, _ := os.ReadFile(kept[0]); string(b) != "MY IDENTITY" {
		t.Errorf("kept: %q", b)
	}
}

// Files that do not go out again are not "nothing was changed".
func TestARestoreWhoseFilesStaySaysSo(t *testing.T) {
	st, home := myPanel(t)
	if err := Stage(home, bundleOf(t, oldPanel(t, theirOwner, theirUser)), "monday.tar", copyOfMine(t, home)); err != nil {
		t.Fatal(err)
	}
	cutOff(t, st, home)
	stays := filepath.Join(home, "receipts", "r1.jpg")
	os.Remove(stays)
	os.MkdirAll(filepath.Join(stays, "not empty"), 0o700)
	os.Truncate(filepath.Join(home, "backups", "restore-staged"), 100)
	o := RestoreStaged(home, st)
	if o == nil || !o.Broken || !strings.Contains(o.Error, "r1.jpg") || strings.Contains(o.String(), "nothing was changed") || strings.Contains(o.String(), "database from before") {
		t.Errorf("%+v: %s", o, o)
	}
	if _, err := st.UserByName("mine"); err != nil {
		t.Error("the database from before is not back", err)
	}
}

// A new panel has no owner yet, and neither has the copy of its database: it
// goes back all the same, in place of the one of the backup, which has one.
func TestAFailedRetryGoesBackToNoOwner(t *testing.T) {
	st, home := openStore(t), t.TempDir()
	st.SetSetting("setup_token", "the-setup-link")
	safety := copyOfMine(t, home)
	os.WriteFile(safety, oldPanel(t, `INSERT INTO settings VALUES('setup_token','the-setup-link')`), 0o600)
	if err := Stage(home, bundleOf(t, oldPanel(t, theirOwner, theirUser)), "monday.tar", safety); err != nil {
		t.Fatal(err)
	}
	cutOff(t, st, home)
	os.Truncate(filepath.Join(home, "backups", "restore-staged"), 100)
	if o := RestoreStaged(home, st); o == nil || o.Error == "" || o.Broken {
		t.Errorf("%+v", o)
	}
	if !st.NoAdmin() || st.GetSetting("setup_token", "") != "the-setup-link" {
		t.Error("the panel from before its setup is not back")
	}
}

// `dunvex db restore` with another backup, while one that was cut off is still
// staged: what that one left here goes, and "before" is before both.
func TestARestoreOverOneThatWasCutOff(t *testing.T) {
	for _, works := range []bool{false, true} {
		st, home := myPanel(t)
		if err := Stage(home, bundleOf(t, oldPanel(t, theirOwner, theirUser)), "monday.tar", copyOfMine(t, home)); err != nil {
			t.Fatal(err)
		}
		cutOff(t, st, home)
		between := filepath.Join(home, "backups", "before-restore-2.db")
		os.WriteFile(between, oldPanel(t, theirOwner, theirUser), 0o600)
		tuesday := oldPanel(t, theirUser) // no owner: it does not go through
		if works {
			tuesday = oldPanel(t, theirOwner, strings.ReplaceAll(theirUser, "'theirs'", "'tuesdays'"))
		}
		o, err := RestoreNow(home, st, tuesday, "tuesday.db", between)
		if err != nil || o.From != "tuesday.db" || o.Broken || o.Error != "" == works {
			t.Fatalf("%+v %v", o, err)
		}
		if !works {
			untouched(t, "neither", st, home)
			continue
		}
		if _, err := st.UserByName("tuesdays"); err != nil {
			t.Error(err)
		}
		if b, _ := os.ReadFile(filepath.Join(home, "certs", "panel-client.crt")); string(b) != "MY IDENTITY" {
			t.Errorf("a backup of a database alone changed the identity: %q", b)
		}
		leftovers(t, home)
	}
}

// A damaged database cannot be copied first (dunvex db restore --no-copy). When such a
// restore is cut off and then fails, nobody knows what is here: "nothing was changed"
// would be wrong, and there is no copy to look for.
func TestARestoreWithoutACopy(t *testing.T) {
	st, home := myPanel(t)
	pgtest.Damage(t, st.DSN(), "events")
	monday := bundleOf(t, oldPanel(t, theirOwner, theirUser))
	if o, err := RestoreNow(home, st, monday, "monday.tar", NoCopy); err != nil || o.Error != "" {
		t.Fatalf("%+v %v", o, err)
	}
	if _, err := st.UserByName("theirs"); err != nil || st.Damaged() != nil {
		t.Errorf("after it: %v %v", err, st.Damaged())
	}
	leftovers(t, home)

	st, home = myPanel(t)
	if err := Stage(home, monday, "monday.tar", NoCopy); err != nil {
		t.Fatal(err)
	}
	cutOff(t, st, home)
	os.Truncate(filepath.Join(home, "backups", "restore-staged"), 100)
	if o := RestoreStaged(home, st); o == nil || !o.Broken || !strings.Contains(o.Error, "there is no copy of it") || strings.Contains(o.String(), "nothing was changed") {
		t.Errorf("%+v: %s", o, o)
	}
	leftovers(t, home)

	// the one that replaces it has a copy: of what the first one left
	Stage(home, monday, "monday.tar", NoCopy)
	cutOff(t, st, home)
	copied := copyOfMine(t, home)
	if o, err := RestoreNow(home, st, oldPanel(t, theirUser), "no owner.db", copied); err != nil || o.Error == "" || o.Broken {
		t.Errorf("%+v %v", o, err)
	}
	untouched(t, "back to the copy", st, home)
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
