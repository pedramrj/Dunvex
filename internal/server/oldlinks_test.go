package server

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
)

// Marzban tokens signed with oldSecret (worked out apart, as Marzban's
// Python code does): ali_reza at 1700000000, Sara at 1750000000, and an
// older JWT of ali_reza from 2020.
const (
	oldSecret   = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	oldTokAli   = "YWxpX3JlemEsMTcwMDAwMDAwMAi5udydevgG"
	oldTokSara  = "U2FyYSwxNzUwMDAwMDAwazdiH9IWb_"
	oldTokAli20 = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiJhbGlfcmV6YSIsImFjY2VzcyI6InN1YnNjcmlwdGlvbiIsImlhdCI6MTYwMDAwMDAwMH0.UvOMUrx-Gw62llvjnrNFsPAYeIHMc3ba68OKT9UVYNU"
)

func writeSQLite(t *testing.T, path string, stmts ...string) {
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

// upload sends a backup (and old links) to /migrate/read.
func (c *client) upload(path, links string) (int, map[string]any) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", filepath.Base(path))
	data, err := os.ReadFile(path)
	if err != nil {
		c.t.Fatal(err)
	}
	fw.Write(data)
	mw.WriteField("links", links)
	mw.Close()
	req, _ := http.NewRequest("POST", c.base+"/migrate/read", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-Dunvex", "1")
	res, err := c.hc.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	out := map[string]any{}
	raw, _ := io.ReadAll(res.Body)
	json.Unmarshal(raw, &out)
	return res.StatusCode, out
}

func freeTCPPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	return port
}

// fetch opens a link as an app would and says whether it got a subscription.
func fetch(t *testing.T, url string) (int, http.Header, string) {
	t.Helper()
	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("User-Agent", "v2rayNG/1.10.2")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil, err.Error()
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, res.Header, string(raw)
}

func TestUsersFromAnotherPanel(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	hash, _ := HashPassword("owner-pass-1")
	st.UpsertAdmin("boss", hash)
	// the panel answers on the port Marzban's links came to (a port above
	// 1024: a CI runner cannot listen below it)
	const panelPort = 24987
	st.SetSetting("panel_port", strconv.Itoa(panelPort))
	srv := &Server{Home: dir, Version: "test", St: st, Sys: &sysinfo.Sampler{}}
	srv.Mgr = engine.NewManager(st, filepath.Join(dir, "bin"), filepath.Join(dir, "run"), func() protocol.Env { return srv.Env() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	defer srv.CloseOldLinks()
	owner := newClient(t, ts.URL)
	if code, _ := owner.do("POST", "/login", map[string]string{"username": "boss", "password": "owner-pass-1"}); code != 200 {
		t.Fatal("login")
	}
	sara := srv.newUser("Sara") // already here before the import
	if err := st.CreateUser(sara); err != nil {
		t.Fatal(err)
	}

	// ---- Marzban: links on the panel's own port, under /sub/ like Dunvex's
	mz := filepath.Join(dir, "db.sqlite3")
	writeSQLite(t, mz,
		`CREATE TABLE users (id INTEGER PRIMARY KEY, username VARCHAR(34), status VARCHAR(8), used_traffic BIGINT, data_limit BIGINT, data_limit_reset_strategy VARCHAR(8), expire INTEGER, sub_revoked_at DATETIME, created_at DATETIME, note VARCHAR(500), on_hold_expire_duration BIGINT)`,
		`INSERT INTO users VALUES (1,'ali_reza','active',500,1073741824,'no_reset',4102444800,NULL,'2023-11-01 10:00:00','first',NULL),
			(2,'Sara','active',0,NULL,'no_reset',NULL,'2025-06-01 00:00:00','2024-01-01 00:00:00',NULL,NULL)`,
		`CREATE TABLE proxies (id INTEGER PRIMARY KEY, user_id INTEGER, type VARCHAR(11), settings JSON)`,
		`INSERT INTO proxies VALUES (1,1,'VLESS','{"id":"cccccccc-2222-3333-4444-555555555555"}')`,
		`CREATE TABLE jwt (id INTEGER PRIMARY KEY, secret_key VARCHAR(64))`,
		`INSERT INTO jwt VALUES (1,'`+oldSecret+`')`,
	)
	code, prev := owner.upload(mz, "http://old.example.com:"+strconv.Itoa(panelPort)+"/sub/"+oldTokAli+"#ali")
	if code != 200 || prev["panel"] != "marzban" || prev["users"].(float64) != 2 || prev["clashes"].(float64) != 1 {
		t.Fatalf("Marzban preview: %d %v", code, prev)
	}
	ex := prev["examples"].([]any)[0].(map[string]any)
	if ex["user"] != "ali_reza" || ex["error"] != nil {
		t.Fatalf("the pasted link: %v", ex)
	}
	rt := prev["routes"].([]any)[0].(map[string]any)
	if rt["state"] != "panel" || rt["port"].(float64) != panelPort || rt["guess"] == true {
		t.Fatalf("the links come to the panel's port: %v", rt)
	}
	code, res := owner.do("POST", "/migrate/import", map[string]any{"id": prev["id"]})
	if code != 200 || res["created"].(float64) != 1 || res["linked"].(float64) != 1 {
		t.Fatalf("import: %d %v", code, res)
	}
	ali, err := st.UserByName("ali_reza")
	if err != nil || ali.DataLimit != 1<<30 || ali.Used() != 500 || ali.UUID != "cccccccc-2222-3333-4444-555555555555" || ali.ExpireAt != 4102444800 || !ali.HasTag("Marzban") {
		t.Fatalf("ali in Dunvex: %+v %v", ali, err)
	}

	code, hdr, _ := fetch(t, ts.URL+"/sub/"+oldTokAli)
	if code != 200 || !strings.Contains(hdr.Get("Subscription-Userinfo"), "total=1073741824") {
		t.Fatalf("ali's old link: %d %v", code, hdr)
	}
	if code, hdr, body := fetch(t, ts.URL+"/sub/"+oldTokAli+"/clash-meta"); code != 200 || !strings.Contains(hdr.Get("Content-Type"), "yaml") {
		t.Fatalf("ali's old Clash link: %d %v %.80s", code, hdr, body)
	}
	if code, hdr, _ := fetch(t, ts.URL+"/sub/"+oldTokSara); code != 200 || hdr.Get("Profile-Title") == "" {
		t.Fatalf("Sara's old link opens the Sara already here: %d %v", code, hdr)
	}
	for _, bad := range []string{"/sub/" + oldTokAli20, "/sub/not-a-token-at-all-really", "/elsewhere/" + oldTokAli} {
		if code, hdr, _ := fetch(t, ts.URL+bad); code != 404 || hdr.Get("Subscription-Userinfo") != "" {
			t.Errorf("%s must open nothing: %d", bad[:12], code)
		}
	}
	// Dunvex's own link still works beside them
	if code, _, _ := fetch(t, ts.URL+"/sub/"+ali.SubToken); code != 200 {
		t.Fatalf("ali's Dunvex link: %d", code)
	}

	// ---- 3X-UI: links on a port of their own, plain HTTP
	port := freeTCPPort(t)
	xui := filepath.Join(dir, "x-ui.db")
	writeSQLite(t, xui,
		`CREATE TABLE settings (id INTEGER PRIMARY KEY, key TEXT, value TEXT)`,
		`INSERT INTO settings(key,value) VALUES ('subPort','`+strconv.Itoa(port)+`'),('subPath','/abc/')`,
		`CREATE TABLE inbounds (id INTEGER PRIMARY KEY, remark TEXT, port INTEGER, protocol TEXT, settings TEXT, tag TEXT)`,
		`INSERT INTO inbounds(remark,port,protocol,settings,tag) VALUES ('v',443,'vless','{"clients":[{"id":"dddddddd-2222-3333-4444-555555555555","email":"nima","subId":"s1nima","totalGB":0,"expiryTime":0,"enable":true}]}','in-1')`,
		`CREATE TABLE client_traffics (id INTEGER PRIMARY KEY, email TEXT, up INTEGER, down INTEGER)`,
	)
	code, prev = owner.upload(xui, "")
	if code != 200 || prev["panel"] != "3x-ui" {
		t.Fatalf("3X-UI preview: %d %v", code, prev)
	}
	if rt := prev["routes"].([]any)[0].(map[string]any); rt["state"] != "ready" || rt["scheme"] != "http" {
		t.Fatalf("a port of its own, ready to open: %v", rt)
	}
	if code, res := owner.do("POST", "/migrate/import", map[string]any{"id": prev["id"]}); code != 200 || res["created"].(float64) != 1 {
		t.Fatalf("import 3X-UI: %d %v", code, res)
	}
	base := "http://127.0.0.1:" + strconv.Itoa(port)
	var hdr2 http.Header
	for i := 0; i < 50; i++ {
		if code, hdr2, _ = fetch(t, base+"/abc/s1nima"); code == 200 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if code != 200 || hdr2.Get("Subscription-Userinfo") == "" {
		t.Fatalf("nima's old link on its own port: %d", code)
	}
	nima, _ := st.UserByName("nima")
	if code, _, body := fetch(t, base+"/sub/"+nima.SubToken+"/info"); code != 200 || !strings.Contains(body, "nima") {
		t.Fatalf("the page's own requests on the old port: %d", code)
	}
	if code, _, _ := fetch(t, base+"/abc/nobody"); code != 404 {
		t.Errorf("an unknown id on the old port: %d", code)
	}
	if code, _, _ := fetch(t, base+"/dunvex/"); code != 404 {
		t.Errorf("the panel is not on the old port: %d", code)
	}

	// a protocol cannot take the old links' port
	code, out := owner.do("POST", "/inbounds", map[string]any{"preset": "vless-reality-universal", "port": port, "params": map[string]any{"sni": "www.example.org"}})
	if code != 400 || !strings.Contains(out["error"].(string), "old panel") {
		t.Fatalf("a protocol on the old links' port: %d %v", code, out)
	}

	// the sources, and stopping one
	code, out = owner.do("GET", "/migrate", nil)
	srcs := out["sources"].([]any)
	if code != 200 || len(srcs) != 2 {
		t.Fatalf("sources: %d %v", code, out)
	}
	if raw, _ := json.Marshal(out); strings.Contains(string(raw), oldSecret) {
		t.Fatal("Marzban's signing key must not reach the browser")
	}
	var xuiID string
	for _, s := range srcs {
		if m := s.(map[string]any); m["panel"] == "3x-ui" {
			xuiID = m["id"].(string)
			if m["links"].(float64) != 1 {
				t.Errorf("3X-UI keeps one old link: %v", m)
			}
		}
	}
	if code, _ := owner.do("DELETE", "/migrate/"+xuiID, nil); code != 200 {
		t.Fatal("stop the 3X-UI links")
	}
	gone := false
	for i := 0; i < 50 && !gone; i++ {
		code, _, _ = fetch(t, base+"/abc/s1nima")
		gone = code != 200
		time.Sleep(20 * time.Millisecond)
	}
	if !gone {
		t.Fatal("the old port should close when its links stop")
	}

	// deleting a user takes its old link along
	if code, _ := owner.do("DELETE", "/users/"+strconv.FormatInt(ali.ID, 10), nil); code != 200 {
		t.Fatal("delete ali")
	}
	if code, _, _ := fetch(t, ts.URL+"/sub/"+oldTokAli); code != 404 {
		t.Errorf("a deleted user's old link: %d", code)
	}
}
