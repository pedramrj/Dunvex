// Package notice serves the pages users see instead of a failed web page: a
// site the panel blocks for them, a plan that ran out, or a site on a threat
// list (the security warning). The cores send such a user's plain-HTTP
// requests to a loopback port here (any host, any path); HTTPS to blocked
// sites is cut at once, so a browser that tried HTTPS first falls back to HTTP
// and lands on the page. Everything the page needs is inside it: it opens even
// when nothing else does.
package notice

import (
	_ "embed"
	"encoding/base64"
	"html/template"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/pedramrj/dunvex/internal/util"
)

//go:embed page.html
var pageHTML string

//go:embed emblem.webp
var emblem []byte

//go:embed estedad.woff2
var font []byte

var (
	page      = template.Must(template.New("notice").Parse(pageHTML))
	emblemB64 = base64.StdEncoding.EncodeToString(emblem)
	fontB64   = base64.StdEncoding.EncodeToString(font)
)

// Version is the running build, signed at the foot of every page: main sets
// it before anything is served, so a page shows the version that serves it.
var Version = "dev"

// Kinds of notice.
const (
	Blocked = "blocked" // a site the panel blocks for this user
	Ended   = "ended"   // the user's time or data ran out
	Warning = "warning" // a site on a threat list
)

// Brand is what the page is signed with: the panel's name, and where a user
// whose plan ended can recharge or ask for help.
type Brand struct {
	Title   string
	Shop    string
	Support string
}

type texts struct{ code, headline, body, shop, support, foot string }

var words = map[string]map[string]texts{
	"fa": {
		Blocked: {"ACCESS BLOCKED · 451", "این صفحه در دسترس نیست", "دسترسی به این وب‌سایت از این اتصال امکان‌پذیر نیست. اگر فکر می‌کنید اشتباهی پیش آمده، با پشتیبانی در تماس باشید.", "", "پشتیبانی", "محافظت‌شده توسط"},
		Ended:   {"PLAN ENDED · 402", "اشتراک شما به پایان رسیده", "زمان یا حجم اشتراکتان تمام شده است. برای ادامه، اشتراک را تمدید یا شارژ کنید؛ اتصال بلافاصله برمی‌گردد.", "تمدید و شارژ", "پشتیبانی", "سرویس"},
		Warning: {"SECURITY WARNING", "این سایت ممکن است خطرناک باشد", "", "", "پشتیبانی", "محافظت‌شده توسط"},
	},
	"en": {
		Blocked: {"ACCESS BLOCKED · 451", "This page isn't available", "This website can't be opened on this connection. If you think this is a mistake, contact support.", "", "Support", "Protected by"},
		Ended:   {"PLAN ENDED · 402", "Your plan has ended", "Your time or data has run out. Renew or recharge to continue; you're back online right away.", "Renew & recharge", "Support", "Service by"},
		Warning: {"SECURITY WARNING", "This site may be dangerous", "", "", "Support", "Protected by"},
	},
}

// language picks fa or en from the browser (fa when it says nothing), or ?lang=.
func language(r *http.Request) (lang, dir string) {
	lang, dir = "en", "ltr"
	if al := strings.ToLower(r.Header.Get("Accept-Language")); al == "" || strings.HasPrefix(al, "fa") || strings.Contains(al, ",fa") {
		lang, dir = "fa", "rtl"
	}
	switch r.URL.Query().Get("lang") {
	case "fa":
		lang, dir = "fa", "rtl"
	case "en":
		lang, dir = "en", "ltr"
	}
	return
}

func brandOf(brand func() Brand) Brand {
	b := Brand{Title: "Dunvex"}
	if brand != nil {
		b = brand()
	}
	if strings.TrimSpace(b.Title) == "" {
		b.Title = "Dunvex"
	}
	return b
}

func hostOf(r *http.Request) string {
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return host
}

func headers(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex")
}

// Handler serves the notice of kind for any host and path (the warning page
// needs the guard: see Server).
func Handler(kind string, brand func() Brand) http.Handler {
	if kind == Warning {
		s := &Server{}
		s.brand.Store(brand)
		return s.warnHandler()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b := brandOf(brand)
		lang, dir := language(r)
		t := words[lang][kind]
		if t.headline == "" || kind == Warning {
			kind, t = Blocked, words[lang][Blocked]
		}
		accent, big, shop := "#ff4d6d", "451", ""
		if kind == Ended {
			accent, big, shop = "#35e0ff", "402", b.Shop
		}
		host := hostOf(r)
		if counted(r) {
			countHit(kind, host)
		}
		if kind == Ended || r.URL.Query().Get("preview") != "" {
			host = ""
		}
		headers(w)
		page.Execute(w, map[string]any{
			"Kind": kind, "Lang": lang, "Dir": dir, "Brand": b.Title, "Accent": template.CSS(accent),
			"Code": t.code, "Headline": t.headline, "Body": t.body, "Host": host,
			"Shop": safeURL(shop), "ShopLabel": t.shop, "Support": safeURL(b.Support), "SupportLabel": t.support, "Foot": t.foot,
			"Emblem": emblemB64, "Font": fontB64, "Big": big, "Version": util.VersionLabel(Version),
		})
	})
}

// safeURL keeps only web links (a support link may also be a Telegram one).
func safeURL(u string) template.URL {
	u = strings.TrimSpace(u)
	if strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "tg://") {
		return template.URL(u)
	}
	return ""
}

// Config is what the notice server listens on and answers with.
type Config struct {
	Blocked, Ended, Guard string // loopback host:port of each page, "" when off
	Brand                 func() Brand
	Threats               Threats // the security warning's lists (nil: no warning)
}

// Server listens on the loopback ports the cores send users to.
type Server struct {
	mu    sync.Mutex
	addrs [3]string
	srv   []*http.Server
	lns   []net.Listener

	brand   atomicValue[func() Brand]
	threats atomicValue[Threats]
	guard   guardState
}

// Apply makes the server listen where cfg says, moving when the addresses
// change; the brand and the lists are taken over at once either way.
func (s *Server) Apply(cfg Config) {
	s.brand.Store(cfg.Brand)
	s.threats.Store(cfg.Threats)
	s.mu.Lock()
	defer s.mu.Unlock()
	addrs := [3]string{cfg.Blocked, cfg.Ended, cfg.Guard}
	if s.addrs == addrs {
		return
	}
	for _, h := range s.srv {
		h.Close()
	}
	for _, l := range s.lns {
		l.Close()
	}
	s.srv, s.lns, s.addrs = nil, nil, addrs
	brand := func() Brand {
		if f := s.brand.Load(); f != nil {
			return f()
		}
		return Brand{}
	}
	for i, addr := range addrs[:2] {
		if addr == "" {
			continue
		}
		kind := Blocked
		if i == 1 {
			kind = Ended
		}
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			continue
		}
		h := &http.Server{Handler: Handler(kind, brand), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second}
		s.srv = append(s.srv, h)
		go h.Serve(ln)
	}
	if addrs[2] != "" {
		if ln, err := net.Listen("tcp", addrs[2]); err == nil {
			h := &http.Server{Handler: s.warnHandler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second}
			s.srv = append(s.srv, h)
			s.lns = append(s.lns, ln)
			go s.serveGuard(ln, h)
		}
	}
}

// Close stops listening.
func (s *Server) Close() { s.Apply(Config{}) }

// atomicValue is a value read by the handlers while Apply replaces it.
type atomicValue[T any] struct {
	mu sync.RWMutex
	v  T
}

func (a *atomicValue[T]) Store(v T) { a.mu.Lock(); a.v = v; a.mu.Unlock() }
func (a *atomicValue[T]) Load() T   { a.mu.RLock(); defer a.mu.RUnlock(); return a.v }
