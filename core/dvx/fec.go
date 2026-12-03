// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package dvx

import (
	"encoding/binary"
	"math"
	"sync"
	"time"

	"github.com/klauspost/reedsolomon"
)

// Adaptive FEC. Consecutive data frames form a group (fecK frames, twice that
// at low loss, or fewer if fecFlush passes first); when the peer reports loss,
// Reed–Solomon parity frames follow the group: none below 0.5% loss, then
// about twice the loss rate, at most fecMaxM. A shard is the frame's length and payload, zero-filled
// to the group's longest, so a rebuilt shard carries its own length.
const (
	fecK       = 10
	fecKLow    = 20 // group size below fecLowLoss: half the parity overhead
	fecLowLoss = 0.025
	fecMaxM    = 4
	fecFlush   = 8 * time.Millisecond
	fecMinOn   = 0.005
	fecWindow  = 8192
)

// groupK is the group size for a loss rate.
func groupK(loss float64) int {
	if loss < fecLowLoss {
		return fecKLow
	}
	return fecK
}

// parityFor picks the parity count for a group of k frames at a loss rate.
func parityFor(k int, loss float64) int {
	if loss < fecMinOn || k <= 0 {
		return 0
	}
	m := int(math.Ceil(float64(k) * loss * 2))
	if m < 1 {
		m = 1
	}
	if m > fecMaxM {
		m = fecMaxM
	}
	if m > k {
		m = k
	}
	return m
}

type rsCache struct {
	mu sync.Mutex
	m  map[[2]int]reedsolomon.Encoder
}

func (c *rsCache) get(k, m int) (reedsolomon.Encoder, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[[2]int]reedsolomon.Encoder{}
	}
	if e, ok := c.m[[2]int{k, m}]; ok {
		return e, nil
	}
	e, err := reedsolomon.New(k, m)
	if err != nil {
		return nil, err
	}
	c.m[[2]int{k, m}] = e
	return e, nil
}

var encoders rsCache

func lenPayload(payload []byte) []byte {
	b := make([]byte, 2+len(payload))
	binary.BigEndian.PutUint16(b, uint16(len(payload)))
	copy(b[2:], payload)
	return b
}

// fecEnc collects one group on the sending side.
type fecEnc struct {
	g0       uint32
	k        int
	shards   [][]byte
	maxLen   int
	deadline time.Time
}

func (e *fecEnc) open() bool { return len(e.shards) > 0 }

// add puts one frame in the group (opening it with size k if it is empty) and
// reports whether the group is full.
func (e *fecEnc) add(dseq uint32, payload []byte, k int, now time.Time) bool {
	if len(e.shards) == 0 {
		e.g0 = dseq
		e.k = k
		e.deadline = now.Add(fecFlush)
	}
	lp := lenPayload(payload)
	if len(lp) > e.maxLen {
		e.maxLen = len(lp)
	}
	e.shards = append(e.shards, lp)
	return len(e.shards) >= e.k
}

// finish returns the parity inner frames for the open group and resets.
func (e *fecEnc) finish(m int) [][]byte {
	defer func() { e.shards, e.maxLen = nil, 0 }()
	k := len(e.shards)
	if m <= 0 || k == 0 {
		return nil
	}
	enc, err := encoders.get(k, m)
	if err != nil {
		return nil
	}
	all := make([][]byte, k+m)
	for i, s := range e.shards {
		b := make([]byte, e.maxLen)
		copy(b, s)
		all[i] = b
	}
	for j := 0; j < m; j++ {
		all[k+j] = make([]byte, e.maxLen)
	}
	if err := enc.Encode(all); err != nil {
		return nil
	}
	out := make([][]byte, 0, m)
	for j := 0; j < m; j++ {
		out = append(out, putParity(e.g0, k, m, j, all[k+j]))
	}
	return out
}

// recovered is a data frame rebuilt from parity.
type recovered struct {
	dseq    uint32
	payload []byte
}

type fgroup struct {
	k, m, slen int
	par        map[int][]byte
	at         time.Time
	done       bool
}

// fecDec keeps recent data shards and parity on the receiving side.
type fecDec struct {
	mu      sync.Mutex
	active  time.Time
	data    map[uint32][]byte
	groups  map[uint32]*fgroup
	top     uint32
	inserts int
}

func newFecDec() *fecDec {
	return &fecDec{data: map[uint32][]byte{}, groups: map[uint32]*fgroup{}}
}

// onData records a data frame's shard while the peer is sending parity.
func (d *fecDec) onData(dseq uint32, payload []byte, now time.Time) []recovered {
	d.mu.Lock()
	defer d.mu.Unlock()
	if now.Sub(d.active) > 5*time.Second {
		return nil // the peer sends no parity: keep nothing
	}
	d.data[dseq] = lenPayload(payload)
	if int32(dseq-d.top) > 0 {
		d.top = dseq
	}
	d.prune(now)
	var out []recovered
	for g0, g := range d.groups {
		if !g.done && int32(dseq-g0) >= 0 && int32(dseq-g0) < int32(g.k) {
			out = append(out, d.try(g0, g)...)
		}
	}
	return out
}

// onParity records one parity shard and rebuilds what it can.
func (d *fecDec) onParity(g0 uint32, k, m, j int, shard []byte, now time.Time) []recovered {
	if k <= 0 || m <= 0 || j >= m || k+m > 255 {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.active = now
	g := d.groups[g0]
	if g == nil {
		g = &fgroup{k: k, m: m, slen: len(shard), par: map[int][]byte{}, at: now}
		d.groups[g0] = g
	}
	if g.done || g.k != k || g.m != m || g.slen != len(shard) {
		return nil
	}
	g.par[j] = append([]byte(nil), shard...)
	d.prune(now)
	return d.try(g0, g)
}

func (d *fecDec) try(g0 uint32, g *fgroup) []recovered {
	present := 0
	var missing []int
	for i := 0; i < g.k; i++ {
		if _, ok := d.data[g0+uint32(i)]; ok {
			present++
		} else {
			missing = append(missing, i)
		}
	}
	if len(missing) == 0 {
		g.done = true
		return nil
	}
	if present+len(g.par) < g.k {
		return nil
	}
	enc, err := encoders.get(g.k, g.m)
	if err != nil {
		return nil
	}
	all := make([][]byte, g.k+g.m)
	for i := 0; i < g.k; i++ {
		if s, ok := d.data[g0+uint32(i)]; ok {
			if len(s) > g.slen {
				return nil
			}
			b := make([]byte, g.slen)
			copy(b, s)
			all[i] = b
		}
	}
	for j, s := range g.par {
		all[g.k+j] = s
	}
	if err := enc.ReconstructData(all); err != nil {
		return nil
	}
	g.done = true
	var out []recovered
	for _, i := range missing {
		s := all[i]
		if len(s) < 2 {
			continue
		}
		n := int(binary.BigEndian.Uint16(s))
		if 2+n > len(s) {
			continue
		}
		dseq := g0 + uint32(i)
		d.data[dseq] = s[:2+n]
		out = append(out, recovered{dseq: dseq, payload: append([]byte(nil), s[2:2+n]...)})
	}
	return out
}

func (d *fecDec) prune(now time.Time) {
	d.inserts++
	if d.inserts%512 != 0 {
		return
	}
	for k := range d.data {
		if int32(d.top-k) > fecWindow {
			delete(d.data, k)
		}
	}
	for g0, g := range d.groups {
		if now.Sub(g.at) > 3*time.Second {
			delete(d.groups, g0)
		}
	}
}
