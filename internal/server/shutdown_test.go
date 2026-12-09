package server

import (
	"encoding/base64"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/dnstt"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/regions"
	"github.com/pedramrj/dunvex/internal/relay"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
	"github.com/pedramrj/dunvex/internal/util"
)

func shutdownServer(t *testing.T) (*Server, *store.Store) {
	t.Helper()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	st.SetSetting("host", "198.51.100.1") // the target's address, without detecting one
	// its certificates in a scratch folder
	return &Server{St: st, Sys: sysinfo.NewOfflineSampler(), Home: t.TempDir()}, st
}

func bridgeRelay(t *testing.T, srv *Server, name, addr string, edit func(*store.BridgeSettings)) *store.Node {
	t.Helper()
	n := &store.Node{Name: name, Address: addr, AgentPort: 2096, Enabled: true, Role: store.RoleRelay}
	if msg := setRelayMode(n, store.RelayBridge, 0); msg != "" {
		t.Fatal(msg)
	}
	bs := n.Bridge()
	edit(&bs)
	n.SetBridge(bs)
	if msg := checkBridge(n); msg != "" {
		t.Fatal(msg)
	}
	if msg := srv.settleShutdown(n); msg != "" {
		t.Fatal(msg)
	}
	if err := srv.St.CreateNode(n); err != nil {
		t.Fatal(err)
	}
	return n
}

func turnOn(bs *store.BridgeSettings, kind string, port int) {
	for i := range bs.Carriers {
		if bs.Carriers[i].Kind == kind {
			bs.Carriers[i].On = true
			if port > 0 {
				bs.Carriers[i].Port = port
			}
		}
	}
}

func specsOf(list []relay.BridgeCarrierSpec, kind string) []relay.BridgeCarrierSpec {
	var out []relay.BridgeCarrierSpec
	for _, s := range list {
		if s.Kind == kind {
			out = append(out, s)
		}
	}
	return out
}

// A relay whose target has two addresses runs its UDP and polling carriers
// once per address, each against that address's volume budget; the reverse
// DNS carrier sleeps until a whitelist; the target gets the matching
// listeners, keys and the ports the relay's emergency configs reach.
func TestShutdownCarrierSpecs(t *testing.T) {
	srv, st := shutdownServer(t)
	in := &store.Inbound{Preset: "vless-reality-universal", Port: 443, Enabled: true, Params: protocol.Defaults(protocol.Get("vless-reality-universal"), nil, "")}
	if err := st.CreateInbound(in); err != nil {
		t.Fatal(err)
	}
	n := bridgeRelay(t, srv, "Tehran", "203.0.113.9", func(bs *store.BridgeSettings) {
		turnOn(bs, "poll", 2095)
		turnOn(bs, "rdns", 0)
		bs.Shutdown.RDNSZone = "r.example.com"
		bs.Shutdown.TargetIPs = []string{"198.51.100.2"}
		bs.Shutdown.EmergencyDomain = "Relay.Example.IR."
		bs.Shutdown.EmergencyDNS = true
	})
	sd := n.Bridge().Shutdown
	if sd.EmergencyDomain != "relay.example.ir" {
		t.Errorf("domain %q", sd.EmergencyDomain)
	}
	// 443 is forwarded to the target's Reality and 8443 is the fake-TCP carrier
	if sd.EmergencyPort != 2053 {
		t.Errorf("emergency port %d, want 2053", sd.EmergencyPort)
	}

	cfg := srv.bridgeServer(n)
	if cfg.BudgetGB != 50 || cfg.BudgetDays != 4 || cfg.RDNSPub == "" {
		t.Errorf("budget %d GB / %d days, rdns key %q", cfg.BudgetGB, cfg.BudgetDays, cfg.RDNSPub)
	}
	udp := specsOf(cfg.Carriers, "udp")
	if len(udp) != 1 || strings.Join(udp[0].Peers, ",") != "198.51.100.1,198.51.100.2" {
		t.Errorf("relay udp %+v", udp)
	}
	poll := specsOf(cfg.Carriers, "poll")
	if len(poll) != 2 || poll[0].Dial != "198.51.100.1:2095" || poll[1].Dial != "198.51.100.2:2095" || poll[1].Lane != 1 || poll[1].Budget != "198.51.100.2" {
		t.Errorf("relay poll %+v", poll)
	}
	if !strings.HasPrefix(poll[0].URL, "https://198.51.100.1:2095") {
		t.Errorf("poll URL %q", poll[0].URL)
	}
	rdns := specsOf(cfg.Carriers, "rdns")
	if len(rdns) != 1 || rdns[0].Zone != "r.example.com" || rdns[0].When != int(relay.NetWhitelist) {
		t.Errorf("relay rdns %+v", rdns)
	}

	links := srv.bridgeLinks(0)
	if len(links) != 1 {
		t.Fatalf("%d links", len(links))
	}
	c := links[0]
	tu := specsOf(c.Carriers, "udp")
	if len(tu) != 2 || tu[0].Local != "" || tu[1].Local != "198.51.100.2" || tu[1].Budget != "198.51.100.2" {
		t.Errorf("target udp %+v", tu)
	}
	tp := specsOf(c.Carriers, "poll")
	if len(tp) != 1 || strings.Join(tp[0].Lanes, ",") != "198.51.100.1,198.51.100.2" || tp[0].Port != 2095 {
		t.Errorf("target poll %+v", tp)
	}
	if tr := specsOf(c.Carriers, "rdns"); len(tr) != 1 || tr[0].Port != 53 || c.RDNSPriv == "" {
		t.Errorf("target rdns %+v", tr)
	}
	ws, socks := emergencyTargetPorts(n.ID)
	if !containsInt(c.Ports, ws) || !containsInt(c.Ports, socks) {
		t.Errorf("ports %v miss %d and %d", c.Ports, ws, socks)
	}

	// the keys stay as they were made
	k1, k2 := srv.shutdownKeys(n.ID), srv.shutdownKeys(n.ID)
	if k1 != k2 || k1.DNSPriv == "" || !strings.HasPrefix(k1.WSPath, "/ws/") {
		t.Errorf("keys %+v then %+v", k1, k2)
	}
	nc := srv.netConfig(n)
	if nc == nil || nc.Emergency == nil || nc.Emergency.HTTPSPort != 2053 || nc.Emergency.DNSZone != "t.relay.example.ir" ||
		nc.Emergency.WSPort != ws || nc.Emergency.SocksPort != socks || nc.Emergency.DNSPriv != k1.DNSPriv {
		t.Errorf("net config %+v", nc)
	}
	em := srv.emergencyInbounds(0)
	if len(em) != 1 || em[0].WSPath != k1.WSPath || em[0].SocksPort != socks {
		t.Errorf("emergency inbounds %+v", em)
	}

	// the relay's ports for them are its own: no forward takes them
	clash := false
	for _, p := range relayOwnPorts(n) {
		clash = clash || p.port == 2053 && p.what == "emergency-https"
	}
	if !clash {
		t.Errorf("own ports %+v", relayOwnPorts(n))
	}
}

func dnsttPub(priv string) string { return dnstt.PublicKey(priv) }

func containsInt(list []int, x int) bool {
	for _, v := range list {
		if v == x {
			return true
		}
	}
	return false
}

// Every user who may use the relay's target gets its emergency configs, last
// and named for a shutdown: HTTPS to the relay's own name (in the profiles
// too) and the DNS tunnel under it. A user cut off, or with no protocol
// there, gets none.
func TestEmergencyConfigsComeLast(t *testing.T) {
	srv, st := shutdownServer(t)
	p := protocol.Get("vless-reality-universal")
	in := &store.Inbound{Preset: p.ID, Port: 443, Enabled: true, Params: protocol.Defaults(p, nil, "")}
	if err := st.CreateInbound(in); err != nil {
		t.Fatal(err)
	}
	n := bridgeRelay(t, srv, "Tehran", "203.0.113.9", func(bs *store.BridgeSettings) {
		bs.Shutdown.EmergencyDomain = "relay.example.ir"
		bs.Shutdown.EmergencyPort = 9443
		bs.Shutdown.EmergencyDNS = true
	})
	alice := &store.User{Name: "alice", UUID: util.UUID(), Password: "pw-alice", SubToken: util.RandomString(20), Enabled: true}
	off := &store.User{Name: "off", UUID: util.UUID(), Password: "pw-off", SubToken: util.RandomString(20), Enabled: false}
	other := &store.User{Name: "other", UUID: util.UUID(), Password: "pw-other", SubToken: util.RandomString(20), Enabled: true, InboundIDs: []int64{in.ID + 1000}}
	for _, u := range []*store.User{alice, off, other} {
		if err := st.CreateUser(u); err != nil {
			t.Fatal(err)
		}
	}

	list := srv.orderedConfigs(nil, alice)
	if len(list) < 3 {
		t.Fatalf("%d configs", len(list))
	}
	https, dns := list[len(list)-2], list[len(list)-1]
	if https.Name != EmergencyPrefix+"Tehran · HTTPS" || dns.Name != EmergencyPrefix+"Tehran · DNS" || https.RelayID != n.ID || https.Via != "emergency" {
		t.Fatalf("last two: %q %q", https.Name, dns.Name)
	}
	u, err := url.Parse(https.Link)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	keys := srv.shutdownKeys(n.ID)
	if u.Scheme != "vless" || u.User.Username() != alice.UUID || u.Host != "relay.example.ir:9443" || q.Get("security") != "tls" ||
		q.Get("sni") != "relay.example.ir" || q.Get("type") != "ws" || q.Get("path") != keys.WSPath || q.Get("alpn") != "http/1.1" || q.Get("pcs") != "" {
		t.Errorf("HTTPS link %s", https.Link)
	}
	if !strings.HasPrefix(dns.Link, "slipnet://") {
		t.Fatalf("DNS link %s", dns.Link)
	}
	raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(dns.Link, "slipnet://"))
	f := strings.Split(string(raw), "|")
	if f[3] != "t.relay.example.ir" || f[4] != "203.0.113.9:53:1" || f[11] != dnsttPub(keys.DNSPriv) || f[12] != "alice" || f[13] != "pw-alice" {
		t.Errorf("DNS profile fields %v", f[:14])
	}

	// in the app profiles, the HTTPS one, last
	items := srv.orderedItems(nil, alice)
	if last := items[len(items)-1]; last.via != "emergency" || last.in.Preset != "vless-ws-tls" {
		t.Errorf("last profile item %+v", last)
	}
	// and in the plain subscription (the SlipNet one stays on the user page, as every slipnet:// link)
	sub := srv.subLinks(nil, alice, 0)
	if !strings.HasPrefix(sub[len(sub)-1], "vless://"+alice.UUID+"@relay.example.ir:9443") {
		t.Errorf("subscription ends with %s", sub[len(sub)-1])
	}

	for _, u := range []*store.User{off, other} {
		for _, c := range srv.orderedConfigs(nil, u) {
			if c.Via == "emergency" {
				t.Errorf("%s got %s", u.Name, c.Name)
			}
		}
	}

	// in the emergency pack: a group of their own, last, that says when they
	// wake and which app opens each, and the rule for a cut-off internet
	// sends the user to them
	for _, l := range []pageLang{{}, {c: "en"}} {
		page, err := srv.renderPack(nil, alice, l, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		body, T := string(page), packTextsFor(l, regions.Get("IR"))
		sos := strings.Index(body, `<section class="grp" id="g-sos"`)
		if sos < 0 || strings.LastIndex(body, `<section class="grp"`) != sos || strings.Index(body, `id="g-relay"`) > sos {
			t.Fatalf("en %v: the emergency group is not the last", l.isEn())
		}
		for _, want := range []string{EmergencyPrefix + "Tehran · HTTPS", EmergencyPrefix + "Tehran · DNS", string(T["d_sos"]), "SlipNet"} {
			if !strings.Contains(body[sos:], want) {
				t.Errorf("en %v: the emergency group lacks %q", l.isEn(), want)
			}
		}
		// the HTTPS one names the apps that open it, as every line does, though
		// its inbound is the relay's own and never stored
		line := body[sos:]
		if at, end := strings.Index(line, EmergencyPrefix+"Tehran · HTTPS"), strings.Index(line, EmergencyPrefix+"Tehran · DNS"); at >= 0 && end > at {
			line = line[at:end]
		}
		if !strings.Contains(line, "v2rayNG") || strings.Contains(line, string(T["aLink"])) {
			t.Errorf("en %v: the HTTPS emergency line does not name its apps", l.isEn())
		}
		if !strings.Contains(body, string(T["rule2sos"])) {
			t.Errorf("en %v: the rules do not point to the emergency configs", l.isEn())
		}
		if strings.Contains(body[:sos], EmergencyPrefix) {
			t.Errorf("en %v: an emergency config outside its group", l.isEn())
		}
		packOffline(t, body)
	}
}

// The hop carries the chain: the target's UDP and dialled CDN carriers reach
// the relay through it, and the relay's polling requests reach the target.
// A port the hop already uses is refused.
func TestShutdownHopChain(t *testing.T) {
	srv, st := shutdownServer(t)
	hop := &store.Node{Name: "Whitelisted", Address: "203.0.113.50", AgentPort: 2096, Enabled: true, Role: store.RoleRelay, RelayMode: store.RelayForward}
	if err := st.CreateNode(hop); err != nil {
		t.Fatal(err)
	}
	a := bridgeRelay(t, srv, "Tehran", "203.0.113.9", func(bs *store.BridgeSettings) {
		turnOn(bs, "poll", 2095)
		bs.Shutdown.Hop = hop.ID
	})
	fw := srv.hopForwards(hop)
	byNet := map[string]relay.Forward{}
	for _, f := range fw {
		byNet[f.Network+f.Target] = f
	}
	if _, ok := byNet["udp203.0.113.9:3478"]; !ok {
		t.Errorf("no UDP chain to the relay: %+v", fw)
	}
	if _, ok := byNet["tcp198.51.100.1:2095"]; !ok {
		t.Errorf("no polling chain to the target: %+v", fw)
	}
	links := srv.bridgeLinks(0)
	if u := specsOf(links[0].Carriers, "udp"); len(u) != 1 || u[0].Dial != "203.0.113.50:3478" {
		t.Errorf("target udp %+v", u)
	}
	if p := specsOf(srv.bridgeServer(a).Carriers, "poll"); len(p) != 1 || p[0].Dial != "203.0.113.50:2095" {
		t.Errorf("relay poll %+v", p)
	}
	want := srv.desired(hop)
	found := false
	for _, f := range want.Forwards {
		found = found || f.Target == "203.0.113.9:3478"
	}
	if !found {
		t.Errorf("the hop's state has no chain: %+v", want.Forwards)
	}

	// a second relay through the same hop on the same UDP port is refused
	b := &store.Node{Name: "Karaj", Address: "203.0.113.10", AgentPort: 2096, Enabled: true, Role: store.RoleRelay}
	setRelayMode(b, store.RelayBridge, 0)
	bs := b.Bridge()
	bs.Shutdown.Hop = hop.ID
	b.SetBridge(bs)
	if msg := srv.settleShutdown(b); !strings.Contains(msg, "already uses UDP port 3478") {
		t.Errorf("clash on the hop: %q", msg)
	}

	// a hop the owner put in another country than the relay is refused
	hop.Country, b.Country = "RU", "IR"
	if err := st.UpdateNode(hop); err != nil {
		t.Fatal(err)
	}
	if msg := srv.settleShutdown(b); msg != "the hop Whitelisted stands in Russia and this relay in Iran: a hop is a relay inside the same country" {
		t.Errorf("hop in another country: %q", msg)
	}
}

// Settings that cannot work are refused with the reason.
func TestShutdownSettingsRefused(t *testing.T) {
	srv, _ := shutdownServer(t)
	cases := []struct {
		edit func(*store.BridgeSettings)
		want string
	}{
		{func(bs *store.BridgeSettings) { bs.Shutdown.Watch = "panic" }, "network watch"},
		{func(bs *store.BridgeSettings) { turnOn(bs, "rdns", 0) }, "reverse DNS carrier needs its zone"},
		{func(bs *store.BridgeSettings) { bs.Shutdown.TargetIPs = []string{"abroad.example.com"} }, "not an address"},
		{func(bs *store.BridgeSettings) { bs.Shutdown.EmergencyDomain = "203.0.113.9" }, "relay's own domain"},
		{func(bs *store.BridgeSettings) {
			bs.Shutdown.EmergencyDomain, bs.Shutdown.EmergencyPort = "relay.example.ir", 2096
		}, "Dunvex agent"},
		{func(bs *store.BridgeSettings) { bs.Shutdown.RDNSResolvers = []string{"10.202.10.10"} }, "needs its port"},
	}
	for _, c := range cases {
		n := &store.Node{Name: "Tehran", Address: "203.0.113.9", AgentPort: 2096, Enabled: true, Role: store.RoleRelay}
		setRelayMode(n, store.RelayBridge, 0)
		bs := n.Bridge()
		c.edit(&bs)
		n.SetBridge(bs)
		if msg := srv.settleShutdown(n); !strings.Contains(msg, c.want) {
			t.Errorf("%q, want it to say %q", msg, c.want)
		}
	}
	// the new carriers are in every relay's list, off, and their ports abroad
	// do not count against the relay's own
	n := &store.Node{Name: "Tehran", Address: "203.0.113.9", AgentPort: 53, Enabled: true, Role: store.RoleRelay}
	setRelayMode(n, store.RelayBridge, 0)
	bs := n.Bridge()
	if p := prefOf(bs, "poll"); p.On || p.Port == 0 {
		t.Errorf("poll pref %+v", p)
	}
	if p := prefOf(bs, "rdns"); p.On || p.When != int(relay.NetWhitelist) {
		t.Errorf("rdns pref %+v", p)
	}
	turnOn(&bs, "rdns", 0)
	bs.Shutdown.RDNSZone = "r.example.com"
	n.SetBridge(bs)
	if msg := checkBridge(n); msg != "" {
		t.Errorf("the reverse DNS port abroad clashed on the relay: %q", msg)
	}
	// addresses and resolvers typed one per line in the panel: blank lines
	// and commas are no entries
	bs.Shutdown.TargetIPs = []string{"203.0.113.20, 203.0.113.21", "", " 203.0.113.22 "}
	bs.Shutdown.RDNSResolvers = []string{"10.202.10.10:53", ""}
	n.SetBridge(bs)
	if msg := srv.settleShutdown(n); msg != "" {
		t.Fatalf("typed lists refused: %q", msg)
	}
	if sd := n.Bridge().Shutdown; strings.Join(sd.TargetIPs, " ") != "203.0.113.20 203.0.113.21 203.0.113.22" || len(sd.RDNSResolvers) != 1 {
		t.Errorf("typed lists kept as %q and %q", sd.TargetIPs, sd.RDNSResolvers)
	}
}
