package protocol

import (
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/store"
)

// Port hopping reaches every kind of app in its own form.
func TestHysteriaPortHoppingLinks(t *testing.T) {
	env := Env{Host: "203.0.113.5", Domain: "vpn.example.com", CertFile: "c", KeyFile: "k"}
	u := &store.User{Name: "a", UUID: "6f2f2a3e-56f0-4f6e-9a8e-0b6a4c2d1e90", Password: "pw"}
	for _, id := range []string{"hysteria2", "hysteria2-sb"} {
		p := Get(id)
		in := &store.Inbound{ID: 7, Preset: id, Port: 4444, Enabled: true, Params: Defaults(p, map[string]any{HopParam: "20000:30000"}, env.Domain)}
		link := Link(p, in, u, env, "hy")
		if !strings.Contains(link, "mport=20000-30000") || !strings.Contains(link, "@203.0.113.5:4444/") {
			t.Errorf("%s link: %s", id, link)
		}
		ob, err := XrayOutbound(link, "proxy")
		if err != nil {
			t.Fatal(err)
		}
		fm := ob["streamSettings"].(obj)["finalmask"].(obj)
		if hop := fm["quicParams"].(obj)["udpHop"].(obj); hop["ports"] != "20000-30000" {
			t.Errorf("%s xray: %v", id, hop)
		}
		if _, items := SingboxOutbound(p, in, u, env, "x"); len(items) == 0 || items[0]["server_ports"] == nil ||
			items[0]["server_ports"].([]string)[0] != "20000:30000" || items[0]["hop_interval"] != "30s" {
			t.Errorf("%s sing-box: %v", id, items)
		}
		if c := Clash(p, in, u, env, "x"); c["ports"] != "20000-30000" {
			t.Errorf("%s clash: %v", id, c)
		}
		// off: nothing of it anywhere
		in.Params[HopParam] = ""
		if l := Link(p, in, u, env, "hy"); strings.Contains(l, "mport") {
			t.Errorf("%s off: %s", id, l)
		}
	}
}
