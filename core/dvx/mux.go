// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package dvx

import (
	"context"
	"errors"
	"net"
	"sync"
	"time"

	"github.com/xtaci/smux"
)

// Streams on top of sessions: every Dunvex Core link runs smux over a dvx
// session, exactly as the Bridge does. smux's own keep-alive is off, because
// it would wake a session in standby every few seconds; dvx's probes already
// tell whether a session is alive, and Alive turns that into a verdict.

// SmuxConfig is the multiplexer setting every link uses.
func SmuxConfig() *smux.Config {
	c := smux.DefaultConfig()
	c.Version = 2
	c.KeepAliveDisabled = true
	c.MaxReceiveBuffer = 8 << 20
	c.MaxStreamBuffer = 2 << 20
	return c
}

// ErrNoLink is returned by Open when no session is up.
var ErrNoLink = errors.New("dvx: no session is up")

// Alive reports whether the session behind c still works: it exists, and a
// carrier can carry data or a frame arrived within deadAfter.
func (c *Conn) Alive(deadAfter time.Duration) bool {
	select {
	case <-c.stop:
		return false
	default:
	}
	s := c.tr.sessFor(c.RemoteAddr())
	if s == nil || s.isClosed() {
		return false
	}
	for j := range s.paths {
		if s.sendable(j) {
			return true
		}
	}
	return time.Since(time.Unix(0, s.lastIn.Load())) < deadAfter
}

// Health is a session's state in the few numbers Lynx decides on.
type Health struct {
	Up           bool    `json:"up"`           // a session exists and a carrier can carry data
	Carriers     int     `json:"carriers"`     // carriers configured
	CarriersUp   int     `json:"carriersUp"`   // of them: able to carry data now
	IdleMs       int64   `json:"idleMs"`       // since the last authenticated frame
	RTTMs        int64   `json:"rttMs"`        // best carrier round trip (0: unknown)
	LossPct      float64 `json:"lossPct"`      // peer-reported, rate-weighted; advisory — Up and DeliveredBps decide, not loss
	DeliveredBps int64   `json:"deliveredBps"` // sum over the carriers of what the peer reports arriving
	Standby      bool    `json:"standby"`
}

// Health condenses the stats.
func (st Stats) Health() Health {
	h := Health{Carriers: len(st.Carriers), IdleMs: st.IdleMs, LossPct: st.LossPct, Standby: st.Standby}
	for _, c := range st.Carriers {
		if !c.Up {
			continue
		}
		h.CarriersUp++
		h.DeliveredBps += c.DeliveredBps
		if c.RTTMs > 0 && (h.RTTMs == 0 || c.RTTMs < h.RTTMs) {
			h.RTTMs = c.RTTMs
		}
	}
	h.Up = st.Established && h.CarriersUp > 0
	return h
}

// ---------------------------------------------------------------- pool

// Pool is the side of a link that opens streams: it holds one smux client per
// session (sessions accepted by a Listener, or the one a Keeper dials) and
// opens each new stream on the session with the fewest. Dead sessions are
// closed and dropped.
type Pool struct {
	mu        sync.Mutex
	items     []*poolItem
	next      uint64
	deadAfter time.Duration
	stop      chan struct{}
	once      sync.Once
}

type poolItem struct {
	c *Conn
	s *smux.Session
}

// NewPool makes a pool; a session whose carriers have all been down for
// deadAfter (default 60 s) is closed.
func NewPool(deadAfter time.Duration) *Pool {
	if deadAfter <= 0 {
		deadAfter = 60 * time.Second
	}
	p := &Pool{deadAfter: deadAfter, stop: make(chan struct{})}
	go p.watch()
	return p
}

// Add puts a session in the pool (this end opens the streams).
func (p *Pool) Add(c *Conn) error {
	s, err := smux.Client(c, SmuxConfig())
	if err != nil {
		c.Close()
		return err
	}
	p.mu.Lock()
	p.items = append(p.items, &poolItem{c: c, s: s})
	p.mu.Unlock()
	return nil
}

// Open opens a stream on the least busy live session.
func (p *Pool) Open() (net.Conn, error) {
	p.mu.Lock()
	var best *poolItem
	n := len(p.items)
	p.next++
	for i := 0; i < n; i++ {
		it := p.items[(int(p.next)+i)%n]
		if it.s.IsClosed() {
			continue
		}
		if best == nil || it.s.NumStreams() < best.s.NumStreams() {
			best = it
		}
	}
	p.mu.Unlock()
	if best == nil {
		return nil, ErrNoLink
	}
	return best.s.OpenStream()
}

// Len is the number of sessions in the pool.
func (p *Pool) Len() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.items)
}

// Conns returns the sessions in the pool.
func (p *Pool) Conns() []*Conn {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]*Conn, 0, len(p.items))
	for _, it := range p.items {
		out = append(out, it.c)
	}
	return out
}

// Close closes every session and stops the pool.
func (p *Pool) Close() {
	p.once.Do(func() { close(p.stop) })
	p.mu.Lock()
	items := p.items
	p.items = nil
	p.mu.Unlock()
	for _, it := range items {
		it.s.Close()
		it.c.Close()
	}
}

func (p *Pool) watch() {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-p.stop:
			return
		case <-t.C:
		}
		p.mu.Lock()
		keep := p.items[:0]
		var dead []*poolItem
		for _, it := range p.items {
			if it.s.IsClosed() || !it.c.Alive(p.deadAfter) {
				dead = append(dead, it)
			} else {
				keep = append(keep, it)
			}
		}
		for i := len(keep); i < len(p.items); i++ {
			p.items[i] = nil
		}
		p.items = keep
		p.mu.Unlock()
		for _, it := range dead {
			it.s.Close()
			it.c.Close()
		}
	}
}

// ---------------------------------------------------------------- serving

// Serve runs the accepting side of streams on one session: every stream the
// peer opens is handed to handle in its own goroutine. It returns when the
// session ends, is found dead (deadAfter), or ctx is done.
func Serve(ctx context.Context, c *Conn, deadAfter time.Duration, handle func(net.Conn)) error {
	s, err := smux.Server(c, SmuxConfig())
	if err != nil {
		c.Close()
		return err
	}
	if deadAfter <= 0 {
		deadAfter = 60 * time.Second
	}
	done := make(chan struct{})
	defer close(done)
	go func() {
		t := time.NewTicker(2 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				s.Close()
				return
			case <-t.C:
				if !c.Alive(deadAfter) {
					s.Close()
					return
				}
			}
		}
	}()
	defer s.Close()
	for {
		st, err := s.AcceptStream()
		if err != nil {
			return err
		}
		go handle(st)
	}
}

// ---------------------------------------------------------------- keeper

// Keeper keeps one dialled session up: it dials, and dials again with a
// growing pause (1 s to 30 s) whenever the session dies.
type Keeper struct {
	dial      func(ctx context.Context) (*Conn, error)
	deadAfter time.Duration
	use       func(ctx context.Context, c *Conn) // runs while the session lives

	mu      sync.Mutex
	cur     *Conn
	lastErr string
	since   time.Time
	dials   int64
	standby bool
	cancel  context.CancelFunc
	done    chan struct{}
}

// Keep starts keeping a session up. use runs once per established session and
// should return when the session ends (Serve, or a Pool.Add followed by a wait).
func Keep(dial func(ctx context.Context) (*Conn, error), deadAfter time.Duration, use func(ctx context.Context, c *Conn)) *Keeper {
	if deadAfter <= 0 {
		deadAfter = 60 * time.Second
	}
	ctx, cancel := context.WithCancel(context.Background())
	k := &Keeper{dial: dial, deadAfter: deadAfter, use: use, cancel: cancel, done: make(chan struct{})}
	go k.run(ctx)
	return k
}

func (k *Keeper) run(ctx context.Context) {
	defer close(k.done)
	wait := time.Second
	for ctx.Err() == nil {
		dctx, cancel := context.WithTimeout(ctx, 25*time.Second)
		c, err := k.dial(dctx)
		cancel()
		k.mu.Lock()
		k.dials++
		if err != nil {
			k.lastErr = err.Error()
			k.mu.Unlock()
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			wait = min(wait*2, 30*time.Second)
			continue
		}
		wait = time.Second
		k.cur, k.lastErr, k.since = c, "", time.Now()
		standby := k.standby
		k.mu.Unlock()
		c.SetStandby(standby)
		k.use(ctx, c)
		c.Close()
		k.mu.Lock()
		k.cur = nil
		k.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// Conn is the live session, or nil.
func (k *Keeper) Conn() *Conn {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.cur
}

// State is the keeper's state for status pages.
func (k *Keeper) State() (up bool, since time.Time, lastErr string, dials int64) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.cur != nil, k.since, k.lastErr, k.dials
}

// SetStandby puts the session (and every later one) in or out of standby.
func (k *Keeper) SetStandby(on bool) {
	k.mu.Lock()
	k.standby = on
	c := k.cur
	k.mu.Unlock()
	if c != nil {
		c.SetStandby(on)
	}
}

// Close stops keeping the session up and closes it.
func (k *Keeper) Close() {
	k.cancel()
	if c := k.Conn(); c != nil {
		c.Close()
	}
	<-k.done
}
