package server

// Old subscription links. Users brought over from another panel (Backups →
// "Users from another panel") keep the links that panel gave them. Each
// source (one import) is kept in the setting old_links with where its links
// were served; each user's key is in the store (sub_aliases). A request is
// matched by the port it came in on and its path, and the user's own
// subscription is served as if their Dunvex link had been opened.
//
// Links on the panel's own port are answered by the panel. Any other port
// gets a listener here — TLS with the panel's certificate when the old links
// were https — unless a CDN protocol's front already holds it, in which case
// the front hands over what is not for a protocol.

import (
	"crypto/tls"
	"encoding/json"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pedramrj/dunvex/internal/migrate"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/tlsmgr"
)

const oldLinksSetting = "old_links"

// oldSource is one panel the users came from.
type oldSource struct {
	ID     string          `json:"id"`
	Panel  string          `json:"panel"`
	Routes []migrate.Route `json:"routes"`
	Secret string          `json:"secret,omitempty"` // Marzban's signing key: never sent to the browser
	Added  int64           `json:"added"`
	Users  int             `json:"users"`          // how many came in
	File   string          `json:"file,omitempty"` // the backup's file name
}

type oldListener struct {
	tls bool
	srv *http.Server
}

type oldLinks struct {
	mu       sync.Mutex
	loaded   bool
	list     []oldSource
	lns      map[int]*oldListener
	problems map[int]portProblem // port → why no listener could be opened
	pending  map[string]*pendingImport
	change   sync.Mutex // held while users come in, or old links are closed: one at a time
}

// oldSources are the panels users came from, read once and kept.
func (s *Server) oldSources() []oldSource {
	s.old.mu.Lock()
	defer s.old.mu.Unlock()
	if !s.old.loaded {
		var list []oldSource
		if raw := s.St.GetSetting(oldLinksSetting, ""); raw != "" {
			json.Unmarshal([]byte(raw), &list)
		}
		s.old.list, s.old.loaded = list, true
	}
	return s.old.list
}

func (s *Server) saveOldSources(list []oldSource) error {
	if err := s.St.SetSettings(oldLinksValue(list)); err != nil {
		return err
	}
	s.keepOldSources(list)
	return nil
}

// oldLinksValue is the list as the setting old_links keeps it.
func oldLinksValue(list []oldSource) map[string]string {
	raw, _ := json.Marshal(list)
	if len(list) == 0 {
		raw = nil
	}
	return map[string]string{oldLinksSetting: string(raw)}
}

// keepOldSources is for a list that was saved.
func (s *Server) keepOldSources(list []oldSource) {
	s.old.mu.Lock()
	s.old.list, s.old.loaded = list, true
	s.old.mu.Unlock()
}

// serveOldLink answers a request for an old link that came in on port;
// false leaves the request to the caller.
func (s *Server) serveOldLink(w http.ResponseWriter, r *http.Request, port int) bool {
	srcs := s.oldSources()
	if len(srcs) == 0 {
		return false
	}
	for _, src := range srcs {
		for _, rt := range src.Routes {
			if rt.Port != port {
				continue
			}
			key, format, ok := migrate.MatchPath(src.Panel, rt, r.URL.Path)
			if !ok {
				continue
			}
			alias, issued, ok := migrate.Alias(src.Panel, key, src.Secret)
			if !ok {
				continue
			}
			u, since, err := s.St.UserByAlias(src.ID, alias)
			if err != nil {
				continue
			}
			if issued < since {
				continue // the old panel had revoked it, or the user has new keys since
			}
			s.serveSubUser(w, r, u, format)
			return true
		}
	}
	return false
}

// oldPortHandler serves a port that only old links come to: those links,
// the user page they open (under Dunvex's own subscription path, with its
// fonts and pictures), and an empty site for anything else.
func (s *Server) oldPortHandler(port int) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { s.serveOldPort(w, r, port) })
}

func (s *Server) serveOldPort(w http.ResponseWriter, r *http.Request, port int) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	sub, p := s.SubPath(), r.URL.Path
	switch {
	case strings.HasPrefix(p, sub+"_font/"):
		s.serveFont(w, strings.TrimPrefix(p, sub+"_font/"))
	case strings.HasPrefix(p, sub+"_brand/"):
		s.serveBrand(w, strings.TrimPrefix(p, sub+"_brand/"))
	case strings.HasPrefix(p, sub+"_flag/"):
		s.serveFlag(w, strings.TrimPrefix(p, sub+"_flag/"))
	case strings.HasPrefix(p, tlsmgr.Prefix) && s.http01().Answer(w, r):
	case s.serveOldLink(w, r, port):
	case strings.HasPrefix(p, sub) && len(p) > len(sub) && !strings.HasPrefix(p, sub+"shop"):
		s.serveSub(w, r, strings.TrimPrefix(p, sub))
	default:
		decoy(w)
	}
}

// oldLinkPorts are the ports old links come to (but the panel's), with
// whether they are https.
func (s *Server) oldLinkPorts() map[int]bool {
	out := map[int]bool{}
	panel := s.panelPort()
	for _, src := range s.oldSources() {
		for _, rt := range src.Routes {
			if rt.Port <= 0 || rt.Port > 65535 || rt.Port == panel {
				continue
			}
			out[rt.Port] = out[rt.Port] || rt.Scheme == "https"
		}
	}
	return out
}

// oldLinkPortUse explains that port keeps old links working ("" = it does not).
func (s *Server) oldLinkPortUse(port int) string {
	if _, ok := s.oldLinkPorts()[port]; !ok {
		return ""
	}
	return "port " + strconv.Itoa(port) + " keeps the old panel's subscription links working (Backups → Users from another panel)"
}

func (s *Server) frontPorts() map[int]bool {
	out := map[int]bool{}
	if s.Mgr != nil && s.Mgr.Front != nil {
		for _, p := range s.Mgr.Front.Ports() {
			out[p] = true
		}
	}
	return out
}

// tcpInboundOn names a protocol of this server that holds TCP port ("" = none).
func (s *Server) tcpInboundOn(port int) string {
	for _, in := range s.inboundsOn(0) {
		if in.Port != port {
			continue
		}
		p := protocol.Get(in.Preset)
		if p == nil {
			return in.Preset
		}
		if protocol.HoldsNoPort(p) || !strings.Contains(protocol.Networks(p), "tcp") {
			continue
		}
		return p.Name
	}
	return ""
}

// ApplyOldLinks opens a listener on every port old links come to and closes
// those no longer needed. It runs at the start, after every apply of the
// protocols (a CDN front may have taken or left a port) and after an import.
func (s *Server) ApplyOldLinks() {
	want := s.oldLinkPorts()
	fronts := s.frontPorts()
	if s.Mgr != nil && s.Mgr.Front != nil {
		s.Mgr.Front.SetFallback(s.serveOldPort)
	}
	s.old.mu.Lock()
	defer s.old.mu.Unlock()
	if s.old.lns == nil {
		s.old.lns = map[int]*oldListener{}
	}
	s.old.problems = map[int]portProblem{}
	for port, l := range s.old.lns {
		if tlsOn, ok := want[port]; !ok || tlsOn != l.tls || fronts[port] {
			l.srv.Close()
			delete(s.old.lns, port)
		}
	}
	ports := make([]int, 0, len(want))
	for p := range want {
		ports = append(ports, p)
	}
	sort.Ints(ports)
	for _, port := range ports {
		useTLS := want[port]
		if fronts[port] || s.old.lns[port] != nil {
			continue
		}
		if name := s.tcpInboundOn(port); name != "" {
			s.old.problems[port] = portProblem{Why: "inbound", By: name}
			continue
		}
		ln, err := net.Listen("tcp", ":"+strconv.Itoa(port))
		if err != nil {
			s.old.problems[port] = portProblem{Why: "busy"}
			continue
		}
		srv := &http.Server{Handler: s.oldPortHandler(port), ReadHeaderTimeout: 15 * time.Second, IdleTimeout: 120 * time.Second}
		if useTLS {
			srv.TLSConfig = &tls.Config{GetCertificate: (&tlsmgr.Reloader{Paths: s.CertPaths}).GetCertificate, NextProtos: []string{"h2", "http/1.1"}}
			go srv.ServeTLS(ln, "", "")
		} else {
			go srv.Serve(ln)
		}
		s.old.lns[port] = &oldListener{tls: useTLS, srv: srv}
	}
}

// CloseOldLinks stops the listeners (when the panel stops).
func (s *Server) CloseOldLinks() {
	s.old.mu.Lock()
	defer s.old.mu.Unlock()
	for port, l := range s.old.lns {
		l.srv.Close()
		delete(s.old.lns, port)
	}
}

// portProblem is why old links on a port are not served: panelPlain (the
// panel's port speaks plain HTTP, the links ask for HTTPS), panelTLS (the
// reverse), inbound (the protocol named By holds the port), busy (another
// program does) or closed (not opened yet).
type portProblem struct {
	Why, By string
}

// Text is the problem in English, for the API's readers and the log.
func (p portProblem) Text(port int) string {
	ps := strconv.Itoa(port)
	switch p.Why {
	case "panelPlain":
		return "the panel's port " + ps + " speaks plain HTTP, the old links ask for HTTPS"
	case "panelTLS":
		return "the panel's port " + ps + " speaks HTTPS, the old links ask for plain HTTP"
	case "inbound":
		return "port " + ps + " is used by " + p.By
	case "busy":
		return "port " + ps + " is used by another program"
	case "closed":
		return "port " + ps + " is not open yet"
	}
	return ""
}

// oldPortState says how port is served: "panel", "own" (a listener here),
// "front" (a CDN protocol's front hands old links over), or "" with the
// problem.
func (s *Server) oldPortState(port int, scheme string) (string, portProblem) {
	if port == s.panelPort() {
		tlsOn := s.St.GetSetting("panel_tls", "false") == "true"
		switch {
		case scheme == "https" && !tlsOn:
			return "", portProblem{Why: "panelPlain"}
		case scheme == "http" && tlsOn:
			return "", portProblem{Why: "panelTLS"}
		}
		return "panel", portProblem{}
	}
	if s.frontPorts()[port] {
		return "front", portProblem{}
	}
	s.old.mu.Lock()
	defer s.old.mu.Unlock()
	if l := s.old.lns[port]; l != nil {
		return "own", portProblem{}
	}
	return "", s.old.problems[port]
}
