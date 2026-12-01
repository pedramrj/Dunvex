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
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
)

// The live stream opens with hello and a traffic tick, then carries what the
// publisher sees change: here a new panel event becomes an alert.
func TestLiveStream(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	hash, _ := HashPassword("owner-pass-1")
	st.UpsertAdmin("boss", hash)
	srv := &Server{Home: dir, Version: "test", St: st, Sys: sysinfo.NewSampler()}
	srv.Mgr = engine.NewManager(st, dir, filepath.Join(dir, "run"), func() protocol.Env { return srv.Env() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	c := newClient(t, ts.URL)
	if code, _ := c.do("POST", "/login", map[string]string{"username": "boss", "password": "owner-pass-1"}); code != 200 {
		t.Fatalf("login: %d", code)
	}
	st.Log("auth", "an old event")
	srv.livePass() // the first pass only takes stock

	req, _ := http.NewRequest("GET", c.base+"/live", nil)
	res, err := c.hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if ct := res.Header.Get("Content-Type"); res.StatusCode != 200 || ct != "text/event-stream" {
		t.Fatalf("stream: %d %q", res.StatusCode, ct)
	}
	events := make(chan string, 16)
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
	next := func() string {
		select {
		case e := <-events:
			return e
		case <-time.After(5 * time.Second):
			t.Fatal("no event in 5 seconds")
		}
		return ""
	}
	if e := next(); !strings.HasPrefix(e, "hello ") {
		t.Fatalf("first event %q", e)
	}
	if e := next(); !strings.HasPrefix(e, "traffic ") || !strings.Contains(e, `"online":0`) {
		t.Fatalf("second event %q", e)
	}
	st.Log("core", "xray stopped: exit status 1")
	srv.livePass()
	for {
		e := next()
		if strings.HasPrefix(e, "alert ") {
			if !strings.Contains(e, "xray stopped") || strings.Contains(e, "an old event") {
				t.Fatalf("alert %q", e)
			}
			return
		}
	}
}
