package server

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/pedramrj/dunvex/internal/protocol"
)

// What OpenVPN needs where it runs: sing-box 1.14 or newer, built with its
// OpenVPN, and on a node a Dunvex that knows the protocol (an older one would
// only report it unknown).
const ovpnDunvex = "v1.44.2"

// ovpnBlocked says why server nodeID cannot run OpenVPN ("" = it can).
func (s *Server) ovpnBlocked(nodeID int64) string {
	if nodeID == 0 {
		if s.Mgr == nil {
			return ""
		}
		return s.Mgr.OvpnProblem()
	}
	l := s.hub().snapshot(nodeID)
	if l.Status == nil {
		return "that server has not reported its versions yet, and OpenVPN needs Dunvex " + ovpnDunvex + " or newer there: try again once it is online"
	}
	if compareVersions(l.Status.Version, ovpnDunvex) < 0 {
		return fmt.Sprintf("OpenVPN needs Dunvex %s or newer on that server, which runs %s: update it on the Servers page first", ovpnDunvex, l.Status.Version)
	}
	for _, c := range l.Status.Cores {
		if c.Name == "sing-box" && c.Version != "" && compareVersions(c.Version, protocol.OvpnSingbox) < 0 {
			return fmt.Sprintf("OpenVPN needs sing-box %s or newer, and that server runs sing-box %s: update sing-box in Settings › Cores first", protocol.OvpnSingbox, c.Version)
		}
	}
	return ""
}

// appOpensOpenVPN reports whether the app that fetched a sing-box profile is
// known to open OpenVPN: the official sing-box apps from 1.14 on (all built
// with it). Others, Hiddify's core among them, would refuse the whole profile.
func appOpensOpenVPN(r *http.Request) bool {
	ua := strings.ToLower(r.UserAgent())
	return compareVersions(uaVersion(ua, "sing-box ", "sing-box/", "sfa/", "sfi/", "sfm/", "sft/"), protocol.OvpnSingbox) >= 0
}

// singboxPinsKeys reports whether the app that fetched a sing-box profile is
// known to pin a certificate's key (sing-box 1.13): an older one refuses the
// whole profile over a field it does not know.
func singboxPinsKeys(r *http.Request) bool {
	ua := strings.ToLower(r.UserAgent())
	return compareVersions(uaVersion(ua, "sing-box ", "sing-box/", "sfa/", "sfi/", "sfm/", "sft/"), "1.13.0") >= 0
}

// ovpnName is the .ovpn file of an inbound (rid: through that relay, 0
// straight), named like the .conf files.
func ovpnName(title string, id, rid int64) string {
	suffix := fmt.Sprintf("-%d", id)
	if rid != 0 {
		suffix = fmt.Sprintf("-%dr%d", id, rid)
	}
	return strings.TrimSuffix(confNameSuffix(title, suffix), ".conf") + ".ovpn"
}

// configFile is the file a config is given as instead of a link: an
// AmneziaWG .conf or an OpenVPN .ovpn ("" for a link). rid: through that
// relay, 0 straight.
func configFile(p *protocol.Preset, link, title string, id, rid int64) string {
	switch {
	case protocol.IsOpenVPN(p):
		return ovpnName(title, id, rid)
	case strings.HasPrefix(link, "[Interface]"):
		if rid != 0 {
			return confNameVia(title, id, rid)
		}
		return confName(title, id)
	}
	return ""
}

// fileQR is the QR code of a file config: the AmneziaWG apps scan a .conf;
// an .ovpn is only ever imported as a file, so it gets none.
func fileQR(file, link string) string {
	if strings.HasSuffix(file, ".conf") {
		return QRSVG(link)
	}
	return ""
}
