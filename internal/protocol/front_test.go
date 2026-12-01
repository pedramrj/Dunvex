package protocol

import (
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/store"
)

func TestSharedPortsByPath(t *testing.T) {
	mk := func(id int64, preset string, port int, params map[string]any) *store.Inbound {
		return &store.Inbound{ID: id, Preset: preset, Port: port, Enabled: true, Params: params}
	}
	list := []*store.Inbound{
		mk(1, "vless-ws-tls", 2053, map[string]any{"path": "/ws"}),
		mk(2, "vless-grpc-tls", 2053, map[string]any{"serviceName": "tun"}),
		mk(3, "vless-reality-vision", 443, map[string]any{"sni": "www.example.com"}),
	}
	for _, c := range []struct {
		preset string
		port   int
		key    string
		want   string // "" = allowed, else a piece of the reason
	}{
		{"vless-xhttp-tls", 2053, "/xh", ""},
		{"vless-xhttp-tls", 2053, "/ws", "already uses the path /ws"},
		{"vless-httpupgrade-tls", 2053, "/ws/deeper", "already uses the path /ws"},
		{"trojan-ws-tls", 2053, "/tun", "already uses the path /tun"},
		{"vless-xhttp-tls", 2053, "", "own path"},
		{"vless-reality-vision", 2053, "www.x.com", "already used"},
		{"vless-ws-tls", 443, "/panelws", ""},        // the panel's port: by path behind the panel
		{"vmess-ws", 2053, "/plain", "already used"}, // no TLS: not behind the front
	} {
		got := PortConflict(list, 443, c.port, 0, Get(c.preset), c.key)
		if (c.want == "") != (got == "") || (c.want != "" && !strings.Contains(got, c.want)) {
			t.Errorf("%s on %d (%s): %q", c.preset, c.port, c.key, got)
		}
	}
	if !Fronted(list, list[0], 443) || Fronted(list, list[2], 443) {
		t.Error("fronted")
	}
	if Fronted([]*store.Inbound{list[0]}, list[0], 443) {
		t.Error("alone on its port, a CDN protocol keeps its own TLS")
	}
	if p := FrontPath(Get("vless-ws-tls"), mk(9, "vless-ws-tls", 1, map[string]any{"path": "/a/b?ed=2048"})); p != "/a/b" {
		t.Errorf("path %s", p)
	}
	if !PathMatch("/a", "/a/x") || PathMatch("/a", "/ab") {
		t.Error("PathMatch")
	}
}
