package relay

import "testing"

// A change to any part of a Bridge link that matters (a carrier, its port,
// zone or ECH, the DNS key) gives a new link on the target, not the old one.
func TestBridgeChangeTakesEffect(t *testing.T) {
	tun := NewTunnels("")
	base := BridgeClientConfig{ID: 4, Name: "Tehran", RelayHost: "198.51.100.9", PSK: "psk", StaticPub: "not-a-key", DNSPub: "aa",
		Carriers: []BridgeCarrierSpec{{Kind: "udp", Priority: 1, Port: 4443}, {Kind: "dns", Priority: 2, Port: 53, Zone: "t.example.com"}}, Ports: []int{443}}
	link := func() *bclient {
		tun.bmu.Lock()
		defer tun.bmu.Unlock()
		if len(tun.bridges) != 1 {
			t.Fatalf("links: %d", len(tun.bridges))
		}
		for _, c := range tun.bridges {
			return c
		}
		return nil
	}
	tun.ApplyBridges([]BridgeClientConfig{base})
	first := link()
	tun.ApplyBridges([]BridgeClientConfig{base})
	if link() != first {
		t.Fatal("the same settings restarted the link")
	}
	for name, change := range map[string]func(c *BridgeClientConfig){
		"carrier port":  func(c *BridgeClientConfig) { c.Carriers[0].Port = 5443 },
		"priority":      func(c *BridgeClientConfig) { c.Carriers[1].Priority = 0 },
		"zone":          func(c *BridgeClientConfig) { c.Carriers[1].Zone = "u.example.com" },
		"a carrier off": func(c *BridgeClientConfig) { c.Carriers = c.Carriers[:1] },
		"ECH": func(c *BridgeClientConfig) {
			c.Carriers = append(c.Carriers, BridgeCarrierSpec{Kind: "tls-cdn", Priority: 3, Port: 443, ECH: "AEX+DQBB"})
		},
		"DNS key": func(c *BridgeClientConfig) { c.DNSPub = "bb" },
	} {
		next := base
		next.Carriers = append([]BridgeCarrierSpec{}, base.Carriers...)
		change(&next)
		before := link()
		tun.ApplyBridges([]BridgeClientConfig{next})
		if link() == before {
			t.Errorf("%s: the target kept the old link", name)
		}
		tun.ApplyBridges([]BridgeClientConfig{base})
	}
	tun.ApplyBridges(nil)
}
