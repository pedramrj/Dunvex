package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/bot"
	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
	"github.com/pedramrj/dunvex/internal/util"
)

const appUA = "Dunvex/1.0.0 (android; phone)"

// en is a text in English only.
func en(s string) map[string]string { return map[string]string{"en": s} }

// notifyAns is the app's view of an answer.
type notifyAns struct {
	V         int          `json:"v"`
	Cursor    int64        `json:"cursor"`
	Items     []notifyItem `json:"items"`
	Withdrawn []int64      `json:"withdrawn"`
	More      bool         `json:"more"`
	Poll      notifyPoll   `json:"poll"`
}

// appCheck asks for a user's notifications as the app does.
func appCheck(t *testing.T, base, path, ua string) (int, notifyAns, http.Header) {
	t.Helper()
	req, _ := http.NewRequest("GET", base+path, nil)
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var out notifyAns
	if res.StatusCode == 200 {
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("%s: not JSON: %.200s", path, raw)
		}
	}
	return res.StatusCode, out, res.Header
}

func newNotifyServer(t *testing.T) (*Server, *store.Store, *httptest.Server) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	hash, _ := HashPassword("owner-pass-1")
	st.UpsertAdmin("boss", hash)
	srv := &Server{Home: dir, Version: "test", St: st, Sys: sysinfo.NewOfflineSampler()}
	srv.Mgr = engine.NewManager(st, dir, filepath.Join(dir, "run"), func() protocol.Env { return srv.Env() })
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return srv, st, ts
}

func noticeIDs(list []any) []float64 {
	var out []float64
	for _, x := range list {
		out = append(out, x.(map[string]any)["id"].(float64))
	}
	return out
}

func TestAppNotifications(t *testing.T) {
	srv, st, ts := newNotifyServer(t)
	rhash, _ := HashPassword("seller-pass-1")
	seller := &store.Admin{Username: "seller", PasswordHash: rhash, Role: store.RoleReseller, Enabled: true, MaxUsers: 10}
	if err := st.CreateAdmin(seller); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	for i, name := range []string{"alice", "bob"} {
		st.CreateUser(&store.User{Name: name, UUID: util.UUID(), Password: "p", SubToken: name + "-token-0123456789", Enabled: true,
			TGChat: int64(500 + i), ExpireAt: now + 10*86400})
	}
	st.CreateUser(&store.User{Name: "sam", UUID: util.UUID(), Password: "p", SubToken: "sam-token-0123456789", Enabled: true, OwnerID: seller.ID})
	st.CreateUser(&store.User{Name: "carl", UUID: util.UUID(), Password: "p", SubToken: "carl-token-0123456789", Enabled: true})
	owner, reseller := newClient(t, ts.URL), newClient(t, ts.URL)
	owner.do("POST", "/login", map[string]string{"username": "boss", "password": "owner-pass-1"})
	reseller.do("POST", "/login", map[string]string{"username": "seller", "password": "seller-pass-1"})

	// without a Telegram bot the page still works, for the app
	code, out := owner.do("GET", "/broadcasts", nil)
	if code != 200 || out["counts"].(map[string]any)["all"].(map[string]any)["users"] != 4.0 || out["bot"] != nil {
		t.Fatalf("broadcasts without a bot: %d %v", code, out)
	}
	// a check before anything was sent: nothing, and the app is known from now on
	code, ans, _ := appCheck(t, ts.URL, "/sub/alice-token-0123456789/notify", appUA)
	if code != 200 || ans.V != 1 || len(ans.Items) != 0 || ans.Poll.Wait != notifyWaitMax || ans.Poll.Every != 1800 {
		t.Fatalf("first check: %d %+v", code, ans)
	}

	// bad requests
	for _, bad := range []map[string]any{
		{"channel": "app", "audience": "all", "app": map[string]any{}},
		{"channel": "app", "audience": "all", "app": map[string]any{"title": en("x"), "action": map[string]any{"type": "link", "url": "javascript:alert(1)"}}},
		{"channel": "app", "audience": "all", "app": map[string]any{"title": en("x"), "priority": "loud"}},
		{"channel": "app", "audience": "all", "app": map[string]any{"title": en("x"), "expireAt": now - 10}},
		{"channel": "app", "audience": "tag", "app": map[string]any{"title": en("x")}},
		{"channel": "app", "audience": "all", "app": map[string]any{"title": en(strings.Repeat("x", 101))}},
		{"channel": "pigeon", "audience": "all", "app": map[string]any{"title": en("x")}},
		{"channel": "app", "audience": "all", "app": map[string]any{"title": map[string]string{"xx": "x"}}},
		{"channel": "app", "audience": "all", "app": map[string]any{"title": en(" "), "body": map[string]string{"ru": "\n"}}},
	} {
		if code, out := owner.do("POST", "/broadcasts", bad); code != 400 {
			t.Fatalf("%v: %d %v", bad, code, out)
		}
	}
	if code, _ := owner.do("POST", "/broadcasts", map[string]any{"channel": "both", "audience": "all", "app": map[string]any{"title": en("x")}}); code != 409 {
		t.Fatalf("both without a bot: %d", code)
	}

	// the owner sends to everyone
	code, out = owner.do("POST", "/broadcasts", map[string]any{"channel": "app", "audience": "all", "app": map[string]any{
		"title": map[string]string{"fa": "سلام {name}", "en": "Hi {name}"}, "body": en("{days} days left"), "priority": "high",
		"action": map[string]any{"type": "link", "url": "https://example.org/news"}}})
	if code != 202 || out["total"] != 4.0 || out["startedAt"] == 0.0 {
		t.Fatalf("send: %d %v", code, out)
	}
	first := out["id"].(float64)
	code, ans, _ = appCheck(t, ts.URL, "/sub/alice-token-0123456789/notify", appUA)
	if code != 200 || len(ans.Items) != 1 {
		t.Fatalf("alice: %d %+v", code, ans)
	}
	it := ans.Items[0]
	if len(it.Title) != 2 || len(it.Body) != 2 || it.Title["en"] != "Hi alice" || it.Title["fa"] != "سلام alice" ||
		it.Body["en"] != "10 days left" || it.Body["fa"] != "10 days left" ||
		it.Priority != "high" || it.Auto != "" || it.Read || it.Action["type"] != "link" || it.Action["url"] != "https://example.org/news" {
		t.Fatalf("item: %+v", it)
	}
	cursor := ans.Cursor
	if cursor < it.ID {
		t.Fatalf("cursor %d before item %d", cursor, it.ID)
	}
	// the same answer again from the cursor: nothing new; the app's other addresses work too
	for _, p := range []string{"/sub/alice-token-0123456789/notify", "/sub/alice-token-0123456789/dunvex/notify",
		"/sub/alice-token-0123456789/app/dunvex/notify"} {
		if code, again, _ := appCheck(t, ts.URL, fmt.Sprintf("%s?since=%d", p, cursor), appUA); code != 200 || len(again.Items) != 0 || again.Cursor != cursor {
			t.Fatalf("%s again: %d %+v", p, code, again)
		}
	}
	// a cursor this database never gave (a restore): everything current again
	if _, fresh, _ := appCheck(t, ts.URL, "/sub/alice-token-0123456789/notify?since=99999999", appUA); len(fresh.Items) != 1 || fresh.Items[0].ID != it.ID {
		t.Fatalf("foreign cursor: %+v", fresh)
	}
	// read report
	appCheck(t, ts.URL, fmt.Sprintf("/sub/alice-token-0123456789/notify?since=%d&read=%d,abc,0", cursor, it.ID), appUA)
	_, out = owner.do("GET", "/broadcasts", nil)
	n0 := out["notices"].([]any)[0].(map[string]any)
	if n0["id"] != first || n0["total"] != 4.0 || n0["delivered"] != 1.0 || n0["read"] != 1.0 {
		t.Fatalf("counts: %v", n0)
	}
	if app := out["app"].(map[string]any); app["users"] != 1.0 {
		t.Fatalf("apps: %v", app)
	}
	if _, again, _ := appCheck(t, ts.URL, "/sub/alice-token-0123456789/notify", appUA); len(again.Items) != 1 || !again.Items[0].Read {
		t.Fatalf("read from another device: %+v", again)
	}

	// a held request answers as soon as a new one is sent; one outside its audience keeps waiting
	type result struct {
		ans  notifyAns
		took time.Duration
	}
	_, c0, _ := appCheck(t, ts.URL, "/sub/carl-token-0123456789/notify", appUA)
	done, carl := make(chan result, 1), make(chan result, 1)
	go func() {
		start := time.Now()
		_, a, _ := appCheck(t, ts.URL, fmt.Sprintf("/sub/alice-token-0123456789/notify?since=%d&wait=20", cursor), appUA)
		done <- result{a, time.Since(start)}
	}()
	go func() {
		start := time.Now()
		_, a, _ := appCheck(t, ts.URL, fmt.Sprintf("/sub/carl-token-0123456789/notify?since=%d&wait=3", c0.Cursor), appUA)
		carl <- result{a, time.Since(start)}
	}()
	time.Sleep(300 * time.Millisecond)
	code, out = owner.do("POST", "/broadcasts", map[string]any{"channel": "app", "audience": "selected",
		"userIds": []int64{1, 2}, "app": map[string]any{"title": en("Maintenance tonight"), "action": map[string]any{"type": "renew"}}})
	if code != 202 || out["total"] != 2.0 {
		t.Fatalf("selected: %d %v", code, out)
	}
	second := out["id"].(float64)
	var held result
	select {
	case held = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the held request was not woken")
	}
	if held.took > 5*time.Second || len(held.ans.Items) != 1 || len(held.ans.Items[0].Title) != 1 || held.ans.Items[0].Title["en"] != "Maintenance tonight" ||
		held.ans.Items[0].Action["type"] != "renew" || !strings.Contains(held.ans.Items[0].Action["url"].(string), "/sub/alice-token-0123456789") {
		t.Fatalf("held: %v %+v", held.took, held.ans)
	}
	if c := <-carl; c.took < 2*time.Second || len(c.ans.Items) != 0 {
		t.Fatalf("carl was woken by one that is not his: %v %+v", c.took, c.ans)
	}
	cursor = held.ans.Cursor

	// taking it back: the app hears it as withdrawn
	if code, _ := reseller.do("POST", fmt.Sprintf("/broadcasts/app/%d/cancel", int64(second)), nil); code != 404 {
		t.Fatalf("a reseller took back the owner's: %d", code)
	}
	if code, out := owner.do("POST", fmt.Sprintf("/broadcasts/app/%d/cancel", int64(second)), nil); code != 200 {
		t.Fatalf("cancel: %d %v", code, out)
	}
	if code, _ := owner.do("POST", fmt.Sprintf("/broadcasts/app/%d/cancel", int64(second)), nil); code != 409 {
		t.Fatalf("cancel twice: %d", code)
	}
	_, ans, _ = appCheck(t, ts.URL, fmt.Sprintf("/sub/alice-token-0123456789/notify?since=%d", cursor), appUA)
	if len(ans.Items) != 0 || len(ans.Withdrawn) != 1 || ans.Withdrawn[0] != held.ans.Items[0].ID {
		t.Fatalf("withdrawn: %+v", ans)
	}
	// bob never got it: nothing to take back from him, and a fresh app gets only the first
	_, ans, _ = appCheck(t, ts.URL, "/sub/bob-token-0123456789/notify", appUA)
	if len(ans.Items) != 1 || len(ans.Withdrawn) != 0 {
		t.Fatalf("bob: %+v", ans)
	}

	// a reseller reaches only their own users; written in Russian only, English carries the Russian
	code, out = reseller.do("POST", "/broadcasts", map[string]any{"channel": "app", "audience": "all",
		"app": map[string]any{"title": map[string]string{"ru": "От вашего продавца"}}})
	if code != 202 || out["total"] != 1.0 {
		t.Fatalf("reseller send: %d %v", code, out)
	}
	if _, out := reseller.do("GET", "/broadcasts", nil); len(out["notices"].([]any)) != 1 {
		t.Fatalf("reseller history: %v", out["notices"])
	}
	_, ans, _ = appCheck(t, ts.URL, "/sub/sam-token-0123456789/notify", appUA)
	if s := ans.Items[len(ans.Items)-1]; len(ans.Items) != 2 || len(s.Title) != 2 || s.Title["ru"] != "От вашего продавца" ||
		s.Title["en"] != "От вашего продавца" || len(s.Body) != 2 || s.Body["en"] != "" {
		t.Fatalf("sam: %+v", ans)
	}

	// later: nothing until its time comes
	code, out = owner.do("POST", "/broadcasts", map[string]any{"channel": "app", "audience": "all",
		"app": map[string]any{"title": en("Tomorrow"), "startAt": now + 3600, "expireAt": now + 7200}})
	if code != 202 || out["startedAt"] != 0.0 || out["total"] != 0.0 {
		t.Fatalf("scheduled: %d %v", code, out)
	}
	later := int64(out["id"].(float64))
	_, ans, _ = appCheck(t, ts.URL, "/sub/carl-token-0123456789/notify", appUA)
	if len(ans.Items) != 1 {
		t.Fatalf("carl before: %+v", ans)
	}
	st.DB.Exec(`UPDATE app_notices SET start_at=? WHERE id=?`, now-1, later)
	srv.NoticeTick()
	_, ans, _ = appCheck(t, ts.URL, fmt.Sprintf("/sub/carl-token-0123456789/notify?since=%d", ans.Cursor), appUA)
	if len(ans.Items) != 1 || ans.Items[0].Title["en"] != "Tomorrow" || ans.Items[0].Expires != now+7200 {
		t.Fatalf("carl after: %+v", ans)
	}

	// pages of fifty
	for i := 0; i < 55; i++ {
		owner.do("POST", "/broadcasts", map[string]any{"channel": "app", "audience": "selected", "userIds": []int64{4},
			"app": map[string]any{"title": en(fmt.Sprint("many ", i)), "priority": "low"}})
	}
	_, page, _ := appCheck(t, ts.URL, "/sub/carl-token-0123456789/notify", appUA)
	if len(page.Items) != 50 || !page.More {
		t.Fatalf("first page: %d %v", len(page.Items), page.More)
	}
	_, page, _ = appCheck(t, ts.URL, fmt.Sprintf("/sub/carl-token-0123456789/notify?since=%d", page.Cursor), appUA)
	if len(page.Items) != 7 || page.More {
		t.Fatalf("second page: %d %v", len(page.Items), page.More)
	}

	// strangers and other methods
	if code, _, _ := appCheck(t, ts.URL, "/sub/nobody-token-0123456789/notify", appUA); code == 200 {
		t.Fatal("a stranger got an answer")
	}
	req, _ := http.NewRequest("POST", ts.URL+"/sub/alice-token-0123456789/notify", nil)
	if res, _ := http.DefaultClient.Do(req); res.StatusCode != 405 {
		t.Fatalf("POST: %d", res.StatusCode)
	}

	// the rate: past it, 429 with when to come back
	var last int
	var hdr http.Header
	for i := 0; i <= notifyRate; i++ {
		last, _, hdr = appCheck(t, ts.URL, "/sub/bob-token-0123456789/notify?since=1", appUA)
	}
	if last != 429 || hdr.Get("Retry-After") == "" {
		t.Fatalf("rate: %d %v", last, hdr)
	}
}

func TestAppNotificationsBoth(t *testing.T) {
	srv, st, ts := newNotifyServer(t)
	var mu sync.Mutex
	got := map[float64][]string{}
	tg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var f map[string]any
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &f)
		if strings.HasSuffix(r.URL.Path, "/getUpdates") {
			time.Sleep(20 * time.Millisecond)
			json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": []any{}})
			return
		}
		if strings.HasSuffix(r.URL.Path, "/sendMessage") {
			mu.Lock()
			got[f["chat_id"].(float64)] = append(got[f["chat_id"].(float64)], f["text"].(string))
			mu.Unlock()
		}
		json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": map[string]any{"message_id": 1, "username": "b"}})
	}))
	defer tg.Close()
	st.SetSetting("tg_token", "123:test")
	st.SetSetting("tg_api", tg.URL)
	st.SetSetting("tg_admins", "42")
	st.CreateUser(&store.User{Name: "alice", UUID: util.UUID(), Password: "p", SubToken: "alice-token-0123456789", Enabled: true, TGChat: 500})
	st.CreateUser(&store.User{Name: "carl", UUID: util.UUID(), Password: "p", SubToken: "carl-token-0123456789", Enabled: true})
	tgBot := bot.New(bot.Deps{St: st, Mgr: srv.Mgr, Sys: srv.Sys, Version: "test", SubURL: func(u *store.User) string { return "https://x/" + u.SubToken }})
	tgBot.Reload()
	srv.Bot = tgBot
	owner := newClient(t, ts.URL)
	owner.do("POST", "/login", map[string]string{"username": "boss", "password": "owner-pass-1"})

	msg := map[string]any{"channel": "both", "audience": "all", "button": true,
		"app": map[string]any{"title": map[string]string{"fa": "خبر <تازه>", "en": "News"},
			"body": map[string]string{"fa": "سلام {name}", "en": "Hi {name}"}}}
	// a test: the Telegram half to the bot's admins
	if code, out := owner.do("POST", "/broadcasts", map[string]any{"channel": "both", "audience": "all", "test": true,
		"app": msg["app"]}); code != 200 || out["sent"] != 1.0 {
		t.Fatalf("test: %d %v", code, out)
	}
	if code, _ := owner.do("POST", "/broadcasts", map[string]any{"channel": "app", "audience": "all", "test": true,
		"app": msg["app"]}); code != 400 {
		t.Fatalf("an app test: %d", code)
	}
	code, out := owner.do("POST", "/broadcasts", msg)
	if code != 202 || out["total"] != 2.0 || !strings.Contains(out["telegram"].(string), `"id"`) {
		t.Fatalf("both: %d %v", code, out)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(got[500])
		mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	mu.Lock()
	if len(got[500]) != 1 || got[500][0] != "<b>خبر &lt;تازه&gt;</b>\n\nسلام alice" {
		t.Fatalf("telegram: %v", got)
	}
	mu.Unlock()
	if _, ans, _ := appCheck(t, ts.URL, "/sub/carl-token-0123456789/notify", appUA); len(ans.Items) != 1 || ans.Items[0].Body["en"] != "Hi carl" {
		t.Fatalf("app: %+v", ans)
	}
	_, out = owner.do("GET", "/broadcasts", nil)
	if len(out["history"].([]any)) != 1 || len(out["notices"].([]any)) != 1 {
		t.Fatalf("history: %v / %v", out["history"], out["notices"])
	}
}

func TestAppNotificationRules(t *testing.T) {
	srv, st, ts := newNotifyServer(t)
	now := time.Now().Unix()
	eve := &store.User{Name: "eve", UUID: util.UUID(), Password: "p", SubToken: "eve-token-0123456789", Enabled: true,
		ExpireAt: now + 2*86400, CreatedAt: now - 30*86400, DataLimit: 10 << 30}
	st.CreateUser(eve)
	st.DB.Exec(`UPDATE users SET used_down=? WHERE id=?`, int64(9)<<30, eve.ID)
	trial := &store.User{Name: "trial", UUID: util.UUID(), Password: "p", SubToken: "trial-token-0123456789", Enabled: true,
		ExpireAt: now + 86400} // a one-day plan: no "ends soon" on its first day
	st.CreateUser(trial)
	owner := newClient(t, ts.URL)
	owner.do("POST", "/login", map[string]string{"username": "boss", "password": "owner-pass-1"})
	again := func() { // the rules are looked at once a minute per user
		srv.ntf.mu.Lock()
		srv.ntf.ruled = nil
		srv.ntf.build.checked = time.Time{} // and the apps folder
		srv.ntf.mu.Unlock()
	}

	// all off: nothing
	if _, ans, _ := appCheck(t, ts.URL, "/sub/eve-token-0123456789/notify", appUA); len(ans.Items) != 0 {
		t.Fatalf("rules off: %+v", ans)
	}
	if code, out := owner.do("PUT", "/notify/settings", map[string]any{"rules": map[string]any{"expiry": map[string]any{"on": true, "days": 31}}}); code != 400 {
		t.Fatalf("31 days: %d %v", code, out)
	}
	code, out := owner.do("PUT", "/notify/settings", map[string]any{"every": 60, "rules": map[string]any{
		"expiry": map[string]any{"on": true, "days": 3}, "data80": map[string]any{"on": true}, "data100": map[string]any{"on": true},
		"update":   map[string]any{"on": true, "title": map[string]string{"en": "Update to {version}", "fa": noticeDefaults["update"].Title["fa"]}},
		"shutdown": map[string]any{"on": true}, "server": map[string]any{"on": true}}})
	if code != 200 || out["every"] != 60.0 {
		t.Fatalf("settings: %d %v", code, out)
	}
	if own := out["rules"].(map[string]any)["update"].(map[string]any)["title"].(map[string]any); len(own) != 1 || own["en"] != "Update to {version}" {
		t.Fatalf("own wording (the default dropped): %v", own)
	}
	for _, bad := range []map[string]any{{"title": map[string]string{"xx": "x"}}, {"body": map[string]string{"zh": strings.Repeat("长", 1001)}}} {
		bad["on"] = true
		if code, out := owner.do("PUT", "/notify/settings", map[string]any{"rules": map[string]any{"expiry": bad}}); code != 400 {
			t.Fatalf("%v: %d %v", bad, code, out)
		}
	}
	os.MkdirAll(filepath.Join(srv.Home, "apps"), 0o755)
	os.WriteFile(filepath.Join(srv.Home, "apps", "release.json"), []byte(`{"version":"1.2.0"}`), 0o644)
	again()

	code, ans, _ := appCheck(t, ts.URL, "/sub/eve-token-0123456789/notify", appUA)
	auto := map[string]notifyItem{}
	for _, it := range ans.Items {
		auto[it.Auto] = it
	}
	if code != 200 || len(ans.Items) != 3 || ans.Poll.Every != 3600 {
		t.Fatalf("eve: %d %+v", code, ans)
	}
	if it := auto["expiry"]; it.Body["en"] != "Days left: 2. Renew now to stay connected." || it.Body["fa"] != "۲ روز مانده است. برای اینکه وصل بمانید، همین حالا تمدید کنید." ||
		it.Body["ru"] != "Осталось дней: 2. Продлите сейчас, чтобы не потерять подключение." || len(it.Title) != len(noticeLangs) ||
		len(it.Body) != len(noticeLangs) || it.Action["type"] != "renew" || it.Expires != eve.ExpireAt {
		t.Fatalf("expiry: %+v", it)
	}
	if it := auto["data80"]; it.Body["en"] != "1.00 GiB left. Renew before it runs out." {
		t.Fatalf("data80: %+v", it)
	}
	if it := auto["update"]; it.Title["en"] != "Update to 1.2.0" || it.Title["tr"] != "Dunvex'in yeni sürümü çıktı" ||
		it.Body["zh"] != "1.2.0 版现可安装。" || it.Action["version"] != "1.2.0" {
		t.Fatalf("update: %+v", it)
	}
	if _, ans, _ := appCheck(t, ts.URL, "/sub/trial-token-0123456789/notify", appUA); len(ans.Items) != 1 || ans.Items[0].Auto != "update" {
		t.Fatalf("trial: %+v", ans)
	}
	cursor := ans.Cursor
	// asked again: the same events are not sent twice
	again()
	if _, ans, _ := appCheck(t, ts.URL, fmt.Sprintf("/sub/eve-token-0123456789/notify?since=%d", cursor), appUA); len(ans.Items) != 0 {
		t.Fatalf("twice: %+v", ans)
	}

	// renewed and updated: the warnings are taken back
	eve.ExpireAt, eve.ResetUsage = now+30*86400, true
	st.UpdateUser(eve)
	again()
	_, ans, _ = appCheck(t, ts.URL, fmt.Sprintf("/sub/eve-token-0123456789/notify?since=%d", cursor), "Dunvex/1.2.0 (windows; desktop)")
	if len(ans.Withdrawn) != 3 || len(ans.Items) != 0 {
		t.Fatalf("renewed: %+v", ans)
	}
	cursor = ans.Cursor
	// used up
	st.DB.Exec(`UPDATE users SET used_down=? WHERE id=?`, int64(11)<<30, eve.ID)
	again()
	_, ans, _ = appCheck(t, ts.URL, fmt.Sprintf("/sub/eve-token-0123456789/notify?since=%d", cursor), "Dunvex/1.2.0 (windows; desktop)")
	if len(ans.Items) != 1 || ans.Items[0].Auto != "data100" || ans.Items[0].Priority != "high" {
		t.Fatalf("used up: %+v", ans)
	}
	cursor = ans.Cursor

	// a new line: the first look only notes what is there
	in := &store.Inbound{Preset: "vless-reality-universal", Port: 443, Enabled: true, Params: protocol.Defaults(protocol.Get("vless-reality-universal"), nil, "")}
	st.CreateInbound(in)
	srv.NoticeTick()
	if st.GetSetting(noticeSeenSetting, "") == "" {
		t.Fatal("the first look noted nothing")
	}
	again()
	if _, ans, _ := appCheck(t, ts.URL, fmt.Sprintf("/sub/eve-token-0123456789/notify?since=%d", cursor), appUA); len(ans.Items) != 0 {
		t.Fatalf("first look: %+v", ans)
	}
	eve.ResetUsage = true
	st.UpdateUser(eve) // connects again
	again()
	_, ans, _ = appCheck(t, ts.URL, fmt.Sprintf("/sub/eve-token-0123456789/notify?since=%d", cursor), appUA)
	cursor = ans.Cursor
	in2 := &store.Inbound{Preset: "hysteria2", Port: 8443, Enabled: true, Params: protocol.Defaults(protocol.Get("hysteria2"), nil, "")}
	if err := st.CreateInbound(in2); err != nil {
		t.Fatal(err)
	}
	srv.NoticeTick()
	srv.NoticeTick() // seen now: once
	_, ans, _ = appCheck(t, ts.URL, fmt.Sprintf("/sub/eve-token-0123456789/notify?since=%d", cursor), appUA)
	if len(ans.Items) != 1 || ans.Items[0].Auto != "server" || ans.Items[0].Action["key"] != fmt.Sprint(in2.ID) ||
		!strings.Contains(ans.Items[0].Title["en"], "Just added: ") || !strings.Contains(ans.Items[0].Title["en"], protocol.Get("hysteria2").Name) {
		t.Fatalf("new line: %+v", ans)
	}
	cursor = ans.Cursor

	// a relay in front of this server switched to shutdown mode, and back
	relay := &store.Node{ID: 77, Name: "Tehran", Role: store.RoleRelay}
	srv.noticeNetState(relay, "filtered", "shutdown")
	_, ans, _ = appCheck(t, ts.URL, fmt.Sprintf("/sub/eve-token-0123456789/notify?since=%d", cursor), appUA)
	if len(ans.Items) != 1 || ans.Items[0].Auto != "shutdown" || !strings.Contains(ans.Items[0].Body["en"], "Tehran") || ans.Items[0].Action != nil {
		t.Fatalf("shutdown: %+v", ans)
	}
	sid, cursor := ans.Items[0].ID, ans.Cursor
	srv.noticeNetState(relay, "shutdown", "normal")
	_, ans, _ = appCheck(t, ts.URL, fmt.Sprintf("/sub/eve-token-0123456789/notify?since=%d", cursor), appUA)
	if len(ans.Withdrawn) != 1 || ans.Withdrawn[0] != sid {
		t.Fatalf("back online: %+v", ans)
	}

	// the owner's view: what each rule sent
	_, out = owner.do("GET", "/notify/settings", nil)
	stats := out["stats"].(map[string]any)
	if stats["expiry"].(map[string]any)["total"] != 1.0 || stats["update"].(map[string]any)["total"] != 2.0 ||
		stats["server"].(map[string]any)["delivered"] != 1.0 || out["app"].(map[string]any)["users"] != 2.0 {
		t.Fatalf("stats: %v / %v", stats, out["app"])
	}
	if n := noticeIDs(out["recent"].(map[string]any)["shutdown"].([]any)); len(n) != 1 {
		t.Fatalf("recent: %v", out["recent"])
	}
}

func TestNoticePrune(t *testing.T) {
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Now().Unix()
	u := &store.User{Name: "u", UUID: util.UUID(), SubToken: "u-token-0123456789", Enabled: true}
	st.CreateUser(u)
	n := &store.Notice{CreatedAt: now - 90*86400, By: "boss", Audience: "all", Title: store.Texts{"en": "old"}, ExpireAt: now - 40*86400}
	st.CreateNotice(n)
	st.StartNotice(n.ID, []int64{u.ID, 9999}, now-90*86400)
	items, _ := st.NoticesFor(u.ID, 0, 10)
	st.MarkNoticesDelivered(u.ID, []int64{items[0].ID}, now)
	if err := st.PruneNotices(now); err != nil {
		t.Fatal(err)
	}
	got, _ := st.NoticeByID(n.ID)
	if left, _ := st.NoticesFor(u.ID, 0, 10); len(left) != 0 || got.Total != 2 || got.Delivered != 1 {
		t.Fatalf("pruned: %d left, %+v", len(left), got)
	}
}

// The texts the app gets: English always, every language written, the gaps
// filled from English or else the first language written, each filled in the
// language its text is in.
func TestAppTexts(t *testing.T) {
	fill := func(lang, text string) string { return strings.ReplaceAll(text, "{days}", lang+":3") }
	for _, c := range []struct {
		title, body store.Texts
		wantT       map[string]string
		wantB       map[string]string
	}{
		// Persian only: English carries the Persian, filled as Persian
		{store.Texts{"fa": "سلام"}, store.Texts{"fa": "{days} روز"},
			map[string]string{"fa": "سلام", "en": "سلام"}, map[string]string{"fa": "fa:3 روز", "en": "fa:3 روز"}},
		// Chinese with no title of its own: English's
		{store.Texts{"en": "Hi"}, store.Texts{"en": "{days} days", "zh": "{days} 天"},
			map[string]string{"en": "Hi", "zh": "Hi"}, map[string]string{"en": "en:3 days", "zh": "zh:3 天"}},
		// no English, two others: English takes the first in noticeLangs' order
		{store.Texts{"tk": "Salam", "ru": "Привет"}, nil,
			map[string]string{"en": "Привет", "ru": "Привет", "tk": "Salam"}, map[string]string{"en": "", "ru": "", "tk": ""}},
		// nothing at all: English, empty
		{nil, nil, map[string]string{"en": ""}, map[string]string{"en": ""}},
	} {
		gotT, gotB := appTexts(c.title, c.body, fill)
		if fmt.Sprint(gotT) != fmt.Sprint(c.wantT) || fmt.Sprint(gotB) != fmt.Sprint(c.wantB) {
			t.Errorf("%v / %v: got %v / %v, want %v / %v", c.title, c.body, gotT, gotB, c.wantT, c.wantB)
		}
	}
	long, _ := appTexts(store.Texts{"my": strings.Repeat("က", 150)}, nil, fill)
	if n := len([]rune(long["my"])); n != notifyTitle || long["en"] != long["my"] {
		t.Errorf("clipped title: %d runes", n)
	}
	// Telegram's half: the bot's language, else English, else the first written, title and text together
	for _, c := range []struct {
		title, body        store.Texts
		lang, wantT, wantB string
	}{
		{store.Texts{"fa": "ف", "en": "E"}, store.Texts{"en": "e"}, "fa", "ف", ""},
		{store.Texts{"en": "E"}, store.Texts{"en": "e"}, "fa", "E", "e"},
		{store.Texts{"zh": "中"}, store.Texts{"ar": "ع"}, "en", "中", ""},
		{store.Texts{"zh": "中"}, store.Texts{"ar": "ع"}, "ar", "", "ع"},
	} {
		if gt, gb := pairIn(c.title, c.body, c.lang); gt != c.wantT || gb != c.wantB {
			t.Errorf("pairIn %v %v %s: %q %q", c.title, c.body, c.lang, gt, gb)
		}
	}
}

// Every automatic notification has its own wording in every language the app
// shows, with the same placeholders as the English and only its own.
func TestNoticeDefaults(t *testing.T) {
	ph := regexp.MustCompile(`\{[a-z]+\}`)
	set := func(s string) string {
		p := ph.FindAllString(s, -1)
		slices.Sort(p)
		return strings.Join(slices.Compact(p), " ")
	}
	for _, name := range noticeRuleNames {
		d, ok := noticeDefaults[name]
		if !ok {
			t.Fatalf("%s: no default wording", name)
		}
		for what, texts := range map[string]store.Texts{"title": d.Title, "body": d.Body} {
			if len(texts) != len(noticeLangs) {
				t.Errorf("%s %s: %d languages, want %d", name, what, len(texts), len(noticeLangs))
			}
			for _, l := range noticeLangs {
				v := texts[l]
				if strings.TrimSpace(v) == "" || len([]rune(v)) > map[string]int{"title": notifyTitle, "body": notifyBody}[what] {
					t.Errorf("%s %s %s: %q", name, what, l, v)
				}
				if set(v) != set(texts["en"]) {
					t.Errorf("%s %s %s: placeholders %q, English has %q", name, what, l, set(v), set(texts["en"]))
				}
				for _, p := range ph.FindAllString(v, -1) {
					if !slices.Contains(d.Fields, p) {
						t.Errorf("%s %s %s: %s is not one of its fields %v", name, what, l, p, d.Fields)
					}
				}
			}
		}
	}
}
