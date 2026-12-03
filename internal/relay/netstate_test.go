package relay

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"math/big"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/dnstt"
	"github.com/pedramrj/dunvex/internal/dnstt/dnsttclient"
)

func TestClassify(t *testing.T) {
	cases := []struct {
		name  string
		r     Round
		want  NetState
		known bool
	}{
		{"abroad answers", Round{Foreign: 4, ForeignTCP: 4, ForeignTLS: 3, DomesticN: 4, Domestic: 4}, NetNormal, true},
		{"handshakes cut", Round{Foreign: 4, ForeignTCP: 4, ForeignTLS: 1, Reset: 3, DomesticN: 4, Domestic: 4}, NetFiltered, true},
		{"only ping", Round{Foreign: 4, PingN: 3, Ping: 2, DomesticN: 4, Domestic: 4}, NetPing, true},
		{"cut, Bridge out through a hop", Round{Foreign: 4, PingN: 3, DomesticN: 4, Domestic: 3, BridgeUp: true, BridgeVia: " udp rdns"}, NetWhitelist, true},
		{"cut, only DNS", Round{Foreign: 4, PingN: 3, DomesticN: 4, Domestic: 4, LookupN: 2, Lookup: 2, BridgeUp: true, BridgeVia: " rdns"}, NetShutdown, true},
		{"cut, not even DNS", Round{Foreign: 4, PingN: 3, DomesticN: 4, Domestic: 4, LookupN: 2}, NetShutdown, true},
		{"our own network is down", Round{Foreign: 4, PingN: 3, DomesticN: 4, Domestic: 1}, NetNormal, false},
	}
	for _, c := range cases {
		got, known := Classify(c.r)
		if got != c.want || known != c.known {
			t.Errorf("%s: %v %v, want %v %v", c.name, got, known, c.want, c.known)
		}
	}
}

var (
	roundNormal   = Round{Foreign: 4, ForeignTCP: 4, ForeignTLS: 4, DomesticN: 4, Domestic: 4}
	roundShutdown = Round{Foreign: 4, PingN: 3, DomesticN: 4, Domestic: 4, LookupN: 2, Lookup: 2}
	roundBlind    = Round{Foreign: 4, PingN: 3, DomesticN: 4}
)

// A state counts only once it held; going back toward normal holds twice as
// long; a round with no verdict does not move anything.
func TestNetWatchHysteresis(t *testing.T) {
	now := time.Unix(2_000_000, 0)
	var changes []NetState
	w := NewNetWatch(func(s NetState) { changes = append(changes, s) })
	w.now = func() time.Time { return now }
	w.Apply(NetConfig{HoldSec: 60})
	step := func(r Round, d time.Duration) { now = now.Add(d); w.Observe(r) }

	step(roundShutdown, 0)
	step(roundShutdown, 30*time.Second)
	if w.State() != NetNormal {
		t.Fatal("a shutdown counted before it held")
	}
	step(roundBlind, 10*time.Second) // our own network blinked: start over
	step(roundShutdown, 10*time.Second)
	step(roundShutdown, 50*time.Second)
	if w.State() != NetNormal {
		t.Fatal("the hold did not start over after a round with no verdict")
	}
	step(roundShutdown, 15*time.Second)
	if w.State() != NetShutdown {
		t.Fatalf("state %v after the hold", w.State())
	}
	step(roundNormal, 0)
	step(roundNormal, 90*time.Second)
	if w.State() != NetShutdown {
		t.Fatal("back to normal before twice the hold")
	}
	step(roundNormal, 40*time.Second)
	if w.State() != NetNormal {
		t.Fatalf("state %v after twice the hold", w.State())
	}
	if len(changes) != 2 || changes[0] != NetShutdown || changes[1] != NetNormal {
		t.Errorf("changes %v", changes)
	}
	rep := w.Report()
	if len(rep.History) != 2 || rep.History[0].To != "shutdown" || rep.History[0].Why != "detected" || rep.Mode != "auto" {
		t.Errorf("report %+v", rep)
	}
}

// The admin can hold a state to test; letting go returns to what was detected.
func TestNetWatchHeldByAdmin(t *testing.T) {
	var got []NetState
	w := NewNetWatch(func(s NetState) { got = append(got, s) })
	w.Apply(NetConfig{Mode: "shutdown"})
	if w.State() != NetShutdown || len(got) != 1 {
		t.Fatalf("held: %v %v", w.State(), got)
	}
	w.Observe(roundNormal) // probes do not move a held state
	if w.State() != NetShutdown {
		t.Fatal("probes moved a held state")
	}
	w.Apply(NetConfig{Mode: "auto"})
	if w.State() != NetNormal {
		t.Fatalf("released: %v", w.State())
	}
	h := w.Report().History
	if len(h) != 2 || h[0].Why != "held by the admin" || h[1].Why != "released" {
		t.Errorf("history %+v", h)
	}
}

// Carriers that wait for a worse network stay off until it comes.
func TestDormantCarriersWake(t *testing.T) {
	cfg := &BridgeServerConfig{PSK: "k", Carriers: []BridgeCarrierSpec{
		{Kind: "udp", Port: 0, Priority: 10},
		{Kind: "poll", URL: "https://t.example.test", Priority: 8, When: int(NetFiltered)},
	}}
	opts, err := serverCarriers(cfg.atLevel(NetNormal), nil)
	if err != nil || len(opts) != 1 {
		t.Fatalf("normal: %d carriers, %v", len(opts), err)
	}
	opts, err = serverCarriers(cfg.atLevel(NetShutdown), nil)
	if err != nil || len(opts) != 2 || opts[1].Carrier.Name() != "poll" {
		t.Fatalf("shutdown: %d carriers, %v", len(opts), err)
	}
}

func selfCertFor(t *testing.T, name string) *tls.Certificate {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(9), Subject: pkix.Name{CommonName: name}, DNSNames: []string{name}, IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func freePortOn(t *testing.T, network string) int {
	t.Helper()
	if network == "udp" {
		c, err := net.ListenPacket("udp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		return c.LocalAddr().(*net.UDPAddr).Port
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// The emergency configs end the user's HTTPS and DNS tunnel on the relay and
// hand each stream to the target's loopback port over the tunnel.
func TestEmergencyHandsStreamsOn(t *testing.T) {
	cert := selfCertFor(t, "relay.example.ir")
	old := CertFor
	CertFor = func(name string) *tls.Certificate {
		if name == "relay.example.ir" {
			return cert
		}
		return nil
	}
	defer func() { CertFor = old }()
	priv, pub, _ := dnstt.NewKey()
	cfg := EmergencyConfig{Domain: "relay.example.ir", HTTPSPort: freePortOn(t, "tcp"), WSPort: 31001,
		DNSZone: "t.relay.example.ir", DNSPriv: priv, DNSPort: freePortOn(t, "udp"), SocksPort: 31002}
	got := make(chan int, 4)
	open := func(kind byte, port int, src net.IP) (net.Conn, error) {
		got <- port
		a, b := net.Pipe()
		go func() { io.Copy(b, b); b.Close() }()
		return a, nil
	}
	e := startEmergency(cfg, open)
	defer e.stop()
	if e.httpsE != "" || e.dnsE != "" {
		t.Fatalf("not serving: https %q, dns %q", e.httpsE, e.dnsE)
	}

	leaf, _ := x509.ParseCertificate(cert.Certificate[0])
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	c, err := tls.Dial("tcp", "127.0.0.1:"+strconv.Itoa(cfg.HTTPSPort), &tls.Config{ServerName: "relay.example.ir", RootCAs: roots, NextProtos: []string{"http/1.1"}})
	if err != nil {
		t.Fatal(err)
	}
	if c.ConnectionState().NegotiatedProtocol != "http/1.1" {
		t.Errorf("ALPN %q", c.ConnectionState().NegotiatedProtocol)
	}
	echo(t, c, "GET /ws HTTP/1.1\r\n")
	c.Close()
	if p := <-got; p != 31001 {
		t.Errorf("HTTPS went to port %d", p)
	}

	cl, err := dnsttclient.Dial("127.0.0.1:"+strconv.Itoa(cfg.DNSPort), cfg.DNSZone, pub)
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	st, err := cl.Open()
	if err != nil {
		t.Fatal(err)
	}
	echo(t, st, "socks5 hello")
	st.Close()
	select {
	case p := <-got:
		if p != 31002 {
			t.Errorf("DNS went to port %d", p)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the DNS stream never reached the target")
	}
}

func echo(t *testing.T, c io.ReadWriter, msg string) {
	t.Helper()
	if _, err := c.Write([]byte(msg)); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, len(msg))
	if d, ok := c.(interface{ SetReadDeadline(time.Time) error }); ok {
		d.SetReadDeadline(time.Now().Add(30 * time.Second))
	}
	if _, err := io.ReadFull(c, buf); err != nil || string(buf) != msg {
		t.Fatalf("echo %q, %v", buf, err)
	}
}

// They sleep (nothing listens) until the state is bad enough or the admin
// wakes them, and go back to sleep after.
func TestEmergencySleepsUntilNeeded(t *testing.T) {
	r := New(nil)
	defer r.Close()
	port := freePortOn(t, "tcp")
	r.ApplyEmergency(&EmergencyConfig{Domain: "relay.example.ir", HTTPSPort: port, WSPort: 31001})
	listening := func() bool {
		c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(port), time.Second)
		if err == nil {
			c.Close()
		}
		return err == nil
	}
	if listening() || r.EmergencyStat().Awake {
		t.Fatal("awake in a normal network")
	}
	r.SetNetState(NetFiltered)
	if listening() {
		t.Fatal("awake while only filtered")
	}
	r.SetNetState(NetShutdown)
	if !listening() || !r.EmergencyStat().Awake {
		t.Fatal("asleep in a shutdown")
	}
	r.SetNetState(NetNormal)
	if listening() {
		t.Fatal("still awake when the internet came back")
	}
	r.ApplyEmergency(&EmergencyConfig{Domain: "relay.example.ir", HTTPSPort: port, WSPort: 31001, Force: true})
	if !listening() {
		t.Fatal("the admin woke them, yet nothing listens")
	}
}
