// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package dvx

import (
	"container/heap"
	"errors"
	mrand "math/rand/v2"
	"sync"
	"sync/atomic"
	"time"
)

// In-memory carriers for tests, benchmarks and the lab: each direction has a
// delay, jitter (which reorders frames), random loss, and a rate-limited
// bottleneck with a tail-drop queue, so a lossy, slow, capped or censored link
// can be modelled without a network.

// MemOpts shapes one direction of an in-memory link.
type MemOpts struct {
	Delay   time.Duration // one-way base delay
	Jitter  time.Duration // extra delay, uniform in [0, Jitter): reorders frames
	Loss    float64       // independent drop probability, 0..1
	RateBps int64         // bottleneck rate in bytes/s (0 = unlimited)
	Queue   time.Duration // bottleneck queue before tail drop; default 50 ms
}

var errMemDown = errors.New("dvx: in-memory carrier is down")

type memItem struct {
	at    time.Time
	seq   uint64
	frame []byte
}

type memHeap []memItem

func (h memHeap) Len() int { return len(h) }
func (h memHeap) Less(i, j int) bool {
	if h[i].at.Equal(h[j].at) {
		return h[i].seq < h[j].seq
	}
	return h[i].at.Before(h[j].at)
}
func (h memHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h *memHeap) Push(x any)   { *h = append(*h, x.(memItem)) }
func (h *memHeap) Pop() any {
	old := *h
	it := old[len(old)-1]
	*h = old[:len(old)-1]
	return it
}

// memDir is one direction of a link.
type memDir struct {
	mu      sync.Mutex
	opts    MemOpts
	free    time.Time
	h       memHeap
	seq     uint64
	blocked bool
	deliver func([]byte)
	wake    chan struct{}
	closed  chan struct{}
	once    sync.Once

	Sent, Delivered, Dropped atomic.Int64
}

func newMemDir(o MemOpts, deliver func([]byte)) *memDir {
	d := &memDir{opts: o, deliver: deliver, wake: make(chan struct{}, 1), closed: make(chan struct{})}
	go d.loop()
	return d
}

func (d *memDir) close() { d.once.Do(func() { close(d.closed) }) }

func (d *memDir) set(o MemOpts) {
	d.mu.Lock()
	d.opts = o
	d.mu.Unlock()
}

func (d *memDir) block(on bool) {
	d.mu.Lock()
	d.blocked = on
	d.mu.Unlock()
}

func (d *memDir) push(frame []byte) {
	d.Sent.Add(1)
	now := time.Now()
	d.mu.Lock()
	o := d.opts
	if d.blocked || (o.Loss > 0 && mrand.Float64() < o.Loss) {
		d.mu.Unlock()
		d.Dropped.Add(1)
		return
	}
	depart := now
	if o.RateBps > 0 {
		if d.free.After(now) {
			depart = d.free
		}
		q := o.Queue
		if q <= 0 {
			q = 50 * time.Millisecond
		}
		if depart.Sub(now) > q {
			d.mu.Unlock()
			d.Dropped.Add(1)
			return
		}
		depart = depart.Add(time.Duration(float64(len(frame)) / float64(o.RateBps) * 1e9))
		d.free = depart
	}
	at := depart.Add(o.Delay)
	if o.Jitter > 0 {
		at = at.Add(time.Duration(mrand.Int64N(int64(o.Jitter))))
	}
	d.seq++
	heap.Push(&d.h, memItem{at: at, seq: d.seq, frame: append([]byte(nil), frame...)})
	d.mu.Unlock()
	select {
	case d.wake <- struct{}{}:
	default:
	}
}

func (d *memDir) loop() {
	t := time.NewTimer(time.Hour)
	defer t.Stop()
	for {
		var out [][]byte
		wait := time.Duration(-1)
		now := time.Now()
		d.mu.Lock()
		for d.h.Len() > 0 {
			if d.h[0].at.After(now) {
				wait = d.h[0].at.Sub(now)
				break
			}
			out = append(out, heap.Pop(&d.h).(memItem).frame)
		}
		fn := d.deliver
		d.mu.Unlock()
		for _, f := range out {
			d.Delivered.Add(1)
			fn(f)
		}
		if len(out) > 0 {
			continue
		}
		if wait < 0 {
			select {
			case <-d.wake:
			case <-d.closed:
				return
			}
			continue
		}
		t.Reset(wait)
		select {
		case <-t.C:
		case <-d.wake:
		case <-d.closed:
			return
		}
	}
}

// memSrc is how the receiving end sees the sender.
type memSrc struct{ name string }

// MemCarrier is one end of an in-memory link. It implements Carrier.
type MemCarrier struct {
	name    string
	out     *memDir
	in      *memDir
	recv    atomic.Pointer[func([]byte, any)]
	started atomic.Bool
	closed  atomic.Bool
	down    atomic.Bool
}

// MemPair makes two connected carriers: a sends with a2b, b sends with b2a.
func MemPair(name string, a2b, b2a MemOpts) (a, b *MemCarrier) {
	a = &MemCarrier{name: name}
	b = &MemCarrier{name: name}
	srcA, srcB := memSrc{name + "/a"}, memSrc{name + "/b"}
	a.out = newMemDir(a2b, func(f []byte) { b.deliverIn(f, srcA) })
	b.out = newMemDir(b2a, func(f []byte) { a.deliverIn(f, srcB) })
	a.in, b.in = b.out, a.out
	return a, b
}

func (c *MemCarrier) deliverIn(f []byte, src any) {
	if c.closed.Load() || !c.started.Load() {
		return
	}
	if r := c.recv.Load(); r != nil {
		(*r)(f, src)
	}
}

func (c *MemCarrier) Name() string { return c.name }

func (c *MemCarrier) Start(recv func([]byte, any)) error {
	c.recv.Store(&recv)
	c.started.Store(true)
	return nil
}

func (c *MemCarrier) Send(frame []byte) error {
	if c.closed.Load() {
		return errors.New("dvx: in-memory carrier closed")
	}
	if c.down.Load() {
		return errMemDown
	}
	c.out.push(frame)
	return nil
}

func (c *MemCarrier) SetPeer(any) {}

func (c *MemCarrier) Up() bool { return c.started.Load() && !c.closed.Load() && !c.down.Load() }

func (c *MemCarrier) Close() error {
	if c.closed.Swap(true) {
		return nil
	}
	c.out.close()
	return nil
}

// SetDown makes the carrier report itself down (Up false, Send fails).
func (c *MemCarrier) SetDown(on bool) { c.down.Store(on) }

// Block drops every frame in both directions while the carrier still reports
// itself up: what a censor's silent block looks like.
func (c *MemCarrier) Block(on bool) {
	c.out.block(on)
	c.in.block(on)
}

// SetSend reshapes the direction this end sends in.
func (c *MemCarrier) SetSend(o MemOpts) { c.out.set(o) }

// SetRecv reshapes the direction this end receives in.
func (c *MemCarrier) SetRecv(o MemOpts) { c.in.set(o) }

// Counters returns frames sent, delivered and dropped in this end's send direction.
func (c *MemCarrier) Counters() (sent, delivered, dropped int64) {
	return c.out.Sent.Load(), c.out.Delivered.Load(), c.out.Dropped.Load()
}

// ---------------------------------------------------------------- hub

// MemHub is the responder end of many in-memory links (a socket that serves
// several initiators). It implements Carrier and PeerSender.
type MemHub struct {
	name    string
	mu      sync.Mutex
	ports   []*memPort
	peer    atomic.Pointer[memPort]
	recv    atomic.Pointer[func([]byte, any)]
	started atomic.Bool
	closed  atomic.Bool
}

type memPort struct {
	id     int
	toCli  *memDir
	client *MemCarrier
}

// NewMemHub makes a hub carrier.
func NewMemHub(name string) *MemHub { return &MemHub{name: name} }

// Connect adds a link to the hub and returns its client end.
func (h *MemHub) Connect(c2h, h2c MemOpts) *MemCarrier {
	cli := &MemCarrier{name: h.name}
	h.mu.Lock()
	p := &memPort{id: len(h.ports), client: cli}
	h.ports = append(h.ports, p)
	h.mu.Unlock()
	cli.out = newMemDir(c2h, func(f []byte) {
		if h.closed.Load() || !h.started.Load() {
			return
		}
		if r := h.recv.Load(); r != nil {
			(*r)(f, p)
		}
	})
	p.toCli = newMemDir(h2c, func(f []byte) { cli.deliverIn(f, memSrc{h.name + "/hub"}) })
	cli.in = p.toCli
	return cli
}

func (h *MemHub) Name() string { return h.name }

func (h *MemHub) Start(recv func([]byte, any)) error {
	h.recv.Store(&recv)
	h.started.Store(true)
	return nil
}

func (h *MemHub) Send(frame []byte) error {
	p := h.peer.Load()
	if p == nil {
		return errNoPeer
	}
	return h.SendTo(frame, p)
}

func (h *MemHub) SendTo(frame []byte, dst any) error {
	if h.closed.Load() {
		return errors.New("dvx: in-memory hub closed")
	}
	p, ok := dst.(*memPort)
	if !ok || p == nil {
		return errNoPeer
	}
	p.toCli.push(frame)
	return nil
}

func (h *MemHub) SetPeer(src any) {
	if p, ok := src.(*memPort); ok {
		h.peer.Store(p)
	}
}

func (h *MemHub) Up() bool { return h.started.Load() && !h.closed.Load() }

func (h *MemHub) Close() error {
	if h.closed.Swap(true) {
		return nil
	}
	h.mu.Lock()
	for _, p := range h.ports {
		p.toCli.close()
	}
	h.mu.Unlock()
	return nil
}
