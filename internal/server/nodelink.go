package server

// Node links (node.Link): the connection each node keeps open to the panel,
// so the panel reaches a node whatever its data centre lets in. The panel
// sends a node's calls through its link while it is up, and dials the node's
// port otherwise. A new server can join through its link alone: the panel
// gives a one-line install command with a join code, the server installs and
// dials in, and the panel adds it, no port to open anywhere.

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/xtaci/smux"

	"github.com/pedramrj/dunvex/internal/node"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/util"
)

const (
	keyJoins    = "node_joins"     // join codes waiting for their server (JSON)
	keyLinkURL  = "node_link_url"  // where nodes reach the panel (what admins open it at)
	keyLinkDial = "node_link_dial" // the panel server itself, tried first (past a CDN)
	joinTTL     = 24 * time.Hour
	installNode = "bash <(curl -Ls https://raw.githubusercontent.com/pedramrj/Dunvex/main/install.sh) node"
)

// nodeLinks are the links up now, by the node's certificate fingerprint.
type nodeLinks struct {
	mu    sync.Mutex
	byFP  map[string]*smux.Session
	tries map[string][]time.Time // join attempts by address, to slow anyone guessing
	said  map[string]time.Time   // a refused join last logged, by address (once an hour)
	host  string                 // the panel address last noted (see notePanelHost)
}

func (s *Server) links() *nodeLinks {
	s.linksOnce.Do(func() {
		s.nodeLinks = &nodeLinks{byFP: map[string]*smux.Session{}, tries: map[string][]time.Time{}, said: map[string]time.Time{}}
	})
	return s.nodeLinks
}

// session is the node's link, if one is up.
func (l *nodeLinks) session(fp string) *smux.Session {
	l.mu.Lock()
	defer l.mu.Unlock()
	if s := l.byFP[fp]; s != nil && !s.IsClosed() {
		return s
	}
	return nil
}

func (l *nodeLinks) set(fp string, s *smux.Session) {
	l.mu.Lock()
	old := l.byFP[fp]
	l.byFP[fp] = s
	l.mu.Unlock()
	if old != nil && old != s {
		old.Close()
	}
}

func (l *nodeLinks) drop(fp string, s *smux.Session) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.byFP[fp] == s {
		delete(l.byFP, fp)
	}
}

// allowJoin keeps one address to 20 join attempts in 10 minutes.
func (l *nodeLinks) allowJoin(addr string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	kept := l.tries[addr][:0]
	for _, t := range l.tries[addr] {
		if now.Sub(t) < 10*time.Minute {
			kept = append(kept, t)
		}
	}
	if len(kept) >= 20 {
		l.tries[addr] = kept
		return false
	}
	l.tries[addr] = append(kept, now)
	return true
}

// sayOnce says whether a refused join from addr is worth logging (once an hour).
func (l *nodeLinks) sayOnce(addr string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if time.Since(l.said[addr]) < time.Hour {
		return false
	}
	l.said[addr] = time.Now()
	return true
}

// linkDialer opens a connection to the node with fingerprint fp: a stream of
// its link while it is up, its port otherwise.
func (s *Server) linkDialer(fp string) func(ctx context.Context, network, addr string) (net.Conn, error) {
	var d net.Dialer
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		if sess := s.links().session(fp); sess != nil {
			if st, err := sess.OpenStream(); err == nil {
				return st, nil
			}
		}
		return d.DialContext(ctx, network, addr)
	}
}

// nodeLink takes a node's link (GET <panel>/api/node-link, switching to the
// link protocol). Only a node gets an answer: anything else, or a server not
// added and not joining, gets a 404 like any unknown path.
func (s *Server) nodeLink(w http.ResponseWriter, r *http.Request) {
	fp := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Dvx-Node")))
	if !strings.EqualFold(r.Header.Get("Upgrade"), node.LinkProto) || !isFingerprint(fp) {
		http.NotFound(w, r)
		return
	}
	remote, _, _ := net.SplitHostPort(r.RemoteAddr)
	joining := r.Header.Get("X-Dvx-Join") == "1"
	n, _ := s.nodeByFingerprint(fp)
	if n == nil && (!joining || !s.joinsWaiting() || !s.links().allowJoin(remote)) {
		http.NotFound(w, r)
		return
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "the link needs HTTP/1.1", http.StatusHTTPVersionNotSupported)
		return
	}
	conn, rw, err := hj.Hijack()
	if err != nil {
		return
	}
	conn.SetDeadline(time.Time{})
	rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: " + node.LinkProto + "\r\n\r\n")
	if rw.Flush() != nil {
		conn.Close()
		return
	}
	sess, err := smux.Client(&node.BufConn{Conn: conn, R: rw.Reader}, node.LinkConfig())
	if err != nil {
		conn.Close()
		return
	}
	go s.takeLink(sess, fp, n, remote, joining)
}

// takeLink proves who is at the other end (each stream is pinned TLS both
// ways: only the node with that certificate gets through, and a joining one
// shows its code only to this panel), then keeps the link until it breaks.
// A server that brings a join code spends it, even one added before (see
// finishJoin), so the dialog that made the code sees it arrive.
func (s *Server) takeLink(sess *smux.Session, fp string, n *store.Node, remote string, joining bool) {
	defer sess.Close()
	cert, err := s.hub().panelCert()
	if err != nil {
		return
	}
	c := node.NewClientVia("node-link", fp, cert, func(context.Context, string, string) (net.Conn, error) { return sess.OpenStream() })
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	proven := false
	if joining {
		rep, err := c.Join(ctx)
		if err == nil {
			var joined *store.Node
			if joined, err = s.finishJoin(rep, fp, remote); err == nil {
				n, proven = joined, true
			}
		}
		if err != nil && n == nil {
			cancel()
			if s.links().sayOnce(remote) {
				s.St.Log("node", "a server at %s could not join: %v", remote, err)
			}
			return
		}
	}
	if !proven {
		if _, err := c.Status(ctx); err != nil {
			cancel()
			return
		}
	}
	cancel()
	id := n.ID // n is sync's from here on
	s.links().set(fp, sess)
	s.hub().closeIdle(id)
	if live := s.hub().snapshot(id); live.Error != "" || live.Status == nil {
		s.St.Log("node", "server %s is linked to the panel from %s", n.Name, remote)
	}
	go s.hub().sync(n) // the server's protocols and users now, not at the next round
	<-sess.CloseChan()
	s.links().drop(fp, sess)
	s.hub().closeIdle(id)
}

// localHost is a host only this machine or its network can reach.
func localHost(hostport string) bool {
	h := hostport
	if x, _, err := net.SplitHostPort(hostport); err == nil {
		h = x
	}
	if strings.EqualFold(h, "localhost") || strings.HasSuffix(strings.ToLower(h), ".localhost") {
		return true
	}
	ip := net.ParseIP(strings.Trim(h, "[]"))
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified())
}

func isFingerprint(s string) bool {
	b, err := hex.DecodeString(s)
	return err == nil && len(b) == sha256.Size
}

func (s *Server) nodeByFingerprint(fp string) (*store.Node, error) {
	list, err := s.St.Nodes()
	if err != nil {
		return nil, err
	}
	for _, n := range list {
		if strings.EqualFold(n.Fingerprint, fp) {
			return n, nil
		}
	}
	return nil, errors.New("not found")
}

// ---------------------------------------------------------------- joins

// nodeJoin is a join code waiting for its server: the server it will be (as
// the admin described it), until it comes or the code expires.
type nodeJoin struct {
	ID   string     `json:"id"`
	Hash string     `json:"hash"` // SHA-256 of the code; the code itself is only in the command
	Node store.Node `json:"node"` // name, role, relay settings, domain
	// a Bridge relay's carriers, which store.Node keeps out of JSON (its keys
	// and a relay's tunnel secret are made when it joins, never kept here)
	Bridge  string `json:"bridge,omitempty"`
	Created int64  `json:"created"`
	Expires int64  `json:"expires"`
	NodeID  int64  `json:"nodeId,omitempty"` // the server that joined with it
}

func (s *Server) loadJoins() []nodeJoin {
	var list []nodeJoin
	json.Unmarshal([]byte(s.St.GetSetting(keyJoins, "")), &list)
	now := time.Now().Unix()
	kept := list[:0]
	for _, j := range list {
		if now < j.Expires || (j.NodeID != 0 && now < j.Expires+int64(joinTTL/time.Second)) {
			kept = append(kept, j)
		}
	}
	return kept
}

func (s *Server) saveJoins(list []nodeJoin) {
	b, _ := json.Marshal(list)
	s.St.SetSetting(keyJoins, string(b))
}

// joinsWaiting says whether any join code is open (else no server may join).
func (s *Server) joinsWaiting() bool {
	s.joinMu.Lock()
	defer s.joinMu.Unlock()
	now := time.Now().Unix()
	for _, j := range s.loadJoins() {
		if j.NodeID == 0 && now < j.Expires {
			return true
		}
	}
	return false
}

func hashCode(code string) string {
	sum := sha256.Sum256([]byte(code))
	return hex.EncodeToString(sum[:])
}

// finishJoin adds the server that brought a waiting join code: the code is
// spent, and the server is added as the admin described it, at the address it
// gives for itself (else where its link came from). A server added before by
// its token whose pairing never got through (its port was closed) is the same
// server: the join takes its entry over. One added and working already only
// spends the code, and stays as it is.
func (s *Server) finishJoin(rep node.JoinReply, fp, remote string) (*store.Node, error) {
	s.joinMu.Lock()
	defer s.joinMu.Unlock()
	old, _ := s.nodeByFingerprint(fp)
	list := s.loadJoins()
	want, now := hashCode(rep.Code), time.Now().Unix()
	for i := range list {
		j := &list[i]
		if j.NodeID != 0 || now >= j.Expires || subtle.ConstantTimeCompare([]byte(j.Hash), []byte(want)) != 1 {
			continue
		}
		n := j.Node
		if old != nil && old.Paired() {
			n = *old
		} else {
			n.Fingerprint, n.Secret, n.Enabled = fp, "", true // pinned by the join: nothing left to pair
			// what JSON could not carry: a Bridge relay's carriers, and the
			// secrets a reverse or Bridge relay needs, made now
			n.BridgeJSON = j.Bridge
			if n.Reverse() && n.RelaySecret == "" {
				n.RelaySecret = util.RandomString(32)
			}
			if err := ensureBridgeKeys(&n); err != nil {
				return nil, err
			}
			n.Address, n.AgentPort = strings.TrimSpace(rep.Host), rep.Port
			if n.Address == "" || strings.ContainsAny(n.Address, " /") || localHost(n.Address) {
				n.Address = remote
			}
			if n.AgentPort < 1 || n.AgentPort > 65535 {
				n.AgentPort = node.DefaultPort
			}
			var err error
			if old != nil {
				n.ID, n.CreatedAt, n.LastSeen, n.CertSHA256 = old.ID, old.CreatedAt, old.LastSeen, old.CertSHA256
				n.Names, n.NamesOnly, n.RealCert = old.Names, old.NamesOnly, old.RealCert
				err = s.St.UpdateNode(&n)
			} else {
				n.ID = 0
				err = s.St.CreateNode(&n)
			}
			if err != nil {
				return nil, err
			}
		}
		j.NodeID = n.ID
		s.saveJoins(list)
		s.St.Log("node", "server %s joined from %s through its link", n.Name, remote)
		s.applyTunnels() // a reverse relay to this server: its links start now
		return &n, nil
	}
	if old != nil {
		return old, nil // added already (a link that came back before the push spent its code)
	}
	return nil, errors.New("its join code is wrong, used or expired")
}

// createJoin makes a join code for a new server and the command that installs
// it (POST /nodes/joins): the server joins by itself, through any firewall.
func (s *Server) createJoin(w http.ResponseWriter, r *http.Request) {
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
	// a name in use now, not when the server comes and nobody is told
	if list, err := s.St.Nodes(); err == nil {
		for _, other := range list {
			if other.Name == n.Name {
				fail(w, 400, fmt.Sprintf("a server named %q already exists", n.Name))
				return
			}
		}
	}
	cert, err := s.hub().panelCert()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	linkURL, dial := s.linkFrom(r)
	code := util.RandomString(40)
	j := node.Join{URL: linkURL, Dial: dial, Panel: node.Fingerprint(cert.Certificate[0]), Code: code}
	now := time.Now()
	nj := nodeJoin{ID: util.RandomLower(12), Hash: hashCode(code), Node: *n, Bridge: n.BridgeJSON, Created: now.Unix(), Expires: now.Add(joinTTL).Unix()}
	s.joinMu.Lock()
	s.saveJoins(append(s.loadJoins(), nj))
	s.joinMu.Unlock()
	s.St.SetSetting(keyLinkURL, linkURL) // every server's link goes here from now on
	s.St.SetSetting(keyLinkDial, dial)
	s.St.Log("node", "%s made an install command for the server %s", adminOf(r).Username, n.Name)
	cmd := installNode + " " + j.String()
	writeJSON(w, 200, map[string]any{"id": nj.ID, "command": cmd, "commandIran": "DUNVEX_NODE_PORT=2096 " + cmd, "expires": nj.Expires})
}

// joinState is how a join is going (GET /nodes/joins/{id}): waiting, joined
// (with the server), or expired.
func (s *Server) joinState(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.joinMu.Lock()
	list := s.loadJoins()
	s.joinMu.Unlock()
	for _, j := range list {
		if j.ID != id {
			continue
		}
		switch {
		case j.NodeID != 0:
			out := map[string]any{"state": "joined", "nodeId": j.NodeID}
			if n, err := s.St.NodeByID(j.NodeID); err == nil {
				inbounds, _ := s.St.Inbounds()
				out["node"] = s.viewNode(n, inbounds)
			}
			writeJSON(w, 200, out)
		case time.Now().Unix() >= j.Expires:
			writeJSON(w, 200, map[string]any{"state": "expired"})
		default:
			writeJSON(w, 200, map[string]any{"state": "waiting", "expires": j.Expires})
		}
		return
	}
	writeJSON(w, 200, map[string]any{"state": "expired"})
}

// cancelJoin takes a join code back (DELETE /nodes/joins/{id}).
func (s *Server) cancelJoin(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.joinMu.Lock()
	list := s.loadJoins()
	kept := list[:0]
	for _, j := range list {
		if j.ID != id || j.NodeID != 0 {
			kept = append(kept, j)
		}
	}
	s.saveJoins(kept)
	s.joinMu.Unlock()
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// linkFrom is where nodes reach this panel, as the admin's own request shows
// it (the address the panel is open at), and the panel server's own address
// on that port, tried first so a CDN in front of the name is no obstacle.
func (s *Server) linkFrom(r *http.Request) (linkURL, dial string) {
	scheme := "http"
	if r.TLS != nil || s.St.GetSetting("panel_tls", "false") == "true" {
		scheme = "https"
	}
	host := r.Host
	if host == "" || localHost(host) {
		host = net.JoinHostPort(s.Env().Host, s.St.GetSetting("panel_port", "2096")) // not through a tunnel to this machine
	}
	linkURL = scheme + "://" + host + s.PanelPath() + "api/node-link"
	port := map[string]string{"https": "443", "http": "80"}[scheme]
	name := host
	if h, p, err := net.SplitHostPort(host); err == nil {
		name, port = h, p
	}
	if ip := s.Sys.PublicIP(); ip != "" && ip != name {
		dial = net.JoinHostPort(ip, port)
	}
	return linkURL, dial
}

// panelLink is where every node's link goes: what admins open the panel at
// (noted from their requests), else what the settings say.
func (s *Server) panelLink() *node.Link {
	u, d := s.St.GetSetting(keyLinkURL, ""), s.St.GetSetting(keyLinkDial, "")
	if u == "" {
		return nil
	}
	return &node.Link{URL: u, Dial: d}
}

// notePanelHost keeps where admins open the panel (once it changes), so every
// node's link goes to an address the panel really answers at.
func (s *Server) notePanelHost(r *http.Request) {
	if r.Host == "" || localHost(r.Host) {
		return // an admin through a tunnel to this machine: no node could go there
	}
	l := s.links()
	l.mu.Lock()
	same := l.host == r.Host
	l.host = r.Host
	l.mu.Unlock()
	if same {
		return
	}
	u, d := s.linkFrom(r)
	if s.St.GetSetting(keyLinkURL, "") != u || s.St.GetSetting(keyLinkDial, "") != d {
		s.St.SetSetting(keyLinkURL, u)
		s.St.SetSetting(keyLinkDial, d)
		s.KickNodes() // every node learns the address at the next push
	}
}
