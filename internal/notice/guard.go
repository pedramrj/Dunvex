package notice

// The security warning. The cores send every connection to a site on a threat
// list to one loopback port here. A web page (plain HTTP) gets the warning
// with the reason; a user who reads it and chooses to go on gets the site
// through this server from then on (a cookie in that browser). An encrypted
// connection (TLS) cannot be shown a page: it is closed until someone chose to
// go on to that site in the last minutes, then passed through untouched.

import (
	"bufio"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"html/template"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/pedramrj/dunvex/internal/util"
)

// Threats is what the warning needs from the threat lists and the settings.
type Threats interface {
	// Flagged says why host is warned about: the list ("threats", "fake",
	// "custom") and the listed name host falls under; "", "" when it is not.
	Flagged(host string) (list, domain string)
	Trusted(host string) bool // the owner trusts it: never warned
	Strict() bool             // nobody may go on
	Minutes() int             // how long a choice to go on lasts
	Calm() bool               // the quieter page
}

// GoPath is where the warning page posts a choice to go on.
const GoPath = "/__dunvex/go"

const cookieName = "__dvx_go"

// guardState remembers who chose to go on.
type guardState struct {
	once   sync.Once
	secret []byte
	mu     sync.Mutex
	until  map[string]time.Time // listed name → end of a choice to go on (encrypted connections)
}

func (g *guardState) key() []byte {
	g.once.Do(func() {
		g.secret = make([]byte, 32)
		rand.Read(g.secret)
	})
	return g.secret
}

func (g *guardState) sign(parts ...string) string {
	m := hmac.New(sha256.New, g.key())
	m.Write([]byte(strings.Join(parts, "|")))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil)[:18])
}

// allow lets encrypted connections to domain through for a while.
func (g *guardState) allow(domain string, d time.Duration) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.until == nil {
		g.until = map[string]time.Time{}
	}
	now := time.Now()
	for k, t := range g.until {
		if now.After(t) {
			delete(g.until, k)
		}
	}
	g.until[domain] = now.Add(d)
}

func (g *guardState) allowed(domain string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return time.Now().Before(g.until[domain])
}

// token is what the warning page carries to prove the choice came from it.
func (g *guardState) token(domain string, now time.Time) string {
	ts := strconv.FormatInt(now.Unix(), 10)
	return ts + "." + g.sign("go", domain, ts)
}

// tokenOK accepts a token at least a few seconds old (the page makes the user
// wait) and at most half an hour.
func (g *guardState) tokenOK(t, domain string) bool {
	ts, sig, ok := strings.Cut(t, ".")
	if !ok {
		return false
	}
	at, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return false
	}
	age := time.Now().Unix() - at
	return age >= 3 && age <= 1800 && hmac.Equal([]byte(sig), []byte(g.sign("go", domain, ts)))
}

func (g *guardState) cookie(domain string, until time.Time) string {
	exp := strconv.FormatInt(until.Unix(), 10)
	return exp + "." + g.sign("ck", domain, exp)
}

func (g *guardState) cookieOK(v, domain string) bool {
	exp, sig, ok := strings.Cut(v, ".")
	if !ok {
		return false
	}
	at, err := strconv.ParseInt(exp, 10, 64)
	return err == nil && time.Now().Unix() < at && hmac.Equal([]byte(sig), []byte(g.sign("ck", domain, exp)))
}

// ---------------------------------------------------------------- the port

// serveGuard takes connections on the guard port: TLS ones are passed through
// or closed, the rest are web requests for h.
func (s *Server) serveGuard(ln net.Listener, h *http.Server) {
	hl := &connListener{addr: ln.Addr(), ch: make(chan net.Conn), done: make(chan struct{})}
	go h.Serve(hl)
	for {
		c, err := ln.Accept()
		if err != nil {
			hl.Close()
			return
		}
		go s.route(c, hl)
	}
}

func (s *Server) route(c net.Conn, hl *connListener) {
	c.SetReadDeadline(time.Now().Add(15 * time.Second))
	br := bufio.NewReader(c)
	b, err := br.Peek(1)
	if err != nil {
		c.Close()
		return
	}
	pc := &peekedConn{Conn: c, r: br}
	if b[0] == 0x16 { // a TLS handshake
		s.passTLS(pc)
		return
	}
	c.SetReadDeadline(time.Time{})
	if !hl.push(pc) {
		c.Close()
	}
}

var errStop = errors.New("stop")

// passTLS reads the site's name from the handshake and passes the connection
// through when someone chose to go on to that site (or the owner trusts it).
func (s *Server) passTLS(c net.Conn) {
	defer c.Close()
	rec := &recorder{Conn: c}
	var sni string
	tls.Server(rec, &tls.Config{GetConfigForClient: func(h *tls.ClientHelloInfo) (*tls.Config, error) {
		sni = h.ServerName
		return nil, errStop
	}}).Handshake()
	th := s.threats.Load()
	if sni == "" || th == nil {
		return
	}
	if !th.Trusted(sni) {
		_, domain := th.Flagged(sni)
		if domain == "" {
			domain = strings.ToLower(sni)
		}
		if th.Strict() || !s.guard.allowed(domain) {
			return
		}
	}
	up, err := dial(context.Background(), "tcp", net.JoinHostPort(sni, "443"))
	if err != nil {
		return
	}
	defer up.Close()
	c.SetReadDeadline(time.Time{})
	if _, err := up.Write(rec.buf); err != nil {
		return
	}
	done := make(chan struct{})
	go func() {
		io.Copy(up, c)
		if tc, ok := up.(*net.TCPConn); ok {
			tc.CloseWrite()
		}
		close(done)
	}()
	io.Copy(c, up)
	<-done
}

// safeDial reaches only public addresses: a flagged name pointed at this
// server or a private network must not open a way in.
func safeDial(ctx context.Context, network, addr string) (net.Conn, error) {
	d := &net.Dialer{Timeout: 10 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		ip := net.ParseIP(host)
		if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
			ip.IsUnspecified() || ip.IsMulticast() || ip.Equal(net.IPv4bcast) || cgnat.Contains(ip) {
			return errors.New("not a public address")
		}
		return nil
	}}
	return d.DialContext(ctx, network, addr)
}

// dial is how the sites are reached (tests point it elsewhere).
var dial = safeDial

var cgnat = &net.IPNet{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)}

// ---------------------------------------------------------------- the page

var warnWords = map[string]map[string]string{
	"fa": {
		"threats": "این نشانی در فهرست‌های جهانی تهدید امنیتی ثبت شده است: صفحه‌های فیشینگ که رمز عبور و اطلاعات بانکی را می‌دزدند، پخش بدافزار، یا کلاهبرداری.",
		"fake":    "این نشانی به‌عنوان فروشگاه یا سایت جعلی گزارش شده است؛ ممکن است پول بگیرد و چیزی نفرستد یا از اطلاعات کارت سوءاستفاده کند.",
		"custom":  "مدیر این سرویس این نشانی را ناامن علامت زده است.",
		"why":     "دلیل هشدار",
		"tip":     "اگر ادامه می‌دهید، هیچ رمز، کد تأیید یا اطلاعات کارتی وارد نکنید.",
		"back":    "بازگشت به جای امن",
		"ok":      "می‌دانم این سایت ممکن است خطرناک باشد و با مسئولیت خودم ادامه می‌دهم.",
		"go":      "ادامه به سایت",
		"strict":  "برای امنیت شما، این مقصد کاملاً بسته است.",
		"risk":    "سطح خطر",
		"high":    "بالا",
	},
	"en": {
		"threats": "This address is on global security threat lists: phishing pages that steal passwords and bank details, malware, or scams.",
		"fake":    "This address was reported as a fake shop or scam site; it may take payment and send nothing, or misuse card details.",
		"custom":  "The administrator of this service marked this address as unsafe.",
		"why":     "Why you see this",
		"tip":     "If you continue, don't enter any password, verification code or card details.",
		"back":    "Back to safety",
		"ok":      "I understand this site may be dangerous and I continue at my own risk.",
		"go":      "Continue to the site",
		"strict":  "For your safety, this destination is closed.",
		"risk":    "Risk",
		"high":    "HIGH",
	},
}

// warnHandler shows the warning, takes the choice to go on, and passes a web
// page through for a browser that made it.
func (s *Server) warnHandler() http.Handler {
	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			host := pr.In.Host
			if _, _, err := net.SplitHostPort(host); err != nil {
				host = net.JoinHostPort(host, "80")
			}
			pr.Out.URL.Scheme, pr.Out.URL.Host, pr.Out.Host = "http", host, pr.In.Host
			dropCookie(pr.Out)
		},
		Transport: &http.Transport{DialContext: func(ctx context.Context, n, a string) (net.Conn, error) { return dial(ctx, n, a) }, ResponseHeaderTimeout: 30 * time.Second, IdleConnTimeout: 30 * time.Second, MaxIdleConns: 50},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			http.Error(w, "the site did not answer", http.StatusBadGateway)
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		th := s.threats.Load()
		host := strings.ToLower(hostOf(r))
		preview := r.URL.Query().Get("preview") != ""
		list, domain := "threats", host
		strict, calm, minutes := false, false, 30
		if th != nil {
			if l, d := th.Flagged(host); d != "" {
				list, domain = l, d
			}
			strict, calm, minutes = th.Strict(), th.Calm(), th.Minutes()
		}
		if preview {
			q := r.URL.Query()
			if l := q.Get("reason"); l == "fake" || l == "custom" {
				list = l
			}
			strict, calm, domain = q.Get("strict") != "", q.Get("mode") == "calm", "secure-login.example-bank.top"
		}
		if !preview && th != nil {
			if th.Trusted(host) {
				proxy.ServeHTTP(w, r)
				return
			}
			if r.URL.Path == GoPath && r.Method == http.MethodPost {
				countHit("proceed", domain)
				s.goOn(w, r, domain, strict, minutes)
				return
			}
			if c, err := r.Cookie(cookieName); err == nil && !strict && s.guard.cookieOK(c.Value, domain) {
				proxy.ServeHTTP(w, r)
				return
			}
		}
		if !preview && counted(r) {
			countHit(Warning+":"+list, domain)
		}
		lang, dir := language(r)
		t, ww := words[lang][Warning], warnWords[lang]
		b := brandOf(s.brand.Load())
		accent := "#ff1f3d"
		if calm {
			accent = "#ffb020"
		}
		back := r.URL.RequestURI()
		if r.URL.Path == GoPath {
			back = "/"
		}
		headers(w)
		w.Header().Set("Referrer-Policy", "no-referrer")
		page.Execute(w, map[string]any{
			"Kind": Warning, "Fear": !calm, "Lang": lang, "Dir": dir, "Brand": b.Title, "Accent": template.CSS(accent),
			"Code": t.code, "Headline": t.headline, "Host": domain, "Foot": t.foot,
			"Support": safeURL(b.Support), "SupportLabel": t.support,
			"Emblem": emblemB64, "Font": fontB64, "Big": "!", "Version": util.VersionLabel(Version),
			"Why": ww["why"], "Reason": ww[list], "Tip": ww["tip"], "BackLabel": ww["back"], "Understand": ww["ok"],
			"Proceed": ww["go"], "StrictNote": ww["strict"], "Risk": ww["risk"], "High": ww["high"],
			"Strict": strict, "Preview": preview, "Token": s.guard.token(domain, time.Now()), "Domain": domain, "Back": back,
			"Action": GoPath,
		})
	})
}

// goOn records a choice to go on and sends the browser back to the page.
func (s *Server) goOn(w http.ResponseWriter, r *http.Request, domain string, strict bool, minutes int) {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if strict || r.ParseForm() != nil || r.PostForm.Get("d") != domain || !s.guard.tokenOK(r.PostForm.Get("t"), domain) {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	if minutes < 1 {
		minutes = 30
	}
	until := time.Now().Add(time.Duration(minutes) * time.Minute)
	s.guard.allow(domain, time.Until(until))
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: s.guard.cookie(domain, until), Path: "/", Expires: until,
		HttpOnly: true, SameSite: http.SameSiteLaxMode})
	back := r.PostForm.Get("b")
	if !strings.HasPrefix(back, "/") || strings.HasPrefix(back, "//") || strings.HasPrefix(back, GoPath) {
		back = "/"
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}

// dropCookie keeps the warning's own cookie away from the site.
func dropCookie(r *http.Request) {
	cs := r.Cookies()
	r.Header.Del("Cookie")
	for _, c := range cs {
		if c.Name != cookieName {
			r.AddCookie(c)
		}
	}
}

// ---------------------------------------------------------------- plumbing

type peekedConn struct {
	net.Conn
	r *bufio.Reader
}

func (p *peekedConn) Read(b []byte) (int, error) { return p.r.Read(b) }

// recorder keeps what the handshake read and swallows what it tried to send.
type recorder struct {
	net.Conn
	buf []byte
}

func (r *recorder) Read(b []byte) (int, error) {
	n, err := r.Conn.Read(b)
	r.buf = append(r.buf, b[:n]...)
	return n, err
}

func (r *recorder) Write(b []byte) (int, error) { return len(b), nil }

// connListener hands the web connections to the HTTP server.
type connListener struct {
	addr net.Addr
	ch   chan net.Conn
	once sync.Once
	done chan struct{}
}

func (l *connListener) push(c net.Conn) bool {
	select {
	case l.ch <- c:
		return true
	case <-l.done:
		return false
	}
}

func (l *connListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.ch:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *connListener) Close() error {
	l.once.Do(func() { close(l.done) })
	return nil
}

func (l *connListener) Addr() net.Addr { return l.addr }
