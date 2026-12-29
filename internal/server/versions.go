package server

// Versions: which servers run the newest Dunvex release, and bringing them all
// to it from this panel. The panel updates itself first (it restarts into the
// new version), then each other server is brought to the panel's version, as
// "Update" on the Servers page always did.

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/pedramrj/dunvex/internal/backup"
	"github.com/pedramrj/dunvex/internal/coremgr"
	"github.com/pedramrj/dunvex/internal/release"
	"github.com/pedramrj/dunvex/internal/store"
)

// pendingNodesSetting is the version the panel restarted into after "update
// everything"; once it runs that version, the other servers follow.
const pendingNodesSetting = "update_nodes_after"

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
	due := time.Since(c.checked) > 6*time.Hour || (c.err != "" && time.Since(c.checked) > 15*time.Minute)
	if due && !c.busy {
		c.busy = true
		done := make(chan struct{})
		go func() {
			defer close(done)
			t, err := latestDunvex()
			c.mu.Lock()
			defer c.mu.Unlock()
			c.busy, c.checked = false, time.Now()
			switch {
			case errors.Is(err, release.ErrUnsigned): // not there yet, or taken back
				c.tag, c.err = s.Version, ""
			case err != nil:
				c.err = err.Error()
			default:
				c.tag, c.err = t, ""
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
}

func (s *Server) versionsState(wait bool) versionsView {
	latest, checked, e := s.latestRelease(wait)
	v := versionsView{Latest: latest, Checked: checked, Error: e, Pending: s.St.GetSetting(pendingNodesSetting, "")}
	self := serverVersion{Version: s.Version, Online: true, Name: s.mainName()}
	self.Behind = latest != "" && compareVersions(s.Version, latest) < 0
	if self.Behind {
		if strings.HasPrefix(s.Version, "v") {
			self.Can = "panel"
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

// updateEverything brings every server to the newest release: this server
// first (it restarts; the others follow once it is back), else the others now.
func (s *Server) updateEverything(w http.ResponseWriter, r *http.Request) {
	v := s.versionsState(true)
	who := adminOf(r).Username
	if self := v.Servers[0]; self.Behind && self.Can == "panel" {
		if run := s.backups().Make(backup.ReasonUpdate, false); run.Error != "" {
			fail(w, 500, "no update: the backup before it failed: "+run.Error)
			return
		}
		tag, err := coremgr.UpdateSelf()
		if err != nil {
			fail(w, 500, err.Error())
			return
		}
		s.St.SetSetting(pendingNodesSetting, tag)
		s.St.Log("update", "%s updated Dunvex to %s; the other servers follow after the restart", who, tag)
		writeJSON(w, 200, map[string]any{"version": tag, "restarting": true})
		if s.Restart != nil {
			go func() { time.Sleep(time.Second); s.Restart() }()
		}
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Minute)
	defer cancel()
	writeJSON(w, 200, map[string]any{"results": s.updateBehind(ctx, who)})
}

// canaryWait is how long the first server updated gets to come back on the
// new version before the others follow.
var canaryWait = 3 * time.Minute

// waitBack waits for an updated node to answer again on the panel's version
// ("" when it does; else why not).
func (s *Server) waitBack(ctx context.Context, n *store.Node) string {
	deadline := time.Now().Add(canaryWait)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return "the update was stopped"
		case <-time.After(5 * time.Second):
		}
		cur, err := s.St.NodeByID(n.ID)
		if err != nil {
			return "the server was removed"
		}
		if v := s.viewNode(cur, nil); v.Online && v.Update == nil {
			return ""
		}
	}
	return n.Name + " did not come back on " + s.Version + " within " + canaryWait.String()
}

// updateBehind brings every reachable node that is behind the panel up to it:
// one first (the canary), and the rest, a few at a time, only once that one
// is back online on the new version. A failed canary stops the rollout.
func (s *Server) updateBehind(ctx context.Context, who string) []nodeUpdateResult {
	list, _ := s.St.Nodes()
	out := []nodeUpdateResult{}
	var due []*store.Node
	for _, n := range list {
		v := s.viewNode(n, nil)
		if !v.Online || v.Update == nil || v.Update.Newer || v.Update.Via == "" {
			continue
		}
		due = append(due, n)
	}
	if len(due) == 0 {
		return out
	}
	first := s.updateOne(ctx, due[0], who)
	if first.Error == "" {
		if err := s.waitBack(ctx, due[0]); err != "" {
			first.Error = err
		}
	}
	out = append(out, first)
	if first.Error != "" {
		for _, n := range due[1:] {
			out = append(out, nodeUpdateResult{ID: n.ID, Name: n.Name,
				Error: "not updated: the first server's update did not come back healthy (" + due[0].Name + ")"})
		}
		s.St.Log("update", "update stopped after %s: %s", due[0].Name, first.Error)
		return out
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	limit := make(chan struct{}, 3)
	for _, n := range due[1:] {
		wg.Add(1)
		go func(n *store.Node) {
			defer wg.Done()
			limit <- struct{}{}
			defer func() { <-limit }()
			res := s.updateOne(ctx, n, who)
			if res.Error != "" && s.Jobs != nil { // tried again later, with backoff
				s.Jobs.Enqueue(context.Background(), "node.update", nodeUpdateJob{Node: n.ID, Who: who})
			}
			mu.Lock()
			out = append(out, res)
			mu.Unlock()
		}(n)
	}
	wg.Wait()
	return out
}

// finishUpdate runs after a restart into the version "update everything"
// asked for: once the other servers are back in touch, they are updated too.
func (s *Server) finishUpdate(stop <-chan struct{}) {
	want := s.St.GetSetting(pendingNodesSetting, "")
	if want == "" {
		return
	}
	if want != s.Version {
		s.St.SetSetting(pendingNodesSetting, "") // the update did not land; nothing to follow up
		return
	}
	// wait until every enabled node answered (or a few minutes passed)
	deadline := time.Now().Add(4 * time.Minute)
	for first := true; time.Now().Before(deadline); first = false {
		if !first {
			select {
			case <-stop:
				return
			case <-time.After(10 * time.Second):
			}
		}
		list, _ := s.St.Nodes()
		ready := len(list) == 0 || !first // the first round runs before any node was asked
		for _, n := range list {
			if n.Enabled && n.Paired() && !s.viewNode(n, nil).Online {
				ready = false
			}
		}
		if ready {
			break
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	res := s.updateBehind(ctx, "update everything")
	s.St.SetSetting(pendingNodesSetting, "")
	failed := 0
	for _, r := range res {
		if r.Error != "" {
			failed++
		}
	}
	s.St.Log("update", "after the panel's update to %s: %d servers updated, %d could not be", s.Version, len(res)-failed, failed)
}
