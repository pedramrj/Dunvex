package server

// Entry networks: a third-party network in front of this server, set up in
// the user's app. user → Psiphon, WARP, Tor, a proxy app already running on
// the device or a link the admin pastes → this server → the internet. The
// exit address, usage and limits stay this server's; the filter between the
// user and the network sees only the network.
//
// Each network that is on gives every protocol it can carry one more config,
// "<config> · <network>", only to the apps that can chain it: Hiddify (a
// "config -> first hop" line, on the protocols it opens), the Clash Meta apps
// (dialer-proxy), the sing-box apps (detour) and v2rayNG / v2rayN through the
// Xray JSON subscription (dialerProxy). An app that cannot chain gets none of
// them.

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/warp"
)

const (
	entriesKey      = "entry_networks" // the settings of the networks, JSON
	entriesOffParam = "entriesOff"     // an inbound's networks that give it no config (comma list)
	entryVia        = "entry:"         // profileItem.via and ConfigEntry.Via of an entry config, then the network

	entryPsiphon = "psiphon"
	entryWARP    = "warp"   // WARP over WireGuard, with noise where the app has it
	entryMASQUE  = "masque" // WARP over MASQUE (HTTP/3 on 443)
	entryTor     = "tor"
	entryLocal   = "local"  // a port of an anti-censorship app running on the device
	entryCustom  = "custom" // a proxy link the admin pastes

	// Hiddify builds the whole profile or nothing: a line it reads but cannot
	// run fails every config. Psiphon came in 4.0.5, with it the chains, WARP
	// and Tor as written here; MASQUE in WARP later.
	entryHiddify       = "4.0.5"
	entryHiddifyMASQUE = "5.0.0"
	entryMihomoMASQUE  = "1.19.20" // mihomo's masque proxy
)

// entryOrder is the order of the networks on the page and in the configs.
var entryOrder = []string{entryPsiphon, entryWARP, entryMASQUE, entryTor, entryLocal, entryCustom, entryTunnel, entryWorker}

// entryNet is the setting of one network.
type entryNet struct {
	On     bool   `json:"on"`
	Region string `json:"region,omitempty"` // Psiphon: the country it leaves from (two letters), empty for any
	Kind   string `json:"kind,omitempty"`   // a local port: socks or http
	Port   int    `json:"port,omitempty"`   // a local port
	Link   string `json:"link,omitempty"`   // the custom entry
	Label  string `json:"label,omitempty"`  // the name in configs of a local port or the custom entry

	Mode    string `json:"mode,omitempty"`    // the tunnel: quick or named (entrycf.go)
	Host    string `json:"host,omitempty"`    // the named tunnel's name; the Worker's own domain ("" = workers.dev)
	Inbound int64  `json:"inbound,omitempty"` // the protocol a quick tunnel carries (0 = the first that can go)
}

func (s *Server) entryNets() map[string]entryNet {
	out := map[string]entryNet{}
	json.Unmarshal([]byte(s.St.GetSetting(entriesKey, "{}")), &out)
	return out
}

// entryLive are the networks that are on and set up, in order.
func entryLive(nets map[string]entryNet) []string {
	var out []string
	for _, id := range entryOrder {
		if n := nets[id]; n.On && entryCheck(id, n) == "" {
			out = append(out, id)
		}
	}
	return out
}

// entryCheck says what is wrong with a network's setting ("" when nothing).
func entryCheck(id string, n entryNet) string {
	if len([]rune(n.Label)) > 40 || strings.ContainsAny(n.Label, "#§\n") || strings.Contains(n.Label, "->") {
		return "a name of up to 40 characters, without # § or ->"
	}
	if entryEdge(id) {
		return edgeCheck(id, n) // entrycf.go
	}
	switch id {
	case entryPsiphon:
		if r := n.Region; r != "" && (len(r) != 2 || strings.Trim(strings.ToUpper(r), "ABCDEFGHIJKLMNOPQRSTUVWXYZ") != "") {
			return "the Psiphon country is two letters, such as DE, or empty for any"
		}
	case entryLocal:
		if !n.On {
			return ""
		}
		if n.Kind != "socks" && n.Kind != "http" {
			return "a local port is SOCKS5 or HTTP"
		}
		if n.Port < 1 || n.Port > 65535 {
			return "a local port between 1 and 65535"
		}
	case entryCustom:
		if !n.On {
			return ""
		}
		if entryScheme(n.Link) == "" {
			return "paste a proxy link (vless://, vmess://, trojan://, ss://, socks://, http://, hysteria2://, tuic://, wireguard://)"
		}
	}
	return ""
}

// entryScheme is the scheme of the custom entry's link, "" when it is not one
// the first hop can be.
func entryScheme(link string) string {
	link = strings.TrimSpace(link)
	if link == "" || len(link) > 4096 || strings.ContainsAny(link, "\n\r ") {
		return ""
	}
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}
	switch s := strings.ToLower(u.Scheme); s {
	case "vmess":
		return s // its address is inside the base64
	case "vless", "trojan", "ss", "socks", "socks5", "http", "https", "hysteria2", "hy2", "tuic", "wireguard":
		if u.Hostname() == "" {
			return ""
		}
		return s
	}
	return ""
}

// entryTitle is the network's name in config names.
func entryTitle(id string, n entryNet) string {
	switch id {
	case entryPsiphon:
		if n.Region != "" {
			return "Psiphon " + strings.ToUpper(n.Region)
		}
		return "Psiphon"
	case entryWARP:
		return "WARP"
	case entryMASQUE:
		return "WARP MASQUE"
	case entryTor:
		return "Tor"
	case entryLocal:
		if n.Label != "" {
			return n.Label
		}
		switch n.Port {
		case 8086:
			return "Oblivion"
		case 9150:
			return "Tor Browser"
		case 9050:
			return "Orbot"
		}
		return fmt.Sprintf("Local %d", n.Port)
	case entryCustom:
		if n.Label != "" {
			return n.Label
		}
		return "Custom"
	case entryTunnel:
		return "Tunnel"
	case entryWorker:
		return "Worker"
	}
	return id
}

// entryTCPOnly: Psiphon, Tor and the apps' local ports carry TCP only.
func entryTCPOnly(id string, n entryNet) bool {
	switch id {
	case entryPsiphon, entryTor, entryLocal:
		return true
	case entryCustom:
		switch entryScheme(n.Link) {
		case "socks", "socks5", "http", "https":
			return true
		}
	}
	return false
}

// entryCarries reports whether network id can carry the protocol: never a
// file config (.conf, .ovpn), a Telegram proxy or a DNS or ICMP tunnel; over
// a TCP-only network, no UDP protocol; over Psiphon and Tor, which only
// Hiddify chains, only a protocol every Hiddify that chains opens (never
// Reality on Xray).
func entryCarries(id string, n entryNet, p *protocol.Preset, in *store.Inbound) bool {
	if p == nil || protocol.IsDNSTunnel(p) || protocol.IsXICMP(p) || protocol.IsOpenVPN(p) {
		return false
	}
	switch p.ID {
	case "mtproto", "wireguard", "amneziawg", "vless-xdns":
		return false
	case "trusttunnel", "masque":
		// no app that chains opens them: Hiddify skips tt:// and takes a
		// masque:// link for a WARP device, and the Clash, sing-box and Xray
		// profiles have no TrustTunnel (MASQUE runs over HTTP/3 as well, which
		// Psiphon, Tor and a local port cannot carry)
		return false
	}
	switch id {
	case entryPsiphon, entryTor: // built into Hiddify only (entryHops)
		if !hiddifyChains(configKind(p, in), id) {
			return false
		}
	}
	if entryTCPOnly(id, n) {
		return p.Network == "tcp" && p.Transport() != "kcp"
	}
	return true
}

// hiddifyChains reports whether every Hiddify that runs a chain through
// network net (4.0.5 or newer, 5 for WARP MASQUE) opens one on a config of
// kind k (apps.go): never Reality on Xray, which it cannot reach and its own
// address leaves out, or a kind it opens only from a later version. A line it
// cannot run is never given: no copy through Psiphon or Tor (entryCarries), no
// Hiddify line through another network (entryConfigs), none in the pack
// (emergency.go).
func hiddifyChains(k, net string) bool {
	need := entryHiddify
	if net == entryMASQUE {
		need = entryHiddifyMASQUE
	}
	st, since := appByID["hiddify"].opens(k)
	return st == "y" && (since == "" || compareVersions(since, need) <= 0)
}

// entryOff reports whether the admin turned off this protocol's copy through id.
func entryOff(in *store.Inbound, id string) bool {
	for _, x := range strings.Split(in.Str(entriesOffParam), ",") {
		if strings.TrimSpace(x) == id {
			return true
		}
	}
	return false
}

// entryItems adds the entry configs: one per network for each config that
// goes straight to its server (never through a relay or the CDN: the network
// already leaves the country), after all the others.
func (s *Server) entryItems(u *store.User, items []profileItem) []profileItem {
	nets := s.entryNets()
	live := entryLive(nets)
	if len(live) == 0 {
		return items
	}
	if nets[entryTor].On {
		s.watchTorExits()
	}
	seen := map[string]bool{}
	for _, it := range items {
		seen[it.name] = true
	}
	out := items
	for _, it := range items {
		if it.via != "" {
			continue
		}
		for _, id := range live {
			if entryEdge(id) || !entryCarries(id, nets[id], it.p, it.in) || entryOff(it.in, id) {
				continue
			}
			name := it.name + " · " + entryTitle(id, nets[id])
			if seen[name] {
				continue
			}
			seen[name] = true
			out = append(out, profileItem{it.p, it.in, name, it.env, entryVia + id, 0})
		}
	}
	return s.edgeItems(u, nets, live, out, seen) // the tunnel and the Worker (entrycf.go)
}

// ---------------------------------------------------------------- Hiddify (links)

// hiddifyVersion is the version of a Hiddify app asking, "" for another app
// or one that does not say.
func hiddifyVersion(r *http.Request) string {
	ua := strings.ToLower(r.UserAgent())
	if !strings.Contains(ua, "hiddify") {
		return ""
	}
	return uaVersion(ua, "hiddifynext/", "hiddify-next/", "hiddify/")
}

// entryForHiddify reports whether the app a request is for is a Hiddify that
// runs the entry config of via ("entry:<network>"). The app is the one the
// address is for (apps.go): Hiddify fetching v2rayNG's own address gets
// v2rayNG's list. Only where no app is attached (an explicit format on the
// plain address) does the User-Agent decide.
func entryForHiddify(r *http.Request, via string) bool {
	if entryEdge(strings.TrimPrefix(via, entryVia)) {
		return true // a plain config at Cloudflare's name: every app opens it
	}
	var v string
	if f := appOf(r); f != nil {
		if f.app.ID != "hiddify" {
			return false
		}
		v = f.ver
	} else {
		v = hiddifyVersion(r)
	}
	need := entryHiddify
	if via == entryVia+entryMASQUE {
		need = entryHiddifyMASQUE
	}
	return v != "" && compareVersions(v, need) >= 0
}

// entryHopLink is the first hop as a link Hiddify reads. Its name has
// §hide§, which keeps it out of the app's list of configs.
func entryHopLink(id string, n entryNet, u *store.User, in *store.Inbound) string {
	name := entryTitle(id, n) + " §hide§"
	frag := "#" + url.PathEscape(name)
	switch id {
	case entryPsiphon:
		q := url.Values{}
		if n.Region != "" {
			q.Set("region", strings.ToUpper(n.Region))
		}
		return "psiphon://?" + q.Encode() + frag
	case entryWARP, entryMASQUE:
		// the app registers the device itself, one per config (a device used by
		// two at once is pushed off Cloudflare) and keeps it for the next update;
		// it finds the endpoint and noise that pass on the phone's network
		mode, suffix := "wg", ""
		if id == entryMASQUE {
			mode, suffix = "masque", "-m"
		}
		return fmt.Sprintf("warp://dvx-%d-%d%s@auto?mode=%s%s", u.ID, in.ID, suffix, mode, frag)
	case entryTor:
		return "tor://" + frag
	case entryLocal:
		scheme := "socks"
		if n.Kind == "http" {
			scheme = "http"
		}
		return fmt.Sprintf("%s://127.0.0.1:%d%s", scheme, n.Port, frag)
	case entryCustom:
		return renameLink(strings.TrimSpace(n.Link), name)
	}
	return ""
}

// renameLink gives a link another name: its fragment, or a VMess link's "ps".
func renameLink(link, name string) string {
	if strings.HasPrefix(strings.ToLower(link), "vmess://") {
		body := link[len("vmess://"):]
		if i := strings.IndexByte(body, '#'); i >= 0 {
			body = body[:i]
		}
		raw, err := base64.StdEncoding.DecodeString(body)
		if err != nil {
			raw, err = base64.RawStdEncoding.DecodeString(body)
		}
		var v map[string]any
		if err == nil && json.Unmarshal(raw, &v) == nil {
			v["ps"] = name
			b, _ := json.Marshal(v)
			return "vmess://" + base64.StdEncoding.EncodeToString(b)
		}
	}
	if i := strings.IndexByte(link, '#'); i >= 0 {
		link = link[:i]
	}
	return link + "#" + url.PathEscape(name)
}

// entryConfigs adds the entry configs to a user's list (the user page and the
// links subscription) as the lines Hiddify reads: "config -> first hop", only
// on the protocols every Hiddify that chains opens (hiddifyChains).
func (s *Server) entryConfigs(u *store.User, out []ConfigEntry) []ConfigEntry {
	nets := s.entryNets()
	if len(entryLive(nets)) == 0 {
		return out
	}
	for _, it := range s.items(u) {
		id, ok := strings.CutPrefix(it.via, entryVia)
		if !ok {
			continue
		}
		if !entryEdge(id) && !hiddifyChains(configKind(it.p, it.in), id) {
			continue // a line Hiddify cannot run; the Clash and Xray apps that open the protocol keep their copy (entryHops)
		}
		l := protocol.Link(it.p, it.in, u, it.env, it.name)
		if l == "" || strings.Contains(l, " -> ") {
			continue
		}
		if entryEdge(id) {
			out = append(out, ConfigEntry{InboundID: it.in.ID, Preset: it.in.Preset, Name: it.name, Link: l, Via: it.via})
			continue
		}
		hop := entryHopLink(id, nets[id], u, it.in)
		out = append(out, ConfigEntry{InboundID: it.in.ID, Preset: it.in.Preset, Name: it.name, Link: l + " -> " + hop, Via: it.via})
	}
	return out
}

// ---------------------------------------------------------------- the other profiles

// entryHops makes the first hops of the entry configs of one profile, once
// per network: hop gives the tag an entry config dials through.
type entryHops struct {
	s      *Server
	r      *http.Request
	u      *store.User
	format string // clash | singbox | xray
	nets   map[string]entryNet
	tags   map[string]string // network → its hop's tag ("" when this app cannot have it)
	objs   map[string][]obj  // network → the hop (Clash proxies, sing-box outbounds, Xray outbounds)
	ends   map[string]bool   // sing-box: the hop is an endpoint
	order  []string
}

func (s *Server) entryHops(r *http.Request, u *store.User, format string) *entryHops {
	return &entryHops{s: s, r: r, u: u, format: format, nets: s.entryNets(),
		tags: map[string]string{}, objs: map[string][]obj{}, ends: map[string]bool{}}
}

// hop is the tag of the first hop of it: "" and true for a config that is not
// an entry config, false to leave it out (this app cannot chain the network).
func (h *entryHops) hop(it profileItem) (string, bool) {
	id, ok := strings.CutPrefix(it.via, entryVia)
	if !ok || entryEdge(id) {
		return "", true
	}
	if _, done := h.tags[id]; !done {
		h.tags[id] = h.build(id)
		if h.tags[id] != "" {
			h.order = append(h.order, id)
		}
	}
	return h.tags[id], h.tags[id] != ""
}

// mihomo is a Clash Meta core (Stash and the old Clash have no dialer-proxy).
// On an app's own address the app decides (apps.go), elsewhere the User-Agent.
func (h *entryHops) mihomo() bool {
	if f := appOf(h.r); f != nil && f.strict {
		return f.app.ID != "stash"
	}
	return !strings.Contains(strings.ToLower(h.r.UserAgent()), "stash")
}

func (h *entryHops) build(id string) string {
	n := h.nets[id]
	tag := "⤷ " + entryTitle(id, n)
	if h.format == "xray" {
		tag = "entry"
	}
	var hop obj
	switch id {
	case entryWARP:
		a := h.s.entryWarp(h.r, h.u, warp.WireGuard)
		if a == nil {
			return ""
		}
		switch h.format {
		case "clash":
			if !h.mihomo() {
				return ""
			}
			hop = obj{"name": tag, "type": "wireguard", "server": a.Host(), "port": a.Port(), "ip": a.AddressV4,
				"private-key": a.PrivateKey, "public-key": a.PeerKey, "reserved": a.Reserved, "udp": true, "mtu": 1280,
				// junk packets before the handshake: WARP ignores them, a filter that
				// looks for the WireGuard handshake sees noise first
				"amnezia-wg-option": obj{"jc": 4, "jmin": 40, "jmax": 70}}
			if a.AddressV6 != "" {
				hop["ipv6"] = a.AddressV6
			}
		case "singbox":
			hop = a.SingboxEndpoint(tag)
			h.ends[id] = true
		case "xray":
			hop = a.XrayOutbound(tag)
			hop["streamSettings"] = obj{"sockopt": obj{"dialerProxy": "entry-noise"}}
			h.objs[id] = append(h.objs[id], obj{"tag": "entry-noise", "protocol": "freedom",
				"settings": obj{"noises": []obj{{"type": "rand", "packet": "10-20", "delay": "10-16"}}}})
		}
	case entryMASQUE:
		if h.format != "clash" || !h.mihomo() || compareVersions(uaVersion(strings.ToLower(h.r.UserAgent()), "mihomo/", "clash.meta/"), entryMihomoMASQUE) < 0 {
			return "" // of the other apps, only Hiddify has WARP over MASQUE
		}
		a := h.s.entryWarp(h.r, h.u, warp.MASQUE)
		if a == nil || a.MasqueKey == "" {
			return ""
		}
		server := a.MasqueV4
		if server == "" {
			server = a.MasqueV6
		}
		hop = obj{"name": tag, "type": "masque", "server": server, "port": 443, "private-key": a.MasqueKey,
			"public-key": a.MasquePeerBase64(), "ip": a.AddressV4, "udp": true}
		if a.AddressV6 != "" {
			hop["ipv6"] = a.AddressV6
		}
	case entryLocal:
		hop = entryProxy(h.format, tag, n.Kind, "127.0.0.1", n.Port, "", "")
	case entryCustom:
		link := strings.TrimSpace(n.Link)
		switch entryScheme(link) {
		case "socks", "socks5", "http", "https":
			pu, _ := url.Parse(link)
			port, _ := strconv.Atoi(pu.Port())
			kind := "socks"
			if strings.HasPrefix(pu.Scheme, "http") {
				kind = "http"
			}
			pass, _ := pu.User.Password()
			hop = entryProxy(h.format, tag, kind, pu.Hostname(), port, pu.User.Username(), pass)
		default:
			if h.format != "xray" {
				return "" // Clash and sing-box take only a SOCKS or HTTP first hop from a link
			}
			o, err := protocol.XrayOutbound(link, tag)
			if err != nil {
				return ""
			}
			hop = o
		}
	default:
		return "" // Psiphon and Tor are built into Hiddify only
	}
	if hop == nil || (h.format == "clash" && !h.mihomo()) {
		return ""
	}
	h.objs[id] = append([]obj{hop}, h.objs[id]...)
	return tag
}

// entryProxy is a SOCKS5 or HTTP proxy as a first hop.
func entryProxy(format, tag, kind, host string, port int, user, pass string) obj {
	if port <= 0 {
		return nil
	}
	switch format {
	case "clash":
		t := "socks5"
		if kind == "http" {
			t = "http"
		}
		o := obj{"name": tag, "type": t, "server": host, "port": port}
		if user != "" {
			o["username"], o["password"] = user, pass
		}
		return o
	case "singbox":
		o := obj{"type": "socks", "tag": tag, "server": host, "server_port": port, "version": "5"}
		if kind == "http" {
			o = obj{"type": "http", "tag": tag, "server": host, "server_port": port}
		}
		if user != "" {
			o["username"], o["password"] = user, pass
		}
		return o
	case "xray":
		srv := obj{"address": host, "port": port}
		if user != "" {
			srv["users"] = []obj{{"user": user, "pass": pass}}
		}
		p := "socks"
		if kind == "http" {
			p = "http"
		}
		return obj{"tag": tag, "protocol": p, "settings": obj{"servers": []obj{srv}}}
	}
	return nil
}

// list are the hops for a Clash or sing-box profile: the outbounds or proxies,
// and the sing-box endpoints.
func (h *entryHops) list() (outs, ends []obj) {
	for _, id := range h.order {
		if h.ends[id] {
			ends = append(ends, h.objs[id]...)
		} else {
			outs = append(outs, h.objs[id]...)
		}
	}
	return
}

// chainXray puts the first hop of entry config it into its Xray config: the
// proxy dials through it (every hop is "entry", one per config).
func (h *entryHops) chainXray(cfg, proxy obj, it profileItem) {
	id := strings.TrimPrefix(it.via, entryVia)
	if tag := h.tags[id]; tag != "" {
		ss, _ := proxy["streamSettings"].(obj)
		if ss == nil {
			ss = obj{}
			proxy["streamSettings"] = ss
		}
		so, _ := ss["sockopt"].(obj)
		if so == nil {
			so = obj{}
			ss["sockopt"] = so
		}
		so["dialerProxy"] = tag // through the network, the fragment of a direct config is no use
		outs, _ := cfg["outbounds"].([]obj)
		cfg["outbounds"] = append(outs, h.objs[id]...)
		return
	}
}

// ---------------------------------------------------------------- WARP devices

const entryWarpMax = 5 // devices per user and transport at most

// entryRegs paces the registrations at Cloudflare: one a second, 60 an hour.
var (
	entryRegGap     = time.Second
	entryRegPerHour = 60
)

var entryRegs struct {
	sync.Mutex
	last   time.Time
	window time.Time
	n      int
}

func entryRegAllowed(now time.Time) bool {
	entryRegs.Lock()
	defer entryRegs.Unlock()
	if now.Sub(entryRegs.last) < entryRegGap {
		return false
	}
	if now.Sub(entryRegs.window) >= time.Hour {
		entryRegs.window, entryRegs.n = now, 0
	}
	if entryRegs.n >= entryRegPerHour {
		return false
	}
	entryRegs.last = now
	entryRegs.n++
	return true
}

// entryClient names the app asking, for its WARP device: its User-Agent, so
// each app on a phone keeps its own device across updates.
func entryClient(r *http.Request) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(r.UserAgent()))))
	return hex.EncodeToString(sum[:8])
}

// entryWarp is the WARP device of the app asking, from the user's pool: the
// one it had, else a new one while the pool is smaller than the user's device
// limit (three without one, five at most), else the one used longest ago.
// nil when there is none and Cloudflare cannot register one now.
func (s *Server) entryWarp(r *http.Request, u *store.User, transport string) *warp.Account {
	client := entryClient(r)
	list, err := s.St.EntryWarps(u.ID, transport)
	if err != nil {
		return nil
	}
	now := time.Now()
	pick := func(e store.EntryWarp) *warp.Account {
		var a warp.Account
		if json.Unmarshal([]byte(e.Account), &a) != nil || a.PrivateKey == "" {
			return nil
		}
		if e.Client != client || now.UnixMilli()-e.Used > 3600_000 {
			s.St.HandEntryWarp(e.ID, client, now.UnixMilli())
		}
		return &a
	}
	for _, e := range list {
		if e.Client == client {
			return pick(e)
		}
	}
	size := u.IPLimit
	if size <= 0 {
		size = 3
	}
	if size > entryWarpMax {
		size = entryWarpMax
	}
	if len(list) < size && entryRegAllowed(now) {
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		a, err := s.registerEntryWarp(ctx, transport)
		cancel()
		if err != nil {
			log.Printf("entry networks: WARP device for %s: %v", u.Name, err)
		} else {
			b, _ := json.Marshal(a)
			e := &store.EntryWarp{UserID: u.ID, Transport: transport, Slot: len(list), Client: client,
				Account: string(b), Created: now.Unix(), Used: now.UnixMilli()}
			if ok, _ := s.St.AddEntryWarp(e); ok {
				return a
			}
			list, _ = s.St.EntryWarps(u.ID, transport) // another request took the slot meanwhile
		}
	}
	if len(list) == 0 {
		return nil
	}
	oldest := list[0]
	for _, e := range list[1:] {
		if e.Used < oldest.Used {
			oldest = e
		}
	}
	return pick(oldest)
}

func (s *Server) registerEntryWarp(ctx context.Context, transport string) (*warp.Account, error) {
	c := s.warpClient()
	if transport == warp.MASQUE {
		return c.Register(ctx) // WireGuard first, then the device moves to MASQUE
	}
	return c.RegisterWireGuard(ctx)
}

// ---------------------------------------------------------------- Tor exits

// torExitList is where the Tor Project lists the exits ("" in tests: none).
var torExitList = "https://check.torproject.org/torbulkexitlist"

var torExitsOnce sync.Once

// watchTorExits keeps the device limit's list of Tor exits (engine.EntryNetwork)
// current while the Tor entry is on: every six hours.
func (s *Server) watchTorExits() {
	if torExitList == "" {
		return
	}
	torExitsOnce.Do(func() {
		go func() {
			for {
				if s.entryNets()[entryTor].On {
					if list, err := fetchTorExits(torExitList); err == nil && len(list) > 0 {
						engine.SetTorExits(list)
					}
				}
				time.Sleep(6 * time.Hour)
			}
		}()
	})
}

func fetchTorExits(src string) ([]string, error) {
	c := &http.Client{Timeout: 30 * time.Second}
	res, err := c.Get(src)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("%s", res.Status)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if ip := net.ParseIP(strings.TrimSpace(l)); ip != nil {
			out = append(out, ip.String())
		}
	}
	return out, nil
}

// ---------------------------------------------------------------- API

type entryCopy struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	On   bool   `json:"on"`
}

// entryCopies are the entry configs each protocol gives (the networks that are
// on and can carry it), with the protocol's switch for each.
func (s *Server) entryCopies(nets map[string]entryNet) map[int64][]entryCopy {
	out := map[int64][]entryCopy{}
	inbounds, _ := s.St.Inbounds()
	live := entryLive(nets)
	edge := map[string]map[int64]bool{} // the protocols the tunnel and the Worker carry
	for _, id := range live {
		if entryEdge(id) {
			edge[id] = map[int64]bool{}
			list, _ := s.edgeFor(id, nets[id])
			for _, o := range list {
				edge[id][o.in.ID] = true
			}
		}
	}
	for _, in := range inbounds {
		p := protocol.Get(in.Preset)
		for _, id := range live {
			if (entryEdge(id) && edge[id][in.ID]) || (!entryEdge(id) && entryCarries(id, nets[id], p, in)) {
				out[in.ID] = append(out[in.ID], entryCopy{id, entryTitle(id, nets[id]), !entryOff(in, id)})
			}
		}
	}
	return out
}

// getEntries is the networks' settings and what they give (GET /entries).
func (s *Server) getEntries(w http.ResponseWriter, r *http.Request) {
	nets := s.entryNets()
	for _, id := range entryOrder {
		if _, ok := nets[id]; !ok {
			nets[id] = entryNet{}
		}
	}
	devices, _ := s.St.EntryWarpCount()
	writeJSON(w, 200, map[string]any{"nets": nets, "order": entryOrder, "copies": s.entryCopies(nets), "devices": devices, "edge": s.edgeView(nets)})
}

// putEntries saves the networks' settings (PUT /entries).
func (s *Server) putEntries(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Nets map[string]entryNet `json:"nets"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, 400, "bad request")
		return
	}
	nets := map[string]entryNet{}
	var on []string
	for _, id := range entryOrder {
		n := in.Nets[id]
		n.Region, n.Kind, n.Label, n.Link = strings.TrimSpace(n.Region), strings.TrimSpace(n.Kind), strings.TrimSpace(n.Label), strings.TrimSpace(n.Link)
		n.Mode, n.Host = strings.TrimSpace(n.Mode), strings.TrimSuffix(strings.ToLower(strings.TrimSpace(n.Host)), ".")
		if msg := entryCheck(id, n); msg != "" {
			fail(w, 400, entryTitle(id, entryNet{})+": "+msg)
			return
		}
		nets[id] = n
		if n.On {
			on = append(on, id)
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	if err := s.setupEdge(ctx, s.entryNets(), nets); err != nil { // the tunnel and the Worker at Cloudflare (entrycf.go)
		fail(w, 400, err.Error())
		return
	}
	b, _ := json.Marshal(nets)
	if err := s.St.SetSetting(entriesKey, string(b)); err != nil {
		fail(w, 500, err.Error())
		return
	}
	if s.autoSeal() && s.Mgr != nil { // Cloudflare ends the TLS of what its tunnel and Worker carry (privacy.go)
		s.Mgr.RequestApply()
	}
	s.kickTunnel()
	s.St.PruneEntryWarps()
	s.St.Log("settings", "%s set the entry networks (on: %s)", adminOf(r).Username, strings.Join(on, ", "))
	s.getEntries(w, r)
}

// putInboundEntries turns a protocol's entry configs on or off (PUT
// /inbounds/{id}/entries {"off": ["psiphon", …]}).
func (s *Server) putInboundEntries(w http.ResponseWriter, r *http.Request) {
	ib, err := s.St.InboundByID(pathID(r))
	if err != nil {
		fail(w, 404, "inbound not found")
		return
	}
	var in struct {
		Off []string `json:"off"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, 400, "bad request")
		return
	}
	var off []string
	for _, id := range entryOrder {
		for _, x := range in.Off {
			if x == id {
				off = append(off, id)
				break
			}
		}
	}
	if ib.Params == nil {
		ib.Params = map[string]any{}
	}
	if len(off) == 0 {
		delete(ib.Params, entriesOffParam)
	} else {
		ib.Params[entriesOffParam] = strings.Join(off, ",")
	}
	if err := s.St.UpdateInbound(ib); err != nil {
		fail(w, 500, err.Error())
		return
	}
	s.St.Log("settings", "%s changed the entry configs of inbound %d (off: %s)", adminOf(r).Username, ib.ID, strings.Join(off, ", "))
	writeJSON(w, 200, map[string]any{"copies": s.entryCopies(s.entryNets())[ib.ID]})
}
