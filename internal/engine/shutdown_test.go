package engine

import (
	"encoding/json"
	"testing"

	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/util"
)

// A relay's reverse DNS zone joins the shared port 53 next to the server's own
// DNS tunnel; its emergency configs end in loopback inbounds for every user
// who may connect.
func TestShutdownPiecesBuild(t *testing.T) {
	m, st, add := dnsTestManager(t)
	st.CreateUser(&store.User{Name: "alice", UUID: util.UUID(), Password: "pw-alice", SubToken: util.RandomString(20), Enabled: true})
	st.CreateUser(&store.User{Name: "bob", UUID: util.UUID(), Password: "pw-bob", SubToken: util.RandomString(20), Enabled: true, Tags: []string{NoticeTag}})
	add("dnstt", 53, map[string]any{"xdnsDomain": "d.example.com"})
	SetBridgeZone("r.example.com", "127.0.0.1:41234")
	SetEmergencyInbounds([]EmergencyInbound{{Relay: 7, WSPort: 31001, WSPath: "/e7", SocksPort: 31002}})
	defer func() { SetBridgeZone("r.example.com", ""); SetEmergencyInbounds(nil) }()
	if SetEmergencyInbounds([]EmergencyInbound{{Relay: 7, WSPort: 31001, WSPath: "/e7", SocksPort: 31002}}) {
		t.Error("the same list counted as a change")
	}

	b, err := m.build()
	if err != nil {
		t.Fatal(err)
	}
	port := b.dns[53]
	if port == nil || port.zones["r.example.com"] != "127.0.0.1:41234" || port.zones["d.example.com"] == "" {
		t.Fatalf("shared port 53: %+v", port)
	}
	var xcfg struct {
		Inbounds []map[string]any `json:"inbounds"`
	}
	json.Unmarshal(b.xray, &xcfg)
	var ws, socks map[string]any
	for _, ib := range xcfg.Inbounds {
		switch ib["tag"] {
		case "emergency-ws-7":
			ws = ib
		case "emergency-socks-7":
			socks = ib
		}
	}
	if ws == nil || socks == nil {
		t.Fatalf("no emergency inbounds in %d", len(xcfg.Inbounds))
	}
	if ws["listen"] != "127.0.0.1" || socks["listen"] != "127.0.0.1" || ws["port"].(float64) != 31001 {
		t.Errorf("not on loopback: %v %v", ws["listen"], socks["listen"])
	}
	clients := ws["settings"].(map[string]any)["clients"].([]any)
	if len(clients) != 1 || clients[0].(map[string]any)["email"] != "alice" {
		t.Errorf("clients %v: only alice may connect", clients)
	}
	if p := ws["streamSettings"].(map[string]any)["wsSettings"].(map[string]any)["path"]; p != "/e7" {
		t.Errorf("path %v", p)
	}
	accts := socks["settings"].(map[string]any)["accounts"].([]any)
	if len(accts) != 1 || accts[0].(map[string]any)["user"] != "alice" {
		t.Errorf("accounts %v", accts)
	}
}

// The sealed lines of a relay end here, not on the relay. The HTTPS one shares
// the port the relay hands streams to, told apart by its path, and an unknown
// path goes where it went before; the DNS one ends in this server's own tunnel
// server, with this server's key.
func TestSealedEmergencyLinesBuild(t *testing.T) {
	m, st, add := dnsTestManager(t)
	st.CreateUser(&store.User{Name: "alice", UUID: util.UUID(), Password: "pw-alice", SubToken: util.RandomString(20), Enabled: true})
	add("dnstt", 53, map[string]any{"xdnsDomain": "d.example.com"})
	dec, _ := protocol.VLESSEncKeys()
	e := EmergencyInbound{Relay: 7, WSPort: 31001, WSPath: "/e7", SocksPort: 31002, SealedPath: "/s7",
		Decryption: dec, SealedZone: "s.t.example.ir", SealedKey: "ab"}
	SetEmergencyInbounds([]EmergencyInbound{e})
	defer SetEmergencyInbounds(nil)
	b, err := m.build()
	if err != nil {
		t.Fatal(err)
	}
	var xcfg struct {
		Inbounds []struct {
			Tag, Listen, Protocol string
			Port                  int
			Settings              struct {
				Clients    []map[string]any
				Decryption string
				Fallbacks  []struct {
					Path, Dest string
					Xver       int
				}
			}
			StreamSettings struct {
				Network    string
				WSSettings struct{ Path string }
				Sockopt    struct{ AcceptProxyProtocol bool }
			}
		}
	}
	if err := json.Unmarshal(b.xray, &xcfg); err != nil {
		t.Fatal(err)
	}
	at := map[string]int{}
	for i, in := range xcfg.Inbounds {
		at[in.Tag] = i
		if len(in.Tag) > 10 && in.Tag[:10] == "emergency-" && in.Listen != "127.0.0.1" {
			t.Errorf("%s listens on %q", in.Tag, in.Listen)
		}
	}
	door, ok := at["emergency-door-7"]
	old, ok2 := at["emergency-ws-7"]
	sealed, ok3 := at["emergency-sealed-7"]
	if !ok || !ok2 || !ok3 {
		t.Fatalf("inbounds %v", at)
	}
	d, o, s := xcfg.Inbounds[door], xcfg.Inbounds[old], xcfg.Inbounds[sealed]
	if d.Port != 31001 || len(d.Settings.Clients) != 0 || d.Settings.Decryption != "none" {
		t.Errorf("the door: port %d, clients %v, decryption %q", d.Port, d.Settings.Clients, d.Settings.Decryption)
	}
	to := map[string]string{}
	for _, f := range d.Settings.Fallbacks {
		to[f.Path] = f.Dest
		if f.Xver != 2 {
			t.Errorf("path %q loses the user's address", f.Path)
		}
	}
	if to["/s7"] != "127.0.0.1:"+itoa64(int64(s.Port)) || to[""] != "127.0.0.1:"+itoa64(int64(o.Port)) || len(to) != 2 {
		t.Errorf("paths %v, the lines on %d and %d", to, s.Port, o.Port)
	}
	if o.Settings.Decryption != "none" || o.StreamSettings.WSSettings.Path != "/e7" || !o.StreamSettings.Sockopt.AcceptProxyProtocol {
		t.Errorf("the line from before changed: %+v", o)
	}
	if s.Settings.Decryption != e.Decryption || s.StreamSettings.WSSettings.Path != "/s7" || !s.StreamSettings.Sockopt.AcceptProxyProtocol || len(s.Settings.Clients) != 1 {
		t.Errorf("the sealed line: %+v", s)
	}
	want := dnsttPlan{key: "ab", domain: "s.t.example.ir", upstream: "127.0.0.1:31002", listen: "127.0.0.1:31001"}
	if got := b.dnstt[-7]; got != want {
		t.Errorf("the sealed DNS line %+v, want %+v", got, want)
	}

	// a panel from before sends no sealed line: all as it was, on the same port
	SetEmergencyInbounds([]EmergencyInbound{{Relay: 7, WSPort: 31001, WSPath: "/e7", SocksPort: 31002}})
	if b, err = m.build(); err != nil {
		t.Fatal(err)
	}
	xcfg.Inbounds = nil
	json.Unmarshal(b.xray, &xcfg)
	n := 0
	for _, in := range xcfg.Inbounds {
		if in.Tag == "emergency-ws-7" {
			n++
			if in.Port != 31001 || in.StreamSettings.Sockopt.AcceptProxyProtocol {
				t.Errorf("without a sealed line: %+v", in)
			}
		} else if in.Tag == "emergency-door-7" || in.Tag == "emergency-sealed-7" {
			t.Errorf("%s without a sealed line", in.Tag)
		}
	}
	if _, on := b.dnstt[-7]; n != 1 || on {
		t.Errorf("%d lines from before, sealed DNS %v", n, on)
	}
}
