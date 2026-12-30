package protocol

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/store"
)

// A VMess link names its cipher. "auto" becomes "no encryption" in the apps
// built on sing-box when the line has TLS: the server refuses that, and a CDN
// could read the first packet of each try.
func TestVMessLinksNameTheirCipher(t *testing.T) {
	u := &store.User{ID: 1, Name: "ali", UUID: "11111111-2222-3333-4444-555555555555"}
	for _, id := range []string{"vmess-ws-tls", "vmess-ws", "vmess-kcp"} {
		p := Get(id)
		in := &store.Inbound{ID: 1, Preset: id, Port: 443, Enabled: true, Params: Defaults(p, nil, "vpn.example.com")}
		link := Link(p, in, u, Env{Host: "203.0.113.10", Domain: "vpn.example.com"}, "x")
		b, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(link, "vmess://"))
		if err != nil {
			t.Fatal(err)
		}
		var v map[string]any
		json.Unmarshal(b, &v)
		if v["scy"] != "aes-128-gcm" {
			t.Errorf("%s: scy=%v", id, v["scy"])
		}
		// the Xray JSON is made from the link
		o, err := XrayOutbound(link, "proxy")
		if err != nil {
			t.Fatal(err)
		}
		if s := toJSON(o); !strings.Contains(s, `"security":"aes-128-gcm"`) {
			t.Errorf("%s in Xray: %s", id, s)
		}
	}
}
