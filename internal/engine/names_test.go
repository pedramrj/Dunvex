package engine

import (
	"encoding/binary"
	"encoding/json"
	"io"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/resolver"
	"github.com/pedramrj/dunvex/internal/routing"
	"github.com/pedramrj/dunvex/internal/store"
)

// What the cores write about the names their users open, as they write it.
func TestLogsNameNoVisitedSite(t *testing.T) {
	at := "+0330 2026-11-20 11:09:20 "
	for _, l := range []string{
		at + "INFO [3271034497 12ms] dns: lookup succeed for secret.example.com: 203.0.113.7 2001:db8::7",
		at + "INFO [3271034497 12ms] dns: exchanged A secret.example.com. 300 IN A 203.0.113.7",
		at + "INFO [3271034497 0ms] dns: cached AAAA secret.example.com. 12 IN AAAA 2001:db8::7",
		at + "INFO [3271034497 0ms] dns: optimistic CNAME secret.example.com. 1 IN CNAME cdn.example.net.",
		at + "INFO [3271034497 0ms] dns: refreshed A secret.example.com. 300 IN A 203.0.113.7",
		at + "INFO [3271034497 0ms] dns: rejected A secret.example.com. 300 IN A 203.0.113.7",
	} {
		if got := quiet(l); got != "" {
			t.Errorf("a line that says nothing but a name is kept: %q", got)
		}
	}
	for l, want := range map[string]string{
		at + "ERROR [32 5.0s] dns: exchange failed for secret.example.com. IN A: context deadline exceeded":                                                                        "dns: exchange failed for (hidden) IN A: context deadline exceeded",
		at + "ERROR [32 5.0s] dns: lookup failed for сайт.рф: NXDOMAIN":                                                                                                            "dns: lookup failed for (hidden): NXDOMAIN",
		at + "ERROR [32 5.0s] connection: open connection to secret.example.com:443 using outbound/direct[direct]: dial tcp 203.0.113.7:443: i/o timeout":                          "connection: open connection to (hidden):443 using outbound/direct[direct]: dial tcp 203.0.113.7:443: i/o timeout",
		"2026/11/20 11:09:20.123 [Error] [1234] transport/internet: failed to resolve ip > app/dns: returning nil for domain xn--80ak6aa92e.com > empty response":                  "failed to resolve ip > app/dns: returning nil for domain (hidden) > empty response",
		"2026/11/20 11:09:20.123 [Warning] [1234] proxy/http: failed to read response from secret.example.com > dial tcp: lookup secret.example.com on 192.0.2.1:53: no such host": "failed to read response from (hidden) > dial tcp: lookup (hidden) on 192.0.2.1:53: no such host",
	} {
		if got := quiet(l); !strings.HasSuffix(got, want) || got[:19] != l[:19] {
			t.Errorf("%q\nis kept as %q", l, got)
		}
	}
	// what an owner needs to see stays as it is
	for _, l := range []string{
		at + "INFO sing-box started (0.15s)",
		at + "FATAL start service: start inbound/hysteria2[in-4]: listen udp :443: bind: address already in use",
		at + "ERROR [77 0ms] inbound/anytls[in-9]: process connection from 198.51.100.4:5311: TLS handshake: unknown server name vpn.example.com",
		"Failed to start: main: failed to load config files: [/opt/dunvex/run/xray.json] > open /opt/dunvex/certs/cert.pem: no such file or directory",
		at + "ERROR router: load rule-set: open /opt/dunvex/run/geosite-ir.srs: no such file",
	} {
		if got := quiet(l); got != l {
			t.Errorf("%q\nis kept as %q", l, got)
		}
	}
}

// nowhere is a name without an address.
const nowhere = "nowhere.example"

// names answers name lookups on loopback and keeps what it was asked.
type names struct {
	port int
	mu   sync.Mutex
	got  []string
}

func (n *names) saw(name string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Contains(n.got, name)
}

func answerNames(t *testing.T) *names {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	n := &names{port: l.Addr().(*net.TCPAddr).Port}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				for {
					var size [2]byte
					if _, err := io.ReadFull(c, size[:]); err != nil {
						return
					}
					b := make([]byte, binary.BigEndian.Uint16(size[:]))
					if _, err := io.ReadFull(c, b); err != nil {
						return
					}
					var m dnsmessage.Message
					if m.Unpack(b) != nil || len(m.Questions) != 1 {
						return
					}
					q := m.Questions[0]
					n.mu.Lock()
					n.got = append(n.got, q.Name.String())
					n.mu.Unlock()
					a := dnsmessage.Message{Header: dnsmessage.Header{ID: m.ID, Response: true, RecursionAvailable: true}, Questions: m.Questions}
					if q.Name.String() == nowhere+"." {
						a.RCode = dnsmessage.RCodeNameError
					} else if q.Type == dnsmessage.TypeA {
						a.Answers = []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: q.Name, Type: q.Type, Class: q.Class, TTL: 60},
							Body: &dnsmessage.AResource{A: [4]byte{203, 0, 113, 7}}}}
					}
					b, _ = a.Pack()
					c.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(b))), b...))
				}
			}()
		}
	}()
	return n
}

func namesManager(t *testing.T, bin string) *Manager {
	t.Helper()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return NewManager(st, bin, filepath.Join(t.TempDir(), "run"), func() protocol.Env { return protocol.Env{Host: "203.0.113.10"} })
}

// The cores ask the loopback resolver for every name they open themselves, and
// the system's own when there is none.
func TestTheCoresAskTheLoopbackResolver(t *testing.T) {
	m := namesManager(t, t.TempDir())
	rp := &routePlan{set: routing.Defaults()}
	read := func(o obj) string {
		b, err := json.Marshal(o)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	x, s := read(m.xrayConfig(nil, rp, false)), read(m.singboxConfig(nil, nil, nil, rp, nil))
	if strings.Contains(x, `"dns"`) || strings.Contains(x, "domainStrategy\":\"ForceIP") || !strings.Contains(s, `"dns":{"servers":[{"tag":"local","type":"local"}]}`) {
		t.Errorf("without a resolver of its own the server asks elsewhere:\n%s\n%s", x, s)
	}
	rp.names = 5399
	x, s = read(m.xrayConfig(nil, rp, false)), read(m.singboxConfig(nil, nil, nil, rp, nil))
	for _, want := range []string{`"dns":{"queryStrategy":"UseSystem","servers":["tcp+local://127.0.0.1:5399"]}`,
		// UseIP would ask the system for every name that has no address
		`"streamSettings":{"sockopt":{"domainStrategy":"ForceIP","happyEyeballs":{"prioritizeIPv6":true,"tryDelayMs":250}}},"tag":"direct"`} {
		if !strings.Contains(x, want) {
			t.Errorf("Xray: no %s in\n%s", want, x)
		}
	}
	if want := `"dns":{"servers":[{"server":"127.0.0.1","server_port":5399,"tag":"local","type":"tcp"}]}`; !strings.Contains(s, want) {
		t.Errorf("sing-box: no %s in\n%s", want, s)
	}
}

// lookups stands for the resolver and keeps what the engine told it.
type lookups struct {
	port, asked int
	choice      string
	taken       map[int]bool
}

func (l *lookups) Port(choice string, taken map[int]bool) int {
	l.asked, l.choice, l.taken = l.asked+1, choice, maps.Clone(taken)
	return l.port
}

func (l *lookups) State(string) resolver.State { return resolver.State{} }

// The resolver is told which ports this server's protocols have, switched off
// ones too, and nothing else gets the port it has.
func TestTheResolverAndTheProtocolsShareNoPort(t *testing.T) {
	m, st := routingSetup(t)
	l := &lookups{}
	m.Names = l
	if _, err := m.build(); err != nil || l.asked != 0 {
		t.Errorf("a server that serves nobody needs no names: asked %d times (%v)", l.asked, err)
	}
	sshUser(t, st, "alice", nil)
	p := protocol.Get("ssh")
	in := &store.Inbound{Preset: p.ID, Port: 50022, Enabled: true, Params: protocol.Defaults(p, nil, "")}
	off := &store.Inbound{Preset: "vless-ws-tls", Port: 50443, Params: map[string]any{}}
	for _, x := range []*store.Inbound{in, off} {
		if err := st.CreateInbound(x); err != nil {
			t.Fatal(err)
		}
	}
	set := routing.Load(st)
	set.Names = resolver.HTTPS
	if _, err := routing.Save(st, set); err != nil {
		t.Fatal(err)
	}
	l.port = 40000 + int(in.ID%20000) // where the engine would put this protocol's own loopback port
	b, err := m.build()
	if err != nil {
		t.Fatal(err)
	}
	if l.choice != resolver.HTTPS {
		t.Errorf("the owner's choice does not reach the resolver: %q", l.choice)
	}
	for _, p := range []int{in.Port, off.Port, m.Xray.APIPort, m.RouterPort} {
		if !l.taken[p] {
			t.Errorf("the resolver does not know that port %d is taken", p)
		}
	}
	if !strings.Contains(string(b.xray), "tcp+local://127.0.0.1:"+strconv.Itoa(l.port)) {
		t.Errorf("Xray does not ask the resolver:\n%s", b.xray)
	}
	if ib := xrayInbound(t, b.xray, in.Tag()); ib == nil || js(ib["port"]) == strconv.Itoa(l.port) {
		t.Errorf("a protocol gets the resolver's port: %v", ib)
	}
}

// The real cores: a user opens a name, the loopback resolver is asked for it,
// and the log does not hold it. A name without an address is not asked a second
// time from the system. Set DUNVEX_TEST_BIN (xray and sing-box).
func TestRealCoresAskTheLoopbackResolver(t *testing.T) {
	bin := os.Getenv("DUNVEX_TEST_BIN")
	if bin == "" {
		t.Skip("DUNVEX_TEST_BIN not set")
	}
	const visited = "visited.example"
	m := namesManager(t, bin)
	rp := &routePlan{set: routing.Defaults()}
	port := func() int {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		return l.Addr().(*net.TCPAddr).Port
	}
	for _, name := range []string{"xray", "sing-box"} {
		t.Run(name, func(t *testing.T) {
			n := answerNames(t)
			rp.names = n.port
			in := port()
			c, cfg := m.Xray, obj{}
			if name == "xray" {
				c.APIPort = port()
				cfg = m.xrayConfig([]obj{{"tag": "in-1", "listen": "127.0.0.1", "port": in, "protocol": "socks", "settings": obj{"auth": "noauth"}}}, rp, false)
				cfg["log"] = obj{"access": "none", "loglevel": "info"} // how a connection failed
			} else {
				c = m.SingBox
				c.APIPort = port()
				cfg = m.singboxConfig([]obj{{"type": "socks", "tag": "in-1", "listen": "127.0.0.1", "listen_port": in}}, []string{"in-1"}, nil, rp, nil)
			}
			var wrote names // the lines as the core writes them
			before := c.OnLine
			c.OnLine = func(l string) bool {
				wrote.mu.Lock()
				wrote.got = append(wrote.got, l)
				wrote.mu.Unlock()
				return before != nil && before(l)
			}
			b, _ := json.Marshal(cfg)
			if err := c.Test(b); err != nil {
				t.Fatalf("%s refuses the config: %v", name, err)
			}
			if err := c.Apply(b); err != nil {
				t.Fatal(err)
			}
			defer c.Stop()
			for _, site := range []string{visited, nowhere} {
				var conn net.Conn
				var err error
				for end := time.Now().Add(15 * time.Second); ; time.Sleep(100 * time.Millisecond) {
					if conn, err = net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(in)); err == nil {
						break
					} else if time.Now().After(end) {
						t.Fatalf("%s does not listen: %v\n%s", name, err, strings.Join(c.Logs(), "\n"))
					}
				}
				defer conn.Close()
				conn.Write([]byte{5, 1, 0})
				io.ReadFull(conn, make([]byte, 2))
				conn.Write(append(append([]byte{5, 1, 0, 3, byte(len(site))}, site...), 0, 80))
				conn.Write([]byte("GET / HTTP/1.0\r\n\r\n"))
				for end := time.Now().Add(10 * time.Second); !n.saw(site + "."); time.Sleep(50 * time.Millisecond) {
					if time.Now().After(end) {
						t.Fatalf("%s did not ask the loopback resolver: it saw %v\n%s", name, n.got, strings.Join(c.Logs(), "\n"))
					}
				}
			}
			time.Sleep(6 * time.Second) // the connection fails meanwhile, which is written down
			for _, l := range c.Logs() {
				if strings.Contains(l, visited) && !strings.Contains(l, " [Info] ") { // which the panel's own configuration leaves out
					t.Errorf("the log of %s names the site: %s", name, l)
				}
			}
			wrote.mu.Lock()
			defer wrote.mu.Unlock()
			if l := strings.Join(wrote.got, "\n"); name == "sing-box" && !strings.Contains(l, "dns: lookup succeed for "+visited) {
				t.Errorf("%s writes other lines than the ones that are kept out:\n%s", name, l)
			}
			// the connection to it fails with what the loopback resolver said, and
			// nobody waited for the system's, which says "no such host"
			ends := map[string]string{"xray": "failed to open connection to tcp:" + nowhere, "sing-box": "router: lookup " + nowhere}[name]
			if l := strings.Join(wrote.got, "\n"); !strings.Contains(l, ends) || strings.Contains(l, "no such host") {
				t.Errorf("%s asks the system for a name without an address:\n%s", name, l)
			}
		})
	}
}
