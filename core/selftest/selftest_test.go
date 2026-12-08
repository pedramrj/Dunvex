// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package selftest

import (
	"math/rand"
	"testing"
)

// Padded ciphertext frames look fully encrypted and trigger no FEP exemption.
func TestCiphertextFramesLookEncrypted(t *testing.T) {
	// A fixed seed, so CI is reproducible. Fresh crypto/rand frames trip a FEP
	// exemption by chance — the first six bytes are all printable about 0.26% of
	// the time, ~12% over 50 frames — which is a coin flip, not a regression.
	// Seeded bytes are still genuine high-entropy ciphertext with no structure of
	// their own, which is what the check must pass; its strict "0 exempt" rule is
	// right for the real captured samples it runs on and is left unchanged.
	rng := rand.New(rand.NewSource(1))
	var frames [][]byte
	for i := 0; i < 50; i++ {
		f := make([]byte, 200+i)
		rng.Read(f)
		frames = append(frames, f)
	}
	c := CheckDatagramLooksEncrypted(frames)
	if !c.Pass {
		t.Fatalf("seeded frames flagged: %s", c.Detail)
	}
}

// Each FEP exemption rule fires on the payload it is meant to.
func TestFEPRules(t *testing.T) {
	// Ex2/Ex3/Ex4: printable prefix / mostly printable / a 20+ printable run.
	text := []byte("GET /a/very/long/path/index.html HTTP/1.1\r\nHost: example.com\r\n\r\n")
	f := AnalyzeFEP(text)
	if !f.Ex2 || !f.Ex3 || !f.Ex4 {
		t.Fatalf("HTTP text should trigger Ex2/3/4: %+v", f)
	}
	// Ex5: tiny packet.
	if !AnalyzeFEP([]byte{1, 2, 3}).Ex5 {
		t.Fatal("a 3-byte packet should trigger Ex5")
	}
	// Ex1: all-zero bytes (popcount 0) is far below 3.4.
	if !AnalyzeFEP(make([]byte, 64)).Ex1 {
		t.Fatal("all-zero bytes should trigger Ex1")
	}
	// High-entropy ciphertext triggers none. Seeded, so the ~0.26% chance that
	// random bytes happen to start with six printable bytes can't flake CI.
	buf := make([]byte, 512)
	rand.New(rand.NewSource(2)).Read(buf)
	if n := AnalyzeFEP(buf).ExemptCount(); n != 0 {
		t.Fatalf("seeded bytes triggered %d FEP rules", n)
	}
}

// The TLS-in-TLS check flags an inner-handshake shape and passes ordinary data.
func TestNoInnerHandshake(t *testing.T) {
	inner := []Record{
		{Len: 512, FromClient: true, TimeMs: 0},    // looks like an inner ClientHello
		{Len: 1400, FromClient: false, TimeMs: 20}, // looks like an inner ServerHello+cert
	}
	if CheckNoInnerHandshake(inner).Pass {
		t.Fatal("an inner-handshake shape was not flagged")
	}
	ok := []Record{
		{Len: 1200, FromClient: true, TimeMs: 0},
		{Len: 1300, FromClient: true, TimeMs: 5},
		{Len: 900, FromClient: false, TimeMs: 40},
	}
	if !CheckNoInnerHandshake(ok).Pass {
		t.Fatal("ordinary data records were flagged")
	}
}

// The probe check passes identical bytes and fails any difference.
func TestProbeMatchesDecoy(t *testing.T) {
	a := []byte("HTTP/1.1 200 OK\r\n\r\nhello")
	if !CheckProbeMatchesDecoy(a, a).Pass {
		t.Fatal("identical bytes should pass")
	}
	b := append([]byte{}, a...)
	b[len(b)-1] ^= 1
	if CheckProbeMatchesDecoy(a, b).Pass {
		t.Fatal("different bytes should fail")
	}
}

func TestRunBundles(t *testing.T) {
	frames := [][]byte{make([]byte, 300)}
	rand.New(rand.NewSource(3)).Read(frames[0]) // seeded: a fresh random frame has a ~0.26% FEP-exempt chance
	r := Run(frames, nil, nil, nil)
	if len(r.Checks) != 1 || !r.Passed() {
		t.Fatalf("expected one passing check, got %s", r)
	}
}
