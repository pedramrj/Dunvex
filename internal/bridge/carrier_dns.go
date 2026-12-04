package bridge

// The DNS carrier: the last resort, when a full shutdown leaves only DNS
// resolving. It reuses the dnstt code already in the repo (internal/dnstt),
// which gives a reliable stream through DNS queries; the carrier length-frames
// our frames over it. It is slow and for keeping a thin link alive, not for
// downloads, so the scheduler gives it the lowest priority and a small cap.

import (
	"encoding/binary"
	"io"
	"net"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pedramrj/dunvex/internal/dnstt"
	"github.com/pedramrj/dunvex/internal/dnstt/dnsttclient"
)

// DNSZoneHook, when set, gives a reverse DNS server its place on UDP 53: the
// node already answers DNS there for its own DNS tunnels, so the zone joins
// that shared port (addr is the loopback UDP address of this zone's dnstt
// server) instead of the carrier binding the port itself. It returns how to
// take the zone back off.
var DNSZoneHook func(zone, addr string) (release func())

// DNSServer is the dnstt server side: on the relay for the forward DNS carrier,
// or on the target abroad for the reverse one, whose zone the relay asks about
// through the resolvers of its own network.
type DNSServer struct {
	name     string
	bind     string // udp bind for the tunnel, e.g. ":5300"
	privHex  string
	domain   string
	initiate bool // the target: it sends first, so it may write to unbound streams
	release  func()

	connMu sync.Mutex
	conns  map[net.Conn]time.Time // streams open now, by when they opened

	udp    net.PacketConn
	ln     net.Listener
	conn   atomic.Pointer[net.Conn] // the active stream, set only after a frame on it authenticates
	recv   func(frame []byte, src any)
	up     atomic.Bool
	closed chan struct{}
	once   sync.Once
}

// NewDNSServer makes the relay side. privHex is the dnstt private key; domain
// is the tunnel zone; bind is the UDP address to serve it on.
func NewDNSServer(bind, privHex, domain string) *DNSServer {
	return &DNSServer{name: "dns", bind: bind, privHex: privHex, domain: domain, closed: make(chan struct{}), conns: map[net.Conn]time.Time{}}
}

// NewReverseDNSServer makes the target side of the reverse DNS carrier: the
// authoritative server of the zone the relay asks about. The target starts the
// Bridge handshake, so before a frame authenticates it writes to every stream
// open now (a few at most); a stranger's stream gets an Init it cannot answer.
func NewReverseDNSServer(bind, privHex, domain string) *DNSServer {
	s := NewDNSServer(bind, privHex, domain)
	s.name, s.initiate = "rdns", true
	return s
}

func (s *DNSServer) Name() string { return s.name }

// dnsProbeTimeout is how long a probe over DNS may take: an answer waits for
// the next query, and resolvers add their own delay.
const dnsProbeTimeout = 12 * time.Second

// ProbeTimeout marks the carrier slow for the scheduler's probes.
func (s *DNSServer) ProbeTimeout() time.Duration { return dnsProbeTimeout }

func (s *DNSServer) Up() bool {
	if !s.up.Load() || !s.initiate {
		return s.up.Load()
	}
	s.connMu.Lock()
	defer s.connMu.Unlock()
	return len(s.conns) > 0
}

// SetPeer makes a dnstt stream the active one once a frame on it authenticates.
func (s *DNSServer) SetPeer(src any) {
	if c, ok := src.(net.Conn); ok && c != nil {
		s.conn.Store(&c)
	}
}

func (s *DNSServer) Start(recv func(frame []byte, src any)) error {
	s.recv = recv
	key, err := dnstt.DecodeKey(s.privHex)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	s.ln = ln
	bind := s.bind
	hook := DNSZoneHook
	if s.initiate && hook != nil {
		bind = "127.0.0.1:0" // behind the node's shared DNS port
	}
	udp, err := net.ListenPacket("udp", bind)
	if err != nil {
		ln.Close()
		return err
	}
	s.udp = udp
	if s.initiate && hook != nil {
		s.release = hook(s.domain, udp.LocalAddr().String())
	}
	go func() { _ = dnstt.Run(key, s.domain, ln.Addr().String(), udp) }()
	go s.accept()
	s.up.Store(true)
	return nil
}

func (s *DNSServer) accept() {
	for {
		c, err := s.ln.Accept()
		if err != nil {
			select {
			case <-s.closed:
				return
			default:
			}
			return
		}
		s.connMu.Lock()
		s.conns[c] = time.Now()
		s.connMu.Unlock()
		go s.read(c) // not the active stream until a frame on it authenticates (SetPeer)
	}
}

func (s *DNSServer) read(c net.Conn) {
	defer func() {
		s.connMu.Lock()
		delete(s.conns, c)
		s.connMu.Unlock()
		if cp := s.conn.Load(); cp != nil && *cp == c {
			s.conn.Store(nil) // its stream ended: the next one must prove itself again
		}
		c.Close()
	}()
	for {
		b, err := readLenFrame(c)
		if err != nil {
			return
		}
		if s.recv != nil && len(b) > 0 {
			s.recv(b, c)
		}
	}
}

func (s *DNSServer) Send(frame []byte) error {
	if cp := s.conn.Load(); cp != nil {
		return writeLenFrame(*cp, frame)
	}
	if !s.initiate {
		return errNoPeer
	}
	s.connMu.Lock()
	open := make([]net.Conn, 0, len(s.conns))
	for c := range s.conns {
		open = append(open, c)
	}
	at := s.conns
	sort.Slice(open, func(a, b int) bool { return at[open[a]].After(at[open[b]]) })
	s.connMu.Unlock()
	if len(open) == 0 {
		return errNoPeer
	}
	if len(open) > 4 {
		open = open[:4] // the newest few: the relay's stream is among them
	}
	for _, c := range open {
		c.SetWriteDeadline(time.Now().Add(5 * time.Second)) // a stranger's stalled stream must not hold us
		writeLenFrame(c, frame)
		c.SetWriteDeadline(time.Time{}) // the one that proves itself stays without a deadline
	}
	return nil
}

func (s *DNSServer) Close() error {
	s.once.Do(func() {
		s.up.Store(false)
		close(s.closed)
		if s.release != nil {
			s.release()
		}
	})
	if s.ln != nil {
		s.ln.Close()
	}
	if s.udp != nil {
		s.udp.Close()
	}
	return nil
}

// DNSClient is the dnstt client side: on the target for the forward DNS
// carrier, or on the relay for the reverse one, asking its own network's
// resolvers about the target's zone.
type DNSClient struct {
	name      string
	resolvers []string // tried in turn: the relay's tunnel address, or resolvers that reach the zone
	domain    string
	pubHex    string

	cl     atomic.Pointer[dnsttclient.Client]
	stream atomic.Pointer[io.ReadWriteCloser]
	recv   func(frame []byte, src any)
	up     atomic.Bool
	closed chan struct{}
	once   sync.Once
}

// NewDNSClient makes the target side; resolver is the relay's tunnel UDP
// address, domain the zone, pubHex the relay's dnstt public key.
func NewDNSClient(resolver, domain, pubHex string) *DNSClient {
	return &DNSClient{name: "dns", resolvers: []string{resolver}, domain: domain, pubHex: pubHex, closed: make(chan struct{})}
}

// NewReverseDNSClient makes the relay side of the reverse DNS carrier: it asks
// resolvers ("ip:53", tried in turn) about the target's zone.
func NewReverseDNSClient(resolvers []string, domain, pubHex string) *DNSClient {
	return &DNSClient{name: "rdns", resolvers: resolvers, domain: domain, pubHex: pubHex, closed: make(chan struct{})}
}

func (c *DNSClient) Name() string { return c.name }

// ProbeTimeout marks the carrier slow for the scheduler's probes.
func (c *DNSClient) ProbeTimeout() time.Duration { return dnsProbeTimeout }
func (c *DNSClient) Up() bool                    { return c.up.Load() }

// SetPeer is a no-op: the client opened the dnstt stream itself.
func (c *DNSClient) SetPeer(any) {}

func (c *DNSClient) Start(recv func(frame []byte, src any)) error {
	c.recv = recv
	go c.keep()
	return nil
}

func (c *DNSClient) keep() {
	wait := 2 * time.Second
	for try := 0; ; try++ {
		select {
		case <-c.closed:
			return
		default:
		}
		if len(c.resolvers) == 0 {
			return
		}
		cl, err := dnsttclient.Dial(c.resolvers[try%len(c.resolvers)], c.domain, c.pubHex)
		if err == nil {
			var st io.ReadWriteCloser
			st, err = cl.Open()
			if err == nil {
				c.cl.Store(cl)
				c.stream.Store(&st)
				c.up.Store(true)
				wait = 2 * time.Second
				c.read(st)
				c.up.Store(false)
				c.stream.Store(nil)
			}
			cl.Close()
		}
		select {
		case <-c.closed:
			return
		case <-time.After(wait):
		}
		if wait < 20*time.Second {
			wait *= 2
		}
	}
}

func (c *DNSClient) read(st io.Reader) {
	for {
		b, err := readLenFrame(st)
		if err != nil {
			return
		}
		if c.recv != nil && len(b) > 0 {
			c.recv(b, st)
		}
	}
}

func (c *DNSClient) Send(frame []byte) error {
	sp := c.stream.Load()
	if sp == nil {
		return net.ErrClosed
	}
	return writeLenFrame(*sp, frame)
}

func (c *DNSClient) Close() error {
	c.once.Do(func() { c.up.Store(false); close(c.closed) })
	if sp := c.stream.Load(); sp != nil {
		(*sp).Close()
	}
	if cl := c.cl.Load(); cl != nil {
		cl.Close()
	}
	return nil
}

// ---------------------------------------------------------------- framing

func writeLenFrame(w io.Writer, b []byte) error {
	if len(b) > 65535 {
		return io.ErrShortWrite
	}
	var hdr [2]byte
	binary.BigEndian.PutUint16(hdr[:], uint16(len(b)))
	if _, err := w.Write(append(hdr[:], b...)); err != nil {
		return err
	}
	return nil
}

func readLenFrame(r io.Reader) ([]byte, error) {
	var hdr [2]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	n := int(binary.BigEndian.Uint16(hdr[:]))
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return nil, err
	}
	return b, nil
}
