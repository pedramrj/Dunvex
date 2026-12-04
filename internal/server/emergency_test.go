package server

import (
	"encoding/base64"
	"fmt"
	"html"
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

	"github.com/pedramrj/dunvex/internal/engine"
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
	srv := &Server{Home: dir, Version: "test", St: st, Sys: sysinfo.NewSampler()}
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
	if strings.Contains(body, string(packTexts(pageLang{})["noRoutes"])) {
		t.Fatal("says there are no shutdown routes, with two")
	}
	for _, want := range []string{"SlipNet", "v2rayNG", "Psiphon", "@GetBridgesBot", "get@psiphon3.com"} {
		if !strings.Contains(body, want) {
			t.Fatalf("the pack does not mention %s", want)
		}
	}
	// each link names the apps of part 1 that open it (apps.go): here the
	// Reality and XDNS lines open in v2rayNG (Android) and Happ (iPhone and
	// computers), and no line needs Hiddify
	if strings.Count(body, "در v2rayNG یا Happ: ") != 2 || strings.Contains(body, "Hiddify") {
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
	if name, file, ok := srv.EmergencyPack(sara, false); !ok || !strings.HasSuffix(name, ".html") || !strings.Contains(string(file), "slipnet://") {
		t.Fatalf("the bot's pack: %q %v", name, ok)
	}

	// without shutdown routes, it says so plainly
	dnstt.Enabled, xdns.Enabled = false, false
	st.UpdateInbound(dnstt)
	st.UpdateInbound(xdns)
	if _, body := packGet(t, ts, path+"/emergency"); !strings.Contains(body, string(packTexts(pageLang{})["noRoutes"])) {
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
	if _, _, ok := srv.EmergencyPack(omid, false); ok {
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
		{ConfigEntry{Via: entryVia + entryWARP}, "vless-reality-universal", "skip"},
		{ConfigEntry{Via: entryVia + entryTunnel}, "vless-reality-universal", "skip"},
		{ConfigEntry{}, "dnstt", "dns"},
		{ConfigEntry{}, "slipstream", "dns"},
		{ConfigEntry{}, "vaydns", "dns"},
		{ConfigEntry{}, "vless-xdns", "dns"},
		{ConfigEntry{}, "vless-xicmp", "ping"},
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
	en := pageLang{en: true}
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
	for _, kind := range []string{"day", "relay", "cdn", "dns", "ping"} {
		for _, p := range []string{"k_", "g_", "w_", "sp_", "d_"} {
			want[p+kind] = true
		}
	}
	for i := 1; i <= 6; i++ {
		want[fmt.Sprintf("q%d", i)], want[fmt.Sprintf("a%d", i)] = true, true
		if i <= 5 {
			want[fmt.Sprintf("r%dT", i)], want[fmt.Sprintf("rule%d", i)] = true, true
		}
	}
	for _, k := range []string{"prepToc", "useToc", "routesToc", "toolsToc", "faqToc", "privToc", "pInT", "pIn", "pOffT", "pOff", "pDelT", "keyDelete"} {
		want[k] = true
	}
	for k := range want {
		if _, ok := packText[k]; !ok {
			t.Errorf("no text %q", k)
		}
	}
}
