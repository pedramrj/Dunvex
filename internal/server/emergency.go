package server

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/pedramrj/dunvex/internal/i18n"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/regions"
	"github.com/pedramrj/dunvex/internal/store"
)

// The emergency pack is one offline HTML file a user saves before an
// internet shutdown: the routes that can outlast one (DNS tunnels, the ping
// tunnel, copies through relays, the CDN and Cloudflare's tunnel, lines that
// first connect to another network), the two lines that did best on their
// network this week, what to install and import on each device while that is
// still possible, how to reach Psiphon and Tor, which do not depend on the
// subscription, and answers to what people ask in a shutdown.
//
// It is made to be opened later with no network at all. Everything is in the
// file: the panel's own fonts and the plate's metal ride inside it as data,
// and a Content-Security-Policy inside it forbids every request. It reads
// fine without JavaScript (the Files app on iOS shows HTML in a viewer that
// runs none); the copy buttons are its only script. The server sends it as a
// download that no cache keeps, and only to a user whose subscription is
// live. The profiles in it are static: nothing in the file updates itself or
// probes the lines.

// emergencySetting turns the pack on or off: on unless set to "false".
const emergencySetting = "sub_emergency"

func (s *Server) emergencyOn() bool { return s.St.GetSetting(emergencySetting, "true") != "false" }

// packOrder is the pack's sections, in the order to try them: the fast lines
// while they last, then the slow routes that outlast them, and last the
// emergency configs, which answer only once a relay wakes them in a shutdown.
var packOrder = []string{"", "relay", "cdn", "cf", "via", "dns", "ping", "sos"}

// packCaps is the most lines of each kind the pack carries, best for the
// user's network first: a second and a third try, in a file that stays small.
var packCaps = map[string]int{"": 2, "relay": 4, "cdn": 4, "cf": 3, "via": 5, "dns": 6, "ping": 2, "sos": 8}

// packSpeed is how fast each kind of route is, as five cells.
var packSpeed = map[string]int{"day": 5, "relay": 4, "cdn": 4, "cf": 4, "via": 3, "dns": 2, "ping": 1, "sos": 3}

// packNets are the entry networks (entries.go) the pack carries lines of, in
// their order within a group, and how many lines of each: two through the
// tunnel, then one through the Worker; one line per network that comes first
// (of the protocols Hiddify opens, the best for the user's network).
var packNets = []string{entryTunnel, entryWorker, entryWARP, entryMASQUE, entryPsiphon, entryLocal, entryCustom}

var packNetCaps = map[string]int{entryTunnel: 2, entryWorker: 1, entryWARP: 1, entryMASQUE: 1, entryPsiphon: 1, entryLocal: 1, entryCustom: 1}

// packKind is the shutdown route a config is: a relay's emergency config, a
// DNS tunnel (XDNS, dnstt, Slipstream, VayDNS), the ping tunnel, a copy
// through a relay, through the CDN or through Cloudflare's tunnel or Worker
// ("cf"), a line that first connects to another network ("via", which only
// Hiddify opens), "" for an everyday line, or "skip" for one the pack
// leaves out.
func packKind(c ConfigEntry, p *protocol.Preset) string {
	switch {
	case c.Via == "emergency":
		return "sos" // its own group, whatever its protocol
	case protocol.DNSRouted(p):
		return "dns"
	case protocol.IsXICMP(p):
		return "ping"
	case c.RelayID != 0:
		return "relay"
	case strings.HasPrefix(c.Via, entryVia):
		switch strings.TrimPrefix(c.Via, entryVia) {
		case entryTunnel, entryWorker:
			if strings.Contains(c.Link, ".trycloudflare.com") {
				return "skip" // a quick tunnel's name changes when the server restarts
			}
			return "cf"
		case entryTor:
			return "skip" // Hiddify's Tor has no bridges; part 4 covers Tor with one
		}
		return "via" // WARP, WARP MASQUE, Psiphon, a local port, a pasted link: Hiddify only
	case c.Via != "" && c.Via != "name" && c.Via != "domain":
		return "cdn" // a CDN name or a clean address (not another name of the server itself)
	}
	return ""
}

// packLink is a link the pack shows: an app's download page, a tool's site.
type packLink struct{ Label, URL string }

// packApp is an app to install now, with what it is for.
type packApp struct {
	Name  string
	For   template.HTML
	Links []packLink
}

// packDevice is what to install on one kind of device.
type packDevice struct {
	Name, Icon template.HTML
	Apps       []packApp
	Note       template.HTML
}

// packLine is one line of the pack.
type packLine struct {
	ID, Num, Name, Proto string        // its copy field's id, its place in its group, its name and protocol
	Apps                 template.HTML // the apps that take it, and how
	Note                 string        // the details an app without links needs typed in
	Link                 string        // the link, or a file config's whole text
	File                 string        // a file config's name (.conf, .ovpn)
	Download             template.URL  // that file as a data: address, which its link saves
	QR                   template.HTML
	Why                  string        // how it did on the user's network this week
	Read                 template.HTML // who else can read what passes on it, "" nobody

	link   bool   // a link the VPN apps import: its Apps are known once they are chosen (packDevices)
	kind   string // its kind as the apps tell them apart (apps.go), "" when not known
	ssh    bool   // an SSH link, whose details other SSH apps take typed in
	masque bool   // a MASQUE link: the app may still be a pre-release, and v2rayN takes it typed in
	unsure bool   // its app does not check that the server is the right one
	net    string // the entry network of a "cf" or "via" line
}

// packGroup is one kind of route and its lines.
type packGroup struct {
	ID, Num, Count   string // its anchor, its place in the order to try, how many lines
	Title, Tag, Desc template.HTML
	Seal             template.HTML // what 🔒 on its lines means, "" when none has it
	Warn             bool
	Lines            []packLine
}

// packRung is one kind of route as the cover and the order to try show it,
// whether or not the pack carries lines of it.
type packRung struct {
	ID, Num, Count           string // the anchor of its lines, its place in the order, how many ("" for none)
	Short, Name, When, Speed template.HTML
	Cells                    []bool // its speed as five cells
}

// packRow is a titled paragraph: a way to import, a rule, a question.
type packRow struct{ Icon, Title, Text template.HTML }

// packPart is one part of the pack, as its contents list it.
type packPart struct {
	ID, Num     string
	Title, Desc template.HTML
}

// packNeeds is which apps of their own the pack's lines need, and the kinds
// of its links, for which the VPN apps are chosen (packDevices).
type packNeeds struct {
	kinds []string // the kinds of the links (apps.go), each once
	slip  bool     // slipnet:// profiles (dnstt, Slipstream, VayDNS, SSH)
	open  bool     // an open DNS tunnel, typed into DNSTT.XYZ by hand
	conf  bool     // AmneziaWG .conf files
	ovpn  bool     // OpenVPN .ovpn files

	via    bool   // lines that first connect to another network: Hiddify only
	warm   bool   // a WARP or Psiphon line, which Hiddify must connect once beforehand
	subs   bool   // a WARP or local line: Clash, sing-box and Xray get those only through the subscription
	other  bool   // a "via" line other than the local one
	sealed bool   // an emergency line the relay cannot read
	local  int    // the port of the app a local line goes through (0: none)
	label  string // that line's name for the app
	left   bool   // a quick tunnel's or Tor's line was left out
}

//go:embed emergency.html
var packHTML string

//go:embed emergency.css
var packStyle string

// packCSS is the pack's style without its comments, which the file need not
// carry.
var packCSS = regexp.MustCompile(`(?s)/\*.*?\*/\n?`).ReplaceAllString(packStyle, "")

//go:embed emergency.js
var packJS string

var packTmpl = template.Must(template.New("pack").Parse(packHTML))

// packScript is the hash of the pack's one script.
var packScript = cspHash(packJS)

// packPolicy lets the file run its own style and script, and take fonts and
// pictures only from inside itself: no request leaves it, whatever is in it.
func packPolicy(css string) string {
	return "default-src 'none'; style-src '" + cspHash(css) + "'; script-src '" + packScript +
		"'; font-src data:; img-src data:; base-uri 'none'; form-action 'none'"
}

func cspHash(s string) string {
	h := sha256.Sum256([]byte(s))
	return "sha256-" + base64.StdEncoding.EncodeToString(h[:])
}

// packFace is the head of the pack's style: the owner's accent, the panel's
// own fonts for l and the plate's metal, inside the file as data. emblem and
// metal say whether the logo and the metal are there: without the built
// panel (in tests) the pack keeps the system's fonts and a plain plate.
func (s *Server) packFace(l pageLang) (css string, emblem, metal bool) {
	var b strings.Builder
	read := func(name string) string {
		if s.UI == nil {
			return ""
		}
		f, err := fs.ReadFile(s.UI, name)
		if err != nil {
			return ""
		}
		return base64.StdEncoding.EncodeToString(f)
	}
	font := func(family, prefix string) {
		if s.UI == nil {
			return
		}
		entries, _ := fs.ReadDir(s.UI, "assets")
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), prefix) && strings.HasSuffix(e.Name(), ".woff2") {
				if d := read("assets/" + e.Name()); d != "" {
					fmt.Fprintf(&b, `@font-face{font-family:"%s";src:url(data:font/woff2;base64,%s) format("woff2");font-weight:100 900;font-display:swap}`, family, d)
				}
				return
			}
		}
	}
	// Persian text in Vazirmatn, titles and figures in Estedad; English in
	// Geist. Links and file configs keep the system's monospace.
	switch l.info().Script {
	case "Arab": // Persian, Arabic and Urdu
		font("DVX Vazirmatn", "Vazirmatn-Variable")
		font("DVX Estedad", "Estedad-Variable")
	case "Latn", "Cyrl":
		font("DVX Geist", "Geist-Variable")
	} // Chinese and Burmese: the device's own fonts
	fmt.Fprintf(&b, ":root{--acc:%s", accentOr(s.St.GetSetting("sub_accent", "")))
	if d := read("brand/dunvex-emblem.webp"); d != "" {
		emblem = true
		fmt.Fprintf(&b, ";--emblem:url(data:image/webp;base64,%s)", d)
	}
	if brushed, bevel := read("brand/plate-brushed.jpg"), read("brand/plate-bevel.png"); brushed != "" && bevel != "" {
		metal = true
		fmt.Fprintf(&b, ";--brushed:url(data:image/jpeg;base64,%s);--bevel:url(data:image/png;base64,%s)", brushed, bevel)
	}
	b.WriteString("}\n")
	return b.String(), emblem, metal
}

// packNameRe is what a file name keeps of the panel's title.
var packNameRe = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// packFileName is the pack's file name: the panel's title (in Latin letters)
// and the day it was made.
func packFileName(title string, now time.Time) string {
	t := strings.Trim(packNameRe.ReplaceAllString(title, "-"), "-.")
	if len(t) > 40 {
		t = strings.Trim(t[:40], "-.")
	}
	if t == "" {
		return "emergency-pack-" + now.Format("2006-01-02") + ".html"
	}
	return t + "-emergency-" + now.Format("2006-01-02") + ".html"
}

// emergencyPage sends u's pack as a download, in the language asked for
// (?lang=, else the page's), and never kept by a cache. A user whose data or
// time has run out, or who is disabled, gets none.
func (s *Server) emergencyPage(w http.ResponseWriter, r *http.Request, u *store.User) {
	if !s.emergencyOn() {
		http.NotFound(w, r)
		return
	}
	// no cookie is set: the download changes nothing on the page
	l := s.withZone(pageLang{c: s.userLang(u, r.Header.Get("Accept-Language"))}, u)
	if q := i18n.Normalize(r.URL.Query().Get("lang")); q != "" {
		l.c = q
	} else if c, err := r.Cookie(pageLangCookie); err == nil {
		if v := i18n.Normalize(c.Value); v != "" {
			l.c = v
		}
	}
	now := time.Now()
	if reason := pageReason(u, now.Unix(), l); reason != "" {
		http.Error(w, reason, http.StatusForbidden)
		return
	}
	page, err := s.renderPack(r, u, l, now)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+packFileName(s.St.GetSetting("sub_title", "Dunvex"), now)+`"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Vary", "Accept-Encoding")
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		w.Header().Set("Content-Encoding", "gzip")
		zw := gzip.NewWriter(w)
		zw.Write(page)
		zw.Close()
		return
	}
	w.Write(page)
}

// EmergencyPack is u's pack for the Telegram bot, in the language lang (a
// code of i18n.All; "" for u's own): its file name and the file. ok is false
// when the pack is off or u's subscription is not live.
func (s *Server) EmergencyPack(u *store.User, lang string) (name string, page []byte, ok bool) {
	now := time.Now()
	if u == nil || !s.emergencyOn() || blockedReason(u, now.Unix()) != "" {
		return "", nil, false
	}
	l := s.withZone(pageLang{c: i18n.Normalize(lang)}, u)
	if l.c == "" {
		l.c = s.userLang(u, "")
	}
	page, err := s.renderPack(nil, u, l, now)
	if err != nil {
		return "", nil, false
	}
	return packFileName(s.St.GetSetting("sub_title", "Dunvex"), now), page, true
}

// renderPack draws u's pack in l. r is the visit it is for, or nil (the bot):
// the lines are then ranked by the network of the user's newest device.
func (s *Server) renderPack(r *http.Request, u *store.User, l pageLang, now time.Time) ([]byte, error) {
	region, _ := s.userRegion(r, u)
	T := packTextsFor(l, region)
	ranks, why := s.rankReasons(r, u, l)
	nets := s.entryNets()
	byKind := map[string][]packLine{}
	taken := map[string]int{} // the lines of each entry network
	var need packNeeds
	inbounds := map[int64]*store.Inbound{}
	if ins, err := s.St.Inbounds(); err == nil {
		for _, in := range ins {
			inbounds[in.ID] = in
		}
	}
	n := 0
	for _, c := range s.orderedConfigs(r, u) {
		p := protocol.Get(c.Preset)
		if p == nil {
			continue
		}
		kind := packKind(c, p)
		if kind == "skip" {
			need.left = true
			continue
		}
		if kind == "" && (strings.HasPrefix(c.Link, "tg://") || strings.HasPrefix(c.Link, "slipnet://")) {
			continue // an everyday line is one a VPN app imports
		}
		net := ""
		if kind == "cf" || kind == "via" {
			net = strings.TrimPrefix(c.Via, entryVia)
			if kind == "via" {
				k := ""
				if in := inbounds[c.InboundID]; in != nil {
					k = configKind(p, in)
				}
				if !hiddifyChains(k, net) {
					continue // a protocol Hiddify cannot chain from the version the pack gives: the network's next one takes its place
				}
			}
			if taken[net] >= packNetCaps[net] {
				continue // the network's best protocols are in already
			}
		}
		if len(byKind[kind]) >= packCaps[kind] {
			continue
		}
		if net != "" {
			taken[net]++
		}
		ln := packLine{ID: fmt.Sprintf("l%d", n), Num: l.num(len(byKind[kind]) + 1), Name: c.Name, Proto: p.Name, Link: c.Link, Note: c.Note, net: net}
		if strings.Contains(c.Name, p.Name) {
			ln.Proto = "" // the name says it already
		}
		n++
		qr := func() {
			if svg := QRSVG(c.Link); strings.Contains(svg, "<path") { // none for a link too long for a code
				ln.QR = template.HTML(svg)
			}
		}
		switch {
		case kind == "via": // a chain only Hiddify opens: no link the other apps import, whatever its protocol
			need.via = true
			switch net {
			case entryWARP, entryMASQUE:
				need.warm, need.subs, need.other = true, true, true
			case entryPsiphon:
				need.warm, need.other = true, true
			case entryLocal:
				need.subs = true
				need.local, need.label = nets[net].Port, entryTitle(net, nets[net])
			default:
				need.other = true
			}
			ln.Apps = packVia(l, T, net, nets[net])
			qr()
		case c.File != "":
			ln.File = c.File
			mime := "text/plain"
			if strings.HasSuffix(c.File, ".ovpn") {
				mime, need.ovpn = "application/x-openvpn-profile", true
				ln.Apps = packEsc(l.t("ovpnHint"))
			} else {
				need.conf = true
				ln.Apps = T["aConf"]
				ln.QR = template.HTML(c.QR)
			}
			ln.Download = template.URL("data:" + mime + ";base64," + base64.StdEncoding.EncodeToString([]byte(c.Link)))
		case strings.HasPrefix(c.Link, "slipnet://"):
			need.slip = true
			ln.Apps = packEsc(l.t("slipHint"))
			if c.Note != "" && protocol.IsDNSTunnel(p) {
				need.open = true
				ln.Apps += packEsc(l.t("slipByHand"))
			}
			qr()
		case strings.HasPrefix(c.Link, "tg://"):
			ln.Apps = T["aTg"]
			qr()
		default: // a link the VPN apps import, XDNS and the ping tunnel too
			ln.link, ln.ssh = true, strings.HasPrefix(c.Link, "ssh://") && c.Note != ""
			ln.masque = strings.HasPrefix(c.Link, "masque://")
			if in := inbounds[c.InboundID]; in != nil {
				ln.kind = configKind(p, in)
			} else if kind == "sos" {
				if ln.kind = configKind(p, &store.Inbound{Preset: c.Preset}); c.Content == "" { // a relay's own inbound, never stored
					ln.kind = "vlessenc"
				}
			}
			if ln.kind != "" && !slices.Contains(need.kinds, ln.kind) {
				need.kinds = append(need.kinds, ln.kind)
			}
			qr()
		}
		if rk, ok := ranks[pathKey{c.InboundID, c.RelayID}]; ok && net == "" { // an entry copy's rank is its protocol's straight line
			ln.Why = why(rk)
		}
		switch c.Content {
		case "relay":
			ln.Read = T["aRelayReads"]
		case protocol.ReadByAll:
			ln.Read = T["aOpenReads"]
		case protocol.ReadByPoser:
			ln.Read, ln.unsure = T["aAppReads"], true
		}
		need.sealed = need.sealed || kind == "sos" && c.Content == ""
		byKind[kind] = append(byKind[kind], ln)
	}
	// the lines of the tunnel, the Worker and the other networks go by
	// network, each network's best protocol first
	for _, kind := range []string{"cf", "via"} {
		lines := byKind[kind]
		slices.SortStableFunc(lines, func(a, b packLine) int {
			return slices.Index(packNets, a.net) - slices.Index(packNets, b.net)
		})
		for i := range lines {
			lines[i].Num = l.num(i + 1)
		}
	}

	// a tunnel whose app checks the server comes before one whose app does not
	slices.SortStableFunc(byKind["dns"], func(a, b packLine) int {
		if a.unsure == b.unsure {
			return 0
		} else if a.unsure {
			return 1
		}
		return -1
	})
	for i := range byKind["dns"] {
		byKind["dns"][i].Num = l.num(i + 1)
	}

	// the apps to install, and on each link the ones of them that open it
	devices, openIn := packDevices(need, T, l)
	for _, lines := range byKind {
		for i := range lines {
			if lines[i].link {
				lines[i].Apps = packLineApps(lines[i], openIn, T, l)
			}
		}
	}

	// every kind of route has its rung in the order to try, and a group of
	// lines when the pack carries some
	var groups []packGroup
	var rungs []packRung
	survival := 0
	for i, kind := range packOrder {
		k := kind
		if k == "" {
			k = "day"
		}
		lines := byKind[kind]
		rung := packRung{ID: "g-" + k, Num: l.num(i + 1), Short: T["k_"+k], Name: T["g_"+k], When: T["w_"+k], Speed: T["sp_"+k], Cells: make([]bool, 5)}
		for c := 0; c < packSpeed[k]; c++ {
			rung.Cells[c] = true
		}
		if len(lines) > 0 {
			rung.Count = packCount(l, len(lines))
		}
		rungs = append(rungs, rung)
		if len(lines) == 0 {
			continue
		}
		if kind != "" {
			survival += len(lines)
		}
		g := packGroup{ID: rung.ID, Num: rung.Num, Count: rung.Count, Title: T["g_"+k], Tag: T["sp_"+k], Desc: T["d_"+k], Lines: lines}
		switch kind {
		case "":
			g.Tag, g.Warn = T["t_day"], true
			if len(ranks) == 0 {
				g.Desc = T["d_day0"] // nothing is known about their network yet
			}
		case "via":
			g.Tag, g.Warn = T["t_via"], true
		case "sos":
			if need.sealed {
				g.Seal = T["d_sosSeal"]
			}
		case "cf":
			if region != nil && region.Code == "IR" {
				g.Desc += " " + T["d_cfIR"]
			}
		}
		groups = append(groups, g)
	}
	rule2 := "rule2" // where to go when no site abroad opens
	if len(byKind["sos"]) > 0 {
		rule2 = "rule2sos"
	}
	state := T["stNone"]
	if survival > 0 {
		state = packEsc(packCount(l, survival)) + " " + T["forShutdown"]
	}

	ends := T["noEnd"]
	if u.ExpireAt > 0 {
		ends = packEsc(l.date(time.Unix(u.ExpireAt, 0)))
	}
	left := T["unlimited"]
	if u.DataLimit > 0 {
		x := u.DataLimit - u.Used()
		if x < 0 {
			x = 0
		}
		left = packEsc(l.bytes(x))
	}

	nums := map[string]string{}
	var parts []packPart
	for i, p := range [][3]string{{"prep", "prepTitle", "prepToc"}, {"during", "useTitle", "useToc"}, {"lines", "routesTitle", "routesToc"},
		{"tools", "toolsTitle", "toolsToc"}, {"faq", "faqTitle", "faqToc"}, {"privacy", "privTitle", "privToc"}} {
		nums[p[0]] = l.num(i + 1)
		parts = append(parts, packPart{ID: p[0], Num: nums[p[0]], Title: T[p[1]], Desc: T[p[2]]})
	}
	imports := []packRow{{packIcons["link"], T["imLinkT"], T["imLink"]}, {packIcons["qr"], T["imQRT"], T["imQR"]}}
	if need.conf || need.ovpn {
		imports = append(imports, packRow{packIcons["file"], T["imFileT"], T["imFile"]})
	}
	rows := func(keys ...string) []packRow { // title and text, in pairs
		var out []packRow
		for i := 0; i+1 < len(keys); i += 2 {
			out = append(out, packRow{Title: T[keys[i]], Text: T[keys[i+1]]})
		}
		return out
	}

	// what to do now for the lines that first connect to another network
	steps := []template.HTML{T["step1"], T["step2"]}
	if need.local != 0 {
		steps = append(steps, packFill(T["readyLocal"], l, "", 0, need.label))
	}
	if need.warm {
		steps = append(steps, T["readyVia"])
	}
	if need.subs {
		steps = append(steps, T["readySub"])
	}
	steps = append(steps, T["step3"], T["step4"])

	// on iPhone: a local port opens in no app, the other networks' lines may
	a6 := T["a6"]
	if need.local != 0 {
		a6 += " " + packFill(T["a6local"], l, "", 0, need.label)
	}
	switch {
	case need.other && need.local != 0:
		a6 += " " + T["a6via"]
	case need.other:
		a6 += " " + T["a6via1"]
	}
	faq := append(rows("q1", "a1", "q2", "a2", "q3", "a3", "q4", "a4", "q5", "a5"), packRow{Title: T["q6"], Text: a6})
	if need.via {
		faq = append(faq, rows("q7", "a7")...)
	}
	if need.left {
		faq = append(faq, rows("q8", "a8")...)
	}

	css, emblem, metal := s.packFace(l)
	css += packCSS
	data := map[string]any{
		"L": l.code(), "Dir": l.dir(), "T": T, "I": packIcons, "N": nums,
		"CSP": packPolicy(css), "CSS": template.CSS(css), "JS": template.JS(packJS),
		"Emblem": emblem, "Metal": metal,
		"Title": s.St.GetSetting("sub_title", "Dunvex"), "User": u.Name,
		"Built": l.date(now), "Ends": ends, "Left": left,
		"Ready": survival > 0, "State": state, "Rungs": rungs, "Groups": groups, "Parts": parts,
		"Steps":   steps,
		"Devices": devices,
		"Imports": imports,
		"Rules":   rows("r1T", "rule1", "r2T", rule2, "r3T", "rule3", "r4T", "rule4", "rClockT", "ruleClock", "r5T", "rule5"),
		"Country": packTips(T, region),
		"Psiphon": []template.HTML{T["psi1"], T["psi2"], T["psi3"]},
		"Tor":     []template.HTML{T["tor1"], T["tor2"], T["tor3"], T["tor4"]},
		"FAQ":     faq,
		"Privacy": rows("pInT", "pIn", "pOffT", "pOff", "pDelT", "keyDelete"),
		"Support": "",
	}
	if sup := s.St.GetSetting("support_url", ""); strings.HasPrefix(sup, "https://") || strings.HasPrefix(sup, "http://") {
		data["Support"] = sup
	}
	var b bytes.Buffer
	if err := packTmpl.Execute(&b, data); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// packCount is "۲ خط" or "2 lines".
func packCount(l pageLang, n int) string {
	switch {
	case l.fa():
		return l.num(n) + " خط"
	case l.isEn() && n == 1:
		return "1 line"
	case l.isEn():
		return fmt.Sprintf("%d lines", n)
	}
	return strings.Replace(l.packN("nLines", n), "{n}", l.num(n), 1)
}

// packVia is what a line that first connects to another network says: only
// Hiddify opens it, and for a local port or a pasted proxy, what to set up.
func packVia(l pageLang, T map[string]template.HTML, net string, n entryNet) template.HTML {
	switch net {
	case entryMASQUE:
		return T["aViaMasque"]
	case entryLocal:
		label := entryTitle(entryLocal, n)
		app, setup := packLocal(n.Port, label)
		return packFill(T["aViaLocal"], l, app, n.Port, label) + " " + packFill(T[setup], l, app, n.Port, label)
	case entryCustom:
		return T["aVia"] + " " + T["lCustom"]
	}
	return T["aVia"]
}

// packLocal is the app a local line goes through, known by its port (a
// Psiphon for Windows by its name), and the key of the text that sets it up.
func packLocal(port int, label string) (app, setup string) {
	switch port {
	case 8086:
		return "Oblivion Desktop", "lOblivion"
	case 9150:
		return "Tor Browser", "lTorBrowser"
	case 9050:
		return "Orbot", "lOrbot"
	case 9909:
		return "Geph", "lGeph"
	}
	if strings.Contains(strings.ToLower(label), "psiphon") {
		return label, "lPsiphon"
	}
	return label, "lOther"
}

// packFill puts an app's name, a port and a line's name into a pack text.
func packFill(t template.HTML, l pageLang, app string, port int, label string) template.HTML {
	return template.HTML(strings.NewReplacer(
		"{app}", "<bdi>"+template.HTMLEscapeString(app)+"</bdi>",
		"{port}", l.num(port),
		"{label}", "<bdi>"+template.HTMLEscapeString(label)+"</bdi>",
	).Replace(string(t)))
}

// packDevices is what to install on each kind of device for the lines the
// pack carries. The VPN apps are the subscription page's (apps.go), those that
// import a link: on each system the free one that opens the most of the pack's
// kinds of line comes first, never Hiddify while another opens any (as
// featuredApp has it), then the ones that open the kinds still left, free
// before paid; each says which of the lines it opens, and from which version.
// Lines that first connect to another network open only in Hiddify, which then
// comes second on every system if it is not chosen already. Then the apps of
// their own, as the page has them (TrustTunnel, SlipNet, AmneziaWG, OpenVPN
// Connect, and DNSTT.XYZ for an open tunnel), the app a local line goes
// through when it is not one of the next (Oblivion Desktop, Geph), and Psiphon
// and Tor, which every device gets. openIn names the listed apps that open a
// kind of line.
func packDevices(need packNeeds, T map[string]template.HTML, l pageLang) (devices []packDevice, openIn func(kind string) []string) {
	at := func(raw string) []packLink {
		if raw == "" {
			return nil
		}
		label := raw
		if u, err := url.Parse(raw); err == nil {
			label = u.Host
			if u.Host == "github.com" {
				parts := strings.Split(strings.Trim(u.Path, "/"), "/")
				if len(parts) >= 2 {
					label += "/" + parts[0] + "/" + parts[1]
				}
			}
		}
		return []packLink{{label, raw}}
	}
	opens := func(a *subApp, k string) bool {
		st, _ := a.opens(k)
		return st == "y"
	}
	// "Happ", or "Happ (from 6.2.0)" for a kind it opens from that version on
	named := func(name, since string) string {
		if since == "" {
			return name
		}
		return name + " (" + l.t("fromVer") + " " + l.verNum(since) + ")"
	}
	// two notes on one app, as one sentence
	also := func(a, b template.HTML) template.HTML {
		switch {
		case a == "":
			return b
		case l.fa():
			return a + "؛ " + b
		}
		return a + template.HTML(l.info().Semicolon()) + b
	}

	// the VPN apps, chosen for the kinds that have no app of their own
	var want []string
	for _, k := range need.kinds {
		if !ownAppKind[k] {
			want = append(want, k)
		}
	}
	systems := []string{"android", "ios", "desk"}
	chosen := map[string][]*subApp{}
	for _, os := range systems {
		var cands []*subApp
		for _, id := range appOrder[os] {
			if a := appByID[id]; a != nil && a.Of == "" && a.Format == "links" && a.Get[os] != "" {
				cands = append(cands, a)
			}
		}
		left := slices.Clone(want)
		count := func(a *subApp) int {
			n := 0
			for _, k := range left {
				if opens(a, k) {
					n++
				}
			}
			return n
		}
		// the one that opens most of what is left, of those ok allows; the first
		// in appOrder among equals
		best := func(ok func(*subApp) bool) *subApp {
			var b *subApp
			for _, a := range cands {
				if ok(a) && !slices.Contains(chosen[os], a) && count(a) > 0 && (b == nil || count(a) > count(b)) {
					b = a
				}
			}
			return b
		}
		take := func(a *subApp) {
			chosen[os] = append(chosen[os], a)
			left = slices.DeleteFunc(left, func(k string) bool { return opens(a, k) })
		}
		if a := best(func(a *subApp) bool { return a.ID != "hiddify" && !a.Paid }); a != nil {
			take(a)
		} else if a := best(func(a *subApp) bool { return a.ID != "hiddify" }); a != nil {
			take(a)
		}
		// only Hiddify opens the lines that first connect to another network:
		// it comes next, whatever else it opens
		if h := appByID["hiddify"]; need.via && h != nil && h.Get[os] != "" && !slices.Contains(chosen[os], h) {
			take(h)
		}
		for len(left) > 0 {
			a := best(func(a *subApp) bool { return !a.Paid })
			if a == nil {
				a = best(func(*subApp) bool { return true })
			}
			if a == nil {
				break // no app here opens it: its line says what reads it
			}
			take(a)
		}
	}
	forText := func(a *subApp) template.HTML {
		var ks []string
		for _, k := range need.kinds {
			if st, since := a.opens(k); st == "y" {
				label := k
				if _, ok := kindLabel[k]; ok {
					label = l.from("kind", kindLabel, k)
				}
				ks = append(ks, named(label, since))
			}
		}
		if len(ks) == 0 {
			return "" // Hiddify, there for the lines through another network alone
		}
		return template.HTML(strings.Replace(string(T["fOpens"]), "{kinds}", template.HTMLEscapeString(packList(l, ks, false)), 1))
	}

	// an app of its own, from the page's list, on a system it has a download for
	own := func(kind, os string, text template.HTML) []packApp {
		for _, o := range ownApps {
			if o.Kind == kind && o.Get[os] != "" {
				return []packApp{{o.Name, text, at(o.Get[os])}}
			}
		}
		return nil
	}
	names := map[string]template.HTML{"android": T["android"], "ios": T["iphone"], "desk": T["desk"]}
	psiphon := map[string]packApp{}
	for _, os := range systems {
		psiphon[os] = packApp{"Psiphon", T["fPsiphon"], at("https://psiphon.ca/")}
	}
	tor := map[string]packApp{
		"android": {"Orbot", T["fOrbot"], at("https://orbot.app/")},
		"ios":     {"Orbot", T["fOrbot"], at("https://orbot.app/")},
		"desk":    {"Tor Browser", T["fTor"], at("https://www.torproject.org/download/")},
	}
	// the app a local line goes through, on the systems where it opens a port
	// for Hiddify (none on iPhone): an entry of its own, or a word on Psiphon's
	// or Tor's
	local := map[string]packApp{}
	if need.local != 0 {
		note := packFill(T["fLocal"], l, "", 0, need.label)
		word := func(apps map[string]packApp, os string) {
			a := apps[os]
			a.For = also(a.For, note)
			apps[os] = a
		}
		switch app, setup := packLocal(need.local, need.label); setup {
		case "lOblivion":
			local["desk"] = packApp{app, note, at("https://github.com/bepass-org/oblivion-desktop/releases/latest")}
		case "lGeph":
			local["android"] = packApp{app, note, at("https://geph.io/")}
			local["desk"] = local["android"]
		case "lTorBrowser":
			word(tor, "desk")
		case "lOrbot":
			word(tor, "android")
		case "lPsiphon":
			word(psiphon, "desk")
		}
	}
	for _, os := range systems {
		var apps []packApp
		for _, a := range chosen[os] {
			text := forText(a)
			if a.ID == "hiddify" && need.via {
				text = also(text, T["fHiddifyVia"])
			}
			apps = append(apps, packApp{a.Name, text, at(a.Get[os])})
		}
		if slices.Contains(need.kinds, "tt") {
			apps = append(apps, own("tt", os, T["fTT"])...)
		}
		if slip := own("dnstunnel", os, T["fSlipNet"]); need.slip && len(slip) > 0 {
			// also its maker's channel, the other place to get it
			slip[0].Links = append(slip[0].Links, packLink{"t.me/SlipNet_app", "https://t.me/SlipNet_app"})
			apps = append(apps, slip...)
		}
		if need.open && os != "ios" {
			apps = append(apps, packApp{"DNSTT.XYZ", T["fDnsttXYZ"], nil})
		}
		if need.conf {
			apps = append(apps, own("awg", os, T["fAmnezia"])...)
		}
		if need.ovpn {
			apps = append(apps, own("ovpn", os, T["fOpenVPN"])...)
		}
		if a, ok := local[os]; ok {
			apps = append(apps, a)
		}
		apps = append(apps, psiphon[os], tor[os])
		icon := packIcons["phone"]
		if os == "desk" {
			icon = packIcons["laptop"]
		}
		devices = append(devices, packDevice{Name: names[os], Icon: icon, Apps: apps})
	}

	// a word on iPhone when a DNS or ping tunnel of the pack has no app there
	slow := need.slip // SlipNet is for Android
	for _, k := range []string{"xdns", "xicmp"} {
		if slices.Contains(need.kinds, k) && !slices.ContainsFunc(chosen["ios"], func(a *subApp) bool { return opens(a, k) }) {
			slow = true
		}
	}
	if slow {
		devices[1].Note = T["iosSlow"]
	}

	openIn = func(k string) []string {
		var out []string
		for _, os := range systems {
			for _, a := range chosen[os] {
				if st, since := a.opens(k); st == "y" && !slices.Contains(out, named(a.Name, since)) {
					out = append(out, named(a.Name, since))
				}
			}
		}
		return out
	}
	return devices, openIn
}

// packLineApps is what a link says of its apps: the ones the pack lists that
// open it, after its app of its own (TrustTunnel), else any app that reads it.
func packLineApps(ln packLine, openIn func(string) []string, T map[string]template.HTML, l pageLang) template.HTML {
	var names []string
	for _, o := range ownApps {
		if o.Kind == ln.kind {
			names = append(names, o.Name)
		}
	}
	names = append(names, openIn(ln.kind)...)
	out := T["aLink"]
	if len(names) > 0 {
		out = template.HTML(strings.Replace(string(T["aIn"]), "{apps}", template.HTMLEscapeString(packList(l, names, true)), 1))
	}
	if ln.ssh {
		out += " " + T["aSshHand"]
	}
	if ln.masque {
		out += " " + T["aMasqueHand"]
	}
	return out
}

// packList joins names as a sentence does: "A, B or C" (or "and"), in
// Persian «الف، ب یا ج».
func packList(l pageLang, names []string, or bool) string { return l.list(names, or) }

// packEsc is text made safe for the pack's HTML.
func packEsc(s string) template.HTML { return template.HTML(template.HTMLEscapeString(s)) }

// packIcon draws one of the pack's icons: 24-unit strokes in the text's colour.
func packIcon(paths string) template.HTML {
	return template.HTML(`<svg class="ic" viewBox="0 0 24 24" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round">` + paths + `</svg>`)
}

// packIcons are the few icons the pack draws.
var packIcons = map[string]template.HTML{
	"chev":   packIcon(`<path d="m6 9 6 6 6-6"/>`),
	"out":    packIcon(`<path d="M15 3h6v6"/><path d="M10 14 21 3"/><path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6"/>`),
	"copy":   packIcon(`<rect width="14" height="14" x="8" y="8" rx="2"/><path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2"/>`),
	"save":   packIcon(`<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><path d="m7 10 5 5 5-5"/><path d="M12 15V3"/>`),
	"phone":  packIcon(`<rect width="14" height="20" x="5" y="2" rx="2"/><path d="M12 18h.01"/>`),
	"laptop": packIcon(`<rect width="18" height="12" x="3" y="4" rx="2"/><path d="M2 20h20"/>`),
	"link":   packIcon(`<path d="M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71"/><path d="M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71"/>`),
	"qr": packIcon(`<rect width="5" height="5" x="3" y="3" rx="1"/><rect width="5" height="5" x="16" y="3" rx="1"/><rect width="5" height="5" x="3" y="16" rx="1"/>` +
		`<path d="M21 16h-3a2 2 0 0 0-2 2v3"/><path d="M21 21v.01"/><path d="M12 7v3a2 2 0 0 1-2 2H7"/><path d="M3 12h.01"/><path d="M12 3h.01"/><path d="M12 16v.01"/><path d="M16 12h1"/><path d="M21 12v.01"/><path d="M12 21v-1"/>`),
	"file": packIcon(`<path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/><path d="M10 9H8"/><path d="M16 13H8"/><path d="M16 17H8"/>`),
}

// packTokens are what the pack's texts link to: written once here, in Latin
// letters that keep their order inside a Persian sentence.
var packTokens = strings.NewReplacer(
	"{psimail}", `<bdi dir="ltr"><a href="mailto:get@psiphon3.com">get@psiphon3.com</a></bdi>`,
	"{psireply}", `<bdi dir="ltr">noreply@psiphon3.com</bdi>`,
	"{psisite}", packA("https://psiphon.ca/", "psiphon.ca"),
	"{torsite}", packA("https://www.torproject.org/download/", "torproject.org/download"),
	"{mirror}", packA("https://tor.eff.org/", "tor.eff.org"),
	"{gettorbot}", packA("https://t.me/GetTor_Bot", "@GetTor_Bot"),
	"{gettormail}", `<bdi dir="ltr"><a href="mailto:gettor@torproject.org">gettor@torproject.org</a></bdi>`,
	"{orbot}", packA("https://orbot.app/", "orbot.app"),
	"{bridgebot}", packA("https://t.me/GetBridgesBot", "@GetBridgesBot"),
	"{bridgesite}", packA("https://bridges.torproject.org/", "bridges.torproject.org"),
	"{bridgemail}", `<bdi dir="ltr"><a href="mailto:bridges@torproject.org">bridges@torproject.org</a></bdi>`,
	"{webtunnel}", `<bdi dir="ltr">/webtunnel</bdi>`,
	"{obfs4}", `<bdi dir="ltr">/obfs4</bdi>`,
	"{win}", `<bdi dir="ltr">windows</bdi>`,
	"{linux}", `<bdi dir="ltr">linux</bdi>`,
	"{osx}", `<bdi dir="ltr">osx</bdi>`,
)

func packA(href, label string) string {
	return `<a href="` + href + `" rel="noreferrer noopener" target="_blank"><bdi dir="ltr">` + label + `</bdi></a>`
}

// packTextsFor is packTexts with the user's country named where the texts
// say {country} and its domain where they say {tld} (p nil: the default).
func packTextsFor(l pageLang, p *regions.Profile) map[string]template.HTML {
	T := packTexts(l)
	if p == nil {
		p = regions.Get(regions.Default)
	}
	name := p.NameIn(l.code())
	r := strings.NewReplacer("{country}", template.HTMLEscapeString(name), "{tld}", `<bdi dir="ltr">.`+template.HTMLEscapeString(p.TLD)+`</bdi>`)
	for k, v := range T {
		T[k] = template.HTML(r.Replace(string(v)))
	}
	return T
}

// packTips are what the user's country's profile says about its shutdowns
// and filtering, as tips for the day (at most four).
func packTips(T map[string]template.HTML, p *regions.Profile) []template.HTML {
	if p == nil {
		return nil
	}
	has := func(list []string, x string) bool { return slices.Contains(list, x) }
	var out []template.HTML
	add := func(ok bool, key string) {
		if ok && len(out) < 4 {
			out = append(out, T[key])
		}
	}
	add(has(p.Shutdowns, regions.TechShutdown), "tipShutdown")
	add(has(p.Shutdowns, regions.TechWhitelist) || has(p.Techniques, regions.TechWhitelist), "tipWhitelist")
	add(has(p.Shutdowns, regions.TechMobile), "tipMobile")
	add(p.CDN == regions.CDNPoor, "tipCDN")
	add(has(p.Techniques, regions.TechQUIC), "tipQUIC")
	return out
}

// packTexts is the pack's texts in l, escaped, with their links in place.
func packTexts(l pageLang) map[string]template.HTML {
	out := make(map[string]template.HTML, len(packText))
	for k := range packText {
		out[k] = template.HTML(packTokens.Replace(template.HTMLEscapeString(l.from("pack", packText, k))))
	}
	return out
}

// packN is a pack sentence with a count in it, in the plural form the
// language uses for n when it has one ("nLines_few"…).
func (l pageLang) packN(key string, n int) string {
	if v, ok := moreText[l.code()]["pack."+key+"_"+l.info().Plural(int64(n))]; ok {
		return v
	}
	return l.from("pack", packText, key)
}

// packText is the pack's own texts: {Persian, English}.
var packText = map[string][2]string{
	// the cover
	"title":    {"بستهٔ اضطراری", "Emergency pack"},
	"subtitle": {"راه‌های اتصال شما برای روزی که اینترنت قطع شود، در یک فایل که بدون اینترنت باز می‌شود.", "Your ways to connect for the day the internet is cut, in one file that opens with no internet at all."},
	"offline":  {"بدون اینترنت کار می‌کند", "Works offline"},
	// the lines' count in a language beyond Persian and English, which has a
	// form for each plural category (pack.nLines_one, pack.nLines_few…)
	"nLines":      {"{n} خط", "{n} lines"},
	"skip":        {"رفتن به خط‌ها", "Skip to the lines"},
	"forShutdown": {"برای قطعی", "for a shutdown"},
	"stNone":      {"بدون مسیر مخصوص قطعی", "No shutdown routes"},
	"kinds":       {"مسیرهای این بسته", "The routes in this pack"},
	"none":        {"ندارد", "none"},
	"fUser":       {"اشتراک", "Subscription"},
	"fMade":       {"ساخته‌شده", "Made"},
	"fEnds":       {"پایان اشتراک", "Ends"},
	"fLeft":       {"حجم باقی‌مانده", "Data left"},
	"noEnd":       {"بدون تاریخ پایان", "No end date"},
	"unlimited":   {"نامحدود", "Unlimited"},
	"keyTitle":    {"این فایل کلید اشتراک شماست.", "This file is the key to your subscription."},
	"keyBody": {"هر کسی آن را داشته باشد می‌تواند از اشتراک شما استفاده کند. آن را برای کسی نفرستید، در گروه‌ها نگذارید و در پوشهٔ مشترک نگه ندارید.",
		"Anyone who has it can use your subscription. Do not send it to anyone, post it in a group or keep it in a shared folder."},
	"keyMore":  {"پاک کردن و حریم خصوصی", "Removing it, and privacy"},
	"tocTitle": {"در این فایل", "In this file"},

	// part 1: before
	"prepTitle": {"همین حالا آماده شوید", "Get ready now"},
	"prepToc":   {"برنامه‌ها را نصب و خط‌ها را وارد کنید", "Install the apps and import the lines"},
	"prepIntro": {"تا اینترنت باز است این کارها را انجام دهید؛ در قطعی دیگر نمی‌شود برنامه نصب کرد.", "Do this while the internet is still open: in a shutdown you can no longer install apps."},
	"step1":     {"برنامه‌های دستگاهتان را از فهرست پایین نصب کنید و هر کدام را یک بار باز کنید.", "Install the apps listed below for your device, and open each one once."},
	"step2":     {"خط‌های بخش ۳ را در آن‌ها وارد کنید و هر کدام را یک بار امتحان کنید.", "Import the lines in part 3 into them, and try each one once."},
	"step3": {"به‌روزرسانی خودکار برنامه‌ها و سیستم و پشتیبان‌گیری خودکار (عکس‌ها، پیام‌رسان‌ها) را خاموش کنید؛ در قطعی همین‌ها مسیر کند را پر می‌کنند.",
		"Turn off automatic app and system updates and automatic backups (photos, messengers): in a shutdown they would fill a slow route."},
	"step4":       {"این فایل را در Files یا Downloads نگه دارید و یک نسخه هم روی دستگاه دیگر خودتان داشته باشید.", "Keep this file in Files or Downloads, and a copy on another device of your own."},
	"importTitle": {"وارد کردن یک خط", "Importing a line"},
	"imLinkT":     {"با لینک", "By link"},
	"imLink":      {"در هر خط «کپی» را بزنید؛ بعد در برنامه، افزودن از کلیپ‌بورد را انتخاب کنید (معمولاً با دکمهٔ +).", "Press Copy on the line, then in the app choose to add from the clipboard (usually with the + button)."},
	"imQRT":       {"با کد QR", "By QR code"},
	"imQR":        {"این فایل را روی صفحهٔ دیگری باز کنید (رایانه یا گوشی دوم) و کد را با اسکنر برنامه بخوانید.", "Open this file on another screen (a computer or a second phone) and scan the code with the app's scanner."},
	"imFileT":     {"با فایل", "By file"},
	"imFile":      {"«ذخیرهٔ فایل» را بزنید و فایل ذخیره‌شده را با برنامه‌اش باز کنید.", "Press Save the file, then open the saved file with its app."},
	"devTitle":    {"برنامه‌های هر دستگاه", "The apps for each device"},
	"android":     {"اندروید", "Android"},
	"iphone":      {"آیفون و آیپد", "iPhone and iPad"},
	"desk":        {"ویندوز و مک", "Windows and Mac"},
	"iosSlow": {"برای تونل‌های DNS و پینگ این بسته شاید هنوز برنامه‌ای روی آیفون نباشد. اگر برنامهٔ شما آن‌ها را وارد کرد، همین حالا امتحانشان کنید؛ وگرنه Psiphon و Orbot را آماده نگه دارید.",
		"The DNS and ping tunnels in this pack may have no iPhone app yet. If your app imports them, try them now; if not, keep Psiphon and Orbot ready."},
	"fOpens":    {"برای خط‌های {kinds}", "for the {kinds} lines"},
	"fTT":       {"برای خط‌های TrustTunnel", "for the TrustTunnel lines"},
	"fSlipNet":  {"برای تونل‌های dnstt، Slipstream و VayDNS. فقط از گیت‌هاب یا کانال تلگرام خودش بگیرید؛ نسخه‌های فروشگاه‌ها از سازنده‌اش نیستند.", "for the dnstt, Slipstream and VayDNS tunnels. Get it only from its GitHub or its Telegram channel: copies in app stores are not from its maker."},
	"fDnsttXYZ": {"برای تونل‌های باز، با مشخصاتی که دستی وارد می‌کنید", "for open tunnels, with details you type in by hand"},
	"fAmnezia":  {"برای فایل‌های .conf", "for the .conf files"},
	"fOpenVPN":  {"برای فایل‌های .ovpn", "for the .ovpn files"},
	"fPsiphon":  {"جدا از اشتراک شما؛ بخش ۴ را ببینید", "apart from your subscription; see part 4"},
	"fOrbot":    {"Tor برای گوشی، جدا از اشتراک شما؛ بخش ۴ را ببینید", "Tor for phones, apart from your subscription; see part 4"},
	"fTor":      {"جدا از اشتراک شما؛ بخش ۴ را ببینید", "apart from your subscription; see part 4"},
	// with lines through another network (packDevices): Hiddify's word after
	// its kinds of line, and the word on the app a local line goes through
	"fHiddifyVia": {"برای خط‌های «فقط Hiddify» (نسخهٔ ۴٫۰٫۵ به بعد؛ WARP MASQUE از نسخهٔ ۵)", "for the lines marked Hiddify only (4.0.5 or newer; WARP MASQUE: 5 or newer)"},
	"fLocal":      {"برای خط «{label}»: پیش از وصل کردن خط، این برنامه را روشن کنید", "for the {label} line: turn this app on before you connect the line"},
	// the steps a line through another network adds, after step2
	"readyLocal": {"خط «{label}» از برنامهٔ دیگری روی همین دستگاه رد می‌شود. آن برنامه را همین حالا نصب و یک بار امتحان کنید (پایین‌تر را ببینید).",
		"The {label} line goes through another app on the same device. Install that app now and try it once (see below)."},
	"readyVia": {"اگر خطی با برچسب «فقط Hiddify» دارید، همین حالا در Hiddify (نسخهٔ ۴٫۰٫۵ یا جدیدتر) هر خط WARP و Psiphon را یک بار وصل کنید: Hiddify دستگاه WARP را در اولین اتصال ثبت می‌کند و Psiphon سرورهایی را که پیدا می‌کند نگه می‌دارد؛ در قطعی هیچ‌کدام ممکن نیست.",
		"If you have lines marked Hiddify only, connect each WARP and Psiphon line once now in Hiddify (4.0.5 or newer): Hiddify registers its WARP device on the first connect and Psiphon keeps the servers it finds; neither is possible during a shutdown."},
	"readySub": {"Clash Meta (FlClash، Clash Verge Rev، Clash Party)، sing-box و v2rayNG (با نشانی Xray خودش) مسیرهای WARP و پورت محلی را فقط از راه اشتراک می‌گیرند: همین حالا اشتراک را در آن‌ها با نشانی‌ای که برای همان برنامه ساخته شده به‌روز کنید.",
		"Clash Meta (FlClash, Clash Verge Rev, Clash Party), sing-box and v2rayNG (with its Xray address) get the WARP and local-port routes only through the subscription: update it in them now, with the address made for that app."},

	// part 2: during
	"useTitle":    {"هنگام قطعی", "During a shutdown"},
	"useToc":      {"به چه ترتیبی امتحان کنید و چه انتظاری داشته باشید", "What to try, in what order, and what to expect"},
	"useIntro":    {"از بالا شروع کنید و فقط وقتی یک دسته جواب نداد، سراغ دستهٔ بعدی بروید.", "Start at the top, and move down only when a group does not answer."},
	"orderTitle":  {"ترتیب امتحان", "The order to try"},
	"k_day":       {"روزمره", "Everyday"},
	"k_relay":     {"رله", "Relay"},
	"k_cdn":       {"CDN", "CDN"},
	"k_cf":        {"کلادفلر", "Cloud­flare"}, // a soft hyphen: a phone's narrow cell breaks it as Cloud-flare
	"k_via":       {"شبکهٔ دیگر", "Other net"},
	"k_dns":       {"تونل DNS", "DNS"},
	"k_ping":      {"تونل پینگ", "Ping"},
	"k_sos":       {"اضطراری", "Emer­gency"}, // a soft hyphen too: a 320 px phone's cell breaks it as Emer-gency
	"w_day":       {"تا وقتی اینترنت بین‌المللی باز است", "While the international internet is open"},
	"w_relay":     {"وقتی راه مستقیم به سرورهای خارج بسته است", "When the direct way to servers abroad is blocked"},
	"w_cdn":       {"در فیلترینگ شدید", "Under heavy filtering"},
	"w_cf":        {"در فیلترینگ شدید، حتی وقتی نشانی سرور بسته است", "Under heavy filtering, even when the server's own address is blocked"},
	"w_via":       {"وقتی راه‌های بالا بسته‌اند؛ فقط با Hiddify", "When the routes above are blocked; Hiddify only"},
	"w_dns":       {"در قطعی، تا وقتی DNS هنوز جواب می‌دهد", "In a shutdown, while DNS still answers"},
	"w_ping":      {"وقتی فقط پینگ کار می‌کند", "When only ping still works"},
	"w_sos":       {"فقط در قطعی، وقتی سرور داخل {country} روشنشان کند", "Only in a shutdown, once the server inside {country} turns them on"},
	"sp_day":      {"سریع‌ترین", "Fastest"},
	"sp_relay":    {"سریع", "Fast"},
	"sp_cdn":      {"سریع", "Fast"},
	"sp_cf":       {"سریع", "Fast"},
	"sp_via":      {"متوسط", "Medium"},
	"sp_dns":      {"خیلی کند", "Very slow"},
	"sp_ping":     {"کندترین", "Slowest"},
	"sp_sos":      {"متوسط", "Medium"},
	"notIn":       {"در بستهٔ شما نیست", "Not in your pack"},
	"expectTitle": {"روی تونل‌های DNS و پینگ", "On the DNS and ping tunnels"},
	"expectOk":    {"پیام و متن", "Messages and text"},
	"expectOkW":   {"کار می‌کند", "Works"},
	"expectNo":    {"ویدیو، تماس تصویری و دانلود", "Video, video calls and downloads"},
	"expectNoW":   {"کار نمی‌کند", "Does not work"},
	"expectNote":  {"دانلود خودکار عکس و ویدیو را در پیام‌رسان‌ها خاموش کنید تا همین سرعت کم به پیام‌ها برسد.", "Turn off automatic photo and video downloads in your messengers, so the little speed there is goes to messages."},
	"rulesTitle":  {"چند قاعده", "A few rules"},
	"r1T":         {"از بالا، به ترتیب", "From the top, in order"},
	"rule1": {"دسته‌های بخش ۳ را از بالا به ترتیب امتحان کنید؛ هر خط حداکثر ۳ بار، با یک دقیقه فاصله. اگر اولین خط یک دسته ۳ بار وصل نشد، سراغ دستهٔ بعدی بروید: خط‌های یک دسته معمولاً با هم از کار می‌افتند.",
		"Try the groups of part 3 in order, from the top: each line at most 3 times, one minute apart. If the first line of a group fails 3 times, go on to the next group: the lines of one group usually stop together."},
	"r2T":   {"وقتی هیچ سایت خارجی باز نمی‌شود", "When no site abroad opens"},
	"rule2": {"مستقیم سراغ تونل‌های DNS بروید؛ در این حال دسته‌های بالاتر معمولاً جواب نمی‌دهند.", "Go straight to the DNS tunnels: the groups above them usually do not answer then."},
	"rule2sos": {"مستقیم سراغ کانفیگ‌های اضطراری (دستهٔ آخر) و تونل‌های DNS بروید؛ در این حال دسته‌های دیگر معمولاً جواب نمی‌دهند.",
		"Go straight to the emergency configs (the last group) and the DNS tunnels: the other groups usually do not answer then."},
	"r3T": {"یکی‌یکی", "One at a time"},
	"rule3": {"هر بار فقط یک دستگاه و یک برنامه را وصل کنید. در این مسیرها «تست همه» یا «Real delay» برنامه را نزنید: هم‌زمان به همهٔ خط‌ها وصل می‌شود.",
		"Connect one device and one app at a time. Do not use the app's “test all” or “real delay” on these routes: it connects to every line at once."},
	"r4T": {"اشتراک را به‌روز نکنید", "Do not update the subscription"},
	"rule4": {"در قطعی اشتراک را در برنامه به‌روز نکنید: به سرور نمی‌رسد و خط‌های این فایل از قبل در برنامه هستند.",
		"During a shutdown, do not update the subscription in your apps: it cannot reach the server, and the lines in this file are already in the app."},
	// a wrong device clock fails TLS and most lines, some a minute off (docs/CLOCK.md)
	"rClockT": {"ساعت دستگاه را درست نگه دارید", "Keep the clock right"},
	"ruleClock": {"تاریخ و زمان دستگاه را روی خودکار بگذارید و ببینید تاریخ، ساعت و منطقهٔ زمانی درست باشد: بیشتر خط‌ها با ساعت نادرست وصل نمی‌شوند، بعضی حتی با یک دقیقه اختلاف. اگر ساعت در قطعی خودش تنظیم نمی‌شود، آن را دستی و از روی ساعتی که به آن اطمینان دارید تنظیم کنید.",
		"Set the device's date and time to automatic, and check that the date, the time and the time zone are right: most lines fail with a wrong clock, some when it is only a minute off. If the clock cannot set itself during a shutdown, set it by hand from a clock you trust."},
	"r5T":   {"وقتی اینترنت برگشت", "When the internet is back"},
	"rule5": {"از صفحهٔ اشتراک بستهٔ تازه بگیرید و این یکی را پاک کنید؛ خط‌ها عوض می‌شوند.", "Get a new pack from your subscription page and delete this one: the lines change."},

	// part 3: the lines
	"routesTitle": {"خط‌ها، به ترتیب امتحان", "The lines, in the order to try them"},
	"routesToc":   {"هر خط با لینک، کد QR و برنامه‌اش", "Each line with its link, QR code and app"},
	"routesIntro": {"روی هر خط بزنید تا لینک، کد QR و برنامه‌اش را ببینید.", "Tap a line to see its link, its QR code and the app to use."},
	"noRoutes": {"سرویس شما فعلاً هیچ مسیر مخصوص قطعی ندارد (نه تونل DNS یا پینگ، نه نسخه‌ای از راه رله، CDN، کلادفلر یا شبکهٔ دیگر، و نه کانفیگ اضطراری)، پس در قطعی شاید هیچ‌کدام از خط‌های این بسته کار نکند. از پشتیبانی بپرسید و Psiphon و Tor را آماده کنید.",
		"Your service has no shutdown routes yet (no DNS or ping tunnel, no copy through a relay, the CDN, Cloudflare or another network, and no emergency config), so in a shutdown none of the lines in this pack may work. Ask support, and get Psiphon and Tor ready."},
	"g_day":   {"خط‌های روزمره", "Everyday lines"},
	"t_day":   {"شاید در قطعی کار نکند", "May not work in a shutdown"},
	"d_day":   {"خط‌هایی که این هفته روی شبکهٔ شما از بقیه بهتر کار کرده‌اند. تا وقتی اینترنت بین‌المللی باز است، سریع‌ترین راه همین‌هاست.", "The lines that did best on your network this week. While the international internet is open, they are the fastest way."},
	"d_day0":  {"از خط‌های همیشگی شما. تا وقتی اینترنت بین‌المللی باز است، سریع‌ترین راه همین‌هاست.", "From your everyday lines. While the international internet is open, they are the fastest way."},
	"g_relay": {"از راه رله", "Through a relay"},
	"d_relay": {"از یک سرور واسط رد می‌شود. وقتی راه مستقیم به سرورهای خارج بسته است، گاهی هنوز کار می‌کند.", "Goes through a middle server. When the direct way to servers abroad is blocked, it sometimes still works."},
	"g_cdn":   {"از راه CDN", "Through the CDN"},
	"d_cdn":   {"از شبکهٔ CDN رد می‌شود و نشانی سرور را پنهان می‌کند. در فیلترینگ شدید اغلب کار می‌کند؛ در قطعی کامل معمولاً نه.", "Goes through a CDN, which hides the server's address. It often works under heavy filtering; usually not in a full shutdown."},
	"g_dns":   {"تونل‌های DNS", "DNS tunnels"},
	"d_dns":   {"ترافیک داخل درخواست‌های DNS پنهان می‌شود. در قطعی‌های گذشته گاهی تنها راهی بود که هنوز کار می‌کرد. فقط برای پیام و متن.", "Traffic hidden inside DNS queries. In past shutdowns it was sometimes the only thing that still worked. For messages and text only."},
	"g_ping":  {"تونل پینگ", "Ping tunnel"},
	"d_ping":  {"برای وقتی که فقط پینگ کار می‌کند. کندترین راه است و روی گوشی هنوز کامل آزموده نشده.", "For when only ping still works. The slowest route, and not yet fully tested on phones."},
	"g_cf":    {"از راه تونل کلادفلر", "Through Cloudflare's tunnel"},
	"d_cf": {"از شبکهٔ کلادفلر به سرور می‌رسد و هیچ‌وقت به نشانی خود سرور وصل نمی‌شود؛ پس اگر آن نشانی بسته شود هم کار می‌کند. در فیلترینگ شدید اغلب جواب می‌دهد؛ در قطعی کامل معمولاً نه.",
		"Reaches the server through Cloudflare's network and never connects to the server's own address, so it works even if that address is blocked. It often works under heavy filtering; usually not in a full shutdown."},
	"d_cfIR": {"خط‌هایی که نشانی‌شان به workers.dev ختم می‌شود در ایران زیاد فیلتر می‌شوند.", "Lines whose address ends in workers.dev are often filtered in Iran."},
	"g_via":  {"از راه شبکهٔ دیگر", "Through another network"},
	"t_via":  {"فقط Hiddify", "Hiddify only"},
	"d_via": {"اول به WARP کلادفلر، Psiphon یا برنامهٔ دیگری روی همین دستگاه وصل می‌شود و از آنجا به سرور می‌رسد. فقط Hiddify این خط‌ها را باز می‌کند. WARP فقط تا وقتی کار می‌کند که نشانی‌های WARP کلادفلر باز باشند؛ Psiphon راه‌های خودش را برای دور زدن فیلتر دارد و ارزش امتحان دارد.",
		"Connects first to Cloudflare WARP, to Psiphon or to another app on this device, and reaches the server from there. Only Hiddify opens these lines. WARP works only while Cloudflare's WARP addresses stay open; Psiphon has its own ways around blocking and is worth a try."},
	"g_sos": {"کانفیگ‌های اضطراری", "Emergency configs"},
	"d_sos": {"فقط برای قطعی ساخته شده‌اند و تا آن روز خاموش‌اند و جواب نمی‌دهند؛ وقتی سرور ما در داخل {country} قطعی را تشخیص دهد، خودش روشنشان می‌کند. روی دامنهٔ {tld} همان سرور کار می‌کنند، پس راهشان تا آن‌جا از {country} بیرون نمی‌رود. کلیدشان هیچ‌وقت عوض نمی‌شود، پس همین که حالا دارید روز قطعی هم کار می‌کند. اگر جواب ندادند، هنوز روشن نشده‌اند: دسته‌های دیگر را امتحان کنید و بعد دوباره سراغشان بیایید.",
		"Made only for a shutdown: until then they are off and do not answer. When our server inside {country} detects a shutdown, it turns them on by itself. They run on that server's own {tld} domain, so the way to it never leaves {country}. Their keys never change, so what you have now still works on the day of a shutdown. If they do not answer, they are not on yet: try the other groups and come back to them later."},
	// after d_sos when the group has lines the relay cannot read, and on the others
	"d_sosSeal": {"خط‌های 🔒 تا سرور ما در خارج رمز می‌مانند و سرور داخل {country} نمی‌تواند آن‌ها را بخواند. اول همین‌ها را امتحان کنید.",
		"The lines marked 🔒 stay encrypted up to our server abroad, and the server inside {country} cannot read them. Try these first."},
	"aOpenReads":  {"این خط رمزنگاری ندارد: هر کسی سر راه می‌تواند محتوایش را بخواند.", "This line is not encrypted: everyone on the way can read what passes on it."},
	"aAppReads":   {"برنامه این خط بررسی نمی‌کند که سرور واقعا سرور ماست: کسی که خود را جای آن بزند می‌تواند محتوایش را بخواند.", "The app of this line does not check that the server is really ours: someone who poses as it can read what passes."},
	"aRelayReads": {"سرور ما در داخل {country} می‌تواند محتوای این خط را بخواند.", "Our server inside {country} can read what passes on this line."},

	"aIn":      {"در {apps}: لینک را وارد کنید یا کد QR را اسکن کنید.", "In {apps}: import the link or scan the QR code."},
	"aSshHand": {"در NetMod، HTTP Injector و برنامه‌های دیگر SSH، مشخصات زیر را دستی وارد کنید.", "In NetMod, HTTP Injector and other SSH apps, type the details below in by hand."},
	"aConf":    {"فایل را در برنامهٔ AmneziaVPN یا AmneziaWG وارد کنید، یا کد QR را با آن اسکن کنید.", "Import the file in the AmneziaVPN or AmneziaWG app, or scan the QR code with it."},
	"aTg":      {"پروکسی تلگرام: لینک را روی دستگاهی باز کنید که تلگرام دارد.", "A Telegram proxy: open the link on a device that has Telegram."},
	"aLink":    {"در برنامه‌ای که این نوع لینک را می‌خواند: لینک را وارد کنید یا کد QR را اسکن کنید.", "In an app that reads this kind of link: import the link or scan the QR code."},
	"link":     {"لینک", "Link"},
	"copy":     {"کپی", "Copy"},
	"copied":   {"کپی شد", "Copied"},
	"save":     {"ذخیرهٔ فایل", "Save the file"},
	"qr":       {"کد QR", "QR code"},
	"details":  {"مشخصات برای وارد کردن دستی", "Details to type in by hand"},
	// after a MASQUE line's apps: its apps may still be pre-releases (apps.go)
	"aMasqueHand": {"اگر جدیدترین نسخهٔ v2rayNG در گیت‌هاب قدیمی‌تر از ۲٫۴ است، جدیدترین پیش‌انتشار آن را بگیرید. در v2rayN نسخهٔ ۸٫۰ یا جدیدتر یک سرور MASQUE بسازید و مشخصات زیر را دستی وارد کنید.",
		"If v2rayNG's newest release on GitHub is older than 2.4, take its newest pre-release. In v2rayN 8.0 or newer, add a MASQUE server and type the details below in by hand."},
	// a line through another network, which only Hiddify opens (packVia)
	"aVia": {"فقط در Hiddify نسخهٔ ۴٫۰٫۵ یا جدیدتر: لینک را وارد کنید یا کد QR را اسکن کنید. برنامه‌های دیگر این خط را نادیده می‌گیرند.",
		"Only in Hiddify 4.0.5 or newer: import the link or scan the QR code. Other apps skip this line."},
	"aViaMasque": {"فقط در Hiddify نسخهٔ ۵ یا جدیدتر: لینک را وارد کنید یا کد QR را اسکن کنید.", "Only in Hiddify 5 or newer: import the link or scan the QR code."},
	"aViaLocal": {"فقط در Hiddify نسخهٔ ۴٫۰٫۵ یا جدیدتر، روی دستگاهی که {app} در آن روشن است و روی پورت {port} گوش می‌دهد. اول {app} را وصل کنید، بعد این خط را.",
		"Only in Hiddify 4.0.5 or newer, on a device where {app} is on and listening on port {port}. Connect {app} first, then this line."},
	// what a local line's app needs, chosen by its port (packLocal)
	"lOblivion": {"در Oblivion Desktop، در تنظیمات شبکه «پیکربندی» را روی None و «پورت پروکسی» را روی {port} بگذارید (پیش‌فرض برنامه Tun است و با این خط کار نمی‌کند).",
		"In Oblivion Desktop's network settings, set Configuration to None and Proxy Port to {port} (the app's default, Tun, does not work with this line)."},
	"lTorBrowser": {"Tor Browser باید باز و وصل باشد. اگر Tor بسته است، در Tor Browser پل Snowflake یا WebTunnel را روشن کنید (بخش ۴).",
		"Tor Browser must be open and connected. If Tor is blocked, turn on a Snowflake or WebTunnel bridge in Tor Browser (part 4)."},
	"lOrbot": {"در Orbot «Power User Mode» را روشن کنید (اجازهٔ «هشدارها و یادآورها» را بدهید) تا بدون VPN خودش روشن شود و پورت SOCKS ۹۰۵۰ را باز کند. اگر Tor بسته است، در Orbot پل Snowflake یا Meek را انتخاب کنید.",
		"In Orbot, turn on Power User Mode (allow Alarms & reminders) so it starts without its own VPN and opens SOCKS port 9050. If Tor is blocked, choose a Snowflake or Meek bridge in Orbot."},
	"lGeph": {"Geph را بدون حالت VPN روشن کنید؛ پورت SOCKS آن ۹۹۰۹ است.", "Turn Geph on without its VPN mode; its SOCKS port is 9909."},
	"lPsiphon": {"در Psiphon ویندوز: تنظیمات › «پراکسی پورت محلی» › SOCKS را {port} بگذارید. خالی یعنی خودکار، که با این خط کار نمی‌کند.",
		"In Psiphon for Windows: Settings › Local Proxy Ports › set SOCKS to {port}. Blank means automatic, which does not work with this line."},
	"lOther": {"{label} را روشن کنید و مطمئن شوید روی پورت {port} گوش می‌دهد.", "Turn {label} on and make sure it listens on port {port}."},
	"lCustom": {"از پروکسی‌ای رد می‌شود که سرویس شما اضافه کرده؛ در قطعی فقط تا وقتی کار می‌کند که آن پروکسی در دسترس باشد.",
		"Goes through a proxy your service added; in a shutdown it works only while that proxy can be reached."},

	// part 4: apart from the subscription
	"toolsTitle": {"Psiphon و Tor", "Psiphon and Tor"},
	"toolsToc":   {"دو راه دیگر، جدا از اشتراک شما", "Two more ways, apart from your subscription"},
	"toolsIntro": {"این دو به سرورهای ما وابسته نیستند و اگر همهٔ خط‌ها بسته شدند، راه دیگری‌اند. همین حالا نصبشان کنید؛ در قطعی کامل شاید آن‌ها هم کار نکنند.", "These two do not depend on our servers, so they are another way if every line is blocked. Install them now; in a full shutdown they may not work either."},
	"psi1":       {"اندروید و ویندوز: یک ایمیل خالی به {psimail} بفرستید؛ پاسخ با لینک دانلود از {psireply} می‌آید (پوشهٔ اسپم را هم ببینید).", "Android and Windows: send an empty email to {psimail}; the reply with download links comes from {psireply} (look in spam too)."},
	"psi2":       {"آیفون: Psiphon را از App Store نصب کنید. سایت رسمی: {psisite}", "iPhone: install Psiphon from the App Store. Official site: {psisite}"},
	"psi3":       {"Psiphon Conduit برای کسانی است که اینترنت آزاد دارند و اتصالشان را با کاربران Psiphon شریک می‌شوند؛ یکی از مسیرهای ما نیست.", "Psiphon Conduit is for people with open internet who share their connection with Psiphon users; it is not one of our routes."},
	"tor1":       {"Tor Browser برای ویندوز، مک، لینوکس و اندروید: {torsite}", "Tor Browser for Windows, Mac, Linux and Android: {torsite}"},
	"tor2":       {"اگر سایت Tor بسته است: در تلگرام به {gettorbot} پیام دهید، یا به {gettormail} ایمیل بزنید و نام سیستم را بنویسید ({win}، {linux} یا {osx}). نسخهٔ دیگری از سایت: {mirror}", "If the Tor site is blocked: message {gettorbot} on Telegram, or email {gettormail} with the name of your system ({win}, {linux} or {osx}). Another copy of the site: {mirror}"},
	"tor3":       {"گوشی: Orbot برنامه‌های دیگر را از Tor رد می‌کند (اندروید و آیفون): {orbot}. روی آیفون مرورگر Onion Browser هم هست.", "Phones: Orbot sends other apps through Tor (Android and iPhone): {orbot}. On iPhone there is also the Onion Browser."},
	"tor4": {"اگر خود Tor بسته است، «پل» لازم دارد. Snowflake در Tor Browser هست (تنظیمات اتصال › پل داخلی). پل WebTunnel یا obfs4 را از {bridgebot} در تلگرام ({webtunnel} یا {obfs4})، از {bridgesite} یا با ایمیل از Gmail یا Riseup به {bridgemail} بگیرید. WebTunnel روی اینترنت همراه هم بیشتر جواب می‌دهد.",
		"If Tor itself is blocked, it needs a bridge. Snowflake is built into Tor Browser (connection settings › built-in bridge). Get WebTunnel or obfs4 bridges from {bridgebot} on Telegram ({webtunnel} or {obfs4}), from {bridgesite}, or by email from Gmail or Riseup to {bridgemail}. WebTunnel works most widely, mobile data included."},

	// part 5: questions
	"faqTitle": {"پرسش‌های رایج", "Common questions"},
	"faqToc":   {"کندی، به‌روزرسانی، اشتراک‌گذاری و آیفون", "Speed, updates, sharing and iPhone"},
	"q1":       {"چرا تونل DNS این‌قدر کند است؟", "Why is a DNS tunnel so slow?"},
	"a1": {"هر پرسش و پاسخ DNS فقط کمی داده جا می‌دهد و شبکه فقط تعداد محدودی از آن‌ها را عبور می‌دهد. این برای پیام و متن کافی است، نه برای عکس، ویدیو یا دانلود.",
		"Each DNS question and answer holds only a little data, and the network lets only so many through. That is enough for messages and text, not for pictures, video or downloads."},
	"q2": {"هیچ خطی وصل نمی‌شود. چه کنم؟", "No line connects. What now?"},
	"a2": {"دسته‌ها را یک بار دیگر از بالا امتحان کنید، هر خط ۳ بار با یک دقیقه فاصله. اگر نشد، Psiphon و Tor را امتحان کنید (بخش ۴). اگر آن‌ها هم وصل نشدند، شاید قطعی کامل است: چند ساعت بعد دوباره امتحان کنید. خط‌های این فایل تا پایان اشتراک می‌مانند، مگر سرویس شما آن‌ها را عوض کند.",
		"Go through the groups once more from the top, each line 3 times, a minute apart. If that fails, try Psiphon and Tor (part 4). If they fail too, the shutdown may be complete: try again in a few hours. The lines in this file last until your subscription ends, unless your service changes them."},
	"q3": {"این فایل خودش به‌روز می‌شود؟", "Does this file update itself?"},
	"a3": {"نه. فایلی ثابت است: هیچ‌چیز در آن به اینترنت وصل نمی‌شود یا تغییر نمی‌کند. وقتی اینترنت برگشت، از صفحهٔ اشتراک بستهٔ تازه بگیرید و این یکی را پاک کنید.",
		"No. It is a fixed file: nothing in it reaches the internet or changes. When the internet is back, get a new pack from your subscription page and delete this one."},
	"q4": {"می‌توانم این فایل را به خانواده یا دوستم بدهم؟", "Can I give this file to family or a friend?"},
	"a4": {"نه: خط‌هایش اشتراک خود شماست و هر کس فایل را داشته باشد از حجم و اشتراک شما استفاده می‌کند. Psiphon و Tor برای همه رایگان‌اند؛ دیگران را به آن‌ها راهنمایی کنید یا از پشتیبانی برایشان اشتراک جدا بخواهید.",
		"No: its lines are your own subscription, and whoever has the file uses your data and your subscription. Psiphon and Tor are free for everyone: point others to them, or ask support for a subscription of their own."},
	"q5": {"نگه داشتن این فایل روی گوشی امن است؟", "Is it safe to keep this file on my phone?"},
	"a5": {"نشانی صفحهٔ اشتراک در آن نیست، اما خط‌هایش کلید اشتراک شماست. مثل کلید نگهش دارید: روی دستگاه خودتان، نه در پوشه‌ها و فضای ابری مشترک یا گروه‌ها. اگر کس دیگری ممکن است گوشی‌تان را ببیند، بعد از وارد کردن خط‌ها در برنامه، فایل را پاک کنید.",
		"Your subscription page's address is not in it, but its lines are the key to your subscription. Keep it like a key: on your own device, not in shared folders, shared cloud storage or groups. If someone else may look through your phone, delete the file once the lines are in your app."},
	"q6": {"آیفون دارم. کدام خط‌ها به کارم می‌آید؟", "I have an iPhone. Which lines can I use?"},
	"a6": {"برنامه‌های آیفون در بخش ۱ آمده‌اند، و در هر خطِ بخش ۳ نوشته شده کدام برنامه‌ها بازش می‌کنند. برای تونل‌های DNS و پینگ شاید هنوز برنامه‌ای روی آیفون نباشد؛ پس Psiphon و Orbot را هم آماده نگه دارید.",
		"Part 1 lists the apps for iPhone, and each line in part 3 says which apps open it. The DNS and ping tunnels may have no iPhone app yet, so keep Psiphon and Orbot ready too."},
	// a6 goes on with these when the pack has such lines
	"a6local": {"خط «{label}» روی آیفون کار نمی‌کند، چون برنامهٔ دیگری روی آیفون پورتی برای Hiddify باز نمی‌کند.", "The {label} line does not work on iPhone, because no other iPhone app opens a port for Hiddify."},
	"a6via":   {"خط‌های دیگرِ «فقط Hiddify» را همین حالا در Hiddify آیفون امتحان کنید.", "Try the other Hiddify-only lines in Hiddify on your iPhone now."},
	"a6via1":  {"خط‌های «فقط Hiddify» را همین حالا در Hiddify آیفون امتحان کنید.", "Try the Hiddify-only lines in Hiddify on your iPhone now."},
	"q7":      {"چرا کنار بعضی خط‌ها نوشته «فقط Hiddify»؟", "Why do some lines say Hiddify only?"},
	"a7": {"این خط‌ها اول به شبکهٔ دیگری (WARP، Psiphon یا برنامه‌ای روی دستگاه خودتان) وصل می‌شوند و بعد به سرور. از برنامه‌هایی که خط را به‌صورت لینک می‌خوانند فقط Hiddify این کار را بلد است و بقیه این خط‌ها را نادیده می‌گیرند. Clash و sing-box همین مسیرها را فقط از راه اشتراک می‌گیرند، که در قطعی به‌روز نمی‌شود.",
		"These lines first connect to another network (WARP, Psiphon or an app on your own device), then to the server. Of the apps that read lines as links, only Hiddify can do that; the others skip these lines. Clash and sing-box get the same routes only through the subscription, which does not update during a shutdown."},
	"q8": {"چرا خطی از تونل سریع یا از Tor در این بسته نیست؟", "Why is there no quick-tunnel or Tor line in this pack?"},
	"a8": {"نشانی تونل سریع (trycloudflare.com) هر بار که سرور دوباره روشن شود عوض می‌شود، پس نسخهٔ ذخیره‌شده از کار می‌افتد؛ آن را از صفحهٔ اشتراک بگیرید. Tor داخل Hiddify پل ندارد و جایی که خود Tor بسته است (مثل ایران) بدون پل وصل نمی‌شود؛ برای Tor از Orbot یا Tor Browser با پل استفاده کنید (بخش ۴).",
		"A quick tunnel's address (trycloudflare.com) changes each time the server restarts, so a saved copy stops working; take it from your subscription page instead. Hiddify's Tor has no bridges, and where Tor itself is blocked (as in Iran) it does not connect without one; for Tor use Orbot or Tor Browser with a bridge (part 4)."},
	// what is known of the user's country (internal/regions), in the pack's second part
	"ctryTitle": {"در {country}", "In {country}"},
	"tipShutdown": {"{country} پیش‌تر اینترنت را کامل قطع کرده است. این فایل را همین حالا ذخیره کنید و برنامه‌ها را نصب کنید؛ در قطعی نه دانلود ممکن است نه به‌روزکردن اشتراک.",
		"{country} has cut the internet off entirely before. Save this file and install the apps now: in a shutdown you can neither download them nor update your subscription."},
	"tipWhitelist": {"در {country} اینترنت گاهی به فهرست سفیدی از سایت‌های داخلی محدود شده است؛ آن روزها خط‌های رلهٔ داخل کشور و کانفیگ‌های اضطراری بیشترین شانس را دارند.",
		"In {country} the internet has at times been cut down to a whitelist of domestic sites; on those days the lines through the relay inside the country and the emergency configs have the best chance."},
	"tipMobile": {"در {country} اینترنت همراه معمولاً زودتر و سخت‌تر از اینترنت خانگی قطع می‌شود؛ اگر می‌توانید با وای‌فای خانه یا محل کار امتحان کنید.",
		"In {country} mobile data is usually cut sooner and harder than home internet; if you can, try from home or office Wi-Fi."},
	"tipCDN": {"در {country} خط‌هایی که از کلادفلر می‌گذرند زیاد بسته یا کند می‌شوند؛ اول خط‌های رله را امتحان کنید.",
		"In {country} lines through Cloudflare are often blocked or slowed down; try the relay lines first."},
	"tipQUIC": {"در {country} ترافیک UDP و QUIC گاهی بسته می‌شود؛ اگر خط‌های Hysteria یا TUIC وصل نشدند، سراغ خط‌های دیگر بروید.",
		"In {country} UDP and QUIC traffic is sometimes blocked; if the Hysteria or TUIC lines do not connect, move on to the others."},

	// part 6: privacy
	"privTitle": {"حریم خصوصی و پاک کردن", "Privacy and removal"},
	"privToc":   {"در فایل چه هست و چطور پاکش کنید", "What the file holds, and how to remove it"},
	"pInT":      {"محتوای فایل", "What it holds"},
	"pIn": {"خط‌های شما، برنامه‌هایی که لازم دارید و همین راهنما؛ به‌اضافهٔ نام اشتراک، تاریخ پایان و حجم باقی‌مانده در روز ساخت. نشانی صفحهٔ اشتراک در آن نیست.",
		"Your lines, the apps you need and this guide, plus your subscription's name, end date and data left on the day it was made. Your subscription page's address is not in it."},
	"pOffT": {"بدون اینترنت", "No internet"},
	"pOff": {"هیچ‌چیز در این فایل خودبه‌خود به اینترنت وصل نمی‌شود، حتی برای فونت یا تصویر: قاعده‌ای در خود فایل جلوی هر درخواستی را می‌گیرد. فقط پیوندهایی که خودتان می‌زنید صفحه‌ای را باز می‌کنند.",
		"Nothing in this file reaches the internet on its own, not even for a font or a picture: a rule inside the file blocks every request. Only the links you tap open a page."},
	"pDelT": {"پاک کردن", "Removing it"},
	"keyDelete": {"این بسته روی دستگاه شما فقط همین فایل را می‌گذارد، و ردی در فهرست دانلودهای مرورگر یا پیامی در گفت‌وگو با ربات؛ نه کوکی و نه دادهٔ ذخیره‌شدهٔ سایت. برای پاک کردن، فایل و همان رد یا پیام را حذف کنید. هر بار بستهٔ تازه گرفتید، بستهٔ قبلی را پاک کنید. خط‌ها با پایان اشتراک از کار می‌افتند.",
		"On your device the pack leaves only this file, and a line in the browser's downloads or a message in your chat with the bot: no cookie, no saved site data. To remove it, delete the file and that line or message. Each time you get a new pack, delete the old one. The lines stop working when your subscription ends."},
	"supportT": {"پشتیبانی", "Support"},
	"support":  {"تا وقتی اینترنت باز است:", "While the internet is open:"},
	"footer":   {"ساخته‌شده برای", "Made for"},
}
