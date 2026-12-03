package protocol

import (
	"strings"
	"testing"
)

// A DNS tunnel does nothing without its tunnel domain, so its form asks for
// one and the server refuses it without. Every other protocol needs nothing
// typed in: a tick on the Protocols page adds it with its defaults.
func TestRequiredFields(t *testing.T) {
	for _, id := range []string{"vless-xdns", "dnstt", "slipstream", "vaydns"} {
		p := Get(id)
		params := Defaults(p, nil, "")
		if err := CheckParams(p, params); err == nil || !strings.Contains(err.Error(), "Tunnel domain is needed") {
			t.Errorf("%s without a tunnel domain: %v", id, err)
		}
		params["xdnsDomain"] = " "
		if err := CheckParams(p, params); err == nil {
			t.Errorf("%s with a blank tunnel domain passed", id)
		}
		params["xdnsDomain"] = "t.example.com"
		if err := CheckParams(p, params); err != nil {
			t.Errorf("%s with its tunnel domain: %v", id, err)
		}
	}
	for _, p := range All() {
		required := false
		for _, f := range p.Fields {
			required = required || f.Required
		}
		if required {
			continue
		}
		if err := CheckParams(p, Defaults(p, nil, "vpn.example.com")); err != nil {
			t.Errorf("%s with its defaults: %v", p.ID, err)
		}
	}
}
