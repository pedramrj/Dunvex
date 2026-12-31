package server

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/coretest"
	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/health"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/routing"
	"github.com/pedramrj/dunvex/internal/selfupdate"
	"github.com/pedramrj/dunvex/internal/store"
)

const always = 1 << 20

// configs gives a panel one protocol on each of these servers (0: its own),
// and a check of them that the test decides: a config does not answer as often
// as its number says (that of -id is the way to it over a relay with a shift of
// one port). offline takes the test pages themselves away.
func (n *night) configs(t *testing.T, on ...int64) (ids []int64, silent map[int64]*atomic.Int32, offline *atomic.Bool) {
	t.Helper()
	engine.EnsureHealthKey(n.St)
	n.St.SetSetting("host", "127.0.0.1")
	silent, offline = map[int64]*atomic.Int32{}, &atomic.Bool{}
	ports := map[int]*atomic.Int32{}
	for _, node := range on {
		l, err := net.Listen("tcp", "127.0.0.1:0") // something answers on the port itself
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		p := protocol.Get("vless-reality-vision")
		in := &store.Inbound{Preset: p.ID, Port: l.Addr().(*net.TCPAddr).Port, NodeID: node, Enabled: true, Params: protocol.Defaults(p, nil, "")}
		if err := n.St.CreateInbound(in); err != nil {
			t.Fatal(err)
		}
		silent[in.ID], silent[-in.ID] = &atomic.Int32{}, &atomic.Int32{}
		ports[in.Port], ports[in.Port+1] = silent[in.ID], silent[-in.ID]
		ids = append(ids, in.ID)
	}
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if offline.Load() {
			w.WriteHeader(502)
			return
		}
		w.WriteHeader(204)
	}))
	t.Cleanup(page.Close)
	exited := make(chan struct{})
	close(exited)
	n.HealthRunner = &health.Runner{Probes: []string{page.URL + "/generate_204"}, Timeout: 5 * time.Second,
		Start: func(ctx context.Context, kind string, cfg []byte) (func(), func() string, <-chan struct{}, error) {
			var c struct {
				Inbounds []struct {
					Port int `json:"port"`
				} `json:"inbounds"`
			}
			json.Unmarshal(cfg, &c)
			l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(c.Inbounds[0].Port))
			if err != nil {
				return nil, nil, nil, err
			}
			broken := false
			for port, left := range ports {
				if strings.Contains(string(cfg), `"port":`+strconv.Itoa(port)) {
					broken = left.Add(-1) >= 0
				}
			}
			go socksTo(l, page.Listener.Addr().String(), func() bool { return broken })
			return func() { l.Close() }, func() string { return "" }, exited, nil
		}}
	return ids, silent, offline
}

// The panel's new version has to do again what the one before it did here.
func TestThePanelProvesItself(t *testing.T) {
	type panel struct {
		*night
		second  *atomic.Int32 // the second config
		offline *atomic.Bool
		port    error
		slow    bool // it answers on its port only after six minutes
	}
	for name, c := range map[string]struct {
		before func(*panel) // while the version before it runs
		after  func(*panel)
		why    string // "": it is kept
	}{
		"everything works":                {nil, nil, ""},
		"a config does not answer":        {nil, func(p *panel) { p.second.Store(always) }, "no answer any more"},
		"a config needs a few looks":      {nil, func(p *panel) { p.second.Store(5) }, ""},
		"it fails once, at the very end":  {nil, func(p *panel) { p.slow = true; p.second.Store(1) }, ""},
		"it fails twice, at the very end": {nil, func(p *panel) { p.slow = true; p.second.Store(2) }, "no answer any more"},
		"it did not answer before either": {func(p *panel) { p.second.Store(always) }, nil, ""},
		"the server has no internet now":  {nil, func(p *panel) { p.offline.Store(true) }, ""},
		"its port does not answer":        {nil, func(p *panel) { p.port = errors.New("connection refused") }, "connection refused"},
		"a core does not run any more": {func(p *panel) {
			coretest.Put(t, filepath.Join(p.Home, "bin"), "xray", "26.11.9", "")
			p.Mgr.Apply()
		}, func(p *panel) {
			p.Mgr.Xray.Stop()
			coretest.Put(t, filepath.Join(p.Home, "bin"), "xray", "26.11.9", coretest.Dies)
			p.Mgr.Apply()
		}, "xray"},
	} {
		t.Run(name, func(t *testing.T) {
			p := &panel{night: newNight(t)}
			ids, silent, offline := p.configs(t, 0, 0)
			p.second, p.offline = silent[ids[1]], offline
			t.Cleanup(func() { p.Mgr.Xray.Stop() })
			if c.before != nil {
				c.before(p)
			}
			p.out(t, "v1.48.0", "")
			p.until(4, 0)
			if p.restarts.Swap(0) != 1 {
				t.Fatal("it was not updated: ", p.said("update"))
			}
			p.Version = "v1.48.0"
			if c.after != nil {
				c.after(p)
			}
			began := p.at.now()
			p.Prove(make(chan struct{}), func() error {
				if p.slow && p.at.now().Sub(began) < selfupdate.ProveWithin {
					return errors.New("not yet")
				}
				return p.port
			})
			b := selfupdate.RolledBack()
			switch {
			case selfupdate.Pending() != nil:
				t.Error("nothing was decided")
			case c.why == "" && (b != nil || p.restarts.Load() != 0 || coretest.Version(p.exe) != "v1.48.0"):
				t.Errorf("it went back: %+v", b)
			case c.why != "" && (b == nil || !strings.Contains(b.Why, c.why) || p.restarts.Load() != 1 || coretest.Version(p.exe) != "v1.47.0"):
				t.Errorf("went back: %+v, %d restarts, in place is %s", b, p.restarts.Load(), coretest.Version(p.exe))
			}
			if took := p.at.now().Sub(began); took < selfupdate.HealthyAfter || took > 8*time.Minute {
				t.Errorf("it took %s", took)
			}
		})
	}
}

// What stops to answer on a way over somebody else says nothing about the
// version of a server: a CDN, a resolver, an entry network, WARP. A relay is to
// blame for a way over it only while the same config answers without it.
func TestAWayOverSomebodyElse(t *testing.T) {
	n, all := servers(t)
	ctx, on := context.Background(), all["Frankfurt"].Node
	ids, silent, _ := n.configs(t, 0, on.ID)
	tehran := all["Tehran"].Node
	tehran.RelayTarget, tehran.RelayShift = on.ID, 1
	if err := n.St.UpdateNode(tehran); err != nil {
		t.Fatal(err)
	}
	is := func(what string, at *store.Node, ok, not int) {
		t.Helper()
		a, b := n.answering(ctx, at, nil)
		if len(a) != ok || len(b) != not {
			t.Errorf("%s: %v answer, %v do not; want %d and %d", what, a, b, ok, not)
		}
	}
	is("the way over the relay", tehran, 1, 0)
	silent[-ids[1]].Store(always)
	is("only the relay passes nothing on", tehran, 0, 1)
	silent[ids[1]].Store(always)
	is("its server does not answer either", tehran, 0, 0)
	is("the server itself", on, 0, 1)
	is("this server", nil, 1, 0)

	routing.SaveChoices(n.St, map[int64]routing.Choice{0: {Warp: routing.WarpAll}, on.ID: {Warp: routing.WarpAll}})
	silent[ids[0]].Store(always)
	is("through WARP", nil, 0, 0)
	is("through WARP, another server", on, 0, 0)

	plain := &store.Inbound{ID: 1}
	for _, c := range []struct {
		name string
		it   profileItem
		want bool
	}{
		{"its own way", profileItem{p: protocol.Get("vless-reality-vision"), in: plain}, true},
		{"a CDN", profileItem{p: protocol.Get("vless-reality-vision"), in: plain, via: "cdn"}, false},
		{"an entry network", profileItem{p: protocol.Get("vless-reality-vision"), in: plain, via: entryVia + "x"}, false},
		{"a relay", profileItem{p: protocol.Get("vless-reality-vision"), in: plain, via: "relay", relay: 7}, false},
		{"a resolver", profileItem{p: protocol.Get("dnstt"), in: plain}, false},
	} {
		if got := ownWay(c.it, nil); got != c.want {
			t.Errorf("%s counts: %v", c.name, got)
		}
	}
	relay := &store.Node{ID: 7, Role: store.RoleRelay}
	over := profileItem{p: protocol.Get("vless-reality-vision"), in: plain, via: "relay", relay: 7}
	if !ownWay(over, relay) {
		t.Error("a relay does not answer for the way over itself")
	}
	if relay.RelayMode = store.RelayBridge; ownWay(over, relay) {
		t.Error("a Bridge leads over somebody else")
	}

	// what the check of an older panel said about a CDN
	b, _ := json.Marshal(healthReport{At: n.at.now().Unix(), Results: []health.Result{
		{Config: health.Config{InboundID: 1, Name: "x"}, Status: health.StatusOK}, {Config: health.Config{InboundID: 2, Name: "y", Via: "cdn"}, Status: health.StatusOK}}})
	n.St.SetSetting(healthLastSetting, string(b))
	if got := n.lastProof().Configs; len(got) != 1 || got[0] != "1|" {
		t.Errorf("an older panel's check: %v", got)
	}
}

// A panel from before v1.47 left nothing for its next version to prove. Its
// last config check says which configs answered, when it is fresh.
func TestProofOfAnOlderPanel(t *testing.T) {
	n := newNight(t)
	ids, silent, _ := n.configs(t, 0)
	n.Version = "v1.48.0"
	goesBack := func(checked time.Time) bool {
		b, _ := json.Marshal(healthReport{At: checked.Unix(), Results: []health.Result{{Config: health.Config{InboundID: ids[0], Name: "x"}, Status: health.StatusOK}}})
		n.St.SetSetting(healthLastSetting, string(b))
		selfupdate.Prepare(n.exe, "v1.46.2", "v1.48.0")
		silent[ids[0]].Store(always)
		n.Prove(make(chan struct{}), func() error { return nil })
		return selfupdate.RolledBack() != nil
	}
	if !goesBack(n.at.now().Add(-time.Hour)) {
		t.Error("a config that answered an hour ago does not answer any more, and the version was kept")
	}
	if goesBack(n.at.now().Add(-48 * time.Hour)) {
		t.Error("what answered two days ago says nothing about the update")
	}
}

// A version that did not work here is not tried again by night, but it is by
// the button; and the next version is by night too.
func TestAFailedVersionWaitsForTheButton(t *testing.T) {
	n := newNight(t)
	n.out(t, "v1.48.0", "")
	n.WentBack(&selfupdate.Back{Version: "v1.48.0", To: "v1.47.0", Why: "xray does not run"})
	if s := n.said("update"); s != "Dunvex v1.48.0 did not work on this server, so v1.47.0 is back: xray does not run\n" {
		t.Errorf("said: %s", s)
	}
	n.until(5, 0)
	if n.restarts.Load() != 0 {
		t.Error("the night tried it again")
	}
	if res, err := n.rollOut(context.Background(), "boss"); err != nil || res.Version != "v1.48.0" {
		t.Errorf("the button: %+v %v", res, err)
	}
	selfupdate.Revert("again", func(string) {})
	n.out(t, "v1.48.1", "")
	n.until(4, 0)
	if n.restarts.Load() != 1 || coretest.Version(n.exe) != "v1.48.1" {
		t.Errorf("the next version: %d restarts, in place is %s", n.restarts.Load(), coretest.Version(n.exe))
	}
}

// While this panel's own new version is on trial, no button changes anything:
// not here and not on another server. The night waits until that is decided.
func TestNothingChangesWhileOnTrial(t *testing.T) {
	n, all := servers(t)
	selfupdate.Prepare(n.exe, "v1.47.0", "v1.48.0")
	press := func(h handler, id int64) (int, string) {
		r, w := httptest.NewRequest("POST", "/", nil), httptest.NewRecorder()
		r.SetPathValue("id", strconv.FormatInt(id, 10))
		h(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, &store.Admin{Username: "boss"})))
		return w.Code, w.Body.String()
	}
	for name, h := range map[string]handler{"everything": n.updateEverything, "the others": n.updateAllNodes, "one": n.updateNodeVersion} {
		if code, body := press(h, all["Frankfurt"].ID); code != 409 || !strings.Contains(body, "on trial") {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}
	if len(n.asked) != 0 {
		t.Errorf("sent to %v", n.asked)
	}
	wait, decided := n.roll.wait, false
	n.roll.wait = func(ctx context.Context, d time.Duration) bool {
		if n.at.now().Hour() == 4 && n.at.now().Minute() >= 5 && !decided {
			if decided = true; len(n.asked) != 0 {
				t.Errorf("before it had proved itself: sent to %v", n.asked)
			}
			selfupdate.MarkGood()
		}
		return wait(ctx, d)
	}
	n.until(4, 0)
	if !decided || len(n.updated) != 4 {
		t.Errorf("after that: updated %v, and it said %s", n.updated, n.said("update"))
	}
}

// Another server has to do again what it did before as well. This panel tests
// its configs, and sends it back when they do not answer any more. Nobody else
// gets the version that night.
func TestAServerIsSentBack(t *testing.T) {
	n, all := servers(t)
	ids, silent, _ := n.configs(t, all["Frankfurt"].ID, all["Helsinki"].ID)
	all["Frankfurt"].spoils = silent[ids[0]]
	n.until(4, 0)
	if v := all["Frankfurt"].runs(); v != "v1.47.0" || !strings.Contains(all["Frankfurt"].sent, "no answer any more") {
		t.Errorf("Frankfurt runs %s (%s)", v, all["Frankfurt"].sent)
	}
	if got := strings.Join(n.updated, " "); got != "Frankfurt" {
		t.Errorf("updated: %s", got)
	}
	if s := n.said("update"); !strings.Contains(s, "Dunvex v1.48.0 did not work on Frankfurt, so v1.47.0 is back: no answer any more from ") {
		t.Errorf("said: %s", s)
	}
	// the next night does not try it there again, and the others get it
	n.updated = nil
	n.until(3, 0)
	n.until(4, 0)
	if got := strings.Join(n.updated, " "); got != "Helsinki Tehran Shiraz" {
		t.Errorf("the next night: %s", got)
	}
	// the button does
	n.updated, all["Frankfurt"].spoils = nil, nil
	if n.updateBehind(context.Background(), "boss"); strings.Join(n.updated, " ") != "Frankfurt" {
		t.Errorf("the button: %v", n.updated)
	}
}

// A server that finds out for itself that its new version does not work there
// goes back alone and says why. While it still looks, nobody else is updated.
func TestAServerGoesBackByItself(t *testing.T) {
	n, all := servers(t)
	all["Frankfurt"].proves = 30
	n.until(4, 0)
	if len(n.updated) != 4 || all["Frankfurt"].early {
		t.Errorf("updated %v; before the first one had proved itself: %v", n.updated, all["Frankfurt"].early)
	}

	n, all = servers(t)
	all["Frankfurt"].proves, all["Frankfurt"].fails = 30, "sing-box does not run"
	n.until(4, 0)
	if s := n.said("update"); !strings.Contains(s, "Dunvex v1.48.0 did not work on Frankfurt, so v1.47.0 is back: sing-box does not run; so it was not sent to ") || len(n.updated) != 1 {
		t.Errorf("updated %v; said: %s", n.updated, s)
	}
}
