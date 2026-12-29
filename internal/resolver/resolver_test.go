package resolver

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

var secureIP, plainIP = netip.MustParseAddr("203.0.113.1"), netip.MustParseAddr("203.0.113.2")

// asked are the names a resolver was asked for.
type asked struct {
	mu    sync.Mutex
	names []string
}

func (a *asked) add(n string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.names = append(a.names, n)
}

func (a *asked) count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.names)
}

// overHTTPS is a DNS over HTTPS server that knows every name as 203.0.113.1,
// or answers with the given code.
func overHTTPS(t *testing.T, code *atomic.Int32) (url string, c *http.Client, a *asked) {
	t.Helper()
	a = &asked{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if code.Load() < 0 {
			http.Error(w, "gone", 503)
			return
		}
		q, _ := io.ReadAll(r.Body)
		var p dnsmessage.Parser
		h, err := p.Start(q)
		if err != nil || h.ID != 0 || r.Header.Get("Content-Type") != "application/dns-message" {
			t.Errorf("a question that is no DNS over HTTPS: %v, id %d", err, h.ID)
		}
		qu, _ := p.Question()
		a.add(qu.Name.String())
		w.Header().Set("Content-Type", "application/dns-message")
		w.Write(reply(h, &qu, dnsmessage.RCode(code.Load()), []netip.Addr{secureIP}))
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/dns-query", srv.Client(), a
}

// start is a resolver with short waits, whose system knows every name as
// 203.0.113.2.
func start(t *testing.T, c *http.Client, urls ...string) (*Server, *asked) {
	t.Helper()
	a := &asked{}
	s := &Server{urls: urls, client: c, second: 50 * time.Millisecond, limit: 300 * time.Millisecond, pause: time.Hour, say: t.Logf,
		system: func(_ context.Context, network, name string) ([]netip.Addr, error) {
			a.add(name)
			if network == "ip6" {
				return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
			}
			return []netip.Addr{plainIP}, nil
		}}
	if err := s.listen(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s, a
}

// ask asks for a name the way the cores do: over TCP on loopback.
func ask(t *testing.T, s *Server, name string, typ dnsmessage.Type) (dnsmessage.Message, time.Duration) {
	t.Helper()
	t0 := time.Now()
	c, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(s.Port))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(10 * time.Second))
	m := dnsmessage.Message{Header: dnsmessage.Header{ID: 4711, RecursionDesired: true},
		Questions: []dnsmessage.Question{{Name: dnsmessage.MustNewName(name), Type: typ, Class: dnsmessage.ClassINET}}}
	b, err := m.Pack()
	if err != nil {
		t.Fatal(err)
	}
	c.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(b))), b...))
	var l [2]byte
	if _, err := io.ReadFull(c, l[:]); err != nil {
		t.Fatalf("%s: no answer: %v", name, err)
	}
	b = make([]byte, binary.BigEndian.Uint16(l[:]))
	if _, err := io.ReadFull(c, b); err != nil {
		t.Fatal(err)
	}
	var out dnsmessage.Message
	if err := out.Unpack(b); err != nil {
		t.Fatal(err)
	}
	if out.ID != 4711 || !out.Response || len(out.Questions) != 1 || out.Questions[0].Name.String() != name {
		t.Errorf("%s: an answer to another question: %+v", name, out.Header)
	}
	return out, time.Since(t0)
}

func addrOf(m dnsmessage.Message) string {
	for _, a := range m.Answers {
		if r, ok := a.Body.(*dnsmessage.AResource); ok {
			return netip.AddrFrom4(r.A).String()
		}
	}
	return ""
}

func TestNamesAreAskedOverHTTPS(t *testing.T) {
	var ok atomic.Int32
	url, c, secure := overHTTPS(t, &ok)
	s, plain := start(t, c, url)
	m, _ := ask(t, s, "site.example.", dnsmessage.TypeA)
	if addrOf(m) != secureIP.String() || secure.count() != 1 {
		t.Errorf("the answer came from elsewhere: %q, asked over HTTPS: %v", addrOf(m), secure.names)
	}
	if plain.count() != 0 {
		t.Errorf("the system was asked for %v", plain.names)
	}
	ok.Store(int32(dnsmessage.RCodeNameError)) // a name that does not exist needs no second opinion
	if m, _ := ask(t, s, "nothing.example.", dnsmessage.TypeA); m.RCode != dnsmessage.RCodeNameError || plain.count() != 0 {
		t.Errorf("a name that does not exist: %v, the system was asked for %v", m.RCode, plain.names)
	}
}

func TestTheSecondAddressHelpsOut(t *testing.T) {
	var ok atomic.Int32
	url, c, secure := overHTTPS(t, &ok)
	hang, err := net.Listen("tcp", "127.0.0.1:0") // takes the connection and never says a word
	if err != nil {
		t.Fatal(err)
	}
	defer hang.Close()
	s, plain := start(t, c, "https://"+hang.Addr().String()+"/dns-query", url)
	if m, _ := ask(t, s, "one.example.", dnsmessage.TypeA); addrOf(m) != secureIP.String() || plain.count() != 0 {
		t.Fatalf("one address that does not answer sent the name into the open: %q, system %v", addrOf(m), plain.names)
	}
	if _, d := ask(t, s, "two.example.", dnsmessage.TypeA); d > s.second || secure.count() != 2 {
		t.Errorf("the address that answered is not asked first: %v", d)
	}
}

func TestTheSystemAnswersWhereHTTPSCannot(t *testing.T) {
	var state atomic.Int32
	state.Store(-1)
	url, c, secure := overHTTPS(t, &state)
	s, plain := start(t, c, url)
	for i := range 4 {
		if m, _ := ask(t, s, "site.example.", dnsmessage.TypeA); addrOf(m) != plainIP.String() {
			t.Fatalf("question %d got no answer from the system: %+v", i, m)
		}
	}
	if plain.count() != 4 {
		t.Errorf("the system answered %d of 4", plain.count())
	}
	if m, _ := ask(t, s, "site.example.", dnsmessage.TypeAAAA); m.RCode != dnsmessage.RCodeSuccess || len(m.Answers) != 0 {
		t.Errorf("a name without IPv6 reads as one that does not exist: %+v", m)
	}
	// HTTPS is back: nothing is tried before the pause is over, then it is used again
	state.Store(0)
	ask(t, s, "site.example.", dnsmessage.TypeA)
	if secure.count() != 0 {
		t.Error("HTTPS was tried again at once, which slows every name down where it is blocked")
	}
	s.mu.Lock()
	s.retry = time.Now()
	s.mu.Unlock()
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if m, _ := ask(t, s, "back.example.", dnsmessage.TypeA); addrOf(m) == secureIP.String() {
			break
		}
		if time.Now().After(end) {
			t.Fatal("HTTPS is not used again after it came back")
		}
	}
	for _, n := range secure.names {
		if n != "." && n != "back.example." {
			t.Errorf("the check asked for %s", n)
		}
	}
}

// One name whose own servers fail is asked of the system once more; HTTPS
// stays in use for the others.
func TestABrokenNameIsNotABrokenResolver(t *testing.T) {
	var code atomic.Int32
	url, c, _ := overHTTPS(t, &code)
	s, plain := start(t, c, url)
	code.Store(int32(dnsmessage.RCodeServerFailure))
	for range 5 {
		if m, _ := ask(t, s, "broken.example.", dnsmessage.TypeA); addrOf(m) != plainIP.String() {
			t.Fatalf("the system was not asked: %+v", m)
		}
	}
	code.Store(0)
	if m, _ := ask(t, s, "site.example.", dnsmessage.TypeA); addrOf(m) != secureIP.String() || plain.count() != 5 {
		t.Errorf("HTTPS was given up over one name: %q", addrOf(m))
	}
}

// Names only this server or its own network knows never leave it.
func TestNamesOfTheServerItself(t *testing.T) {
	var ok atomic.Int32
	url, c, secure := overHTTPS(t, &ok)
	s, plain := start(t, c, url)
	s.hostsFile = filepath.Join(t.TempDir(), "hosts")
	if err := os.WriteFile(s.hostsFile, []byte("# mine\n127.0.0.1 localhost\n10.0.0.7\tShop.Example.com  shop # the shop\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	names := []string{"db.", "nas.local.", "printer.lan.", "shop.example.com."}
	for _, n := range names {
		if m, _ := ask(t, s, n, dnsmessage.TypeA); addrOf(m) != plainIP.String() {
			t.Errorf("%s: %+v", n, m)
		}
	}
	if secure.count() != 0 || plain.count() != len(names) {
		t.Errorf("asked outside: %v", secure.names)
	}
}

// Somebody who runs a resolver on the server (to block ads, say) keeps it.
func TestAResolverOfTheOwnerStays(t *testing.T) {
	for conf, want := range map[string]bool{
		"nameserver 127.0.0.1\n":                           true,
		"# x\nsearch a.b\nnameserver ::1\noptions edns0\n": true,
		"nameserver 127.0.0.53\n":                          false, // systemd-resolved, which asks the host's
		"nameserver 127.0.0.1\nnameserver 192.0.2.53\n":    false,
		"nameserver 192.0.2.53\n":                          false,
		"":                                                 false,
	} {
		p := filepath.Join(t.TempDir(), "resolv.conf")
		if err := os.WriteFile(p, []byte(conf), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := ownResolver(p); got != want {
			t.Errorf("%q: %v", conf, got)
		}
	}
	t.Setenv("DUNVEX_DNS", "system")
	if s, err := Start(t.Logf); s != nil || err != nil {
		t.Errorf("DUNVEX_DNS=system is not heard: %v %v", s, err)
	}
}
