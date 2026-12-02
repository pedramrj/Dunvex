package notice

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// Real page views count, by kind and site; previews and non-page requests do
// not; saved counts come back after a restart.
func TestHits(t *testing.T) {
	// the counts live in the package: start from none, as a test run run
	// again (go test -count) would otherwise see the last run's and the pages'
	hits.Lock()
	hits.days, hits.hosts, hits.dirty = map[hitKey]int64{}, map[hostKey]int64{}, false
	hits.Unlock()
	h := Handler(Blocked, func() Brand { return Brand{Title: "Dunvex"} })
	get := func(url, accept string) {
		r := httptest.NewRequest(http.MethodGet, url, nil)
		if accept != "" {
			r.Header.Set("Accept", accept)
		}
		h.ServeHTTP(httptest.NewRecorder(), r)
	}
	get("http://bad.example/", "text/html,application/xhtml+xml")
	get("http://bad.example/page", "")
	get("http://bad.example/favicon.ico", "image/avif,image/webp")
	get("http://bad.example/?preview=1", "text/html")
	snap := HitsSnapshot()
	n := int64(0)
	for _, d := range snap.Days {
		if d.Kind == Blocked {
			n += d.N
		}
	}
	if n != 2 {
		t.Fatalf("blocked views = %d, want 2", n)
	}
	if len(snap.Hosts) == 0 || snap.Hosts[0].Host != "bad.example" || snap.Hosts[0].N != 2 {
		t.Fatalf("hosts = %v", snap.Hosts)
	}
	saved, ok := TakeHitsIfChanged()
	if !ok {
		t.Fatal("counts changed but were not offered for saving")
	}
	if _, again := TakeHitsIfChanged(); again {
		t.Fatal("unchanged counts offered again")
	}
	LoadHits(saved)
	if got := HitsSnapshot().Hosts[0].N; got != 4 {
		t.Fatalf("after loading saved counts = %d, want 4", got)
	}
}
