package server

// An update goes one way, whether the button starts it or the night
// (nightly.go). This server goes first: the new version was fetched and tried
// beside the running one, a backup is made, and it restarts into it. Once that
// version has proved itself, the other servers follow: one alone, then the
// rest, and the relays inside a country last, one after another. The SSH menu
// also works while the panel is down, so it updates its own server only; the
// others come to that version the next night.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/pedramrj/dunvex/internal/backup"
	"github.com/pedramrj/dunvex/internal/coremgr"
	"github.com/pedramrj/dunvex/internal/release"
	"github.com/pedramrj/dunvex/internal/selfupdate"
	"github.com/pedramrj/dunvex/internal/store"
)

const (
	// The version this server restarted into and who asked for it: once it has
	// proved itself, the other servers follow.
	pendingNodesSetting = "update_nodes_after"
	updateBySetting     = "update_by"
)

// errUpdating: there is one way, and one at a time on it.
var errUpdating = errors.New("an update is under way already")

// errOnTrial: this server's own version has yet to prove itself. Until then
// nothing is changed here, and no other server gets it.
type errOnTrial struct{ error }

// rollState is the update under way, and the night's clock.
type rollState struct {
	mu    sync.Mutex // held while an update is under way
	prep  sync.Mutex // held while a new version is fetched and tried
	check sync.Mutex // held while the configs of a server are tested (proof.go)
	fail  sync.Mutex // held while a version that did not work is noted

	ready string    // the version that lies ready beside this one (under prep)
	tried time.Time // when getting one ready was last tried (under prep)

	// tests have a clock of their own
	now  func() time.Time
	wait func(ctx context.Context, d time.Duration) bool
}

func (s *Server) clock() time.Time {
	if s.roll.now != nil {
		return s.roll.now()
	}
	return time.Now()
}

// pause waits; false: ctx is over.
func (s *Server) pause(ctx context.Context, d time.Duration) bool {
	if s.roll.wait != nil {
		return s.roll.wait(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// rolled is how far an update came.
type rolled struct {
	Version string             // this server is to restart into it ("": it runs the newest)
	Results []nodeUpdateResult // the other servers that were due
}

// rollOut brings this server to the newest release or, when it runs that one,
// the others to its version.
func (s *Server) rollOut(ctx context.Context, who string) (rolled, error) {
	if !s.roll.mu.TryLock() {
		return rolled{}, errUpdating
	}
	defer s.roll.mu.Unlock()
	inTime, cancel := s.inTime(ctx, who)
	defer cancel()
	for err := selfupdate.Unproved(); err != nil; err = selfupdate.Unproved() { // the night waits, the button says so
		if who != nightly || !s.pause(inTime, 10*time.Second) {
			return rolled{}, errOnTrial{err}
		}
	}
	up, err := s.newer(inTime, who)
	if up != nil {
		if err = s.updateThis(inTime, up, who); err == nil {
			return rolled{Version: up.Version}, nil
		}
		if !errors.Is(err, errNightOver) {
			err = fmt.Errorf("Dunvex %s was not installed: %w", up.Version, err)
		}
	}
	if err != nil && who != nightly {
		s.report(who, false, nil, err)
		return rolled{}, err
	}
	// this server stays as it is, and the others can still come to its version
	if s.goesOn(inTime, who) {
		s.missingCores()
	}
	res := s.updateBehind(ctx, who)
	s.report(who, false, res, err)
	return rolled{Results: res}, nil
}

// newer is the release this server should go to (nil: there is none). GitHub
// may be out of reach for a while: the night asks again for an hour.
func (s *Server) newer(ctx context.Context, who string) (*coremgr.Update, error) {
	for until := s.clock().Add(time.Hour); ; {
		up, err := coremgr.Newest()
		switch {
		case errors.Is(err, release.ErrUnsigned): // not there yet, or taken back
			return nil, nil
		case err == nil && compareVersions(s.Version, up.Version) >= 0:
			return nil, nil
		case err == nil && who == nightly && !release.IsRelease(s.Version):
			return nil, nil // a development build stays until somebody replaces it
		case err == nil && who == nightly && failedUpdates(s.St)[0].Version == up.Version:
			return nil, nil // it did not work here: the next one, or the button
		case err == nil:
			return up, nil
		case who != nightly, errors.Is(err, release.ErrForged), !s.clock().Before(until):
			return nil, err
		}
		if !s.pause(ctx, 5*time.Minute) {
			return nil, err
		}
	}
}

// updateThis puts a release in the place of this server's program. The caller
// restarts.
func (s *Server) updateThis(ctx context.Context, up *coremgr.Update, who string) error {
	asked := s.clock()
	until := asked.Add(10 * time.Second)
	if who == nightly {
		until = asked.Add(time.Hour)
	}
	if err := s.prepare(up); err != nil {
		return err
	}
	for {
		if err := s.finished(ctx, until); err != nil {
			return err
		}
		if run := s.backups().Make(backup.ReasonUpdate, false); run.Error != "" {
			return errors.New("the backup before it failed: " + run.Error)
		}
		if err := s.keepProof(ctx, up.Version); err != nil {
			return err
		}
		if s.unfinished() == "" { // nothing began meanwhile
			break
		}
	}
	if s.clock().Sub(asked) > 5*time.Minute { // long enough for a bad release to be taken back
		if now, err := coremgr.Newest(); err == nil && now.Version != up.Version || errors.Is(err, release.ErrUnsigned) {
			return errors.New("it is not offered any more")
		}
	}
	if !s.goesOn(ctx, who) { // it lies ready for the next night
		return errNightOver
	}
	if err := up.Swap(); err != nil {
		return err
	}
	log.Printf("update: from %s to %s (%s)", s.Version, up.Version, who)
	return s.St.SetSettings(map[string]string{pendingNodesSetting: up.Version, updateBySetting: who})
}

// prepare fetches a release and tries it while everything goes on.
func (s *Server) prepare(up *coremgr.Update) error {
	s.roll.prep.Lock()
	defer s.roll.prep.Unlock()
	left, err := up.Prepare()
	for name, why := range left {
		log.Printf("update: Dunvex %s starts with the %s that is here: %s", up.Version, name, why)
	}
	return err
}

// unfinished is work here that a restart would cut off ("": none).
func (s *Server) unfinished() string {
	switch {
	case s.restoreUnderWay():
		return "a restore is under way"
	case s.backups().Busy():
		return "a backup is being made"
	case s.pitrRuns.Load() > 0:
		return "a point-in-time backup is being made"
	case !s.old.change.TryLock():
		return "an import is under way"
	}
	s.old.change.Unlock()
	return ""
}

// finished waits until there is no such work.
func (s *Server) finished(ctx context.Context, until time.Time) error {
	for {
		why := s.unfinished()
		if why == "" {
			return nil
		}
		if !s.clock().Before(until) || !s.pause(ctx, 10*time.Second) {
			return errors.New(why)
		}
	}
}

// missingCores fetches the cores of this version that this server could not
// get before, and puts them into use: only those start again.
func (s *Server) missingCores() {
	if s.Mgr == nil || !release.IsRelease(s.Version) {
		return
	}
	if slices.Contains(s.Mgr.CatchUp(new(sync.Mutex)), "cloudflared") {
		s.tunnelCore().Restart()
	}
}

// updateEverything is the button: this server first (it restarts, and the
// others follow once it is back), else the others now. It goes on when the
// page is closed.
func (s *Server) updateEverything(w http.ResponseWriter, r *http.Request) {
	res, err := s.rollOut(context.WithoutCancel(r.Context()), adminOf(r).Username)
	switch {
	case errors.Is(err, errUpdating), errors.As(err, new(errOnTrial)):
		fail(w, 409, err.Error())
	case err != nil:
		fail(w, 500, err.Error())
	case res.Version != "":
		writeJSON(w, 200, map[string]any{"version": res.Version, "restarting": true})
		if s.Restart != nil {
			go func() { time.Sleep(time.Second); s.Restart() }()
		}
	default:
		writeJSON(w, 200, map[string]any{"results": res.Results})
	}
}

// ---------------------------------------------------------------- the other servers

// canaryWait is how long a server gets to come back on the new version and to
// prove it.
const canaryWait = selfupdate.ProveWithin + 3*time.Minute

// waitBack waits for an updated server to answer again on the panel's version,
// which has proved itself there. One that went back says why; what it said
// before this update (was) is no answer.
func (s *Server) waitBack(ctx context.Context, n *store.Node, was selfupdate.Back) error {
	const look = 5 * time.Second
	for waited := time.Duration(0); waited < canaryWait; waited += look { // the clock may jump, and that is no wait
		if !s.pause(ctx, look) {
			return errors.New("the update was stopped")
		}
		cur, err := s.St.NodeByID(n.ID)
		if err != nil {
			return errors.New("the server was removed")
		}
		v := s.viewNode(cur, nil)
		switch {
		case !v.Online:
		case v.Update == nil && !v.Status.Proving:
			return nil
		case v.Update != nil && v.Status.Back != nil && v.Status.Back.Version == s.Version && *v.Status.Back != was:
			return &wentBack{v.Status.Back.Why, v.Status.Version}
		}
	}
	return fmt.Errorf("it did not come back on %s within %s", s.Version, canaryWait)
}

// updateBehind brings every server in reach that is behind this one up to it:
// one alone, and the rest, a few at a time, only once the version has proved
// itself there. The relays go last, one after another: they are the way in for
// the people inside a country. Where the version did not prove itself, it ends.
// A server that it never got to says nothing about it: the next one is the
// first then. When its time is up, nothing more is sent, and what is under way
// still proves itself.
func (s *Server) updateBehind(ctx context.Context, who string) []nodeUpdateResult {
	inTime, cancel := s.inTime(ctx, who)
	defer cancel()
	out := []nodeUpdateResult{}
	var due, relays []*store.Node
	failed := failedUpdates(s.St)
	list, _ := s.St.Nodes()
	for _, n := range list {
		v := s.viewNode(n, nil)
		switch {
		case !v.Online || v.Update == nil || v.Update.Newer || v.Update.Via == "":
		case who == nightly && failed[n.ID].Version == s.Version: // it did not work there: the next one, or the button
		case n.IsRelay():
			relays = append(relays, n)
		default:
			due = append(due, n)
		}
	}
	if len(due)+len(relays) == 0 {
		return out
	}
	if errors.Is(coremgr.Offered(s.Version), release.ErrUnsigned) {
		log.Printf("update: %s was taken back; no other server gets it", s.Version)
		return out
	}
	late := lateServers(s.St)
	last := func(a, b *store.Node) int { return cmp.Compare(slices.Index(late, a.ID), slices.Index(late, b.ID)) }
	slices.SortStableFunc(due, last)
	slices.SortStableFunc(relays, last)

	var mu sync.Mutex
	send := func(n *store.Node) nodeUpdateResult {
		res := nodeUpdateResult{ID: n.ID, Name: n.Name, Error: "left for the next night", left: true}
		if s.goesOn(inTime, who) {
			res = s.updateAndProve(ctx, inTime, n, nil)
			s.late(n.ID, !res.never() && !res.left)
		}
		if res.never() && who != nightly && !n.IsRelay() && s.Jobs != nil { // tried again soon; the night has its next night
			s.Jobs.Enqueue(context.Background(), "node.update", nodeUpdateJob{Node: n.ID, Who: who})
		}
		mu.Lock()
		defer mu.Unlock()
		out = append(out, res)
		return res
	}
	stopped := func(at *store.Node, rest []*store.Node) []nodeUpdateResult {
		for _, n := range rest {
			out = append(out, nodeUpdateResult{ID: n.ID, Name: n.Name, Error: "not updated, because it failed on " + at.Name, kept: true})
		}
		return out
	}

	for proved := false; len(due) > 0 && !proved; due = due[1:] {
		res := send(due[0])
		if res.bad {
			return stopped(due[0], append(due[1:], relays...))
		}
		proved = res.Error == ""
	}
	var wg sync.WaitGroup
	limit := make(chan struct{}, 3)
	for _, n := range due {
		wg.Add(1)
		go func(n *store.Node) {
			defer wg.Done()
			limit <- struct{}{}
			defer func() { <-limit }()
			send(n)
		}(n)
	}
	wg.Wait()
	for i, n := range relays {
		if send(n).bad {
			return stopped(n, relays[i+1:])
		}
	}
	return out
}

// updateAllNodes brings the other servers to this one's version (POST /nodes/update).
func (s *Server) updateAllNodes(w http.ResponseWriter, r *http.Request) {
	if !s.roll.mu.TryLock() {
		fail(w, 409, errUpdating.Error())
		return
	}
	defer s.roll.mu.Unlock()
	if err := selfupdate.Unproved(); err != nil {
		fail(w, 409, err.Error())
		return
	}
	res := s.updateBehind(context.WithoutCancel(r.Context()), adminOf(r).Username)
	s.report(adminOf(r).Username, false, res, nil)
	writeJSON(w, 200, map[string]any{"results": res})
}

// finishUpdate runs after a restart into the version that an update asked for:
// once it has proved itself and the other servers are back in touch, they
// follow.
func (s *Server) finishUpdate(stop <-chan struct{}) {
	want := s.St.GetSetting(pendingNodesSetting, "")
	if want == "" {
		return
	}
	done := func() { s.St.SetSetting(pendingNodesSetting, "") }
	if want != s.Version {
		done() // the update did not land, or it went back; nothing to follow up
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	who := s.St.GetSetting(updateBySetting, "")
	s.roll.mu.Lock()
	defer s.roll.mu.Unlock()
	for selfupdate.Unproved() != nil {
		if !s.pause(ctx, 5*time.Second) {
			return
		}
	}
	// wait until every enabled server answered (or a few minutes passed)
	until := s.clock().Add(4 * time.Minute)
	for first := true; s.clock().Before(until); first = false {
		if !first && !s.pause(ctx, 10*time.Second) {
			return
		}
		list, _ := s.St.Nodes()
		ready := len(list) == 0 || !first // the first round runs before any server was asked
		for _, n := range list {
			if n.Enabled && n.Paired() && !s.viewNode(n, nil).Online {
				ready = false
			}
		}
		if ready {
			break
		}
	}
	res := s.updateBehind(ctx, who)
	if ctx.Err() != nil {
		return // this server stops in the middle: the rest follows after its next start
	}
	s.report(who, true, res, nil)
	done()
}

// report writes the one line about an update into the events: what went where,
// or what failed and why. here says that this server was updated too. The
// panel's page (web/src/lib/updates.ts) and the bot (internal/bot/updates.go)
// know its parts, and say them in the reader's language.
func (s *Server) report(who string, here bool, res []nodeUpdateResult, err error) {
	var on, bad, kept, left, away, say []string
	if here {
		on = append(on, "this server")
	}
	if errors.Is(err, errNightOver) {
		left, err = append(left, "this server"), nil
	}
	for _, r := range res {
		switch {
		case r.Error == "":
			on = append(on, r.Name)
		case r.kept:
			kept = append(kept, r.Name)
		case r.left:
			left = append(left, r.Name)
		case r.back != nil:
			bad = append(bad, fmt.Sprintf(didNotWorkLine, s.Version, r.Name, r.back.to, r.back.why))
		default:
			bad = append(bad, "the update of "+r.Name+" failed: "+r.Error)
		}
	}
	if here || len(res) > 1 {
		list, _ := s.St.Nodes()
		for _, n := range list {
			if n.Enabled && n.Paired() && !s.viewNode(n, nil).Online && !listed(res, n.ID) {
				away = append(away, n.Name)
			}
		}
	}
	if err != nil {
		say = append(say, err.Error())
	}
	if len(on) > 0 {
		say = append(say, "Dunvex "+s.Version+" is on "+strings.Join(on, ", "))
	}
	say = append(say, bad...)
	if len(kept) > 0 {
		say = append(say, "so it was not sent to "+strings.Join(kept, ", "))
	}
	if len(left) > 0 {
		say = append(say, "left for the next night: "+strings.Join(left, ", "))
	}
	if len(away) > 0 {
		say = append(say, "not in reach: "+strings.Join(away, ", "))
	}
	line := strings.Join(say, "; ")
	if who == nightly {
		if line == s.St.GetSetting(nightSaidSetting, "") {
			return // nothing, or what it said the night before
		}
		s.St.SetSetting(nightSaidSetting, line)
	}
	if line == "" {
		return
	}
	if who != "" { // the button of a version before v1.47 leaves nobody's name
		line = who + ": " + line
	}
	s.St.Log("update", "%s", line)
}

// didNotWorkLine: a version, a server, the version that is back there, and why.
const didNotWorkLine = "Dunvex %s did not work on %s, so %s is back: %s"

func listed(res []nodeUpdateResult, id int64) bool {
	for _, r := range res {
		if r.ID == id {
			return true
		}
	}
	return false
}
