package engine

import (
	"net/netip"
	"sync"
)

// Entry networks put a third party in front of this server (WARP, Psiphon,
// Tor, a Cloudflare tunnel): the address the protocols see is the network's,
// and one app can come from several of them within a minute. For the device
// limit every address of one such network counts as one device.

// cloudflareNets are Cloudflare's published ranges and WARP's egress: WARP
// and MASQUE entries, a tunnel or a Worker that leaves no real address.
var cloudflareNets = mustPrefixes(
	"173.245.48.0/20", "103.21.244.0/22", "103.22.200.0/22", "103.31.4.0/22", "141.101.64.0/18",
	"108.162.192.0/18", "190.93.240.0/20", "188.114.96.0/20", "197.234.240.0/22", "198.41.128.0/17",
	"162.158.0.0/15", "104.16.0.0/13", "104.24.0.0/14", "172.64.0.0/13", "131.0.72.0/22",
	"2400:cb00::/32", "2606:4700::/32", "2803:f800::/32", "2405:b500::/32", "2405:8100::/32",
	"2a06:98c0::/29", "2c0f:f248::/32",
	"104.28.0.0/16", "2a09:bac0::/29", // WARP's egress
)

var torExits struct {
	sync.RWMutex
	set map[netip.Addr]bool
}

// SetTorExits takes the current list of Tor exit addresses.
func SetTorExits(addrs []string) {
	set := make(map[netip.Addr]bool, len(addrs))
	for _, a := range addrs {
		if ip, err := netip.ParseAddr(a); err == nil {
			set[ip.Unmap()] = true
		}
	}
	torExits.Lock()
	torExits.set = set
	torExits.Unlock()
}

// EntryNetwork names the entry network an address belongs to ("" for none).
func EntryNetwork(addr string) string {
	ip, err := netip.ParseAddr(addr)
	if err != nil {
		return ""
	}
	ip = ip.Unmap()
	for _, p := range cloudflareNets {
		if p.Contains(ip) {
			return "cloudflare"
		}
	}
	torExits.RLock()
	tor := torExits.set[ip]
	torExits.RUnlock()
	if tor {
		return "tor"
	}
	return ""
}

func mustPrefixes(list ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(list))
	for i, s := range list {
		out[i] = netip.MustParsePrefix(s)
	}
	return out
}
