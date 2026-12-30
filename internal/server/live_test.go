package server

import (
	"bufio"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/live"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
)

// openStream opens GET /live for a signed-in client and returns its events as
// "<event> <data>" lines.
func openStream(t *testing.T, c *client) (next func() string, none func(time.Duration) bool) {
	req, _ := http.NewRequest("GET", c.base+"/live", nil)
	res, err := c.hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	if ct := res.Header.Get("Content-Type"); res.StatusCode != 200 || ct != "text/event-stream" {
		t.Fatalf("stream: %d %q", res.StatusCode, ct)
	}
	events := make(chan string, 32)
	go func() {
		sc := bufio.NewScanner(res.Body)
		ev := ""
		for sc.Scan() {
			l := sc.Text()
			switch {
			case strings.HasPrefix(l, "event: "):
				ev = strings.TrimPrefix(l, "event: ")
			case strings.HasPrefix(l, "data: ") && ev != "":
				events <- ev + " " + strings.TrimPrefix(l, "data: ")
				ev = ""
			}
		}
		close(events)
	}()
	next = func() string {
		select {
		case e := <-events:
			return e
		case <-time.After(5 * time.Second):
			t.Fatal("no event in 5 seconds")
		}
		return ""
	}
	none = func(d time.Duration) bool {
		select {
		case e := <-events:
			t.Fatalf("unexpected event %q", e)
			return false
		case <-time.After(d):
			return true
		}
	}
	return next, none
}

// The live stream opens with hello, then carries what the publisher sees
// change (here a new panel event becomes an alert with its level, nothing from
// before the stream opened); a reseller gets only their own users' events.
func TestLiveStream(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	hash, _ := HashPassword("owner-pass-1")
	st.UpsertAdmin("boss", hash)
	ending := make(chan struct{})
	srv := &Server{Home: dir, Version: "test", St: st, Sys: sysinfo.NewOfflineSampler(), Ending: ending}
	srv.Mgr = engine.NewManager(st, dir, filepath.Join(dir, "run"), func() protocol.Env { return srv.Env() })
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close) // after the streams below are closed (cleanups run last first)
	owner := newClient(t, ts.URL)
	if code, _ := owner.do("POST", "/login", map[string]string{"username": "boss", "password": "owner-pass-1"}); code != 200 {
		t.Fatalf("login: %d", code)
	}
	if code, out := owner.do("POST", "/admins", map[string]any{"username": "rs", "password": "reseller-1", "role": "reseller", "maxUsers": 5, "maxData": 50 << 30}); code != 200 {
		t.Fatalf("reseller: %d %v", code, out)
	}
	rsAdmin, _ := st.AdminByName("rs")
	rs := newClient(t, ts.URL)
	if code, _ := rs.do("POST", "/login", map[string]string{"username": "rs", "password": "reseller-1"}); code != 200 {
		t.Fatal("reseller login")
	}
	st.Log("auth", "an old event")
	srv.livePass(true) // the first pass only takes stock

	next, _ := openStream(t, owner)
	if e := next(); !strings.HasPrefix(e, "hello ") || !strings.Contains(e, `"now":`) || !strings.Contains(e, `"version":"test"`) {
		t.Fatalf("first event %q", e)
	}
	rnext, rnone := openStream(t, rs)
	if e := rnext(); !strings.HasPrefix(e, "hello ") {
		t.Fatalf("reseller first event %q", e)
	}

	st.Log("core", "xray stopped: exit status 1")
	srv.livePass(true)
	for {
		e := next()
		if strings.HasPrefix(e, "alert ") {
			if !strings.Contains(e, "xray stopped") || !strings.Contains(e, `"level":"error"`) || strings.Contains(e, "an old event") {
				t.Fatalf("alert %q", e)
			}
			break
		}
	}
	// the reseller hears neither the alert nor another reseller's user, only their own
	srv.LiveHub().Publish(live.Event{Type: live.UserOnline, For: rsAdmin.ID + 100, Data: map[string]any{"id": 7, "name": "not-theirs"}})
	srv.LiveHub().Publish(live.Event{Type: live.UserOnline, For: rsAdmin.ID, Data: map[string]any{"id": 8, "name": "theirs"}})
	if e := rnext(); !strings.HasPrefix(e, "user.online ") || !strings.Contains(e, `"theirs"`) || strings.Contains(e, "not-theirs") {
		t.Fatalf("reseller got %q", e)
	}
	rnone(300 * time.Millisecond)

	// a program that ends does not wait for the pages that are open
	close(ending)
	for e := next(); e != ""; e = next() { // what was still under way
	}
}
