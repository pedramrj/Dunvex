package protocol

import (
	"testing"

	"github.com/pedramrj/dunvex/internal/store"
)

// Every protocol says who else than the server can read what passes on it, and
// what somebody on the way takes it for.
func TestEveryPresetHasItsTwoMarks(t *testing.T) {
	content := map[string]bool{"": true, ReadByCDN: true, ReadByPoser: true, ReadByAll: true}
	looks := map[string]bool{LooksWeb: true, LooksOdd: true, LooksVPN: true}
	for _, p := range All() {
		if !content[p.Content] {
			t.Errorf("%s: content %q", p.ID, p.Content)
		}
		if !looks[p.Looks] {
			t.Errorf("%s: looks %q", p.ID, p.Looks)
		}
		if p.Security != "none" && p.Looks != LooksWeb {
			t.Errorf("%s runs in TLS and looks %q", p.ID, p.Looks)
		}
		if p.Group == "cdn" && p.ID != "vmess-ws-tls" && p.ID != "vmess-ws" && p.ID != SealedCDN && p.Content != ReadByCDN {
			t.Errorf("%s: a CDN reads it, and it says %q", p.ID, p.Content)
		}
	}
	for id, want := range map[string][2]string{
		"socks": {ReadByAll, LooksVPN}, "http": {ReadByAll, LooksVPN}, "slipstream": {ReadByPoser, LooksOdd}, "dnstt": {"", LooksOdd},
		"wireguard": {"", LooksVPN}, OvpnUDP: {"", LooksVPN}, OvpnTCP: {"", LooksVPN}, "amneziawg": {"", LooksOdd}, "ssh": {"", LooksVPN},
		"vless-reality-universal": {"", LooksWeb}, "shadowsocks-2022": {"", LooksOdd}, "vless-xicmp": {"", LooksOdd}, SealedCDN: {"", LooksWeb},
		"vless-enc-xhttp": {"", LooksOdd}, "vmess-ws": {"", LooksOdd},
	} {
		if p := Get(id); p.Content != want[0] || p.Looks != want[1] {
			t.Errorf("%s: %q and %q, want %q", id, p.Content, p.Looks, want)
		}
	}
}

// A SOCKS or HTTP line with no word about it is one users have; only the word
// takes it from them. No other protocol has the switch.
func TestOnlyPlainProxiesAreHeld(t *testing.T) {
	for _, p := range All() {
		plain := p.ID == "socks" || p.ID == "http"
		on := &store.Inbound{Preset: p.ID, Params: map[string]any{PlainHeld: true}}
		if Held(on) != plain {
			t.Errorf("%s: held %v", p.ID, Held(on))
		}
		if Held(&store.Inbound{Preset: p.ID, Params: map[string]any{}}) || Held(&store.Inbound{Preset: p.ID, Params: map[string]any{PlainHeld: false}}) {
			t.Errorf("%s: held without the owner's word", p.ID)
		}
		field := false
		for _, f := range p.Fields {
			if f.Key == PlainHeld {
				field = f.On // a new one starts with it on, as the window for it shows
			}
		}
		if field != plain {
			t.Errorf("%s: has the switch: %v", p.ID, field)
		}
	}
}
