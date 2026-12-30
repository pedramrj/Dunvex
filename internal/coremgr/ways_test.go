package coremgr

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/release"
)

type carrier func(*http.Request) (*http.Response, error)

func (f carrier) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// says is a carrier whose every answer is this one.
func says(status int, body string) carrier {
	return func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: status, Status: fmt.Sprint(status, " ", http.StatusText(status)), Header: http.Header{},
			Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body)), Request: r}, nil
	}
}

// halting brings half of what the other one does, and then nothing more.
func halting(other http.RoundTripper) carrier {
	return func(r *http.Request) (*http.Response, error) {
		res, err := other.RoundTrip(r)
		if err != nil {
			return nil, err
		}
		whole := res.Body
		first, last := io.Pipe()
		res.Body = first
		go func() {
			io.CopyN(last, whole, res.ContentLength/2)
			<-r.Context().Done()
			last.CloseWithError(r.Context().Err())
		}()
		return res, nil
	}
}

// waysOf lets the test say how GitHub is reached, and which ways are left. It
// returns the names of the ways taken since it was asked last.
func waysOf(t *testing.T, direct http.RoundTripper, others ...Way) (taken func() string) {
	t.Helper()
	var names []string
	seen := func(name string, via http.RoundTripper) http.RoundTripper {
		return carrier(func(r *http.Request) (*http.Response, error) {
			names = append(names, name)
			return via.RoundTrip(r)
		})
	}
	wasDirect, wasWays, wasStalls := Direct, Ways, stalls
	t.Cleanup(func() { Direct, Ways, stalls = wasDirect, wasWays, wasStalls; lastWay.name = "" })
	Direct, stalls, lastWay.name = seen("direct", direct), 300*time.Millisecond, ""
	for i, w := range others {
		others[i].Via = seen(w.Name, w.Via)
	}
	Ways = func() []Way { return others }
	return func() string { s := strings.Join(names, " "); names = nil; return s }
}

// Where GitHub is blocked or slowed down, another way brings its files. What
// GitHub itself answers is an answer, and no reason to try another way.
func TestAnotherWayToGitHub(t *testing.T) {
	hub, _ := github(t, "v1.47.0")
	hub.Publish("v1.48.0", []byte("the program"), []string{"linux/amd64"}, nil)
	hub.Sign("v1.48.0")
	cut := carrier(func(*http.Request) (*http.Response, error) { return nil, errors.New("i/o timeout") })

	for name, direct := range map[string]http.RoundTripper{
		"it is blocked":                 cut,
		"a filter answers in its place": says(403, "blocked"),
		"too much was asked for":        says(429, "rate limit exceeded"),
		"it does not work":              says(502, "bad gateway"),
		"it stops in the middle":        halting(hub),
		"something else comes in place": says(200, "<html>your provider says hello</html>"),
	} {
		t.Run(name, func(t *testing.T) {
			taken := waysOf(t, direct, Way{"WARP", cut}, Way{"Frankfurt", hub})
			up, err := Newest()
			if err != nil || up.Version != "v1.48.0" {
				t.Fatalf("%+v %v", up, err)
			}
			if got := taken(); !strings.HasPrefix(got, "direct WARP Frankfurt") {
				t.Errorf("ways taken: %s", got)
			}
			// the way that worked goes first now
			b, err := up.Program("linux", "amd64")
			if err != nil || string(b) != "the program" {
				t.Fatalf("%q %v", b, err)
			}
			if got := taken(); strings.Contains(got, "direct") || strings.Contains(got, "WARP") {
				t.Errorf("it went back to a way that did not work: %s", got)
			}
		})
	}

	taken := waysOf(t, hub, Way{"Frankfurt", hub})
	if _, err := Tagged("v1.99.0"); err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("there is no such release: %v", err)
	}
	if got := taken(); got != "direct" {
		t.Errorf("ways taken for something that is not there: %s", got)
	}

	taken = waysOf(t, cut, Way{"WARP", cut}, Way{"Frankfurt", says(502, "")})
	if _, err := Newest(); err == nil || !strings.Contains(err.Error(), "i/o timeout") || !strings.Contains(err.Error(), "WARP") || !strings.Contains(err.Error(), "Frankfurt") {
		t.Errorf("no way works, and it says: %v", err)
	}
	taken()
}

// The way that worked last is not kept for ever: GitHub may be open again.
func TestTheDirectWayIsTriedAgain(t *testing.T) {
	hub, _ := github(t, "v1.47.0")
	hub.Publish("v1.48.0", []byte("the program"), []string{"linux/amd64"}, nil)
	hub.Sign("v1.48.0")
	open := false
	taken := waysOf(t, carrier(func(r *http.Request) (*http.Response, error) {
		if open {
			return hub.RoundTrip(r)
		}
		return nil, errors.New("i/o timeout")
	}), Way{"Frankfurt", hub})
	Newest()
	taken()
	open = true
	lastWay.at = time.Now().Add(-2 * time.Hour)
	if _, err := Newest(); err != nil || strings.Contains(taken(), "Frankfurt") {
		t.Error("an hour later it still goes round the houses: ", err)
	}
}

// Whoever carries a file, only the signature makes it one of ours.
func TestACarrierCannotForge(t *testing.T) {
	hub, _ := github(t, "v1.47.0")
	hub.Publish("v1.48.0", []byte("something of theirs"), []string{"linux/amd64"}, nil)
	list := hub.List("v1.48.0")
	hub.Put("v1.48.0", list, make([]byte, 64))
	waysOf(t, says(403, ""), Way{"Frankfurt", hub})
	if up, err := Newest(); !errors.Is(err, release.ErrForged) {
		t.Errorf("%+v %v", up, err)
	}
}

// A server passes on what Dunvex takes from GitHub, and nothing else.
func TestPass(t *testing.T) {
	hub, _ := github(t, "v1.48.0")
	hub.Publish("v1.48.0", []byte("the program"), []string{"linux/amd64"}, nil)
	p, err := pinned("xray", "linux", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	hub.Serve(p.url(), []byte("a core"))
	pass := func(what string) (int, string, string) {
		w := httptest.NewRecorder()
		Pass(w, httptest.NewRequest("GET", "/fetch?url="+url.QueryEscape(what), nil))
		return w.Code, w.Header().Get(passedStatus), w.Body.String()
	}
	if code, status, body := pass(p.url()); code != 200 || status != "200 OK" || body != "a core" {
		t.Errorf("a core: %d %q %q", code, status, body)
	}
	if code, status, body := pass("https://api.github.com/repos/" + Repo + "/releases/latest"); code != 200 || status != "200 OK" || !strings.Contains(body, "v1.48.0") {
		t.Errorf("the newest release: %d %q %q", code, status, body)
	}
	if code, status, _ := pass("https://api.github.com/repos/" + Repo + "/releases/tags/v1.99.0"); code != 200 || status != "404 Not Found" {
		t.Errorf("what GitHub does not have: %d %q", code, status)
	}
	hub.Asked()
	for _, bad := range []string{
		"", "https://github.com/", "https://api.github.com/user", "http://127.0.0.1:62789/", "http://169.254.169.254/latest/meta-data/",
		"https://github.com/somebody/else/releases/download/v1/x", "https://api.github.com.example.org/repos/" + Repo + "/releases/latest",
		"http://api.github.com/repos/" + Repo + "/releases/latest", "https://user@api.github.com/repos/" + Repo + "/releases/latest",
		"https://github.com/" + Repo + "/releases/download/../../../somebody/else", "https://github.com/" + Repo + "/releases/download/v1%2f..%2f..%2f..%2fx",
		"https://github.com/" + Repo + "/releases/download/v1/x?y=z",
	} {
		if code, _, _ := pass(bad); code != 403 {
			t.Errorf("%q: %d", bad, code)
		}
	}
	if asked := hub.Asked(); len(asked) != 0 {
		t.Errorf("asked for: %v", asked)
	}
	hub.Down(true)
	if code, status, _ := pass(p.url()); code != 502 || status != "" {
		t.Errorf("a server that cannot reach GitHub either: %d %q", code, status)
	}
}

// The new version gets its cores ready in a program of its own. It uses the
// ways of the one that runs, and nobody else on the server can.
func TestTheNewVersionBorrowsTheWays(t *testing.T) {
	hub, exe := github(t, "v1.47.0")
	hub.Publish("v1.48.0", program(t), []string{here}, nil)
	hub.Sign("v1.48.0")
	p, _ := pinned("xray", "linux", "amd64")
	hub.Serve(p.url(), []byte("a core"))
	t.Setenv("DUNVEX_TEST_SAYS", "Dunvex v1.48.0 by Pedram\n")
	r, err := Newest()
	if err != nil {
		t.Fatal(err)
	}
	if err := r.fetch(exe); err != nil {
		t.Fatal(err)
	}
	waysOf(t, hub, Way{"WARP", says(502, "")}, Way{"Frankfurt", hub})
	given := filepath.Join(folder(t), "given")
	t.Setenv("DUNVEX_TEST_GIVEN", given)
	t.Setenv("DUNVEX_TEST_BORROWS", p.url())
	if _, err := ReadyBy(context.Background(), nextTo(exe)); err != nil {
		t.Fatal(err)
	}
	if got := read(t, given); !strings.Contains(got, "WARP: 502 Bad Gateway, Frankfurt: a core") {
		t.Errorf("the new version could borrow: %q", got)
	}
	if back := Borrowed(); back != nil {
		t.Errorf("a Dunvex that nobody lent anything has ways: %v", back)
	}

	lent, stop := lend()
	defer stop()
	at, _, _ := strings.Cut(lent, " ")
	for _, wrong := range []string{at[:strings.LastIndex(at, "/")] + "/0?url=" + url.QueryEscape(p.url()), at + "/7?url=" + url.QueryEscape(p.url())} {
		if res, err := http.Get(wrong); err != nil || res.StatusCode != 404 {
			t.Errorf("without the word, or for a way that is not there: %v %v", res, err)
		}
	}
}
