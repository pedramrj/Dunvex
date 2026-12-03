// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package velox

import (
	"crypto/rand"
	mrand "math/rand/v2"
	"time"
)

// buildClientHello makes one TLS-record-wrapped ClientHello for serverName,
// carrying the ephemeral key shares and the sealed session id. It returns the
// record bytes and the keys the client keeps.
func buildClientHello(serverName string, serverPub [32]byte, keyTag [3]byte, psk []byte, now time.Time) ([]byte, *clientKeys, error) {
	ck, err := newClientKeys()
	if err != nil {
		return nil, nil, err
	}

	// The X25519 shared secret with the server's static key seals the id.
	shared, err := x25519Shared(ck.x25519, serverPub)
	if err != nil {
		return nil, nil, err
	}
	// The session id is sealed over the hello itself. The hello carries
	// per-connection GREASE and a shuffled extension order, so it must be
	// built exactly once: build it with a zero id, seal over that as the
	// associated data, then splice the real id into the same bytes. The id
	// sits at a fixed offset (after the 32-byte random), so splicing it
	// changes nothing else.
	var random [32]byte
	rand.Read(random[:])
	body := clientHelloBody(serverName, random, make([]byte, sidLen), ck)
	realID, err := sealSessionID(shared, psk, now, keyTag, body)
	if err != nil {
		return nil, nil, err
	}
	copy(body[sidOffset:sidOffset+sidLen], realID)
	return record(recHandshake, tls12, body), ck, nil
}

// clientHelloBody is the handshake-message body (type, length, fields) of a
// ClientHello. The extension order is shuffled per connection; GREASE values
// appear in the suites, groups, key shares and versions, as a browser's do.
func clientHelloBody(serverName string, random [32]byte, sid []byte, ck *clientKeys) []byte {
	var hs builder
	hs.u8(hsClientHello)
	hs.prefixed(3, func(w *builder) {
		w.u16(tls12) // legacy_version
		w.bytes(random[:])
		w.prefixed(1, func(w *builder) { w.bytes(sid) }) // session id
		w.prefixed(2, func(w *builder) {                 // cipher suites
			w.u16(grease())
			for _, c := range []uint16{0x1301, 0x1302, 0x1303, 0xc02b, 0xc02f, 0xc02c, 0xc030, 0xcca9, 0xcca8} {
				w.u16(c)
			}
		})
		w.prefixed(1, func(w *builder) { w.u8(0) }) // compression: null
		w.prefixed(2, func(w *builder) { w.bytes(clientExtensions(serverName, ck)) })
	})
	return hs.b
}

// clientExtensions builds the extension block, in a per-connection order with
// SNI, supported_versions and key_share always present.
func clientExtensions(serverName string, ck *clientKeys) []byte {
	exts := [][]byte{
		extSNI(serverName),
		extVersions(),
		extGroups(),
		extKeyShares(ck),
		extALPN(),
		extSigAlgs(),
		extECHGrease(),
	}
	// A GREASE extension at the front and back, like Chrome, and the middle
	// shuffled so no fixed byte order gives vtls away.
	mid := exts
	mrand.Shuffle(len(mid), func(i, j int) { mid[i], mid[j] = mid[j], mid[i] })
	var w builder
	w.bytes(greaseExt(0))
	for _, e := range mid {
		w.bytes(e)
	}
	w.bytes(greaseExt(1))
	return w.b
}

func ext(typ uint16, body []byte) []byte {
	var w builder
	w.u16(typ)
	w.prefixed(2, func(w *builder) { w.bytes(body) })
	return w.b
}

func greaseExt(padBytes int) []byte {
	var body builder
	if padBytes > 0 {
		body.bytes(make([]byte, mrand.IntN(32)))
	}
	return ext(grease(), body.b)
}

func extSNI(name string) []byte {
	var body builder
	body.prefixed(2, func(w *builder) {
		w.u8(0) // host_name
		w.prefixed(2, func(w *builder) { w.bytes([]byte(name)) })
	})
	return ext(extServerName, body.b)
}

func extVersions() []byte {
	var body builder
	body.prefixed(1, func(w *builder) {
		w.u16(grease())
		w.u16(tls13)
		w.u16(tls12)
	})
	return ext(extSupportedVer, body.b)
}

func extGroups() []byte {
	var body builder
	body.prefixed(2, func(w *builder) {
		w.u16(grease())
		w.u16(grpX25519MLKEM)
		w.u16(grpX25519)
		w.u16(grpP256)
	})
	return ext(0x000a, body.b) // supported_groups
}

func extKeyShares(ck *clientKeys) []byte {
	var body builder
	body.prefixed(2, func(w *builder) {
		// GREASE share (1 byte), then the real hybrid and X25519 shares.
		w.u16(grease())
		w.prefixed(2, func(w *builder) { w.u8(0) })
		w.u16(grpX25519MLKEM)
		w.prefixed(2, func(w *builder) { w.bytes(hybridShare(ck)) })
		w.u16(grpX25519)
		w.prefixed(2, func(w *builder) { w.bytes(ck.xPub) })
	})
	return ext(extKeyShare, body.b)
}

// hybridShare is the X25519MLKEM768 client share: the ML-KEM encapsulation key
// followed by the X25519 public key, as the TLS group specifies.
func hybridShare(ck *clientKeys) []byte {
	return append(append([]byte{}, ck.mlPub...), ck.xPub...)
}

func extALPN() []byte {
	var body builder
	body.prefixed(2, func(w *builder) {
		for _, p := range []string{"h2", "http/1.1"} {
			w.prefixed(1, func(w *builder) { w.bytes([]byte(p)) })
		}
	})
	return ext(0x0010, body.b)
}

func extSigAlgs() []byte {
	var body builder
	body.prefixed(2, func(w *builder) {
		for _, s := range []uint16{0x0403, 0x0804, 0x0401, 0x0503, 0x0805, 0x0501, 0x0806, 0x0601} {
			w.u16(s)
		}
	})
	return ext(0x000d, body.b)
}

// extECHGrease is a GREASE ECH extension, the shape Chrome sends when it has no
// real ECH config: outer, a GREASE HPKE suite, a config id and random bytes.
func extECHGrease() []byte {
	var body builder
	body.u8(0) // ClientHelloOuter
	body.u16(grease())
	body.u8(byte(mrand.IntN(256))) // config id
	body.prefixed(2, func(w *builder) { w.bytes(randBytes(32)) })
	body.prefixed(2, func(w *builder) { w.bytes(randBytes(96 + mrand.IntN(64))) })
	return ext(0xfe0d, body.b)
}

func randBytes(n int) []byte {
	b := make([]byte, n)
	rand.Read(b)
	return b
}

// record wraps a payload in a TLS record header.
func record(typ byte, ver uint16, payload []byte) []byte {
	var w builder
	w.u8(typ)
	w.u16(ver)
	w.prefixed(2, func(w *builder) { w.bytes(payload) })
	return w.b
}

// ---------------------------------------------------------------- parse

// parsedHello is what the server reads out of a ClientHello.
type parsedHello struct {
	sessionID []byte
	xShare    []byte // the client's X25519 key-share bytes
	body      []byte // the whole handshake body, for associated data
}

// parseClientHello reads the fields the server needs. It is deliberately
// lenient: a hello it cannot understand is simply "not ours", and the server
// splices such a connection to the real site.
func parseClientHello(body []byte) (*parsedHello, bool) {
	r := reader{b: body}
	if t, ok := r.u8(); !ok || t != hsClientHello {
		return nil, false
	}
	hlen, ok := r.take(3)
	if !ok {
		return nil, false
	}
	n := int(hlen[0])<<16 | int(hlen[1])<<8 | int(hlen[2])
	if n != len(body)-4 {
		return nil, false
	}
	if _, ok := r.u16(); !ok { // legacy_version
		return nil, false
	}
	if _, ok := r.take(32); !ok { // random
		return nil, false
	}
	sidLenByte, ok := r.u8()
	if !ok {
		return nil, false
	}
	sid, ok := r.take(int(sidLenByte))
	if !ok || len(sid) != sidLen {
		return nil, false
	}
	csLen, ok := r.u16()
	if !ok {
		return nil, false
	}
	if _, ok := r.take(int(csLen)); !ok { // cipher suites
		return nil, false
	}
	compLen, ok := r.u8()
	if !ok {
		return nil, false
	}
	if _, ok := r.take(int(compLen)); !ok {
		return nil, false
	}
	extTotal, ok := r.u16()
	if !ok {
		return nil, false
	}
	exts, ok := r.take(int(extTotal))
	if !ok {
		return nil, false
	}
	x := keyShareX25519(exts)
	if x == nil {
		return nil, false
	}
	return &parsedHello{sessionID: append([]byte{}, sid...), xShare: x, body: body}, true
}

// keyShareX25519 pulls the client's X25519 key-share bytes from the extensions.
func keyShareX25519(exts []byte) []byte {
	r := reader{b: exts}
	for r.off < len(r.b) {
		typ, ok := r.u16()
		if !ok {
			return nil
		}
		elen, ok := r.u16()
		if !ok {
			return nil
		}
		body, ok := r.take(int(elen))
		if !ok {
			return nil
		}
		if typ != extKeyShare {
			continue
		}
		kr := reader{b: body}
		total, ok := kr.u16()
		if !ok || total != uint16(len(body)-2) {
			return nil
		}
		for kr.off < len(kr.b) {
			grp, ok := kr.u16()
			if !ok {
				return nil
			}
			slen, ok := kr.u16()
			if !ok {
				return nil
			}
			share, ok := kr.take(int(slen))
			if !ok {
				return nil
			}
			if grp == grpX25519 && len(share) == 32 {
				return append([]byte{}, share...)
			}
		}
	}
	return nil
}
