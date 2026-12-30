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
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pedramrj/dunvex/internal/backup"
	"github.com/pedramrj/dunvex/internal/coremgr"
	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/release"
	"github.com/pedramrj/dunvex/internal/selfupdate"
	"github.com/pedramrj/dunvex/internal/store"
)

const (
	// The version this server restarted into and who asked for it: once it has
	// proved itself, the other servers follow.
	pendingNodesSetting = "update_nodes_after"
	updateBySetting     = "update_by"
	newCoresSetting     = "update_cores" // the cores that came with it
	blindSetting        = "update_blind" // how many nights in a row GitHub was out of reach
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
	if err != nil {
		err = plain(err)
	}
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
		s.oldCores(inTime)
		s.missingCores(inTime)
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
// restarts. When it fails, nothing of what was fetched stays on the disk.
func (s *Server) updateThis(ctx context.Context, up *coremgr.Update, who string) (err error) {
	defer func() {
		if err = plain(err); err == nil || errors.Is(err, errNightOver) || !s.roll.prep.TryLock() {
			return
		}
		up.Drop(err)
		s.roll.ready = ""
		s.roll.prep.Unlock()
	}()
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
		if err := up.Room(); err != nil { // the cores have come since it was looked at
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
	// who follows is noted first: whoever is cut off right after the change still knows it
	if err := s.St.SetSettings(map[string]string{pendingNodesSetting: up.Version, updateBySetting: who}); err != nil {
		return err
	}
	if err := up.Swap(); err != nil {
		s.St.SetSetting(pendingNodesSetting, "")
		return err
	}
	log.Printf("update: from %s to %s (%s)", s.Version, up.Version, who)
	return nil
}

// besides is what an update writes here beside the program: the backup before
// it, about as large as the newest one.
func (s *Server) besides() map[string]int64 {
	b := s.backups()
	if made := b.List(); len(made) > 0 {
		return map[string]int64{b.Dir: made[0].Size / 5 * 6}
	}
	return nil
}

// prepare fetches a release and tries it while everything goes on.
func (s *Server) prepare(up *coremgr.Update) error {
	s.roll.prep.Lock()
	defer s.roll.prep.Unlock()
	up.Beside = s.besides()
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

// NewCores notes the cores that came into use here (each with its version):
// the line about the update that brought them names them. One that came by hand
// has no such line.
func NewCores(st *store.Store, version string, came []string) {
	switch {
	case len(came) == 0:
	case st.GetSetting(pendingNodesSetting, "") == version:
		st.SetSetting(newCoresSetting, strings.Join(came, ", "))
	default:
		st.Log("update", "%s", newCoresLine+strings.Join(came, ", "))
	}
}

// missingCores fetches the cores of this version that this server could not
// get before, and puts them into use: only those start again.
func (s *Server) missingCores(ctx context.Context) {
	if s.Mgr == nil || !release.IsRelease(s.Version) {
		return
	}
	end, _ := ctx.Deadline()
	came := s.Mgr.CatchUp(new(sync.Mutex), end)
	if slices.ContainsFunc(came, func(c string) bool { return strings.HasPrefix(c, "cloudflared ") }) {
		s.tunnelCore().Restart()
	}
	if len(came) > 0 {
		s.St.SetSetting(newCoresSetting, strings.Join(came, ", "))
	}
}

// oldCores asks the servers that still have cores from before to fetch them
// again. Each does it by itself, and its card shows what is still missing.
func (s *Server) oldCores(ctx context.Context) {
	end, _ := ctx.Deadline()
	list, _ := s.St.Nodes()
	var asked sync.WaitGroup
	defer asked.Wait()
	for _, n := range list {
		v := s.viewNode(n, nil)
		if !v.Online || v.Update != nil || v.Status.Proving || !slices.ContainsFunc(v.Status.Cores, func(c engine.Status) bool { return c.Old }) {
			continue
		}
		asked.Go(func() {
			c, err := s.hub().client(n)
			if err == nil {
				ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
				defer cancel()
				err = c.Cores(ctx, time.Until(end))
			}
			if err != nil {
				log.Printf("update: %s was not asked for its cores: %v", n.Name, err)
			}
		})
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
// still proves itself. The servers that were under way when this panel was cut
// off come before all others.
func (s *Server) updateBehind(ctx context.Context, who string) []nodeUpdateResult {
	inTime, cancel := s.inTime(ctx, who)
	defer cancel()
	out := []nodeUpdateResult{}
	var due, relays []*store.Node
	has := map[int64]bool{}
	failed := failedUpdates(s.St)
	list, _ := s.St.Nodes()
	for _, n := range list {
		v := s.viewNode(n, nil)
		_, has[n.ID] = s.underWay(n)
		switch {
		case has[n.ID]: // it was sent there, and nobody heard how it went
		case !v.Online || v.Update == nil || v.Update.Newer || v.Update.Via == "":
			continue
		case who == nightly && failed[n.ID].Version == s.Version: // it did not work there: the next one, or the button
			continue
		}
		if n.IsRelay() {
			relays = append(relays, n)
		} else {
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
	place := func(n *store.Node) int {
		if has[n.ID] {
			return -2
		}
		return slices.Index(late, n.ID) // -1: it could take the one before
	}
	inLine := func(a, b *store.Node) int { return cmp.Compare(place(a), place(b)) }
	slices.SortStableFunc(due, inLine)
	slices.SortStableFunc(relays, inLine)

	var mu sync.Mutex
	send := func(n *store.Node) nodeUpdateResult {
		res := nodeUpdateResult{ID: n.ID, Name: n.Name, Error: "left for the next night", left: true}
		if has[n.ID] || s.goesOn(inTime, who) {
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
	done := func() { s.St.SetSettings(map[string]string{pendingNodesSetting: "", newCoresSetting: ""}) }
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
	news := "" // about GitHub: how often that is told goes by the number of nights
	if who == nightly {
		if news = s.blind(err); errors.Is(err, coremgr.ErrOutOfReach) {
			err = nil
		}
	}
	if here {
		on = append(on, "this server")
	}
	if errors.Is(err, errNightOver) {
		left, err = append(left, "this server"), nil
	}
	for _, r := range res {
		if !r.open {
			s.noteSent(r.ID, nil) // it is told now
		}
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
	if came := s.St.GetSetting(newCoresSetting, ""); came != "" {
		say = append(say, newCoresLine+came)
		s.St.SetSetting(newCoresSetting, "")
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
			line = "" // nothing, or what it said the night before
		} else {
			s.St.SetSetting(nightSaidSetting, line)
		}
	}
	if news != "" && line != "" {
		news += "; "
	}
	if line = news + line; line == "" {
		return
	}
	if who != "" { // the button of a version before v1.47 leaves nobody's name
		line = who + ": " + line
	}
	s.St.Log("update", "%s", line)
}

// blind counts the nights in a row in which GitHub was out of reach. The first
// one says so, every seventh asks for a way there, and the others are quiet.
func (s *Server) blind(err error) string {
	nights, _ := strconv.Atoi(s.St.GetSetting(blindSetting, ""))
	if nights++; !errors.Is(err, coremgr.ErrOutOfReach) {
		nights = 0
	}
	s.St.SetSetting(blindSetting, strconv.Itoa(nights))
	switch {
	case nights == 1:
		return err.Error()
	case nights > 0 && nights%7 == 0:
		return "this panel has not been able to get new versions from GitHub for a week"
	}
	return ""
}

// plain is an error as people hear it. Which of GitHub's addresses did not
// answer, and at which port, is another one every time: that is for the log,
// and so is the file that found the disk full.
func plain(err error) error {
	if !errors.Is(err, coremgr.ErrOutOfReach) {
		return selfupdate.Full(err)
	}
	log.Printf("update: %v", err)
	return coremgr.ErrOutOfReach
}

const newCoresLine = "new cores here: "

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
