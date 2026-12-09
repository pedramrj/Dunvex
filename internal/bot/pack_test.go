package bot

import (
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
	"github.com/pedramrj/dunvex/internal/util"
)

// A linked user gets their emergency pack as a file from the button on their
// card, at most once a minute; a cut user, or a panel with the pack off,
// shows no button.
func TestEmergencyPackButton(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	mgr := engine.NewManager(st, dir, filepath.Join(dir, "run"), func() protocol.Env { return protocol.Env{} })
	var langs []bool
	b := New(Deps{St: st, Mgr: mgr, Sys: sysinfo.NewOfflineSampler(), Version: "test",
		SubURL: func(u *store.User) string { return "https://example.com/sub/" + u.SubToken },
		Emergency: func(u *store.User, lang string) (string, []byte, bool) {
			langs = append(langs, lang == "en")
			return "Dunvex-emergency-2026-12-03.html", []byte("<!doctype html>"), true
		}})
	fake := &fakeTelegram{}
	tg := httptest.NewServer(fake)
	defer tg.Close()
	st.SetSetting("tg_token", "123:test")
	st.SetSetting("tg_api", tg.URL)
	b.Reload()

	u := &store.User{Name: "sara", UUID: util.UUID(), Password: util.RandomString(16), SubToken: "sara-token-0123456789",
		Enabled: true, ResetPeriod: "none", DataLimit: 10 << 30, ExpireAt: time.Now().Add(30 * 24 * time.Hour).Unix(), TGChat: 77}
	if err := st.CreateUser(u); err != nil {
		t.Fatal(err)
	}
	if row := b.packRow(u); len(row) != 1 || row[0].Data != "em" {
		t.Fatalf("no pack button on the card: %v", row)
	}

	b.onButton(77, 1, "em")
	m := fake.waitFor(t, "the pack", func(m map[string]any) bool { return m["_method"] == "sendDocument" && chatOf(m) == "77" })
	if !strings.Contains(text(m), "بستهٔ اضطراری") {
		t.Fatalf("caption: %v", m)
	}
	if len(langs) != 1 || langs[0] {
		t.Fatalf("the pack was asked for in %v, want Persian (the bot's language)", langs)
	}
	b.onButton(77, 1, "em") // again at once: not built twice
	fake.waitFor(t, "wait", func(m map[string]any) bool {
		return m["_method"] == "sendMessage" && chatOf(m) == "77" && strings.Contains(text(m), "یک دقیقهٔ دیگر")
	})
	if len(langs) != 1 {
		t.Fatalf("built %d times within a minute", len(langs))
	}

	u.UsedDown = 11 << 30 // the data has run out
	if b.packRow(u) != nil {
		t.Fatal("a cut user is offered the pack")
	}
	u.UsedDown = 0
	st.SetSetting("sub_emergency", "false")
	if b.packRow(u) != nil {
		t.Fatal("the pack is offered while it is off")
	}
	if New(Deps{St: st}).packRow(u) != nil {
		t.Fatal("a pack button without a pack to send")
	}
}
