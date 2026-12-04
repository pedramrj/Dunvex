package relay

import (
	"errors"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/bridge"
	"github.com/pedramrj/dunvex/internal/protocol"
)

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

// A config the panel looked up from the CDN's DNS changes whenever the CDN
// rotates its keys: the running link takes the new one without restarting
// (a restart cuts every connection through it). The owner's own changes (a
// pasted config, the ECH mode) start a new link like any other setting.
func TestBridgeECHRotationKeepsLink(t *testing.T) {
	a, errA := protocol.NewECHKeys("cloudflare-ech.com")
	b, errB := protocol.NewECHKeys("cloudflare-ech.com")
	if errA != nil || errB != nil {
		t.Fatal(errA, errB)
	}
	tun := NewTunnels("")
	defer tun.ApplyBridges(nil)
	base := BridgeClientConfig{ID: 4, Name: "Tehran", RelayHost: "198.51.100.9", PSK: "psk", StaticPub: "not-a-key",
		Carriers: []BridgeCarrierSpec{{Kind: "udp", Priority: 25, Port: 3478},
			{Kind: "tls-cdn", Priority: 20, Port: 2083, ServerName: "cdn.example.com", ECH: a.Config, ECHFrom: bridge.ECHFromDNS}},
		Ports: []int{443}}
	with := func(f func(s *BridgeCarrierSpec)) []BridgeClientConfig {
		c := base
		c.Carriers = append([]BridgeCarrierSpec{}, base.Carriers...)
		f(&c.Carriers[1])
		return []BridgeClientConfig{c}
	}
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
	if s := tun.BridgeStats(); len(s) != 1 || s[0].ID != 4 || s[0].ECH == nil || s[0].ECH.State != bridge.ECHNew ||
		s[0].ECH.Source != bridge.ECHFromDNS || s[0].ECH.PublicName != "cloudflare-ech.com" {
		t.Fatalf("stats: %+v", s)
	}

	// the CDN rotated its keys: the panel's next lookup finds a newer config,
	// which the running link takes (its state starts over), with no restart
	first.ech[1].Fail(errors.New("refused"))
	tun.ApplyBridges(with(func(s *BridgeCarrierSpec) { s.ECH = b.Config }))
	if link() != first {
		t.Fatal("a rotated config from the CDN's DNS restarted the link")
	}
	if s := first.ech[1].Status(); s.State != bridge.ECHNew || s.Source != bridge.ECHFromDNS {
		t.Fatalf("the running link did not take the newer config: %+v", s)
	}
	first.ech[1].Fail(errors.New("refused"))
	tun.ApplyBridges(with(func(s *BridgeCarrierSpec) { s.ECH = b.Config })) // the same one again
	if s := first.ech[1].Status(); s.State != bridge.ECHFailed {
		t.Fatalf("the same config again reset the link's ECH: %+v", s)
	}

	// nothing found by the lookup for a while: the same link waits for one
	tun.ApplyBridges(with(func(s *BridgeCarrierSpec) { s.ECH = "" }))
	if link() != first || first.ech[1].Status().State != bridge.ECHWaiting {
		t.Fatalf("no config: same link %v, %+v", link() == first, first.ech[1].Status())
	}

	// the owner's changes: a pasted config, another pasted config, ECH off
	before := link()
	for _, step := range []struct {
		name string
		f    func(s *BridgeCarrierSpec)
	}{
		{"a pasted config", func(s *BridgeCarrierSpec) { s.ECH, s.ECHFrom = b.Config, bridge.ECHFromSet }},
		{"another pasted config", func(s *BridgeCarrierSpec) { s.ECH, s.ECHFrom = a.Config, bridge.ECHFromSet }},
		{"ECH off", func(s *BridgeCarrierSpec) { s.ECH, s.ECHFrom = "", "" }},
	} {
		tun.ApplyBridges(with(step.f))
		if link() == before {
			t.Fatalf("%s: the target kept the old link", step.name)
		}
		before = link()
	}
	if before.ech[1] != nil || tun.BridgeStats()[0].ECH != nil {
		t.Fatal("ECH off still has an ECH state")
	}
}

// A CDN carrier with ECH on that cannot have it (here only an address to
// dial) is left out and says why: it never dials with ECH off instead.
func TestBridgeECHCarrierLeftOut(t *testing.T) {
	a, err := protocol.NewECHKeys("cloudflare-ech.com")
	if err != nil {
		t.Fatal(err)
	}
	cfg := BridgeClientConfig{Name: "Tehran", RelayHost: "198.51.100.9", PSK: "psk",
		Carriers: []BridgeCarrierSpec{{Kind: "tls-cdn", Port: 2083, ECH: a.Config, ECHFrom: bridge.ECHFromSet}}}
	ech := []*bridge.ECHState{bridge.NewECHState(a.Config, bridge.ECHFromSet)}
	if _, err := clientCarriers(cfg, ech); err == nil {
		t.Fatal("the CDN carrier dialled an address with ECH on")
	}
	if s := ech[0].Status(); s.State != bridge.ECHFailed || !strings.Contains(s.Error, "address") {
		t.Fatalf("status: %+v", s)
	}
	if _, err := clientCarriers(cfg, nil); err == nil { // no state passed: ECH is still on
		t.Fatal("the CDN carrier dialled without its ECH state")
	}
}
