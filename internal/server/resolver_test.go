package server

import (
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

// A DNS tunnel takes a resolver the owner types in, kept the way the links
// use it; one the links cannot use is refused when added or changed.
func TestOwnResolver(t *testing.T) {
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
	stored := func(id int64) string {
		in, err := st.InboundByID(id)
		if err != nil {
			t.Fatal(err)
		}
		return in.Str("resolver")
	}

	code, out := owner.do("POST", "/inbounds", map[string]any{"preset": "dnstt",
		"params": map[string]any{"xdnsDomain": "t.example.com", "resolver": " udp://185.51.200.2:53 "}})
	if code != 200 {
		t.Fatalf("dnstt with an Iranian resolver: %d %v", code, out)
	}
	id := int64(out["inbound"].(map[string]any)["id"].(float64))
	if r := stored(id); r != "185.51.200.2" {
		t.Errorf("stored as %q", r)
	}
	if code, out = owner.do("POST", "/inbounds", map[string]any{"preset": "dnstt",
		"params": map[string]any{"xdnsDomain": "u.example.com", "resolver": "https://dns.google/dns-query"}}); code != 400 || !strings.Contains(out["error"].(string), "DNS resolver") {
		t.Errorf("DoH: %d %v", code, out)
	}
	if n, _ := st.Inbounds(); len(n) != 1 {
		t.Errorf("a refused tunnel was saved: %d", len(n))
	}

	// changed: on its own port, then an IPv6 one SlipNet cannot carry
	if code, out = owner.do("PUT", "/inbounds/"+itoa(id), map[string]any{"params": map[string]any{"resolver": "DNS.Example.IR:5353"}}); code != 200 || stored(id) != "dns.example.ir:5353" {
		t.Errorf("a name and a port: %d %v / %q", code, out, stored(id))
	}
	if code, out = owner.do("PUT", "/inbounds/"+itoa(id), map[string]any{"params": map[string]any{"resolver": "2001:4860:4860::8888"}}); code != 400 || !strings.Contains(out["error"].(string), "IPv6") {
		t.Errorf("IPv6 for SlipNet: %d %v", code, out)
	}
	if r := stored(id); r != "dns.example.ir:5353" {
		t.Errorf("a refused change was saved: %q", r)
	}
}
