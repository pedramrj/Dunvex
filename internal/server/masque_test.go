package server

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/node"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/routing"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
)

// MASQUE runs only where it can: on an Xray that has it, on a node whose
// Dunvex knows it. Users get it as a masque:// link and in the Xray JSON
// subscription, never in Clash or sing-box profiles (neither can open it),
// and their page says which apps open it and what to type into v2rayN.
func TestMasqueWhereItRuns(t *testing.T) {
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
	st.SetSetting(store.SettingUserLang, "fa") // a panel that speaks Persian to its users (as older panels do)
	srv.Mgr = engine.NewManager(st, filepath.Join(dir, "bin"), filepath.Join(dir, "run"), func() protocol.Env { return srv.Env() })
	cores := func(xray string) []engine.Status {
		return []engine.Status{{Name: "xray", Version: xray, Installed: true}, {Name: "sing-box", Version: "1.14.4", Installed: true}}
	}
	fresh := &store.Node{Name: "Frankfurt", Address: "198.51.100.8", AgentPort: 62050, Enabled: true, Role: store.RoleServer}
	newer := &store.Node{Name: "Vienna", Address: "198.51.100.9", AgentPort: 62050, Enabled: true, Role: store.RoleServer}
	old := &store.Node{Name: "Helsinki", Address: "198.51.100.10", AgentPort: 62050, Enabled: true, Role: store.RoleServer}
	oldXray := &store.Node{Name: "Paris", Address: "198.51.100.11", AgentPort: 62050, Enabled: true, Role: store.RoleServer}
	quiet := &store.Node{Name: "Oslo", Address: "198.51.100.12", AgentPort: 62050, Enabled: true, Role: store.RoleServer}
	for _, n := range []*store.Node{fresh, newer, old, oldXray, quiet} {
		if err := st.CreateNode(n); err != nil {
			t.Fatal(err)
		}
	}
	srv.hub().state(fresh.ID).Status = &node.Status{Version: masqueDunvex, Cores: cores("26.9.30")}
	srv.hub().state(newer.ID).Status = &node.Status{Version: "v1.45.0", Cores: cores("")} // a version not known yet holds nothing back
	srv.hub().state(old.ID).Status = &node.Status{Version: "v1.44.2", Cores: cores("26.11.9")}
	srv.hub().state(oldXray.ID).Status = &node.Status{Version: masqueDunvex, Cores: cores("26.3.27")}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	owner := newClient(t, ts.URL)
	if code, _ := owner.do("POST", "/login", map[string]string{"username": "boss", "password": "owner-pass-1"}); code != 200 {
		t.Fatal("login")
	}
	add := func(nodeID int64, port int) (int, map[string]any) {
		return owner.do("POST", "/inbounds", map[string]any{"preset": "masque", "nodeId": nodeID, "port": port, "params": map[string]any{"protocol": "h2"}})
	}
	id := func(out map[string]any) int64 { return int64(out["inbound"].(map[string]any)["id"].(float64)) }

	// this server: its Xray is installed later, and the newest has MASQUE
	code, out := add(0, 39443)
	if code != 200 {
		t.Fatalf("MASQUE on this server: %d %v", code, out)
	}
	here := id(out)
	if in, _ := st.InboundByID(here); in.Str("protocol") != "h2" || !strings.HasPrefix(in.Str("path"), "/") {
		t.Fatalf("choices: %v", in.Params)
	}
	code, out = add(fresh.ID, 39443)
	if code != 200 {
		t.Fatalf("MASQUE on a node that can run it: %d %v", code, out)
	}
	there := id(out)
	if code, out = add(newer.ID, 39443); code != 200 {
		t.Errorf("MASQUE on a newer node: %d %v", code, out)
	}
	for _, c := range []struct {
		n   *store.Node
		why string
	}{
		{old, "Dunvex " + masqueDunvex},
		{oldXray, "Xray " + protocol.MasqueXray},
		{quiet, "not reported"},
	} {
		if code, out = add(c.n.ID, 39443); code != 400 || !strings.Contains(out["error"].(string), c.why) {
			t.Errorf("MASQUE on %s: %d %v", c.n.Name, code, out)
		}
	}
	// moved to a server that cannot run it: refused, and it stays where it was
	if code, out = owner.do("PUT", "/inbounds/"+itoa(there), map[string]any{"nodeId": oldXray.ID}); code != 400 || !strings.Contains(out["error"].(string), "Xray") {
		t.Errorf("moved to an older Xray: %d %v", code, out)
	}
	if in, _ := st.InboundByID(there); in.NodeID != fresh.ID {
		t.Errorf("a refused move was saved: on %d", in.NodeID)
	}
	// a copy goes only where MASQUE runs
	if code, out = owner.do("PUT", "/inbounds/"+itoa(here), map[string]any{"servers": []int64{fresh.ID, old.ID}}); code != 200 {
		t.Fatalf("copies: %d %v", code, out)
	}
	copies := srv.copiesOf(here)
	if copies[fresh.ID] == nil || copies[old.ID] != nil {
		t.Errorf("copies on %v", copies)
	}
	if msg := srv.copyBlocked(copies[fresh.ID], protocol.Get("masque"), old.ID); !strings.Contains(msg, masqueDunvex) {
		t.Errorf("why no copy on the older node: %q", msg)
	}

	// the profiles
	sara := &store.User{Name: "sara", UUID: "0c5f3f5e-9a4e-4f57-8d3c-1b2a3c4d5e6f", Password: "sara-pass-0123456789",
		SubToken: "sara-token-0123456789", Enabled: true, ResetPeriod: "none"}
	if err := st.CreateUser(sara); err != nil {
		t.Fatal(err)
	}
	fetch := func(token, path, ua string) string {
		req, _ := http.NewRequest("GET", ts.URL+"/sub/"+token+path, nil)
		req.Header.Set("User-Agent", ua)
		if strings.Contains(ua, "Mozilla") {
			req.Header.Set("Accept", "text/html")
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return string(b)
	}
	get := func(path, ua string) string { return fetch("sara-token-0123456789", path, ua) }
	auth := func(in int64) string {
		return "Basic " + base64.StdEncoding.EncodeToString([]byte(protocol.XrayEmail("sara", in)+":sara-pass-0123456789"))
	}
	links, _ := base64.StdEncoding.DecodeString(get("", "v2rayNG/2.4.4"))
	var mq []string
	for _, l := range strings.Split(string(links), "\n") {
		if strings.HasPrefix(l, "masque://") {
			mq = append(mq, l)
		}
	}
	if len(mq) < 2 || !strings.Contains(string(links), "masque://198.51.100.8:39443?") {
		t.Fatalf("plain links:\n%s", links)
	}
	// each link signs in as sara on its own inbound
	signIns := map[string]bool{}
	for _, l := range mq {
		o, err := protocol.XrayOutbound(l, "proxy")
		if err != nil {
			t.Fatalf("%s: %v", l, err)
		}
		h, _ := o["streamSettings"].(map[string]any)["masqueSettings"].(map[string]any)["headers"].(map[string]string)
		raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(h["Authorization"], "Basic "))
		email, pw, _ := strings.Cut(string(raw), ":")
		if name, in := protocol.SplitEmail(email); name != "sara" || in == 0 || pw != "sara-pass-0123456789" {
			t.Errorf("%s: sign-in %q", l, raw)
		}
		signIns[h["Authorization"]] = true
	}
	if !signIns[auth(here)] || !signIns[auth(there)] {
		t.Errorf("sign-ins %v", signIns)
	}

	// Hiddify reads every masque:// link as a WARP device: on the plain address
	// its list has none, nor on the recharge notice (at the end), and the other
	// apps keep theirs; a format asked for by its path is served as it is
	hiddify := "HiddifyNext/5.9.15 (macos) like ClashMeta v2ray sing-box"
	if l, _ := base64.StdEncoding.DecodeString(get("", hiddify)); strings.Contains(string(l), "masque://") || !strings.Contains(string(l), "vless://") {
		t.Errorf("Hiddify's list:\n%s", l)
	}
	if l, _ := base64.StdEncoding.DecodeString(get("/links", "v2rayNG/2.4.4")); !strings.Contains(string(l), "masque://") {
		t.Errorf("v2rayNG's list:\n%s", l)
	}
	// each app's own address gives only what the app opens (apps.go): v2rayNG
	// from 2.4.0; v2rayN takes MASQUE typed in, not as a link; Hiddify never
	for app, want := range map[string]bool{"v2rayng": true, "v2rayn": false, "hiddify": false, "happ": false} {
		if l, _ := base64.StdEncoding.DecodeString(get("/app/"+app, "okhttp/4.12.0")); strings.Contains(string(l), "masque://") != want {
			t.Errorf("%s's own address:\n%s", app, l)
		}
	}

	// the Xray JSON subscription: one whole config per link, MASQUE among them
	var configs []map[string]any
	if err := json.Unmarshal([]byte(get("/xray", "v2rayNG/2.4.4")), &configs); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, c := range configs {
		for _, o := range c["outbounds"].([]any) {
			ob := o.(map[string]any)
			if ob["protocol"] != "masque" {
				continue
			}
			found = true
			ms := ob["streamSettings"].(map[string]any)["masqueSettings"].(map[string]any)
			if ob["mux"] != nil || ob["streamSettings"].(map[string]any)["finalmask"] != nil || !strings.HasPrefix(ms["headers"].(map[string]any)["Authorization"].(string), "Basic ") {
				t.Errorf("MASQUE outbound %v", ob)
			}
		}
	}
	if !found {
		t.Error("no MASQUE in the Xray JSON subscription")
	}
	// apps that cannot open it get none of it
	for _, ua := range []string{"mihomo/1.19.26", "SFA/1.14.4 (Android 14; sing-box 1.14.4)"} {
		if p := get("", ua); strings.Contains(strings.ToLower(p), "masque") {
			t.Errorf("%s: MASQUE in the profile", ua)
		}
	}
	// the page: which apps, and what v2rayN needs typed in
	page := get("", "Mozilla/5.0")
	for _, want := range []string{"یک سرور MASQUE بسازید", "Username: " + protocol.XrayEmail("sara", here), "ALPN: h2", "Port: 39443"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %q", want)
		}
	}

	// the emergency pack: a MASQUE line names v2rayNG from 2.4.0 and says
	// where it is while it is a pre-release (TestMasqueInPack)
	pack := get("/emergency?lang=en", "Mozilla/5.0")
	for _, want := range []string{"In v2rayNG (from 2.4.0): import the link", string(packTexts(pageLang{c: "en"})["aMasqueHand"]), "Username: " + protocol.XrayEmail("sara", here)} {
		if !strings.Contains(pack, want) {
			t.Errorf("the pack lacks %q", want)
		}
	}

	// on the recharge notice MASQUE still shows the page (Xray routes it by
	// user), but not to Hiddify
	set := routing.Defaults()
	set.Ended = routing.Ended{On: true, Days: 7}
	if _, err := routing.Save(st, set); err != nil {
		t.Fatal(err)
	}
	omid := &store.User{Name: "omid", UUID: "5b1d2c3e-4f50-4a61-8b72-9c8d7e6f5a4b", Password: "omid-pass-0123456789",
		SubToken: "omid-token-0123456789", Enabled: true, ResetPeriod: "none", ExpireAt: time.Now().Add(-24 * time.Hour).Unix()}
	if err := st.CreateUser(omid); err != nil {
		t.Fatal(err)
	}
	for ua, want := range map[string]bool{hiddify: false, "v2rayNG/2.4.4": true} {
		l, _ := base64.StdEncoding.DecodeString(fetch(omid.SubToken, "", ua))
		if !strings.HasPrefix(string(l), "vless://00000000-") || strings.Contains(string(l), "masque://") != want {
			t.Errorf("%s, on the notice:\n%s", ua, l)
		}
	}
}

// TestMasqueInPack: the emergency pack names the apps for a MASQUE line from
// the page's own list: v2rayNG from 2.4.0, on Android. Nothing on an iPhone
// or a computer imports the link (v2rayN takes the details typed in).
func TestMasqueInPack(t *testing.T) {
	en := pageLang{c: "en"}
	T := packTexts(en)
	devices, openIn := packDevices(packNeeds{kinds: []string{"masque"}}, T, en)
	if got := openIn("masque"); !slices.Equal(got, []string{"v2rayNG (from 2.4.0)"}) {
		t.Errorf("MASQUE opens in %v", got)
	}
	if a := devices[0].Apps[0]; a.Name != "v2rayNG" || !strings.Contains(string(a.For), "MASQUE (from 2.4.0)") {
		t.Errorf("on Android: %s %s", a.Name, a.For)
	}
	for _, d := range devices[1:] {
		for _, a := range d.Apps {
			if strings.Contains(string(a.For), "MASQUE") {
				t.Errorf("%s: %s", d.Name, a.Name)
			}
		}
	}
	// and the line says where v2rayNG 2.4 is while it is a pre-release, and
	// what v2rayN needs typed in
	if got := packLineApps(packLine{link: true, kind: "masque", masque: true}, openIn, T, en); string(got) != "In v2rayNG (from 2.4.0): import the link or scan the QR code. "+string(T["aMasqueHand"]) ||
		!strings.Contains(string(got), "pre-release") || !strings.Contains(string(got), "v2rayN 8.0") {
		t.Errorf("the MASQUE line: %q", got)
	}
}
