package server

import (
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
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

	// nothing in the file makes a request: no resource to load, and a policy
	// that forbids any, letting only its own style and script run
	for _, bad := range []string{"src=", "srcset", "<link", "url(", "@import", "<img", "<image", "<use", "<iframe", "<object", "<embed", "<base", "<form", "refresh"} {
		if strings.Contains(body, bad) {
			t.Fatalf("the pack holds %q", bad)
		}
	}
	m := regexp.MustCompile(`<meta http-equiv="Content-Security-Policy" content="([^"]*)">`).FindStringSubmatch(body)
	if m == nil {
		t.Fatal("no content security policy")
	}
	csp := html.UnescapeString(m[1])
	if !strings.HasPrefix(csp, "default-src 'none';") {
		t.Fatalf("policy %q", csp)
	}
	style := regexp.MustCompile(`(?s)<style>(.*?)</style>`).FindStringSubmatch(body)
	script := regexp.MustCompile(`(?s)<script>(.*?)</script>`).FindStringSubmatch(body)
	if style == nil || script == nil || !strings.Contains(csp, "style-src '"+cspHash(style[1])+"'") || !strings.Contains(csp, "script-src '"+cspHash(script[1])+"'") {
		t.Fatalf("the policy does not let the file's own style and script run: %q", csp)
	}
	if strings.Count(body, "<script") != 1 || strings.Count(body, "<style") != 1 {
		t.Fatal("more than one script or style")
	}

	// the routes, in the order to try them: everyday lines, then the DNS tunnels
	day, dns := strings.Index(body, ">خط‌های روزمره<span"), strings.Index(body, ">تونل‌های DNS<span")
	if day < 0 || dns < 0 || day > dns {
		t.Fatalf("sections: everyday at %d, DNS at %d", day, dns)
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

	// in English when asked, and the user page offers it in the page's language
	_, en := packGet(t, ts, path+"/emergency?lang=en")
	if !strings.Contains(en, `<html lang="en" dir="ltr">`) || !strings.Contains(en, "Emergency pack") {
		t.Fatal("no English pack")
	}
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
}
