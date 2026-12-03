// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package velox

import (
	"bytes"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/core/dvx"
)

func serverKeys(t *testing.T) (priv, pub [32]byte, tag [3]byte) {
	t.Helper()
	kp, err := dvx.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	return kp.Priv, kp.Pub, KeyTag(kp.Pub)
}

// Our own hello authenticates, and the server derives the same shared secret
// the client sealed with.
func TestHelloAuthenticates(t *testing.T) {
	priv, pub, tag := serverKeys(t)
	psk := dvx.NewPSK()
	rec, _, err := buildClientHello("www.example.com", pub, tag, psk, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	res, done := authenticate(rec, priv, tag, psk, time.Now(), newReplay(0))
	if !done || !res.ok {
		t.Fatalf("our hello did not authenticate: done=%v ok=%v", done, res.ok)
	}
}

// A hello sealed to one server must not authenticate against another's key.
func TestHelloWrongServerKey(t *testing.T) {
	_, pub, tag := serverKeys(t)
	other, _, otherTag := serverKeys(t)
	psk := dvx.NewPSK()
	rec, _, err := buildClientHello("www.example.com", pub, tag, psk, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	res, done := authenticate(rec, other, otherTag, psk, time.Now(), newReplay(0))
	if !done {
		t.Fatal("expected a verdict")
	}
	if res.ok {
		t.Fatal("a hello authenticated against the wrong server key")
	}
}

// A real browser's hello (no seal) is a stranger: spliced, never answered.
func TestStrangerHelloIsNotOurs(t *testing.T) {
	priv, _, tag := serverKeys(t)
	psk := dvx.NewPSK()
	// A plausible but unsealed ClientHello: random session id.
	var random [32]byte
	ck, _ := newClientKeys()
	body := clientHelloBody("www.example.com", random, randBytes(sidLen), ck)
	rec := record(recHandshake, tls12, body)
	res, done := authenticate(rec, priv, tag, psk, time.Now(), newReplay(0))
	if !done || res.ok {
		t.Fatalf("a stranger authenticated: done=%v ok=%v", done, res.ok)
	}
}

// A recorded hello replayed later is refused the second time.
func TestReplayedHelloRefused(t *testing.T) {
	priv, pub, tag := serverKeys(t)
	psk := dvx.NewPSK()
	rec, _, err := buildClientHello("www.example.com", pub, tag, psk, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	cache := newReplay(time.Hour)
	if res, _ := authenticate(rec, priv, tag, psk, time.Now(), cache); !res.ok {
		t.Fatal("first use should authenticate")
	}
	if res, _ := authenticate(rec, priv, tag, psk, time.Now(), cache); res.ok {
		t.Fatal("a replayed hello authenticated a second time")
	}
}

// A hello whose time is well outside the skew window is refused.
func TestStaleHelloRefused(t *testing.T) {
	priv, pub, tag := serverKeys(t)
	psk := dvx.NewPSK()
	rec, _, err := buildClientHello("www.example.com", pub, tag, psk, time.Now().Add(-10*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if res, _ := authenticate(rec, priv, tag, psk, time.Now(), newReplay(0)); res.ok {
		t.Fatal("a stale hello authenticated")
	}
}

// The session id is uniform: its bytes carry no obvious structure, as a real
// TLS 1.3 session id is random. A coarse check: the top bits are near balanced.
func TestSessionIDLooksRandom(t *testing.T) {
	_, pub, tag := serverKeys(t)
	psk := dvx.NewPSK()
	ones := 0
	const n = 2000
	for i := 0; i < n; i++ {
		rec, _, err := buildClientHello("www.example.com", pub, tag, psk, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		ph, ok := parseClientHello(rec[5:])
		if !ok {
			t.Fatal("could not parse our own hello")
		}
		// The sealed part (bytes 8..32) should look random; skip the time.
		for _, b := range ph.sessionID[8:] {
			ones += popcount(b)
		}
	}
	bits := n * 24 * 8
	frac := float64(ones) / float64(bits)
	if frac < 0.47 || frac > 0.53 {
		t.Fatalf("sealed session id bits %.3f ones (want ~0.5)", frac)
	}
}

func popcount(b byte) int {
	c := 0
	for b != 0 {
		c += int(b & 1)
		b >>= 1
	}
	return c
}

// The server reproduces the exact associated data the client sealed over (the
// zero-id hello), so round-tripping a sealed id through open succeeds with the
// id spliced into a real hello.
func TestZeroIDAssociatedDataMatches(t *testing.T) {
	priv, pub, tag := serverKeys(t)
	psk := dvx.NewPSK()
	rec, ck, err := buildClientHello("test.local", pub, tag, psk, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	ph, ok := parseClientHello(rec[5:])
	if !ok {
		t.Fatal("parse")
	}
	shared, err := x25519ServerShared(priv, ph.xShare)
	if err != nil {
		t.Fatal(err)
	}
	clientShared, err := x25519Shared(ck.x25519, pub)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(shared, clientShared) {
		t.Fatal("client and server derived different shared secrets")
	}
	if _, ok := openSessionID(shared, psk, ph.sessionID, withZeroID(ph), tag, time.Now()); !ok {
		t.Fatal("open failed with reconstructed associated data")
	}
}
