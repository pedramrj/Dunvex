package bot

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/store"
)

// The line about an update in the bot's language: what went where, or what
// failed and why, each on a line of its own. A night that went well does not
// ring. The server's lines are those of internal/server's tests.
func TestUpdateText(t *testing.T) {
	plain := strings.NewReplacer("\u2068", "", "\u2069", "")
	for _, c := range []struct {
		lang, line, want string
		quiet            bool
	}{
		{"fa", "nightly update: Dunvex v1.48.0 is on this server, Frankfurt, Helsinki; not in reach: Vienna",
			"<b>به‌روزرسانی شبانه</b>\nنسخه v1.48.0 روی این سرور، Frankfurt و Helsinki نصب شد\nVienna در دسترس نبود", true},
		{"en", "nightly update: Dunvex v1.48.0 is on this server, Frankfurt, Helsinki; not in reach: Vienna",
			"<b>Nightly update</b>\nVersion v1.48.0 is on this server, Frankfurt and Helsinki\nNot in reach: Vienna", true},
		{"en", "boss: Dunvex v1.48.0 is on Frankfurt", "<b>boss</b>\nVersion v1.48.0 is on Frankfurt", false},
		{"fa", "nightly update: Dunvex v1.48.0 is on Frankfurt; left for the next night: Helsinki, Tehran",
			"<b>به‌روزرسانی شبانه</b>\nنسخه v1.48.0 روی Frankfurt نصب شد\nبه‌روزرسانی Helsinki و Tehran به شب بعد ماند", true},
		{"en", "nightly update: left for the next night: this server", "<b>Nightly update</b>\nLeft for the next night: this server", true},
		{"fa", "nightly update: Dunvex v1.48.0 did not work on Frankfurt, so v1.47.0 is back: no answer any more from Reality; Hysteria2; so it was not sent to Helsinki, Tehran",
			"<b>به‌روزرسانی شبانه</b>\nنسخه v1.48.0 روی Frankfurt کار نکرد و نسخه v1.47.0 برگشت: Reality; Hysteria2 دیگر جواب نداد\nبرای همین به Helsinki و Tehran فرستاده نشد", false},
		{"en", "nightly update: the update of Frankfurt failed: it did not come back on v1.48.0 within 9m0s; so it was not sent to Tehran",
			"<b>Nightly update</b>\nThe update of Frankfurt failed: it did not come back on the new version\nSo it was not sent to Tehran", false},
		{"en", "Dunvex v1.48.0 did not work on this server, so v1.47.0 is back: xray does not run",
			"Version v1.48.0 did not work on this server, so v1.47.0 is back: xray does not run", false},
		{"fa", "nightly update: Dunvex v1.48.0 was not installed: an import is under way",
			"<b>به‌روزرسانی شبانه</b>\nنسخه v1.48.0 نصب نشد: پشتیبان‌گیری، بازگردانی یا انتقال کاربران در جریان بود", false},
		// what has no text stays as the server wrote it
		{"fa", "nightly update: Get https://api.github.com/x?a=<b>: i/o timeout", "<b>به‌روزرسانی شبانه</b>\nGet https://api.github.com/x?a=&lt;b&gt;: i/o timeout", false},
	} {
		got, quiet := updateText(c.lang, c.line)
		if plain.Replace(got) != c.want || quiet != c.quiet {
			t.Errorf("%s: %s\n got %q (quiet: %v)\nwant %q", c.lang, c.line, got, quiet, c.want)
		}
	}
	// a name between right-to-left words keeps its own direction
	if got, _ := updateText("fa", "boss: Dunvex v1.48.0 is on Frankfurt"); !strings.Contains(got, "\u2068Frankfurt\u2069") {
		t.Errorf("%q", got)
	}
}

// It reaches the admins, and by night without a sound when all went well.
func TestUpdateReachesTheAdmins(t *testing.T) {
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	fake := &fakeTelegram{}
	tg := httptest.NewServer(fake)
	defer tg.Close()
	st.SetSettings(map[string]string{"tg_token": "123:test", "tg_api": tg.URL, "tg_admins": "42", "tg_lang": "en"})
	b := New(Deps{St: st, Ticks: true})
	b.Start()
	for _, c := range []struct {
		line, version string
		silent        bool
	}{
		{"nightly update: Dunvex v1.48.0 is on this server", "v1.48.0", true},
		{"Dunvex v1.48.1 did not work on this server, so v1.48.0 is back: xray does not run", "v1.48.1", false},
	} {
		st.Log("update", "%s", c.line)
		m := fake.waitFor(t, "message about "+c.version, func(m map[string]any) bool {
			return m["_method"] == "sendMessage" && chatOf(m) == "42" && strings.Contains(text(m), "Version "+c.version)
		})
		if silent := m["disable_notification"] == true; silent != c.silent {
			t.Errorf("%s: %v", c.line, m)
		}
	}
}
