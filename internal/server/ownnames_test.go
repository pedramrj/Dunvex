package server

import (
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/domains"
	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
)

// Presentation mode covers the panel's own domains, so the panel is told every
// one of them when it opens, and only the roles that see servers are.
func TestOwnNames(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	hash, _ := HashPassword("owner-pass-1")
	st.UpsertAdmin("boss", hash)
	for _, a := range []store.Admin{{Username: "helper", Role: store.RoleAdmin}, {Username: "shop", Role: store.RoleReseller}} {
		a.PasswordHash, a.Enabled = hash, true
		if err := st.CreateAdmin(&a); err != nil {
			t.Fatal(err)
		}
	}
	srv := &Server{Home: dir, Version: "test", St: st, Sys: sysinfo.NewOfflineSampler()}
	srv.Mgr = engine.NewManager(st, filepath.Join(dir, "bin"), filepath.Join(dir, "run"), func() protocol.Env { return srv.Env() })
	for i := 0; i < 100 && srv.Sys.Get().Hostname == ""; i++ {
		time.Sleep(50 * time.Millisecond) // the sampler has not looked at this machine yet
	}
	own := srv.ownNames() // of a new panel: at most this machine's
	for _, v := range own {
		if host := srv.Sys.Get().Hostname; !strings.Contains(strings.ToLower(host), v) {
			t.Fatalf("a new panel has no name, got %s on %s", v, host)
		}
	}

	domains.Save(st, domains.List{Domains: []domains.Domain{
		{Name: "vpn.main.example", Role: domains.Direct, Configs: true},
		{Name: "cdn.main.example", Role: domains.CDN, Configs: true},
		{Name: "sub.shop.co.uk", Role: domains.Sub},
	}})
	st.SetSetting("host", "203.0.113.9")
	st.SetSetting("sub_base_url", "https://links.base.example:2096/x")
	relay := &store.Node{Name: "iran", Address: "ir.relay.example", AgentPort: 2096, Enabled: true, Role: store.RoleRelay, RelayMode: store.RelayBridge,
		Names: []store.NodeName{{Name: "more.names.example", Role: domains.Direct}}}
	relay.SetBridge(store.BridgeSettings{TLSDomain: "cdn.bridge.example", DNSZone: "t.zone.example",
		Shutdown: store.ShutdownSettings{RDNSZone: "r.reverse.example", EmergencyDomain: "sos.help.example"}})
	for _, n := range []*store.Node{relay, {Name: "paris", Address: "198.51.100.7", Domain: "me.duckdns.org", AgentPort: 2096, Enabled: true}} {
		if err := st.CreateNode(n); err != nil {
			t.Fatal(err)
		}
	}
	st.CreateInbound(&store.Inbound{Preset: "vless-reality-vision", Port: 443, Enabled: true, Params: map[string]any{"sni": "www.microsoft.com"}})
	st.CreateInbound(&store.Inbound{Preset: "vless-ws-tls", Port: 2087, Enabled: true, Params: map[string]any{"host": "ws.header.example", "address": "104.16.0.1"}})
	st.SetSetting(entriesKey, `{"tunnel":{"on":true,"mode":"named","host":"tunnel.entry.example"}}`)
	want := append(own, "base.example", "bridge.example", "entry.example", "header.example", "help.example", "main.example",
		"me.duckdns.org", "names.example", "relay.example", "reverse.example", "shop.co.uk", "zone.example")
	sort.Strings(want)
	if got := srv.ownNames(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("names:\n got %v\nwant %v", got, want)
	}

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	for who, told := range map[string]bool{"boss": true, "helper": true, "shop": false} {
		c := newClient(t, ts.URL)
		if code, _ := c.do("POST", "/login", map[string]string{"username": who, "password": "owner-pass-1"}); code != 200 {
			t.Fatalf("%s cannot sign in: %d", who, code)
		}
		code, me := c.do("GET", "/me", nil)
		if _, has := me["names"]; code != 200 || has != told {
			t.Errorf("%s: %d, told the names: %v, want %v", who, code, has, told)
		}
	}
}

func TestHosted(t *testing.T) {
	for name, want := range map[string]bool{"vmi1234567": true, "vps-1a2b3c4d": true, "ubuntu-4gb-fsn1-1": true, "srv512": true,
		"": false, "ubuntu": false, "de1": false, "node-12": false, "localhost": false, "2026": false} {
		if got := hosted(name); got != want {
			t.Errorf("%q: %v, want %v", name, got, want)
		}
	}
}
