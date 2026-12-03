package migrate

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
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
		reza.ExpireAt != time.Date(2025, 2, 9, 0, 0, 0, 0, time.UTC).Unix() || reza.Note != "c1" {
		t.Errorf("reza: %+v", reza)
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
