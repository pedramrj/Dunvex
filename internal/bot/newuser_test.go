package bot

import (
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
)

// "name GB days devices": 0 is no limit. A word that is no number is none, and
// neither is data or a time that is left out: "thanks" is no user without limits.
func TestNewUserLine(t *testing.T) {
	for text, want := range map[string]newUserPlan{
		"ali 5 30":      {name: "ali", gb: 5, days: 30},
		"ali 5 30 2":    {"ali", 5, 30, 2},
		"ali 0 0":       {name: "ali"},
		"ali 0 0 0":     {name: "ali"},
		"ali ۵۰ ۳۰ ۲":   {"ali", 50, 30, 2},
		"ali ٥٠ ٣٠ ٢":   {"ali", 50, 30, 2},
		"ali 50,5 30":   {name: "ali", gb: 50.5, days: 30},
		"ali ۰٫۵ 1 100": {"ali", 0.5, 1, 100},
	} {
		if got, ok := newUserLine(text); !ok || got != want {
			t.Errorf("%q: %+v %v, want %+v", text, got, ok, want)
		}
	}
	for _, text := range []string{"", " ", "ali", "ali 5", "ali 50GB 30 2", "ali 50 GB 30", "ali x", "ali 5 1.5", "ali 5 30 1.5", "ali nan 30", "ali -5", "ali 5 -30", "ali 5 3651", "ali 5 30 101", "ali 99999999", "ali 1 000 30 2", "ali 5 30 2 thanks", "ali 1 000 30", "ali ۱ ۰۰۰ ۳۰", "ali 10 000 30", "ali 1 000", "ali 5 30 000"} {
		if got, ok := newUserLine(text); ok {
			t.Errorf("%q is read as %+v", text, got)
		}
	}
}

// adminBot is a bot whose admin 42 writes to it.
func adminBot(t *testing.T, admins string) (*Bot, *fakeTelegram, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	fake := &fakeTelegram{}
	tg := httptest.NewServer(fake)
	t.Cleanup(tg.Close)
	for k, v := range map[string]string{"tg_token": "123:test", "tg_api": tg.URL, "tg_admins": admins, "tg_lang": "en"} {
		st.SetSetting(k, v)
	}
	b := New(Deps{St: st, Sys: sysinfo.NewOfflineSampler(), Version: "test",
		Mgr:     engine.NewManager(st, dir, filepath.Join(dir, "run"), func() protocol.Env { return protocol.Env{} }),
		NewUser: func(name string) *store.User { u := &store.User{Name: name, Enabled: true}; u.GiveKeys(); return u },
		SubURL:  func(u *store.User) string { return "https://example.com/sub/" + u.SubToken }})
	b.Start()
	t.Cleanup(func() { st.SetSetting("tg_token", ""); b.Reload() }) // it stops asking
	return b, fake, st
}

// An admin's phone types ۵۰ as readily as 50. A line that cannot be read makes no
// user, above all none without a limit: the bot says how to write it, and waits.
func TestNewUserInAnyDigits(t *testing.T) {
	_, fake, st := adminBot(t, "42")
	fake.push(msg(42, "/new ali ۵۰ ۳۰ ۲"))
	fake.waitFor(t, "ali's QR code", func(m map[string]any) bool { return m["_method"] == "sendPhoto" && strings.Contains(text(m), "ali") })
	if ali, err := st.UserByName("ali"); err != nil || ali.DataLimit != 50<<30 || ali.IPLimit != 2 || ali.ExpireAt == 0 {
		t.Errorf("ali: %+v %v", ali, err)
	}

	fake.push(msg(42, "/new mina 50GB 30"))
	fake.waitFor(t, "how to write it", func(m map[string]any) bool { return strings.Contains(text(m), "name GB days devices") })
	if mina, err := st.UserByName("mina"); err == nil {
		t.Errorf("mina came in all the same: %+v", mina)
	}
	fake.push(msg(42, "mina 50 30"))
	fake.waitFor(t, "mina's QR code", func(m map[string]any) bool { return m["_method"] == "sendPhoto" && strings.Contains(text(m), "mina") })
	if mina, err := st.UserByName("mina"); err != nil || mina.DataLimit != 50<<30 || mina.ExpireAt == 0 {
		t.Errorf("mina: %+v %v", mina, err)
	}

	fake.push(msg(42, "/new tiny 0.0000000001 30")) // less than a byte is not no limit
	fake.waitFor(t, "tiny's QR code", func(m map[string]any) bool { return m["_method"] == "sendPhoto" && strings.Contains(text(m), "tiny") })
	if tiny, err := st.UserByName("tiny"); err != nil || tiny.DataLimit != 1 {
		t.Errorf("tiny: %+v %v", tiny, err)
	}
}

// What the bot asked for is given up when the admin goes on to something else: a
// command is a command, and what is written after another button is no new user.
func TestNewUserIsGivenUp(t *testing.T) {
	b, fake, st := adminBot(t, "42")
	if err := st.CreateUser(b.d.NewUser("ali")); err != nil {
		t.Fatal(err)
	}
	said := func(do func()) string { // the bot's last words after it
		fake.mu.Lock()
		before := len(fake.sent)
		fake.mu.Unlock()
		do()
		fake.mu.Lock()
		defer fake.mu.Unlock()
		if len(fake.sent) == before {
			return ""
		}
		return text(fake.sent[len(fake.sent)-1])
	}
	write := func(line string) func() { return func() { b.onText(42, line) } }
	button := func(data string) func() { return func() { b.onButton(42, 11, data) } }
	for name, c := range map[string]struct {
		do   func()
		says string
	}{
		"a command":      {write("/broadcast"), b.t("bc_pick")},
		"a search":       {write("/find ali"), b.t("results")},
		"the start":      {write("/start"), b.t("hello")},
		"another button": {button("ul:0"), b.t("users")},
		"the support":    {button("hpl"), ""}, // it says how many wait
	} {
		for how, ask := range map[string]func(){"the button": button("new"), "a refused line": write("/new mina 50GB 30")} {
			if got := said(ask); got != b.t("ask_new") {
				t.Fatalf("%s: the bot says %q", how, got)
			}
			if got := said(c.do); c.says != "" && got != c.says {
				t.Errorf("%s after %s: the bot says %q, want %q", name, how, got, c.says)
			}
			if got := said(write("sara 0 0")); got != b.t("hello") {
				t.Errorf("a line after %s and %s: the bot says %q", how, name, got)
			}
		}
	}
	if users, _ := st.Users(); len(users) != 1 {
		t.Errorf("%d users, want ali alone", len(users))
	}
}

// The admins' IDs as they are typed: an admin the bot does not know gets no
// answer, and nobody says why.
func TestAdminsInAnyDigits(t *testing.T) {
	b, _, _ := adminBot(t, "\u200f۴۲\u200f، 43؛\u2068٤٤\u2069\n\u200e45,46 47\ufeff") // copied from a chat, with its marks of direction
	b.mu.Lock()
	defer b.mu.Unlock()
	if got := b.adminList(); len(got) != 6 || got[0] != 42 || got[5] != 47 {
		t.Errorf("the admins are %v", got)
	}
}

// Two admins ask for a backup at the same moment: each gets a whole one.
func TestTwoBackupsAtOnce(t *testing.T) {
	b, fake, st := adminBot(t, "42")
	if err := st.CheckTools(); err != nil {
		t.Skip("no pg_dump / pg_restore here (embedded PostgreSQL has none): ", err)
	}
	var both sync.WaitGroup
	for range 2 {
		both.Go(func() { b.sendBackup(42) })
	}
	both.Wait()
	fake.mu.Lock()
	defer fake.mu.Unlock()
	files := 0
	for _, m := range fake.sent {
		if m["_method"] == "sendDocument" && len(m["_document"].(string)) > 0 {
			files++
		} else {
			t.Errorf("the bot says: %s", text(m))
		}
	}
	if files != 2 {
		t.Errorf("%d backups came, want two", files)
	}
}
