package server

// The entry networks that put Cloudflare in front of this server, beside the
// chains of entries.go: a Cloudflare Tunnel that cloudflared keeps open from
// here, and a Cloudflare Worker that relays WebSocket to here. Their configs
// are plain configs that every app opens: the user meets only Cloudflare's
// edge, and this server still serves, counts and limits every connection
// (the protocols read the user's own address from X-Forwarded-For).

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pedramrj/dunvex/internal/cdn"
	"github.com/pedramrj/dunvex/internal/coremgr"
	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
)

const (
	entryTunnel = "tunnel" // Cloudflare Tunnel: cloudflared on this server
	entryWorker = "worker" // a Cloudflare Worker that relays WebSocket here

	edgeKey     = "entry_edge" // what Dunvex made at Cloudflare for them, JSON (with the tunnel's secret)
	tunnelQuick = "quick"      // a trycloudflare.com name, no account, a new name at every start
	tunnelNamed = "named"      // a name in the owner's Cloudflare domain
)

// entryEdge reports whether network id stands in front of the server (plain
// configs) rather than being a first hop in the user's app.
func entryEdge(id string) bool { return id == entryTunnel || id == entryWorker }

// edgeMade is what Dunvex made at Cloudflare. The panel never sees Secret.
type edgeMade struct {
	Account string `json:"account,omitempty"` // the tunnel's account
	Tunnel  string `json:"tunnel,omitempty"`  // its id
	Secret  string `json:"secret,omitempty"`  // its secret (base64)
	Host    string `json:"host,omitempty"`    // the name pointed at it

	WAccount string `json:"wAccount,omitempty"` // the Worker's account
	Worker   string `json:"worker,omitempty"`   // its script
	WHost    string `json:"wHost,omitempty"`    // the name it answers at
	WFor     string `json:"wFor,omitempty"`     // the domain asked for it ("" = workers.dev)
	WOrigin  string `json:"wOrigin,omitempty"`  // the name of this server it relays to
}

func (s *Server) edgeMade() edgeMade {
	var e edgeMade
	json.Unmarshal([]byte(s.St.GetSetting(edgeKey, "{}")), &e)
	return e
}

func (s *Server) saveEdgeMade(e edgeMade) error {
	b, _ := json.Marshal(e)
	return s.St.SetSetting(edgeKey, string(b))
}

var hostRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)

// edgeCheck says what is wrong with the tunnel's or the Worker's setting.
func edgeCheck(id string, n entryNet) string {
	if !n.On {
		return ""
	}
	if id == entryTunnel {
		switch n.Mode {
		case "", tunnelQuick:
		case tunnelNamed:
			if !hostRe.MatchString(n.Host) || len(n.Host) > 253 {
				return "a named tunnel needs a name in one of your Cloudflare domains, such as tunnel.example.com"
			}
		default:
			return "the tunnel is quick or named"
		}
	}
	if id == entryWorker && n.Host != "" && (!hostRe.MatchString(n.Host) || len(n.Host) > 253) {
		return "the relay's domain is a name such as relay.example.com, or empty for workers.dev"
	}
	return ""
}

// ---------------------------------------------------------------- what they carry

// edgeOrigin is one protocol of this server as Cloudflare reaches it.
type edgeOrigin struct {
	in   *store.Inbound
	p    *protocol.Preset
	tls  bool
	path string // what its requests' paths start with, without a closing slash ("" = the root)
	host string // the Host header it insists on ("" = any)
}

// quick: a quick tunnel cannot ask the protocol for HTTP/2, so no gRPC.
func (o edgeOrigin) quick() bool { return o.p.Transport() != "grpc" }

// workerPorts are the HTTPS ports a Worker's requests reach.
var workerPorts = map[int]bool{443: true, 2053: true, 2083: true, 2087: true, 2096: true, 8443: true}

// relayable: a Worker passes WebSocket on, with TLS, to a port it may reach
// and with the Host of the name it calls.
func (o edgeOrigin) relayable(origin string) bool {
	return o.p.Transport() == "ws" && o.tls && workerPorts[o.in.Port] && (o.host == "" || strings.EqualFold(o.host, origin))
}

// edgeOrigins are the protocols a tunnel or a Worker can carry: this server's
// CDN protocols (WebSocket, HTTPUpgrade, XHTTP, gRPC), told apart by path; a
// protocol at a path another one already has is left out.
func (s *Server) edgeOrigins() []edgeOrigin {
	inbounds, _ := s.St.Inbounds()
	var out []edgeOrigin
	seen := map[string]bool{}
	for _, in := range inbounds {
		p := protocol.Get(in.Preset)
		if !in.Enabled || in.NodeID != 0 || p == nil || p.Group != "cdn" {
			continue
		}
		o := edgeOrigin{in: in, p: p, tls: p.Security == "tls", host: strings.TrimSpace(in.Str("host"))}
		switch p.Transport() {
		case "grpc":
			o.path = "/" + strings.Trim(in.Str("serviceName"), "/")
		case "ws", "httpupgrade", "xhttp":
			path, _, _ := strings.Cut(in.Str("path"), "?")
			o.path = "/" + strings.Trim(path, "/")
		default:
			continue
		}
		o.path = strings.TrimSuffix(o.path, "/")
		if seen[o.path] {
			continue
		}
		seen[o.path] = true
		out = append(out, o)
	}
	return out
}

// quickOrigin is the protocol a quick tunnel carries: the one chosen, else
// the first that can go.
func quickOrigin(origins []edgeOrigin, want int64) *edgeOrigin {
	var first *edgeOrigin
	for i := range origins {
		o := &origins[i]
		if !o.quick() {
			continue
		}
		if o.in.ID == want {
			return o
		}
		if first == nil {
			first = o
		}
	}
	return first
}

// workerOrigin is the name a Worker reaches this server at: its domain, with
// a real certificate ("" when it has none).
func (s *Server) workerOrigin() string {
	env := s.Env()
	if env.SelfSigned {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(env.Domain))
}

// edgeFor are the protocols network id gives configs to, and the name those
// configs go to ("" while there is none yet: a quick tunnel still starting, a
// tunnel or Worker not made).
func (s *Server) edgeFor(id string, n entryNet) (list []edgeOrigin, host string) {
	origins := s.edgeOrigins()
	switch id {
	case entryTunnel:
		if n.Mode == tunnelNamed {
			if m := s.edgeMade(); m.Tunnel != "" && strings.EqualFold(m.Host, n.Host) {
				host = m.Host
			}
			return origins, host
		}
		if o := quickOrigin(origins, n.Inbound); o != nil {
			return []edgeOrigin{*o}, s.edge.quickHost()
		}
	case entryWorker:
		origin := s.workerOrigin()
		for _, o := range origins {
			if o.relayable(origin) {
				list = append(list, o)
			}
		}
		if m := s.edgeMade(); m.Worker != "" && m.WOrigin == origin && strings.EqualFold(m.WFor, n.Host) {
			host = m.WHost
		}
		return list, host
	}
	return nil, ""
}

// edgeCopy is a protocol's config at Cloudflare's name: port 443 (80 without
// TLS), that name as SNI and Host, the CDN's certificate (never this
// server's) and none of this server's ECH.
func edgeCopy(o edgeOrigin, host, path string, env protocol.Env) (*store.Inbound, protocol.Env) {
	c := cdnCopy(o.in, host, host)
	c.Params["host"] = host // Cloudflare's edge goes by it; cloudflared gives the protocol its own
	if path != "" {
		c.Params["path"] = path
	}
	c.Port = 443
	if !o.tls {
		c.Port = 80
	}
	env.SelfSigned, env.CertSHA256 = false, ""
	env.Domain, env.Host = host, host
	env.ECH, env.Download = nil, nil
	return c, env
}

// workerPath is a config's path through the Worker: the protocol's port, then
// its own path (the Worker sends /2087/ws on to this server's 2087 at /ws).
func workerPath(o edgeOrigin) string {
	p := o.in.Str("path")
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return "/" + strconv.Itoa(o.in.Port) + p
}

// edgeItems adds the configs through the tunnel and the Worker: for each
// protocol they carry that this user has, its config at Cloudflare's name.
func (s *Server) edgeItems(u *store.User, nets map[string]entryNet, live []string, items []profileItem, seen map[string]bool) []profileItem {
	base := map[int64]string{} // inbound → the name of its config straight to the server
	has := map[int64]bool{}
	for _, it := range items {
		if strings.HasPrefix(it.via, entryVia) {
			continue
		}
		has[it.in.ID] = true
		if _, ok := base[it.in.ID]; !ok && it.via == "" {
			base[it.in.ID] = it.name
		}
	}
	out := items
	local := s.Env()
	for _, id := range live {
		if !entryEdge(id) {
			continue
		}
		n := nets[id]
		list, host := s.edgeFor(id, n)
		if host == "" {
			continue
		}
		for _, o := range list {
			if !has[o.in.ID] || entryOff(o.in, id) {
				continue
			}
			name := base[o.in.ID]
			if name == "" { // the user reaches it only through the CDN
				name = s.configFlags()[0] + remarkFor(o.in, o.p, u, s.St.GetSetting("sub_title", "Dunvex"), s.nodeMap())
			}
			name += " · " + entryTitle(id, n)
			if seen[name] {
				continue
			}
			seen[name] = true
			path := ""
			if id == entryWorker {
				path = workerPath(o)
			}
			in, env := edgeCopy(o, host, path, local)
			out = append(out, profileItem{o.p, in, name, env, entryVia + id, 0})
		}
	}
	return out
}

// ---------------------------------------------------------------- the tunnel

// edgeRun is this server's cloudflared.
type edgeRun struct {
	once  sync.Once
	kick  chan struct{}
	mu    sync.Mutex
	core  *engine.Core
	quick string    // the name the running quick tunnel got
	args  string    // the flags it runs with
	tried time.Time // the last download of cloudflared
	busy  bool      // downloading it
	err   string    // why it does not run
}

// quickRe finds a quick tunnel's name in cloudflared's log: words joined by
// hyphens (never api.trycloudflare.com, where it asks for one)
var quickRe = regexp.MustCompile(`https://([a-z0-9]+(?:-[a-z0-9]+)+\.trycloudflare\.com)\b`)

func (e *edgeRun) quickHost() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.quick
}

// installCloudflared downloads cloudflared (tests replace it).
var installCloudflared = func(binDir string) error {
	_, err := coremgr.InstallCloudflared(binDir)
	return err
}

// kickTunnel brings cloudflared in line with the settings: after every apply
// of the protocols (KickNodes) and every save, and each minute while it runs.
func (s *Server) kickTunnel() {
	if s.Mgr == nil {
		return
	}
	s.edge.mu.Lock()
	kick := s.edge.kick
	s.edge.mu.Unlock()
	if kick == nil {
		if !s.entryNets()[entryTunnel].On {
			return // never on since this start: nothing to run or stop
		}
		s.edge.once.Do(func() {
			k := make(chan struct{}, 1)
			s.edge.mu.Lock()
			s.edge.kick = k
			s.edge.mu.Unlock()
			go func() {
				t := time.NewTicker(time.Minute)
				defer t.Stop()
				for {
					s.applyTunnel()
					select {
					case <-k:
					case <-t.C:
					}
				}
			}()
		})
		s.edge.mu.Lock()
		kick = s.edge.kick
		s.edge.mu.Unlock()
	}
	select {
	case kick <- struct{}{}:
	default:
	}
}

// tunnelCore is cloudflared as a supervised process, beside the cores.
func (s *Server) tunnelCore() *engine.Core {
	if s.Mgr == nil || s.Mgr.Usque == nil {
		return nil
	}
	s.edge.mu.Lock()
	defer s.edge.mu.Unlock()
	if s.edge.core == nil {
		s.edge.core = &engine.Core{Name: "cloudflared", BinDir: s.Mgr.Usque.BinDir,
			ConfigPath: filepath.Join(filepath.Dir(s.Mgr.Usque.ConfigPath), "cloudflared.args"),
			OnLine: func(line string) bool {
				if m := quickRe.FindStringSubmatch(line); m != nil {
					s.edge.mu.Lock()
					s.edge.quick = m[1]
					s.edge.mu.Unlock()
				}
				return false
			}}
	}
	return s.edge.core
}

// applyTunnel runs cloudflared as the setting says: a named tunnel with a
// route per protocol path, or a quick tunnel to one protocol; it stops when
// the tunnel is off or has nothing to carry.
func (s *Server) applyTunnel() {
	core := s.tunnelCore()
	if core == nil {
		return
	}
	dir := filepath.Dir(core.ConfigPath)
	args, files, why := s.tunnelArgs(s.entryNets()[entryTunnel], dir)
	if args == nil {
		core.Apply(nil)
		s.edge.mu.Lock()
		s.edge.quick, s.edge.args, s.edge.err = "", "", why
		s.edge.mu.Unlock()
		return
	}
	if !core.Installed() {
		s.installTunnel(core.BinDir)
		return
	}
	for path, data := range files {
		if err := os.WriteFile(path, data, 0o600); err != nil {
			s.edge.mu.Lock()
			s.edge.err = err.Error()
			s.edge.mu.Unlock()
			return
		}
	}
	text := strings.Join(args, "\n")
	s.edge.mu.Lock()
	if s.edge.args != text {
		s.edge.quick = "" // a quick tunnel gets a new name at every start
	}
	s.edge.args = text
	s.edge.mu.Unlock()
	err := core.Apply([]byte(text))
	s.edge.mu.Lock()
	s.edge.err = ""
	if err != nil {
		s.edge.err = err.Error()
	}
	s.edge.mu.Unlock()
}

// installTunnel downloads cloudflared in the background, at most every ten
// minutes, then runs the tunnel.
func (s *Server) installTunnel(binDir string) {
	s.edge.mu.Lock()
	if s.edge.busy || time.Since(s.edge.tried) < 10*time.Minute {
		s.edge.mu.Unlock()
		return
	}
	s.edge.busy, s.edge.tried, s.edge.err = true, time.Now(), "downloading cloudflared"
	s.edge.mu.Unlock()
	go func() {
		err := installCloudflared(binDir)
		s.edge.mu.Lock()
		s.edge.busy, s.edge.err = false, ""
		if err != nil {
			s.edge.err = "could not download cloudflared: " + err.Error()
		}
		s.edge.mu.Unlock()
		if err != nil {
			s.St.Log("settings", "the tunnel could not download cloudflared: %v", err)
			return
		}
		s.kickTunnel()
	}()
}

// tunnelArgs are cloudflared's flags and the files they name (path → data);
// nil flags, with the reason, when it should not run.
func (s *Server) tunnelArgs(n entryNet, dir string) (args []string, files map[string][]byte, why string) {
	if !n.On || edgeCheck(entryTunnel, n) != "" {
		return nil, nil, ""
	}
	env := s.Env()
	addr := "127.0.0.1"
	if l := env.Listen; l != "" && l != "0.0.0.0" && l != "::" {
		addr = l
	}
	origin := func(o edgeOrigin) string {
		scheme := "http"
		if o.tls {
			scheme = "https"
		}
		return scheme + "://" + net.JoinHostPort(addr, strconv.Itoa(o.in.Port))
	}
	origins := s.edgeOrigins()
	if n.Mode == tunnelNamed {
		m := s.edgeMade()
		if m.Tunnel == "" || m.Secret == "" || !strings.EqualFold(m.Host, n.Host) {
			return nil, nil, "the tunnel is not made yet: save the setting again"
		}
		if len(origins) == 0 {
			return nil, nil, "this server has no CDN protocol (WebSocket, HTTPUpgrade, XHTTP or gRPC) for the tunnel"
		}
		sort.SliceStable(origins, func(i, j int) bool { return len(origins[i].path) > len(origins[j].path) }) // the longest path first
		var ingress []obj
		for _, o := range origins {
			rule := obj{"hostname": m.Host, "path": "^" + regexp.QuoteMeta(o.path) + "(/.*)?$", "service": origin(o)}
			req := obj{}
			if o.tls {
				req["noTLSVerify"] = true // the protocol's own certificate, on loopback
				if env.Domain != "" {
					req["originServerName"] = env.Domain
				}
			}
			if o.host != "" {
				req["httpHostHeader"] = o.host
			}
			if o.p.Transport() == "grpc" {
				req["http2Origin"] = true
			}
			if len(req) > 0 {
				rule["originRequest"] = req
			}
			ingress = append(ingress, rule)
		}
		ingress = append(ingress, obj{"service": "http_status:404"})
		cred := filepath.Join(dir, "cloudflared-tunnel.json")
		credData, _ := json.Marshal(obj{"AccountTag": m.Account, "TunnelSecret": m.Secret, "TunnelID": m.Tunnel})
		cfg, _ := json.Marshal(obj{"tunnel": m.Tunnel, "credentials-file": cred, "ingress": ingress})
		sum := sha256.Sum256(cfg)
		path := filepath.Join(dir, "cloudflared-"+hex.EncodeToString(sum[:4])+".json") // a new file for new routes: the flags change, so cloudflared restarts
		return []string{"tunnel", "--no-autoupdate", "--config", path, "run"}, map[string][]byte{cred: credData, path: cfg}, ""
	}
	o := quickOrigin(origins, n.Inbound)
	if o == nil {
		return nil, nil, "this server has no WebSocket, HTTPUpgrade or XHTTP protocol for a quick tunnel"
	}
	// an empty file of settings: a cloudflared setup of the server's own (in
	// ~/.cloudflared or /etc/cloudflared) must not add its routes
	path := filepath.Join(dir, "cloudflared-quick.json")
	args = []string{"tunnel", "--no-autoupdate", "--config", path, "--url", origin(*o)}
	if o.tls {
		args = append(args, "--no-tls-verify")
		if env.Domain != "" {
			args = append(args, "--origin-server-name", env.Domain)
		}
	}
	if o.host != "" {
		args = append(args, "--http-host-header", o.host)
	}
	return args, map[string][]byte{path: []byte("{}\n")}, ""
}

// ---------------------------------------------------------------- setting up at Cloudflare

func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// cfNeeds explains a refusal by the permission the token lacks.
func cfNeeds(err error, perm string) error {
	var ae *cdn.APIError
	if errors.As(err, &ae) && (ae.Status == 403 || ae.Code == 10000) {
		return fmt.Errorf("%v: the API token needs the permission %s", err, perm)
	}
	return err
}

// setupEdge makes at Cloudflare what the tunnel and the Worker need, before
// their settings are saved: a named tunnel with its name, a Worker with its
// address. A setting that did not change is not set up again.
func (s *Server) setupEdge(ctx context.Context, prev, nets map[string]entryNet) error {
	m := s.edgeMade()
	before := m
	t := nets[entryTunnel]
	if t.On && t.Mode == tunnelNamed && !(prev[entryTunnel] == t && m.Tunnel != "" && strings.EqualFold(m.Host, t.Host)) {
		if err := s.makeTunnel(ctx, &m, t.Host); err != nil {
			s.saveEdgeMade(m) // a tunnel already made is kept for the next try
			return fmt.Errorf("%s: %v", entryTitle(entryTunnel, t), err)
		}
	}
	w := nets[entryWorker]
	if w.On {
		origin := s.workerOrigin()
		if origin == "" {
			return fmt.Errorf("%s: the relay reaches this server at its domain, with a real certificate: give the server a domain first", entryTitle(entryWorker, w))
		}
		if m.Worker == "" || m.WOrigin != origin || !strings.EqualFold(m.WFor, w.Host) {
			if err := s.makeWorker(ctx, &m, w.Host, origin); err != nil {
				return fmt.Errorf("%s: %v", entryTitle(entryWorker, w), err)
			}
		}
	}
	if m != before {
		return s.saveEdgeMade(m)
	}
	return nil
}

// cloudflare is the API with the token kept on the Domains page.
func (s *Server) cloudflare(perms string) (*cdn.Cloudflare, error) {
	tok := s.cfToken("")
	if tok == "" {
		return nil, fmt.Errorf("save a Cloudflare API token on the Domains page first (permissions: %s)", perms)
	}
	return &cdn.Cloudflare{Base: s.CloudflareAPI, Token: tok}, nil
}

const (
	tunnelPerms = "Account › Cloudflare Tunnel › Edit and Zone › DNS › Edit"
	workerPerms = "Account › Workers Scripts › Edit, and Zone › Workers Routes › Edit for a domain of your own"
)

// makeTunnel makes (or finds again) the named tunnel and points host at it.
func (s *Server) makeTunnel(ctx context.Context, m *edgeMade, host string) error {
	cf, err := s.cloudflare(tunnelPerms)
	if err != nil {
		return err
	}
	z, err := cf.FindZone(ctx, host)
	if err != nil {
		return err
	}
	acc, err := cf.ZoneAccount(ctx, z.ID)
	if err != nil {
		return cfNeeds(err, tunnelPerms)
	}
	if m.Tunnel != "" && m.Account == acc {
		ok, err := cf.TunnelExists(ctx, acc, m.Tunnel)
		if err != nil {
			return cfNeeds(err, tunnelPerms)
		}
		if !ok {
			m.Tunnel, m.Secret, m.Host = "", "", ""
		}
	} else {
		m.Tunnel, m.Secret, m.Host = "", "", ""
	}
	if m.Tunnel == "" {
		secret := make([]byte, 32)
		rand.Read(secret)
		m.Secret = base64.StdEncoding.EncodeToString(secret)
		id, err := cf.CreateTunnel(ctx, acc, "dunvex-"+randomHex(3), m.Secret)
		if err != nil {
			m.Secret = ""
			return cfNeeds(err, tunnelPerms)
		}
		m.Account, m.Tunnel = acc, id
	}
	if err := cf.PointTunnel(ctx, host, m.Tunnel); err != nil {
		return cfNeeds(err, tunnelPerms)
	}
	m.Host = host
	return nil
}

// makeWorker uploads the relay and gives it its address: workers.dev, or the
// owner's domain.
func (s *Server) makeWorker(ctx context.Context, m *edgeMade, want, origin string) error {
	cf, err := s.cloudflare(workerPerms)
	if err != nil {
		return err
	}
	var acc, zone string
	if want != "" {
		z, err := cf.FindZone(ctx, want)
		if err != nil {
			return err
		}
		zone = z.ID
		if acc, err = cf.ZoneAccount(ctx, zone); err != nil {
			return cfNeeds(err, workerPerms)
		}
	} else if acc, err = cf.FirstAccount(ctx); err != nil {
		return cfNeeds(err, workerPerms)
	}
	name := m.Worker
	if name == "" || m.WAccount != acc {
		name = "dunvex-relay-" + randomHex(3)
	}
	if err := cf.PutWorker(ctx, acc, name, workerScript(origin)); err != nil {
		return cfNeeds(err, workerPerms)
	}
	host := want
	if want == "" {
		if host, err = cf.WorkersDev(ctx, acc, name); err != nil {
			return cfNeeds(err, workerPerms)
		}
	} else if err := cf.WorkerDomain(ctx, acc, zone, want, name); err != nil {
		return cfNeeds(err, workerPerms)
	}
	m.WAccount, m.Worker, m.WHost, m.WFor, m.WOrigin = acc, name, host, want, origin
	return nil
}

// workerScript relays WebSocket to this server: the path's first part is the
// protocol's port (one a Worker may reach), the rest its own path. It hands
// on the user's own address, for the device limit. A Worker keeps the port
// of its fetch only from compatibility date 2024-09-02 (allow_custom_ports;
// PutWorker sets a later date), and to a proxied name only Cloudflare's HTTPS
// ports, which is why PORTS is that list.
func workerScript(origin string) string {
	return `// Dunvex relay: WebSocket on to ` + origin + `, nothing else
const ORIGIN = ` + strconv.Quote(origin) + `;
const PORTS = [443, 2053, 2083, 2087, 2096, 8443];
export default {
  async fetch(req) {
    const url = new URL(req.url);
    const m = url.pathname.match(/^\/(\d{2,5})(\/.*)?$/);
    if (!m || !PORTS.includes(Number(m[1])) || (req.headers.get("Upgrade") || "").toLowerCase() !== "websocket") {
      return new Response("Not Found", { status: 404 });
    }
    const headers = new Headers(req.headers);
    const ip = req.headers.get("CF-Connecting-IP");
    if (ip) headers.set("X-Forwarded-For", ip);
    return fetch("https://" + ORIGIN + ":" + m[1] + (m[2] || "/") + url.search, { headers });
  },
};
`
}

// ---------------------------------------------------------------- API

// edgeView is what the panel shows of the tunnel and the Worker.
func (s *Server) edgeView(nets map[string]entryNet) obj {
	var origins []obj
	origin := s.workerOrigin()
	for _, o := range s.edgeOrigins() {
		name := o.in.Remark
		if name == "" {
			name = o.p.Name
		}
		origins = append(origins, obj{"id": o.in.ID, "name": name, "port": o.in.Port, "quick": o.quick(), "relay": o.relayable(origin)})
	}
	tunnel := obj{}
	if n := nets[entryTunnel]; n.On {
		_, tunnel["host"] = s.edgeFor(entryTunnel, n)
		s.edge.mu.Lock()
		errText, core := s.edge.err, s.edge.core
		s.edge.mu.Unlock()
		tunnel["error"] = errText
		if core != nil {
			st := core.Status()
			tunnel["running"] = st.Running
			if st.Error != "" && tunnel["error"] == "" {
				tunnel["error"] = st.Error
			}
		}
	}
	worker := obj{}
	if n := nets[entryWorker]; n.On {
		_, worker["host"] = s.edgeFor(entryWorker, n)
	}
	return obj{"origins": origins, "origin": origin, "token": s.cfToken("") != "", "tunnel": tunnel, "worker": worker}
}
