package server

import (
	"testing"

	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
)

func veloxTestServer(t *testing.T) (*Server, *store.Store) {
	t.Helper()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return &Server{Home: t.TempDir(), Version: "test", St: st, Sys: sysinfo.NewOfflineSampler()}, st
}

// veloxEntryFor builds the app entry-data for one Velox user inbound, reached
// straight (relay == nil) or through one relay. The identity comes from the
// inbound, the stream key from the user, and the endpoint from the node.
func TestVeloxEntryForDirectAndRelay(t *testing.T) {
	srv, st := veloxTestServer(t)
	st.SetSetting("host", "vpn.example.net")

	p := protocol.Get("velox")
	in := &store.Inbound{Preset: "velox", Enabled: true, Port: 443,
		Params: protocol.Defaults(p, map[string]any{"hopPorts": "20000-20100"}, "")}
	if err := st.CreateInbound(in); err != nil {
		t.Fatal(err)
	}
	u := &store.User{Name: "phone", UserKey: "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="}
	if err := st.CreateUser(u); err != nil {
		t.Fatal(err)
	}

	// Direct: the inbound's own server (the "host" setting), TLS on its port,
	// the UDP hop range as configured.
	e, ok := srv.veloxEntryFor(in, nil, u)
	if !ok {
		t.Fatal("direct veloxEntryFor: ok=false")
	}
	if e.UserKey != u.UserKey || e.PSK != in.Str("psk") || e.ServerPub != in.Str("publicKey") || e.ServerName != "www.speedtest.net" {
		t.Fatalf("direct entry identity wrong: %+v", e)
	}
	if len(e.Endpoints) != 1 {
		t.Fatalf("want 1 endpoint, got %d", len(e.Endpoints))
	}
	if ep := e.Endpoints[0]; ep.IP != "vpn.example.net" || ep.TLSPort != 443 || ep.UDPLo != 20000 || ep.UDPHi != 20100 {
		t.Fatalf("direct endpoint wrong: %+v", ep)
	}

	// Through a relay: its address, every port shifted by RelayShift.
	relay := &store.Node{Address: "relay.example.net", Role: "relay", RelayShift: 1000}
	e, ok = srv.veloxEntryFor(in, relay, u)
	if !ok {
		t.Fatal("relay veloxEntryFor: ok=false")
	}
	if ep := e.Endpoints[0]; ep.IP != "relay.example.net" || ep.TLSPort != 1443 || ep.UDPLo != 21000 || ep.UDPHi != 21100 {
		t.Fatalf("relay endpoint wrong: %+v", ep)
	}
}

// The entry is skipped (ok == false) for a user without a key, a disabled
// inbound, and a non-Velox inbound.
func TestVeloxEntryForSkips(t *testing.T) {
	srv, st := veloxTestServer(t)
	p := protocol.Get("velox")

	velox := &store.Inbound{Preset: "velox", Enabled: true, Port: 443, Params: protocol.Defaults(p, nil, "")}
	st.CreateInbound(velox)
	withKey := &store.User{Name: "k", UserKey: "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="}
	st.CreateUser(withKey)

	noKey := &store.User{Name: "nokey"}
	st.CreateUser(noKey)
	if _, ok := srv.veloxEntryFor(velox, nil, noKey); ok {
		t.Fatal("ok=true for a user with no userKey")
	}

	off := &store.Inbound{Preset: "velox", Enabled: false, Port: 443, Params: protocol.Defaults(p, nil, "")}
	st.CreateInbound(off)
	if _, ok := srv.veloxEntryFor(off, nil, withKey); ok {
		t.Fatal("ok=true for a disabled inbound")
	}

	ss := &store.Inbound{Preset: "shadowsocks", Enabled: true, Port: 8388}
	st.CreateInbound(ss)
	if _, ok := srv.veloxEntryFor(ss, nil, withKey); ok {
		t.Fatal("ok=true for a non-velox inbound")
	}
}
