package server

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/release"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
	"github.com/pedramrj/dunvex/internal/util"
)

// TestAppFormats keeps formatKinds in step with the builders: a kind is in a
// form of subscription exactly when its builder gives something for it.
func TestAppFormats(t *testing.T) {
	priv, _ := util.WireGuardKeys()
	u := &store.User{Name: "sara", UUID: util.UUID(), Password: "sara-pass-0123456789", WGPrivate: priv, WGIndex: 2}
	env := protocol.Env{Host: "203.0.113.10", Domain: "example.com"}
	seen := map[string]bool{}
	for _, p := range protocol.All() {
		variants := []map[string]any{{}}
		if p.ID == "hysteria2" || p.ID == "hysteria2-sb" {
			variants = append(variants, map[string]any{"obfs": true, "obfsType": protocol.ObfsGecko})
		}
		for _, params := range variants {
			if p.ID == "vless-xdns" || protocol.IsDNSTunnel(p) {
				params["xdnsDomain"] = p.ID + ".t.example.com"
			}
			in := &store.Inbound{ID: 7, Preset: p.ID, Port: 2443, Enabled: true, Params: protocol.Defaults(p, params, "example.com")}
			k := configKind(p, in)
			seen[k] = true
			if !slices.Contains(configKinds, k) || kindLabel[k][0] == "" || kindLabel[k][1] == "" {
				t.Errorf("%s: kind %q is not listed or has no label", p.ID, k)
			}
			link := protocol.Link(p, in, u, env, "x")
			_, items := protocol.SingboxOutbound(p, in, u, env, "x")
			_, xerr := protocol.XrayOutbound(link, "proxy")
			got := map[string]bool{
				"links": link != "" && !strings.HasPrefix(link, "tg://") && !strings.HasPrefix(link, "slipnet://") &&
					configFile(p, link, "Dunvex", in.ID, 0) == "",
				"clash":   protocol.Clash(p, in, u, env, "x") != nil,
				"singbox": len(items) > 0,
				"xray":    link != "" && xerr == nil,
			}
			for format, has := range got {
				if formatKinds[format][k] != has {
					t.Errorf("%s (kind %s): the %s builder gives it: %v, formatKinds says %v", p.ID, k, format, has, formatKinds[format][k])
				}
			}
		}
	}
	for _, k := range configKinds {
		if !seen[k] {
			t.Errorf("kind %q belongs to no preset", k)
		}
	}
}

// TestAppCatalog: every app answers only known kinds, is offered on a system
// with a place to install it from there, and adds its own address in one tap.
func TestAppCatalog(t *testing.T) {
	const sub = "https://sub.example.com/s/token-0123456789"
	listed := map[string]bool{}
	for os, ids := range appOrder {
		for _, id := range ids {
			a := appByID[id]
			if a == nil || a.Of != "" {
				t.Fatalf("%s: %q is not an app", os, id)
			}
			listed[id] = true
			if a.Get[os] == "" {
				t.Errorf("%s is offered on %s with nowhere to install it from", id, os)
			}
		}
	}
	for _, a := range subApps {
		if a.Of == "" && !listed[a.ID] {
			t.Errorf("%s is on no system's list", a.ID)
		}
		if a.Of != "" && appByID[a.Of] == nil {
			t.Errorf("%s is a form of an unknown app %q", a.ID, a.Of)
		}
		if formatKinds[a.Format] == nil {
			t.Errorf("%s: unknown format %q", a.ID, a.Format)
		}
		for k, v := range a.Kinds {
			if !slices.Contains(configKinds, k) {
				t.Errorf("%s answers an unknown kind %q", a.ID, k)
			}
			if v != "y" && v != "n" {
				if !release.IsRelease(v) {
					t.Errorf("%s: %s opened from %q, not a version", a.ID, k, v)
				}
			}
		}
		for _, k := range a.Breaks {
			// below the version it first opens it from, or every version ("n")
			if v := a.Kinds[k]; v == "y" || v == "" {
				t.Errorf("%s: %s breaks the profile below a version it does not give (%q)", a.ID, k, v)
			}
		}
		if a.Scheme != nil {
			l := a.Scheme(sub+"/app/"+a.ID, "My VPN & co")
			if !strings.Contains(l, "/app/"+a.ID) && !strings.Contains(l, url.QueryEscape("/app/"+a.ID)) &&
				!strings.Contains(l, base64.StdEncoding.EncodeToString([]byte(sub+"/app/"+a.ID))) {
				t.Errorf("%s: its link does not carry its own address: %s", a.ID, l)
			}
			if strings.Contains(l, " ") || strings.Contains(l, "& co") {
				t.Errorf("%s: the name is not escaped: %s", a.ID, l)
			}
		}
	}
}

// TestFeaturedApp: the first app suggested opens most of the visitor's
// protocols, is free when a free one opens any, and is not Hiddify while
// another opens anything.
func TestFeaturedApp(t *testing.T) {
	cases := []struct {
		os     string
		opened map[string]int
		want   string
	}{
		{"android", map[string]int{"v2rayng": 3, "happ": 3, "hiddify": 5, "karing": 2}, "v2rayng"},
		{"android", map[string]int{"v2rayng": 1, "happ": 1, "hiddify": 4, "flclash": 3}, "flclash"},
		{"ios", map[string]int{"shadowrocket": 2, "hiddify": 2}, "shadowrocket"},
		{"ios", map[string]int{"hiddify": 1}, "hiddify"},
		{"ios", map[string]int{}, "v2box"},
		{"desk", map[string]int{"clash-verge": 3, "happ": 4, "hiddify": 4}, "happ"},
	}
	for _, c := range cases {
		if got := featuredApp(c.os, c.opened); got != c.want {
			t.Errorf("%s %v: %s, want %s", c.os, c.opened, got, c.want)
		}
	}
}

// TestAppSubscriptions: each app's own address holds only what it opens, in
// the form it reads; the plain address is as before, except that Hiddify
// gets the plain list (its core refuses a whole Clash profile over one SSH or
// Mieru) and Gecko only from Hiddify 5 on.
func TestAppSubscriptions(t *testing.T) {
	t.Setenv("DUNVEX_LISTEN", "127.0.0.1")
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	st.SetSetting("host", "203.0.113.9")
	srv := &Server{Home: dir, Version: "test", St: st, Sys: sysinfo.NewOfflineSampler()}
	srv.Mgr = engine.NewManager(st, filepath.Join(dir, "bin"), filepath.Join(dir, "run"), func() protocol.Env { return srv.Env() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// the inbounds, straight in the store: only their links are wanted here
	for i, in := range []struct {
		preset string
		port   int
		params map[string]any
	}{
		{"vless-reality-universal", 20443, nil},
		{"vless-reality-vision", 20444, nil},
		{"vless-reality-xhttp", 20445, nil},
		{"hysteria2", 20446, map[string]any{"obfs": true, "obfsType": protocol.ObfsGecko}},
		{"tuic", 20447, nil},
		{"ssh", 20448, nil},
		{"mieru", 20449, nil},
		{"mtproto", 20450, nil},
	} {
		p := protocol.Get(in.preset)
		if err := st.CreateInbound(&store.Inbound{Preset: in.preset, Port: in.port, Enabled: true, Remark: "in" + string(rune('a'+i)),
			Params: protocol.Defaults(p, in.params, "")}); err != nil {
			t.Fatal(err)
		}
	}
	priv, pub := util.WireGuardKeys()
	st.CreateUser(&store.User{Name: "sara", UUID: util.UUID(), Password: "sara-pass-0123456789", SubToken: "sara-token-0123456789",
		Enabled: true, ResetPeriod: "none", WGPrivate: priv, WGPublic: pub})

	get := func(path, ua string, html bool) string {
		req, _ := http.NewRequest("GET", ts.URL+"/sub/sara-token-0123456789"+path, nil)
		req.Header.Set("User-Agent", ua)
		if html {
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
	links := func(path, ua string) string {
		body := get(path, ua, false)
		b, err := base64.StdEncoding.DecodeString(body)
		if err != nil {
			t.Fatalf("%s %s should be the plain list, got:\n%s", path, ua, body)
		}
		return string(b)
	}
	has := func(name, body string, want, not []string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(body, w) {
				t.Errorf("%s: no %q in\n%s", name, w, body)
			}
		}
		for _, n := range not {
			if strings.Contains(body, n) {
				t.Errorf("%s: %q should be left out of\n%s", name, n, body)
			}
		}
	}

	const hiddify5 = "HiddifyNext/5.9.15 (macos) like ClashMeta v2ray sing-box"
	const hiddify4 = "HiddifyNext/4.1.1 (ios) like ClashMeta v2ray sing-box"

	// the plain address: Hiddify gets the list, with everything but Gecko on an old one
	has("plain, Hiddify 5", links("", hiddify5), []string{"ssh://", "mierus://", "obfs=gecko", "tuic://", ":20443?", ":20444?", ":20445?"}, []string{"tg://"})
	has("plain, Hiddify 4", links("", hiddify4), []string{"ssh://", "mierus://", ":20444?"}, []string{"obfs=gecko"})
	has("plain, v2rayNG", links("", "v2rayNG/2.3.15"), []string{"obfs=gecko", "mierus://", "ssh://"}, nil)
	if c := get("", "mihomo/1.19.30", false); !strings.Contains(c, `"type":"mieru"`) || !strings.Contains(c, `"type":"ssh"`) {
		t.Errorf("Clash.Meta on the plain address:\n%s", c)
	}
	if c := get("/clash", hiddify5, false); !strings.Contains(c, `"type":"ssh"`) {
		t.Errorf("Hiddify asking for the Clash profile:\n%s", c)
	}

	// each app's own address
	has("Hiddify's own", links("/app/hiddify", hiddify5), []string{"ssh://", "mierus://", "obfs=gecko", "tuic://", ":20443?", ":20445?"},
		[]string{":20444?", "tg://"}) // Reality on Xray it cannot reach
	has("Hiddify 4's own", links("/app/hiddify", hiddify4), []string{"ssh://"}, []string{"obfs=gecko"})
	has("v2rayNG's own", links("/app/v2rayng", "v2rayNG/2.3.15"), []string{":20443?", ":20444?", ":20445?", "obfs=gecko"},
		[]string{"ssh://", "mierus://", "tuic://"})
	var xr []map[string]any
	if err := json.Unmarshal([]byte(get("/app/v2rayng-xray", "v2rayNG/2.3.15", false)), &xr); err != nil || len(xr) < 4 {
		t.Errorf("v2rayNG's Xray JSON: %v (%d configs)", err, len(xr))
	}
	cl := get("/app/flclash", "FlClash/v0.9.5 clash-verge Platform/android mihomo/1.19.30", false)
	has("FlClash's own", cl, []string{`"type":"ssh"`, `"type":"mieru"`, `"type":"tuic"`, `"obfs":"gecko"`, "20444"}, []string{"20445"})
	sb := get("/app/sing-box", "SFA/1.14.4 (Android 15; sing-box 1.14.4)", false)
	has("sing-box's own", sb, []string{`"type": "tuic"`, `"type": "ssh"`, "20443"}, []string{"mieru", "20444", "20445"})
	has("an unknown app", links("/app/nekobox", hiddify5), []string{"ssh://"}, nil)
	if page := get("/app/v2box", "Mozilla/5.0 (iPhone)", true); !strings.Contains(page, "<html") {
		t.Errorf("a browser at an app's address should get the page")
	}

	// the page: each app adds its own address, and Hiddify is not the first one suggested
	page := get("", "Mozilla/5.0 (Linux; Android 15)", true)
	for _, want := range []string{"v2box://install-sub?url=", url.QueryEscape("/app/v2box"), "hiddify://import/", "/app/hiddify#",
		"flclash://install-config?url=", "data-feat"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page has no %q", want)
		}
	}
	for _, os := range pageSystems {
		if f := featuredFrom(page, os); f == "" || f == "hiddify" {
			t.Errorf("%s: suggested first %q", os, f)
		}
	}
	if !strings.Contains(page, "Telegram") {
		t.Errorf("the Telegram proxy's own app is missing")
	}
	// the guide and the plate's button are drawn for the visitor's system, with the
	// app suggested there; the Telegram proxy is one tap in Telegram, and the plain
	// address stays for any other app
	feat := appByID[featuredFrom(page, "android")]
	for _, want := range []string{`id="appName">` + feat.Name + `<`, `id="quickApp">` + feat.Name + `<`, `data-os="android"`,
		`href="tg://proxy?`, `class="tag sug"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the page has no %q", want)
		}
	}
	if i := strings.Index(page, `id="subAny" readonly value="`); i < 0 ||
		!strings.HasSuffix(strings.SplitN(page[i+len(`id="subAny" readonly value="`):], `"`, 2)[0], "/sub/sara-token-0123456789") {
		t.Errorf("the manual link should be the plain address")
	}
	if ios := get("", "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X)", true); !strings.Contains(ios, `id="appName">`+appByID[featuredFrom(ios, "ios")].Name+`<`) ||
		!strings.Contains(ios, `<section class="appsec" id="apps" aria-labelledby="appsH" data-os="ios">`) {
		t.Errorf("an iPhone should get the page drawn for iPhone")
	}
}

// TestPageAppsCoverage: a protocol with an app of its own is not counted
// against the other apps, and shows on one only when it opens it.
func TestPageAppsCoverage(t *testing.T) {
	apps, feat := pageApps("https://x.test/sub/t", "Dunvex", []string{"reality", "xhttp", "mtproto", "ovpn"}, pageLang{c: "en"})
	by := map[string]pageApp{}
	for _, a := range apps {
		by[a.ID] = a
	}
	if a := by["v2rayng"]; a.Of != 2 || a.Opens != 2 || len(a.Kinds) != 2 || a.Cover != "Opens all your protocols" {
		t.Errorf("v2rayNG: %d of %d, %d kinds, %q", a.Opens, a.Of, len(a.Kinds), a.Cover)
	}
	sb := by["sing-box"]
	if sb.Of != 2 || sb.Opens != 1 || len(sb.Kinds) != 3 || sb.Kinds[2].Label != "OpenVPN" || sb.Kinds[2].State != "y" {
		t.Errorf("sing-box: %d of %d, kinds %+v", sb.Opens, sb.Of, sb.Kinds)
	}
	if feat["android"] == "" || feat["android"] == "hiddify" {
		t.Errorf("android suggests %q", feat["android"])
	}
	if a := by["v2rayn"]; !a.Manual || a.Add != "" {
		t.Errorf("v2rayN has no one-tap link: manual %v, add %q", a.Manual, a.Add)
	}
	if g := by["happ"].Get; len(g) != 3 || g[0].Label != "App Store" || g[0].From != "Free, from the App Store" || g[2].Label != "GitHub" {
		t.Errorf("Happ's downloads: %+v", g)
	}
}

// featuredFrom reads the app suggested first on a system from the page.
func featuredFrom(page, os string) string {
	i := strings.Index(page, `data-feat-`+os+`="`)
	if i < 0 {
		return ""
	}
	rest := page[i+len(`data-feat-`+os+`="`):]
	return rest[:strings.IndexByte(rest, '"')]
}
