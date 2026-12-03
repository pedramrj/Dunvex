package engine

import (
	"os"
	"strings"
	"testing"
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
