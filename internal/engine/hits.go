package engine

// What each operator's traffic rides on. Every collection, the bytes a user
// moved through an inbound are spread over the addresses the user used that
// inbound from (Xray tells bytes per user and inbound, its names carrying the
// inbound; sing-box tells bytes per user, spread over its inbounds the user
// used). The server turns the addresses into operators (offline data) and
// ranks each operator's configs by what actually carries traffic for it.

import "sync"

// Hit is traffic one user moved through one inbound from one address, through
// a relay or not, since the hits were last taken.
type Hit struct {
	User    string `json:"u"`
	IP      string `json:"ip"`
	Inbound int64  `json:"in"`
	Relay   int64  `json:"r,omitempty"` // the relay (node id) it came through, 0 straight
	Bytes   int64  `json:"b"`
}

type userInbound struct {
	user    string
	inbound int64
}

type hitKey struct {
	user, ip       string
	inbound, relay int64
}

// maxHits bounds the hits kept between takes (one per user, address, inbound
// and relay), so a server nobody takes them from does not grow.
const maxHits = 20000

type hitBook struct {
	mu   sync.Mutex
	hits map[hitKey]int64
}

func (h *hitBook) add(k hitKey, b int64) {
	if b <= 0 {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.hits == nil {
		h.hits = map[hitKey]int64{}
	}
	if _, ok := h.hits[k]; !ok && len(h.hits) >= maxHits {
		return
	}
	h.hits[k] += b
}

// addHits spreads this collection's bytes over where they came from: Xray's
// per user and inbound, sing-box's per user over its inbounds the user used
// in the last ten minutes.
func (m *Manager) addHits(now int64, xrUI map[userInbound]int64, sbU map[string]int64) {
	since := now - 600
	spread := func(user string, list []ipIn, bytes int64) {
		if len(list) == 0 || bytes <= 0 {
			return
		}
		share := bytes / int64(len(list))
		for _, p := range list {
			m.hitBook.add(hitKey{user, p.ip, p.inbound, p.relay}, share)
		}
	}
	for k, b := range xrUI {
		in := k.inbound
		spread(k.user, m.dev.recent(k.user, since, func(x int64) bool { return x == in }), b)
	}
	if len(sbU) > 0 {
		sb := m.dev.singBoxInbounds()
		for user, b := range sbU {
			spread(user, m.dev.recent(user, since, func(x int64) bool { return sb[x] }), b)
		}
	}
}

// putHits adds hits that came from a node.
func (m *Manager) putHits(list []Hit) {
	for _, h := range list {
		m.hitBook.add(hitKey{h.User, h.IP, h.Inbound, h.Relay}, h.Bytes)
	}
}

// TakeHits hands out the hits since the last take and starts afresh.
func (m *Manager) TakeHits() []Hit {
	m.hitBook.mu.Lock()
	defer m.hitBook.mu.Unlock()
	out := make([]Hit, 0, len(m.hitBook.hits))
	for k, b := range m.hitBook.hits {
		out = append(out, Hit{User: k.user, IP: k.ip, Inbound: k.inbound, Relay: k.relay, Bytes: b})
	}
	m.hitBook.hits = nil
	return out
}
