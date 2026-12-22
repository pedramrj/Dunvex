package server

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/backup"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/store"
	_ "modernc.org/sqlite"
)

// restore uploads a file to Restore (Settings › Backup).
func (c *client) restore(name string, data []byte) (int, map[string]any) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", name)
	fw.Write(data)
	mw.Close()
	req, _ := http.NewRequest("POST", c.base+"/restore", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-Dunvex", "1")
	res, err := c.hc.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	out := map[string]any{}
	json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func sqliteFile(t *testing.T, stmts ...string) []byte {
	t.Helper()
	file := filepath.Join(t.TempDir(), "x.db")
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(file))
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range stmts {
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

// What a user of another panel meets in Settings › Backup: the file they have
// is not a Dunvex backup. Restore must say what it is and leave the panel
// exactly as it was; it used to empty it and ask for a new owner.
func TestRestoreRefusesWhatIsNotADunvexBackup(t *testing.T) {
	srv, st, owner, _ := safetyServer(t)
	st.CreateUser(&store.User{Name: "mine", UUID: "m", SubToken: "m"})
	hiddify, err := os.ReadFile("../migrate/testdata/hiddify-full.json")
	if err != nil {
		t.Fatal(err)
	}
	before := st.AllSettings()
	dunvex := []string{
		`CREATE TABLE settings(key TEXT PRIMARY KEY, value TEXT NOT NULL)`,
		`CREATE TABLE admins(id INTEGER PRIMARY KEY, username TEXT, password_hash TEXT, created_at INTEGER)`,
		`CREATE TABLE users(id INTEGER PRIMARY KEY, name TEXT, uuid TEXT, sub_token TEXT, created_at INTEGER)`,
		`CREATE TABLE inbounds(id INTEGER PRIMARY KEY, preset TEXT, port INTEGER, created_at INTEGER)`,
	}
	for _, c := range []struct {
		name, want string
		data       []byte
		panel      string
		users      float64
	}{
		{"hiddify.json", "this is a backup of Hiddify Manager", hiddify, "hiddify", 12},
		{"x-ui.db", "this is a backup of 3X-UI", sqliteFile(t,
			`CREATE TABLE inbounds(id INTEGER PRIMARY KEY, user_id INTEGER, up INTEGER, down INTEGER, total INTEGER, remark TEXT, enable NUMERIC, expiry_time INTEGER, listen TEXT, port INTEGER, protocol TEXT, settings TEXT, stream_settings TEXT, tag TEXT, sniffing TEXT)`,
			`CREATE TABLE settings(id INTEGER PRIMARY KEY, key TEXT, value TEXT)`,
			`CREATE TABLE users(id INTEGER PRIMARY KEY, username TEXT, password TEXT)`,
			`CREATE TABLE client_traffics(id INTEGER PRIMARY KEY, inbound_id INTEGER, enable NUMERIC, email TEXT, up INTEGER, down INTEGER, expiry_time INTEGER, total INTEGER, reset INTEGER)`,
			`INSERT INTO inbounds VALUES(1,1,0,0,0,'in',1,0,'',443,'vless','{"clients":[{"id":"11111111-2222-4333-8444-555555555555","email":"sara","subId":"abcdef","enable":true}]}','{}','in-443','{}')`), "3x-ui", 1},
		{"other.db", store.ErrNotDunvex.Error(), sqliteFile(t, `CREATE TABLE notes(id INTEGER PRIMARY KEY, body TEXT)`), "", 0},
		{"photo.jpg", store.ErrNotDunvex.Error(), []byte("\xff\xd8\xff\xe0 not a backup"), "", 0},
		{"list.json", store.ErrNotDunvex.Error(), []byte(`{"hello":"world"}`), "", 0},
		// a Dunvex panel nobody had set up: what the automatic backup of a new server held
		{"dunvex-20261215-054310.db", store.ErrNoOwner.Error(), sqliteFile(t, dunvex...), "", 0},
	} {
		code, out := owner.restore(c.name, c.data)
		msg, _ := out["error"].(string)
		if code != 400 || !strings.Contains(msg, c.want) {
			t.Errorf("%s: %d %q, want 400 with %q", c.name, code, msg, c.want)
		}
		if c.panel != "" && (out["panel"] != c.panel || out["users"] != c.users) {
			t.Errorf("%s: %v, want %s with %v users", c.name, out, c.panel, c.users)
		}
		if c.panel == "" && out["panel"] != nil {
			t.Errorf("%s is taken for a backup of %v", c.name, out["panel"])
		}
		if left, _ := filepath.Glob(filepath.Join(srv.Home, "restore*")); len(left) != 0 {
			t.Errorf("%s: left in the panel's folder: %v", c.name, left)
		}
		if left, _ := filepath.Glob(filepath.Join(srv.Home, "backups", "*")); len(left) != 0 {
			t.Errorf("%s: left in the backups: %v", c.name, left)
		}
	}
	if as, _ := st.Admins(); len(as) != 1 || srv.SetupPending() {
		t.Error("the panel lost its owner")
	}
	if _, err := st.UserByName("mine"); err != nil {
		t.Error("the panel lost its user")
	}
	after := st.AllSettings()
	for k, v := range before {
		if after[k] != v {
			t.Errorf("the setting %s changed", k)
		}
	}
	if backup.RestoreStaged(srv.Home, st) != nil {
		t.Error("a restore is staged for the next start")
	}
}

// A damaged database cannot be copied first, so the page restores nothing over it, and
// it says what does (the same words as dunvex db restore).
func TestNoRestoreOverADamagedDatabase(t *testing.T) {
	srv, st, owner, _ := safetyServer(t)
	if err := st.CheckTools(); err != nil {
		t.Skip("no pg_dump / pg_restore here (embedded PostgreSQL has none): ", err)
	}
	file := filepath.Join(t.TempDir(), "monday.dump")
	if err := st.Backup(file); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(file)
	pgtest.Damage(t, st.DSN(), "events")
	code, out := owner.restore("monday.dump", data)
	msg, _ := out["error"].(string)
	if code != 500 || !strings.HasPrefix(msg, "no restore: the database is damaged: ERROR: invalid page") || !strings.Contains(msg, "dunvex db restore --no-copy <file>") {
		t.Errorf("%d %q", code, msg)
	}
	if left, _ := filepath.Glob(filepath.Join(srv.Home, "backups", "*")); len(left) != 0 || backup.Staged(srv.Home) {
		t.Errorf("staged: %v, in the backups: %v", backup.Staged(srv.Home), left)
	}
}

// How the last restore went is on the page: it runs while the panel is down,
// so a failure would otherwise look like a restore that did nothing.
func TestBackupsShowTheLastRestore(t *testing.T) {
	srv, st, owner, _ := safetyServer(t)
	if _, out := owner.do("GET", "/backups", nil); out["lastRestore"] != nil {
		t.Errorf("there was none: %v", out["lastRestore"])
	}
	if err := backup.Stage(srv.Home, sqliteFile(t, `CREATE TABLE notes(id INTEGER PRIMARY KEY)`), "monday.db", ""); err != nil {
		t.Fatal(err)
	}
	backup.RestoreStaged(srv.Home, st)
	_, out := owner.do("GET", "/backups", nil)
	last, _ := out["lastRestore"].(map[string]any)
	if last == nil || last["from"] != "monday.db" || last["error"] != store.ErrNotDunvex.Error() || last["at"] == nil {
		t.Errorf("last restore: %v", out["lastRestore"])
	}
}

// The setup link hands the whole panel over: a database that does not answer
// must not bring it up.
func TestNoSetupWhileTheDatabaseIsAway(t *testing.T) {
	srv, st, _, _ := safetyServer(t)
	st.SetSetting("setup_token", "the-token")
	if srv.SetupPending() {
		t.Fatal("there is an owner")
	}
	st.DB.Exec(`ALTER TABLE admins RENAME TO admins_away`)
	defer st.DB.Exec(`ALTER TABLE admins_away RENAME TO admins`)
	if srv.SetupPending() {
		t.Error("a table that cannot be read is not a new panel")
	}
}
