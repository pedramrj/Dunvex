// Package ghtest is a GitHub of the test's own. It publishes releases of
// Dunvex, signed with a throwaway key or not signed at all, and answers for
// them like the real one, without a network.
package ghtest

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/release"
)

// Hub answers for api.github.com and github.com (it is an http.RoundTripper).
type Hub struct {
	Key ed25519.PrivateKey // the test trusts its public half

	mu    sync.Mutex
	order []string // versions, the newest last
	files map[string]map[string][]byte
	more  map[string][]byte // other addresses, for the cores of other makers
	down  bool
	asked []string
}

// New makes a hub and has the test trust its key, and only that.
func New(t testing.TB) *Hub {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release.Trust(pub))
	return &Hub{Key: key, files: map[string]map[string][]byte{}, more: map[string][]byte{}}
}

// Sum is the SHA-256 of data in hex.
func Sum(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// Archive packs one program like a release does.
func Archive(name string, program []byte) []byte {
	var b bytes.Buffer
	gz, _ := gzip.NewWriterLevel(&b, gzip.NoCompression)
	tw := tar.NewWriter(gz)
	tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(program)), Typeflag: tar.TypeReg})
	tw.Write(program)
	tw.Close()
	gz.Close()
	return b.Bytes()
}

// Publish puts a release out, not signed yet: the program for each of the
// systems given ("linux/amd64"), and whatever else it brings along.
func (h *Hub) Publish(version string, program []byte, systems []string, more map[string][]byte) {
	files := map[string][]byte{}
	for _, s := range systems {
		goos, goarch, _ := strings.Cut(s, "/")
		files[release.Archive(goos, goarch)] = Archive("dunvex", program)
	}
	for n, b := range more {
		files[n] = b
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.order = append(slices.DeleteFunc(h.order, func(v string) bool { return v == version }), version)
	h.files[version] = files
}

// List is the text that the sign script would write for a release.
func (h *Hub) List(version string) []byte {
	h.mu.Lock()
	defer h.mu.Unlock()
	var names []string
	for n := range h.files[version] {
		if n != release.ListName && n != release.SigName {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	var b strings.Builder
	fmt.Fprintf(&b, "%s\nversion %s\ntime %s\n\n", release.Header, version, time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC).Format(time.RFC3339))
	for _, n := range names {
		fmt.Fprintf(&b, "%s  %s\n", Sum(h.files[version][n]), n)
		if strings.HasPrefix(n, "dunvex-") && strings.HasSuffix(n, ".tar.gz") {
			fmt.Fprintf(&b, "%s  %s:dunvex\n", Sum(inside(h.files[version][n])), n)
		}
	}
	return []byte(b.String())
}

// Sign signs a release that is out, with the key the test trusts.
func (h *Hub) Sign(version string) { h.Put(version, h.List(version), nil) }

// Put puts a list into a release, with a signature of its own (nil: the right one).
func (h *Hub) Put(version string, list, sig []byte) {
	if sig == nil {
		sig = ed25519.Sign(h.Key, list)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.files[version][release.ListName] = list
	h.files[version][release.SigName] = sig
}

// Unsign takes the signature away, as the maker does with a bad release.
func (h *Hub) Unsign(version string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.files[version], release.SigName)
}

// Replace changes a file of a release behind the signature's back, as somebody
// who holds the GitHub account could: its digest there changes with it.
func (h *Hub) Replace(version, name string, data []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.files[version][name] = data
}

// Serve answers for another address, such as the file of a core.
func (h *Hub) Serve(url string, data []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.more[url] = data
}

// Down cuts the hub off, or brings it back.
func (h *Hub) Down(down bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.down = down
}

// Asked is what was asked for, and forgets it.
func (h *Hub) Asked() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	a := h.asked
	h.asked = nil
	return a
}

const (
	api  = "https://api.github.com/repos/pedramrj/Dunvex/releases/"
	site = "https://github.com/pedramrj/Dunvex/releases/download/"
)

func (h *Hub) RoundTrip(req *http.Request) (*http.Response, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.asked = append(h.asked, req.URL.String())
	if h.down {
		return nil, fmt.Errorf("dial tcp: no way to %s", req.URL.Host)
	}
	return h.answer(req), nil
}

// Pass hands an answer of the hub on, as a server abroad does for a panel that
// is cut off from it.
func (h *Hub) Pass(w http.ResponseWriter, r *http.Request) {
	req, err := http.NewRequest("GET", r.URL.Query().Get("url"), nil)
	if err != nil {
		http.Error(w, err.Error(), 403)
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	res := h.answer(req)
	w.Header().Set("X-Github-Status", res.Status)
	io.Copy(w, res.Body)
}

func (h *Hub) answer(req *http.Request) *http.Response {
	u := req.URL.String()
	if b, ok := h.more[u]; ok {
		return answer(req, 200, b)
	}
	if rest, ok := strings.CutPrefix(u, api); ok {
		version := strings.TrimPrefix(rest, "tags/")
		if rest == "latest" && len(h.order) > 0 {
			version = h.order[len(h.order)-1]
		}
		files, ok := h.files[version]
		if !ok {
			return answer(req, 404, []byte(`{"message":"Not Found"}`))
		}
		type asset struct {
			Name   string `json:"name"`
			URL    string `json:"browser_download_url"`
			Digest string `json:"digest"`
			Size   int    `json:"size"`
		}
		out := struct {
			Tag    string  `json:"tag_name"`
			Assets []asset `json:"assets"`
		}{Tag: version}
		for n, b := range files {
			out.Assets = append(out.Assets, asset{n, site + version + "/" + n, "sha256:" + Sum(b), len(b)})
		}
		slices.SortFunc(out.Assets, func(a, b asset) int { return strings.Compare(a.Name, b.Name) })
		b, _ := json.Marshal(out)
		return answer(req, 200, b)
	}
	if rest, ok := strings.CutPrefix(u, site); ok {
		version, name, _ := strings.Cut(rest, "/")
		if b, ok := h.files[version][name]; ok {
			return answer(req, 200, b)
		}
	}
	return answer(req, 404, []byte("Not Found"))
}

func answer(req *http.Request, status int, body []byte) *http.Response {
	return &http.Response{StatusCode: status, Status: fmt.Sprintf("%d %s", status, http.StatusText(status)), Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
		Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(body)), ContentLength: int64(len(body)), Request: req}
}

// inside is the program in an archive that Archive packed.
func inside(archive []byte) []byte {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil
	}
	tr := tar.NewReader(gz)
	if _, err := tr.Next(); err != nil {
		return nil
	}
	b, _ := io.ReadAll(tr)
	return b
}
