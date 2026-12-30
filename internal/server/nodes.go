package server

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pedramrj/dunvex/internal/clockkeeper"
	"github.com/pedramrj/dunvex/internal/domains"
	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/node"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/regions"
	"github.com/pedramrj/dunvex/internal/relay"
	"github.com/pedramrj/dunvex/internal/routing"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/util"
)

// nodeHub keeps every other server in step with the panel: it pushes each one
// its protocols and the users who may connect, pulls traffic and devices, and
// remembers how each server is doing.
type nodeHub struct {
	s    *Server
	kick chan struct{}

	mu      sync.Mutex
	cert    *tls.Certificate
	clients map[int64]*node.Client
	live    map[int64]*nodeLive
}

// nodeLive is what the panel knows about a node right now (not stored).
type nodeLive struct {
	Status     *node.Status `json:"status"`
	Error      string       `json:"error"`
	LastOK     int64        `json:"lastOk"`
	LastTry    int64        `json:"lastTry"`
	Fails      int          `json:"-"`
	RateUp     int64        `json:"rateUp"` // bytes/s through the node's protocols
	RateDown   int64        `json:"rateDown"`
	pushedHash string
	pushedAt   int64
	ack        int64
	statsAt    int64
	probeAt    int64 // a relay's last "seen from" round kept
}

const nodeOffline = 3 // failed rounds before a node counts as offline

// liveOnline reports whether a node answers now.
func liveOnline(n *store.Node, l nodeLive) bool {
	return n.Enabled && l.Status != nil && l.Fails < nodeOffline && time.Now().Unix()-l.LastOK < 60
}

func (s *Server) hub() *nodeHub {
	s.nodeOnce.Do(func() {
		s.nodes = &nodeHub{s: s, kick: make(chan struct{}, 1), clients: map[int64]*node.Client{}, live: map[int64]*nodeLive{}}
	})
	return s.nodes
}

// KickNodes asks for a sync round soon (after any change).
func (s *Server) KickNodes() {
	s.kickTunnel() // the tunnel follows the protocols too (entrycf.go)
	select {
	case s.hub().kick <- struct{}{}:
	default:
	}
}

// RunNodes syncs every server every 10 seconds, and right after changes.
func (s *Server) RunNodes(stop <-chan struct{}) {
	h := s.hub()
	if seedNodes != nil {
		seedNodes(s)
	}
	go s.finishUpdate(stop) // the other servers, after "update everything" restarted this one
	s.latestRelease(false)  // look the newest release up early
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		s.applyTunnels() // this server's own links to reverse relays
		h.round()
		s.wearTick() // each server's address, for the IP wear
		s.ooniTick() // OONI's view of the served countries, when on (ooni.go)
		select {
		case <-stop:
			return
		case <-t.C:
		case <-h.kick:
			time.Sleep(500 * time.Millisecond) // let a burst of edits settle
		}
	}
}

func (h *nodeHub) panelCert() (tls.Certificate, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.cert != nil {
		return *h.cert, nil
	}
	c, _, err := node.LoadOrCreateCert(filepath.Join(h.s.Home, "certs"), "panel-client", "dunvex-panel")
	if err != nil {
		return c, err
	}
	h.cert = &c
	return c, nil
}

func (h *nodeHub) client(n *store.Node) (*node.Client, error) {
	cert, err := h.panelCert()
	if err != nil {
		return nil, err
	}
	addr := net.JoinHostPort(n.Address, strconv.Itoa(n.AgentPort))
	h.mu.Lock()
	defer h.mu.Unlock()
	if c := h.clients[n.ID]; c != nil && c.Addr == addr && c.Fingerprint == n.Fingerprint {
		return c, nil
	}
	c := node.NewClientVia(addr, n.Fingerprint, cert, h.s.linkDialer(n.Fingerprint)) // its link while it is up
	h.clients[n.ID] = c
	return c, nil
}

// closeIdle drops a node's kept connections (its link came or went: the next
// call takes the way that works now).
func (h *nodeHub) closeIdle(id int64) {
	h.mu.Lock()
	c := h.clients[id]
	h.mu.Unlock()
	if c != nil {
		c.CloseIdle()
	}
}

func (h *nodeHub) state(id int64) *nodeLive {
	h.mu.Lock()
	defer h.mu.Unlock()
	l := h.live[id]
	if l == nil {
		l = &nodeLive{}
		h.live[id] = l
	}
	return l
}

// snapshot copies the live state for the API.
func (h *nodeHub) snapshot(id int64) nodeLive {
	h.mu.Lock()
	defer h.mu.Unlock()
	if l := h.live[id]; l != nil {
		return *l
	}
	return nodeLive{}
}

func (h *nodeHub) round() {
	list, err := h.s.St.Nodes()
	if err != nil {
		return
	}
	var wg sync.WaitGroup
	for _, n := range list {
		if !n.Enabled || skipSync(n) {
			continue
		}
		wg.Add(1)
		go func(n *store.Node) {
			defer wg.Done()
			h.sync(n)
		}(n)
	}
	wg.Wait()
}

// desired is everything node n should serve: its protocols, and the users who
// may connect and may use at least one of them.
func (s *Server) desired(n *store.Node) node.State {
	st := node.State{Inbounds: []*store.Inbound{}, Users: []node.User{}, Settings: map[string]string{
		"block_torrent":           s.St.GetSetting("block_torrent", "true"),
		"routing":                 s.routingFor(n.ID),                           // with its own WARP choice
		regions.ServedKey:         s.St.GetSetting(regions.ServedKey, ""),       // whose own sites its domestic rule covers
		engine.HealthKeySetting:   s.St.GetSetting(engine.HealthKeySetting, ""), // the config check's user
		engine.NoticeBrandSetting: s.noticeBrandJSON(),                          // what the notice pages are signed with
	}}
	// where its link goes, so the panel reaches it through any firewall (a
	// relay too: one in a data centre that filters what comes in needs it most)
	st.Link = s.panelLink()
	st.Clock = s.clockConfig(n) // how it keeps its clock where NTP is blocked
	if n.IsRelay() {
		// a relay forwards ports; it needs no protocols, users, routing or domain
		st.Settings["routing"] = ""
		st.Forwards = append(s.relayForwards(n), s.hopForwards(n)...) // and the chains it carries as a hop
		st.Net = s.netConfig(n)                                       // its network watch, emergency configs
		if n.Reverse() {
			st.Tunnel = &relay.TunnelServer{Port: n.RelayPort, Secret: n.RelaySecret}
		}
		if n.IsBridge() {
			st.BridgeServer = s.bridgeServer(n)
		}
		st.Probe = s.iranProbe() // the configs abroad, tried from the relay's network
		return st
	}
	st.Tunnels = s.tunnelLinks(n.ID)
	st.Bridges = s.bridgeLinks(n.ID)
	st.Emergency = s.emergencyInbounds(n.ID) // where its relays' emergency configs end
	if st.Domain = n.Domain; st.Domain != "" {
		st.ACMEEmail = s.St.GetSetting("acme_email", "")
	}
	inbounds, _ := s.St.Inbounds()
	for _, in := range inbounds {
		if in.NodeID == n.ID {
			st.Inbounds = append(st.Inbounds, in)
		}
	}
	users, _ := s.St.Users()
	now := time.Now().Unix()
	ended := routing.Load(s.St).Ended
	for _, u := range users {
		tags := u.Tags
		if !u.CanConnect(now) {
			if !engine.OnNotice(u, ended, now) {
				continue
			}
			tags = append(append([]string{}, u.Tags...), engine.NoticeTag) // still served, only the recharge notice
		}
		uses := false
		for _, in := range st.Inbounds {
			if in.Enabled && u.AllowsIn(in) {
				uses = true
				break
			}
		}
		if uses {
			st.Users = append(st.Users, node.User{Name: u.Name, UUID: u.UUID, Password: u.Password, InboundIDs: withCopies(u.InboundIDs, st.Inbounds),
				WGPrivate: u.WGPrivate, WGPublic: u.WGPublic, WGIndex: u.WGIndex, Tags: tags})
		}
	}
	return st
}

func stateHash(st node.State) string {
	// counters change all the time and say nothing about what to serve
	clean := node.State{Users: st.Users, Settings: st.Settings, Forwards: st.Forwards, Tunnel: st.Tunnel, Tunnels: st.Tunnels, BridgeServer: st.BridgeServer, Bridges: st.Bridges, Domain: st.Domain, ACMEEmail: st.ACMEEmail, Probe: st.Probe, Link: st.Link, Net: st.Net, Emergency: st.Emergency, Clock: st.Clock}
	for _, in := range st.Inbounds {
		c := *in
		c.Up, c.Down = 0, 0
		clean.Inbounds = append(clean.Inbounds, &c)
	}
	b, _ := json.Marshal(clean)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// sync runs one round with one node: pair, push, status, traffic.
func (h *nodeHub) sync(n *store.Node) {
	s := h.s
	l := h.state(n.ID)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	now := time.Now().Unix()
	fail := func(err error) {
		h.mu.Lock()
		l.LastTry, l.Error = now, err.Error()
		l.Fails++
		fails := l.Fails
		h.mu.Unlock()
		if fails == nodeOffline {
			s.St.Log("core", "server %s is not reachable: %v", n.Name, err)
		}
	}
	c, err := h.client(n)
	if err != nil {
		fail(err)
		return
	}
	if !n.Paired() {
		if err := c.Pair(ctx, n.Secret); err != nil {
			fail(fmt.Errorf("pairing failed: %w", err))
			return
		}
		// as it is now: a join may have taken this entry over meanwhile
		// (finishJoin), and this round's copy would undo that
		if fresh, err := s.St.NodeByID(n.ID); err == nil {
			*n = *fresh
		}
		if !n.Paired() {
			n.Secret = ""
			s.St.UpdateNode(n)
			s.St.Log("node", "server %s was added and paired", n.Name)
		}
	}

	want := s.desired(n)
	hash := stateHash(want)
	var status node.Status
	h.mu.Lock()
	push := hash != l.pushedHash || now-l.pushedAt > 300
	h.mu.Unlock()
	if push {
		status, err = c.Push(ctx, want)
		if err == nil {
			h.mu.Lock()
			l.pushedHash, l.pushedAt = hash, now
			h.mu.Unlock()
		}
	} else {
		status, err = c.Status(ctx)
	}
	if err != nil {
		fail(err)
		return
	}

	h.mu.Lock()
	ack := l.ack
	h.mu.Unlock()
	b, err := c.Stats(ctx, ack)
	if err != nil {
		fail(err)
		return
	}
	if b.Epoch != "" && b.Epoch != n.Epoch {
		// a new install of the node: its batch numbers start again
		s.St.SetNodeEpoch(n.ID, b.Epoch)
		n.Epoch = b.Epoch
	}
	if _, err := s.Mgr.AddRemote(n.ID, b.Seq, b.Users, b.Inbounds, b.Devices, b.Hits); err != nil {
		fail(err)
		return
	}
	var up, down int64
	for _, t := range b.Inbounds {
		up, down = up+t.Up, down+t.Down
	}

	// links pin a self-signed certificate, never a real one (it changes at each renewal)
	n.CertSHA256, n.RealCert = status.CertSHA256, status.RealCert && n.Domain != "" && status.Domain == n.Domain
	n.CertKeySHA256 = status.CertKeySHA256
	s.noteSeals(n.ID, status.Seals)
	n.LastSeen = now
	s.St.UpdateNode(n)

	// a relay's last round of the check from its country, once
	h.mu.Lock()
	probeAt := l.probeAt
	h.mu.Unlock()
	if n.IsRelay() && status.Probe != nil && status.Probe.At != 0 && status.Probe.At != probeAt {
		s.ingestProbe(n, status.Probe)
		h.mu.Lock()
		l.probeAt = status.Probe.At
		h.mu.Unlock()
	}

	h.mu.Lock()
	var prevNet *relay.NetReport
	var prevClock *clockkeeper.State
	if l.Status != nil {
		prevNet, prevClock = l.Status.Net, l.Status.Clock
	}
	h.mu.Unlock()
	s.noteNetState(n, prevNet, status.Net)       // a relay's changes of network state, in the event log
	s.noteClock(n.Name, prevClock, status.Clock) // and every server's clock going wrong, corrected or right again

	h.mu.Lock()
	back := l.Fails >= nodeOffline
	if l.statsAt > 0 && now > l.statsAt {
		l.RateUp, l.RateDown = up/(now-l.statsAt), down/(now-l.statsAt)
	}
	l.statsAt, l.ack = now, b.Seq
	l.Status, l.Error, l.LastOK, l.LastTry, l.Fails = &status, "", now, now, 0
	h.mu.Unlock()
	if back {
		s.St.Log("node", "server %s is reachable again", n.Name)
	}
}

// nodeError explains why a node's inbound does not run, or "".
func (s *Server) nodeError(in *store.Inbound, nodes map[int64]*store.Node) string {
	n := nodes[in.NodeID]
	if n == nil {
		return "this server was removed"
	}
	if !n.Enabled {
		return fmt.Sprintf("server %s is turned off", n.Name)
	}
	l := s.hub().snapshot(n.ID)
	switch {
	case !n.Paired() && l.Error != "":
		return fmt.Sprintf("server %s is not paired yet: %s", n.Name, l.Error)
	case l.Fails >= nodeOffline:
		return fmt.Sprintf("server %s is not reachable: %s", n.Name, l.Error)
	case l.Status != nil:
		if e := l.Status.InboundErrors[in.ID]; e != "" {
			return e
		}
		// a core that cannot start takes every protocol on it down
		if p := protocol.Get(in.Preset); p != nil {
			core := "xray"
			if p.Engine == "singbox" {
				core = "sing-box"
			}
			if e := l.Status.CoreErrors[core]; e != "" {
				return fmt.Sprintf("%s on %s: %s", core, n.Name, e)
			}
		}
	}
	return ""
}

func (s *Server) nodeMap() map[int64]*store.Node {
	out := map[int64]*store.Node{}
	list, _ := s.St.Nodes()
	for _, n := range list {
		out[n.ID] = n
	}
	return out
}

// envFor is the link environment of an inbound: its own server's address, and
// for a node the node's certificate (self-signed, pinned in links).
func (s *Server) envFor(in *store.Inbound, local protocol.Env, nodes map[int64]*store.Node) protocol.Env {
	if in.NodeID == 0 {
		return local
	}
	n := nodes[in.NodeID]
	if n == nil {
		return local
	}
	// what the apps do on their own reaches its configs too; what the server
	// must take as well (sing-box's multiplex, this server's ECH) does not:
	// that server builds its cores from its own settings
	e := protocol.Env{Host: n.Address, Domain: n.Domain, Fragment: local.Fragment, Noise: local.Noise}
	if local.Mux != nil {
		m := *local.Mux
		m.Singbox, m.Brutal = false, nil
		e.Mux = &m
	}
	if !n.RealCert {
		e.SelfSigned, e.CertSHA256, e.CertKeySHA256 = true, n.CertSHA256, n.CertKeySHA256
		// with a domain it gets a public one. A node that does not tell its key is
		// not updated yet, and would keep neither the old one nor its key then
		e.CertStays = n.Domain == "" && n.CertKeySHA256 != ""
	}
	return e
}

// remarkFor names a config in client apps; a node's configs carry the server name.
func remarkFor(in *store.Inbound, p *protocol.Preset, u *store.User, title string, nodes map[int64]*store.Node) string {
	if n := nodes[in.NodeID]; in.NodeID != 0 && n != nil {
		r := in.Remark
		if r == "" {
			r = p.Name
		}
		if title != "" {
			return title + " · " + n.Name + " · " + r
		}
		return n.Name + " · " + r
	}
	return protocol.Remark(in, p, u, title)
}

// ---------------------------------------------------------------- API

type nodeView struct {
	*store.Node
	TargetName string `json:"targetName,omitempty"` // a relay's target ("" = this server)
	// a reverse relay to this server: how this server's links to it are doing
	TunnelLinks int    `json:"tunnelLinks"`
	TunnelError string `json:"tunnelError,omitempty"`
	// a bridge relay: its carrier settings, and (target == this server) how this
	// server's own Bridge session to it is doing
	Bridge       *store.BridgeSettings   `json:"bridge,omitempty"`
	BridgeClient *relay.BridgeClientStat `json:"bridgeClient,omitempty"`
	// a relay: the target's protocols that would land on the relay's own ports
	// (agent, tunnel, Bridge carriers), so are not carried through it
	RelayConflicts []relayConflict `json:"relayConflicts,omitempty"`
	Paired         bool            `json:"paired"`
	Link           bool            `json:"link"` // its link to the panel is up (it works through any firewall)
	Online         bool            `json:"online"`
	Error          string          `json:"error"`
	LastTry        int64           `json:"lastTry"`
	Status         *node.Status    `json:"status"`
	Inbounds       int             `json:"inbounds"`
	RateUp         int64           `json:"rateUp"`
	RateDown       int64           `json:"rateDown"`
	Update         *nodeUpdate     `json:"update,omitempty"` // the node runs another version than the panel
	// what each of its names' DNS says (the node's domain and its other names)
	NameChecks map[string]*domains.Check `json:"nameChecks,omitempty"`
	CC         string                    `json:"cc,omitempty"` // its country, from where its address is
	// a relay: the country it stands in (the owner's, else from its address
	// when the panel serves it, else the default; internal/server/regions.go)
	Region string `json:"region,omitempty"`
}

func (s *Server) viewNode(n *store.Node, inbounds []*store.Inbound) nodeView {
	l := s.hub().snapshot(n.ID)
	v := nodeView{Node: n, Paired: n.Paired(), Error: l.Error, LastTry: l.LastTry, Status: l.Status, RateUp: l.RateUp, RateDown: l.RateDown,
		Link: s.links().session(n.Fingerprint) != nil}
	v.Online = liveOnline(n, l)
	v.CC = s.ccOf(n.ID)
	if n.IsRelay() {
		if p := s.relayRegion(n); p != nil {
			v.Region = p.Code
		}
	}
	if l.Status != nil {
		v.Update = s.updateFor(l.Status)
	}

	for _, in := range inbounds {
		if in.NodeID == n.ID {
			v.Inbounds++
		}
	}
	if n.IsRelay() && n.RelayTarget != 0 {
		if t, err := s.St.NodeByID(n.RelayTarget); err == nil {
			v.TargetName = t.Name
		} else {
			v.TargetName = "?"
		}
	}
	v.RelayConflicts = relayConflicts(n, inbounds)
	if n.Reverse() && n.RelayTarget == 0 && s.Tunnels != nil {
		addr := net.JoinHostPort(n.Address, strconv.Itoa(n.RelayPort))
		for _, c := range s.Tunnels.Stats() {
			if c.Addr == addr {
				v.TunnelLinks, v.TunnelError = c.Links, c.Error
			}
		}
	}
	if n.IsBridge() {
		bs := n.Bridge()
		v.Bridge = &bs
		if c := s.bridgeClientStat(n); c != nil {
			v.BridgeClient = c
			if c.Links == 0 && n.RelayTarget == 0 {
				v.TunnelError = c.Error
			}
		}
	}
	return v
}

// bridgeClientStat is how the Bridge session from bridge relay n's target to
// it is doing (its carriers, its error, what the CDN made of ECH): this
// server's own session, or what the target server last reported.
func (s *Server) bridgeClientStat(n *store.Node) *relay.BridgeClientStat {
	var list []relay.BridgeClientStat
	if n.RelayTarget == 0 {
		if s.Tunnels == nil {
			return nil
		}
		list = s.Tunnels.BridgeStats()
	} else if st := s.hub().snapshot(n.RelayTarget).Status; st != nil {
		list = st.BridgeLinks
	}
	for i := range list {
		c := list[i]
		// a target from before the id was reported is matched by name or address
		if c.ID == n.ID || c.ID == 0 && (c.Name == n.Name || c.RelayHost == n.Address) {
			return &c
		}
	}
	return nil
}

func (s *Server) listNodes(w http.ResponseWriter, r *http.Request) {
	list, err := s.St.Nodes()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	inbounds, _ := s.St.Inbounds()
	dns := s.state().DNS
	out := []nodeView{}
	for _, n := range list {
		v := s.viewNode(n, inbounds)
		for _, name := range append([]string{n.Domain}, nodeNameList(n)...) {
			if c := dns["node:"+name]; c != nil && name != "" {
				if v.NameChecks == nil {
					v.NameChecks = map[string]*domains.Check{}
				}
				v.NameChecks[name] = c
			}
		}
		out = append(out, v)
	}
	writeJSON(w, 200, out)
}

// nodeInput is a new server as an admin describes it, added by its token or
// joining by itself (nodelink.go).
type nodeInput struct {
	Name        string                `json:"name"`
	Token       string                `json:"token"`
	Role        string                `json:"role"`
	RelayTarget int64                 `json:"relayTarget"`
	RelayOnly   bool                  `json:"relayOnly"`
	RelayShift  int                   `json:"relayShift"`
	RelayMode   string                `json:"relayMode"`
	RelayPort   int                   `json:"relayPort"`
	Bridge      *store.BridgeSettings `json:"bridge"`
	Domain      string                `json:"domain"`
	Country     string                `json:"country"` // a relay's country ("" = from its address)
}

// newNodeFrom checks in and makes the server it describes, without what its
// token or its join gives (address, agent port, certificate).
func (s *Server) newNodeFrom(in nodeInput) (*store.Node, string) {
	name := strings.TrimSpace(in.Name)
	domain, msg := cleanNodeDomain(in.Domain, in.Role == store.RoleRelay)
	if msg != "" {
		return nil, msg
	}
	if name == "" || len([]rune(name)) > 32 {
		return nil, "give the server a name of up to 32 characters"
	}
	n := &store.Node{Name: name, Enabled: true, Role: store.RoleServer, Domain: domain}
	if c := regions.Clean(in.Country); c != "" {
		if !regions.Valid(c) {
			return nil, "there is no profile for the country " + c
		}
		n.Country = c
	}
	if in.Role == store.RoleRelay {
		if msg := s.checkRelayTarget(0, in.RelayTarget); msg != "" {
			return nil, msg
		}
		if in.RelayShift < -60000 || in.RelayShift > 60000 {
			return nil, "the port shift is between -60000 and 60000"
		}
		n.Role, n.RelayTarget, n.RelayOnly, n.RelayShift = store.RoleRelay, in.RelayTarget, in.RelayOnly, in.RelayShift
		if msg := setRelayMode(n, in.RelayMode, in.RelayPort); msg != "" {
			return nil, msg
		}
		if n.IsBridge() && in.Bridge != nil {
			cleanBridgeECH(in.Bridge)
			n.SetBridge(*in.Bridge)
		}
		if msg := checkBridge(n); msg != "" {
			return nil, msg
		}
		if msg := s.settleShutdown(n); msg != "" {
			return nil, msg
		}
	}
	return n, ""
}

func (s *Server) createNode(w http.ResponseWriter, r *http.Request) {
	var in nodeInput
	if err := readJSON(r, &in); err != nil {
		fail(w, 400, "bad request")
		return
	}
	n, msg := s.newNodeFrom(in)
	if msg != "" {
		fail(w, 400, msg)
		return
	}
	tok, err := node.ParseToken(in.Token)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	host, port, _ := net.SplitHostPort(tok.Addr)
	p, _ := strconv.Atoi(port)
	list, _ := s.St.Nodes()
	for _, other := range list {
		if other.Fingerprint == tok.Fingerprint {
			fail(w, 400, "this server is already added as "+other.Name)
			return
		}
	}
	n.Address, n.AgentPort, n.Fingerprint, n.Secret = host, p, tok.Fingerprint, tok.Secret
	if err := s.St.CreateNode(n); err != nil {
		fail(w, 400, err.Error())
		return
	}
	a := adminOf(r)
	s.St.Log("node", "%s added the server %s (%s)", a.Username, n.Name, n.Address)
	s.hub().sync(n)  // pair now, so the answer says whether it worked
	s.applyTunnels() // a reverse relay to this server: start the links now
	inbounds, _ := s.St.Inbounds()
	if fresh, err := s.St.NodeByID(n.ID); err == nil {
		n = fresh
	}
	writeJSON(w, 200, s.viewNode(n, inbounds))
}

func (s *Server) updateNode(w http.ResponseWriter, r *http.Request) {
	n, err := s.St.NodeByID(pathID(r))
	if err != nil {
		fail(w, 404, "server not found")
		return
	}
	var in struct {
		Name        *string               `json:"name"`
		Address     *string               `json:"address"`
		Enabled     *bool                 `json:"enabled"`
		Role        *string               `json:"role"`
		RelayTarget *int64                `json:"relayTarget"`
		RelayOnly   *bool                 `json:"relayOnly"`
		RelayShift  *int                  `json:"relayShift"`
		RelayMode   *string               `json:"relayMode"`
		RelayPort   *int                  `json:"relayPort"`
		Bridge      *store.BridgeSettings `json:"bridge"`
		Domain      *string               `json:"domain"`
		Country     *string               `json:"country"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, 400, "bad request")
		return
	}
	oldDomain := n.Domain
	if in.Country != nil {
		c := regions.Clean(*in.Country)
		if c != "" && !regions.Valid(c) {
			fail(w, 400, "there is no profile for the country "+c)
			return
		}
		n.Country = c
	}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" || len([]rune(name)) > 32 {
			fail(w, 400, "give the server a name of up to 32 characters")
			return
		}
		n.Name = name
	}
	if in.Address != nil {
		addr := strings.TrimSpace(*in.Address)
		if addr == "" || strings.ContainsAny(addr, " /:") && net.ParseIP(addr) == nil {
			fail(w, 400, "the address is a host name or an IP, without a port")
			return
		}
		n.Address = addr
	}
	if in.Enabled != nil {
		n.Enabled = *in.Enabled
	}
	if in.Role != nil {
		switch *in.Role {
		case store.RoleRelay:
			if !n.IsRelay() {
				if k := len(s.inboundsOn(n.ID)); k > 0 {
					fail(w, 400, fmt.Sprintf("%s runs %d protocol(s); move or remove them before it becomes a relay", n.Name, k))
					return
				}
				for _, o := range s.nodeMap() {
					if o.IsRelay() && o.RelayTarget == n.ID {
						fail(w, 400, fmt.Sprintf("the relay %s forwards to %s; point it elsewhere first", o.Name, n.Name))
						return
					}
				}
			}
			n.Role = store.RoleRelay
		case store.RoleServer:
			n.Role = store.RoleServer
		default:
			fail(w, 400, "the role is server or relay")
			return
		}
	}
	if in.RelayTarget != nil {
		n.RelayTarget = *in.RelayTarget
	}
	if in.RelayOnly != nil {
		n.RelayOnly = *in.RelayOnly
	}
	if in.RelayShift != nil {
		if *in.RelayShift < -60000 || *in.RelayShift > 60000 {
			fail(w, 400, "the port shift is between -60000 and 60000")
			return
		}
		n.RelayShift = *in.RelayShift
	}
	if in.RelayMode != nil || in.RelayPort != nil {
		mode, port := n.RelayMode, n.RelayPort
		if in.RelayMode != nil {
			mode = *in.RelayMode
		}
		if in.RelayPort != nil {
			port = *in.RelayPort
		}
		if msg := setRelayMode(n, mode, port); msg != "" {
			fail(w, 400, msg)
			return
		}
	}
	if in.Bridge != nil && n.IsBridge() {
		cleanBridgeECH(in.Bridge)
		n.SetBridge(*in.Bridge)
	}
	if n.IsBridge() {
		if err := ensureBridgeKeys(n); err != nil {
			fail(w, 400, "could not set up the Bridge keys: "+err.Error())
			return
		}
		if msg := checkBridge(n); msg != "" {
			fail(w, 400, msg)
			return
		}
		if msg := s.settleShutdown(n); msg != "" {
			fail(w, 400, msg)
			return
		}
	}
	if in.Domain != nil || n.IsRelay() {
		want := n.Domain
		if in.Domain != nil {
			want = *in.Domain
		}
		d, msg := cleanNodeDomain(want, n.IsRelay())
		if msg != "" {
			fail(w, 400, msg)
			return
		}
		if d == "" && n.Domain != "" {
			for _, in := range s.inboundsOn(n.ID) {
				if p := protocol.Get(in.Preset); p != nil && p.NeedsDomain {
					fail(w, 400, fmt.Sprintf("%s runs %s, which needs the domain; move or remove it first", n.Name, p.Name))
					return
				}
			}
		}
		if d != n.Domain {
			n.Domain, n.RealCert = d, false // the new domain's certificate is not there yet
		}
	}
	if n.IsRelay() {
		if msg := s.checkRelayTarget(n.ID, n.RelayTarget); msg != "" {
			fail(w, 400, msg)
			return
		}
	}
	if err := s.St.UpdateNode(n); err != nil {
		fail(w, 400, err.Error())
		return
	}
	if n.Domain != oldDomain {
		s.moveNodeDomain(n, oldDomain)
		s.St.Log("node", "%s set the domain of %s to %q", adminOf(r).Username, n.Name, n.Domain)
	}
	s.KickNodes()
	s.applyTunnels()
	inbounds, _ := s.St.Inbounds()
	writeJSON(w, 200, s.viewNode(n, inbounds))
}

// setRelayMode sets how a relay reaches its target: "forward" (the relay dials
// it), "reverse" (the target keeps links to the relay's tunnel port) or
// "bridge" (the multi-carrier Bridge across the border).
func setRelayMode(n *store.Node, mode string, port int) string {
	switch mode {
	case "", store.RelayForward:
		n.RelayMode = store.RelayForward
	case store.RelayReverse:
		if port < 1 || port > 65535 {
			return "give the relay's tunnel port (1-65535)"
		}
		if port == n.AgentPort {
			return fmt.Sprintf("port %d is the relay's Dunvex agent; choose another tunnel port", port)
		}
		n.RelayMode, n.RelayPort = store.RelayReverse, port
		if n.RelaySecret == "" {
			n.RelaySecret = util.RandomString(32)
		}
	case store.RelayBridge:
		n.RelayMode = store.RelayBridge
		if err := ensureBridgeKeys(n); err != nil {
			return "could not set up the Bridge keys: " + err.Error()
		}
	default:
		return "the relay mode is forward, reverse or bridge"
	}
	return ""
}

func (s *Server) deleteNode(w http.ResponseWriter, r *http.Request) {
	n, err := s.St.NodeByID(pathID(r))
	if err != nil {
		fail(w, 404, "server not found")
		return
	}
	// tell the node it is free again (best effort: it may be gone already)
	if c, err := s.hub().client(n); err == nil && n.Paired() {
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		if err := c.Release(ctx); err != nil {
			log.Printf("node %s: release: %v", n.Name, err)
		}
		cancel()
	}
	if err := s.St.DeleteNode(n.ID); err != nil {
		fail(w, 500, err.Error())
		return
	}
	h := s.hub()
	h.mu.Lock()
	delete(h.live, n.ID)
	delete(h.clients, n.ID)
	h.mu.Unlock()
	s.St.Log("node", "%s removed the server %s and its protocols", adminOf(r).Username, n.Name)
	s.applyTunnels()
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) syncNodeNow(w http.ResponseWriter, r *http.Request) {
	n, err := s.St.NodeByID(pathID(r))
	if err != nil {
		fail(w, 404, "server not found")
		return
	}
	s.hub().sync(n)
	if fresh, err := s.St.NodeByID(n.ID); err == nil {
		n = fresh
	}
	inbounds, _ := s.St.Inbounds()
	writeJSON(w, 200, s.viewNode(n, inbounds))
}
