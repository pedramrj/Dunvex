package protocol

import (
	"fmt"
	"net/netip"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/store"
)

// ovpnApp is an OpenVPN app as far as a leak goes: which lines of a file it
// refuses, and what it does with IPv6. Taken from the option parsers of
// OpenVPN 2.4.12 and 2.6 (options.c) and OpenVPN 3 (client/cliopt.hpp,
// tun/client/tunprop.hpp), which OpenVPN Connect is built on.
type ovpnApp struct {
	name    string
	v3      bool            // OpenVPN 3: another option parser
	unknown map[string]bool // options this version does not know
}

var ovpnApps = []ovpnApp{
	{name: "OpenVPN 2.4 on Linux", unknown: map[string]bool{"block-ipv6": true, "block-outside-dns": true}},
	{name: "OpenVPN 2.4 on Windows", unknown: map[string]bool{"block-ipv6": true}},
	{name: "OpenVPN 2.6 on Linux", unknown: map[string]bool{"block-outside-dns": true}},
	{name: "OpenVPN 2.6 on Windows"},
	{name: "Tunnelblick (OpenVPN 2.6 on macOS)", unknown: map[string]bool{"block-outside-dns": true}},
	{name: "OpenVPN Connect", v3: true},
}

// v3Refuses are the options OpenVPN 3 takes only from the server: a file that
// holds one is refused, "setenv opt" in front or not.
var v3Refuses = map[string]bool{"ifconfig": true, "ifconfig-ipv6": true, "topology": true, "route-gateway": true,
	"ping": true, "ping-restart": true, "peer-id": true, "auth-token": true}

// open reads a file the way the app does: the options it takes, or why it
// refuses the file.
func (a ovpnApp) open(file string) (map[string][]string, error) {
	opts, ignore, block := map[string][]string{}, map[string]bool{}, ""
	for _, line := range strings.Split(file, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case block != "":
			if line == "</"+block+">" {
				block = ""
			}
			continue
		case line == "" || line[0] == '#' || line[0] == ';':
			continue
		case line[0] == '<':
			block = strings.Trim(line, "<>")
			opts[block] = nil
			continue
		}
		f, soft := strings.Fields(line), false
		if len(f) > 2 && f[0] == "setenv" && f[1] == "opt" {
			f, soft = f[2:], true
		}
		if f[0] == "ignore-unknown-option" {
			for _, o := range f[1:] {
				ignore[o] = true
			}
		}
		if a.v3 && v3Refuses[f[0]] {
			return nil, fmt.Errorf("%s may only come from the server", f[0])
		}
		if a.unknown[f[0]] {
			if !soft && !ignore[f[0]] {
				return nil, fmt.Errorf("unrecognized option %s", f[0])
			}
			continue
		}
		opts[f[0]] = f[1:]
	}
	return opts, nil
}

// pushed is what the server of an endpoint sends the app, as options.
func pushed(ep obj) map[string][]string {
	out := map[string][]string{}
	for _, a := range ep["address"].([]string) {
		if p := netip.MustParsePrefix(a); p.Addr().Is6() {
			out["ifconfig-ipv6"] = []string{p.Addr().Next().String() + fmt.Sprintf("/%d", p.Bits()), p.Addr().String()}
		} else {
			out["ifconfig"] = []string{p.Addr().Next().String()}
		}
	}
	push := ep["push"].(obj)
	if push["redirect_gateway"] == true {
		flags, _ := push["redirect_gateway_flags"].([]string)
		if len(flags) == 0 {
			flags = []string{"def1"}
		}
		out["redirect-gateway"] = flags
	}
	if push["block_outside_dns"] == true {
		out["block-outside-dns"] = nil
	}
	for _, d := range push["dns"].([]string) {
		out["dns"] = append(out["dns"], d)
	}
	return out
}

// keepsIPv6In: the app sends IPv6 into the tunnel (which refuses it), or
// refuses it itself; false: IPv6 goes out past the VPN.
func (a ovpnApp) keepsIPv6In(file, push map[string][]string) bool {
	_, blocked := file["block-ipv6"]
	_, addr := push["ifconfig-ipv6"]
	routed := false
	for _, f := range push["redirect-gateway"] {
		routed = routed || f == "ipv6"
	}
	if a.v3 && blocked {
		return true // OpenVPN 3 blocks the family on its own
	}
	return addr && routed // OpenVPN 2 needs an address on the tunnel to route IPv6 into it
}

// A new OpenVPN keeps IPv6 and DNS inside on every app, and no app refuses the file.
func TestOpenVPNKeepsIPv6AndDNSInside(t *testing.T) {
	u := &store.User{Name: "sara", Password: "sara-pass"}
	for _, preset := range []string{OvpnUDP, OvpnTCP} {
		p, in := ovpnInbound(t, 21, preset)
		file := Link(p, in, u, Env{Host: "203.0.113.10"}, "Helsinki")
		ep, err := OpenVPNEndpoint(p, in, []*store.User{u}, Env{})
		if err != nil {
			t.Fatal(err)
		}
		push := pushed(ep)
		for _, a := range ovpnApps {
			opts, err := a.open(file)
			if err != nil {
				t.Errorf("%s: %s refuses the file: %v", preset, a.name, err)
				continue
			}
			if !a.keepsIPv6In(opts, push) {
				t.Errorf("%s: on %s IPv6 goes out past the VPN", preset, a.name)
			}
			_, inFile := opts["block-outside-dns"]
			if _, sent := push["block-outside-dns"]; !a.unknown["block-outside-dns"] && (!inFile || !sent) {
				t.Errorf("%s: %s may ask other networks' DNS (in the file %v, from the server %v)", preset, a.name, inFile, sent)
			}
		}
		if len(push["dns"]) == 0 {
			t.Errorf("%s: no DNS inside the tunnel", preset)
		}
	}
}

// The files handed out before are repaired by the server once the owner turns
// it on, and until then the server sends exactly what it sent before: a device
// whose IPv6 is switched off (a router, some Linux systems) fails on an IPv6
// address, so an update alone must not send one.
func TestOpenVPNFromBeforeWaitsForTheOwner(t *testing.T) {
	u := &store.User{Name: "sara", Password: "sara-pass"}
	p, in := ovpnInbound(t, 22, OvpnUDP)
	delete(in.Params, OvpnIPv6) // as an earlier version saved it
	again := &store.Inbound{ID: 22, Preset: p.ID, Port: 1194, Params: Defaults(p, in.Params, "")}
	if _, decided := again.Params[OvpnIPv6]; decided {
		t.Fatal("saving an earlier OpenVPN again decided for its owner")
	}
	old, err := OpenVPNEndpoint(p, again, []*store.User{u}, Env{})
	if err != nil {
		t.Fatal(err)
	}
	if a := old["address"].([]string); len(a) != 1 || a[0] != "10.208.22.1/24" {
		t.Errorf("address %v", a)
	}
	if f, ok := old["push"].(obj)["redirect_gateway_flags"]; ok {
		t.Errorf("flags %v", f)
	}
	if OpenVPNRefusal(again) != nil {
		t.Error("a rule for IPv6 the tunnel does not carry")
	}
	// the file an earlier version wrote
	const oldFile = "client\ndev tun\nproto udp\nremote 203.0.113.10 1194\nresolv-retry infinite\nnobind\npersist-key\npersist-tun\nremote-cert-tls server\nauth-user-pass\nverb 3\n"
	again.Params[OvpnIPv6] = true
	ep, err := OpenVPNEndpoint(p, again, []*store.User{u}, Env{})
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range ovpnApps {
		opts, err := a.open(oldFile)
		if err != nil {
			t.Fatalf("%s: %v", a.name, err)
		}
		if a.keepsIPv6In(opts, pushed(old)) {
			t.Errorf("%s: the test itself is wrong: the old server leaked", a.name)
		}
		if !a.keepsIPv6In(opts, pushed(ep)) {
			t.Errorf("%s: an old file still lets IPv6 past the VPN", a.name)
		}
	}
	again.Params[OvpnIPv6] = false // and the owner may say no
	if ep, _ := OpenVPNEndpoint(p, again, nil, Env{}); len(ep["address"].([]string)) != 1 {
		t.Error("turned off, and still sent")
	}
}

// What comes out of the tunnel over IPv6 is refused at once, so apps go on
// over IPv4: it has no user to be counted as, and many servers have no IPv6.
func TestOpenVPNRefusesIPv6FromTheTunnel(t *testing.T) {
	seen := map[netip.Prefix]int64{}
	for _, id := range []int64{1, 2, 300, 12289, 12288*7 + 1} {
		_, in := ovpnInbound(t, id, OvpnUDP)
		n := OvpnSubnet6(id)
		if a := n.Addr(); !a.IsPrivate() || !a.Is6() || n.Bits() != 64 {
			t.Errorf("%d: %v is no private IPv6 /64", id, n)
		}
		if prev, dup := seen[n]; dup {
			t.Errorf("inbounds %d and %d share %v", prev, id, n)
		}
		seen[n] = id
		r := OpenVPNRefusal(in)
		if r["action"] != "reject" || r["source_ip_cidr"].([]string)[0] != n.String() || r["inbound"].([]string)[0] != in.Tag() {
			t.Errorf("%d: %v", id, r)
		}
	}
}

// The tunnel carries IPv4 alone, so a DNS server given by an IPv6 address
// answers nobody in it: it is not sent, and one alone is not accepted.
func TestOpenVPNSendsOnlyDNSItCarries(t *testing.T) {
	p, in := ovpnInbound(t, 23, OvpnUDP)
	in.Params["dns"] = "2606:4700:4700::1111, 1.0.0.1"
	ep, err := OpenVPNEndpoint(p, in, nil, Env{})
	if err != nil {
		t.Fatal(err)
	}
	if d := ep["push"].(obj)["dns"].([]string); len(d) != 1 || d[0] != "1.0.0.1" {
		t.Errorf("DNS %v", d)
	}
	in.Params["dns"] = "2606:4700:4700::1111" // saved by an earlier version
	ep, _ = OpenVPNEndpoint(p, in, nil, Env{})
	if d := ep["push"].(obj)["dns"].([]string); len(d) != 1 || d[0] != "1.1.1.1" {
		t.Errorf("DNS %v", d)
	}
	if err := CheckParams(p, in.Params); err == nil || !strings.Contains(err.Error(), "IPv4") {
		t.Errorf("IPv6 DNS alone: %v", err)
	}
}
