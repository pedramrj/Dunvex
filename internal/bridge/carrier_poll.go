package bridge

// The polling carrier: frames ride ordinary HTTPS requests. Each request is a
// POST whose body carries what one side has to send, and its answer carries
// what the other side had waiting. There is no WebSocket upgrade and no single
// stream that stays open for minutes, the pattern the 2025 measurement of
// Iran's filter (arXiv 2507.14183) saw cut first. It works directly or through
// a CDN; the address, the TLS name and the Host header are one domain.
//
// The relay inside the country is the side that makes the requests, like any server
// there fetching from a site abroad, and the target abroad answers them. The
// Bridge's roles stay as they are: the target still starts the handshake, so
// its serving carrier can send before it knows its peer, to every client that
// polled recently, until a frame from one of them authenticates.

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	pollHold     = 15 * time.Second // how long a server holds an empty poll open (see PollServer.hold)
	pollSIDLen   = 16
	pollMaxBody  = 64 << 10 // frames per request or answer, bytes
	pollGather   = 15 * time.Millisecond
	pollIdle     = 2 * time.Minute // a session nobody polled for this long is dropped
	pollRecent   = time.Minute     // sessions an unbound server still sends to
	pollQueueMax = 1 << 20         // bytes queued for one session
	pollFanout   = 4               // sessions an unbound server sends to
	pollSessMax  = 64
)

// ---------------------------------------------------------------- client

// PollClient makes the requests (the relay inside the country).
type PollClient struct {
	name     string
	url      string
	dial     string // host:port to connect to instead of the URL's host (a hop on the way), or ""
	parallel int

	hc     *http.Client
	sid    [pollSIDLen]byte
	out    chan []byte
	recv   func(frame []byte, src any)
	up     atomic.Bool
	fails  atomic.Int64
	polls  atomic.Int64 // empty requests out now
	ctx    context.Context
	cancel context.CancelFunc
}

// NewPollClient makes the requesting side for rawURL ("https://name:port/path").
// dial, when set, is the address to connect to instead (the TLS name and Host
// stay the URL's); pinSHA, when set, pins the server certificate's SHA-256
// instead of checking it against the system roots (a server with no CDN and a
// certificate of its own).
func NewPollClient(rawURL, dial, pinSHA string) (*PollClient, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, errors.New("poll carrier: a full https:// address is needed")
	}
	tc := &tls.Config{ServerName: u.Hostname(), MinVersion: tls.VersionTLS12}
	if pinSHA != "" {
		tc.InsecureSkipVerify = true
		tc.VerifyPeerCertificate = func(certs [][]byte, _ [][]*x509.Certificate) error {
			if len(certs) == 0 {
				return errors.New("the server sent no certificate")
			}
			sum := sha256.Sum256(certs[0])
			if !strings.EqualFold(hex.EncodeToString(sum[:]), pinSHA) {
				return errors.New("the server's certificate does not match")
			}
			return nil
		}
	}
	c := &PollClient{name: "poll", url: rawURL, dial: dial, parallel: 4, out: make(chan []byte, 2048)}
	d := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	tr := &http.Transport{
		TLSClientConfig:     tc,
		ForceAttemptHTTP2:   true,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     90 * time.Second,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if c.dial != "" {
				addr = c.dial
			}
			return d.DialContext(ctx, network, addr)
		},
	}
	c.hc = &http.Client{Transport: tr, Timeout: pollHold + 20*time.Second}
	rand.Read(c.sid[:])
	return c, nil
}

// Named sets the name the carrier reports (one per address, say).
func (c *PollClient) Named(name string) *PollClient { c.name = name; return c }

// Lane picks the server lane this client polls (see NewPollServers).
func (c *PollClient) Lane(i int) *PollClient { c.sid[0] = byte(i); return c }

func (c *PollClient) Name() string { return c.name }
func (c *PollClient) Up() bool     { return c.up.Load() }

// SetPeer is a no-op: the client knows where it sends.
func (c *PollClient) SetPeer(any) {}

func (c *PollClient) Start(recv func(frame []byte, src any)) error {
	c.recv = recv
	c.ctx, c.cancel = context.WithCancel(context.Background())
	c.up.Store(true) // until requests fail
	for i := 0; i < c.parallel; i++ {
		go c.worker()
	}
	return nil
}

func (c *PollClient) Send(frame []byte) error {
	if c.ctx == nil || c.ctx.Err() != nil {
		return net.ErrClosed
	}
	b := append([]byte(nil), frame...)
	select {
	case c.out <- b:
		return nil
	default:
		return errCarrierBusy
	}
}

func (c *PollClient) Close() error {
	if c.cancel != nil {
		c.cancel()
	}
	c.up.Store(false)
	c.hc.CloseIdleConnections()
	return nil
}

// worker sends what is queued; when nothing is and no other request is
// waiting for answers, its empty request is the one that waits.
func (c *PollClient) worker() {
	wait := 500 * time.Millisecond
	for c.ctx.Err() == nil {
		body := append(make([]byte, 0, pollSIDLen+4096), c.sid[:]...)
		body = c.drain(body)
		if len(body) == pollSIDLen && c.polls.Load() > 0 {
			select { // another request already waits for answers: wait for something to send
			case f := <-c.out:
				body = appendLenFrame(body, f)
				body = c.drain(body)
			case <-c.ctx.Done():
				return
			}
		}
		empty := len(body) == pollSIDLen
		if empty {
			c.polls.Add(1)
		}
		err := c.post(body)
		if empty {
			c.polls.Add(-1)
		}
		if err != nil {
			if c.fails.Add(1) >= 3 {
				c.up.Store(false)
			}
			select {
			case <-time.After(wait):
			case <-c.ctx.Done():
				return
			}
			if wait < 10*time.Second {
				wait *= 2
			}
			continue
		}
		c.fails.Store(0)
		c.up.Store(true)
		wait = 500 * time.Millisecond
	}
}

// drain adds queued frames to body without waiting, up to the size limit.
func (c *PollClient) drain(body []byte) []byte {
	for len(body) < pollSIDLen+pollMaxBody {
		select {
		case f := <-c.out:
			body = appendLenFrame(body, f)
		default:
			return body
		}
	}
	return body
}

func (c *PollClient) post(body []byte) error {
	req, err := http.NewRequestWithContext(c.ctx, http.MethodPost, c.url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		return errors.New("poll carrier: " + resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, pollMaxBody+64<<10))
	if err != nil {
		return err
	}
	for _, f := range splitLenFrames(data) {
		if c.recv != nil {
			c.recv(f, c)
		}
	}
	return nil
}

// ---------------------------------------------------------------- server

// PollServer answers the requests (the target abroad). Plain HTTP when it has
// no certificate, for a CDN that ends TLS in front of it. Several of them can
// share one port as lanes: a target with several addresses gives each address
// its own lane, and the relay's client for that address polls only its lane,
// so what the target sends back goes out over the same address and counts
// against that address's budget.
type PollServer struct {
	name     string
	lane     int
	shared   *pollShared
	initiate bool          // it sends first (the target starts the handshake)
	hold     time.Duration // how long it holds an empty poll open: pollHold, set before Start (a test's server holds less)

	mu     sync.Mutex
	sess   map[[pollSIDLen]byte]*pollSess
	peer   atomic.Pointer[pollSess]
	recv   func(frame []byte, src any) // under mu (see receiver)
	up     atomic.Bool
	closed chan struct{}
	once   sync.Once
}

type pollSess struct {
	id   [pollSIDLen]byte
	mu   sync.Mutex
	q    [][]byte
	qB   int
	wake chan struct{}
	last atomic.Int64 // unix nanoseconds of its last request
}

// NewPollServer makes the answering side on bind (":443") for path. With
// initiate set it may send before a frame authenticates: to every session that
// polled recently, as the Bridge side that starts the handshake must.
func NewPollServer(bind, path string, cert *tls.Certificate, initiate bool) *PollServer {
	return NewPollServers(bind, path, cert, initiate, 1)[0]
}

// NewPollServers makes n lanes sharing one port; a client picks its lane with
// PollClient.Lane.
func NewPollServers(bind, path string, cert *tls.Certificate, initiate bool, n int) []*PollServer {
	if n < 1 {
		n = 1
	}
	sh := &pollShared{bind: bind, path: path, cert: cert}
	for i := 0; i < n; i++ {
		sh.lanes = append(sh.lanes, &PollServer{name: "poll", lane: i, shared: sh, initiate: initiate, hold: pollHold,
			sess: map[[pollSIDLen]byte]*pollSess{}, closed: make(chan struct{})})
	}
	return sh.lanes
}

// Named sets the name the carrier reports.
func (s *PollServer) Named(name string) *PollServer { s.name = name; return s }

func (s *PollServer) Name() string { return s.name }

func (s *PollServer) Up() bool {
	if !s.up.Load() {
		return false
	}
	return !s.initiate || s.peer.Load() != nil || len(s.recent(1)) > 0
}

// SetPeer binds the session a frame authenticated on.
func (s *PollServer) SetPeer(src any) {
	if ps, ok := src.(*pollSess); ok && ps != nil {
		s.peer.Store(ps)
	}
}

func (s *PollServer) Start(recv func(frame []byte, src any)) error {
	s.mu.Lock()
	s.recv = recv
	s.mu.Unlock()
	if err := s.shared.join(); err != nil {
		return err
	}
	s.up.Store(true)
	go s.sweep()
	return nil
}

func (s *PollServer) Close() error {
	s.once.Do(func() {
		s.up.Store(false)
		close(s.closed)
		s.shared.leave()
	})
	return nil
}

func (s *PollServer) Send(frame []byte) error {
	if p := s.peer.Load(); p != nil {
		p.push(frame)
		return nil
	}
	if !s.initiate {
		return errNoPeer
	}
	live := s.recent(pollFanout)
	if len(live) == 0 {
		return errNoPeer
	}
	for _, ps := range live {
		ps.push(frame)
	}
	return nil
}

// pollShared is the HTTP server the lanes of one port share.
type pollShared struct {
	bind  string
	path  string
	cert  *tls.Certificate
	lanes []*PollServer

	mu  sync.Mutex
	srv *http.Server
	n   int
}

func (sh *pollShared) join() error {
	sh.mu.Lock()
	defer sh.mu.Unlock()
	if sh.srv == nil {
		ln, err := net.Listen("tcp", sh.bind)
		if err != nil {
			return err
		}
		sh.srv = &http.Server{Handler: sh, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 90 * time.Second}
		if sh.cert != nil {
			sh.srv.TLSConfig = &tls.Config{Certificates: []tls.Certificate{*sh.cert}, MinVersion: tls.VersionTLS12}
			go sh.srv.ServeTLS(ln, "", "")
		} else {
			go sh.srv.Serve(ln)
		}
	}
	sh.n++
	return nil
}

func (sh *pollShared) leave() {
	sh.mu.Lock()
	defer sh.mu.Unlock()
	if sh.n--; sh.n <= 0 && sh.srv != nil {
		sh.srv.Close()
		sh.srv = nil
	}
}

// ServeHTTP answers one request on its lane, and anything else as a plain web
// server would.
func (sh *pollShared) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || r.URL.Path != sh.path {
		writeNginx404(w)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, pollSIDLen+pollMaxBody+64<<10))
	if err != nil || len(body) < pollSIDLen {
		writeNginx404(w)
		return
	}
	sh.lanes[int(body[0])%len(sh.lanes)].serve(w, r, body)
}

// serve takes what the request carried up, and answers with what waits for
// its session (held open a while when nothing does).
func (s *PollServer) serve(w http.ResponseWriter, r *http.Request, body []byte) {
	var id [pollSIDLen]byte
	copy(id[:], body)
	ps := s.session(id)
	frames := splitLenFrames(body[pollSIDLen:])
	if recv := s.receiver(); recv != nil {
		for _, f := range frames {
			recv(f, ps)
		}
	}
	hold := s.hold
	if len(frames) > 0 {
		hold = pollGather // it brought frames: answer at once with whatever is ready
	}
	out := ps.take(pollMaxBody)
	if len(out) == 0 {
		t := time.NewTimer(hold)
		select {
		case <-ps.wake:
		case <-t.C:
		case <-r.Context().Done():
		case <-s.closed:
		}
		t.Stop()
		out = ps.take(pollMaxBody)
	}
	w.Header().Set("Content-Type", "application/javascript")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(out)
}

// receiver is what Start set, read under the lane's lock: lanes share one
// server, which the first lane to start brings up, so it can answer a lane's
// requests before and while that lane starts (the relay never stops polling).
// The caller calls it outside the lock.
func (s *PollServer) receiver() func(frame []byte, src any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.recv
}

func (s *PollServer) session(id [pollSIDLen]byte) *pollSess {
	s.mu.Lock()
	defer s.mu.Unlock()
	ps := s.sess[id]
	if ps == nil {
		if len(s.sess) >= pollSessMax {
			s.evictLocked()
		}
		ps = &pollSess{id: id, wake: make(chan struct{}, 1)}
		s.sess[id] = ps
	}
	ps.last.Store(time.Now().UnixNano())
	return ps
}

// evictLocked drops the session polled least recently (never the bound one).
func (s *PollServer) evictLocked() {
	var old *pollSess
	for _, ps := range s.sess {
		if ps == s.peer.Load() {
			continue
		}
		if old == nil || ps.last.Load() < old.last.Load() {
			old = ps
		}
	}
	if old != nil {
		delete(s.sess, old.id)
	}
}

// recent is up to n sessions that polled within pollRecent, newest first.
func (s *PollServer) recent(n int) []*pollSess {
	s.mu.Lock()
	defer s.mu.Unlock()
	cut := time.Now().Add(-pollRecent).UnixNano()
	var out []*pollSess
	for _, ps := range s.sess {
		if ps.last.Load() >= cut {
			out = append(out, ps)
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].last.Load() > out[b].last.Load() })
	if len(out) > n {
		out = out[:n]
	}
	return out
}

func (s *PollServer) sweep() {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-s.closed:
			return
		case <-t.C:
		}
		cut := time.Now().Add(-pollIdle).UnixNano()
		s.mu.Lock()
		for id, ps := range s.sess {
			if ps.last.Load() < cut {
				delete(s.sess, id)
				if s.peer.Load() == ps {
					s.peer.Store(nil) // gone quiet: back to every recent session
				}
			}
		}
		s.mu.Unlock()
	}
}

func (ps *pollSess) push(frame []byte) {
	b := append([]byte(nil), frame...)
	ps.mu.Lock()
	for ps.qB+len(b) > pollQueueMax && len(ps.q) > 0 { // full: drop the oldest, kcp resends
		ps.qB -= len(ps.q[0])
		ps.q = ps.q[1:]
	}
	ps.q = append(ps.q, b)
	ps.qB += len(b)
	ps.mu.Unlock()
	select {
	case ps.wake <- struct{}{}:
	default:
	}
}

// take removes up to max bytes of queued frames, length-framed.
func (ps *pollSess) take(max int) []byte {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	var out []byte
	for len(ps.q) > 0 && len(out)+2+len(ps.q[0]) <= max {
		out = appendLenFrame(out, ps.q[0])
		ps.qB -= len(ps.q[0])
		ps.q = ps.q[1:]
	}
	return out
}

// ---------------------------------------------------------------- framing

func appendLenFrame(b, frame []byte) []byte {
	if len(frame) > 65535 {
		return b
	}
	var hdr [2]byte
	binary.BigEndian.PutUint16(hdr[:], uint16(len(frame)))
	return append(append(b, hdr[:]...), frame...)
}

func splitLenFrames(b []byte) [][]byte {
	var out [][]byte
	for len(b) >= 2 {
		n := int(binary.BigEndian.Uint16(b))
		if 2+n > len(b) {
			break
		}
		if n > 0 {
			out = append(out, b[2:2+n])
		}
		b = b[2+n:]
	}
	return out
}
