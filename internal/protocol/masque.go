package protocol

// MASQUE: Xray's CONNECT-IP server (RFC 9484), which users connect to. It is
// not the WARP exit over MASQUE (usque), which only carries this server's own
// traffic out to Cloudflare. Xray 26.9.30 brought the inbound: each tunnel
// signs in with HTTP Basic (the user's Xray name and password; 401 when
// wrong), takes an address from MasquePool, and its TCP and UDP become
// ordinary connections that go through the routing like any other
// protocol's. The server takes HTTP/2 over TCP and HTTP/3 over QUIC on its
// port (its TLS ALPN offers both); a profile uses one, so the links ask for
// the one the owner chose. Xray forwards packets between tunnel addresses
// straight, so users of one MASQUE can reach each other's address; Xray-based
// apps accept nothing from the tunnel.

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/pedramrj/dunvex/internal/store"
)

// MasqueXray is the first Xray with the MASQUE inbound: v26.9.30, a
// pre-release (v26.10.21 is the first stable release with it).
const MasqueXray = "26.9.30"

// MasqueProtocols are the HTTP versions the links can ask for: HTTP/3 over
// QUIC and HTTP/2 over TCP. v2rayNG takes exactly one of them per profile.
var MasqueProtocols = []string{"h3", "h2"}

// MasquePool is the tunnels' address range, the server's own address first
// (WireGuard uses 10.66 and AmneziaWG 10.67). A tunnel holds one address
// while it is up; Xray gives it back when the tunnel ends.
const MasquePool = "10.68.0.1/16"

// masqueMTU is the tunnels' MTU: IPv6's minimum, Xray's default, and what
// fits a QUIC datagram on any path.
const masqueMTU = 1280

// IsMasque reports whether p is the MASQUE inbound.
func IsMasque(p *Preset) bool { return p != nil && p.proto == "masque" }

// MasqueALPN is the HTTP version an inbound's links use: "h3" or "h2".
func MasqueALPN(in *store.Inbound) string {
	if strings.EqualFold(strings.TrimSpace(in.Str("protocol")), "h2") {
		return "h2"
	}
	return "h3"
}

// masqueClients are the users of in as Xray's MASQUE takes them. Xray refuses
// the whole config when two names are the same but for case (Dunvex names may
// differ only in case) or a password is empty, so those are left out: of two
// such names the first keeps MASQUE.
func masqueClients(in *store.Inbound, users []*store.User) []obj {
	clients := []obj{}
	seen := map[string]bool{}
	for _, u := range users {
		email := XrayEmail(u.Name, in.ID)
		if u.Password == "" || seen[strings.ToLower(email)] {
			continue
		}
		seen[strings.ToLower(email)] = true
		clients = append(clients, obj{"email": email, "pass": u.Password, "level": 0})
	}
	return clients
}

// masqueAuth is the HTTP Basic sign-in of u on in: its Xray name and password.
func masqueAuth(in *store.Inbound, u *store.User) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(XrayEmail(u.Name, in.ID)+":"+u.Password))
}

// masqueLink is the masque:// link v2rayNG 2.4 and newer import. Its user part
// would be a WARP private key and it has no name or password, so the sign-in
// rides in the headers parameter as the Authorization header Xray sends.
// v2rayNG reads "+" as a plus, so a space is written %20. No fingerprint for
// HTTP/3 (v2rayNG drops it there too); a self-signed certificate is pinned.
func masqueLink(in *store.Inbound, u *store.User, env Env, remark string) string {
	alpn := MasqueALPN(in)
	var q []string
	add := func(k, v string) {
		q = append(q, k+"="+strings.ReplaceAll(url.QueryEscape(v), "+", "%20"))
	}
	add("type", "masque")
	add("security", "tls")
	add("sni", sni(in, env))
	add("alpn", alpn)
	if alpn == "h2" {
		add("fp", or(in.Str("fp"), "chrome"))
	}
	if env.SelfSigned && env.CertSHA256 != "" {
		add("pcs", env.CertSHA256)
	}
	add("path", in.Str("path"))
	h, _ := json.Marshal(map[string]string{"Authorization": masqueAuth(in, u)})
	add("headers", string(h))
	return "masque://" + hostPort(LinkHost(in, env), in.Port) + "?" + strings.Join(q, "&") + "#" + url.PathEscape(remark)
}

// MasqueDetails is what v2rayN 8.0 and newer need typed into their MASQUE
// form (they have no masque:// import); the user name and password become
// the same Authorization header the link carries.
func MasqueDetails(in *store.Inbound, u *store.User, env Env) string {
	s := fmt.Sprintf("Server: %s\nPort: %d\nUsername: %s\nPassword: %s\nPath: %s\nSNI: %s\nALPN: %s",
		LinkHost(in, env), in.Port, XrayEmail(u.Name, in.ID), u.Password, in.Str("path"), sni(in, env), MasqueALPN(in))
	if env.SelfSigned && env.CertSHA256 != "" {
		s += "\nCertificate SHA-256: " + env.CertSHA256
	}
	return s
}

// checkMasquePath checks a path the way Xray does: it starts with "/" and
// holds no "{" or "}" besides the variables {target} and {ipproto}, which
// both ends turn into "*". The apps and the server must use the same one.
func checkMasquePath(raw string) (string, error) {
	path := strings.TrimSpace(raw)
	plain := strings.NewReplacer(
		"{target}", "*", "{ipproto}", "*",
		"{?target,ipproto}", "?target=*&ipproto=*", "{?ipproto,target}", "?ipproto=*&target=*",
		"{&target,ipproto}", "&target=*&ipproto=*", "{&ipproto,target}", "&ipproto=*&target=*",
	).Replace(path)
	if !strings.HasPrefix(plain, "/") || strings.ContainsAny(plain, "{}#") || strings.ContainsFunc(plain, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
		return "", fmt.Errorf("%q must start with / and hold no spaces; besides that, only the variables {target} and {ipproto} may be in braces", path)
	}
	if _, err := url.ParseRequestURI(plain); err != nil {
		return "", fmt.Errorf("%q is not a path a server can be asked for", path)
	}
	return path, nil
}

// xrayMasque reads a masque:// link the way v2rayNG 2.4 does. Dunvex's links
// sign in with a name and password; a WARP link (a private key as the user
// part, its public key in publickey) is not one of them.
func xrayMasque(link string) (obj, error) {
	u, err := url.Parse(link)
	if err != nil {
		return nil, err
	}
	host, port, err := linkAddr(u)
	if err != nil {
		return nil, err
	}
	q := u.Query()
	if u.User.Username() != "" || q.Get("publickey") != "" {
		return nil, fmt.Errorf("a WARP MASQUE link: Dunvex's MASQUE links sign in with a name and password")
	}
	alpn := or(strings.TrimSpace(q.Get("alpn")), "h3")
	if alpn != "h2" && alpn != "h3" {
		return nil, fmt.Errorf("MASQUE takes the ALPN h2 or h3, not %q", alpn)
	}
	t := obj{"serverName": or(q.Get("sni"), host), "alpn": []string{alpn}}
	if alpn == "h2" {
		t["fingerprint"] = or(q.Get("fp"), "chrome") // HTTP/3 has no TLS fingerprint to borrow
	}
	if pcs := q.Get("pcs"); pcs != "" {
		t["pinnedPeerCertSha256"] = pcs
	}
	ms := obj{}
	if p := q.Get("path"); p != "" {
		ms["path"] = p
	}
	if h := q.Get("host"); h != "" {
		ms["host"] = h
	}
	if hs := q.Get("headers"); hs != "" {
		var m map[string]string
		if err := json.Unmarshal([]byte(hs), &m); err != nil {
			return nil, fmt.Errorf("the link's MASQUE headers: %v", err)
		}
		ms["headers"] = m
	}
	settings := obj{"address": host, "port": port}
	if d := q.Get("dns"); d != "" {
		var dns []string
		for _, s := range strings.Split(d, ",") {
			if s = strings.TrimSpace(s); s != "" {
				dns = append(dns, s)
			}
		}
		settings["remoteDNS"] = dns
	}
	return obj{"protocol": "masque", "settings": settings,
		"streamSettings": obj{"network": "masque", "masqueSettings": ms, "security": "tls", "tlsSettings": t}}, nil
}
