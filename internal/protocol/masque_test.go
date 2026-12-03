package protocol

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/util"
)

// masqueSetup is a MASQUE inbound with its defaults, on a server with a domain.
func masqueSetup(t *testing.T) (*Preset, *store.Inbound, Env) {
	t.Helper()
	p := Get("masque")
	if !IsMasque(p) {
		t.Fatal("no MASQUE preset")
	}
	env := Env{Host: "203.0.113.10", Domain: "vpn.example.com", CertFile: "c.pem", KeyFile: "k.pem"}
	in := &store.Inbound{ID: 9, Preset: p.ID, Port: 9443, Enabled: true, Params: Defaults(p, nil, env.Domain)}
	if err := CheckParams(p, in.Params); err != nil {
		t.Fatal(err)
	}
	return p, in, env
}

// masqueQuery reads a link's query the way v2rayNG does: split on "&" and on
// the first "=", then decoded with "+" kept as a plus (decodeURIComponent).
func masqueQuery(t *testing.T, link string) map[string]string {
	t.Helper()
	_, rest, _ := strings.Cut(link, "?")
	rest, _, _ = strings.Cut(rest, "#")
	q := map[string]string{}
	for _, kv := range strings.Split(rest, "&") {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		d, err := url.QueryUnescape(strings.ReplaceAll(v, "+", "%2B"))
		if err != nil {
			t.Fatalf("%s: %v", k, err)
		}
		q[k] = d
	}
	return q
}

// masqueUser is a user whose sign-in encodes to base64 with "+", "/" and "=",
// the characters a careless link would garble. Dunvex's own passwords are
// letters and digits, whose base64 has no "+" or "/", but an owner may type
// any: "?" and "~" in every position of a group of three give both.
func masqueUser(t *testing.T, in *store.Inbound) *store.User {
	t.Helper()
	u := &store.User{Name: "sara", UUID: util.UUID(), Password: "pw-?~?~?~-", Enabled: true}
	b := base64.StdEncoding.EncodeToString([]byte(XrayEmail(u.Name, in.ID) + ":" + u.Password))
	if !strings.Contains(b, "+") || !strings.Contains(b, "/") || !strings.HasSuffix(b, "=") {
		t.Fatalf("sign-in %s lacks a +, / or =", b)
	}
	return u
}

func TestMasquePreset(t *testing.T) {
	p, in, _ := masqueSetup(t)
	if p.Engine != "xray" || p.Status != "beta" || p.Security != "tls" || p.Transport() != "masque" {
		t.Fatalf("preset %+v", p)
	}
	if Networks(p) != "tcp+udp" {
		t.Fatalf("networks %q: HTTP/2 needs the port's TCP and HTTP/3 its UDP", Networks(p))
	}
	if CanSharePanelPort(p) || Fragmentable(p) || XrayMuxable(p) || ECHable(p) {
		t.Fatal("MASQUE takes no panel port, fragment, Mux.Cool or ECH")
	}
	if in.Str("protocol") != "h3" || in.Str("sni") != "vpn.example.com" || in.Str("fp") != "chrome" {
		t.Fatalf("defaults %v", in.Params)
	}
	path := in.Str("path")
	if !strings.HasPrefix(path, "/") || len(path) != 11 {
		t.Fatalf("path %q: a probe of / must not find the tunnel", path)
	}
	if other := Defaults(p, nil, ""); other["path"] == path {
		t.Fatal("every MASQUE inbound gets its own path")
	}
	// TCP and UDP on its port: a UDP protocol on the same number clashes,
	// a TCP-only one does not take the UDP side either
	hy := &store.Inbound{ID: 1, Preset: "hysteria2", Port: 9443, Enabled: true}
	if PortConflict([]*store.Inbound{hy}, 443, 9443, 0, p, "") == "" {
		t.Fatal("MASQUE and Hysteria2 share port 9443's UDP")
	}
	if PortConflict([]*store.Inbound{in}, 443, 9443, 0, Get("hysteria2"), "") == "" {
		t.Fatal("Hysteria2 took the UDP side of MASQUE's port")
	}
	if PortConflict(nil, 443, 443, 0, p, "") == "" {
		t.Fatal("MASQUE on the panel's port")
	}
}

func TestMasqueInbound(t *testing.T) {
	p, in, env := masqueSetup(t)
	users := []*store.User{
		{Name: "sara", Password: "pw-sara", Enabled: true},
		{Name: "Sara", Password: "pw-other", Enabled: true}, // the same name to Xray: left out
		{Name: "omid", Password: "", Enabled: true},         // no password: left out
		{Name: "neda", Password: "pw-neda", Enabled: true},
	}
	ib, err := XrayInbound(p, in, users, env)
	if err != nil {
		t.Fatal(err)
	}
	if ib["protocol"] != "masque" || ib["port"] != 9443 || ib["tag"] != in.Tag() {
		t.Fatalf("inbound %v", ib)
	}
	want := []obj{{"email": "sara@9", "pass": "pw-sara", "level": 0}, {"email": "neda@9", "pass": "pw-neda", "level": 0}}
	if got := at(ib, "settings", "clients"); !reflect.DeepEqual(got, want) {
		t.Fatalf("clients %v", got)
	}
	if !reflect.DeepEqual(at(ib, "settings", "address"), []string{MasquePool}) || at(ib, "settings", "mtu") != 1280 {
		t.Fatalf("settings %v", at(ib, "settings"))
	}
	ss := at(ib, "streamSettings")
	if at(ss, "network") != "masque" || at(ss, "masqueSettings", "path") != in.Str("path") || at(ss, "security") != "tls" {
		t.Fatalf("stream %v", ss)
	}
	if !reflect.DeepEqual(at(ss, "tlsSettings", "alpn"), []string{"h2", "h3"}) {
		t.Fatalf("alpn %v: the port serves HTTP/2 and HTTP/3", at(ss, "tlsSettings", "alpn"))
	}
	if at(ss, "tlsSettings", "certificates", 0, "certificateFile") != "c.pem" || at(ib, "sniffing", "enabled") != true {
		t.Fatalf("tls or sniffing %v", ib)
	}
	if _, err := json.Marshal(ib); err != nil {
		t.Fatal(err)
	}
	// the HTTP version the links ask for leaves the server's ALPN alone
	in.Params["protocol"] = "h2"
	ib2, _ := XrayInbound(p, in, users, env)
	if !reflect.DeepEqual(at(ib2, "streamSettings", "tlsSettings", "alpn"), []string{"h2", "h3"}) {
		t.Fatal("h2 links changed the server's ALPN")
	}
	// no users yet: an empty list, never null
	ib3, _ := XrayInbound(p, in, nil, env)
	if b, _ := json.Marshal(at(ib3, "settings", "clients")); string(b) != "[]" {
		t.Fatalf("clients %s", b)
	}
	env.CertFile = ""
	if _, err := XrayInbound(p, in, users, env); err == nil {
		t.Fatal("MASQUE without a certificate")
	}
}

func TestMasqueLink(t *testing.T) {
	p, in, env := masqueSetup(t)
	u := masqueUser(t, in)
	auth := "Basic " + base64.StdEncoding.EncodeToString([]byte("sara@9:"+u.Password))

	link := Link(p, in, u, env, "MASQUE sara")
	if !strings.HasPrefix(link, "masque://203.0.113.10:9443?") || !strings.HasSuffix(link, "#MASQUE%20sara") {
		t.Fatalf("link %s", link)
	}
	if strings.ContainsAny(link, "+ \"{}") {
		t.Fatalf("link %s: a plus, space, quote or brace would not reach v2rayNG intact", link)
	}
	q := masqueQuery(t, link)
	if q["type"] != "masque" || q["security"] != "tls" || q["sni"] != "vpn.example.com" || q["alpn"] != "h3" || q["path"] != in.Str("path") {
		t.Fatalf("query %v", q)
	}
	if _, ok := q["fp"]; ok {
		t.Fatal("HTTP/3 has no TLS fingerprint to borrow")
	}
	if _, ok := q["pcs"]; ok {
		t.Fatal("a real certificate pinned")
	}
	var h map[string]string
	if err := json.Unmarshal([]byte(q["headers"]), &h); err != nil || len(h) != 1 || h["Authorization"] != auth {
		t.Fatalf("headers %q (%v), want the Basic sign-in %q", q["headers"], err, auth)
	}

	// read back the way the health check and the Xray JSON subscription read it
	o, err := XrayOutbound(link, "proxy")
	if err != nil {
		t.Fatal(err)
	}
	if o["protocol"] != "masque" || o["tag"] != "proxy" || at(o, "settings", "address") != "203.0.113.10" || at(o, "settings", "port") != 9443 {
		t.Fatalf("outbound %v", o)
	}
	ss := at(o, "streamSettings")
	if at(ss, "network") != "masque" || at(ss, "masqueSettings", "path") != in.Str("path") || !reflect.DeepEqual(at(ss, "masqueSettings", "headers"), map[string]string{"Authorization": auth}) {
		t.Fatalf("stream %v", ss)
	}
	tls := at(ss, "tlsSettings")
	if at(tls, "serverName") != "vpn.example.com" || !reflect.DeepEqual(at(tls, "alpn"), []string{"h3"}) || at(tls, "fingerprint") != nil {
		t.Fatalf("tls %v", tls)
	}
	if _, err := json.Marshal(o); err != nil {
		t.Fatal(err)
	}

	// HTTP/2 over TCP, on a server without a domain: a fingerprint, a pinned certificate
	in.Params["protocol"] = "h2"
	self := Env{Host: "203.0.113.10", SelfSigned: true, CertSHA256: strings.Repeat("ab", 32), CertFile: "c", KeyFile: "k"}
	q = masqueQuery(t, Link(p, in, u, self, "x"))
	if q["alpn"] != "h2" || q["fp"] != "chrome" || q["pcs"] != self.CertSHA256 {
		t.Fatalf("h2 query %v", q)
	}
	o, err = XrayOutbound(Link(p, in, u, self, "x"), "proxy")
	if err != nil {
		t.Fatal(err)
	}
	tls = at(o, "streamSettings", "tlsSettings")
	if !reflect.DeepEqual(at(tls, "alpn"), []string{"h2"}) || at(tls, "fingerprint") != "chrome" || at(tls, "pinnedPeerCertSha256") != self.CertSHA256 {
		t.Fatalf("h2 tls %v", tls)
	}

	// the apps that cannot open MASQUE get nothing
	if Clash(p, in, u, env, "x") != nil {
		t.Fatal("a Clash proxy for MASQUE")
	}
	if _, items := SingboxOutbound(p, in, u, env, "x"); len(items) != 0 {
		t.Fatal("a sing-box outbound for MASQUE")
	}
}

func TestMasqueLinksRefused(t *testing.T) {
	for _, link := range []string{
		// WARP's: a private key as the user part, its public key in the query
		"masque://cHJpdmF0ZQ@engage.cloudflareclient.com:443?publickey=cHVibGlj&alpn=h3#warp",
		"masque://203.0.113.10:443?publickey=cHVibGlj#warp",
		"masque://203.0.113.10:9443?alpn=http%2F1.1&sni=a.example",
		"masque://203.0.113.10:9443?headers=%7Bnot%20json&sni=a.example",
		"masque://203.0.113.10?alpn=h3",
	} {
		if _, err := XrayOutbound(link, "proxy"); err == nil {
			t.Errorf("%s accepted", link)
		}
	}
	// what v2rayNG fills in itself: h3, the server's name, Cloudflare's DNS
	o, err := XrayOutbound("masque://203.0.113.10:9443?dns=1.1.1.1,%208.8.8.8", "proxy")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(at(o, "streamSettings", "tlsSettings", "alpn"), []string{"h3"}) || at(o, "streamSettings", "tlsSettings", "serverName") != "203.0.113.10" ||
		!reflect.DeepEqual(at(o, "settings", "remoteDNS"), []string{"1.1.1.1", "8.8.8.8"}) {
		t.Fatalf("outbound %v", o)
	}
}

func TestMasqueDetails(t *testing.T) {
	p, in, env := masqueSetup(t)
	u := &store.User{Name: "sara", Password: "pw-sara", Enabled: true}
	d := Details(p, in, u, env)
	for _, want := range []string{"Server: 203.0.113.10\n", "Port: 9443\n", "Username: sara@9\n", "Password: pw-sara\n",
		"Path: " + in.Str("path") + "\n", "SNI: vpn.example.com\n", "ALPN: h3"} {
		if !strings.Contains(d, want) {
			t.Errorf("details lack %q:\n%s", want, d)
		}
	}
	if strings.Contains(d, "Certificate") {
		t.Errorf("a real certificate in the details:\n%s", d)
	}
	env.SelfSigned, env.CertSHA256 = true, strings.Repeat("cd", 32)
	if d := Details(p, in, u, env); !strings.HasSuffix(d, "\nCertificate SHA-256: "+env.CertSHA256) {
		t.Errorf("no pinned certificate:\n%s", d)
	}
	if Details(p, in, nil, env) != "" {
		t.Error("details without a user")
	}
}

func TestMasqueParams(t *testing.T) {
	p := Get("masque")
	for give, want := range map[string]string{"": "h3", "H2 ": "h2", "h3": "h3"} {
		params := Defaults(p, map[string]any{"protocol": give}, "vpn.example.com")
		if err := CheckParams(p, params); err != nil || params["protocol"] != want {
			t.Errorf("protocol %q: %v, %v", give, params["protocol"], err)
		}
	}
	if err := CheckParams(p, Defaults(p, map[string]any{"protocol": "http2"}, "")); err == nil {
		t.Error("HTTP version http2 accepted")
	}
	for _, ok := range []string{"/abc", " /abc ", "/.well-known/masque/ip/{target}/{ipproto}/", "/tunnel?x=1", "/a{?target,ipproto}"} {
		params := Defaults(p, map[string]any{"path": ok}, "")
		if err := CheckParams(p, params); err != nil || params["path"] != strings.TrimSpace(ok) {
			t.Errorf("path %q: %v, %v", ok, params["path"], err)
		}
	}
	for _, bad := range []string{"abc", "/a b", "/a{b}", "/a#b", "/{target", "/a\x7f"} {
		if err := CheckParams(p, Defaults(p, map[string]any{"path": bad}, "")); err == nil {
			t.Errorf("path %q accepted", bad)
		}
	}
	// other protocols' fields of the same names stay as they were
	tt := Get("trusttunnel")
	params := Defaults(tt, map[string]any{"protocol": "http3"}, "")
	if err := CheckParams(tt, params); err != nil || params["protocol"] != "http3" {
		t.Errorf("TrustTunnel's protocol: %v, %v", params["protocol"], err)
	}
	ws := Get("vless-ws-tls")
	params = Defaults(ws, map[string]any{"path": "/ws path"}, "")
	if err := CheckParams(ws, params); err != nil || params["path"] != "/ws path" {
		t.Errorf("WebSocket's path: %v, %v", params["path"], err)
	}
}
