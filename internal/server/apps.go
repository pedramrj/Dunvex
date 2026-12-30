package server

// Every app gets its own subscription address, /sub/<token>/app/<id>: the form
// it reads best, holding only the configs it is known to open, so nothing in
// it shows up dead and nothing makes it refuse the whole list. The user page
// offers the apps for the visitor's system, says of each what it opens of the
// visitor's own protocols and what it does not, adds the subscription to it
// in one tap, and keeps the plain address for any other app.
//
// What each app opens was checked against its latest version in December 2026
// (its store listing, documentation or source, and Dunvex's own tests). A kind
// not confirmed for an app is shown as such and left out of its address; the
// plain address still carries everything.

import (
	"context"
	"encoding/base64"
	"html/template"
	"maps"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
)

// configKinds are the kinds of config the apps tell apart, in the order the
// page lists them.
var configKinds = []string{
	"reality", "reality-xray", "xhttp", "vlessenc", "vless", "trojan", "vmess", "kcp",
	"hy2", "hy2gecko", "tuic", "wg", "anytls", "shadowtls", "naive", "ss2022", "ss",
	"ssh", "mieru", "tt", "masque", "xdns", "xicmp", "socks", "http",
	"mtproto", "dnstunnel", "awg", "ovpn",
	"velox",
}

// ownKind: the kinds that take an app of their own (Telegram, SlipNet,
// AmneziaWG, OpenVPN). Another app's card names one only when it opens it.
var ownKind = map[string]bool{"mtproto": true, "dnstunnel": true, "awg": true, "ovpn": true}

var kindLabel = map[string][2]string{
	"reality":      {"Reality (همه‌کاره)", "Reality (universal)"},
	"reality-xray": {"Reality (Xray)", "Reality (Xray)"},
	"xhttp":        {"XHTTP", "XHTTP"},
	"vlessenc":     {"VLESS Encryption", "VLESS Encryption"},
	"vless":        {"VLESS", "VLESS"},
	"trojan":       {"Trojan", "Trojan"},
	"vmess":        {"VMess", "VMess"},
	"kcp":          {"mKCP", "mKCP"},
	"hy2":          {"Hysteria2", "Hysteria2"},
	"hy2gecko":     {"Hysteria2 · Gecko", "Hysteria2 · Gecko"},
	"tuic":         {"TUIC", "TUIC"},
	"wg":           {"WireGuard", "WireGuard"},
	"anytls":       {"AnyTLS", "AnyTLS"},
	"shadowtls":    {"ShadowTLS", "ShadowTLS"},
	"naive":        {"NaiveProxy", "NaiveProxy"},
	"ss2022":       {"Shadowsocks 2022", "Shadowsocks 2022"},
	"ss":           {"Shadowsocks", "Shadowsocks"},
	"ssh":          {"SSH", "SSH"},
	"mieru":        {"Mieru", "Mieru"},
	"tt":           {"TrustTunnel", "TrustTunnel"},
	"masque":       {"MASQUE", "MASQUE"},
	"xdns":         {"XDNS", "XDNS"},
	"xicmp":        {"xICMP", "xICMP"},
	"socks":        {"SOCKS5", "SOCKS5"},
	"http":         {"پراکسی HTTP", "HTTP proxy"},
	"mtproto":      {"پراکسی تلگرام", "Telegram proxy"},
	"dnstunnel":    {"تونل DNS", "DNS tunnel"},
	"awg":          {"AmneziaWG", "AmneziaWG"},
	"ovpn":         {"OpenVPN", "OpenVPN"},
	"velox":        {"Velox", "Velox"},
}

// configKind is the kind of an inbound's configs as the apps tell them apart.
// A protocol added later is its own kind, which no app is known to open yet.
func configKind(p *protocol.Preset, in *store.Inbound) string {
	switch {
	case p == nil:
		return ""
	case protocol.IsGecko(p, in):
		return "hy2gecko"
	case protocol.IsOpenVPN(p):
		return "ovpn"
	case protocol.IsMieru(p):
		return "mieru"
	case protocol.IsTrustTunnel(p):
		return "tt"
	case protocol.IsSSH(p):
		return "ssh"
	case protocol.IsDNSTunnel(p):
		return "dnstunnel"
	case protocol.IsXICMP(p):
		return "xicmp"
	}
	switch p.Proto() {
	case "vless":
		switch {
		case p.Transport() == "xdns":
			return "xdns"
		case protocol.Encrypted(p, in):
			return "vlessenc"
		case p.Transport() == "xhttp":
			return "xhttp"
		case p.Security == "reality" && p.Engine == "xray":
			return "reality-xray" // sing-box clients cannot reach it (Xray 26.9.8 and newer)
		case p.Security == "reality":
			return "reality"
		}
		return "vless"
	case "trojan":
		if p.Security == "reality" {
			return "reality-xray"
		}
		return "trojan"
	case "vmess":
		if p.Transport() == "kcp" {
			return "kcp"
		}
		return "vmess"
	case "hysteria", "hysteria2":
		return "hy2"
	case "tuic":
		return "tuic"
	case "wireguard":
		return "wg"
	case "anytls":
		return "anytls"
	case "shadowtls":
		return "shadowtls"
	case "naive":
		return "naive"
	case "shadowsocks":
		if p.ID == "shadowsocks-2022" {
			return "ss2022"
		}
		return "ss"
	case "mtproto":
		return "mtproto"
	case "amneziawg":
		return "awg"
	case "socks":
		return "socks"
	case "http":
		return "http"
	}
	return p.Proto()
}

func kindSet(kinds ...string) map[string]bool {
	m := make(map[string]bool, len(kinds))
	for _, k := range kinds {
		m[k] = true
	}
	return m
}

// formatKinds are the kinds each form of subscription can carry at all; the
// builders in sub.go leave the others out (TestAppFormats keeps the two in
// step).
var formatKinds = map[string]map[string]bool{
	"links": kindSet("reality", "reality-xray", "xhttp", "vlessenc", "vless", "trojan", "vmess", "kcp", "hy2", "hy2gecko",
		"tuic", "wg", "anytls", "naive", "ss2022", "ss", "ssh", "mieru", "tt", "masque", "xdns", "xicmp", "socks", "http"),
	"clash": kindSet("reality", "reality-xray", "vless", "trojan", "vmess", "hy2", "hy2gecko", "tuic", "wg", "anytls",
		"shadowtls", "ss2022", "ss", "ssh", "mieru", "socks", "http"),
	"singbox": kindSet("reality", "vless", "trojan", "vmess", "hy2", "hy2gecko", "tuic", "wg", "anytls", "shadowtls",
		"naive", "ss2022", "ss", "ssh", "socks", "http", "ovpn"),
	"xray": kindSet("reality", "reality-xray", "xhttp", "vlessenc", "vless", "trojan", "vmess", "kcp", "hy2", "hy2gecko",
		"wg", "ss2022", "ss", "masque", "xdns", "xicmp", "socks", "http"),
}

// subApp is an app users add their subscription to.
type subApp struct {
	ID, Name string
	Mark     string // the letters on its tile
	Tint     string // the tile's colour
	Paid     bool
	Format   string                        // links | clash | singbox | xray: what its own address serves
	Scheme   func(sub, name string) string // adds a subscription in one tap; nil: it is pasted in by hand
	Get      map[string]string             // where it is installed from, by system (ios, android, desk)
	Kinds    map[string]string             // what it opens: "y", "n" or the version that first does; missing: not confirmed
	Breaks   []string                      // kinds an older version (or one that gives none) refuses the whole profile over; every version when Kinds says "n"
	UA       []string                      // where its version is in its User-Agent
	Of       string                        // a second form of another app (its id), offered on that app's card
	Form     [2]string                     // that form's name
	Note     [2]string                     // a word about it on its card
}

// opensKinds builds an app's Kinds: yes and no are kinds separated by
// spaces, and "kind@version" in yes is opened from that version on.
func opensKinds(yes, no string) map[string]string {
	m := map[string]string{}
	for _, k := range strings.Fields(yes) {
		kind, ver, _ := strings.Cut(k, "@")
		if ver == "" {
			ver = "y"
		}
		m[kind] = ver
	}
	for _, k := range strings.Fields(no) {
		m[k] = "n"
	}
	return m
}

// qv escapes a value for a query string, spaces as %20 (not every app reads "+").
func qv(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "+", "%20") }

// Clash.Meta (mihomo) as FlClash, Clash Verge Rev and Clash Party ship it; Gecko
// only in a profile asked for by mihomo 1.19.26 or newer (appOpensGecko).
var mihomoKinds = opensKinds("reality reality-xray vless trojan vmess hy2 hy2gecko tuic wg anytls shadowtls ss2022 ss ssh mieru socks http", "")

// Xray-based apps (v2rayNG, v2rayN): Xray 26.11 and newer.
var xrayKinds = opensKinds("reality reality-xray xhttp vlessenc vless trojan vmess kcp hy2 hy2gecko wg ss2022 ss socks xdns xicmp", "tuic anytls naive ssh mieru tt masque")

// v2rayNG opens MASQUE from 2.4.0 (still pre-releases), from its masque://
// link and from the Xray JSON. v2rayN 8.0 has MASQUE too but reads no
// masque:// link (it is typed in by hand), so its list leaves it out.
var v2rayngKinds = func() map[string]string {
	m := maps.Clone(xrayKinds)
	m["masque"] = "2.4.0"
	return m
}()

var subApps = []*subApp{
	{ID: "v2box", Name: "V2Box", Mark: "V2", Tint: "#3f7fe8", Format: "links",
		Scheme: func(sub, n string) string { return "v2box://install-sub?url=" + qv(sub) + "&name=" + qv(n) },
		Get:    map[string]string{"ios": "https://apps.apple.com/app/id6446814690"},
		Kinds:  opensKinds("reality reality-xray xhttp vless trojan vmess kcp hy2 hy2gecko wg ss2022 ss socks", "")},
	{ID: "streisand", Name: "Streisand", Mark: "St", Tint: "#e07a3c", Format: "links",
		Scheme: func(sub, n string) string { return "streisand://import/" + sub + "#" + url.PathEscape(n) },
		Get:    map[string]string{"ios": "https://apps.apple.com/app/id6450534064"},
		Kinds:  opensKinds("reality reality-xray xhttp@1.6.40 vless trojan vmess hy2 wg ss2022 ss socks", "tuic")},
	{ID: "happ", Name: "Happ", Mark: "Ha", Tint: "#7b61ff", Format: "links",
		Scheme: func(sub, _ string) string { return "happ://add/" + sub },
		Get: map[string]string{"ios": "https://apps.apple.com/app/id6504287215",
			"android": "https://play.google.com/store/apps/details?id=com.happproxy",
			"desk":    "https://github.com/Happ-proxy/happ-desktop/releases/latest"},
		Kinds: opensKinds("reality reality-xray xhttp vlessenc vless trojan vmess hy2 hy2gecko@6.2.0 wg@6.4.0 ss2022 ss socks xdns", "tuic anytls naive ssh mieru tt")},
	{ID: "hiddify", Name: "Hiddify", Mark: "Hi", Tint: "#2a9d8f", Format: "links",
		Scheme: func(sub, n string) string { return "hiddify://import/" + sub + "#" + url.PathEscape(n) },
		Get: map[string]string{"ios": "https://apps.apple.com/app/id6596777532",
			"android": "https://play.google.com/store/apps/details?id=app.hiddify.com",
			"desk":    "https://github.com/hiddify/hiddify-app/releases/latest"},
		// its core (hiddify-core, sing-box) reads the list line by line and skips what it
		// cannot read; Reality on Xray it cannot reach, like every sing-box client.
		// A masque:// link its reader (ray2sing) does read, as a Cloudflare WARP
		// device that cannot sign in here, and one line its core refuses fails the
		// whole profile: no version gets MASQUE, even on the plain address.
		Kinds:  opensKinds("reality xhttp vlessenc@5.6.0 vless trojan vmess kcp@5.6.0 hy2 hy2gecko@5.0.0 tuic wg anytls naive ss2022 ss ssh mieru socks http", "reality-xray tt masque"),
		Breaks: []string{"hy2gecko", "masque"}, UA: []string{"hiddifynext/", "hiddify/"}},
	{ID: "shadowrocket", Name: "Shadowrocket", Mark: "Sr", Tint: "#3aa0d8", Paid: true, Format: "links",
		Scheme: func(sub, n string) string {
			return "sub://" + base64.StdEncoding.EncodeToString([]byte(sub)) + "#" + url.PathEscape(n)
		},
		Get:   map[string]string{"ios": "https://apps.apple.com/app/id932747118"},
		Kinds: opensKinds("reality xhttp vless trojan vmess hy2 tuic wg anytls naive ss2022 ss tt socks http", "")},
	{ID: "karing", Name: "Karing", Mark: "Ka", Tint: "#e3a52b", Format: "links",
		Scheme: func(sub, n string) string { return "karing://install-config?url=" + qv(sub) + "&name=" + qv(n) },
		Get: map[string]string{"ios": "https://apps.apple.com/app/id6472431552",
			"android": "https://github.com/KaringX/karing/releases/latest",
			"desk":    "https://github.com/KaringX/karing/releases/latest"},
		Kinds: opensKinds("reality vless trojan vmess hy2 tuic wg anytls naive@1.2.17 ss2022 ss mieru socks http", "reality-xray")},
	{ID: "stash", Name: "Stash", Mark: "Sh", Tint: "#2ea86b", Paid: true, Format: "clash",
		Scheme: func(sub, _ string) string { return "stash://install-config?url=" + qv(sub) },
		Get:    map[string]string{"ios": "https://apps.apple.com/app/id1596063349"},
		Kinds:  opensKinds("vless trojan vmess hy2 tuic wg anytls ss2022 ss ssh mieru socks http", "")},
	{ID: "sing-box", Name: "sing-box", Mark: "sb", Tint: "#6b7280", Format: "singbox",
		Scheme: func(sub, n string) string {
			return "sing-box://import-remote-profile?url=" + qv(sub) + "#" + url.PathEscape(n)
		},
		Get: map[string]string{"ios": "https://sing-box.sagernet.org/clients/apple/",
			"android": "https://sing-box.sagernet.org/clients/android/"},
		Kinds: opensKinds("reality vless trojan vmess hy2 hy2gecko@1.14.0 tuic wg anytls shadowtls naive ss2022 ss ssh socks http ovpn@1.14.0",
			"reality-xray xhttp vlessenc kcp mieru tt"),
		Note: [2]string{"نسخه رسمی آیفون فعلاً فقط از TestFlight به‌روز می‌شود.", "On iPhone the official app updates only through TestFlight for now."}},
	{ID: "v2rayng", Name: "v2rayNG", Mark: "vN", Tint: "#4361d6", Format: "links",
		Scheme: func(sub, n string) string { return "v2rayng://install-config?url=" + qv(sub) + "#" + url.PathEscape(n) },
		Get:    map[string]string{"android": "https://github.com/2dust/v2rayNG/releases/latest"},
		Kinds:  v2rayngKinds},
	{ID: "v2rayng-xray", Name: "v2rayNG", Of: "v2rayng", Format: "xray",
		Form:   [2]string{"Xray JSON، با مسیریابی", "Xray JSON, with routing"},
		Scheme: func(sub, n string) string { return "v2rayng://install-config?url=" + qv(sub) + "#" + url.PathEscape(n) },
		Kinds:  v2rayngKinds},
	{ID: "flclash", Name: "FlClash", Mark: "Fl", Tint: "#5865f2", Format: "clash",
		Scheme: func(sub, _ string) string { return "flclash://install-config?url=" + qv(sub) },
		Get: map[string]string{"android": "https://github.com/chen08209/FlClash/releases/latest",
			"desk": "https://github.com/chen08209/FlClash/releases/latest"},
		Kinds: mihomoKinds},
	{ID: "exclave", Name: "Exclave", Mark: "Ex", Tint: "#d4574e", Format: "links",
		Get:   map[string]string{"android": "https://f-droid.org/packages/com.github.dyhkwong.sagernet/"},
		Kinds: opensKinds("vless trojan vmess hy2 tuic wg anytls ss2022 ss ssh mieru socks http", "")},
	{ID: "clash-verge", Name: "Clash Verge Rev", Mark: "CV", Tint: "#22a6c9", Format: "clash",
		Scheme: func(sub, _ string) string { return "clash://install-config?url=" + qv(sub) },
		Get:    map[string]string{"desk": "https://github.com/clash-verge-rev/clash-verge-rev/releases/latest"},
		Kinds:  mihomoKinds},
	{ID: "v2rayn", Name: "v2rayN", Mark: "vN", Tint: "#3657c9", Format: "links",
		Get:   map[string]string{"desk": "https://github.com/2dust/v2rayN/releases/latest"},
		Kinds: xrayKinds},
	{ID: "clash-party", Name: "Clash Party", Mark: "CP", Tint: "#d65a9c", Format: "clash",
		Scheme: func(sub, n string) string { return "mihomo://install-config?url=" + qv(sub) + "&name=" + qv(n) },
		Get:    map[string]string{"desk": "https://github.com/mihomo-party-org/clash-party/releases/latest"},
		Kinds:  mihomoKinds},
}

// appOrder is the apps offered on each system, in the order the page lists
// them. The first suggested is the free one that opens most of the visitor's
// protocols, never Hiddify while another opens any (featuredApp).
var appOrder = map[string][]string{
	"ios":     {"v2box", "streisand", "happ", "hiddify", "shadowrocket", "karing", "stash", "sing-box"},
	"android": {"v2rayng", "happ", "hiddify", "karing", "flclash", "sing-box", "exclave"},
	"desk":    {"clash-verge", "happ", "hiddify", "karing", "v2rayn", "flclash", "clash-party"},
}

var pageSystems = []string{"ios", "android", "desk"}

var appByID = func() map[string]*subApp {
	m := make(map[string]*subApp, len(subApps))
	for _, a := range subApps {
		m[a.ID] = a
	}
	return m
}()

// opens is how app a answers kind k: "y" (it opens it), "n" (it does not, or
// its form of subscription cannot carry it) or "q" (not confirmed), and the
// version it opens it from ("" any).
func (a *subApp) opens(k string) (state, since string) {
	if !formatKinds[a.Format][k] {
		return "n", ""
	}
	v, ok := a.Kinds[k]
	switch {
	case !ok:
		return "q", ""
	case v == "n":
		return "n", ""
	case v == "y":
		return "y", ""
	}
	return "y", v
}

// ---------------------------------------------------------------- serving

type appKey struct{}

// appFor is the app a subscription request is for.
type appFor struct {
	app    *subApp
	strict bool   // its own address: only what it is known to open
	ver    string // its version, from its User-Agent ("" not given)
}

func withApp(r *http.Request, a *subApp, strict bool) *http.Request {
	ver := ""
	if len(a.UA) > 0 {
		ver = uaVersion(strings.ToLower(r.UserAgent()), a.UA...)
	}
	return r.WithContext(context.WithValue(r.Context(), appKey{}, &appFor{app: a, strict: strict, ver: ver}))
}

func appOf(r *http.Request) *appFor {
	if r == nil {
		return nil
	}
	f, _ := r.Context().Value(appKey{}).(*appFor)
	return f
}

// appLeavesOut reports whether the app a subscription request is for gets no
// config of kind k: on its own address everything it is not known to open,
// and on the plain address only what it would refuse the whole profile over.
func appLeavesOut(r *http.Request, k string) bool {
	f := appOf(r)
	if f == nil {
		return false
	}
	v, known := f.app.Kinds[k]
	if slices.Contains(f.app.Breaks, k) && (!known || v == "n" || v != "y" && compareVersions(f.ver, v) < 0) {
		return true
	}
	return f.strict && (!known || v == "n")
}

// readsSealed reports whether the app that asks is known to open the CDN line
// the CDN cannot read (VLESS Encryption): on its own address by the table
// above, on the plain one by the name it gives itself. Any other app gets only
// the ordinary line, which stands beside it.
func readsSealed(r *http.Request) bool {
	if f := appOf(r); f != nil {
		v := f.app.Kinds["vlessenc"]
		return v == "y" || v != "" && v != "n" && compareVersions(f.ver, v) >= 0
	}
	return r != nil && containsAny(strings.ToLower(r.UserAgent()), "dunvex/", "v2rayng/", "v2rayn/", "happ/")
}

// readsNested reports whether the app that asks for the Xray JSON is one whose
// Xray needs the older form of an outbound (protocol.XrayNested). No form is
// read by every Xray. Only v2rayNG and v2rayN say a version so old; any other
// app gets the form that Xray has read since October 2025.
func readsNested(r *http.Request) bool {
	ua := strings.ToLower(r.UserAgent())
	for app, first := range map[string]string{"v2rayng/": "1.10.24", "v2rayn/": "7.15.4"} {
		if v := uaVersion(ua, app); v != "" && compareVersions(v, first) < 0 {
			return true
		}
	}
	return false
}

// isSealed reports whether a config is one that only those apps get.
func isSealed(it profileItem) bool {
	return it.p.ID == protocol.SealedCDN || it.via == "emergency" && it.in.Str("encryption") != ""
}

// appSkips tells which of the user's configs a request leaves out: what its
// app does not open (appLeavesOut, readsSealed).
func (s *Server) appSkips(r *http.Request) func(c ConfigEntry) bool {
	skip := map[int64]bool{}
	sealed := readsSealed(r)
	if ins, err := s.St.Inbounds(); err == nil {
		for _, in := range ins {
			skip[in.ID] = in.Preset == protocol.SealedCDN && !sealed || appLeavesOut(r, configKind(protocol.Get(in.Preset), in))
		}
	}
	return func(c ConfigEntry) bool {
		if c.Via == "emergency" { // a relay's own, no inbound here
			return c.Content == "" && c.Preset == "vless-ws-tls" && !sealed
		}
		return skip[c.InboundID]
	}
}

// isHiddify reports whether a lower-cased User-Agent is the Hiddify app's.
// It says "HiddifyNext/5.9.15 (macos) like ClashMeta v2ray sing-box", but a
// Clash profile is the one it reads worst: its core turns one into sing-box
// with clash2singbox, which knows no SSH or Mieru and then refuses the whole
// profile. The plain list goes through its own ray2sing, which reads every
// kind of link Dunvex gives (MASQUE as the wrong thing: subApps) and skips a
// line it cannot read.
func isHiddify(ua string) bool { return strings.Contains(ua, "hiddify") }

// isBrowser reports whether a request comes from a browser (the user page).
func isBrowser(r *http.Request, ua string) bool {
	return strings.Contains(r.Header.Get("Accept"), "text/html") && strings.Contains(ua, "mozilla")
}

// ---------------------------------------------------------------- user page

// pageApp is an app on the user page.
type pageApp struct {
	ID, Name, Mark string
	Style          template.CSS // its tile's colour and its place in each system's list
	Systems        string       // the systems it is offered on ("ios android")
	Feat           string       // the systems it is the one suggested first on
	Paid           bool
	Add            string // the one-tap link to its own address ("" none)
	Manual         bool   // no one-tap link, but worth adding: its own address is pasted in by hand
	Sub            string // its own address
	Get            []pageGet
	Opens, Of      int
	Cover          string     // "Opens 3 of your 4 protocols"
	Cells          []bool     // the coverage meter
	Kinds          []pageKind // the visitor's own kinds, with its answer
	Reads          []string   // every kind it opens
	Not, Unsure    []string   // every kind it does not open, or is not confirmed to
	Note           string
	Form           *pageForm // a second form of it (v2rayNG's Xray JSON)
}

// pageGet is where an app is installed from on a system: Label names the
// place on its button ("App Store"), From says it in the guide ("Free, from
// the App Store").
type pageGet struct{ OS, URL, Label, From string }

// getFrom is an install link with where it goes.
func getFrom(os, link string, paid bool, l pageLang) pageGet {
	g := pageGet{OS: os, URL: link, Label: l.t("appSite")}
	in := l.t("appSiteIn")
	if u, err := url.Parse(link); err == nil {
		switch strings.TrimPrefix(u.Hostname(), "www.") {
		case "apps.apple.com":
			g.Label, in = "App Store", "App Store"
			if l.isEn() {
				in = "the App Store"
			}
		case "play.google.com":
			g.Label, in = "Google Play", "Google Play"
		case "github.com":
			g.Label, in = "GitHub", "GitHub"
		case "f-droid.org":
			g.Label, in = "F-Droid", "F-Droid"
		}
	}
	key := "getFree"
	if paid {
		key = "getPaid"
	}
	g.From = strings.Replace(l.t(key), "{s}", in, 1)
	return g
}

// verNum is a version in the page's digits, its dots kept (l.num would make
// them decimal separators).
func (l pageLang) verNum(v string) string {
	if !l.fa() {
		return l.info().Digits(v)
	}
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return '۰' + (r - '0')
		}
		return r
	}, v)
}

type pageKind struct{ Label, State, Word string } // State: y | n | q

type pageForm struct{ Name, Add string }

// userKinds are the kinds of the configs u may use, each once, in the order of
// the inbounds.
func (s *Server) userKinds(u *store.User) []string {
	inbounds, _ := s.St.Inbounds()
	restricted, nodes := s.restricted(u), s.nodeMap()
	seen := map[string]bool{}
	var out []string
	for _, in := range inbounds {
		if !in.Enabled || !u.AllowsIn(in) || protocol.Held(in) {
			continue
		}
		p := protocol.Get(in.Preset)
		if p == nil || skipFor(restricted, p) || in.NodeID != 0 && nodes[in.NodeID] == nil {
			continue
		}
		if k := configKind(p, in); !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	return out
}

// pageApps are the apps on the user page, with what each opens of kinds (the
// visitor's own), and the one suggested first on each system.
func pageApps(sub, title string, kinds []string, l pageLang) ([]pageApp, map[string]string) {
	label := func(k string) string {
		if _, ok := kindLabel[k]; ok {
			return l.from("kind", kindLabel, k)
		}
		return k
	}
	word := map[string]string{"y": l.t("kindY"), "n": l.t("kindN"), "q": l.t("kindQ")}
	var out []pageApp
	opened := map[string]int{}
	for _, a := range subApps {
		if a.Of != "" {
			continue
		}
		own := sub + "/app/" + a.ID
		pa := pageApp{ID: a.ID, Name: a.Name, Mark: a.Mark, Paid: a.Paid, Sub: own}
		for _, k := range kinds {
			st, _ := a.opens(k)
			if ownAppKind[k] {
				// a protocol with an app of its own is not counted against this
				// one; its card names it only as a bonus, when it opens it
				if st == "y" {
					pa.Kinds = append(pa.Kinds, pageKind{Label: label(k), State: st, Word: word[st]})
				}
				continue
			}
			pa.Of++
			if st == "y" {
				pa.Opens++
			}
			pa.Kinds = append(pa.Kinds, pageKind{Label: label(k), State: st, Word: word[st]})
		}
		opened[a.ID] = pa.Opens
		// its place in each system's list: the more of the visitor's protocols
		// it opens the higher, then as appOrder has it (999: not offered there)
		var sys []string
		style := "--t:" + a.Tint
		for _, os := range pageSystems {
			at := slices.Index(appOrder[os], a.ID)
			if at < 0 {
				at = 999
			} else {
				sys = append(sys, os)
				at += (pa.Of - pa.Opens) * 100
			}
			style += ";--o-" + os + ":" + strconv.Itoa(at)
			if g := a.Get[os]; g != "" {
				pa.Get = append(pa.Get, getFrom(os, g, a.Paid, l))
			}
		}
		pa.Style, pa.Systems = template.CSS(style), strings.Join(sys, " ")
		for _, k := range configKinds {
			st, since := a.opens(k)
			switch {
			case st == "y" && since != "":
				pa.Reads = append(pa.Reads, label(k)+" ("+l.t("fromVer")+" "+l.verNum(since)+")")
			case st == "y":
				pa.Reads = append(pa.Reads, label(k))
			case ownKind[k]:
				// Telegram, SlipNet, AmneziaWG and OpenVPN have their own apps
			case st == "n":
				pa.Not = append(pa.Not, label(k))
			default:
				pa.Unsure = append(pa.Unsure, label(k))
			}
		}
		if pa.Of == 0 || pa.Opens > 0 { // an app that opens none of them gets no button
			if a.Scheme != nil {
				pa.Add = a.Scheme(own, title)
			} else {
				pa.Manual = true
			}
		}
		switch {
		case pa.Of == 0:
		case pa.Opens == pa.Of:
			pa.Cover = l.t("coverAll")
		case pa.Opens == 0:
			pa.Cover = l.t("coverNone")
		default:
			pa.Cover = strings.NewReplacer("{n}", l.num(pa.Opens), "{m}", l.num(pa.Of)).Replace(l.t("coverSome"))
		}
		if pa.Of > 0 {
			pa.Cells = make([]bool, pa.Of)
			for i := range pa.Opens {
				pa.Cells[i] = true
			}
		}
		pa.Note = l.pick("app", a.ID+".note", a.Note[0], a.Note[1])
		for _, f := range subApps {
			if f.Of == a.ID && f.Scheme != nil && pa.Add != "" {
				pa.Form = &pageForm{Name: l.pick("app", f.ID+".form", f.Form[0], f.Form[1]), Add: f.Scheme(sub+"/app/"+f.ID, title)}
			}
		}
		out = append(out, pa)
	}
	feat := map[string]string{}
	for _, os := range pageSystems {
		feat[os] = featuredApp(os, opened)
	}
	for i := range out {
		var on []string
		for _, os := range pageSystems {
			if feat[os] == out[i].ID {
				on = append(on, os)
			}
		}
		out[i].Feat = strings.Join(on, " ")
	}
	return out, feat
}

// pageOS guesses the visitor's system from the User-Agent, so the page opens
// on it (its script checks again: an iPad says it is a Mac).
func pageOS(r *http.Request) string {
	ua := strings.ToLower(r.UserAgent())
	switch {
	case strings.Contains(ua, "iphone") || strings.Contains(ua, "ipad") || strings.Contains(ua, "ipod"):
		return "ios"
	case strings.Contains(ua, "android"):
		return "android"
	}
	return "desk"
}

// pageGuide is the app the connect guide walks through on a system, and where
// it is installed from there.
type pageGuide struct {
	App pageApp
	Get pageGet
}

func guideFor(apps []pageApp, feat map[string]string, os string) pageGuide {
	var g pageGuide
	for _, a := range apps {
		if a.ID != feat[os] {
			continue
		}
		g.App = a
		for _, x := range a.Get {
			if x.OS == os {
				g.Get = x
			}
		}
	}
	return g
}

// featuredApp is the app suggested first on a system: the free one that
// opens most of the visitor's protocols (the first in appOrder among equals),
// else a paid one that opens any. Hiddify only when no other opens anything,
// so the page does not read as an advertisement for it.
func featuredApp(os string, opened map[string]int) string {
	order := appOrder[os]
	pick := func(ok func(*subApp) bool) string {
		best := ""
		for _, id := range order {
			if a := appByID[id]; ok(a) && (best == "" || opened[id] > opened[best]) {
				best = id
			}
		}
		return best
	}
	free := pick(func(a *subApp) bool { return a.ID != "hiddify" && !a.Paid })
	if opened[free] > 0 {
		return free
	}
	if paid := pick(func(a *subApp) bool { return a.ID != "hiddify" && a.Paid }); opened[paid] > 0 {
		return paid
	}
	if opened["hiddify"] > 0 && slices.Contains(order, "hiddify") {
		return "hiddify"
	}
	return free
}

// ownApp is the app a kind of config needs of its own.
type ownApp struct {
	Kind, Name, Mark, Tint string
	Get                    map[string]string
}

var ownApps = []ownApp{
	{Kind: "mtproto", Name: "Telegram", Mark: "Tg", Tint: "#2aa3e0",
		Get: map[string]string{"ios": "https://telegram.org/apps", "android": "https://telegram.org/apps", "desk": "https://telegram.org/apps"}},
	{Kind: "tt", Name: "TrustTunnel", Mark: "TT", Tint: "#5fae4f",
		Get: map[string]string{"ios": "https://apps.apple.com/app/id6755807890",
			"android": "https://github.com/TrustTunnel/TrustTunnel", "desk": "https://github.com/TrustTunnel/TrustTunnel"}},
	{Kind: "awg", Name: "AmneziaWG", Mark: "Am", Tint: "#e59a2f",
		Get: map[string]string{"ios": "https://apps.apple.com/app/id6478942365",
			"android": "https://play.google.com/store/apps/details?id=org.amnezia.awg",
			"desk":    "https://docs.amnezia.org/documentation/alternative-clients"}},
	{Kind: "ovpn", Name: "OpenVPN Connect", Mark: "OV", Tint: "#ea7e20",
		Get: map[string]string{"ios": "https://apps.apple.com/app/id590379981",
			"android": "https://play.google.com/store/apps/details?id=net.openvpn.openvpn",
			"desk":    "https://openvpn.net/client/"}},
	{Kind: "dnstunnel", Name: "SlipNet", Mark: "SN", Tint: "#8a94a3",
		Get: map[string]string{"android": "https://github.com/anonvector/SlipNet/releases/latest"}},
}

// ownAppKind: the kinds that have an app of their own in ownApps.
var ownAppKind = func() map[string]bool {
	m := map[string]bool{}
	for _, o := range ownApps {
		m[o.Kind] = true
	}
	return m
}()

// pageOwn is an app of its own on the user page, for a kind the visitor has.
type pageOwn struct {
	Kind, Name, Mark string
	Style            template.CSS
	For              string // the kind it is for
	Get              []pageGet
	Systems          string // the systems it has a download for
	Act, ActURL      string // its one step: open in Telegram, add to TrustTunnel, download the file
	Line             int    // else the line card that holds the config (-1: none)
	Note             string
}

// pageOwnApps are the apps of their own the visitor's kinds need, each with
// its one step from the first of the visitor's lines of that kind.
func (s *Server) pageOwnApps(sub string, kinds []string, entries []ConfigEntry, l pageLang) []pageOwn {
	byInbound := map[int64]string{}
	if ins, err := s.St.Inbounds(); err == nil {
		for _, in := range ins {
			byInbound[in.ID] = configKind(protocol.Get(in.Preset), in)
		}
	}
	var out []pageOwn
	for _, o := range ownApps {
		if !slices.Contains(kinds, o.Kind) {
			continue
		}
		po := pageOwn{Kind: o.Kind, Name: o.Name, Mark: o.Mark, Style: template.CSS("--t:" + o.Tint), For: l.from("kind", kindLabel, o.Kind), Line: -1,
			Note: l.t("own_" + o.Kind)}
		var sys []string
		for _, os := range pageSystems {
			if g := o.Get[os]; g != "" {
				po.Get = append(po.Get, getFrom(os, g, false, l))
				sys = append(sys, os)
			}
		}
		po.Systems = strings.Join(sys, " ")
		for i, c := range entries {
			if byInbound[c.InboundID] != o.Kind {
				continue
			}
			switch o.Kind {
			case "mtproto":
				po.Act, po.ActURL = l.t("ownOpenTg"), c.Link
			case "tt":
				po.Act, po.ActURL = l.t("ownAddTT"), c.Link
			case "awg", "ovpn":
				po.ActURL = sub + "/conf?i=" + strconv.FormatInt(c.InboundID, 10)
				if c.RelayID != 0 {
					po.ActURL += "&r=" + strconv.FormatInt(c.RelayID, 10)
				}
				po.Act = strings.Replace(l.t("ownFile"), "{f}", path.Ext(c.File), 1)
			default:
				po.Line = i
			}
			break
		}
		out = append(out, po)
	}
	return out
}
