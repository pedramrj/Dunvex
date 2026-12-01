package protocol

import (
	"testing"

	"github.com/pedramrj/dunvex/internal/store"
)

// Reality that steals the server's own name sends probes to the decoy site,
// on both engines; without it nothing changes.
func TestRealitySelfSiteTarget(t *testing.T) {
	env := Env{Domain: "own.example.com", Decoy: "127.0.0.1:41234"}
	for _, id := range []string{"vless-reality-vision", "vless-reality-universal"} {
		p := Get(id)
		in := &store.Inbound{ID: 1, Preset: id, Port: 8443, Enabled: true, Params: Defaults(p, map[string]any{SelfSiteParam: true}, env.Domain)}
		if in.Str("sni") != "own.example.com" {
			t.Fatalf("%s: sni %q", id, in.Str("sni"))
		}
		u := []*store.User{{Name: "a", UUID: "6f2f2a3e-56f0-4f6e-9a8e-0b6a4c2d1e90", Password: "p"}}
		if p.Engine == "xray" {
			ib, err := XrayInbound(p, in, u, env)
			if err != nil {
				t.Fatal(err)
			}
			if got := ib["streamSettings"].(obj)["realitySettings"].(obj)["target"]; got != env.Decoy {
				t.Errorf("%s: target %v", id, got)
			}
		} else {
			ibs, err := SingboxInbounds(p, in, u, env)
			if err != nil {
				t.Fatal(err)
			}
			hs := ibs[0]["tls"].(obj)["reality"].(obj)["handshake"].(obj)
			if hs["server"] != "127.0.0.1" || hs["server_port"] != 41234 {
				t.Errorf("%s: handshake %v", id, hs)
			}
		}
		// the option off: the borrowed site as before
		in.Params[SelfSiteParam] = false
		if got := realityTarget(in, env); got != "own.example.com:443" && got != in.Str("target") {
			t.Errorf("%s off: %s", id, got)
		}
	}
}
