package node

import (
	"cmp"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"time"

	"github.com/pedramrj/dunvex/internal/coremgr"
	"github.com/pedramrj/dunvex/internal/release"
	"github.com/pedramrj/dunvex/internal/selfupdate"
)

// undo gives this server the cores back that it ran before a version.
func (a *Agent) undo(version string) { coremgr.PutCoresBack(a.Mgr.Xray.BinDir, version) }

// Prove finds out whether the version that an update brought does its work on
// this server. If not, the one before it comes back, with a restart. answers
// asks the agent's own port. The panel tests the configs from outside, and can
// send the server back too (POST /back).
//
// A version that stays gets the cores that belong to it and are not here yet,
// once the panel has had the time for its tests: an update from a version
// before v1.47 brings none, and GitHub may have been out of reach.
func (a *Agent) Prove(stop <-chan struct{}, answers func() error) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	wait := a.wait
	if wait == nil {
		wait = selfupdate.Wait
	}
	if selfupdate.Pending() != nil {
		before := a.Mgr.LastProof(a.Version)
		if selfupdate.Prove(ctx, selfupdate.Trial{
			Works: func(context.Context, time.Duration) (string, bool) { return a.Mgr.Works(before, answers), true },
			Undo:  a.undo, Now: a.now, Wait: wait,
		}) {
			if a.Restart != nil {
				a.Restart()
			}
			return
		}
	}
	if release.IsRelease(a.Version) && wait(ctx, selfupdate.HealthyAfter) {
		a.Mgr.CatchUp(&a.upd)
	}
}

// back puts the version from before an update in its place again: the panel
// found that this server's configs do not answer any more.
func (a *Agent) back(w http.ResponseWriter, r *http.Request) {
	a.upd.Lock()
	defer a.upd.Unlock()
	var in struct {
		Why string `json:"why"`
	}
	json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in)
	if err := selfupdate.Revert(cmp.Or(in.Why, "the panel sent it back"), a.undo); err != nil {
		reply(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	log.Printf("node: the panel sends this server back: %s", in.Why)
	reply(w, http.StatusOK, map[string]string{})
	if a.Restart != nil {
		go func() { time.Sleep(time.Second); a.Restart() }()
	}
}
