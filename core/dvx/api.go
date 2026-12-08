// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package dvx

import (
	"context"
	"errors"
	"net"
	"sync"
	"time"

	"github.com/xtaci/kcp-go/v5"
)

// minWindow is the smallest kcp send window the governor sets (segments).
const minWindow = 32

// tune sets a kcp session up the way dvx expects: stream mode, kcp's own
// congestion window off (dvx paces every carrier itself), immediate acks.
func tune(s *kcp.UDPSession, cfg *Config) {
	s.SetStreamMode(true)
	s.SetNoDelay(1, 10, 2, 1)
	s.SetWindowSize(minWindow, cfg.Window)
	s.SetMtu(cfg.MaxFrame)
	s.SetACKNoDelay(true)
	s.SetWriteDelay(false)
}

// Conn is one dvx session as a reliable byte stream (kcp over the carriers).
// Callers run smux over it, exactly as over a Bridge session.
type Conn struct {
	*kcp.UDPSession
	tr   *Transport
	own  bool // a dialled Conn owns its transport and closes it
	stop chan struct{}
	once sync.Once
}

func newConn(ks *kcp.UDPSession, tr *Transport, own bool) *Conn {
	tune(ks, &tr.cfg)
	c := &Conn{UDPSession: ks, tr: tr, own: own, stop: make(chan struct{})}
	go c.govern()
	return c
}

// Close closes the stream (and, for a dialled Conn, the carriers).
func (c *Conn) Close() error {
	c.once.Do(func() { close(c.stop) })
	err := c.UDPSession.Close()
	if c.own {
		c.tr.Close()
	}
	return err
}

// Stats is the live state of the session and its carriers.
func (c *Conn) Stats() Stats { return c.tr.Stats() }

// SetStandby switches probing between active and standby.
func (c *Conn) SetStandby(on bool) { c.tr.SetStandby(on) }

// govern steers kcp's send window so that dvx's own send queue holds about
// 10 ms of data. kcp starts a segment's retransmit timer when it hands the
// segment over, so time spent queued here looks to kcp like network delay;
// a short queue keeps kcp's round-trip estimate (and so its retransmit timer)
// honest, while a non-empty queue keeps the pacers busy. Every 20 ms the window
// grows by a tenth (plus a quarter of the shortfall) while the queue is below
// the target, and shrinks by a quarter of the excess above it; it never
// exceeds four bandwidth-delay products.
func (c *Conn) govern() {
	t := time.NewTicker(20 * time.Millisecond)
	defer t.Stop()
	w := float64(minWindow)
	last := 0
	for {
		select {
		case <-c.stop:
			return
		case <-c.tr.closed:
			return
		case <-t.C:
		}
		s := c.tr.sessFor(c.RemoteAddr())
		if s == nil {
			continue
		}
		n := s.nextWindow(w, c.tr.cfg.MaxFrame, c.tr.cfg.Window)
		w = n
		if iw := int(n); iw != last {
			c.UDPSession.SetWindowSize(iw, c.tr.cfg.Window)
			last = iw
		}
	}
}

// nextWindow is one step of the window controller.
func (s *sess) nextWindow(w float64, maxFrame, maxWin int) float64 {
	frame := float64(maxFrame + dataHdr + hdrLen + tagLen)
	var rate, bdp float64
	for j, p := range s.paths {
		if !s.sendable(j) {
			continue
		}
		r, _, _ := p.snapshot()
		rtt := time.Duration(p.srtt.Load())
		if rtt <= 0 {
			rtt = 100 * time.Millisecond
		}
		if rtt < 20*time.Millisecond {
			rtt = 20 * time.Millisecond
		}
		rate += r
		bdp += r * rtt.Seconds()
	}
	target := rate * 0.010 / frame
	if target < 4 {
		target = 4
	}
	q := float64(len(s.sendq))
	if q < target {
		w = w*1.1 + (target-q)*0.25
	} else {
		w -= (q - target) * 0.25
	}
	hi := 4*bdp/frame + 64
	if hi > float64(maxWin) {
		hi = float64(maxWin)
	}
	if w > hi {
		w = hi
	}
	if w < minWindow {
		w = minWindow
	}
	return w
}

// ---------------------------------------------------------------- responder

// Listener is the responder: it binds the carriers and accepts any number of
// initiators. It implements net.Listener.
type Listener struct {
	tr *Transport
	kl *kcp.Listener
}

// Listen starts the carriers and answers initiators.
func Listen(cfg Config) (*Listener, error) {
	if err := cfg.fill(); err != nil {
		return nil, err
	}
	if cfg.Static == (KeyPair{}) {
		return nil, errors.New("dvx: the responder needs its static key pair")
	}
	tr := newTransport(Responder, cfg)
	if err := tr.start(); err != nil {
		tr.Close()
		return nil, err
	}
	kl, err := kcp.ServeConn(nil, 0, 0, tr)
	if err != nil {
		tr.Close()
		return nil, err
	}
	return &Listener{tr: tr, kl: kl}, nil
}

// Accept returns the next session's stream.
func (l *Listener) Accept() (net.Conn, error) { return l.AcceptConn() }

// AcceptConn is Accept with the concrete type.
func (l *Listener) AcceptConn() (*Conn, error) {
	ks, err := l.kl.AcceptKCP()
	if err != nil {
		return nil, err
	}
	return newConn(ks, l.tr, false), nil
}

// Addr is a placeholder address (sessions have no network address of their own).
func (l *Listener) Addr() net.Addr { return sessionAddr{} }

// Stats is the live state of the carriers and the most recently active session.
func (l *Listener) Stats() Stats { return l.tr.Stats() }

// SetStandby switches probing between active and standby for every session.
func (l *Listener) SetStandby(on bool) { l.tr.SetStandby(on) }

// Close stops accepting and closes the carriers.
func (l *Listener) Close() error {
	l.kl.Close()
	return l.tr.Close()
}

// ---------------------------------------------------------------- initiator

// Dial opens the carriers, does the handshake and returns the session's
// stream. timeout bounds the handshake (default 20 s).
func Dial(cfg Config, timeout time.Duration) (*Conn, error) {
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return DialContext(ctx, cfg)
}

// DialContext is Dial bounded by a context.
func DialContext(ctx context.Context, cfg Config) (*Conn, error) {
	if err := cfg.fill(); err != nil {
		return nil, err
	}
	if cfg.ServerPub == ([32]byte{}) {
		return nil, errors.New("dvx: the initiator needs the responder's public key")
	}
	tr := newTransport(Initiator, cfg)
	if err := tr.start(); err != nil {
		tr.Close()
		return nil, err
	}
	if err := tr.handshake(ctx); err != nil {
		tr.Close()
		return nil, err
	}
	ks, err := kcp.NewConn3(convFor(tr.sid), sessionAddr(tr.sid), nil, 0, 0, tr)
	if err != nil {
		tr.Close()
		return nil, err
	}
	return newConn(ks, tr, true), nil
}

// ---------------------------------------------------------------- stats

// Stats is one end's live state.
type Stats struct {
	Role        string        `json:"role"`
	Established bool          `json:"established"`
	Sessions    int           `json:"sessions"`
	Standby     bool          `json:"standby"`
	IdleMs      int64         `json:"idleMs"`    // since the last authenticated frame
	LossPct     float64       `json:"lossPct"`   // peer-reported, rate-weighted over the carriers
	Parity      int64         `json:"parity"`    // FEC parity frames sent
	Recovered   int64         `json:"recovered"` // frames rebuilt from parity
	ReorderMs   float64       `json:"reorderMs"` // current reorder wait
	Skipped     int64         `json:"skipped"`   // gaps given up as losses
	Carriers    []CarrierStat `json:"carriers"`
}

// CarrierStat is one carrier as the primary session sees it.
type CarrierStat struct {
	Name         string `json:"name"`
	Kind         string `json:"kind"`
	Group        string `json:"group,omitempty"`
	Up           bool   `json:"up"`                // can carry data now
	Started      bool   `json:"started"`           // the carrier started
	Down         bool   `json:"down,omitempty"`    // probes go unanswered
	Stalled      bool   `json:"stalled,omitempty"` // sending, but nothing arrives
	Resting      bool   `json:"resting,omitempty"` // its budget is spent
	RTTMs        int64  `json:"rttMs"`             // smoothed probe round trip (0 = not yet)
	RateBps      int64  `json:"rateBps"`           // pacing rate
	DeliveredBps int64  `json:"deliveredBps"`      // what the peer last reported arriving
	// LossPct is this carrier's raw receiver-timed loss, deliberate pacer overflow
	// included; the session LossPct and the FEC input use the overflow-excluded
	// cruise value instead. Advisory only — no scheduler or Lynx decision reads
	// per-carrier loss (the scheduler ranks by rate, Lynx by Up and delivery), so
	// the lateness CPU starvation can read as loss here moves neither.
	LossPct     float64 `json:"lossPct"`
	SentB       int64   `json:"sentB"`
	RecvB       int64   `json:"recvB"`
	LastRecvMs  int64   `json:"lastRecvMs,omitempty"` // unix ms of the last authenticated frame
	BudgetUsed  int64   `json:"budgetUsed,omitempty"`
	BudgetLimit int64   `json:"budgetLimit,omitempty"`
	CapBps      int64   `json:"capBps,omitempty"`
	CapPPS      int     `json:"capPps,omitempty"`
	LastErr     string  `json:"lastErr,omitempty"`
	LastFail    int64   `json:"lastFail,omitempty"` // unix seconds
}

// Stats is the transport's live state.
func (tr *Transport) Stats() Stats {
	st := Stats{Role: "initiator", Standby: tr.standby.Load()}
	if tr.role == Responder {
		st.Role = "responder"
		tr.mu.RLock()
		st.Sessions = len(tr.sessions)
		tr.mu.RUnlock()
	}
	s := tr.primary()
	if s != nil {
		st.Established = true
		if tr.role == Initiator {
			st.Sessions = 1
		}
		st.IdleMs = time.Since(time.Unix(0, s.lastIn.Load())).Milliseconds()
		st.LossPct = s.peerLoss() * 100
		st.Parity = s.parity.Load()
		st.Recovered = s.recovered.Load()
		w, sk, _ := s.ro.stats()
		st.ReorderMs = float64(w) / float64(time.Millisecond)
		st.Skipped = sk
	}
	for j, c := range tr.carriers {
		cs := CarrierStat{
			Name:       c.opt.Carrier.Name(),
			Kind:       c.opt.Kind,
			Group:      c.opt.Group,
			Started:    c.started.Load(),
			CapBps:     c.opt.CapBps,
			CapPPS:     c.opt.CapPPS,
			SentB:      c.sentB.Load(),
			RecvB:      c.recvB.Load(),
			LastRecvMs: c.lastRecv.Load(),
		}
		if v, ok := c.lastErr.Load().(string); ok {
			cs.LastErr = v
			cs.LastFail = c.lastFail.Load()
		}
		if b := c.opt.Budget; b != nil {
			cs.BudgetUsed, cs.BudgetLimit, cs.Resting = b.Used(), b.Limit(), b.Spent()
		}
		if s != nil {
			p := s.paths[j]
			rate, del, loss := p.snapshot()
			cs.RateBps, cs.DeliveredBps, cs.LossPct = int64(rate), int64(del), loss*100
			cs.RTTMs = p.srtt.Load() / int64(time.Millisecond)
			cs.Down, cs.Stalled = p.down.Load(), p.stalled.Load()
			cs.Up = s.sendable(j)
		} else {
			cs.Up = cs.Started && c.opt.Carrier.Up()
		}
		st.Carriers = append(st.Carriers, cs)
	}
	return st
}
