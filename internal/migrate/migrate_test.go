package migrate

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"database/sql"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// the key the test tokens were signed with (computed apart, the way
// Marzban's Python code does it)
const testSecret = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

const (
	tokNew   = "YWxpX3JlemEsMTcwMDAwMDAwMAi5udydevgG" // ali_reza at 1700000000
	tokNew2  = "U2FyYSwxNzUwMDAwMDAwazdiH9IWb_"       // Sara at 1750000000
	tokJWT   = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiJhbGlfcmV6YSIsImFjY2VzcyI6InN1YnNjcmlwdGlvbiIsImlhdCI6MTYwMDAwMDAwMH0.UvOMUrx-Gw62llvjnrNFsPAYeIHMc3ba68OKT9UVYNU"
	tokAdmin = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiJhbGlfcmV6YSIsImFjY2VzcyI6ImFkbWluIiwiaWF0IjoxNjAwMDAwMDAwfQ.9kSAddjV_n4CilCB4m7FSuOBWil0MJ6xEaxYNMEHUtk"
)

func TestMarzbanTokens(t *testing.T) {
	for _, c := range []struct {
		tok, name string
		at        int64
	}{{tokNew, "ali_reza", 1700000000000}, {tokNew2, "Sara", 1750000000000}, {tokJWT, "ali_reza", 1600000000000}} {
		name, at, ok := MarzbanUser(c.tok, testSecret)
		if !ok || name != c.name || at != c.at {
			t.Errorf("%s: %q %d %v", c.tok[:12], name, at, ok)
		}
	}
	for _, bad := range []string{tokAdmin, tokNew[:len(tokNew)-1] + "x", "short", tokJWT + "x"} {
		if _, _, ok := MarzbanUser(bad, testSecret); ok {
			t.Errorf("%q should not open anyone", bad)
		}
	}
	if _, _, ok := MarzbanUser(tokNew, "another-secret"); ok {
		t.Error("another key must not open it")
	}
}

// makeDB writes a SQLite database from statements.
func makeDB(t *testing.T, path string, stmts ...string) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("%v: %s", err, s)
		}
	}
}

func TestXUIClientsInInbounds(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "x-ui.db")
	makeDB(t, path,
		`CREATE TABLE settings (id INTEGER PRIMARY KEY, key TEXT, value TEXT)`,
		`INSERT INTO settings(key,value) VALUES ('subPath','/abc/'),('subDomain','sub.example.com'),('subCertFile','/c.pem'),('subKeyFile','/k.pem'),('subJsonEnable','true'),('subJsonPath','/js/')`,
		`CREATE TABLE inbounds (id INTEGER PRIMARY KEY, up INTEGER, down INTEGER, total INTEGER, remark TEXT, enable INTEGER, expiry_time INTEGER, port INTEGER, protocol TEXT, settings TEXT, stream_settings TEXT, tag TEXT)`,
		`INSERT INTO inbounds(remark,enable,port,protocol,settings,tag) VALUES
			('vless-443',1,443,'vless','{"clients":[{"id":"11111111-2222-3333-4444-555555555555","email":"ali","subId":"s1","totalGB":10737418240,"expiryTime":1900000000000,"enable":true,"limitIp":2,"comment":"vip"},{"id":"22222222-2222-3333-4444-555555555555","email":"bob","subId":"s2","totalGB":0,"expiryTime":-864000000,"enable":true},{"id":"33333333-2222-3333-4444-555555555555","email":"nolink","subId":"","enable":false}]}','in-1'),
			('trojan',1,8443,'trojan','{"clients":[{"password":"pw","email":"ali-2","subId":"s1","totalGB":5368709120,"expiryTime":1800000000000,"enable":false,"limitIp":3}]}','in-2')`,
		`CREATE TABLE client_traffics (id INTEGER PRIMARY KEY, inbound_id INTEGER, enable INTEGER, email TEXT, up INTEGER, down INTEGER, expiry_time INTEGER, total INTEGER)`,
		`INSERT INTO client_traffics(inbound_id,enable,email,up,down) VALUES (1,1,'ali',100,200),(2,1,'ali-2',1000,2000),(1,1,'bob',5,5)`,
	)
	b, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	if b.Panel != XUI || len(b.Users) != 3 {
		t.Fatalf("panel %s, %d users", b.Panel, len(b.Users))
	}
	ali, bob, nolink := b.Users[0], b.Users[1], b.Users[2]
	if ali.Key != "s1" || ali.Name != "ali" || ali.Used != 3300 || ali.DataLimit != 15<<30 || ali.ExpireAt != 1900000000 ||
		!ali.Enabled || ali.IPLimit != 3 || ali.UUID != "11111111-2222-3333-4444-555555555555" || !strings.Contains(ali.Note, "vip") {
		t.Errorf("ali (two clients, one link): %+v", ali)
	}
	if bob.Key != "s2" || bob.DataLimit != 0 || bob.ExpireAt != 0 || bob.DurationDays != 10 {
		t.Errorf("bob (starts at the first connection): %+v", bob)
	}
	if nolink.Key != "" || nolink.Enabled {
		t.Errorf("a client without a subscription id has no link: %+v", nolink)
	}
	if len(b.Routes) != 2 {
		t.Fatalf("routes: %+v", b.Routes)
	}
	if r := b.Routes[0]; r.Scheme != "https" || r.Port != 2096 || r.Path != "/abc/" || r.Format != "" || len(r.Hosts) != 1 || r.Hosts[0] != "sub.example.com" {
		t.Errorf("the links' route: %+v", r)
	}
	if r := b.Routes[1]; r.Path != "/js/" || r.Format != FormatXray {
		t.Errorf("the JSON route: %+v", r)
	}
}

func TestXUIClientsTable(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "x-ui.db")
	makeDB(t, path,
		`CREATE TABLE settings (id INTEGER PRIMARY KEY, key TEXT, value TEXT)`,
		`INSERT INTO settings(key,value) VALUES ('subURI','https://links.example.com/s/'),('subPort','2097')`,
		`CREATE TABLE inbounds (id INTEGER PRIMARY KEY, remark TEXT, port INTEGER, protocol TEXT, settings TEXT, tag TEXT)`,
		`INSERT INTO inbounds(remark,port,protocol,settings,tag) VALUES ('v',443,'vless','{"clients":[]}','in-1')`,
		`CREATE TABLE clients (id INTEGER PRIMARY KEY, email TEXT, sub_id TEXT, uuid TEXT, limit_ip INTEGER, total_gb INTEGER, expiry_time INTEGER, enable INTEGER, comment TEXT, traffic_reset TEXT, created_at INTEGER)`,
		`INSERT INTO clients(email,sub_id,uuid,limit_ip,total_gb,expiry_time,enable,comment,traffic_reset,created_at) VALUES
			('sara','abc123','aaaaaaaa-2222-3333-4444-555555555555',1,1073741824,0,1,'','monthly',1700000000000)`,
		`CREATE TABLE client_traffics (id INTEGER PRIMARY KEY, email TEXT, up INTEGER, down INTEGER)`,
		`INSERT INTO client_traffics(email,up,down) VALUES ('sara',7,8)`,
	)
	b, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Users) != 1 {
		t.Fatalf("users: %+v", b.Users)
	}
	u := b.Users[0]
	if u.Key != "abc123" || u.Used != 15 || u.DataLimit != 1<<30 || u.ResetPeriod != "monthly" || u.CreatedAt != 1700000000 || u.ExpireAt != 0 {
		t.Errorf("sara: %+v", u)
	}
	if r := b.Routes; len(r) != 1 || r[0].Port != 443 || r[0].Path != "/s/" || r[0].Hosts[0] != "links.example.com" {
		t.Errorf("subURI decides the links' address: %+v", r)
	}
}

// Trojan and Shadowsocks clients have no UUID: their marks say who is who in
// two backups of one panel, also when 3X-UI was updated in between and keeps
// its clients in a table now.
func TestXUIMarks(t *testing.T) {
	read := func(secret string, stmts ...string) []string {
		t.Helper()
		path := filepath.Join(t.TempDir(), "x-ui.db")
		makeDB(t, path, append([]string{`CREATE TABLE settings (id INTEGER PRIMARY KEY, key TEXT, value TEXT)`,
			`INSERT INTO settings(key,value) VALUES ('secret','` + secret + `')`,
			`CREATE TABLE inbounds (id INTEGER PRIMARY KEY, remark TEXT, port INTEGER, protocol TEXT, settings TEXT, tag TEXT)`}, stmts...)...)
		b, err := Read(path)
		if err != nil {
			t.Fatal(err)
		}
		if len(b.Users) == 0 {
			t.Fatal("no users")
		}
		// a long link id marks the user by itself
		if u := b.Users[0]; (u.KeyMark != "") != (len(u.Key) >= 16) || u.KeyMark != "" && !slices.Contains(u.Marks, u.KeyMark) {
			t.Errorf("link id %q: its mark is %q, of %q", u.Key, u.KeyMark, u.Marks)
		}
		return b.Users[0].Marks
	}
	inInbound := func(client string) string {
		return `INSERT INTO inbounds(remark,port,protocol,settings,tag) VALUES ('t',443,'trojan','{"clients":[` + client + `]}','in-1')`
	}
	inTable := func(password string) []string {
		return []string{inInbound(""), `CREATE TABLE clients (id INTEGER PRIMARY KEY, email TEXT, sub_id TEXT, uuid TEXT, password TEXT, enable INTEGER)`,
			`INSERT INTO clients(email,sub_id,uuid,password,enable) VALUES ('Sara@Shop','','11111111-2222-3333-4444-555555555555','` + password + `',1)`}
	}
	for _, c := range []struct {
		what string
		a, b []string
		same bool
	}{
		{"before and after the update", read("one", inInbound(`{"password":"Qm9uam91cg10","email":"sara@shop"}`)), read("one", inTable("Qm9uam91cg10")...), true},
		{"3X-UI's settings were reset", read("one", inTable("Qm9uam91cg10")...), read("two", inTable("Qm9uam91cg10")...), true},
		{"another password", read("one", inInbound(`{"password":"Qm9uam91cg10","email":"sara@shop"}`)), read("one", inInbound(`{"password":"Qm9uam91cg11","email":"sara@shop"}`)), false},
		{"another name", read("one", inInbound(`{"password":"Qm9uam91cg10","email":"sara@shop"}`)), read("one", inInbound(`{"password":"Qm9uam91cg10","email":"sara"}`)), false},
		{"a password typed by hand", read("one", inInbound(`{"password":"1234","email":"sara@shop"}`)), read("one", inInbound(`{"password":"1234","email":"sara@shop"}`)), true},
		{"the same one in another panel", read("one", inInbound(`{"password":"1234","email":"sara@shop"}`)), read("two", inInbound(`{"password":"1234","email":"sara@shop"}`)), false},
		{"no password at all", read("one", inInbound(`{"email":"sara@shop"}`)), read("one", inInbound(`{"email":"sara@shop"}`)), false},
		{"only the link id is what it was", read("one", inInbound(`{"password":"Qm9uam91cg10","email":"sara@shop","subId":"k3v9x2m1q8w7e5r4"}`)), read("one", inInbound(`{"password":"Qm9uam91cg11","email":"sara","subId":"k3v9x2m1q8w7e5r4"}`)), true},
		{"that link id in another panel", read("one", inInbound(`{"email":"sara@shop","subId":"k3v9x2m1q8w7e5r4"}`)), read("two", inInbound(`{"email":"sara@shop","subId":"k3v9x2m1q8w7e5r4"}`)), false},
		{"a link id typed by hand", read("one", inInbound(`{"email":"sara@shop","subId":"12"}`)), read("one", inInbound(`{"email":"sara@shop","subId":"12"}`)), false},
		{"a password without a name", read("one", inInbound(`{"password":"Qm9uam91cg10"}`)), read("one", inInbound(`{"password":"Qm9uam91cg10"}`)), true},
		{"that password in another panel", read("one", inInbound(`{"password":"Qm9uam91cg10"}`)), read("two", inInbound(`{"password":"Qm9uam91cg10"}`)), false},
		{"a short one without a name", read("one", inInbound(`{"password":"1234"}`)), read("one", inInbound(`{"password":"1234"}`)), false},
		{"one that another client has as well", read("one", inInbound(`{"password":"Qm9uam91cg10"}`)), read("one", inInbound(`{"password":"Qm9uam91cg10"},{"password":"Qm9uam91cg10","email":"sara@shop"}`)), false},
	} {
		if same := slices.ContainsFunc(c.a, func(m string) bool { return slices.Contains(c.b, m) }); same != c.same {
			t.Errorf("%s: one person %v, want %v", c.what, same, c.same)
		}
	}
}

// What the owner says about somebody from Marzban or Hiddify is remembered by a
// mark, too: Marzban's names mean somebody only under its own signing key.
func TestMarksOfMarzbanAndHiddify(t *testing.T) {
	marzbanUser := func(key, name string) User {
		t.Helper()
		path := filepath.Join(t.TempDir(), "db.sqlite3")
		makeDB(t, path, `CREATE TABLE users (id INTEGER PRIMARY KEY, username VARCHAR(34), status VARCHAR(8))`, `INSERT INTO users VALUES (1,'`+name+`','active')`,
			`CREATE TABLE proxies (id INTEGER PRIMARY KEY, user_id INTEGER, type VARCHAR(11), settings JSON)`,
			`CREATE TABLE jwt (id INTEGER PRIMARY KEY, secret_key VARCHAR(64))`, `INSERT INTO jwt VALUES (1,'`+key+`')`)
		b, err := Read(path)
		if err != nil {
			t.Fatal(err)
		}
		return b.Users[0]
	}
	marzban := func(key, name string) []string { return marzbanUser(key, name).Marks }
	hiddifyUser := func(id, name string) User {
		return hiddify(t, `{"users":[{"name":"`+name+`","uuid":"`+id+`"}],"domains":[],"hconfigs":[{"key":"proxy_path","value":"p"}]}`).Users[0]
	}
	of := func(id, name string) []string { return hiddifyUser(id, name).Marks }
	const one, two = "11111111-2222-4333-8444-555555555551", "11111111-2222-4333-8444-555555555552"
	for _, c := range []struct {
		what string
		a, b []string
		same bool
	}{
		{"Marzban, the same name", marzban("key", "Sara"), marzban("key", "sara"), true},
		{"Marzban, another name", marzban("key", "sara"), marzban("key", "ali"), false},
		{"Marzban, the name in another panel", marzban("key", "sara"), marzban("another", "sara"), false},
		{"Marzban without its key", marzban("", "sara"), marzban("", "sara"), false},
		{"Hiddify, the same UUID", of(one, "sara"), of(strings.ToUpper(one), "Sara"), true},
		{"Hiddify, another UUID", of(one, "sara"), of(two, "sara"), false},
		{"Marzban, the link's own", marzban("key", "Sara"), []string{marzbanUser("key", "sara").KeyMark}, true},
		{"Hiddify, the link's own", of(one, "sara"), []string{hiddifyUser(one, "Sara").KeyMark}, true},
	} {
		if same := slices.ContainsFunc(c.a, func(m string) bool { return slices.Contains(c.b, m) }); same != c.same {
			t.Errorf("%s: one person %v, want %v", c.what, same, c.same)
		}
	}
}

func marzbanTables() []string {
	return []string{
		`CREATE TABLE users (id INTEGER PRIMARY KEY, username VARCHAR(34) COLLATE NOCASE, status VARCHAR(8), used_traffic BIGINT, data_limit BIGINT, data_limit_reset_strategy VARCHAR(8), expire INTEGER, sub_revoked_at DATETIME, created_at DATETIME, note VARCHAR(500), on_hold_expire_duration BIGINT)`,
		`INSERT INTO users VALUES
			(1,'ali_reza','active',500,1073741824,'month',1900000000,NULL,'2023-11-01 10:00:00.000000','first',NULL),
			(2,'Sara','on_hold',0,NULL,'no_reset',NULL,'2025-06-01 00:00:00','2024-01-01 00:00:00',NULL,2592000),
			(3,'gone','disabled',9,0,'year',NULL,NULL,'2024-01-01 00:00:00',NULL,NULL)`,
		`CREATE TABLE proxies (id INTEGER PRIMARY KEY, user_id INTEGER, type VARCHAR(11), settings JSON)`,
		`INSERT INTO proxies VALUES (1,1,'VMess','{"id":"bbbbbbbb-2222-3333-4444-555555555555"}'),(2,1,'VLESS','{"id":"cccccccc-2222-3333-4444-555555555555","flow":""}'),(3,2,'Trojan','{"password":"x"}')`,
		`CREATE TABLE jwt (id INTEGER PRIMARY KEY, secret_key VARCHAR(64))`,
		`INSERT INTO jwt VALUES (1,'` + testSecret + `')`,
	}
}

func checkMarzbanUsers(t *testing.T, b *Backup) {
	t.Helper()
	if b.Panel != Marzban || len(b.Users) != 3 || b.Secret != testSecret {
		t.Fatalf("panel %s, %d users, key %q", b.Panel, len(b.Users), b.Secret)
	}
	ali, sara, gone := b.Users[0], b.Users[1], b.Users[2]
	if ali.Key != "ali_reza" || ali.UUID != "cccccccc-2222-3333-4444-555555555555" || ali.DataLimit != 1<<30 || ali.Used != 500 ||
		ali.ExpireAt != 1900000000 || ali.ResetPeriod != "monthly" || !ali.Enabled || ali.Note != "first" {
		t.Errorf("ali: %+v", ali)
	}
	created := time.Date(2023, 11, 1, 10, 0, 0, 0, time.UTC).UnixMilli()
	if ali.Since != created {
		t.Errorf("ali's links count from its creation: %d, want %d", ali.Since, created)
	}
	if sara.Key != "sara" || sara.DurationDays != 30 || sara.ExpireAt != 0 || sara.DataLimit != 0 || sara.Since != time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC).UnixMilli() {
		t.Errorf("sara (on hold, link revoked in June 2025): %+v", sara)
	}
	if gone.Enabled || gone.ResetPeriod != "none" {
		t.Errorf("gone: %+v", gone)
	}
}

func TestMarzbanSQLite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "db.sqlite3")
	makeDB(t, path, marzbanTables()...)
	b, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	checkMarzbanUsers(t, b)
	if len(b.Routes) != 1 || !b.Routes[0].Guess || b.Routes[0].Path != "/sub/" || b.Routes[0].Port != 8000 {
		t.Fatalf("without the .env the address is a guess: %+v", b.Routes)
	}

	// one pasted link settles it
	ex := b.ApplyLink("https://panel.example.com/sub/" + tokNew + "/#ali")
	if ex.Error != "" || ex.User != "ali_reza" {
		t.Fatalf("the link: %+v", ex)
	}
	if r := b.Routes; len(r) != 1 || r[0].Guess || r[0].Port != 443 || r[0].Scheme != "https" || r[0].Hosts[0] != "panel.example.com" {
		t.Fatalf("the route after the link: %+v", r)
	}
	// Sara's link from before the revoke opens no one; an unknown link neither
	if ex := b.ApplyLink("https://panel.example.com/sub/" + tokNew2); ex.User != "Sara" || ex.Error != "" {
		t.Errorf("Sara's link after the revoke: %+v", ex)
	}
	if ex := b.ApplyLink("https://panel.example.com/sub/" + tokJWT); ex.User != "ali_reza" || ex.Error != "revoked" {
		t.Errorf("a token older than the user: %+v", ex)
	}
	if ex := b.ApplyLink("https://panel.example.com/sub/nothing-here-at-all"); ex.Error != "noUser" {
		t.Errorf("an unknown link: %+v", ex)
	}
	if ex := b.ApplyLink("panel.example.com/sub/x"); ex.Error != "notLink" {
		t.Errorf("not a link: %+v", ex)
	}
}

func targz(t *testing.T, path string, files map[string][]byte) {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, data := range files {
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(data)), Typeflag: tar.TypeReg})
		tw.Write(data)
	}
	tw.Close()
	gz.Close()
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestMarzbanArchive(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "db.sqlite3")
	makeDB(t, db, marzbanTables()...)
	data, _ := os.ReadFile(db)
	env := []byte("UVICORN_PORT = 8000\n# a comment\nXRAY_SUBSCRIPTION_URL_PREFIX = \"https://sub.example.com\"\nXRAY_SUBSCRIPTION_PATH=mysub\n")
	arch := filepath.Join(dir, "backup.tar.gz")
	targz(t, arch, map[string][]byte{"opt/marzban/.env": env, "var/lib/marzban/db.sqlite3": data, "var/lib/marzban/xray_config.json": []byte(`{"inbounds":[]}`)})
	b, err := Read(arch)
	if err != nil {
		t.Fatal(err)
	}
	checkMarzbanUsers(t, b)
	if r := b.Routes; len(r) != 1 || r[0].Guess || r[0].Port != 443 || r[0].Path != "/mysub/" || r[0].Hosts[0] != "sub.example.com" {
		t.Fatalf("the .env decides the address: %+v", r)
	}
}

func TestMarzbanMySQLDump(t *testing.T) {
	dump := "-- MySQL dump 10.13  Distrib 8.0.36\n/*!40101 SET NAMES utf8mb4 */;\n" +
		"CREATE TABLE `users` (\n  `id` int NOT NULL AUTO_INCREMENT,\n  `username` varchar(34) COLLATE utf8mb4_general_ci DEFAULT NULL,\n  `status` enum('active','disabled','limited','expired','on_hold') NOT NULL,\n" +
		"  `used_traffic` bigint DEFAULT NULL,\n  `data_limit` bigint DEFAULT NULL,\n  `data_limit_reset_strategy` enum('no_reset','day','week','month','year') NOT NULL,\n  `expire` int DEFAULT NULL,\n" +
		"  `sub_revoked_at` datetime DEFAULT NULL,\n  `created_at` datetime DEFAULT NULL,\n  `note` varchar(500) DEFAULT NULL,\n  `on_hold_expire_duration` bigint DEFAULT NULL,\n  PRIMARY KEY (`id`),\n  UNIQUE KEY `ix_users_username` (`username`)\n) ENGINE=InnoDB;\n" +
		"INSERT INTO `users` VALUES (1,'ali_reza','active',500,1073741824,'month',1900000000,NULL,'2023-11-01 10:00:00','first',NULL),(2,'Sara','on_hold',0,NULL,'no_reset',NULL,'2025-06-01 00:00:00','2024-01-01 00:00:00',NULL,2592000),(3,'gone','disabled',9,0,'year',NULL,NULL,'2024-01-01 00:00:00','it\\'s (gone), really;',NULL);\n" +
		"CREATE TABLE `proxies` (\n  `id` int NOT NULL,\n  `user_id` int DEFAULT NULL,\n  `type` enum('VMess','VLESS','Trojan','Shadowsocks') NOT NULL,\n  `settings` json NOT NULL\n);\n" +
		"INSERT INTO `proxies` VALUES (1,1,'VMess','{\\\"id\\\": \\\"bbbbbbbb-2222-3333-4444-555555555555\\\"}'),(2,1,'VLESS','{\\\"id\\\": \\\"cccccccc-2222-3333-4444-555555555555\\\", \\\"flow\\\": \\\"\\\"}');\n" +
		"CREATE TABLE IF NOT EXISTS `jwt` (\n  `id` int NOT NULL,\n  `secret_key` varchar(64) NOT NULL\n);\n" +
		"INSERT INTO `jwt` (`id`, `secret_key`) VALUES (1,'" + testSecret + "');\n"
	dir := t.TempDir()
	zpath := filepath.Join(dir, "marzban.zip")
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("db_backup.sql")
	w.Write([]byte(dump))
	zw.Close()
	os.WriteFile(zpath, buf.Bytes(), 0o600)
	b, err := Read(zpath)
	if err != nil {
		t.Fatal(err)
	}
	checkMarzbanUsers(t, b)
	if b.Users[2].Note != "it's (gone), really;" {
		t.Errorf("escapes in the dump: %q", b.Users[2].Note)
	}
}

func TestHiddify(t *testing.T) {
	doc := `{"users":[
		{"uuid":"DDDDDDDD-2222-3333-4444-555555555555","name":"Reza","usage_limit_GB":30,"current_usage_GB":1.5,"package_days":30,"start_date":"2025-01-10","mode":"monthly","enable":true,"comment":"c1"},
		{"uuid":"eeeeeeee-2222-3333-4444-555555555555","name":"Nima","usage_limit_GB":10,"current_usage_GB":0,"package_days":60,"start_date":null,"mode":"no_reset","enable":true},
		{"uuid":"ffffffff-2222-3333-4444-555555555555","name":"Old","usage_limit_GB":10,"package_days":10,"mode":"disable"},
		{"uuid":"99999999-2222-3333-4444-555555555555","name":"Deleted","deleted":true}
	],
	"domains":[{"domain":"a.example.com","mode":"direct"},{"domain":"sub.example.com","mode":"sub_link_only"},{"domain":"www.google.com","mode":"reality"}],
	"hconfigs":[{"key":"proxy_path_client","value":"CLIENTPATH","child_unique_id":"default"},{"key":"proxy_path","value":"oldpath","child_unique_id":"default"},{"key":"proxy_path_client","value":"childpath","child_unique_id":"x1"}]}`
	path := filepath.Join(t.TempDir(), "hiddify-backup.json")
	os.WriteFile(path, []byte(doc), 0o600)
	b, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	if b.Panel != Hiddify || len(b.Users) != 3 || b.Skipped != 1 {
		t.Fatalf("panel %s, users %d, skipped %d", b.Panel, len(b.Users), b.Skipped)
	}
	reza, nima, old := b.Users[0], b.Users[1], b.Users[2]
	if reza.Key != "dddddddd-2222-3333-4444-555555555555" || reza.DataLimit != 30<<30 || reza.Used != 3<<29 || reza.ResetPeriod != "monthly" ||
		reza.ExpireAt != time.Date(2025, 2, 10, 0, 0, 0, 0, time.UTC).Unix() || reza.Note != "c1" {
		t.Errorf("reza (on through 9 February, the day Hiddify still counts as his): %+v", reza)
	}
	if nima.DurationDays != 60 || nima.ExpireAt != 0 {
		t.Errorf("nima (not started): %+v", nima)
	}
	if old.Enabled {
		t.Errorf("the old disable mode turns the user off: %+v", old)
	}
	if len(b.Routes) != 2 || b.Routes[0].Path != "/CLIENTPATH/" || b.Routes[1].Path != "/oldpath/" || b.Routes[0].Port != 443 ||
		strings.Join(b.Routes[0].Hosts, ",") != "a.example.com,sub.example.com" {
		t.Errorf("routes: %+v", b.Routes)
	}
	if ex := b.ApplyLink("https://other.example.com/CLIENTPATH/eeeeeeee-2222-3333-4444-555555555555/#Nima"); ex.User != "Nima" {
		t.Errorf("Hiddify link: %+v", ex)
	}
	if h := b.Routes[0].Hosts; len(h) != 3 || h[2] != "other.example.com" {
		t.Errorf("the link's name joins the route: %v", h)
	}
}

// The whole backup a current Hiddify Manager gives, with made-up people and
// names in it: every user comes as Hiddify had them, the links' names are the
// server's own, and what stays behind is listed.
func TestHiddifyFullBackup(t *testing.T) {
	b, err := Read(filepath.Join("testdata", "hiddify-full.json"))
	if err != nil {
		t.Fatal(err)
	}
	if b.Panel != Hiddify || len(b.Users) != 12 || b.Skipped != 2 || len(b.Warnings) != 0 {
		t.Fatalf("panel %s, users %d, skipped %d, warnings %v", b.Panel, len(b.Users), b.Skipped, b.Warnings)
	}
	day := func(y int, m time.Month, d int) int64 { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Unix() }
	const gb = int64(1 << 30)
	for i, want := range []User{
		{Name: "بهرام کاوه", Enabled: true, DataLimit: 50 * gb, Used: 25 * gb / 2, ExpireAt: day(2027, 6, 2), ResetPeriod: "none"},
		{Name: "مریم ۲", Enabled: true, DataLimit: 30 * gb, Used: 13 * gb / 4, ExpireAt: day(2028, 2, 11), ResetPeriod: "monthly", LastResetAt: day(2026, 11, 7), Note: "تمدید شده"},
		{Name: "office-laptop", Enabled: true, DataLimit: 100 * gb, Used: 41 * gb, ExpireAt: day(2034, 12, 31), ResetPeriod: "daily", LastResetAt: day(2026, 11, 30)},
		{Name: "Reza Karimi", Enabled: true, DataLimit: 20 * gb, DurationDays: 30, ResetPeriod: "none"},
		{Name: "20260001", Enabled: true, DataLimit: 10 * gb, DurationDays: 60, ResetPeriod: "none"},
		{Name: "🌟 سارا", Enabled: true, DataLimit: 15 * gb, Used: 3 * gb / 2, ExpireAt: day(2026, 2, 5), ResetPeriod: "none"},
		{Name: "رضا", Enabled: true, DataLimit: 40 * gb, Used: gb / 2, DurationDays: 90, ResetPeriod: "none"},
		{Name: "رضا", Enabled: true, DataLimit: 40 * gb, DurationDays: 90, ResetPeriod: "none"},
		{Name: "💎", Enabled: true, DataLimit: 25 * gb, DurationDays: 30, ResetPeriod: "none"},
		{Name: "مشتری خیلی خیلی قدیمی با یک نام بسیار بلند برای آزمایش کوتاه شدن نام کاربر", Enabled: true, DataLimit: 60 * gb, Used: 2 * gb, DurationDays: 180, ResetPeriod: "none"},
		{Name: "كيان\u200cمهر ٣", Enabled: true, DataLimit: 35 * gb, DurationDays: 30, ResetPeriod: "none"},
		{Name: "sleeping", DataLimit: 5 * gb, Used: gb / 4, ExpireAt: day(2026, 4, 1), ResetPeriod: "none"},
	} {
		got := b.Users[i]
		if !isUUID(got.Key) || got.Key != got.UUID {
			t.Errorf("%s: the link names the user by UUID: %q, %q", want.Name, got.Key, got.UUID)
		}
		want.Key, want.UUID, want.Marks, want.KeyMark = got.Key, got.UUID, got.Marks, got.KeyMark
		if !reflect.DeepEqual(got, want) {
			t.Errorf("user %d\n got %+v\nwant %+v", i, got, want)
		}
	}

	if len(b.Routes) != 2 || b.Routes[0].Path != "/ClientPath123/" || b.Routes[1].Path != "/OldPathOfBoth/" {
		t.Fatalf("routes: %+v", b.Routes)
	}
	for _, rt := range b.Routes {
		// not www.example.org, static.example.org (Reality's cover), files.example.net
		// (a fake name) and ns.example.com (DNS tunnel): nobody's link is on those
		if got := strings.Join(rt.Hosts, " "); got != "panel.example.com sub.example.com cdn.example.net" || rt.Scheme != "https" || rt.Port != 443 || rt.Guess {
			t.Errorf("%s: %+v", rt.Path, rt)
		}
	}

	left := map[string]int{}
	for _, l := range b.Left {
		if _, twice := left[l.Code]; twice || l.N <= 0 {
			t.Errorf("left behind: %+v", l)
		}
		left[l.Code] = l.N
	}
	want := map[string]int{"admins": 2, "telegram": 1, "keys": 12, "names": 4, "wildcards": 1, "protocols": 5, "outbounds": 1, "servers": 1, "certificates": 1, "tags": 1, "settings": 23}
	if !maps.Equal(left, want) {
		t.Errorf("left behind\n got %v\nwant %v", left, want)
	}
}

// hiddify reads a Hiddify backup written out in the test.
func hiddify(t *testing.T, doc string) *Backup {
	t.Helper()
	path := filepath.Join(t.TempDir(), "hiddify.json")
	if err := os.WriteFile(path, []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	b, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Hiddify's 0 is "nothing left", Dunvex's is "no limit": a user who could
// not use anything must not come in without limits.
func TestHiddifyLimits(t *testing.T) {
	user := func(extra string) string {
		return `{"uuid":"aaaaaaaa-2222-3333-4444-555555555555","name":"u","enable":true,"mode":"no_reset",` + extra + `}`
	}
	read := func(extra string) User {
		return hiddify(t, `{"users":[`+user(extra)+`],"domains":[],"hconfigs":[{"key":"proxy_path_client","value":"p","child_unique_id":""}]}`).Users[0]
	}
	if u := read(`"usage_limit_GB":0,"current_usage_GB":0,"package_days":30`); u.DataLimit != 1 {
		t.Errorf("0 GB may use nothing: %+v", u)
	}
	if u := read(`"usage_limit_GB":1000000,"current_usage_GB":2,"package_days":30`); u.DataLimit != 0 || u.Used != 2<<30 {
		t.Errorf("1,000,000 GB is the most Hiddify holds, its way to say no limit: %+v", u)
	}
	if u := read(`"usage_limit_GB":0.5,"current_usage_GB":0.25,"package_days":30`); u.DataLimit != 1<<29 || u.Used != 1<<28 {
		t.Errorf("half a GB: %+v", u)
	}
	if u := read(`"usage_limit":5368709120,"current_usage":1073741824,"package_days":30`); u.DataLimit != 5<<30 || u.Used != 1<<30 {
		t.Errorf("older backups count bytes: %+v", u)
	}
	if u := read(`"usage_limit_GB":10,"package_days":0,"start_date":"2026-03-01"`); u.ExpireAt != time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC).Unix() {
		t.Errorf("0 days from 1 March: that day only: %+v", u)
	}
	if u := read(`"usage_limit_GB":10,"package_days":0,"start_date":null`); u.DurationDays != 1 || u.ExpireAt != 0 {
		t.Errorf("0 days, not started: the day of the first connection: %+v", u)
	}
	if u := read(`"usage_limit_GB":10,"package_days":10000,"start_date":"2026-03-01"`); u.ExpireAt != time.Date(2026, 3, 1+10001, 0, 0, 0, 0, time.UTC).Unix() {
		t.Errorf("10,000 days, the most Hiddify lets an admin enter: %+v", u)
	}
	for _, days := range []string{"99999999999", "1e18"} { // beyond what a date can be
		if u := read(`"usage_limit_GB":10,"package_days":` + days + `,"start_date":"2026-03-01"`); u.ExpireAt < time.Date(2120, 1, 1, 0, 0, 0, 0, time.UTC).Unix() || u.ExpireAt > time.Date(2130, 1, 1, 0, 0, 0, 0, time.UTC).Unix() {
			t.Errorf("%s days: a date far away: %+v", days, u)
		}
		if u := read(`"usage_limit_GB":10,"package_days":` + days); u.DurationDays != 36500 {
			t.Errorf("%s days, not started: %+v", days, u)
		}
	}
	if u := read(`"usage_limit_GB":10,"package_days":-1e18,"start_date":"2026-03-01"`); u.ExpireAt != time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC).Unix() {
		t.Errorf("fewer than no days: over: %+v", u)
	}
}

// Backups of several servers: the links are on the main one's path.
func TestHiddifyMainServer(t *testing.T) {
	b := hiddify(t, `{"users":[{"uuid":"aaaaaaaa-2222-3333-4444-555555555555","name":"u","usage_limit_GB":1,"package_days":1},{"uuid":"not-one","name":"x"}],
	"childs":[{"id":3,"unique_id":"node-1"},{"id":4},{"id":0,"unique_id":"main-1"}],
	"domains":[{"domain":"a.example.com","mode":"direct","child_unique_id":"main-1"},{"domain":"node.example.com","mode":"direct","child_unique_id":"node-1"},
		{"domain":"not a host","mode":"direct"},{"domain":"203.0.113.7","mode":"direct"}],
	"hconfigs":[{"key":"proxy_path_client","value":"node","child_unique_id":"node-1"},{"key":"proxy_path_client","value":"main","child_unique_id":"main-1"}]}`)
	if len(b.Routes) != 1 || b.Routes[0].Path != "/main/" || strings.Join(b.Routes[0].Hosts, " ") != "a.example.com 203.0.113.7" {
		t.Errorf("routes: %+v", b.Routes)
	}
	left := map[string]int{}
	for _, l := range b.Left {
		left[l.Code] = l.N
	}
	if b.Skipped != 0 || left["noId"] != 1 || left["servers"] != 2 || left["names"] != 2 {
		t.Errorf("skipped %d, left %v", b.Skipped, left)
	}
}

// Hiddify resets every 1, 7 or 30 days counted from the first connection, and
// a renewal starts that count anew. last_reset_time stays behind: until the
// first reset it is the day the panel was started on. What a user has used is
// as of the day of the backup, 30 November here.
func TestHiddifyResetPeriods(t *testing.T) {
	for _, c := range []struct{ what, mode, start, reset, want string }{
		{"the first connection came long after the account", "monthly", "2026-11-18", "2026-10-21", "2026-11-18"},
		{"a week, the same", "weekly", "2026-11-27", "2026-11-21", "2026-11-27"},
		{"the ninth month, reset on its day", "monthly", "2026-02-10", "2026-11-07", "2026-11-07"},
		{"the server was off on the day of a reset", "monthly", "2026-02-10", "2026-10-08", "2026-11-07"},
		{"the fourth week", "weekly", "2026-11-05", "2026-11-26", "2026-11-26"},
		{"a day", "daily", "2026-01-01", "2026-11-29", "2026-11-30"},
		{"reset by hand since", "monthly", "2026-11-18", "2026-11-25", "2026-11-25"},
		{"the first day", "monthly", "2026-11-30", "2026-10-21", "2026-11-30"},
		{"not started, or renewed and not back yet", "monthly", "", "2026-10-21", ""},
		{"no reset", "no_reset", "2026-11-18", "2026-11-18", ""},
	} {
		date := func(d string) string {
			if d == "" {
				return "null"
			}
			return `"` + d + `"`
		}
		b := hiddify(t, `{"users":[{"uuid":"aaaaaaaa-2222-3333-4444-555555555555","name":"u","mode":"`+c.mode+`","usage_limit_GB":30,"current_usage_GB":29,"package_days":365,
			"start_date":`+date(c.start)+`,"last_reset_time":`+date(c.reset)+`},
			{"uuid":"bbbbbbbb-2222-3333-4444-555555555555","name":"online","last_online":"2026-11-30 20:15:00"}],
			"domains":[],"hconfigs":[{"key":"proxy_path_client","value":"p"}]}`)
		want := int64(0)
		if c.want != "" {
			d, _ := time.Parse(time.DateOnly, c.want)
			want = d.Unix()
		}
		if got := b.Users[0].LastResetAt; got != want {
			t.Errorf("%s: the period began on %s, want %q", c.what, time.Unix(got, 0).UTC().Format(time.DateOnly), c.want)
		}
	}
}

func TestMatchPath(t *testing.T) {
	x := Route{Path: "/sub/"}
	if k, f, ok := MatchPath(XUI, Route{Path: "/json/", Format: FormatXray}, "/json/abc"); !ok || k != "abc" || f != FormatXray {
		t.Error("3X-UI JSON path")
	}
	if _, _, ok := MatchPath(XUI, x, "/sub/abc/more"); ok {
		t.Error("3X-UI has nothing after the id")
	}
	for suffix, want := range map[string]string{"": "", "/": "", "/clash-meta": FormatClash, "/sing-box": FormatSingbox, "/v2ray-json": FormatXray, "/info": FormatInfo, "/v2ray": FormatLinks} {
		if k, f, ok := MatchPath(Marzban, x, "/sub/TOKEN"+suffix); !ok || k != "TOKEN" || f != want {
			t.Errorf("Marzban %q: %q %q %v", suffix, k, f, ok)
		}
	}
	if _, _, ok := MatchPath(Marzban, x, "/sub/TOKEN/nonsense"); ok {
		t.Error("Marzban: unknown client type")
	}
	h := Route{Path: "/p/"}
	for suffix, want := range map[string]string{"/": "", "/sub64/": FormatLinks, "/all.txt": FormatLinks, "/singbox/": FormatSingbox, "/full-singbox.json": FormatSingbox,
		"/clash/meta/normal.yml": FormatClash, "/xray/": FormatXray, "/auto": ""} {
		if k, f, ok := MatchPath(Hiddify, h, "/p/ABC"+suffix); !ok || k != "abc" || f != want {
			t.Errorf("Hiddify %q: %q %q %v", suffix, k, f, ok)
		}
	}
	if _, _, ok := MatchPath(Hiddify, h, "/p/abc/user-page/app.js"); ok {
		t.Error("Hiddify's old page files are not served")
	}
}

func TestNotTheseFiles(t *testing.T) {
	dir := t.TempDir()
	dvx := filepath.Join(dir, "dunvex.db")
	makeDB(t, dvx, `CREATE TABLE users (id INTEGER PRIMARY KEY, name TEXT, sub_token TEXT)`, `CREATE TABLE inbounds (id INTEGER PRIMARY KEY, settings TEXT, protocol TEXT)`)
	if _, err := Read(dvx); !errors.Is(err, ErrDunvex) {
		t.Errorf("a Dunvex database: %v", err)
	}
	txt := filepath.Join(dir, "notes.txt")
	os.WriteFile(txt, []byte("hello"), 0o600)
	if _, err := Read(txt); !errors.Is(err, ErrUnknown) {
		t.Errorf("a text file: %v", err)
	}
	js := filepath.Join(dir, "x.json")
	os.WriteFile(js, []byte(`{"inbounds":[]}`), 0o600)
	if _, err := Read(js); err == nil {
		t.Error("a JSON file without users")
	}
}
