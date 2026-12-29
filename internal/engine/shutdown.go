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
//     anywhere. The relay can read what passes on these; the sealed ones beside
//     them are encrypted up to here: VLESS Encryption inside the WebSocket, and
//     a DNS tunnel server of this server's own behind the relay's port 53.

import (
	"net"
	"sort"
	"strconv"
	"sync"

	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
)

// emergencyKey sets the loopback ports behind an emergency door apart from the
// other internal ports (m.internalPort).
const emergencyKey = int64(1) << 43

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
	// the sealed HTTPS one, told apart by its path on the same port ("": none)
	SealedPath string `json:"sealedPath,omitempty"`
	Decryption string `json:"decryption,omitempty"`
	// the sealed DNS one: the zone whose queries the relay passes on, to UDP
	// WSPort, and its dnstt private key (hex)
	SealedZone string `json:"sealedZone,omitempty"`
	SealedKey  string `json:"sealedKey,omitempty"`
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

// emergencyHost is where a relay's tunnel hands streams to: the address the
// server binds its protocols to when that is a single one, else loopback.
func emergencyHost(listen string) string {
	if ip := net.ParseIP(listen); ip != nil && !ip.IsUnspecified() {
		return ip.String()
	}
	return "127.0.0.1"
}

// emergencyInbounds is the Xray side of them, for the users emergencyUsers
// lets in. listen is the address the server binds its protocols to ("" = all),
// port finds a free loopback port that stays the same for a key.
func emergencyInbounds(users []*store.User, listen string, port func(key int64) int) []obj {
	host := emergencyHost(listen)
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
		ws := func(name, at string, port int, path, dec string, behind bool) obj {
			stream := obj{"network": "ws", "security": "none", "wsSettings": obj{"path": path}}
			if behind {
				stream["sockopt"] = obj{"acceptProxyProtocol": true} // the user's address, from the door
			}
			return obj{"tag": name + itoa64(e.Relay), "listen": at, "port": port, "protocol": "vless",
				"settings": obj{"clients": clients, "decryption": dec}, "streamSettings": stream, "sniffing": sniff}
		}
		switch {
		case e.WSPort <= 0:
		case e.SealedPath != "" && e.Decryption != "":
			// Xray takes either sealed or plain users on one inbound, and the relay
			// (an older one too) hands both lines to one port: a door that knows no
			// user sends each on by its path
			plain, sealed := port(emergencyKey+2*e.Relay), port(emergencyKey+2*e.Relay+1)
			to := func(p int) string { return "127.0.0.1:" + strconv.Itoa(p) }
			out = append(out, obj{"tag": "emergency-door-" + itoa64(e.Relay), "listen": host, "port": e.WSPort, "protocol": "vless",
				"settings": obj{"clients": []obj{}, "decryption": "none", "fallbacks": []obj{
					{"path": e.SealedPath, "dest": to(sealed), "xver": 2}, {"dest": to(plain), "xver": 2}}},
				"streamSettings": obj{"network": "raw", "security": "none"}},
				ws("emergency-ws-", "127.0.0.1", plain, e.WSPath, "none", true),
				ws("emergency-sealed-", "127.0.0.1", sealed, e.SealedPath, e.Decryption, true))
		default:
			out = append(out, ws("emergency-ws-", host, e.WSPort, e.WSPath, "none", false))
		}
		if e.SocksPort > 0 && len(accts) > 0 {
			out = append(out, obj{"tag": "emergency-socks-" + itoa64(e.Relay), "listen": host, "port": e.SocksPort, "protocol": "socks",
				"settings": obj{"auth": "password", "accounts": accts, "udp": false},
				"sniffing": obj{"enabled": true, "destOverride": []string{"http", "tls"}, "routeOnly": true}})
		}
	}
	return out
}

// emergencyDNS are the sealed DNS lines: a dnstt server for each relay's zone,
// on loopback, whose streams go to the same SOCKS port as the ones the relay
// ends itself. They stand under the relay's number, negative: no inbound has it.
func emergencyDNS(plans map[int64]dnsttPlan, listen string) map[int64]dnsttPlan {
	host := emergencyHost(listen)
	shutdownCfg.mu.Lock()
	defer shutdownCfg.mu.Unlock()
	for _, e := range shutdownCfg.emerg {
		if e.SealedZone == "" || e.SealedKey == "" || e.WSPort <= 0 || e.SocksPort <= 0 {
			continue
		}
		if plans == nil {
			plans = map[int64]dnsttPlan{}
		}
		plans[-e.Relay] = dnsttPlan{key: e.SealedKey, domain: e.SealedZone,
			upstream: net.JoinHostPort(host, strconv.Itoa(e.SocksPort)), listen: net.JoinHostPort(host, strconv.Itoa(e.WSPort))}
	}
	return plans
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
