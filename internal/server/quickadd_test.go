package server

import (
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
)

// The Protocols page lists every protocol, and a tick adds one as it is: the
// server says whether it has its own domain (the CDN protocols need it), picks
// a free port, and refuses a DNS tunnel without its tunnel domain.
func TestQuickAdd(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	hash, _ := HashPassword("owner-pass-1")
	st.UpsertAdmin("boss", hash)
	srv := &Server{Home: dir, Version: "test", St: st, Sys: sysinfo.NewOfflineSampler()}
	srv.Mgr = engine.NewManager(st, filepath.Join(dir, "bin"), filepath.Join(dir, "run"), func() protocol.Env { return srv.Env() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	owner := newClient(t, ts.URL)
	if code, _ := owner.do("POST", "/login", map[string]string{"username": "boss", "password": "owner-pass-1"}); code != 200 {
		t.Fatal("login")
	}
	ready := func() bool {
		code, out := owner.do("GET", "/presets/ready", nil)
		if code != 200 {
			t.Fatalf("ready: %d %v", code, out)
		}
		return out["domain"] == true
	}

	if ready() {
		t.Error("a server without a domain says it has one")
	}
	if code, out := owner.do("POST", "/inbounds", map[string]any{"preset": "vless-ws-tls"}); code != 400 || !strings.Contains(fmt.Sprint(out["error"]), "needs a domain") {
		t.Errorf("a CDN protocol without a domain: %d %v", code, out)
	}
	code, out := owner.do("POST", "/inbounds", map[string]any{"preset": "trojan-reality"})
	if code != 200 {
		t.Fatalf("a tick on Trojan Reality: %d %v", code, out)
	}
	if port, _ := out["inbound"].(map[string]any)["port"].(float64); port <= 0 {
		t.Errorf("no port picked: %v", out["inbound"])
	}
	if code, out := owner.do("POST", "/inbounds", map[string]any{"preset": "dnstt"}); code != 400 || !strings.Contains(fmt.Sprint(out["error"]), "Tunnel domain is needed") {
		t.Errorf("a DNS tunnel without its tunnel domain: %d %v", code, out)
	}
	if list, _ := st.Inbounds(); len(list) != 1 {
		t.Errorf("%d protocols stored, want only Trojan Reality", len(list))
	}

	st.SetSetting("domain", "vpn.example.com")
	if !ready() {
		t.Error("the server's domain is not seen")
	}
}
