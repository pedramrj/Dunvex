package protocol

import "github.com/pedramrj/dunvex/internal/store"

// Hysteria2's obfuscation kinds. Salamander hides that the traffic is QUIC;
// Gecko (Hysteria 2.9.2, experimental) is Salamander that also splits the
// handshake into randomly sized, padded pieces.
const (
	ObfsSalamander = "salamander"
	ObfsGecko      = "gecko"
)

// The sizes of Gecko's handshake pieces, Hysteria's own defaults: Xray takes
// them as one range, the other cores and apps as two numbers.
const (
	GeckoMinPacket  = 512
	GeckoMaxPacket  = 1200
	GeckoPacketSize = "512-1200"
)

// ObfsKind is a Hysteria2 inbound's obfuscation: "" (off), salamander or
// gecko. "obfs" turns it on, as before Gecko (an older node reads only that
// and runs Salamander); "obfsType" picks the kind.
func ObfsKind(in *store.Inbound) string {
	if !in.Bool("obfs") {
		return ""
	}
	if in.Str("obfsType") == ObfsGecko {
		return ObfsGecko
	}
	return ObfsSalamander
}

// IsGecko reports whether a config is Hysteria2 with Gecko.
func IsGecko(p *Preset, in *store.Inbound) bool {
	return p != nil && (p.proto == "hysteria" || p.proto == "hysteria2") && ObfsKind(in) == ObfsGecko
}

// salamanderMask is Xray's finalmask for Hysteria2's obfuscation: Gecko is
// Salamander with a packet size (Xray 26.6.1 and newer).
func salamanderMask(password, kind string) obj {
	set := obj{"password": password}
	if kind == ObfsGecko {
		set["packetSize"] = GeckoPacketSize
	}
	return obj{"type": "salamander", "settings": set}
}

// singboxObfs is the obfs of a sing-box Hysteria2, server or app (Gecko:
// sing-box 1.14 and newer).
func singboxObfs(kind, password string) obj {
	o := obj{"type": kind, "password": password}
	if kind == ObfsGecko {
		o["min_packet_size"], o["max_packet_size"] = GeckoMinPacket, GeckoMaxPacket
	}
	return o
}
