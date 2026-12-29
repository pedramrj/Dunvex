package relay

import (
	"io"
	"net"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/dnstt"
	"github.com/pedramrj/dunvex/internal/dnstt/dnsttclient"
)

// The sealed DNS line ends on the target, whose key the relay does not have:
// the relay passes its queries on as they come. The line users saved before
// ends on the relay as it always did, on the same port 53.
func TestSealedDNSPassesTheRelayUnopened(t *testing.T) {
	relayKey, relayPub, _ := dnstt.NewKey()
	targetKey, targetPub, _ := dnstt.NewKey()
	const zone, sealed = "t.relay.example.ir", "s.t.relay.example.ir"

	// the target: its own DNS tunnel server on loopback
	up, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer up.Close()
	go func() {
		for {
			c, err := up.Accept()
			if err != nil {
				return
			}
			go func() { io.Copy(c, c); c.Close() }()
		}
	}()
	udp, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()
	key, _ := dnstt.DecodeKey(targetKey)
	go dnstt.Run(key, sealed, up.Addr().String(), udp)
	port := udp.LocalAddr().(*net.UDPAddr).Port

	target := NewTunnels("127.0.0.1")
	ended := make(chan int, 8) // the streams the relay opened itself
	var mu sync.Mutex
	var passed []net.Conn
	open := func(kind byte, p int, src net.IP) (net.Conn, error) {
		a, b := net.Pipe()
		if kind == 't' {
			ended <- p
			go func() { io.Copy(b, b); b.Close() }()
			return a, nil
		}
		go target.serveStream(b, map[int]bool{port: true}, "Tehran", 1)
		if _, err := a.Write(streamHeader(kind, p, src)); err != nil {
			return nil, err
		}
		mu.Lock()
		passed = append(passed, a)
		mu.Unlock()
		return a, nil
	}
	cfg := EmergencyConfig{DNSZone: zone, DNSPriv: relayKey, DNSPort: freePortOn(t, "udp"), SocksPort: 31002, SealedZone: sealed, SealedPort: port}
	e := startEmergency(cfg, open)
	defer e.stop()
	if e.dnsE != "" {
		t.Fatalf("not serving: %s", e.dnsE)
	}
	at := "127.0.0.1:" + strconv.Itoa(cfg.DNSPort)

	far, err := dnsttclient.Dial(at, sealed, targetPub)
	if err != nil {
		t.Fatal(err)
	}
	defer far.Close()
	say := func(c *dnsttclient.Client, msg string) {
		t.Helper()
		st, err := c.Open()
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		echo(t, st, msg)
	}
	say(far, "to the server abroad")
	select {
	case p := <-ended:
		t.Fatalf("the relay opened the sealed line and sent it to port %d", p)
	default:
	}

	// a tunnel that broke is opened again by the next query
	mu.Lock()
	n := len(passed)
	for _, c := range passed {
		c.Close()
	}
	mu.Unlock()
	if n == 0 {
		t.Fatal("nothing went through the tunnel")
	}
	say(far, "and again, after the tunnel broke")

	old, err := dnsttclient.Dial(at, zone, relayPub)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	say(old, "the line from before")
	select {
	case p := <-ended:
		if p != 31002 {
			t.Errorf("the line from before went to port %d", p)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the line from before never reached the target")
	}
}
