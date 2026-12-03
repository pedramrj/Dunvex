package protocol

import (
	"fmt"
	"strings"

	"github.com/pedramrj/dunvex/internal/store"
)

// The panel's TCP port (usually 443) is shared through the edge router: a TLS
// handshake that names a Reality inbound's SNI goes to that inbound, everything
// else reaches the panel, which sends the CDN protocols' requests on by their
// paths (front.go). UDP never clashes with the panel, so UDP protocols
// (Hysteria2, TUIC, WireGuard, mKCP) may use the same port number as well.

// CanSharePanelPort reports whether a preset may use the panel's port.
func CanSharePanelPort(p *Preset) bool {
	return p != nil && (p.Network == "udp" || SNIRouted(p) || PathRouted(p))
}

// SNIRouted reports whether the edge router can tell this protocol apart by
// the server name in its TLS hello: Reality, the Telegram proxy's fake TLS,
// and TrustTunnel (its hostname).
func SNIRouted(p *Preset) bool {
	return p != nil && p.Network == "tcp" && (p.Security == "reality" || p.Security == "faketls" || p.Engine == "trusttunnel")
}

// IsTrustTunnel reports whether p is TrustTunnel.
func IsTrustTunnel(p *Preset) bool { return p != nil && p.Engine == "trusttunnel" }

// leavesUDP: on the panel's port TrustTunnel's TCP side is behind the router,
// so a UDP protocol may hold the port's UDP side (TrustTunnel then has no QUIC).
func leavesUDP(p, q *Preset) bool {
	return IsTrustTunnel(p) && q.Network == "udp" || IsTrustTunnel(q) && p.Network == "udp"
}

// UDPHolder names the UDP protocol that holds the UDP side of port on server
// nodeID, or "". except skips the inbound being edited.
func UDPHolder(list []*store.Inbound, nodeID int64, port int, except int64) string {
	for _, in := range list {
		if in.ID == except || in.NodeID != nodeID || in.Port != port || !in.Enabled {
			continue
		}
		if q := Get(in.Preset); q != nil && q.Network == "udp" {
			return q.Name
		}
	}
	return ""
}

// SharedSNI is the server name that routes a shared Reality inbound.
// Transport is the preset's transport: raw, xhttp, grpc, ws, httpupgrade, kcp, hysteria...
func (p *Preset) Transport() string { return p.transport }

// Proto is the preset's protocol as the cores name it: vless, trojan, vmess,
// shadowsocks, hysteria, tuic, wireguard, amneziawg, mieru, ssh...
func (p *Preset) Proto() string { return p.proto }

func SharedSNI(in *store.Inbound) string {
	return strings.ToLower(strings.TrimSpace(in.Str("sni")))
}

// PortConflict explains why an inbound of preset p (with Reality server name sni)
// cannot listen on port, or returns "". except skips the inbound being edited.
func PortConflict(list []*store.Inbound, panelPort, port int, except int64, p *Preset, sni string) string {
	if port < 1 || port > 65535 {
		return "port must be between 1 and 65535"
	}
	onPanel := port == panelPort
	if onPanel && !CanSharePanelPort(p) {
		return fmt.Sprintf("port %d is the panel's port: only Reality, TrustTunnel, the Telegram proxy, the CDN protocols and UDP protocols can share it", port)
	}
	sni = strings.ToLower(strings.TrimSpace(sni))
	if onPanel && SNIRouted(p) && sni == "" {
		return "a protocol on the panel's port needs an SNI (server name)"
	}
	if onPanel && PathRouted(p) && sni == "" {
		return "a CDN protocol on the panel's port needs its own path (or gRPC service name)"
	}
	for _, in := range list {
		if in.ID == except || in.Port != port {
			continue
		}
		q := Get(in.Preset)
		if q == nil {
			return fmt.Sprintf("port %d is already used", port)
		}
		if HoldsNoPort(p) || HoldsNoPort(q) {
			continue // xICMP listens on no port: its number only appears in links
		}
		if p != nil && !sameNetwork(p, q) {
			continue // TCP and UDP on one port number do not clash
		}
		if DNSRouted(p) && DNSRouted(q) {
			// DNS tunnels share a UDP port by their tunnel domains (sni here)
			switch d := XDNSDomain(in); {
			case sni == "" || d == "":
				return fmt.Sprintf("DNS tunnels that share port %d each need their tunnel domain; set it first", port)
			case d == strings.Trim(sni, "."):
				return fmt.Sprintf("%s on port %d already uses the tunnel domain %s; each DNS tunnel needs its own", q.Name, port, d)
			}
			continue
		}
		if onPanel && p != nil && leavesUDP(p, q) {
			continue // TrustTunnel's TCP is behind the router; the UDP protocol keeps UDP
		}
		if PathRouted(p) && PathRouted(q) {
			// one front takes the TLS and tells them apart by path
			if o := FrontPath(q, in); o == "" || sni == "" {
				return fmt.Sprintf("CDN protocols that share port %d each need their own path (or gRPC service name)", port)
			} else if pathsOverlap(strings.ToLower(o), sni) {
				return fmt.Sprintf("%s on port %d already uses the path %s; each protocol on a shared port needs its own", q.Name, port, o)
			}
			continue
		}
		if onPanel && (PathRouted(p) && SNIRouted(q) || SNIRouted(p) && PathRouted(q)) {
			continue // Reality and the like by SNI, the CDN protocols by path behind the panel
		}
		if onPanel && SNIRouted(p) && SNIRouted(q) {
			if SharedSNI(in) == sni {
				return fmt.Sprintf("%s on port %d already uses the SNI %s; pick another SNI", q.Name, port, sni)
			}
			continue // the router tells them apart by SNI
		}
		return fmt.Sprintf("port %d is already used by %s", port, q.Name)
	}
	return ""
}

// PanelPortConflict explains why the panel cannot move to port, or returns "".
func PanelPortConflict(list []*store.Inbound, port int) string {
	if port < 1 || port > 65535 {
		return "port must be between 1 and 65535"
	}
	seen := map[string]string{}
	var paths []string
	for _, in := range list {
		if in.Port != port {
			continue
		}
		q := Get(in.Preset)
		if PathRouted(q) {
			path := FrontPath(q, in)
			if path == "" {
				return fmt.Sprintf("%s on port %d has no path; set one first", q.Name, port)
			}
			for _, o := range paths {
				if pathsOverlap(strings.ToLower(o), strings.ToLower(path)) {
					return fmt.Sprintf("two CDN protocols on port %d use the path %s; change one first", port, o)
				}
			}
			paths = append(paths, path)
			continue
		}
		if !CanSharePanelPort(q) {
			name := in.Preset
			if q != nil {
				name = q.Name
			}
			return fmt.Sprintf("port %d is used by %s, which cannot share the panel's port; move it first", port, name)
		}
		if q.Network == "tcp" {
			sni := SharedSNI(in)
			if sni == "" {
				return fmt.Sprintf("%s on port %d has no SNI; set one first", q.Name, port)
			}
			if other, dup := seen[sni]; dup {
				return fmt.Sprintf("%s and %s on port %d use the same SNI %s; change one first", other, q.Name, port, sni)
			}
			seen[sni] = q.Name
		}
	}
	return ""
}

// sameNetwork reports whether two presets listen on the same kind of socket
// (TrustTunnel uses both TCP and UDP on its port).
// Networks is what an inbound of p listens on: tcp, udp or tcp+udp.
func Networks(p *Preset) string {
	switch {
	case p.Network == "udp":
		return "udp"
	case p.alsoUDP:
		return "tcp+udp"
	}
	return "tcp"
}

func sameNetwork(p, q *Preset) bool {
	return p.Network == q.Network || p.alsoUDP && q.Network == "udp" || q.alsoUDP && p.Network == "udp"
}

// UsesPort reports whether one of the inbounds listens on port.
func UsesPort(list []*store.Inbound, port int) bool {
	for _, in := range list {
		if in.Port == port {
			return true
		}
	}
	return false
}
