package server

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/pedramrj/dunvex/internal/protocol"
)

// What Gecko (Hysteria2's newer obfuscation) needs. On a server: a core that
// knows it, and on a node a Dunvex that passes the choice on (an older one
// runs Salamander, which the Gecko apps cannot reach). In an app's Clash or
// sing-box profile: a core that reads it, or the whole profile fails to load.
const (
	geckoXray    = "26.6.1"
	geckoSingbox = "1.14.0"
	geckoMihomo  = "1.19.26"
	geckoDunvex  = "v1.44.2"
)

// geckoBlocked says why server nodeID cannot run p with Gecko ("" = it can).
// A core whose version is not known yet is installed new, so it can.
func (s *Server) geckoBlocked(nodeID int64, p *protocol.Preset) string {
	core, name, need := "Xray", "xray", geckoXray
	if p.Engine == "singbox" {
		core, name, need = "sing-box", "sing-box", geckoSingbox
	}
	where, have := "this server", ""
	if nodeID == 0 {
		c := s.Mgr.Xray
		if p.Engine == "singbox" {
			c = s.Mgr.SingBox
		}
		have = c.Version()
	} else {
		where = "that server"
		l := s.hub().snapshot(nodeID)
		if l.Status == nil {
			return "that server has not reported its versions yet, and Gecko needs Dunvex " + geckoDunvex + " or newer there: try again once it is online"
		}
		if compareVersions(l.Status.Version, geckoDunvex) < 0 {
			return fmt.Sprintf("Gecko needs Dunvex %s or newer on that server, which runs %s: update it on the Servers page first", geckoDunvex, l.Status.Version)
		}
		for _, c := range l.Status.Cores {
			if c.Name == name {
				have = c.Version
			}
		}
	}
	if have != "" && compareVersions(have, need) < 0 {
		return fmt.Sprintf("Gecko needs %s %s or newer, and %s runs %s %s: update %s in Settings › Cores first", core, need, where, core, have, core)
	}
	return ""
}

// nameOf is the name of a server: this one (0) or a node.
func (s *Server) nameOf(id int64) string {
	if id == 0 {
		return s.mainName()
	}
	if n, err := s.St.NodeByID(id); err == nil {
		return n.Name
	}
	return fmt.Sprintf("server %d", id)
}

// appOpensGecko reports whether the app that fetched a Clash or sing-box
// profile is known to open Gecko: its User-Agent names a core new enough.
func appOpensGecko(r *http.Request, format string) bool {
	ua := strings.ToLower(r.UserAgent())
	switch format {
	case "clash":
		return compareVersions(uaVersion(ua, "mihomo/", "clash.meta/"), geckoMihomo) >= 0
	case "singbox":
		// the official apps say "SFA/1.14.4 (…; sing-box 1.14.4)"
		return compareVersions(uaVersion(ua, "sing-box ", "sing-box/", "sfa/", "sfi/", "sfm/", "sft/"), geckoSingbox) >= 0
	}
	return false
}

// uaVersion is the version right after the first of marks found in a
// User-Agent ("mihomo/1.19.26", "sing-box 1.14.4"); "" when none is there.
func uaVersion(ua string, marks ...string) string {
	for _, m := range marks {
		i := strings.Index(ua, m)
		if i < 0 {
			continue
		}
		rest := strings.TrimPrefix(ua[i+len(m):], "v")
		end := 0
		for end < len(rest) && (rest[end] >= '0' && rest[end] <= '9' || rest[end] == '.') {
			end++
		}
		if v := strings.Trim(rest[:end], "."); v != "" {
			return v
		}
	}
	return ""
}
