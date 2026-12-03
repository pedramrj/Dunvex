package protocol

import (
	"net/url"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/store"
)

// An owner can type any plain DNS server as a tunnel's resolver; it is kept
// the way the links use it.
func TestCleanResolver(t *testing.T) {
	good := map[string]string{
		"":                             "",
		"8.8.8.8":                      "8.8.8.8",
		" 185.51.200.2 ":               "185.51.200.2",
		"DIRECT":                       "direct",
		"10.202.10.10:53":              "10.202.10.10",
		"udp://1.1.1.1:53":             "1.1.1.1",
		"UDP://1.1.1.1:5353/":          "1.1.1.1:5353",
		"Dns.Example.IR.":              "dns.example.ir",
		"dns.example.ir:5353":          "dns.example.ir:5353",
		"1.2.3.4.nip.io":               "1.2.3.4.nip.io",
		"2001:4860:4860::8888":         "2001:4860:4860::8888",
		"[2001:4860:4860::8888]":       "2001:4860:4860::8888",
		"[2001:4860:4860::8888]:53":    "2001:4860:4860::8888",
		"[2001:4860:4860::8888]:5353":  "[2001:4860:4860::8888]:5353",
		"udp://[2001:4860:4860::8888]": "2001:4860:4860::8888",
	}
	for in, want := range good {
		if got, err := CleanResolver(in); err != nil || got != want {
			t.Errorf("%q: got %q, %v; want %q", in, got, err, want)
		}
	}
	bad := map[string]string{
		"https://dns.google/dns-query":          "plain DNS",
		"tls://1.1.1.1":                         "plain DNS",
		"tcp://8.8.8.8":                         "plain DNS",
		"quic://dns.adguard.com":                "plain DNS",
		"8.8.8.8:0":                             "port",
		"8.8.8.8:99999":                         "port",
		"8.8.8.8:dns":                           "port",
		"8.8.8":                                 "IP address",
		"999.1.1.1":                             "IP address",
		"0.0.0.0":                               "address",
		"::":                                    "address",
		"shecan":                                "name",
		"a b":                                   "name",
		"-bad.example.com":                      "name",
		"exa_mple.com":                          "name",
		"8.8.8.8|1.1.1.1":                       "name",
		"8.8.8.8,1.1.1.1":                       "name",
		strings.Repeat("a", 64) + ".com":        "name",
		strings.Repeat("abcdefgh.", 30) + "com": "name",
	}
	for in, why := range bad {
		got, err := CleanResolver(in)
		if err == nil {
			t.Errorf("%q passed as %q", in, got)
		} else if !strings.Contains(err.Error(), why) {
			t.Errorf("%q: %v, want it to mention %q", in, err, why)
		}
	}
}

// The resolver typed into a tunnel's form reaches its links, and one a
// link cannot carry is refused before it is saved.
func TestOwnResolverInLinks(t *testing.T) {
	env := Env{Host: "203.0.113.10"}
	u := &store.User{Name: "sara", Password: "pw", UUID: "6f1c2c8e-1b5e-4f43-9a55-2f3f6f1b0a11"}

	p := Get("dnstt")
	params := Defaults(p, map[string]any{"xdnsDomain": "t.example.com", "resolver": " udp://185.51.200.2:53 "}, "")
	if err := CheckParams(p, params); err != nil || params["resolver"] != "185.51.200.2" {
		t.Fatalf("an Iranian resolver: %v %v", err, params["resolver"])
	}
	in := &store.Inbound{ID: 7, Preset: p.ID, Port: 53, Enabled: true, Params: params}
	if f := slipnetFields(t, Link(p, in, u, env, "x")); f[4] != "185.51.200.2:53:0" || f[5] != "0" {
		t.Errorf("SlipNet resolvers %q, authoritative %q", f[4], f[5])
	}
	in.Params["resolver"] = "dns.example.ir:5353"
	if err := CheckParams(p, in.Params); err != nil {
		t.Fatal(err)
	}
	if f := slipnetFields(t, Link(p, in, u, env, "x")); f[4] != "dns.example.ir:5353:0" {
		t.Errorf("a resolver on its own port: %q", f[4])
	}
	in.Params["signIn"] = "open"
	if d := TunnelDetails(p, in, env); !strings.Contains(d, "DNS: dns.example.ir:5353") {
		t.Errorf("details for DNSTT.XYZ: %s", d)
	}
	// SlipNet splits a resolver on ":", so an IPv6 one cannot go in its links
	for _, id := range []string{"dnstt", "slipstream", "vaydns"} {
		err := CheckParams(Get(id), map[string]any{"resolver": "2001:4860:4860::8888"})
		if err == nil || !strings.Contains(err.Error(), "IPv6") {
			t.Errorf("%s with an IPv6 resolver: %v", id, err)
		}
	}
	// a refusal names the field
	if err := CheckParams(p, map[string]any{"resolver": "https://dns.google/dns-query"}); err == nil || !strings.Contains(err.Error(), "DNS resolver") {
		t.Errorf("DoH: %v", err)
	}

	// XDNS carries IPv6 in brackets, in the address and the mask
	x := Get("vless-xdns")
	xp := Defaults(x, map[string]any{"xdnsDomain": "x.example.com", "resolver": "[2001:4860:4860::8888]:5353"}, "")
	if err := CheckParams(x, xp); err != nil {
		t.Fatal(err)
	}
	xin := &store.Inbound{ID: 8, Preset: x.ID, Port: 53, Enabled: true, Params: xp}
	pu, err := url.Parse(Link(x, xin, u, env, "XDNS"))
	if err != nil {
		t.Fatal(err)
	}
	if pu.Host != "[2001:4860:4860::8888]:5353" || !strings.Contains(pu.Query().Get("fm"), "udp://[2001:4860:4860::8888]:5353") {
		t.Errorf("XDNS over IPv6: %s", pu)
	}

	// a protocol without a resolver leaves the key alone
	if err := CheckParams(Get("vless-reality-vision"), map[string]any{"resolver": "junk value"}); err != nil {
		t.Errorf("no resolver field: %v", err)
	}
}
