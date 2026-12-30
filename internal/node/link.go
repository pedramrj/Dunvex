package node

// The link: a node keeps one connection open to its panel, and the panel
// sends its calls through it. A data centre's firewall that lets nothing in,
// or a node behind NAT, then makes no difference: the node dials out, to the
// panel's own address, and outgoing connections are what every data centre
// lets through.
//
// The node asks the panel to switch the connection to the link protocol, and
// it becomes an smux session. The panel opens a stream for each connection
// its client would have dialed to the node's port, and the node serves every
// stream exactly as it serves that port: the same mutual TLS, both
// certificates pinned, the same handler. The link only carries bytes. Who is
// who is proved inside each stream, so the connection to the panel needs no
// trust of its own, and someone in the middle of it learns nothing and can
// change nothing.
//
// A new server joins this way with a Join from the panel: it trusts the
// panel's certificate from the start (as pairing would), and gives its
// one-time code only to that panel, inside a pinned stream.

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/xtaci/smux"

	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
)

// LinkProto is what a node asks the panel to switch its connection to.
const LinkProto = "dunvex-node-link"

const (
	joinPrefix = "dvxjoin1."
	keyLink    = "node_link" // where this node's panel is (JSON Link)
)

// Join is what a new server needs to join a panel by itself: where to reach
// the panel, the panel's identity (the client certificate it presents to its
// nodes), and the one-time code that lets the panel add this server.
type Join struct {
	URL   string `json:"u"`           // http(s)://host[:port]/<panel path>/api/node-link
	Dial  string `json:"d,omitempty"` // host:port of the panel server itself, tried first (past a CDN)
	Panel string `json:"k"`           // SHA-256 of the panel's client certificate, hex
	Code  string `json:"s"`           // one-time join code
}

// String encodes the join for an install command.
func (j Join) String() string {
	b, _ := json.Marshal(j)
	return joinPrefix + base64.RawURLEncoding.EncodeToString(b)
}

// ParseJoin reads the join given to `dunvex node init --join`.
func ParseJoin(s string) (Join, error) {
	var j Join
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, joinPrefix) {
		return j, errors.New("this is not a Dunvex join code (it starts with dvxjoin1.)")
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(s, joinPrefix))
	if err != nil || json.Unmarshal(raw, &j) != nil {
		return j, errors.New("the join code is damaged; copy the command from the panel again")
	}
	if err := checkLinkURL(j.URL); err != nil {
		return j, err
	}
	if j.Dial != "" {
		if _, _, err := net.SplitHostPort(j.Dial); err != nil {
			return j, errors.New("the join code has a bad panel address")
		}
	}
	if b, err := hex.DecodeString(j.Panel); err != nil || len(b) != 32 {
		return j, errors.New("the join code has a bad panel fingerprint")
	}
	if len(j.Code) < 32 {
		return j, errors.New("the join code is too short")
	}
	return j, nil
}

func checkLinkURL(s string) error {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" {
		return errors.New("the join code has no panel address")
	}
	return nil
}

// Link is how a node reaches its panel, kept in its database. Code is set
// while the panel has yet to add the server.
type Link struct {
	URL  string `json:"url"`
	Dial string `json:"dial,omitempty"`
	Code string `json:"code,omitempty"`
}

// LoadLink is the panel's address this node knows (none: ok is false).
func LoadLink(st *store.Store) (Link, bool) {
	var l Link
	if json.Unmarshal([]byte(st.GetSetting(keyLink, "")), &l) != nil || l.URL == "" {
		return Link{}, false
	}
	return l, true
}

// SaveLink keeps l; an empty URL forgets the link.
func SaveLink(st *store.Store, l Link) {
	if l.URL == "" {
		st.SetSetting(keyLink, "")
		return
	}
	b, _ := json.Marshal(l)
	st.SetSetting(keyLink, string(b))
}

// JoinWith readies a node to join the panel of j: the panel's certificate is
// trusted from now on (as pairing would), and the link knows where to go and
// with which code. A node that belongs to another panel is refused.
func JoinWith(st *store.Store, j Join) error {
	if p := st.GetSetting(keyPanel, ""); p != "" && p != j.Panel {
		return errors.New("this server belongs to another panel; run `dunvex node reset` first")
	}
	st.SetSetting(keyPanel, j.Panel)
	st.SetSetting(keySecret, "") // pairing is done: the panel is pinned already
	SaveLink(st, Link{URL: j.URL, Dial: j.Dial, Code: j.Code})
	return nil
}

// JoinReply is what a joining node tells its panel (only that panel: the
// stream it asks through is pinned both ways).
type JoinReply struct {
	Code string `json:"code"`
	Host string `json:"host"` // this server's public address
	Port int    `json:"port"` // its agent's port
}

// LinkConfig is the smux setting both ends of a link use.
func LinkConfig() *smux.Config {
	c := smux.DefaultConfig()
	c.Version = 2
	c.KeepAliveInterval = 10 * time.Second
	c.KeepAliveTimeout = 40 * time.Second
	c.MaxReceiveBuffer = 8 << 20
	return c
}

// BufConn is a connection whose first bytes may already sit in a reader (what
// came after the switch to the link protocol, read with the answer).
type BufConn struct {
	net.Conn
	R *bufio.Reader
}

func (c *BufConn) Read(p []byte) (int, error) { return c.R.Read(p) }

// streams turns an smux session into the listener an http.Server serves.
type streams struct{ s *smux.Session }

func (l streams) Accept() (net.Conn, error) { return l.s.AcceptStream() }
func (l streams) Close() error              { return l.s.Close() }
func (l streams) Addr() net.Addr            { return l.s.LocalAddr() }

// linkWake lets a new address from the panel cut a wait short.
var linkWake = struct {
	once sync.Once
	ch   chan struct{}
}{}

func wakeCh() chan struct{} {
	linkWake.once.Do(func() { linkWake.ch = make(chan struct{}, 1) })
	return linkWake.ch
}

func wakeLink() {
	select {
	case wakeCh() <- struct{}{}:
	default:
	}
}

// RunLink keeps this node's link to its panel open until stop closes, serving
// its streams with srv (the agent's own server: its TLS and its handler). fp
// is the agent certificate's fingerprint, by which the panel knows the node.
// A node that knows no panel address yet waits for one: a node paired the old
// way learns it from the panel's next push.
func (a *Agent) RunLink(stop <-chan struct{}, srv *http.Server, fp string) {
	wait := time.Second
	quiet := 0 // failures since the last one logged
	for {
		l, ok := LoadLink(a.St)
		if !ok {
			select {
			case <-stop:
				return
			case <-wakeCh():
			case <-time.After(time.Minute):
			}
			continue
		}
		up, err := a.linkOnce(stop, srv, l, fp)
		select {
		case <-stop:
			return
		default:
		}
		if up {
			wait, quiet = time.Second, 0
		} else {
			if quiet%10 == 0 {
				log.Printf("node: the link to the panel: %v", err)
			}
			quiet++
			if wait *= 2; wait > time.Minute {
				wait = time.Minute
			}
		}
		select {
		case <-stop:
			return
		case <-wakeCh():
		case <-time.After(wait):
		}
	}
}

// linkOnce dials the panel and serves the link until it breaks. up says the
// link stayed open long enough to count as working.
func (a *Agent) linkOnce(stop <-chan struct{}, srv *http.Server, l Link, fp string) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	conn, err := DialLink(ctx, l, fp)
	cancel()
	if err != nil {
		return false, err
	}
	sess, err := smux.Server(conn, LinkConfig())
	if err != nil {
		conn.Close()
		return false, err
	}
	began := time.Now()
	log.Printf("node: linked to the panel at %s", hostOf(l.URL))
	go func() {
		select {
		case <-stop:
		case <-sess.CloseChan():
		}
		sess.Close()
	}()
	err = srv.ServeTLS(streams{sess}, "", "") // returns when the session ends
	sess.Close()
	if errors.Is(err, http.ErrServerClosed) {
		return true, nil
	}
	return time.Since(began) > 30*time.Second, fmt.Errorf("the link closed: %v", err)
}

func hostOf(raw string) string {
	if u, err := url.Parse(raw); err == nil {
		return u.Host
	}
	return raw
}

// DialLink opens a link to the panel of l for the node with fingerprint fp:
// at the panel server itself first (l.Dial), then at the panel's address.
func DialLink(ctx context.Context, l Link, fp string) (net.Conn, error) {
	u, err := url.Parse(l.URL)
	if err != nil {
		return nil, err
	}
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80"}[u.Scheme]
		if port == "" {
			port = "443"
		}
	}
	targets := []string{net.JoinHostPort(u.Hostname(), port)}
	if l.Dial != "" && l.Dial != targets[0] {
		targets = append([]string{l.Dial}, targets...)
	}
	var last error
	for _, addr := range targets {
		c, err := dialLinkAt(ctx, addr, u, fp, l.Code != "")
		if err == nil {
			return c, nil
		}
		last = err
	}
	return nil, last
}

func dialLinkAt(ctx context.Context, addr string, u *url.URL, fp string, joining bool) (net.Conn, error) {
	d := net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	raw, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	conn := raw
	if u.Scheme == "https" {
		name := u.Hostname()
		if net.ParseIP(name) != nil {
			name = "" // no SNI for an address
		}
		// the link is only a carrier: every stream inside proves both ends
		// with pinned certificates, so this outer TLS checks nothing
		tc := tls.Client(raw, &tls.Config{ServerName: name, NextProtos: []string{"http/1.1"}, MinVersion: tls.VersionTLS12,
			InsecureSkipVerify: true}) // #nosec G402 -- see above
		if dl, ok := ctx.Deadline(); ok {
			tc.SetDeadline(dl)
		}
		if err := tc.HandshakeContext(ctx); err != nil {
			raw.Close()
			return nil, err
		}
		conn = tc
	}
	if dl, ok := ctx.Deadline(); ok {
		conn.SetDeadline(dl)
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	req.Host = u.Host
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", LinkProto)
	req.Header.Set("X-Dvx-Node", fp)
	if joining {
		req.Header.Set("X-Dvx-Join", "1")
	}
	if err := req.Write(conn); err != nil {
		conn.Close()
		return nil, err
	}
	br := bufio.NewReader(conn)
	res, err := http.ReadResponse(br, req)
	if err != nil {
		conn.Close()
		return nil, err
	}
	if res.StatusCode != http.StatusSwitchingProtocols {
		res.Body.Close()
		conn.Close()
		return nil, fmt.Errorf("the panel at %s answered %s", addr, res.Status)
	}
	conn.SetDeadline(time.Time{})
	return &BufConn{Conn: conn, R: br}, nil
}

// join answers the panel this server is joining (only that panel: its
// certificate is pinned): the one-time code, and where this server's agent is.
func (a *Agent) join(w http.ResponseWriter, r *http.Request) {
	l, _ := LoadLink(a.St)
	if l.Code == "" {
		reply(w, http.StatusNotFound, map[string]string{"error": "this server is not joining a panel"})
		return
	}
	host := ""
	if a.Env != nil {
		host = a.Env().Host
	}
	if a.St.GetSetting("node_host", "") == "" && !sysinfo.Public(host) {
		host = "" // not known here: the panel sees where the link comes from
	}
	reply(w, http.StatusOK, JoinReply{Code: l.Code, Host: host, Port: agentPort(a.St)})
}

func agentPort(st *store.Store) int {
	var p int
	fmt.Sscan(st.GetSetting("node_port", ""), &p)
	if p < 1 || p > 65535 {
		p = DefaultPort
	}
	return p
}

// useLink keeps the address the panel sends (the code is spent once the panel
// pushes: it has added this server) and wakes the link if it changed.
func (a *Agent) useLink(l *Link) {
	if l == nil || checkLinkURL(l.URL) != nil {
		return
	}
	old, _ := LoadLink(a.St)
	next := Link{URL: l.URL, Dial: l.Dial}
	if old == next {
		return
	}
	SaveLink(a.St, next)
	if old.URL != next.URL || old.Dial != next.Dial {
		wakeLink()
	}
}
