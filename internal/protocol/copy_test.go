package protocol

import "testing"

// A copy keeps what the owner chose and none of what is the server's own.
func TestCopyParamsKeepChoicesNotSecrets(t *testing.T) {
	p := Get("vless-reality-universal")
	src := Defaults(p, map[string]any{"sni": "www.example.org", "fp": "firefox", "names": []any{"@direct"}}, "vpn.example.com")
	got := CopyParams(p, src)
	if got["sni"] != "www.example.org" || got["target"] != "www.example.org:443" || got["fp"] != "firefox" {
		t.Fatalf("the choices did not come along: %v", got)
	}
	for _, k := range []string{"privateKey", "publicKey", "shortId", "names"} {
		if _, ok := got[k]; ok {
			t.Fatalf("%s belongs to the server and must not be copied: %v", k, got)
		}
	}
	copied := Defaults(p, got, "node.example.com")
	if copied["privateKey"] == src["privateKey"] || copied["shortId"] == src["shortId"] || copied["sni"] != "www.example.org" {
		t.Fatalf("the copy should have keys of its own and the same site: %v", copied)
	}
}

// Reality on the server's own name, and TLS, take the copy's server's name.
func TestCopyParamsServerNames(t *testing.T) {
	p := Get("vless-reality-universal")
	self := Defaults(p, map[string]any{SelfSiteParam: true}, "vpn.example.com")
	if self["sni"] != "vpn.example.com" {
		t.Fatalf("setup: a self-site Reality uses the server's name, got %v", self["sni"])
	}
	got := Defaults(p, CopyParams(p, self), "node.example.com")
	if got["sni"] != "node.example.com" || got[SelfSiteParam] != true {
		t.Fatalf("a self-site copy must use its own server's name: %v", got)
	}

	tls := Get("vless-ws-tls")
	src := Defaults(tls, map[string]any{"fp": "safari"}, "vpn.example.com")
	got = Defaults(tls, CopyParams(tls, src), "node.example.com")
	if got["sni"] != "node.example.com" || got["fp"] != "safari" || got["path"] == src["path"] {
		t.Fatalf("a TLS copy takes its server's name and a path of its own: %v", got)
	}

	mt := Get("mtproto")
	src = Defaults(mt, map[string]any{"sni": "www.example.net"}, "")
	got = Defaults(mt, CopyParams(mt, src), "")
	if got["sni"] != "www.example.net" || got["mtKey"] == src["mtKey"] {
		t.Fatalf("a Telegram proxy copy looks like the same site with a key of its own: %v", got)
	}
}

// Following the original clears the copy's server name when the original
// turns to its own name, and carries the other choices over.
func TestFollowParams(t *testing.T) {
	p := Get("vless-reality-universal")
	copyOf := Defaults(p, map[string]any{"sni": "www.example.org"}, "node.example.com")
	src := map[string]any{SelfSiteParam: true, "fp": "edge", "sni": "vpn.example.com"}
	got := Defaults(p, FollowParams(p, src, copyOf), "node.example.com")
	if got["sni"] != "node.example.com" || got["fp"] != "edge" || got["privateKey"] != copyOf["privateKey"] {
		t.Fatalf("the copy should follow the choices and keep its keys: %v", got)
	}
}
