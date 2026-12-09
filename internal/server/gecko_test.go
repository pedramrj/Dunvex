package server

import (
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/node"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
	"github.com/pedramrj/dunvex/internal/util"
)

// Gecko runs only where it can: on a core that knows it, on a node whose
// Dunvex passes the choice on. Only apps known to open it get it in their
// Clash or sing-box profiles, where one config an app cannot read spoils
// the whole profile; plain links carry it to every app.
func TestGeckoWhereItRuns(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	hash, _ := HashPassword("owner-pass-1")
	st.UpsertAdmin("boss", hash)
	st.SetSetting("host", "203.0.113.7")
	st.SetSetting("domain", "vpn.example.com")
	srv := &Server{Home: dir, Version: "test", St: st, Sys: sysinfo.NewOfflineSampler()}
	srv.Mgr = engine.NewManager(st, filepath.Join(dir, "bin"), filepath.Join(dir, "run"), func() protocol.Env { return srv.Env() })
	cores := func(xray, singbox string) []engine.Status {
		return []engine.Status{{Name: "xray", Version: xray, Installed: true}, {Name: "sing-box", Version: singbox, Installed: true}}
	}
	fresh := &store.Node{Name: "Frankfurt", Address: "198.51.100.8", AgentPort: 62050, Enabled: true, Role: store.RoleServer}
	old := &store.Node{Name: "Helsinki", Address: "198.51.100.10", AgentPort: 62050, Enabled: true, Role: store.RoleServer}
	oldCores := &store.Node{Name: "Paris", Address: "198.51.100.11", AgentPort: 62050, Enabled: true, Role: store.RoleServer}
	quiet := &store.Node{Name: "Oslo", Address: "198.51.100.12", AgentPort: 62050, Enabled: true, Role: store.RoleServer}
	for _, n := range []*store.Node{fresh, old, oldCores, quiet} {
		if err := st.CreateNode(n); err != nil {
			t.Fatal(err)
		}
	}
	srv.hub().state(fresh.ID).Status = &node.Status{Version: geckoDunvex, Cores: cores("26.11.9", "1.14.4")}
	srv.hub().state(old.ID).Status = &node.Status{Version: "v1.44.1", Cores: cores("26.11.9", "1.14.4")}
	srv.hub().state(oldCores.ID).Status = &node.Status{Version: geckoDunvex, Cores: cores("26.3.27", "1.13.2")}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	owner := newClient(t, ts.URL)
	if code, _ := owner.do("POST", "/login", map[string]string{"username": "boss", "password": "owner-pass-1"}); code != 200 {
		t.Fatal("login")
	}
	gecko := map[string]any{"obfs": true, "obfsType": "gecko"}
	add := func(preset string, nodeID int64, params map[string]any) (int, map[string]any) {
		cp := map[string]any{}
		for k, v := range params {
			cp[k] = v
		}
		return owner.do("POST", "/inbounds", map[string]any{"preset": preset, "nodeId": nodeID, "params": cp})
	}

	code, out := add("hysteria2", 0, gecko)
	if code != 200 {
		t.Fatalf("Gecko on this server: %d %v", code, out)
	}
	here := int64(out["inbound"].(map[string]any)["id"].(float64))
	if code, out = add("hysteria2-sb", fresh.ID, gecko); code != 200 {
		t.Errorf("Gecko on a node that can run it: %d %v", code, out)
	}
	for _, c := range []struct {
		preset string
		n      *store.Node
		why    string
	}{
		{"hysteria2", old, "Dunvex " + geckoDunvex},
		{"hysteria2", oldCores, "Xray " + geckoXray},
		{"hysteria2-sb", oldCores, "sing-box " + geckoSingbox},
		{"hysteria2", quiet, "not reported"},
	} {
		if code, out = add(c.preset, c.n.ID, gecko); code != 400 || !strings.Contains(out["error"].(string), c.why) {
			t.Errorf("%s on %s: %d %v", c.preset, c.n.Name, code, out)
		}
	}
	// Salamander runs anywhere; turning it into Gecko where Gecko cannot run is refused
	code, out = add("hysteria2-sb", oldCores.ID, map[string]any{"obfs": true})
	if code != 200 {
		t.Fatalf("Salamander on an older core: %d %v", code, out)
	}
	sal := int64(out["inbound"].(map[string]any)["id"].(float64))
	if code, out = owner.do("PUT", "/inbounds/"+itoa(sal), map[string]any{"params": map[string]any{"obfsType": "gecko"}}); code != 400 || !strings.Contains(out["error"].(string), "sing-box") {
		t.Errorf("Salamander turned into Gecko on an older core: %d %v", code, out)
	}
	if in, _ := st.InboundByID(sal); protocol.ObfsKind(in) != protocol.ObfsSalamander {
		t.Errorf("a refused change was saved: %v", in.Params)
	}
	// a copy goes only where Gecko runs
	if code, out = owner.do("PUT", "/inbounds/"+itoa(here), map[string]any{"servers": []int64{fresh.ID, old.ID}}); code != 200 {
		t.Fatalf("copies: %d %v", code, out)
	}
	copies := srv.copiesOf(here)
	if copies[fresh.ID] == nil || copies[old.ID] != nil {
		t.Errorf("copies on %v", copies)
	}
	if msg := srv.copyBlocked(copies[fresh.ID], protocol.Get("hysteria2"), old.ID); !strings.Contains(msg, geckoDunvex) {
		t.Errorf("why no copy on the older node: %q", msg)
	}

	// the profiles
	st.CreateUser(&store.User{Name: "sara", UUID: util.UUID(), Password: "sara-pass-0123456789", SubToken: "sara-token-0123456789", Enabled: true, ResetPeriod: "none"})
	get := func(ua string) string {
		req, _ := http.NewRequest("GET", ts.URL+"/sub/sara-token-0123456789", nil)
		req.Header.Set("User-Agent", ua)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return string(b)
	}
	if links, _ := base64.StdEncoding.DecodeString(get("v2rayNG/1.10.29")); !strings.Contains(string(links), "obfs=gecko") {
		t.Errorf("plain links:\n%s", links)
	}
	for ua, want := range map[string]bool{
		"clash.meta/v1.19.25":                                false,
		"mihomo/1.19.26":                                     true,
		"clash-verge/v2.4.2":                                 false, // its core's version is not told
		"FlClash/v0.8.80 clash-verge":                        false,
		"SFA/1.13.2 (Android 14; sing-box 1.13.2)":           false,
		"SFA/1.14.4 (Android 14; sing-box 1.14.4)":           true,
		"sing-box 1.14.0":                                    true,
		"SFI/1.14.4 (Build 1; sing-box 1.14.4; language en)": true,
	} {
		if got := strings.Contains(get(ua), "gecko"); got != want {
			t.Errorf("%s: Gecko in the profile = %v", ua, got)
		}
	}
}
