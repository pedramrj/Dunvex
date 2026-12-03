// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package dvx

import (
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"math/big"
	mrand "math/rand/v2"
	"sync"
	"time"
)

// KeyPair is a static X25519 key pair.
type KeyPair struct {
	Priv [32]byte
	Pub  [32]byte
}

// GenerateKey makes a fresh static key pair.
func GenerateKey() (KeyPair, error) {
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return KeyPair{}, err
	}
	var kp KeyPair
	copy(kp.Priv[:], k.Bytes())
	copy(kp.Pub[:], k.PublicKey().Bytes())
	return kp, nil
}

// PubFromPriv derives the public half of a private key.
func PubFromPriv(priv [32]byte) ([32]byte, error) {
	k, err := ecdh.X25519().NewPrivateKey(priv[:])
	if err != nil {
		return [32]byte{}, err
	}
	var pub [32]byte
	copy(pub[:], k.PublicKey().Bytes())
	return pub, nil
}

// ParseKey decodes a base64 (standard or URL, padded or not) 32-byte key.
func ParseKey(s string) ([32]byte, error) {
	var out [32]byte
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(s); err == nil && len(b) == 32 {
			copy(out[:], b)
			return out, nil
		}
	}
	return out, errors.New("dvx: a key must be 32 bytes in base64")
}

// EncodeKey is the base64 form ParseKey reads.
func EncodeKey(k [32]byte) string { return base64.StdEncoding.EncodeToString(k[:]) }

// NewPSK returns a fresh 32-byte pre-shared key.
func NewPSK() []byte {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return b
}

func x25519(priv []byte, pub []byte) ([]byte, error) {
	k, err := ecdh.X25519().NewPrivateKey(priv)
	if err != nil {
		return nil, err
	}
	p, err := ecdh.X25519().NewPublicKey(pub)
	if err != nil {
		return nil, err
	}
	return k.ECDH(p)
}

func hk(secret, salt []byte, info string, n int) []byte {
	b, err := hkdf.Key(sha256.New, secret, salt, info, n)
	if err != nil {
		panic("dvx: hkdf: " + err.Error()) // only fails for absurd lengths
	}
	return b
}

func cat(parts ...[]byte) []byte {
	n := 0
	for _, p := range parts {
		n += len(p)
	}
	out := make([]byte, 0, n)
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func randFill(b []byte) { _, _ = rand.Read(b) }

func randInt(n int) int {
	if n <= 1 {
		return 0
	}
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		return mrand.IntN(n)
	}
	return int(v.Int64())
}

// ---------------------------------------------------------------- per-install parameters

// params are the values that would otherwise be identical on every Dunvex
// install (the Bridge's six padding sizes, its exact one-second probe). They
// are derived from the PSK, so both ends agree and no two installs match.
type params struct {
	pads      []int         // ascending inner-frame sizes; the last is the full frame (never padded)
	probeBase time.Duration // mean active probe interval, 0.7–1.3 s
	hsPadMin  int           // handshake padding range
	hsPadMax  int
}

func deriveParams(psk []byte, maxInner int) params {
	b := hk(psk, nil, "dvx/2/params", 32)
	ranges := [][2]int{{40, 96}, {104, 200}, {216, 400}, {420, 720}, {760, 1150}}
	var pads []int
	for i, r := range ranges {
		v := r[0] + int(b[i])%(r[1]-r[0])
		if v < maxInner {
			pads = append(pads, v)
		}
	}
	pads = append(pads, maxInner)
	base := 700 + (int(b[8])<<8|int(b[9]))%600
	pmin := 16 + int(b[10])%48
	return params{
		pads:      pads,
		probeBase: time.Duration(base) * time.Millisecond,
		hsPadMin:  pmin,
		hsPadMax:  pmin + 120 + int(b[11])%160,
	}
}

// padTo is the inner size a frame of n bytes is padded to.
func (p params) padTo(n int) int {
	for _, s := range p.pads {
		if n <= s {
			return s
		}
	}
	return n
}

// ---------------------------------------------------------------- budgets

const (
	budgetSlots = 24
	// DefaultBudgetWindow is how far back a budget counts (four days, the
	// window in which REALITY IPs were burnt at ~50 GB).
	DefaultBudgetWindow = 96 * time.Hour
	// DefaultBudgetLimit is Velox's default per-IP budget: 40 GB per window,
	// under the ~50 GB that burnt IPs in net4people #628.
	DefaultBudgetLimit = int64(40) << 30
)

// Budget counts bytes over a sliding window of 24 slots. Its method set
// mirrors the relay's own budget type. All methods are safe on a nil Budget.
type Budget struct {
	Key   string
	limit int64
	slot  time.Duration
	mu    sync.Mutex
	slots [budgetSlots]int64
	idx   int
	start time.Time
	total int64
	now   func() time.Time
}

// NewBudget makes a budget of limit bytes over window (0 = DefaultBudgetWindow).
func NewBudget(key string, limit int64, window time.Duration) *Budget {
	if window <= 0 {
		window = DefaultBudgetWindow
	}
	return &Budget{Key: key, limit: limit, slot: window / budgetSlots, now: time.Now}
}

func (b *Budget) roll() {
	now := b.now()
	if b.start.IsZero() {
		b.start = now
		return
	}
	for now.Sub(b.start) >= b.slot {
		b.start = b.start.Add(b.slot)
		b.idx = (b.idx + 1) % budgetSlots
		b.total -= b.slots[b.idx]
		b.slots[b.idx] = 0
		if now.Sub(b.start) > b.slot*budgetSlots { // long idle: jump
			b.slots = [budgetSlots]int64{}
			b.total = 0
			b.start = now
		}
	}
}

// Add records n bytes.
func (b *Budget) Add(n int) {
	if b == nil || n <= 0 {
		return
	}
	b.mu.Lock()
	b.roll()
	b.slots[b.idx] += int64(n)
	b.total += int64(n)
	b.mu.Unlock()
}

// Used is the bytes counted in the window.
func (b *Budget) Used() int64 {
	if b == nil {
		return 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.roll()
	return b.total
}

// Limit is the budget (0 = unlimited).
func (b *Budget) Limit() int64 {
	if b == nil {
		return 0
	}
	return b.limit
}

// Spent reports whether the window holds the whole budget.
func (b *Budget) Spent() bool {
	if b == nil || b.limit <= 0 {
		return false
	}
	return b.Used() >= b.limit
}

// Budgets hands out one budget per key (per foreign IP).
type Budgets struct {
	limit  int64
	window time.Duration
	mu     sync.Mutex
	m      map[string]*Budget
}

// NewBudgets makes a set of budgets with the same limit and window.
func NewBudgets(limit int64, window time.Duration) *Budgets {
	return &Budgets{limit: limit, window: window, m: map[string]*Budget{}}
}

// For returns the budget for key, creating it on first use.
func (s *Budgets) For(key string) *Budget {
	s.mu.Lock()
	defer s.mu.Unlock()
	if b, ok := s.m[key]; ok {
		return b
	}
	b := NewBudget(key, s.limit, s.window)
	s.m[key] = b
	return b
}

// wear is how worn a meter is, 0..10 (tenths of the budget used).
func wear(m Meter) int {
	if m == nil {
		return 0
	}
	l := m.Limit()
	if l <= 0 {
		return 0
	}
	w := int(m.Used() * 10 / l)
	if w > 10 {
		w = 10
	}
	return w
}
