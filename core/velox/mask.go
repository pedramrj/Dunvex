// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package velox

import (
	"crypto/hkdf"
	"crypto/sha256"
	"sync"

	"golang.org/x/crypto/chacha20"
)

// maskStream is a one-direction keystream that masks the 2-byte length prefix
// inside each vtls application-data record, so the sequence of real frame
// sizes is not a pattern on the wire. It is a ChaCha20 keystream from the
// connection's shared secret (the frame bodies are already AEAD ciphertext,
// random to an observer, so only the length needs hiding).
type maskStream struct {
	mu sync.Mutex
	c  *chacha20.Cipher
}

func newStream(shared, psk []byte, label string) *maskStream {
	key, err := hkdf.Key(sha256.New, append(append([]byte{}, shared...), psk...), nil, label, 32)
	if err != nil {
		panic("velox: mask hkdf: " + err.Error())
	}
	var nonce [12]byte
	c, err := chacha20.NewUnauthenticatedCipher(key, nonce[:])
	if err != nil {
		panic("velox: mask cipher: " + err.Error())
	}
	return &maskStream{c: c}
}

// apply XORs the next len(p) keystream bytes over p.
func (m *maskStream) apply(p []byte) {
	m.mu.Lock()
	m.c.XORKeyStream(p, p)
	m.mu.Unlock()
}

// maskPair is an end's two directional streams. The client sends on c2s and
// receives on s2c; the server does the reverse, so each record's length is
// masked and unmasked by the same keystream.
type maskPair struct{ send, recv *maskStream }

func newMaskPair(shared, psk []byte, client bool) maskPair {
	c2s := newStream(shared, psk, "dvx/velox/mask-c2s")
	s2c := newStream(shared, psk, "dvx/velox/mask-s2c")
	if client {
		return maskPair{send: c2s, recv: s2c}
	}
	return maskPair{send: s2c, recv: c2s}
}
