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

	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
	"github.com/pedramrj/dunvex/internal/util"
)

// The page carries no line's QR code; a card that is opened posts the text it
// shows to the qr address and gets that text's code, and only while the
// subscription is on.
func TestSubscriptionQROnDemand(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	srv := &Server{Home: dir, Version: "test", St: st, Sys: sysinfo.NewOfflineSampler()}
	srv.Mgr = engine.NewManager(st, dir, filepath.Join(dir, "run"), func() protocol.Env { return protocol.Env{Host: "203.0.113.10"} })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	priv, pub := util.WireGuardKeys()
	sara := &store.User{Name: "sara", UUID: util.UUID(), Password: util.RandomString(16), SubToken: "sara-token-0123456789",
		Enabled: true, ResetPeriod: "none", WGPrivate: priv, WGPublic: pub, WGIndex: 2}
	st.CreateUser(sara)
	for _, id := range []string{"amneziawg", "vless-reality-vision"} {
		p := protocol.Get(id)
		st.CreateInbound(&store.Inbound{Preset: id, Port: p.DefaultPort, Enabled: true, Params: protocol.Defaults(p, nil, "")})
	}

	do := func(method, path, body string, hdr ...string) (int, http.Header, string) {
		req, _ := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
		for i := 0; i+1 < len(hdr); i += 2 {
			req.Header.Set(hdr[i], hdr[i+1])
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, res.Header, string(b)
	}
	const qr = "/sub/sara-token-0123456789/qr"

	_, _, page := do("GET", "/sub/sara-token-0123456789", "", "Accept", "text/html", "User-Agent", "Mozilla/5.0")
	if n := strings.Count(page, `<div class="qr" data-qr></div>`); n != 2 {
		t.Fatalf("want an empty QR place on each of the 2 lines, got %d", n)
	}
	// the subscription link's own code is the only one drawn into the page
	if n := strings.Count(page, `viewBox="-2 -2 `); n != 1 {
		t.Fatalf("the page carries %d QR codes, want only the subscription's", n)
	}

	// what each card shows: a link in an input, a .conf file in a textarea
	var texts []string
	for _, m := range regexp.MustCompile(`<input class="copy" id="c\d+" readonly value="([^"]*)"`).FindAllStringSubmatch(page, -1) {
		texts = append(texts, html.UnescapeString(m[1]))
	}
	for _, m := range regexp.MustCompile(`(?s)<textarea class="copy" id="c\d+" readonly rows="7">(.*?)</textarea>`).FindAllStringSubmatch(page, -1) {
		texts = append(texts, html.UnescapeString(m[1]))
	}
	if len(texts) != 2 || !strings.HasPrefix(texts[0], "vless://") || !strings.HasPrefix(texts[1], "[Interface]") {
		t.Fatalf("the cards' texts: %d %q", len(texts), texts)
	}
	for _, text := range texts {
		code, h, svg := do("POST", qr, text, "Content-Type", "text/plain;charset=utf-8")
		if code != 200 || h.Get("Content-Type") != "image/svg+xml" || svg != QRSVG(text) || !strings.Contains(svg, `viewBox="-2 -2 `) {
			t.Fatalf("qr of %.20q: %d %q %.60s", text, code, h.Get("Content-Type"), svg)
		}
		if h.Get("Cache-Control") != "no-store" {
			t.Errorf("a code may be cached: %q", h.Get("Cache-Control"))
		}
	}

	// asked the wrong way
	if code, _, _ := do("GET", qr, ""); code != 405 {
		t.Errorf("GET: %d, want 405", code)
	}
	if code, _, _ := do("POST", qr, ""); code != 400 {
		t.Errorf("no text: %d, want 400", code)
	}
	if code, _, _ := do("POST", qr, strings.Repeat("x", qrMax+1)); code != 400 {
		t.Errorf("too long: %d, want 400", code)
	}
	if code, _, _ := do("POST", "/sub/not-a-token-012345/qr", texts[0]); code == 200 {
		t.Error("a QR code for an unknown token")
	}

	// a subscription that is switched off shows no lines, and gives no codes
	sara.Enabled = false
	st.UpdateUser(sara)
	if code, _, _ := do("POST", qr, texts[0]); code != 404 {
		t.Errorf("a switched-off subscription gave a QR code: %d", code)
	}
}
