package server

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"html/template"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/pedramrj/dunvex/internal/domains"
	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/i18n"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
	"github.com/pedramrj/dunvex/internal/util"
)

// get fetches a path of the test server as a browser would.
func packGet(t *testing.T, ts *httptest.Server, path string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, ts.URL+path, nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 (Linux; Android 14)")
	req.Header.Set("Accept", "text/html,*/*")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res, string(b)
}

// The pack is one file that needs nothing from the network: its routes in
// the order to try them, a policy inside it that forbids every request, and
// none for a user whose subscription is cut or when the panel turns it off.
func TestEmergencyPack(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	srv := &Server{Home: dir, Version: "test", St: st, Sys: sysinfo.NewOfflineSampler()}
	st.SetSetting(store.SettingUserLang, "fa") // a panel that speaks Persian to its users (as older panels do)
	srv.Mgr = engine.NewManager(st, dir, filepath.Join(dir, "run"), func() protocol.Env { return protocol.Env{Host: "203.0.113.10"} })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	add := func(id string, port int, params map[string]any) *store.Inbound {
		in := &store.Inbound{Preset: id, Port: port, Enabled: true, Params: protocol.Defaults(protocol.Get(id), params, "")}
		if err := st.CreateInbound(in); err != nil {
			t.Fatal(id, err)
		}
		return in
	}
	add("vless-reality-universal", 443, nil)
	dnstt := add("dnstt", 53, map[string]any{"xdnsDomain": "t.example.com"})
	xdns := add("vless-xdns", 53, map[string]any{"xdnsDomain": "x.example.com"})
	sara := &store.User{Name: "sara", UUID: util.UUID(), Password: util.RandomString(16), SubToken: "sara-token-0123456789",
		Enabled: true, ResetPeriod: "none", DataLimit: 10 << 30, ExpireAt: time.Now().Add(30 * 24 * time.Hour).Unix()}
	if err := st.CreateUser(sara); err != nil {
		t.Fatal(err)
	}
	const path = "/sub/sara-token-0123456789"

	res, body := packGet(t, ts, path+"/emergency")
	if res.StatusCode != 200 {
		t.Fatalf("status %d: %s", res.StatusCode, body)
	}
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("content type %q", ct)
	}
	cd := res.Header.Get("Content-Disposition")
	if !strings.HasPrefix(cd, "attachment;") || !strings.Contains(cd, `filename="Dunvex-emergency-`) || !strings.HasSuffix(cd, `.html"`) {
		t.Fatalf("disposition %q", cd)
	}
	if res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("cache control %q", res.Header.Get("Cache-Control"))
	}
	if len(res.Header.Values("Set-Cookie")) != 0 {
		t.Fatalf("the download set a cookie: %v", res.Header.Values("Set-Cookie"))
	}
	if !strings.Contains(body, `<html lang="fa" dir="rtl">`) {
		t.Fatal("not the Persian pack by default")
	}

	packOffline(t, body)

	// the routes, in the order to try them: everyday lines, then the DNS
	// tunnels; the cover counts the lines for a shutdown, and the order says
	// which kinds the pack does not carry
	day, dns := strings.Index(body, `id="g-day"`), strings.Index(body, `id="g-dns"`)
	if day < 0 || dns < 0 || day > dns {
		t.Fatalf("sections: everyday at %d, DNS at %d", day, dns)
	}
	if !strings.Contains(body, "۲ خط برای قطعی") || !strings.Contains(body, string(packTexts(pageLang{})["notIn"])) {
		t.Fatal("the cover or the order does not say what the pack carries")
	}
	if !strings.Contains(body, "slipnet://") || !strings.Contains(body, protocol.Get("vless-xdns").Name) {
		t.Fatal("a DNS tunnel is missing")
	}
	if strings.Count(body, `<details class="ln">`) != 3 {
		t.Fatalf("%d lines, want the 3 of the panel", strings.Count(body, `<details class="ln">`))
	}
	if strings.Contains(body, "subscription") || strings.Contains(body, path) {
		t.Fatal("the pack carries the subscription address: an app would update over the emergency route")
	}
	if strings.ContainsAny(body, "يك") {
		t.Fatal("Arabic ي or ك in the Persian pack")
	}
	if strings.Contains(body, string(packTexts(pageLang{c: "fa"})["noRoutes"])) {
		t.Fatal("says there are no shutdown routes, with two")
	}
	for _, want := range []string{"SlipNet", "v2rayNG", "Psiphon", "@GetBridgesBot", "get@psiphon3.com"} {
		if !strings.Contains(body, want) {
			t.Fatalf("the pack does not mention %s", want)
		}
	}
	// each link names the apps of part 1 that open it (apps.go): here the
	// Reality and XDNS lines open in v2rayNG (Android) and Happ (iPhone and
	// computers), and no line needs Hiddify (the order to try names it only
	// for the lines through another network, which this pack has none of)
	ladder := regexp.MustCompile(`(?s)<div class="ladder mach">.*?</ol>`)
	if strings.Count(body, "در v2rayNG یا Happ: ") != 2 || strings.Contains(ladder.ReplaceAllString(body, ""), "Hiddify") {
		t.Fatal("the lines do not name the apps that open them")
	}

	// in English when asked, and the user page offers it in the page's language
	_, en := packGet(t, ts, path+"/emergency?lang=en")
	if !strings.Contains(en, `<html lang="en" dir="ltr">`) || !strings.Contains(en, "Emergency pack") || !strings.Contains(en, "2 lines for a shutdown") {
		t.Fatal("no English pack")
	}
	packOffline(t, en)

	// with the built panel, its own fonts (Persian or English) and the
	// plate's metal ride inside the file as data
	srv.UI = fstest.MapFS{
		"assets/Vazirmatn-Variable-a1.woff2": {Data: []byte("vazirmatn")},
		"assets/Estedad-Variable-b2.woff2":   {Data: []byte("estedad")},
		"assets/Geist-Variable-c3.woff2":     {Data: []byte("geist")},
		"brand/dunvex-emblem.webp":           {Data: []byte("emblem")},
		"brand/plate-brushed.jpg":            {Data: []byte("brushed")},
		"brand/plate-bevel.png":              {Data: []byte("bevel")},
	}
	b64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	_, rich := packGet(t, ts, path+"/emergency")
	packOffline(t, rich)
	for _, want := range []string{`<html lang="fa" dir="rtl" class="metal">`, `class="em"`, "url(data:font/woff2;base64," + b64("vazirmatn") + ")",
		"url(data:font/woff2;base64," + b64("estedad") + ")", "url(data:image/webp;base64," + b64("emblem") + ")",
		"url(data:image/jpeg;base64," + b64("brushed") + ")", "url(data:image/png;base64," + b64("bevel") + ")"} {
		if !strings.Contains(rich, want) {
			t.Fatalf("the Persian pack lacks %s", want)
		}
	}
	if strings.Contains(rich, b64("geist")) {
		t.Fatal("the Persian pack carries the English font")
	}
	_, richEn := packGet(t, ts, path+"/emergency?lang=en")
	packOffline(t, richEn)
	if !strings.Contains(richEn, b64("geist")) || strings.Contains(richEn, b64("vazirmatn")) || strings.Contains(richEn, b64("estedad")) {
		t.Fatal("the English pack carries the wrong fonts")
	}
	srv.UI = nil
	if _, page := packGet(t, ts, path+"?lang=en"); !strings.Contains(page, path+"/emergency?lang=en") {
		t.Fatal("the user page does not offer the pack")
	}
	if name, file, ok := srv.EmergencyPack(sara, "fa"); !ok || !strings.HasSuffix(name, ".html") || !strings.Contains(string(file), "slipnet://") {
		t.Fatalf("the bot's pack: %q %v", name, ok)
	}

	// in every language the rules tell the user to keep the device clock
	// right (a wrong one fails TLS and most lines, docs/CLOCK.md): after the
	// rule not to update the subscription, before the one for when the
	// internet is back
	for _, lang := range i18n.All {
		_, file, ok := srv.EmergencyPack(sara, lang.Code)
		if !ok {
			t.Fatalf("%s: no pack", lang.Code)
		}
		page, T := string(file), packTexts(pageLang{c: lang.Code})
		update, clock, back := strings.Index(page, string(T["rule4"])), strings.Index(page, string(T["ruleClock"])), strings.Index(page, string(T["rule5"]))
		if update < 0 || clock < update || back < clock || !strings.Contains(page, string(T["rClockT"])) {
			t.Errorf("%s: the clock rule is missing or out of place (at %d, between %d and %d)", lang.Code, clock, update, back)
		}
	}

	// without shutdown routes, it says so plainly
	dnstt.Enabled, xdns.Enabled = false, false
	st.UpdateInbound(dnstt)
	st.UpdateInbound(xdns)
	// (?lang=en above saved English as her choice, so ask for Persian)
	if _, body := packGet(t, ts, path+"/emergency?lang=fa"); !strings.Contains(body, string(packTexts(pageLang{c: "fa"})["noRoutes"])) {
		t.Fatal("no word that there are no shutdown routes")
	}

	// a user whose data has run out gets none, nor the button
	omid := &store.User{Name: "omid", UUID: util.UUID(), Password: util.RandomString(16), SubToken: "omid-token-0123456789",
		Enabled: true, ResetPeriod: "none", DataLimit: 1 << 20, UsedDown: 2 << 20}
	if err := st.CreateUser(omid); err != nil {
		t.Fatal(err)
	}
	if res, _ := packGet(t, ts, "/sub/omid-token-0123456789/emergency"); res.StatusCode != http.StatusForbidden {
		t.Fatalf("cut user: %d", res.StatusCode)
	}
	if _, page := packGet(t, ts, "/sub/omid-token-0123456789"); strings.Contains(page, "/emergency") {
		t.Fatal("a cut user is offered the pack")
	}
	if _, _, ok := srv.EmergencyPack(omid, "fa"); ok {
		t.Fatal("the bot would send a cut user a pack")
	}

	// turned off in the panel: no pack, no button
	st.SetSetting(emergencySetting, "false")
	if res, _ := packGet(t, ts, path+"/emergency"); res.StatusCode != http.StatusNotFound {
		t.Fatalf("off: %d", res.StatusCode)
	}
	if _, page := packGet(t, ts, path); strings.Contains(page, "/emergency") {
		t.Fatal("the page offers a pack that is off")
	}
}

// packOffline fails t unless page needs nothing from the network: nothing to
// load but data inside it, and a policy that forbids every request, lets only
// the file's own style and script run and takes fonts and pictures only from
// inside the file.
func packOffline(t *testing.T, page string) {
	t.Helper()
	for _, bad := range []string{"src=", "srcset", "<link", "@import", "<img", "<image", "<use", "<iframe", "<object", "<embed", "<base", "<form", "refresh"} {
		if strings.Contains(page, bad) {
			t.Fatalf("the pack holds %q", bad)
		}
	}
	if strings.Count(page, "url(") != strings.Count(page, "url(data:") {
		t.Fatal("the pack loads something that is not inside it")
	}
	m := regexp.MustCompile(`<meta http-equiv="Content-Security-Policy" content="([^"]*)">`).FindStringSubmatch(page)
	if m == nil {
		t.Fatal("no content security policy")
	}
	csp := html.UnescapeString(m[1])
	if !strings.HasPrefix(csp, "default-src 'none';") {
		t.Fatalf("policy %q", csp)
	}
	for _, d := range strings.Split(csp, ";") {
		f := strings.Fields(d)
		if len(f) == 0 {
			continue
		}
		for _, src := range f[1:] {
			data := src == "data:" && (f[0] == "font-src" || f[0] == "img-src")
			if src != "'none'" && !data && !strings.HasPrefix(src, "'sha256-") {
				t.Fatalf("the policy lets %s %s in", f[0], src)
			}
		}
	}
	style := regexp.MustCompile(`(?s)<style>(.*?)</style>`).FindStringSubmatch(page)
	script := regexp.MustCompile(`(?s)<script>(.*?)</script>`).FindStringSubmatch(page)
	if style == nil || script == nil || !strings.Contains(csp, "style-src '"+cspHash(style[1])+"'") || !strings.Contains(csp, "script-src '"+cspHash(script[1])+"'") {
		t.Fatalf("the policy does not let the file's own style and script run: %q", csp)
	}
	if strings.Count(page, "<script") != 1 || strings.Count(page, "<style") != 1 {
		t.Fatal("more than one script or style")
	}
}

// Which section each kind of config goes in, and the file's name.
func TestPackKindAndName(t *testing.T) {
	cases := []struct {
		c    ConfigEntry
		p    string
		want string
	}{
		{ConfigEntry{}, "vless-reality-universal", ""},
		{ConfigEntry{Via: "name"}, "vless-reality-universal", ""},
		{ConfigEntry{Via: "domain"}, "vless-reality-universal", ""},
		{ConfigEntry{Via: "cdn"}, "vless-reality-universal", "cdn"},
		{ConfigEntry{Via: "104.16.1.1"}, "vless-reality-universal", "cdn"},
		{ConfigEntry{RelayID: 7}, "vless-reality-universal", "relay"},
		// the entry networks (entries.go): Cloudflare's tunnel and Worker for every
		// app, the networks Hiddify alone chains through; never a quick tunnel,
		// whose name changes, or Hiddify's Tor, which has no bridge
		{ConfigEntry{Via: entryVia + entryTunnel, Link: "vless://u@tunnel.example.com:443?type=ws"}, "vless-ws-tls", "cf"},
		{ConfigEntry{Via: entryVia + entryWorker, Link: "vless://u@relay.team.workers.dev:443?type=ws"}, "vless-ws-tls", "cf"},
		{ConfigEntry{Via: entryVia + entryTunnel, Link: "vless://u@fancy-words-here.trycloudflare.com:443?type=ws"}, "vless-ws-tls", "skip"},
		{ConfigEntry{Via: entryVia + entryWARP}, "vless-reality-universal", "via"},
		{ConfigEntry{Via: entryVia + entryMASQUE}, "vless-reality-universal", "via"},
		{ConfigEntry{Via: entryVia + entryPsiphon}, "vless-reality-universal", "via"},
		{ConfigEntry{Via: entryVia + entryLocal}, "vless-reality-universal", "via"},
		{ConfigEntry{Via: entryVia + entryCustom}, "vless-reality-universal", "via"},
		{ConfigEntry{Via: entryVia + entryTor}, "vless-reality-universal", "skip"},
		{ConfigEntry{}, "dnstt", "dns"},
		{ConfigEntry{}, "slipstream", "dns"},
		{ConfigEntry{}, "vaydns", "dns"},
		{ConfigEntry{}, "vless-xdns", "dns"},
		{ConfigEntry{}, "vless-xicmp", "ping"},
		{ConfigEntry{Via: "emergency", RelayID: 7}, "vless-ws-tls", "sos"}, // a relay's emergency configs, whatever their protocol
		{ConfigEntry{Via: "emergency", RelayID: 7}, "dnstt", "sos"},
	}
	for _, c := range cases {
		if got := packKind(c.c, protocol.Get(c.p)); got != c.want {
			t.Errorf("%s %+v: %q, want %q", c.p, c.c, got, c.want)
		}
	}
	day := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	for title, want := range map[string]string{
		"Dunvex":   "Dunvex-emergency-2026-12-03.html",
		"My VPN ✨": "My-VPN-emergency-2026-12-03.html",
		"سرویس من": "emergency-pack-2026-12-03.html",
		`a"b/c\d`:  "a-b-c-d-emergency-2026-12-03.html",
		"..":       "emergency-pack-2026-12-03.html",
	} {
		if got := packFileName(title, day); got != want {
			t.Errorf("%q: %q, want %q", title, got, want)
		}
	}
}

// The pack's apps are the subscription page's (apps.go), those that import a
// link: on each system the free one that opens the most of the pack's kinds
// first, never Hiddify while another opens any, then the ones that open what
// is left. Each says what it opens, each line names the ones that open it,
// and a kind with an app of its own gets that app.
func TestPackDevices(t *testing.T) {
	en := pageLang{c: "en"}
	T := packTexts(en)
	names := func(d packDevice) []string {
		var out []string
		for _, a := range d.Apps {
			out = append(out, a.Name)
		}
		return out
	}

	devices, openIn := packDevices(packNeeds{kinds: []string{"reality", "xdns", "ssh"}, slip: true}, T, en)
	if len(devices) != 3 {
		t.Fatalf("%d devices", len(devices))
	}
	for i, want := range [][]string{
		{"v2rayNG", "Hiddify", "SlipNet", "Psiphon", "Orbot"},
		{"Happ", "Hiddify", "Psiphon", "Orbot"},
		{"Happ", "Hiddify", "Psiphon", "Tor Browser"},
	} {
		if got := names(devices[i]); !slices.Equal(got, want) {
			t.Errorf("device %d: %v, want %v", i, got, want)
		}
	}
	if got := string(devices[0].Apps[1].For); got != "for the Reality (universal) and SSH lines" {
		t.Errorf("Hiddify on Android: %q", got)
	}
	if devices[1].Note == "" || devices[0].Note != "" {
		t.Error("the word on iPhone, for SlipNet's tunnels, is not on the iPhone alone")
	}
	if l := devices[0].Apps[2].Links; len(l) != 2 || l[0].URL != "https://github.com/anonvector/SlipNet/releases/latest" {
		t.Errorf("SlipNet's links: %v", l)
	}
	for kind, want := range map[string][]string{"xdns": {"v2rayNG", "Happ"}, "ssh": {"Hiddify"}, "reality": {"v2rayNG", "Hiddify", "Happ"}} {
		if got := openIn(kind); !slices.Equal(got, want) {
			t.Errorf("%s opens in %v, want %v", kind, got, want)
		}
	}
	ssh := packLineApps(packLine{link: true, kind: "ssh", ssh: true}, openIn, T, en)
	if string(ssh) != "In Hiddify: import the link or scan the QR code. "+string(T["aSshHand"]) {
		t.Errorf("the SSH line: %q", ssh)
	}
	if got := packLineApps(packLine{link: true}, openIn, T, en); got != T["aLink"] {
		t.Errorf("a line of an unknown kind: %q", got)
	}

	// a kind some apps open only from a version on says so
	_, openIn = packDevices(packNeeds{kinds: []string{"hy2gecko"}}, T, en)
	if got := openIn("hy2gecko"); !slices.Equal(got, []string{"v2rayNG", "V2Box", "Happ (from 6.2.0)"}) {
		t.Errorf("Gecko opens in %v", got)
	}

	// TrustTunnel has its own app, and no VPN app is chosen for it
	devices, openIn = packDevices(packNeeds{kinds: []string{"tt"}}, T, en)
	for i, d := range devices {
		if got := names(d); got[0] != "TrustTunnel" || len(got) != 3 {
			t.Errorf("device %d: %v", i, got)
		}
	}
	if got := packLineApps(packLine{link: true, kind: "tt"}, openIn, T, en); string(got) != "In TrustTunnel: import the link or scan the QR code." {
		t.Errorf("the TrustTunnel line: %q", got)
	}

	// lines through another network open only in Hiddify: it comes second on
	// every device, says so after the kinds it opens, and the lines it opens
	// name it
	devices, openIn = packDevices(packNeeds{kinds: []string{"reality"}, via: true}, T, en)
	for i, want := range [][]string{
		{"v2rayNG", "Hiddify", "Psiphon", "Orbot"},
		{"V2Box", "Hiddify", "Psiphon", "Orbot"},
		{"Happ", "Hiddify", "Psiphon", "Tor Browser"},
	} {
		if got := names(devices[i]); !slices.Equal(got, want) {
			t.Errorf("with lines through another network, device %d: %v, want %v", i, got, want)
		}
		if got, want := devices[i].Apps[1].For, "for the Reality (universal) lines; "+T["fHiddifyVia"]; got != want {
			t.Errorf("Hiddify on device %d: %q, want %q", i, got, want)
		}
	}
	if got := openIn("reality"); !slices.Equal(got, []string{"v2rayNG", "Hiddify", "V2Box", "Happ"}) {
		t.Errorf("Reality opens in %v", got)
	}
	// with nothing else for it to open, Hiddify is there for those lines alone
	devices, _ = packDevices(packNeeds{via: true}, T, en)
	for i, d := range devices {
		if got := names(d); got[0] != "Hiddify" || d.Apps[0].For != T["fHiddifyVia"] {
			t.Errorf("device %d: %v, Hiddify %q", i, got, d.Apps[0].For)
		}
	}

	// the app a local line goes through comes right before Psiphon where it
	// opens a port for Hiddify (never on iPhone); Orbot, Tor Browser and
	// Psiphon for Windows, which every device has, get a word instead
	for _, c := range []struct {
		port                  int
		label                 string
		android, iphone, desk []string
		worded                [3]string // the app on each device that gets the word
	}{
		{8086, "Oblivion", []string{"Hiddify", "Psiphon", "Orbot"}, []string{"Hiddify", "Psiphon", "Orbot"}, []string{"Hiddify", "Oblivion Desktop", "Psiphon", "Tor Browser"}, [3]string{"", "", "Oblivion Desktop"}},
		{9909, "Geph", []string{"Hiddify", "Geph", "Psiphon", "Orbot"}, []string{"Hiddify", "Psiphon", "Orbot"}, []string{"Hiddify", "Geph", "Psiphon", "Tor Browser"}, [3]string{"Geph", "", "Geph"}},
		{9050, "Orbot", []string{"Hiddify", "Psiphon", "Orbot"}, []string{"Hiddify", "Psiphon", "Orbot"}, []string{"Hiddify", "Psiphon", "Tor Browser"}, [3]string{"Orbot", "", ""}},
		{9150, "Tor Browser", []string{"Hiddify", "Psiphon", "Orbot"}, []string{"Hiddify", "Psiphon", "Orbot"}, []string{"Hiddify", "Psiphon", "Tor Browser"}, [3]string{"", "", "Tor Browser"}},
		{1080, "Psiphon PC", []string{"Hiddify", "Psiphon", "Orbot"}, []string{"Hiddify", "Psiphon", "Orbot"}, []string{"Hiddify", "Psiphon", "Tor Browser"}, [3]string{"", "", "Psiphon"}},
		{1080, "SOCKS", []string{"Hiddify", "Psiphon", "Orbot"}, []string{"Hiddify", "Psiphon", "Orbot"}, []string{"Hiddify", "Psiphon", "Tor Browser"}, [3]string{"", "", ""}},
	} {
		devices, _ = packDevices(packNeeds{via: true, local: c.port, label: c.label}, T, en)
		word := string(packFill(T["fLocal"], en, "", 0, c.label))
		for i, want := range [][]string{c.android, c.iphone, c.desk} {
			if got := names(devices[i]); !slices.Equal(got, want) {
				t.Errorf("port %d, device %d: %v, want %v", c.port, i, got, want)
			}
			for _, a := range devices[i].Apps {
				if has := strings.Contains(string(a.For), word); has != (a.Name == c.worded[i]) {
					t.Errorf("port %d, device %d: %s says %q", c.port, i, a.Name, a.For)
				}
			}
		}
	}

	// in Persian, the names are joined as a Persian sentence joins them
	if got := packList(pageLang{}, []string{"v2rayNG", "Happ", "Hiddify"}, true); got != "v2rayNG، Happ یا Hiddify" {
		t.Errorf("Persian list: %q", got)
	}
}

// The pack's Persian texts use Persian letters (ی, ک), and every text has
// both languages.
func TestPackTexts(t *testing.T) {
	for k, v := range packText {
		if v[0] == "" || v[1] == "" {
			t.Errorf("%s: a language is missing", k)
		}
		if strings.ContainsAny(v[0], "يك") {
			t.Errorf("%s: Arabic ي or ك", k)
		}
	}
	for _, k := range []string{"emTitle", "emBody", "emGet", "emKey"} {
		if v := pageText[k]; v[0] == "" || v[1] == "" || strings.ContainsAny(v[0], "يك") {
			t.Errorf("page text %s: %q", k, v)
		}
	}

	// every text the page and the code ask for is there
	src, err := os.ReadFile("emergency.go")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{}
	for _, m := range regexp.MustCompile(`\.T\.(\w+)`).FindAllStringSubmatch(packHTML, -1) {
		want[m[1]] = true
	}
	for _, m := range regexp.MustCompile(`T\["(\w+)"\]`).FindAllStringSubmatch(string(src), -1) {
		want[m[1]] = true
	}
	for _, kind := range packOrder {
		if kind == "" {
			kind = "day"
		}
		for _, p := range []string{"k_", "g_", "w_", "sp_", "d_"} {
			want[p+kind] = true
		}
	}
	for _, port := range []int{8086, 9150, 9050, 9909, 1080} { // a local line's setup text, by its port
		for _, label := range []string{"Psiphon", "SOCKS"} {
			_, setup := packLocal(port, label)
			want[setup] = true
		}
	}
	for i := 1; i <= 8; i++ {
		want[fmt.Sprintf("q%d", i)], want[fmt.Sprintf("a%d", i)] = true, true
		if i <= 5 {
			want[fmt.Sprintf("r%dT", i)], want[fmt.Sprintf("rule%d", i)] = true, true
		}
	}
	for _, k := range []string{"rule2sos", "rClockT", "ruleClock", "prepToc", "useToc", "routesToc", "toolsToc", "faqToc", "privToc", "pInT", "pIn", "pOffT", "pOff", "pDelT", "keyDelete"} {
		want[k] = true
	}
	for k := range want {
		if _, ok := packText[k]; !ok {
			t.Errorf("no text %q", k)
		}
	}

	// a text that names a line, an app or a port names it in both languages
	for k, v := range packText {
		for _, slot := range []string{"{label}", "{app}", "{port}"} {
			if strings.Contains(v[0], slot) != strings.Contains(v[1], slot) {
				t.Errorf("%s: %s in one language only", k, slot)
			}
		}
	}
}

// The entry networks in the pack: the lines through Cloudflare's tunnel and
// Worker, which every app opens, in a group of their own; one line for each
// network Hiddify alone chains through, with what its app needs; none of a
// quick tunnel, whose name changes when the server restarts, or of Hiddify's
// Tor, which has no bridge; and no word of any of it when they are off.
func TestPackEntryNetworks(t *testing.T) {
	list, install := torExitList, installCloudflared
	torExitList = ""
	installCloudflared = func(string) error { return errors.New("no downloads in tests") }
	defer func() { torExitList, installCloudflared = list, install }()

	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	st.SetSetting("host", "203.0.113.7")
	st.SetSetting("domain", "vpn.example.com")
	// a certificate of the owner's own: the Worker reaches the server by name
	cert, key := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	os.WriteFile(cert, []byte("cert"), 0o600)
	os.WriteFile(key, []byte("key"), 0o600)
	st.SetSetting("cert_file", cert)
	st.SetSetting("key_file", key)
	st.SetSetting("cert_mode", "manual")
	srv := &Server{Home: dir, Version: "test", St: st, Sys: sysinfo.NewOfflineSampler()}
	srv.Mgr = engine.NewManager(st, filepath.Join(dir, "bin"), filepath.Join(dir, "run"), func() protocol.Env { return srv.Env() })
	domains.Save(st, domains.List{Domains: []domains.Domain{{Name: "vpn.example.com", Role: domains.Direct, Configs: true}, {Name: "cdn.example.net", Role: domains.CDN, Configs: true}}})
	var universal *store.Inbound // the one straight line Hiddify can chain: Reality on sing-box
	for _, in := range []struct {
		preset string
		port   int
		params map[string]any
	}{
		{"vless-reality-vision", 443, nil},
		{"vless-reality-universal", 2053, nil},
		{"vless-ws-tls", 2087, map[string]any{"path": "/ws"}},
		{"vless-grpc-tls", 2083, map[string]any{"serviceName": "tun"}},
		{"vless-xhttp-tls", 2096, map[string]any{"path": "/xh"}},
	} {
		p := protocol.Get(in.preset)
		x := &store.Inbound{Preset: in.preset, Port: in.port, Enabled: true, Params: protocol.Defaults(p, in.params, "vpn.example.com")}
		if err := st.CreateInbound(x); err != nil {
			t.Fatal(in.preset, err)
		}
		if in.preset == "vless-reality-universal" {
			universal = x
		}
	}
	sara := &store.User{Name: "sara", UUID: util.UUID(), Password: util.RandomString(16), SubToken: "sara-token-0123456789", Enabled: true, ResetPeriod: "none"}
	if err := st.CreateUser(sara); err != nil {
		t.Fatal(err)
	}
	// what Dunvex made at Cloudflare: a named tunnel, and a Worker on workers.dev
	srv.saveEdgeMade(edgeMade{Tunnel: "tun-1", Host: "tunnel.example.com", Worker: "dvx-relay", WHost: "dvx-relay.team.workers.dev", WOrigin: "vpn.example.com"})
	setNets := func(nets map[string]entryNet) {
		b, _ := json.Marshal(nets)
		st.SetSetting(entriesKey, string(b))
	}
	nets := map[string]entryNet{
		entryWARP: {On: true}, entryMASQUE: {On: true}, entryPsiphon: {On: true}, entryTor: {On: true},
		entryLocal:  {On: true, Kind: "socks", Port: 9050},
		entryCustom: {On: true, Link: "socks://proxy.example.net:1080", Label: "Office"},
		entryTunnel: {On: true, Mode: tunnelNamed, Host: "tunnel.example.com"},
		entryWorker: {On: true},
	}
	setNets(nets)

	pack := func(en bool) string {
		t.Helper()
		lang := "fa"
		if en {
			lang = "en"
		}
		_, page, ok := srv.EmergencyPack(sara, lang)
		if !ok {
			t.Fatal("no pack")
		}
		packOffline(t, string(page))
		for _, slot := range []string{"{label}", "{app}", "{port}"} {
			if strings.Contains(string(page), slot) {
				t.Fatalf("an unfilled %s", slot)
			}
		}
		return string(page)
	}
	group := func(page, id string) string { // one group of part 3
		return regexp.MustCompile(`(?s)<section class="grp" id="` + id + `".*?</section>`).FindString(page)
	}
	links := func(page string) string { // every line's link
		var out []string
		for _, m := range regexp.MustCompile(`(?s)<textarea[^>]*>(.*?)</textarea>`).FindAllStringSubmatch(page, -1) {
			out = append(out, html.UnescapeString(m[1]))
		}
		return strings.Join(out, "\n")
	}
	T := packTextsFor(pageLang{c: "en"}, nil)
	has := func(page string, keys ...string) {
		t.Helper()
		for _, k := range keys {
			if !strings.Contains(page, string(T[k])) {
				t.Errorf("no %s", k)
			}
		}
	}
	order := func(where string, parts ...string) { // each once, in this order
		t.Helper()
		at := -1
		for _, p := range parts {
			i := strings.Index(where, p)
			if i < 0 || strings.Count(where, p) != 1 || i < at {
				t.Errorf("%q: %d times, or out of order in %v", p, strings.Count(where, p), parts)
				return
			}
			at = i
		}
	}
	all := ""
	for _, c := range srv.configsFor(sara) {
		all += c.Link + "\n"
	}
	if strings.Count(all, "@tunnel.example.com:") != 3 || !strings.Contains(all, "tor://") {
		t.Fatalf("the user's own configs lack what the pack leaves out:\n%s", all)
	}

	en := pack(true)
	cf, via, cdn := group(en, "g-cf"), group(en, "g-via"), group(en, "g-cdn")

	// Cloudflare: two lines through the tunnel, then the Worker's, plain links
	// that name the listed apps of their kind, as every link does
	named := regexp.MustCompile(`<p class="apps">In [^<]+: import the link or scan the QR code\.</p>`)
	if n := strings.Count(cf, `<details class="ln">`); n != 3 || len(named.FindAllString(cf, -1)) != 3 || strings.Contains(cf, string(T["aLink"])) ||
		strings.Contains(cf, "Only in Hiddify") || strings.Contains(cf, "-&gt;") {
		t.Errorf("the Cloudflare group: %d lines\n%s", n, cf)
	}
	if i, j := strings.LastIndex(cf, "@tunnel.example.com:"), strings.Index(cf, "@dvx-relay.team.workers.dev:"); i < 0 || j < i {
		t.Errorf("the Worker's line is not after the tunnel's two")
	}
	// another network: one line each, Hiddify only, with what each needs
	if n := strings.Count(via, `<details class="ln">`); n != 5 || strings.Count(via, "-&gt;") != 10 { // in the copy field and in print
		t.Errorf("the other-network group: %d lines\n%s", n, via)
	}
	order(via, "· WARP</bdi>", "· WARP MASQUE</bdi>", "· Psiphon</bdi>", "· Orbot</bdi>", "· Office</bdi>")
	// each on the best protocol Hiddify opens: the universal Reality, never the one on Xray, which it cannot reach
	if strings.Contains(via, "Vision · ") || !strings.Contains(via, "Vision (universal) · ") {
		t.Errorf("the other-network lines are not on a protocol Hiddify opens:\n%s", via)
	}
	if !strings.Contains(via, string(T["t_via"])) || strings.Count(via, string(T["aVia"])) != 3 || strings.Count(via, string(T["aViaMasque"])) != 1 ||
		!strings.Contains(via, string(T["lCustom"])) {
		t.Error("the other-network lines do not say only Hiddify opens them")
	}
	if !strings.Contains(via, "where <bdi>Orbot</bdi> is on and listening on port 9050") || !strings.Contains(via, "Power User Mode") {
		t.Errorf("the Orbot line does not say how to set Orbot up:\n%s", via)
	}
	// none of Tor, whose line Hiddify cannot open in Iran; the CDN keeps its own
	if l := links(en); strings.Contains(l, "tor://") || strings.Contains(l, "· Tor") || strings.Count(l, " -> ") != 5 {
		t.Errorf("the lines:\n%s", l)
	}
	if !strings.Contains(cdn, "@cdn.example.net:") || strings.Contains(cdn, "-&gt;") || strings.Contains(cdn, "tunnel.example.com") || strings.Contains(cdn, "workers.dev") {
		t.Errorf("the CDN group:\n%s", cdn)
	}
	// part 1 and the questions say what to do now
	has(en, "readyVia", "readySub", "fHiddifyVia", "q7", "a7", "q8", "a8", "a6via")
	l := pageLang{c: "en"}
	for _, want := range []template.HTML{packFill(T["readyLocal"], l, "", 0, "Orbot"), packFill(T["a6local"], l, "", 0, "Orbot")} {
		if !strings.Contains(en, string(want)) {
			t.Errorf("no %q", want)
		}
	}
	if n := strings.Count(en, string(packFill(T["fLocal"], l, "", 0, "Orbot"))); n != 1 { // Orbot on Android; on iPhone no app opens a port
		t.Errorf("Orbot is marked for the local line %d times", n)
	}
	if strings.Count(en, string(T["fHiddifyVia"])) != 3 {
		t.Error("Hiddify is not on every device for the Hiddify-only lines")
	}
	order(en, `id="g-day"`, `id="g-cdn"`, `id="g-cf"`, `id="g-via"`)

	// in Persian, with Persian letters and digits
	fa := pack(false)
	if strings.ContainsAny(fa, "يك") || !strings.Contains(fa, "فقط Hiddify") || !strings.Contains(fa, "۹۰۵۰") || !strings.Contains(fa, "کلادفلر") {
		t.Error("the Persian pack's entry lines")
	}

	// a quick tunnel's name changes at every start: the pack leaves it out
	nets[entryTunnel] = entryNet{On: true, Mode: tunnelQuick}
	setNets(nets)
	srv.edge.mu.Lock()
	srv.edge.quick = "fancy-words-here.trycloudflare.com"
	srv.edge.mu.Unlock()
	all = ""
	for _, c := range srv.configsFor(sara) {
		all += c.Link + "\n"
	}
	if !strings.Contains(all, "@fancy-words-here.trycloudflare.com:") {
		t.Fatalf("no quick tunnel line to leave out:\n%s", all)
	}
	en = pack(true)
	if l := links(en); strings.Contains(l, "trycloudflare.com") || strings.Count(group(en, "g-cf"), `<details class="ln">`) != 1 {
		t.Errorf("the quick tunnel's line is in the pack:\n%s", l)
	}
	has(en, "q8", "a8")

	// no straight line Hiddify can chain (Reality on Xray alone): no Hiddify-only line, and not a word of them
	universal.Enabled = false
	if err := st.UpdateInbound(universal); err != nil {
		t.Fatal(err)
	}
	en = pack(true)
	if group(en, "g-via") != "" || strings.Contains(links(en), " -> ") || group(en, "g-cf") == "" {
		t.Errorf("Hiddify-only lines with nothing Hiddify can chain:\n%s", links(en))
	}
	for _, k := range []string{"readyVia", "readySub", "fHiddifyVia", "q7", "a6via", "a6via1"} {
		if strings.Contains(en, string(T[k])) {
			t.Errorf("%s with nothing Hiddify can chain", k)
		}
	}

	// off: not a word of them
	setNets(map[string]entryNet{})
	en = pack(true)
	if group(en, "g-cf") != "" || group(en, "g-via") != "" || strings.Contains(links(en), " -> ") {
		t.Error("entry lines with every network off")
	}
	for _, k := range []string{"readyVia", "readySub", "fHiddifyVia", "q7", "q8", "a6via", "a6via1"} {
		if strings.Contains(en, string(T[k])) {
			t.Errorf("%s with every network off", k)
		}
	}
	if !strings.Contains(group(en, "g-cdn"), "@cdn.example.net:") || !strings.Contains(en, string(T["notIn"])) {
		t.Error("the pack without entry networks")
	}
}
