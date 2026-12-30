package coremgr

import (
	"context"
	"encoding/json"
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
			taken := waysOf(t, direct, Way{Name: "WARP", Via: cut}, passing("Frankfurt", hub))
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

	taken := waysOf(t, hub, passing("Frankfurt", hub))
	if _, err := Tagged("v1.99.0"); err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("there is no such release: %v", err)
	}
	if got := taken(); got != "direct" {
		t.Errorf("ways taken for something that is not there: %s", got)
	}

	taken = waysOf(t, cut, Way{Name: "WARP", Via: cut}, passing("Frankfurt", says(502, "")))
	if _, err := Newest(); err == nil || !strings.Contains(err.Error(), "i/o timeout") || !strings.Contains(err.Error(), "WARP") || !strings.Contains(err.Error(), "Frankfurt") {
		t.Errorf("no way works, and it says: %v", err)
	}
	taken()
}

// passing is a server that passes on what this carrier brings.
func passing(name string, via http.RoundTripper) Way { return Way{Name: name, Via: via, Passes: true} }

// What a server passes on is that server's word, and one of them may have been
// broken into. So none of them ends the question what is newest: the highest
// version whose signature holds counts, whatever the others say.
func TestNoServerEndsTheQuestion(t *testing.T) {
	hub, _ := github(t, "v1.47.0")
	hub.Publish("v1.47.0", []byte("the old program"), []string{"linux/amd64"}, nil)
	hub.Sign("v1.47.0")
	before := map[string][]byte{} // what the hacked one kept of v1.47.0
	for _, u := range []string{"https://api.github.com/repos/" + Repo + "/releases/latest", site + "v1.47.0/" + release.ListName, site + "v1.47.0/" + release.SigName} {
		req, _ := http.NewRequest("GET", u, nil)
		res, _ := hub.RoundTrip(req)
		before[u], _ = io.ReadAll(res.Body)
	}
	hub.Publish("v1.48.0", []byte("the program"), []string{"linux/amd64"}, nil)
	hub.Sign("v1.48.0")
	cut := carrier(func(*http.Request) (*http.Response, error) { return nil, errors.New("i/o timeout") })
	page := func(change func(*published)) carrier { // the true page, with something changed
		return func(r *http.Request) (*http.Response, error) {
			res, err := hub.RoundTrip(r)
			if err != nil || !strings.Contains(r.URL.Path, "/repos/") {
				return res, err
			}
			p := &published{}
			json.NewDecoder(res.Body).Decode(p)
			change(p)
			b, _ := json.Marshal(p)
			return says(200, string(b))(r)
		}
	}
	for name, hacked := range map[string]http.RoundTripper{
		"nothing":             says(200, "{}"),
		"404":                 says(404, "Not Found"),
		"a version of before": carrier(func(r *http.Request) (*http.Response, error) { return says(200, string(before[r.URL.String()]))(r) }),
		"it is not signed":    page(func(p *published) { p.Assets = nil }),
		"another version":     page(func(p *published) { p.Tag = "v1.99.0" }),
		"another digest": page(func(p *published) {
			for i := range p.Assets {
				p.Assets[i].Digest = "sha256:" + strings.Repeat("0", 64)
			}
		}),
		"another address": page(func(p *published) {
			for i := range p.Assets {
				p.Assets[i].URL = "http://127.0.0.1/admin?do=it"
			}
		}),
	} {
		for order, others := range map[string][]Way{
			"first": {{Name: "WARP", Via: cut}, passing("hacked", hacked), passing("Frankfurt", hub)},
			"last":  {{Name: "WARP", Via: cut}, passing("Frankfurt", hub), passing("hacked", hacked)},
		} {
			waysOf(t, cut, others...)
			for night := 1; night <= 2; night++ {
				up, err := Newest()
				if err != nil || up.Version != "v1.48.0" {
					t.Errorf("%s, and it is asked %s: %+v %v", name, order, up, err)
					continue
				}
				if b, err := up.Program("linux", "amd64"); err != nil || string(b) != "the program" {
					t.Errorf("%s, and it is asked %s: %q %v", name, order, b, err)
				}
			}
			Home = folder(t) // without the list that was kept
			if err := Offered("v1.48.0"); err != nil {
				t.Errorf("%s, and it is asked %s: v1.48.0 is not offered any more: %v", name, order, err)
			}
			if up, err := Tagged("v1.48.0"); err != nil || up.List == nil {
				t.Errorf("%s, and it is asked %s: %+v %v", name, order, up, err)
			}
		}
	}

	// what GitHub says itself, over WARP too, is the answer
	hub.Unsign("v1.48.0")
	stale := page(func(*published) {})
	hub.Publish("v1.49.0", []byte("the next one"), []string{"linux/amd64"}, nil)
	taken := waysOf(t, cut, Way{Name: "WARP", Via: hub}, passing("hacked", stale))
	if up, err := Newest(); !errors.Is(err, release.ErrUnsigned) || taken() != "direct WARP" {
		t.Errorf("%+v %v", up, err)
	}
	waysOf(t, cut, Way{Name: "WARP", Via: hub}, passing("Frankfurt", hub))
	if _, err := Tagged("v1.99.0"); err == nil || !strings.Contains(err.Error(), "404") || errors.Is(err, ErrOutOfReach) {
		t.Errorf("there is no such release: %v", err)
	}
	waysOf(t, cut, Way{Name: "WARP", Via: cut}, passing("Frankfurt", cut))
	if _, err := Newest(); !errors.Is(err, ErrOutOfReach) {
		t.Errorf("no way works: %v", err)
	}
}

// Who brings an answer does not say how long it is. What is longer than such a
// thing can be counts as an answer that did not come.
func TestAnswersWithoutAnEnd(t *testing.T) {
	hub, _ := github(t, "v1.47.0")
	hub.Publish("v1.48.0", []byte("the program"), []string{"linux/amd64"}, nil)
	hub.Sign("v1.48.0")
	cut := carrier(func(*http.Request) (*http.Response, error) { return nil, errors.New("i/o timeout") })
	was := longestFile
	longestFile = 8 << 20
	defer func() { longestFile = was }()
	for _, what := range []string{"/releases/latest", release.ListName, release.SigName, ".tar.gz"} {
		var came int64
		endless := carrier(func(r *http.Request) (*http.Response, error) {
			res, err := hub.RoundTrip(r)
			if err == nil && strings.HasSuffix(r.URL.Path, what) {
				res.Body, res.ContentLength = io.NopCloser(io.TeeReader(io.LimitReader(blanks{}, 60<<20), counts{&came})), -1
			}
			return res, err
		})
		waysOf(t, cut, passing("hacked", endless), passing("Frankfurt", hub))
		up, err := Newest()
		if err != nil {
			t.Errorf("%s without an end: %v", what, err)
			continue
		}
		if b, err := up.Program("linux", "amd64"); err != nil || string(b) != "the program" {
			t.Errorf("%s without an end: %q %v", what, b, err)
		}
		if came > longestFile+1<<20 {
			t.Errorf("%s without an end: it took %d MB of it", what, came>>20)
		}
	}
}

type blanks struct{}

func (blanks) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = ' '
	}
	return len(p), nil
}

type counts struct{ n *int64 }

func (c counts) Write(p []byte) (int, error) { *c.n += int64(len(p)); return len(p), nil }

// Dunvex asks for what it takes from GitHub and for nothing else, whoever names
// the address.
func TestNoOtherAddress(t *testing.T) {
	hub, _ := github(t, "v1.47.0")
	hub.Publish("v1.48.0", []byte("the program"), []string{"linux/amd64"}, nil)
	hub.Sign("v1.48.0")
	var asked []string
	taken := waysOf(t, carrier(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.github.com" && r.URL.Host != "github.com" {
			asked = append(asked, r.URL.String())
			return says(200, "")(r)
		}
		return hub.RoundTrip(r)
	}))
	for _, bad := range []string{"http://127.0.0.1:8080/admin?do=it", "https://192.168.1.1/", "file:///etc/passwd", "https://github.com/somebody/else/releases/download/v1/x"} {
		if _, err := download(asset{Name: "x", URL: bad}); err == nil {
			t.Errorf("it brought %s", bad)
		}
	}
	if got := taken(); got != "" || len(asked) != 0 {
		t.Errorf("it asked for %v", asked)
	}
	if p, err := pinned("sing-box", "windows", "amd64"); err != nil || !takes(p.url()) {
		t.Errorf("a core for development: %v %v", p.url(), err)
	}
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
	}), passing("Frankfurt", hub))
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
	waysOf(t, says(403, ""), passing("Frankfurt", hub))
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
	waysOf(t, hub, Way{Name: "WARP", Via: says(502, "")}, passing("Frankfurt", hub))
	given := filepath.Join(folder(t), "given")
	t.Setenv("DUNVEX_TEST_GIVEN", given)
	t.Setenv("DUNVEX_TEST_BORROWS", p.url())
	if _, err := ReadyBy(context.Background(), nextTo(exe), 0); err != nil {
		t.Fatal(err)
	}
	if got := read(t, given); !strings.Contains(got, "WARP: 502 Bad Gateway, Frankfurt passes on: a core") {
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
