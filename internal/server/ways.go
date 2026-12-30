package server

// A panel that cannot reach GitHub gets its updates another way: its own way
// out (WARP, where the owner turned it on), else one of its servers abroad
// fetches the files and passes them on. Their signature is checked here.

import (
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/pedramrj/dunvex/internal/coremgr"
	"github.com/pedramrj/dunvex/internal/routing"
	"github.com/pedramrj/dunvex/internal/store"
)

// WaysToGitHub are the ways that are left when the direct one does not work.
func (s *Server) WaysToGitHub() []coremgr.Way {
	var ways []coremgr.Way
	if s.Mgr != nil && routing.Account(s.St) != nil {
		warp := &url.URL{Scheme: "socks5h", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(s.Mgr.WarpTestPort))}
		ways = append(ways, coremgr.Way{Name: "WARP", Via: &http.Transport{Proxy: http.ProxyURL(warp), DisableKeepAlives: true,
			TLSHandshakeTimeout: 20 * time.Second}})
	}
	at := map[int64]string{}
	for _, m := range s.mapServers() {
		if m.Place != nil {
			at[m.ID] = m.Place.CC
		}
	}
	list, _ := s.St.Nodes()
	for _, n := range list {
		if len(ways) == 4 {
			break // when GitHub itself is down, not every server has to find that out
		}
		if !n.IsRelay() && s.viewNode(n, nil).Online && (at[n.ID] == "" || at[n.ID] != at[0]) {
			ways = append(ways, coremgr.Way{Name: n.Name, Via: throughServer{s, n}, Passes: true})
		}
	}
	return ways
}

// throughServer has another server fetch what is asked for.
type throughServer struct {
	s *Server
	n *store.Node
}

func (t throughServer) RoundTrip(r *http.Request) (*http.Response, error) {
	c, err := t.s.hub().client(t.n)
	if err != nil {
		return nil, err
	}
	return c.Fetch(r.Context(), r.URL.String())
}
