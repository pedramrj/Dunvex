package server

// OONI's public measurements (https://ooni.org) as a second view of the
// countries the panel serves, next to its own relays there: for each name and
// address its configs use, how OONI Probe users in each served country found
// it over the last two weeks. It stays off until the owner turns it on, since
// it sends those names to OONI's API (api.ooni.io), and it runs a few dozen
// small requests every six hours at most. OONI's data is licensed CC BY-NC-SA
// 4.0: the panel shows the counts with that credit and keeps nothing else, and
// a panel that sells access should have OONI's permission first (docs/COUNTRIES.md).
// OONI tests sites on its lists and what its users add, so a name of the
// panel's own often has no measurements; the names other sites share (a
// Reality config's borrowed SNI, a CDN's) usually have many.

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	ooniOnSetting      = "ooni_on"      // "true": look the configs' names up
	ooniResultsSetting = "ooni_results" // the last round (JSON)
	ooniEvery          = 6 * time.Hour
	ooniDays           = 14 // the window each count covers
	ooniMaxNames       = 12 // per country: names first, then addresses
)

var (
	ooniBase  = "https://api.ooni.io" // tests (and the demo) point it elsewhere
	ooniPause = time.Second           // between requests: the API is rate limited
	ooniMu    sync.Mutex              // one round at a time
	ooniBusy  atomic.Bool
)

// ooniRow is one name's counts in one country.
type ooniRow struct {
	CC        string `json:"cc"`
	Name      string `json:"name"`
	Measured  int    `json:"measured"`  // measurements in the window
	OK        int    `json:"ok"`        // no sign of blocking
	Anomaly   int    `json:"anomaly"`   // signs of blocking (some are false alarms)
	Confirmed int    `json:"confirmed"` // confirmed blocked (Web Connectivity only)
	Failure   int    `json:"failure"`   // the test failed: left out
	Status    string `json:"status"`    // blocked, some, ok, or none (too few to say)
}

type ooniResults struct {
	At    int64     `json:"at"`
	Since string    `json:"since"` // the window's first day (UTC)
	Rows  []ooniRow `json:"rows"`
	Error string    `json:"error,omitempty"` // why the round got nothing
}

// ooniView is what the panel shows.
type ooniView struct {
	On      bool `json:"on"`
	Running bool `json:"running"`
	ooniResults
}

// ooniStatus reads a row's counts: blocked when at least half of the usable
// measurements show blocking, some from a fifth, none under five of them.
func ooniStatus(r ooniRow) string {
	usable := r.Measured - r.Failure
	if usable < 5 {
		return "none"
	}
	bad := r.Confirmed + r.Anomaly
	switch {
	case 2*bad >= usable:
		return "blocked"
	case 5*bad >= usable:
		return "some"
	}
	return "ok"
}

func (s *Server) ooniOn() bool { return s.St.GetSetting(ooniOnSetting, "false") == "true" }

func (s *Server) ooniLast() ooniResults {
	var r ooniResults
	json.Unmarshal([]byte(s.St.GetSetting(ooniResultsSetting, "")), &r)
	if r.Rows == nil {
		r.Rows = []ooniRow{}
	}
	return r
}

func (s *Server) ooniView() ooniView {
	return ooniView{On: s.ooniOn(), Running: ooniBusy.Load(), ooniResults: s.ooniLast()}
}

// ooniDue reports whether the last round is older than d and none is running.
func (s *Server) ooniDue(d time.Duration) bool {
	return !ooniBusy.Load() && time.Since(time.Unix(s.ooniLast().At, 0)) >= d
}

// ooniTick starts a round when one is due (with every round of the nodes).
func (s *Server) ooniTick() {
	if s.ooniOn() && s.ooniDue(ooniEvery) {
		go s.ooniRefresh()
	}
}

// ooniNames are the names (then the addresses) users' apps reach the servers
// abroad by: the configs' servers and the SNIs they show.
func (s *Server) ooniNames() []string {
	seen := map[string]bool{}
	var names, ips []string
	add := func(h string) {
		h = strings.ToLower(strings.TrimSuffix(strings.Trim(strings.TrimSpace(h), "[]"), "."))
		if h == "" || seen[h] {
			return
		}
		seen[h] = true
		if net.ParseIP(h) != nil {
			ips = append(ips, h)
		} else {
			names = append(names, h)
		}
	}
	for _, it := range s.iranTargets() {
		if host, _, err := net.SplitHostPort(it.Addr); err == nil {
			add(host)
		}
		add(it.SNI)
	}
	out := append(names, ips...)
	if len(out) > ooniMaxNames {
		out = out[:ooniMaxNames]
	}
	return out
}

// ooniRefresh looks every name up for every served country and keeps the
// round, logging the names that turned blocked or came back.
func (s *Server) ooniRefresh() {
	if !ooniMu.TryLock() {
		return
	}
	defer ooniMu.Unlock()
	ooniBusy.Store(true)
	defer ooniBusy.Store(false)
	now := time.Now().UTC()
	res := ooniResults{At: now.Unix(), Since: now.AddDate(0, 0, -ooniDays).Format("2006-01-02"), Rows: []ooniRow{}}
	until := now.AddDate(0, 0, 1).Format("2006-01-02")
	client := &http.Client{Timeout: 20 * time.Second}
	names := s.ooniNames()
	first := true
	for _, cc := range s.regionsServed() {
		for _, name := range names {
			if !first {
				time.Sleep(ooniPause)
			}
			first = false
			row, err := ooniFetch(client, cc, name, res.Since, until)
			if err != nil {
				if res.Error == "" {
					res.Error = err.Error()
				}
				continue
			}
			res.Rows = append(res.Rows, row)
		}
	}
	if len(res.Rows) > 0 {
		res.Error = ""
	} else if res.Error == "" && len(names) == 0 {
		res.Error = "no config to look up yet"
	}
	before := map[string]string{}
	for _, r := range s.ooniLast().Rows {
		before[r.CC+"|"+r.Name] = r.Status
	}
	b, _ := json.Marshal(res)
	s.St.SetSetting(ooniResultsSetting, string(b))
	for _, r := range res.Rows {
		was, had := before[r.CC+"|"+r.Name]
		switch {
		case !had:
		case r.Status == "blocked" && was != "blocked":
			s.St.Log("health", "OONI: %s looks blocked in %s (%d of %d measurements in two weeks show blocking)", r.Name, countryName(r.CC), r.Confirmed+r.Anomaly, r.Measured-r.Failure)
		case was == "blocked" && r.Status == "ok":
			s.St.Log("health", "OONI: %s looks reachable in %s again", r.Name, countryName(r.CC))
		}
	}
}

// ooniFetch is one name's counts in one country from OONI's aggregation API.
func ooniFetch(c *http.Client, cc, name, since, until string) (ooniRow, error) {
	q := url.Values{"probe_cc": {cc}, "domain": {name}, "since": {since}, "until": {until}}
	res, err := c.Get(ooniBase + "/api/v1/aggregation?" + q.Encode())
	if err != nil {
		return ooniRow{}, fmt.Errorf("OONI's API did not answer: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return ooniRow{}, fmt.Errorf("OONI's API answered %s", strconv.Itoa(res.StatusCode))
	}
	var out struct {
		Result struct {
			Anomaly   int `json:"anomaly_count"`
			Confirmed int `json:"confirmed_count"`
			Failure   int `json:"failure_count"`
			OK        int `json:"ok_count"`
			Measured  int `json:"measurement_count"`
		} `json:"result"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&out); err != nil {
		return ooniRow{}, fmt.Errorf("OONI's answer could not be read: %v", err)
	}
	r := ooniRow{CC: cc, Name: name, Measured: out.Result.Measured, OK: out.Result.OK, Anomaly: out.Result.Anomaly,
		Confirmed: out.Result.Confirmed, Failure: out.Result.Failure}
	r.Status = ooniStatus(r)
	return r, nil
}
