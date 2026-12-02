package edge

import (
	"bufio"
	"crypto/aes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

// clientHello captures the first TLS record a Go client sends for this server
// name. The handshake runs right here and ends at that first write: there is
// no second goroutine and no deadline for a busy machine to outrun.
func clientHello(t *testing.T, name string) []byte {
	t.Helper()
	var w firstWrite
	tls.Client(&w, &tls.Config{ServerName: name}).Handshake()
	if len(w.b) < 5 || len(w.b) != 5+(int(w.b[3])<<8|int(w.b[4])) {
		t.Fatalf("not one whole ClientHello record: %x", w.b)
	}
	return w.b
}

// firstWrite keeps a TLS client's first write, its ClientHello, and fails it,
// which ends the handshake there.
type firstWrite struct {
	net.Conn // nil: a handshake that ends at its first write uses nothing else
	b        []byte
}

func (w *firstWrite) Write(b []byte) (int, error) {
	w.b = append([]byte(nil), b...)
	return 0, errors.New("the ClientHello is all the test needs")
}

// hang bounds the tests' waits, each of which ends on an event (a delivery,
// an EOF, an answer): three times the longest stall seen with the whole suite
// running (20s).
const hang = time.Minute

// stretch gives a router's own waits for a ClientHello and for a dial the
// same bound. Call it before Serve.
func stretch(r *Router) { r.helloWait, r.dialWait = hang, hang }

func TestServerName(t *testing.T) {
	rec := clientHello(t, "www.microsoft.com")
	if got := ServerName(rec[5:]); got != "www.microsoft.com" {
		t.Fatalf("sni: %q", got)
	}
	if ServerName([]byte{1, 2, 3}) != "" || ServerName(nil) != "" {
		t.Fatal("garbage should give no name")
	}
}

func TestRouting(t *testing.T) {
	r, err := Listen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	stretch(r)
	go r.Serve()

	// a protocol backend that records what it receives
	back, _ := net.Listen("tcp", "127.0.0.1:0")
	defer back.Close()
	got := make(chan string, 1)
	go func() {
		c, err := back.Accept()
		if err != nil {
			return
		}
		br := bufio.NewReader(c)
		line, _ := br.ReadString('\n')
		first, _ := br.Peek(1)
		got <- line + string(first)
		c.Close()
	}()
	r.SetRoutes(map[string]Target{"WWW.Microsoft.com": {Addr: back.Addr().String(), ProxyHeader: true}})

	// the panel: plain HTTP and HTTPS on the same in-memory listener
	panel := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "panel") })}
	go panel.Serve(r.PanelListener())
	defer panel.Close()

	// 1) a Reality client (SNI of the camouflage site) goes to the protocol, with a PROXY header
	c, err := net.Dial("tcp", r.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	c.Write(clientHello(t, "www.microsoft.com"))
	select {
	case s := <-got:
		if !strings.HasPrefix(s, "PROXY TCP4 127.0.0.1 127.0.0.1 ") || !strings.HasSuffix(s, "\x16") {
			t.Fatalf("backend got %q", s)
		}
	case <-time.After(hang):
		t.Fatal("the protocol backend got nothing")
	}
	c.Close()

	// 2) plain HTTP goes to the panel
	res, err := http.Get("http://" + r.Addr().String() + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if string(body) != "panel" {
		t.Fatalf("http: %q", body)
	}
}

func TestPanelTLS(t *testing.T) {
	r, err := Listen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	stretch(r)
	go r.Serve()
	r.SetRoutes(map[string]Target{"www.microsoft.com": {Addr: "127.0.0.1:1"}})

	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "panel.test"}, DNSNames: []string{"panel.test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, _ := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	cert := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
	panel := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "secure panel") }),
		TLSConfig: &tls.Config{Certificates: []tls.Certificate{cert}}}
	go panel.ServeTLS(r.PanelListener(), "", "")
	defer panel.Close()

	cl := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{ServerName: "panel.test", InsecureSkipVerify: true}}, Timeout: hang}
	res, err := cl.Get("https://" + r.Addr().String() + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if string(body) != "secure panel" {
		t.Fatalf("https: %q", body)
	}
}

// sing-box routes get no PROXY header; the router remembers who is behind the loopback port.
func TestRawRouteAndClientOf(t *testing.T) {
	r, err := Listen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	stretch(r)
	go r.Serve()
	back, _ := net.Listen("tcp", "127.0.0.1:0")
	defer back.Close()
	type seen struct {
		first byte
		from  string
	}
	got := make(chan seen, 1)
	go func() {
		c, err := back.Accept()
		if err != nil {
			return
		}
		b := make([]byte, 1)
		io.ReadFull(c, b)
		got <- seen{b[0], c.RemoteAddr().String()}
		time.Sleep(200 * time.Millisecond)
		c.Close()
	}()
	r.SetRoutes(map[string]Target{"dl.google.com": {Addr: back.Addr().String()}})
	c, err := net.Dial("tcp", r.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.Write(clientHello(t, "dl.google.com"))
	select {
	case s := <-got:
		if s.first != 0x16 {
			t.Fatalf("backend should get the ClientHello first, got %#x", s.first)
		}
		if ip := r.ClientOf(s.from); ip != "127.0.0.1" {
			t.Fatalf("ClientOf(%s) = %q", s.from, ip)
		}
	case <-time.After(hang):
		t.Fatal("the backend got nothing")
	}
	if r.ClientOf("127.0.0.1:1") != "" {
		t.Fatal("unknown address should give no client")
	}
}

// TLS for an unknown name goes to the fallback (the camouflage Reality inbound)
// while the panel speaks plain HTTP, and to the panel once it speaks HTTPS.
func TestFallback(t *testing.T) {
	for _, panelTLS := range []bool{false, true} {
		r, err := Listen("127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		r.PanelTLS = panelTLS
		stretch(r)
		go r.Serve()
		back, _ := net.Listen("tcp", "127.0.0.1:0")
		hit := make(chan bool, 1)
		go func() {
			c, err := back.Accept()
			if err == nil {
				hit <- true
				c.Close()
			}
		}()
		r.SetRoutes(map[string]Target{"www.microsoft.com": {Addr: "127.0.0.1:1"}, Fallback: {Addr: back.Addr().String()}})
		panelGot := make(chan bool, 1)
		go func() {
			c, err := r.PanelListener().Accept()
			if err == nil {
				panelGot <- true
				c.Close()
			}
		}()
		c, err := net.Dial("tcp", r.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		c.Write(clientHello(t, "random-probe.example"))
		select {
		case <-hit:
			if panelTLS {
				t.Error("with an HTTPS panel, unknown names belong to the panel")
			}
		case <-panelGot:
			if !panelTLS {
				t.Error("with a plain-HTTP panel, unknown TLS should reach the fallback")
			}
		case <-time.After(hang):
			t.Fatal("nobody got the connection")
		}
		c.Close()
		back.Close()
		r.Close()
	}
}

// fragmentHello splits a ClientHello record into handshake records of size
// bytes each, as Xray's TLS fragment ("tlshello") sends it.
func fragmentHello(rec []byte, size int) []byte {
	body := rec[5:]
	var out []byte
	for len(body) > 0 {
		n := min(size, len(body))
		out = append(out, 0x16, rec[1], rec[2], byte(n>>8), byte(n))
		out = append(out, body[:n]...)
		body = body[n:]
	}
	return out
}

// A ClientHello in many small records (TLS fragment on the client) still
// finds its protocol by name, and reaches it byte for byte.
func TestFragmentedHello(t *testing.T) {
	r, err := Listen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	stretch(r)
	go r.Serve()
	type delivery struct {
		to string
		b  []byte
	}
	got := make(chan delivery, 2)
	backend := func(name string) string {
		l, _ := net.Listen("tcp", "127.0.0.1:0")
		go func() {
			c, err := l.Accept()
			if err != nil {
				return
			}
			c.SetReadDeadline(time.Now().Add(hang))
			b, _ := io.ReadAll(c) // to the client's EOF, which the router passes on
			got <- delivery{name, b}
			c.Close()
			l.Close()
		}()
		return l.Addr().String()
	}
	right, wrong := backend("right"), backend("wrong")
	r.SetRoutes(map[string]Target{"www.microsoft.com": {Addr: right}, "www.speedtest.net": {Addr: wrong}, Fallback: {Addr: wrong}})

	for _, size := range []int{7, 100, 150} {
		frag := fragmentHello(clientHello(t, "www.microsoft.com"), size)
		br := bufio.NewReaderSize(strings.NewReader(string(frag)), 16<<10)
		if sni := peekServerName(br); sni != "www.microsoft.com" {
			t.Fatalf("pieces of %d bytes: %q", size, sni)
		}
		if b, _ := br.Peek(len(frag)); string(b) != string(frag) {
			t.Fatal("bytes were consumed")
		}
	}

	// through the router, the pieces sent with pauses between them
	frag := fragmentHello(clientHello(t, "www.microsoft.com"), 100)
	c, err := net.Dial("tcp", r.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(frag); i += 105 {
		c.Write(frag[i:min(i+105, len(frag))])
		time.Sleep(5 * time.Millisecond)
	}
	c.(*net.TCPConn).CloseWrite()
	select {
	case d := <-got:
		if d.to != "right" || string(d.b) != string(frag) {
			t.Fatalf("the %s backend got %d bytes, want the right one with %d", d.to, len(d.b), len(frag))
		}
	case <-time.After(hang):
		t.Fatal("nothing reached a backend")
	}
	c.Close()

	// a broken second record: no name, so the fallback answers
	bad := fragmentHello(clientHello(t, "www.microsoft.com"), 100)
	bad[105] = 0x17
	if sni := peekServerName(bufio.NewReaderSize(strings.NewReader(string(bad)), 16<<10)); sni != "" {
		t.Fatalf("a broken hello gave %q", sni)
	}
}

// authRandom makes a ClientHello random the way TrustTunnel apps do for
// client_random_auth_key: 16 random bytes, then their proof for the name.
func authRandom(t *testing.T, key []byte, sni string) []byte {
	t.Helper()
	r := make([]byte, 32)
	rand.Read(r[:16])
	k, err := hkdf.Key(sha256.New, key, r[:16], "tls13 encryption context", 16)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := aes.NewCipher(k)
	h := sha256.Sum256([]byte(sni))
	b.Encrypt(r[16:], h[:16])
	return r
}

// withRandom is a ClientHello record with its random replaced.
func withRandom(rec, random []byte) []byte {
	out := append([]byte(nil), rec...)
	copy(out[5+6:5+38], random)
	return out
}

func TestValidAuthRandom(t *testing.T) {
	key := []byte("0123456789abcdef")
	r := authRandom(t, key, "www.apple.com")
	if !ValidAuthRandom(key, r, "www.apple.com") {
		t.Fatal("the apps' random is refused")
	}
	bad := append([]byte(nil), r...)
	bad[31] ^= 1
	for name, ok := range map[string]bool{
		"changed byte": ValidAuthRandom(key, bad, "www.apple.com"),
		"other name":   ValidAuthRandom(key, r, "www.microsoft.com"),
		"other key":    ValidAuthRandom([]byte("fedcba9876543210"), r, "www.apple.com"),
		"no name":      ValidAuthRandom(key, r, ""),
		"short":        ValidAuthRandom(key, r[:31], "www.apple.com"),
		"no key":       ValidAuthRandom(nil, r, "www.apple.com"),
	} {
		if ok {
			t.Errorf("%s: accepted", name)
		}
	}
}

// A route with a key: hellos that prove it reach the protocol, every other one
// goes to the name's real site, byte for byte; without a decoy it is dropped.
func TestAuthKeyRoute(t *testing.T) {
	r, err := Listen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	stretch(r)
	go r.Serve()
	type delivery struct {
		to string
		b  []byte
	}
	got := make(chan delivery, 8)
	backend := func(name string) string {
		l, _ := net.Listen("tcp", "127.0.0.1:0")
		t.Cleanup(func() { l.Close() })
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				go func() {
					// to the client's EOF, which the router passes on (at the
					// latest when send gives up and closes)
					b, _ := io.ReadAll(c)
					// Only the router's connections count: with the whole suite
					// running, another test may dial a port it held a moment
					// ago, which the system has since given to this backend.
					if r.ClientOf(c.RemoteAddr().String()) != "" {
						got <- delivery{name, b}
					}
					c.Close()
				}()
			}
		}()
		return l.Addr().String()
	}
	app, site := backend("app"), backend("site")
	key := []byte("0123456789abcdef")
	r.SetRoutes(map[string]Target{
		"www.apple.com":     {Addr: app, AuthKey: string(key), Decoy: site},
		"www.samsung.com":   {Addr: app, AuthKey: string(key)},
		"www.microsoft.com": {Addr: app},
	})
	send := func(b []byte) {
		t.Helper()
		c, err := net.Dial("tcp", r.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		c.Write(b)
		time.Sleep(100 * time.Millisecond)
		c.(*net.TCPConn).CloseWrite()
		c.SetReadDeadline(time.Now().Add(hang))
		io.ReadAll(c) // until the router closes: after the backend's delivery, or at once for a drop
		c.Close()
	}
	expect := func(want string, sent []byte) {
		t.Helper()
		select {
		case d := <-got:
			if d.to != want || string(d.b) != string(sent) {
				t.Fatalf("went to %s (%d bytes), want %s", d.to, len(d.b), want)
			}
		case <-time.After(hang):
			t.Fatalf("nothing reached %s", want)
		}
	}

	withKey := withRandom(clientHello(t, "www.apple.com"), authRandom(t, key, "www.apple.com"))
	send(withKey)
	expect("app", withKey)

	probe := clientHello(t, "www.apple.com")
	send(probe)
	expect("site", probe)

	// the apps' TLS fragment: the hello in pieces still proves the key
	frag := fragmentHello(withRandom(clientHello(t, "www.apple.com"), authRandom(t, key, "www.apple.com")), 60)
	send(frag)
	expect("app", frag)

	// a proof made for another name does not count
	other := withRandom(clientHello(t, "www.apple.com"), authRandom(t, key, "www.microsoft.com"))
	send(other)
	expect("site", other)

	// no decoy: dropped, nothing reaches the protocol
	send(clientHello(t, "www.samsung.com"))
	select {
	case d := <-got:
		t.Fatalf("a hello without the key reached %s", d.to)
	case <-time.After(500 * time.Millisecond):
	}

	// routes without a key are unchanged
	plain := clientHello(t, "www.microsoft.com")
	send(plain)
	expect("app", plain)
}
