package store

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// oldSQLite makes a data.db as Dunvex wrote it before PostgreSQL: the same
// tables in SQLite's words, written in WAL mode and left with its log.
func oldSQLite(t *testing.T, withAdded bool, rows ...string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "data.db")
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(file)+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	toSQLite := func(s string) string {
		s = strings.ReplaceAll(s, "BIGSERIAL PRIMARY KEY", "INTEGER PRIMARY KEY AUTOINCREMENT")
		return regexp.MustCompile(`\bBIGINT\b`).ReplaceAllString(s, "INTEGER")
	}
	for _, q := range schema() {
		if _, err := db.Exec(toSQLite(q)); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if withAdded {
		for _, c := range addedColumns {
			db.Exec(`ALTER TABLE ` + c.table + ` ADD COLUMN ` + c.column + ` ` + toSQLite(c.def))
		}
	}
	for _, q := range rows {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	return file
}

func TestImportSQLite(t *testing.T) {
	file := oldSQLite(t, true,
		`INSERT INTO settings VALUES('panel_port','2096'),('note','why? 100% _x_ \ ''q''')`,
		`INSERT INTO admins(username,password_hash,created_at,role,balance) VALUES('boss','h',1,'owner',0),('seller','h',2,'reseller',300)`,
		`INSERT INTO users(id,name,uuid,password,sub_token,created_at,tg_chat,note,tags,used_up) VALUES
			(5,'علی','u','p','t1',1,7123456789,'a'||char(0)||'b','["vip"]',12.6),
			(9,'Ali','u2','p','t2',1,0,CAST(x'61ff62' AS TEXT),'[]','42')`,
		`INSERT INTO "usage" VALUES(5,480000,10,20),(9,480000,1,2)`,
		`INSERT INTO inbounds(id,preset,remark,port,params,created_at) VALUES(3,'vless','','443','{"sni":"x"}',1)`,
		`INSERT INTO nodes(name,address,agent_port,fingerprint,created_at,names_json,names_only) VALUES('de','1.2.3.4',62050,'ff',1,'[{"name":"a.b","role":"direct","configs":true}]',1)`,
		`INSERT INTO trials(chat,at) VALUES(7123456790,1)`,
		`INSERT INTO events(at,kind,message) VALUES(1,'x','old event')`,
	)
	// a write the WAL still holds: the importer must see it
	st := openTest(t)
	res, err := st.ImportSQLite(file, false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Rows != 12 || res.Cleaned != 2 || len(res.Skipped) != 0 {
		t.Fatalf("result: %+v", res)
	}
	if st.GetSetting("note", "") != `why? 100% _x_ \ 'q'` || st.GetSetting("panel_port", "") != "2096" {
		t.Fatal("settings")
	}
	ali, err := st.UserByName("علی")
	if err != nil || ali.ID != 5 || ali.TGChat != 7123456789 || ali.Note != "ab" || ali.UsedUp != 13 || len(ali.Tags) != 1 {
		t.Fatalf("user: %+v %v", ali, err)
	}
	if u, _ := st.UserByName("Ali"); u == nil || u.Note != "a�b" || u.UsedUp != 42 {
		t.Fatalf("text cleaned, numbers read: %+v", u)
	}
	n, _ := st.Nodes()
	if len(n) != 1 || !n[0].NamesOnly || len(n[0].Names) != 1 {
		t.Fatalf("node: %+v", n)
	}
	// new rows get ids after the copied ones
	u := &User{Name: "new", UUID: "n", SubToken: "t3"}
	if err := st.CreateUser(u); err != nil || u.ID != 10 {
		t.Fatalf("next id %d %v", u.ID, err)
	}
	in := &Inbound{Preset: "x", Port: 1}
	if st.CreateInbound(in); in.ID != 4 {
		t.Fatalf("next inbound id %d", in.ID)
	}
	// the file is untouched, and a second import onto data is refused
	if _, err := st.ImportSQLite(file, false); !errors.Is(err, ErrNotEmpty) {
		t.Fatalf("import onto data: %v", err)
	}
	if _, err := os.Stat(file + "-wal"); err != nil {
		t.Fatalf("the file's log should still be there: %v", err)
	}
	// with wipe it replaces everything
	if res, err := st.ImportSQLite(file, true); err != nil || res.Rows != 12 {
		t.Fatalf("wipe: %+v %v", res, err)
	}
	if _, err := st.UserByName("new"); !errors.Is(err, ErrNotFound) {
		t.Fatal("wipe left a row")
	}
}

func TestImportOldDunvex(t *testing.T) {
	// an early data.db: none of the columns added later (an admin had no role: each was an owner)
	file := oldSQLite(t, false,
		`INSERT INTO admins(username,password_hash,created_at) VALUES('boss','h',1)`,
		`INSERT INTO users(name,uuid,password,sub_token,created_at) VALUES('old','u','p','t',1)`,
		`INSERT INTO settings VALUES('panel_port','8443')`)
	st := openTest(t)
	fill(t, st)
	if _, err := st.RestoreFile(file); err != nil { // a SQLite backup restores through the importer
		t.Fatal(err)
	}
	u, err := st.UserByName("old")
	if err != nil || u.Tags == nil || u.OwnerID != 0 || u.ResetPeriod != "none" || st.GetSetting("panel_port", "") != "8443" {
		t.Fatalf("old file: %+v %v", u, err)
	}
	if a, err := st.FirstAdmin(); err != nil || a.Username != "boss" || countAdmins(st) != 1 {
		t.Fatalf("the old file's admin: %+v %v", a, err)
	}
}

func TestImportRefusesBrokenData(t *testing.T) {
	file := oldSQLite(t, true, `INSERT INTO admins(username,password_hash,created_at) VALUES('boss','h',1)`,
		`INSERT INTO users(name,uuid,password,sub_token,created_at,used_up) VALUES('x','u','p','t',1,'lots')`)
	st := openTest(t)
	st.SetSetting("keep", "me")
	if _, err := st.ImportSQLite(file, true); err == nil || !strings.Contains(err.Error(), "not a number") {
		t.Fatalf("broken value: %v", err)
	}
	if st.GetSetting("keep", "") != "me" { // the transaction rolled back: nothing changed
		t.Fatal("a failed import changed the database")
	}
}
