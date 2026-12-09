package server

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/pedramrj/dunvex/internal/billing"
	"github.com/pedramrj/dunvex/internal/i18n"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/util"
)

// App notifications, the app's side: GET <subscription address>/notify
// (docs/NOTIFICATIONS.md). The app sends the cursor of its last answer and
// gets what changed since: the notices the panel keeps for the user
// (store/notices.go) and the ones taken back. With wait=<seconds> a request
// with nothing new is held until something comes or the time is up. The wake
// is this process's own: a notice made by another process on the same
// database arrives when the wait runs out.

const (
	notifyVersion = 1
	notifyWaitMax = 50  // seconds a request may be held
	notifyPage    = 50  // items in one answer
	notifyRate    = 120 // requests of one subscription in notifyRateWin
	notifyRateWin = 600 // seconds
	notifyHeldMax = 4   // requests of one subscription held at once
	notifyReadMax = 50  // ids in one read report
	notifyAppDays = 30  // an app that asked within this many days counts as installed
	notifyTitle   = 100 // characters
	notifyBody    = 1000
)

// notifyState is the endpoint's memory: the held requests, the rate limits
// and when each user's app and rules were last looked at.
type notifyState struct {
	mu      sync.Mutex
	waiters map[int64]map[chan struct{}]bool // user → held requests (closed to wake them)
	rate    map[int64]*notifyWindow
	apps    map[int64]notifyApp // user → their app, as last written to app_clients
	ruled   map[int64]int64     // user → when the automatic rules were last checked
	cleaned int64
	pruned  int64             // when old notices were last removed
	ruleIDs map[string]int64  // the automatic rules' notices, by rule, key and wording
	build   notifyReleaseFile // the app build in the apps folder
	rules   noticeRules       // the owner's automatic notifications, read at rulesAt
	rulesAt time.Time
	top     int64 // the largest cursor seen valid (NoticeCursorMax)
}

type notifyWindow struct {
	start int64
	n     int
}

type notifyApp struct {
	at       int64
	version  string
	platform string
}

// allow counts a request: false (with the seconds to wait) past the rate.
func (st *notifyState) allow(user, now int64) (bool, int64) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.rate == nil {
		st.rate, st.apps, st.ruled = map[int64]*notifyWindow{}, map[int64]notifyApp{}, map[int64]int64{}
	}
	if now-st.cleaned > notifyRateWin {
		for id, w := range st.rate {
			if now-w.start >= notifyRateWin {
				delete(st.rate, id)
			}
		}
		for id, a := range st.apps {
			if now-a.at > 86400 {
				delete(st.apps, id)
			}
		}
		for id, at := range st.ruled {
			if now-at > 86400 {
				delete(st.ruled, id)
			}
		}
		st.cleaned = now
	}
	w := st.rate[user]
	if w == nil || now-w.start >= notifyRateWin {
		w = &notifyWindow{start: now}
		st.rate[user] = w
	}
	if w.n >= notifyRate {
		return false, w.start + notifyRateWin - now
	}
	w.n++
	return true, 0
}

// hold makes a request wait; false when the user has as many waiting as allowed.
func (st *notifyState) hold(user int64) (chan struct{}, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.waiters == nil {
		st.waiters = map[int64]map[chan struct{}]bool{}
	}
	if len(st.waiters[user]) >= notifyHeldMax {
		return nil, false
	}
	if st.waiters[user] == nil {
		st.waiters[user] = map[chan struct{}]bool{}
	}
	ch := make(chan struct{})
	st.waiters[user][ch] = true
	return ch, true
}

func (st *notifyState) release(user int64, ch chan struct{}) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if m := st.waiters[user]; m != nil {
		delete(m, ch)
		if len(m) == 0 {
			delete(st.waiters, user)
		}
	}
}

// wake answers the waiting requests of these users (none given: everyone's).
func (st *notifyState) wake(users ...int64) {
	st.mu.Lock()
	defer st.mu.Unlock()
	one := func(u int64) {
		for ch := range st.waiters[u] {
			close(ch)
		}
		delete(st.waiters, u)
	}
	if len(users) == 0 {
		for u := range st.waiters {
			one(u)
		}
		return
	}
	for _, u := range users {
		one(u)
	}
}

// ruleDue says whether a user's automatic rules are due a look (at most once
// a minute, unless forced).
func (st *notifyState) ruleDue(user, now int64, force bool) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.ruled == nil {
		st.ruled = map[int64]int64{}
	}
	if !force && now-st.ruled[user] < 60 {
		return false
	}
	st.ruled[user] = now
	return true
}

// ---------------------------------------------------------------- the answer

type notifyItem struct {
	ID       int64             `json:"id"`
	At       int64             `json:"at"`
	Priority string            `json:"priority"`
	Title    map[string]string `json:"title"` // by language (see appTexts)
	Body     map[string]string `json:"body"`
	Action   map[string]any    `json:"action,omitempty"`
	Expires  int64             `json:"expires"`
	Auto     string            `json:"auto"`
	Read     bool              `json:"read"`
}

type notifyPoll struct {
	Wait  int `json:"wait"`
	Next  int `json:"next"`
	Every int `json:"every"`
}

type notifyAnswer struct {
	V         int          `json:"v"`
	Cursor    int64        `json:"cursor"`
	Items     []notifyItem `json:"items"`
	Withdrawn []int64      `json:"withdrawn"`
	More      bool         `json:"more"`
	Poll      notifyPoll   `json:"poll"`
}

// isNotifyPath says whether a subscription address's rest asks for the
// notifications: …/notify after any of the app's addresses.
func isNotifyPath(format string) bool {
	return format == "notify" || strings.HasSuffix(format, "/notify")
}

func (s *Server) serveNotify(w http.ResponseWriter, r *http.Request, u *store.User) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		fail(w, 405, "use GET")
		return
	}
	now := time.Now().Unix()
	if ok, retry := s.ntf.allow(u.ID, now); !ok {
		w.Header().Set("Retry-After", strconv.FormatInt(max(retry, 1), 10))
		fail(w, 429, "too many requests: ask again after Retry-After seconds")
		return
	}
	q := r.URL.Query()
	since, _ := strconv.ParseInt(q.Get("since"), 10, 64)
	since = max(since, 0)
	wait, _ := strconv.Atoi(q.Get("wait"))
	wait = min(max(wait, 0), notifyWaitMax)
	version, platform := appAgent(r.UserAgent())
	s.noteApp(u.ID, version, platform, now)
	if ids := readIDs(q.Get("read")); len(ids) > 0 {
		if err := s.St.MarkNoticesRead(u.ID, ids, now); err != nil {
			log.Printf("notify: read report: %v", err)
		}
	}
	s.applyNoticeRules(u, version, since == 0, now)
	var ch chan struct{}
	held := false
	if wait > 0 {
		ch, held = s.ntf.hold(u.ID) // before the first look, so a wake in between is not lost
	}
	ans, err := s.notifyAnswer(r, u, since, now)
	if err == nil && held && len(ans.Items) == 0 && len(ans.Withdrawn) == 0 {
		t := time.NewTimer(time.Duration(wait) * time.Second)
		select {
		case <-ch:
		case <-t.C:
		case <-r.Context().Done():
			t.Stop()
			s.ntf.release(u.ID, ch)
			return
		}
		t.Stop()
		ans, err = s.notifyAnswer(r, u, since, time.Now().Unix())
	}
	if held {
		s.ntf.release(u.ID, ch)
	}
	if err != nil {
		log.Printf("notify: %v", err)
		fail(w, 503, "the notifications are not available now")
		return
	}
	if wait > 0 && !held {
		ans.Poll.Next = 10 // as many requests wait as allowed: come back a little later
	}
	b, _ := json.Marshal(ans)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Vary", "Accept-Encoding")
	if len(b) > 1024 && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		w.Header().Set("Content-Encoding", "gzip")
		zw := gzip.NewWriter(w)
		zw.Write(b)
		zw.Close()
		return
	}
	w.Write(b)
}

// notifyAnswer is what changed for the user after the cursor since.
func (s *Server) notifyAnswer(r *http.Request, u *store.User, since, now int64) (*notifyAnswer, error) {
	items, err := s.St.NoticesFor(u.ID, since, notifyPage+1)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 && since > 0 && !s.cursorKnown(since) {
		// a cursor from another database (a restore, another panel): start over
		since = 0
		if items, err = s.St.NoticesFor(u.ID, 0, notifyPage+1); err != nil {
			return nil, err
		}
	}
	ans := &notifyAnswer{V: notifyVersion, Cursor: since, Items: []notifyItem{}, Withdrawn: []int64{},
		Poll: notifyPoll{Wait: notifyWaitMax, Every: s.noticeRules().Every * 60}}
	if len(items) > notifyPage {
		items, ans.More = items[:notifyPage], true
	}
	var sent []int64
	for _, it := range items {
		ans.Cursor = max(ans.Cursor, it.Change)
		switch {
		case it.Gone:
			if since > 0 && it.Delivered {
				ans.Withdrawn = append(ans.Withdrawn, it.ID)
			}
		case it.ExpireAt > 0 && it.ExpireAt <= now:
			// over: the app drops it by itself
		default:
			ans.Items = append(ans.Items, s.notifyItem(r, u, it, now))
			if !it.Delivered {
				sent = append(sent, it.ID)
			}
		}
	}
	if err := s.St.MarkNoticesDelivered(u.ID, sent, now); err != nil {
		log.Printf("notify: delivered: %v", err)
	}
	return ans, nil
}

// cursorKnown says whether this database's targets reached the cursor (the
// numbers only grow, so a cursor below one seen before is known).
func (s *Server) cursorKnown(since int64) bool {
	s.ntf.mu.Lock()
	top := s.ntf.top
	s.ntf.mu.Unlock()
	if since <= top {
		return true
	}
	top, err := s.St.NoticeCursorMax()
	if err != nil {
		return true // not sure: leave the app's cursor alone
	}
	s.ntf.mu.Lock()
	s.ntf.top = max(s.ntf.top, top)
	s.ntf.mu.Unlock()
	return since <= top
}

func (s *Server) notifyItem(r *http.Request, u *store.User, it store.NoticeItem, now int64) notifyItem {
	title, body := appTexts(it.Title, it.Body, func(lang, text string) string { return fillNotice(text, u, now, lang) })
	pri := it.Priority
	if pri != store.NoticeLow && pri != store.NoticeHigh {
		pri = store.NoticeNormal
	}
	return notifyItem{ID: it.ID, At: it.AddedAt, Priority: pri, Title: title, Body: body, Action: s.notifyAction(r, u, it.Action),
		Expires: it.ExpireAt, Auto: it.Rule, Read: it.Read}
}

// noticeLangs are the languages a notice can be written in, in the order a
// missing one is filled from after English: every language of internal/i18n
// (web/src/components/AppNotify.tsx takes the same list from lib/langs.ts).
var noticeLangs = i18n.Codes()

func knownLang(l string) bool { return slices.Contains(noticeLangs, l) }

// textIn is a notice's text for a language, and the language it is in: its
// own, else English's, else that of the first language that has one.
func textIn(t store.Texts, lang string) (string, string) {
	if t[lang] != "" {
		return lang, t[lang]
	}
	if t["en"] != "" {
		return "en", t["en"]
	}
	for _, l := range noticeLangs {
		if t[l] != "" {
			return l, t[l]
		}
	}
	return lang, ""
}

// appTexts are a notice's title and text as the app gets them: in English
// and in every language the notice was written in, the gaps filled by textIn
// (so English is there even when nobody wrote it), each put through fill and
// kept in its length.
func appTexts(title, body store.Texts, fill func(lang, text string) string) (map[string]string, map[string]string) {
	t, b := map[string]string{}, map[string]string{}
	for _, l := range noticeLangs {
		if l == "en" || title[l] != "" || body[l] != "" {
			t[l] = clipText(fill(textIn(title, l)), notifyTitle)
			b[l] = clipText(fill(textIn(body, l)), notifyBody)
		}
	}
	return t, b
}

// pairIn is a notice's title and text together in one language: lang's when
// it has either, else English's, else the first language's that has either.
func pairIn(title, body store.Texts, lang string) (string, string) {
	for _, l := range append([]string{lang, "en"}, noticeLangs...) {
		if title[l] != "" || body[l] != "" {
			return title[l], body[l]
		}
	}
	return "", ""
}

// cleanTexts tidies texts as they were written: trimmed, the empty ones
// dropped; a language the app does not know or a text too long is an error.
func cleanTexts(t store.Texts, limit int, what string) (store.Texts, error) {
	out := store.Texts{}
	for l, v := range t {
		if !knownLang(l) {
			return nil, fmt.Errorf("unknown language %q", l)
		}
		if v = strings.TrimSpace(strings.ReplaceAll(v, "\r\n", "\n")); v == "" {
			continue
		}
		if utf8.RuneCountInString(v) > limit {
			return nil, fmt.Errorf("the %s in %s is longer than %d characters", what, l, limit)
		}
		out[l] = v
	}
	return out, nil
}

func clipText(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

// fillNotice puts one user's details into a notice's placeholders: {name},
// {days} (days left) and {data} (data left), with Persian digits in the
// Persian text.
func fillNotice(text string, u *store.User, now int64, lang string) string {
	if !strings.Contains(text, "{") {
		return text
	}
	days, data := "∞", "∞"
	if u.ExpireAt > 0 {
		days = strconv.FormatInt(max(0, (u.ExpireAt-now+86399)/86400), 10)
	} else if u.DurationDays > 0 {
		days = strconv.Itoa(u.DurationDays)
	}
	if u.DataLimit > 0 {
		data = util.HumanBytes(max(0, u.DataLimit-u.Used()))
	}
	if lang == "fa" {
		days, data = faDigits(days), faDigits(data)
	}
	return strings.NewReplacer("{name}", u.Name, "{days}", days, "{data}", data).Replace(text)
}

// notifyAction is what tapping the item does, as the app reads it.
func (s *Server) notifyAction(r *http.Request, u *store.User, raw string) map[string]any {
	if raw == "" {
		return nil
	}
	var a map[string]any
	if json.Unmarshal([]byte(raw), &a) != nil {
		return nil
	}
	str := func(k string) string { v, _ := a[k].(string); return v }
	switch str("type") {
	case "link":
		if !isWebLink(str("url")) {
			return nil
		}
		return map[string]any{"type": "link", "url": str("url")}
	case "renew":
		return map[string]any{"type": "renew", "url": s.renewURL(r, u)}
	case "update":
		v := str("version")
		if v == "" {
			v = s.noticeRelease().Version
		}
		return map[string]any{"type": "update", "version": v}
	case "emergency":
		out := map[string]any{"type": "emergency"}
		if v := str("relay"); v != "" {
			out["relay"] = v
		}
		return out
	case "server":
		return map[string]any{"type": "server", "key": str("key"), "country": str("country"), "name": str("name")}
	}
	return nil
}

func isWebLink(v string) bool {
	p, err := url.Parse(v)
	return err == nil && (p.Scheme == "https" || p.Scheme == "http") && p.Host != ""
}

// renewURL is where the user renews: the shop's renew page when the shop
// sells plans, else their own page.
func (s *Server) renewURL(r *http.Request, u *store.User) string {
	if billing.LoadSettings(s.St).Shop {
		if plans, _ := s.St.Plans(true); len(plans) > 0 {
			return s.PublicBase(r) + s.ShopPath() + "?renew=" + u.SubToken
		}
	}
	return s.SubURL(r, u)
}

// appAgent reads the app's version and platform from its User-Agent
// ("Dunvex/1.2.0 (android; phone)"); both are "" for anything else.
func appAgent(ua string) (version, platform string) {
	rest, ok := strings.CutPrefix(ua, "Dunvex/")
	if !ok {
		return "", ""
	}
	version, rest, _ = strings.Cut(rest, " ")
	if len(version) > 32 {
		version = version[:32]
	}
	if i, j := strings.Index(rest, "("), strings.IndexAny(rest, ";)"); i >= 0 && j > i {
		platform = strings.ToLower(strings.TrimSpace(rest[i+1 : j]))
	}
	if len(platform) > 20 {
		platform = platform[:20]
	}
	return version, platform
}

// noteApp keeps the user's app in app_clients (at most every ten minutes, or
// when its version changes).
func (s *Server) noteApp(user int64, version, platform string, now int64) {
	if version == "" {
		return
	}
	st := &s.ntf
	st.mu.Lock()
	if st.apps == nil {
		st.apps = map[int64]notifyApp{}
	}
	last := st.apps[user]
	if last.version == version && last.platform == platform && now-last.at < 600 {
		st.mu.Unlock()
		return
	}
	st.apps[user] = notifyApp{at: now, version: version, platform: platform}
	st.mu.Unlock()
	if err := s.St.TouchAppClient(store.AppClient{UserID: user, SeenAt: now, Version: version, Platform: platform}); err != nil {
		log.Printf("notify: app: %v", err)
	}
}

// readIDs are the ids of a read report ("12,15,16"), at most notifyReadMax.
func readIDs(v string) []int64 {
	var out []int64
	for _, f := range strings.Split(v, ",") {
		if id, err := strconv.ParseInt(strings.TrimSpace(f), 10, 64); err == nil && id > 0 {
			out = append(out, id)
			if len(out) == notifyReadMax {
				break
			}
		}
	}
	return out
}
