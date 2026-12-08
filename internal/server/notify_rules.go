package server

import (
	"encoding/json"
	"errors"
	"html"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/pedramrj/dunvex/internal/bot"
	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/routing"
	"github.com/pedramrj/dunvex/internal/store"
)

// App notifications, the panel's side: the notices admins send from
// Broadcast (now or at a set time), and the automatic ones the owner turns on
// in Settings › Notifications:
//
//	expiry    the subscription ends within N days      (looked at when the app asks)
//	data80    80 % of the data is used                 (when the app asks)
//	data100   the data is used up                      (when the app asks)
//	update    the apps folder holds a newer app than the user's (when the app asks)
//	shutdown  a relay switched to shutdown mode        (when the relay reports it)
//	server    a new server, or a new line on a server  (the minute's look)
//
// The rules the app's request checks cost nothing for users without the app.
// A warning that no longer holds (renewed, updated, back online) is taken back.

const (
	noticeRulesSetting = "app_notify"      // the rules (JSON)
	noticeSeenSetting  = "app_notify_seen" // the lines already announced (JSON)
	noticeAuto         = "auto"            // the "by" of automatic notices
)

var noticeRuleNames = []string{"expiry", "data80", "data100", "update", "shutdown", "server"}

// noticeRule is one automatic notification as the owner set it.
type noticeRule struct {
	On       bool   `json:"on"`
	Days     int    `json:"days,omitempty"`     // expiry: this many days before the end
	Priority string `json:"priority,omitempty"` // "" = the rule's own
	TitleFa  string `json:"titleFa,omitempty"`  // "" = the default wording
	TitleEn  string `json:"titleEn,omitempty"`
	BodyFa   string `json:"bodyFa,omitempty"`
	BodyEn   string `json:"bodyEn,omitempty"`
}

// noticeRules are the owner's automatic notifications, and how often apps
// check when they are not connected.
type noticeRules struct {
	Rules map[string]noticeRule `json:"rules"`
	Every int                   `json:"every"` // minutes (the answer's poll.every)
}

// noticeWording is a rule's wording and loudness with the defaults filled in.
type noticeWording struct {
	Priority string   `json:"priority"`
	Days     int      `json:"days,omitempty"`
	TitleFa  string   `json:"titleFa"`
	TitleEn  string   `json:"titleEn"`
	BodyFa   string   `json:"bodyFa"`
	BodyEn   string   `json:"bodyEn"`
	Fields   []string `json:"fields"` // the placeholders its text may use
}

var noticeDefaults = map[string]noticeWording{
	"expiry": {Priority: store.NoticeNormal, Days: 3, Fields: []string{"{name}", "{days}", "{data}"},
		TitleFa: "اشتراک شما به‌زودی تمام می‌شود", TitleEn: "Your subscription ends soon",
		BodyFa: "{days} روز مانده است. برای اینکه وصل بمانید، همین حالا تمدید کنید.",
		BodyEn: "Days left: {days}. Renew now to stay connected."},
	"data80": {Priority: store.NoticeNormal, Fields: []string{"{name}", "{days}", "{data}"},
		TitleFa: "۸۰٪ حجم اشتراک شما مصرف شده", TitleEn: "You have used 80% of your data",
		BodyFa: "{data} مانده است. پیش از تمام شدن، تمدید کنید.", BodyEn: "{data} left. Renew before it runs out."},
	"data100": {Priority: store.NoticeHigh, Fields: []string{"{name}", "{days}"},
		TitleFa: "حجم اشتراک شما تمام شد", TitleEn: "Your data is used up",
		BodyFa: "برای اینکه دوباره وصل شوید، اشتراک را تمدید کنید.", BodyEn: "Renew your subscription to connect again."},
	"update": {Priority: store.NoticeNormal, Fields: []string{"{version}"},
		TitleFa: "نسخهٔ تازهٔ Dunvex آمده است", TitleEn: "A new version of Dunvex is out",
		BodyFa: "نسخهٔ {version} آمادهٔ نصب است.", BodyEn: "Version {version} is ready to install."},
	"shutdown": {Priority: store.NoticeHigh, Fields: []string{"{relay}"},
		TitleFa: "قطعی اینترنت؛ کانفیگ‌های 🆘 آماده‌اند", TitleEn: "Internet shutdown: the 🆘 configs are ready",
		BodyFa: "رلهٔ {relay} به حالت قطعی رفت. اگر وصل نمی‌شوید، کانفیگ‌های 🆘 را بزنید.",
		BodyEn: "The {relay} relay switched to shutdown mode. If you cannot connect, use the 🆘 configs."},
	"server": {Priority: store.NoticeNormal, Fields: []string{"{server}"},
		TitleFa: "تازه اضافه شد: {server}", TitleEn: "Just added: {server}",
		BodyFa: "در فهرست سرورهای برنامه است؛ برای دیدنش بزنید.", BodyEn: "It is in the app's server list. Tap to see it."},
}

func validPriority(p string) bool {
	return p == store.NoticeLow || p == store.NoticeNormal || p == store.NoticeHigh
}

func loadNoticeRules(raw string) noticeRules {
	var r noticeRules
	json.Unmarshal([]byte(raw), &r)
	if r.Rules == nil {
		r.Rules = map[string]noticeRule{}
	}
	if r.Every <= 0 {
		r.Every = 30
	}
	r.Every = min(max(r.Every, 15), 360)
	return r
}

// noticeRules are the owner's automatic notifications (read at most every
// half minute: every app's request needs them).
func (s *Server) noticeRules() noticeRules {
	st := &s.ntf
	st.mu.Lock()
	if st.rules.Rules != nil && time.Since(st.rulesAt) < 30*time.Second {
		r := st.rules
		st.mu.Unlock()
		return r
	}
	st.mu.Unlock()
	r := loadNoticeRules(s.St.GetSetting(noticeRulesSetting, ""))
	st.mu.Lock()
	st.rules, st.rulesAt = r, time.Now()
	st.mu.Unlock()
	return r
}

// wording is a rule's setting and its wording with the defaults filled in.
func (r noticeRules) wording(name string) (noticeRule, noticeWording) {
	set, w := r.Rules[name], noticeDefaults[name]
	if set.TitleFa != "" {
		w.TitleFa = set.TitleFa
	}
	if set.TitleEn != "" {
		w.TitleEn = set.TitleEn
	}
	if set.BodyFa != "" {
		w.BodyFa = set.BodyFa
	}
	if set.BodyEn != "" {
		w.BodyEn = set.BodyEn
	}
	if validPriority(set.Priority) {
		w.Priority = set.Priority
	}
	if name == "expiry" && set.Days > 0 {
		w.Days = min(set.Days, 30)
	}
	return set, w
}

// ruleNoticeOf is the notice of a rule's event, its texts filled with fill.
func ruleNoticeOf(rule, key string, w noticeWording, fill *strings.Replacer, action string, now, expire int64) *store.Notice {
	return &store.Notice{Rule: rule, RuleKey: key, By: noticeAuto, CreatedAt: now, ExpireAt: expire, Priority: w.Priority,
		TitleFa: fill.Replace(w.TitleFa), TitleEn: fill.Replace(w.TitleEn), BodyFa: fill.Replace(w.BodyFa), BodyEn: fill.Replace(w.BodyEn),
		Action: action}
}

// ruleNotice is the id of a rule's notice with this key and wording (made
// when missing; kept in memory, as every app's request may need it).
func (s *Server) ruleNotice(n *store.Notice) (int64, error) {
	key := strings.Join([]string{n.Rule, n.RuleKey, n.TitleFa, n.TitleEn, n.BodyFa, n.BodyEn, n.Action, n.Priority}, "\x00")
	st := &s.ntf
	st.mu.Lock()
	id, ok := st.ruleIDs[key]
	st.mu.Unlock()
	if ok {
		return id, nil
	}
	id, err := s.St.RuleNotice(n)
	if err != nil {
		return 0, err
	}
	st.mu.Lock()
	if st.ruleIDs == nil || len(st.ruleIDs) > 1000 {
		st.ruleIDs = map[string]int64{}
	}
	st.ruleIDs[key] = id
	st.mu.Unlock()
	return id, nil
}

// forgetRuleNotices drops the remembered rule notices (one was canceled).
func (s *Server) forgetRuleNotices() {
	s.ntf.mu.Lock()
	s.ntf.ruleIDs = nil
	s.ntf.mu.Unlock()
}

// ---------------------------------------------------------------- per user, when the app asks

// userNoticeRefs are the events of the per-user rules that hold for u now
// (whether the rules are on or not): rule → ref.
func userNoticeRefs(u *store.User, rules noticeRules, now int64) map[string]string {
	out := map[string]string{}
	st := u.Status(now)
	running := st == store.StatusActive || st == store.StatusPaused
	_, w := rules.wording("expiry")
	span := int64(w.Days) * 86400
	if running && u.ExpireAt > now && u.ExpireAt-now <= span && u.ExpireAt-u.CreatedAt > span {
		out["expiry"] = "e:" + strconv.FormatInt(u.ExpireAt, 10)
	}
	if u.DataLimit > 0 {
		period := strconv.FormatInt(u.DataLimit, 10) + ":" + strconv.FormatInt(u.LastResetAt, 10)
		switch {
		case st == store.StatusLimited:
			out["data100"] = "d100:" + period
		case running && u.Used()*100 >= u.DataLimit*80:
			out["data80"] = "d80:" + period
		}
	}
	return out
}

// applyNoticeRules gives the user the automatic notices they are due and
// takes back the ones that no longer hold. The app's request calls it, at
// most once a minute per user unless forced (an app's first check).
func (s *Server) applyNoticeRules(u *store.User, version string, force bool, now int64) {
	if !s.ntf.ruleDue(u.ID, now, force) {
		return
	}
	rules := s.noticeRules()
	live, err := s.St.LiveRuleTargets(u.ID)
	if err != nil {
		log.Printf("notify: rules: %v", err)
		return
	}
	want := userNoticeRefs(u, rules, now)
	release := s.noticeRelease().Version
	have := map[string]bool{}
	var gone []int64
	for _, t := range live {
		switch t.Rule {
		case "expiry", "data80", "data100":
			if t.Ref != want[t.Rule] {
				gone = append(gone, t.ID) // renewed, reset, or used up
				continue
			}
			have[t.Rule] = true
		case "update":
			if version != "" && compareVersions(version, t.RuleKey) >= 0 ||
				release != "" && t.RuleKey != release && compareVersions(release, t.RuleKey) > 0 {
				gone = append(gone, t.ID) // updated, or a newer build came
				continue
			}
			if t.RuleKey == release {
				have["update"] = true
			}
		}
	}
	changed := false
	if len(gone) > 0 {
		if err := s.St.WithdrawTargets(u.ID, gone, now); err != nil {
			log.Printf("notify: rules: %v", err)
		}
		changed = true
	}
	plain := strings.NewReplacer()
	for _, name := range []string{"expiry", "data80", "data100"} {
		set, w := rules.wording(name)
		if !set.On || want[name] == "" || have[name] {
			continue
		}
		id, err := s.ruleNotice(ruleNoticeOf(name, "", w, plain, `{"type":"renew"}`, now, 0))
		if err != nil {
			log.Printf("notify: %s: %v", name, err)
			continue
		}
		if ok, err := s.St.AddRuleTarget(id, name, u.ID, want[name], u.ExpireAt, now); err != nil {
			log.Printf("notify: %s: %v", name, err)
		} else if ok {
			changed = true
		}
	}
	if set, w := rules.wording("update"); set.On && release != "" && version != "" && !have["update"] &&
		compareVersions(version, release) < 0 {
		act, _ := json.Marshal(map[string]string{"type": "update", "version": release})
		id, err := s.ruleNotice(ruleNoticeOf("update", release, w, strings.NewReplacer("{version}", release), string(act), now, 0))
		if err != nil {
			log.Printf("notify: update: %v", err)
		} else if ok, err := s.St.AddRuleTarget(id, "update", u.ID, "v:"+release, 0, now); err != nil {
			log.Printf("notify: update: %v", err)
		} else if ok {
			changed = true
		}
	}
	if changed {
		s.ntf.wake(u.ID) // the user's other devices
	}
}

// notifyReleaseFile is the app build the panel holds.
type notifyReleaseFile struct {
	Version string
	mod     time.Time
	checked time.Time
}

// noticeRelease is the app build in the panel's apps folder
// (<home>/apps/release.json, written by clients/app/tool/release), looked at
// at most once a minute.
func (s *Server) noticeRelease() notifyReleaseFile {
	st := &s.ntf
	st.mu.Lock()
	defer st.mu.Unlock()
	if time.Since(st.build.checked) < time.Minute {
		return st.build
	}
	st.build.checked = time.Now()
	path := filepath.Join(s.Home, "apps", "release.json")
	fi, err := os.Stat(path)
	if err != nil {
		st.build.Version, st.build.mod = "", time.Time{}
		return st.build
	}
	if fi.ModTime().Equal(st.build.mod) {
		return st.build
	}
	var f struct {
		Version string `json:"version"`
	}
	if b, err := os.ReadFile(path); err == nil {
		json.Unmarshal(b, &f)
	}
	st.build.mod, st.build.Version = fi.ModTime(), strings.TrimPrefix(strings.TrimSpace(f.Version), "v")
	return st.build
}

// ---------------------------------------------------------------- events

// noticeNetState sends the shutdown notice when a relay's network turns to
// shutdown, and takes it back when the network comes back (noteNetState
// calls it for each change a relay reports).
func (s *Server) noticeNetState(n *store.Node, from, to string) {
	now := time.Now().Unix()
	prefix := strconv.FormatInt(n.ID, 10) + ":"
	if from == "shutdown" && to != "shutdown" {
		ns, err := s.St.RuleNotices("shutdown", 50)
		if err != nil {
			return
		}
		for _, x := range ns {
			if strings.HasPrefix(x.RuleKey, prefix) && x.ExpireAt > now {
				s.St.WithdrawNotice(x.ID, now)
			}
		}
		s.ntf.wake()
		return
	}
	if to != "shutdown" || from == "shutdown" {
		return
	}
	set, w := s.noticeRules().wording("shutdown")
	if !set.On {
		return
	}
	sos := n.IsBridge() && n.Bridge().Shutdown.EmergencyDomain != "" // the relay has 🆘 configs
	inbounds, _ := s.St.Inbounds()
	users, _ := s.St.Users()
	restricted := s.restrictedCheck(now)
	var reach []int64
	for _, u := range users {
		if u.CanConnect(now) && mayUseServer(u, n.RelayTarget, inbounds) && !(sos && restricted(u)) {
			reach = append(reach, u.ID)
		}
	}
	if len(reach) == 0 {
		return
	}
	action := ""
	if sos {
		b, _ := json.Marshal(map[string]string{"type": "emergency", "relay": n.Name})
		action = string(b)
	}
	nt := ruleNoticeOf("shutdown", prefix+strconv.FormatInt(now, 10), w, strings.NewReplacer("{relay}", n.Name), action, now, now+86400)
	id, err := s.ruleNotice(nt)
	if err == nil {
		err = s.St.AddNoticeTargets(id, reach, nt.ExpireAt, now)
	}
	if err != nil {
		log.Printf("notify: shutdown of %s: %v", n.Name, err)
		return
	}
	s.ntf.wake(reach...)
}

// restrictedCheck is s.restricted for many users (the routing read once).
func (s *Server) restrictedCheck(now int64) func(*store.User) bool {
	set := routing.Load(s.St)
	if set.KidsTag() == "" && !set.Ended.On {
		return func(*store.User) bool { return false }
	}
	return func(u *store.User) bool { return engine.Restricted(u, set, now) }
}

// noticeSeen are the lines (inbounds) already announced, or there before the
// look began.
type noticeSeen struct {
	Inbounds []int64 `json:"inbounds"`
}

// noticeNewServers announces the servers and lines users got since the last
// look (the minute's tick). The first look only notes what is there. A line
// is an enabled protocol on this server or on a paired server node; a server
// is new when none of its lines was seen before.
func (s *Server) noticeNewServers(now int64) {
	inbounds, err := s.St.Inbounds()
	if err != nil {
		return
	}
	nodes := s.nodeMap()
	raw := s.St.GetSetting(noticeSeenSetting, "")
	var seen noticeSeen
	first := raw == "" || json.Unmarshal([]byte(raw), &seen) != nil
	was := map[int64]bool{}
	for _, id := range seen.Inbounds {
		was[id] = true
	}
	var next []int64
	known := map[int64]bool{} // servers with a line seen before
	var fresh []*store.Inbound
	for _, in := range inbounds {
		if was[in.ID] {
			next = append(next, in.ID) // seen and still there (a line turned off and on is not news)
			known[in.NodeID] = true
			continue
		}
		if !in.Enabled || in.CopyOf() != 0 || protocol.Get(in.Preset) == nil {
			continue
		}
		if in.NodeID != 0 {
			if n := nodes[in.NodeID]; n == nil || !n.Enabled || n.IsRelay() || !n.Paired() {
				continue
			}
		}
		fresh = append(fresh, in)
		next = append(next, in.ID)
	}
	if !first && len(fresh) == 0 && len(next) == len(seen.Inbounds) {
		return
	}
	sort.Slice(next, func(i, j int) bool { return next[i] < next[j] })
	b, _ := json.Marshal(noticeSeen{Inbounds: next})
	if err := s.St.SetSetting(noticeSeenSetting, string(b)); err != nil || first || len(fresh) == 0 {
		return
	}
	set, w := s.noticeRules().wording("server")
	if !set.On {
		return
	}
	users, _ := s.St.Users()
	restricted := s.restrictedCheck(now)
	flags := s.configFlags()
	places := map[int64]string{}
	for _, m := range s.mapServers() {
		if m.Place != nil {
			places[m.ID] = m.Place.CC
		}
	}
	groups := map[int64][]*store.Inbound{}
	var order []int64
	for _, in := range fresh {
		if groups[in.NodeID] == nil {
			order = append(order, in.NodeID)
		}
		groups[in.NodeID] = append(groups[in.NodeID], in)
	}
	var woken []int64
	for _, node := range order {
		g := groups[node]
		name := s.mainName()
		if n := nodes[node]; n != nil {
			name = n.Name
		}
		label := flags[node] + name
		if known[node] { // a new line on a server users have
			var ps []string
			for _, in := range g {
				if p := protocol.Get(in.Preset); p != nil && !containsString(ps, p.Name) {
					ps = append(ps, p.Name)
				}
			}
			label += " · " + strings.Join(ps, " + ")
		}
		var to []int64
		for _, u := range users {
			if !u.CanConnect(now) {
				continue
			}
			r := restricted(u)
			for _, in := range g {
				if u.AllowsIn(in) && !skipFor(r, protocol.Get(in.Preset)) {
					to = append(to, u.ID)
					break
				}
			}
		}
		if len(to) == 0 {
			continue
		}
		key := strconv.FormatInt(g[0].ID, 10)
		act, _ := json.Marshal(map[string]string{"type": "server", "key": key, "country": places[node], "name": label})
		nt := ruleNoticeOf("server", "i"+key, w, strings.NewReplacer("{server}", label), string(act), now, now+7*86400)
		id, err := s.ruleNotice(nt)
		if err == nil {
			err = s.St.AddNoticeTargets(id, to, nt.ExpireAt, now)
		}
		if err != nil {
			log.Printf("notify: new server %s: %v", label, err)
			continue
		}
		woken = append(woken, to...)
	}
	if len(woken) > 0 {
		s.ntf.wake(woken...)
	}
}

func containsString(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------- the admins' notices

// noticeRequest is the broadcast request of a notice (its audience).
func noticeRequest(n *store.Notice) bot.BroadcastRequest {
	return bot.BroadcastRequest{Audience: n.Audience, UserIDs: n.UserIDs, Tag: n.Tag, Plan: n.PlanID, Days: n.Days,
		Owner: n.Owner, By: n.By}
}

// audienceIDs are the users of a broadcast audience, now.
func (s *Server) audienceIDs(req bot.BroadcastRequest, now int64) ([]int64, error) {
	users, err := s.St.Users()
	if err != nil {
		return nil, err
	}
	var plan map[int64]bool
	if req.Audience == bot.AudiencePlan {
		if plan, err = s.St.PlanUserIDs(req.Plan); err != nil {
			return nil, err
		}
	}
	var out []int64
	for _, u := range bot.SelectAudience(users, req, plan, now) {
		out = append(out, u.ID)
	}
	return out, nil
}

// startNotice sends a notice whose time has come: to its audience as it is
// now, and its Telegram half to the bot.
func (s *Server) startNotice(n *store.Notice, now int64) error {
	var users []int64
	if n.ExpireAt == 0 || n.ExpireAt > now { // one that ended before it went out goes to nobody
		var err error
		if users, err = s.audienceIDs(noticeRequest(n), now); err != nil {
			return err
		}
	}
	ok, err := s.St.StartNotice(n.ID, users, now)
	if err != nil || !ok {
		return err
	}
	if len(users) > 0 {
		s.ntf.wake(users...) // only its own: the other apps keep waiting
	}
	return s.sendTelegramHalf(n)
}

// noticeTelegram is the Telegram half of a "both" while it waits.
type noticeTelegram struct {
	Button bool   `json:"button"`          // the "my account" button under it
	ID     int64  `json:"id,omitempty"`    // the broadcast, once it went
	Error  string `json:"error,omitempty"` // why it could not go
}

// telegramText is the Telegram message of an app notice: its title and text
// in the bot's language.
func (s *Server) telegramText(n *store.Notice) string {
	title, body := n.TitleFa, n.BodyFa
	if s.St.GetSetting("tg_lang", "fa") == "en" || title == "" && body == "" {
		title, body = n.TitleEn, n.BodyEn
	}
	if title == "" && body == "" {
		title, body = n.TitleFa, n.BodyFa
	}
	text := html.EscapeString(body)
	if title != "" {
		text = "<b>" + html.EscapeString(title) + "</b>\n\n" + text
	}
	return strings.TrimSpace(text)
}

// sendTelegramHalf sends a "both" notice's Telegram message (busy: it waits
// for the next minute).
func (s *Server) sendTelegramHalf(n *store.Notice) error {
	if n.Channel != store.NoticeBoth || n.Telegram == "" {
		return nil
	}
	var tg noticeTelegram
	if json.Unmarshal([]byte(n.Telegram), &tg) != nil || tg.ID != 0 || tg.Error != "" {
		return nil
	}
	bc, ok := s.Bot.(Broadcaster)
	if !ok || s.Bot == nil {
		tg.Error = "the Telegram bot is not available"
	} else {
		req := noticeRequest(n)
		req.Text, req.HTML, req.Button = s.telegramText(n), true, tg.Button
		run, err := bc.StartBroadcast(req)
		switch {
		case errors.Is(err, bot.ErrBroadcastBusy) && time.Now().Unix()-n.StartedAt < 6*3600:
			return nil // the tick tries again (for six hours)
		case err != nil:
			tg.Error = err.Error()
		default:
			tg.ID = run.ID
		}
	}
	b, _ := json.Marshal(tg)
	n.Telegram = string(b)
	return s.St.SetNoticeTelegram(n.ID, n.Telegram)
}

// ---------------------------------------------------------------- the minute

// NoticeTick sends the notices whose time came (and Telegram halves that
// waited), announces new servers and now and then removes old notices; the
// job runner or RunNotices calls it every minute.
func (s *Server) NoticeTick() {
	now := time.Now().Unix()
	due, err := s.St.DueNotices(now)
	if err != nil {
		log.Printf("notify: %v", err)
	}
	for _, n := range due {
		if err := s.startNotice(n, now); err != nil {
			log.Printf("notify: notice %d: %v", n.ID, err)
		}
	}
	s.retryTelegramHalves()
	s.noticeNewServers(now)
	s.ntf.mu.Lock()
	prune := now-s.ntf.pruned > 6*3600
	if prune {
		s.ntf.pruned = now
	}
	s.ntf.mu.Unlock()
	if prune {
		if err := s.St.PruneNotices(now); err != nil {
			log.Printf("notify: prune: %v", err)
		}
	}
}

// retryTelegramHalves sends the Telegram halves that found the bot busy.
func (s *Server) retryTelegramHalves() {
	ns, err := s.St.Notices(0, 20)
	if err != nil {
		return
	}
	for _, n := range ns {
		if n.StartedAt > 0 && n.CanceledAt == 0 && n.Channel == store.NoticeBoth {
			if err := s.sendTelegramHalf(n); err != nil {
				log.Printf("notify: notice %d to Telegram: %v", n.ID, err)
			}
		}
	}
}

// RunNotices calls NoticeTick every minute until stop (when there is no job
// runner).
func (s *Server) RunNotices(stop <-chan struct{}) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			s.NoticeTick()
		}
	}
}
