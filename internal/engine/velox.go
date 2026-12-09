// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"crypto/subtle"
	"encoding/base64"
	"errors"

	"github.com/pedramrj/dunvex/core/dvx"
	"github.com/pedramrj/dunvex/core/velox"
	"github.com/pedramrj/dunvex/internal/store"
)

// Velox user inbounds serve the Dunvex app directly: the app dials this server's
// dvx endpoints (psk + the server's static public key, checked in the carrier
// handshake) and then, on every stream, presents its per-user userKey. This
// file turns a stored inbound and its users into the two things velox.Listen
// needs — the server's key material and the UserAuth the second rejection layer
// (velox.UserInbound) calls on each stream.

// veloxUserAuth builds the per-stream key check for a Velox inbound from the
// users allowed on it. It matches the presented key against every candidate in
// constant time: the loop never short-circuits and crypto/subtle compares every
// byte of every candidate, so neither the accept/reject decision nor its timing
// tells a subscriber-turned-prober which key, if any, was close. (The total work
// scales with the number of users, not with key content.) A user without a valid
// 32-byte base64 userKey contributes no candidate and so can never match, which
// is also why the zero key never authenticates.
func veloxUserAuth(users []*store.User) velox.UserAuth {
	keys := make([][velox.UserKeyLen]byte, 0, len(users))
	for _, u := range users {
		raw, err := base64.StdEncoding.DecodeString(u.UserKey)
		if err != nil || len(raw) != velox.UserKeyLen {
			continue
		}
		var k [velox.UserKeyLen]byte
		copy(k[:], raw)
		keys = append(keys, k)
	}
	return func(key [velox.UserKeyLen]byte) bool {
		match := 0
		for i := range keys {
			match |= subtle.ConstantTimeCompare(keys[i][:], key[:])
		}
		return match == 1
	}
}

// veloxServerKeys decodes the server's own key material from a Velox inbound's
// stored params: the psk (standard base64, as util.SSKey writes it) and the
// static X25519 pair. The private key is stored raw-url base64 (util.X25519),
// but dvx.ParseKey takes either encoding; the public half is derived from the
// private key, so the pair the server listens with is always self-consistent
// and — when the params come from protocol.Defaults — equals the publicKey the
// app and relays dial with. A missing psk or private key is a config error.
func veloxServerKeys(in *store.Inbound) (psk []byte, static dvx.KeyPair, err error) {
	psk, err = base64.StdEncoding.DecodeString(in.Str("psk"))
	if err != nil || len(psk) == 0 {
		return nil, dvx.KeyPair{}, errors.New("velox: the inbound has no valid psk")
	}
	priv, err := dvx.ParseKey(in.Str("privateKey"))
	if err != nil {
		return nil, dvx.KeyPair{}, errors.New("velox: the inbound has no valid private key")
	}
	pub, err := dvx.PubFromPriv(priv)
	if err != nil {
		return nil, dvx.KeyPair{}, err
	}
	return psk, dvx.KeyPair{Priv: priv, Pub: pub}, nil
}
