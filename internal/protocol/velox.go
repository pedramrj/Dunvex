package protocol

import "github.com/pedramrj/dunvex/internal/store"

// IsVelox reports whether a preset is the Dunvex app's Velox user inbound — the
// phone app's own multi-carrier transport, authenticated per user with a
// userKey. It carries no classic share link; the app reads it from the
// entry-data (the server's veloxEntryFor), so Link returns "" for it.
func IsVelox(p *Preset) bool { return p != nil && p.Engine == "velox" }

// VeloxSocks is the loopback SOCKS inbound a Velox user inbound carries every
// authenticated stream to, so Xray applies the same routing, block_torrent,
// WARP and country-direct rules — and counts the inbound's own bytes — as for
// every other protocol. It has no accounts: who may connect is decided by the
// Velox server from each stream's userKey, exactly as SSHSocks serves the
// built-in SSH server.
func VeloxSocks(in *store.Inbound, port int) map[string]any {
	return obj{"tag": in.Tag(), "listen": "127.0.0.1", "port": port, "protocol": "socks",
		"settings": obj{"auth": "noauth", "udp": true, "ip": "127.0.0.1"},
		"sniffing": obj{"enabled": true, "destOverride": []string{"http", "tls", "quic"}, "routeOnly": true}}
}
