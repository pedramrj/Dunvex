package engine

import (
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
)

// OpenVPN runs inside sing-box (protocol/openvpn.go). sing-box does not say
// which user a tunnel's connection belongs to, so each tunnel address is
// counted as a user of its own (a slot) on the way back in through the
// counting inbound, and its log tells who holds each address: the "peer
// connected" line of every session that comes up. That table turns the
// slots' counters and connections into the users' own.

// ovpnCountKey keeps the loopback port of the counting inbound.
const ovpnCountKey = int64(1) << 42

// ovpnCountTag is the counting inbound's tag (not an inbound of the panel).
const ovpnCountTag = "ovpn-count"

// ovpnPart is what the OpenVPN inbounds add to sing-box's config.
type ovpnPart struct {
	endpoints []obj // the servers
	rules     []obj // each tunnel address to its slot, ahead of the routing
	outbounds []obj // the slots, to the counting inbound
	count     obj   // the counting inbound
	names     []string
}

// add puts one OpenVPN inbound in.
func (o *ovpnPart) add(in *store.Inbound, ep obj, port int) {
	rules, outs, users, names := protocol.OpenVPNAccounting(in, port)
	o.endpoints = append(o.endpoints, ep)
	if no := protocol.OpenVPNRefusal(in); no != nil {
		o.rules = append(o.rules, no) // IPv6 out of the tunnel, ahead of the slots
	}
	o.rules = append(o.rules, rules...)
	o.outbounds = append(o.outbounds, outs...)
	o.names = append(o.names, names...)
	if o.count == nil {
		o.count = obj{"type": "socks", "tag": ovpnCountTag, "listen": "127.0.0.1", "listen_port": port, "users": []obj{}}
	}
	o.count["users"] = append(o.count["users"].([]obj), users...)
}

// ovpnProblem says why this server's sing-box cannot serve OpenVPN ("" when
// it can, or when sing-box is not installed yet: its install applies again).
func (m *Manager) ovpnProblem() string {
	if !m.SingBox.Installed() {
		return ""
	}
	v := m.SingBox.Version()
	if v != "" && !versionAtLeast(v, protocol.OvpnSingbox) {
		return "OpenVPN needs sing-box " + protocol.OvpnSingbox + " or newer, and this server runs " + v + ": update sing-box in Settings › Cores"
	}
	if !m.SingBox.HasTag("with_openvpn") || !m.SingBox.HasTag("with_gvisor") {
		return "this server's sing-box was built without OpenVPN: install Dunvex's build in Settings › Cores (update sing-box)"
	}
	return ""
}

// OvpnProblem says why this server cannot run an OpenVPN inbound ("" = it can),
// for the panel to refuse one before it is saved.
func (m *Manager) OvpnProblem() string { return m.ovpnProblem() }

// versionAtLeast compares "1.14.4"-style versions.
func versionAtLeast(have, need string) bool {
	parse := func(v string) (out [3]int) {
		v = strings.TrimPrefix(strings.TrimSpace(v), "v")
		if i := strings.IndexAny(v, "-+ "); i >= 0 {
			v = v[:i]
		}
		for i, part := range strings.SplitN(v, ".", 3) {
			out[i], _ = strconv.Atoi(part)
		}
		return
	}
	h, n := parse(have), parse(need)
	for i := range h {
		if h[i] != n[i] {
			return h[i] > n[i]
		}
	}
	return true
}

// ovpnLease is who holds a tunnel address.
type ovpnLease struct {
	user string // who signed in
	peer string // the device's address and port, as the server saw it
}

// ovpnLine reads sing-box's log lines about OpenVPN. It returns true for the
// lines that stay out of the visible log: each session's start and end (the
// device list shows them) and the tunnels' per-connection lines.
func (m *Manager) ovpnLine(line string) bool {
	if p, up, ok := protocol.ParseOvpnLog(line); ok {
		if up {
			m.ovpnMu.Lock()
			if m.ovpnLeases == nil {
				m.ovpnLeases = map[string]map[netip.Addr]ovpnLease{}
			}
			if m.ovpnLeases[p.Tag] == nil {
				m.ovpnLeases[p.Tag] = map[netip.Addr]ovpnLease{}
			}
			// kept after the session ends: its last bytes are collected
			// later, and the address goes to someone else only with a new line
			m.ovpnLeases[p.Tag][p.IP] = ovpnLease{user: p.User, peer: p.Peer}
			m.ovpnMu.Unlock()
			if host, _, err := net.SplitHostPort(p.Peer); err == nil {
				m.dev.record(p.User, host, time.Now().Unix(), 0, inboundOfTag(p.Tag), 0)
			}
		}
		return !strings.Contains(line, "abnormally")
	}
	if strings.Contains(line, "endpoint/openvpn-server[") && strings.Contains(line, " connection ") {
		return true
	}
	return strings.Contains(line, "outbound/socks[ovpn:")
}

// ovpnSlot turns a slot's name into the user holding its address now, the
// device they came from (an address, or a relay's alias) and the inbound.
func (m *Manager) ovpnSlot(name string) (user, ip string, inbound int64, ok bool) {
	id, addr, ok := protocol.ParseOvpnSlot(name)
	if !ok {
		return "", "", 0, false
	}
	m.ovpnMu.Lock()
	l, found := m.ovpnLeases["in-"+strconv.FormatInt(id, 10)][addr]
	m.ovpnMu.Unlock()
	if !found {
		return "", "", 0, false
	}
	host, _, err := net.SplitHostPort(l.peer)
	if err != nil {
		host = l.peer
	}
	return l.user, host, id, true
}

// ovpnCounters renames the slots' counters after the users holding their
// addresses; the bytes of an address nobody holds (a log line lost) are
// dropped.
func (m *Manager) ovpnCounters(s map[string]int64) map[string]int64 {
	out := make(map[string]int64, len(s))
	for k, v := range s {
		c, ok := ParseCounter(k)
		if !ok || c.Kind != "user" || !strings.HasPrefix(c.Name, "ovpn:") {
			out[k] += v
			continue
		}
		if user, _, _, ok := m.ovpnSlot(c.Name); ok {
			out["user>>>"+user+">>>traffic>>>"+c.Dir] += v
		}
	}
	return out
}
