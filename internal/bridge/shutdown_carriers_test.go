package bridge

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"io"
	"math/big"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/dnstt"
	"github.com/xtaci/smux"
)

// pairWith brings up a relay (Bridge server, srv carriers) and a target
// (Bridge client, cli carriers), like bridgePair but with any carriers.
func pairWith(t *testing.T, srv, cli []CarrierOpt) (relay *smux.Session, targetAccept func() (*smux.Stream, error), stop func()) {
	t.Helper()
	psk := []byte("bridge-shutdown-carriers-test-key")
	kp, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	ln, err := Listen(Config{PSK: psk, Static: kp, Carriers: srv})
	if err != nil {
		t.Fatal(err)
	}
	type accepted struct {
		s   *smux.Session
		err error
	}
	acc := make(chan accepted, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			acc <- accepted{err: err}
			return
		}
		s, err := smux.Client(c, smuxCfg())
		acc <- accepted{s: s, err: err}
	}()
	conn, err := Dial(Config{PSK: psk, ServerPub: kp.Pub, Carriers: cli}, 20*time.Second)
	if err != nil {
		ln.Close()
		t.Fatalf("dial: %v", err)
	}
	tsess, err := smux.Server(conn, smuxCfg())
	if err != nil {
		t.Fatal(err)
	}
	var a accepted
	select {
	case a = <-acc:
	case <-time.After(45 * time.Second):
		t.Fatalf("relay never accepted the link; relay %+v; target %+v", ln.Stats(), conn.Stats())
	}
	if a.err != nil {
		t.Fatal(a.err)
	}
	return a.s, tsess.AcceptStream, func() { a.s.Close(); tsess.Close(); conn.Close(); ln.Close() }
}

// echoOver sends n random bytes from the relay through the link and checks the
// target echoes them back unchanged.
func echoOver(t *testing.T, relay *smux.Session, accept func() (*smux.Stream, error), n int) {
	t.Helper()
	go func() {
		st, err := accept()
		if err != nil {
			return
		}
		io.Copy(st, st)
		st.Close()
	}()
	st, err := relay.OpenStream()
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	want := make([]byte, n)
	rand.Read(want)
	go st.Write(want)
	got := make([]byte, n)
	st.SetReadDeadline(time.Now().Add(60 * time.Second))
	if _, err := io.ReadFull(st, got); err != nil {
		t.Fatalf("echo: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("echo came back different")
	}
}

func freeTCP(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	a := l.Addr().String()
	l.Close()
	return a
}

// selfCert makes a certificate for name and its SHA-256 pin.
func selfCert(t *testing.T, name string) (tls.Certificate, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: name}, DNSNames: []string{name},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(der)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, hex.EncodeToString(sum[:])
}

// The polling carrier in its real roles: the relay makes the requests, the
// target answers them and still starts the handshake.
func TestPollCarrierLink(t *testing.T) {
	cert, pin := selfCert(t, "cdn.example.test")
	addr := freeTCP(t)
	path := DerivePollPath([]byte("x"))
	srv := NewPollServer(addr, path, &cert, true)
	_, port, _ := net.SplitHostPort(addr)
	cli, err := NewPollClient("https://cdn.example.test:"+port+path, addr, pin)
	if err != nil {
		t.Fatal(err)
	}
	relay, accept, stop := pairWith(t, []CarrierOpt{{Carrier: cli, Priority: 10}}, []CarrierOpt{{Carrier: srv, Priority: 10}})
	defer stop()
	echoOver(t, relay, accept, 300<<10)
	if srv.peer.Load() == nil {
		t.Error("the target never bound the relay's session")
	}
}

// Anything but a POST to the secret path looks like a plain web server.
func TestPollServerLooksPlain(t *testing.T) {
	addr := freeTCP(t)
	s := NewPollServer(addr, "/assets/abc.js", nil, false)
	s.hold = 200 * time.Millisecond // this server's own: never a value that another test's server may still be reading
	if err := s.Start(func([]byte, any) {}); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	base := "http://" + addr
	for _, c := range []struct{ method, path string }{{"GET", "/"}, {"GET", "/assets/abc.js"}, {"POST", "/other"}} {
		req, _ := http.NewRequest(c.method, base+c.path, strings.NewReader(strings.Repeat("a", 32)))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 404 || !strings.Contains(string(b), "nginx") {
			t.Errorf("%s %s: %d %q, want nginx's 404", c.method, c.path, resp.StatusCode, b)
		}
	}
	// a poll with no frames is held, then answered empty: nothing for a stranger
	start := time.Now()
	resp, err := http.Post(base+"/assets/abc.js", "application/octet-stream", bytes.NewReader(make([]byte, pollSIDLen)))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || len(b) != 0 || time.Since(start) < 150*time.Millisecond {
		t.Errorf("empty poll: %d, %d bytes after %v", resp.StatusCode, len(b), time.Since(start))
	}
	// a server that does not start the handshake never sends to an unbound session
	if err := s.Send([]byte("hello")); err != errNoPeer {
		t.Errorf("unbound send: %v, want errNoPeer", err)
	}
}

// The relay can reach the target through a hop: it connects to the hop's
// address while the TLS name and Host stay the target's domain.
func TestPollCarrierThroughHop(t *testing.T) {
	cert, pin := selfCert(t, "cdn.example.test")
	addr := freeTCP(t)
	path := DerivePollPath([]byte("y"))
	srv := NewPollServer(addr, path, &cert, true)
	hop, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer hop.Close()
	var hopped sync.WaitGroup
	go func() {
		for {
			c, err := hop.Accept()
			if err != nil {
				return
			}
			hopped.Add(1)
			go func() {
				defer hopped.Done()
				u, err := net.Dial("tcp", addr)
				if err != nil {
					c.Close()
					return
				}
				go io.Copy(u, c)
				io.Copy(c, u)
				c.Close()
				u.Close()
			}()
		}
	}()
	cli, err := NewPollClient("https://cdn.example.test"+path, hop.Addr().String(), pin)
	if err != nil {
		t.Fatal(err)
	}
	relay, accept, stop := pairWith(t, []CarrierOpt{{Carrier: cli, Priority: 10}}, []CarrierOpt{{Carrier: srv, Priority: 10}})
	defer stop()
	echoOver(t, relay, accept, 64<<10)
}

// The reverse DNS carrier: the target answers for the zone, the relay asks
// (here the "resolver" is the target's own address, as a resolver would reach it).
func TestReverseDNSLink(t *testing.T) {
	if testing.Short() {
		t.Skip("slow: data in DNS queries")
	}
	priv, pub, err := dnstt.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	addr := freeUDP(t)
	zone := "r.example.test"
	srv := NewReverseDNSServer(addr, priv, zone)
	cli := NewReverseDNSClient([]string{addr}, zone, pub)
	if cli.Name() != "rdns" || srv.Name() != "rdns" {
		t.Fatalf("names %q %q", cli.Name(), srv.Name())
	}
	relay, accept, stop := pairWith(t, []CarrierOpt{{Carrier: cli, Priority: 5}}, []CarrierOpt{{Carrier: srv, Priority: 5}})
	defer stop()
	echoOver(t, relay, accept, 8<<10)
}

// A node that already answers DNS on port 53 takes the zone onto its shared
// port: the carrier then listens on loopback and hands the zone over.
func TestReverseDNSZoneHook(t *testing.T) {
	priv, _, _ := dnstt.NewKey()
	var gotZone, gotAddr string
	released := false
	DNSZoneHook = func(zone, addr string) func() {
		gotZone, gotAddr = zone, addr
		return func() { released = true }
	}
	defer func() { DNSZoneHook = nil }()
	s := NewReverseDNSServer(":53", priv, "r.example.test")
	if err := s.Start(func([]byte, any) {}); err != nil {
		t.Fatal(err)
	}
	if gotZone != "r.example.test" || !strings.HasPrefix(gotAddr, "127.0.0.1:") {
		t.Errorf("hook got %q %q", gotZone, gotAddr)
	}
	if s.Up() {
		t.Error("up with no stream open: the handshake would go nowhere")
	}
	s.Close()
	if !released {
		t.Error("the zone was not handed back on close")
	}
}

// Each peer address gets its own carrier on the shared UDP port.
func TestUDPServersSplitByAddress(t *testing.T) {
	addr := freeUDP(t)
	subs := NewUDPServers(addr, []string{"127.0.0.2"})
	if len(subs) != 2 || subs[0].Name() != "udp 127.0.0.2" || subs[1].Name() != "udp" {
		t.Fatalf("carriers: %d", len(subs))
	}
	got := make(chan string, 4)
	for i, u := range subs {
		i := i
		if err := u.Start(func(f []byte, src any) { got <- string(f) + "@" + string(rune('0'+i)) }); err != nil {
			t.Skipf("cannot bind: %v", err)
		}
		defer u.Close()
	}
	for _, from := range []string{"127.0.0.2", "127.0.0.1"} {
		c, err := NewUDPClientFrom(from, addr)
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Start(func([]byte, any) {}); err != nil {
			t.Skipf("cannot send from %s: %v", from, err)
		}
		c.Send([]byte(from))
		c.Close()
	}
	want := map[string]bool{"127.0.0.2@0": true, "127.0.0.1@1": true}
	for i := 0; i < 2; i++ {
		select {
		case g := <-got:
			if !want[g] {
				t.Errorf("datagram went to the wrong carrier: %s", g)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("a datagram never arrived")
		}
	}
}

func TestBudgetRollsOver(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	b := NewBudget("203.0.113.7", 1000, 24*time.Hour)
	b.now = func() time.Time { return now }
	b.start = now
	b.Add(600)
	now = now.Add(12 * time.Hour)
	b.Add(500)
	if !b.Spent() || b.Used() != 1100 {
		t.Fatalf("used %d, spent %v", b.Used(), b.Spent())
	}
	now = now.Add(13 * time.Hour) // the first 600 left the window
	if b.Used() != 500 || b.Spent() {
		t.Fatalf("after a day: used %d", b.Used())
	}
	now = now.Add(72 * time.Hour)
	if b.Used() != 0 {
		t.Fatalf("after days asleep: used %d", b.Used())
	}
}

type fakeUp struct{ name string }

func (f fakeUp) Name() string                  { return f.name }
func (f fakeUp) Send([]byte) error             { return nil }
func (f fakeUp) Start(func([]byte, any)) error { return nil }
func (f fakeUp) SetPeer(any)                   {}
func (f fakeUp) Up() bool                      { return true }
func (f fakeUp) Close() error                  { return nil }

// The scheduler spreads volume to the address with room, passes over one
// whose budget is spent, and still uses it when it is all that is left.
func TestPickHonoursBudgets(t *testing.T) {
	set := NewBudgets(1000, time.Hour)
	a, b := set.For("198.51.100.1"), set.For("198.51.100.2")
	if set.For("198.51.100.1") != a {
		t.Fatal("one address, two budgets")
	}
	tr := &Transport{carriers: []*carrierState{{c: fakeUp{"udp a"}, priority: 10, budget: a}, {c: fakeUp{"udp b"}, priority: 10, budget: b}}}
	a.Add(500)
	if i := tr.pick(100); i != 1 {
		t.Errorf("picked %d: the address with more room should go first", i)
	}
	b.Add(1000)
	if i := tr.pick(100); i != 0 {
		t.Errorf("picked %d past a spent budget", i)
	}
	a.Add(600)
	if i := tr.pick(100); i < 0 {
		t.Error("every budget spent: the link must still carry on")
	}
	st := tr.Stats()
	if st[0].Address != "198.51.100.1" || st[0].BudgetLimit != 1000 || st[0].BudgetUsed != 1100 {
		t.Errorf("stats: %+v", st[0])
	}
}

// Two target addresses, two lanes: the volume each way spreads over both, and
// what the target sends goes back over the lane (address) it came by.
func TestPollLanesSpreadVolume(t *testing.T) {
	cert, pin := selfCert(t, "cdn.example.test")
	addr := freeTCP(t)
	path := DerivePollPath([]byte("z"))
	lanes := NewPollServers(addr, path, &cert, true, 2)
	_, port, _ := net.SplitHostPort(addr)
	url := "https://cdn.example.test:" + port + path
	relaySet, targetSet := NewBudgets(1<<20, time.Hour), NewBudgets(1<<20, time.Hour)
	var srv, cli []CarrierOpt
	for i, key := range []string{"192.0.2.1", "192.0.2.2"} {
		c, err := NewPollClient(url, addr, pin)
		if err != nil {
			t.Fatal(err)
		}
		srv = append(srv, CarrierOpt{Carrier: c.Lane(i).Named("poll " + key), Priority: 10, Budget: relaySet.For(key)})
		cli = append(cli, CarrierOpt{Carrier: lanes[i].Named("poll " + key), Priority: 10, Budget: targetSet.For(key)})
	}
	relay, accept, stop := pairWith(t, srv, cli)
	defer stop()
	echoOver(t, relay, accept, 1<<20)
	for _, set := range []*Budgets{relaySet, targetSet} {
		for _, key := range []string{"192.0.2.1", "192.0.2.2"} {
			if used := set.For(key).Used(); used < 100<<10 {
				t.Errorf("%s carried only %d bytes: the volume did not spread", key, used)
			}
		}
	}
}

// Lanes that start while their port already answers: another lane brought the
// server up and the relay polls all the time, so a lane is asked before and
// while it starts. Each lane still takes its own frames and only those, and
// under -race nothing reads a lane's receiver while its Start sets it.
func TestPollLanesStartWhileServing(t *testing.T) {
	const n = 4
	addr := freeTCP(t)
	path := DerivePollPath([]byte("lanes"))
	lanes := NewPollServers(addr, path, nil, false, n)
	var got [n]atomic.Int64 // frames each lane took from its own client
	var strays atomic.Int64 // frames a lane took that were meant for another
	recvFor := func(lane int) func([]byte, any) {
		return func(f []byte, _ any) {
			if len(f) == 1 && int(f[0]) == lane {
				got[lane].Add(1)
			} else {
				strays.Add(1)
			}
		}
	}
	if err := lanes[0].Start(recvFor(0)); err != nil { // the port's server comes up with lane 0
		t.Fatal(err)
	}
	defer func() {
		for _, l := range lanes {
			l.Close()
		}
	}()
	var clients []*PollClient
	for i := 1; i < n; i++ {
		c, err := NewPollClient("http://"+addr+path, "", "")
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Lane(i).Start(func([]byte, any) {}); err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		clients = append(clients, c)
	}
	stop, fed := make(chan struct{}), make(chan struct{})
	go func() { // each client keeps sending its lane's number
		defer close(fed)
		for {
			for i, c := range clients {
				c.Send([]byte{byte(i + 1)})
			}
			select {
			case <-stop:
				return
			case <-time.After(time.Millisecond):
			}
		}
	}()
	defer func() { close(stop); <-fed }()
	waitFor(t, "every lane to be polled before it starts", func() bool {
		for _, l := range lanes[1:] {
			l.mu.Lock()
			polled := len(l.sess) > 0
			l.mu.Unlock()
			if !polled {
				return false
			}
		}
		return true
	})
	var wg sync.WaitGroup
	for i := 1; i < n; i++ {
		wg.Add(1)
		go func() { // the other lanes start together
			defer wg.Done()
			if err := lanes[i].Start(recvFor(i)); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	waitFor(t, "every lane to take its own frames", func() bool {
		for i := 1; i < n; i++ {
			if got[i].Load() == 0 {
				return false
			}
		}
		return true
	})
	if s := strays.Load(); s > 0 {
		t.Errorf("%d frames went to the wrong lane", s)
	}
}
