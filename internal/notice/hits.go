package notice

import (
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Hits: how often each page was shown, by day and kind, and the sites that
// sent users to it most, for the panel's analytics. Only real page views count
// (a browser asking for HTML; previews, icons and the like do not).

// HitDay is one day's views of one kind of page. Day is unix seconds / 86400;
// Kind is blocked, ended, warning:<list> (threats, fake, custom) or proceed
// (a user went on to a flagged site after the warning).
type HitDay struct {
	Day  int64  `json:"day"`
	Kind string `json:"kind"`
	N    int64  `json:"n"`
}

// HostHit is how many views one site caused (all days kept).
type HostHit struct {
	Host string `json:"host"`
	Kind string `json:"kind"`
	N    int64  `json:"n"`
}

// Hits is everything counted, as saved and as the panel reads it.
type Hits struct {
	Days  []HitDay  `json:"days"`
	Hosts []HostHit `json:"hosts"`
}

const (
	hitKeepDays = 92
	hitMaxHosts = 400
)

type hitKey struct {
	day  int64
	kind string
}

type hostKey struct{ host, kind string }

var hits = struct {
	sync.Mutex
	days  map[hitKey]int64
	hosts map[hostKey]int64
	dirty bool
}{days: map[hitKey]int64{}, hosts: map[hostKey]int64{}}

// counted reports whether a request is a page view worth counting.
func counted(r *http.Request) bool {
	if r.Method != http.MethodGet || r.URL.Query().Get("preview") != "" {
		return false
	}
	a := r.Header.Get("Accept")
	return a == "" || strings.Contains(a, "text/html")
}

// onHit hears every counted view (the server publishes them as live events).
var onHit atomic.Pointer[func(kind, host string)]

// SetOnHit sets the function told about every counted view (kind, site).
func SetOnHit(fn func(kind, host string)) { onHit.Store(&fn) }

func countHit(kind, host string) {
	host = strings.ToLower(strings.TrimSpace(host))
	if fn := onHit.Load(); fn != nil && *fn != nil {
		defer (*fn)(kind, host)
	}
	hits.Lock()
	defer hits.Unlock()
	hits.days[hitKey{time.Now().Unix() / 86400, kind}]++
	if host != "" {
		k := hostKey{host, kind}
		if _, ok := hits.hosts[k]; ok || len(hits.hosts) < hitMaxHosts {
			hits.hosts[k]++
		}
	}
	hits.dirty = true
}

// HitsSnapshot returns the counts kept, oldest day first, the busiest sites first.
func HitsSnapshot() Hits {
	hits.Lock()
	defer hits.Unlock()
	return snapshotLocked()
}

func snapshotLocked() Hits {
	out := Hits{Days: []HitDay{}, Hosts: []HostHit{}}
	cut := time.Now().Unix()/86400 - hitKeepDays
	for k, n := range hits.days {
		if k.day < cut {
			delete(hits.days, k)
			continue
		}
		out.Days = append(out.Days, HitDay{k.day, k.kind, n})
	}
	for k, n := range hits.hosts {
		out.Hosts = append(out.Hosts, HostHit{k.host, k.kind, n})
	}
	sort.Slice(out.Days, func(i, j int) bool {
		if out.Days[i].Day != out.Days[j].Day {
			return out.Days[i].Day < out.Days[j].Day
		}
		return out.Days[i].Kind < out.Days[j].Kind
	})
	sort.Slice(out.Hosts, func(i, j int) bool { return out.Hosts[i].N > out.Hosts[j].N })
	return out
}

// TakeHitsIfChanged returns the counts when they changed since the last call
// (to save them), else ok is false.
func TakeHitsIfChanged() (h Hits, ok bool) {
	hits.Lock()
	defer hits.Unlock()
	if !hits.dirty {
		return Hits{}, false
	}
	hits.dirty = false
	return snapshotLocked(), true
}

// LoadHits adds saved counts (at start).
func LoadHits(h Hits) {
	hits.Lock()
	defer hits.Unlock()
	for _, d := range h.Days {
		hits.days[hitKey{d.Day, d.Kind}] += d.N
	}
	for _, x := range h.Hosts {
		if len(hits.hosts) >= hitMaxHosts {
			break
		}
		hits.hosts[hostKey{x.Host, x.Kind}] += x.N
	}
}
