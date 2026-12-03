package server

import (
	"encoding/base64"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"

	"github.com/pedramrj/dunvex/internal/bridge"
	"github.com/pedramrj/dunvex/internal/cdn"
	"github.com/pedramrj/dunvex/internal/dnstt"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/relay"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/util"
)

// relayable reports whether users can reach an inbound through a relay: the
// app must dial an address and port, which the relay then stands in for. A
// CDN address, NaiveProxy (dialled by its domain), the DNS tunnels and the ping
// tunnel (no port to forward) cannot.
func relayable(p *protocol.Preset, in *store.Inbound) bool {
	if p == nil || !in.Enabled {
		return false
	}
	switch p.ID {
	case "naive", "vless-xdns", "dnstt", "slipstream", "vaydns", "vless-xicmp":
		return false
	}
	return strings.TrimSpace(in.Str("address")) == ""
}

// relayPortUse is a port a relay keeps for itself, so no forward may take it.
type relayPortUse struct {
	port    int
	network string // tcp or udp
	what    string // agent, tunnel, bridge-faketcp, bridge-udp, bridge-tls-cdn, bridge-dns
}

// relayOwnPorts are the ports relay n holds itself: its agent (the panel's
// link), a reverse relay's tunnel port, and a Bridge relay's carriers.
func relayOwnPorts(n *store.Node) []relayPortUse {
	out := []relayPortUse{{n.AgentPort, "tcp", "agent"}}
	if n.Reverse() && n.RelayPort > 0 {
		out = append(out, relayPortUse{n.RelayPort, "tcp", "tunnel"})
	}
	if n.IsBridge() {
		for _, c := range n.Bridge().Carriers {
			if !c.On || c.Port <= 0 {
				continue
			}
			switch c.Kind {
			case "faketcp", "tls-cdn":
				out = append(out, relayPortUse{c.Port, "tcp", "bridge-" + c.Kind})
			case "udp", "dns":
				out = append(out, relayPortUse{c.Port, "udp", "bridge-" + c.Kind})
			}
		}
	}
	return append(out, emergencyOwnPorts(n)...)
}

// relayClash names the relay's own port that inbound in would land on through
// relay n (at in.Port + the relay's shift, on the inbound's networks), or "".
// Such an inbound is neither forwarded nor handed out through that relay: the
// forward could not listen, or it would take the relay's agent or a Bridge
// carrier and cut the relay off. The Servers page shows the clash.
func relayClash(n *store.Node, in *store.Inbound, p *protocol.Preset) string {
	listen := in.Port + n.RelayShift
	nets := protocol.Networks(p)
	for _, u := range relayOwnPorts(n) {
		if u.port == listen && strings.Contains(nets, u.network) {
			return u.what
		}
	}
	return ""
}

// relayConflict is an inbound that cannot go through a relay, for the panel.
type relayConflict struct {
	Port int    `json:"port"` // the relay's port it would take
	Name string `json:"name"` // the inbound
	With string `json:"with"` // what holds the port: agent, tunnel, bridge-<carrier>
}

// relayConflicts lists the target's inbounds that clash with relay n's ports.
func relayConflicts(n *store.Node, inbounds []*store.Inbound) []relayConflict {
	if !n.IsRelay() {
		return nil
	}
	var out []relayConflict
	for _, in := range inbounds {
		p := protocol.Get(in.Preset)
		if in.NodeID != n.RelayTarget || !relayable(p, in) {
			continue
		}
		if w := relayClash(n, in, p); w != "" {
			name := in.Remark
			if name == "" {
				name = p.Name
			}
			out = append(out, relayConflict{Port: in.Port + n.RelayShift, Name: name, With: w})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Port < out[j].Port })
	return out
}

// relayTargetHost is the address relay traffic goes to: the server itself,
// never a CDN name in front of it.
func (s *Server) relayTargetHost(target int64, nodes map[int64]*store.Node) string {
	if target == 0 {
		// an IP set in Settings is this server's address; a name there may be a CDN
		if ip := net.ParseIP(strings.TrimSpace(s.St.GetSetting("host", ""))); ip != nil {
			return ip.String()
		}
		if s.Sys != nil {
			if ip := s.Sys.PublicIP(); ip != "" {
				return ip
			}
		}
		return s.Env().Host
	}
	if n := nodes[target]; n != nil && !n.IsRelay() {
		return n.Address
	}
	return ""
}

// relayForwards are the ports relay n forwards: every protocol of its target,
// each on its own port.
func (s *Server) relayForwards(n *store.Node) []relay.Forward {
	nodes := s.nodeMap()
	host := s.relayTargetHost(n.RelayTarget, nodes)
	if host == "" {
		return nil
	}
	inbounds, _ := s.St.Inbounds()
	byPort := map[int]*relay.Forward{}
	names := map[int][]string{}
	for _, in := range inbounds {
		p := protocol.Get(in.Preset)
		if in.NodeID != n.RelayTarget || !relayable(p, in) || relayClash(n, in, p) != "" {
			continue
		}
		listen := in.Port + n.RelayShift
		if listen < 1 || listen > 65535 {
			continue
		}
		network := protocol.Networks(p)
		f := byPort[in.Port]
		if f == nil {
			f = &relay.Forward{Listen: listen, Network: network, Target: net.JoinHostPort(host, strconv.Itoa(in.Port)), Reverse: n.Tunneled(),
				Addr: n.Tunneled() && s.targetKnowsAddr(n.RelayTarget)}
			byPort[in.Port] = f
		} else if f.Network != network {
			f.Network = "tcp+udp" // e.g. Reality on TCP 443 and Hysteria2 on UDP 443
		}
		name := in.Remark
		if name == "" {
			name = p.Name
		}
		names[in.Port] = append(names[in.Port], name)
	}
	out := make([]relay.Forward, 0, len(byPort))
	for port, f := range byPort {
		f.Name = strings.Join(names[port], " + ")
		if r := []rune(f.Name); len(r) > 80 {
			f.Name = string(r[:79]) + "…"
		}
		out = append(out, *f)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Listen < out[j].Listen })
	return out
}

// tunnelLinks are the reverse relays server target (0 = this one) keeps
// links to, each allowed to reach only the ports it relays.
func (s *Server) tunnelLinks(target int64) []relay.TunnelClient {
	list, _ := s.St.Nodes()
	var out []relay.TunnelClient
	for _, n := range list {
		if !n.Reverse() || !n.Enabled || !n.Paired() || n.RelayTarget != target || n.RelayPort == 0 || n.RelaySecret == "" {
			continue
		}
		c := relay.TunnelClient{ID: n.ID, Name: n.Name, Addr: net.JoinHostPort(n.Address, strconv.Itoa(n.RelayPort)), Fingerprint: n.Fingerprint, Secret: n.RelaySecret}
		for _, f := range s.relayForwards(n) {
			_, p, _ := net.SplitHostPort(f.Target)
			port, _ := strconv.Atoi(p)
			c.Ports = append(c.Ports, port)
		}
		out = append(out, c)
	}
	return out
}

// applyTunnels brings this server's own links to its reverse relays and its
// Bridge sessions to its bridge relays in line.
func (s *Server) applyTunnels() {
	if s.Tunnels != nil {
		s.Tunnels.Apply(s.tunnelLinks(0))
		s.Tunnels.ApplyBridges(s.bridgeLinks(0))
	}
	s.applyEmergencyHere()
}

// ---------------------------------------------------------------- Bridge

// bridgeServer is the listener config a bridge relay runs: its carriers, its
// pre-shared key and its own keys.
func (s *Server) bridgeServer(n *store.Node) *relay.BridgeServerConfig {
	if !n.IsBridge() {
		return nil
	}
	cfg := &relay.BridgeServerConfig{PSK: n.RelaySecret, StaticPriv: n.BridgePriv, DNSPriv: n.BridgeDNSPriv,
		Carriers: bridgeSpecs(n, false)}
	for _, c := range cfg.Carriers {
		if c.Kind == "icmp" && c.ServerRequests { // the relay pings first: it needs the target's address
			cfg.TargetIP = s.bridgeTargetAddr(n)
			break
		}
	}
	s.shutdownServer(n, cfg) // dormant carriers, budgets, polling, reverse DNS, the hop
	return cfg
}

// bridgeTargetAddr is the address of the server abroad a bridge relay carries
// to: this server's public IP, or the target node's address.
func (s *Server) bridgeTargetAddr(n *store.Node) string {
	if n.RelayTarget == 0 {
		if s.Sys == nil {
			return "" // the relay learns it from the first session instead
		}
		return s.Sys.PublicIP()
	}
	if t, err := s.St.NodeByID(n.RelayTarget); err == nil {
		return t.Address
	}
	return ""
}

// bridgeLinks are the Bridge sessions server `target` (0 = this one) keeps to
// the bridge relays in front of it, each allowed to reach only its ports.
func (s *Server) bridgeLinks(target int64) []relay.BridgeClientConfig {
	list, _ := s.St.Nodes()
	var out []relay.BridgeClientConfig
	for _, n := range list {
		if !n.IsBridge() || !n.Enabled || !n.Paired() || n.RelayTarget != target || n.BridgePriv == "" {
			continue
		}
		pub, dnsPub, ok := bridgePub(n)
		if !ok {
			continue
		}
		c := relay.BridgeClientConfig{ID: n.ID, Name: n.Name, RelayHost: n.Address, PSK: n.RelaySecret, StaticPub: pub, DNSPub: dnsPub,
			Carriers: bridgeSpecs(n, true)}
		for _, f := range s.relayForwards(n) {
			_, p, _ := net.SplitHostPort(f.Target)
			port, _ := strconv.Atoi(p)
			c.Ports = append(c.Ports, port)
		}
		s.shutdownClient(n, &c) // budgets, polling, reverse DNS, the hop, emergency ports
		out = append(out, c)
	}
	return out
}

// bridgeSpecs turns a relay's carrier preferences into the wire specs. For the
// client side (target) the tls-cdn carrier is pinned to the relay's agent
// certificate when it has no CDN-fronted domain of its own, and carries the
// ECH config when ECH is on (the relay's side needs none: the CDN holds the
// keys and takes ECH off before it reaches the relay).
func bridgeSpecs(n *store.Node, client bool) []relay.BridgeCarrierSpec {
	bs := n.Bridge()
	var specs []relay.BridgeCarrierSpec
	for _, c := range bs.Carriers {
		if !c.On {
			continue
		}
		spec := relay.BridgeCarrierSpec{Kind: c.Kind, Priority: c.Priority, CapMBps: c.CapMBps, Port: c.Port, ServerRequests: c.ServerRequests}
		switch c.Kind {
		case "tls-cdn":
			spec.Path = "/dvxb"
			if bs.TLSDomain != "" {
				spec.ServerName = bs.TLSDomain // a real CDN in front: verify its certificate
			} else if client {
				spec.PinSHA = n.CertSHA256 // no CDN: dial the relay and pin its agent certificate
			}
			if client && bs.ECH != "" {
				spec.ECH, spec.ECHFrom = bridgeECH(bs)
			}
		case "dns":
			spec.Zone = bs.DNSZone
		}
		specs = append(specs, spec)
	}
	return specs
}

// bridgeECH is the ECH config list the target dials the relay's CDN with, and
// where it came from: the owner's, or the CDN's own from the DNS of the CDN
// domain. The CDN changes that one now and then; the lookup is kept and redone
// every half hour, and the link takes a newer one without restarting. Until a
// lookup finds a config it is "": the carrier then waits instead of dialling
// with the name in the clear.
func bridgeECH(bs store.BridgeSettings) (config, from string) {
	switch bs.ECH {
	case store.BridgeECHSet:
		return bs.ECHConfig, bridge.ECHFromSet
	case store.BridgeECHDNS:
		if bs.TLSDomain != "" {
			if e, _ := cdnECH(bs.TLSDomain); e != nil {
				return e.Config, bridge.ECHFromDNS
			}
		}
		return "", bridge.ECHFromDNS
	}
	return "", ""
}

// cleanBridgeECH tidies the CDN settings an owner typed or pasted. An ECH
// config may come as the "ech=" value of a DNS HTTPS record (or the whole
// record), as a PEM block, or broken over lines; only the base64 is kept.
func cleanBridgeECH(bs *store.BridgeSettings) {
	bs.TLSDomain = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(bs.TLSDomain)), ".")
	bs.ECH = strings.ToLower(strings.TrimSpace(bs.ECH))
	if bs.ECH != store.BridgeECHSet {
		bs.ECHConfig = ""
		return
	}
	text := bs.ECHConfig
	if i := strings.Index(text, "-----BEGIN ECHCONFIG-----"); i >= 0 { // a PEM file may hold a private key too
		text = text[i+len("-----BEGIN ECHCONFIG-----"):]
		if j := strings.Index(text, "-----END ECHCONFIG-----"); j >= 0 {
			text = text[:j]
		}
	}
	var parts []string
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "-----") {
			continue // PEM armor
		}
		for _, f := range strings.Fields(line) {
			if v, ok := strings.CutPrefix(f, "ech="); ok {
				bs.ECHConfig = strings.Trim(v, `"'`)
				return
			}
			parts = append(parts, f)
		}
	}
	bs.ECHConfig = strings.Trim(strings.Join(parts, ""), `"'`)
}

// checkBridgeECH validates a bridge relay's ECH settings.
func checkBridgeECH(bs store.BridgeSettings) string {
	switch bs.ECH {
	case "":
		return ""
	case store.BridgeECHDNS, store.BridgeECHSet:
	default:
		return "ECH is off, from the CDN's DNS (dns) or a pasted config (set)"
	}
	cdnOn := false
	for _, c := range bs.Carriers {
		cdnOn = cdnOn || c.Kind == "tls-cdn" && c.On
	}
	if cdnOn && bs.TLSDomain == "" {
		return "ECH needs the CDN domain: ECH hides that name, and without a CDN in front there is none to hide"
	}
	if bs.TLSDomain != "" && !cdn.IsHostname(bs.TLSDomain) {
		return "ECH needs the CDN domain to be a name (cdn.example.com), not an address"
	}
	if bs.ECH == store.BridgeECHSet {
		name, err := bridge.CheckECHConfig(bs.ECHConfig)
		if err != nil {
			return "the ECH config cannot be used: " + err.Error()
		}
		if strings.EqualFold(name, bs.TLSDomain) {
			return "the ECH config's public name is the CDN domain itself, so it would hide nothing: use the CDN's config"
		}
	}
	return ""
}

// bridgePub derives a bridge relay's public keys from its stored private ones.
func bridgePub(n *store.Node) (staticPub, dnsPub string, ok bool) {
	raw, err := base64.StdEncoding.DecodeString(n.BridgePriv)
	if err != nil || len(raw) != 32 {
		return "", "", false
	}
	var priv [32]byte
	copy(priv[:], raw)
	pub, err := bridge.PubFromPriv(priv)
	if err != nil {
		return "", "", false
	}
	return base64.StdEncoding.EncodeToString(pub[:]), dnstt.PublicKey(n.BridgeDNSPriv), true
}

// checkBridge validates a bridge relay's carrier ports (each in range, none on
// the agent's own port, no two carriers on the same port), its zones and ECH.
func checkBridge(n *store.Node) string {
	if !n.IsBridge() {
		return ""
	}
	bs := n.Bridge()
	any := false
	seen := map[int]string{}
	for _, c := range bs.Carriers {
		if !c.On {
			continue
		}
		any = true
		if c.Kind == "icmp" || targetSideCarrier(c.Kind) { // raw sockets, no port; or a port abroad (shutdown.go)
			continue
		}
		if c.Port < 1 || c.Port > 65535 {
			return fmt.Sprintf("the %s carrier needs a port between 1 and 65535", c.Kind)
		}
		if c.Port == n.AgentPort {
			return fmt.Sprintf("port %d is the relay's Dunvex agent; give the %s carrier another port", c.Port, c.Kind)
		}
		if other, ok := seen[c.Port]; ok {
			return fmt.Sprintf("the %s and %s carriers both use port %d", other, c.Kind, c.Port)
		}
		seen[c.Port] = c.Kind
	}
	if !any {
		return "turn on at least one Bridge carrier"
	}
	if bs.DNSZone == "" {
		for _, c := range bs.Carriers {
			if c.Kind == "dns" && c.On {
				return "the DNS carrier needs a tunnel zone (a domain whose NS points at the relay)"
			}
		}
	}
	return checkBridgeECH(bs)
}

// ensureBridgeKeys gives a bridge relay its keys the first time it needs them.
func ensureBridgeKeys(n *store.Node) error {
	if !n.IsBridge() {
		return nil
	}
	if n.RelaySecret == "" {
		n.RelaySecret = util.RandomString(32)
	}
	if n.BridgePriv == "" {
		kp, err := bridge.GenerateKey()
		if err != nil {
			return err
		}
		n.BridgePriv = base64.StdEncoding.EncodeToString(kp.Priv[:])
	}
	if n.BridgeDNSPriv == "" {
		priv, _, err := dnstt.NewKey()
		if err != nil {
			return err
		}
		n.BridgeDNSPriv = priv
	}
	return nil
}

// relaysFor lists the relays users can reach an inbound through.
func relaysFor(in *store.Inbound, p *protocol.Preset, nodes map[int64]*store.Node) []*store.Node {
	if !relayable(p, in) {
		return nil
	}
	var out []*store.Node
	for _, n := range nodes {
		if port := in.Port + n.RelayShift; n.IsRelay() && n.Enabled && n.RelayTarget == in.NodeID && port >= 1 && port <= 65535 && relayClash(n, in, p) == "" {
			if in.NodeID != 0 && nodes[in.NodeID] == nil {
				continue
			}
			out = append(out, n)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// onlyViaRelay reports whether users should get an inbound only through relays.
func onlyViaRelay(relays []*store.Node) bool {
	for _, r := range relays {
		if r.RelayOnly {
			return true
		}
	}
	return false
}

// viaRelay is a copy of an inbound as its users reach it through relay r: the
// same protocol and keys, at the relay's address and port.
func viaRelay(in *store.Inbound, r *store.Node) *store.Inbound {
	c := *in
	c.Port = in.Port + r.RelayShift
	c.Params = make(map[string]any, len(in.Params)+1)
	for k, v := range in.Params {
		c.Params[k] = v
	}
	c.Params["address"] = r.Address
	return &c
}

// relayRemark names a config reached through a relay.
func relayRemark(in *store.Inbound, p *protocol.Preset, title string, r *store.Node) string {
	name := in.Remark
	if name == "" {
		name = p.Name
	}
	if title != "" {
		return title + " · " + r.Name + " · " + name
	}
	return r.Name + " · " + name
}

// checkRelayTarget explains why a node cannot relay to target, or "".
func (s *Server) checkRelayTarget(self, target int64) string {
	if target == 0 {
		return ""
	}
	if target == self {
		return "a relay cannot forward to itself"
	}
	t, err := s.St.NodeByID(target)
	if err != nil {
		return "the relay's target server does not exist"
	}
	if t.IsRelay() {
		return fmt.Sprintf("%s is a relay itself; choose a server that runs protocols", t.Name)
	}
	return ""
}

// targetKnowsAddr reports whether a relay's target reads users' own addresses
// in the tunnel header (v1.39.0 and newer): this server always does, a node
// once it reports such a version. An older target would drop the stream.
func (s *Server) targetKnowsAddr(target int64) bool {
	if target == 0 {
		return true
	}
	l := s.hub().snapshot(target)
	return l.Status != nil && compareVersions(l.Status.Version, "v1.39.0") >= 0
}
