package server

// Versions: which servers run the newest Dunvex release. rollout.go brings
// them all to it.

import (
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/pedramrj/dunvex/internal/coremgr"
	"github.com/pedramrj/dunvex/internal/release"
	"github.com/pedramrj/dunvex/internal/store"
)

// The newest release this panel has seen, for the SSH menu: that is a program
// of its own.
const newestSetting = "update_newest"

// releaseCheck remembers the newest release for a while.
type releaseCheck struct {
	mu      sync.Mutex
	tag     string
	checked time.Time
	err     string
	busy    bool
}

// latestDunvex asks GitHub for the newest release (tests replace it).
var latestDunvex = coremgr.LatestDunvex

// latestRelease is the newest Dunvex release: looked up again in the
// background every few hours (a failed look in a quarter of an hour).
func (s *Server) latestRelease(wait bool) (tag string, checked int64, errMsg string) {
	c := &s.rel
	c.mu.Lock()
	ago := s.clock().Sub(c.checked)
	due := ago > 6*time.Hour || (c.err != "" && ago > 15*time.Minute)
	if due && !c.busy {
		c.busy = true
		done := make(chan struct{})
		go func() {
			defer close(done)
			t, err := latestDunvex()
			c.mu.Lock()
			defer c.mu.Unlock()
			c.busy, c.checked = false, s.clock()
			switch {
			case errors.Is(err, release.ErrUnsigned): // not there yet, or taken back
				c.tag, c.err = s.Version, ""
			case errors.Is(err, coremgr.ErrOutOfReach):
				c.err = coremgr.ErrOutOfReach.Error()
			case err != nil:
				c.err = err.Error()
			default:
				c.tag, c.err = t, ""
			}
			if c.err == "" {
				s.St.SetSetting(newestSetting, c.tag)
			}
		}()
		if wait {
			c.mu.Unlock()
			select {
			case <-done:
			case <-time.After(20 * time.Second):
			}
			c.mu.Lock()
		}
	}
	defer c.mu.Unlock()
	if !c.checked.IsZero() {
		checked = c.checked.Unix()
	}
	return c.tag, checked, c.err
}

// Newer is the newest release when an older one runs here ("": there is none,
// or nobody has looked yet). failed says that it did not work on this server:
// no night tries it again.
func Newer(st *store.Store, running string) (version string, failed bool) {
	v := st.GetSetting(newestSetting, "")
	if !release.IsRelease(running) || !release.IsRelease(v) || compareVersions(running, v) >= 0 {
		return "", false
	}
	return v, failedUpdates(st)[0].Version == v
}

// behind reports whether version v is older than the newest release or the panel.
func (s *Server) behind(v, latest string) bool {
	if v == "" {
		return false
	}
	return (latest != "" && compareVersions(v, latest) < 0) || compareVersions(v, s.Version) < 0
}

type serverVersion struct {
	ID      int64  `json:"id"` // 0: this server
	Name    string `json:"name"`
	Version string `json:"version"`
	Behind  bool   `json:"behind"`
	Online  bool   `json:"online"`
	// how it can be brought up to date now: "panel" (this server updates
	// itself), "node" (to the panel's version), "" (first the panel, or by hand)
	Can    string `json:"can"`
	Reason string `json:"reason,omitempty"`
}

type versionsView struct {
	Latest  string          `json:"latest"`
	Checked int64           `json:"checked"`
	Error   string          `json:"error,omitempty"`
	Servers []serverVersion `json:"servers"` // this server first
	Behind  int             `json:"behind"`  // how many are not up to date
	Pending string          `json:"pending,omitempty"`
	Night   bool            `json:"night,omitempty"`  // the next night brings what is behind up to date
	Failed  bool            `json:"failed,omitempty"` // the newest one did not work on this server: no night tries it again
}

func (s *Server) versionsState(wait bool) versionsView {
	latest, checked, e := s.latestRelease(wait)
	v := versionsView{Latest: latest, Checked: checked, Error: e, Pending: s.St.GetSetting(pendingNodesSetting, "")}
	self := serverVersion{Version: s.Version, Online: true, Name: s.mainName()}
	self.Behind = latest != "" && compareVersions(s.Version, latest) < 0
	failed := failedUpdates(s.St)
	if self.Behind {
		if strings.HasPrefix(s.Version, "v") {
			self.Can = "panel"
			v.Failed = failed[0].Version == latest
			v.Night = !v.Failed
		} else {
			self.Reason = "dev"
		}
	}
	v.Servers = append(v.Servers, self)
	nodes, _ := s.St.Nodes()
	for _, n := range nodes {
		nv := s.viewNode(n, nil)
		sv := serverVersion{ID: n.ID, Name: n.Name, Online: nv.Online}
		if nv.Status != nil {
			sv.Version = nv.Status.Version
		}
		sv.Behind = s.behind(sv.Version, latest)
		switch {
		case !sv.Behind:
		case nv.Update != nil && nv.Update.Via != "" && !nv.Update.Newer && nv.Online:
			sv.Can = "node"
			v.Night = v.Night || failed[n.ID].Version != s.Version
		case nv.Update != nil && nv.Update.Reason != "":
			sv.Reason = nv.Update.Reason
		case !nv.Online:
			sv.Reason = "offline"
		default:
			sv.Reason = "panel" // it runs the panel's version: the panel goes first
		}
		v.Servers = append(v.Servers, sv)
	}
	for _, x := range v.Servers {
		if x.Behind {
			v.Behind++
		}
	}
	return v
}

// getVersions lists every server's version against the newest release
// (GET /versions; ?check=1 looks the release up now).
func (s *Server) getVersions(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("check") != "" {
		s.rel.mu.Lock()
		s.rel.checked = time.Time{}
		s.rel.mu.Unlock()
		writeJSON(w, 200, s.versionsState(true))
		return
	}
	writeJSON(w, 200, s.versionsState(false))
}
