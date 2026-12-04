package server

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/bridge"
	"github.com/pedramrj/dunvex/internal/node"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/relay"
	"github.com/pedramrj/dunvex/internal/store"
)

// stubECHDNS answers the CDN's DNS with records (name: ECH config) and says
// whether a name is on Cloudflare, starting with nothing kept.
func stubECHDNS(t *testing.T, onCF bool, records map[string]string) {
	t.Helper()
	oldLookup, oldCF := echLookup, onCloudflare
	echLookup = func(_ context.Context, name string) (string, error) { return records[name], nil }
	onCloudflare = func(context.Context, string) bool { return onCF }
	forgetCDNECH()
	t.Cleanup(func() {
		echLookup, onCloudflare = oldLookup, oldCF
		forgetCDNECH()
	})
}

// newBridgeRelay adds a paired bridge relay in front of target (0: this server).
func newBridgeRelay(t *testing.T, st *store.Store, target int64) *store.Node {
	t.Helper()
	n := &store.Node{Name: "Tehran", Address: "198.51.100.9", AgentPort: 2096, Fingerprint: strings.Repeat("ab", 32), Enabled: true,
		Role: store.RoleRelay, RelayTarget: target}
	if msg := setRelayMode(n, store.RelayBridge, 0); msg != "" {
		t.Fatal(msg)
	}
	if err := ensureBridgeKeys(n); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateNode(n); err != nil {
		t.Fatal(err)
	}
	return n
}

// nodeViewOf is a server's entry on the Servers page.
func nodeViewOf(t *testing.T, owner *client, id int64) map[string]any {
	t.Helper()
	_, list := owner.doList("GET", "/nodes")
	for _, v := range list {
		if v["id"] == float64(id) {
			return v
		}
	}
	t.Fatalf("server %d is not listed", id)
	return nil
}

func cdnSpec(t *testing.T, specs []relay.BridgeCarrierSpec) relay.BridgeCarrierSpec {
	t.Helper()
	for _, s := range specs {
		if s.Kind == "tls-cdn" {
			return s
		}
	}
	t.Fatalf("no CDN carrier in %+v", specs)
	return relay.BridgeCarrierSpec{}
}

// The owner turns ECH on for a bridge relay's CDN carrier on the Servers page:
// the setting is kept with the relay and comes back from the API, the side
// that dials (the target) gets the config while the relay's listener gets
// none, and settings ECH cannot work with are refused.
func TestBridgeECHSetting(t *testing.T) {
	srv, st, _, owner := linkPanel(t)
	shared, err := protocol.NewECHKeys(cloudflareECHName)
	if err != nil {
		t.Fatal(err)
	}
	pasted, err := protocol.NewECHKeys(cloudflareECHName)
	if err != nil {
		t.Fatal(err)
	}
	stubECHDNS(t, true, map[string]string{cloudflareECHName: shared.Config}) // the CDN domain has no record of its own
	rn := newBridgeRelay(t, st, 0)

	carriers := []map[string]any{{"kind": "faketcp", "on": true, "priority": 30, "port": 8443}, {"kind": "tls-cdn", "on": true, "priority": 20, "port": 2083}}
	put := func(b map[string]any) (int, map[string]any) {
		b["carriers"] = carriers
		return owner.do("PUT", fmt.Sprintf("/nodes/%d", rn.ID), map[string]any{"bridge": b})
	}
	saved := func() map[string]any {
		b, _ := nodeViewOf(t, owner, rn.ID)["bridge"].(map[string]any)
		return b
	}
	dialing := func() relay.BridgeCarrierSpec {
		links := srv.bridgeLinks(0)
		if len(links) != 1 {
			t.Fatalf("links: %d", len(links))
		}
		return cdnSpec(t, links[0].Carriers)
	}
	listening := func() relay.BridgeCarrierSpec {
		n, err := st.NodeByID(rn.ID)
		if err != nil {
			t.Fatal(err)
		}
		return cdnSpec(t, srv.bridgeServer(n).Carriers)
	}

	// a config pasted as a DNS lookup prints the HTTPS record
	if code, out := put(map[string]any{"tlsDomain": " CDN.Example.com. ", "ech": "set",
		"echConfig": `1 . alpn="h3,h2" ech=` + pasted.Config + " ipv4hint=104.16.1.1"}); code != 200 {
		t.Fatalf("save: %d %v", code, out)
	}
	if b := saved(); b["ech"] != "set" || b["echConfig"] != pasted.Config || b["tlsDomain"] != "cdn.example.com" {
		t.Fatalf("the API gives back %v", b)
	}
	if s := dialing(); s.ECH != pasted.Config || s.ECHFrom != bridge.ECHFromSet || s.ServerName != "cdn.example.com" || s.PinSHA != "" {
		t.Fatalf("the target's spec: %+v", s)
	}
	if s := listening(); s.ECH != "" || s.ECHFrom != "" {
		t.Fatalf("the relay's listener got ECH: %+v", s)
	}

	// the CDN's own config from its DNS (here Cloudflare's shared one)
	if code, out := put(map[string]any{"tlsDomain": "cdn.example.com", "ech": "dns", "echConfig": pasted.Config}); code != 200 {
		t.Fatalf("save: %d %v", code, out)
	}
	if b := saved(); b["ech"] != "dns" || b["echConfig"] != nil {
		t.Fatalf("the API gives back %v", b)
	}
	if s := dialing(); s.ECH != shared.Config || s.ECHFrom != bridge.ECHFromDNS {
		t.Fatalf("the target's spec: %+v", s)
	}

	// none to be found: the target is told ECH is on, with no config, so waits
	stubECHDNS(t, false, nil)
	if s := dialing(); s.ECH != "" || s.ECHFrom != bridge.ECHFromDNS {
		t.Fatalf("the target's spec without a config: %+v", s)
	}

	for name, b := range map[string]map[string]any{
		"no CDN domain":      {"ech": "dns"},
		"an address":         {"tlsDomain": "198.51.100.9", "ech": "dns"},
		"no config":          {"tlsDomain": "cdn.example.com", "ech": "set"},
		"a broken config":    {"tlsDomain": "cdn.example.com", "ech": "set", "echConfig": "bm90IGFuIEVDSCBjb25maWc="},
		"its own name":       {"tlsDomain": cloudflareECHName, "ech": "set", "echConfig": pasted.Config},
		"an unknown setting": {"tlsDomain": "cdn.example.com", "ech": "on"},
	} {
		if code, out := put(b); code != 400 {
			t.Errorf("%s: saved (%d %v)", name, code, out)
		}
	}
	if b := saved(); b["ech"] != "dns" || b["tlsDomain"] != "cdn.example.com" {
		t.Fatalf("a refused change was kept: %v", b)
	}

	// ECH off: the target dials the CDN as before
	if code, out := put(map[string]any{"tlsDomain": "cdn.example.com"}); code != 200 {
		t.Fatalf("save: %d %v", code, out)
	}
	if s := dialing(); s.ECH != "" || s.ECHFrom != "" || s.ServerName != "cdn.example.com" {
		t.Fatalf("the target's spec with ECH off: %+v", s)
	}
}

// For a relay in front of another server the Servers page shows what that
// server's Bridge reports, the CDN's answer to ECH included, matched by the
// relay's id.
func TestBridgeECHStatusFromTarget(t *testing.T) {
	srv, st, _, owner := linkPanel(t)
	target := &store.Node{Name: "Frankfurt", Address: "198.51.100.30", AgentPort: node.DefaultPort, Fingerprint: strings.Repeat("cd", 32), Enabled: true}
	if err := st.CreateNode(target); err != nil {
		t.Fatal(err)
	}
	rn := newBridgeRelay(t, st, target.ID)
	srv.hub().state(target.ID).Status = &node.Status{BridgeLinks: []relay.BridgeClientStat{
		{ID: rn.ID + 100, Name: rn.Name, RelayHost: rn.Address, Error: "another relay's"},
		{ID: rn.ID, Name: rn.Name, RelayHost: rn.Address, Error: "no carrier came up",
			ECH: &bridge.ECHStatus{State: bridge.ECHRejected, PublicName: cloudflareECHName, Source: bridge.ECHFromSet, Error: "the CDN refused ECH"}},
	}}
	bc, _ := nodeViewOf(t, owner, rn.ID)["bridgeClient"].(map[string]any)
	ech, _ := bc["ech"].(map[string]any)
	if bc["error"] != "no carrier came up" || ech["state"] != "rejected" || ech["publicName"] != cloudflareECHName || ech["source"] != "set" {
		t.Fatalf("the relay's view: %v", bc)
	}
}

// An ECH config is kept as bare base64 however the owner pasted it.
func TestCleanBridgeECH(t *testing.T) {
	k, err := protocol.NewECHKeys(cloudflareECHName)
	if err != nil {
		t.Fatal(err)
	}
	cfg := k.Config
	half := len(cfg) / 2
	for name, in := range map[string]string{
		"bare":              " " + cfg + "\r\n",
		"an ech= value":     "ech=" + cfg,
		"a quoted value":    `ech="` + cfg + `"`,
		"the whole record":  `crypto.cloudflare.com. 300 IN HTTPS 1 . alpn="h3,h2" ipv4hint=104.18.10.118 ech=` + cfg + " ipv6hint=2606:4700::6812:a76",
		"broken over lines": cfg[:half] + "\n  " + cfg[half:],
		"a PEM file with its key": "-----BEGIN PRIVATE KEY-----\nMC4CAQAwBQYDK2VuBCIEIGdq\n-----END PRIVATE KEY-----\n" +
			"-----BEGIN ECHCONFIG-----\n" + cfg[:half] + "\n" + cfg[half:] + "\n-----END ECHCONFIG-----\n",
		"a PEM block": "-----BEGIN ECH CONFIG LIST-----\n" + cfg + "\n-----END ECH CONFIG LIST-----",
	} {
		bs := store.BridgeSettings{ECH: " SET ", ECHConfig: in, TLSDomain: " CDN.Example.COM. "}
		cleanBridgeECH(&bs)
		if bs.ECH != "set" || bs.ECHConfig != cfg || bs.TLSDomain != "cdn.example.com" {
			t.Errorf("%s: %q %q %q", name, bs.ECH, bs.ECHConfig, bs.TLSDomain)
		}
	}
	bs := store.BridgeSettings{ECH: "dns", ECHConfig: cfg}
	if cleanBridgeECH(&bs); bs.ECHConfig != "" {
		t.Error("a pasted config was kept with ECH from the CDN's DNS")
	}
}
