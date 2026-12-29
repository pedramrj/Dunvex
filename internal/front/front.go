// Package front shares a TLS port between the CDN protocols (WebSocket,
// HTTPUpgrade, XHTTP and gRPC): it takes the TLS once, with the server's
// certificate, and sends each request on by its path to the protocol, which
// listens without TLS on a loopback port. On the panel's port the panel's own
// HTTPS server asks it first (Handler); on any other shared port it runs its
// own listener.
package front

import (
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/http/httputil"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pedramrj/dunvex/internal/cdn"
	"github.com/pedramrj/dunvex/internal/tlsmgr"
)

// Route sends requests under Path to Addr.
type Route struct {
	Path string // "/abc": the path itself and everything under it
	Addr string // "127.0.0.1:port"
	H2   bool   // the protocol speaks HTTP/2 without TLS (gRPC, XHTTP)
}

// Server holds the routes of every shared port.
type Server struct {
	mu     sync.RWMutex
	routes map[int][]Route // port → routes, longest path first
	panel  int             // the panel's port (its HTTPS server asks Handler)
	lns    map[int]*listener

	// fallback answers what is for no protocol on a port of its own (the
	// old links of another panel that came to the same port); nil = not found
	fallback func(w http.ResponseWriter, r *http.Request, port int)

	old [2]string // the certificate links pinned until lately, and its key
}

// SetFallback sets what answers a request for no protocol on a shared port of its own.
func (s *Server) SetFallback(fn func(w http.ResponseWriter, r *http.Request, port int)) {
	s.mu.Lock()
	s.fallback = fn
	s.mu.Unlock()
}

type listener struct {
	srv  *http.Server
	keys string // what it was started with
}

// Apply sets the routes of every shared port. The panel's port is served by
// the panel (Match); every other port gets a listener here, with the
// certificate files given (reloaded when they change).
func (s *Server) Apply(routes map[int][]Route, panelPort int, certFile, keyFile string) map[int]error {
	for p := range routes {
		sort.Slice(routes[p], func(i, j int) bool { return len(routes[p][i].Path) > len(routes[p][j].Path) })
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.routes, s.panel = routes, panelPort
	if s.lns == nil {
		s.lns = map[int]*listener{}
	}
	errs := map[int]error{}
	keys := certFile + "|" + keyFile
	for port, l := range s.lns {
		if _, ok := routes[port]; !ok || port == panelPort || l.keys != keys {
			l.srv.Close()
			delete(s.lns, port)
		}
	}
	for port := range routes {
		if port == panelPort || s.lns[port] != nil {
			continue
		}
		if certFile == "" {
			errs[port] = errors.New("the shared port " + strconv.Itoa(port) + " needs a TLS certificate")
			continue
		}
		ln, err := net.Listen("tcp", ":"+strconv.Itoa(port))
		if err != nil {
			errs[port] = err
			continue
		}
		srv := &http.Server{Handler: s.portHandler(port), ReadHeaderTimeout: 15 * time.Second, IdleTimeout: 120 * time.Second,
			TLSConfig: s.tlsConfig(certFile, keyFile)}
		s.lns[port] = &listener{srv: srv, keys: keys}
		go srv.ServeTLS(ln, "", "")
	}
	return errs
}

func (s *Server) tlsConfig(certFile, keyFile string) *tls.Config {
	rl := &tlsmgr.Reloader{Cert: certFile, Key: keyFile, Old: func(string) (string, string) { return s.Old() }}
	return &tls.Config{GetCertificate: rl.GetCertificate, NextProtos: []string{"h2", "http/1.1"}}
}

// SetOld says where the certificate is that links pinned until lately, "" when
// none stays beside the one of now (tlsmgr.Beside). The listeners stay open.
func (s *Server) SetOld(certFile, keyFile string) {
	s.mu.Lock()
	s.old = [2]string{certFile, keyFile}
	s.mu.Unlock()
}

// Old is the certificate SetOld named.
func (s *Server) Old() (certFile, keyFile string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.old[0], s.old[1]
}

// Close stops every listener.
func (s *Server) Close() { s.Apply(nil, 0, "", "") }

// Ports are the shared ports with a listener here.
func (s *Server) Ports() []int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []int
	for p := range s.lns {
		out = append(out, p)
	}
	sort.Ints(out)
	return out
}

func (s *Server) match(port int, path string) (Route, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, r := range s.routes[port] {
		if path == r.Path || strings.HasPrefix(path, r.Path+"/") {
			return r, true
		}
	}
	return Route{}, false
}

// ServePanel answers a request of the panel's HTTPS server when its path
// belongs to a CDN protocol on the panel's port; false leaves it to the panel.
func (s *Server) ServePanel(w http.ResponseWriter, r *http.Request) bool {
	s.mu.RLock()
	port := s.panel
	s.mu.RUnlock()
	if port == 0 || r.TLS == nil {
		return false
	}
	rt, ok := s.match(port, r.URL.Path)
	if !ok {
		return false
	}
	proxyFor(rt).ServeHTTP(w, r)
	return true
}

// portHandler serves a shared port of its own: a request for no protocol
// goes to the fallback, else looks like an empty site.
func (s *Server) portHandler(port int) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rt, ok := s.match(port, r.URL.Path); ok {
			proxyFor(rt).ServeHTTP(w, r)
			return
		}
		s.mu.RLock()
		fb := s.fallback
		s.mu.RUnlock()
		if fb != nil {
			fb(w, r, port)
			return
		}
		http.NotFound(w, r)
	})
}

var (
	proxies sync.Map // Route → *httputil.ReverseProxy
	dialer  = &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
)

func proxyFor(rt Route) *httputil.ReverseProxy {
	if p, ok := proxies.Load(rt); ok {
		return p.(*httputil.ReverseProxy)
	}
	var tr http.RoundTripper
	if rt.H2 {
		// h2c (HTTP/2 without TLS, prior knowledge): no TLS behind the front
		h2c := new(http.Protocols)
		h2c.SetUnencryptedHTTP2(true)
		tr = &http.Transport{DialContext: dialer.DialContext, Protocols: h2c, MaxIdleConnsPerHost: 64, IdleConnTimeout: 90 * time.Second,
			HTTP2: &http.HTTP2Config{SendPingTimeout: 60 * time.Second}}
	} else {
		tr = &http.Transport{DialContext: dialer.DialContext, MaxIdleConnsPerHost: 64, IdleConnTimeout: 90 * time.Second}
	}
	p := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL.Scheme, pr.Out.URL.Host = "http", rt.Addr
			pr.Out.Host = pr.In.Host // the protocols may check the Host they were given
			pr.Out.Header.Set("CF-Connecting-IP", clientIP(pr.In))
		},
		Transport:     tr,
		FlushInterval: -1, // streams go through as they come
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			w.WriteHeader(http.StatusBadGateway)
		},
	}
	actual, _ := proxies.LoadOrStore(rt, p)
	return actual.(*httputil.ReverseProxy)
}

// clientIP is the user's own address: Cloudflare's header when the request
// came from Cloudflare, else the connection's address. The protocols read it
// from CF-Connecting-IP (trustedXForwardedFor), so a user who is not behind
// Cloudflare cannot claim another address.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if ip := net.ParseIP(host); ip != nil && cdn.IsCloudflare(ip) {
		if v := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); net.ParseIP(v) != nil {
			return v
		}
	}
	return host
}
