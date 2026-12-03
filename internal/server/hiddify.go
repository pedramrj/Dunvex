package server

import (
	"net/http"
	"strings"

	"github.com/pedramrj/dunvex/internal/protocol"
)

// The Hiddify app fetches its subscription as "HiddifyNext/5.9.15 (macos)
// like ClashMeta v2ray sing-box", but a Clash profile is the one it reads
// worst: its core turns one into sing-box with clash2singbox, which knows no
// SSH or Mieru and then refuses the whole profile ("converting clash to
// sing-box error"). A list of links goes through its own ray2sing instead,
// which reads every kind of link Dunvex gives (ssh:// and mierus:// included)
// and skips a line it cannot read. So Hiddify gets the plain links.

// isHiddify reports whether a lower-cased User-Agent is the Hiddify app's.
func isHiddify(ua string) bool { return strings.Contains(ua, "hiddify") }

// geckoHiddify is the first Hiddify that opens Hysteria2's Gecko: its core
// has had it since 5.0. Hiddify 4.1 (core 4.1) refuses the whole profile over
// one Gecko link.
const geckoHiddify = "5.0.0"

// linksLeftOut are the inbounds (by id) whose links the app that asks for
// the plain list would refuse the whole profile over: Gecko for a Hiddify
// older than geckoHiddify, or one that gives no version. Nil for every other
// app, which gets every link as before.
func (s *Server) linksLeftOut(r *http.Request) map[int64]bool {
	if r == nil {
		return nil
	}
	ua := strings.ToLower(r.UserAgent())
	if !isHiddify(ua) || compareVersions(uaVersion(ua, "hiddifynext/", "hiddify/"), geckoHiddify) >= 0 {
		return nil
	}
	inbounds, _ := s.St.Inbounds()
	left := map[int64]bool{}
	for _, in := range inbounds {
		if protocol.IsGecko(protocol.Get(in.Preset), in) {
			left[in.ID] = true
		}
	}
	return left
}
