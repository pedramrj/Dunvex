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

// A protocol ticked onto another server runs there too: a copy with keys of
// its own that follows the original, which its users may use, and which goes
// when the server is unticked or the original is deleted.
func TestProtocolOnMoreServers(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	hash, _ := HashPassword("owner-pass-1")
	st.UpsertAdmin("boss", hash)
	st.SetSetting("domain", "vpn.example.com")
	srv := &Server{Home: dir, Version: "test", St: st, Sys: &sysinfo.Sampler{}}
	srv.Mgr = engine.NewManager(st, filepath.Join(dir, "bin"), filepath.Join(dir, "run"), func() protocol.Env { return srv.Env() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	owner := newClient(t, ts.URL)
	if code, _ := owner.do("POST", "/login", map[string]string{"username": "boss", "password": "owner-pass-1"}); code != 200 {
		t.Fatal("login")
	}

	fra := &store.Node{Name: "Frankfurt", Address: "198.51.100.7", AgentPort: 62050, Enabled: true, Role: store.RoleServer, Domain: "node.example.com"}
	par := &store.Node{Name: "Paris", Address: "198.51.100.8", AgentPort: 62050, Enabled: true, Role: store.RoleServer}
	bridge := &store.Node{Name: "Bridge", Address: "203.0.113.9", AgentPort: 2096, Enabled: true, Role: store.RoleRelay}
	for _, n := range []*store.Node{fra, par, bridge} {
		if err := st.CreateNode(n); err != nil {
			t.Fatal(err)
		}
	}

	// a port above 1024: below it only root may listen on Linux, so a CI runner
	// would find 443 "used by another program"
	const port = 24443
	code, out := owner.do("POST", "/inbounds", map[string]any{"preset": "vless-reality-universal", "port": port, "remark": "Reality", "params": map[string]any{"sni": "www.example.org"}})
	if code != 200 {
		t.Fatalf("create: %d %v", code, out)
	}
	orig := int64(out["inbound"].(map[string]any)["id"].(float64))
	path := "/inbounds/" + itoa(orig)

	servers := func() map[string]map[string]any {
		t.Helper()
		code, out := owner.do("GET", path+"/names", nil)
		if code != 200 {
			t.Fatalf("names: %d %v", code, out)
		}
		got := map[string]map[string]any{}
		for _, o := range out["options"].([]any) {
			if m := o.(map[string]any); m["kind"] == "node" || m["kind"] == "main" {
				got[m["server"].(string)] = m
			}
		}
		return got
	}
	opts := servers()
	if len(opts) != 2 || opts["Frankfurt"] == nil || opts["Paris"] == nil {
		t.Fatalf("the other servers (no relay, not its own) should be listed: %v", opts)
	}
	if f := opts["Frankfurt"]; f["on"] == true || f["name"] != "node.example.com" || f["note"] != nil {
		t.Fatalf("Frankfurt is free to take it: %v", f)
	}

	// tick Frankfurt: a copy with keys of its own, on the same port
	if code, out := owner.do("PUT", path, map[string]any{"servers": []int64{fra.ID}}); code != 200 || out["warning"] != nil {
		t.Fatalf("tick Frankfurt: %d %v", code, out)
	}
	src, _ := st.InboundByID(orig)
	cp := srv.copiesOf(orig)[fra.ID]
	if cp == nil || cp.Preset != src.Preset || cp.Port != port || cp.Remark != "Reality" || cp.CopyOf() != orig {
		t.Fatalf("the copy: %+v", cp)
	}
	if cp.Str("sni") != "www.example.org" || cp.Str("privateKey") == "" || cp.Str("privateKey") == src.Str("privateKey") || cp.Str("shortId") == src.Str("shortId") {
		t.Fatalf("the copy borrows the same site with keys of its own: %v / %v", cp.Params, src.Params)
	}
	if f := servers()["Frankfurt"]; f["on"] != true || int64(f["copy"].(float64)) != cp.ID {
		t.Fatalf("Frankfurt should be ticked: %v", f)
	}

	// its users may use the copy, on the panel and on the node
	alice := &store.User{Name: "alice", InboundIDs: []int64{orig}}
	if !alice.AllowsIn(cp) || alice.AllowsInbound(cp.ID) {
		t.Fatal("a copy comes with its protocol")
	}
	if ids := withCopies(alice.InboundIDs, []*store.Inbound{src, cp}); len(ids) != 2 || ids[1] != cp.ID {
		t.Fatalf("the node's list of alice's protocols should have the copy: %v", ids)
	}

	// the copy follows the original's choices, and whether it is on
	if code, out := owner.do("PUT", path, map[string]any{"params": map[string]any{"fp": "firefox", "sni": "www.example.net", "target": ""}}); code != 200 {
		t.Fatalf("edit: %d %v", code, out)
	}
	if code, out := owner.do("PUT", path, map[string]any{"enabled": false}); code != 200 {
		t.Fatalf("turn off: %d %v", code, out)
	}
	cp, _ = st.InboundByID(cp.ID)
	if cp.Str("fp") != "firefox" || cp.Str("sni") != "www.example.net" || cp.Enabled {
		t.Fatalf("the copy should follow: %v enabled=%v", cp.Params, cp.Enabled)
	}

	// Paris has no domain: a TLS protocol on its own name cannot run there
	code, out = owner.do("POST", "/inbounds", map[string]any{"preset": "vless-ws-tls"})
	if code != 200 {
		t.Fatalf("create tls: %d %v", code, out)
	}
	tlsID := int64(out["inbound"].(map[string]any)["id"].(float64))
	code, out = owner.do("GET", "/inbounds/"+itoa(tlsID)+"/names", nil)
	note := ""
	for _, o := range out["options"].([]any) {
		if m := o.(map[string]any); m["server"] == "Paris" {
			note, _ = m["note"].(string)
		}
	}
	if !strings.Contains(note, "domain") {
		t.Fatalf("Paris should say why it cannot take it: %q", note)
	}
	if code, out := owner.do("PUT", "/inbounds/"+itoa(tlsID), map[string]any{"servers": []int64{par.ID}}); code != 200 || !strings.Contains(out["warning"].(string), "Paris") {
		t.Fatalf("ticking Paris should warn: %d %v", code, out)
	}

	// the original cannot move onto its copy's server
	if code, _ := owner.do("PUT", path, map[string]any{"nodeId": fra.ID}); code != 400 {
		t.Fatal("moving onto the copy's server must be refused")
	}

	// unticking takes it off; deleting the original deletes its copies
	if code, out := owner.do("PUT", path, map[string]any{"servers": []int64{}}); code != 200 {
		t.Fatalf("untick: %d %v", code, out)
	}
	if len(srv.copiesOf(orig)) != 0 {
		t.Fatal("unticked, the copy should be gone")
	}
	owner.do("PUT", path, map[string]any{"servers": []int64{fra.ID}})
	if len(srv.copiesOf(orig)) != 1 {
		t.Fatal("ticked again, the copy should be back")
	}
	if code, _ := owner.do("DELETE", path, nil); code != 200 {
		t.Fatal("delete")
	}
	if len(srv.copiesOf(orig)) != 0 {
		t.Fatal("deleting the original should delete its copy")
	}
}
