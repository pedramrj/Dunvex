package bridge

// The TLS-over-CDN carrier: a WebSocket inside TLS. In the Bridge the relay
// inside the country is the listener and the target abroad dials it, here over wss to
// the relay's own domain, which may sit behind a CDN. With a CDN in front the
// carrier can use Encrypted Client Hello (ech.go): the relay's domain then
// travels encrypted to the CDN and a filter sees only the config's public
// name. Research found CDN-with-ECH reached tens of MB/s on some routes while
// plain TLS died after the handshake (net4people #676), but it was throttled
// to a crawl on at least one phone ISP, so it is one carrier among several,
// not the whole plan.
//
// Frames ride as binary WebSocket messages; the stream is reliable, so kcp
// above sees no loss on this path.

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/net/websocket"
)

// cdnDialTimeout bounds each step of one dial: TCP, TLS, the WebSocket upgrade.
const cdnDialTimeout = 20 * time.Second

// errNoECHConfig: the carrier has ECH on but no config to dial with yet. It
// waits for one rather than send the server name in the clear.
var errNoECHConfig = errors.New("bridge: no ECH config to dial the CDN with yet")

// TLSCDNDialer is the target-abroad side: it dials wss to the relay.
type TLSCDNDialer struct {
	url        string
	origin     string
	addr       string // host:port the TCP connection goes to
	serverName string
	ech        *ECHState      // nil = no ECH
	pinSHA     string         // hex SHA-256 of the relay cert to pin ("" = verify by name, for a real CDN)
	roots      *x509.CertPool // nil = the system's; tests set their own
	recv       func(frame []byte, src any)
	ws         atomic.Pointer[websocket.Conn]
	up         atomic.Bool
	lastErr    atomic.Pointer[errAt] // why the last dial failed
	ctx        context.Context       // ends with Close, so a dial in flight stops too
	cancel     context.CancelFunc
	closed     chan struct{}
	once       sync.Once
}

// NewTLSCDNClient dials wssURL (wss://host[:port]/path). serverName is the
// real (inner) name; pinSHA pins the relay's certificate when there is no
// real CDN in front, else leave it "" to verify the CDN's by name. ech (nil =
// none) is the carrier's ECH, kept by the caller across dials; ECH needs a CDN
// that holds its keys, so it cannot go with a pin, and it hides a name, so
// serverName must be one.
func NewTLSCDNClient(wssURL, serverName string, ech *ECHState, pinSHA string) (*TLSCDNDialer, error) {
	u, err := url.Parse(wssURL)
	if err != nil || u.Scheme != "wss" || u.Hostname() == "" {
		return nil, errors.New("bridge: the CDN carrier needs a wss:// address")
	}
	host, port := u.Hostname(), u.Port()
	if port == "" {
		port = "443"
	}
	d := &TLSCDNDialer{url: wssURL, origin: "https://" + host, addr: net.JoinHostPort(host, port), serverName: serverName,
		ech: ech, pinSHA: strings.ToLower(pinSHA), closed: make(chan struct{})}
	if d.serverName == "" {
		d.serverName = host
	}
	if ech != nil {
		if d.pinSHA != "" {
			return nil, errors.New("bridge: ECH needs a CDN that holds its keys; it cannot go with a pinned relay certificate")
		}
		if net.ParseIP(d.serverName) != nil {
			return nil, errors.New("bridge: ECH hides a server name, and the CDN carrier has only an address")
		}
	}
	d.ctx, d.cancel = context.WithCancel(context.Background())
	return d, nil
}

func (d *TLSCDNDialer) Name() string { return "tls-cdn" }
func (d *TLSCDNDialer) Up() bool     { return d.up.Load() }

// SetPeer is a no-op: the client dialled a fixed server.
func (d *TLSCDNDialer) SetPeer(any) {}

func (d *TLSCDNDialer) Start(recv func(frame []byte, src any)) error {
	d.recv = recv
	go d.keep()
	return nil
}

// lastError is why the dialer last failed to connect, for the panel: a dialer
// fails outside Send, where the scheduler would see it.
func (d *TLSCDNDialer) lastError() *errAt { return d.lastErr.Load() }

func (d *TLSCDNDialer) isClosed() bool {
	select {
	case <-d.closed:
		return true
	default:
		return false
	}
}

// tlsConfig is the TLS the dialer speaks. With ECH (ech, the config list) it
// is TLS 1.3 only: ECH does not exist below 1.3, and Go refuses a config list
// next to a lower minimum. The certificate is then checked by name, never
// pinned: the CDN domain's when the CDN takes ECH, and when it refuses, the
// public name's, before the newer config it hands back is trusted.
func (d *TLSCDNDialer) tlsConfig(ech []byte) *tls.Config {
	c := &tls.Config{ServerName: d.serverName, MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}, RootCAs: d.roots}
	if len(ech) > 0 {
		c.MinVersion = tls.VersionTLS13
		c.EncryptedClientHelloConfigList = ech
	}
	if d.pinSHA != "" {
		c.InsecureSkipVerify = true
		c.VerifyPeerCertificate = func(certs [][]byte, _ [][]*x509.Certificate) error {
			if len(certs) == 0 {
				return errors.New("the relay sent no certificate")
			}
			sum := sha256.Sum256(certs[0])
			if !strings.EqualFold(hex.EncodeToString(sum[:]), d.pinSHA) {
				return errors.New("the relay's certificate does not match")
			}
			return nil
		}
	}
	return c
}

func (d *TLSCDNDialer) keep() {
	wait := time.Second
	for !d.isClosed() {
		ws, err := d.dial()
		switch {
		case err == nil && d.isClosed(): // closed while it dialled
			ws.Close()
			return
		case err == nil:
			d.ws.Store(ws)
			d.up.Store(true)
			wait = time.Second
			d.readLoop(ws)
			d.up.Store(false)
			d.ws.Store(nil)
		case !d.isClosed():
			d.lastErr.Store(&errAt{msg: err.Error(), at: time.Now().Unix()})
		}
		select {
		case <-d.closed:
			return
		case <-time.After(wait):
		}
		if wait < 20*time.Second {
			wait *= 2
		}
	}
}

// dial opens one wss link: TCP, TLS (with the carrier's ECH when it has one),
// then the WebSocket upgrade. A CDN that refuses the ECH config and hands
// back a newer one (its keys rotated) is dialled again at once with that one;
// one that refuses with nothing newer leaves the carrier down. It never dials
// without ECH once the carrier has it.
func (d *TLSCDNDialer) dial() (*websocket.Conn, error) {
	var att echAttempt
	if d.ech != nil {
		if att = d.ech.next(); att.list == nil {
			return nil, errNoECHConfig
		}
	}
	tc, err := d.handshake(att.list)
	if d.ech != nil {
		var rej *tls.ECHRejectionError
		if errors.As(err, &rej) && len(rej.RetryConfigList) > 0 && !d.isClosed() {
			next, rerr := d.ech.rotate(att, rej.RetryConfigList)
			if rerr != nil {
				err = fmt.Errorf("the CDN refused the ECH config, and the newer one it handed back cannot be used: %w", rerr)
			} else {
				att = next
				tc, err = d.handshake(att.list)
			}
		}
		if !d.isClosed() {
			d.ech.settle(att, err)
		}
	}
	if err != nil {
		return nil, err
	}
	cfg, err := websocket.NewConfig(d.url, d.origin)
	if err != nil {
		tc.Close()
		return nil, err
	}
	tc.SetDeadline(time.Now().Add(cdnDialTimeout))
	ws, err := websocket.NewClient(cfg, tc)
	if err != nil {
		tc.Close()
		return nil, err
	}
	tc.SetDeadline(time.Time{})
	return ws, nil
}

// handshake connects and speaks TLS with the ECH config list ech (nil: none).
// With ECH it succeeds only when the CDN took it: Go fails a handshake whose
// ECH was refused, and the state is checked once more besides.
func (d *TLSCDNDialer) handshake(ech []byte) (*tls.Conn, error) {
	ctx, cancel := context.WithTimeout(d.ctx, cdnDialTimeout)
	defer cancel()
	raw, err := (&net.Dialer{}).DialContext(ctx, "tcp", d.addr)
	if err != nil {
		return nil, errDialFailed{err}
	}
	tc := tls.Client(raw, d.tlsConfig(ech))
	if err := tc.HandshakeContext(ctx); err != nil {
		raw.Close()
		return nil, err
	}
	if len(ech) > 0 && !tc.ConnectionState().ECHAccepted {
		tc.Close()
		return nil, errors.New("the CDN answered without taking ECH")
	}
	return tc, nil
}

func (d *TLSCDNDialer) readLoop(ws *websocket.Conn) {
	for {
		var b []byte
		if err := websocket.Message.Receive(ws, &b); err != nil {
			ws.Close()
			return
		}
		if d.recv != nil && len(b) > 0 {
			d.recv(b, ws)
		}
	}
}

func (d *TLSCDNDialer) Send(frame []byte) error {
	ws := d.ws.Load()
	if ws == nil {
		return net.ErrClosed
	}
	return websocket.Message.Send(ws, frame)
}

func (d *TLSCDNDialer) Close() error {
	d.once.Do(func() { d.up.Store(false); close(d.closed); d.cancel() })
	if ws := d.ws.Load(); ws != nil {
		ws.Close()
	}
	return nil
}

// TLSCDNListener is the Iran-relay side: an HTTPS server with a WebSocket
// endpoint the target dials.
type TLSCDNListener struct {
	bind string
	path string
	cert tls.Certificate
	recv func(frame []byte, src any)
	srv  *http.Server
	ln   net.Listener
	ws   atomic.Pointer[websocket.Conn] // the active link, set only once a frame on it authenticates
	up   atomic.Bool
	once sync.Once
}

// NewTLSCDNServer binds an HTTPS/WSS listener on bind at path, serving cert.
func NewTLSCDNServer(bind, path string, cert tls.Certificate) *TLSCDNListener {
	if path == "" {
		path = "/dvxb"
	}
	return &TLSCDNListener{bind: bind, path: path, cert: cert}
}

func (l *TLSCDNListener) Name() string { return "tls-cdn" }
func (l *TLSCDNListener) Up() bool     { return l.up.Load() }

// SetPeer makes a websocket the active link once a frame on it authenticates.
func (l *TLSCDNListener) SetPeer(src any) {
	if ws, ok := src.(*websocket.Conn); ok && ws != nil {
		l.ws.Store(ws)
	}
}

const cdnAuthTimeout = 10 * time.Second

func (l *TLSCDNListener) Start(recv func(frame []byte, src any)) error {
	l.recv = recv
	ln, err := tls.Listen("tcp", l.bind, &tls.Config{Certificates: []tls.Certificate{l.cert}, MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}})
	if err != nil {
		return err
	}
	l.ln = ln
	mux := http.NewServeMux()
	mux.Handle(l.path, websocket.Handler(func(ws *websocket.Conn) {
		// A new connection is NOT the active link until a frame on it opens under
		// the session key (SetPeer). If none does within the timeout, drop it
		// silently — a prober that merely completes TLS gets nothing.
		done := make(chan struct{})
		defer close(done)
		go func() {
			select {
			case <-time.After(cdnAuthTimeout):
				if l.ws.Load() != ws {
					ws.Close()
				}
			case <-done:
			}
		}()
		for {
			var b []byte
			if err := websocket.Message.Receive(ws, &b); err != nil {
				return
			}
			if l.recv != nil && len(b) > 0 {
				l.recv(b, ws)
			}
		}
	}))
	// Any other path answers like an ordinary nginx site, not Go's default 404.
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { writeNginx404(w) })
	l.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 15 * time.Second}
	l.up.Store(true)
	go l.srv.Serve(ln)
	return nil
}

// writeNginx404 mimics nginx's default 404, so a wrong path looks like a normal
// web server rather than a Go service.
func writeNginx404(w http.ResponseWriter) {
	w.Header().Set("Server", "nginx")
	w.Header().Set("Content-Type", "text/html")
	w.WriteHeader(http.StatusNotFound)
	io.WriteString(w, "<html>\r\n<head><title>404 Not Found</title></head>\r\n<body>\r\n<center><h1>404 Not Found</h1></center>\r\n<hr><center>nginx</center>\r\n</body>\r\n</html>\r\n")
}

func (l *TLSCDNListener) Send(frame []byte) error {
	ws := l.ws.Load()
	if ws == nil {
		return errNoPeer
	}
	return websocket.Message.Send(ws, frame)
}

func (l *TLSCDNListener) Close() error {
	l.once.Do(func() { l.up.Store(false) })
	if l.srv != nil {
		l.srv.Close()
	}
	if l.ln != nil {
		l.ln.Close()
	}
	return nil
}
