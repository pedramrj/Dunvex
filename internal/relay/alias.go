package relay

// Users' own addresses through a tunnel. A reverse or Bridge relay hands this
// server each user's connection inside a stream, so the cores would see every
// relayed user coming from loopback: one "device", no place, no operator. The
// relay now sends the user's address in the stream header, and this server
// reaches its protocols from a loopback address of that user's own
// (127.77.x.y — all of 127.0.0.0/8 is loopback). Xray, sing-box and every
// other core then tell users' devices apart by themselves, and the engine maps
// each alias back to the real address and the relay it came through.

import (
	"net"
	"strings"
	"sync"
	"time"
)

const (
	aliasPrefix = "127.77."
	aliasMax    = 65000 // addresses in 127.77.0.0/16 handed out (x.y never 0)
	aliasIdle   = 24 * time.Hour
)

type aliasEntry struct {
	ip    string
	alias net.IP
	relay int64
	last  int64
}

type aliases struct {
	mu      sync.Mutex
	byIP    map[string]*aliasEntry
	byAlias map[string]*aliasEntry
	next    uint32
}

func newAliases() *aliases {
	return &aliases{byIP: map[string]*aliasEntry{}, byAlias: map[string]*aliasEntry{}}
}

// get returns the loopback address user address ip reaches the protocols
// from, giving it one the first time.
func (a *aliases) get(ip net.IP, relay int64) net.IP {
	if ip == nil {
		return nil
	}
	key := ip.String()
	now := time.Now().Unix()
	a.mu.Lock()
	defer a.mu.Unlock()
	if e := a.byIP[key]; e != nil {
		e.last, e.relay = now, relay
		return e.alias
	}
	var al net.IP
	if len(a.byIP) >= aliasMax {
		// full: take back the address the longest unused
		var old *aliasEntry
		for _, e := range a.byIP {
			if old == nil || e.last < old.last {
				old = e
			}
		}
		delete(a.byIP, old.ip)
		delete(a.byAlias, old.alias.String())
		al = old.alias
	} else {
		for {
			a.next = a.next%aliasMax + 1
			n := a.next + a.next/255 // skip x.y with y == 0
			al = net.IPv4(127, 77, byte(n>>8), byte(n))
			if n&0xff != 0 && a.byAlias[al.String()] == nil {
				break
			}
		}
	}
	e := &aliasEntry{ip: key, alias: al, relay: relay, last: now}
	a.byIP[key], a.byAlias[al.String()] = e, e
	return al
}

// resolve turns an alias back into the user's address and relay.
func (a *aliases) resolve(alias string) (string, int64, bool) {
	if !strings.HasPrefix(alias, aliasPrefix) {
		return "", 0, false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	e := a.byAlias[alias]
	if e == nil {
		return "", 0, false
	}
	return e.ip, e.relay, true
}

// prune forgets addresses not seen for a day.
func (a *aliases) prune() {
	before := time.Now().Add(-aliasIdle).Unix()
	a.mu.Lock()
	defer a.mu.Unlock()
	for k, e := range a.byIP {
		if e.last < before {
			delete(a.byIP, k)
			delete(a.byAlias, e.alias.String())
		}
	}
}

// ResolveAlias reports the user address and relay (node id) behind a loopback
// alias this server dialed its protocols from; ok is false for any other
// address.
func (t *Tunnels) ResolveAlias(ip string) (real string, relay int64, ok bool) {
	return t.alias.resolve(ip)
}

// streamHeader is the header of a carried connection: its kind ('t' TCP, 'u'
// UDP) and port, and, when the server understands it, the user's address
// (kind 'T' or 'U', then the address's length and bytes).
func streamHeader(kind byte, port int, src net.IP) []byte {
	hdr := []byte{kind, byte(port >> 8), byte(port)}
	if src == nil {
		return hdr
	}
	b := src.To4()
	if b == nil {
		b = src.To16()
	}
	if b == nil {
		return hdr
	}
	hdr[0] = kind - 'a' + 'A'
	hdr = append(hdr, byte(len(b)))
	return append(hdr, b...)
}
