package protocol

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/store"
)

// Where no public authority signed the server's certificate, everything an app
// is given names the one certificate it shall take, in the way that app reads
// it. The flag for the apps that know no pin stays beside it, except where the
// two exclude each other (sing-box).
func TestPinsWithoutAPublicCertificate(t *testing.T) {
	u := &store.User{ID: 1, Name: "ali", UUID: "11111111-2222-3333-4444-555555555555", Password: "pw"}
	hash := strings.Repeat("ab", 32)
	key := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	pinned := Env{Host: "203.0.113.10", Domain: "vpn.example.com", CertFile: "c", KeyFile: "k", SelfSigned: true, CertSHA256: hash, CertKeySHA256: key}
	public := Env{Host: "203.0.113.10", Domain: "vpn.example.com", CertFile: "c", KeyFile: "k"}
	inbound := func(id string) (*Preset, *store.Inbound) {
		p := Get(id)
		return p, &store.Inbound{ID: 1, Preset: id, Port: 443, Enabled: true, Params: Defaults(p, nil, "vpn.example.com")}
	}

	for id, want := range map[string]map[string]string{
		"tuic":       {"pcs": hash, "insecure": "1", "allow_insecure": "1"},
		"anytls":     {"pcs": hash, "hpkp": hash, "insecure": "1"},
		"hysteria2":  {"pinSHA256": hash, "insecure": "1"},
		"trojan-tls": {"pcs": hash},
	} {
		p, in := inbound(id)
		for _, env := range []Env{pinned, public} {
			l, err := url.Parse(Link(p, in, u, env, "x"))
			if err != nil {
				t.Fatal(err)
			}
			for k, v := range want {
				if !env.SelfSigned {
					v = ""
				}
				if got := l.Query().Get(k); got != v {
					t.Errorf("%s link, self-signed %v: %s=%q, want %q", id, env.SelfSigned, k, got, v)
				}
			}
		}
	}

	tlsOf := func(id string, env Env) map[string]any {
		p, in := inbound(id)
		_, items := SingboxOutbound(p, in, u, env, "x")
		for _, o := range items {
			if o["tag"] == "x" {
				var v struct {
					TLS map[string]any `json:"tls"`
				}
				b, _ := json.Marshal(o)
				json.Unmarshal(b, &v)
				return v.TLS
			}
		}
		t.Fatalf("%s: no sing-box outbound", id)
		return nil
	}
	older := pinned
	older.CertKeySHA256 = "" // an app that does not know the field, or a server that did not tell its key
	for _, id := range []string{"tuic", "anytls", "hysteria2", "hysteria2-sb", "trojan-tls", "trojan-ws-tls", "vless-ws-tls", "vless-httpupgrade-tls", "vless-grpc-tls", "vmess-ws-tls"} {
		p, in := inbound(id)
		if c := Clash(p, in, u, pinned, "x"); c["fingerprint"] != hash || c["skip-cert-verify"] != true {
			t.Errorf("%s in Clash: fingerprint %v, skip-cert-verify %v", id, c["fingerprint"], c["skip-cert-verify"])
		}
		if c := Clash(p, in, u, public, "x"); c["fingerprint"] != nil || c["skip-cert-verify"] != nil {
			t.Errorf("%s in Clash, a public certificate: %v %v", id, c["fingerprint"], c["skip-cert-verify"])
		}
		s := tlsOf(id, pinned)
		if l, _ := s["certificate_public_key_sha256"].([]any); len(l) != 1 || l[0] != key || s["insecure"] != nil {
			t.Errorf("%s in sing-box: %v", id, s)
		}
		if s := tlsOf(id, older); s["certificate_public_key_sha256"] != nil || s["insecure"] != true {
			t.Errorf("%s in an older sing-box: %v", id, s)
		}
		if s := tlsOf(id, public); s["certificate_public_key_sha256"] != nil || s["insecure"] != nil {
			t.Errorf("%s in sing-box, a public certificate: %v", id, s)
		}
	}
}
