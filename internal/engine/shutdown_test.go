package engine

import (
	"encoding/json"
	"testing"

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
