package resolver

import (
	"errors"
	"net"
	"net/netip"
	"os"
	"strconv"
	"sync"
)

// The owner's word on how the servers look names up (routing.Settings.Names).
const (
	Auto   = ""       // over HTTPS, unless a server's own DNS may have been chosen on purpose
	HTTPS  = "https"  // over HTTPS in every case
	System = "system" // by the server's own DNS in every case
)

// State is how a server looks names up.
type State struct {
	Secure bool     `json:"secure"`         // over HTTPS
	Own    []string `json:"own,omitempty"`  // its own DNS, which stays because it may have been chosen
	Held   bool     `json:"held,omitempty"` // DUNVEX_DNS=system stands in the service, which goes before every choice
}

// Names decides who looks up the names that this server's cores open, and runs
// the resolver where that is Dunvex.
type Names struct {
	say   func(format string, a ...any)
	root  string // the server's files are under it: "", and a test's own folder
	addrs func() ([]net.Addr, error)
	from  func(to netip.Addr) netip.Addr // which of the server's addresses leads there

	mu     sync.Mutex
	s      *Server
	leased map[netip.Addr]bool // DNS that the network handed out
	last   []string            // what was found when the files could be read
	known  bool
}

// New returns the Names of a running server.
func New(say func(format string, a ...any)) *Names {
	return &Names{say: say, addrs: net.InterfaceAddrs, from: wayTo, leased: map[netip.Addr]bool{}}
}

// State is how names are looked up when the owner chose this.
func (n *Names) State(choice string) State {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.state(choice)
}

func (n *Names) state(choice string) State {
	switch {
	case os.Getenv("DUNVEX_DNS") == "system":
		return State{Held: true}
	case choice == HTTPS:
		return State{Secure: true}
	case choice == System:
		return State{}
	}
	own := n.chosen()
	return State{Secure: len(own) == 0, Own: own}
}

// Port is the loopback port the cores ask for names; 0: they ask the system's
// resolver. taken are the ports that something else on this server has: the
// resolver makes way for them. Switched off, it goes on answering, as the cores
// ask it until they start again.
func (n *Names) Port(choice string, taken map[int]bool) int {
	n.mu.Lock()
	defer n.mu.Unlock()
	if !n.state(choice).Secure {
		return 0
	}
	if n.s != nil && !taken[n.s.Port] {
		return n.s.Port
	}
	s := newServer(n.say)
	if err := s.listen(taken); err != nil {
		n.say("DNS: names are looked up through the system's resolver: %v", err)
		return 0
	}
	if n.s != nil {
		n.s.Close()
	}
	n.s = s
	return s.Port
}

// the first port the resolver tries: next to the cores' own, above the ports
// that outgoing connections and new protocols get
const firstPort = 62798

func (s *Server) listen(taken map[int]bool) (err error) {
	err = errors.New("no free port")
	for p := firstPort; p < 65536; p++ {
		if taken[p] {
			continue
		}
		if s.l, err = net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(p)); err == nil {
			s.Port = p
			go s.accept()
			return nil
		}
	}
	return err
}

// wayTo is the address of this server from which it reaches another; none when
// there is no way. Nothing is sent.
func wayTo(ip netip.Addr) netip.Addr {
	if !ip.IsValid() {
		return netip.Addr{}
	}
	c, err := net.DialUDP("udp", nil, net.UDPAddrFromAddrPort(netip.AddrPortFrom(ip, 53)))
	if err != nil {
		return netip.Addr{}
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).AddrPort().Addr().Unmap()
}

func read(p string) string { b, _ := os.ReadFile(p); return string(b) }
