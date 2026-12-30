package coremgr

// GitHub is blocked or slowed down in some places. What comes from there takes
// the direct way first. Where that does not bring it, the other ways that this
// Dunvex knows are tried: the panel's own way out, then its servers abroad.
// Whoever brings a file, it counts only with its digest and the signed list.
// The first two reach GitHub itself. What a server passes on is that server's
// word, and it may have been broken into: that ends no question, names no
// address and has a limit of size.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pedramrj/dunvex/internal/release"
)

// A Way leads to GitHub.
type Way struct {
	Name   string // what the errors call it
	Via    http.RoundTripper
	Passes bool // a server passes the answers on: they are its word, not GitHub's
}

// ErrOutOfReach: no way brought an answer.
var ErrOutOfReach = errors.New("GitHub could not be reached")

// The two places at GitHub that Dunvex takes something from. The trial of an
// update puts another one into its programs for the first.
const (
	api   = "https://api.github.com/repos/"
	files = "https://github.com/"

	site = files + Repo + "/releases/download/" // where the files of Dunvex's releases lie
)

// Ways are the ways besides the direct one, the best first (nil: there are none).
var Ways func() []Way

// stalls is how long a transfer may bring nothing before the next way is tried.
var stalls = time.Minute

// lastWay is the way that brought something last: it goes first for an hour.
var lastWay struct {
	mu   sync.Mutex
	name string
	at   time.Time
}

// answered is what GitHub said in the place of a file.
type answered struct {
	code   int
	status string
}

func (a answered) Error() string { return a.status }

// final says that another way would bring the same answer. A filter in between
// refuses too, and GitHub itself refuses an address that asked too often.
func (a answered) final() bool {
	switch a.code {
	case http.StatusForbidden, http.StatusTooManyRequests, http.StatusUnavailableForLegalReasons, http.StatusProxyAuthRequired, http.StatusRequestTimeout:
		return false
	}
	return a.code >= 400 && a.code < 500
}

// known are all ways, in the order in which they are tried.
func known() []Way {
	ways := []Way{{Via: Direct}}
	if Ways != nil {
		ways = append(ways, Ways()...)
	}
	lastWay.mu.Lock()
	defer lastWay.mu.Unlock()
	if i := slices.IndexFunc(ways, func(w Way) bool { return w.Name == lastWay.name }); i > 0 && time.Since(lastWay.at) < time.Hour {
		w := ways[i]
		ways = slices.Insert(slices.Delete(ways, i, i+1), 0, w)
	}
	return ways
}

// worked has a way go first for an hour.
func (w Way) worked() {
	lastWay.mu.Lock()
	defer lastWay.mu.Unlock()
	lastWay.name, lastWay.at = w.Name, time.Now()
}

// itself says that GitHub's own answer comes this way, and not somebody's word
// for it. The owner's mirror passes files on too.
func (w Way) itself(what string) bool { return !w.Passes && (w.Name != "" || proxyURL(what) == what) }

// get fetches what is at an address of GitHub, by the first way that brings it
// whole. is says whether it is what it has to be; body (or nil) sees it come
// in; most is how long it can be (0: as long as such a thing gets).
func get(ways []Way, what string, header http.Header, most int64, body func(io.Reader, int64) io.Reader, is func([]byte) error) ([]byte, error) {
	if !takes(what) { // whoever names the address
		return nil, fmt.Errorf("Dunvex takes nothing from %s", what)
	}
	var errs several
	for _, w := range ways {
		data, err := w.get(what, header, body, most)
		if err == nil {
			err = is(data)
		}
		if err == nil {
			w.worked()
			return data, nil
		}
		if a := (answered{}); errors.As(err, &a) && a.final() && w.itself(what) {
			return nil, err
		}
		errs = append(errs, w.failed(err))
	}
	return nil, fmt.Errorf("%w: %w", ErrOutOfReach, errs)
}

func (w Way) failed(err error) error {
	if w.Name == "" {
		return err
	}
	return fmt.Errorf("through %s: %w", w.Name, err)
}

// longestFile is more than any program or core has.
var longestFile int64 = 200 << 20

// longest is how long what is at an address can be.
func longest(what string) int64 {
	switch {
	case strings.HasPrefix(what, "https://api.github.com/"):
		return 4 << 20
	case strings.HasSuffix(what, "/"+release.SigName):
		return release.MaxSig
	case strings.HasSuffix(what, "/"+release.ListName):
		return release.MaxList
	case strings.HasSuffix(what, ".sha256"):
		return 4 << 10
	}
	return longestFile
}

// several are the errors of one attempt each, on one line.
type several []error

func (s several) Unwrap() []error { return s }
func (s several) Error() string {
	var out []string
	for _, err := range s {
		out = append(out, err.Error())
	}
	return strings.Join(out, "; ")
}

var errStalled = errors.New("nothing came in any more")

func (w Way) get(what string, header http.Header, body func(io.Reader, int64) io.Reader, most int64) ([]byte, error) {
	if limit := longest(what); most <= 0 || most > limit {
		most = limit
	}
	if w.Name == "" {
		what = proxyURL(what)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	idle := time.AfterFunc(stalls, func() { stop(errStalled) })
	defer idle.Stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, what, nil)
	if err != nil {
		return nil, err
	}
	for k, v := range header {
		req.Header[k] = v
	}
	data, err := func() ([]byte, error) {
		resp, err := (&http.Client{Transport: w.Via}).Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, answered{resp.StatusCode, resp.Status}
		}
		var r io.Reader = &moving{resp.Body, idle}
		if body != nil {
			r = body(r, resp.ContentLength)
		}
		data, err := io.ReadAll(io.LimitReader(r, most+1))
		if int64(len(data)) > most {
			return nil, errors.New("it is longer than such a file can be")
		}
		return data, err
	}()
	if err != nil && errors.Is(context.Cause(ctx), errStalled) {
		err = errStalled
	}
	return data, err
}

// moving puts the timer back with everything that comes in.
type moving struct {
	r    io.Reader
	idle *time.Timer
}

func (m *moving) Read(p []byte) (int, error) {
	n, err := m.r.Read(p)
	if n > 0 {
		m.idle.Reset(stalls)
	}
	return n, err
}

// ---------------------------------------------------------------- passing on

// passedStatus is what GitHub answered, where somebody passes its answer on.
const passedStatus = "X-Github-Status"

// Pass hands on what GitHub has at ?url=, while it comes in: a server does that
// for its panel. It passes on only what Dunvex itself takes from there.
func Pass(w http.ResponseWriter, r *http.Request) { pass(w, r, Direct, proxyURL) }

func pass(w http.ResponseWriter, r *http.Request, via http.RoundTripper, address func(string) string) {
	what := r.URL.Query().Get("url")
	if !takes(what) {
		http.Error(w, "Dunvex takes no such file from GitHub", http.StatusForbidden)
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, address(what), nil)
	if err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	resp, err := (&http.Client{Transport: via}).Do(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	w.Header().Set(passedStatus, resp.Status)
	w.Header().Set("Content-Type", "application/octet-stream")
	if resp.ContentLength >= 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(resp.ContentLength, 10))
	}
	if _, err := io.Copy(w, resp.Body); err != nil {
		panic(http.ErrAbortHandler) // half a file must not look like a whole one
	}
}

// takes says whether Dunvex itself fetches this: something of a release, of its
// own or of one of its cores.
func takes(what string) bool {
	u, err := url.Parse(what)
	if err != nil || u.User != nil || u.RawQuery != "" || u.RawPath != "" || path.Clean(u.Path) != u.Path {
		return false
	}
	repos := []string{Repo, upstreamSingBox}
	for _, c := range cores {
		if c.repo != "" {
			repos = append(repos, c.repo)
		}
	}
	return slices.ContainsFunc(repos, func(repo string) bool {
		return strings.HasPrefix(what, api+repo+"/releases/") || strings.HasPrefix(what, files+repo+"/releases/download/")
	})
}

// Passed reads what Pass handed on as GitHub's own answer.
func Passed(res *http.Response) (*http.Response, error) {
	status := res.Header.Get(passedStatus)
	first, _, _ := strings.Cut(status, " ")
	code, _ := strconv.Atoi(first)
	if res.StatusCode != http.StatusOK || code == 0 {
		b, _ := io.ReadAll(io.LimitReader(res.Body, 300))
		res.Body.Close()
		return nil, fmt.Errorf("%s %s", res.Status, strings.TrimSpace(string(b)))
	}
	res.StatusCode, res.Status = code, status
	return res, nil
}

// ---------------------------------------------------------------- for the new version

const lentWays = "DUNVEX_WAYS" // tells a new version where the running one lends it its ways

// lend lets a program that this one starts take its ways to GitHub too, until
// stop: at a door on this server that only that program knows. It returns what
// Borrowed reads ("": there is nothing to lend).
func lend() (lent string, stop func()) {
	stop = func() {}
	if Ways == nil {
		return "", stop
	}
	ways := Ways()
	if len(ways) == 0 {
		return "", stop
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", stop
	}
	b := make([]byte, 16)
	rand.Read(b)
	word := "/" + hex.EncodeToString(b) + "/"
	srv := &http.Server{ReadHeaderTimeout: 15 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rest, ok := strings.CutPrefix(r.URL.Path, word)
		i, err := strconv.Atoi(rest)
		if !ok || err != nil || i < 0 || i >= len(ways) {
			http.NotFound(w, r)
			return
		}
		pass(w, r, ways[i].Via, func(what string) string { return what })
	})}
	go srv.Serve(l)
	lent = "http://" + l.Addr().String() + strings.TrimSuffix(word, "/")
	for _, w := range ways {
		lent += " " + map[bool]string{true: "*"}[w.Passes] + url.QueryEscape(w.Name)
	}
	return lent, func() { srv.Close() }
}

// Borrowed are the ways that the Dunvex which started this program lends it.
func Borrowed() []Way {
	f := strings.Fields(os.Getenv(lentWays))
	var out []Way
	for i := 1; i < len(f); i++ {
		name, passes := strings.CutPrefix(f[i], "*")
		name, _ = url.QueryUnescape(name)
		out = append(out, Way{Name: name, Via: borrowed(f[0] + "/" + strconv.Itoa(i-1)), Passes: passes})
	}
	return out
}

type borrowed string

func (b borrowed) RoundTrip(req *http.Request) (*http.Response, error) {
	r, err := http.NewRequestWithContext(req.Context(), http.MethodGet, string(b)+"?url="+url.QueryEscape(req.URL.String()), nil)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultTransport.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	return Passed(res)
}
