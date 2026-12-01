package bridge

import (
	"net"
	"sync"
	"testing"
)

// hintCarrier records the peer hints the Transport hands it.
type hintCarrier struct {
	pipeCarrier
	mu    sync.Mutex
	hints []string
}

func (h *hintCarrier) HintPeer(ip net.IP) {
	h.mu.Lock()
	h.hints = append(h.hints, ip.String())
	h.mu.Unlock()
}

func (h *hintCarrier) got() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.hints...)
}

type peerIPSrc struct{ ip net.IP }

func (s peerIPSrc) PeerIP() net.IP { return s.ip }

// An Init that authenticates on one carrier hands its source IP to the other
// carriers that want it (the relay-side ICMP requester), never to the carrier it
// came in on, and only for direct sources: a CDN's or resolver's address is not
// the peer's.
func TestHintPeers(t *testing.T) {
	a, b := &hintCarrier{}, &hintCarrier{}
	tr := &Transport{carriers: []*carrierState{{c: a}, {c: b}}}

	tr.hintPeers(0, &net.UDPAddr{IP: net.ParseIP("203.0.113.7"), Port: 3478})
	if g := b.got(); len(g) != 1 || g[0] != "203.0.113.7" {
		t.Fatalf("udp source: other carrier got %v", g)
	}
	if g := a.got(); len(g) != 0 {
		t.Fatalf("the carrier the Init came in on was hinted: %v", g)
	}

	tr.hintPeers(1, peerIPSrc{net.ParseIP("198.51.100.9")}) // fake-TCP's source
	if g := a.got(); len(g) != 1 || g[0] != "198.51.100.9" {
		t.Fatalf("fake-TCP source: %v", g)
	}

	tr.hintPeers(0, "a websocket from the CDN")
	tr.hintPeers(0, &net.TCPAddr{IP: net.ParseIP("104.16.0.1"), Port: 443})
	if g := b.got(); len(g) != 1 {
		t.Fatalf("a CDN-side source became a hint: %v", g)
	}
}
