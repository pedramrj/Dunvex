package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pedramrj/dunvex/internal/bot"
	"github.com/pedramrj/dunvex/internal/store"
)

// Broadcast: a message from the panel to users, through the Telegram bot
// (see bot/broadcast.go), the Dunvex app (notify.go) or both. Resellers reach
// only their own users and see only their own messages.

// Broadcaster is the bot's broadcasting side.
type Broadcaster interface {
	AudienceCounts(owner int64, days int) map[string]bot.Count
	SelectedCount(owner int64, ids []int64) bot.Count
	TagCounts(owner int64) []bot.TagCount
	TestBroadcast(r bot.BroadcastRequest) (int, error)
	StartBroadcast(r bot.BroadcastRequest) (*bot.Broadcast, error)
	CancelBroadcast(id int64) bool
	Broadcasts(owner int64) []bot.Broadcast
}

// Channels.
const (
	channelTelegram = "telegram"
	channelApp      = store.NoticeApp
	channelBoth     = store.NoticeBoth
)

// broadcastOwner is the reseller whose users a request may reach (0 = all).
func broadcastOwner(a *store.Admin) int64 {
	if a.Role == store.RoleReseller {
		return a.ID
	}
	return 0
}

// botBroadcaster is the Telegram side, or nil when the panel runs without one.
func (s *Server) botBroadcaster() Broadcaster {
	if bc, ok := s.Bot.(Broadcaster); ok && s.Bot != nil {
		return bc
	}
	return nil
}

func (s *Server) broadcaster(w http.ResponseWriter) Broadcaster {
	if bc := s.botBroadcaster(); bc != nil {
		return bc
	}
	fail(w, 409, "the Telegram bot is not available")
	return nil
}

// audienceCount is an audience's size: its users, those the bot can reach,
// those with the Dunvex app and those with either.
type audienceCount struct {
	Users  int `json:"users"`
	Linked int `json:"linked"`
	App    int `json:"app"`
	Either int `json:"either"`
}

func countAudience(us []*store.User, apps map[int64]store.AppClient) audienceCount {
	c := audienceCount{Users: len(us)}
	for _, u := range us {
		_, app := apps[u.ID]
		if u.TGChat != 0 {
			c.Linked++
		}
		if app {
			c.App++
		}
		if app || u.TGChat != 0 {
			c.Either++
		}
	}
	return c
}

// recentApps are the users whose app asked for notifications lately.
func (s *Server) recentApps() map[int64]store.AppClient {
	apps, _ := s.St.AppClients(time.Now().Unix() - notifyAppDays*86400)
	return apps
}

func (s *Server) getBroadcasts(w http.ResponseWriter, r *http.Request) {
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	owner := broadcastOwner(adminOf(r))
	users, err := s.St.Users()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	now, apps := time.Now().Unix(), s.recentApps()
	counts := map[string]audienceCount{}
	for _, aud := range []string{bot.AudienceAll, bot.AudienceActive, bot.AudienceEnding, bot.AudienceEnded} {
		counts[aud] = countAudience(bot.SelectAudience(users, bot.BroadcastRequest{Audience: aud, Owner: owner, Days: days}, nil, now), apps)
	}
	mine := bot.SelectAudience(users, bot.BroadcastRequest{Audience: bot.AudienceAll, Owner: owner}, nil, now)
	type tagCount struct {
		Tag string `json:"tag"`
		audienceCount
	}
	tags := []tagCount{}
	for _, tc := range store.CountTags(mine) {
		var us []*store.User
		for _, u := range mine {
			if u.HasTag(tc.Tag) {
				us = append(us, u)
			}
		}
		tags = append(tags, tagCount{tc.Tag, countAudience(us, apps)})
	}
	type planCount struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
		audienceCount
	}
	plans := []planCount{}
	if list, _ := s.St.Plans(false); len(list) > 0 {
		for _, p := range list {
			on, _ := s.St.PlanUserIDs(p.ID)
			us := bot.SelectAudience(users, bot.BroadcastRequest{Audience: bot.AudiencePlan, Plan: p.ID, Owner: owner}, on, now)
			plans = append(plans, planCount{p.ID, p.Name, countAudience(us, apps)})
		}
	}
	notices, err := s.St.Notices(owner, 50)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	if notices == nil {
		notices = []*store.Notice{}
	}
	out := map[string]any{"counts": counts, "tags": tags, "plans": plans, "history": []bot.Broadcast{}, "notices": notices,
		"app":     map[string]any{"users": countAudience(mine, apps).App, "release": s.noticeRelease().Version},
		"userBot": s.St.GetSetting("tg_user_bot", "true") == "true"}
	if bc := s.botBroadcaster(); bc != nil {
		if h := bc.Broadcasts(owner); h != nil {
			out["history"] = h
		}
	}
	if s.Bot != nil {
		st := s.Bot.Status()
		out["bot"] = map[string]any{"configured": st["configured"], "running": st["running"], "username": st["username"], "admins": st["admins"],
			"lang": s.St.GetSetting("tg_lang", "fa")} // the language a "both" goes to Telegram in
	}
	writeJSON(w, 200, out)
}

func (s *Server) countBroadcast(w http.ResponseWriter, r *http.Request) {
	var in struct {
		UserIDs []int64 `json:"userIds"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, 400, "bad request")
		return
	}
	users, err := s.St.Users()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	req := bot.BroadcastRequest{Audience: bot.AudienceSelected, UserIDs: in.UserIDs, Owner: broadcastOwner(adminOf(r))}
	writeJSON(w, 200, countAudience(bot.SelectAudience(users, req, nil, time.Now().Unix()), s.recentApps()))
}

// appMessage is the app's half of a broadcast.
type appMessage struct {
	TitleFa  string          `json:"titleFa"`
	TitleEn  string          `json:"titleEn"`
	BodyFa   string          `json:"bodyFa"`
	BodyEn   string          `json:"bodyEn"`
	Action   json.RawMessage `json:"action"`   // {"type":…} or null
	Priority string          `json:"priority"` // low, normal, high
	StartAt  int64           `json:"startAt"`  // 0 = now
	ExpireAt int64           `json:"expireAt"` // 0 = it stays
}

// check tidies the message and says what is wrong with it; it returns the
// action as stored.
func (m *appMessage) check(now int64) (string, error) {
	for _, p := range []*string{&m.TitleFa, &m.TitleEn, &m.BodyFa, &m.BodyEn} {
		*p = strings.TrimSpace(strings.ReplaceAll(*p, "\r\n", "\n"))
	}
	if m.TitleFa == "" && m.TitleEn == "" && m.BodyFa == "" && m.BodyEn == "" {
		return "", errors.New("write the notification first")
	}
	if utf8.RuneCountInString(m.TitleFa) > notifyTitle || utf8.RuneCountInString(m.TitleEn) > notifyTitle {
		return "", fmt.Errorf("the title is longer than %d characters", notifyTitle)
	}
	if utf8.RuneCountInString(m.BodyFa) > notifyBody || utf8.RuneCountInString(m.BodyEn) > notifyBody {
		return "", fmt.Errorf("the text is longer than %d characters", notifyBody)
	}
	if m.Priority == "" {
		m.Priority = store.NoticeNormal
	}
	if !validPriority(m.Priority) {
		return "", fmt.Errorf("unknown priority %q", m.Priority)
	}
	if m.StartAt <= now {
		m.StartAt = 0
	} else if m.StartAt > now+60*86400 {
		return "", errors.New("the send time is more than 60 days away")
	}
	if m.ExpireAt != 0 {
		if m.ExpireAt <= max(now, m.StartAt) {
			return "", errors.New("the notification would end before it goes out")
		}
		if m.ExpireAt > now+366*86400 {
			return "", errors.New("the end is more than a year away")
		}
	}
	return checkNoticeAction(m.Action)
}

// checkNoticeAction checks what tapping a notification does; it returns it
// as stored ("" for none).
func checkNoticeAction(raw json.RawMessage) (string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", nil
	}
	var a struct {
		Type    string `json:"type"`
		URL     string `json:"url"`
		Version string `json:"version"`
		Relay   string `json:"relay"`
		Key     string `json:"key"`
		Country string `json:"country"`
		Name    string `json:"name"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return "", errors.New("the action does not parse")
	}
	out := map[string]string{"type": a.Type}
	switch a.Type {
	case "":
		return "", nil
	case "link":
		a.URL = strings.TrimSpace(a.URL)
		if !isWebLink(a.URL) || len(a.URL) > 2000 {
			return "", errors.New("the link must be a whole http:// or https:// address")
		}
		out["url"] = a.URL
	case "renew":
	case "update":
		if a.Version != "" {
			out["version"] = strings.TrimPrefix(strings.TrimSpace(a.Version), "v")
		}
	case "emergency":
		if a.Relay != "" {
			out["relay"] = strings.TrimSpace(a.Relay)
		}
	case "server":
		if a.Key == "" && a.Country == "" {
			return "", errors.New("pick the server first")
		}
		out["key"], out["country"], out["name"] = a.Key, strings.ToUpper(a.Country), a.Name
	default:
		return "", fmt.Errorf("unknown action %q", a.Type)
	}
	b, _ := json.Marshal(out)
	return string(b), nil
}

func (s *Server) postBroadcast(w http.ResponseWriter, r *http.Request) {
	var in struct {
		bot.BroadcastRequest
		Channel string     `json:"channel"` // telegram (the default), app or both
		App     appMessage `json:"app"`
		Test    bool       `json:"test"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, 400, "bad request")
		return
	}
	a := adminOf(r)
	req := in.BroadcastRequest
	req.By, req.Owner = a.Username, broadcastOwner(a)
	switch in.Channel {
	case "", channelTelegram:
		s.postTelegram(w, a, req, in.Test)
		return
	case channelApp, channelBoth:
	default:
		fail(w, 400, fmt.Sprintf("unknown channel %q", in.Channel))
		return
	}
	now := time.Now().Unix()
	action, err := in.App.check(now)
	if err == nil {
		err = req.CheckAudience()
	}
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	n := &store.Notice{CreatedAt: now, By: a.Username, Owner: req.Owner, Channel: in.Channel, Audience: req.Audience,
		Tag: store.NormalizeTag(req.Tag), PlanID: req.Plan, Days: req.Days, UserIDs: req.UserIDs,
		TitleFa: in.App.TitleFa, TitleEn: in.App.TitleEn, BodyFa: in.App.BodyFa, BodyEn: in.App.BodyEn,
		Action: action, Priority: in.App.Priority, StartAt: in.App.StartAt, ExpireAt: in.App.ExpireAt}
	if req.Audience != bot.AudienceTag {
		n.Tag = ""
	}
	if req.Audience != bot.AudiencePlan {
		n.PlanID = 0
	}
	if req.Audience != bot.AudienceSelected {
		n.UserIDs = nil
	}
	if in.Channel == channelBoth {
		bc := s.broadcaster(w)
		if bc == nil {
			return
		}
		tr := req
		tr.Text, tr.HTML = s.telegramText(n), true
		if in.Test { // the Telegram half, to the bot's admins
			if a.Role == store.RoleReseller {
				fail(w, 403, "test messages go to the bot's admins; send it to one of your users instead")
				return
			}
			sent, err := bc.TestBroadcast(tr)
			if err != nil {
				fail(w, 400, err.Error())
				return
			}
			writeJSON(w, 200, map[string]int{"sent": sent})
			return
		}
		if err := tr.Check(); err != nil {
			fail(w, 400, err.Error())
			return
		}
		b, _ := json.Marshal(noticeTelegram{Button: req.Button})
		n.Telegram = string(b)
	} else if in.Test {
		fail(w, 400, "a test goes to Telegram: the preview shows how the app shows it")
		return
	}
	if err := s.St.CreateNotice(n); err != nil {
		fail(w, 500, err.Error())
		return
	}
	if n.StartAt == 0 {
		if err := s.startNotice(n, now); err != nil {
			fail(w, 500, err.Error())
			return
		}
	}
	got, err := s.St.NoticeByID(n.ID)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	writeJSON(w, 202, got)
}

// postTelegram is a broadcast through the bot alone (as before the app).
func (s *Server) postTelegram(w http.ResponseWriter, a *store.Admin, req bot.BroadcastRequest, test bool) {
	bc := s.broadcaster(w)
	if bc == nil {
		return
	}
	if test {
		if a.Role == store.RoleReseller {
			fail(w, 403, "test messages go to the bot's admins; send it to one of your users instead")
			return
		}
		n, err := bc.TestBroadcast(req)
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, map[string]int{"sent": n})
		return
	}
	run, err := bc.StartBroadcast(req)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	writeJSON(w, 202, run)
}

func (s *Server) cancelBroadcast(w http.ResponseWriter, r *http.Request) {
	bc := s.broadcaster(w)
	if bc == nil {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	owner := broadcastOwner(adminOf(r))
	mine := false
	for _, x := range bc.Broadcasts(owner) {
		mine = mine || x.ID == id
	}
	if !mine || !bc.CancelBroadcast(id) {
		fail(w, 404, "no message is being sent with that id")
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// cancelNotice takes an app notification back: one not sent yet does not go
// out, and the apps that have it remove it (its Telegram half, while it is
// being sent, stops too).
func (s *Server) cancelNotice(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	a := adminOf(r)
	n, err := s.St.NoticeByID(id)
	if err != nil || (a.Role == store.RoleReseller && n.Owner != a.ID) || (n.Rule != "" && a.Role != store.RoleOwner) {
		fail(w, 404, "no notification with that id")
		return
	}
	ok, err := s.St.CancelNotice(id, a.Username, time.Now().Unix())
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	if !ok {
		fail(w, 409, "it was taken back already")
		return
	}
	if n.Rule != "" {
		s.forgetRuleNotices()
	}
	var tg noticeTelegram
	if json.Unmarshal([]byte(n.Telegram), &tg) == nil && tg.ID != 0 {
		if bc := s.botBroadcaster(); bc != nil {
			bc.CancelBroadcast(tg.ID)
		}
	}
	s.ntf.wake()
	s.St.Log("user", "%s took back the app notification %d", a.Username, id)
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// ---------------------------------------------------------------- the owner's automatic notifications

func (s *Server) getNotifySettings(w http.ResponseWriter, r *http.Request) {
	rules := loadNoticeRules(s.St.GetSetting(noticeRulesSetting, ""))
	stats, err := s.St.RuleStats()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	set := map[string]noticeRule{}
	for _, name := range noticeRuleNames {
		r := rules.Rules[name]
		if name == "expiry" && r.Days == 0 {
			r.Days = noticeDefaults[name].Days
		}
		set[name] = r
	}
	recent := map[string][]*store.Notice{}
	for _, name := range []string{"update", "shutdown", "server"} {
		ns, err := s.St.RuleNotices(name, 5)
		if err != nil {
			fail(w, 500, err.Error())
			return
		}
		if ns == nil {
			ns = []*store.Notice{}
		}
		recent[name] = ns
	}
	apps := s.recentApps()
	platforms, versions := map[string]int{}, map[string]int{}
	for _, c := range apps {
		platforms[c.Platform]++
		versions[c.Version]++
	}
	writeJSON(w, 200, map[string]any{"rules": set, "every": rules.Every, "defaults": noticeDefaults, "stats": stats,
		"recent": recent, "app": map[string]any{"users": len(apps), "platforms": platforms, "versions": versions,
			"release": s.noticeRelease().Version}})
}

func (s *Server) putNotifySettings(w http.ResponseWriter, r *http.Request) {
	var in noticeRules
	if err := readJSON(r, &in); err != nil {
		fail(w, 400, "bad request")
		return
	}
	out := noticeRules{Rules: map[string]noticeRule{}, Every: in.Every}
	for name, rule := range in.Rules {
		if _, ok := noticeDefaults[name]; !ok {
			fail(w, 400, fmt.Sprintf("unknown rule %q", name))
			return
		}
		if rule.Priority != "" && !validPriority(rule.Priority) {
			fail(w, 400, fmt.Sprintf("unknown priority %q", rule.Priority))
			return
		}
		if rule.Days < 0 || rule.Days > 30 {
			fail(w, 400, "the days before the end must be between 1 and 30")
			return
		}
		for _, p := range []*string{&rule.TitleFa, &rule.TitleEn, &rule.BodyFa, &rule.BodyEn} {
			*p = strings.TrimSpace(*p)
		}
		d := noticeDefaults[name]
		if rule.TitleFa == d.TitleFa {
			rule.TitleFa = ""
		}
		if rule.TitleEn == d.TitleEn {
			rule.TitleEn = ""
		}
		if rule.BodyFa == d.BodyFa {
			rule.BodyFa = ""
		}
		if rule.BodyEn == d.BodyEn {
			rule.BodyEn = ""
		}
		if utf8.RuneCountInString(rule.TitleFa) > notifyTitle || utf8.RuneCountInString(rule.TitleEn) > notifyTitle ||
			utf8.RuneCountInString(rule.BodyFa) > notifyBody || utf8.RuneCountInString(rule.BodyEn) > notifyBody {
			fail(w, 400, "a title or text is too long")
			return
		}
		out.Rules[name] = rule
	}
	if out.Every != 0 && (out.Every < 15 || out.Every > 360) {
		fail(w, 400, "apps check every 15 to 360 minutes")
		return
	}
	b, _ := json.Marshal(out)
	if err := s.St.SetSetting(noticeRulesSetting, string(b)); err != nil {
		fail(w, 500, err.Error())
		return
	}
	s.ntf.mu.Lock()
	s.ntf.rules, s.ntf.ruled = noticeRules{}, nil // read again; every user's rules due a look
	s.ntf.mu.Unlock()
	var on []string
	for _, name := range noticeRuleNames {
		if out.Rules[name].On {
			on = append(on, name)
		}
	}
	s.St.Log("settings", "%s set the app's automatic notifications: %s", adminOf(r).Username, strings.Join(append(on, "every "+strconv.Itoa(loadNoticeRules(string(b)).Every)+" min"), ", "))
	s.getNotifySettings(w, r)
}
