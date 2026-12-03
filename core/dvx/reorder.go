// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package dvx

import (
	"sync"
	"time"
)

// reorder hands data frames to kcp in send order. Bonded carriers with
// different delays reorder frames, and kcp's fast resend takes a reordered
// frame for a lost one; holding out-of-order frames briefly lets kcp retransmit
// only real losses. The wait adapts: it tracks how long gaps take to fill
// (reordering, or FEC rebuilding a frame) and shrinks when gaps are only losses.
type reorder struct {
	mu       sync.Mutex
	next     uint32
	init     bool
	buf      map[uint32][]byte
	gapSince time.Time
	fill     float64 // smoothed gap-fill time, seconds
	wait     time.Duration
	minWait  time.Duration
	maxWait  time.Duration
	off      bool
	out      func([]byte)
	skipped  int64
	filled   int64
	late     int64
	// gaps given up on, by sequence number: a frame that arrives after its gap
	// was skipped shows the wait was too short
	skippedAt map[uint32]time.Time
}

const reorderMaxGap = 16384

func newReorder(maxWait time.Duration, out func([]byte)) *reorder {
	r := &reorder{buf: map[uint32][]byte{}, skippedAt: map[uint32]time.Time{}, out: out, minWait: 3 * time.Millisecond, maxWait: maxWait}
	if maxWait < 0 {
		r.off = true
	}
	if r.maxWait < r.minWait {
		r.maxWait = r.minWait
	}
	r.wait = 20 * time.Millisecond
	if r.wait > r.maxWait {
		r.wait = r.maxWait
	}
	return r
}

func (r *reorder) push(dseq uint32, payload []byte, now time.Time) {
	if r.off {
		r.out(payload)
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.init {
		r.init = true
		r.next = dseq
	}
	d := int32(dseq - r.next)
	switch {
	case d < 0: // late (its gap was already skipped) or a duplicate: kcp sorts it out
		if t, ok := r.skippedAt[dseq]; ok {
			delete(r.skippedAt, dseq)
			r.late++
			r.learn(now.Sub(t).Seconds() + r.wait.Seconds())
		}
		r.out(payload)
	case d == 0:
		hadGap := len(r.buf) > 0
		r.out(payload)
		r.next++
		r.drain()
		if hadGap {
			r.filled++
			r.learn(now.Sub(r.gapSince).Seconds())
			if len(r.buf) > 0 {
				r.gapSince = now
			}
		}
	case d > reorderMaxGap:
		r.flushAll()
		r.next = dseq + 1
		r.out(payload)
	default:
		if _, dup := r.buf[dseq]; dup {
			return
		}
		if len(r.buf) == 0 {
			r.gapSince = now
		}
		r.buf[dseq] = payload
	}
}

// tick releases frames whose gap has waited long enough (a real loss: kcp
// will retransmit it).
func (r *reorder) tick(now time.Time) {
	if r.off {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for len(r.buf) > 0 && now.Sub(r.gapSince) >= r.wait {
		from := r.next
		for i := uint32(1); i <= reorderMaxGap; i++ {
			if _, ok := r.buf[r.next+i]; ok {
				r.next += i
				break
			}
		}
		for s, k := from, 0; s != r.next && k < 64; s, k = s+1, k+1 {
			r.skippedAt[s] = now
		}
		if len(r.skippedAt) > 4096 {
			for s, t := range r.skippedAt {
				if now.Sub(t) > time.Second {
					delete(r.skippedAt, s)
				}
			}
		}
		r.skipped++
		r.fill *= 0.97 // gaps that never fill are losses: lean towards a short wait
		r.retune()
		r.drain()
		r.gapSince = now
	}
}

func (r *reorder) drain() {
	for {
		p, ok := r.buf[r.next]
		if !ok {
			return
		}
		delete(r.buf, r.next)
		r.out(p)
		r.next++
	}
}

func (r *reorder) flushAll() {
	for len(r.buf) > 0 {
		for i := uint32(1); i <= reorderMaxGap; i++ {
			if _, ok := r.buf[r.next+i]; ok {
				r.next += i
				break
			}
		}
		r.drain()
	}
}

func (r *reorder) learn(sec float64) {
	if r.fill == 0 {
		r.fill = sec
	} else {
		r.fill = r.fill*0.875 + sec*0.125
	}
	r.retune()
}

func (r *reorder) retune() {
	w := time.Duration(2*r.fill*1e9) + 2*time.Millisecond
	if w < r.minWait {
		w = r.minWait
	}
	if w > r.maxWait {
		w = r.maxWait
	}
	r.wait = w
}

func (r *reorder) stats() (wait time.Duration, skipped, late int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.wait, r.skipped, r.late
}
