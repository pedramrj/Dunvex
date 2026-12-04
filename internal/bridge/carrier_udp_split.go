package bridge

// One UDP port, several peer addresses. A target with several addresses sends
// from each of them (NewUDPClientFrom), so no single address carries all the
// volume; the relay keeps one carrier per address on the same port, and each
// answers only its own address. The scheduler then picks, caps and budgets
// them one by one.

import (
	"net"
	"sync"
)

// NewUDPServers makes server-side UDP carriers sharing one socket on bind: one
// for each address in ips, which takes only datagrams from that address, and
// one for any other address.
func NewUDPServers(bind string, ips []string) []*UDPCarrier {
	sh := &udpShared{bind: bind, subs: map[string]*UDPCarrier{}}
	out := make([]*UDPCarrier, 0, len(ips)+1)
	for _, ip := range ips {
		p := net.ParseIP(ip)
		if p == nil {
			continue
		}
		out = append(out, &UDPCarrier{name: "udp " + ipKey(p), bind: bind, shared: sh, only: ipKey(p)})
	}
	return append(out, &UDPCarrier{name: "udp", bind: bind, shared: sh})
}

type udpShared struct {
	bind string
	mu   sync.Mutex
	conn *net.UDPConn
	subs map[string]*UDPCarrier // by peer address; "" takes any other
	n    int                    // carriers started on it
}

func (s *udpShared) join(u *UDPCarrier) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn == nil {
		la, err := net.ResolveUDPAddr("udp", s.bind)
		if err != nil {
			return err
		}
		c, err := net.ListenUDP("udp", la)
		if err != nil {
			return err
		}
		s.conn = c
		go s.read(c)
	}
	s.subs[u.only] = u
	s.n++
	u.conn.Store(s.conn)
	u.up.Store(true)
	return nil
}

func (s *udpShared) leave(u *UDPCarrier) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.subs[u.only] == u {
		delete(s.subs, u.only)
	}
	if s.n--; s.n <= 0 && s.conn != nil {
		s.conn.Close()
		s.conn = nil
	}
}

func (s *udpShared) read(c *net.UDPConn) {
	buf := make([]byte, 1<<16)
	for {
		n, from, err := c.ReadFromUDP(buf)
		if err != nil {
			s.mu.Lock()
			if s.conn == c {
				for _, u := range s.subs {
					u.up.Store(false)
				}
			}
			s.mu.Unlock()
			return
		}
		s.mu.Lock()
		u := s.subs[ipKey(from.IP)]
		if u == nil {
			u = s.subs[""]
		}
		s.mu.Unlock()
		if u == nil || u.recv == nil || n == 0 {
			continue
		}
		b := make([]byte, n)
		copy(b, buf[:n])
		u.recv(b, from)
	}
}

func ipKey(ip net.IP) string {
	if v4 := ip.To4(); v4 != nil {
		return v4.String()
	}
	return ip.String()
}
