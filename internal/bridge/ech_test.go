package bridge

import (
	"bytes"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"math/big"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/cryptobyte"
	"golang.org/x/net/websocket"
)

// The relay's CDN domain and the CDN's public name in these tests.
const (
	echInner  = "relay-cdn.test"
	echPublic = "public-ech.test"
)

// echKey makes an ECH key and its config list for publicName, the way a CDN
// publishes one: DHKEM(X25519, HKDF-SHA256), HKDF-SHA256 with AES-128-GCM.
func echKey(t *testing.T, id uint8, publicName string) ([]byte, tls.EncryptedClientHelloKey) {
	t.Helper()
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	b := cryptobyte.NewBuilder(nil)
	b.AddUint16(0xfe0d)
	b.AddUint16LengthPrefixed(func(b *cryptobyte.Builder) {
		b.AddUint8(id)
		b.AddUint16(0x0020)
		b.AddUint16LengthPrefixed(func(b *cryptobyte.Builder) { b.AddBytes(key.PublicKey().Bytes()) })
		b.AddUint16LengthPrefixed(func(b *cryptobyte.Builder) { b.AddUint16(0x0001); b.AddUint16(0x0001) })
		b.AddUint8(0)
		b.AddUint8LengthPrefixed(func(b *cryptobyte.Builder) { b.AddBytes([]byte(publicName)) })
		b.AddUint16(0)
	})
	cfg := b.BytesOrPanic()
	list := cryptobyte.NewBuilder(nil)
	list.AddUint16LengthPrefixed(func(b *cryptobyte.Builder) { b.AddBytes(cfg) })
	return list.BytesOrPanic(), tls.EncryptedClientHelloKey{Config: cfg, PrivateKey: key.Bytes(), SendAsRetry: true}
}

// testCA signs certificates the dialer trusts through its roots.
type testCA struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
	pool *x509.CertPool
}

func newTestCA(t *testing.T) *testCA {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test CA"}, NotBefore: time.Now().Add(-time.Hour),
		NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return &testCA{cert: cert, key: key, pool: pool}
}

func (ca *testCA) leaf(t *testing.T, name string) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: name}, DNSNames: []string{name},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tpl, ca.cert, &key.PublicKey, ca.key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// fakeCDN is a CDN in front of the relay: it holds the ECH keys, answers for
// the public name and the relay's domain, and echoes WebSocket frames. It keeps
// what came over the wire before TLS (the ClientHello a filter sees) and the
// server names the handshakes asked for.
type fakeCDN struct {
	ln    net.Listener
	mu    sync.Mutex
	wire  []byte   // the first bytes of every connection
	names []string // the server names the handshakes were for
	conns int
}

func newFakeCDN(t *testing.T, ca *testCA, keys []tls.EncryptedClientHelloKey) *fakeCDN {
	t.Helper()
	raw, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeCDN{}
	certs := map[string]tls.Certificate{echInner: ca.leaf(t, echInner), echPublic: ca.leaf(t, echPublic)}
	cfg := &tls.Config{MinVersion: tls.VersionTLS13, NextProtos: []string{"http/1.1"}, EncryptedClientHelloKeys: keys,
		GetCertificate: func(h *tls.ClientHelloInfo) (*tls.Certificate, error) {
			f.mu.Lock()
			f.names = append(f.names, h.ServerName)
			f.mu.Unlock()
			c := certs[h.ServerName]
			return &c, nil
		}}
	f.ln = tls.NewListener(&wireListener{Listener: raw, f: f}, cfg)
	srv := &http.Server{Handler: websocket.Handler(func(ws *websocket.Conn) {
		for {
			var b []byte
			if websocket.Message.Receive(ws, &b) != nil || websocket.Message.Send(ws, b) != nil {
				return
			}
		}
	}), ReadHeaderTimeout: 5 * time.Second}
	go srv.Serve(f.ln)
	t.Cleanup(func() { srv.Close() })
	return f
}

func (f *fakeCDN) seen() (wire []byte, names []string, conns int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]byte(nil), f.wire...), append([]string(nil), f.names...), f.conns
}

// wireListener keeps the first bytes each connection sends.
type wireListener struct {
	net.Listener
	f *fakeCDN
}

func (l *wireListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err == nil {
		l.f.mu.Lock()
		l.f.conns++
		l.f.mu.Unlock()
		c = &wireConn{Conn: c, f: l.f}
	}
	return c, err
}

type wireConn struct {
	net.Conn
	f    *fakeCDN
	kept int
}

func (c *wireConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if c.kept < 4096 && n > 0 {
		c.f.mu.Lock()
		c.f.wire = append(c.f.wire, p[:n]...)
		c.f.mu.Unlock()
		c.kept += n
	}
	return n, err
}

// dialCDN starts a CDN carrier to f for the relay's domain with ECH state st.
func dialCDN(t *testing.T, f *fakeCDN, ca *testCA, st *ECHState) (*TLSCDNDialer, chan []byte) {
	t.Helper()
	d, err := NewTLSCDNClient("wss://"+echInner+"/dvxb", echInner, st, "")
	if err != nil {
		t.Fatal(err)
	}
	d.addr, d.roots = f.ln.Addr().String(), ca.pool // the test's CDN, the test's CA
	got := make(chan []byte, 4)
	if err := d.Start(func(b []byte, _ any) { got <- append([]byte(nil), b...) }); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d, got
}

// waitFor polls cond for up to 10 seconds.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

// roundTrip sends a frame over the carrier and waits for the CDN's echo.
func roundTrip(t *testing.T, d *TLSCDNDialer, got chan []byte) {
	t.Helper()
	waitFor(t, "the carrier to come up", d.Up)
	if err := d.Send([]byte("frame")); err != nil {
		t.Fatal(err)
	}
	select {
	case b := <-got:
		if string(b) != "frame" {
			t.Fatalf("echo: %q", b)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no echo through the carrier")
	}
}

// With ECH the CDN carrier dials the relay's CDN domain, but a filter sees only
// the public name in the ClientHello, and the panel learns the CDN took ECH
// from the handshake itself.
func TestCDNCarrierECHAccepted(t *testing.T) {
	ca := newTestCA(t)
	list, key := echKey(t, 1, echPublic)
	f := newFakeCDN(t, ca, []tls.EncryptedClientHelloKey{key})
	st := NewECHState(base64.StdEncoding.EncodeToString(list), ECHFromSet)
	if s := st.Status(); s.State != ECHNew || s.PublicName != echPublic {
		t.Fatalf("before a dial: %+v", s)
	}
	d, got := dialCDN(t, f, ca, st)
	roundTrip(t, d, got)
	if s := st.Status(); s.State != ECHAccepted || s.PublicName != echPublic || s.Source != ECHFromSet || s.Error != "" || s.At == 0 {
		t.Fatalf("status: %+v", s)
	}
	wire, names, _ := f.seen()
	if !bytes.Contains(wire, []byte(echPublic)) {
		t.Error("the ClientHello does not carry the public name")
	}
	if bytes.Contains(wire, []byte(echInner)) {
		t.Error("the relay's CDN domain crossed the wire in the clear")
	}
	if len(names) == 0 || names[len(names)-1] != echInner {
		t.Errorf("the CDN did not get the inner name: %v", names)
	}
}

// When the CDN has rotated its keys it refuses the old config and hands back
// a newer one: the carrier checks it, dials again at once with it, keeps using
// it, and says the panel's config is out of date.
func TestCDNCarrierECHRotated(t *testing.T) {
	ca := newTestCA(t)
	oldList, _ := echKey(t, 1, echPublic)
	newList, newKey := echKey(t, 2, echPublic)
	f := newFakeCDN(t, ca, []tls.EncryptedClientHelloKey{newKey})
	old64 := base64.StdEncoding.EncodeToString(oldList)
	st := NewECHState(old64, ECHFromSet)
	d, got := dialCDN(t, f, ca, st)
	roundTrip(t, d, got)
	if s := st.Status(); s.State != ECHRotated || s.Source != ECHFromCDN || s.PublicName != echPublic {
		t.Fatalf("status: %+v", s)
	}
	if att := st.next(); att.from != ECHFromCDN || !bytes.Equal(att.list, newList) {
		t.Fatalf("the next dial does not use the CDN's newer config: from %q", att.from)
	}
	// the panel sending its old config again changes nothing ...
	st.SetBase(old64, ECHFromSet)
	if att := st.next(); att.from != ECHFromCDN {
		t.Fatalf("the same old config replaced the CDN's newer one: from %q", att.from)
	}
	// ... and a newer one from the CDN's DNS is what the next dial uses
	st.SetBase(base64.StdEncoding.EncodeToString(newList), ECHFromDNS)
	if s := st.Status(); s.State != ECHNew || s.Source != ECHFromDNS {
		t.Fatalf("after the panel's new config: %+v", s)
	}
	if wire, _, _ := f.seen(); bytes.Contains(wire, []byte(echInner)) {
		t.Error("the relay's CDN domain crossed the wire in the clear")
	}
}

// When the CDN refuses ECH with nothing newer (the config expired, or ECH is
// off for the name), the carrier stays down and says so. It never dials with
// the relay's CDN domain in the clear.
func TestCDNCarrierECHRejectedStaysDown(t *testing.T) {
	ca := newTestCA(t)
	list, _ := echKey(t, 1, echPublic)
	f := newFakeCDN(t, ca, nil) // a CDN with ECH off for the name
	st := NewECHState(base64.StdEncoding.EncodeToString(list), ECHFromSet)
	d, _ := dialCDN(t, f, ca, st)
	waitFor(t, "the refusal", func() bool { return st.Status().State == ECHRejected })
	if s := st.Status(); !strings.Contains(s.Error, "expired") || s.PublicName != echPublic {
		t.Fatalf("status: %+v", s)
	}
	time.Sleep(1500 * time.Millisecond) // a retry or two
	if d.Up() {
		t.Fatal("the carrier came up without ECH")
	}
	if e := d.lastError(); e == nil || !strings.Contains(e.msg, "ECH") {
		t.Fatalf("the carrier's last error does not say why: %+v", e)
	}
	wire, names, _ := f.seen()
	if bytes.Contains(wire, []byte(echInner)) {
		t.Error("the relay's CDN domain crossed the wire in the clear")
	}
	for _, n := range names {
		if n != echPublic {
			t.Fatalf("a handshake asked for %q", n)
		}
	}
}

// Without a config to dial with (the panel has not found the CDN's yet) the
// carrier waits: it does not connect at all.
func TestCDNCarrierECHWaitsForConfig(t *testing.T) {
	ca := newTestCA(t)
	list, key := echKey(t, 1, echPublic)
	f := newFakeCDN(t, ca, []tls.EncryptedClientHelloKey{key})
	st := NewECHState("", ECHFromDNS)
	if s := st.Status(); s.State != ECHWaiting || s.Source != ECHFromDNS {
		t.Fatalf("status: %+v", s)
	}
	d, got := dialCDN(t, f, ca, st)
	time.Sleep(300 * time.Millisecond)
	if _, _, conns := f.seen(); conns != 0 || d.Up() {
		t.Fatalf("the carrier connected without a config (%d connections)", conns)
	}
	if e := d.lastError(); e == nil || e.msg != errNoECHConfig.Error() {
		t.Fatalf("last error: %+v", e)
	}
	st.SetBase(base64.StdEncoding.EncodeToString(list), ECHFromDNS)
	roundTrip(t, d, got) // the next try (within two seconds) takes it
	if s := st.Status(); s.State != ECHAccepted || s.Source != ECHFromDNS {
		t.Fatalf("status: %+v", s)
	}
}

// ECH is TLS 1.3 only, never goes with a pinned certificate, and hides a name,
// so an address alone cannot have it.
func TestCDNCarrierECHSettings(t *testing.T) {
	list, _ := echKey(t, 1, echPublic)
	st := NewECHState(base64.StdEncoding.EncodeToString(list), ECHFromSet)
	d, err := NewTLSCDNClient("wss://"+echInner+":2083/dvxb", echInner, st, "")
	if err != nil {
		t.Fatal(err)
	}
	if c := d.tlsConfig(list); c.MinVersion != tls.VersionTLS13 || !bytes.Equal(c.EncryptedClientHelloConfigList, list) || c.InsecureSkipVerify {
		t.Fatalf("TLS with ECH: min %x, list %d bytes, skip verify %v", c.MinVersion, len(c.EncryptedClientHelloConfigList), c.InsecureSkipVerify)
	}
	if c := d.tlsConfig(nil); c.MinVersion != tls.VersionTLS12 || c.EncryptedClientHelloConfigList != nil {
		t.Fatal("TLS without ECH changed")
	}
	if _, err := NewTLSCDNClient("wss://198.51.100.7:2083/dvxb", "198.51.100.7", st, ""); err == nil {
		t.Error("ECH was taken with only an address")
	}
	if _, err := NewTLSCDNClient("wss://"+echInner+":2083/dvxb", echInner, st, strings.Repeat("ab", 32)); err == nil {
		t.Error("ECH was taken with a pinned certificate")
	}
	if _, err := NewTLSCDNClient("wss://198.51.100.7:2083/dvxb", "198.51.100.7", nil, strings.Repeat("ab", 32)); err != nil {
		t.Errorf("a pinned carrier without ECH: %v", err)
	}
}

// The panel checks an ECH config the way a dial will use it.
func TestCheckECHConfig(t *testing.T) {
	list, _ := echKey(t, 1, echPublic)
	if name, err := CheckECHConfig(" " + base64.StdEncoding.EncodeToString(list) + "\n"); err != nil || name != echPublic {
		t.Fatalf("a good config: %q, %v", name, err)
	}
	// a config with a KEM Go cannot use (0x0012: DHKEM(P-521)) is no config at all
	bad := append([]byte(nil), list...)
	bad[7], bad[8] = 0x00, 0x12
	for in, want := range map[string]string{
		"":                   "no ECH config",
		"not base64 at all!": "not base64",
		base64.StdEncoding.EncodeToString([]byte("hello")):            "",
		base64.StdEncoding.EncodeToString(bad):                        "",
		base64.StdEncoding.EncodeToString(make([]byte, maxECHList+1)): "too long",
	} {
		if _, err := CheckECHConfig(in); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%.20q: %v, want an error with %q", in, err, want)
		}
	}
	st := NewECHState("bm90IGFuIEVDSCBjb25maWc=", ECHFromSet)
	if s := st.Status(); s.State != ECHFailed || s.Error == "" {
		t.Fatalf("an unusable config: %+v", s)
	}
}
