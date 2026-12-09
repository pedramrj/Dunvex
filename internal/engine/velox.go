// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"bufio"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pedramrj/dunvex/core"
	"github.com/pedramrj/dunvex/core/dvx"
	"github.com/pedramrj/dunvex/core/velox"
	"github.com/pedramrj/dunvex/internal/porthop"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
)

// Velox user inbounds serve the Dunvex app directly: the app dials this server's
// dvx endpoints (psk + the server's static public key, checked in the carrier
// handshake) and then, on every stream, presents its per-user userKey followed
// by a one-line host:port. Like every other protocol, Velox does not dial the
// target itself — it carries each authenticated stream through a loopback Xray
// SOCKS inbound (protocol.VeloxSocks), so routing, block_torrent, WARP and the
// country profiles' domestic-direct rules all apply, and Xray counts the
// inbound's own bytes. Per-user usage, the address each user comes from, and
// cutting a revoked user come from the Velox server here, exactly as for SSH.

// veloxServerKeys decodes the server's own key material from a Velox inbound's
// stored params: the psk (standard base64, as util.SSKey writes it) and the
// static X25519 pair. The private key is stored raw-url base64 (util.X25519),
// but dvx.ParseKey takes either encoding; the public half is derived from the
// private key, so the pair the server listens with is always self-consistent
// and — when the params come from protocol.Defaults — equals the publicKey the
// app and relays dial with. A missing psk or private key is a config error.
func veloxServerKeys(in *store.Inbound) (psk []byte, static dvx.KeyPair, err error) {
	psk, err = base64.StdEncoding.DecodeString(in.Str("psk"))
	if err != nil || len(psk) == 0 {
		return nil, dvx.KeyPair{}, errors.New("velox: the inbound has no valid psk")
	}
	priv, err := dvx.ParseKey(in.Str("privateKey"))
	if err != nil {
		return nil, dvx.KeyPair{}, errors.New("velox: the inbound has no valid private key")
	}
	pub, err := dvx.PubFromPriv(priv)
	if err != nil {
		return nil, dvx.KeyPair{}, err
	}
	return psk, dvx.KeyPair{Priv: priv, Pub: pub}, nil
}

// veloxUser is one user allowed on a Velox inbound: their 32-byte userKey, the
// id its traffic is counted against, and their name for the device record.
type veloxUser struct {
	key  [velox.UserKeyLen]byte
	id   int64
	name string
}

// veloxUsers turns the users allowed on a Velox inbound into the gate's user
// set: only a user with a valid 32-byte base64 userKey becomes an entry, so a
// user without one (and the config-check user) can never authenticate.
func veloxUsers(users []*store.User) []veloxUser {
	out := make([]veloxUser, 0, len(users))
	for _, u := range users {
		raw, err := base64.StdEncoding.DecodeString(u.UserKey)
		if err != nil || len(raw) != velox.UserKeyLen {
			continue
		}
		var k [velox.UserKeyLen]byte
		copy(k[:], raw)
		out = append(out, veloxUser{key: k, id: u.ID, name: u.Name})
	}
	return out
}

// veloxLive is one stream open now: who it belongs to and where it came from.
type veloxLive struct {
	id   int64
	name string
	ip   string
}

// veloxGate is the live door and meter for one Velox user inbound. It turns the
// userKey at the head of each stream into the user it belongs to, carries the
// stream through the loopback SOCKS inbound, counts each user's bytes, tracks
// the streams open for each user, and notes the address each user comes from.
// Apply swaps its user set in place (setUsers), never the server, so a user who
// loses access is refused new streams and has their open ones closed within one
// reconcile interval — the SSH server's model.
type veloxGate struct {
	upstream string // the loopback Xray SOCKS inbound every stream is carried through

	mu    sync.Mutex
	users []veloxUser            // everyone allowed now (constant-time key check)
	names map[int64]string       // user id → name (for the device record)
	live  map[net.Conn]veloxLive // every open stream → who/where
	up    map[int64]int64        // user id → bytes up since the last collect
	down  map[int64]int64        // user id → bytes down since the last collect
}

func newVeloxGate(upstream string, users []*store.User) *veloxGate {
	g := &veloxGate{
		upstream: upstream,
		live:     map[net.Conn]veloxLive{},
		up:       map[int64]int64{},
		down:     map[int64]int64{},
	}
	g.setUsers(users)
	return g
}

// setUsers replaces the allowed users and cuts the open streams of anyone no
// longer allowed, so revoking a user (disabled, expired, over a limit) ends
// their live sessions within the reconcile that notices it, not only new ones.
func (g *veloxGate) setUsers(users []*store.User) {
	next := veloxUsers(users)
	valid := make(map[int64]bool, len(next))
	names := make(map[int64]string, len(next))
	for _, u := range next {
		valid[u.id] = true
		names[u.id] = u.name
	}
	g.mu.Lock()
	g.users, g.names = next, names
	var cut []net.Conn
	for c, lv := range g.live {
		if !valid[lv.id] {
			cut = append(cut, c)
		}
	}
	g.mu.Unlock()
	for _, c := range cut {
		c.Close() // its serve goroutine unblocks, pipes end, the stream untracks itself
	}
}

// auth is the per-stream key check (velox.UserAuthID). It compares the presented
// key against every allowed key in constant time — the loop never short-circuits
// and crypto/subtle compares every byte — so neither the accept/reject decision
// nor its timing tells a subscriber-turned-prober which key, if any, was close.
// The matching user's id is selected without a branch and returned only once the
// whole set has been scanned.
func (g *veloxGate) auth(key [velox.UserKeyLen]byte) (int64, bool) {
	g.mu.Lock()
	users := g.users
	g.mu.Unlock()
	match, idx := 0, -1
	for i := range users {
		eq := subtle.ConstantTimeCompare(users[i].key[:], key[:])
		match |= eq
		idx = subtle.ConstantTimeSelect(eq, i, idx)
	}
	if match != 1 {
		return 0, false
	}
	return users[idx].id, true
}

// handle is the stream handler for velox.Listen: the second rejection layer
// (velox.UserInboundID reads the userKey and silently drops a bad one) wrapped
// around serve.
func (g *veloxGate) handle() func(net.Conn) {
	return velox.UserInboundID(g.auth, g.serve)
}

// serve runs for one authenticated stream: it reads the one-line host:port the
// app wrote after its key, carries the stream through the SOCKS inbound to that
// target, and splices the two while counting the user's bytes. The stream is
// tracked for the life of the pipe so setUsers can cut it if the user is revoked.
func (g *veloxGate) serve(c net.Conn, id int64) {
	defer c.Close()
	c.SetReadDeadline(time.Now().Add(15 * time.Second))
	br := bufio.NewReader(c)
	line, err := br.ReadString('\n')
	if err != nil {
		return
	}
	c.SetReadDeadline(time.Time{})
	host, port, err := net.SplitHostPort(strings.TrimSpace(line))
	if err != nil || host == "" {
		return
	}
	p, err := strconv.Atoi(port)
	if err != nil || p <= 0 || p > 65535 {
		return
	}
	up, err := veloxDialSOCKS(g.upstream, host, p)
	if err != nil {
		return
	}
	defer up.Close()

	g.track(c, id)
	defer g.untrack(c)

	// Bytes the reader already buffered past the newline are the first of the
	// user's upload; send them on and count them.
	if n := br.Buffered(); n > 0 {
		b := make([]byte, n)
		br.Read(b)
		if _, err := up.Write(b); err != nil {
			return
		}
		g.add(id, true, int64(n))
	}
	done := make(chan struct{}, 2)
	go func() { g.copyCount(up, c, id, true); up.Close(); done <- struct{}{} }() // user upload
	go func() { g.copyCount(c, up, id, false); c.Close(); done <- struct{}{} }() // user download
	<-done
	<-done
}

func (g *veloxGate) track(c net.Conn, id int64) {
	g.mu.Lock()
	g.live[c] = veloxLive{id: id, name: g.names[id], ip: addrHost(c.RemoteAddr())}
	g.mu.Unlock()
}

func (g *veloxGate) untrack(c net.Conn) {
	g.mu.Lock()
	delete(g.live, c)
	g.mu.Unlock()
}

// copyCount copies src→dst until either end closes, adding the bytes to the
// user's running total (up: the user's upload, else their download).
func (g *veloxGate) copyCount(dst io.Writer, src io.Reader, id int64, up bool) {
	buf := make([]byte, 32*1024)
	for {
		n, rerr := src.Read(buf)
		if n > 0 {
			if _, werr := dst.Write(buf[:n]); werr != nil {
				return
			}
			g.add(id, up, int64(n))
		}
		if rerr != nil {
			return
		}
	}
}

func (g *veloxGate) add(id int64, up bool, n int64) {
	g.mu.Lock()
	if up {
		g.up[id] += n
	} else {
		g.down[id] += n
	}
	g.mu.Unlock()
}

// take returns each user's bytes since the last call and resets the counters,
// for the collector to fold into the stored traffic.
func (g *veloxGate) take() (up, down map[int64]int64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	up, down = g.up, g.down
	g.up, g.down = map[int64]int64{}, map[int64]int64{}
	return up, down
}

// seen lists the streams open now, for the collector to note each user's device.
func (g *veloxGate) seen() []veloxLive {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := make([]veloxLive, 0, len(g.live))
	for _, lv := range g.live {
		out = append(out, lv)
	}
	return out
}

// addrHost is the host part of a stream's remote address, or "".
func addrHost(a net.Addr) string {
	if a == nil {
		return ""
	}
	if host, _, err := net.SplitHostPort(a.String()); err == nil {
		return host
	}
	return a.String()
}

// veloxDialSOCKS opens a TCP connection to host:port through a SOCKS5 server
// (RFC 1928, no sign-in) — the loopback Xray inbound every Velox stream is
// carried through, so Xray applies its routing and counts the bytes.
func veloxDialSOCKS(server, host string, port int) (net.Conn, error) {
	c, err := net.DialTimeout("tcp", server, 15*time.Second)
	if err != nil {
		return nil, err
	}
	c.SetDeadline(time.Now().Add(15 * time.Second))
	fail := func(err error) (net.Conn, error) { c.Close(); return nil, err }
	if _, err := c.Write([]byte{5, 1, 0}); err != nil { // VER 5, one method, NO-AUTH
		return fail(err)
	}
	var hello [2]byte
	if _, err := io.ReadFull(c, hello[:]); err != nil {
		return fail(err)
	}
	if hello[0] != 5 || hello[1] != 0 {
		return fail(errors.New("velox: SOCKS sign-in refused"))
	}
	req := []byte{5, 1, 0} // VER, CONNECT, RSV
	if ip := net.ParseIP(host); ip != nil {
		if v4 := ip.To4(); v4 != nil {
			req = append(append(req, 1), v4...)
		} else {
			req = append(append(req, 4), ip.To16()...)
		}
	} else {
		if len(host) > 255 {
			return fail(errors.New("velox: target name too long"))
		}
		req = append(append(req, 3, byte(len(host))), host...)
	}
	req = append(req, byte(port>>8), byte(port))
	if _, err := c.Write(req); err != nil {
		return fail(err)
	}
	var head [4]byte
	if _, err := io.ReadFull(c, head[:]); err != nil {
		return fail(err)
	}
	if head[1] != 0 {
		return fail(fmt.Errorf("velox: SOCKS connect failed (%d)", head[1]))
	}
	skip := 0 // the bound address the server echoes, discarded
	switch head[3] {
	case 1:
		skip = 4
	case 4:
		skip = 16
	case 3:
		var l [1]byte
		if _, err := io.ReadFull(c, l[:]); err != nil {
			return fail(err)
		}
		skip = int(l[0])
	default:
		return fail(errors.New("velox: bad SOCKS address type"))
	}
	if _, err := io.CopyN(io.Discard, c, int64(skip+2)); err != nil {
		return fail(err)
	}
	c.SetDeadline(time.Time{})
	return c, nil
}

// veloxPlan is one Velox user inbound the node serves. Everything but users
// decides the server itself; a change to users alone is a live gate swap.
type veloxPlan struct {
	inbound   int64
	bind      string // the IP to listen on ("" = all interfaces)
	label     string // the inbound's address, for the stats group and the log
	psk       []byte
	static    dvx.KeyPair
	endpoints []velox.Endpoint
	sni       string // the vtls decoy SNI the app expects
	dest      string // the real site a stranger on the vtls port is spliced to
	upstream  string // the loopback Xray SOCKS inbound
	users     []*store.User
}

// sameServer reports whether p and q describe the same listening server, so a
// change between them needs only a live user swap, not a restart.
func (p *veloxPlan) sameServer(q *veloxPlan) bool {
	if p == nil || q == nil {
		return false
	}
	if p.bind != q.bind || p.sni != q.sni || p.dest != q.dest || p.upstream != q.upstream ||
		!bytesEqual(p.psk, q.psk) || p.static != q.static || len(p.endpoints) != len(q.endpoints) {
		return false
	}
	for i := range p.endpoints {
		if p.endpoints[i] != q.endpoints[i] {
			return false
		}
	}
	return true
}

func bytesEqual(a, b []byte) bool { return subtle.ConstantTimeCompare(a, b) == 1 && len(a) == len(b) }

// veloxRun is one Velox server running now (guarded by Manager.applyMu).
type veloxRun struct {
	plan *veloxPlan
	srv  *velox.Server
	gate *veloxGate
}

// veloxApply starts, updates or stops the node's Velox servers to match the
// plans, one per inbound. It returns, by inbound, the problem of any that could
// not start.
func (m *Manager) veloxApply(plans map[int64]veloxPlan) map[int64]string {
	errs := map[int64]string{}
	if m.velox == nil {
		m.velox = map[int64]*veloxRun{}
	}
	for id, run := range m.velox {
		if _, ok := plans[id]; !ok {
			run.srv.Close()
			delete(m.velox, id)
			core.Logf("velox: stopped inbound %d", id)
		}
	}
	for id := range plans {
		p := plans[id]
		if cur := m.velox[id]; cur != nil && cur.plan.sameServer(&p) {
			cur.gate.setUsers(p.users)
			cur.plan = &p
			continue
		}
		if cur := m.velox[id]; cur != nil {
			cur.srv.Close()
			delete(m.velox, id)
		}
		gate := newVeloxGate(p.upstream, p.users)
		srv, err := velox.Listen(velox.Config{
			PSK: p.psk, Static: p.static, Endpoints: p.endpoints,
			ServerName: p.sni, Dest: p.dest, Label: p.label, Logf: core.Logf,
		}, p.bind, gate.handle())
		if err != nil {
			errs[id] = veloxListenError(err)
			core.Logf("velox: inbound %d could not start: %v", id, err)
			continue
		}
		m.velox[id] = &veloxRun{plan: &p, srv: srv, gate: gate}
		core.Logf("velox: inbound %d listening on TCP/UDP %d (%d users)", id, p.endpoints[0].TLSPort, len(p.users))
	}
	m.veloxSnapshot()
	return errs
}

func veloxListenError(err error) string {
	s := strings.ToLower(err.Error())
	if strings.Contains(s, "in use") || strings.Contains(s, "only one usage") {
		return "the Velox port is used by another program on this server; choose another port"
	}
	return "the Velox server could not start: " + err.Error()
}

// veloxSnapshot publishes the running gates for the collector (guarded by mu).
func (m *Manager) veloxSnapshot() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.veloxNow = map[int64]*veloxGate{}
	for id, run := range m.velox {
		m.veloxNow[id] = run.gate
	}
}

// stopVelox stops every Velox server.
func (m *Manager) stopVelox() {
	m.applyMu.Lock()
	defer m.applyMu.Unlock()
	for id, run := range m.velox {
		run.srv.Close()
		delete(m.velox, id)
	}
	m.veloxSnapshot()
}

// veloxCollect adds each user's Velox traffic since the last look and marks the
// addresses their streams come from, exactly as sshCollect does for SSH.
func (m *Manager) veloxCollect(ud map[int64]store.Traffic) {
	m.mu.Lock()
	gates := make([]*veloxGate, 0, len(m.veloxNow))
	for _, g := range m.veloxNow {
		gates = append(gates, g)
	}
	m.mu.Unlock()
	now := time.Now().Unix()
	for _, g := range gates {
		for _, lv := range g.seen() {
			m.dev.see(lv.name, lv.ip, now)
		}
		up, down := g.take()
		for id, n := range up {
			t := ud[id]
			t.Up += n
			ud[id] = t
		}
		for id, n := range down {
			t := ud[id]
			t.Down += n
			ud[id] = t
		}
	}
}

// veloxBuild adds the plan for one Velox user inbound to the build. us is the
// users allowed on it (the same set every other engine serves), already filtered
// for who may connect; it returns "" or the inbound's problem.
func (m *Manager) veloxBuild(b *built, in *store.Inbound, us []*store.User, env protocol.Env, socks int) string {
	psk, static, err := veloxServerKeys(in)
	if err != nil {
		return err.Error()
	}
	lo, hi := in.Port, in.Port
	if l, h, e := porthop.Parse(in.Str(protocol.HopParam)); e == nil && l > 0 {
		lo, hi = l, h
	}
	label := protocol.LinkHost(in, env)
	sni := in.Str("sni")
	dest := ""
	if sni != "" {
		dest = net.JoinHostPort(sni, "443") // a stranger on the vtls port sees the real site
	}
	if b.velox == nil {
		b.velox = map[int64]veloxPlan{}
	}
	b.velox[in.ID] = veloxPlan{
		inbound:   in.ID,
		bind:      env.Listen,
		label:     label,
		psk:       psk,
		static:    static,
		endpoints: []velox.Endpoint{{IP: or(label, or(env.Listen, "0.0.0.0")), TLSPort: in.Port, UDPLo: lo, UDPHi: hi}},
		sni:       sni,
		dest:      dest,
		upstream:  "127.0.0.1:" + strconv.Itoa(socks),
		users:     us,
	}
	return ""
}
