// Package resolver looks names up for the VPN programs of this server. They ask
// it on loopback, and it asks 1.1.1.1 or 8.8.8.8 over HTTPS: the company the
// server is rented from, and everyone behind it, sees no names. Where those two
// cannot be reached, as on a server inside a filtered country, the system's own
// resolver answers as it always did, and HTTPS is tried again every few minutes.
package resolver

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// by address: there is no name to look up first
var overHTTPSAt = []string{"https://1.1.1.1/dns-query", "https://8.8.8.8/dns-query"}

// Server answers name lookups on loopback, over TCP.
type Server struct {
	Port int

	urls      []string
	client    *http.Client
	system    func(ctx context.Context, network, name string) ([]netip.Addr, error)
	say       func(format string, a ...any)
	hostsFile string
	second    time.Duration // after this long the other address is asked as well
	limit     time.Duration // how long a question waits for HTTPS
	pause     time.Duration // how long HTTPS is left alone once it failed

	l net.Listener

	mu      sync.Mutex
	first   int // the address that answered last is asked first
	fails   int // questions in a row that HTTPS did not answer
	retry   time.Time
	probing bool
	hosts   map[string]bool
	hostsAt time.Time
}

// Start opens the resolver. It returns nil when the owner wants the system's:
// DUNVEX_DNS=system, or a resolver of his own on this server.
func Start(say func(format string, a ...any)) (*Server, error) {
	if os.Getenv("DUNVEX_DNS") == "system" || ownResolver("/etc/resolv.conf") {
		return nil, nil
	}
	s := &Server{urls: overHTTPSAt, system: net.DefaultResolver.LookupNetIP, say: say, hostsFile: "/etc/hosts",
		second: 700 * time.Millisecond, limit: 2 * time.Second, pause: 5 * time.Minute,
		client: &http.Client{Transport: &http.Transport{
			ForceAttemptHTTP2: true, MaxIdleConnsPerHost: 4, IdleConnTimeout: 90 * time.Second, TLSHandshakeTimeout: 2 * time.Second,
			DialContext: (&net.Dialer{Timeout: 2 * time.Second, KeepAlive: 15 * time.Second}).DialContext,
			// a connection the network dropped is noticed before a question waits for it
			HTTP2: &http.HTTP2Config{SendPingTimeout: 15 * time.Second, PingTimeout: 2 * time.Second},
		}}}
	return s, s.listen()
}

func (s *Server) listen() (err error) {
	if s.l, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
		return err
	}
	s.Port = s.l.Addr().(*net.TCPAddr).Port
	go func() {
		for {
			c, err := s.l.Accept()
			if errors.Is(err, net.ErrClosed) {
				return
			} else if err != nil {
				time.Sleep(50 * time.Millisecond)
				continue
			}
			go s.serve(c)
		}
	}()
	return nil
}

// Close stops answering.
func (s *Server) Close() { s.l.Close() }

// serve answers the questions of one connection, each as soon as it is known.
func (s *Server) serve(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	var write sync.Mutex
	for {
		var l [2]byte
		c.SetReadDeadline(time.Now().Add(2 * time.Minute))
		if _, err := io.ReadFull(r, l[:]); err != nil {
			return
		}
		q := make([]byte, binary.BigEndian.Uint16(l[:]))
		if _, err := io.ReadFull(r, q); err != nil {
			return
		}
		go func() {
			a := s.answer(q)
			if a == nil {
				c.Close()
				return
			}
			write.Lock()
			defer write.Unlock()
			c.SetWriteDeadline(time.Now().Add(5 * time.Second))
			c.Write(append(binary.BigEndian.AppendUint16(make([]byte, 0, len(a)+2), uint16(len(a))), a...))
		}()
	}
}

func (s *Server) answer(q []byte) []byte {
	var p dnsmessage.Parser
	h, err := p.Start(q)
	if err != nil || h.Response {
		return nil
	}
	qu, err := p.Question()
	if err != nil {
		return reply(h, nil, dnsmessage.RCodeFormatError, nil)
	}
	name := strings.ToLower(strings.TrimSuffix(qu.Name.String(), "."))
	if !s.local(name) && s.secure() {
		if a := s.askHTTPS(q); a != nil {
			return a
		}
	}
	return s.askSystem(h, qu, name)
}

// local reports whether only this server or its own network knows a name.
func (s *Server) local(name string) bool {
	if !strings.Contains(name, ".") {
		return true
	}
	for _, end := range []string{".local", ".localhost", ".lan", ".internal", ".home.arpa"} {
		if strings.HasSuffix(name, end) {
			return true
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hosts == nil || time.Since(s.hostsAt) > 30*time.Second {
		s.hosts, s.hostsAt = map[string]bool{}, time.Now()
		b, _ := os.ReadFile(s.hostsFile)
		for line := range strings.Lines(string(b)) {
			line, _, _ = strings.Cut(line, "#")
			if f := strings.Fields(line); len(f) > 1 {
				for _, n := range f[1:] {
					s.hosts[strings.ToLower(n)] = true
				}
			}
		}
	}
	return s.hosts[name]
}

// secure reports whether HTTPS is to be asked. After a failure it is left alone
// for a while, then checked without a question waiting for it.
func (s *Server) secure() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.retry.IsZero() {
		return true
	}
	if !s.probing && time.Now().After(s.retry) {
		s.probing = true
		go s.probe()
	}
	return false
}

// probe asks HTTPS for the root's servers, which says nothing about anybody.
func (s *Server) probe() {
	root := dnsmessage.Question{Name: dnsmessage.MustNewName("."), Type: dnsmessage.TypeNS, Class: dnsmessage.ClassINET}
	m := dnsmessage.Message{Header: dnsmessage.Header{RecursionDesired: true}, Questions: []dnsmessage.Question{root}}
	q, err := m.Pack()
	works := err == nil && s.askHTTPS(q) != nil
	s.mu.Lock()
	s.probing = false
	if works {
		s.retry, s.fails = time.Time{}, 0
	} else {
		s.retry = time.Now().Add(s.pause)
	}
	s.mu.Unlock()
	if works {
		s.say("DNS: names are looked up over HTTPS again")
	}
}

// askHTTPS asks the addresses, the second one when the first takes long, and
// returns the first answer; nil when there is none, or one that says no more
// than that something failed.
func (s *Server) askHTTPS(q []byte) []byte {
	ctx, cancel := context.WithTimeout(context.Background(), s.limit)
	defer cancel()
	type result struct {
		from int
		a    []byte
	}
	s.mu.Lock()
	first := s.first
	s.mu.Unlock()
	got := make(chan result, len(s.urls))
	next, waiting := 0, 0
	more := func() {
		if next < len(s.urls) {
			i := (first + next) % len(s.urls)
			next, waiting = next+1, waiting+1
			go func() { got <- result{i, s.post(ctx, s.urls[i], q)} }()
		}
	}
	more()
	late := time.NewTimer(s.second)
	defer late.Stop()
	for waiting > 0 {
		select {
		case <-late.C:
			more()
		case r := <-got:
			waiting--
			if r.a == nil {
				more()
				continue
			}
			s.mu.Lock()
			s.first, s.fails = r.from, 0
			s.mu.Unlock()
			switch dnsmessage.RCode(r.a[3] & 0x0f) {
			case dnsmessage.RCodeSuccess, dnsmessage.RCodeNameError:
				return r.a
			}
			return nil // this name's own servers fail: the system may know better
		}
	}
	s.mu.Lock()
	s.fails++
	down := s.fails == 3 && s.retry.IsZero() // one lost packet does not send every name into the open
	if s.fails >= 3 {
		s.retry = time.Now().Add(s.pause)
	}
	s.mu.Unlock()
	if down {
		s.say("DNS: 1.1.1.1 and 8.8.8.8 cannot be reached over HTTPS, so names are looked up through the system's resolver, without encryption")
	}
	return nil
}

func (s *Server) post(ctx context.Context, url string, q []byte) []byte {
	body := append([]byte{0, 0}, q[2:]...) // no id over HTTPS: the answer is its own
	r, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(body))
	if err != nil {
		return nil
	}
	r.Header.Set("Content-Type", "application/dns-message")
	r.Header.Set("Accept", "application/dns-message")
	res, err := s.client.Do(r)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	a, err := io.ReadAll(io.LimitReader(res.Body, 65535))
	if err != nil || res.StatusCode != 200 || len(a) < 12 || a[2]&0x80 == 0 {
		return nil
	}
	copy(a, q[:2])
	return a
}

// askSystem asks the system's resolver, which also knows the names of the
// server itself.
func (s *Server) askSystem(h dnsmessage.Header, qu dnsmessage.Question, name string) []byte {
	network := map[dnsmessage.Type]string{dnsmessage.TypeA: "ip4", dnsmessage.TypeAAAA: "ip6"}[qu.Type]
	if network == "" {
		return reply(h, &qu, dnsmessage.RCodeServerFailure, nil) // the cores ask for addresses only
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	ips, err := s.system(ctx, network, name)
	var no *net.DNSError
	var none *net.AddrError
	if err != nil && !errors.As(err, &none) && !(errors.As(err, &no) && no.IsNotFound) {
		return reply(h, &qu, dnsmessage.RCodeServerFailure, nil)
	}
	return reply(h, &qu, dnsmessage.RCodeSuccess, ips) // no address of one kind is no sign that the name does not exist
}

func reply(h dnsmessage.Header, qu *dnsmessage.Question, code dnsmessage.RCode, ips []netip.Addr) []byte {
	m := dnsmessage.Message{Header: dnsmessage.Header{ID: h.ID, Response: true, RecursionDesired: h.RecursionDesired, RecursionAvailable: true, RCode: code}}
	if qu != nil {
		m.Questions = []dnsmessage.Question{*qu}
		for _, ip := range ips {
			ip = ip.Unmap()
			rh := dnsmessage.ResourceHeader{Name: qu.Name, Class: dnsmessage.ClassINET, TTL: 60}
			switch {
			case qu.Type == dnsmessage.TypeA && ip.Is4():
				rh.Type = dnsmessage.TypeA
				m.Answers = append(m.Answers, dnsmessage.Resource{Header: rh, Body: &dnsmessage.AResource{A: ip.As4()}})
			case qu.Type == dnsmessage.TypeAAAA && ip.Is6():
				rh.Type = dnsmessage.TypeAAAA
				m.Answers = append(m.Answers, dnsmessage.Resource{Header: rh, Body: &dnsmessage.AAAAResource{AAAA: ip.As16()}})
			}
		}
	}
	b, err := m.Pack()
	if err != nil {
		return nil
	}
	return b
}

// ownResolver reports whether the server's names go to a resolver on the server
// itself: somebody runs one there, to block ads for example, and keeps it.
// systemd-resolved is not one: it passes everything on in the clear.
func ownResolver(conf string) bool {
	b, _ := os.ReadFile(conf)
	own := false
	for line := range strings.Lines(string(b)) {
		f := strings.Fields(line)
		if len(f) < 2 || f[0] != "nameserver" {
			continue
		}
		ip, err := netip.ParseAddr(f[1])
		if err != nil || !ip.IsLoopback() || f[1] == "127.0.0.53" || f[1] == "127.0.0.54" {
			return false
		}
		own = true
	}
	return own
}
