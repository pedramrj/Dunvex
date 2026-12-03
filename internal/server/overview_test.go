package server

import (
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
)

// Right after a restart nothing has been sampled yet. The overview's lists must
// still be lists: the pages read them with .slice and [length-1], and a null
// left the Servers, Overview and Network pages blank until the first sample.
func TestOverviewListsBeforeFirstSample(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	hash, _ := HashPassword("owner-pass-1")
	st.UpsertAdmin("boss", hash)
	srv := &Server{Home: dir, Version: "test", St: st, Sys: &sysinfo.Sampler{}}
	srv.Mgr = engine.NewManager(st, filepath.Join(dir, "bin"), filepath.Join(dir, "run"), func() protocol.Env { return srv.Env() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	owner := newClient(t, ts.URL)
	if code, _ := owner.do("POST", "/login", map[string]string{"username": "boss", "password": "owner-pass-1"}); code != 200 {
		t.Fatal("login")
	}
	code, out := owner.do("GET", "/overview", nil)
	if code != 200 {
		t.Fatalf("overview: %d %v", code, out)
	}
	for _, k := range []string{"lines", "series", "top", "live", "history", "cores"} {
		if _, ok := out[k].([]any); !ok {
			t.Errorf("%s should be a list, even an empty one: %#v", k, out[k])
		}
	}
}
