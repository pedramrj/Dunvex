package server

import (
	"errors"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/selfupdate"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
)

func TestVersions(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	hash, _ := HashPassword("owner-pass-1")
	st.UpsertAdmin("boss", hash)
	srv := &Server{Home: dir, Version: "v1.40.0", St: st, Sys: sysinfo.NewOfflineSampler()}
	srv.Mgr = engine.NewManager(st, filepath.Join(dir, "bin"), filepath.Join(dir, "run"), func() protocol.Env { return srv.Env() })
	calls := 0
	old := latestDunvex
	latestDunvex = func() (string, error) { calls++; return "v1.40.1", nil }
	defer func() { latestDunvex = old }()
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	owner := newClient(t, ts.URL)
	if code, _ := owner.do("POST", "/login", map[string]string{"username": "boss", "password": "owner-pass-1"}); code != 200 {
		t.Fatal("login")
	}

	code, out := owner.do("GET", "/versions?check=1", nil)
	servers, _ := out["servers"].([]any)
	if code != 200 || out["latest"] != "v1.40.1" || len(servers) != 1 || out["behind"] != float64(1) {
		t.Fatalf("versions: %d %v", code, out)
	}
	self := servers[0].(map[string]any)
	if self["behind"] != true || self["can"] != "panel" || self["version"] != "v1.40.0" {
		t.Errorf("this server: %v", self)
	}
	// the sidebar's count comes with the status
	if _, st := owner.do("GET", "/status", nil); st["outdated"] != float64(1) {
		t.Errorf("status: %v", st)
	}
	// looked up once, not on every call
	owner.do("GET", "/versions", nil)
	owner.do("GET", "/status", nil)
	if calls != 1 {
		t.Errorf("GitHub asked %d times", calls)
	}

	// up to date, a development build, and a failed look
	srv.Version = "v1.40.1"
	if v := srv.versionsState(false); v.Behind != 0 || v.Servers[0].Behind {
		t.Errorf("up to date: %+v", v)
	}
	srv.Version = "dev"
	if v := srv.versionsState(false); !v.Servers[0].Behind || v.Servers[0].Can != "" || v.Servers[0].Reason != "dev" {
		t.Errorf("development build: %+v", v.Servers[0])
	}
	latestDunvex = func() (string, error) { return "", errors.New("offline") }
	srv.rel.checked = srv.rel.checked.AddDate(0, 0, -1)
	if v := srv.versionsState(true); v.Error != "offline" || v.Latest != "v1.40.1" {
		t.Errorf("a failed look keeps the last answer: %+v", v)
	}

	// nodes behind the newest release, or the panel
	for _, c := range []struct {
		v, latest string
		want      bool
	}{{"v1.39.1", "v1.40.1", true}, {"v1.40.1", "v1.40.1", false}, {"v1.40.1", "", false}, {"", "v1.40.1", false}} {
		srv.Version = "v1.40.1"
		if got := srv.behind(c.v, c.latest); got != c.want {
			t.Errorf("behind(%s, %s) = %v", c.v, c.latest, got)
		}
	}

	// after "update everything": a restart into another version drops the follow-up
	st.SetSetting(pendingNodesSetting, "v1.40.2")
	srv.finishUpdate(make(chan struct{}))
	if st.GetSetting(pendingNodesSetting, "") != "" {
		t.Error("the follow-up stayed after the update did not land")
	}
	// into the asked version, with no other servers: done at once
	st.SetSetting(pendingNodesSetting, "v1.40.1")
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() { srv.finishUpdate(stop); close(done) }()
	<-done
	if st.GetSetting(pendingNodesSetting, "") != "" {
		t.Error("the follow-up was not cleared")
	}
}

// A release stands on GitHub for a while before it is signed, and a bad one
// loses its signature again. Neither is a new version for anybody, and neither
// is something that went wrong.
func TestUnsignedReleaseIsNotAnnounced(t *testing.T) {
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	srv := &Server{Home: t.TempDir(), Version: "v1.47.0", St: st, Sys: sysinfo.NewOfflineSampler()}
	hub := github(t, "v1.47.0")
	look := func() versionsView { srv.rel.checked = time.Time{}; return srv.versionsState(true) }

	hub.Publish("v1.48.0", []byte("x"), []string{"linux/amd64"}, nil)
	if v := look(); v.Error != "" || v.Latest != "v1.47.0" || v.Behind != 0 {
		t.Errorf("not signed yet: %+v", v)
	}
	hub.Sign("v1.48.0")
	if v := look(); v.Error != "" || v.Latest != "v1.48.0" || v.Behind != 1 {
		t.Errorf("signed: %+v", v)
	}
	hub.Unsign("v1.48.0")
	if v := look(); v.Error != "" || v.Latest != "v1.47.0" || v.Behind != 0 {
		t.Errorf("taken back: %+v", v)
	}
	// a forged signature is not passed over in silence
	hub.Put("v1.48.0", hub.List("v1.48.0"), make([]byte, 64))
	if v := look(); !strings.Contains(v.Error, "signature") || v.Behind != 0 {
		t.Errorf("forged: %+v", v)
	}
}

// The page says what the next night will do: what is behind comes at four by
// itself, unless the version did not work there. The SSH menu, a program of
// its own, reads the newest version from the settings.
func TestVersionsSayWhatTheNightDoes(t *testing.T) {
	n := newNight(t)
	look := func() versionsView { n.rel.checked = time.Time{}; return n.versionsState(true) }
	is := func(what string, night, failed bool, newest string) {
		t.Helper()
		if v := look(); v.Night != night || v.Failed != failed || n.St.GetSetting(newestSetting, "") != newest {
			t.Errorf("%s: %+v, the menu reads %q", what, v, n.St.GetSetting(newestSetting, ""))
		}
	}
	n.out(t, "v1.47.0", "")
	is("nothing newer", false, false, "v1.47.0")
	n.out(t, "v1.48.0", "")
	is("a newer one", true, false, "v1.48.0")
	n.WentBack(&selfupdate.Back{Version: "v1.48.0", To: "v1.47.0", Why: "xray does not run"})
	is("it did not work here", false, true, "v1.48.0")
	n.out(t, "v1.48.1", "")
	is("the next one", true, false, "v1.48.1")
	n.Version = "dev"
	is("a development build", false, false, "v1.48.1")

	// this server runs the newest, and others do not
	n, all := servers(t)
	is("servers are behind", true, false, "v1.48.0")
	for _, x := range all {
		n.didNotWork(x.ID, "v1.48.0", "it did not come up in 3 starts")
	}
	is("it worked on none of them", false, false, "v1.48.0")
}
