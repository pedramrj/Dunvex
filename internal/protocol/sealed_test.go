package protocol

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/store"
)

// A CDN ends the TLS of what passes through it, so it reads a line whose own
// protocol does not encrypt. One CDN protocol is closed to it too: its link and
// its server carry the two halves of a VLESS Encryption key, and no app that
// has none is given a form of it.
func TestSealedCDNLine(t *testing.T) {
	p := Get("vless-xhttp-tls-enc")
	if p == nil {
		t.Fatal("no CDN protocol is closed to the CDN")
	}
	u := &store.User{ID: 1, Name: "ali", UUID: "11111111-2222-3333-4444-555555555555", Password: "pw"}
	env := Env{Host: "203.0.113.10", Domain: "vpn.example.com", CertFile: "c", KeyFile: "k"}
	in := &store.Inbound{ID: 1, Preset: p.ID, Port: 2053, Enabled: true, Params: Defaults(p, nil, "vpn.example.com")}
	if err := CheckParams(p, in.Params); err != nil {
		t.Fatal(err)
	}
	l, err := url.Parse(Link(p, in, u, env, "x"))
	if err != nil {
		t.Fatal(err)
	}
	q := l.Query()
	if q.Get("security") != "tls" || q.Get("type") != "xhttp" || q.Get("path") == "" {
		t.Errorf("not XHTTP over TLS: %s", l)
	}
	if !strings.HasPrefix(q.Get("encryption"), "mlkem768x25519plus.native.0rtt.") {
		t.Errorf("the link does not encrypt: encryption=%q", q.Get("encryption"))
	}
	ib, err := XrayInbound(p, in, []*store.User{u}, env)
	if err != nil {
		t.Fatal(err)
	}
	var server struct {
		Settings struct {
			Decryption string `json:"decryption"`
		} `json:"settings"`
	}
	b, _ := json.Marshal(ib)
	json.Unmarshal(b, &server)
	if !strings.HasPrefix(server.Settings.Decryption, "mlkem768x25519plus.native.600s.") {
		t.Errorf("the server takes what is not encrypted: decryption=%q", server.Settings.Decryption)
	}
	if p.Group != "cdn" || !PathRouted(p) {
		t.Errorf("group %q, shares a port by path: %v", p.Group, PathRouted(p))
	}
	if c := Clash(p, in, u, env, "x"); c != nil {
		t.Errorf("a Clash form without the encryption: %v", c)
	}
	if _, items := SingboxOutbound(p, in, u, env, "x"); len(items) > 0 {
		t.Errorf("a sing-box form without the encryption: %v", items)
	}
	// its keys stay when the owner saves it again: links that are out go on
	was := in.Str("encryption")
	if again := Defaults(p, in.Params, "vpn.example.com"); again["encryption"] != was {
		t.Error("the keys changed on a save")
	}
}

// Every protocol says what a CDN in front of it can read, and says it as it is.
func TestWhatACDNReads(t *testing.T) {
	u := &store.User{ID: 1, Name: "ali", UUID: "11111111-2222-3333-4444-555555555555", Password: "pw"}
	env := Env{Host: "203.0.113.10", Domain: "vpn.example.com", CertFile: "c", KeyFile: "k"}
	seen := 0
	for _, p := range All() {
		if p.Group != "cdn" {
			continue
		}
		seen++
		in := &store.Inbound{ID: 1, Preset: p.ID, Port: 2053, Enabled: true, Params: Defaults(p, nil, "vpn.example.com")}
		link := Link(p, in, u, env, "x")
		open := strings.HasPrefix(link, "trojan://") || strings.HasPrefix(link, "vless://") && strings.Contains(link, "encryption=none")
		var said struct {
			Content string `json:"content"`
		}
		b, _ := json.Marshal(p)
		json.Unmarshal(b, &said)
		if (said.Content == "cdn") != open {
			t.Errorf("%s: a CDN can read it: %v, but it says content %q", p.ID, open, said.Content)
		}
	}
	if seen < 8 {
		t.Fatalf("only %d CDN protocols", seen)
	}
}
