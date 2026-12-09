// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"encoding/base64"
	"testing"

	"github.com/pedramrj/dunvex/core/dvx"
	"github.com/pedramrj/dunvex/core/velox"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
)

// veloxUserAuth turns the users allowed on a Velox inbound into the per-stream
// key check (the second rejection layer). Only a user with a valid 32-byte
// base64 userKey becomes a candidate; a wrong key, the zero key, and an empty
// user set are all rejected.
func TestVeloxUserAuthMatchesOnlyValidKeys(t *testing.T) {
	var kb [velox.UserKeyLen]byte
	for i := range kb {
		kb[i] = byte(i + 1)
	}
	users := []*store.User{
		{Name: "with-key", UserKey: base64.StdEncoding.EncodeToString(kb[:])},
		{Name: "no-key", UserKey: ""},
		{Name: "bad-key", UserKey: "!!not base64!!"},
		{Name: "short-key", UserKey: base64.StdEncoding.EncodeToString([]byte("too short"))},
	}
	auth := veloxUserAuth(users)
	if !auth(kb) {
		t.Fatal("a valid userKey was rejected")
	}
	var wrong [velox.UserKeyLen]byte
	wrong[0], wrong[31] = 0xAA, 0xBB
	if auth(wrong) {
		t.Fatal("a wrong key was accepted")
	}
	var zero [velox.UserKeyLen]byte
	if auth(zero) {
		t.Fatal("the zero key was accepted — empty/short keys must not become a match")
	}
	if veloxUserAuth(nil)(kb) {
		t.Fatal("an empty user set accepted a key")
	}
}

// veloxServerKeys decodes the server's own key material from a Velox inbound's
// stored params. This is the key-encoding contract: psk is standard base64, the
// static private key is raw-url base64 (what protocol.Defaults writes), and the
// public half the server listens with must equal the publicKey the app/relay
// dial with — otherwise every dvx handshake fails.
func TestVeloxServerKeysDecodeDefaults(t *testing.T) {
	p := protocol.Get("velox")
	in := &store.Inbound{Preset: "velox", Params: protocol.Defaults(p, nil, "")}
	psk, static, err := veloxServerKeys(in)
	if err != nil {
		t.Fatalf("veloxServerKeys: %v", err)
	}
	if len(psk) != 32 {
		t.Fatalf("psk decoded to %d bytes, want 32", len(psk))
	}
	wantPub, err := dvx.PubFromPriv(static.Priv)
	if err != nil {
		t.Fatalf("PubFromPriv: %v", err)
	}
	if static.Pub != wantPub {
		t.Fatal("static.Pub does not derive from static.Priv")
	}
	published, err := dvx.ParseKey(in.Str("publicKey"))
	if err != nil {
		t.Fatalf("ParseKey(publicKey): %v", err)
	}
	if static.Pub != published {
		t.Fatal("the server's static.Pub != the published publicKey; the app handshake would fail")
	}
}

// A missing psk or private key is a config error, not a silent empty keypair.
func TestVeloxServerKeysRejectsEmpty(t *testing.T) {
	if _, _, err := veloxServerKeys(&store.Inbound{Preset: "velox"}); err == nil {
		t.Fatal("veloxServerKeys accepted an inbound with no keys")
	}
}
