//go:build linux

package bridge

import (
	"net"
	"testing"
)

func icmpPeer(c Carrier) string {
	p := c.(*icmpCarrier).peer.Load()
	if p == nil {
		return ""
	}
	return p.IP.String()
}

// In relay-sends-requests mode the relay must know where to send before any
// frame arrives: from the config, or else from a session on another carrier.
// No raw socket is opened here (that needs root); only the targeting is tested.
func TestICMPRelayRequesterTarget(t *testing.T) {
	fixed := NewICMPServer(true, 7, "203.0.113.7")
	if got := icmpPeer(fixed); got != "203.0.113.7" {
		t.Fatalf("configured target: %q", got)
	}
	fixed.(*icmpCarrier).HintPeer(net.ParseIP("198.51.100.1"))
	if got := icmpPeer(fixed); got != "203.0.113.7" {
		t.Fatalf("a hint moved the configured target to %q", got)
	}

	learn := NewICMPServer(true, 7, "")
	if got := icmpPeer(learn); got != "" {
		t.Fatalf("no target configured, yet the relay sends to %q", got)
	}
	learn.(*icmpCarrier).HintPeer(net.ParseIP("198.51.100.1"))
	if got := icmpPeer(learn); got != "198.51.100.1" {
		t.Fatalf("hinted target: %q", got)
	}

	// default direction: the relay answers, binding only from ICMP frames
	answerer := NewICMPServer(false, 7, "203.0.113.7")
	answerer.(*icmpCarrier).HintPeer(net.ParseIP("198.51.100.1"))
	if got := icmpPeer(answerer); got != "" {
		t.Fatalf("the answering relay took a target: %q", got)
	}
	// and the abroad side keeps the relay it dialled
	client, err := NewICMPClient("192.0.2.5", true, 7)
	if err != nil {
		t.Fatal(err)
	}
	client.(*icmpCarrier).HintPeer(net.ParseIP("198.51.100.1"))
	if got := icmpPeer(client); got != "192.0.2.5" {
		t.Fatalf("the client's relay moved to %q", got)
	}
}
