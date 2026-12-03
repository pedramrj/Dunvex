package server

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
)

// The emergency pack is one offline HTML file a user saves before an
// internet shutdown: the routes that can outlast one (DNS tunnels, the ping
// tunnel, copies through relays and through the CDN), the two lines that did
// best on their network this week, what to install and import on each device
// while that is still possible, and how to reach Psiphon and Tor, which do
// not depend on the subscription.
//
// It is made to be opened later with no network at all. Everything is in the
// file: no fonts, pictures or scripts to fetch, and a Content-Security-Policy
// inside it forbids every request. It reads fine without JavaScript (the
// Files app on iOS shows HTML in a viewer that runs none); the copy buttons
// are its only script. The server sends it as a download that no cache keeps,
// and only to a user whose subscription is live. The profiles in it are
// static: nothing in the file updates itself or probes the lines.

// emergencySetting turns the pack on or off: on unless set to "false".
const emergencySetting = "sub_emergency"

func (s *Server) emergencyOn() bool { return s.St.GetSetting(emergencySetting, "true") != "false" }

// packOrder is the pack's sections, in the order to try them: the fast lines
// while they last, then the slow routes that outlast them.
var packOrder = []string{"", "relay", "cdn", "dns", "ping"}

// packCaps is the most lines of each kind the pack carries, best for the
// user's network first: a second and a third try, in a file that stays small.
var packCaps = map[string]int{"": 2, "relay": 4, "cdn": 4, "dns": 6, "ping": 2}

// packKind is the shutdown route a config is: a DNS tunnel (XDNS, dnstt,
// Slipstream, VayDNS), the ping tunnel, a copy through a relay or through the
// CDN, or "" for an everyday line.
func packKind(c ConfigEntry, p *protocol.Preset) string {
	switch {
	case protocol.DNSRouted(p):
		return "dns"
	case protocol.IsXICMP(p):
		return "ping"
	case c.RelayID != 0:
		return "relay"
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
	Name template.HTML
	Apps []packApp
	Note template.HTML
}

// packLine is one line of the pack.
type packLine struct {
	ID, Name, Proto string
	Apps            template.HTML // the apps that take it, and how
	Note            string        // the details an app without links needs typed in
	Link            string        // the link, or a file config's whole text
	File            string        // a file config's name (.conf, .ovpn)
	Download        template.URL  // that file as a data: address, which its link saves
	QR              template.HTML
	Why             string // how it did on the user's network this week
}

// packGroup is one section of lines.
type packGroup struct {
	Title, Tag, Desc template.HTML
	Warn             bool
	Lines            []packLine
}

// packNeeds is which kinds of app the pack's lines need.
type packNeeds struct {
	xray    bool // XDNS and the ping tunnel: apps on Xray
	general bool // ordinary links (VLESS, Trojan…)
	slip    bool // slipnet:// profiles (dnstt, Slipstream, VayDNS, SSH)
	open    bool // an open DNS tunnel, typed into DNSTT.XYZ by hand
	ssh     bool
	conf    bool // AmneziaWG .conf files
	ovpn    bool // OpenVPN .ovpn files
	slow    bool // any DNS or ping tunnel (no iPhone app is known for them)
}

//go:embed emergency.html
var packHTML string

//go:embed emergency.css
var packCSS string

//go:embed emergency.js
var packJS string

var packTmpl = template.Must(template.New("pack").Parse(packHTML))

// packCSP lets the file run its own style and script and nothing else: no
// request leaves it, whatever is in it.
var packCSP = "default-src 'none'; style-src '" + cspHash(packCSS) + "'; script-src '" + cspHash(packJS) +
	"'; base-uri 'none'; form-action 'none'"

func cspHash(s string) string {
	h := sha256.Sum256([]byte(s))
	return "sha256-" + base64.StdEncoding.EncodeToString(h[:])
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
	l := pageLang{}
	switch q := r.URL.Query().Get("lang"); q {
	case "en", "fa":
		l.en = q == "en" // no cookie is set: the download changes nothing on the page
	default:
		if c, err := r.Cookie(pageLangCookie); err == nil {
			l.en = c.Value == "en"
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

// EmergencyPack is u's pack for the Telegram bot, in English when en: its
// file name and the file. ok is false when the pack is off or u's
// subscription is not live.
func (s *Server) EmergencyPack(u *store.User, en bool) (name string, page []byte, ok bool) {
	now := time.Now()
	if u == nil || !s.emergencyOn() || blockedReason(u, now.Unix()) != "" {
		return "", nil, false
	}
	page, err := s.renderPack(nil, u, pageLang{en: en}, now)
	if err != nil {
		return "", nil, false
	}
	return packFileName(s.St.GetSetting("sub_title", "Dunvex"), now), page, true
}

// renderPack draws u's pack in l. r is the visit it is for, or nil (the bot):
// the lines are then ranked by the network of the user's newest device.
func (s *Server) renderPack(r *http.Request, u *store.User, l pageLang, now time.Time) ([]byte, error) {
	T := packTexts(l)
	ranks, why := s.rankReasons(r, u, l)
	byKind := map[string][]packLine{}
	var need packNeeds
	n := 0
	for _, c := range s.orderedConfigs(r, u) {
		p := protocol.Get(c.Preset)
		if p == nil {
			continue
		}
		kind := packKind(c, p)
		if kind == "" && (strings.HasPrefix(c.Link, "tg://") || strings.HasPrefix(c.Link, "slipnet://")) {
			continue // an everyday line is one a VPN app imports
		}
		if len(byKind[kind]) >= packCaps[kind] {
			continue
		}
		ln := packLine{ID: fmt.Sprintf("l%d", n), Name: c.Name, Proto: p.Name, Link: c.Link, Note: c.Note}
		n++
		qr := func() {
			if svg := QRSVG(c.Link); strings.Contains(svg, "<path") { // none for a link too long for a code
				ln.QR = template.HTML(svg)
			}
		}
		switch {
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
		case strings.HasPrefix(c.Link, "ssh://"):
			need.ssh = true
			ln.Apps = packEsc(l.t("sshHint"))
			qr()
		case strings.HasPrefix(c.Link, "tg://"):
			ln.Apps = T["aTg"]
			qr()
		case kind == "dns": // XDNS (the other DNS tunnels are SlipNet profiles)
			need.xray = true
			ln.Apps = T["aXdns"]
			qr()
		case kind == "ping":
			need.xray = true
			ln.Apps = T["aPing"]
			qr()
		default:
			need.general = true
			ln.Apps = T["aLink"]
			qr()
		}
		if kind == "dns" || kind == "ping" {
			need.slow = true
		}
		if rk, ok := ranks[pathKey{c.InboundID, c.RelayID}]; ok {
			ln.Why = why(rk)
		}
		byKind[kind] = append(byKind[kind], ln)
	}

	var groups []packGroup
	survival := 0
	for _, kind := range packOrder {
		lines := byKind[kind]
		if len(lines) == 0 {
			continue
		}
		if kind != "" {
			survival += len(lines)
		}
		k := kind
		if k == "" {
			k = "day"
		}
		g := packGroup{Title: T["g_"+k], Tag: T["t_"+k], Desc: T["d_"+k], Warn: kind == "", Lines: lines}
		if kind == "" && len(ranks) == 0 {
			g.Desc = T["d_day0"] // nothing is known about their network yet
		}
		groups = append(groups, g)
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
	data := map[string]any{
		"L": l.code(), "Dir": l.dir(), "T": T, "CSP": packCSP,
		"CSS": template.CSS(packCSS), "JS": template.JS(packJS),
		"Title": s.St.GetSetting("sub_title", "Dunvex"), "User": u.Name,
		"Built": l.date(now), "Ends": ends, "Left": left,
		"Groups": groups, "Survival": survival,
		"Steps":   []template.HTML{T["step1"], T["step2"], T["step3"], T["step4"]},
		"Devices": packDevices(need, T),
		"Rules":   []template.HTML{T["rule1"], T["rule2"], T["rule3"], T["rule4"], T["rule5"], T["rule6"]},
		"Psiphon": []template.HTML{T["psi1"], T["psi2"], T["psi3"]},
		"Tor":     []template.HTML{T["tor1"], T["tor2"], T["tor3"], T["tor4"]},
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

// packDevices is what to install on each kind of device, for the lines the
// pack carries, plus Psiphon and Tor, which every device gets.
func packDevices(need packNeeds, T map[string]template.HTML) []packDevice {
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
	var (
		slipNet  = packApp{"SlipNet", T["fSlipNet"], []packLink{{"github.com/anonvector/SlipNet", "https://github.com/anonvector/SlipNet/releases"}, {"t.me/SlipNet_app", "https://t.me/SlipNet_app"}}}
		dnsttXYZ = packApp{"DNSTT.XYZ", T["fDnsttXYZ"], nil}
		amnezia  = packApp{"AmneziaVPN", T["fAmnezia"], at("https://amnezia.org/")}
		openVPN  = packApp{"OpenVPN Connect", T["fOpenVPN"], at("https://openvpn.net/client/")}
		psiphon  = packApp{"Psiphon", T["fPsiphon"], at("https://psiphon.ca/")}
		orbot    = packApp{"Orbot", T["fOrbot"], at("https://orbot.app/")}
	)
	var android, iphone, desk []packApp
	if need.xray || need.general {
		android = append(android, packApp{"v2rayNG", T["fXray"], at(appGet["v2rayNG"]["android"])})
		desk = append(desk, packApp{"v2rayN", T["fXray"], at("https://github.com/2dust/v2rayN/releases/latest")})
	}
	if need.general || need.ssh {
		android = append(android, packApp{"Hiddify", T["fHiddify"], at(appGet["Hiddify"]["android"])})
		iphone = append(iphone, packApp{"Hiddify", T["fHiddify"], at(appGet["Hiddify"]["ios"])})
		desk = append(desk, packApp{"Hiddify", T["fHiddify"], at(appGet["Hiddify"]["desk"])})
	}
	if need.general {
		iphone = append(iphone, packApp{"Streisand", T["fPlain"], at(appGet["Streisand"]["ios"])})
	}
	if need.slip {
		android = append(android, slipNet)
	}
	if need.open {
		android = append(android, dnsttXYZ)
		desk = append(desk, dnsttXYZ)
	}
	if need.conf {
		android, iphone, desk = append(android, amnezia), append(iphone, amnezia), append(desk, amnezia)
	}
	if need.ovpn {
		android, iphone, desk = append(android, openVPN), append(iphone, openVPN), append(desk, openVPN)
	}
	android = append(android, psiphon, orbot)
	iphone = append(iphone, psiphon, orbot)
	desk = append(desk, psiphon, packApp{"Tor Browser", T["fTor"], at("https://www.torproject.org/download/")})
	out := []packDevice{{Name: T["android"], Apps: android}, {Name: T["iphone"], Apps: iphone}, {Name: T["desk"], Apps: desk}}
	if need.slow {
		out[1].Note = T["iosSlow"]
	}
	return out
}

// packEsc is text made safe for the pack's HTML.
func packEsc(s string) template.HTML { return template.HTML(template.HTMLEscapeString(s)) }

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

// packTexts is the pack's texts in l, escaped, with their links in place.
func packTexts(l pageLang) map[string]template.HTML {
	i := 0
	if l.en {
		i = 1
	}
	out := make(map[string]template.HTML, len(packText))
	for k, v := range packText {
		out[k] = template.HTML(packTokens.Replace(template.HTMLEscapeString(v[i])))
	}
	return out
}

// packText is the pack's own texts: {Persian, English}.
var packText = map[string][2]string{
	"title":     {"بستهٔ اضطراری", "Emergency pack"},
	"made":      {"ساخته‌شده:", "Made"},
	"ends":      {"پایان اشتراک:", "Subscription ends"},
	"left":      {"حجم باقی‌مانده:", "Data left"},
	"noEnd":     {"بدون تاریخ پایان", "no end date"},
	"unlimited": {"نامحدود", "unlimited"},
	"keyTitle":  {"این فایل کلید اشتراک شماست.", "This file is the key to your subscription."},
	"keyBody": {"هر کسی آن را داشته باشد می‌تواند از اشتراک شما استفاده کند. آن را برای کسی نفرستید، در گروه‌ها نگذارید و در پوشهٔ مشترک نگه ندارید.",
		"Anyone who has it can use your subscription. Do not send it to anyone, post it in a group or keep it in a shared folder."},
	"keyDelete": {"این بسته روی دستگاه شما فقط همین فایل را می‌گذارد، و ردی در فهرست دانلودهای مرورگر یا پیامی در گفت‌وگو با ربات؛ نه کوکی و نه دادهٔ ذخیره‌شدهٔ سایت. برای پاک کردن، فایل و همان رد یا پیام را حذف کنید. هر بار بستهٔ تازه گرفتید، بستهٔ قبلی را پاک کنید. خط‌ها با پایان اشتراک از کار می‌افتند.",
		"On your device the pack leaves only this file, and a line in the browser's downloads or a message in your chat with the bot: no cookie, no saved site data. To remove it, delete the file and that line or message. Each time you get a new pack, delete the old one. The lines stop working when your subscription ends."},

	"prepTitle": {"۱. همین حالا آماده شوید", "1. Get ready now"},
	"prepIntro": {"تا اینترنت باز است این کارها را انجام دهید؛ در قطعی دیگر نمی‌شود برنامه نصب کرد.", "Do this while the internet is still open: in a shutdown you can no longer install apps."},
	"step1":     {"برنامه‌های دستگاهتان را از فهرست پایین نصب کنید و هر کدام را یک بار باز کنید.", "Install the apps listed below for your device, and open each one once."},
	"step2":     {"خط‌های بخش ۳ را در آن‌ها وارد کنید و هر کدام را یک بار امتحان کنید.", "Import the lines in part 3 into them, and try each one once."},
	"step3": {"به‌روزرسانی خودکار برنامه‌ها و سیستم و پشتیبان‌گیری خودکار (عکس‌ها، پیام‌رسان‌ها) را خاموش کنید؛ در قطعی همین‌ها مسیر کند را پر می‌کنند.",
		"Turn off automatic app and system updates and automatic backups (photos, messengers): in a shutdown they would fill a slow route."},
	"step4":   {"این فایل را در Files یا Downloads نگه دارید و یک نسخه هم روی دستگاه دیگر خودتان داشته باشید.", "Keep this file in Files or Downloads, and a copy on another device of your own."},
	"android": {"اندروید", "Android"},
	"iphone":  {"آیفون و آیپد", "iPhone and iPad"},
	"desk":    {"ویندوز و مک", "Windows and Mac"},
	"iosSlow": {"برای تونل‌های DNS و پینگ این بسته شاید هنوز برنامه‌ای روی آیفون نباشد. اگر برنامهٔ شما آن‌ها را وارد کرد، همین حالا امتحانشان کنید؛ وگرنه Psiphon و Orbot را آماده نگه دارید.",
		"The DNS and ping tunnels in this pack may have no iPhone app yet. If your app imports them, try them now; if not, keep Psiphon and Orbot ready."},
	"fXray":     {"برای خط‌های معمولی و تونل‌های XDNS و پینگ", "for ordinary lines and the XDNS and ping tunnels"},
	"fHiddify":  {"برای خط‌های معمولی، رله، CDN و SSH", "for ordinary, relay, CDN and SSH lines"},
	"fPlain":    {"برای خط‌های معمولی، رله و CDN", "for ordinary, relay and CDN lines"},
	"fSlipNet":  {"برای تونل‌های dnstt، Slipstream و VayDNS. فقط از گیت‌هاب یا کانال تلگرام خودش بگیرید؛ نسخه‌های فروشگاه‌ها از سازنده‌اش نیستند.", "for the dnstt, Slipstream and VayDNS tunnels. Get it only from its GitHub or its Telegram channel: copies in app stores are not from its maker."},
	"fDnsttXYZ": {"برای تونل‌های باز، با مشخصاتی که دستی وارد می‌کنید", "for open tunnels, with details you type in by hand"},
	"fAmnezia":  {"برای فایل‌های .conf", "for the .conf files"},
	"fOpenVPN":  {"برای فایل‌های .ovpn", "for the .ovpn files"},
	"fPsiphon":  {"جدا از اشتراک شما؛ بخش ۴ را ببینید", "apart from your subscription; see part 4"},
	"fOrbot":    {"Tor برای گوشی، جدا از اشتراک شما؛ بخش ۴ را ببینید", "Tor for phones, apart from your subscription; see part 4"},
	"fTor":      {"جدا از اشتراک شما؛ بخش ۴ را ببینید", "apart from your subscription; see part 4"},

	"useTitle": {"۲. هنگام قطعی", "2. During a shutdown"},
	"rule1": {"دسته‌های بخش ۳ را از بالا به ترتیب امتحان کنید؛ هر خط حداکثر ۳ بار، با یک دقیقه فاصله. اگر اولین خط یک دسته ۳ بار وصل نشد، سراغ دستهٔ بعدی بروید: خط‌های یک دسته معمولاً با هم از کار می‌افتند.",
		"Try the groups of part 3 in order, from the top: each line at most 3 times, one minute apart. If the first line of a group fails 3 times, go on to the next group: the lines of one group usually stop together."},
	"rule2": {"اگر هیچ سایت خارجی باز نمی‌شود، مستقیم سراغ تونل‌های DNS بروید.", "If no site abroad opens at all, go straight to the DNS tunnels."},
	"rule3": {"هر بار فقط یک دستگاه و یک برنامه را وصل کنید. در این مسیرها «تست همه» یا «Real delay» برنامه را نزنید: هم‌زمان به همهٔ خط‌ها وصل می‌شود.",
		"Connect one device and one app at a time. Do not use the app's “test all” or “real delay” on these routes: it connects to every line at once."},
	"rule4": {"منتظر سرعت کم باشید: تونل‌های DNS و پینگ برای پیام و متن‌اند، نه ویدیو، تماس تصویری یا دانلود. دانلود خودکار عکس و ویدیو را در پیام‌رسان‌ها خاموش کنید.",
		"Expect it to be slow: the DNS and ping tunnels are for messages and text, not video, video calls or downloads. Turn off automatic photo and video downloads in your messengers."},
	"rule5": {"در قطعی اشتراک را در برنامه به‌روز نکنید: به سرور نمی‌رسد و خط‌های این فایل از قبل در برنامه هستند.",
		"During a shutdown, do not update the subscription in your apps: it cannot reach the server, and the lines in this file are already in the app."},
	"rule6": {"وقتی اینترنت برگشت، بستهٔ تازه بگیرید: خط‌ها عوض می‌شوند.", "When the internet is back, get a new pack: the lines change."},

	"routesTitle": {"۳. خط‌ها، به ترتیب امتحان", "3. The lines, in the order to try them"},
	"noRoutes": {"سرویس شما فعلاً هیچ مسیر مخصوص قطعی ندارد (تونل DNS، تونل پینگ، رله یا CDN)، پس در قطعی شاید هیچ‌کدام از خط‌های این بسته کار نکند. از پشتیبانی بپرسید و Psiphon و Tor را آماده کنید.",
		"Your service has no shutdown routes yet (no DNS tunnel, ping tunnel, relay or CDN copy), so in a shutdown none of the lines in this pack may work. Ask support, and get Psiphon and Tor ready."},
	"g_day":   {"خط‌های روزمره", "Everyday lines"},
	"t_day":   {"شاید در قطعی کار نکند", "may not work in a shutdown"},
	"d_day":   {"دو خطی که این هفته روی شبکهٔ شما از بقیه بهتر کار کرده‌اند. تا وقتی اینترنت بین‌المللی باز است، سریع‌ترین راه همین‌هاست.", "The two lines that did best on your network this week. While the international internet is open, they are the fastest way."},
	"d_day0":  {"دو تا از خط‌های همیشگی شما. تا وقتی اینترنت بین‌المللی باز است، سریع‌ترین راه همین‌هاست.", "Two of your everyday lines. While the international internet is open, they are the fastest way."},
	"g_relay": {"از راه رله", "Through a relay"},
	"t_relay": {"سریع", "fast"},
	"d_relay": {"از یک سرور واسط رد می‌شود. وقتی راه مستقیم به سرورهای خارج بسته است، گاهی هنوز کار می‌کند.", "Goes through a middle server. When the direct way to servers abroad is blocked, it sometimes still works."},
	"g_cdn":   {"از راه CDN", "Through the CDN"},
	"t_cdn":   {"سریع", "fast"},
	"d_cdn":   {"از شبکهٔ CDN رد می‌شود و نشانی سرور را پنهان می‌کند. در فیلترینگ شدید اغلب کار می‌کند؛ در قطعی کامل معمولاً نه.", "Goes through a CDN, which hides the server's address. It often works under heavy filtering; usually not in a full shutdown."},
	"g_dns":   {"تونل‌های DNS", "DNS tunnels"},
	"t_dns":   {"خیلی کند", "very slow"},
	"d_dns":   {"ترافیک داخل درخواست‌های DNS پنهان می‌شود. در قطعی‌های گذشته گاهی تنها راهی بود که هنوز کار می‌کرد. فقط برای پیام و متن.", "Traffic hidden inside DNS queries. In past shutdowns it was sometimes the only thing that still worked. For messages and text only."},
	"g_ping":  {"تونل پینگ", "Ping tunnel"},
	"t_ping":  {"کندترین", "slowest"},
	"d_ping":  {"برای وقتی که فقط پینگ کار می‌کند. کندترین راه است و روی گوشی هنوز کامل آزموده نشده.", "For when only ping still works. The slowest route, and not yet fully tested on phones."},

	"aXdns":  {"در v2rayNG (اندروید)، v2rayN (ویندوز) یا برنامهٔ دیگری بر پایهٔ Xray: لینک را وارد کنید یا کد QR را اسکن کنید.", "In v2rayNG (Android), v2rayN (Windows) or another Xray-based app: import the link or scan the QR code."},
	"aPing":  {"در برنامه‌ای بر پایهٔ Xray نسخهٔ ۲۶٫۳ یا جدیدتر (مثل v2rayNG یا v2rayN): لینک را وارد کنید یا کد QR را اسکن کنید.", "In an app on Xray 26.3 or newer (such as v2rayNG or v2rayN): import the link or scan the QR code."},
	"aConf":  {"فایل را در برنامهٔ AmneziaVPN یا AmneziaWG وارد کنید، یا کد QR را با آن اسکن کنید.", "Import the file in the AmneziaVPN or AmneziaWG app, or scan the QR code with it."},
	"aTg":    {"پروکسی تلگرام: لینک را روی دستگاهی باز کنید که تلگرام دارد.", "A Telegram proxy: open the link on a device that has Telegram."},
	"aLink":  {"در Hiddify، v2rayNG، Streisand یا برنامهٔ مشابه: لینک را وارد کنید یا کد QR را اسکن کنید.", "In Hiddify, v2rayNG, Streisand or a similar app: import the link or scan the QR code."},
	"link":   {"لینک", "Link"},
	"copy":   {"کپی", "Copy"},
	"copied": {"کپی شد", "Copied"},
	"save":   {"ذخیرهٔ فایل", "Save the file"},
	"qr":     {"کد QR", "QR code"},

	"toolsTitle": {"۴. Psiphon و Tor، جدا از اشتراک شما", "4. Psiphon and Tor, apart from your subscription"},
	"toolsIntro": {"این دو به سرورهای ما وابسته نیستند و اگر همهٔ خط‌ها بسته شدند، راه دیگری‌اند. همین حالا نصبشان کنید؛ در قطعی کامل شاید آن‌ها هم کار نکنند.", "These two do not depend on our servers, so they are another way if every line is blocked. Install them now; in a full shutdown they may not work either."},
	"psi1":       {"اندروید و ویندوز: یک ایمیل خالی به {psimail} بفرستید؛ پاسخ با لینک دانلود از {psireply} می‌آید (پوشهٔ اسپم را هم ببینید).", "Android and Windows: send an empty email to {psimail}; the reply with download links comes from {psireply} (look in spam too)."},
	"psi2":       {"آیفون: Psiphon را از App Store نصب کنید. سایت رسمی: {psisite}", "iPhone: install Psiphon from the App Store. Official site: {psisite}"},
	"psi3":       {"Psiphon Conduit برای کسانی است که اینترنت آزاد دارند و اتصالشان را با کاربران Psiphon شریک می‌شوند؛ یکی از مسیرهای ما نیست.", "Psiphon Conduit is for people with open internet who share their connection with Psiphon users; it is not one of our routes."},
	"tor1":       {"Tor Browser برای ویندوز، مک، لینوکس و اندروید: {torsite}", "Tor Browser for Windows, Mac, Linux and Android: {torsite}"},
	"tor2":       {"اگر سایت Tor بسته است: در تلگرام به {gettorbot} پیام دهید، یا به {gettormail} ایمیل بزنید و نام سیستم را بنویسید ({win}، {linux} یا {osx}). نسخهٔ دیگری از سایت: {mirror}", "If the Tor site is blocked: message {gettorbot} on Telegram, or email {gettormail} with the name of your system ({win}, {linux} or {osx}). Another copy of the site: {mirror}"},
	"tor3":       {"گوشی: Orbot برنامه‌های دیگر را از Tor رد می‌کند (اندروید و آیفون): {orbot}. روی آیفون مرورگر Onion Browser هم هست.", "Phones: Orbot sends other apps through Tor (Android and iPhone): {orbot}. On iPhone there is also the Onion Browser."},
	"tor4": {"اگر خود Tor بسته است، «پل» لازم دارد. Snowflake در Tor Browser هست (تنظیمات اتصال › پل داخلی). پل WebTunnel یا obfs4 را از {bridgebot} در تلگرام ({webtunnel} یا {obfs4})، از {bridgesite} یا با ایمیل از Gmail یا Riseup به {bridgemail} بگیرید. WebTunnel روی اینترنت همراه هم بیشتر جواب می‌دهد.",
		"If Tor itself is blocked, it needs a bridge. Snowflake is built into Tor Browser (connection settings › built-in bridge). Get WebTunnel or obfs4 bridges from {bridgebot} on Telegram ({webtunnel} or {obfs4}), from {bridgesite}, or by email from Gmail or Riseup to {bridgemail}. WebTunnel works most widely, mobile data included."},

	"support": {"پشتیبانی (تا وقتی اینترنت باز است):", "Support (while the internet is open):"},
	"footer":  {"ساخته‌شده برای", "Made for"},
}
