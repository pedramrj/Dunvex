// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package velox

import (
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

// The vudp carrier: datagrams to a port that changes every 20–60 s within a
// per-server set, from a fresh source port each hop, so no single 5-tuple
// carries a long flow for a stateful filter to throttle or cut. The frames are
// already padded ciphertext, so on the wire it is high-entropy datagrams of a
// few sizes — no header to lock onto. The server binds the whole port set and
// answers whichever source last authenticated.

// PortSet derives the per-server UDP port set from the PSK and the server's
// public key: a deterministic set both ends agree on and no two servers share.
// count ports are chosen in [lo, hi].
func PortSet(psk []byte, pub [32]byte, lo, hi, count int) []int {
	if hi <= lo {
		lo, hi = 20000, 60000
	}
	if count <= 0 {
		count = 16
	}
	span := hi - lo
	seed, err := hkdf.Key(sha256.New, append(append([]byte{}, psk...), pub[:]...), nil, "dvx/velox/ports", count*4)
	if err != nil {
		panic("velox: port hkdf: " + err.Error())
	}
	seen := map[int]bool{}
	var ports []int
	for i := 0; i+4 <= len(seed) && len(ports) < count; i += 4 {
		p := lo + int(binary.BigEndian.Uint32(seed[i:i+4]))%span
		if !seen[p] {
			seen[p] = true
			ports = append(ports, p)
		}
	}
	return ports
}

// hopInterval is a random dwell in [20 s, 60 s].
func hopInterval() time.Duration { return time.Duration(20+randN(41)) * time.Second }

func randN(n int) int {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return 0
	}
	return int(binary.BigEndian.Uint32(b[:]) % uint32(n))
}

// ---------------------------------------------------------------- client

// vudpClient dials the relay... here it is the other way: the Velox initiator
// is the relay in Iran, so this carrier dials the server abroad and hops ports.
type vudpClient struct {
	name  string
	ip    net.IP
	ports []int
	recv  func(frame []byte, src any)

	cur    atomic.Pointer[net.UDPConn]
	old    atomic.Pointer[net.UDPConn] // the previous socket, kept briefly for in-flight replies
	up     atomic.Bool
	closed chan struct{}
	once   sync.Once
}

func newVUDPClient(name string, ip net.IP, ports []int) *vudpClient {
	return &vudpClient{name: name, ip: ip, ports: ports, closed: make(chan struct{})}
}

func (c *vudpClient) Name() string { return c.name }
func (c *vudpClient) Up() bool     { return c.up.Load() }

func (c *vudpClient) Start(recv func(frame []byte, src any)) error {
	c.recv = recv
	if err := c.hop(); err != nil {
		return err
	}
	c.up.Store(true)
	go c.hopLoop()
	return nil
}

// hop opens a socket to a fresh port in the set and swaps it in; the old one is
// held one interval so replies already in flight still arrive.
func (c *vudpClient) hop() error {
	port := c.ports[randN(len(c.ports))]
	conn, err := net.DialUDP("udp", nil, &net.UDPAddr{IP: c.ip, Port: port})
	if err != nil {
		return err
	}
	prev := c.cur.Swap(conn)
	go c.read(conn)
	if old := c.old.Swap(prev); old != nil {
		old.Close()
	}
	return nil
}

func (c *vudpClient) hopLoop() {
	t := time.NewTimer(hopInterval())
	defer t.Stop()
	for {
		select {
		case <-c.closed:
			return
		case <-t.C:
			_ = c.hop()
			t.Reset(hopInterval())
		}
	}
}

func (c *vudpClient) read(conn *net.UDPConn) {
	buf := make([]byte, 1<<16)
	for {
		n, _, err := conn.ReadFromUDP(buf)
		if err != nil {
			return
		}
		if c.recv != nil && n > 0 {
			b := make([]byte, n)
			copy(b, buf[:n])
			c.recv(b, nil)
		}
	}
}

func (c *vudpClient) SetPeer(any) {}

func (c *vudpClient) Send(frame []byte) error {
	conn := c.cur.Load()
	if conn == nil {
		return net.ErrClosed
	}
	_, err := conn.Write(frame)
	return err
}

func (c *vudpClient) Close() error {
	c.once.Do(func() {
		c.up.Store(false)
		close(c.closed)
		if conn := c.cur.Load(); conn != nil {
			conn.Close()
		}
		if old := c.old.Load(); old != nil {
			old.Close()
		}
	})
	return nil
}

// ---------------------------------------------------------------- server

// vudpServer binds the whole port set and answers whichever source last
// authenticated on each socket. It is a dvx.Carrier and dvx.PeerSender.
type vudpServer struct {
	name  string
	bind  net.IP
	ports []int
	recv  func(frame []byte, src any)

	mu     sync.Mutex
	conns  []*net.UDPConn
	up     atomic.Bool
	closed chan struct{}
	once   sync.Once
}

// vudpPeer is a source handle: which server socket a frame arrived on and the
// client address it came from.
type vudpPeer struct {
	conn *net.UDPConn
	addr *net.UDPAddr
}

func (p *vudpPeer) PeerIP() net.IP {
	if p.addr != nil {
		return p.addr.IP
	}
	return nil
}

func newVUDPServer(name string, bind net.IP, ports []int) *vudpServer {
	return &vudpServer{name: name, bind: bind, ports: ports, closed: make(chan struct{})}
}

func (s *vudpServer) Name() string { return s.name }
func (s *vudpServer) Up() bool     { return s.up.Load() }

func (s *vudpServer) Start(recv func(frame []byte, src any)) error {
	s.recv = recv
	for _, port := range s.ports {
		conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: s.bind, Port: port})
		if err != nil {
			s.Close()
			return err
		}
		s.mu.Lock()
		s.conns = append(s.conns, conn)
		s.mu.Unlock()
		go s.read(conn)
	}
	s.up.Store(true)
	return nil
}

func (s *vudpServer) read(conn *net.UDPConn) {
	buf := make([]byte, 1<<16)
	for {
		n, from, err := conn.ReadFromUDP(buf)
		if err != nil {
			select {
			case <-s.closed:
				return
			default:
			}
			return
		}
		if s.recv != nil && n > 0 {
			b := make([]byte, n)
			copy(b, buf[:n])
			s.recv(b, &vudpPeer{conn: conn, addr: from})
		}
	}
}

func (s *vudpServer) SetPeer(any) {}

// Send has no fixed peer (the server answers via SendTo).
func (s *vudpServer) Send(frame []byte) error { return net.ErrClosed }

// SendTo answers one authenticated client on the socket its last frame arrived.
func (s *vudpServer) SendTo(frame []byte, dst any) error {
	p, ok := dst.(*vudpPeer)
	if !ok || p == nil || p.conn == nil || p.addr == nil {
		return errNoPeer
	}
	_, err := p.conn.WriteToUDP(frame, p.addr)
	return err
}

func (s *vudpServer) Close() error {
	s.once.Do(func() {
		s.up.Store(false)
		close(s.closed)
		s.mu.Lock()
		for _, c := range s.conns {
			c.Close()
		}
		s.mu.Unlock()
	})
	return nil
}
