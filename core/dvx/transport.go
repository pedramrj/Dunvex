// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package dvx

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"math"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

// Transport is the net.PacketConn kcp runs over: it owns the carriers, does
// the handshake, and moves kcp's packets as protected records. A responder
// keeps one session per initiator; each session appears to kcp as its own
// address.
type Transport struct {
	cfg      Config
	role     Role
	pr       params
	carriers []*carrier

	inq       chan inPkt
	closed    chan struct{}
	closeOnce sync.Once
	standby   atomic.Bool
	rdl       atomic.Int64 // read deadline, unix ns (0 = none)

	// initiator
	cur         atomic.Pointer[sess]
	hsMu        sync.Mutex
	pending     []*pendingInit
	sid         [sidLen]byte
	established chan struct{}
	estOnce     sync.Once

	// responder: sessions the initiator has confirmed (by sending a record),
	// and answered handshakes still waiting for that first record
	mu       sync.RWMutex
	sessions map[[sidLen]byte]*sess
	cands    map[[sidLen]byte][]*sess
	last     atomic.Pointer[sess]
	seenMu   sync.Mutex
	seen     map[string]time.Time

	hintMu   sync.Mutex
	lastHint string
}

type inPkt struct {
	b    []byte
	addr net.Addr
}

type sessionAddr [sidLen]byte

func (a sessionAddr) Network() string { return "dvx" }
func (a sessionAddr) String() string  { return "dvx-" + hex.EncodeToString(a[:]) }

type carrier struct {
	opt      CarrierOpt
	idx      int
	started  atomic.Bool
	sentB    atomic.Int64
	recvB    atomic.Int64
	lastErr  atomic.Value // string
	lastFail atomic.Int64
	lastRecv atomic.Int64 // unix ms of the last authenticated frame
}

func (c *carrier) fail(err error) {
	c.lastErr.Store(err.Error())
	c.lastFail.Store(time.Now().Unix())
}

type srcBox struct{ src any }

func newTransport(role Role, cfg Config) *Transport {
	tr := &Transport{
		cfg:         cfg,
		role:        role,
		pr:          deriveParams(cfg.PSK, dataHdr+cfg.MaxFrame),
		inq:         make(chan inPkt, 8192),
		closed:      make(chan struct{}),
		established: make(chan struct{}),
		sessions:    map[[sidLen]byte]*sess{},
		cands:       map[[sidLen]byte][]*sess{},
		seen:        map[string]time.Time{},
	}
	tr.standby.Store(cfg.Standby)
	for i, o := range cfg.Carriers {
		tr.carriers = append(tr.carriers, &carrier{opt: o, idx: i})
	}
	return tr
}

// start starts every carrier; a carrier that fails to start is left out (and
// shows its error in the stats) unless all of them fail.
func (tr *Transport) start() error {
	var firstErr error
	ok := 0
	for i, c := range tr.carriers {
		j := i
		if err := c.opt.Carrier.Start(func(frame []byte, src any) { tr.feed(j, frame, src) }); err != nil {
			c.fail(err)
			if firstErr == nil {
				firstErr = err
			}
			tr.cfg.logf("dvx: carrier %s did not start: %v", c.opt.Kind, err)
			continue
		}
		c.started.Store(true)
		ok++
	}
	if ok == 0 {
		return firstErr
	}
	if tr.role == Responder {
		go tr.janitor()
	}
	return nil
}

// feed takes one frame from carrier j.
func (tr *Transport) feed(j int, frame []byte, src any) {
	select {
	case <-tr.closed:
		return
	default:
	}
	if tr.role == Initiator {
		if s := tr.cur.Load(); s != nil {
			if pt, err := s.rec.open(frame); err == nil {
				s.onFrame(j, pt, src, len(frame))
				return
			} else if err == errReplay {
				return
			}
		}
		tr.tryResp(j, frame, src)
		return
	}
	last := tr.last.Load()
	if last != nil && !last.isClosed() {
		if pt, err := last.rec.open(frame); err == nil {
			last.onFrame(j, pt, src, len(frame))
			return
		} else if err == errReplay {
			return
		}
	}
	var hit *sess
	var pt []byte
	replay := false
	try := func(s *sess) bool {
		if s == last || s.isClosed() {
			return false
		}
		p, err := s.rec.open(frame)
		if err == nil {
			hit, pt = s, p
			return true
		}
		if err == errReplay {
			replay = true
			return true
		}
		return false
	}
	tr.mu.RLock()
	found := false
	for _, s := range tr.sessions {
		if found = try(s); found {
			break
		}
	}
	if !found {
	cands:
		for _, l := range tr.cands {
			for _, s := range l {
				if found = try(s); found {
					break cands
				}
			}
		}
	}
	tr.mu.RUnlock()
	if replay {
		return
	}
	if hit != nil {
		tr.last.Store(hit)
		hit.onFrame(j, pt, src, len(frame))
		return
	}
	tr.tryInit(j, frame, src)
}

// tryInit answers a valid Init once, on the carrier it came in on. The answer
// becomes a candidate session; the candidate the initiator then uses (its
// first record proves which Resp it took) is confirmed and the rest dropped.
// The initiator sends a distinct Init on every carrier, so a carrier whose
// return path is blocked does not stall the handshake, and no Init is ever
// answered twice: replays, however soon, get silence.
func (tr *Transport) tryInit(j int, frame []byte, src any) {
	if len(frame) < hsHead+hsPayload+tagLen {
		return
	}
	key := string(frame[:hsHead])
	tr.seenMu.Lock()
	_, dup := tr.seen[key]
	tr.seenMu.Unlock()
	if dup {
		return // a replayed Init gets no answer, ever
	}
	ai, ok := parseInit(tr.cfg.PSK, tr.cfg.Static, frame)
	if !ok {
		return // junk, a probe, or a stale Init: silence
	}
	tr.seenMu.Lock()
	if _, dup := tr.seen[key]; dup {
		tr.seenMu.Unlock()
		return
	}
	tr.seen[key] = time.Now().Add(2 * clockSkew)
	tr.seenMu.Unlock()
	tr.mu.RLock()
	_, live := tr.sessions[ai.sid]
	tr.mu.RUnlock()
	if live {
		return // a late copy of a handshake that already finished
	}
	wire, rec, err := makeResp(tr.cfg.PSK, ai, tr.pr)
	if err != nil {
		return
	}
	s := newSess(tr, ai.sid, rec)
	tr.mu.Lock()
	l := append(tr.cands[ai.sid], s)
	var drop []*sess
	if len(l) > maxCands {
		drop, l = l[:len(l)-maxCands], l[len(l)-maxCands:]
	}
	tr.cands[ai.sid] = l
	tr.mu.Unlock()
	for _, o := range drop {
		o.close()
	}
	tr.last.Store(s)
	s.bindPeer(j, src)
	c := tr.carriers[j]
	if ps, ok := c.opt.Carrier.(PeerSender); ok {
		err = ps.SendTo(wire, src)
	} else {
		err = c.opt.Carrier.Send(wire)
	}
	if err != nil {
		c.fail(err)
	}
}

// maxCands bounds the answered handshakes kept per session id.
const maxCands = 16

// confirm makes s the session for its id once the initiator has used it.
func (tr *Transport) confirm(s *sess) {
	tr.mu.Lock()
	others := tr.cands[s.sid]
	delete(tr.cands, s.sid)
	old := tr.sessions[s.sid]
	tr.sessions[s.sid] = s
	tr.mu.Unlock()
	for _, o := range others {
		if o != s {
			o.close()
		}
	}
	if old != nil && old != s {
		old.close()
	}
	s.run()
	if old == nil {
		tr.announce(s)
	}
	tr.cfg.logf("dvx: session %x accepted", s.sid[:4])
}

// convFor is the kcp conversation id of a session: both ends derive it from
// the session id, so the responder can open the kcp session before the
// initiator has sent a single kcp packet.
func convFor(sid [sidLen]byte) uint32 { return binary.LittleEndian.Uint32(sid[:4]) }

// announce hands the responder's kcp listener one window-size packet (kcp's
// "tell my window", which changes nothing) for a new session, so the session
// is accepted at once: the relay can open streams to the server abroad before
// the server has anything to say.
func (tr *Transport) announce(s *sess) {
	var p [24]byte
	binary.LittleEndian.PutUint32(p[0:4], convFor(s.sid))
	p[4] = 84 // IKCP_CMD_WINS
	w := tr.cfg.Window
	if w > 0xffff {
		w = 0xffff
	}
	binary.LittleEndian.PutUint16(p[6:8], uint16(w))
	select {
	case tr.inq <- inPkt{b: p[:], addr: s.addr}:
	default:
	}
}

func (tr *Transport) tryResp(j int, frame []byte, src any) {
	tr.hsMu.Lock()
	defer tr.hsMu.Unlock()
	if tr.cur.Load() != nil {
		return
	}
	for _, p := range tr.pending {
		rec, ok := openResp(tr.cfg.PSK, p, frame)
		if !ok {
			continue
		}
		s := newSess(tr, p.sid, rec)
		s.confirmed.Store(true)
		tr.cur.Store(s)
		tr.pending = nil
		s.bindPeer(j, src)
		s.run()
		tr.estOnce.Do(func() { close(tr.established) })
		tr.cfg.logf("dvx: session %x established on %s", p.sid[:4], tr.carriers[j].opt.Kind)
		return
	}
}

// handshake sends Inits (a fresh ephemeral key each round, on every carrier
// that is up) until a Resp arrives or the context ends.
func (tr *Transport) handshake(ctx context.Context) error {
	randFill(tr.sid[:])
	for {
		sent := 0
		for _, c := range tr.carriers {
			if !c.started.Load() || !c.opt.Carrier.Up() {
				continue
			}
			p, err := makeInit(tr.cfg.PSK, tr.cfg.ServerPub, tr.sid, tr.pr)
			if err != nil {
				return err
			}
			tr.hsMu.Lock()
			tr.pending = append(tr.pending, p)
			if len(tr.pending) > 32 {
				tr.pending = tr.pending[len(tr.pending)-32:]
			}
			tr.hsMu.Unlock()
			if err := c.opt.Carrier.Send(p.wire); err != nil {
				c.fail(err)
				continue
			}
			sent++
		}
		wait := time.Duration(700+randInt(600)) * time.Millisecond
		if sent == 0 {
			wait = 300 * time.Millisecond
		}
		t := time.NewTimer(wait)
		select {
		case <-tr.established:
			t.Stop()
			return nil
		case <-tr.closed:
			t.Stop()
			return net.ErrClosed
		case <-ctx.Done():
			t.Stop()
			if ctx.Err() == context.DeadlineExceeded {
				return errTimeout
			}
			return ctx.Err()
		case <-t.C:
		}
	}
}

func (tr *Transport) hintPeers(from int, src any) {
	pi, ok := src.(PeerIPer)
	if !ok {
		return
	}
	ip := pi.PeerIP()
	if ip == nil {
		return
	}
	s := ip.String()
	tr.hintMu.Lock()
	same := s == tr.lastHint
	tr.lastHint = s
	tr.hintMu.Unlock()
	if same {
		return
	}
	for i, c := range tr.carriers {
		if i == from {
			continue
		}
		if h, ok := c.opt.Carrier.(PeerHinter); ok {
			h.HintPeer(ip)
		}
	}
}

// janitor drops responder sessions that have been silent for ten minutes and
// forgets old Init keys.
func (tr *Transport) janitor() {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-tr.closed:
			return
		case now := <-t.C:
			tr.seenMu.Lock()
			for k, exp := range tr.seen {
				if now.After(exp) {
					delete(tr.seen, k)
				}
			}
			tr.seenMu.Unlock()
			tr.mu.Lock()
			for sid, s := range tr.sessions {
				if now.Sub(time.Unix(0, s.lastIn.Load())) > 10*time.Minute {
					delete(tr.sessions, sid)
					s.close()
				}
			}
			for sid, l := range tr.cands {
				keep := l[:0]
				for _, s := range l {
					if now.Sub(s.created) > time.Minute {
						s.close()
					} else {
						keep = append(keep, s)
					}
				}
				if len(keep) == 0 {
					delete(tr.cands, sid)
				} else {
					tr.cands[sid] = keep
				}
			}
			tr.mu.Unlock()
		}
	}
}

func (tr *Transport) sessFor(addr net.Addr) *sess {
	if tr.role == Initiator {
		return tr.cur.Load()
	}
	a, ok := addr.(sessionAddr)
	if !ok {
		return nil
	}
	if s := tr.last.Load(); s != nil && s.sid == a && s.confirmed.Load() && !s.isClosed() {
		return s
	}
	tr.mu.RLock()
	defer tr.mu.RUnlock()
	return tr.sessions[a]
}

// primary is the session the stats describe.
func (tr *Transport) primary() *sess {
	if tr.role == Initiator {
		return tr.cur.Load()
	}
	return tr.last.Load()
}

// ---------------------------------------------------------------- net.PacketConn

func (tr *Transport) WriteTo(p []byte, addr net.Addr) (int, error) {
	select {
	case <-tr.closed:
		return 0, net.ErrClosed
	default:
	}
	if s := tr.sessFor(addr); s != nil {
		s.queueData(p)
	}
	return len(p), nil
}

func (tr *Transport) ReadFrom(p []byte) (int, net.Addr, error) {
	var tc <-chan time.Time
	if dl := tr.rdl.Load(); dl != 0 {
		d := time.Until(time.Unix(0, dl))
		if d <= 0 {
			return 0, nil, timeoutErr{}
		}
		t := time.NewTimer(d)
		defer t.Stop()
		tc = t.C
	}
	select {
	case pk := <-tr.inq:
		n := copy(p, pk.b)
		return n, pk.addr, nil
	case <-tr.closed:
		return 0, nil, net.ErrClosed
	case <-tc:
		return 0, nil, timeoutErr{}
	}
}

func (tr *Transport) Close() error {
	tr.closeOnce.Do(func() {
		close(tr.closed)
		tr.mu.Lock()
		for _, s := range tr.sessions {
			s.close()
		}
		for _, l := range tr.cands {
			for _, s := range l {
				s.close()
			}
		}
		tr.mu.Unlock()
		if s := tr.cur.Load(); s != nil {
			s.close()
		}
		for _, c := range tr.carriers {
			c.opt.Carrier.Close()
		}
	})
	return nil
}

func (tr *Transport) LocalAddr() net.Addr { return sessionAddr{} }
func (tr *Transport) SetDeadline(t time.Time) error {
	return tr.SetReadDeadline(t)
}
func (tr *Transport) SetWriteDeadline(time.Time) error { return nil }
func (tr *Transport) SetReadDeadline(t time.Time) error {
	if t.IsZero() {
		tr.rdl.Store(0)
	} else {
		tr.rdl.Store(t.UnixNano())
	}
	return nil
}

type timeoutErr struct{}

func (timeoutErr) Error() string   { return "dvx: read deadline exceeded" }
func (timeoutErr) Timeout() bool   { return true }
func (timeoutErr) Temporary() bool { return true }

// SetStandby switches between active probing (~1 s, per-install mean) and
// standby (one probe every 5–60 s per carrier).
func (tr *Transport) SetStandby(on bool) {
	tr.standby.Store(on)
	kick := func(s *sess) {
		if s == nil {
			return
		}
		select {
		case s.kick <- struct{}{}:
		default:
		}
	}
	kick(tr.cur.Load())
	tr.mu.RLock()
	for _, s := range tr.sessions {
		kick(s)
	}
	tr.mu.RUnlock()
}

// ---------------------------------------------------------------- session

type rcount struct {
	frames atomic.Uint32
	bytes  atomic.Uint64
}

type sess struct {
	tr    *Transport
	sid   [sidLen]byte
	addr  sessionAddr
	rec   *recState
	paths []*path
	peers []atomic.Value // srcBox per local carrier

	sendq    chan []byte
	ctlq     chan []byte // kcp control packets: sent first, never held back
	qmu      sync.Mutex
	queued   map[uint32]int     // kcp PUSH sequence numbers waiting in sendq
	departed [depSlots]depEntry // when each kcp segment last left
	wake     chan struct{}
	kick     chan struct{}
	dseq     atomic.Uint32
	fecMu    sync.Mutex
	fenc     fecEnc
	fecDL    atomic.Int64
	fdec     *fecDec
	ro       *reorder
	gapCh    chan struct{}
	lossBit  atomic.Uint64 // float64 bits: smoothed peer-reported loss
	parity   atomic.Int64

	recv     [256]rcount
	seenC    [4]atomic.Uint64
	repDirty atomic.Bool
	repSeq   atomic.Uint32
	repMu    sync.Mutex
	repLast  uint16
	repHave  bool
	lastIn   atomic.Int64

	recovered   atomic.Int64
	dupDrop     atomic.Int64
	lastReprobe atomic.Int64
	created     time.Time
	// starveFastFor bounds the fast failover re-probe spell (see probeLoop). Set
	// once in newSess, before the goroutines start, and read-only after, so
	// probeLoop reads it without synchronisation.
	starveFastFor time.Duration
	confirmed     atomic.Bool
	dead          atomic.Bool
	closed        chan struct{}
	closeOnce     sync.Once
	runOnce       sync.Once
}

func newSess(tr *Transport, sid [sidLen]byte, rec *recState) *sess {
	s := &sess{
		tr:      tr,
		sid:     sid,
		addr:    sessionAddr(sid),
		rec:     rec,
		peers:   make([]atomic.Value, len(tr.carriers)),
		sendq:   make(chan []byte, 1024),
		ctlq:    make(chan []byte, 2048),
		queued:  map[uint32]int{},
		wake:    make(chan struct{}, 1),
		kick:    make(chan struct{}, 1),
		fdec:    newFecDec(),
		gapCh:   make(chan struct{}, 1),
		closed:  make(chan struct{}),
		created: time.Now(),
		// Immutable per-session copy of the fast-re-probe bound, taken before
		// run() starts probeLoop; keeps the window off any shared package state.
		starveFastFor: tr.cfg.starveFastFor,
	}
	for i, c := range tr.carriers {
		s.paths = append(s.paths, newPath(i, c.opt, tr.cfg.InitRate))
	}
	s.lastIn.Store(time.Now().UnixNano())
	s.ro = newReorder(tr.cfg.ReorderMax, func(p []byte) {
		select {
		case tr.inq <- inPkt{b: p, addr: s.addr}:
		default: // kcp is behind: drop, it retransmits
		}
	})
	return s
}

func (s *sess) run() {
	s.runOnce.Do(func() {
		go s.sendLoop()
		go s.probeLoop()
		go s.reportLoop()
		go s.reorderLoop()
	})
}

func (s *sess) close() {
	s.closeOnce.Do(func() {
		s.dead.Store(true)
		close(s.closed)
	})
}

func (s *sess) isClosed() bool { return s.dead.Load() }

func (s *sess) peer(j int) any {
	if v, ok := s.peers[j].Load().(srcBox); ok {
		return v.src
	}
	return nil
}

func (s *sess) bindPeer(j int, src any) {
	if src == nil {
		return
	}
	s.peers[j].Store(srcBox{src: src})
	c := s.tr.carriers[j]
	if _, multi := c.opt.Carrier.(PeerSender); !multi || s.tr.role == Initiator {
		c.opt.Carrier.SetPeer(src)
	}
	s.tr.hintPeers(j, src)
}

func (s *sess) sendable(j int) bool {
	c := s.tr.carriers[j]
	if !c.started.Load() || !c.opt.Carrier.Up() {
		return false
	}
	p := s.paths[j]
	if p.down.Load() || p.stalled.Load() {
		return false
	}
	return s.tr.role == Initiator || s.peer(j) != nil
}

// anySendable reports whether any carrier can carry data right now. When none
// can, a down carrier is worth probing hard: it may be the session's only way
// back.
func (s *sess) anySendable() bool {
	for j := range s.paths {
		if s.sendable(j) {
			return true
		}
	}
	return false
}

func (s *sess) probeable(j int) bool {
	c := s.tr.carriers[j]
	if !c.started.Load() || !c.opt.Carrier.Up() {
		return false
	}
	return s.tr.role == Initiator || s.peer(j) != nil
}

func (s *sess) peerLoss() float64 { return math.Float64frombits(s.lossBit.Load()) }

func (s *sess) updateLoss() {
	var num, den float64
	for j, p := range s.paths {
		if !s.sendable(j) {
			continue
		}
		rate, loss := p.fecLoss()
		num += loss * rate
		den += rate
	}
	l := 0.0
	if den > 0 {
		l = num / den
	}
	s.lossBit.Store(math.Float64bits(l))
}

// onFrame handles one authenticated inner frame that arrived on carrier j.
func (s *sess) onFrame(j int, pt []byte, src any, wireLen int) {
	if s.tr.role == Responder && !s.confirmed.Load() && s.confirmed.CompareAndSwap(false, true) {
		s.tr.confirm(s)
	}
	now := time.Now()
	s.lastIn.Store(now.UnixNano())
	c := s.tr.carriers[j]
	c.recvB.Add(int64(wireLen))
	c.lastRecv.Store(now.UnixMilli())
	if c.opt.Budget != nil {
		c.opt.Budget.Add(wireLen)
	}
	s.bindPeer(j, src)
	if len(pt) < 2 {
		return
	}
	ci := int(pt[1])
	s.recv[ci].frames.Add(1)
	s.recv[ci].bytes.Add(uint64(wireLen))
	s.seenC[ci/64].Or(1 << (ci % 64))
	// A report alone never triggers a report back, and in standby neither do
	// probes: an idle session then costs one probe and one answer per carrier
	// every 5–60 s, nothing more.
	if pt[0] != fReport && (!s.tr.standby.Load() || (pt[0] != fProbe && pt[0] != fPong)) {
		s.repDirty.Store(true)
	}
	switch pt[0] {
	case fData:
		if len(pt) < dataHdr {
			return
		}
		n := int(binary.BigEndian.Uint16(pt[6:8]))
		if dataHdr+n > len(pt) {
			return
		}
		dseq := binary.BigEndian.Uint32(pt[2:6])
		payload := pt[dataHdr : dataHdr+n]
		if s.tr.cfg.FEC == FECAuto {
			for _, r := range s.fdec.onData(dseq, payload, now) {
				s.recovered.Add(1)
				s.push(r.dseq, r.payload, now)
			}
		}
		s.push(dseq, payload, now)
	case fCtl:
		if len(pt) < ctlHdr {
			return
		}
		n := int(binary.BigEndian.Uint16(pt[2:4]))
		if ctlHdr+n > len(pt) {
			return
		}
		select {
		case s.tr.inq <- inPkt{b: append([]byte(nil), pt[ctlHdr:ctlHdr+n]...), addr: s.addr}:
		default:
		}
	case fParity:
		if len(pt) < parityHdr {
			return
		}
		g0 := binary.BigEndian.Uint32(pt[2:6])
		k, m, jj := int(pt[6]), int(pt[7]), int(pt[8])
		sl := int(binary.BigEndian.Uint16(pt[9:11]))
		if parityHdr+sl > len(pt) {
			return
		}
		for _, r := range s.fdec.onParity(g0, k, m, jj, pt[parityHdr:parityHdr+sl], now) {
			s.recovered.Add(1)
			s.push(r.dseq, r.payload, now)
		}
	case fProbe:
		if len(pt) < probeLen {
			return
		}
		pong := putProbe(fPong, int(pt[2]), binary.BigEndian.Uint32(pt[3:7]), int64(binary.BigEndian.Uint64(pt[7:15])))
		s.sendOn(j, pong, now)
	case fPong:
		if len(pt) < probeLen {
			return
		}
		if pi := int(pt[2]); pi < len(s.paths) {
			s.paths[pi].onPong(int64(binary.BigEndian.Uint64(pt[7:15])), now)
		}
	case fReport:
		if len(pt) < reportHdr {
			return
		}
		rseq := binary.BigEndian.Uint16(pt[2:4])
		s.repMu.Lock()
		if s.repHave && int16(rseq-s.repLast) <= 0 {
			s.repMu.Unlock()
			return // the copy sent on a second carrier, or an old report
		}
		s.repHave, s.repLast = true, rseq
		s.repMu.Unlock()
		rts := binary.BigEndian.Uint32(pt[4:8])
		n := int(pt[8])
		b := pt[reportHdr:]
		for i := 0; i < n && len(b) >= reportEnt; i++ {
			pi := int(b[0])
			frames := binary.BigEndian.Uint32(b[1:5])
			var bb [8]byte
			copy(bb[2:], b[5:11])
			bytes := binary.BigEndian.Uint64(bb[:])
			if pi < len(s.paths) {
				s.paths[pi].onReport(frames, bytes, rts, now)
			}
			b = b[reportEnt:]
		}
		s.updateLoss()
	}
}

func (s *sess) push(dseq uint32, payload []byte, now time.Time) {
	s.ro.push(dseq, payload, now)
	// Wake the reorder loop whenever a frame is left buffered, not only on the
	// empty->non-empty edge. The loop drains the buffer and then parks on gapCh,
	// so a frame that lands just as it parks would otherwise sit there unseen: the
	// reorder loop is the only thing that ticks a real gap out (a dvx frame lost on
	// a blocked carrier never arrives, since its kcp payload is retransmitted under
	// a fresh sequence), so a missed wakeup froze the stream until the deadline.
	// Over-signalling is harmless: gapCh is buffered to one and the loop coalesces.
	s.ro.mu.Lock()
	gap := len(s.ro.buf) > 0
	s.ro.mu.Unlock()
	if gap {
		select {
		case s.gapCh <- struct{}{}:
		default:
		}
	}
}

// queueData is kcp's write: number the frame, add it to the FEC group, queue it.
// A kcp retransmission of segments that are all still waiting in the queue is
// dropped: kcp starts its retransmit timer when it hands a segment over, not
// when the pacer lets it go, and resending what has not left yet only feeds
// the queue (the cascade that otherwise wastes most of a congested link).
func (s *sess) queueData(p []byte) {
	sns, pushOnly := kcpPushes(p)
	if len(sns) == 0 {
		// Acks and window updates only: they steer the peer's sender, so they
		// skip the data queue, the FEC groups and the peer's reorder buffer.
		select {
		case s.ctlq <- putCtl(p):
		default: // flooded: a later ack covers this one
		}
		select {
		case s.wake <- struct{}{}:
		default:
		}
		return
	}
	if len(sns) > 0 {
		now := time.Now().UnixNano()
		floor := int64(s.rtFloor())
		s.qmu.Lock()
		dup := pushOnly
		if dup {
			for _, sn := range sns {
				if s.queued[sn] > 0 {
					continue // the original has not left yet
				}
				if e := s.departed[sn%depSlots]; e.sn == sn && e.t != 0 && now-e.t < s.ackDue(e.pi, floor) {
					continue // it left less than a round trip ago: no ack can be due
				}
				dup = false
				break
			}
		}
		if !dup {
			for _, sn := range sns {
				s.queued[sn]++
			}
		}
		s.qmu.Unlock()
		if dup {
			s.dupDrop.Add(1)
			return
		}
	}
	dseq := s.dseq.Add(1) - 1
	inner := putData(dseq, p)
	var parity [][]byte
	if s.tr.cfg.FEC == FECAuto {
		now := time.Now()
		loss := s.peerLoss()
		s.fecMu.Lock()
		k := groupK(loss)
		if s.fenc.open() || parityFor(k, loss) > 0 {
			opened := !s.fenc.open()
			if s.fenc.add(dseq, p, k, now) {
				parity = s.fenc.finish(parityFor(len(s.fenc.shards), loss))
				s.fecDL.Store(0)
			} else if opened {
				s.fecDL.Store(s.fenc.deadline.UnixNano())
				select {
				case s.wake <- struct{}{}:
				default:
				}
			}
		}
		s.fecMu.Unlock()
	}
	s.enqueue(inner)
	for _, f := range parity {
		s.parity.Add(1)
		s.enqueue(f)
	}
}

func (s *sess) enqueue(f []byte) {
	select {
	case s.sendq <- f:
		return
	default:
	}
	t := time.NewTimer(100 * time.Millisecond)
	defer t.Stop()
	select {
	case s.sendq <- f:
	case <-t.C: // the carriers are saturated: drop, kcp retransmits
		s.dequeued(f, -1)
	case <-s.closed:
	}
}

// depSlots is the size of the ring that remembers when segments left.
const depSlots = 8192

type depEntry struct {
	sn uint32
	t  int64
	pi int // the carrier it left on
}

// rtFloor is the shortest time in which an ack can come back: the smallest
// recent round trip over the carriers that can send, plus a margin. Zero while
// no carrier has been measured.
func (s *sess) rtFloor() time.Duration {
	var m int64
	for j, p := range s.paths {
		if !s.sendable(j) {
			continue
		}
		if r := p.rtprop.Load(); r > 0 && (m == 0 || r < m) {
			m = r
		}
	}
	if m == 0 {
		return 0
	}
	return time.Duration(m) + 10*time.Millisecond
}

// ackDue is how long after a segment left on carrier pi its ack can be
// expected: that carrier's smoothed round trip with a quarter of margin, and
// never less than floor.
func (s *sess) ackDue(pi int, floor int64) int64 {
	d := floor
	if pi >= 0 && pi < len(s.paths) {
		if r := s.paths[pi].srtt.Load(); r > 0 {
			if v := r + r/4 + int64(10*time.Millisecond); v > d {
				d = v
			}
		}
	}
	return d
}

// dequeued forgets the kcp segments of a data frame that left the queue, and
// remembers when (and on which carrier, pi ≥ 0) they left if they were sent.
func (s *sess) dequeued(inner []byte, pi int) {
	sent := pi >= 0
	if len(inner) < dataHdr || inner[0] != fData {
		return
	}
	n := int(binary.BigEndian.Uint16(inner[6:8]))
	if dataHdr+n > len(inner) {
		return
	}
	sns, _ := kcpPushes(inner[dataHdr : dataHdr+n])
	if len(sns) == 0 {
		return
	}
	now := time.Now().UnixNano()
	s.qmu.Lock()
	for _, sn := range sns {
		if c := s.queued[sn]; c <= 1 {
			delete(s.queued, sn)
		} else {
			s.queued[sn] = c - 1
		}
		if sent {
			s.departed[sn%depSlots] = depEntry{sn: sn, t: now, pi: pi}
		}
	}
	s.qmu.Unlock()
}

// kcpPushes lists the sequence numbers of the data (PUSH) segments in one kcp
// packet, and whether the packet holds nothing else.
func kcpPushes(p []byte) (sns []uint32, pushOnly bool) {
	const overhead = 24
	pushOnly = true
	for len(p) >= overhead {
		cmd := p[4]
		ln := int(binary.LittleEndian.Uint32(p[20:24]))
		if ln < 0 || overhead+ln > len(p) {
			return nil, false
		}
		if cmd == 81 { // IKCP_CMD_PUSH
			sns = append(sns, binary.LittleEndian.Uint32(p[12:16]))
		} else {
			pushOnly = false
		}
		p = p[overhead+ln:]
	}
	if len(p) != 0 {
		pushOnly = false
	}
	return sns, pushOnly
}

func (s *sess) flushFEC(now time.Time) {
	s.fecMu.Lock()
	var parity [][]byte
	if s.fenc.open() && !now.Before(s.fenc.deadline) {
		parity = s.fenc.finish(parityFor(len(s.fenc.shards), s.peerLoss()))
		s.fecDL.Store(0)
	}
	s.fecMu.Unlock()
	for _, f := range parity {
		s.parity.Add(1)
		s.transmit(f)
	}
}

func (s *sess) sendLoop() {
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	for {
		var tc <-chan time.Time
		if dl := s.fecDL.Load(); dl != 0 {
			d := time.Until(time.Unix(0, dl))
			if d < 0 {
				d = 0
			}
			timer.Reset(d)
			tc = timer.C
		}
		select {
		case f := <-s.ctlq:
			s.sendCtl(f)
			continue
		default:
		}
		select {
		case f := <-s.ctlq:
			s.sendCtl(f)
		case f := <-s.sendq:
			if tc != nil && !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			s.dequeued(f, s.transmit(f))
		case now := <-tc:
			s.flushFEC(now)
		case <-s.wake:
			if tc != nil && !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		case <-s.closed:
			return
		}
	}
}

// sendCtl sends a control frame at once on the fastest carrier (always the
// same one while it is fastest, so acks keep their order), charging the pacer
// without waiting for it: the debt delays data instead.
func (s *sess) sendCtl(inner []byte) {
	if j, _ := s.fastest2(); j >= 0 {
		s.sendOn(j, inner, time.Now())
	}
}

// transmit sends one queued frame on the carrier on which it is expected to
// arrive first, waiting for the pacer when every carrier is at its rate.
// It returns the carrier used, or -1.
func (s *sess) transmit(inner []byte) int {
	n := s.tr.pr.padTo(len(inner)) + hdrLen + tagLen
	giveUp := time.Now().Add(300 * time.Millisecond)
	for {
		now := time.Now()
		j, wait := s.choose(n, now)
		if j < 0 {
			s.reprobe(now)
			if now.After(giveUp) {
				return -1 // nothing can carry it now: kcp retransmits
			}
			if !s.sleep(5 * time.Millisecond) {
				return -1
			}
			continue
		}
		if wait > 0 {
			if wait > 50*time.Millisecond {
				wait = 50 * time.Millisecond
			}
			if !s.sleep(wait) {
				return -1
			}
			continue
		}
		if !s.sendOn(j, inner, now) {
			return -1
		}
		return j
	}
}

func (s *sess) sleep(d time.Duration) bool {
	if d < 200*time.Microsecond {
		d = 200 * time.Microsecond
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-s.closed:
		return false
	}
}

// choose picks the carrier with the earliest expected arrival: time until its
// pacer allows n bytes plus half its round trip, nudged by priority and by how
// worn its endpoint's budget is. Waiting for a busy carrier is worth it only
// when it beats an idle one by a real margin (10% + 3 ms): otherwise the
// sender would serialise on one carrier while the others sit idle (the idea
// of ECF, earliest completion first, for paths of unequal speed). Carriers
// whose budget is spent are used only when nothing else can send.
func (s *sess) choose(n int, now time.Time) (int, time.Duration) {
	best, idle := -1, -1
	var bestArr, idleArr, bestWait time.Duration
	for pass := 0; pass < 2 && best < 0; pass++ {
		for j, p := range s.paths {
			if !s.sendable(j) {
				continue
			}
			c := s.tr.carriers[j]
			resting := c.opt.Budget != nil && c.opt.Budget.Spent()
			if (pass == 0) == resting {
				continue
			}
			w := p.availIn(n, now)
			owd := time.Duration(p.srtt.Load() / 2)
			if owd <= 0 {
				owd = 100 * time.Millisecond
			}
			arr := w + owd - time.Duration(c.opt.Priority)*2*time.Millisecond + time.Duration(wear(c.opt.Budget))*time.Millisecond
			if best < 0 || arr < bestArr {
				best, bestArr, bestWait = j, arr, w
			}
			if w == 0 && (idle < 0 || arr < idleArr) {
				idle, idleArr = j, arr
			}
		}
	}
	if idle >= 0 && idle != best && idleArr <= bestArr+bestArr/10+3*time.Millisecond {
		return idle, 0
	}
	return best, bestWait
}

// sendOn seals and sends one inner frame on carrier j.
func (s *sess) sendOn(j int, inner []byte, now time.Time) bool {
	inner[1] = byte(j)
	frame := s.rec.seal(pad(inner, s.tr.pr))
	c := s.tr.carriers[j]
	var err error
	if ps, ok := c.opt.Carrier.(PeerSender); ok && s.tr.role == Responder {
		src := s.peer(j)
		if src == nil {
			return false
		}
		err = ps.SendTo(frame, src)
	} else {
		err = c.opt.Carrier.Send(frame)
	}
	s.paths[j].consume(len(frame), now)
	if err != nil {
		c.fail(err)
		return false
	}
	c.sentB.Add(int64(len(frame)))
	if c.opt.Budget != nil {
		c.opt.Budget.Add(len(frame))
	}
	return true
}

// reprobe asks the probe loop to probe every carrier now (at most every
// 200 ms): nothing can carry data, and a carrier that came back should be
// found at once, not at its next scheduled probe.
func (s *sess) reprobe(now time.Time) {
	if last := s.lastReprobe.Load(); now.UnixNano()-last < int64(200*time.Millisecond) {
		return
	}
	s.lastReprobe.Store(now.UnixNano())
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

func (s *sess) probeInterval() time.Duration {
	if s.tr.standby.Load() {
		return time.Duration(5000+randInt(55000)) * time.Millisecond
	}
	base := s.tr.pr.probeBase
	return base/2 + time.Duration(randInt(int(base/time.Millisecond)+1))*time.Millisecond
}

func (s *sess) probeLoop() {
	t := time.NewTimer(0)
	defer t.Stop()
	// starvedSince is when the current spell with no sendable carrier began, or
	// zero while some carrier can send; it bounds the fast re-probe cadence below.
	var starvedSince time.Time
	for {
		select {
		case <-s.closed:
			return
		case <-s.kick:
			for _, p := range s.paths {
				p.nextProbe = time.Time{}
			}
		case <-t.C:
		}
		now := time.Now()
		// When no carrier can send, a down one may be the session's only way
		// back, so probe it hard — but only for a bounded spell. Past that a long
		// blackout would just burn per-address budget and battery on a cadence
		// every install shares, for no gain once the first seconds have passed, so
		// fall back to the normal, per-install-randomised interval. A carrier
		// coming back ends the spell and arms it again for the next one.
		fastStarve := false
		if s.anySendable() {
			starvedSince = time.Time{}
		} else {
			if starvedSince.IsZero() {
				starvedSince = now
			}
			fastStarve = now.Sub(starvedSince) < s.starveFastFor
		}
		next := now.Add(5 * time.Second)
		for j, p := range s.paths {
			if p.nextProbe.IsZero() {
				p.nextProbe = now.Add(time.Duration(randInt(200)) * time.Millisecond)
			}
			if !now.Before(p.nextProbe) {
				if s.probeable(j) {
					if p.probeAt.Load() > p.pongAt.Load() {
						if p.misses.Add(1) >= 3 {
							p.down.Store(true)
						}
					}
					id := p.probeID.Add(1)
					ts := now.UnixNano()
					p.probeAt.Store(ts)
					probe := putProbe(fProbe, j, id, ts)
					s.sendOn(j, probe, now)
				}
				iv := s.probeInterval()
				if p.down.Load() || p.stalled.Load() {
					// Re-probe a dead carrier quickly for the first several tries, so
					// it is back in use soon after it recovers. Keep probing quickly
					// past that budget while the session is starved and still in the
					// fast spell (see above): a stream with data and no live carrier
					// must find a returning one in milliseconds. Dropping to the slow
					// interval too early is what stalls failover when the active
					// carrier dies and its replacement went down in an earlier round —
					// worst on a starved single-core relay, where the slow interval
					// stretches and nothing else re-probes between kcp retransmits.
					if (p.downProbes < 8 || fastStarve) && !s.tr.standby.Load() {
						if p.downProbes < 8 {
							p.downProbes++
						}
						iv = time.Duration(250+randInt(250)) * time.Millisecond
					}
				} else {
					p.downProbes = 0
				}
				p.nextProbe = now.Add(iv)
			}
			if p.nextProbe.Before(next) {
				next = p.nextProbe
			}
		}
		d := time.Until(next)
		if d < time.Millisecond {
			d = time.Millisecond
		}
		t.Reset(d)
	}
}

// reportLoop tells the peer, every ~200 ms while traffic arrives, how many
// frames and bytes arrived on each of its carriers, stamped with this end's
// clock. Each report goes on the two fastest carriers, so a carrier that has
// just been blocked cannot hide the evidence that it is blocked.
func (s *sess) reportLoop() {
	for {
		d := reportEvery*8/10 + time.Duration(randInt(int(reportEvery*4/10/time.Millisecond)))*time.Millisecond
		if !s.sleep(d) {
			return
		}
		if !s.repDirty.Swap(false) {
			continue
		}
		var entries []byte
		n := 0
		for ci := 0; ci < 256 && n < 64; ci++ {
			if s.seenC[ci/64].Load()&(1<<(ci%64)) == 0 {
				continue
			}
			var e [11]byte
			e[0] = byte(ci)
			binary.BigEndian.PutUint32(e[1:5], s.recv[ci].frames.Load())
			var bb [8]byte
			binary.BigEndian.PutUint64(bb[:], s.recv[ci].bytes.Load())
			copy(e[5:11], bb[2:])
			entries = append(entries, e[:]...)
			n++
		}
		if n == 0 {
			continue
		}
		rep := make([]byte, reportHdr, reportHdr+len(entries))
		rep[0] = fReport
		binary.BigEndian.PutUint16(rep[2:4], uint16(s.repSeq.Add(1)))
		binary.BigEndian.PutUint32(rep[4:8], uint32(time.Since(s.created).Milliseconds()))
		rep[8] = byte(n)
		rep = append(rep, entries...)
		a, b := s.fastest2()
		now := time.Now()
		if a >= 0 {
			s.sendOn(a, append([]byte(nil), rep...), now)
		}
		if b >= 0 {
			s.sendOn(b, rep, now)
		}
	}
}

// fastest2 is the two sendable carriers with the shortest round trip,
// preferring carriers whose budget is not spent: a resting carrier is used
// only to fill a slot no other carrier can.
func (s *sess) fastest2() (int, int) {
	pick := func(resting bool, skip int) int {
		best := -1
		var br int64
		for j, p := range s.paths {
			if j == skip || !s.sendable(j) {
				continue
			}
			c := s.tr.carriers[j]
			if (c.opt.Budget != nil && c.opt.Budget.Spent()) != resting {
				continue
			}
			r := p.srtt.Load()
			if r == 0 {
				r = int64(time.Second)
			}
			if best < 0 || r < br {
				best, br = j, r
			}
		}
		return best
	}
	a := pick(false, -1)
	b := -1
	if a >= 0 {
		b = pick(false, a)
	}
	if a < 0 {
		a = pick(true, -1)
	}
	if b < 0 && a >= 0 {
		b = pick(true, a)
	}
	return a, b
}

func (s *sess) reorderLoop() {
	for {
		select {
		case <-s.closed:
			return
		case <-s.gapCh:
		}
		for {
			if !s.sleep(2 * time.Millisecond) {
				return
			}
			s.ro.tick(time.Now())
			s.ro.mu.Lock()
			empty := len(s.ro.buf) == 0
			s.ro.mu.Unlock()
			if empty {
				break
			}
		}
	}
}
