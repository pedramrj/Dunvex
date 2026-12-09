package protocol

import (
	"encoding/base64"
	"testing"

	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/util"
)

// The Velox preset is the Dunvex app's own user inbound: IsVelox recognises it,
// and Defaults gives a new inbound its server identity (a static X25519 pair,
// a psk and a decoy name).
func TestIsVeloxAndDefaults(t *testing.T) {
	p := Get("velox")
	if p == nil {
		t.Fatal("velox preset not registered")
	}
	if !IsVelox(p) {
		t.Fatal("IsVelox is false for the velox preset")
	}
	if IsVelox(Get("ssh")) || IsVelox(nil) {
		t.Fatal("IsVelox is true for a non-velox preset or nil")
	}

	params := Defaults(p, nil, "")
	// psk: standard base64 of 32 random bytes
	if k, err := base64.StdEncoding.DecodeString(str(params["psk"])); err != nil || len(k) != 32 {
		t.Fatalf("psk is not std base64 of 32 bytes: err=%v value=%q", err, params["psk"])
	}
	// static X25519 pair: the public key must derive from the private key
	priv := str(params["privateKey"])
	if priv == "" {
		t.Fatal("no static private key generated")
	}
	if pub, err := util.X25519Public(priv); err != nil || pub != str(params["publicKey"]) {
		t.Fatalf("publicKey does not derive from privateKey: err=%v", err)
	}
	if str(params["sni"]) == "" {
		t.Fatal("no decoy sni set")
	}
}

// Velox carries no classic share URI: the app reads it from the entry-data
// (veloxEntryFor), so Link must return "" and the subscription emitter skips it.
func TestVeloxHasNoShareLink(t *testing.T) {
	p := Get("velox")
	in := &store.Inbound{Preset: "velox", Port: 443, Params: Defaults(p, nil, "")}
	u := &store.User{Name: "u", UserKey: "x"}
	if l := Link(p, in, u, Env{Host: "1.2.3.4"}, "name"); l != "" {
		t.Fatalf("velox should have no share link, got %q", l)
	}
}
