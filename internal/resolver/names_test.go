package resolver

import (
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const stub = "# This is /run/systemd/resolve/stub-resolv.conf\nnameserver 127.0.0.53\noptions edns0 trust-ad\nsearch .\n"

// onServer is a server with these files.
func onServer(t *testing.T, files map[string]string) *Names {
	t.Helper()
	t.Setenv("DUNVEX_DNS", "")
	n := New(t.Logf)
	n.root = t.TempDir()
	n.addrs = func() ([]net.Addr, error) {
		return []net.Addr{&net.IPNet{IP: net.IPv4(10, 0, 0, 9), Mask: net.CIDRMask(24, 32)}, &net.IPNet{IP: net.ParseIP("fd00::9"), Mask: net.CIDRMask(64, 128)}}, nil
	}
	n.from = func(to netip.Addr) netip.Addr {
		// its containers, its tunnel over IPv4 and IPv6, and the way out
		for _, way := range [][2]string{{"172.17.0.0/16", "172.17.0.1"}, {"10.8.0.0/24", "10.8.0.2"}, {"fd17::/64", "fd17::1"}, {"0.0.0.0/0", "10.0.0.9"}, {"::/0", "fd00::9"}} {
			if netip.MustParsePrefix(way[0]).Contains(to) {
				return netip.MustParseAddr(way[1])
			}
		}
		return netip.Addr{}
	}
	for p, text := range files {
		put(t, n, p, text)
	}
	t.Cleanup(func() {
		if n.s != nil {
			n.s.Close()
		}
	})
	return n
}

func put(t *testing.T, n *Names, p, text string) {
	t.Helper()
	p = filepath.Join(n.root, p)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Where nobody chose the server's DNS, names go over HTTPS by themselves. Any
// other address may have been picked for its answers, and stays.
func TestADNSThatMayBeChosenStays(t *testing.T) {
	const conf, behind = "etc/resolv.conf", "run/systemd/resolve/resolv.conf"
	one := func(ips ...string) map[string]string {
		return map[string]string{conf: "# x\nsearch a.b\nnameserver " + strings.Join(ips, "\nnameserver ") + "\noptions edns0\n"}
	}
	for _, c := range []struct {
		what  string
		files map[string]string
		stays string // the addresses that stay; "": HTTPS
	}{
		{"the data centre's, handed out with the network, behind systemd-resolved", map[string]string{conf: stub, behind: "nameserver 203.0.113.53\nnameserver 203.0.113.54\n",
			"run/systemd/netif/leases/2": "# This is private data. Do not parse.\nADDRESS=198.51.100.7\nDNS=203.0.113.53 203.0.113.54\nNTP=203.0.113.9\n"}, ""},
		{"the same from dhclient", map[string]string{conf: "nameserver 203.0.113.53\n",
			"var/lib/dhcp/dhclient.eth0.leases": "lease {\n  interface \"eth0\";\n  option domain-name-servers 203.0.113.54,203.0.113.53;\n}\n"}, ""},
		{"a data centre's, written into its image", one("185.12.64.1", "2a01:4ff:ff00::add:2"), ""},
		{"the big open ones", one("8.8.8.8", "1.0.0.1", "2606:4700:4700::1111"), ""},
		{"the host's, at a link-local address", one("169.254.169.254", "fe80::1%eth0"), ""},
		{"the host's, at a private address", one("10.0.0.2", "fd00:ec2::253"), ""},

		{"the host's, handed out for a second network", map[string]string{conf: "nameserver 172.17.0.2\n", "run/systemd/netif/leases/3": "DNS=172.17.0.2\n"}, ""},

		{"one in a container on the server", one("172.17.0.2"), "172.17.0.2"},
		{"one at the other end of a tunnel", one("10.8.0.1", "fd17::2"), "10.8.0.1 fd17::2"},
		{"an address nobody here knows", one("203.0.113.53"), "203.0.113.53"},
		{"one of them is enough", one("8.8.8.8", "203.0.113.53"), "203.0.113.53"},
		{"the same behind systemd-resolved", map[string]string{conf: stub, behind: "nameserver 203.0.113.53\nnameserver 198.51.100.53\n",
			"run/systemd/netif/leases/2": "DNS=198.51.100.53\n"}, "203.0.113.53"},
		{"one that opens sites, at a private address", one("10.202.10.202"), "10.202.10.202"},
		{"open ones that leave sites out", one("1.1.1.3", "9.9.9.9"), "1.1.1.3 9.9.9.9"},
		{"one on the server itself", one("127.0.0.1"), "127.0.0.1"},
		{"the same over IPv6", one("::1"), "::1"},
		{"none named, which is the one on the server itself", map[string]string{conf: "search a.b\n"}, "127.0.0.1"},
		{"one on the server itself, at its address in the private network", one("10.0.0.9", "fd00::9"), "10.0.0.9 fd00::9"},
		{"one on the server itself, at a port of its own behind systemd-resolved", map[string]string{conf: stub, behind: "nameserver 10.0.0.2\n",
			"etc/systemd/resolved.conf.d/dns.conf": "[Resolve]\n#DNS=192.0.2.1:54\nDNS=127.0.0.1:5335 8.8.8.8#dns.google\n"}, "127.0.0.1:5335"},
		{"systemd-resolved that does not say whom it asks", map[string]string{conf: stub}, "127.0.0.53"},
		{"one with names of its own", one("100.100.100.100"), "100.100.100.100"},
	} {
		n := onServer(t, c.files)
		if got := n.State(Auto); strings.Join(got.Own, " ") != c.stays || got.Secure != (c.stays == "") || got.Held {
			t.Errorf("%s: %+v", c.what, got)
		}
		if p := n.Port(Auto, nil); (p != 0) != (c.stays == "") {
			t.Errorf("%s: the cores ask port %d", c.what, p)
		}
		// the owner's word counts in every case, and the environment above it
		if got := n.State(HTTPS); !got.Secure || len(got.Own) > 0 || n.Port(HTTPS, nil) == 0 {
			t.Errorf("%s, switched on: %+v", c.what, got)
		}
		if got := n.State(System); got.Secure || len(got.Own) > 0 || n.Port(System, nil) != 0 {
			t.Errorf("%s, switched off: %+v", c.what, got)
		}
		t.Setenv("DUNVEX_DNS", "system")
		if got := n.State(HTTPS); got.Secure || !got.Held || n.Port(HTTPS, nil) != 0 {
			t.Errorf("%s: DUNVEX_DNS=system is not heard: %+v", c.what, got)
		}
	}
}

// Which of the server's addresses leads somewhere is asked of the system, and
// nothing is sent for it.
func TestTheAddressThatLeadsThere(t *testing.T) {
	for _, s := range []string{"127.0.0.1", "127.8.8.8"} {
		if got := wayTo(netip.MustParseAddr(s)); !got.IsLoopback() {
			t.Errorf("to %s from %v", s, got)
		}
	}
	if got := wayTo(netip.Addr{}); got.IsValid() {
		t.Errorf("to nowhere from %v", got)
	}
}

// The files are written again from time to time. A moment without them changes
// nothing: a change restarts the cores and cuts everybody.
func TestAMomentWithoutTheFilesChangesNothing(t *testing.T) {
	const conf, behind, lease = "etc/resolv.conf", "run/systemd/resolve/resolv.conf", "run/systemd/netif/leases/2"
	n := onServer(t, map[string]string{conf: stub, behind: "nameserver 203.0.113.53\n", lease: "DNS=203.0.113.53\n"})
	if !n.State(Auto).Secure {
		t.Fatal("the data centre's DNS counts as chosen")
	}
	put(t, n, lease, "")
	if got := n.State(Auto); !got.Secure {
		t.Errorf("while the lease is written again: %+v", got)
	}
	put(t, n, behind, "")
	if got := n.State(Auto); !got.Secure {
		t.Errorf("while systemd-resolved starts again: %+v", got)
	}
	n = onServer(t, map[string]string{conf: "nameserver 203.0.113.53\n"})
	n.State(Auto)
	put(t, n, conf, "")
	if got := n.State(Auto); got.Secure {
		t.Errorf("the owner's DNS is passed over while its file is written again: %+v", got)
	}
	put(t, n, conf, "nameserver 8.8.8.8\n")
	if got := n.State(Auto); !got.Secure {
		t.Errorf("another DNS is not noticed: %+v", got)
	}
}

// The resolver never sits on a port that a protocol of the owner has.
func TestThePortIsNoProtocols(t *testing.T) {
	n := onServer(t, map[string]string{"etc/resolv.conf": "nameserver 8.8.8.8\n"})
	even := map[int]bool{}
	for p := 0; p < 65536; p += 2 {
		even[p] = true
	}
	first := n.Port(Auto, even)
	if first == 0 || even[first] {
		t.Fatalf("it took port %d, which a protocol has", first)
	}
	if got := n.Port(Auto, even); got != first {
		t.Errorf("the port went from %d to %d without a reason: the cores would start again", first, got)
	}
	// the owner gives that port to a protocol
	next := n.Port(Auto, map[int]bool{first: true})
	if next == 0 || next == first {
		t.Fatalf("it stays on port %d", next)
	}
	l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(first))
	if err != nil {
		t.Fatalf("the protocol cannot have its port: %v", err)
	}
	l.Close()
	// switched off, it still answers cores that run with it until they start again
	if n.Port(System, nil) != 0 {
		t.Fatal("switched off, the cores still ask it")
	}
	c, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", next))
	if err != nil {
		t.Fatalf("it is gone before the cores are: %v", err)
	}
	c.Close()
	if got := n.Port(HTTPS, nil); got != next {
		t.Errorf("switched on again it has another port: %d, was %d", got, next)
	}
}
