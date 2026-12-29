package engine

import (
	"os"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
)

// TestOvpnProblem: OpenVPN is refused on a sing-box too old for it or built
// without it, and let through before sing-box is installed (installing it
// applies the config again, and the inbound then shows its error if any).
func TestOvpnProblem(t *testing.T) {
	m := &Manager{SingBox: &Core{Name: "sing-box", BinDir: t.TempDir()}}
	if p := m.OvpnProblem(); p != "" {
		t.Errorf("sing-box not installed: %q", p)
	}
	if err := os.WriteFile(m.SingBox.Bin(), []byte("not run: the version below is cached"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		version string
		tags    []string
		want    string
	}{
		{"1.13.2", []string{"with_gvisor", "with_openvpn"}, "1.14.0 or newer"},
		{"1.14.4", []string{"with_gvisor", "with_quic"}, "built without OpenVPN"},
		{"1.14.4", []string{"with_openvpn"}, "built without OpenVPN"},
		{"1.14.4", []string{"with_gvisor", "with_openvpn", "with_v2ray_api"}, ""},
		{"1.15.0-beta.2", []string{"with_gvisor", "with_openvpn"}, ""},
	} {
		m.SingBox.version, m.SingBox.tags = c.version, c.tags
		p := m.OvpnProblem()
		if c.want == "" && p != "" || c.want != "" && !strings.Contains(p, c.want) {
			t.Errorf("sing-box %s %v: %q, want %q", c.version, c.tags, p, c.want)
		}
	}
}

// What comes out of an OpenVPN tunnel over IPv6 is refused before anything
// else looks at it, and an inbound that carries no IPv6 gets no such rule.
func TestOvpnRefusesIPv6Ahead(t *testing.T) {
	p := protocol.Get(protocol.OvpnUDP)
	for _, on := range []bool{true, false} {
		in := &store.Inbound{ID: 5, Preset: p.ID, Port: 1194, Params: protocol.Defaults(p, nil, "")}
		in.Params[protocol.OvpnIPv6] = on
		var o ovpnPart
		o.add(in, obj{"type": "openvpn-server"}, 41000)
		refused := o.rules[0]["action"] == "reject"
		if refused != on || on && o.rules[0]["source_ip_cidr"].([]string)[0] != protocol.OvpnSubnet6(5).String() {
			t.Errorf("IPv6 on %v: the first rule is %v", on, o.rules[0])
		}
		want := protocol.OvpnClients
		if on {
			want++
		}
		if len(o.rules) != want {
			t.Errorf("IPv6 on %v: %d rules, want %d", on, len(o.rules), want)
		}
	}
}
