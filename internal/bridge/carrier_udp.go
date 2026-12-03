package bridge

// The UDP carrier: the plainest one, for when UDP gets out. The frames are
// already ciphertext padded to a few sizes, so on the wire this is just
// high-entropy datagrams of a handful of lengths to one port — no header a
// classifier can lock onto. It is the fastest carrier when UDP is open, and
// the first to die when the filter blocks UDP, which the scheduler handles.

import (
	"net"
	"sync"
	"sync/atomic"
)

// UDPCarrier moves frames as UDP datagrams. On the client it dials the relay;
// on the server it binds and answers whoever proved the key.
type UDPCarrier struct {
	name   string
	client bool
	target *net.UDPAddr // client: the relay's udp address
	local  *net.UDPAddr // client: the address to send from (one of several), or nil
	bind   string       // server: listen address

	shared *udpShared // server: a socket it shares with carriers for other peer addresses
	only   string     // server on a shared socket: the peer address it takes ("" = any other)

	conn atomic.Pointer[net.UDPConn]
	peer atomic.Pointer[net.UDPAddr] // server: the client's address, bound only after a frame authenticates
	up   atomic.Bool
	recv func(frame []byte, src any)

	mu     sync.Mutex
	closed bool
}

// NewUDPClient makes the client-side UDP carrier aimed at target ("host:port").
func NewUDPClient(target string) (*UDPCarrier, error) {
	ua, err := net.ResolveUDPAddr("udp", target)
	if err != nil {
		return nil, err
	}
	return &UDPCarrier{name: "udp", client: true, target: ua}, nil
}

// NewUDPClientFrom is NewUDPClient sending from the local address local (an IP
// of this server), so a server with several addresses spreads its traffic.
func NewUDPClientFrom(local, target string) (*UDPCarrier, error) {
	u, err := NewUDPClient(target)
	if err != nil {
		return nil, err
	}
	if local != "" {
		ip := net.ParseIP(local)
		if ip == nil {
			return nil, &net.AddrError{Err: "not an IP address", Addr: local}
		}
		u.local = &net.UDPAddr{IP: ip}
	}
	return u, nil
}

// NewUDPServer makes the server-side UDP carrier bound to bind (":port").
func NewUDPServer(bind string) *UDPCarrier { return &UDPCarrier{name: "udp", bind: bind} }

// Named sets the name the carrier reports.
func (u *UDPCarrier) Named(name string) *UDPCarrier { u.name = name; return u }

func (u *UDPCarrier) Name() string { return u.name }
func (u *UDPCarrier) Up() bool     { return u.up.Load() }

func (u *UDPCarrier) Start(recv func(frame []byte, src any)) error {
	u.recv = recv
	if u.shared != nil {
		return u.shared.join(u)
	}
	var c *net.UDPConn
	var err error
	if u.client {
		c, err = net.DialUDP("udp", u.local, u.target)
	} else {
		var la *net.UDPAddr
		if la, err = net.ResolveUDPAddr("udp", u.bind); err == nil {
			c, err = net.ListenUDP("udp", la)
		}
	}
	if err != nil {
		return err
	}
	u.conn.Store(c)
	u.up.Store(true)
	go u.read(c)
	return nil
}

func (u *UDPCarrier) read(c *net.UDPConn) {
	buf := make([]byte, 1<<16)
	for {
		n, from, err := c.ReadFromUDP(buf)
		if err != nil {
			u.mu.Lock()
			closed := u.closed
			u.mu.Unlock()
			if closed {
				return
			}
			u.up.Store(false)
			return
		}
		if u.recv != nil && n > 0 {
			b := make([]byte, n)
			copy(b, buf[:n])
			u.recv(b, from) // the Transport binds the peer (SetPeer) only if this frame authenticates
		}
	}
}

// SetPeer binds the server carrier's send target to an authenticated source.
func (u *UDPCarrier) SetPeer(src any) {
	if u.client {
		return // the client dialled a fixed target
	}
	if a, ok := src.(*net.UDPAddr); ok && a != nil {
		u.peer.Store(a)
	}
}

func (u *UDPCarrier) Send(frame []byte) error {
	c := u.conn.Load()
	if c == nil {
		return net.ErrClosed
	}
	if u.client {
		_, err := c.Write(frame)
		return err
	}
	p := u.peer.Load()
	if p == nil {
		return errNoPeer
	}
	_, err := c.WriteToUDP(frame, p)
	return err
}

func (u *UDPCarrier) Close() error {
	u.mu.Lock()
	u.closed = true
	u.mu.Unlock()
	u.up.Store(false)
	if u.shared != nil {
		u.shared.leave(u)
		return nil
	}
	if c := u.conn.Load(); c != nil {
		return c.Close()
	}
	return nil
}
