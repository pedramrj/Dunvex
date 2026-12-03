// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package dvx

import (
	"encoding/binary"
	"sync"
	"sync/atomic"
	"time"
)

// Inner frame types (inside the AEAD).
const (
	fData   = 0x00 // type ‖ cidx ‖ dseq(4) ‖ len(2) ‖ payload ‖ pad
	fProbe  = 0x01 // type ‖ cidx ‖ prober ‖ id(4) ‖ sent ns(8) ‖ pad
	fPong   = 0x02 // type ‖ cidx ‖ prober ‖ id(4) ‖ sent ns(8) ‖ pad
	fParity = 0x03 // type ‖ cidx ‖ g0(4) ‖ k ‖ m ‖ j ‖ shardlen(2) ‖ shard ‖ pad
	fReport = 0x04 // type ‖ cidx ‖ rseq(2) ‖ rts(4) ‖ n ‖ n × (cidx ‖ frames(4) ‖ bytes(6)) ‖ pad
	fCover  = 0x05 // type ‖ pad
	fCtl    = 0x06 // type ‖ cidx ‖ len(2) ‖ kcp control packet (acks, window) ‖ pad
)

const (
	dataHdr   = 8
	parityHdr = 11
	probeLen  = 15
	reportHdr = 9
	ctlHdr    = 4
	reportEnt = 11
)

// reportEvery is the mean interval of receive reports (randomised ±20%).
const reportEvery = 200 * time.Millisecond

// path is one carrier as seen by one session: its pacer, its delivery-rate
// estimate, and its health.
type path struct {
	idx int

	mu     sync.Mutex
	rate   float64 // pacing rate, bytes/s
	tokens float64
	ptok   float64
	last   time.Time
	capB   float64
	capP   float64

	// delivery-rate estimate (a light BBR): btl is the windowed max of what the
	// peer says arrived; the pacing rate is btl times the gain of the mode.
	mode       int
	btl        float64
	fullBW     float64
	fullCnt    int
	slowCnt    int
	samples    [10]float64
	nsamp      int
	sidx       int
	cycle      int
	loss       float64 // smoothed fraction lost, 0..1
	cruiseLoss float64 // the same, measured only while not probing above the estimate (drives FEC)
	delivered  float64 // last delivery sample, bytes/s
	zeroRounds int

	lastRepFrames uint32
	lastRepBytes  uint64
	lastRepAt     time.Time
	lastRepTS     uint32 // the peer's clock (ms) at its last report
	haveRep       bool
	hist          [64]sentMark // sent counters by time, to line reports up with what was sent
	hidx          int
	lastHistAt    time.Time
	sentInPeriod  float64

	sentFrames atomic.Uint64
	sentBytes  atomic.Uint64

	srtt       atomic.Int64 // ns, 0 = unknown
	rtprop     atomic.Int64 // ns: the smallest round trip in the last 10 s
	rtpropAt   atomic.Int64
	probeID    atomic.Uint32
	probeAt    atomic.Int64
	pongAt     atomic.Int64
	misses     atomic.Int32
	down       atomic.Bool
	stalled    atomic.Bool
	nextProbe  time.Time
	downProbes int // fast probes left since the path went down
}

type sentMark struct {
	t      time.Time
	frames uint64
	bytes  uint64
}

func newPath(idx int, opt CarrierOpt, initRate int64) *path {
	p := &path{idx: idx, mode: modeStartup, btl: float64(initRate) / startupGain, last: time.Now()}
	p.capB = float64(opt.CapBps)
	p.capP = float64(opt.CapPPS)
	p.cycle = randInt(len(gainCycle))
	p.setRate()
	p.tokens = p.burst()
	p.ptok = p.burstP()
	return p
}

func (p *path) burst() float64 {
	b := p.rate * 0.010 // 10 ms worth: coarse OS timers must not starve the path
	if b < 3000 {
		b = 3000
	}
	return b
}

func (p *path) burstP() float64 {
	if p.capP <= 0 {
		return 0
	}
	b := p.capP * 0.010
	if b < 2 {
		b = 2
	}
	return b
}

func (p *path) refill(now time.Time) {
	dt := now.Sub(p.last).Seconds()
	if dt <= 0 {
		return
	}
	p.last = now
	p.tokens += p.rate * dt
	if bmax := p.burst(); p.tokens > bmax {
		p.tokens = bmax
	}
	if p.capP > 0 {
		p.ptok += p.capP * dt
		if bmax := p.burstP(); p.ptok > bmax {
			p.ptok = bmax
		}
	}
}

// availIn is how long until n bytes may go on this path.
func (p *path) availIn(n int, now time.Time) time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.refill(now)
	var w time.Duration
	if p.tokens < float64(n) {
		w = time.Duration((float64(n) - p.tokens) / p.rate * 1e9)
	}
	if p.capP > 0 && p.ptok < 1 {
		if w2 := time.Duration((1 - p.ptok) / p.capP * 1e9); w2 > w {
			w = w2
		}
	}
	return w
}

// consume charges one sent frame to the pacer and the counters.
func (p *path) consume(n int, now time.Time) {
	p.mu.Lock()
	p.refill(now)
	p.tokens -= float64(n)
	if p.capP > 0 {
		p.ptok--
	}
	p.sentInPeriod += float64(n)
	f := p.sentFrames.Add(1)
	b := p.sentBytes.Add(uint64(n))
	if now.Sub(p.lastHistAt) >= 20*time.Millisecond {
		p.hidx = (p.hidx + 1) % len(p.hist)
		p.hist[p.hidx] = sentMark{t: now, frames: f, bytes: b}
		p.lastHistAt = now
	}
	p.mu.Unlock()
}

// sentAt is the sent counters as they were at time t (from the history ring).
func (p *path) sentAt(t time.Time) (uint64, uint64, bool) {
	best := -1
	for i := range p.hist {
		h := p.hist[i]
		if h.t.IsZero() || h.t.After(t) {
			continue
		}
		if best < 0 || h.t.After(p.hist[best].t) {
			best = i
		}
	}
	if best < 0 {
		return 0, 0, false
	}
	return p.hist[best].frames, p.hist[best].bytes, true
}

// onReport updates the estimate from the peer's cumulative receive counters
// for this path. rts is the peer's clock (ms) when it read the counters: the
// delivery rate is timed by the receiver, so report jitter on the way back
// cannot inflate it.
func (p *path) onReport(frames uint32, bytes uint64, rts uint32, now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.haveRep {
		p.haveRep = true
		p.lastRepFrames, p.lastRepBytes, p.lastRepAt, p.lastRepTS = frames, bytes, now, rts
		p.sentInPeriod = 0
		return
	}
	dtRecv := float64(rts-p.lastRepTS) / 1000 // modular
	dt := now.Sub(p.lastRepAt).Seconds()
	if dtRecv < 0.05 || dtRecv > 60 || dt <= 0 {
		return
	}
	dRecvF := float64(frames - p.lastRepFrames) // modular
	dRecvB := float64((bytes - p.lastRepBytes) & (1<<48 - 1))
	owd := time.Duration(p.srtt.Load() / 2)
	if owd <= 0 {
		owd = 50 * time.Millisecond
	}
	var dSent float64
	f1, _, ok1 := p.sentAt(now.Add(-owd))
	f0, _, ok0 := p.sentAt(p.lastRepAt.Add(-owd))
	if ok1 && ok0 && f1 > f0 {
		dSent = float64(f1 - f0)
		if dSent >= 8 {
			// Signed: frames in flight across a report boundary make single
			// samples err both ways, and clamping each at zero would bias the
			// average up (phantom loss on a clean link). Clamped when used.
			l := 1 - dRecvF/dSent
			if l < -1 {
				l = -1
			}
			if l > 1 {
				l = 1
			}
			p.loss = p.loss*0.75 + l*0.25
			// Loss while probing above the estimate (startup, the 1.15 phase) is
			// the queue overflowing on purpose; parity would not help it. Only loss
			// at or below the estimate is the link's own, which FEC repairs.
			if p.mode == modeDrain || (p.mode == modeProbe && gainCycle[p.cycle] <= 1) ||
				(p.mode == modeStartup && p.fullCnt == 0 && p.nsamp > 1) {
				p.cruiseLoss = p.cruiseLoss*0.75 + l*0.25
			}
		}
	}
	sample := dRecvB / dtRecv
	p.delivered = sample
	appLimited := p.sentInPeriod < 0.6*p.rate*dt
	p.sentInPeriod = 0
	p.lastRepFrames, p.lastRepBytes, p.lastRepAt, p.lastRepTS = frames, bytes, now, rts

	// Frames went out on this path and none arrived: it is blocked or broken
	// (two reports, ~400 ms). A pong or a delivery clears it.
	if dSent >= 3 && dRecvF == 0 {
		p.zeroRounds++
		if p.zeroRounds >= 2 {
			p.stalled.Store(true)
		}
	} else if dRecvF > 0 {
		p.zeroRounds = 0
		p.stalled.Store(false)
	}

	// The bottleneck estimate is the max of recent samples; samples taken while
	// the path had little to send count only if they raise it.
	if !appLimited || sample > p.btl {
		p.samples[p.sidx] = sample
		p.sidx = (p.sidx + 1) % len(p.samples)
		if p.nsamp < len(p.samples) {
			p.nsamp++
		}
	}
	lossNow := -1.0
	if dSent >= 20 {
		lossNow = 1 - dRecvF/dSent
	}
	// The link got slower (a throttle, a reroute, a busier path): heavy loss, or
	// delivery at half the estimate while there was plenty to send. Forget the
	// old samples instead of waiting for them to age out.
	if lossNow > 0.2 || (!appLimited && sample < 0.5*p.btl) {
		p.slowCnt++
	} else {
		p.slowCnt = 0
	}
	if p.slowCnt >= 2 && sample > 0 {
		p.samples = [10]float64{sample}
		p.nsamp, p.sidx = 1, 1
		p.slowCnt = 0
	}
	if m := p.maxSample(); m > 0 {
		p.btl = m
	}
	switch p.mode {
	case modeStartup:
		// Leave startup when delivery stops growing (the bottleneck is full), or
		// on loss that comes with that (the queue overflowed). Loss while
		// delivery still grows is the link's own random loss: a lossy link must
		// not be held at its starting rate.
		grew := p.btl >= p.fullBW*1.25
		if grew {
			p.fullBW, p.fullCnt = p.btl, 0
		} else if !appLimited {
			p.fullCnt++
		}
		if lossNow > 0.3 || (!appLimited && lossNow > 0.05 && !grew) || p.fullCnt >= 3 {
			p.mode = modeDrain
		}
	case modeDrain:
		p.mode = modeProbe
	default:
		p.cycle = (p.cycle + 1) % len(gainCycle)
	}
	p.setRate()
}

// Modes of the delivery-rate estimator.
const (
	modeStartup = iota // pace at twice the estimate until it stops growing
	modeDrain          // one period below the estimate, to empty the queue startup built
	modeProbe          // cycle around the estimate, probing up one period in six
)

const startupGain = 2.0

// gainCycle probes 15% above the estimate for one report period and drains it
// in the next: a gentle probe, so a short bottleneck queue is not overrun.
var gainCycle = [6]float64{1.15, 0.85, 1, 1, 1, 1}

const minRate = 16 << 10

// setRate recomputes the pacing rate from the estimate and the mode.
func (p *path) setRate() {
	g := 1.0
	switch p.mode {
	case modeStartup:
		g = startupGain
	case modeDrain:
		g = 0.6
	default:
		g = gainCycle[p.cycle]
	}
	p.rate = p.btl * g
	if p.rate < minRate {
		p.rate = minRate
	}
	if p.capB > 0 && p.rate > p.capB {
		p.rate = p.capB
	}
}

func (p *path) maxSample() float64 {
	m := 0.0
	for i := 0; i < p.nsamp; i++ {
		if p.samples[i] > m {
			m = p.samples[i]
		}
	}
	return m
}

func (p *path) onPong(sentNs int64, now time.Time) {
	rtt := now.UnixNano() - sentNs
	if rtt <= 0 || rtt > int64(30*time.Second) {
		return
	}
	if old := p.srtt.Load(); old == 0 {
		p.srtt.Store(rtt)
	} else {
		p.srtt.Store(old - old/8 + rtt/8)
	}
	if m := p.rtprop.Load(); m == 0 || rtt < m || now.UnixNano()-p.rtpropAt.Load() > int64(10*time.Second) {
		p.rtprop.Store(rtt)
		p.rtpropAt.Store(now.UnixNano())
	}
	p.pongAt.Store(now.UnixNano())
	p.misses.Store(0)
	p.down.Store(false)
	p.stalled.Store(false)
}

// snapshot is a consistent read of the values the stats show.
func (p *path) snapshot() (rate, delivered, loss float64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.rate, p.delivered, max(p.loss, 0)
}

// fecLoss is the loss FEC should repair on this path.
func (p *path) fecLoss() (rate, loss float64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.rate, max(p.cruiseLoss, 0)
}

// ---------------------------------------------------------------- inner frame builders

func putData(dseq uint32, payload []byte) []byte {
	b := make([]byte, dataHdr+len(payload))
	b[0] = fData
	binary.BigEndian.PutUint32(b[2:6], dseq)
	binary.BigEndian.PutUint16(b[6:8], uint16(len(payload)))
	copy(b[dataHdr:], payload)
	return b
}

func putCtl(payload []byte) []byte {
	b := make([]byte, ctlHdr+len(payload))
	b[0] = fCtl
	binary.BigEndian.PutUint16(b[2:4], uint16(len(payload)))
	copy(b[ctlHdr:], payload)
	return b
}

func putProbe(typ byte, prober int, id uint32, ns int64) []byte {
	b := make([]byte, probeLen)
	b[0] = typ
	b[2] = byte(prober) // byte 1 is the sending carrier, set by sendOn
	binary.BigEndian.PutUint32(b[3:7], id)
	binary.BigEndian.PutUint64(b[7:15], uint64(ns))
	return b
}

func putParity(g0 uint32, k, m, j int, shard []byte) []byte {
	b := make([]byte, parityHdr+len(shard))
	b[0] = fParity
	binary.BigEndian.PutUint32(b[2:6], g0)
	b[6], b[7], b[8] = byte(k), byte(m), byte(j)
	binary.BigEndian.PutUint16(b[9:11], uint16(len(shard)))
	copy(b[parityHdr:], shard)
	return b
}

// pad grows an inner frame to the per-install size above it with random bytes.
func pad(inner []byte, pr params) []byte {
	want := pr.padTo(len(inner))
	if want <= len(inner) {
		return inner
	}
	out := make([]byte, want)
	copy(out, inner)
	randFill(out[len(inner):])
	return out
}
