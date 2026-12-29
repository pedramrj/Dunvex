package server

// A bridge relay's features for heavy filtering and internet shutdowns, as
// the panel turns its settings (store.ShutdownSettings) into what the relay,
// its target and its hop run:
//
//   - the polling carrier: the relay asks the target for its data in plain
//     HTTPS requests, straight to the target (by its name, or by address with
//     its certificate pinned) or through a CDN in front of it;
//   - the reverse DNS carrier: the relay asks resolvers inside its country
//     about a zone the target answers;
//   - the target's other addresses, each with its own carriers and volume
//     budget;
//   - the chain: another relay inside the country (the hop) forwards the
//     carriers between this relay and the target when a whitelist keeps them
//     apart;
//   - the network watch, which wakes the dormant carriers and the emergency
//     configs, with the sites the relay's country's profile names
//     (internal/regions);
//   - the emergency configs themselves: HTTPS and a DNS tunnel to the relay's
//     own name inside its country, handed on to the target over the Bridge.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pedramrj/dunvex/internal/dnstt"
	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/regions"
	"github.com/pedramrj/dunvex/internal/relay"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/util"
)

// Defaults of the volume budget: one address abroad was seen blocked after
// about 50 GB in about four days.
const (
	defaultBudgetGB   = 50
	defaultBudgetDays = 4
)

// EmergencyPrefix starts the name of every emergency config of a relay in
// Iran: they sort last and say what they are for ("shutdown", in Persian).
// Relays elsewhere use SOSPrefix, which reads the same in any language.
const (
	EmergencyPrefix = "🆘 قطعی · "
	SOSPrefix       = "🆘 SOS · "
)

// sosPrefix starts the names of the emergency configs of a relay in country p.
func sosPrefix(p *regions.Profile) string {
	if p != nil && p.Code == "IR" {
		return EmergencyPrefix
	}
	return SOSPrefix
}

// ---------------------------------------------------------------- keys

// shutdownKeys are a bridge relay's keys for these features. They are made
// once and never change: configs users saved months before a shutdown must
// still open on the day.
type shutdownKeys struct {
	DNSPriv  string `json:"dnsPriv"`  // the emergency DNS tunnel (dnstt, hex)
	WSPath   string `json:"wsPath"`   // the emergency HTTPS config's WebSocket path
	RDNSPriv string `json:"rdnsPriv"` // the reverse DNS carrier's zone, which the target answers (dnstt, hex)
	// the sealed emergency configs, which the relay cannot read: these go to the
	// target and never to the relay
	SealedPath string `json:"sealedPath,omitempty"` // the HTTPS one's WebSocket path
	Decryption string `json:"decryption,omitempty"` // its VLESS Encryption, the target's side
	Encryption string `json:"encryption,omitempty"` // and the links'
	SealedDNS  string `json:"sealedDns,omitempty"`  // the DNS one (dnstt, hex)
}

var shutdownKeysMu sync.Mutex

func shutdownKeysSetting(id int64) string { return fmt.Sprintf("shutdown_keys_%d", id) }

// shutdownKeys gets a relay's keys, making the missing ones.
func (s *Server) shutdownKeys(id int64) shutdownKeys {
	shutdownKeysMu.Lock()
	defer shutdownKeysMu.Unlock()
	var k shutdownKeys
	_ = json.Unmarshal([]byte(s.St.GetSetting(shutdownKeysSetting(id), "")), &k)
	changed := false
	if k.DNSPriv == "" {
		if priv, _, err := dnstt.NewKey(); err == nil {
			k.DNSPriv, changed = priv, true
		}
	}
	if k.RDNSPriv == "" {
		if priv, _, err := dnstt.NewKey(); err == nil {
			k.RDNSPriv, changed = priv, true
		}
	}
	if k.WSPath == "" {
		k.WSPath, changed = "/ws/"+strings.ToLower(util.RandomString(12)), true
	}
	if k.SealedPath == "" {
		k.SealedPath, changed = "/ws/"+strings.ToLower(util.RandomString(12)), true
	}
	if k.Decryption == "" {
		k.Decryption, k.Encryption = protocol.VLESSEncKeys()
		changed = true
	}
	if k.SealedDNS == "" {
		if priv, _, err := dnstt.NewKey(); err == nil {
			k.SealedDNS, changed = priv, true
		}
	}
	if changed {
		b, _ := json.Marshal(k)
		s.St.SetSetting(shutdownKeysSetting(id), string(b))
	}
	return k
}

// sealedZone is the zone of a relay's sealed DNS config, under the one the
// relay answers for: the records that lead to it are there already.
func sealedZone(zone string) string { return "s." + zone }

// sealedNodesKey lists the servers whose Dunvex knows the sealed emergency
// configs: a relay passes the DNS one on unopened, a server abroad ends both.
// It is kept, so users keep the configs when a shutdown cuts a relay off from
// the panel.
const sealedNodesKey = "sealed_nodes"

var sealedNodesMu sync.Mutex

// seals reports whether server node (0 = this one) knows them.
func (s *Server) seals(node int64) bool {
	return node == 0 || slices.Contains(strings.Fields(s.St.GetSetting(sealedNodesKey, "")), strconv.FormatInt(node, 10))
}

// noteSeals keeps what a server says about that (node.Status.Seals).
func (s *Server) noteSeals(node int64, can bool) {
	sealedNodesMu.Lock()
	defer sealedNodesMu.Unlock()
	if node == 0 || s.seals(node) == can {
		return
	}
	id := strconv.FormatInt(node, 10)
	list := slices.DeleteFunc(strings.Fields(s.St.GetSetting(sealedNodesKey, "")), func(x string) bool { return x == id })
	if can {
		list = append(list, id)
	}
	s.St.SetSetting(sealedNodesKey, strings.Join(list, " "))
}

// emergencyTargetPorts are the target's loopback ports one relay's emergency
// configs end in: VLESS over WebSocket and SOCKS (below the engine's own
// internal ports, 40000 and up).
func emergencyTargetPorts(relayID int64) (ws, socks int) {
	ws = 31000 + int(relayID%4000)*2
	return ws, ws + 1
}

// emergencyPort is the relay's port of the emergency HTTPS config.
func emergencyPort(sd store.ShutdownSettings) int {
	if sd.EmergencyPort > 0 {
		return sd.EmergencyPort
	}
	return 443
}

// emergencyOwnPorts are the relay's ports the emergency configs take: no
// forward may take them (the Servers page shows what does not get through).
func emergencyOwnPorts(n *store.Node) []relayPortUse {
	if !n.IsBridge() {
		return nil
	}
	sd := n.Bridge().Shutdown
	if sd.EmergencyDomain == "" {
		return nil
	}
	out := []relayPortUse{{emergencyPort(sd), "tcp", "emergency-https"}}
	if sd.EmergencyZone() != "" {
		out = append(out, relayPortUse{53, "udp", "emergency-dns"})
	}
	return out
}

// targetSideCarrier reports whether a carrier's port is the target's, not the
// relay's: the polling carrier listens abroad, the reverse DNS zone is
// answered there.
func targetSideCarrier(kind string) bool { return kind == "poll" || kind == "rdns" }

// ---------------------------------------------------------------- carriers

// targetAddrs are the addresses of a relay's target: the one the panel knows,
// then the others from the settings (addresses only, each once).
func (s *Server) targetAddrs(n *store.Node, sd store.ShutdownSettings) (primary string, ips []string) {
	primary = s.targetHost(n)
	seen := map[string]bool{}
	if ip := net.ParseIP(primary); ip != nil {
		ips, seen[ip.String()] = append(ips, ip.String()), true
	}
	for _, a := range sd.TargetIPs {
		if ip := net.ParseIP(strings.TrimSpace(a)); ip != nil && !seen[ip.String()] {
			ips, seen[ip.String()] = append(ips, ip.String()), true
		}
	}
	if primary == "" && len(ips) > 0 {
		primary = ips[0]
	}
	return primary, ips
}

// targetHost is the address of a relay's target: for this server, the
// address set in Settings when it is one, else the one detected.
func (s *Server) targetHost(n *store.Node) string {
	if n.RelayTarget == 0 {
		if ip := net.ParseIP(strings.TrimSpace(s.St.GetSetting("host", ""))); ip != nil {
			return ip.String()
		}
	}
	return s.bridgeTargetAddr(n)
}

// hopOf is a relay's hop, when it has a usable one.
func (s *Server) hopOf(n *store.Node, sd store.ShutdownSettings) *store.Node {
	if sd.Hop == 0 || sd.Hop == n.ID {
		return nil
	}
	h, err := s.St.NodeByID(sd.Hop)
	if err != nil || !h.IsRelay() || !h.Enabled || h.Address == "" {
		return nil
	}
	return h
}

// pollAt is how the relay reaches the target's polling carrier straight: by
// the target's own name when it has a real certificate for it, else by
// address with the certificate it serves then pinned.
func (s *Server) pollAt(n *store.Node) (name, pin string) {
	if n.RelayTarget == 0 {
		if env := s.Env(); env.Domain != "" && !env.SelfSigned {
			return env.Domain, ""
		}
		c, _ := s.CertPaths()
		return "", certFileSHA(c)
	}
	t, err := s.St.NodeByID(n.RelayTarget)
	if err != nil {
		return "", ""
	}
	if t.Domain != "" && t.RealCert {
		return t.Domain, ""
	}
	return "", t.Fingerprint // the node's agent certificate, which it serves by address
}

// certFileSHA is the hex SHA-256 of the first certificate in a PEM file.
func certFileSHA(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return ""
	}
	sum := sha256.Sum256(block.Bytes)
	return hex.EncodeToString(sum[:])
}

func budgetOf(sd store.ShutdownSettings) (gb, days int) {
	gb, days = sd.BudgetGB, sd.BudgetDays
	if gb <= 0 {
		gb = defaultBudgetGB
	}
	if days <= 0 {
		days = defaultBudgetDays
	}
	return gb, days
}

func prefOf(bs store.BridgeSettings, kind string) store.BridgeCarrierPref {
	for _, c := range bs.Carriers {
		if c.Kind == kind {
			return c
		}
	}
	return store.BridgeCarrierPref{Kind: kind}
}

// shutdownServer completes a bridge relay's listener config (bridgeServer):
// when each carrier wakes, which budget it counts against, the reverse DNS
// key, a UDP carrier per target address, the polling clients and the hop.
func (s *Server) shutdownServer(n *store.Node, cfg *relay.BridgeServerConfig) {
	bs := n.Bridge()
	sd := bs.Shutdown
	cfg.BudgetGB, cfg.BudgetDays = budgetOf(sd)
	keys := s.shutdownKeys(n.ID)
	cfg.RDNSPub = dnstt.PublicKey(keys.RDNSPriv)
	primary, ips := s.targetAddrs(n, sd)
	hop := s.hopOf(n, sd)
	far := primary // where the carriers that can take the hop come from
	if hop != nil {
		far = hop.Address
	}
	var out []relay.BridgeCarrierSpec
	for _, spec := range cfg.Carriers {
		pref := prefOf(bs, spec.Kind)
		spec.When = pref.When
		switch spec.Kind {
		case "udp":
			if hop == nil && len(ips) > 1 {
				spec.Peers = ips // a carrier per address, each with its budget
			}
			spec.Budget = far
		case "tls-cdn":
			spec.Budget = far
			if bs.TLSDomain != "" {
				spec.Budget = bs.TLSDomain
			}
		case "faketcp", "icmp":
			spec.Budget = primary
		case "rdns":
			spec.Port, spec.Zone, spec.Resolvers = 0, sd.RDNSZone, sd.RDNSResolvers
		case "poll":
			out = append(out, s.pollServerSpecs(n, pref, sd, primary, ips, hop)...)
			continue
		}
		out = append(out, spec)
	}
	cfg.Carriers = out
}

// pollServerSpecs are the relay's polling clients: one through the CDN, one
// through the hop, or one per target address.
func (s *Server) pollServerSpecs(n *store.Node, pref store.BridgeCarrierPref, sd store.ShutdownSettings, primary string, ips []string, hop *store.Node) []relay.BridgeCarrierSpec {
	base := relay.BridgeCarrierSpec{Kind: "poll", Priority: pref.Priority, CapMBps: pref.CapMBps, When: pref.When}
	port := strconv.Itoa(pref.Port)
	if sd.PollCDN != "" {
		base.URL, base.Budget = "https://"+net.JoinHostPort(sd.PollCDN, port), sd.PollCDN
		return []relay.BridgeCarrierSpec{base}
	}
	name, pin := s.pollAt(n)
	base.PinSHA = pin
	if hop != nil || len(ips) < 2 {
		host := name
		if host == "" {
			host = primary
		}
		if host == "" {
			return nil // the target's address is not known yet
		}
		base.URL, base.Budget = "https://"+net.JoinHostPort(host, port), primary
		if hop != nil {
			base.Dial, base.Budget = net.JoinHostPort(hop.Address, port), hop.Address
		} else if name != "" && primary != "" {
			base.Dial = net.JoinHostPort(primary, port)
		}
		return []relay.BridgeCarrierSpec{base}
	}
	out := make([]relay.BridgeCarrierSpec, 0, len(ips))
	for i, ip := range ips {
		sp := base
		host := name
		if host == "" {
			host = ip
		}
		sp.URL, sp.Dial = "https://"+net.JoinHostPort(host, port), net.JoinHostPort(ip, port)
		sp.Lane, sp.Budget, sp.Name = i, ip, "poll "+ip
		out = append(out, sp)
	}
	return out
}

// shutdownClient completes what a target dials a bridge relay with
// (bridgeLinks): budgets, the reverse DNS key, a UDP carrier per address of
// its own, the polling carrier's listener, the hop, and the ports the relay's
// emergency configs reach.
func (s *Server) shutdownClient(n *store.Node, c *relay.BridgeClientConfig) {
	bs := n.Bridge()
	sd := bs.Shutdown
	c.BudgetGB, c.BudgetDays = budgetOf(sd)
	keys := s.shutdownKeys(n.ID)
	c.RDNSPriv = keys.RDNSPriv
	primary, ips := s.targetAddrs(n, sd)
	hop := s.hopOf(n, sd)
	var out []relay.BridgeCarrierSpec
	for _, spec := range c.Carriers {
		pref := prefOf(bs, spec.Kind)
		switch spec.Kind {
		case "udp":
			if hop != nil {
				spec.Dial, spec.Budget = net.JoinHostPort(hop.Address, strconv.Itoa(spec.Port)), hop.Address
			} else if len(ips) > 1 {
				for i, ip := range ips {
					sp := spec
					sp.Budget, sp.Name = ip, "udp "+ip
					if i > 0 {
						sp.Local = ip // the first address is the default route's (behind NAT, maybe not bound)
					}
					out = append(out, sp)
				}
				continue
			} else {
				spec.Budget = primary
			}
		case "tls-cdn":
			spec.Budget = primary
			if bs.TLSDomain != "" {
				spec.Budget = bs.TLSDomain
			} else if hop != nil {
				spec.Dial, spec.Budget = net.JoinHostPort(hop.Address, strconv.Itoa(spec.Port)), hop.Address
			}
		case "faketcp", "icmp":
			spec.Budget = primary
		case "rdns":
			spec.Port, spec.Zone = 53, sd.RDNSZone
		case "poll":
			spec.Priority, spec.CapMBps = pref.Priority, pref.CapMBps
			switch {
			case sd.PollCDN != "":
				spec.Budget = sd.PollCDN // the CDN ends TLS in front, then reaches the target with any certificate
			case hop != nil:
				spec.ServerName, _ = s.pollAt(n)
				spec.Budget = hop.Address
			case len(ips) > 1:
				spec.ServerName, _ = s.pollAt(n)
				spec.Lanes = ips
			default:
				spec.ServerName, _ = s.pollAt(n)
				spec.Budget = primary
			}
		}
		out = append(out, spec)
	}
	c.Carriers = out
	if sd.EmergencyDomain != "" {
		ws, socks := emergencyTargetPorts(n.ID)
		c.Ports = append(c.Ports, ws)
		if sd.EmergencyZone() != "" {
			c.Ports = append(c.Ports, socks)
		}
	}
}

// hopForwards are the forwards relay h runs as other relays' hop: their
// carriers that come from the target (UDP, and the CDN carrier dialled
// straight) go on to them, and their polling requests go on to the target.
func (s *Server) hopForwards(h *store.Node) []relay.Forward { return s.hopForwardsBut(h, 0) }

// hopForwardsBut is hopForwards without relay skip's.
func (s *Server) hopForwardsBut(h *store.Node, skip int64) []relay.Forward {
	if !h.IsRelay() {
		return nil
	}
	list, _ := s.St.Nodes()
	var out []relay.Forward
	for _, a := range list {
		if !a.IsBridge() || !a.Enabled || a.ID == h.ID || a.ID == skip {
			continue
		}
		bs := a.Bridge()
		if bs.Shutdown.Hop != h.ID {
			continue
		}
		out = append(out, s.chainForwards(a, bs)...)
	}
	return out
}

// chainForwards are the forwards relay a needs on its hop.
func (s *Server) chainForwards(a *store.Node, bs store.BridgeSettings) []relay.Forward {
	var out []relay.Forward
	for _, c := range bs.Carriers {
		if !c.On || c.Port <= 0 {
			continue
		}
		at := net.JoinHostPort(a.Address, strconv.Itoa(c.Port))
		switch {
		case c.Kind == "udp":
			out = append(out, relay.Forward{Name: "Bridge chain to " + a.Name + " (UDP)", Listen: c.Port, Network: "udp", Target: at})
		case c.Kind == "tls-cdn" && bs.TLSDomain == "":
			out = append(out, relay.Forward{Name: "Bridge chain to " + a.Name + " (TLS)", Listen: c.Port, Network: "tcp", Target: at})
		case c.Kind == "poll" && bs.Shutdown.PollCDN == "":
			if t := s.targetHost(a); t != "" {
				out = append(out, relay.Forward{Name: "Bridge chain from " + a.Name + " (HTTPS)", Listen: c.Port, Network: "tcp",
					Target: net.JoinHostPort(t, strconv.Itoa(c.Port))})
			}
		}
	}
	return out
}

// ---------------------------------------------------------------- the watch

// netConfig is what a bridge relay watches its network with, and its
// emergency configs (nil for any other server).
func (s *Server) netConfig(n *store.Node) *relay.NetConfig {
	if !n.IsBridge() {
		return nil
	}
	sd := n.Bridge().Shutdown
	cfg := &relay.NetConfig{Mode: sd.Watch}
	if p := s.relayRegion(n); p != nil {
		// sites abroad that are normally reachable from the relay's country, and
		// sites inside it (internal/regions)
		cfg.Foreign, cfg.Domestic = append([]string{}, p.Foreign...), append([]string{}, p.Domestic...)
	}
	if sd.EmergencyDomain != "" {
		keys := s.shutdownKeys(n.ID)
		ws, socks := emergencyTargetPorts(n.ID)
		e := &relay.EmergencyConfig{Domain: sd.EmergencyDomain, HTTPSPort: emergencyPort(sd), WSPort: ws,
			From: sd.EmergencyFrom, Force: sd.EmergencyForce, Email: s.St.GetSetting("acme_email", "")}
		if z := sd.EmergencyZone(); z != "" {
			e.DNSZone, e.DNSPriv, e.DNSPort, e.SocksPort = z, keys.DNSPriv, 53, socks
			if s.seals(n.RelayTarget) { // else nobody there answers
				e.SealedZone, e.SealedPort = sealedZone(z), ws
			}
		}
		cfg.Emergency = e
	}
	return cfg
}

// emergencyInbounds are what server target (0 = this one) serves for the
// emergency configs of the bridge relays in front of it.
func (s *Server) emergencyInbounds(target int64) []engine.EmergencyInbound {
	list, _ := s.St.Nodes()
	out := []engine.EmergencyInbound{}
	for _, n := range list {
		if !n.IsBridge() || !n.Enabled || n.RelayTarget != target {
			continue
		}
		sd := n.Bridge().Shutdown
		if sd.EmergencyDomain == "" {
			continue
		}
		ws, socks := emergencyTargetPorts(n.ID)
		keys := s.shutdownKeys(n.ID)
		e := engine.EmergencyInbound{Relay: n.ID, WSPort: ws, WSPath: keys.WSPath, SealedPath: keys.SealedPath, Decryption: keys.Decryption}
		if z := sd.EmergencyZone(); z != "" {
			e.SocksPort, e.SealedZone, e.SealedKey = socks, sealedZone(z), keys.SealedDNS
		}
		out = append(out, e)
	}
	return out
}

// applyEmergencyHere serves this server's part of its relays' emergency
// configs.
func (s *Server) applyEmergencyHere() {
	if engine.SetEmergencyInbounds(s.emergencyInbounds(0)) && s.Mgr != nil {
		go s.Mgr.Apply()
	}
}

// noteNetState writes a relay's changes of network state to the event log,
// once each.
func (s *Server) noteNetState(n *store.Node, prev, now *relay.NetReport) {
	if now == nil || prev == nil {
		return // the first report after the panel started: what came before is not news
	}
	var last int64
	if len(prev.History) > 0 {
		last = prev.History[len(prev.History)-1].At
	}
	for _, c := range now.History {
		if c.At > last {
			s.St.Log("node", "relay %s: network %s → %s (%s)", n.Name, c.From, c.To, c.Why)
			s.noticeNetState(n, c.From, c.To) // the app's shutdown notice (notify_rules.go)
		}
	}
}

// ---------------------------------------------------------------- configs

// emergencyConfigs are a user's emergency configs: for each bridge relay that
// has them and leads to a server the user may use, HTTPS to the relay's own
// name and (when set) the DNS tunnel under it. They come last, the sealed ones
// before those the relay can read.
func (s *Server) emergencyConfigs(u *store.User) []ConfigEntry {
	var out []ConfigEntry
	for _, e := range s.emergencyFor(u) {
		if l := protocol.Link(e.p, e.in, u, e.env, e.name); l != "" {
			c := ConfigEntry{Preset: e.in.Preset, Name: e.name, Link: l, RelayID: e.relay, Via: "emergency",
				Note: protocol.Details(e.p, e.in, u, e.env)}
			if !e.sealed {
				c.Content = "relay"
			}
			out = append(out, c)
		}
	}
	return out
}

// emergencyItems are the same for the app profiles (the HTTPS one: no app
// profile carries a DNS tunnel).
func (s *Server) emergencyItems(u *store.User) []profileItem {
	var out []profileItem
	for _, e := range s.emergencyFor(u) {
		if e.in.Preset == "vless-ws-tls" {
			out = append(out, profileItem{e.p, e.in, e.name, e.env, "emergency", e.relay})
		}
	}
	return out
}

type emergencyConfig struct {
	p      *protocol.Preset
	in     *store.Inbound
	env    protocol.Env
	name   string
	relay  int64
	sealed bool // the relay cannot read it
}

func (s *Server) emergencyFor(u *store.User) []emergencyConfig {
	if u == nil || u.UUID == "" || !u.CanConnect(time.Now().Unix()) || s.restricted(u) {
		return nil
	}
	list, _ := s.St.Nodes()
	var inbounds []*store.Inbound
	var sealed, open []emergencyConfig
	// a relay's emergency configs answer inside its own country only: a panel
	// that serves several gives each user those of the user's country
	several := len(s.regionsServed()) > 1
	var mine *regions.Profile
	if several {
		mine, _ = s.userRegion(nil, u)
	}
	for _, n := range list {
		if !n.IsBridge() || !n.Enabled {
			continue
		}
		sd := n.Bridge().Shutdown
		if sd.EmergencyDomain == "" {
			continue
		}
		where := s.relayRegion(n)
		if several && mine != nil && where != nil && where.Code != mine.Code {
			continue
		}
		if inbounds == nil {
			inbounds, _ = s.St.Inbounds()
		}
		if !mayUseServer(u, n.RelayTarget, inbounds) {
			continue
		}
		keys := s.shutdownKeys(n.ID)
		domain := sd.EmergencyDomain
		name := sosPrefix(where) + n.Name
		https := func(name, path, key string) emergencyConfig {
			in := &store.Inbound{Preset: "vless-ws-tls", Port: emergencyPort(sd), Enabled: true, NodeID: n.RelayTarget,
				Params: map[string]any{"path": path, "host": domain, "sni": domain, "fp": "chrome"}}
			if key != "" {
				in.Params["encryption"] = key
			}
			return emergencyConfig{protocol.Get(in.Preset), in, protocol.Env{Host: domain, Domain: domain}, name, n.ID, key != ""}
		}
		dns := func(name, zone, priv string, seal bool) emergencyConfig {
			in := &store.Inbound{Preset: "dnstt", Port: 53, Enabled: true, NodeID: n.RelayTarget,
				Params: map[string]any{"xdnsDomain": zone, "resolver": strings.TrimSpace(sd.EmergencyResolver), "publicKey": dnstt.PublicKey(priv)}}
			return emergencyConfig{protocol.Get(in.Preset), in, protocol.Env{Host: n.Address}, name, n.ID, seal}
		}
		ends := s.seals(n.RelayTarget)
		if ends {
			sealed = append(sealed, https(name+" · HTTPS "+sealMark, keys.SealedPath, keys.Encryption))
		}
		open = append(open, https(name+" · HTTPS", keys.WSPath, ""))
		if z := sd.EmergencyZone(); z != "" {
			if ends && s.seals(n.ID) && keys.SealedDNS != "" {
				sealed = append(sealed, dns(name+" · DNS "+sealMark, sealedZone(z), keys.SealedDNS, true))
			}
			open = append(open, dns(name+" · DNS", z, keys.DNSPriv, false))
		}
	}
	return append(sealed, open...)
}

// sealMark ends the name of an emergency config the relay cannot read.
const sealMark = "🔒"

// mayUseServer reports whether u may use a protocol of server target (0 =
// this one): its emergency configs end there.
func mayUseServer(u *store.User, target int64, inbounds []*store.Inbound) bool {
	for _, in := range inbounds {
		if in.Enabled && in.NodeID == target && u.AllowsIn(in) {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------- checks

var netWatchModes = map[string]bool{"": true, "auto": true, "off": true, "normal": true, "filtered": true, "whitelist": true, "ping": true, "shutdown": true}

// settleShutdown checks a bridge relay's shutdown settings and fills what
// must not change once set (the emergency HTTPS port). It returns why they
// cannot be kept, or "".
func (s *Server) settleShutdown(n *store.Node) string {
	if !n.IsBridge() {
		return ""
	}
	bs := n.Bridge()
	sd := &bs.Shutdown
	// typed one per line in the panel: blank lines and commas are not entries
	sd.TargetIPs, sd.RDNSResolvers = listOf(sd.TargetIPs), listOf(sd.RDNSResolvers)
	if !netWatchModes[sd.Watch] {
		return "the network watch is auto, off, or a state to hold (normal, filtered, whitelist, ping, shutdown)"
	}
	for _, c := range bs.Carriers {
		if c.When < 0 || c.When > int(relay.NetShutdown) {
			return fmt.Sprintf("the %s carrier wakes at a network state from 0 (always) to %d (shutdown)", c.Kind, relay.NetShutdown)
		}
	}
	if sd.EmergencyFrom < 0 || sd.EmergencyFrom > int(relay.NetShutdown) {
		return fmt.Sprintf("the emergency configs wake at a network state from 1 to %d", relay.NetShutdown)
	}
	for _, a := range sd.TargetIPs {
		if net.ParseIP(strings.TrimSpace(a)) == nil {
			return fmt.Sprintf("%q is not an address of the server abroad", a)
		}
	}
	for _, r := range sd.RDNSResolvers {
		if _, _, err := net.SplitHostPort(r); err != nil {
			return fmt.Sprintf("resolver %q needs its port, as in 192.0.2.53:53", r)
		}
	}
	if sd.BudgetGB < 0 || sd.BudgetDays < 0 || sd.BudgetDays > 30 {
		return "the volume budget is a number of GB over 1 to 30 days"
	}
	pref := prefOf(bs, "poll")
	if pref.On {
		if pref.Port < 1 || pref.Port > 65535 {
			return "the polling carrier needs the port it listens on abroad (1-65535)"
		}
		if msg := s.targetPortFree(n, pref.Port); msg != "" {
			return msg
		}
		if sd.PollCDN != "" && !validName(sd.PollCDN) {
			return "the polling carrier's CDN name is a domain name, as cdn.example.com"
		}
	}
	if prefOf(bs, "rdns").On {
		if !validName(sd.RDNSZone) {
			return "the reverse DNS carrier needs its zone: a domain whose NS record points at the server abroad"
		}
		if strings.EqualFold(sd.RDNSZone, bs.DNSZone) {
			return "the reverse DNS zone must differ from the DNS carrier's zone (each points at another server)"
		}
	}
	if sd.Hop != 0 {
		if msg := s.checkHop(n, bs); msg != "" {
			return msg
		}
	}
	if sd.EmergencyDomain != "" {
		sd.EmergencyDomain = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(sd.EmergencyDomain), "."))
		if !validName(sd.EmergencyDomain) {
			return "the emergency configs need the relay's own domain name inside its country, as " + s.relayRegion(n).DomainHint()
		}
		if sd.EmergencyPort == 0 {
			// chosen once: saved configs carry it. Which ports the relay forwards
			// is seen without the emergency configs, which would take 443 first.
			was := *n
			before := bs
			before.Shutdown.EmergencyDomain = ""
			was.SetBridge(before)
			sd.EmergencyPort = s.freeEmergencyPort(&was, bs)
		}
		if msg := emergencyPortClash(n, bs, sd.EmergencyPort); msg != "" {
			return msg
		}
	}
	n.SetBridge(bs)
	return ""
}

// listOf is a list typed one entry per line (or with commas), without blanks.
func listOf(in []string) []string {
	var out []string
	for _, line := range in {
		out = append(out, strings.FieldsFunc(line, func(r rune) bool { return r == ',' || r <= ' ' })...)
	}
	return out
}

func validName(name string) bool {
	name = strings.TrimSuffix(strings.TrimSpace(name), ".")
	if name == "" || net.ParseIP(name) != nil || !strings.Contains(name, ".") || len(name) > 253 {
		return false
	}
	for _, l := range strings.Split(name, ".") {
		if l == "" || len(l) > 63 {
			return false
		}
		for _, r := range l {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-') {
				return false
			}
		}
	}
	return true
}

// targetPortFree reports a TCP port of a relay's target that is taken.
func (s *Server) targetPortFree(n *store.Node, port int) string {
	if n.RelayTarget == 0 {
		if pp, _ := strconv.Atoi(s.St.GetSetting("panel_port", "")); pp == port {
			return fmt.Sprintf("port %d is the panel's own port on the server abroad; give the polling carrier another", port)
		}
	} else if t, err := s.St.NodeByID(n.RelayTarget); err == nil && t.AgentPort == port {
		return fmt.Sprintf("port %d is the Dunvex agent of the server abroad; give the polling carrier another", port)
	}
	for _, in := range s.inboundsOn(n.RelayTarget) {
		p := protocol.Get(in.Preset)
		if p != nil && in.Enabled && in.Port == port && strings.Contains(protocol.Networks(p), "tcp") {
			return fmt.Sprintf("port %d is %s's on the server abroad; give the polling carrier another", port, p.Name)
		}
	}
	return ""
}

// checkHop checks that relay n's hop can carry its chain.
func (s *Server) checkHop(n *store.Node, bs store.BridgeSettings) string {
	h, err := s.St.NodeByID(bs.Shutdown.Hop)
	if err != nil || h.ID == n.ID {
		return "the hop is another relay inside the same country"
	}
	if !h.IsRelay() {
		return h.Name + " is not a relay: a hop is a relay inside the same country whose address the server abroad can reach"
	}
	// only the countries the owner set: the network data can misplace an address
	if a, b := regions.Get(n.Country), regions.Get(h.Country); a != nil && b != nil && a.Code != b.Code {
		return fmt.Sprintf("the hop %s stands in %s and this relay in %s: a hop is a relay inside the same country", h.Name, b.Name, a.Name)
	}
	taken := map[string]string{}
	for _, p := range relayOwnPorts(h) {
		taken[fmt.Sprintf("%s/%d", p.network, p.port)] = p.what
	}
	for _, f := range append(s.relayForwards(h), s.hopForwardsBut(h, n.ID)...) {
		for _, nw := range []string{"tcp", "udp"} {
			if fwdHas(f, nw) {
				taken[fmt.Sprintf("%s/%d", nw, f.Listen)] = f.Name
			}
		}
	}
	for _, f := range s.chainForwards(n, bs) {
		if what, ok := taken[fmt.Sprintf("%s/%d", f.Network, f.Listen)]; ok {
			return fmt.Sprintf("the hop %s already uses %s port %d (%s); give the carrier another port", h.Name, strings.ToUpper(f.Network), f.Listen, what)
		}
	}
	return ""
}

// freeEmergencyPort picks the relay's port for the emergency HTTPS config:
// 443 when nothing of the relay's holds it, else another web port.
func (s *Server) freeEmergencyPort(n *store.Node, bs store.BridgeSettings) int {
	for _, p := range []int{443, 8443, 2053, 2083, 2087, 2096, 9443} {
		if emergencyPortClash(n, bs, p) == "" && !s.relayForwardsTCP(n, p) {
			return p
		}
	}
	return 443
}

func (s *Server) relayForwardsTCP(n *store.Node, port int) bool {
	for _, f := range s.relayForwards(n) {
		if f.Listen == port && fwdHas(f, "tcp") {
			return true
		}
	}
	return false
}

func fwdHas(f relay.Forward, network string) bool {
	return f.Network == network || f.Network == "tcp+udp"
}

// emergencyPortClash reports a port of the relay's own the emergency HTTPS
// config would take.
func emergencyPortClash(n *store.Node, bs store.BridgeSettings, port int) string {
	if port < 1 || port > 65535 {
		return "the emergency HTTPS port is between 1 and 65535"
	}
	if port == n.AgentPort {
		return fmt.Sprintf("port %d is the relay's Dunvex agent; give the emergency HTTPS config another port", port)
	}
	if n.Reverse() && n.RelayPort == port {
		return fmt.Sprintf("port %d is the relay's tunnel port; give the emergency HTTPS config another port", port)
	}
	for _, c := range bs.Carriers {
		if c.On && c.Port == port && (c.Kind == "faketcp" || c.Kind == "tls-cdn") {
			return fmt.Sprintf("port %d is the relay's %s carrier; give the emergency HTTPS config another port", port, c.Kind)
		}
		if c.On && c.Port == 53 && (c.Kind == "dns" || c.Kind == "udp") && bs.Shutdown.EmergencyZone() != "" {
			return fmt.Sprintf("the relay's %s carrier is on UDP 53, which the emergency DNS tunnel needs; give the carrier another port", c.Kind)
		}
	}
	return ""
}

// ---------------------------------------------------------------- API

// putNodeNetwork holds a bridge relay's network state or lets go of it, and
// wakes or puts to sleep its emergency configs (PUT /nodes/{id}/network), for
// a test or a shutdown the relay has not seen yet.
func (s *Server) putNodeNetwork(w http.ResponseWriter, r *http.Request) {
	n, err := s.St.NodeByID(pathID(r))
	if err != nil {
		fail(w, 404, "server not found")
		return
	}
	if !n.IsBridge() {
		fail(w, 400, "only a bridge relay watches its network")
		return
	}
	var in struct {
		Watch *string `json:"watch"`
		Force *bool   `json:"emergencyForce"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, 400, "bad request")
		return
	}
	bs := n.Bridge()
	if in.Watch != nil {
		if !netWatchModes[*in.Watch] {
			fail(w, 400, "the network watch is auto, off, or a state to hold (normal, filtered, whitelist, ping, shutdown)")
			return
		}
		bs.Shutdown.Watch = *in.Watch
	}
	if in.Force != nil {
		bs.Shutdown.EmergencyForce = *in.Force
	}
	n.SetBridge(bs)
	if err := s.St.UpdateNode(n); err != nil {
		fail(w, 500, err.Error())
		return
	}
	what := bs.Shutdown.Watch
	if what == "" {
		what = "auto"
	}
	s.St.Log("node", "%s set the network watch of %s to %s (emergency configs forced on: %v)", adminOf(r).Username, n.Name, what, bs.Shutdown.EmergencyForce)
	s.KickNodes()
	inbounds, _ := s.St.Inbounds()
	writeJSON(w, 200, s.viewNode(n, inbounds))
}
