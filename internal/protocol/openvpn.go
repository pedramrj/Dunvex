package protocol

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/pedramrj/dunvex/internal/store"
)

// OpenVPN is served by sing-box's openvpn-server endpoint (sing-box 1.14 and
// newer, built with with_openvpn). Each user signs in with their name and
// password. A certificate authority made for the inbound signs the server's
// certificate and is then thrown away, so the .ovpn files pin that one server;
// tls-crypt wraps the control channel, so a probe without the profile gets no
// answer. The tunnel's traffic leaves through sing-box's routing like every
// other protocol's.
//
// sing-box does not tell which user a tunnel's connection belongs to, so every
// address of the inbound's /24 gets a rule that brings its traffic back into
// sing-box through a SOCKS inbound on loopback, as a user named after the
// address (OvpnSlotName). The counters of that user are the address's
// traffic, and the engine hands them to whoever holds the address, as the
// "peer connected" lines of sing-box's log say.

// The two OpenVPN presets: UDP, and TCP for networks that drop UDP.
const (
	OvpnUDP = "openvpn"
	OvpnTCP = "openvpn-tcp"
)

// OvpnSingbox is the oldest sing-box with an OpenVPN server.
const OvpnSingbox = "1.14.0"

// OvpnClients is how many devices one OpenVPN inbound serves at once: the
// addresses of its /24 after the server's own (.2 to .254).
const OvpnClients = 253

// ovpnServerName is the name in the server's certificate, which the profiles
// check (verify-x509-name).
const ovpnServerName = "dunvex-openvpn"

const ovpnSlotPrefix = "ovpn:"

// OvpnIPv6 is the switch that keeps a device's IPv6 inside the tunnel: the
// server gives the device an IPv6 address and routes all IPv6 to itself, where
// it is refused (OpenVPNRefusal), so apps go on over IPv4. Without it a device
// that has IPv6 reaches IPv6 sites past the VPN. It is on for new inbounds. One
// saved before it existed has no value until its owner picks one (the server's
// privacy questions): OpenVPN 2 on a device whose IPv6 is switched off, such as
// some routers, ends with an error when it is given an IPv6 address.
const OvpnIPv6 = "ipv6In"

// IsOpenVPN reports whether p is one of the OpenVPN presets.
func IsOpenVPN(p *Preset) bool { return p != nil && p.proto == "openvpn-server" }

// ovpnOldFiles marks an inbound whose files went out before they held
// block-ipv6 and block-outside-dns: its users are told to download them again.
const ovpnOldFiles = "ovpnOldFiles"

// OvpnOldFiles reports whether users may hold a file of in from before.
func OvpnOldFiles(in *store.Inbound) bool {
	_, decided := in.Params[OvpnIPv6]
	return IsOpenVPN(Get(in.Preset)) && (!decided || in.Bool(ovpnOldFiles))
}

// MarkOvpnFiles keeps that in is from before, ahead of a change that gives it
// OvpnIPv6.
func MarkOvpnFiles(in *store.Inbound) {
	if OvpnOldFiles(in) {
		in.Params[ovpnOldFiles] = true
	}
}

// ovpnDefaults fills an OpenVPN inbound's DNS and makes its keys once.
func ovpnDefaults(params map[string]any) {
	if _, decided := params[OvpnIPv6]; !decided && str(params["ovpnCA"]) == "" {
		params[OvpnIPv6] = true // a new one: nobody holds a file of it yet
	}
	if str(params["dns"]) == "" {
		params["dns"] = "1.1.1.1, 8.8.8.8"
	}
	if str(params["ovpnCA"]) == "" || str(params["ovpnCert"]) == "" || str(params["ovpnKey"]) == "" {
		if ca, cert, key, err := ovpnCertificates(time.Now()); err == nil {
			params["ovpnCA"], params["ovpnCert"], params["ovpnKey"] = ca, cert, key
		}
	}
	if str(params["ovpnTLSCrypt"]) == "" {
		params["ovpnTLSCrypt"] = ovpnStaticKey()
	}
}

// ovpnCertificates makes a certificate authority and the server's
// certificate signed by it (ECDSA P-256, valid for 20 years). Only the
// authority's certificate and the server's certificate and key are kept: with
// the authority's key gone, nothing else can ever be signed in its name.
func ovpnCertificates(now time.Time) (caPEM, certPEM, keyPEM string, err error) {
	serial := func() *big.Int {
		n, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
		return n.Add(n, big.NewInt(1))
	}
	from, until := now.Add(-48*time.Hour), now.AddDate(20, 0, 0)
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", "", err
	}
	caTpl := &x509.Certificate{SerialNumber: serial(), Subject: pkix.Name{CommonName: "Dunvex OpenVPN CA"},
		NotBefore: from, NotAfter: until, IsCA: true, BasicConstraintsValid: true, MaxPathLenZero: true,
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign}
	caDER, err := x509.CreateCertificate(rand.Reader, caTpl, caTpl, &caKey.PublicKey, caKey)
	if err != nil {
		return "", "", "", err
	}
	ca, err := x509.ParseCertificate(caDER)
	if err != nil {
		return "", "", "", err
	}
	srvKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", "", err
	}
	// digitalSignature and keyAgreement: what remote-cert-tls server asks of an
	// EC certificate, in OpenVPN 2.3 (an exact "88") as in newer versions
	srvTpl := &x509.Certificate{SerialNumber: serial(), Subject: pkix.Name{CommonName: ovpnServerName},
		NotBefore: from, NotAfter: until, BasicConstraintsValid: true,
		KeyUsage:    x509.KeyUsageDigitalSignature | x509.KeyUsageKeyAgreement,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	srvDER, err := x509.CreateCertificate(rand.Reader, srvTpl, ca, &srvKey.PublicKey, caKey)
	if err != nil {
		return "", "", "", err
	}
	der, err := x509.MarshalPKCS8PrivateKey(srvKey)
	if err != nil {
		return "", "", "", err
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})),
		string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srvDER})),
		string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})), nil
}

// ovpnStaticKey is a new 2048-bit OpenVPN static key, the form tls-crypt reads.
func ovpnStaticKey() string {
	raw := make([]byte, 256)
	rand.Read(raw)
	var b strings.Builder
	b.WriteString("-----BEGIN OpenVPN Static key V1-----\n")
	for i := 0; i < len(raw); i += 16 {
		b.WriteString(hex.EncodeToString(raw[i:i+16]) + "\n")
	}
	b.WriteString("-----END OpenVPN Static key V1-----\n")
	return b.String()
}

// checkOvpnDNS reads the DNS servers an OpenVPN inbound gives its clients: IP
// addresses of public servers, separated by commas or spaces. The tunnel
// leaves through the routing, which keeps users out of private networks, so a
// private address would answer nothing.
func checkOvpnDNS(v string) ([]string, error) {
	var out []string
	for _, f := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' || r == ';' || r == '\n' || r == '\t' }) {
		ip, err := netip.ParseAddr(strings.Trim(f, "[]"))
		if err != nil {
			return nil, fmt.Errorf("%q is not an IP address", f)
		}
		ip = ip.Unmap()
		if !ip.IsGlobalUnicast() || ip.IsPrivate() || isCGNAT(ip) {
			return nil, fmt.Errorf("%s is not a public DNS server: the tunnel does not reach private or local addresses", ip)
		}
		out = append(out, ip.String())
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("give at least one DNS server, such as 1.1.1.1")
	}
	if len(out) > 4 {
		return nil, fmt.Errorf("at most 4 DNS servers")
	}
	if len(only4(out)) == 0 {
		return nil, fmt.Errorf("give at least one IPv4 address, such as 1.1.1.1: the tunnel carries IPv4, so an IPv6 one answers nobody in it")
	}
	return out, nil
}

// only4 are the IPv4 addresses of list.
func only4(list []string) (out []string) {
	for _, a := range list {
		if ip, err := netip.ParseAddr(a); err == nil && ip.Is4() {
			out = append(out, a)
		}
	}
	return out
}

func isCGNAT(ip netip.Addr) bool {
	return ip.Is4() && netip.MustParsePrefix("100.64.0.0/10").Contains(ip)
}

// ovpnDNS is the DNS servers the inbound sends: the IPv4 ones of its field,
// since the tunnel carries nothing else ("1.1.1.1" when it has none).
func ovpnDNS(in *store.Inbound) []string {
	if list, err := checkOvpnDNS(in.Str("dns")); err == nil {
		return only4(list)
	}
	return []string{"1.1.1.1"}
}

// OvpnSubnet is an inbound's tunnel network: a /24 of its own between
// 10.208.0.0 and 10.255.255.0, so two OpenVPN inbounds of a server (UDP and
// TCP) never share one, as sing-box requires. The server is .1.
func OvpnSubnet(id int64) netip.Prefix {
	n := uint64(id) % (48 * 256)
	return netip.PrefixFrom(netip.AddrFrom4([4]byte{10, byte(208 + n/256), byte(n % 256), 0}), 24)
}

// OvpnSubnet6 is the IPv6 network of the inbound's tunnel (OvpnIPv6): a private
// /64 of its own. Nothing is reached from it; it only draws IPv6 in.
func OvpnSubnet6(id int64) netip.Prefix {
	return netip.PrefixFrom(netip.AddrFrom16([16]byte{0xfd, 0x64, 0x75, 0x6e, 0x76, 0x65, byte(id >> 8), byte(id)}), 64)
}

// OpenVPNRefusal is the routing rule that refuses what comes out of the tunnel
// over IPv6 (nil: this inbound carries none). It belongs ahead of every other
// rule: IPv6 has no slot to be counted in, and refusing it at once lets apps
// go on over IPv4 without waiting.
func OpenVPNRefusal(in *store.Inbound) obj {
	if !in.Bool(OvpnIPv6) {
		return nil
	}
	return obj{"inbound": []string{in.Tag()}, "source_ip_cidr": []string{OvpnSubnet6(in.ID).String()}, "action": "reject"}
}

// OvpnSlotName is the user the traffic of tunnel address .octet of inbound id
// is counted as. Users' own names cannot hold ':', so it is never one of them.
func OvpnSlotName(id int64, octet int) string {
	return ovpnSlotPrefix + strconv.FormatInt(id, 10) + ":" + strconv.Itoa(octet)
}

// ParseOvpnSlot reads a slot user's name back into its inbound and address.
func ParseOvpnSlot(name string) (id int64, addr netip.Addr, ok bool) {
	rest, found := strings.CutPrefix(name, ovpnSlotPrefix)
	if !found {
		return 0, netip.Addr{}, false
	}
	a, b, found := strings.Cut(rest, ":")
	if !found {
		return 0, netip.Addr{}, false
	}
	id, err := strconv.ParseInt(a, 10, 64)
	octet, err2 := strconv.Atoi(b)
	if err != nil || err2 != nil || id <= 0 || octet < 2 || octet > OvpnClients+1 {
		return 0, netip.Addr{}, false
	}
	ip := OvpnSubnet(id).Addr().As4()
	ip[3] = byte(octet)
	return id, netip.AddrFrom4(ip), true
}

// OpenVPNEndpoint is the sing-box endpoint of an OpenVPN inbound for users.
func OpenVPNEndpoint(p *Preset, in *store.Inbound, users []*store.User, env Env) (obj, error) {
	if in.Str("ovpnCert") == "" || in.Str("ovpnKey") == "" || in.Str("ovpnTLSCrypt") == "" {
		return nil, fmt.Errorf("the keys of this OpenVPN are missing: save it again to make new ones (users then download their .ovpn again)")
	}
	us := []obj{}
	for _, u := range users {
		us = append(us, obj{"username": u.Name, "password": u.Password})
	}
	address := []string{netip.PrefixFrom(OvpnSubnet(in.ID).Addr().Next(), 24).String()}
	push := obj{"redirect_gateway": true, "dns": ovpnDNS(in), "block_outside_dns": true,
		"ping_interval": "10s", "ping_restart": "60s"}
	if in.Bool(OvpnIPv6) {
		address = append(address, netip.PrefixFrom(OvpnSubnet6(in.ID).Addr().Next(), 64).String())
		push["redirect_gateway_flags"] = []string{"def1", "ipv6"}
	}
	return obj{
		"type": "openvpn-server", "tag": in.Tag(), "listen": or(env.Listen, "::"), "listen_port": in.Port,
		"network": p.Network, "address": address, "topology": "subnet",
		"max_clients": OvpnClients, "duplicate_cn": true, // one name on several devices; the device limit counts them
		"users": us,
		"tls": obj{"certificate": in.Str("ovpnCert"), "key": in.Str("ovpnKey"), "verify_client_certificate": "none",
			"control_wrap": obj{"type": "tls_crypt", "key": in.Str("ovpnTLSCrypt")}},
		"push": push,
		// a device gone without a word frees its address after two minutes
		"ping_interval": "10s", "ping_restart": "120s",
	}, nil
}

// slotPassword is the password of a slot user: secret, so no other program on
// the server can use the counting inbound as a proxy, and the same at every
// build, so the config does not change.
func slotPassword(in *store.Inbound, name string) string {
	sum := sha256.Sum256([]byte(in.Str("ovpnTLSCrypt") + "\x00" + name))
	return hex.EncodeToString(sum[:12])
}

// OpenVPNAccounting is what counts an OpenVPN inbound's traffic per tunnel
// address: for each address a routing rule and a SOCKS outbound to the
// counting inbound at port (on loopback), and that inbound's user for it.
func OpenVPNAccounting(in *store.Inbound, port int) (rules, outbounds, users []obj, names []string) {
	base := OvpnSubnet(in.ID).Addr().As4()
	for octet := 2; octet <= OvpnClients+1; octet++ {
		ip := base
		ip[3] = byte(octet)
		name := OvpnSlotName(in.ID, octet)
		pw := slotPassword(in, name)
		rules = append(rules, obj{"inbound": []string{in.Tag()}, "source_ip_cidr": []string{netip.AddrFrom4(ip).String() + "/32"},
			"action": "route", "outbound": name})
		outbounds = append(outbounds, obj{"type": "socks", "tag": name, "server": "127.0.0.1", "server_port": port,
			"version": "5", "username": name, "password": pw})
		users = append(users, obj{"username": name, "password": pw})
		names = append(names, name)
	}
	return
}

// OpenVPNProfile is a user's .ovpn file: OpenVPN 2.4 and newer, OpenVPN
// Connect, Tunnelblick and the routers that take a profile. The app asks for
// the user's name and password, which are not in the file.
func OpenVPNProfile(p *Preset, in *store.Inbound, u *store.User, env Env, remark string) string {
	host := strings.Trim(LinkHost(in, env), "[]")
	var b strings.Builder
	line := func(s ...string) { b.WriteString(strings.Join(s, " ") + "\n") }
	name := strings.NewReplacer("\n", " ", "\r", " ", "\"", "'").Replace(remark)
	line("#", name)
	line("setenv", "FRIENDLY_NAME", `"`+name+`"`) // the profile's name in OpenVPN Connect
	line("client")
	line("dev", "tun")
	line("proto", p.Network)
	if env.HostIP != "" && host == env.Host {
		// by address first, so nobody hears the name asked for on every connection;
		// the name stands behind it for the day the server moves
		line("remote", env.HostIP, strconv.Itoa(in.Port))
	}
	line("remote", host, strconv.Itoa(in.Port))
	line("resolv-retry", "infinite")
	line("nobind")
	line("persist-key")
	line("persist-tun")
	line("remote-cert-tls", "server")
	line("verify-x509-name", ovpnServerName, "name")
	line("auth-user-pass")
	if p.Network == "udp" {
		line("explicit-exit-notify", "1") // frees the address on the server at once
	}
	// IPv6 and other networks' DNS stay out of the way, whatever the server
	// sends: OpenVPN Connect and OpenVPN 2.5 and newer know block-ipv6, and
	// Windows block-outside-dns. The first line lets the others pass them over.
	line("ignore-unknown-option", "block-ipv6", "block-outside-dns")
	line("block-ipv6")
	line("block-outside-dns")
	line("verb", "3")
	b.WriteString("<ca>\n" + strings.TrimSpace(in.Str("ovpnCA")) + "\n</ca>\n")
	b.WriteString("<tls-crypt>\n" + strings.TrimSpace(in.Str("ovpnTLSCrypt")) + "\n</tls-crypt>\n")
	return b.String()
}

// OpenVPNDetails is what an OpenVPN app asks when the profile is imported.
func OpenVPNDetails(u *store.User) string {
	return "Username: " + u.Name + "\nPassword: " + u.Password
}

// openvpnClient is sing-box's OpenVPN client for the inbound (sing-box apps
// 1.14 and newer, and the config check).
func openvpnClient(p *Preset, in *store.Inbound, u *store.User, env Env, tag string) obj {
	return obj{"type": "openvpn-client", "tag": tag, "server": strings.Trim(LinkHost(in, env), "[]"), "server_port": in.Port,
		"network": p.Network, "username": u.Name, "password": u.Password,
		"tls": obj{"certificate": in.Str("ovpnCA"), "server_name": ovpnServerName,
			"control_wrap": obj{"type": "tls_crypt", "key": in.Str("ovpnTLSCrypt")}}}
}

// OvpnPeer is one "peer connected" line of sing-box's log: an OpenVPN
// session that came up.
type OvpnPeer struct {
	Tag  string     // the inbound's tag ("in-12")
	Peer string     // the device's address and port, as the server saw it
	User string     // who signed in
	IP   netip.Addr // the tunnel address the session got
}

// ParseOvpnLog reads one of sing-box's log lines about an OpenVPN session:
//
//	endpoint/openvpn-server[in-12]: peer connected: 203.0.113.5:51234, user "alice", IPv4 10.208.12.6
//	endpoint/openvpn-server[in-12]: peer disconnected: 203.0.113.5:51234
//
// up says which. ok is false for every other line.
func ParseOvpnLog(line string) (p OvpnPeer, up, ok bool) {
	const mark = "endpoint/openvpn-server["
	i := strings.Index(line, mark)
	if i < 0 {
		return p, false, false
	}
	rest := line[i+len(mark):]
	j := strings.Index(rest, "]: ")
	if j < 0 {
		return p, false, false
	}
	p.Tag, rest = rest[:j], rest[j+3:]
	switch {
	case strings.HasPrefix(rest, "peer connected: "):
		rest = strings.TrimPrefix(rest, "peer connected: ")
		parts := strings.Split(rest, ", ")
		p.Peer = parts[0]
		for _, f := range parts[1:] {
			switch {
			case strings.HasPrefix(f, "user "):
				if s, err := strconv.Unquote(strings.TrimPrefix(f, "user ")); err == nil {
					p.User = s
				}
			case strings.HasPrefix(f, "IPv4 "):
				p.IP, _ = netip.ParseAddr(strings.TrimSpace(strings.TrimPrefix(f, "IPv4 ")))
			}
		}
		if p.User == "" || !p.IP.IsValid() {
			return p, false, false
		}
		return p, true, true
	case strings.HasPrefix(rest, "peer disconnected"):
		// "peer disconnected: addr" or "peer disconnected abnormally: addr: why"
		rest = rest[strings.Index(rest, ": ")+2:]
		if k := strings.Index(rest, ": "); k >= 0 {
			rest = rest[:k]
		}
		if _, _, err := net.SplitHostPort(rest); err != nil {
			return p, false, false
		}
		p.Peer = rest
		return p, false, true
	}
	return p, false, false
}
