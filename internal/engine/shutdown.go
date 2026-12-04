package engine

// What a target abroad serves for its relays' shutdown features, next to its
// own protocols. Both are set by the node agent from what the panel sends, and
// build puts them in place:
//
//   - the zone of a relay's reverse DNS carrier, which joins the shared DNS
//     port 53 beside the server's own DNS tunnels (the Bridge carrier's dnstt
//     server listens on loopback behind it);
//   - the inbounds a relay's emergency configs end in: VLESS over WebSocket and
//     a SOCKS port that signs users in, both on loopback (or on the one address
//     the server is set to listen on, which is where its tunnels dial), where
//     the relay hands the streams it ends. Users count their traffic there as
//     anywhere.

import (
	"net"
	"sort"
	"sync"

	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
)

var shutdownCfg struct {
	mu    sync.Mutex
	zones map[string]string // zone → loopback UDP address
	emerg []EmergencyInbound
}

// SetBridgeZone adds (addr != "") or removes the zone of a Bridge carrier on
// the shared DNS port. It reports whether anything changed (apply again).
func SetBridgeZone(zone, addr string) bool {
	shutdownCfg.mu.Lock()
	defer shutdownCfg.mu.Unlock()
	if shutdownCfg.zones == nil {
		shutdownCfg.zones = map[string]string{}
	}
	if shutdownCfg.zones[zone] == addr {
		return false
	}
	if addr == "" {
		delete(shutdownCfg.zones, zone)
	} else {
		shutdownCfg.zones[zone] = addr
	}
	return true
}

func bridgeZones() map[string]string {
	shutdownCfg.mu.Lock()
	defer shutdownCfg.mu.Unlock()
	out := make(map[string]string, len(shutdownCfg.zones))
	for k, v := range shutdownCfg.zones {
		out[k] = v
	}
	return out
}

// EmergencyInbound is one relay's emergency configs as its target serves them.
type EmergencyInbound struct {
	Relay     int64  `json:"relay"`               // the relay's node id
	WSPort    int    `json:"wsPort"`              // VLESS over WebSocket, loopback
	WSPath    string `json:"wsPath"`              //
	SocksPort int    `json:"socksPort,omitempty"` // SOCKS that signs users in, loopback (0: none)
}

// SetEmergencyInbounds sets the emergency inbounds to serve; it reports
// whether they changed (apply again).
func SetEmergencyInbounds(list []EmergencyInbound) bool {
	sort.Slice(list, func(a, b int) bool { return list[a].Relay < list[b].Relay })
	shutdownCfg.mu.Lock()
	defer shutdownCfg.mu.Unlock()
	same := len(list) == len(shutdownCfg.emerg)
	for i := 0; same && i < len(list); i++ {
		same = list[i] == shutdownCfg.emerg[i]
	}
	shutdownCfg.emerg = append([]EmergencyInbound(nil), list...)
	return !same
}

// emergencyUsers are the users an emergency config lets in: those who may
// connect now and may use a protocol of this server. A child's account is
// left out, as from any protocol the children's rules would not reach.
func emergencyUsers(users []*store.User, inbounds []*store.Inbound, now int64, kidsTag string) []*store.User {
	var out []*store.User
	for _, u := range users {
		if u.Name == HealthName || onNoticeOnly(u) || u.UUID == "" || !u.CanConnect(now) || isKid(u, kidsTag) {
			continue
		}
		for _, in := range inbounds {
			if in.Enabled && in.NodeID == 0 && u.AllowsIn(in) {
				out = append(out, u)
				break
			}
		}
	}
	return out
}

// emergencyInbounds is the Xray side of them, for the users emergencyUsers
// lets in.
// listen is the address the server binds its protocols to ("" = all): a
// relay's tunnel hands streams to that address when it is a single one, else
// to loopback.
func emergencyInbounds(users []*store.User, listen string) []obj {
	host := "127.0.0.1"
	if ip := net.ParseIP(listen); ip != nil && !ip.IsUnspecified() {
		host = ip.String()
	}
	shutdownCfg.mu.Lock()
	list := append([]EmergencyInbound(nil), shutdownCfg.emerg...)
	shutdownCfg.mu.Unlock()
	var clients, accts []obj
	for _, u := range users {
		clients = append(clients, obj{"id": u.UUID, "email": protocol.XrayEmail(u.Name, 0), "level": 0})
		if u.Password != "" {
			accts = append(accts, obj{"user": u.Name, "pass": u.Password})
		}
	}
	var out []obj
	if len(clients) == 0 {
		return nil
	}
	sniff := obj{"enabled": true, "destOverride": []string{"http", "tls", "quic"}, "routeOnly": true}
	for _, e := range list {
		if e.WSPort > 0 {
			out = append(out, obj{"tag": "emergency-ws-" + itoa64(e.Relay), "listen": host, "port": e.WSPort, "protocol": "vless",
				"settings":       obj{"clients": clients, "decryption": "none"},
				"streamSettings": obj{"network": "ws", "security": "none", "wsSettings": obj{"path": e.WSPath}},
				"sniffing":       sniff})
		}
		if e.SocksPort > 0 && len(accts) > 0 {
			out = append(out, obj{"tag": "emergency-socks-" + itoa64(e.Relay), "listen": host, "port": e.SocksPort, "protocol": "socks",
				"settings": obj{"auth": "password", "accounts": accts, "udp": false},
				"sniffing": obj{"enabled": true, "destOverride": []string{"http", "tls"}, "routeOnly": true}})
		}
	}
	return out
}

// onNoticeOnly is a user the panel keeps only for the recharge notice: such a
// user may not use an emergency config either.
func onNoticeOnly(u *store.User) bool {
	for _, t := range u.Tags {
		if t == NoticeTag {
			return true
		}
	}
	return false
}

func itoa64(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
