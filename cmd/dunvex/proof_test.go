package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/pedramrj/dunvex/internal/node"
	"github.com/pedramrj/dunvex/internal/pglocal"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/selfupdate"
	"github.com/pedramrj/dunvex/internal/store"
)

// A new version asks its own port the way somebody from outside does: any
// answer counts, and nothing it says is followed.
func TestItsOwnPortAnswers(t *testing.T) {
	plain := httptest.NewServer(http.RedirectHandler("http://127.0.0.1:1/", http.StatusFound))
	defer plain.Close()
	sealed := httptest.NewTLSServer(http.NotFoundHandler())
	defer sealed.Close()
	port := func(s *httptest.Server) string {
		_, p, _ := net.SplitHostPort(s.Listener.Addr().String())
		return ":" + p
	}
	if err := panelAnswers(port(plain), false)(); err != nil {
		t.Errorf("a panel without HTTPS: %v", err)
	}
	if err := panelAnswers("0.0.0.0"+port(sealed), true)(); err != nil {
		t.Errorf("a panel with HTTPS: %v", err)
	}
	gone := port(plain)
	plain.Close()
	if panelAnswers(gone, false)() == nil {
		t.Error("nobody is there, and yet the panel answers")
	}

	// the agent of another server talks to its panel alone: its certificate is its answer
	cert, _, err := node.LoadOrCreateCert(t.TempDir(), "agent", "dunvex-node")
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	a := &node.Agent{St: st}
	agent := httptest.NewUnstartedServer(a.Handler())
	agent.TLS = a.TLSConfig(cert)
	agent.Config.ErrorLog = log.New(io.Discard, "", 0)
	agent.StartTLS()
	if err := agentAnswers(port(agent))(); err != nil {
		t.Errorf("the agent: %v", err)
	}
	agent.Close()
	if agentAnswers(port(agent))() == nil {
		t.Error("nobody is there, and yet the agent answers")
	}
}

// What a start may do before the service is up, once and for a long time, is
// not cut off: the first database, a restore, a moment to go back to.
func TestALongStartIsNotCutOff(t *testing.T) {
	home := t.TempDir()
	t.Setenv("DUNVEX_DB", "")
	if !setsUp(home) {
		t.Error("there is no database yet")
	}
	os.WriteFile(dsnFile(home), []byte("postgres://x"), 0o600)
	if setsUp(home) {
		t.Error("nothing is to be set up any more")
	}
	os.MkdirAll(filepath.Dir(pglocal.PendingFile(home)), 0o700)
	os.WriteFile(pglocal.PendingFile(home), []byte("1800000000"), 0o600)
	if !setsUp(home) {
		t.Error("the database goes back to a moment")
	}
}

// A restart that somebody asks for, or a shutdown of the server, is no failed
// start of a new version: not while the service runs, and not while it still
// waits for its database.
func TestAskedToStop(t *testing.T) {
	selfupdate.Program = filepath.Join(t.TempDir(), "dunvex")
	t.Cleanup(func() { selfupdate.Program = ""; toStop.Store(nil) })
	os.WriteFile(selfupdate.Program, []byte("v1.48.0"), 0o755)
	if err := selfupdate.Prepare(selfupdate.Program, "v1.47.0", "v1.48.0"); err != nil {
		t.Fatal(err)
	}
	for _, runs := range []bool{false, true} {
		selfupdate.Guard(func(string) {})
		if m := selfupdate.Pending(); m == nil || m.Starts != 1 {
			t.Fatalf("the start is not counted: %+v", m)
		}
		stopped, left := false, false
		if stop := func() { stopped = true }; runs {
			toStop.Store(&stop)
		}
		asked := make(chan os.Signal, 1)
		asked <- os.Interrupt
		heed(asked, func(int) { left = true })
		if m := selfupdate.Pending(); m == nil || m.Starts != 0 {
			t.Errorf("the service runs: %v; the start still counts: %+v", runs, m)
		}
		if stopped != runs || left == runs {
			t.Errorf("the service runs: %v; it puts things away: %v, it just leaves: %v", runs, stopped, left)
		}
	}
}

// Both services find out for themselves whether a new version works.
func TestBothServicesProveThemselves(t *testing.T) {
	for file, fn := range map[string]string{"main.go": "serve", "nodecmd.go": "nodeServe"} {
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, d := range f.Decls {
			if d, ok := d.(*ast.FuncDecl); ok && d.Name.Name == fn {
				for _, line := range d.Body.List {
					if g, ok := line.(*ast.GoStmt); ok {
						call, ok := g.Call.Fun.(*ast.SelectorExpr)
						found = found || ok && call.Sel.Name == "Prove"
					}
				}
			}
		}
		if !found {
			t.Errorf("%s in %s does not", fn, file)
		}
	}
}
