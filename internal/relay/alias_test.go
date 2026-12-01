package relay

import (
	"net"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A relayed user's address rides in the stream header; this server reaches
// its protocol from a loopback address of that user's own, and maps it back to
// the user's address and relay. A relay that sends no address (an older one)
// still works, from the usual loopback address.
func TestTunnelCarriesUserAddress(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	from := make(chan string, 4)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			from <- c.RemoteAddr().(*net.TCPAddr).IP.String()
			c.Close()
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port
	tun := NewTunnels("")
	allowed := map[int]bool{port: true}

	open := func(src net.IP) string {
		relaySide, serverSide := net.Pipe()
		go tun.serveStream(serverSide, allowed, "Tehran", 7)
		relaySide.Write(streamHeader('t', port, src))
		defer relaySide.Close()
		select {
		case ip := <-from:
			return ip
		case <-time.After(5 * time.Second):
			t.Fatal("the protocol was never reached")
		}
		return ""
	}

	user := net.ParseIP("203.0.113.5")
	alias := open(user)
	if !strings.HasPrefix(alias, "127.77.") {
		t.Fatalf("reached the protocol from %s, not a user alias", alias)
	}
	real, relayID, ok := tun.ResolveAlias(alias)
	if !ok || real != "203.0.113.5" || relayID != 7 {
		t.Fatalf("alias %s → %q %d %v", alias, real, relayID, ok)
	}
	if again := open(user); again != alias {
		t.Fatalf("the same user got another alias: %s then %s", alias, again)
	}
	if other := open(net.ParseIP("2001:db8::9")); other == alias || !strings.HasPrefix(other, "127.77.") {
		t.Fatalf("an IPv6 user: %s", other)
	}
	if plain := open(nil); plain != "127.0.0.1" {
		t.Fatalf("an older relay's stream came from %s", plain)
	}
	if _, _, ok := tun.ResolveAlias("127.0.0.1"); ok {
		t.Fatal("an address that is no alias resolved")
	}
}

func TestStreamHeader(t *testing.T) {
	if h := streamHeader('u', 443, nil); string(h[:1]) != "u" || len(h) != 3 || int(h[1])<<8|int(h[2]) != 443 {
		t.Fatalf("plain header %v", h)
	}
	h := streamHeader('t', 2053, net.ParseIP("198.51.100.4"))
	if h[0] != 'T' || h[3] != 4 || net.IP(h[4:8]).String() != "198.51.100.4" {
		t.Fatalf("header with address %v", h)
	}
	if h6 := streamHeader('u', 1, net.ParseIP("2001:db8::1")); h6[0] != 'U' || h6[3] != 16 || len(h6) != 20 {
		t.Fatalf("IPv6 header %v", h6)
	}
}

// The alias pool hands out distinct addresses and takes back the oldest when full.
func TestAliasPool(t *testing.T) {
	a := newAliases()
	seen := map[string]bool{}
	for i := 0; i < 600; i++ {
		ip := net.ParseIP("10.0." + strconv.Itoa(i/250) + "." + strconv.Itoa(i%250+1))
		al := a.get(ip, 1).String()
		if seen[al] || strings.HasSuffix(al, ".0") {
			t.Fatalf("alias %s handed out twice or ends in .0", al)
		}
		seen[al] = true
	}
}
