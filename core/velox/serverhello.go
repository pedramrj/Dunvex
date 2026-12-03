// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package velox

import (
	"crypto/rand"
	mrand "math/rand/v2"
	"time"
)

// buildServerHello makes the server's answer to an authenticated hello: a
// ServerHello that echoes the session id and names TLS 1.3 with a hybrid key
// share, a ChangeCipherSpec, and one record the size of a real encrypted
// handshake (certificate, etc.). Nothing after is a real handshake; the record
// is random bytes of a plausible length, and dvx frames follow in
// application-data records.
func buildServerHello(sessionID []byte) []byte {
	var out builder
	out.bytes(record(recHandshake, tls12, serverHelloBody(sessionID)))
	out.bytes(record(recChangeCS, tls12, []byte{0x01}))
	// A real server's encrypted extensions + certificate + verify + finished
	// land in one or a few app-data records of a few kilobytes. Match that.
	out.bytes(record(recAppData, tls13, randBytes(2560+mrand.IntN(3072))))
	return out.b
}

func serverHelloBody(sessionID []byte) []byte {
	var random [32]byte
	rand.Read(random[:])
	var hs builder
	hs.u8(hsServerHello)
	hs.prefixed(3, func(w *builder) {
		w.u16(tls12)
		w.bytes(random[:])
		w.prefixed(1, func(w *builder) { w.bytes(sessionID) })
		w.u16(0x1301) // TLS_AES_128_GCM_SHA256
		w.u8(0)       // compression null
		w.prefixed(2, func(w *builder) {
			w.bytes(ext(extSupportedVer, be16(tls13)))
			w.bytes(ext(extKeyShare, serverKeyShare()))
		})
	})
	return hs.b
}

func be16(v uint16) []byte { return []byte{byte(v >> 8), byte(v)} }

// serverKeyShare is a well-formed X25519MLKEM768 server share: an ML-KEM
// ciphertext (1088 bytes) and an X25519 public key (32 bytes). Random bytes of
// the right length pass every structural check short of the key schedule,
// which nobody but the peer runs.
func serverKeyShare() []byte {
	var w builder
	w.u16(grpX25519MLKEM)
	w.prefixed(2, func(w *builder) { w.bytes(randBytes(1088 + 32)) })
	return w.b
}

// authResult says what the server made of a connection's first bytes.
type authResult struct {
	ok      bool
	hello   *parsedHello
	timeMs  int64
	carried []byte // bytes already read past the ClientHello record (none, normally)
}

// authenticate reads the first TLS record, checks it is a ClientHello sealed
// with our key, and reports the verdict. staticPriv is the server's static
// X25519 private key; keyTag its tag. A false ok means "not ours": the caller
// splices the connection, feeding back the bytes it has read (first).
func authenticate(first []byte, staticPriv [32]byte, keyTag [3]byte, psk []byte, now time.Time, seen replayCache) (authResult, bool) {
	// Decide "not a TLS handshake" from the first bytes, before a whole record
	// is in hand: a real ClientHello record starts with 0x16 and a 0x03xx
	// legacy version. Anything else (an HTTP probe, a scanner's junk) is a
	// stranger to splice at once, even if it sent too few bytes and is waiting.
	if len(first) >= 1 && first[0] != recHandshake {
		return authResult{ok: false}, true
	}
	if len(first) >= 3 && first[1] != 0x03 {
		return authResult{ok: false}, true
	}
	typ, ver, payload, rest, ok := splitRecord(first)
	if !ok {
		return authResult{}, false // looks like a handshake record still arriving
	}
	if typ != recHandshake || ver != tls12 {
		return authResult{ok: false}, true
	}
	ph, ok := parseClientHello(payload)
	if !ok {
		return authResult{ok: false}, true
	}
	shared, err := x25519ServerShared(staticPriv, ph.xShare)
	if err != nil {
		return authResult{ok: false}, true
	}
	zero := withZeroID(ph)
	ms, ok := openSessionID(shared, psk, ph.sessionID, zero, keyTag, now)
	if !ok {
		return authResult{ok: false}, true
	}
	if seen != nil && !seen.firstUse(ph.sessionID, now) {
		return authResult{ok: false}, true // a replayed hello: treat as a stranger, splice it
	}
	return authResult{ok: true, hello: ph, timeMs: ms, carried: rest}, true
}

// withZeroID rebuilds the associated data: the ClientHello body with the
// session id zeroed, exactly as the client sealed over.
func withZeroID(ph *parsedHello) []byte {
	body := append([]byte{}, ph.body...)
	if sidOffset+sidLen <= len(body) {
		for i := sidOffset; i < sidOffset+sidLen; i++ {
			body[i] = 0
		}
	}
	return body
}

// splitRecord reads one TLS record from b. ok is false when b has fewer bytes
// than the record claims (read more and retry).
func splitRecord(b []byte) (typ byte, ver uint16, payload, rest []byte, ok bool) {
	if len(b) < 5 {
		return 0, 0, nil, nil, false
	}
	n := int(b[3])<<8 | int(b[4])
	if n > maxRecord || len(b) < 5+n {
		return 0, 0, nil, nil, false
	}
	return b[0], uint16(b[1])<<8 | uint16(b[2]), b[5 : 5+n], b[5+n:], true
}
