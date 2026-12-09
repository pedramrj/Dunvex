package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/routing"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
	"github.com/pedramrj/dunvex/internal/util"
)

func TestFilteringPanel(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	hash, _ := HashPassword("owner-pass-1")
	st.UpsertAdmin("boss", hash)
	st.SetSetting("sub_title", "Acme VPN")
	st.SetSetting("support_url", "https://t.me/acme_support")
	srv := &Server{Home: dir, Version: "test", St: st, Sys: sysinfo.NewOfflineSampler()}
	srv.Mgr = engine.NewManager(st, filepath.Join(dir, "bin"), filepath.Join(dir, "run"), func() protocol.Env { return srv.Env() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	owner := newClient(t, ts.URL)
	if code, _ := owner.do("POST", "/login", map[string]string{"username": "boss", "password": "owner-pass-1"}); code != 200 {
		t.Fatal("login")
	}

	// the page reads and saves everything through the routing API
	code, out := owner.do("PUT", "/routing", map[string]any{"settings": map[string]any{"iran": "direct",
		"block": []string{"ads", "tiktok"}, "blockIPs": []string{"203.0.113.7", "198.51.100.0/24"}, "notice": true,
		"kids":  map[string]any{"on": true, "tag": " Kids ", "block": []string{"adult", "vpn"}},
		"ended": map[string]any{"on": true, "days": 0},
		"guard": map[string]any{"on": true, "lists": []string{"threats"}, "domains": []string{"Flagged.Example"}, "minutes": 0}}})
	if code != 200 {
		t.Fatalf("save: %d %v", code, out)
	}
	set := routing.Load(st)
	if set.Kids.Tag != "kids" || set.Ended.Days != 3 || set.Guard.Minutes != 30 || set.Guard.Domains[0] != "flagged.example" || set.BlockIPs[1] != "198.51.100.0/24" {
		t.Errorf("cleaned settings: %+v", set)
	}
	if out["filters"] == nil || out["guardLists"] == nil || out["guard"] == nil {
		t.Errorf("routing view: %v", out)
	}
	for _, bad := range []map[string]any{
		{"iran": "direct", "block": []string{"nope"}},
		{"iran": "direct", "blockIPs": []string{"not-an-ip"}},
		{"iran": "direct", "guard": map[string]any{"lists": []string{"nope"}}},
	} {
		if code, _ := owner.do("PUT", "/routing", map[string]any{"settings": bad}); code != 400 {
			t.Errorf("%v was accepted", bad)
		}
	}

	// the previews, signed with the panel's name
	res, err := owner.hc.Get(ts.URL + "/dunvex/api/notice/preview?kind=warning&lang=en")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(body), "Acme VPN") || !strings.Contains(string(body), "This site may be dangerous") ||
		!strings.Contains(res.Header.Get("Content-Security-Policy"), "frame-ancestors 'self'") {
		t.Errorf("preview: %d %s", res.StatusCode, body[:min(len(body), 200)])
	}
	if res, _ := http.Get(ts.URL + "/dunvex/api/notice/preview?kind=blocked"); res.StatusCode != 401 {
		t.Errorf("preview without signing in: %d", res.StatusCode)
	}
	var b struct{ Title, Shop, Support string }
	json.Unmarshal([]byte(srv.noticeBrandJSON()), &b)
	if b.Title != "Acme VPN" || b.Support != "https://t.me/acme_support" || b.Shop != "" {
		t.Errorf("brand: %+v", b)
	}

	// children and users on the recharge notice get only protocols with rules per user
	for i, id := range []string{"vless-reality-vision", "amneziawg"} {
		p := protocol.Get(id)
		st.CreateInbound(&store.Inbound{Preset: id, Port: 32000 + i, Enabled: true, Params: protocol.Defaults(p, nil, "example.com")})
	}
	now := time.Now().Unix()
	mk := func(name string, f func(u *store.User)) *store.User {
		priv, pub := util.WireGuardKeys()
		u := &store.User{Name: name, UUID: util.UUID(), Password: util.RandomString(16), SubToken: util.RandomString(20), Enabled: true, WGPrivate: priv, WGPublic: pub, WGIndex: 5}
		f(u)
		st.CreateUser(u)
		return u
	}
	kid := mk("kid", func(u *store.User) { u.Tags = []string{"KIDS"} })
	ended := mk("ended", func(u *store.User) { u.ExpireAt = now - 3600 })
	gone := mk("gone", func(u *store.User) { u.ExpireAt = now - 30*86400 })
	normal := mk("normal", func(u *store.User) {})
	count := func(u *store.User) (vless, awg int) {
		for _, c := range srv.configsFor(u) {
			if c.File != "" {
				awg++
			} else if strings.HasPrefix(c.Link, "vless://") {
				vless++
			}
		}
		return
	}
	if v, a := count(normal); v == 0 || a == 0 {
		t.Fatalf("normal user: %d VLESS, %d AmneziaWG", v, a)
	}
	for _, u := range []*store.User{kid, ended} {
		if v, a := count(u); v == 0 || a != 0 {
			t.Errorf("%s: %d VLESS, %d AmneziaWG", u.Name, v, a)
		}
	}
	links := strings.Join(srv.subLinks(nil, ended, now), "\n")
	if !strings.Contains(links, "Subscription%20expired") || !strings.Contains(links, "vless://"+ended.UUID) {
		t.Errorf("ended subscription: %s", links)
	}
	if links := srv.subLinks(nil, gone, now); len(links) != 1 {
		t.Errorf("a plan that ended long ago gets configs: %v", links)
	}
	// a node serves the users on the notice too, marked so
	st.CreateInbound(&store.Inbound{Preset: "vless-reality-vision", Port: 32010, Enabled: true, NodeID: 9,
		Params: protocol.Defaults(protocol.Get("vless-reality-vision"), nil, "example.com")})
	nodeUsers := map[string][]string{}
	for _, u := range srv.desired(&store.Node{ID: 9}).Users {
		nodeUsers[u.Name] = u.Tags
	}
	if _, ok := nodeUsers["gone"]; ok {
		t.Error("a long-ended plan was sent to a node")
	}
	if tags, ok := nodeUsers["ended"]; !ok || tags[len(tags)-1] != engine.NoticeTag {
		t.Errorf("node users: %v", nodeUsers)
	}
}
