package server

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// The profiles opened by the real cores (DUNVEX_TEST_BIN: a folder with xray
// and sing-box). Both ways out of the core, the VPN and straight from the
// device, are SOCKS servers of this test that note what is sent there, so
// nothing of it reaches a network.

// exit is one way out.
type exit struct {
	port int
	mu   sync.Mutex
	got  []string
}

func newExit(t *testing.T) *exit {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	e := &exit{port: ln.Addr().(*net.TCPAddr).Port}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go e.serve(c)
		}
	}()
	return e
}

func (e *exit) note(network, to string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.got = append(e.got, network+" "+to)
}

func (e *exit) since(n int) []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string{}, e.got[n:]...)
}

func (e *exit) serve(c net.Conn) {
	defer c.Close()
	c.SetDeadline(time.Now().Add(20 * time.Second))
	b := make([]byte, 262)
	if _, err := io.ReadFull(c, b[:2]); err != nil {
		return
	}
	io.ReadFull(c, b[:b[1]])
	c.Write([]byte{5, 0})
	if _, err := io.ReadFull(c, b[:3]); err != nil {
		return
	}
	cmd := b[1]
	to, err := readSocksAddr(c)
	if err != nil {
		return
	}
	if cmd == 1 {
		e.note("tcp", to)
		c.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0})
		c.Read(b) // whatever it says first, it gets no answer
		return
	}
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		return
	}
	defer pc.Close()
	go func() {
		p := make([]byte, 2048)
		for {
			n, _, err := pc.ReadFrom(p)
			if err != nil {
				return
			}
			if n > 4 {
				if to, err := readSocksAddr(bytes.NewReader(p[3:n])); err == nil {
					e.note("udp", to)
				}
			}
		}
	}()
	c.Write(binary.BigEndian.AppendUint16([]byte{5, 0, 0, 1, 127, 0, 0, 1}, uint16(pc.LocalAddr().(*net.UDPAddr).Port)))
	io.Copy(io.Discard, c)
}

// readSocksAddr reads a SOCKS address: its kind, the address and the port.
func readSocksAddr(r io.Reader) (string, error) {
	b := make([]byte, 256)
	if _, err := io.ReadFull(r, b[:1]); err != nil {
		return "", err
	}
	n := map[byte]int{1: 4, 4: 16}[b[0]]
	if b[0] == 3 {
		io.ReadFull(r, b[:1])
		n = int(b[0])
	}
	if _, err := io.ReadFull(r, b[:n+2]); err != nil {
		return "", err
	}
	host := string(b[:n])
	if a, ok := netip.AddrFromSlice(b[:n]); ok && (n == 4 || n == 16) {
		host = a.String()
	}
	return net.JoinHostPort(host, strconv.Itoa(int(binary.BigEndian.Uint16(b[n:])))), nil
}

func socksAddr(to string) []byte {
	host, port, _ := net.SplitHostPort(to)
	p, _ := strconv.Atoi(port)
	var b []byte
	if a, err := netip.ParseAddr(host); err != nil {
		b = append([]byte{3, byte(len(host))}, host...)
	} else if a.Is4() {
		b = append([]byte{1}, a.AsSlice()...)
	} else {
		b = append([]byte{4}, a.AsSlice()...)
	}
	return binary.BigEndian.AppendUint16(b, uint16(p))
}

// dnsQuestion asks for the IPv4 address of name.
func dnsQuestion(name string) []byte {
	b := []byte{0x12, 0x34, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0}
	for _, l := range strings.Split(name, ".") {
		b = append(append(b, byte(len(l))), l...)
	}
	return append(b, 0, 0, 1, 0, 1)
}

// sendThrough opens one connection, or sends one datagram, through the core's
// SOCKS port and holds it for a moment.
func sendThrough(t *testing.T, port int, network, to string, data []byte) {
	t.Helper()
	c, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(5*time.Second, func() { c.Close() })
	c.SetDeadline(time.Now().Add(4 * time.Second))
	b := make([]byte, 262)
	c.Write([]byte{5, 1, 0})
	io.ReadFull(c, b[:2])
	if network == "tcp" {
		c.Write(append([]byte{5, 1, 0}, socksAddr(to)...))
		io.ReadFull(c, b[:10])
		c.Write(data)
		return
	}
	c.Write([]byte{5, 3, 0, 1, 0, 0, 0, 0, 0, 0})
	if _, err := io.ReadFull(c, b[:10]); err != nil {
		t.Fatalf("no UDP through the core: %v", err)
	}
	u, err := net.Dial("udp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(int(binary.BigEndian.Uint16(b[8:])))))
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(5*time.Second, func() { u.Close() })
	u.Write(append(append([]byte{0, 0, 0}, socksAddr(to)...), data...))
}

// openWithCore runs core on a client config whose SOCKS port is port.
func openWithCore(t *testing.T, core string, cfg any, port int) {
	t.Helper()
	exe := filepath.Join(os.Getenv("DUNVEX_TEST_BIN"), core)
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	file := filepath.Join(t.TempDir(), "client.json")
	b, _ := json.Marshal(cfg)
	os.WriteFile(file, b, 0o600)
	var log bytes.Buffer
	cmd := exec.Command(exe, "run", "-c", file)
	cmd.Stdout, cmd.Stderr = &log, &log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cmd.Process.Kill()
		cmd.Wait()
		if t.Failed() {
			t.Logf("%s: %s", core, log.String())
		}
	})
	for i := 0; i < 100; i++ {
		if c, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port))); err == nil {
			c.Close()
			return
		}
		time.Sleep(150 * time.Millisecond)
	}
	t.Fatalf("%s did not open the profile: %s", core, log.String())
}

func testPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

// The Xray JSON and the sing-box profile of a user in each country, in the
// real cores: a question for a foreign name leaves only through the VPN and
// encrypted, whichever resolver the device asks (the home router's included),
// and so do port 853 and IPv6. The country's own sites still go straight.
func TestProfilesKeepQuestionsInsideInRealCores(t *testing.T) {
	if os.Getenv("DUNVEX_TEST_BIN") == "" {
		t.Skip("DUNVEX_TEST_BIN not set")
	}
	srv, users := leakServer(t)
	now := time.Now().Unix()
	open := map[string]func(t *testing.T, cc string, vpn, straight *exit) int{
		"xray": func(t *testing.T, cc string, vpn, straight *exit) int {
			var list []map[string]any
			if err := json.Unmarshal(srv.xrayProfile(reqAs("v2rayNG/2.4.0"), users[cc], now), &list); err != nil {
				t.Fatal(err)
			}
			cfg, port := list[len(list)-1], testPort(t) // the first is the line that shows the plan
			cfg["inbounds"].([]any)[0].(map[string]any)["port"] = port
			cfg["inbounds"].([]any)[1].(map[string]any)["port"] = testPort(t)
			for i, o := range cfg["outbounds"].([]any) {
				to := map[any]*exit{"proxy": vpn, "direct": straight}[o.(map[string]any)["tag"]]
				if to != nil {
					cfg["outbounds"].([]any)[i] = obj{"tag": o.(map[string]any)["tag"], "protocol": "socks",
						"settings": obj{"servers": []obj{{"address": "127.0.0.1", "port": to.port}}}}
				}
			}
			openWithCore(t, "xray", cfg, port)
			return port
		},
		"sing-box": func(t *testing.T, cc string, vpn, straight *exit) int {
			var cfg map[string]any
			if err := json.Unmarshal(srv.singboxProfile(reqAs("SFA/1.14.0 (Build 1; sing-box 1.14.0)"), users[cc], now), &cfg); err != nil {
				t.Fatal(err)
			}
			if f := cfg["route"].(map[string]any)["final"]; f != "proxy" {
				t.Fatalf("the profile sends the rest to %v: it has no line for this user", f)
			}
			port := testPort(t)
			way := func(tag string, e *exit) obj {
				return obj{"type": "socks", "tag": tag, "server": "127.0.0.1", "server_port": e.port}
			}
			cfg["inbounds"] = []obj{{"type": "socks", "tag": "in", "listen": "127.0.0.1", "listen_port": port}} // no TUN on the machine that runs the test
			cfg["outbounds"] = []obj{way("proxy", vpn), way("direct", straight)}
			delete(cfg["route"].(map[string]any), "auto_detect_interface")
			openWithCore(t, "sing-box", cfg, port)
			return port
		},
	}
	question := dnsQuestion("www.youtube.com")
	overTCP := append([]byte{0, byte(len(question))}, question...)
	for core, start := range open {
		for _, cc := range []string{"IR", "RU", "CN"} {
			t.Run(core+" in "+cc, func(t *testing.T) {
				vpn, straight := newExit(t), newExit(t)
				port := start(t, cc, vpn, straight)
				for _, p := range []struct {
					what, network, to string
					data              []byte
					vpn, straight     string // what is expected at each way out ("" = nothing)
				}{
					{"a question to the home router", "udp", "192.168.1.1:53", question, "1.1.1.1:443", ""},
					{"a question to the home router over TCP", "tcp", "192.168.1.1:53", overTCP, "1.1.1.1:443", ""},
					{"a question to a public resolver", "udp", "9.9.9.9:53", question, "1.1.1.1:443", ""},
					{"a question to an IPv6 resolver", "udp", "[2001:4860:4860::8888]:53", question, "1.1.1.1:443", ""},
					{"DNS over TLS", "tcp", "9.9.9.9:853", []byte("hello"), "tcp 9.9.9.9:853", ""},
					{"an IPv6 site", "tcp", "[2a00:1450:4001:830::200e]:443", []byte("hello"), "tcp [2a00:1450:4001:830::200e]:443", ""},
					{"a foreign site", "tcp", "www.youtube.com:443", []byte("hello"), "www.youtube.com:443", ""},
					{"a foreign site over QUIC", "udp", "www.youtube.com:443", []byte("hello"), "www.youtube.com:443", ""},
					{"one of the country's own sites", "tcp", domesticSite[cc] + ":443", []byte("hello"), "", domesticSite[cc] + ":443"},
				} {
					v, d := len(vpn.since(0)), len(straight.since(0))
					sendThrough(t, port, p.network, p.to, p.data)
					saw := func(e *exit, from int, want string) bool {
						return want != "" && strings.Contains(strings.Join(e.since(from), "\n"), want)
					}
					for i := 0; i < 60 && !saw(vpn, v, p.vpn) && !saw(straight, d, p.straight) && len(straight.since(d)) == 0; i++ {
						time.Sleep(100 * time.Millisecond)
					}
					if p.vpn != "" && !saw(vpn, v, p.vpn) {
						t.Errorf("%s: the VPN got %v, want %s", p.what, vpn.since(v), p.vpn)
					}
					if p.straight != "" && !saw(straight, d, p.straight) {
						t.Errorf("%s: straight from the device went %v, want %s", p.what, straight.since(d), p.straight)
					}
					if out := straight.since(d); p.straight == "" && len(out) > 0 {
						t.Errorf("%s: it left outside the VPN: %v", p.what, fmt.Sprint(out))
					}
				}
			})
		}
	}
}
