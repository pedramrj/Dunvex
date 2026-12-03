package engine

// The per-user part of the filtering: children (users with the kids tag) and
// users whose plan ran out (kept a few days on the recharge notice). Only Xray
// and sing-box take rules per user, so such users get only those protocols:
// a child on AmneziaWG or Mieru would slip past the rules. Their web pages go
// to the notice server on loopback; HTTPS to the same sites is cut at once,
// so a browser that tried HTTPS falls back to HTTP and shows the notice.

import (
	"encoding/json"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/pedramrj/dunvex/internal/notice"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/routing"
	"github.com/pedramrj/dunvex/internal/store"
)

// NoticeBrandSetting holds what the notice pages are signed with (JSON
// notice.Brand): the panel writes it for its nodes.
const NoticeBrandSetting = "notice_brand"

// loopback port keys of the notice server
const (
	noticeBlockedKey = -701
	noticeEndedKey   = -702
	noticeGuardKey   = -703
)

// userRules reports whether a protocol's core takes routing rules per user.
func userRules(p *protocol.Preset) bool {
	// OpenVPN's tunnels reach the routing as addresses, not as their users
	return (p.Engine == "xray" || p.Engine == "singbox") && !protocol.IsOpenVPN(p)
}

// UserRules is userRules for the subscription: the only protocols a child or
// a user on the recharge notice is given.
func UserRules(p *protocol.Preset) bool { return userRules(p) }

// NoticeTag marks, on a node, a user the panel keeps on the recharge notice
// (the node does not know the plan, only that it ended).
const NoticeTag = "~notice"

// Restricted reports whether a user may use only the protocols with rules per
// user: a child, or a user on the recharge notice.
func Restricted(u *store.User, set routing.Settings, now int64) bool {
	if isKid(u, set.KidsTag()) {
		return true
	}
	return !u.CanConnect(now) && OnNotice(u, set.Ended, now)
}

// isKid reports whether the user carries the children's tag.
func isKid(u *store.User, tag string) bool {
	if tag == "" {
		return false
	}
	for _, t := range u.Tags {
		if strings.EqualFold(t, tag) {
			return true
		}
	}
	return false
}

// OnNotice reports whether a user who can no longer connect stays on the
// recharge notice: out of data (until recharged), or out of time for a few days.
func OnNotice(u *store.User, e routing.Ended, now int64) bool {
	if !e.On || !u.Enabled {
		return false
	}
	for _, t := range u.Tags {
		if t == NoticeTag {
			return true // the panel decided it
		}
	}
	switch u.Status(now) {
	case store.StatusLimited:
		return true
	case store.StatusExpired:
		return now-u.ExpireAt <= int64(e.Days)*86400
	}
	return false
}

// brand is what the notice pages are signed with: the panel's own settings
// (NoticeBrand), or what the panel sent a node.
func (m *Manager) brand() notice.Brand {
	if m.NoticeBrand != nil {
		return m.NoticeBrand()
	}
	var b notice.Brand
	json.Unmarshal([]byte(m.Store.GetSetting(NoticeBrandSetting, "")), &b)
	return b
}

// noticeHosts are the names a user on the notice may still open: the panel's,
// the shop's and support's, and the owner's own list.
func (m *Manager) noticeHosts(set routing.Settings) []string {
	seen := map[string]bool{}
	var out []string
	add := func(h string) {
		h = strings.ToLower(strings.TrimSpace(h))
		if h != "" && !seen[h] && !strings.ContainsAny(h, "/") && (strings.Contains(h, ".") || strings.Contains(h, ":")) {
			seen[h] = true
			out = append(out, h)
		}
	}
	env := m.Env()
	add(env.Domain)
	add(env.Host)
	b := m.brand()
	for _, link := range []string{b.Shop, b.Support} {
		if u, err := url.Parse(link); err == nil {
			add(u.Hostname())
		}
	}
	for _, d := range set.Ended.Allow {
		add(d)
	}
	return out
}

// noticePorts starts (or stops) the notice server and tells the route plan
// where it listens.
func (m *Manager) noticePorts(rp *routePlan, used map[int]bool) {
	if !rp.set.NeedsNotice() {
		m.notice.Close()
		return
	}
	set := rp.set
	cfg := notice.Config{Brand: m.brand}
	addr := func(p int) string { return "127.0.0.1:" + strconv.Itoa(p) }
	if set.Notice || set.Kids.On {
		rp.noticeBlocked = m.internalPort(noticeBlockedKey, used)
		cfg.Blocked = addr(rp.noticeBlocked)
	}
	if set.Ended.On {
		rp.noticeEnded = m.internalPort(noticeEndedKey, used)
		cfg.Ended = addr(rp.noticeEnded)
		for _, h := range m.noticeHosts(set) {
			if net.ParseIP(h) != nil {
				rp.endedIPs = append(rp.endedIPs, h)
			} else if !strings.Contains(h, ":") {
				rp.endedAllow = append(rp.endedAllow, h)
			}
		}
	}
	if set.GuardOn() {
		rp.guardPort = m.internalPort(noticeGuardKey, used)
		cfg.Guard, cfg.Threats = addr(rp.guardPort), newThreatView(m.guardDB(), set.Guard)
	}
	m.notice.Apply(cfg)
}

// noteUser files a user served by inbound in under the children's or the
// notice rules (as Xray's per-inbound name, or sing-box's name).
func (rp *routePlan) noteUser(u *store.User, in *store.Inbound, p *protocol.Preset, kid, ended bool) {
	if !kid && !ended {
		return
	}
	name := u.Name
	if p.Engine == "xray" {
		name = p.UserEmail(u.Name, in.ID)
		if ended {
			rp.endedX = append(rp.endedX, name)
		} else {
			rp.kidsX = append(rp.kidsX, name)
		}
		return
	}
	if ended {
		rp.endedS = appendOnce(rp.endedS, name)
	} else {
		rp.kidsS = appendOnce(rp.kidsS, name)
	}
}

func appendOnce(l []string, s string) []string {
	for _, x := range l {
		if x == s {
			return l
		}
	}
	return append(l, s)
}

// kidsSites and kidsDomains are what children may not open.
func (rp *routePlan) kidsSites() []string   { return routing.FilterSites(rp.set.Kids.Block) }
func (rp *routePlan) kidsDomains() []string { return rp.set.Kids.Domains }

// xrayUserRules are the rules for users on the notice and for children, put
// before every other rule: an ended plan opens only the panel's own names and
// shows the notice on web pages; a child's blocked sites show the blocked
// notice on web pages and fail at once otherwise.
func (rp *routePlan) xrayUserRules() []obj {
	var rules []obj
	if len(rp.endedX) > 0 {
		// (Xray wants every condition of a rule met: names and addresses apart)
		if len(rp.endedAllow) > 0 {
			rules = append(rules, obj{"user": rp.endedX, "domain": domainList("domain:", rp.endedAllow), "outboundTag": "direct"})
		}
		if len(rp.endedIPs) > 0 {
			rules = append(rules, obj{"user": rp.endedX, "ip": rp.endedIPs, "outboundTag": "direct"})
		}
		if rp.noticeEnded > 0 {
			rules = append(rules, obj{"user": rp.endedX, "port": "80", "outboundTag": noticeEndedTag})
		}
		rules = append(rules, obj{"user": rp.endedX, "outboundTag": "block"})
	}
	if len(rp.kidsX) > 0 {
		var ds []string
		if rp.dat != "" {
			for _, c := range rp.kidsSites() {
				ds = append(ds, "geosite:"+c)
			}
		}
		ds = append(ds, domainList("domain:", rp.kidsDomains())...)
		if len(ds) > 0 {
			if rp.noticeBlocked > 0 {
				rules = append(rules, obj{"user": rp.kidsX, "domain": ds, "port": "80", "outboundTag": noticeBlockedTag})
			}
			rules = append(rules, obj{"user": rp.kidsX, "domain": ds, "outboundTag": "block"})
		}
	}
	return rules
}

const (
	noticeBlockedTag = "notice-blocked"
	noticeEndedTag   = "notice-ended"
)

// xrayNoticeOutbounds send a connection to the notice server, whatever it asked for.
func (rp *routePlan) xrayNoticeOutbounds() []obj {
	var out []obj
	for _, o := range []struct {
		tag  string
		port int
	}{{noticeBlockedTag, rp.noticeBlocked}, {noticeEndedTag, rp.noticeEnded}, {guardTag, rp.guardPort}} {
		if o.port > 0 {
			out = append(out, loopbackOut(o.tag, o.port))
		}
	}
	return out
}

// loopbackOut is a way out to one loopback port. Xray keeps users of VLESS,
// Trojan and the like away from private addresses unless an outbound allows
// one: this allows exactly that port over TCP and nothing else (UDP to a
// flagged site goes nowhere).
func loopbackOut(tag string, port int) obj {
	return obj{"protocol": "freedom", "tag": tag, "settings": obj{
		"redirect": "127.0.0.1:" + strconv.Itoa(port),
		"finalRules": []obj{
			{"action": "allow", "network": "tcp", "ip": []string{"127.0.0.1/32"}, "port": strconv.Itoa(port)},
			{"action": "block", "blockDelay": "0"},
		},
	}}
}

// singboxToNotice is a route action that hands a connection to the notice server.
func singboxToNotice(port int) obj {
	return obj{"action": "route", "outbound": "direct", "override_address": "127.0.0.1", "override_port": port}
}

// singboxUserRules are xrayUserRules for sing-box (site lists as rule-sets).
func (rp *routePlan) singboxUserRules(site func(code string, extra ...string) string) []obj {
	var rules []obj
	if len(rp.endedS) > 0 {
		if len(rp.endedAllow) > 0 || len(rp.endedIPs) > 0 {
			r := obj{"auth_user": rp.endedS, "action": "route", "outbound": "direct"}
			if len(rp.endedAllow) > 0 {
				r["domain_suffix"] = rp.endedAllow
			}
			if len(rp.endedIPs) > 0 {
				r["ip_cidr"] = rp.endedIPs // sing-box matches a rule when either list does
			}
			rules = append(rules, r)
		}
		if rp.noticeEnded > 0 {
			r := singboxToNotice(rp.noticeEnded)
			r["auth_user"], r["port"] = rp.endedS, []int{80}
			rules = append(rules, r)
		}
		rules = append(rules, obj{"auth_user": rp.endedS, "action": "reject"})
	}
	if len(rp.kidsS) > 0 {
		var sets []string
		if rp.dat != "" {
			for _, c := range rp.kidsSites() {
				sets = append(sets, site(c))
			}
		}
		match := func(r obj) []obj {
			var out []obj
			if len(sets) > 0 {
				a := obj{"auth_user": rp.kidsS, "rule_set": sets}
				for k, v := range r {
					a[k] = v
				}
				out = append(out, a)
			}
			if ds := rp.kidsDomains(); len(ds) > 0 {
				b := obj{"auth_user": rp.kidsS, "domain_suffix": ds}
				for k, v := range r {
					b[k] = v
				}
				out = append(out, b)
			}
			return out
		}
		if rp.noticeBlocked > 0 {
			r := singboxToNotice(rp.noticeBlocked)
			r["port"] = []int{80}
			rules = append(rules, match(r)...)
		}
		rules = append(rules, match(obj{"action": "reject"})...)
	}
	return rules
}

// endedRules is the recharge-notice setting as saved now.
func (m *Manager) endedRules() routing.Ended { return routing.Load(m.Store).Ended }
