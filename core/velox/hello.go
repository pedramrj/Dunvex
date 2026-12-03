// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package velox

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/mlkem"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	mrand "math/rand/v2"
	"sync"
	"time"
)

// The TLS 1.3 wire look of the vtls carrier. A vtls connection is a real TLS
// 1.3 handshake shape to anyone watching: the client sends a ClientHello with
// the structure of a current Chrome (GREASE values, a real X25519MLKEM768 key
// share beside an X25519 one, a GREASE ECH extension, the extension order
// shuffled per connection), and the server answers with a ServerHello,
// ChangeCipherSpec and one encrypted-handshake-sized record, then both carry
// dvx frames inside application-data records. No TLS is actually run inside, so
// there is no inner handshake for a TLS-in-TLS detector to see.
//
// Authentication rides in the 32-byte session id, which is random in every
// real TLS 1.3 hello: it is AES-GCM over the version, the time and a key tag,
// sealed with a key from the ECDH of the hello's X25519 share and the server's
// static key, with the whole ClientHello as associated data so no field can be
// altered. This is the construction REALITY uses; it means a connection that
// does not carry our seal is indistinguishable from an ordinary browser's, and
// the server can splice it to a real site untouched.

const (
	recHandshake = 0x16
	recChangeCS  = 0x14
	recAppData   = 0x17

	hsClientHello = 0x01
	hsServerHello = 0x02

	grpX25519      = 0x001d
	grpX25519MLKEM = 0x11ec
	grpP256        = 0x0017

	extServerName   = 0x0000
	extSupportedVer = 0x002b
	extKeyShare     = 0x0033

	tls12 = 0x0303
	tls13 = 0x0304

	authVersion = 2
	tagLen      = 16
	sidLen      = 32
	// sidOffset is where the session id sits in a ClientHello handshake body:
	// type(1)+length(3)+version(2)+random(32)+session-id-length(1).
	sidOffset = 1 + 3 + 2 + 32 + 1
	maxRecord = 16384
)

var (
	errNotOurs   = errors.New("velox: connection is not a vtls peer")
	errBadRecord = errors.New("velox: malformed TLS record")
	clockSkew    = 120 * time.Second
)

// greaseValues are the sixteen reserved GREASE code points (RFC 8701).
var greaseValues = func() []uint16 {
	v := make([]uint16, 16)
	for i := range v {
		b := uint16(i)<<4 | 0x0a
		v[i] = b<<8 | b
	}
	return v
}()

func grease() uint16 { return greaseValues[mrand.IntN(len(greaseValues))] }

// ---------------------------------------------------------------- byte builder

type builder struct{ b []byte }

func (w *builder) u8(v byte)      { w.b = append(w.b, v) }
func (w *builder) u16(v uint16)   { w.b = binary.BigEndian.AppendUint16(w.b, v) }
func (w *builder) bytes(p []byte) { w.b = append(w.b, p...) }

// prefixed writes the bytes f appends, behind an n-byte big-endian length.
func (w *builder) prefixed(n int, f func(*builder)) {
	var inner builder
	f(&inner)
	switch n {
	case 1:
		w.u8(byte(len(inner.b)))
	case 2:
		w.u16(uint16(len(inner.b)))
	case 3:
		w.b = append(w.b, byte(len(inner.b)>>16), byte(len(inner.b)>>8), byte(len(inner.b)))
	}
	w.bytes(inner.b)
}

// ---------------------------------------------------------------- reader

type reader struct {
	b   []byte
	off int
}

func (r *reader) u8() (byte, bool) {
	if r.off+1 > len(r.b) {
		return 0, false
	}
	v := r.b[r.off]
	r.off++
	return v, true
}

func (r *reader) u16() (uint16, bool) {
	if r.off+2 > len(r.b) {
		return 0, false
	}
	v := binary.BigEndian.Uint16(r.b[r.off:])
	r.off += 2
	return v, true
}

func (r *reader) take(n int) ([]byte, bool) {
	if n < 0 || r.off+n > len(r.b) {
		return nil, false
	}
	v := r.b[r.off : r.off+n]
	r.off += n
	return v, true
}

// ---------------------------------------------------------------- key material

// clientKeys are the ephemeral keys the client puts in its hello and keeps to
// derive the session keys once the server answers.
type clientKeys struct {
	x25519 *ecdh.PrivateKey
	mlkem  *mlkem.DecapsulationKey768
	xPub   []byte // the X25519 public share, as sent
	mlPub  []byte // the ML-KEM encapsulation key, as sent
}

func newClientKeys() (*clientKeys, error) {
	x, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	dk, err := mlkem.GenerateKey768()
	if err != nil {
		return nil, err
	}
	return &clientKeys{x25519: x, mlkem: dk, xPub: x.PublicKey().Bytes(), mlPub: dk.EncapsulationKey().Bytes()}, nil
}

// authKey is the AES-GCM key sealing the session id: HKDF over the ECDH of the
// client's X25519 share and the server's static key, bound to the PSK.
func authKey(shared, psk, salt []byte) ([]byte, error) {
	return hkdf.Key(sha256.New, append(append([]byte{}, shared...), psk...), salt, "dvx/velox/auth", 32)
}

func sealOpen(key []byte) (cipher.AEAD, error) {
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(blk)
}

// authPlain is the 8 bytes sealed into the session id beside the time: a
// version, a 3-byte tag of the server key (so a server with several keys knows
// which to try without decrypting against every one), and four reserved zero
// bytes. Eight plaintext bytes plus the 16-byte tag, after the 8-byte time,
// fill the 32-byte session id exactly. The time doubles as the AEAD nonce.
func authPlain(keyTag [3]byte) []byte {
	return []byte{authVersion, keyTag[0], keyTag[1], keyTag[2], 0, 0, 0, 0}
}

// x25519Shared is the ECDH of a private X25519 key and the server's 32-byte
// static public key.
func x25519Shared(priv *ecdh.PrivateKey, serverPub [32]byte) ([]byte, error) {
	pub, err := ecdh.X25519().NewPublicKey(serverPub[:])
	if err != nil {
		return nil, err
	}
	return priv.ECDH(pub)
}

// sealSessionID builds the 32-byte session id. Layout: an 8-byte unix-ms time
// (also the AEAD nonce, zero-padded to 12) and a 24-byte ciphertext of the
// 4-byte plaintext plus its 16-byte tag, with the zero-id hello as associated
// data. Anyone without the key sees 32 uniform bytes, as a real id is.
func sealSessionID(shared, psk []byte, now time.Time, keyTag [3]byte, aad []byte) ([]byte, error) {
	key, err := authKey(shared, psk, nil)
	if err != nil {
		return nil, err
	}
	aead, err := sealOpen(key)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 8, sidLen)
	binary.BigEndian.PutUint64(out[:8], uint64(now.UnixMilli()))
	var nonce [12]byte
	copy(nonce[4:], out[:8])
	out = aead.Seal(out, nonce[:], authPlain(keyTag), aad)
	if len(out) != sidLen {
		return nil, errors.New("velox: session id size")
	}
	return out, nil
}

// openSessionID checks a session id against the server's static key and the
// PSK, using the zero-id hello as associated data. ok is false for any id that
// was not sealed with our key (an ordinary browser's, or a replay whose time is
// outside the skew window).
func openSessionID(shared, psk, sid, aad []byte, keyTag [3]byte, now time.Time) (ms int64, ok bool) {
	if len(sid) != sidLen {
		return 0, false
	}
	key, err := authKey(shared, psk, nil)
	if err != nil {
		return 0, false
	}
	aead, err := sealOpen(key)
	if err != nil {
		return 0, false
	}
	var nonce [12]byte
	copy(nonce[4:], sid[:8])
	pt, err := aead.Open(nil, nonce[:], sid[8:], aad)
	if err != nil || len(pt) != 8 || pt[0] != authVersion {
		return 0, false
	}
	if pt[1] != keyTag[0] || pt[2] != keyTag[1] || pt[3] != keyTag[2] {
		return 0, false
	}
	ms = int64(binary.BigEndian.Uint64(sid[:8]))
	skew := time.Duration(now.UnixMilli()-ms) * time.Millisecond
	if skew < 0 {
		skew = -skew
	}
	if skew > clockSkew {
		return 0, false
	}
	return ms, true
}

// x25519ServerShared is the ECDH of the server's static X25519 private key and
// the client's 32-byte X25519 key share.
func x25519ServerShared(staticPriv [32]byte, clientShare []byte) ([]byte, error) {
	priv, err := ecdh.X25519().NewPrivateKey(staticPriv[:])
	if err != nil {
		return nil, err
	}
	pub, err := ecdh.X25519().NewPublicKey(clientShare)
	if err != nil {
		return nil, err
	}
	return priv.ECDH(pub)
}

// SampleSessionID builds one real vtls ClientHello and returns its 32-byte
// session id, for the self-test to confirm the sealed id looks random. ok is
// false only if key generation fails.
func SampleSessionID(serverPub [32]byte, psk []byte) (sid []byte, ok bool) {
	rec, _, err := buildClientHello("www.example.com", serverPub, KeyTag(serverPub), psk, timeNow())
	if err != nil {
		return nil, false
	}
	ph, ok := parseClientHello(rec[5:])
	if !ok {
		return nil, false
	}
	return ph.sessionID, true
}

// timeNow is a seam for tests.
var timeNow = time.Now

// KeyTag is the 3-byte tag of a server's static public key.
func KeyTag(pub [32]byte) [3]byte {
	h := sha256.Sum256(append([]byte("dvx/velox/tag"), pub[:]...))
	return [3]byte{h[0], h[1], h[2]}
}

// replayCache remembers session ids seen recently, so a recorded ClientHello
// replayed by a prober is treated as a stranger and spliced, never answered a
// second time.
type replayCache interface {
	firstUse(sid []byte, now time.Time) bool
}

// memReplay is a simple in-memory replay cache over a window.
type memReplay struct {
	mu     sync.Mutex
	seen   map[string]time.Time
	window time.Duration
}

func newReplay(window time.Duration) *memReplay {
	if window <= 0 {
		window = 2 * clockSkew
	}
	return &memReplay{seen: map[string]time.Time{}, window: window}
}

func (m *memReplay) firstUse(sid []byte, now time.Time) bool {
	key := string(sid)
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.seen) > 4096 {
		for k, t := range m.seen {
			if now.Sub(t) > m.window {
				delete(m.seen, k)
			}
		}
	}
	if t, ok := m.seen[key]; ok && now.Sub(t) < m.window {
		return false
	}
	m.seen[key] = now
	return true
}
