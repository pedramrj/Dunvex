package server

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/pedramrj/dunvex/internal/billing"
	"github.com/pedramrj/dunvex/internal/i18n"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/util"
)

type obj = map[string]any

// subUpdateHours is how often the apps fetch the subscription, unless the owner
// sets something else.
const subUpdateHours = "12"

func (s *Server) serveSub(w http.ResponseWriter, r *http.Request, rest string) {
	token, format, _ := strings.Cut(rest, "/")
	u, err := s.St.UserByToken(token)
	if err != nil || len(token) < 8 {
		// another panel's old link whose path starts like Dunvex's own ("/sub/")
		if s.serveOldLink(w, r, s.panelPort()) {
			return
		}
		decoy(w)
		return
	}
	if isNotifyPath(format) { // the Dunvex app's notifications, after any of its addresses (notify.go)
		s.serveNotify(w, r, u)
		return
	}
	s.serveSubUser(w, r, u, format)
}

// serveSubUser serves a user's subscription in format ("" = what the app or
// browser that asks reads best; "app/<id>" = that app's own, apps.go).
func (s *Server) serveSubUser(w http.ResponseWriter, r *http.Request, u *store.User, format string) {
	ua := strings.ToLower(r.UserAgent())
	if id, ok := strings.CutPrefix(format, "app/"); ok {
		format = ""
		if a := appByID[id]; a != nil && !isBrowser(r, ua) { // a browser gets the user page
			format, r = a.Format, withApp(r, a, true)
		}
	}
	if f := r.URL.Query().Get("format"); f != "" {
		format = f
	}
	if format == "" {
		switch {
		case isBrowser(r, ua):
			format = "html"
		case isHiddify(ua):
			// it says "like ClashMeta", but its core reads the plain list best (apps.go);
			// a Hiddify too old for Gecko gets the list without it
			format, r = "links", withApp(r, appByID["hiddify"], false)
		case containsAny(ua, "clash", "mihomo", "stash", "flclash", "koala"):
			format = "clash"
		case containsAny(ua, "sing-box", "sfa/", "sfi/", "sfm/", "sft/"):
			format = "singbox"
		default:
			format = "links"
		}
	}
	s.noteRegion(r, u) // where the user fetches from, for a later fetch through the VPN (regions.go)
	now := time.Now().Unix()
	title := s.St.GetSetting("sub_title", "Dunvex")
	w.Header().Set("Subscription-Userinfo", fmt.Sprintf("upload=%d; download=%d; total=%d; expire=%d", u.UsedUp, u.UsedDown, u.DataLimit, u.ExpireAt))
	w.Header().Set("Profile-Update-Interval", s.setting("sub_update_hours", subUpdateHours))
	w.Header().Set("Profile-Title", "base64:"+base64.StdEncoding.EncodeToString([]byte(title+" · "+u.Name)))
	w.Header().Set("Profile-Web-Page-Url", s.SubURL(r, u))
	if sup := s.St.GetSetting("support_url", ""); sup != "" {
		w.Header().Set("Support-Url", sup)
	}
	if ann := s.St.GetSetting("announce", ""); ann != "" {
		w.Header().Set("Announce", "base64:"+base64.StdEncoding.EncodeToString([]byte(ann)))
	}
	w.Header().Set("Cache-Control", "no-store")

	switch format {
	case "html":
		s.subPage(w, r, u)
	case "clash":
		w.Header().Set("Content-Type", "text/yaml; charset=utf-8")
		w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(title))
		w.Write(s.clashProfile(r, u, now))
	case "singbox", "sing-box", "json":
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Write(s.singboxProfile(r, u, now))
	case "xray", "xray-json", "v2ray":
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Write(s.xrayProfile(r, u, now))
	case "info":
		writeJSON(w, 200, s.view(r, u, s.Mgr.OnlineUsers(60)))
	case "conf":
		s.confFile(w, r, u, now)
	case "qr":
		s.subQR(w, r, u, now)
	case "emergency":
		s.emergencyPage(w, r, u)
	case "live":
		s.subLive(w, r, u)
	case "support":
		s.webSupport(w, r, u)
	case "support-photo":
		s.webSupportPhoto(w, r, u)
	default:
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write([]byte(base64.StdEncoding.EncodeToString([]byte(strings.Join(s.subLinks(r, u, now), "\n")))))
	}
}

func containsAny(s string, parts ...string) bool {
	for _, p := range parts {
		if strings.Contains(s, p) {
			return true
		}
	}
	return false
}

// statusLine summarises remaining data/time for the info entry.
func statusLine(u *store.User, now int64) string {
	data := "∞"
	if u.DataLimit > 0 {
		left := u.DataLimit - u.Used()
		if left < 0 {
			left = 0
		}
		data = util.HumanBytes(left)
	}
	days := "∞"
	switch {
	case u.ExpireAt > 0:
		d := (u.ExpireAt - now + 86399) / 86400
		if d < 0 {
			d = 0
		}
		days = fmt.Sprintf("%d", d)
	case u.DurationDays > 0:
		days = fmt.Sprintf("%d", u.DurationDays)
	}
	return fmt.Sprintf("📊 %s · ⏳ %s days", data, days)
}

// subHost is the host of the subscription address users renew at ("" when
// it cannot be told), kept reachable by a profile that refuses everything else.
func (s *Server) subHost(r *http.Request) string {
	u, err := url.Parse(s.PublicBase(r))
	if err != nil {
		return ""
	}
	return u.Hostname()
}

func blockedReason(u *store.User, now int64) string {
	switch u.Status(now) {
	case store.StatusLimited:
		return "⛔ Data limit reached"
	case store.StatusExpired:
		return "⛔ Subscription expired"
	case store.StatusDisabled:
		return "⛔ Account disabled"
	}
	return ""
}

// pageReason is blockedReason for the user page, in its language.
func pageReason(u *store.User, now int64, l pageLang) string {
	switch u.Status(now) {
	case store.StatusLimited:
		return l.t("limited")
	case store.StatusExpired:
		return l.t("expired")
	case store.StatusDisabled:
		return l.t("disabled")
	}
	return ""
}

func dummyLink(name string) string {
	return "vless://00000000-0000-0000-0000-000000000000@127.0.0.1:1?type=tcp&security=none#" + url.PathEscape(name)
}

func (s *Server) subLinks(r *http.Request, u *store.User, now int64) []string {
	if reason := blockedReason(u, now); reason != "" {
		if s.onNoticeNow(u, now) {
			return s.noticeLinks(r, u, reason) // the apps still connect, to show the recharge page
		}
		return []string{dummyLink(reason)}
	}
	var out []string
	if s.St.GetSetting("sub_info_entry", "true") == "true" {
		out = append(out, dummyLink(statusLine(u, now)))
	}
	skip := s.appSkips(r)
	for _, c := range s.orderedConfigs(r, u) {
		if strings.HasPrefix(c.Link, "tg://") || strings.HasPrefix(c.Link, "slipnet://") || c.File != "" {
			continue // Telegram proxies, SlipNet profiles and .conf files are not for these VPN apps (all are on the user page)
		}
		if skip(c) {
			continue // the app this address is for does not open it (apps.go)
		}
		if strings.HasPrefix(c.Via, entryVia) && !entryForHiddify(r, c.Via) {
			continue // a chain only Hiddify reads (entries.go)
		}
		out = append(out, c.Link)
	}
	return out
}

type profileItem struct {
	p     *protocol.Preset
	in    *store.Inbound
	name  string
	env   protocol.Env // the address of the server the inbound runs on
	via   string       // "cdn" or "relay" for those copies of a config, "" for the config itself
	relay int64        // the relay's node id, for a copy through one
}

func (s *Server) items(u *store.User) []profileItem {
	inbounds, _ := s.St.Inbounds()
	restricted := s.restricted(u)
	title := s.St.GetSetting("sub_title", "Dunvex")
	flags := s.configFlags()
	local, nodes := s.Env(), s.nodeMap()
	cl := s.cdnLinks(local)
	var out []profileItem
	seen := map[string]int{}
	for _, in := range inbounds {
		if !in.Enabled || !u.AllowsIn(in) || protocol.Held(in) {
			continue
		}
		p := protocol.Get(in.Preset)
		if p == nil || skipFor(restricted, p) {
			continue
		}
		if in.NodeID != 0 && nodes[in.NodeID] == nil {
			continue // its server was removed
		}
		env := s.frontEnv(in, s.envFor(in, local, nodes), inbounds)
		relays := relaysFor(in, p, nodes)
		fl := flags[in.NodeID] // the flag of the server its traffic leaves from (as configsFor names it)
		if !onlyViaRelay(relays) && cl.direct(in, p) && !namesOnly(in, nodes) && usesName(in, keyDirect) {
			name := fl + remarkFor(in, p, u, title, nodes)
			if seen[name]++; seen[name] > 1 {
				name = fmt.Sprintf("%s %d", name, seen[name])
			}
			out = append(out, profileItem{p, in, name, directEnv(in, env), "", 0})
		}
		var vs []cdnVariant
		if !onlyViaRelay(relays) {
			vs = nameVariants(in, p, title, env, nodes) // at the node's other names
		}
		for _, v := range append(cl.variants(in, p, title, env), vs...) {
			if !usesName(in, v.key) {
				continue // the protocol gives no config through this name
			}
			name := fl + v.name
			if seen[name]++; seen[name] > 1 {
				name = fmt.Sprintf("%s %d", name, seen[name])
			}
			out = append(out, profileItem{p, v.in, name, v.env, "cdn", 0})
		}
		for _, r := range relays {
			for _, c := range relayCopies(in, p, title, r) {
				name := fl + c.name
				if seen[name]++; seen[name] > 1 {
					name = fmt.Sprintf("%s %d", name, seen[name])
				}
				out = append(out, profileItem{p, c.in, name, env, "relay", r.ID})
			}
		}
	}
	s.unpinAtCDN(out)
	return s.entryItems(u, out) // entries.go
}

func (s *Server) clashProfile(r *http.Request, u *store.User, now int64) []byte {
	var proxies []obj
	var names []string
	if s.cutReason(u, now) == "" {
		gecko := appOpensGecko(r, "clash")
		hops := s.entryHops(r, u, "clash")
		for _, it := range s.orderedItems(r, u) {
			if protocol.IsGecko(it.p, it.in) && !gecko {
				continue // an older core would refuse the whole profile
			}
			if appLeavesOut(r, configKind(it.p, it.in)) {
				continue // the app this address is for does not open it (apps.go)
			}
			if c := protocol.Clash(it.p, it.in, u, it.env, it.name); c != nil {
				hop, ok := hops.hop(it)
				if !ok {
					continue
				}
				if hop != "" {
					c["dialer-proxy"] = hop // through an entry network (entries.go)
				}
				proxies = append(proxies, c)
				names = append(names, it.name)
			}
		}
		if len(names) > 0 {
			outs, _ := hops.list()
			proxies = append(proxies, outs...) // the first hops, in no group
		}
	}
	region, _ := s.userRegion(r, u)
	core, cut := clashCore(r), len(names) == 0
	var b bytes.Buffer
	b.WriteString("mixed-port: 7890\nallow-lan: false\nmode: rule\nlog-level: warning\nipv6: true\n")
	b.WriteString(clashDNS(core, region, cut))
	b.WriteString("proxies:\n")
	for _, p := range proxies {
		j, _ := json.Marshal(p)
		b.WriteString("  - " + string(j) + "\n")
	}
	if len(proxies) == 0 {
		b.WriteString("  []\n")
	}
	b.WriteString("proxy-groups:\n")
	if len(names) == 0 {
		// no config this account can use: traffic is refused, never sent straight
		// from the device as if the VPN were on; the group's name says why
		reason := s.cutReason(u, now)
		if reason == "" {
			reason = "⛔ No config for this app"
		}
		fmt.Fprintf(&b, "  - {\"name\":\"🚀 Dunvex\",\"type\":\"select\",\"proxies\":[%q]}\n", reason)
		fmt.Fprintf(&b, "  - {\"name\":%q,\"type\":\"select\",\"proxies\":[\"REJECT\"]}\n", reason)
	} else {
		list, _ := json.Marshal(names)
		sel, _ := json.Marshal(append([]string{"⚡ Auto"}, names...))
		fmt.Fprintf(&b, "  - {\"name\":\"🚀 Dunvex\",\"type\":\"select\",\"proxies\":%s}\n", sel)
		fmt.Fprintf(&b, "  - {\"name\":\"⚡ Auto\",\"type\":\"url-test\",\"proxies\":%s,\"url\":\"https://www.gstatic.com/generate_204\",\"interval\":300,\"tolerance\":50}\n", list)
	}
	b.WriteString("rules:\n  - GEOIP,private,DIRECT,no-resolve\n")
	if host := s.subHost(r); host != "" && len(names) == 0 {
		b.WriteString("  - DOMAIN," + host + ",DIRECT\n") // the renewal page stays reachable
	}
	if dl := s.domesticDirect(region); dl != nil {
		// the country's own sites go straight from the device, those on none of its
		// lists by their address. The question for it goes through the VPN, or, from
		// a core that cannot do that, over HTTPS beside it; in China the lists know
		// the sites, and the answers abroad would mislead it
		for _, line := range dl.clashRules(cut || len(region.DNS) > 0) {
			b.WriteString("  - " + line + "\n")
		}
	}
	b.WriteString("  - MATCH,🚀 Dunvex\n")
	return b.Bytes()
}

// xrayProfile is the Xray JSON subscription: one whole Xray config per config
// of the user, for v2rayNG, v2rayN and Streisand. Unlike plain links it
// carries the routing (local networks and, when on, the user's country's own
// sites direct),
// the TLS fragment for every TCP config with TLS or Reality, VMess included,
// and Mux.Cool when multiplexing is on.
// Configs Xray cannot open (TUIC, AnyTLS, Mieru, AmneziaWG…) are left out.
func (s *Server) xrayProfile(r *http.Request, u *store.User, now int64) []byte {
	var domains, ips []string
	region, _ := s.userRegion(r, u)
	if dl := s.domesticDirect(region); dl != nil {
		domains, ips = dl.xrayDomains(), dl.cidr4
	}
	out := []map[string]any{}
	placeholder := func(name string) {
		o, _ := protocol.XrayOutbound(dummyLink(name), "proxy")
		out = append(out, protocol.XrayClientConfig(name, o, nil, nil))
	}
	if reason := s.cutReason(u, now); reason != "" {
		placeholder(reason)
	} else {
		if s.St.GetSetting("sub_info_entry", "true") == "true" {
			placeholder(statusLine(u, now))
		}
		hops, sealed := s.entryHops(r, u, "xray"), readsSealed(r)
		for _, it := range s.orderedItems(r, u) {
			if appLeavesOut(r, configKind(it.p, it.in)) || !sealed && isSealed(it) {
				continue // the app this address is for, or that asks, does not open it (apps.go)
			}
			o, err := protocol.XrayOutbound(protocol.Link(it.p, it.in, u, it.env, it.name), "proxy")
			if err != nil {
				continue
			}
			hop, ok := hops.hop(it)
			if !ok {
				continue
			}
			protocol.XrayExtras(o, it.p, it.env) // the fragment (VMess too) and Mux.Cool
			cfg := protocol.XrayClientConfig(it.name, o, domains, ips)
			if hop != "" {
				hops.chainXray(cfg, o, it) // through an entry network (entries.go)
			}
			out = append(out, cfg)
		}
	}
	if readsNested(r) {
		for _, cfg := range out {
			protocol.XrayNested(cfg["outbounds"].([]map[string]any))
		}
	}
	b, _ := json.MarshalIndent(out, "", "  ")
	return b
}

func (s *Server) singboxProfile(r *http.Request, u *store.User, now int64) []byte {
	var outbounds, endpoints []obj
	var tags []string
	if s.cutReason(u, now) == "" {
		gecko, ovpn, pins := appOpensGecko(r, "singbox"), appOpensOpenVPN(r), singboxPinsKeys(r)
		hops := s.entryHops(r, u, "singbox")
		for _, it := range s.orderedItems(r, u) {
			if protocol.IsGecko(it.p, it.in) && !gecko || protocol.IsOpenVPN(it.p) && !ovpn {
				continue // an older sing-box, or one built without it, would refuse the whole profile
			}
			if appLeavesOut(r, configKind(it.p, it.in)) {
				continue // the app this address is for does not open it (apps.go)
			}
			if !pins {
				it.env.CertKeySHA256 = ""
			}
			kind, items := protocol.SingboxOutbound(it.p, it.in, u, it.env, it.name)
			if len(items) == 0 {
				continue
			}
			hop, ok := hops.hop(it)
			if !ok {
				continue
			}
			for _, o := range items {
				if hop != "" && o["tag"] == it.name {
					o["detour"] = hop
				}
			}
			tags = append(tags, it.name)
			if kind == "endpoint" {
				endpoints = append(endpoints, items...)
			} else {
				outbounds = append(outbounds, items...)
			}
		}
		o, e := hops.list() // the first hops of the entry configs (entries.go), in no group
		outbounds, endpoints = append(outbounds, o...), append(endpoints, e...)
	}
	blocked := len(tags) == 0 // no config this account can use: refuse traffic, never send it straight
	var all []obj
	if !blocked {
		all = append([]obj{
			{"type": "selector", "tag": "proxy", "outbounds": append([]string{"auto"}, tags...), "default": "auto"},
			{"type": "urltest", "tag": "auto", "outbounds": tags, "url": "https://www.gstatic.com/generate_204", "interval": "5m"},
		}, outbounds...)
	}
	all = append(all, obj{"type": "direct", "tag": "direct"})
	dns := obj{
		"servers": []obj{
			{"type": "https", "tag": "remote", "server": "1.1.1.1", "detour": "proxy"},
			{"type": "local", "tag": "local"},
		},
		"final": "remote",
	}
	rules := []obj{
		{"action": "sniff"},
		{"protocol": "dns", "action": "hijack-dns"},
		{"port": 53, "action": "hijack-dns"}, // whatever else speaks to a resolver there, the home router's too
		{"ip_is_private": true, "outbound": "direct"},
	}
	region, _ := s.userRegion(r, u)
	if dl := s.domesticDirect(region); dl != nil {
		// the country's own sites go straight from the device and are resolved by
		// its own DNS, so the country's CDNs answer with their addresses there
		dr := dl.singboxDomains()
		dr["server"] = "local"
		dns["rules"] = []obj{dr}
		rr := dl.singboxDomains()
		rr["outbound"] = "direct"
		rules = append(rules, rr)
		if len(dl.cidr4) > 0 {
			rules = append(rules, obj{"ip_cidr": dl.cidr4, "outbound": "direct"})
		}
	}
	final := "proxy"
	if blocked {
		if host := s.subHost(r); host != "" {
			rules = append(rules, obj{"domain": []string{host}, "outbound": "direct"}) // the renewal page stays reachable
		}
		rules = append(rules, obj{"network": []string{"tcp", "udp"}, "action": "reject"})
		final = "direct" // never reached: the rule above refuses everything else
		// no proxy to send DNS through: the device's own resolver, for the exceptions above
		// (its rules, such as the country's own names on the device, use that resolver already)
		nd := obj{"servers": []obj{{"type": "local", "tag": "local"}}, "final": "local"}
		if dr, ok := dns["rules"]; ok {
			nd["rules"] = dr
		}
		dns = nd
	}
	cfg := obj{
		"log": obj{"level": "warn"},
		"dns": dns,
		"inbounds": []obj{
			{"type": "tun", "tag": "tun-in", "address": []string{"172.19.0.1/30", "fdfe:dcba:9876::1/126"}, "auto_route": true, "strict_route": true},
			{"type": "mixed", "tag": "mixed-in", "listen": "127.0.0.1", "listen_port": 2080},
		},
		"outbounds": all,
		"route": obj{
			"rules":                   rules,
			"final":                   final,
			"auto_detect_interface":   true,
			"default_domain_resolver": "local",
		},
	}
	if len(endpoints) > 0 {
		cfg["endpoints"] = endpoints
	}
	b, _ := json.MarshalIndent(cfg, "", "  ")
	return b
}

// confFile sends one file config of the user, an AmneziaWG .conf or an
// OpenVPN .ovpn (?i=inbound id, else the first; &r=relay id through a relay).
func (s *Server) confFile(w http.ResponseWriter, r *http.Request, u *store.User, now int64) {
	if reason := blockedReason(u, now); reason != "" {
		http.Error(w, reason, http.StatusForbidden)
		return
	}
	want, via := r.URL.Query().Get("i"), r.URL.Query().Get("r")
	for _, c := range s.configsFor(u) {
		if c.File == "" || (want != "" && want != fmt.Sprint(c.InboundID)) || (via != "" && via != fmt.Sprint(c.RelayID)) || (via == "" && want != "" && c.RelayID != 0) {
			continue
		}
		ct := "text/plain; charset=utf-8"
		if strings.HasSuffix(c.File, ".ovpn") {
			ct = "application/x-openvpn-profile" // the type phones hand to OpenVPN Connect
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Content-Disposition", `attachment; filename="`+c.File+`"`)
		w.Write([]byte(c.Link))
		return
	}
	http.NotFound(w, r)
}

// qrMax is the longest text the page asks a code for: a link or a .conf file
// is far shorter, and a QR code holds under 3 KB.
const qrMax = 8 << 10

// subQR draws the QR code of a line's text when its card is opened on the
// page, so the page does not carry a code for every line (each is a few
// kilobytes and most are never opened). The page posts the very text the card
// shows (a link, or a .conf file with its private key: in the body, never in
// the URL), so the code always matches it, even when the server's lines have
// changed since the page was drawn. Nothing while the subscription is cut:
// the page then shows no lines either.
func (s *Server) subQR(w http.ResponseWriter, r *http.Request, u *store.User, now int64) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "post the text", http.StatusMethodNotAllowed)
		return
	}
	if s.cutReason(u, now) != "" {
		http.NotFound(w, r)
		return
	}
	text, err := io.ReadAll(http.MaxBytesReader(w, r.Body, qrMax))
	if err != nil || len(text) == 0 {
		http.Error(w, "no text, or too long", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Write([]byte(QRSVG(string(text))))
}

// ---------------------------------------------------------------- user page

func (s *Server) subPage(w http.ResponseWriter, r *http.Request, u *store.User) {
	now := time.Now().Unix()
	sub := s.SubURL(r, u)
	title := s.St.GetSetting("sub_title", "Dunvex")
	l := s.pageLangUser(w, r, u)
	v := s.view(r, u, s.Mgr.OnlineUsers(60))
	pct := 0.0
	if u.DataLimit > 0 {
		pct = float64(u.Used()) * 100 / float64(u.DataLimit)
		if pct > 100 {
			pct = 100
		}
	}
	expire := ""
	if u.ExpireAt > 0 {
		expire = time.Unix(u.ExpireAt, 0).Format("2006-01-02")
	}
	// the lines: one card per config (none while the subscription is cut, but the
	// map still shows where its lines would go)
	var entries []ConfigEntry
	if s.cutReason(u, now) == "" {
		entries = s.orderedConfigs(r, u)
	}
	node, want := s.lineNodes(entries)
	if len(entries) == 0 {
		_, want = s.lineNodes(s.configsFor(u))
	}
	sealed := map[int64]bool{} // the relays with an emergency line they cannot read
	for _, c := range entries {
		sealed[c.RelayID] = sealed[c.RelayID] || c.Via == "emergency" && c.Content == ""
	}
	fill := func(lines []pageLine) {
		for i := range lines {
			c := entries[i]
			ln := &lines[i]
			if c.File != "" {
				ln.File = c.File
				ln.Download = sub + "/conf?i=" + fmt.Sprint(c.InboundID)
				if c.RelayID != 0 {
					ln.Download += "&r=" + fmt.Sprint(c.RelayID)
				}
				if strings.HasSuffix(c.File, ".ovpn") {
					ln.Hint, ln.NoQR = l.t("ovpnHint"), true
					if in, err := s.St.InboundByID(c.InboundID); err == nil && protocol.OvpnOldFiles(in) {
						ln.Hint = l.t("ovpnAgain") + " " + ln.Hint
					}
				}
				continue
			}
			switch {
			case strings.HasPrefix(c.Via, entryVia):
				ln.Hint = l.t("entry_" + strings.TrimPrefix(c.Via, entryVia)) // entries_page.go
			case strings.HasPrefix(c.Link, "ssh://"):
				ln.Hint = l.t("sshHint")
			case strings.HasPrefix(c.Link, "masque://"):
				ln.Hint = l.t("masqueHint")
			case strings.HasPrefix(c.Link, "slipnet://"):
				ln.Hint = l.t("slipHint")
				if c.Note != "" {
					ln.Hint += l.t("slipByHand")
				}
			}
			switch c.Content {
			case "relay":
				if ln.Read = []string{l.t("relayReads")}; sealed[c.RelayID] {
					ln.Read = append(ln.Read, l.t("relaySealed"))
				}
			case protocol.ReadByAll:
				ln.Read = []string{l.t("openReads")}
			case protocol.ReadByPoser:
				ln.Read = []string{l.t("appReads")}
			}
		}
	}
	data := map[string]any{
		"Version": util.VersionLabel(s.Version),
		"Title":   title, "User": u, "View": v, "Sub": sub, "SubQR": template.HTML(QRSVG(sub)),
		"Used": util.HumanBytes(u.Used()), "Limit": limitText(u.DataLimit), "Pct": fmt.Sprintf("%.1f", pct),
		"Expire": expire, "Reason": pageReason(u, now, l),
		"Support": s.St.GetSetting("support_url", ""), "Announce": s.St.GetSetting("announce", ""),
		"Days": daysText(v.DaysLeft), "Pending": v.Status == store.StatusPending,
		"FontBase": s.SubPath() + "_font/", "RingColor": template.CSS(ringColor(pct)), "PctCSS": template.CSS(fmt.Sprintf("%.1f", pct)),
		"Brand": s.SubPath() + "_brand/", "Paused": "", "DevLimit": "", "Bot": "", "Renew": "", "WebSupport": s.webSupportFor(),
		"L": l.code(), "Dir": l.dir(), "Intl": l.intl(), "TZ": l.zone(), "Digits": l.info().DigitSet(), "Dec": l.info().Decimal(),
		"Units": l.info().ByteUnits(), "T": l.texts(), "Langs": l.langLinks(r), "Accent": template.CSS(accentOr(s.St.GetSetting("sub_accent", ""))),
	}
	if u.PausedUntil > now {
		data["Paused"] = l.num(l.at(time.Unix(u.PausedUntil, 0)).Format("15:04"))
	}
	s.pageFacts(data, u, time.Unix(now, 0), l)
	routes, srvIdx := s.pageRoutes(data["views"].([]deviceView), want, l, "")
	delete(data, "views")
	lines := s.pageLines(r, u, entries, node, srvIdx, l)
	fill(lines)
	data["Lines"], data["Routes"] = lines, routes
	kinds := s.userKinds(u)
	apps, feat := pageApps(sub, title, kinds, l)
	sys := pageOS(r)
	data["Apps"], data["Feat"], data["OS"], data["Guide"] = apps, feat, sys, guideFor(apps, feat, sys)
	data["Own"] = s.pageOwnApps(sub, kinds, entries, l)
	data["State"] = s.pageStateOf(u, v, now, l)
	data["Plate"] = s.pagePlateFor(u, v, l)
	data["Chart"] = s.pageChartFor(u, l.at(time.Unix(now, 0)))
	data["Orders"] = s.pageOrders(r, u, l)
	if billing.LoadSettings(s.St).Shop {
		if plans, _ := s.St.Plans(true); len(plans) > 0 {
			data["Renew"] = s.ShopPath() + "?renew=" + u.SubToken
		}
	}
	if u.IPLimit > 0 {
		data["DevLimit"] = fmt.Sprint(u.IPLimit)
	}
	data["Emergency"] = ""
	if s.emergencyOn() && blockedReason(u, now) == "" {
		data["Emergency"] = sub + "/emergency?lang=" + l.code() // the pack in the page's language
	}
	if s.Bot != nil && s.St.GetSetting("tg_user_bot", "true") == "true" {
		if name, _ := s.Bot.Status()["username"].(string); name != "" {
			data["Bot"] = "https://t.me/" + name + "?start=" + u.SubToken
		}
	}
	var page bytes.Buffer
	if err := subTmpl.Execute(&page, data); err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Vary", "Accept-Encoding")
	// compressed, the page is about a fifth: it matters on slow mobile networks
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		w.Header().Set("Content-Encoding", "gzip")
		zw := gzip.NewWriter(w)
		zw.Write(page.Bytes())
		zw.Close()
		return
	}
	w.Write(page.Bytes())
}

// accentOr returns a safe CSS colour for the portal accent.
func accentOr(v string) string {
	if accentRe.MatchString(v) {
		return v
	}
	return "#397bff"
}

func ringColor(pct float64) string {
	switch {
	case pct >= 90:
		return "var(--bad)"
	case pct >= 75:
		return "var(--udp)"
	}
	return "var(--accent)"
}

func limitText(b int64) string {
	if b <= 0 {
		return "∞"
	}
	return util.HumanBytes(b)
}

func daysText(d *int) string {
	if d == nil {
		return "∞"
	}
	return fmt.Sprintf("%d", *d)
}

var subTmpl = template.Must(template.New("sub").Funcs(template.FuncMap{
	"safeURL": func(s string) template.URL { return template.URL(s) },
	"arabic":  i18n.ArabicScript,
}).Parse(subHTML))

//go:embed userpage.html
var subHTML string
