package protocol

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/store"
)

// In a whole Xray config every question on port 53 is answered by the config's
// own resolvers, which the VPN carries, before the rule for local networks can
// send one to the home router. Names only the home network knows still reach it.
func TestXrayClientConfigCatchesPort53(t *testing.T) {
	for _, domestic := range [][]string{nil, {"domain:ir"}} {
		c := XrayClientConfig("x", map[string]any{"tag": "proxy", "protocol": "vless"}, domestic, nil)
		first := c["routing"].(obj)["rules"].([]obj)[0]
		if first["port"] != "53" || first["ip"] != nil {
			t.Fatalf("the first rule is %v", first)
		}
		answers := ""
		for _, o := range c["outbounds"].([]obj) {
			if o["tag"] == first["outboundTag"] {
				answers, _ = o["protocol"].(string)
			}
		}
		if answers != "dns" {
			t.Errorf("port 53 goes to an outbound of protocol %q", answers)
		}
		near := ""
		for _, s := range c["dns"].(obj)["servers"].([]any) {
			if o, ok := s.(obj); ok {
				if o["address"] != "localhost" || o["skipFallback"] != true {
					t.Errorf("a resolver for some names only: %v", o)
				}
				near = strings.Join(o["domains"].([]string), " ")
			} else if u, _ := s.(string); !strings.HasPrefix(u, "https://") || strings.Contains(u, "+local") {
				t.Errorf("a resolver outside the VPN, or in the clear: %v", s)
			}
		}
		for _, want := range append([]string{"domain:local", "domain:lan", "regexp:^[^.]+$"}, domestic...) {
			if !strings.Contains(near, want) {
				t.Errorf("the device's own resolver is not asked for %s: %s", want, near)
			}
		}
	}
}

// A tt:// link always names a resolver that is asked in encrypted form, unless
// the owner typed another: an app that is given none asks the network's own.
func TestTrustTunnelNamesItsDNS(t *testing.T) {
	p := Get("trusttunnel")
	u := &store.User{ID: 1, Name: "ali", Password: "pw"}
	for typed, want := range map[string]string{"": "\x0dtls://1.1.1.1", " , ": "\x0dtls://1.1.1.1", "9.9.9.9": "\x079.9.9.9"} {
		in := &store.Inbound{ID: 1, Preset: p.ID, Port: 8443, Enabled: true, Params: Defaults(p, nil, "vpn.example.com")}
		in.Params["dns"] = typed
		b, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(Link(p, in, u, Env{Host: "203.0.113.10"}, "x"), "tt://?"))
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		for len(b) > 1 { // tag, length (one byte, or two from 64 on), value
			tag, n, at := b[0], int(b[1]), 2
			if b[1]&0xC0 == 0x40 {
				n, at = int(b[1]&0x3F)<<8|int(b[2]), 3
			}
			if tag == 0x0D {
				got = string(b[at : at+n])
			}
			b = b[at+n:]
		}
		if got != want {
			t.Errorf("typed %q: the link names %q, want %q", typed, got, want)
		}
	}
}
