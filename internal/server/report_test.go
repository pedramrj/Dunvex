package server

import (
	"encoding/json"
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

// A report to the makers of Dunvex is public. The diagnostics the panel fills
// it with carry versions, the system, the cores and the protocols by their
// catalog id, and never the server's domain, a port, a remark or a name. Only
// the server's own admins see more than the version.
func TestDiagnostics(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	hash, _ := HashPassword("owner-pass-1")
	st.UpsertAdmin("boss", hash)
	rhash, _ := HashPassword("seller-pass-1")
	st.CreateAdmin(&store.Admin{Username: "seller", PasswordHash: rhash, Role: store.RoleReseller, Enabled: true, MaxUsers: 10})
	shash, _ := HashPassword("helper-pass-1")
	st.CreateAdmin(&store.Admin{Username: "helper", PasswordHash: shash, Role: store.RoleSupport, Enabled: true})
	srv := &Server{Home: dir, Version: "test", St: st, Sys: sysinfo.NewOfflineSampler()}
	srv.Mgr = engine.NewManager(st, filepath.Join(dir, "bin"), filepath.Join(dir, "run"), func() protocol.Env { return srv.Env() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	owner, seller, helper := newClient(t, ts.URL), newClient(t, ts.URL), newClient(t, ts.URL)
	for _, x := range []struct {
		c          *client
		name, pass string
	}{{owner, "boss", "owner-pass-1"}, {seller, "seller", "seller-pass-1"}, {helper, "helper", "helper-pass-1"}} {
		if code, out := x.c.do("POST", "/login", map[string]string{"username": x.name, "password": x.pass}); code != 200 {
			t.Fatalf("login %s: %d %v", x.name, code, out)
		}
	}

	st.SetSetting("domain", "vpn.example.com")
	if code, out := owner.do("POST", "/inbounds", map[string]any{"preset": "trojan-reality", "port": 47913, "remark": "family-plan"}); code != 200 {
		t.Fatalf("add a protocol: %d %v", code, out)
	}

	code, out := owner.do("GET", "/diagnostics", nil)
	if code != 200 || out["full"] != true || out["version"] != "test" {
		t.Fatalf("the owner's diagnostics: %d %v", code, out)
	}
	raw, _ := json.Marshal(out)
	body := string(raw)
	if !strings.Contains(body, `"trojan-reality"`) {
		t.Errorf("the protocol is not listed by its id: %s", body)
	}
	if out["go"] == nil || out["arch"] == nil || out["database"] == nil {
		t.Errorf("the system is missing: %s", body)
	}
	for _, secret := range []string{"vpn.example.com", "47913", "family-plan", "boss", "seller", "helper"} {
		if strings.Contains(body, secret) {
			t.Errorf("the diagnostics give away %q: %s", secret, body)
		}
	}

	// a reseller and a team role reach it too, and see the version alone
	for name, c := range map[string]*client{"reseller": seller, "support": helper} {
		code, out := c.do("GET", "/diagnostics", nil)
		if code != 200 || out["full"] != false || out["version"] != "test" || out["protocols"] != nil || out["cores"] != nil || out["os"] != nil {
			t.Errorf("a %s's diagnostics: %d %v", name, code, out)
		}
	}
}
