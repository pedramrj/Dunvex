package protocol

import (
	"crypto/x509"
	"encoding/pem"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/store"
)

func ovpnInbound(t *testing.T, id int64, preset string) (*Preset, *store.Inbound) {
	t.Helper()
	p := Get(preset)
	in := &store.Inbound{ID: id, Preset: p.ID, Port: 1194, Enabled: true, Params: Defaults(p, nil, "vpn.example.com")}
	if err := CheckParams(p, in.Params); err != nil {
		t.Fatal(err)
	}
	return p, in
}

func parseCert(t *testing.T, s string) *x509.Certificate {
	t.Helper()
	b, _ := pem.Decode([]byte(s))
	if b == nil {
		t.Fatalf("no PEM in %q", s)
	}
	c, err := x509.ParseCertificate(b.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// The keys an OpenVPN inbound makes: a CA that signed the server's
// certificate (which OpenVPN's remote-cert-tls server accepts), the CA's key
// gone, and a tls-crypt key in OpenVPN's own form. They stay when saved again.
func TestOpenVPNKeys(t *testing.T) {
	_, in := ovpnInbound(t, 7, OvpnUDP)
	ca, srv := parseCert(t, in.Str("ovpnCA")), parseCert(t, in.Str("ovpnCert"))
	if !ca.IsCA || ca.KeyUsage&x509.KeyUsageCertSign == 0 {
		t.Errorf("CA: %+v", ca)
	}
	pool := x509.NewCertPool()
	pool.AddCert(ca)
	if _, err := srv.Verify(x509.VerifyOptions{Roots: pool, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, CurrentTime: time.Now().AddDate(15, 0, 0)}); err != nil {
		t.Errorf("the server's certificate does not chain to the CA for 15 years: %v", err)
	}
	if srv.Subject.CommonName != ovpnServerName || srv.KeyUsage != x509.KeyUsageDigitalSignature|x509.KeyUsageKeyAgreement || srv.IsCA {
		t.Errorf("server certificate: %q %v %v", srv.Subject.CommonName, srv.KeyUsage, srv.IsCA)
	}
	for k := range in.Params {
		if strings.Contains(strings.ToLower(k), "cakey") {
			t.Errorf("the CA's key was kept: %s", k)
		}
	}
	key := in.Str("ovpnTLSCrypt")
	lines := strings.Split(strings.TrimSpace(key), "\n")
	if len(lines) != 18 || lines[0] != "-----BEGIN OpenVPN Static key V1-----" || len(lines[1]) != 32 {
		t.Errorf("tls-crypt key:\n%s", key)
	}
	again := Defaults(Get(OvpnUDP), in.Params, "")
	if again["ovpnCert"] != in.Params["ovpnCert"] || again["ovpnTLSCrypt"] != key {
		t.Error("saving again made new keys")
	}
	_, other := ovpnInbound(t, 8, OvpnUDP)
	if other.Str("ovpnCA") == in.Str("ovpnCA") || other.Str("ovpnTLSCrypt") == key {
		t.Error("two inbounds share keys")
	}
}

// The .ovpn file: the server's address and port, the transport, the pinned
// name, the user signs in, and the CA and tls-crypt key inline.
func TestOpenVPNProfile(t *testing.T) {
	u := &store.User{Name: "sara", Password: "sara-pass"}
	for _, c := range []struct {
		preset, host, proto, remote string
		exit                        bool
	}{
		{OvpnUDP, "203.0.113.10", "proto udp", "remote 203.0.113.10 1194", true},
		{OvpnTCP, "vpn.example.com", "proto tcp", "remote vpn.example.com 1194", false},
		{OvpnUDP, "2001:db8::1", "proto udp", "remote 2001:db8::1 1194", true},
	} {
		p, in := ovpnInbound(t, 9, c.preset)
		f := Link(p, in, u, Env{Host: c.host}, `🇫🇮 Helsinki · "OpenVPN"`)
		for _, want := range []string{"client\n", "dev tun\n", c.proto + "\n", c.remote + "\n", "remote-cert-tls server\n",
			"verify-x509-name dunvex-openvpn name\n", "auth-user-pass\n", `setenv FRIENDLY_NAME "🇫🇮 Helsinki · 'OpenVPN'"`,
			"<ca>\n-----BEGIN CERTIFICATE-----", "</ca>\n<tls-crypt>\n-----BEGIN OpenVPN Static key V1-----", "</tls-crypt>\n"} {
			if !strings.Contains(f, want) {
				t.Errorf("%s: no %q in\n%s", c.preset, want, f)
			}
		}
		if strings.Contains(f, "explicit-exit-notify") != c.exit {
			t.Errorf("%s: explicit-exit-notify %v", c.preset, !c.exit)
		}
		if strings.Contains(f, u.Password) || strings.Contains(f, in.Str("ovpnKey")) {
			t.Errorf("%s: the file holds a secret it should not", c.preset)
		}
		if d := Details(p, in, u, Env{}); d != "Username: sara\nPassword: sara-pass" {
			t.Errorf("details %q", d)
		}
	}
}

// The server: its users, the inbound's own /24 with the server at .1, the
// keys, and what it pushes; with no keys it says so rather than start.
func TestOpenVPNEndpoint(t *testing.T) {
	p, in := ovpnInbound(t, 300, OvpnTCP)
	in.Params["dns"] = "9.9.9.9, 149.112.112.112"
	users := []*store.User{{Name: "sara", Password: "pw-1"}, {Name: "reza", Password: "pw-2"}}
	ep, err := OpenVPNEndpoint(p, in, users, Env{Listen: "0.0.0.0"})
	if err != nil {
		t.Fatal(err)
	}
	if ep["type"] != "openvpn-server" || ep["tag"] != "in-300" || ep["network"] != "tcp" || ep["listen"] != "0.0.0.0" || ep["listen_port"] != 1194 {
		t.Errorf("endpoint %v", ep)
	}
	if a := ep["address"].([]string)[0]; a != "10.209.44.1/24" {
		t.Errorf("address %s", a)
	}
	us := ep["users"].([]obj)
	if len(us) != 2 || us[1]["username"] != "reza" || us[1]["password"] != "pw-2" {
		t.Errorf("users %v", us)
	}
	tls := ep["tls"].(obj)
	if tls["verify_client_certificate"] != "none" || tls["control_wrap"].(obj)["type"] != "tls_crypt" || tls["certificate"] != in.Str("ovpnCert") {
		t.Errorf("tls %v", tls)
	}
	push := ep["push"].(obj)
	if push["redirect_gateway"] != true || strings.Join(push["dns"].([]string), " ") != "9.9.9.9 149.112.112.112" || push["block_outside_dns"] != true {
		t.Errorf("push %v", push)
	}
	delete(in.Params, "ovpnKey")
	if _, err := OpenVPNEndpoint(p, in, users, Env{}); err == nil {
		t.Error("no error without the server's key")
	}
}

// Each address of an inbound's /24 is counted as a user of its own, and the
// names read back; the networks of different inbounds never meet.
func TestOpenVPNSlots(t *testing.T) {
	_, in := ovpnInbound(t, 12, OvpnUDP)
	rules, outs, users, names := OpenVPNAccounting(in, 41000)
	if len(rules) != OvpnClients || len(outs) != OvpnClients || len(users) != OvpnClients || len(names) != OvpnClients {
		t.Fatalf("%d %d %d %d", len(rules), len(outs), len(users), len(names))
	}
	if rules[0]["source_ip_cidr"].([]string)[0] != "10.208.12.2/32" || rules[0]["outbound"] != "ovpn:12:2" || rules[OvpnClients-1]["outbound"] != "ovpn:12:254" {
		t.Errorf("rules %v … %v", rules[0], rules[OvpnClients-1])
	}
	if outs[0]["server_port"] != 41000 || outs[0]["password"] != users[0]["password"] || outs[0]["password"] == outs[1]["password"] || len(outs[0]["password"].(string)) < 20 {
		t.Errorf("slot %v / %v", outs[0], users[0])
	}
	_, _, again, _ := OpenVPNAccounting(in, 41000)
	if again[5]["password"] != users[5]["password"] {
		t.Error("the slots' passwords change between builds")
	}
	id, addr, ok := ParseOvpnSlot("ovpn:12:77")
	if !ok || id != 12 || addr != netip.MustParseAddr("10.208.12.77") {
		t.Errorf("%d %v %v", id, addr, ok)
	}
	for _, bad := range []string{"alice", "ovpn:12", "ovpn:x:3", "ovpn:12:1", "ovpn:12:255", "ovpn:0:3"} {
		if _, _, ok := ParseOvpnSlot(bad); ok {
			t.Errorf("%q read as a slot", bad)
		}
	}
	seen := map[netip.Prefix]int64{}
	for id := int64(1); id <= 48*256; id++ {
		s := OvpnSubnet(id)
		if prev, dup := seen[s]; dup {
			t.Fatalf("inbounds %d and %d share %v", prev, id, s)
		}
		if a := s.Addr().As4(); a[0] != 10 || a[1] < 208 {
			t.Fatalf("%d: %v outside 10.208.0.0 to 10.255.255.0", id, s)
		}
		seen[s] = id
	}
}

func TestOpenVPNDNS(t *testing.T) {
	p := Get(OvpnUDP)
	for in, want := range map[string]string{"1.1.1.1": "1.1.1.1", "8.8.8.8,  9.9.9.9": "8.8.8.8, 9.9.9.9", "2606:4700:4700::1111 1.0.0.1": "2606:4700:4700::1111, 1.0.0.1"} {
		params := Defaults(p, map[string]any{"dns": in}, "")
		if err := CheckParams(p, params); err != nil || params["dns"] != want {
			t.Errorf("%q: %v %v", in, params["dns"], err)
		}
	}
	for _, bad := range []string{"dns.google", "10.0.0.1", "192.168.1.1", "127.0.0.1", "100.64.0.1", "0.0.0.0", "1.1.1.1, 2.2.2.2, 3.3.3.3, 4.4.4.4, 5.5.5.5", "tls://1.1.1.1"} {
		params := Defaults(p, map[string]any{"dns": bad}, "")
		if err := CheckParams(p, params); err == nil || !strings.Contains(err.Error(), "DNS for clients") {
			t.Errorf("%q: %v", bad, err)
		}
	}
	// AmneziaWG keeps its own field as written
	awg := Get("amneziawg")
	params := Defaults(awg, map[string]any{"dns": "10.0.0.1"}, "")
	if err := CheckParams(awg, params); err != nil || params["dns"] != "10.0.0.1" {
		t.Errorf("AmneziaWG's DNS: %v %v", params["dns"], err)
	}
}

func TestParseOvpnLog(t *testing.T) {
	up := "+0330 2026-12-03 06:08:47 INFO endpoint/openvpn-server[in-12]: peer connected: 203.0.113.5:51234, user \"alice\", IPv4 10.208.12.6"
	p, isUp, ok := ParseOvpnLog(up)
	if !ok || !isUp || p.Tag != "in-12" || p.Peer != "203.0.113.5:51234" || p.User != "alice" || p.IP != netip.MustParseAddr("10.208.12.6") {
		t.Errorf("%+v %v %v", p, isUp, ok)
	}
	p, isUp, ok = ParseOvpnLog("INFO endpoint/openvpn-server[in-12]: peer connected: [2001:db8::5]:4000, user \"r.e-z_a\", IPv4 10.208.12.7, IPv6 fd00::7")
	if !ok || !isUp || p.Peer != "[2001:db8::5]:4000" || p.User != "r.e-z_a" || p.IP != netip.MustParseAddr("10.208.12.7") {
		t.Errorf("v6: %+v", p)
	}
	for line, peer := range map[string]string{
		"INFO endpoint/openvpn-server[in-3]: peer disconnected: 198.51.100.4:999":                                            "198.51.100.4:999",
		"WARN endpoint/openvpn-server[in-3]: peer disconnected abnormally: 198.51.100.4:999: read: connection reset by peer": "198.51.100.4:999",
	} {
		p, isUp, ok := ParseOvpnLog(line)
		if !ok || isUp || p.Peer != peer || p.Tag != "in-3" {
			t.Errorf("%q: %+v %v %v", line, p, isUp, ok)
		}
	}
	for _, other := range []string{
		"INFO endpoint/openvpn-server[in-1]: inbound connection from 10.208.1.2:37982",
		"INFO endpoint/openvpn-server[in-1]: udp server started at 127.0.0.1:38100",
		"WARN endpoint/openvpn-server[in-1]: authentication rejected for peer 127.0.0.1:5000",
		"INFO inbound/vless[in-3]: [alice] inbound connection to example.com:443",
		"INFO endpoint/openvpn-server[in-1]: peer connected: 1.2.3.4:5, user \"x\"", // no address
	} {
		if _, _, ok := ParseOvpnLog(other); ok {
			t.Errorf("read %q", other)
		}
	}
}
