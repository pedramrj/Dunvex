// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package dvx

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"io"
	"net"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// ---------------------------------------------------------------- helpers

type link struct {
	a2b, b2a MemOpts
	ini, res CarrierOpt // scheduling options (Carrier is filled in)
}

type rig struct {
	l   *Listener
	c   *Conn
	ini []*MemCarrier
	res []*MemCarrier
}

func keys(t *testing.T) ([]byte, KeyPair) {
	t.Helper()
	kp, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	return NewPSK(), kp
}

// newRig starts a responder and dials it over one in-memory link per spec.
func newRig(t *testing.T, links []link, tweak func(ini, res *Config)) *rig {
	t.Helper()
	psk, kp := keys(t)
	r := &rig{}
	ini := Config{PSK: psk, ServerPub: kp.Pub}
	res := Config{PSK: psk, Static: kp}
	for i, sp := range links {
		a, b := MemPair("mem"+string(rune('0'+i)), sp.a2b, sp.b2a)
		r.ini, r.res = append(r.ini, a), append(r.res, b)
		io, ro := sp.ini, sp.res
		io.Carrier, ro.Carrier = a, b
		ini.Carriers = append(ini.Carriers, io)
		res.Carriers = append(res.Carriers, ro)
	}
	if tweak != nil {
		tweak(&ini, &res)
	}
	l, err := Listen(res)
	if err != nil {
		t.Fatal(err)
	}
	r.l = l
	t.Cleanup(func() { l.Close() })
	startEcho(l)
	c, err := Dial(ini, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	r.c = c
	t.Cleanup(func() { c.Close() })
	return r
}

func startEcho(l *Listener) {
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				io.Copy(c, c)
			}()
		}
	}()
}

// echo writes n random bytes and reads them back.
func echo(t *testing.T, c net.Conn, n int, timeout time.Duration) time.Duration {
	t.Helper()
	data := make([]byte, n)
	rand.Read(data)
	start := time.Now()
	errc := make(chan error, 1)
	go func() {
		_, err := c.Write(data)
		errc <- err
	}()
	got := make([]byte, n)
	c.SetReadDeadline(time.Now().Add(timeout))
	defer c.SetReadDeadline(time.Time{})
	if k, err := io.ReadFull(c, got); err != nil {
		t.Fatalf("echo: read %d of %d bytes: %v", k, n, err)
	}
	if err := <-errc; err != nil {
		t.Fatalf("echo: write: %v", err)
	}
	if !bytes.Equal(data, got) {
		t.Fatal("echo: data differs")
	}
	return time.Since(start)
}

// sink accepts one stream, counts n bytes and answers with one byte.
func startSink(l *Listener, n int) {
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		buf := make([]byte, 64<<10)
		got := 0
		for got < n {
			k, err := c.Read(buf)
			if err != nil {
				return
			}
			got += k
		}
		c.Write([]byte{1})
		io.Copy(io.Discard, c)
	}()
}

// push sends n bytes one way and waits for the sink's byte; returns the rate.
func push(t *testing.T, c net.Conn, n int, timeout time.Duration) float64 {
	t.Helper()
	start := time.Now()
	go func() {
		buf := make([]byte, 32<<10)
		for sent := 0; sent < n; sent += len(buf) {
			if _, err := c.Write(buf); err != nil {
				return
			}
		}
	}()
	c.SetReadDeadline(time.Now().Add(timeout))
	var one [1]byte
	if _, err := io.ReadFull(c, one[:]); err != nil {
		t.Fatalf("push: %v", err)
	}
	return float64(n) / time.Since(start).Seconds()
}

// spy is a carrier that records what it sends.
type spy struct {
	mu   sync.Mutex
	sent [][]byte
	recv func([]byte, any)
}

func (s *spy) Name() string { return "spy" }
func (s *spy) Send(f []byte) error {
	s.mu.Lock()
	s.sent = append(s.sent, append([]byte(nil), f...))
	s.mu.Unlock()
	return nil
}
func (s *spy) Start(r func([]byte, any)) error { s.recv = r; return nil }
func (s *spy) SetPeer(any)                     {}
func (s *spy) Up() bool                        { return true }
func (s *spy) Close() error                    { return nil }
func (s *spy) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.sent)
}

// ---------------------------------------------------------------- handshake

func TestEchoOverOneLink(t *testing.T) {
	r := newRig(t, []link{{a2b: MemOpts{Delay: 10 * time.Millisecond}, b2a: MemOpts{Delay: 10 * time.Millisecond}}}, nil)
	echo(t, r.c, 256<<10, 10*time.Second)
	st := r.l.Stats()
	if !st.Established || st.Sessions != 1 {
		t.Fatalf("responder stats: %+v", st)
	}
}

func TestReplayedInitGetsSilence(t *testing.T) {
	psk, kp := keys(t)
	sp := &spy{}
	tr := newTransport(Responder, Config{PSK: psk, Static: kp, Carriers: []CarrierOpt{{Carrier: sp}}})
	tr.cfg.fill()
	if err := tr.start(); err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	var sid [sidLen]byte
	randFill(sid[:])
	p, err := makeInit(psk, kp.Pub, sid, tr.pr)
	if err != nil {
		t.Fatal(err)
	}
	tr.feed(0, p.wire, "a")
	if sp.count() != 1 {
		t.Fatalf("first Init: %d replies, want 1", sp.count())
	}
	if _, ok := openResp(psk, p, sp.sent[0]); !ok {
		t.Fatal("the Resp does not open for the Init it answers")
	}
	for i := 0; i < 5; i++ {
		tr.feed(0, p.wire, "a")
		tr.feed(0, p.wire, "another source")
	}
	if sp.count() != 1 {
		t.Fatalf("replayed Init answered: %d replies", sp.count())
	}
	// Junk and truncated or bit-flipped Inits: silence too.
	junk := make([]byte, len(p.wire))
	rand.Read(junk)
	tr.feed(0, junk, "a")
	flip := append([]byte(nil), p.wire...)
	flip[len(flip)-1] ^= 1
	tr.feed(0, flip, "a")
	tr.feed(0, p.wire[:40], "a")
	if sp.count() != 1 {
		t.Fatalf("junk answered: %d replies", sp.count())
	}
}

func TestWrongKeysGetSilence(t *testing.T) {
	psk, kp := keys(t)
	other, _ := GenerateKey()
	for _, tc := range []struct {
		name string
		psk  []byte
		pub  [32]byte
	}{
		{"wrong psk", NewPSK(), kp.Pub},
		{"wrong server key", psk, other.Pub},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sp := &spy{}
			tr := newTransport(Responder, Config{PSK: psk, Static: kp, Carriers: []CarrierOpt{{Carrier: sp}}})
			tr.cfg.fill()
			tr.start()
			defer tr.Close()
			var sid [sidLen]byte
			for i := 0; i < 20; i++ {
				p, err := makeInit(tc.psk, tc.pub, sid, tr.pr)
				if err != nil {
					t.Fatal(err)
				}
				tr.feed(0, p.wire, "a")
			}
			if n := sp.count(); n != 0 {
				t.Fatalf("%d replies to Inits with wrong keys", n)
			}
		})
	}
}

func TestDialWithWrongPSKTimesOut(t *testing.T) {
	psk, kp := keys(t)
	a, b := MemPair("m", MemOpts{}, MemOpts{})
	l, err := Listen(Config{PSK: psk, Static: kp, Carriers: []CarrierOpt{{Carrier: b}}})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	_, err = Dial(Config{PSK: NewPSK(), ServerPub: kp.Pub, Carriers: []CarrierOpt{{Carrier: a}}}, 1500*time.Millisecond)
	if err == nil {
		t.Fatal("dial with a wrong PSK succeeded")
	}
	if sent, _, _ := b.Counters(); sent != 0 {
		t.Fatalf("responder sent %d frames to a stranger", sent)
	}
}

func TestClockSkew(t *testing.T) {
	psk, kp := keys(t)
	pr := deriveParams(psk, 1285)
	var sid [sidLen]byte
	defer func() { clock = time.Now }()
	for _, tc := range []struct {
		skew time.Duration
		ok   bool
	}{
		{0, true}, {90 * time.Second, true}, {-90 * time.Second, true},
		{3 * time.Minute, false}, {-3 * time.Minute, false},
	} {
		clock = func() time.Time { return time.Now().Add(tc.skew) }
		p, err := makeInit(psk, kp.Pub, sid, pr)
		if err != nil {
			t.Fatal(err)
		}
		clock = time.Now
		if _, ok := parseInit(psk, kp, p.wire); ok != tc.ok {
			t.Errorf("skew %v: accepted=%v, want %v", tc.skew, ok, tc.ok)
		}
	}
}

// Every byte of an Init must look random: the masks hide the X25519 key's
// always-clear top bit, the gate is an HKDF tag, the rest is AEAD output.
func TestInitBytesAreUniform(t *testing.T) {
	psk, kp := keys(t)
	pr := deriveParams(psk, 1285)
	var sid [sidLen]byte
	const n = 3000
	topBit := 0
	var hist [256]int
	total := 0
	for i := 0; i < n; i++ {
		p, err := makeInit(psk, kp.Pub, sid, pr)
		if err != nil {
			t.Fatal(err)
		}
		if p.wire[hsNonce+gateLen+31]&0x80 != 0 {
			topBit++
		}
		for _, b := range p.wire[:hsHead+hsPayload] {
			hist[b]++
			total++
		}
	}
	if f := float64(topBit) / n; f < 0.45 || f > 0.55 {
		t.Errorf("the masked key's top bit is set in %.1f%% of Inits (want ~50%%)", f*100)
	}
	exp := float64(total) / 256
	chi := 0.0
	for _, c := range hist {
		d := float64(c) - exp
		chi += d * d / exp
	}
	// 255 degrees of freedom: p=0.001 critical value ≈ 330.
	if chi > 330 {
		t.Errorf("Init bytes are not uniform: chi² = %.0f", chi)
	}
}

// ---------------------------------------------------------------- records

func recPair(t *testing.T) (ini, res *recState) {
	t.Helper()
	psk, kp := keys(t)
	pr := deriveParams(psk, 1285)
	var sid [sidLen]byte
	randFill(sid[:])
	p, err := makeInit(psk, kp.Pub, sid, pr)
	if err != nil {
		t.Fatal(err)
	}
	ai, ok := parseInit(psk, kp, p.wire)
	if !ok {
		t.Fatal("Init rejected")
	}
	wire, res, err := makeResp(psk, ai, pr)
	if err != nil {
		t.Fatal(err)
	}
	ini, ok = openResp(psk, p, wire)
	if !ok {
		t.Fatal("Resp rejected")
	}
	return ini, res
}

func TestRecords(t *testing.T) {
	ini, res := recPair(t)
	msg := []byte("hello over dvx")
	f := ini.seal(msg)
	got, err := res.open(f)
	if err != nil || !bytes.Equal(got, msg) {
		t.Fatalf("open: %q %v", got, err)
	}
	if _, err := res.open(f); err != errReplay {
		t.Fatalf("replayed record: %v, want errReplay", err)
	}
	if _, err := ini.open(ini.seal(msg)); err == nil {
		t.Fatal("a record opened in the direction it was sent (keys are not per-direction)")
	}
	g := ini.seal(msg)
	g[len(g)-1] ^= 1
	if _, err := res.open(g); err != errSilent {
		t.Fatalf("tampered record: %v", err)
	}
	h := ini.seal(msg)
	h[3] ^= 0x10 // the protected header
	if _, err := res.open(h); err == nil {
		t.Fatal("record with a damaged header opened")
	}
	// Two records of the same plaintext share no bytes in place.
	a, b := ini.seal(msg), ini.seal(msg)
	same := 0
	for i := range a {
		if a[i] == b[i] {
			same++
		}
	}
	if same > len(a)/8 {
		t.Fatalf("%d of %d bytes equal between two records of one plaintext", same, len(a))
	}
}

func TestReplayWindow(t *testing.T) {
	var w replayWindow
	for _, s := range []uint64{5, 7, 6, 100, 99, 50} {
		if !w.check(s) {
			t.Fatalf("seq %d rejected", s)
		}
	}
	for _, s := range []uint64{5, 7, 100, 50} {
		if w.check(s) {
			t.Fatalf("seq %d accepted twice", s)
		}
	}
	if !w.check(100 + replayWin) {
		t.Fatal("far-ahead seq rejected")
	}
	if w.check(100) {
		t.Fatal("seq beyond the window accepted")
	}
}

// ---------------------------------------------------------------- params

func TestParamsDifferPerInstall(t *testing.T) {
	a := deriveParams(NewPSK(), 1285)
	b := deriveParams(NewPSK(), 1285)
	if a.pads[len(a.pads)-1] != 1285 {
		t.Fatalf("top pad %d", a.pads[len(a.pads)-1])
	}
	for i := 1; i < len(a.pads); i++ {
		if a.pads[i] <= a.pads[i-1] {
			t.Fatalf("pads not ascending: %v", a.pads)
		}
	}
	if a.probeBase < 700*time.Millisecond || a.probeBase >= 1300*time.Millisecond {
		t.Fatalf("probe base %v", a.probeBase)
	}
	same := true
	for i := range a.pads {
		if a.pads[i] != b.pads[i] {
			same = false
		}
	}
	if same && a.probeBase == b.probeBase {
		t.Fatal("two installs got identical parameters")
	}
}

// ---------------------------------------------------------------- reorder and FEC

func TestReorderBuffer(t *testing.T) {
	var out []uint32
	r := newReorder(50*time.Millisecond, func(p []byte) { out = append(out, binary.BigEndian.Uint32(p)) })
	pl := func(n uint32) []byte { b := make([]byte, 4); binary.BigEndian.PutUint32(b, n); return b }
	now := time.Now()
	for _, s := range []uint32{0, 2, 3, 1, 4} {
		r.push(s, pl(s), now)
	}
	want := []uint32{0, 1, 2, 3, 4}
	if len(out) != 5 {
		t.Fatalf("got %v, want %v", out, want)
	}
	for i := range want {
		if out[i] != want[i] {
			t.Fatalf("got %v, want %v", out, want)
		}
	}
	// A real loss: 6 never comes; 7 is released once the wait passes.
	r.push(5, pl(5), now)
	r.push(7, pl(7), now)
	if len(out) != 6 {
		t.Fatalf("7 released before the wait: %v", out)
	}
	r.tick(now.Add(200 * time.Millisecond))
	if out[len(out)-1] != 7 {
		t.Fatalf("7 not released after the wait: %v", out)
	}
	if _, sk, _ := r.stats(); sk != 1 {
		t.Fatalf("skipped %d gaps, want 1", sk)
	}
}

// TestPushWakesReorderWhenBufferNonEmpty guards the reorder wakeup against a lost
// signal. push must post a gapCh wakeup whenever it leaves the reorder buffer
// non-empty, not only on the empty->non-empty edge: the reorder loop drains the
// buffer and then parks on gapCh, so a frame buffered just as it parks is stranded
// unless that push also wakes it. Missing this froze a stream for the whole
// deadline when a carrier had just been blocked -- its dropped frames leave a real
// gap that only the reorder loop's tick can skip, and every dvx frame has its own
// sequence (a kcp retransmit gets a new one), so the gap never fills on its own.
// It bit only with real parallelism between the receive and reorder goroutines.
func TestPushWakesReorderWhenBufferNonEmpty(t *testing.T) {
	s := &sess{ro: newReorder(50*time.Millisecond, func([]byte) {}), gapCh: make(chan struct{}, 1)}
	pl := func(n uint32) []byte { b := make([]byte, 4); binary.BigEndian.PutUint32(b, n); return b }
	now := time.Now()
	pending := func() bool {
		select {
		case <-s.gapCh:
			return true
		default:
			return false
		}
	}
	// An in-order frame leaves the buffer empty: no wakeup is needed or wanted.
	s.push(0, pl(0), now)
	if pending() {
		t.Fatal("push woke the reorder loop for an in-order frame")
	}
	// A gap buffers a frame: the reorder loop must be woken to tick it out.
	s.push(2, pl(2), now)
	if !pending() {
		t.Fatal("push did not wake the reorder loop for the first buffered frame")
	}
	// Model the reorder loop having taken that wakeup but not yet drained the
	// buffer: frame 2 is still held.
	if len(s.ro.buf) == 0 {
		t.Fatal("precondition: frame 2 should still be buffered")
	}
	// A further out-of-order frame keeps the buffer non-empty. If this push does
	// not post a wakeup, a reorder loop that empties and parks right here never
	// comes back for the held frames -- the stall this guards against.
	s.push(3, pl(3), now)
	if !pending() {
		t.Fatal("push left the reorder buffer non-empty without waking the reorder loop (lost wakeup)")
	}
}

func TestFECRebuildsLostFrames(t *testing.T) {
	var e fecEnc
	now := time.Now()
	payloads := make([][]byte, fecK)
	var parity [][]byte
	for i := range payloads {
		payloads[i] = make([]byte, 100+i*37)
		rand.Read(payloads[i])
		if e.add(uint32(1000+i), payloads[i], fecK, now) {
			parity = e.finish(3)
		}
	}
	if len(parity) != 3 {
		t.Fatalf("%d parity frames, want 3", len(parity))
	}
	d := newFecDec()
	d.active = now
	lost := map[int]bool{2: true, 5: true, 9: true}
	var got []recovered
	for i, p := range payloads {
		if !lost[i] {
			got = append(got, d.onData(uint32(1000+i), p, now)...)
		}
	}
	for _, f := range parity {
		g0 := binary.BigEndian.Uint32(f[2:6])
		k, m, j := int(f[6]), int(f[7]), int(f[8])
		sl := int(binary.BigEndian.Uint16(f[9:11]))
		got = append(got, d.onParity(g0, k, m, j, f[parityHdr:parityHdr+sl], now)...)
	}
	if len(got) != 3 {
		t.Fatalf("rebuilt %d frames, want 3", len(got))
	}
	for _, r := range got {
		i := int(r.dseq - 1000)
		if !lost[i] || !bytes.Equal(r.payload, payloads[i]) {
			t.Fatalf("frame %d rebuilt wrong", i)
		}
	}
}

func TestParityFor(t *testing.T) {
	for _, tc := range []struct {
		loss float64
		m    int
	}{{0, 0}, {0.004, 0}, {0.01, 1}, {0.05, 1}, {0.06, 2}, {0.12, 3}, {0.5, 4}} {
		if groupK(tc.loss) != fecK && tc.loss >= fecLowLoss {
			t.Fatalf("group size %d at loss %.3f", groupK(tc.loss), tc.loss)
		}
		if m := parityFor(fecK, tc.loss); m != tc.m {
			t.Errorf("loss %.3f: %d parity, want %d", tc.loss, m, tc.m)
		}
	}
}

// ---------------------------------------------------------------- budgets

func TestBudgetSlidingWindow(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	b := NewBudget("x", 1000, 24*time.Hour)
	b.now = func() time.Time { return now }
	b.Add(600)
	now = now.Add(12 * time.Hour)
	b.Add(500)
	if !b.Spent() || b.Used() != 1100 {
		t.Fatalf("used %d spent %v", b.Used(), b.Spent())
	}
	now = now.Add(13 * time.Hour) // the first 600 leave the window
	if b.Used() != 500 || b.Spent() {
		t.Fatalf("after the window: used %d spent %v", b.Used(), b.Spent())
	}
	if wear(b) != 5 {
		t.Fatalf("wear %d, want 5", wear(b))
	}
	var nb *Budget
	nb.Add(5)
	if nb.Spent() || nb.Used() != 0 || wear(nb) != 0 {
		t.Fatal("nil budget misbehaves")
	}
}

// ---------------------------------------------------------------- end to end

func TestBondingBeatsOneLink(t *testing.T) {
	const rate = 1_500_000
	const n = 6 << 20
	opt := MemOpts{Delay: 20 * time.Millisecond, RateBps: rate}
	psk, kp := keys(t)

	// measure pushes n bytes over `carriers` identical links and returns the
	// throughput and the session's carrier stats. Both ends are torn down before
	// it returns, so the one-link and bonded runs never overlap.
	measure := func(name string, carriers int) (float64, Stats) {
		var ic, rc []CarrierOpt
		for i := 0; i < carriers; i++ {
			a, b := MemPair(name+string(rune('0'+i)), opt, opt)
			ic = append(ic, CarrierOpt{Carrier: a})
			rc = append(rc, CarrierOpt{Carrier: b})
		}
		l, err := Listen(Config{PSK: psk, Static: kp, Carriers: rc})
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		startSink(l, n)
		c, err := Dial(Config{PSK: psk, ServerPub: kp.Pub, Carriers: ic}, 5*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		return push(t, c, n, 30*time.Second), c.Stats()
	}

	// The bar is relative to a one-link run measured on this same machine, not a
	// fixed MB/s: a busy shared runner (or the -race job) that can't reach the
	// nominal rate drags the one-link run down the same way, so the ratio holds
	// and bonding still has to clear it. A fixed bar was unreachable once the
	// aggregate went CPU-bound on a 2-vCPU box. Both carriers must also pull a
	// real share — bonding, not one link doing the work.
	single, _ := measure("one", 1)
	bonded, st := measure("bond", 2)
	want := single * 1.1
	t.Logf("one link %.2f MB/s, bonded %.2f MB/s (need >= %.2f) over two %.1f MB/s links; carriers %+v",
		single/1e6, bonded/1e6, want/1e6, float64(rate)/1e6, st.Carriers)
	// Aggregating two carriers past one needs real parallelism. At GOMAXPROCS=1
	// a single core runs both ends plus the in-memory link model, whose pacing
	// loop and delivery heap take the majority of the core (~half of one-core
	// CPU in a profile), so bonded reassembly can land under one clean link even
	// when the transport is healthy — the inversion is the test's link model,
	// not a dvx ceiling. CI runs with >= 2 procs, where the claim is real. The
	// per-carrier load-share check below stays unconditional, so a scheduler bug
	// that parks a carrier is still caught at -cpu 1.
	if runtime.GOMAXPROCS(0) >= 2 && bonded < want {
		t.Fatalf("bonded %.2f MB/s is below 1.1x the one-link baseline (%.2f MB/s), need >= %.2f",
			bonded/1e6, single/1e6, want/1e6)
	}
	for _, cs := range st.Carriers {
		if cs.SentB < n/5 {
			t.Errorf("carrier %s carried only %d bytes", cs.Name, cs.SentB)
		}
	}
}

// TestStarvedProbesBackOffAfterWindow checks that a total blackout does not keep
// every carrier on the fast failover re-probe cadence forever. Once no carrier
// can send, the fast 250-500 ms cadence lasts only starveFastFor; past it the
// probe interval returns to the normal, per-install-randomised one. Without that
// bound a long outage would burn per-address budget and battery and give every
// install the same tight cadence, for no gain once failover has had its chance.
func TestStarvedProbesBackOffAfterWindow(t *testing.T) {
	kp, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	// A PSK whose derived probe base sits near the top of the 0.7-1.3 s range, so
	// the normal interval (>= base/2 >= 625 ms) is clearly slower than the fast
	// 0.25-0.5 s cadence and the rate check below does not flake.
	var psk []byte
	for {
		psk = NewPSK()
		if deriveParams(psk, 1285).probeBase >= 1250*time.Millisecond {
			break
		}
	}
	// Shrink the fast spell so the test does not run for 30 s. Set it per session
	// via Config (below), not on any package state, so nothing is mutated while
	// the probe loops run -- the test is race-free under -race.
	const fastSpell = 1 * time.Second

	opt := MemOpts{Delay: 10 * time.Millisecond}
	var ac []*MemCarrier
	var ic, rc []CarrierOpt
	for i := 0; i < 2; i++ {
		a, b := MemPair("starve"+string(rune('0'+i)), opt, opt)
		ac = append(ac, a)
		ic = append(ic, CarrierOpt{Carrier: a})
		rc = append(rc, CarrierOpt{Carrier: b})
	}
	l, err := Listen(Config{PSK: psk, Static: kp, Carriers: rc, starveFastFor: fastSpell})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	c, err := Dial(Config{PSK: psk, ServerPub: kp.Pub, Carriers: ic, starveFastFor: fastSpell}, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	// Black out every carrier: frames dropped both ways, carrier still reports up.
	for _, a := range ac {
		a.Block(true)
	}
	// Wait until the client marks both carriers down (probes go unanswered).
	deadline := time.Now().Add(20 * time.Second)
	for {
		st := c.Stats()
		allDown := len(st.Carriers) == 2
		for _, cs := range st.Carriers {
			if !cs.Down {
				allDown = false
			}
		}
		if allDown {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("carriers never went down under a full block: %+v", st.Carriers)
		}
		time.Sleep(100 * time.Millisecond)
	}
	// Let the fast spell (starveFastFor) and the per-carrier fast burst (<= 8
	// probes) pass, so what we measure next is the fallback cadence.
	time.Sleep(5 * time.Second)

	snap := func() []int64 {
		out := make([]int64, len(ac))
		for i, a := range ac {
			s, _, _ := a.Counters()
			out[i] = s
		}
		return out
	}
	before := snap()
	const measure = 4 * time.Second
	time.Sleep(measure)
	after := snap()

	// Over `measure` the fallback interval (>= 625 ms) sends at most ~6 probes;
	// the fast cadence (<= 500 ms) would send >= 8. <= 7 means it backed off.
	// Only an upper bound: a loaded runner can only lower the count, so this
	// cannot flake in the failing direction.
	for i := range ac {
		got := after[i] - before[i]
		t.Logf("carrier %d sent %d probes in %v of blackout (base %v)",
			i, got, measure, deriveParams(psk, 1285).probeBase)
		if got > 7 {
			t.Fatalf("carrier %d is still fast-probing past the window: %d frames in %v (want <= 7, the normal cadence)",
				i, got, measure)
		}
	}
}

func TestCarrierCapIsRespected(t *testing.T) {
	const capB = 1_000_000
	psk, kp := keys(t)
	a, b := MemPair("m", MemOpts{Delay: 5 * time.Millisecond}, MemOpts{Delay: 5 * time.Millisecond})
	l, err := Listen(Config{PSK: psk, Static: kp, Carriers: []CarrierOpt{{Carrier: b}}})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	const n = 2 << 20
	startSink(l, n)
	c, err := Dial(Config{PSK: psk, ServerPub: kp.Pub, Carriers: []CarrierOpt{{Carrier: a, CapBps: capB}}}, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	start := time.Now()
	push(t, c, n, 30*time.Second)
	el := time.Since(start).Seconds()
	wire := float64(c.Stats().Carriers[0].SentB) / el
	t.Logf("wire rate %.2f MB/s under a %.2f MB/s cap", wire/1e6, capB/1e6)
	if wire > capB*1.1 {
		t.Fatalf("wire rate %.2f MB/s exceeds the cap", wire/1e6)
	}
}

func TestFailoverWhenACarrierIsBlocked(t *testing.T) {
	lk := link{a2b: MemOpts{Delay: 15 * time.Millisecond, RateBps: 2_000_000}, b2a: MemOpts{Delay: 15 * time.Millisecond, RateBps: 2_000_000}}
	r := newRig(t, []link{lk, lk}, nil)
	echo(t, r.c, 64<<10, 10*time.Second)
	done := make(chan time.Duration, 1)
	go func() { done <- echo(t, r.c, 2<<20, 30*time.Second) }()
	time.Sleep(300 * time.Millisecond)
	r.ini[0].Block(true) // silently dropped both ways; the carrier still says it is up
	d := <-done
	t.Logf("2 MiB echo with a carrier blocked mid-way: %v; carrier 0 %+v", d, r.c.Stats().Carriers[0])
	// The blocked carrier must end up unusable. Stall detection is timer-driven,
	// and at GOMAXPROCS=1 those timers can fire late, so poll for the state to
	// settle instead of sampling once the transfer returns.
	deadline := time.Now().Add(15 * time.Second)
	for {
		c0 := r.c.Stats().Carriers[0]
		if c0.Down || c0.Stalled {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the blocked carrier is still considered usable: %+v", c0)
		}
		time.Sleep(50 * time.Millisecond)
	}
	echo(t, r.c, 256<<10, 10*time.Second)
}

func TestLossIsRepairedByFEC(t *testing.T) {
	lk := link{a2b: MemOpts{Delay: 30 * time.Millisecond, Loss: 0.05}, b2a: MemOpts{Delay: 30 * time.Millisecond, Loss: 0.05}}
	r := newRig(t, []link{lk}, nil)
	// FEC is adaptive: whether a transfer turns it on comes from a receiver-timed
	// loss estimate that is noisy per run and per direction — either end may be
	// the one that sends parity, and an unlucky estimate can read ~0 across a whole
	// transfer. So run the echo a few times and check the cumulative session
	// stats: across them the link must send parity and rebuild frames it dropped.
	// (The codec itself — grouping, parity count, rebuild — is covered
	// deterministically by TestFECRebuildsLostFrames and TestParityFor.)
	for i := 0; i < 3; i++ {
		echo(t, r.c, 2<<20, 60*time.Second)
	}
	ci, ri := r.c.Stats(), r.l.Stats()
	t.Logf("3x2 MiB echo at 5%% loss: initiator parity %d recovered %d; responder parity %d recovered %d; loss %.1f%%",
		ci.Parity, ci.Recovered, ri.Parity, ri.Recovered, ci.LossPct)
	if ci.Parity+ri.Parity == 0 {
		t.Fatal("no FEC parity sent at 5% loss")
	}
	if ci.Recovered+ri.Recovered == 0 {
		t.Fatal("FEC rebuilt no frame at 5% loss")
	}
}

func TestNoParityWithoutLoss(t *testing.T) {
	// A lossless link should draw essentially no FEC. Exact zero is not a reliable
	// property, though: the receiver-timed loss estimate carries noise that can
	// phantom a few parity frames even with no real loss (the same noise that makes
	// FEC engagement best-effort in TestLossIsRepairedByFEC). So we check it against
	// a measured baseline in the same test — a clean link must draw far less parity
	// than a lossy one. The lossy side echoes a few times because its FEC, being
	// adaptive, engages probabilistically per transfer.
	clean := newRig(t, []link{{a2b: MemOpts{Delay: 10 * time.Millisecond}, b2a: MemOpts{Delay: 10 * time.Millisecond}}}, nil)
	echo(t, clean.c, 1<<20, 30*time.Second)
	cp := clean.c.Stats().Parity + clean.l.Stats().Parity

	// The deadlines below only bound a hang: a 2 MiB echo over a 5% link is slow
	// when the box is starved (GOMAXPROCS=1 under -cpu 1), so give it wide room.
	lossy := newRig(t, []link{{a2b: MemOpts{Delay: 10 * time.Millisecond, Loss: 0.05}, b2a: MemOpts{Delay: 10 * time.Millisecond, Loss: 0.05}}}, nil)
	for i := 0; i < 3; i++ {
		echo(t, lossy.c, 2<<20, 120*time.Second)
	}
	lp := lossy.c.Stats().Parity + lossy.l.Stats().Parity
	t.Logf("FEC parity: clean link %d vs 5%%-loss link %d", cp, lp)
	if cp >= lp {
		t.Fatalf("clean link drew %d parity frames, not below the lossy link's %d", cp, lp)
	}
}

func TestManyInitiatorsOneResponder(t *testing.T) {
	psk, kp := keys(t)
	hub := NewMemHub("hub")
	l, err := Listen(Config{PSK: psk, Static: kp, Carriers: []CarrierOpt{{Carrier: hub}}})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	startEcho(l)
	const n = 4
	var wg sync.WaitGroup
	var fails atomic.Int32
	for i := 0; i < n; i++ {
		cli := hub.Connect(MemOpts{Delay: time.Duration(5+i*7) * time.Millisecond}, MemOpts{Delay: time.Duration(5+i*7) * time.Millisecond})
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, err := Dial(Config{PSK: psk, ServerPub: kp.Pub, Carriers: []CarrierOpt{{Carrier: cli}}}, 10*time.Second)
			if err != nil {
				fails.Add(1)
				return
			}
			defer c.Close()
			echo(t, c, 256<<10, 20*time.Second)
		}()
	}
	wg.Wait()
	if fails.Load() > 0 {
		t.Fatalf("%d initiators could not dial", fails.Load())
	}
	if s := l.Stats().Sessions; s != n {
		t.Fatalf("responder holds %d sessions, want %d", s, n)
	}
}

func TestSessionSurvivesCarrierChange(t *testing.T) {
	lk := link{a2b: MemOpts{Delay: 10 * time.Millisecond}, b2a: MemOpts{Delay: 10 * time.Millisecond}}
	r := newRig(t, []link{lk, lk}, nil)
	r.ini[1].Block(true)
	echo(t, r.c, 128<<10, 10*time.Second)
	r.ini[1].Block(false)
	r.ini[0].Block(true)
	echo(t, r.c, 512<<10, 20*time.Second)
	r.ini[0].Block(false)
	r.ini[1].Block(true)
	echo(t, r.c, 128<<10, 20*time.Second)
}

// The Resp on the fastest carrier is lost (its return path is blocked, as
// abroad→Iran often is); the Init sent on the other carrier still completes the
// handshake and the session works.
func TestHandshakeWithABlockedReturnPath(t *testing.T) {
	fast := link{a2b: MemOpts{Delay: 5 * time.Millisecond}, b2a: MemOpts{Delay: 5 * time.Millisecond, Loss: 1}}
	slow := link{a2b: MemOpts{Delay: 60 * time.Millisecond}, b2a: MemOpts{Delay: 60 * time.Millisecond}}
	r := newRig(t, []link{fast, slow}, nil)
	echo(t, r.c, 256<<10, 20*time.Second)
}

func TestSpentBudgetRests(t *testing.T) {
	lk := link{a2b: MemOpts{Delay: 10 * time.Millisecond}, b2a: MemOpts{Delay: 10 * time.Millisecond}}
	spent := NewBudget("ip1", 1, 0)
	spent.Add(10)
	r := newRig(t, []link{lk, lk}, func(ini, res *Config) {
		ini.Carriers[0].Budget = spent
		ini.Carriers[0].Priority = 5 // preferred, but resting
	})
	echo(t, r.c, 1<<20, 20*time.Second)
	st := r.c.Stats()
	a, b := st.Carriers[0].SentB, st.Carriers[1].SentB
	t.Logf("resting carrier sent %d bytes, the other %d", a, b)
	if !st.Carriers[0].Resting || a*20 > b {
		t.Fatalf("a spent carrier carried data: %d vs %d bytes", a, b)
	}
}

func TestStandbyProbesRarely(t *testing.T) {
	lk := link{a2b: MemOpts{Delay: 5 * time.Millisecond}, b2a: MemOpts{Delay: 5 * time.Millisecond}}
	r := newRig(t, []link{lk}, nil)
	r.c.SetStandby(true)
	r.l.SetStandby(true)
	time.Sleep(200 * time.Millisecond)
	s0, _, _ := r.ini[0].Counters()
	time.Sleep(3 * time.Second)
	s1, _, _ := r.ini[0].Counters()
	if s1-s0 > 2 {
		t.Fatalf("%d frames in 3 s of standby", s1-s0)
	}
	r.c.SetStandby(false)
	echo(t, r.c, 64<<10, 10*time.Second)
}
