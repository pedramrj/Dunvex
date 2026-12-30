package server

// A new version has to prove itself before it counts as good: what worked here
// before the update has to work again, or the version before it comes back
// (internal/selfupdate). Another server finds that out for itself in the same
// way (internal/node), and this panel tests its configs from outside.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pedramrj/dunvex/internal/coremgr"
	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/health"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/routing"
	"github.com/pedramrj/dunvex/internal/selfupdate"
	"github.com/pedramrj/dunvex/internal/store"
)

// ---------------------------------------------------------------- the configs of one server

// proofKey names a config across an update: what the next version calls it may
// be something else.
func proofKey(c health.Config) string { return strconv.FormatInt(c.InboundID, 10) + "|" + c.Via }

// ownWay says that a config leads to a server (n nil: this one) over nobody
// else, and to a relay only over that relay. A CDN, a DNS resolver, a Bridge or
// an entry network can fail by itself: that says nothing about the version here.
func ownWay(it profileItem, n *store.Node) bool {
	switch {
	case protocol.DNSRouted(it.p):
		return false
	case n != nil && n.IsRelay():
		return it.relay == n.ID && !n.IsBridge()
	case n != nil:
		return it.relay == 0 && it.via == "" && it.in.NodeID == n.ID
	}
	return it.relay == 0 && it.via == "" && it.in.NodeID == 0
}

// answering tests configs now: those this server serves itself (n nil), those
// of another server, or those that go through a relay. want narrows them down
// (nil: all of them). It returns the ones that answer and the names of the
// ones that do not. What is gone, leads over somebody else or cannot be tested
// here is in neither.
func (s *Server) answering(ctx context.Context, n *store.Node, want []string) (ok []string, not map[string]string) {
	hu := engine.HealthUser(s.St)
	if hu == nil || s.HealthRunner == nil && s.Mgr == nil {
		return nil, nil
	}
	server := int64(0) // where the traffic leaves
	if n != nil {
		if server = n.ID; n.IsRelay() {
			server = n.RelayTarget
		}
	}
	if routing.For(s.St, server).Warp == routing.WarpAll {
		return nil, nil // all of it leaves over WARP
	}
	s.roll.check.Lock() // each config takes a client core of its own: one server after another
	defer s.roll.check.Unlock()
	items, nodes := s.items(hu), s.nodeMap()
	test := func(n *store.Node, want []string) (ok []string, not map[string]string) {
		var targets []health.Target
		for _, it := range items {
			if !ownWay(it, n) {
				continue
			}
			if t := s.healthTarget(it, nodes, hu); want == nil || slices.Contains(want, proofKey(t.Config)) {
				targets = append(targets, t)
			}
		}
		not = map[string]string{}
		for _, r := range s.healthRunner().Run(ctx, targets) {
			switch r.Status {
			case health.StatusOK:
				ok = append(ok, proofKey(r.Config))
			case health.StatusFail:
				not[proofKey(r.Config)] = r.Name
			}
		}
		for _, k := range ok { // it answers in one way or another
			delete(not, k)
		}
		return ok, not
	}
	ok, not = test(n, want)
	if n != nil && n.IsRelay() && len(not) > 0 { // is it the relay, or the server behind it?
		straight := func(key string) string { return strings.TrimSuffix(key, "relay") }
		var behind []string
		for key := range not {
			behind = append(behind, straight(key))
		}
		fine, _ := test(nodes[server], behind)
		maps.DeleteFunc(not, func(key, _ string) bool { return !slices.Contains(fine, straight(key)) })
	}
	return ok, not
}

// again waits for configs that answered before an update to do so again. direct
// says that the test pages could then be reached without a config too: when
// they cannot any more, nobody can tell from here.
type again struct {
	want   []string
	direct bool
	once   bool // the ones that are left did not answer at one look, a minute ago or more
}

func (s *Server) answeringNow(ctx context.Context, n *store.Node) again {
	ok, _ := s.answering(ctx, n, nil)
	return again{want: ok, direct: len(ok) > 0 && s.healthRunner().Online(ctx)}
}

// missing says which of them do not answer yet ("": all do). Those that do are
// not asked again. To count, a config has to fail at two looks, a minute apart.
func (a *again) missing(ctx context.Context, s *Server, n *store.Node) (why string, sure bool) {
	for len(a.want) > 0 {
		if a.direct && !s.healthRunner().Online(ctx) {
			return "the test pages cannot be reached from here", false
		}
		_, not := s.answering(ctx, n, a.want)
		if a.want = slices.Sorted(maps.Keys(not)); len(not) > 0 && a.once {
			return "no answer any more from " + joinFew(slices.Sorted(maps.Values(not)), 3), true
		}
		if a.once = true; len(not) > 0 && !s.pause(ctx, time.Minute) {
			break
		}
	}
	return "", true
}

// ---------------------------------------------------------------- this server

// keepProof notes what works here, right before the update to a version.
func (s *Server) keepProof(ctx context.Context, to string) error {
	if s.Mgr == nil {
		return nil
	}
	now := s.answeringNow(ctx, nil)
	return s.Mgr.KeepProof(engine.Proof{To: to, Configs: now.want, Direct: now.direct})
}

// lastProof is what has to work after the update that brought this version. A
// version from before v1.47 left none: then its last config check, when it is
// fresh, says what answered.
func (s *Server) lastProof() *engine.Proof {
	if p := s.Mgr.LastProof(s.Version); p != nil {
		return p
	}
	p := &engine.Proof{To: s.Version, Direct: true}
	last := s.healthLast()
	if s.clock().Sub(time.Unix(last.At, 0)) > 7*time.Hour {
		return p
	}
	for _, r := range last.Results {
		if r.Status == health.StatusOK && r.Server == "" && r.Via == "" {
			p.Configs = append(p.Configs, proofKey(r.Config))
		}
	}
	return p
}

// Prove finds out whether the version that an update brought does its work
// here. If not, the one before it comes back, with a restart. answers asks this
// panel's own port.
func (s *Server) Prove(stop <-chan struct{}, answers func() error) {
	if selfupdate.Pending() == nil {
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
	p := s.lastProof()
	configs := again{want: p.Configs, direct: p.Direct}
	back := selfupdate.Prove(ctx, selfupdate.Trial{
		Works: func(ctx context.Context, lived time.Duration) (string, bool) {
			if why := s.Mgr.Works(p, answers); why != "" {
				return why, true
			}
			if lived < selfupdate.HealthyAfter {
				return "", true // the configs have the last word
			}
			return configs.missing(ctx, s, nil)
		},
		Undo: func(version string) { coremgr.PutCoresBack(s.Mgr.Xray.BinDir, version) }, Now: s.clock, Wait: s.pause,
	})
	if back && s.Restart != nil {
		s.Restart()
	}
}

// ---------------------------------------------------------------- versions that did not work

const failedSetting = "update_failed" // the last one on every server (JSON, by its id; 0: this one)

type failedUpdate struct {
	Version string `json:"version"`
	Why     string `json:"why"`
	At      int64  `json:"at"`
}

func failedUpdates(st *store.Store) map[int64]failedUpdate {
	m := map[int64]failedUpdate{}
	json.Unmarshal([]byte(st.GetSetting(failedSetting, "")), &m)
	return m
}

// didNotWork notes that a version did not work on a server: no night tries it
// there again. The button does, and the night takes the next version.
func (s *Server) didNotWork(id int64, version, why string) {
	s.roll.fail.Lock()
	defer s.roll.fail.Unlock()
	m := failedUpdates(s.St)
	m[id] = failedUpdate{version, why, s.clock().Unix()}
	b, _ := json.Marshal(m)
	s.St.SetSetting(failedSetting, string(b))
}

// WentBack notes that this server's new version gave way to the one before it.
func (s *Server) WentBack(b *selfupdate.Back) {
	s.didNotWork(0, b.Version, b.Why)
	s.St.Log("update", didNotWorkLine, b.Version, "this server", b.To, b.Why)
}

// ---------------------------------------------------------------- another server

// updateAndProve updates another server and waits until it works again as it
// did before. If it does not, the version before comes back there. The change
// has to come in time; the proof takes as long as it takes. took hears before
// that whether the server has the program (nil: nobody asks).
func (s *Server) updateAndProve(ctx, inTime context.Context, n *store.Node, took func(nodeUpdateResult)) nodeUpdateResult {
	before, has := s.underWay(n)
	res := nodeUpdateResult{ID: n.ID, Name: n.Name, From: before.From}
	if !has || took != nil { // whoever presses its button waits for an answer
		works := s.answeringNow(ctx, n)
		before = sent{Version: s.Version, Configs: works.want, Direct: works.direct}
		if v := s.viewNode(n, nil); v.Status != nil {
			if before.From = v.Status.Version; v.Status.Back != nil {
				before.Back = *v.Status.Back
			}
		}
		s.noteSent(n.ID, &before)
		res = s.updateOne(inTime, n)
		never := res.Error != "" && !res.lost
		if never {
			s.noteSent(n.ID, nil)
		} else {
			res.Error = "" // an answer that got lost: whether it took the version shows now
		}
		if took != nil {
			took(res)
		}
		if never {
			return res
		}
	}
	err := s.waitBack(ctx, n, before.Back)
	if err == nil {
		if err = s.answersAgain(ctx, n, again{want: before.Configs, direct: before.Direct}); err != nil {
			c, cerr := s.hub().client(n)
			if cerr == nil {
				cerr = c.Back(ctx, err.Error())
			}
			if cerr != nil {
				err = fmt.Errorf("%w; and it did not go back: %v", err, cerr)
			} else {
				err = &wentBack{err.Error(), res.From}
			}
		}
	}
	switch {
	case ctx.Err() != nil:
		res.Error, res.open = "this panel stopped before it knew", true
	case err != nil:
		res.Error, res.bad = err.Error(), true
		errors.As(err, &res.back)
		s.didNotWork(n.ID, s.Version, res.Error)
	}
	return res
}

// ---------------------------------------------------------------- servers that were sent a program

const sentSetting = "update_sent" // JSON, by their id: those whose end no line has told yet

// sent is a server as it was right before this panel sent it a version. When
// the panel is cut off, it goes on with that after its start.
type sent struct {
	Version string          `json:"version"`
	From    string          `json:"from"`
	Back    selfupdate.Back `json:"back"`              // what it said about a try before this one
	Configs []string        `json:"configs,omitempty"` // what answered there (again)
	Direct  bool            `json:"direct,omitempty"`
}

func (s *Server) sentTo() map[int64]sent {
	m := map[int64]sent{}
	json.Unmarshal([]byte(s.St.GetSetting(sentSetting, "")), &m)
	maps.DeleteFunc(m, func(_ int64, x sent) bool { return x.Version != s.Version })
	return m
}

// noteSent notes that a server is sent this panel's version now, or (nil) that
// it did not get it, or that everybody was told how it went.
func (s *Server) noteSent(id int64, x *sent) {
	s.roll.fail.Lock()
	defer s.roll.fail.Unlock()
	m := s.sentTo()
	if _, there := m[id]; x == nil && !there {
		return
	}
	if delete(m, id); x != nil {
		m[id] = *x
	}
	b, _ := json.Marshal(m)
	s.St.SetSetting(sentSetting, string(b))
}

// underWay says that a server was sent this panel's version, and took it as far
// as anybody can tell, before the panel was cut off. One that still runs the
// old version and says nothing about the new one never got it.
func (s *Server) underWay(n *store.Node) (before sent, yes bool) {
	if before, yes = s.sentTo()[n.ID]; !yes || !n.Enabled || !n.Paired() {
		return sent{}, false
	}
	v := s.viewNode(n, nil)
	if v.Online && v.Update != nil && (v.Status.Back == nil || v.Status.Back.Version != s.Version || *v.Status.Back == before.Back) {
		return sent{}, false
	}
	return before, true
}

// ---------------------------------------------------------------- servers that cannot take a program

const lateSetting = "update_late" // JSON: their ids

func lateServers(st *store.Store) (ids []int64) {
	json.Unmarshal([]byte(st.GetSetting(lateSetting, "")), &ids)
	return ids
}

// late notes that a server could not take the program, or that it could: the
// one that could not is the last in line the next time.
func (s *Server) late(id int64, could bool) {
	s.roll.fail.Lock()
	defer s.roll.fail.Unlock()
	ids := lateServers(s.St)
	if slices.Contains(ids, id) != could {
		return
	}
	if could {
		ids = slices.DeleteFunc(ids, func(x int64) bool { return x == id })
	} else {
		ids = append(ids, id)
	}
	b, _ := json.Marshal(ids)
	s.St.SetSetting(lateSetting, string(b))
}

// wentBack: the new version did not work on a server, so the one before it is
// back there.
type wentBack struct{ why, to string }

func (e *wentBack) Error() string { return e.why + ", so " + e.to + " is back there" }

// answersAgain gives the configs of an updated server the time to answer again.
func (s *Server) answersAgain(ctx context.Context, n *store.Node, before again) error {
	for until := s.clock().Add(selfupdate.ProveWithin); ; {
		why, sure := before.missing(ctx, s, n)
		if why == "" || ctx.Err() != nil {
			return nil
		}
		if !s.clock().Before(until) {
			if !sure {
				return nil
			}
			return errors.New(why)
		}
		if !s.pause(ctx, 10*time.Second) {
			return nil
		}
	}
}
