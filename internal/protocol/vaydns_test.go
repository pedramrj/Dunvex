package protocol

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/store"
)

// VayDNS: dnstt's kind of key, its flags, and a SlipNet profile of type
// "vaydns" with the public key, the user's sign-in and the record type in the
// places SlipNet's ConfigExporter (format v30) reads them.
func TestVaydnsPresetArgsAndLink(t *testing.T) {
	p := Get("vaydns")
	if p == nil || !IsDNSTunnel(p) || !DNSRouted(p) {
		t.Fatal("vaydns should be a DNS tunnel")
	}
	params := Defaults(p, map[string]any{"xdnsDomain": "t.example.com", "recordType": "CNAME"}, "")
	in := &store.Inbound{ID: 3, Preset: "vaydns", Port: 53, Enabled: true, Params: params}
	if len(in.Str("privateKey")) != 64 || len(in.Str("publicKey")) != 64 {
		t.Fatalf("keys: %q %q", in.Str("privateKey"), in.Str("publicKey"))
	}
	args := strings.Join(VaydnsArgs(in, "127.0.0.1:40053", "127.0.0.1:41000", "/run/vaydns.key"), " ")
	for _, want := range []string{"-udp 127.0.0.1:40053", "-domain " + XDNSDomain(in), "-upstream 127.0.0.1:41000", "-privkey-file /run/vaydns.key", "-record-type cname"} {
		if !strings.Contains(args, want) {
			t.Errorf("args %q lack %q", args, want)
		}
	}
	if strings.Contains(args, in.Str("privateKey")) {
		t.Error("the private key must not be on the command line")
	}
	u := &store.User{Name: "reza", Password: "s3cret", UUID: "6f2f2a3e-56f0-4f6e-9a8e-0b6a4c2d1e90"}
	link := Link(p, in, u, Env{Host: "203.0.113.5"}, "VayDNS")
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(link, "slipnet://"))
	if err != nil {
		t.Fatal(link)
	}
	f := strings.Split(string(raw), "|")
	// v24|tunnelType|name|domain|resolvers|authMode|keepAlive|cc|port|host|gso|dnsttPublicKey|socksUsername|socksPassword|...
	if f[0] != "30" || f[1] != "vaydns" || f[11] != in.Str("publicKey") || f[12] != "reza" || f[13] != "s3cret" {
		t.Errorf("profile head: %q", f[:14])
	}
	// …|noizdnsStealth|dnsPayloadSize|socks5ServerPort|vaydnsDnsttCompat|vaydnsRecordType|vaydnsMaxQnameLen|…
	i := 0
	for j, v := range f {
		if v == "cname" {
			i = j
		}
	}
	if i == 0 || f[i-1] != "0" || f[i+1] != "101" {
		t.Errorf("record type in the wrong place: %q", f)
	}
	// dnstt's profile keeps txt
	d := &store.Inbound{ID: 4, Preset: "dnstt", Port: 53, Enabled: true, Params: Defaults(Get("dnstt"), map[string]any{"xdnsDomain": "d.example.com"}, "")}
	dr, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(Link(Get("dnstt"), d, u, Env{Host: "203.0.113.5"}, "x"), "slipnet://"))
	if df := strings.Split(string(dr), "|"); df[1] != "dnstt" || !strings.Contains(string(dr), "|0|txt|101|") {
		t.Errorf("dnstt profile: %q", df[:3])
	}
}
