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

// The gate's auth is the per-stream key check (the second rejection layer):
// only a user with a valid 32-byte base64 userKey is a candidate, and a valid
// key returns that user's id so the stream's bytes are attributed to them. A
// wrong key, the zero key, and an empty user set are all rejected. The check is
// constant time, so its timing never tells a prober which key was close.
func TestVeloxGateAuthMatchesOnlyValidKeys(t *testing.T) {
	var kb [velox.UserKeyLen]byte
	for i := range kb {
		kb[i] = byte(i + 1)
	}
	users := []*store.User{
		{ID: 7, Name: "with-key", UserKey: base64.StdEncoding.EncodeToString(kb[:])},
		{ID: 8, Name: "no-key", UserKey: ""},
		{ID: 9, Name: "bad-key", UserKey: "!!not base64!!"},
		{ID: 10, Name: "short-key", UserKey: base64.StdEncoding.EncodeToString([]byte("too short"))},
	}
	g := newVeloxGate("", users)
	if id, ok := g.auth(kb); !ok || id != 7 {
		t.Fatalf("a valid userKey gave (id=%d ok=%v), want (7, true)", id, ok)
	}
	var wrong [velox.UserKeyLen]byte
	wrong[0], wrong[31] = 0xAA, 0xBB
	if _, ok := g.auth(wrong); ok {
		t.Fatal("a wrong key was accepted")
	}
	var zero [velox.UserKeyLen]byte
	if _, ok := g.auth(zero); ok {
		t.Fatal("the zero key was accepted — empty/short keys must not become a match")
	}
	if _, ok := newVeloxGate("", nil).auth(kb); ok {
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
