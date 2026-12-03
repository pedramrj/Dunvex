// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package dvx

import (
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/chacha20"
	"golang.org/x/crypto/chacha20poly1305"
)

// Wire layout.
//
//	Init  = nonce(16) ‖ gate(4) ‖ (eph_i ⊕ mask_i)(32) ‖ AEAD_k1(payload)
//	Resp  = nonce(16) ‖ gate(4) ‖ (eph_r ⊕ mask_r)(32) ‖ AEAD_k2(payload)
//	payload = version(1) ‖ flags(1) ‖ unix ms(8) ‖ sid(8) ‖ padlen(2) ‖ pad
//	Record = protected header(16: sid ‖ seq) ‖ ChaCha20-Poly1305(inner)
//
// es = X25519(eph_i, static_r), ee = X25519(eph_r, eph_i).
// k1 = HKDF(psk ‖ es, nonce ‖ eph_i); k2 = HKDF(psk ‖ es ‖ ee, H(Init) ‖ nonce ‖ eph_r);
// session keys = HKDF(psk ‖ es ‖ ee, H(Init ‖ Resp)). The PSK authenticates the
// initiator, es the responder, ee gives forward secrecy. The gate is a 4-byte
// HKDF tag that lets a responder discard junk without an X25519 operation; the
// masks hide the X25519 keys' always-zero top bit, so every byte is uniform.
const (
	sidLen    = 8
	seqLen    = 8
	hdrLen    = sidLen + seqLen
	tagLen    = 16
	hsNonce   = 16
	gateLen   = 4
	ephLen    = 32
	hsHead    = hsNonce + gateLen + ephLen
	hsPayload = 1 + 1 + 8 + sidLen + 2
	hsVersion = 2
	clockSkew = 120 * time.Second
	replayWin = 16384
)

// clock is the handshake clock (a variable so tests can skew it).
var clock = time.Now

func gate(psk, nonce []byte, label string) []byte { return hk(psk, nonce, label, gateLen) }

func sealOnce(key, plaintext, aad []byte) []byte {
	a, _ := chacha20poly1305.New(key)
	var nonce [chacha20poly1305.NonceSize]byte // the key is used once
	return a.Seal(nil, nonce[:], plaintext, aad)
}

func openOnce(key, ct, aad []byte) ([]byte, error) {
	a, err := chacha20poly1305.New(key)
	if err != nil {
		return nil, err
	}
	var nonce [chacha20poly1305.NonceSize]byte
	return a.Open(nil, nonce[:], ct, aad)
}

func hsPayloadBytes(sid [sidLen]byte, pr params) []byte {
	pad := pr.hsPadMin + randInt(pr.hsPadMax-pr.hsPadMin+1)
	b := make([]byte, hsPayload+pad)
	b[0] = hsVersion
	binary.BigEndian.PutUint64(b[2:10], uint64(clock().UnixMilli()))
	copy(b[10:18], sid[:])
	binary.BigEndian.PutUint16(b[18:20], uint16(pad))
	randFill(b[hsPayload:])
	return b
}

func parseHSPayload(b []byte) (sid [sidLen]byte, ts time.Time, ok bool) {
	if len(b) < hsPayload || b[0] != hsVersion {
		return sid, ts, false
	}
	ts = time.UnixMilli(int64(binary.BigEndian.Uint64(b[2:10])))
	copy(sid[:], b[10:18])
	return sid, ts, true
}

func fresh(ts time.Time) bool {
	d := clock().Sub(ts)
	return d < clockSkew && d > -clockSkew
}

// pendingInit is one Init the initiator has sent and not yet seen answered.
type pendingInit struct {
	eph   *ecdh.PrivateKey
	ephB  []byte
	es    []byte
	wire  []byte
	sid   [sidLen]byte
	sentT time.Time
}

func makeInit(psk []byte, serverPub [32]byte, sid [sidLen]byte, pr params) (*pendingInit, error) {
	eph, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	ephB := eph.PublicKey().Bytes()
	es, err := x25519(eph.Bytes(), serverPub[:])
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, hsNonce)
	randFill(nonce)
	mask := hk(psk, nonce, "dvx/2/mask-i", ephLen)
	head := make([]byte, 0, hsHead)
	head = append(head, nonce...)
	head = append(head, gate(psk, nonce, "dvx/2/gate-i")...)
	for i := 0; i < ephLen; i++ {
		head = append(head, ephB[i]^mask[i])
	}
	k1 := hk(cat(psk, es), cat(nonce, ephB), "dvx/2/init", 32)
	wire := append(head, sealOnce(k1, hsPayloadBytes(sid, pr), head)...)
	return &pendingInit{eph: eph, ephB: ephB, es: es, wire: wire, sid: sid, sentT: time.Now()}, nil
}

// acceptedInit is what a responder learns from a valid Init.
type acceptedInit struct {
	sid  [sidLen]byte
	ephI []byte
	es   []byte
	wire []byte
}

func parseInit(psk []byte, static KeyPair, frame []byte) (*acceptedInit, bool) {
	if len(frame) < hsHead+hsPayload+tagLen {
		return nil, false
	}
	nonce := frame[:hsNonce]
	if subtle.ConstantTimeCompare(frame[hsNonce:hsNonce+gateLen], gate(psk, nonce, "dvx/2/gate-i")) != 1 {
		return nil, false
	}
	mask := hk(psk, nonce, "dvx/2/mask-i", ephLen)
	eph := make([]byte, ephLen)
	for i := 0; i < ephLen; i++ {
		eph[i] = frame[hsNonce+gateLen+i] ^ mask[i]
	}
	es, err := x25519(static.Priv[:], eph)
	if err != nil {
		return nil, false
	}
	k1 := hk(cat(psk, es), cat(nonce, eph), "dvx/2/init", 32)
	pt, err := openOnce(k1, frame[hsHead:], frame[:hsHead])
	if err != nil {
		return nil, false
	}
	sid, ts, ok := parseHSPayload(pt)
	if !ok || !fresh(ts) {
		return nil, false
	}
	return &acceptedInit{sid: sid, ephI: eph, es: es, wire: append([]byte(nil), frame...)}, true
}

// makeResp answers an accepted Init and returns the responder's record state.
func makeResp(psk []byte, ai *acceptedInit, pr params) (wire []byte, rec *recState, err error) {
	eph, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	ephB := eph.PublicKey().Bytes()
	ee, err := x25519(eph.Bytes(), ai.ephI)
	if err != nil {
		return nil, nil, err
	}
	nonce := make([]byte, hsNonce)
	randFill(nonce)
	mask := hk(psk, nonce, "dvx/2/mask-r", ephLen)
	head := make([]byte, 0, hsHead)
	head = append(head, nonce...)
	head = append(head, gate(psk, nonce, "dvx/2/gate-r")...)
	for i := 0; i < ephLen; i++ {
		head = append(head, ephB[i]^mask[i])
	}
	hi := sha256.Sum256(ai.wire)
	secret := cat(psk, ai.es, ee)
	k2 := hk(secret, cat(hi[:], nonce, ephB), "dvx/2/resp", 32)
	wire = append(head, sealOnce(k2, hsPayloadBytes(ai.sid, pr), head)...)
	rec, err = newRecState(ai.sid, secret, ai.wire, wire, false)
	return wire, rec, err
}

// openResp checks a Resp against one pending Init.
func openResp(psk []byte, p *pendingInit, frame []byte) (*recState, bool) {
	if len(frame) < hsHead+hsPayload+tagLen {
		return nil, false
	}
	nonce := frame[:hsNonce]
	if subtle.ConstantTimeCompare(frame[hsNonce:hsNonce+gateLen], gate(psk, nonce, "dvx/2/gate-r")) != 1 {
		return nil, false
	}
	mask := hk(psk, nonce, "dvx/2/mask-r", ephLen)
	ephR := make([]byte, ephLen)
	for i := 0; i < ephLen; i++ {
		ephR[i] = frame[hsNonce+gateLen+i] ^ mask[i]
	}
	ee, err := x25519(p.eph.Bytes(), ephR)
	if err != nil {
		return nil, false
	}
	hi := sha256.Sum256(p.wire)
	secret := cat(psk, p.es, ee)
	k2 := hk(secret, cat(hi[:], nonce, ephR), "dvx/2/resp", 32)
	pt, err := openOnce(k2, frame[hsHead:], frame[:hsHead])
	if err != nil {
		return nil, false
	}
	sid, ts, ok := parseHSPayload(pt)
	if !ok || sid != p.sid || !fresh(ts) {
		return nil, false
	}
	rec, err := newRecState(p.sid, secret, p.wire, frame, true)
	if err != nil {
		return nil, false
	}
	return rec, true
}

// ---------------------------------------------------------------- records

// recState protects and opens records for one session.
type recState struct {
	sid      [sidLen]byte
	sendAEAD cipher.AEAD
	recvAEAD cipher.AEAD
	sendHP   []byte
	recvHP   []byte
	sendSeq  atomic.Uint64
	mu       sync.Mutex
	win      replayWindow
}

func newRecState(sid [sidLen]byte, secret, initWire, respWire []byte, initiator bool) (*recState, error) {
	th := sha256.Sum256(cat(initWire, respWire))
	km := hk(secret, th[:], "dvx/2/master", 128)
	i2r, r2i, hpI2R, hpR2I := km[0:32], km[32:64], km[64:96], km[96:128]
	r := &recState{sid: sid}
	var err error
	if initiator {
		r.sendAEAD, err = chacha20poly1305.New(i2r)
		if err == nil {
			r.recvAEAD, err = chacha20poly1305.New(r2i)
		}
		r.sendHP, r.recvHP = hpI2R, hpR2I
	} else {
		r.sendAEAD, err = chacha20poly1305.New(r2i)
		if err == nil {
			r.recvAEAD, err = chacha20poly1305.New(i2r)
		}
		r.sendHP, r.recvHP = hpR2I, hpI2R
	}
	return r, err
}

func recNonce(seq uint64) []byte {
	n := make([]byte, chacha20poly1305.NonceSize)
	binary.BigEndian.PutUint64(n[4:], seq)
	return n
}

// seal turns one inner frame into a wire record.
func (r *recState) seal(inner []byte) []byte {
	seq := r.sendSeq.Add(1) - 1
	out := make([]byte, hdrLen, hdrLen+len(inner)+tagLen)
	copy(out, r.sid[:])
	binary.BigEndian.PutUint64(out[sidLen:hdrLen], seq)
	out = r.sendAEAD.Seal(out, recNonce(seq), inner, out[:hdrLen])
	hpApply(out[:hdrLen], out[hdrLen:], r.sendHP)
	return out
}

// open checks and decrypts one wire record. Anything that does not open is
// errSilent (never answered).
func (r *recState) open(frame []byte) ([]byte, error) {
	if len(frame) < hdrLen+tagLen {
		return nil, errSilent
	}
	var hdr [hdrLen]byte
	copy(hdr[:], frame[:hdrLen])
	hpApply(hdr[:], frame[hdrLen:], r.recvHP)
	if subtle.ConstantTimeCompare(hdr[:sidLen], r.sid[:]) != 1 {
		return nil, errSilent
	}
	seq := binary.BigEndian.Uint64(hdr[sidLen:])
	pt, err := r.recvAEAD.Open(nil, recNonce(seq), frame[hdrLen:], hdr[:])
	if err != nil {
		return nil, errSilent
	}
	r.mu.Lock()
	ok := r.win.check(seq)
	r.mu.Unlock()
	if !ok {
		return nil, errReplay
	}
	return pt, nil
}

// hpApply masks or unmasks a header from a ciphertext sample (QUIC-style
// header protection); XOR is its own inverse.
func hpApply(hdr, ct, key []byte) {
	if len(ct) < 16 {
		return
	}
	var nonce [12]byte
	copy(nonce[:], ct[4:16])
	c, err := chacha20.NewUnauthenticatedCipher(key, nonce[:])
	if err != nil {
		return
	}
	c.SetCounter(binary.LittleEndian.Uint32(ct[0:4]))
	var ks [hdrLen]byte
	c.XORKeyStream(ks[:], ks[:])
	for i := range hdr {
		hdr[i] ^= ks[i]
	}
}

// replayWindow accepts each sequence number once within a sliding window.
type replayWindow struct {
	top  uint64
	init bool
	bits [replayWin / 64]uint64
}

func (w *replayWindow) check(seq uint64) bool {
	if !w.init {
		w.init = true
		w.top = seq
		w.set(seq)
		return true
	}
	if seq > w.top {
		d := seq - w.top
		if d >= replayWin {
			w.bits = [replayWin / 64]uint64{}
		} else {
			for i := w.top + 1; i < seq; i++ {
				w.clear(i)
			}
		}
		w.top = seq
		w.set(seq)
		return true
	}
	if w.top-seq >= replayWin {
		return false
	}
	if w.has(seq) {
		return false
	}
	w.set(seq)
	return true
}

func (w *replayWindow) set(s uint64)      { w.bits[(s/64)%(replayWin/64)] |= 1 << (s % 64) }
func (w *replayWindow) clear(s uint64)    { w.bits[(s/64)%(replayWin/64)] &^= 1 << (s % 64) }
func (w *replayWindow) has(s uint64) bool { return w.bits[(s/64)%(replayWin/64)]&(1<<(s%64)) != 0 }

// macEqual is a constant-time compare for short tags.
func macEqual(a, b []byte) bool { return hmac.Equal(a, b) }
