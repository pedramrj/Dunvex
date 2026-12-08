package engine

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/geodata"
	"github.com/pedramrj/dunvex/internal/guard"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/routing"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/util"
)

// filterSetup is routingSetup with the site lists the filters use, the threat
// lists, four protocols (Xray, Xray SOCKS, sing-box, AmneziaWG) and users of
// every kind.
func filterSetup(t *testing.T) (*Manager, *store.Store, map[string]*store.Inbound) {
	t.Helper()
	m, st := routingSetup(t)
	t.Cleanup(m.notice.Close)
	bin := m.Xray.BinDir
	cert, key, err := util.SelfSignedCert(filepath.Join(filepath.Dir(bin), "certs"), "example.com")
	if err != nil {
		t.Fatal(err)
	}
	m.Env = func() protocol.Env {
		return protocol.Env{Host: "203.0.113.5", Domain: "panel.example.com", CertFile: cert, KeyFile: key, SelfSigned: true}
	}
	geodata.WriteSite(filepath.Join(bin, "geosite.dat"), map[string][]geodata.Domain{
		"category-ir":             {{Kind: geodata.Suffix, Value: "aparat.com"}},
		"category-ads-all":        {{Kind: geodata.Suffix, Value: "doubleclick.net"}},
		"category-porn":           {{Kind: geodata.Suffix, Value: "adult.example"}},
		"category-vpnservices":    {{Kind: geodata.Suffix, Value: "vpn.example"}},
		"category-proxy-tunnels":  {{Kind: geodata.Suffix, Value: "proxy.example"}},
		"category-anticensorship": {{Kind: geodata.Suffix, Value: "free.example"}},
		"category-doh":            {{Kind: geodata.Suffix, Value: "dns.google"}},
		"tiktok":                  {{Kind: geodata.Suffix, Value: "tiktok.com"}},
	})
	os.WriteFile(filepath.Join(bin, "guard-threats.txt"), []byte("evil.example\n"), 0o644)
	os.WriteFile(filepath.Join(bin, "guard-fake.txt"), []byte("fakeshop.example\n"), 0o644)
	geodata.WriteSite(filepath.Join(bin, guard.DatName), map[string][]geodata.Domain{
		"THREATS": {{Kind: geodata.Suffix, Value: "evil.example"}}, "FAKE": {{Kind: geodata.Suffix, Value: "fakeshop.example"}}})

	now := time.Now().Unix()
	for i, u := range []*store.User{
		{Name: "kid", Tags: []string{"Kids"}},
		{Name: "ended", ExpireAt: now - 3600},            // ran out an hour ago: on the notice
		{Name: "drained", DataLimit: 100, UsedDown: 200}, // out of data: on the notice until recharged
		{Name: "gone", ExpireAt: now - 10*86400},         // ran out ten days ago: off
		{Name: "normal"},
	} {
		priv, pub := util.WireGuardKeys()
		u.UUID, u.Password, u.SubToken, u.Enabled, u.WGPrivate, u.WGPublic, u.WGIndex = util.UUID(), util.RandomString(16), util.RandomString(20), true, priv, pub, i+2
		if err := st.CreateUser(u); err != nil {
			t.Fatal(err)
		}
	}
	ins := map[string]*store.Inbound{}
	for i, id := range []string{"vless-reality-vision", "socks", "anytls", "amneziawg"} {
		p := protocol.Get(id)
		in := &store.Inbound{Preset: id, Port: 31000 + i, Enabled: true, Params: protocol.Defaults(p, nil, "example.com")}
		if err := st.CreateInbound(in); err != nil {
			t.Fatal(err)
		}
		ins[id] = in
	}
	if _, err := routing.Save(st, routing.Settings{Domestic: routing.DomesticDirect, Block: []string{"ads"}, Notice: true,
		Kids:  routing.Kids{On: true, Tag: "kids", Block: []string{"adult"}, Domains: []string{"games.example"}},
		Ended: routing.Ended{On: true, Days: 3, Allow: []string{"shop.example"}},
		Guard: routing.Guard{On: true, Lists: []string{"threats", "fake"}, Domains: []string{"flagged.example"}, Minutes: 30}}); err != nil {
		t.Fatal(err)
	}
	return m, st, ins
}

func TestFilteringConfigs(t *testing.T) {
	m, _, ins := filterSetup(t)
	b, err := m.build()
	if err != nil {
		t.Fatal(err)
	}
	for id, e := range b.errs {
		t.Errorf("inbound %d: %s", id, e)
	}
	var x struct {
		Inbounds []struct {
			Tag      string          `json:"tag"`
			Settings json.RawMessage `json:"settings"`
		} `json:"inbounds"`
		Outbounds []map[string]any `json:"outbounds"`
		Routing   struct {
			Rules []map[string]any `json:"rules"`
		} `json:"routing"`
	}
	if err := json.Unmarshal(b.xray, &x); err != nil {
		t.Fatal(err)
	}
	vless, socks := ins["vless-reality-vision"].ID, ins["socks"].ID
	settings := map[string]string{}
	for _, in := range x.Inbounds {
		var c bytes.Buffer
		json.Compact(&c, in.Settings)
		settings[in.Tag] = c.String()
	}
	vs, ss := settings["in-"+strconv.FormatInt(vless, 10)], settings["in-"+strconv.FormatInt(socks, 10)]
	for _, name := range []string{"kid", "ended", "drained", "normal"} {
		if !strings.Contains(vs, `"`+protocol.XrayEmail(name, vless)+`"`) || !strings.Contains(ss, `"user":"`+name+`"`) {
			t.Errorf("%s is missing from the Xray protocols:\n%s\n%s", name, vs, ss)
		}
	}
	if strings.Contains(vs, `"gone@`) {
		t.Error("a plan that ran out ten days ago is still served")
	}
	// AmneziaWG takes no rules per user: only the normal user is there
	if normal := userPub(t, m, "normal"); len(b.awg.users) != 1 || b.awg.users[normal] == 0 {
		t.Errorf("AmneziaWG must serve only the normal user: %v", b.awg.users)
	}
	if !b.active["kid"] || b.active["ended"] || !b.notice["ended"] || !b.notice["drained"] || b.notice["gone"] || b.notice["kid"] {
		t.Errorf("active %v, on the notice %v", b.active, b.notice)
	}

	rules := js(x.Routing.Rules)
	kidX := []string{protocol.XrayEmail("kid", vless), "kid"} // SOCKS names a user by the name it signs in with
	for _, want := range []string{
		`"domain:panel.example.com","domain:shop.example"],"outboundTag":"direct"`,
		`{"ip":["203.0.113.5"],"outboundTag":"direct","user":["ended@1","drained@1","ended","drained"]}`,
		`"outboundTag":"notice-ended","port":"80"`,
		js(kidX),
		`"geosite:category-porn","domain:games.example"],"outboundTag":"notice-blocked","port":"80"`,
		`{"domain":["geosite:category-ads-all"],"outboundTag":"notice-blocked","port":"80"}`,
		`{"domain":["ext:dunvex-guard.dat:THREATS","ext:dunvex-guard.dat:FAKE","domain:flagged.example"],"outboundTag":"guard","ruleTag":"guard-`,
	} {
		if !strings.Contains(rules, strings.TrimSuffix(strings.TrimPrefix(want, "{"), "}")) && !strings.Contains(rules, want) {
			t.Errorf("missing %s in\n%s", want, rules)
		}
	}
	// the user rules come first: the ended plan's block before anything else
	if i, j := strings.Index(rules, `"notice-ended"`), strings.Index(rules, `"guard"`); i < 0 || j < 0 || i > j {
		t.Error("the user rules must come before the global ones")
	}
	// the notice outbounds reach only their own loopback port
	outs := js(x.Outbounds)
	if !strings.Contains(outs, `"tag":"guard"`) || !strings.Contains(outs, `"action":"allow","ip":["127.0.0.1/32"],"network":"tcp"`) {
		t.Errorf("notice outbounds:\n%s", outs)
	}

	var s struct {
		Route struct {
			Rules    []map[string]any `json:"rules"`
			RuleSets []map[string]any `json:"rule_set"`
		} `json:"route"`
	}
	if err := json.Unmarshal(b.singbox, &s); err != nil {
		t.Fatal(err)
	}
	srules, sets := js(s.Route.Rules), js(s.Route.RuleSets)
	for _, want := range []string{`"auth_user":["kid"]`, `"auth_user":["ended","drained"]`, `"rule_set":["guard-threats","guard-fake"]`,
		`"domain_suffix":["flagged.example"]`, `"rule_set":["site-category-porn"]`} {
		if !strings.Contains(srules, want) {
			t.Errorf("sing-box: missing %s in\n%s", want, srules)
		}
	}
	if !strings.Contains(sets, `"tag":"guard-threats"`) {
		t.Errorf("sing-box rule-sets: %s", sets)
	}

	// the real cores take both configs (DUNVEX_TEST_BIN: a folder with xray and sing-box)
	// with the real site lists (the small test ones are not complete enough for Xray)
	if bin := os.Getenv("DUNVEX_TEST_BIN"); bin != "" {
		if _, err := os.Stat(filepath.Join(bin, "geosite.dat")); err != nil {
			t.Skip("DUNVEX_TEST_BIN has no geosite.dat")
		}
		for _, f := range []string{"xray", "xray.exe", "sing-box", "sing-box.exe", "geosite.dat", "geoip.dat"} {
			copyFile(filepath.Join(bin, f), filepath.Join(m.Xray.BinDir, f))
		}
		if b, err = m.build(); err != nil {
			t.Fatal(err)
		}
		if err := m.Xray.Test(b.xray); err != nil {
			t.Errorf("xray: %v", err)
		}
		if err := m.SingBox.Test(b.singbox); err != nil {
			t.Errorf("sing-box: %v", err)
		}
	}
}

func userPub(t *testing.T, m *Manager, name string) string {
	u, err := m.Store.UserByName(name)
	if err != nil {
		t.Fatal(err)
	}
	return u.WGPublic
}

func copyFile(from, to string) {
	r, err := os.Open(from)
	if err != nil {
		return
	}
	defer r.Close()
	w, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return
	}
	defer w.Close()
	io.Copy(w, r)
}

func TestOnNotice(t *testing.T) {
	now := time.Now().Unix()
	e := routing.Ended{On: true, Days: 3}
	for _, c := range []struct {
		u    store.User
		want bool
	}{
		{store.User{Enabled: true, ExpireAt: now - 3600}, true},
		{store.User{Enabled: true, ExpireAt: now - 4*86400}, false},
		{store.User{Enabled: true, DataLimit: 10, UsedUp: 20}, true},
		{store.User{Enabled: false, ExpireAt: now - 3600}, false}, // turned off by hand
		{store.User{Enabled: true, ExpireAt: 1, Tags: []string{NoticeTag}}, true},
		{store.User{Enabled: true}, false},
	} {
		if got := OnNotice(&c.u, e, now); got != c.want {
			t.Errorf("%+v: %v", c.u, got)
		}
	}
	if OnNotice(&store.User{Enabled: true, ExpireAt: now - 3600}, routing.Ended{}, now) {
		t.Error("the notice is off")
	}
}
