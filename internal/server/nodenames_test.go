package server

import (
	"net/http/httptest"
	"path/filepath"
	"strconv"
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

func TestServerNames(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	hash, _ := HashPassword("owner-pass-1")
	st.UpsertAdmin("boss", hash)
	st.SetSetting("sub_title", "")
	srv := &Server{Home: dir, Version: "test", St: st, Sys: sysinfo.NewOfflineSampler()}
	srv.Mgr = engine.NewManager(st, filepath.Join(dir, "bin"), filepath.Join(dir, "run"), func() protocol.Env { return srv.Env() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	owner := newClient(t, ts.URL)
	if code, _ := owner.do("POST", "/login", map[string]string{"username": "boss", "password": "owner-pass-1"}); code != 200 {
		t.Fatal("login")
	}

	relay := &store.Node{Name: "iran", Address: "198.51.100.7", AgentPort: 2096, Enabled: true, Role: store.RoleRelay, RelayMode: store.RelayForward}
	node := &store.Node{Name: "de", Address: "203.0.113.20", AgentPort: 2096, Enabled: true, Domain: "de.example.com", CertSHA256: strings.Repeat("ab", 32)}
	for _, n := range []*store.Node{relay, node} {
		if err := st.CreateNode(n); err != nil {
			t.Fatal(err)
		}
	}
	vless := &store.Inbound{Preset: "vless-reality-vision", Port: 2443, Enabled: true, Params: protocol.Defaults(protocol.Get("vless-reality-vision"), nil, "")}
	ws := &store.Inbound{Preset: "vless-ws-tls", Port: 2087, Enabled: true, NodeID: node.ID, Params: protocol.Defaults(protocol.Get("vless-ws-tls"), nil, "de.example.com")}
	for _, in := range []*store.Inbound{vless, ws} {
		if err := st.CreateInbound(in); err != nil {
			t.Fatal(err)
		}
	}
	u := &store.User{Name: "ali", UUID: util.UUID(), Password: util.RandomString(16), SubToken: util.RandomString(20), Enabled: true}
	st.CreateUser(u)

	// the checks: names, roles, labels and clashes with other servers
	for _, c := range []struct {
		id   int64
		body map[string]any
		want string
	}{
		{relay.ID, map[string]any{"names": []map[string]any{{"name": "not a name"}}}, "not a domain"},
		{relay.ID, map[string]any{"names": []map[string]any{{"name": "a.example.com", "role": "cdn"}}}, "direct names only"},
		{relay.ID, map[string]any{"names": []map[string]any{{"name": "a.example.com"}, {"name": "A.example.com."}}}, "twice"},
		{relay.ID, map[string]any{"names": []map[string]any{{"name": "de.example.com"}}}, "domain of de"},
	} {
		if code, out := owner.do("PUT", "/nodes/"+strconv.FormatInt(c.id, 10)+"/names", c.body); code != 400 || !strings.Contains(out["error"].(string), c.want) {
			t.Errorf("%v: %d %v", c.body, code, out)
		}
	}
	code, out := owner.do("PUT", "/nodes/"+strconv.FormatInt(relay.ID, 10)+"/names", map[string]any{"names": []map[string]any{
		{"name": "R1.Example.org", "configs": true, "label": "Line 1"}, {"name": "r2.example.org", "configs": true}, {"name": "spare.example.org"}}})
	if code != 200 || len(out["names"].([]any)) != 3 {
		t.Fatalf("relay names: %d %v", code, out)
	}
	if code, out = owner.do("PUT", "/nodes/"+strconv.FormatInt(node.ID, 10)+"/names", map[string]any{"names": []map[string]any{
		{"name": "de2.example.com", "configs": true}, {"name": "cdn.example.com", "role": "cdn", "configs": true}}}); code != 200 {
		t.Fatalf("node names: %d %v", code, out)
	}

	links := func() string { return strings.Join(srv.subLinks(nil, u, time.Now().Unix()), "\n") }
	l := links()
	for _, want := range []string{
		"@198.51.100.7:2443", "@r1.example.org:2443", "@r2.example.org:2443", // the relay at its address and each name with configs
		"iran%20%C2%B7%20Line%201",                    // a label names the config
		"@203.0.113.20:2087", "@de2.example.com:2087", // the node at its address and its direct name
		"@cdn.example.com:2087", // through the CDN name
	} {
		if !strings.Contains(l, want) {
			t.Errorf("missing %s in\n%s", want, l)
		}
	}
	if strings.Contains(l, "spare.example.org") {
		t.Error("a name without configs gave one")
	}
	// through the CDN the node's own certificate is not pinned, and the name is the TLS name
	for _, line := range strings.Split(l, "\n") {
		if strings.Contains(line, "@cdn.example.com:") && (strings.Contains(line, "pcs=") || !strings.Contains(line, "sni=cdn.example.com")) {
			t.Errorf("CDN copy: %s", line)
		}
		if strings.Contains(line, "@de2.example.com:") && !strings.Contains(line, "sni=de.example.com") {
			t.Errorf("a direct name keeps the node's TLS name: %s", line)
		}
	}

	// only through the names
	owner.do("PUT", "/nodes/"+strconv.FormatInt(relay.ID, 10)+"/names", map[string]any{"namesOnly": true, "names": []map[string]any{{"name": "r1.example.org", "configs": true}}})
	owner.do("PUT", "/nodes/"+strconv.FormatInt(node.ID, 10)+"/names", map[string]any{"namesOnly": true, "names": []map[string]any{{"name": "de2.example.com", "configs": true}}})
	l = links()
	if strings.Contains(l, "@198.51.100.7:") || strings.Contains(l, "@203.0.113.20:") || !strings.Contains(l, "@r1.example.org:2443") || !strings.Contains(l, "@de2.example.com:2087") {
		t.Errorf("names only:\n%s", l)
	}
	// the user page lists the same
	n := 0
	for _, c := range srv.configsFor(u) {
		if strings.Contains(c.Link, "@r1.example.org:") || strings.Contains(c.Link, "@de2.example.com:") {
			n++
		}
	}
	if n != 2 {
		t.Errorf("user page: %d name configs", n)
	}
}
