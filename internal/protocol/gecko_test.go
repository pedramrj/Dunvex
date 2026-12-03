package protocol

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/store"
)

// Gecko (Hysteria 2.9.2's newer obfuscation: Salamander, with the handshake
// split into padded pieces) reaches the server's core and every kind of app
// in its own form. Salamander, and configs saved before Gecko, stay as they
// were.
func TestHysteriaGecko(t *testing.T) {
	env := Env{Host: "203.0.113.5", Domain: "vpn.example.com", CertFile: "c", KeyFile: "k"}
	u := clientUser()
	for _, id := range []string{"hysteria2", "hysteria2-sb"} {
		p := Get(id)
		in := &store.Inbound{ID: 7, Preset: id, Port: 4444, Enabled: true, Params: Defaults(p, nil, env.Domain)}
		if in.Params["obfs"] != false || in.Params["obfsType"] != ObfsSalamander || ObfsKind(in) != "" {
			t.Fatalf("%s defaults: %v", id, in.Params)
		}
		// saved before Gecko: obfuscation on, no type
		delete(in.Params, "obfsType")
		in.Params["obfs"], in.Params["obfsPassword"] = true, "salt"
		if ObfsKind(in) != ObfsSalamander {
			t.Errorf("%s: an older config is %q", id, ObfsKind(in))
		}
		if l := Link(p, in, u, env, "hy"); !strings.Contains(l, "obfs=salamander") {
			t.Errorf("%s Salamander link: %s", id, l)
		}

		in.Params["obfsType"] = " Gecko "
		if err := CheckParams(p, in.Params); err != nil || in.Params["obfsType"] != ObfsGecko || ObfsKind(in) != ObfsGecko {
			t.Fatalf("%s: %v %v", id, err, in.Params["obfsType"])
		}
		link := Link(p, in, u, env, "hy")
		if !strings.Contains(link, "obfs=gecko") || !strings.Contains(link, "obfs-password=salt") {
			t.Errorf("%s link: %s", id, link)
		}
		if c := Clash(p, in, u, env, "x"); c["obfs"] != "gecko" || c["obfs-password"] != "salt" || c["obfs-min-packet-size"] != 512 || c["obfs-max-packet-size"] != 1200 {
			t.Errorf("%s clash: %v", id, c)
		}
		_, items := SingboxOutbound(p, in, u, env, "x")
		if len(items) == 0 {
			t.Fatalf("%s: no sing-box outbound", id)
		}
		if o, _ := items[0]["obfs"].(obj); o["type"] != "gecko" || o["password"] != "salt" || o["min_packet_size"] != 512 || o["max_packet_size"] != 1200 {
			t.Errorf("%s sing-box: %v", id, items[0]["obfs"])
		}
		ob, err := XrayOutbound(link, "proxy")
		if err != nil {
			t.Fatal(err)
		}
		if at(ob, "streamSettings", "finalmask", "udp", 0, "type") != "salamander" || at(ob, "streamSettings", "finalmask", "udp", 0, "settings", "password") != "salt" ||
			at(ob, "streamSettings", "finalmask", "udp", 0, "settings", "packetSize") != GeckoPacketSize {
			js, _ := json.Marshal(ob)
			t.Errorf("%s xray: %s", id, js)
		}
	}

	// the servers' cores: Xray's Salamander mask with a packet size, sing-box's own type
	users := []*store.User{u}
	p := Get("hysteria2")
	in := &store.Inbound{ID: 8, Preset: p.ID, Port: 4444, Enabled: true,
		Params: Defaults(p, map[string]any{"obfs": true, "obfsPassword": "salt", "obfsType": "gecko"}, env.Domain)}
	x, err := XrayInbound(p, in, users, env)
	if err != nil {
		t.Fatal(err)
	}
	if mask := at(x, "streamSettings", "finalmask", "udp", 0); at(mask, "type") != "salamander" || at(mask, "settings", "password") != "salt" || at(mask, "settings", "packetSize") != GeckoPacketSize {
		t.Errorf("xray server: %v", mask)
	}
	in.Params["obfsType"] = "salamander"
	x, _ = XrayInbound(p, in, users, env)
	if mask := at(x, "streamSettings", "finalmask", "udp", 0, "settings"); at(mask, "packetSize") != nil || at(mask, "password") != "salt" {
		t.Errorf("xray server, Salamander: %v", mask)
	}

	sb := Get("hysteria2-sb")
	in = &store.Inbound{ID: 9, Preset: sb.ID, Port: 4446, Enabled: true,
		Params: Defaults(sb, map[string]any{"obfs": true, "obfsPassword": "salt", "obfsType": "gecko"}, env.Domain)}
	list, err := SingboxInbounds(sb, in, users, env)
	if err != nil || len(list) == 0 {
		t.Fatal(err)
	}
	if o, _ := list[0]["obfs"].(obj); o["type"] != "gecko" || o["password"] != "salt" || o["min_packet_size"] != 512 || o["max_packet_size"] != 1200 || list[0]["masquerade"] != nil {
		t.Errorf("sing-box server: %v / masquerade %v", list[0]["obfs"], list[0]["masquerade"])
	}

	// a kind no core knows is refused
	if err := CheckParams(p, map[string]any{"obfs": true, "obfsType": "brume"}); err == nil || !strings.Contains(err.Error(), "obfuscation") {
		t.Errorf("an unknown kind: %v", err)
	}
}
