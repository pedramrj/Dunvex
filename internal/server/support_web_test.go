package server

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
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

// A person writes to support from their subscription page, with no Telegram
// at all: the conversation lands in the panel's inbox, an admin answers it
// there (no bot needed), and the answer shows on the page without the
// admin's name. Each subscription sees only its own conversation; the
// support settings' length and hourly limits hold, and support that is off
// is not offered.
func TestWebSupport(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	hash, _ := HashPassword("owner-pass-1")
	st.UpsertAdmin("boss", hash)
	srv := &Server{Home: dir, Version: "test", St: st, Sys: sysinfo.NewOfflineSampler()}
	srv.Mgr = engine.NewManager(st, dir, filepath.Join(dir, "run"), func() protocol.Env { return protocol.Env{Host: "203.0.113.10"} })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	for _, name := range []string{"sara", "omid"} {
		st.CreateUser(&store.User{Name: name, UUID: util.UUID(), Password: util.RandomString(16), SubToken: name + "-token-0123456789",
			Enabled: true, ResetPeriod: "none", ExpireAt: time.Now().Add(30 * 24 * time.Hour).Unix()})
	}
	bot.SaveSupport(st, bot.SupportSettings{On: true, MaxLen: 40, Rate: 3})

	call := func(method, path, body string) (int, map[string]any) {
		req, _ := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		out := map[string]any{}
		json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}
	sara := "/sub/sara-token-0123456789/support"

	if code, out := call("GET", sara, ""); code != 200 || len(out["messages"].([]any)) != 0 {
		t.Fatalf("an empty conversation: %d %v", code, out)
	}
	if code, out := call("POST", sara, `{"text":"  the link stopped working  "}`); code != 200 || out["text"] != "the link stopped working" {
		t.Fatalf("writing: %d %v", code, out)
	}
	if code, out := call("POST", sara, `{"text":"`+strings.Repeat("x", 41)+`"}`); code != 400 || out["code"] != "long" {
		t.Fatalf("a message over the length limit: %d %v", code, out)
	}
	if code, out := call("POST", sara, `{"text":"   "}`); code != 400 || out["code"] != "empty" {
		t.Fatalf("an empty message: %d %v", code, out)
	}

	// the panel: the conversation is in the inbox; the answer needs no bot
	owner := newClient(t, ts.URL)
	owner.do("POST", "/login", map[string]string{"username": "boss", "password": "owner-pass-1"})
	_, inbox := owner.do("GET", "/support", nil)
	threads := inbox["threads"].([]any)
	if len(threads) != 1 {
		t.Fatalf("inbox: %v", inbox)
	}
	th := threads[0].(map[string]any)
	if th["name"] != "sara" || th["user"] == nil || !store.IsWebSupportChat(int64(th["chat"].(float64))) {
		t.Fatalf("the web conversation: %v", th)
	}
	id := itoa(int64(th["id"].(float64)))
	owner.do("POST", "/support/threads/"+id+"/seen", nil)
	if code, out := owner.do("POST", "/support/threads/"+id+"/reply", map[string]string{"text": "fixed, try again"}); code != 200 {
		t.Fatalf("answer: %d %v", code, out)
	}
	if code, _ := owner.do("POST", "/support/threads/"+id+"/typing", nil); code != 204 {
		t.Fatalf("typing on a web conversation: %d", code)
	}

	// the page shows the answer, not who wrote it
	req, _ := http.NewRequest("GET", ts.URL+sara, nil)
	res, _ := http.DefaultClient.Do(req)
	raw, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if bytes.Contains(raw, []byte("boss")) {
		t.Fatalf("the page names the admin: %s", raw)
	}
	_, out := call("GET", sara, "")
	msgs := out["messages"].([]any)
	if len(msgs) != 2 || msgs[1].(map[string]any)["text"] != "fixed, try again" || msgs[1].(map[string]any)["staff"] != true ||
		msgs[0].(map[string]any)["seen"] != true {
		t.Fatalf("the conversation on the page: %v", msgs)
	}

	// another subscription has its own (empty) conversation
	if _, out := call("GET", "/sub/omid-token-0123456789/support", ""); len(out["messages"].([]any)) != 0 {
		t.Fatalf("omid saw sara's conversation: %v", out)
	}

	// three an hour
	call("POST", sara, `{"text":"two"}`)
	call("POST", sara, `{"text":"three"}`)
	if code, out := call("POST", sara, `{"text":"four"}`); code != 429 || out["code"] != "rate" {
		t.Fatalf("over the hourly limit: %d %v", code, out)
	}

	// the page offers it while support is on
	pageHas := func(want string) bool {
		req, _ := http.NewRequest("GET", ts.URL+"/sub/sara-token-0123456789?lang=en", nil)
		req.Header.Set("Accept", "text/html")
		req.Header.Set("User-Agent", "Mozilla/5.0")
		req.Header.Set("Accept-Encoding", "gzip")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		zr, err := gzip.NewReader(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(zr)
		return strings.Contains(string(b), want)
	}
	if !pageHas("Talk to support") {
		t.Error("the page does not offer support")
	}
	bot.SaveSupport(st, bot.SupportSettings{On: false})
	if pageHas("Talk to support") {
		t.Error("the page offers support that is off")
	}
	if code, out := call("POST", sara, `{"text":"hello?"}`); code != 404 || out["code"] != "off" {
		t.Fatalf("writing while support is off: %d %v", code, out)
	}
}
