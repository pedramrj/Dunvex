package server

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/pedramrj/dunvex/internal/protocol"
)

// What MASQUE needs where it runs: Xray 26.9.30 or newer (the first with the
// inbound), and on a node a Dunvex that knows the protocol (an older one would
// only report it unknown). v1.44.3 is the first release after v1.44.2 that
// can carry it; if one ships without it, raise this to the one that has it.
const masqueDunvex = "v1.44.3"

// masqueBlocked says why server nodeID cannot run MASQUE ("" = it can). A
// core whose version is not known yet is installed new, so it can.
func (s *Server) masqueBlocked(nodeID int64) string {
	if nodeID == 0 {
		if s.Mgr == nil {
			return ""
		}
		return s.Mgr.MasqueProblem()
	}
	l := s.hub().snapshot(nodeID)
	if l.Status == nil {
		return "that server has not reported its versions yet, and MASQUE needs Dunvex " + masqueDunvex + " or newer there: try again once it is online"
	}
	if compareVersions(l.Status.Version, masqueDunvex) < 0 {
		return fmt.Sprintf("MASQUE needs Dunvex %s or newer on that server, which runs %s: update it on the Servers page first", masqueDunvex, l.Status.Version)
	}
	for _, c := range l.Status.Cores {
		if c.Name == "xray" && c.Version != "" && compareVersions(c.Version, protocol.MasqueXray) < 0 {
			return fmt.Sprintf("MASQUE needs Xray %s or newer, and that server runs Xray %s: update Xray in Settings › Cores first", protocol.MasqueXray, c.Version)
		}
	}
	return ""
}

// masqueInList reports whether the plain list of links for the app that sent
// r may carry masque:// links. Hiddify gets none: its link reader (ray2sing)
// takes every masque:// link for a Cloudflare WARP device, so ours would turn
// into a WARP device with no key aimed at this server, which cannot sign in
// here, and a line its core refuses fails the whole profile. Every other app
// gets them: the Xray-based ones build one config per link and skip a link
// they cannot open.
func masqueInList(r *http.Request) bool {
	return r == nil || !strings.Contains(strings.ToLower(r.UserAgent()), "hiddify")
}
