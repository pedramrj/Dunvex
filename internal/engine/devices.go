package engine

import (
	"net"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Device is one address a user connected from.
type Device struct {
	IP       string  `json:"ip"`
	LastSeen int64   `json:"lastSeen"`
	Via      []int64 `json:"via"`                // servers it reached in the window: 0 is this server, others are node ids
	Relay    int64   `json:"relay,omitempty"`    // the relay (node id) it came through last; 0 straight to the server
	Inbounds []int64 `json:"inbounds,omitempty"` // the protocols it used in the window, by inbound id
}

// devices remembers which addresses each user connects from. Xray reports
// them through its stats API; sing-box through its connection log.
type devices struct {
	mu    sync.Mutex
	seen  map[string]map[string]int64           // user → ip → last seen
	via   map[string]map[string]map[int64]int64 // user → ip → server (0 = this one) → last seen
	relay map[string]map[string]int64           // user → ip → the relay it came through last (0: direct)
	inb   map[string]map[string]map[int64]int64 // user → ip → inbound → last seen
	inbR  map[string]map[string]map[int64]int64 // user → ip → inbound → the relay it came through
	sbIn  map[int64]bool                        // inbounds sing-box serves (seen in its log)
	conn  map[string]string                     // sing-box connection id → client ip
	order []string

	// alias turns the loopback address a relayed user reached the protocols
	// from back into the user's own address and the relay (relay.Tunnels)
	alias func(ip string) (real string, relay int64, ok bool)

	// resolve turns a loopback address the edge router dialed from into the
	// real client IP (sing-box sees only the router)
	resolve func(addr string) string

	// slot turns an OpenVPN slot (the user an address's traffic is counted
	// as) into the user holding the address, their device and the inbound
	slot func(name string) (user, ip string, inbound int64, ok bool)
}

func newDevices() *devices {
	return &devices{seen: map[string]map[string]int64{}, via: map[string]map[string]map[int64]int64{},
		relay: map[string]map[string]int64{}, inb: map[string]map[string]map[int64]int64{}, inbR: map[string]map[string]map[int64]int64{},
		sbIn: map[int64]bool{}, conn: map[string]string{}}
}

func (d *devices) see(user, ip string, at int64) { d.seeVia(user, ip, at, 0) }

// seeVia records an address with the server that saw it (0 is this server).
func (d *devices) seeVia(user, ip string, at, server int64) { d.record(user, ip, at, server, 0, 0) }

// record notes that user was at ip, reaching server (0 is this one) through
// inbound (0: not known) and relay (0: straight). A relayed user's loopback
// alias becomes the user's own address and its relay here.
func (d *devices) record(user, ip string, at, server, inbound, relay int64) {
	if d.alias != nil && strings.HasPrefix(ip, "127.77.") {
		if real, rid, ok := d.alias(ip); ok {
			ip, relay = real, rid
		}
	}
	if user == "" || user == HealthName || ip == "" || ip == "127.0.0.1" || ip == "::1" || tunnelID(ip) {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if prev := d.seen[user][ip]; at >= prev {
		ru := d.relay[user]
		if ru == nil {
			ru = map[string]int64{}
			d.relay[user] = ru
		}
		ru[ip] = relay
	}
	if inbound > 0 {
		iu := d.inb[user]
		if iu == nil {
			iu = map[string]map[int64]int64{}
			d.inb[user] = iu
		}
		if iu[ip] == nil {
			iu[ip] = map[int64]int64{}
		}
		if at >= iu[ip][inbound] {
			iu[ip][inbound] = at
			ru := d.inbR[user]
			if ru == nil {
				ru = map[string]map[int64]int64{}
				d.inbR[user] = ru
			}
			if ru[ip] == nil {
				ru[ip] = map[int64]int64{}
			}
			ru[ip][inbound] = relay
		}
	}
	m := d.seen[user]
	if m == nil {
		m = map[string]int64{}
		d.seen[user] = m
	}
	if at > m[ip] {
		m[ip] = at
	}
	vu := d.via[user]
	if vu == nil {
		vu = map[string]map[int64]int64{}
		d.via[user] = vu
	}
	vs := vu[ip]
	if vs == nil {
		vs = map[int64]int64{}
		vu[ip] = vs
	}
	if at > vs[server] {
		vs[server] = at
	}
}

// servers lists the servers that saw user at ip since `since`, this one first.
// The caller holds d.mu.
func (d *devices) servers(user, ip string, since int64) []int64 {
	out := []int64{}
	for s, t := range d.via[user][ip] {
		if t >= since {
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// tunnelID reports a stand-in address of a DNS or ping tunnel client (XDNS,
// xICMP): Xray names each tunnel session fd00::/64 plus its random client ID,
// a new one per connection, so it is no device and must not count as one.
func tunnelID(ip string) bool {
	a := net.ParseIP(ip)
	if a == nil || a.To4() != nil {
		return false
	}
	if a[0] != 0xfd {
		return false
	}
	for _, b := range a[1:8] {
		if b != 0 {
			return false
		}
	}
	return true
}

// list returns the user's addresses seen since `since`, newest first.
func (d *devices) list(user string, since int64) []Device {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := []Device{}
	for ip, t := range d.seen[user] {
		if t >= since {
			out = append(out, Device{IP: ip, LastSeen: t, Via: d.servers(user, ip, since), Relay: d.relay[user][ip], Inbounds: d.inbounds(user, ip, since)})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LastSeen > out[j].LastSeen })
	return out
}

func (d *devices) counts(since int64) map[string]int {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := map[string]int{}
	for u, m := range d.seen {
		nets := map[string]bool{} // an entry network's addresses are one device (entrynets.go)
		for ip, t := range m {
			if t < since {
				continue
			}
			if n := EntryNetwork(ip); n != "" {
				if nets[n] {
					continue
				}
				nets[n] = true
			}
			out[u]++
		}
	}
	return out
}

func (d *devices) prune(before int64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for u, m := range d.seen {
		for ip, t := range m {
			if t < before {
				delete(m, ip)
				delete(d.via[u], ip)
				delete(d.relay[u], ip)
				delete(d.inb[u], ip)
				delete(d.inbR[u], ip)
			}
		}
		for ip, vs := range d.via[u] {
			for s, t := range vs {
				if t < before {
					delete(vs, s)
				}
			}
			if len(vs) == 0 {
				delete(d.via[u], ip)
			}
		}
		if len(m) == 0 {
			delete(d.seen, u)
			delete(d.via, u)
			delete(d.relay, u)
			delete(d.inb, u)
			delete(d.inbR, u)
		}
	}
}

var (
	ansiRe = regexp.MustCompile(`\x1b\[[0-9;]*m`)
	// [3271034497 0ms] inbound/vless[in-3]: [alice] inbound connection to example.com:443
	sbConnRe = regexp.MustCompile(`\[(\d+) [^\]]*\] (inbound|outbound)/[\w-]+\[([^\]]*)\]: (?:\[([^\]]+)\] )?(?:inbound|outbound) (?:packet )?connection (from|to) (\S+)`)
)

// singboxLine reads one sing-box log line. It returns true for per-connection
// lines, which are kept out of the visible log.
func (d *devices) singboxLine(line string) bool {
	m := sbConnRe.FindStringSubmatch(line)
	if m == nil {
		return false
	}
	if m[2] != "inbound" {
		return true
	}
	id, tag, user, dir, addr := m[1], m[3], m[4], m[5], m[6]
	d.mu.Lock()
	if dir == "from" {
		if host, _, err := net.SplitHostPort(addr); err == nil {
			if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() && d.resolve != nil {
				if real := d.resolve(addr); real != "" {
					host = real
				}
			}
			if _, ok := d.conn[id]; !ok {
				d.order = append(d.order, id)
			}
			d.conn[id] = host
			if len(d.order) > 4096 {
				delete(d.conn, d.order[0])
				d.order = d.order[1:]
			}
		}
		d.mu.Unlock()
		return true
	}
	ip := d.conn[id]
	inbound := inboundOfTag(tag)
	if inbound > 0 {
		d.sbIn[inbound] = true
	}
	slot := d.slot
	d.mu.Unlock()
	if slot != nil && strings.HasPrefix(user, "ovpn:") {
		// an OpenVPN tunnel address coming back in to be counted: whoever holds
		// it, from the device the session came from
		var ok bool
		if user, ip, inbound, ok = slot(user); !ok {
			return true
		}
		d.mu.Lock()
		d.sbIn[inbound] = true
		d.mu.Unlock()
	}
	if user != "" && ip != "" {
		d.record(user, ip, time.Now().Unix(), 0, inbound, 0)
	}
	return true
}

// Seen is one address a user connected from.
type Seen struct {
	User     string
	IP       string
	LastSeen int64
	Via      []int64 `json:",omitempty"` // filled by the main server; nodes send their own addresses without it
	Relay    int64   `json:",omitempty"` // the relay it came through (node id), 0 straight
	Inbounds []int64 `json:",omitempty"` // the protocols it used, by inbound id
}

// inbounds lists the inbounds user used at ip since `since`. The caller
// holds d.mu.
func (d *devices) inbounds(user, ip string, since int64) []int64 {
	var out []int64
	for in, t := range d.inb[user][ip] {
		if t >= since {
			out = append(out, in)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// all returns every user's addresses seen since `since`.
func (d *devices) all(since int64) []Seen {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []Seen
	for u, m := range d.seen {
		for ip, t := range m {
			if t >= since {
				out = append(out, Seen{User: u, IP: ip, LastSeen: t, Via: d.servers(u, ip, since), Relay: d.relay[u][ip], Inbounds: d.inbounds(u, ip, since)})
			}
		}
	}
	return out
}

// inboundOfTag reads an inbound's id from its core tag ("in-3"), or 0.
func inboundOfTag(tag string) int64 {
	n, err := strconv.ParseInt(strings.TrimPrefix(tag, "in-"), 10, 64)
	if err != nil || !strings.HasPrefix(tag, "in-") {
		return 0
	}
	return n
}

// ipIn is one address a user used one inbound from.
type ipIn struct {
	ip      string
	inbound int64
	relay   int64
}

// recent lists where user used each inbound since `since` (only inbounds
// keep accepts; nil keeps all): what a collection interval's bytes are
// spread over for the operator stats.
func (d *devices) recent(user string, since int64, keep func(int64) bool) []ipIn {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []ipIn
	for ip, ins := range d.inb[user] {
		for in, t := range ins {
			if t >= since && (keep == nil || keep(in)) {
				r, ok := d.inbR[user][ip][in]
				if !ok {
					r = d.relay[user][ip]
				}
				out = append(out, ipIn{ip: ip, inbound: in, relay: r})
			}
		}
	}
	return out
}

// singBoxInbounds is a copy of the inbounds sing-box serves.
func (d *devices) singBoxInbounds() map[int64]bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make(map[int64]bool, len(d.sbIn))
	for k, v := range d.sbIn {
		out[k] = v
	}
	return out
}
