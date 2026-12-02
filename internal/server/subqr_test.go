package server

import (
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

// The page carries no line's QR code; each comes from the qr address by the
// hash of its link when its card is opened, and only while the subscription
// is on.
func TestSubscriptionQRByKey(t *testing.T) {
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

	priv, pub := util.WireGuardKeys()
	sara := &store.User{Name: "sara", UUID: util.UUID(), Password: util.RandomString(16), SubToken: "sara-token-0123456789",
		Enabled: true, ResetPeriod: "none", WGPrivate: priv, WGPublic: pub, WGIndex: 2}
	st.CreateUser(sara)
	for _, id := range []string{"amneziawg", "vless-reality-vision"} {
		p := protocol.Get(id)
		st.CreateInbound(&store.Inbound{Preset: id, Port: p.DefaultPort, Enabled: true, Params: protocol.Defaults(p, nil, "")})
	}

	get := func(path string, hdr ...string) (int, http.Header, string) {
		req, _ := http.NewRequest("GET", ts.URL+path, nil)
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

	_, _, page := get("/sub/sara-token-0123456789", "Accept", "text/html", "User-Agent", "Mozilla/5.0")
	keys := regexp.MustCompile(`data-qr="([0-9a-f]{8})"`).FindAllStringSubmatch(page, -1)
	if len(keys) != 2 {
		t.Fatalf("want a QR key on each of the 2 lines, got %d", len(keys))
	}
	// the subscription link's own code is the only one drawn into the page
	if n := strings.Count(page, `viewBox="-2 -2 `); n != 1 {
		t.Fatalf("the page carries %d QR codes, want only the subscription's", n)
	}

	for _, k := range keys {
		code, h, svg := get("/sub/sara-token-0123456789/qr?h=" + k[1])
		if code != 200 || h.Get("Content-Type") != "image/svg+xml" || !strings.HasPrefix(svg, "<svg") || !strings.Contains(svg, `viewBox="-2 -2 `) {
			t.Fatalf("qr %s: %d %q %.60s", k[1], code, h.Get("Content-Type"), svg)
		}
		if h.Get("Cache-Control") != "no-store" {
			t.Errorf("qr %s may be cached: %q", k[1], h.Get("Cache-Control"))
		}
	}
	for _, bad := range []string{"", "?h=00000000", "?h=abc", "?h=" + keys[0][1] + "0"} {
		if code, _, _ := get("/sub/sara-token-0123456789/qr" + bad); code != 404 {
			t.Errorf("qr%s: %d, want 404", bad, code)
		}
	}
	if code, _, _ := get("/sub/not-a-token-012345/qr?h=" + keys[0][1]); code == 200 {
		t.Error("a QR code for an unknown token")
	}

	// a subscription that is switched off shows no lines, and gives no codes
	sara.Enabled = false
	st.UpdateUser(sara)
	if code, _, _ := get("/sub/sara-token-0123456789/qr?h=" + keys[0][1]); code != 404 {
		t.Errorf("a switched-off subscription gave a QR code: %d", code)
	}
}
