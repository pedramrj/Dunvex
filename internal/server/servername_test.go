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

// The owner can name this server as a node is named; the name shows wherever
// the server is shown, and an empty name gives the host name back.
func TestRenameThisServer(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	hash, _ := HashPassword("owner-pass-1")
	st.UpsertAdmin("boss", hash)
	ahash, _ := HashPassword("admin-pass-1")
	st.CreateAdmin(&store.Admin{Username: "helper", PasswordHash: ahash, Role: store.RoleAdmin, Enabled: true})
	srv := &Server{Home: dir, Version: "test", St: st, Sys: &sysinfo.Sampler{}}
	srv.Mgr = engine.NewManager(st, filepath.Join(dir, "bin"), filepath.Join(dir, "run"), func() protocol.Env { return srv.Env() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	owner, helper := newClient(t, ts.URL), newClient(t, ts.URL)
	if code, _ := owner.do("POST", "/login", map[string]string{"username": "boss", "password": "owner-pass-1"}); code != 200 {
		t.Fatal("owner login")
	}
	if code, _ := helper.do("POST", "/login", map[string]string{"username": "helper", "password": "admin-pass-1"}); code != 200 {
		t.Fatal("admin login")
	}

	if code, out := owner.do("GET", "/overview", nil); code != 200 || out["serverName"] != "" {
		t.Fatalf("no name yet: %d %v", code, out["serverName"])
	}
	if code, _ := helper.do("PUT", "/server/name", map[string]string{"name": "Hetzner"}); code != 403 {
		t.Fatalf("only the owner names servers, as with nodes: %d", code)
	}
	for _, bad := range []string{strings.Repeat("x", 33), "bad\nname"} {
		if code, _ := owner.do("PUT", "/server/name", map[string]string{"name": bad}); code != 400 {
			t.Fatalf("%q should be refused: %d", bad, code)
		}
	}
	if code, out := owner.do("PUT", "/server/name", map[string]string{"name": "  هتزنر Main  "}); code != 200 || out["name"] != "هتزنر Main" {
		t.Fatalf("rename: %d %v", code, out)
	}
	if _, out := owner.do("GET", "/overview", nil); out["serverName"] != "هتزنر Main" {
		t.Fatalf("the overview should carry the name: %v", out["serverName"])
	}
	if v := srv.versionsState(false); v.Servers[0].Name != "هتزنر Main" {
		t.Fatalf("the versions list should use the name: %q", v.Servers[0].Name)
	}
	if m := srv.mapServers(); m[0].Name != "هتزنر Main" {
		t.Fatalf("the map should use the name at once: %q", m[0].Name)
	}

	if code, _ := owner.do("PUT", "/server/name", map[string]string{"name": ""}); code != 200 {
		t.Fatal("clearing the name")
	}
	if srv.serverName() != "" || srv.mainName() == "" {
		t.Fatalf("cleared, the host name (or Dunvex) is used: %q / %q", srv.serverName(), srv.mainName())
	}
}
