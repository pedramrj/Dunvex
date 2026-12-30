// Package server is the HTTP side of Dunvex: admin API, panel UI and subscriptions.
package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/pedramrj/dunvex/internal/analytics"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/pedramrj/dunvex/internal/backup"
	"github.com/pedramrj/dunvex/internal/billing"
	"github.com/pedramrj/dunvex/internal/clockkeeper"
	"github.com/pedramrj/dunvex/internal/domains"
	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/geoip"
	"github.com/pedramrj/dunvex/internal/health"
	"github.com/pedramrj/dunvex/internal/jobs"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/relay"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
	"github.com/pedramrj/dunvex/internal/tlsmgr"
	"github.com/pedramrj/dunvex/internal/util"
	"github.com/pedramrj/dunvex/internal/webhook"
)

// Server bundles everything the HTTP layer needs.
type Server struct {
	Home    string
	Version string
	St      *store.Store
	Mgr     *engine.Manager
	Sys     *sysinfo.Sampler
	UI      fs.FS  // built panel (index.html + assets)
	Restart func() // asks the process to restart (after self-update / restore)

	Ending <-chan struct{} // closed when the program ends: the open live streams end with it (nil: never)

	Bot Bot // Telegram bot (optional)

	WarpAPI       string                 // Cloudflare's WARP API ("" = the real one; tests point it elsewhere)
	CloudflareAPI string                 // Cloudflare's API for the CDN setup ("" = the real one)
	SelfBinary    func() ([]byte, error) // this panel's executable, sent to nodes ("" = os.Executable; tests replace it)
	Hooks         *webhook.Sender        // delivers events to webhooks

	evCount eventCounter // events by kind since the start, for the metrics
	edge    edgeRun      // the tunnel's cloudflared (entrycf.go)

	Tunnels *relay.Tunnels // this server's links to reverse relays in front of it

	// Clock keeps this server's clock where NTP cannot reach (RunClock runs
	// it; nil: not kept, as in tests)
	Clock *clockkeeper.Keeper

	Bill     *billing.Service // the shop (made on first use when nil)
	billOnce sync.Once
	hits     map[string][]time.Time // shop rate limits (under limMu)
	steps    stepUps                // sessions that confirmed the password lately

	limMu       sync.Mutex
	fails       map[string][]time.Time
	totpPending map[int64]string // admin id → secret waiting for its first code
	totpUsed    map[int64]int64  // admin id → last accepted time step
	failLog     map[string]time.Time

	geoOnce sync.Once
	geo2    *geoip.Loader // offline country data (see geoData)

	cityOnce sync.Once
	city     *geoip.CityLoader // optional city and network data (see cityData)
	isp      ispState          // operator names already filed (isp.go)
	srvMu    sync.Mutex
	srvCache []mapServer // servers with their places, for a short while
	srvAt    time.Time

	rel  releaseCheck // the newest Dunvex release (versions.go)
	roll rollState    // the update under way (rollout.go) and the night's clock (nightly.go)

	ntf notifyState // the Dunvex app's notifications (notify.go)

	old oldLinks // another panel's subscription links, kept working (oldlinks.go)

	nodeOnce sync.Once
	nodes    *nodeHub // other servers (see hub)

	linksOnce sync.Once
	nodeLinks *nodeLinks // the links nodes keep open to the panel (nodelink.go)
	joinMu    sync.Mutex // the waiting join codes

	Backups    *backup.Service // automatic backups (made on first use when nil; see backups.go)
	backupOnce sync.Once
	restoring  atomic.Int32 // restores being prepared (see restoreUnderWay)
	pitrRuns   atomic.Int32 // point-in-time backups being made
	archive    walArchive   // how the archiving of the WAL goes (see pitr.go)

	dom domainRuntime // the Domains page: certificate job, HTTP validation, checks (see domains.go)

	HealthRunner  *health.Runner // the config check (nil = the real cores; see health.go)
	HealthRetry   time.Duration  // the wait before a failed config is tried again (0 = 8s)
	healthMu      sync.Mutex
	healthRunning bool
	healthStarted int64
	healthReady   time.Time        // no scheduled check before this (the cores settle after a start)
	ispPruned     time.Time        // operator stats last trimmed
	filterMu      sync.Mutex       // filterHits
	filterHits    map[string]int64 // filter hits by category since the last minute (series)
	Jobs          *jobs.Runner     // the job runner (nil: the loops of old run the periodic work)

	// Analytics serves the Analytics answers' numbers (nil: the store); see
	// internal/analytics and docs/ANALYTICS.md.
	Analytics analytics.Source
	live      liveState // the live stream (GET /live), see live.go
}

// Bot is the Telegram side, as seen by the HTTP layer.
type Bot interface {
	Status() map[string]any
	Reload()
	Test() error
}

// Dirs.
func (s *Server) CertDir() string   { return filepath.Join(s.Home, "certs") }
func (s *Server) BackupDir() string { return filepath.Join(s.Home, "backups") }

// PanelPath returns the secret panel prefix, e.g. "/a1b2c3/".
func (s *Server) PanelPath() string { return normPath(s.St.GetSetting("panel_path", "/dunvex/")) }

// SubPath returns the subscription prefix, e.g. "/s/".
func (s *Server) SubPath() string { return normPath(s.St.GetSetting("sub_path", "/sub/")) }

func normPath(p string) string {
	p = "/" + strings.Trim(strings.TrimSpace(p), "/") + "/"
	if p == "//" {
		return "/"
	}
	return p
}

// Env returns the protocol environment derived from settings.
func (s *Server) Env() protocol.Env {
	domain, host := s.names()
	if host == "" {
		host = "127.0.0.1"
	}
	env := protocol.Env{Host: host, Domain: domain, Listen: os.Getenv("DUNVEX_LISTEN")}
	env.CertFile, env.KeyFile, env.SelfSigned = s.certFiles(domain, host)
	if env.SelfSigned && env.CertFile != "" {
		env.CertSHA256 = util.CertSHA256(env.CertFile)
		// apps pin the key, and all of them the hash, only of the panel's own
		// certificate: the one after it is made for the same key, unless the owner
		// brings files of his own
		if env.CertFile == filepath.Join(s.CertDir(), "self.crt") && s.St.GetSetting("cert_mode", "self") != "custom" {
			env.CertKeySHA256, env.CertStays = util.CertKeySHA256(env.CertFile), s.certStays(domain)
		}
	} else if env.CertFile != "" {
		env.OldCertFile, env.OldKeyFile = s.oldCert(env.CertFile, domain, host)
	}
	env.Fragment = s.fragment()
	env.Mux, env.Noise, env.ECH = s.mux(), s.noise(), s.ownECH()
	return env
}

// certFiles is the certificate the protocols and the panel use: the one set
// in settings, else (or when that one expired) a self-signed one. selfSigned
// says that links pin it rather than check it.
func (s *Server) certFiles(domain, host string) (cert, key string, selfSigned bool) {
	cf, kf := s.St.GetSetting("cert_file", ""), s.St.GetSetting("key_file", "")
	mode := s.St.GetSetting("cert_mode", "self")
	if cf != "" && util.FileExists(cf) && util.FileExists(kf) {
		info := s.certInfo(cf)
		// an expired Let's Encrypt one (its renewal kept failing) gives way to
		// the self-signed one below
		if mode != "acme" || info == nil || time.Now().Before(info.NotAfter) {
			// one that is not for the name links ask for (a name not validated
			// yet, the IP after the domain was removed) is pinned like a
			// self-signed one, so links keep working
			name := domain
			if name == "" {
				name = host
			}
			return cf, kf, mode == "self" || (mode == "acme" && info != nil && (info.SelfSigned || !info.Covers(name)))
		}
	}
	cn := host
	if domain != "" {
		cn = domain
	}
	if c, k, err := util.SelfSignedCert(s.CertDir(), cn); err == nil {
		return c, k, true
	}
	return "", "", false
}

// names are the server's domain ("": none) and the address links use.
func (s *Server) names() (domain, host string) {
	domain = strings.TrimSpace(s.St.GetSetting("domain", ""))
	host = strings.TrimSpace(s.St.GetSetting("host", ""))
	if host == "" {
		host = domain
	}
	if host == "" && s.Sys != nil {
		host = s.Sys.PublicIP()
	}
	return domain, host
}

// CertPaths are the panel's certificate files now (they move when the
// Domains page issues a certificate).
func (s *Server) CertPaths() (cert, key string) {
	domain, host := s.names()
	cert, key, _ = s.certFiles(domain, host)
	return cert, key
}

// oldCert is the certificate that links pinned until lately, while it stays
// beside certFile (tlsmgr.Beside).
func (s *Server) oldCert(certFile, domain, host string) (cert, key string) {
	name := domain // what links ask for
	if name == "" {
		name = host
	}
	return tlsmgr.Beside(s.CertDir(), s.St.GetSetting(certPinnedAt, ""), certFile, name)
}

// PanelCert is the certificate on the panel's HTTPS port, which carries lines
// too: it is read again when the files change, so a renewal needs no restart,
// it follows the one the Domains page issues at another place, and the old one
// stays beside it as it does on the lines' own ports.
func (s *Server) PanelCert() *tlsmgr.Reloader {
	cert, key := s.CertPaths()
	return &tlsmgr.Reloader{Cert: cert, Key: key, Paths: s.CertPaths, Old: func(certFile string) (string, string) {
		domain, host := s.names()
		return s.oldCert(certFile, domain, host)
	}}
}

// Fragment settings (see protocol.Fragment).
const (
	fragmentSetting        = "fragment"
	fragmentPacketsSetting = "fragment_packets"
	fragmentLengthSetting  = "fragment_length"
	fragmentDelaySetting   = "fragment_delay"
)

// fragmentFrom reads the fragment settings from get (nil when it is off).
func fragmentFrom(get func(k, def string) string) *protocol.Fragment {
	if get(fragmentSetting, "false") != "true" {
		return nil
	}
	f := protocol.Fragment{
		Packets: get(fragmentPacketsSetting, protocol.FragmentPackets),
		Length:  get(fragmentLengthSetting, protocol.FragmentLength),
		Delay:   get(fragmentDelaySetting, protocol.FragmentDelay),
	}
	if f.Check() != nil {
		f = protocol.Fragment{Packets: protocol.FragmentPackets, Length: protocol.FragmentLength, Delay: protocol.FragmentDelay}
	}
	return &f
}

// fragment is the TLS fragment Xray clients get, nil when the owner keeps it off.
func (s *Server) fragment() *protocol.Fragment {
	return fragmentFrom(s.setting)
}

// PublicBase returns the base URL the server is reachable at (for subscription links).
func (s *Server) PublicBase(r *http.Request) string {
	if b := strings.TrimRight(s.St.GetSetting("sub_base_url", ""), "/"); b != "" {
		return b
	}
	if sub := domains.Load(s.St).SubName(); sub != "" {
		// the subscription name of the Domains page, on the panel's port
		tls := s.St.GetSetting("panel_tls", "false") == "true"
		scheme, port := "http", s.St.GetSetting("panel_port", "2096")
		if tls {
			scheme = "https"
		}
		if (tls && port == "443") || (!tls && port == "80") {
			return scheme + "://" + sub
		}
		return scheme + "://" + net.JoinHostPort(sub, port)
	}
	scheme := "http"
	if (r != nil && r.TLS != nil) || (r == nil && s.St.GetSetting("panel_tls", "false") == "true") {
		scheme = "https"
	}
	host := ""
	if r != nil {
		host = r.Host
	}
	if host == "" {
		h := s.Env().Host
		host = net.JoinHostPort(h, s.St.GetSetting("panel_port", "2096"))
	}
	return scheme + "://" + host
}

// SubURL is the subscription link of a user.
func (s *Server) SubURL(r *http.Request, u *store.User) string {
	return s.PublicBase(r) + s.SubPath() + u.SubToken
}

// ---------------------------------------------------------------- routing

// Handler returns the root HTTP handler.
func (s *Server) Handler() http.Handler {
	if s.fails == nil {
		s.fails = map[string][]time.Time{}
	}
	api := s.apiMux()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.Mgr != nil && s.Mgr.Front != nil && s.Mgr.Front.ServePanel(w, r) {
			return // a CDN protocol sharing the panel's port, by its path
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		panel, sub := s.PanelPath(), s.SubPath()
		p := r.URL.Path
		switch {
		case p == panel+"api/node-link":
			s.nodeLink(w, r) // a node's link: no admin behind it, so not in the API's guard
		case strings.HasPrefix(p, panel+"api/"):
			r2 := r.Clone(r.Context())
			r2.URL.Path = "/" + strings.TrimPrefix(p, panel+"api/")
			api.ServeHTTP(w, r2)
		case p+"/" == panel:
			http.Redirect(w, r, panel, http.StatusMovedPermanently)
		case strings.HasPrefix(p, panel):
			s.serveUI(w, r, strings.TrimPrefix(p, panel))
		case strings.HasPrefix(p, sub+"_font/"):
			s.serveFont(w, strings.TrimPrefix(p, sub+"_font/"))
		case strings.HasPrefix(p, sub+"_brand/"):
			s.serveBrand(w, strings.TrimPrefix(p, sub+"_brand/"))
		case strings.HasPrefix(p, sub+"_flag/"):
			s.serveFlag(w, strings.TrimPrefix(p, sub+"_flag/"))
		case p == sub+"shop":
			http.Redirect(w, r, sub+"shop/", http.StatusMovedPermanently)
		case strings.HasPrefix(p, sub+"shop/"):
			s.serveShop(w, r, strings.TrimPrefix(p, sub+"shop/"))
		case strings.HasPrefix(p, sub) && len(p) > len(sub):
			s.serveSub(w, r, strings.TrimPrefix(p, sub))
		case strings.HasPrefix(p, tlsmgr.Prefix) && s.http01().Answer(w, r):
			// Let's Encrypt's HTTP validation, when the panel itself holds port 80
		case s.serveOldLink(w, r, s.panelPort()):
			// another panel's old subscription link, kept working
		default:
			decoy(w)
		}
	})
}

// serveFont exposes the panel's embedded fonts to the public user page
// (under the subscription path, so the panel path stays secret).
// serveBrand exposes the logo files to the public user page.
func (s *Server) serveBrand(w http.ResponseWriter, name string) {
	// the emblem alone (4.6 KB) is what the user page draws; the 512 logo is 200 KB
	ok := map[string]bool{"dunvex-logo-512.png": true, "favicon-64.png": true, "apple-touch-180.png": true, "icon-192.png": true, "dunvex-emblem.webp": true,
		"plate-brushed.jpg": true, "plate-bevel.png": true} // the membership plate's metal (scripts/platebrush)
	if !ok[name] || s.UI == nil {
		decoy(w)
		return
	}
	b, err := fs.ReadFile(s.UI, "brand/"+name)
	if err != nil {
		decoy(w)
		return
	}
	switch {
	case strings.HasSuffix(name, ".webp"):
		w.Header().Set("Content-Type", "image/webp")
	case strings.HasSuffix(name, ".jpg"):
		w.Header().Set("Content-Type", "image/jpeg")
	default:
		w.Header().Set("Content-Type", "image/png")
	}
	w.Header().Set("Cache-Control", "public, max-age=2592000")
	w.Write(b)
}

func (s *Server) serveFont(w http.ResponseWriter, name string) {
	prefix := map[string]string{"fa.woff2": "Estedad-Variable", "en.woff2": "Geist-Variable", "en-bold.woff2": "Geist-Variable",
		"text.woff2": "Vazirmatn-Variable", "mono.woff2": "JetBrainsMono-Variable"}[name]
	if prefix == "" || s.UI == nil {
		decoy(w)
		return
	}
	entries, _ := fs.ReadDir(s.UI, "assets")
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), prefix) && strings.HasSuffix(e.Name(), ".woff2") {
			b, err := fs.ReadFile(s.UI, "assets/"+e.Name())
			if err != nil {
				break
			}
			w.Header().Set("Content-Type", "font/woff2")
			w.Header().Set("Cache-Control", "public, max-age=2592000")
			w.Write(b)
			return
		}
	}
	decoy(w)
}

func decoy(w http.ResponseWriter) {
	w.Header().Set("Server", "nginx")
	w.Header().Set("Content-Type", "text/html")
	w.WriteHeader(http.StatusNotFound)
	fmt.Fprint(w, "<html>\r\n<head><title>404 Not Found</title></head>\r\n<body>\r\n<center><h1>404 Not Found</h1></center>\r\n<hr><center>nginx</center>\r\n</body>\r\n</html>\r\n")
}

func (s *Server) serveUI(w http.ResponseWriter, r *http.Request, rel string) {
	if s.UI == nil {
		http.Error(w, "panel UI not built", http.StatusNotFound)
		return
	}
	if rel != "" && rel != "index.html" {
		if f, err := s.UI.Open(rel); err == nil {
			st, _ := f.Stat()
			f.Close()
			if st != nil && !st.IsDir() {
				if strings.HasPrefix(rel, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				if strings.HasSuffix(rel, ".svg") {
					svgHeaders(w) // the flags: an image that runs nothing, even opened on its own
				}
				http.ServeFileFS(w, r, s.UI, rel)
				return
			}
		}
	}
	b, err := fs.ReadFile(s.UI, "index.html")
	if err != nil {
		http.Error(w, "panel UI not built", http.StatusNotFound)
		return
	}
	lang := s.panelLang(r)
	cfg, _ := json.Marshal(map[string]string{"base": s.PanelPath(), "version": s.Version, "lang": lang})
	html := strings.Replace(withPageLang(string(b), lang), "</head>", "<script>window.__DVX__="+string(cfg)+"</script></head>", 1)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Write([]byte(html))
}

// ---------------------------------------------------------------- auth

const cookieName = "dvx_session"

func (s *Server) secret() []byte {
	sec := s.St.GetSetting("session_secret", "")
	if sec == "" {
		sec = util.RandomHex(32)
		s.St.SetSetting("session_secret", sec)
	}
	return []byte(sec)
}

func (s *Server) sign(payload string) string {
	m := hmac.New(sha256.New, s.secret())
	m.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func (s *Server) issueSession(w http.ResponseWriter, r *http.Request, a *store.Admin) {
	now := time.Now()
	exp := now.Add(7 * 24 * time.Hour).Unix()
	// the session is also a row, so it can be listed and signed out elsewhere
	sid := util.RandomString(24)
	s.St.PruneSessions(now.Unix())
	s.St.CreateSession(&store.Session{ID: sid, AdminID: a.ID, IP: clientIP(r), Agent: agentOf(r),
		CreatedAt: now.Unix(), LastSeen: now.Unix(), ExpiresAt: exp})
	s.stepUpMark(sid) // signing in confirms who you are for the next minutes
	payload := fmt.Sprintf("%d.%d.%s.%s", a.ID, exp, pwStamp(a.PasswordHash), sid)
	val := base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + s.sign(payload)
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: val, Path: s.PanelPath(), HttpOnly: true,
		SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil, Expires: time.Unix(exp, 0)})
}

func pwStamp(hash string) string {
	h := sha256.Sum256([]byte(hash))
	return base64.RawURLEncoding.EncodeToString(h[:6])
}

// agentOf is the browser's user agent, kept short.
func agentOf(r *http.Request) string {
	ua := r.UserAgent()
	if len(ua) > 300 {
		ua = ua[:300]
	}
	return ua
}

// cookieAdmin checks the session cookie and returns its admin and session id.
func (s *Server) cookieAdmin(r *http.Request) (*store.Admin, string) {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return nil, ""
	}
	parts := strings.SplitN(c.Value, ".", 2)
	if len(parts) != 2 {
		return nil, ""
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, ""
	}
	payload := string(raw)
	if subtle.ConstantTimeCompare([]byte(s.sign(payload)), []byte(parts[1])) != 1 {
		return nil, ""
	}
	f := strings.Split(payload, ".")
	if len(f) != 4 {
		return nil, "" // cookies from before session rows: sign in once more
	}
	id, _ := strconv.ParseInt(f[0], 10, 64)
	exp, _ := strconv.ParseInt(f[1], 10, 64)
	now := time.Now().Unix()
	if now > exp {
		return nil, ""
	}
	a, err := s.St.AdminByID(id)
	if err != nil || !a.Enabled || pwStamp(a.PasswordHash) != f[2] {
		return nil, ""
	}
	sess, err := s.St.SessionByID(f[3])
	if err != nil || sess.AdminID != a.ID || sess.ExpiresAt < now {
		return nil, "" // signed out from another device
	}
	if now-sess.LastSeen >= 60 {
		s.St.TouchSession(sess.ID, clientIP(r), now)
	}
	return a, sess.ID
}

// keyAdmin checks an "Authorization: Bearer dvx_…" API key.
func (s *Server) keyAdmin(r *http.Request) (*store.Admin, *store.APIKey) {
	h := r.Header.Get("Authorization")
	tok, ok := strings.CutPrefix(h, "Bearer ")
	if !ok || !strings.HasPrefix(tok, keyPrefix) {
		return nil, nil
	}
	k, err := s.St.APIKeyByHash(keyHash(tok))
	if err != nil {
		return nil, nil
	}
	now := time.Now().Unix()
	if k.ExpiresAt > 0 && now > k.ExpiresAt {
		return nil, nil
	}
	a, err := s.St.AdminByID(k.AdminID)
	if err != nil || !a.Enabled {
		return nil, nil
	}
	if now-k.LastUsed >= 60 {
		s.St.TouchAPIKey(k.ID, now)
	}
	return a, k
}

// HashPassword hashes an admin password.
func HashPassword(pw string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
	return string(b), err
}

func clientIP(r *http.Request) string {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return h
}

// tooManyFailures applies a simple per-IP login throttle (8 failures / 10 min).
func (s *Server) tooManyFailures(ip string) bool {
	s.limMu.Lock()
	defer s.limMu.Unlock()
	cut := time.Now().Add(-10 * time.Minute)
	var keep []time.Time
	for _, t := range s.fails[ip] {
		if t.After(cut) {
			keep = append(keep, t)
		}
	}
	s.fails[ip] = keep
	return len(keep) >= 8
}

func (s *Server) recordFailure(ip string) {
	s.limMu.Lock()
	s.fails[ip] = append(s.fails[ip], time.Now())
	s.limMu.Unlock()
}

// ---------------------------------------------------------------- helpers

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func readJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4<<20))
	return dec.Decode(v)
}

func pathID(r *http.Request) int64 {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id
}

func ensureDir(p string) { os.MkdirAll(p, 0o700) }
