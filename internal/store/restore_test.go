package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/pgtest"
)

// otherSQLite makes a SQLite database of some other program.
func otherSQLite(t *testing.T, stmts ...string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "other.db")
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(file))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range stmts {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	return file
}

// A restore replaces everything, so a file that is not this panel's database,
// or holds no owner, must be refused before it touches anything: such a file
// used to empty the panel, which then offered its first-run setup link again.
func TestRestoreRefusesWhatWouldEmptyThePanel(t *testing.T) {
	st := openTest(t)
	fill(t, st)
	if err := st.UpsertAdmin("boss", "hash"); err != nil {
		t.Fatal(err)
	}
	st.SetSetting("setup_token", "")
	before := dump(t, st)
	text := filepath.Join(t.TempDir(), "hiddify.json")
	os.WriteFile(text, []byte(`{"users":[]}`), 0o600)
	for _, c := range []struct {
		name string
		file string
		want error
	}{
		{"another program's database", otherSQLite(t, `CREATE TABLE things(id INTEGER, name TEXT)`, `INSERT INTO things VALUES(1,'x')`), ErrNotDunvex},
		{"an empty database", otherSQLite(t, `CREATE TABLE t(x)`, `DROP TABLE t`), ErrNotDunvex},
		{"3X-UI's x-ui.db", otherSQLite(t,
			`CREATE TABLE users(id INTEGER PRIMARY KEY AUTOINCREMENT, username TEXT, password TEXT)`,
			`CREATE TABLE inbounds(id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INTEGER, up INTEGER, down INTEGER, port INTEGER, settings TEXT)`,
			`CREATE TABLE settings(id INTEGER PRIMARY KEY AUTOINCREMENT, key TEXT, value TEXT)`), ErrNotDunvex},
		{"Marzban's db.sqlite3", otherSQLite(t,
			`CREATE TABLE users(id INTEGER PRIMARY KEY, username TEXT, status TEXT, used_traffic BIGINT, data_limit BIGINT)`,
			`CREATE TABLE admins(id INTEGER PRIMARY KEY, username TEXT, hashed_password TEXT)`,
			`CREATE TABLE nodes(id INTEGER PRIMARY KEY, name TEXT)`), ErrNotDunvex},
		{"a JSON file", text, ErrNotDunvex},
		{"a panel without an owner", oldSQLite(t, true,
			`INSERT INTO users(name,uuid,password,sub_token,created_at) VALUES('someone','u','p','t',1)`,
			`INSERT INTO settings VALUES('setup_token','a-new-setup-link')`), ErrNoOwner},
		{"a panel with a reseller but no owner", oldSQLite(t, true,
			`INSERT INTO admins(username,password_hash,created_at,role) VALUES('seller','h',1,'reseller')`), ErrNoOwner},
	} {
		if err := st.CheckBackup(c.file); !errors.Is(err, c.want) {
			t.Errorf("%s: the check says %v, want %v", c.name, err, c.want)
		}
		if _, err := st.RestoreFile(c.file); !errors.Is(err, c.want) {
			t.Errorf("%s: the restore says %v, want %v", c.name, err, c.want)
		}
		sameData(t, c.name, before, dump(t, st))
	}
}

// The tables of a pg_dump file can have the names of Dunvex's and be another
// program's: their columns tell, as they do for SQLite files.
func TestRestoreRefusesAnotherProgramsDump(t *testing.T) {
	st := openTest(t)
	if err := st.CheckTools(); err != nil {
		t.Skip("no pg_dump / pg_restore here (embedded PostgreSQL has none): ", err)
	}
	fill(t, st)
	st.UpsertAdmin("boss", "hash")
	before := dump(t, st)
	for name, stmts := range map[string][]string{
		"its settings look like ours": {
			`CREATE TABLE settings(key TEXT PRIMARY KEY, value TEXT)`,
		},
		"its tables hang together": {
			`CREATE TABLE settings(id SERIAL PRIMARY KEY, key TEXT, value TEXT)`,
			`ALTER TABLE users ADD FOREIGN KEY (admin_id) REFERENCES admins(id)`,
		},
	} {
		other := openTest(t)
		for _, q := range append([]string{
			`DROP TABLE admins, users, inbounds, settings CASCADE`,
			`CREATE TABLE admins(id SERIAL PRIMARY KEY, username TEXT, hashed_password TEXT)`,
			`CREATE TABLE users(id SERIAL PRIMARY KEY, username TEXT, admin_id INTEGER)`,
			`CREATE TABLE inbounds(id SERIAL PRIMARY KEY, tag TEXT)`,
			`INSERT INTO admins(username,hashed_password) VALUES('their-boss','h')`,
		}, stmts...) {
			if _, err := other.DB.Exec(q); err != nil {
				t.Fatalf("%s: %v", q, err)
			}
		}
		file := filepath.Join(t.TempDir(), "other.dump")
		if err := other.dumpTables(file, []string{"admins", "users", "inbounds", "settings"}); err != nil {
			t.Fatal(err)
		}
		if err := st.CheckBackup(file); !errors.Is(err, ErrNotDunvex) {
			t.Errorf("%s: the check says %v", name, err)
		}
		if _, err := st.RestoreFile(file); !errors.Is(err, ErrNotDunvex) {
			t.Errorf("%s: the restore says %v", name, err)
		}
		sameData(t, name, before, dump(t, st))
	}
}

// A database alone does not say which Dunvex made it, but a column that this
// version does not have does. What this panel has besides the tables of a backup
// (its series, its jobs; a dump made by hand holds them too) is not a reason.
func TestRestoreRefusesTheDumpOfANewerDunvex(t *testing.T) {
	st := openTest(t)
	if err := st.CheckTools(); err != nil {
		t.Skip("no pg_dump / pg_restore here (embedded PostgreSQL has none): ", err)
	}
	st.UpsertAdmin("boss", "hash")
	before := dump(t, st)
	later := openTest(t)
	later.UpsertAdmin("other", "hash")
	dir := t.TempDir()
	whole := filepath.Join(dir, "by-hand.dump")
	if err := later.dumpTables(whole, nil); err != nil {
		t.Fatal(err)
	}
	if err := st.CheckBackup(whole); err != nil {
		t.Errorf("a whole dump of this version: %v", err)
	}
	if _, err := later.DB.Exec(`ALTER TABLE users ADD COLUMN mood TEXT NOT NULL DEFAULT ''`); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "later.dump")
	if err := later.Backup(file); err != nil {
		t.Fatal(err)
	}
	if err := st.CheckBackup(file); !errors.Is(err, ErrNewer) {
		t.Errorf("the check says %v", err)
	}
	if _, err := st.RestoreFile(file); !errors.Is(err, ErrNewer) {
		t.Errorf("the restore says %v", err)
	}
	sameData(t, "refused", before, dump(t, st))

	// its own copy goes back whatever is in it (a panel that went back to an
	// older version keeps the columns of the newer one)
	if err := later.PutBack(file); err != nil {
		t.Errorf("its own copy: %v", err)
	}
}

// An update that is taken back leaves its columns in the database, and so in every
// backup made after that. The release that made a backup decides then: this panel
// takes its own ones, also when a backup from before the update has taken the
// columns away again, and so does the same version on a new server. Where a backup
// does not say, only a column that this database does not have either is newer.
func TestRestoreAfterAnUpdateThatWasTakenBack(t *testing.T) {
	st := openTest(t)
	if err := st.CheckTools(); err != nil {
		t.Skip("no pg_dump / pg_restore here (embedded PostgreSQL has none): ", err)
	}
	t.Cleanup(func() { Release = "" })
	dir := t.TempDir()
	keep := func(name string) string {
		t.Helper()
		file := filepath.Join(dir, name)
		if err := st.Backup(file); err != nil {
			t.Fatal(err)
		}
		return file
	}
	st.UpsertAdmin("boss", "hash")
	before := keep("before the update.dump")
	if _, err := st.DB.Exec(`ALTER TABLE users ADD COLUMN mood TEXT NOT NULL DEFAULT ''`); err != nil {
		t.Fatal(err)
	}
	unsaid := keep("does not say.dump")
	st.SetSetting(KeyRelease, "v1.46.1")
	own := keep("own.dump")

	fresh := openTest(t)
	restore := func(what string, st *Store, release, file string, want error) {
		t.Helper()
		Release = release
		if err := st.CheckBackup(file); !errors.Is(err, want) {
			t.Errorf("%s: the check of %q says %v", what, filepath.Base(file), err)
		}
		if _, err := st.RestoreFile(file); !errors.Is(err, want) {
			t.Errorf("%s: the restore of %q says %v", what, filepath.Base(file), err)
		}
	}
	restore("a new server", fresh, "v1.46.1", unsaid, ErrNewer)
	restore("a new server with an older fix", fresh, "v1.46.0", own, nil)
	restore("this server", st, "v1.46.1", unsaid, nil)
	restore("this server", st, "v1.46.1", own, nil)
	restore("this server", st, "v1.46.1", before, nil)
	restore("this server, without the column", st, "v1.46.1", unsaid, ErrNewer)
	restore("this server, without the column", st, "v1.46.1", own, nil)
	restore("this server, a version back", st, "v1.45.9", own, ErrNewer) // it has the column
	restore("a development build, without the column", openTest(t), "dev", own, ErrNewer)
}

// The columns that a backup may have are those of this version: every one, or
// no backup would be accepted any more.
func TestKnownColumnsAreTheTables(t *testing.T) {
	st := openTest(t)
	known := knownColumns()
	for _, table := range Tables() {
		cols, err := st.columns(table)
		if err != nil {
			t.Fatal(err)
		}
		in := map[string]bool{}
		for _, c := range cols {
			in[c.name] = true
		}
		if len(in) == 0 || !reflect.DeepEqual(known[table], in) {
			t.Errorf("%s has %v, and these are known: %v", table, in, known[table])
		}
	}
}

func TestDumpColumns(t *testing.T) {
	got := dumpColumns([]byte("--\nCREATE TABLE public.admins (\n    id bigint NOT NULL,\n    username text DEFAULT 'a b'::text NOT NULL,\n    \"role\" text\n);\n\n" +
		"CREATE SEQUENCE public.admins_id_seq\n    START WITH 1\n    CACHE 1;\n\nCREATE TABLE public.\"users\" (\r\n    name text\r\n);\r\nALTER TABLE ONLY public.admins\n    ADD CONSTRAINT x PRIMARY KEY (id);\n"))
	want := map[string]map[string]bool{"admins": {"id": true, "username": true, "role": true}, "users": {"name": true}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%v", got)
	}
}

// A node's database has no admins, so its own backup has none either and must
// go back all the same. What a restore may not do is take away an owner.
func TestRestoreWhereThereIsNoOwner(t *testing.T) {
	st := openTest(t)
	st.SetSetting("node_epoch", "before")
	files := map[string]string{"a file from before PostgreSQL": oldSQLite(t, true, `INSERT INTO settings VALUES('node_epoch','before')`)}
	if st.CheckTools() == nil { // embedded PostgreSQL has no pg_dump
		file := filepath.Join(t.TempDir(), "node.dump")
		if err := st.Backup(file); err != nil {
			t.Fatal(err)
		}
		files["a backup"] = file
	}
	for name, file := range files {
		st.SetSetting("node_epoch", "after")
		if err := st.CheckBackup(file); err != nil {
			t.Errorf("%s, on a node: the check says %v", name, err)
		}
		if _, err := st.RestoreFile(file); err != nil || st.GetSetting("node_epoch", "") != "before" {
			t.Errorf("%s, on a node: %v", name, err)
		}
	}
	st.UpsertAdmin("boss", "hash")
	for name, file := range files {
		if err := st.CheckBackup(file); !errors.Is(err, ErrNoOwner) {
			t.Errorf("%s, on a panel with an owner: the check says %v", name, err)
		}
		if _, err := st.RestoreFile(file); !errors.Is(err, ErrNoOwner) || st.NoAdmin() {
			t.Errorf("%s, on a panel with an owner: %v", name, err)
		}
	}
}

// A file that is cut off (a download that broke, a full disk) or damaged far
// behind its list and its admins must be refused by the check already: found
// only by the restore, it costs a restart of the panel for nothing.
func TestCheckReadsTheWholeBackup(t *testing.T) {
	st := openTest(t)
	check := func(b []byte) error {
		t.Helper()
		file := filepath.Join(t.TempDir(), "backup")
		if err := os.WriteFile(file, b, 0o600); err != nil {
			t.Fatal(err)
		}
		return st.CheckBackup(file)
	}
	whole := map[string][]byte{}
	read := func(name, file string) {
		t.Helper()
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := check(b); err != nil {
			t.Fatalf("%s, undamaged: %v", name, err)
		}
		whole[name] = b
	}
	many := []string{`INSERT INTO admins(username,password_hash,created_at) VALUES('boss','h',1)`}
	for i := range 400 {
		many = append(many, fmt.Sprintf(`INSERT INTO users(name,uuid,password,sub_token,created_at) VALUES('user%[1]d','uuid%[1]d','p','t%[1]d',1)`, i))
	}
	many = append(many, `PRAGMA wal_checkpoint(TRUNCATE)`) // all of it in the file itself
	read("a file from before PostgreSQL", oldSQLite(t, true, many...))
	if st.CheckTools() == nil { // embedded PostgreSQL has no pg_dump
		other := openTest(t)
		other.UpsertAdmin("boss", "hash")
		for i := range 400 {
			id := fmt.Sprint("user", i)
			if err := other.CreateUser(&User{Name: id, UUID: id, SubToken: id}); err != nil {
				t.Fatal(err)
			}
		}
		file := filepath.Join(t.TempDir(), "whole.dump")
		if err := other.Backup(file); err != nil {
			t.Fatal(err)
		}
		read("a backup", file)
	}
	for name, b := range whole {
		damaged := map[string][]byte{
			"cut off in the middle":     b[:len(b)/2],
			"cut off near its end":      b[:len(b)*95/100],
			"with a hole in the middle": slices.Concat(b[:len(b)*6/10], make([]byte, len(b)/10), b[len(b)*7/10:]),
		}
		if name == "a backup" { // SQLite takes the end of a last page that is not there for zeros
			damaged["without its last bytes"] = b[:len(b)-3]
		}
		for how, bad := range damaged {
			if err := check(bad); err == nil {
				t.Errorf("%s %s passes the check", name, how)
			}
		}
	}
}

// The same promise for pg_dump files, which is what backups are.
func TestRestoreDumpIsAllOrNothing(t *testing.T) {
	st := openTest(t)
	if err := st.CheckTools(); err != nil {
		t.Skip("no pg_dump / pg_restore here (embedded PostgreSQL has none): ", err)
	}
	fill(t, st)
	if err := st.UpsertAdmin("boss", "hash"); err != nil {
		t.Fatal(err)
	}
	before := dump(t, st)
	file := func(name string, s *Store) string {
		t.Helper()
		p := filepath.Join(t.TempDir(), name)
		if err := s.Backup(p); err != nil {
			t.Fatal(err)
		}
		return p
	}

	// the automatic backup of a panel nobody had set up yet
	fresh := openTest(t)
	fresh.SetSetting("setup_token", "a-new-setup-link")
	noOwner := file("no-owner.dump", fresh)

	// a database whose tables are not what Dunvex's are: it loads, and then
	// cannot be used, after the old data is gone
	odd := openTest(t)
	odd.UpsertAdmin("other", "hash")
	for _, q := range []string{`DROP INDEX sub_aliases_user`, `ALTER TABLE sub_aliases DROP COLUMN user_id`} {
		if _, err := odd.DB.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	unusable := file("unusable.dump", odd)

	damaged := filepath.Join(t.TempDir(), "damaged.dump")
	whole, err := os.ReadFile(unusable)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(damaged, whole[:len(whole)/2], 0o600)

	for _, c := range []struct {
		name, file string
		want       error // nil: any error
	}{
		{"a backup from before there was an owner", noOwner, ErrNoOwner},
		{"a backup this version cannot use", unusable, nil},
		{"half a file", damaged, nil},
	} {
		_, err := st.RestoreFile(c.file)
		if err == nil || c.want != nil && !errors.Is(err, c.want) {
			t.Errorf("%s: the restore says %v, want %v", c.name, err, c.want)
		}
		sameData(t, c.name, before, dump(t, st))
	}
	// and the panel still works on it
	u := &User{Name: "after", UUID: "after", SubToken: "after"}
	if err := st.CreateUser(u); err != nil {
		t.Fatalf("after the refused restores: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(unusable), "*")); len(left) != 1 {
		t.Errorf("files left beside the backup: %v", left)
	}
}

// A backup from before a table existed leaves that table empty: rows of the
// replaced panel in it (the keys of old links, say) would open the wrong users.
func TestRestoreOlderDumpEmptiesNewerTables(t *testing.T) {
	older := openTest(t)
	if err := older.CheckTools(); err != nil {
		t.Skip("no pg_dump / pg_restore here (embedded PostgreSQL has none): ", err)
	}
	older.UpsertAdmin("boss", "hash")
	older.CreateUser(&User{Name: "theirs", UUID: "t", SubToken: "t"})
	if _, err := older.DB.Exec(`DROP TABLE sub_aliases`); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "older.dump")
	tables := []string{}
	for _, name := range Tables() {
		if name != "sub_aliases" {
			tables = append(tables, name)
		}
	}
	if err := older.dumpTables(file, tables); err != nil {
		t.Fatal(err)
	}
	st := openTest(t)
	st.UpsertAdmin("old-boss", "hash")
	if err := st.ImportUsers("src", []Imported{{User: &User{Name: "mine", UUID: "m", SubToken: "m"}, Alias: "my-old-link"}}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := st.RestoreFile(file); err != nil {
		t.Fatal(err)
	}
	if u, _, err := st.UserByAlias("src", "my-old-link"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an old link of the replaced panel opens %+v", u)
	}
	if _, err := st.UserByName("theirs"); err != nil {
		t.Fatal(err)
	}
}

func countAdmins(st *Store) int { as, _ := st.Admins(); return len(as) }

// First-run setup hands the panel to whoever opens its link: only a count that
// was really read as none may start it.
func TestNoAdmin(t *testing.T) {
	st := openTest(t)
	if !st.NoAdmin() {
		t.Error("a new panel has no admin")
	}
	st.UpsertAdmin("boss", "hash")
	if st.NoAdmin() {
		t.Error("there is one now")
	}
	st.DB.Exec(`DELETE FROM admins`)
	st.Close()
	if st.NoAdmin() {
		t.Error("a database that does not answer says nothing about admins")
	}
}

// The one failure a restore cannot undo: the backup is in, its last step
// fails, and the way back fails too. It must not pass for "nothing changed",
// and it says where the old database is.
func TestRestoreSaysWhenItCannotGoBack(t *testing.T) {
	st := openTest(t)
	if err := st.CheckTools(); err != nil {
		t.Skip("no pg_dump / pg_restore here (embedded PostgreSQL has none): ", err)
	}
	fill(t, st)
	st.UpsertAdmin("boss", "hash")
	before := dump(t, st)
	other := openTest(t)
	other.UpsertAdmin("other", "hash")
	file := filepath.Join(t.TempDir(), "other.dump")
	if err := other.Backup(file); err != nil {
		t.Fatal(err)
	}

	dsn := st.dsn
	defer func() { st.dsn = dsn }()
	_, err := st.RestoreFileThen(file, func() error {
		st.dsn = "postgres://nobody@127.0.0.1:1/none?sslmode=disable" // pg_restore finds no server any more
		return errors.New("the disk is full")
	})
	st.dsn = dsn
	if !errors.Is(err, ErrNotPutBack) || !strings.Contains(err.Error(), "the disk is full") {
		t.Fatalf("the restore says %v", err)
	}
	_, old, _ := strings.Cut(err.Error(), "it is in ")
	defer os.RemoveAll(filepath.Dir(old))
	if _, err := st.RestoreFile(old); err != nil {
		t.Fatalf("the old database is not where the restore says (%q): %v", old, err)
	}
	sameData(t, "the old database, restored from there", before, dump(t, st))
}

// PostgreSQL cannot read a page of the database any more (a bad sector, a power cut). No
// copy of it can be made then, and a restore is what repairs it: so that is told from any
// other failure of the copy, and there is a restore that goes on without one.
func TestRestoreOverADamagedDatabase(t *testing.T) {
	st := openTest(t)
	fill(t, st)
	st.UpsertAdmin("boss", "hash")
	if err := st.Damaged(); err != nil {
		t.Errorf("a sound database: %v", err)
	}
	if _, err := st.DB.Exec(`LOAD 'no_such_library'`); err == nil || damage(err) != nil { // a package that is missing, no data
		t.Errorf("a library that is not there: %v", err)
	}
	broken, size := pgtest.Damage(t, st.dsn, "events")
	if err := st.Damaged(); !errors.Is(err, ErrDamaged) || !strings.Contains(err.Error(), "invalid page") {
		t.Errorf("a damaged one: %v", err)
	}
	if err := st.CheckTools(); err != nil {
		t.Skip("no pg_dump / pg_restore here (embedded PostgreSQL has none): ", err)
	}

	dir := t.TempDir()
	if err := st.Backup(filepath.Join(dir, "damaged.dump")); !errors.Is(err, ErrDamaged) {
		t.Errorf("its copy: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*")); len(left) != 0 {
		t.Errorf("half a copy is left: %v", left)
	}
	other := openTest(t)
	other.UpsertAdmin("other", "hash")
	if err := other.Backup(filepath.Join(dir, "no such folder", "x.dump")); err == nil || errors.Is(err, ErrDamaged) {
		t.Errorf("a copy that finds no place says %v", err)
	}
	file := filepath.Join(dir, "other.dump")
	if err := other.Backup(file); err != nil {
		t.Fatal(err)
	}

	if _, err := st.RestoreFile(file); !errors.Is(err, ErrDamaged) || !strings.Contains(err.Error(), "no restore: ") {
		t.Errorf("a restore that keeps a copy first: %v", err)
	}
	if _, err := st.RestoreWithoutCopy(filepath.Join(dir, "none.dump"), nil); err == nil || errors.Is(err, ErrNotPutBack) {
		t.Errorf("a restore of nothing: %v", err)
	}
	os.Truncate(broken, size)
	if _, err := st.AdminByName("boss"); err != nil || st.Damaged() != nil {
		t.Fatalf("the refused restores changed something: %v %v", err, st.Damaged())
	}

	pgtest.Damage(t, st.dsn, "events")
	_, err := st.RestoreWithoutCopy(file, func() error { return errors.New("the disk is full") })
	if !errors.Is(err, ErrNotPutBack) || !strings.Contains(err.Error(), "the disk is full") || !strings.Contains(err.Error(), "there is no copy of it") {
		t.Errorf("one that fails when the backup is in: %v", err)
	}
	if _, err := st.RestoreWithoutCopy(file, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AdminByName("other"); err != nil || countAdmins(st) != 1 || st.Damaged() != nil {
		t.Errorf("after it: %v, %d admins, %v", err, countAdmins(st), st.Damaged())
	}
}

// The reason of a failed restore is shown to the owner: what PostgreSQL's tool
// says went wrong, not the command or the details it prints after that.
func TestToolErrorIsTheReason(t *testing.T) {
	for _, c := range []struct{ out, want string }{
		{"pg_restore: error: could not execute query: ERROR:  relation \"users\" does not exist\nCommand was: ALTER TABLE ONLY public.users\n    DROP CONSTRAINT users_pkey;\n",
			"pg_restore: error: could not execute query: ERROR:  relation \"users\" does not exist"},
		{"pg_restore: warning: something small\npg_restore: error: COPY failed for table \"users\": ERROR:  value too long\nCONTEXT:  COPY users, line 1\n",
			"pg_restore: error: COPY failed for table \"users\": ERROR:  value too long"},
		{"pg_restore: connecting\npg_restore: [archiver] unexpected end of file\n", "pg_restore: [archiver] unexpected end of file"},
		{"", ""},
	} {
		if got := toolError([]byte(c.out)); got != c.want {
			t.Errorf("%q\n says %q, want %q", c.out, got, c.want)
		}
	}
}
