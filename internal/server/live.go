package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/pedramrj/dunvex/internal/live"
	"github.com/pedramrj/dunvex/internal/notice"
	"github.com/pedramrj/dunvex/internal/store"
)

// The live stream (GET /api/live, server-sent events) carries what happens
// now: traffic ticks, users online and offline, servers' state, sales,
// alerts, config checks and filter hits. RunLive is the in-process publisher
// that feeds it by watching the engine and the database; a LISTEN/NOTIFY
// listener can publish the same events to LiveHub() instead.
// docs/ANALYTICS.md is the contract: event names, payloads, who gets what.

type liveState struct {
	hub live.Hub

	mu       sync.Mutex
	primed   bool
	lastT    int64            // the engine sample last published
	online   map[int64]bool   // users online at the last pass
	nodes    map[int64]bool   // servers online at the last pass
	orders   map[int64]string // recent orders' status at the last pass
	lastEv   int64            // the newest event published
	healthAt int64            // the config check last published
	owners   map[int64]int64  // user id -> reseller id (for scoping)
	names    map[int64]string // user id -> name
	passes   int              // passes since a stream opened (which checks are due)
	hooked   sync.Once
}

// LiveHub is the live stream's bus, for other publishers.
func (s *Server) LiveHub() *live.Hub { return &s.live.hub }

// hookFilterHits counts the notice pages' filter hits for the series and
// sends them to the live streams (set once).
func (s *Server) hookFilterHits() {
	s.live.hooked.Do(func() {
		notice.SetOnHit(func(kind, host string) {
			s.filterMu.Lock()
			if s.filterHits == nil {
				s.filterHits = map[string]int64{}
			}
			s.filterHits[kind]++
			s.filterMu.Unlock()
			if s.live.hub.Listeners() == 0 {
				return
			}
			s.live.hub.Publish(live.Event{Type: live.FilterHit, Data: map[string]any{"userId": 0, "user": "", "category": kind, "site": host}})
		})
	})
}

// RunLive publishes what changed, once a second, while a stream is open.
func (s *Server) RunLive(stop <-chan struct{}) {
	s.hookFilterHits()
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			if s.live.hub.Listeners() == 0 {
				s.live.mu.Lock()
				s.live.primed, s.live.passes = false, 0 // start afresh, without a burst of old news
				s.live.mu.Unlock()
				continue
			}
			s.livePass(false)
		}
	}
}

// tickOf is the "traffic.tick" payload for an engine sample: the bytes moved
// in the sample (rates times its length), online users, each server (0 is
// this one) and, beyond the agreed fields, devices, each protocol and the
// machine for the panel's own charts.
func (s *Server) tickOf(i int) map[string]any {
	l := s.Mgr.Live()
	if len(l) == 0 {
		return nil
	}
	if i < 0 || i >= len(l) {
		i = len(l) - 1
	}
	smp := l[i]
	secs := int64(5)
	if i > 0 && smp.T > l[i-1].T {
		secs = smp.T - l[i-1].T
	}
	nodes := []map[string]any{{"id": 0, "up": smp.Up * secs, "down": smp.Down * secs, "online": true}}
	if list, err := s.St.Nodes(); err == nil {
		for _, n := range list {
			st := s.hub().snapshot(n.ID)
			nodes = append(nodes, map[string]any{"id": n.ID, "up": st.RateUp * secs, "down": st.RateDown * secs,
				"online": s.nodeOnline(n, st.Status != nil, st.Fails, st.LastOK)})
		}
	}
	inbounds := []map[string]any{}
	if list, err := s.St.Inbounds(); err == nil {
		for _, in := range list {
			if r := s.Mgr.InboundRate(in.ID); r.Up != 0 || r.Down != 0 {
				inbounds = append(inbounds, map[string]any{"id": in.ID, "up": r.Up * secs, "down": r.Down * secs})
			}
		}
	}
	devices := 0
	for _, n := range s.Mgr.DeviceCounts() {
		devices += n
	}
	return map[string]any{"t": smp.T, "up": smp.Up * secs, "down": smp.Down * secs, "online": len(s.Mgr.OnlineUsers(60)), "nodes": nodes,
		"secs": secs, "devices": devices, "inbounds": inbounds, "system": s.Sys.Get()}
}

// resellerTick is a reseller's own "traffic.tick": their users only.
func (s *Server) resellerTick(tick map[string]any, a *store.Admin) map[string]any {
	secs, _ := tick["secs"].(int64)
	if secs <= 0 {
		secs = 5
	}
	users, _ := s.scopedUsers(a)
	on := s.Mgr.OnlineUsers(60)
	var up, down int64
	online := 0
	for _, u := range users {
		r := s.Mgr.UserRate(u.ID)
		up, down = up+r.Up*secs, down+r.Down*secs
		if on[u.ID] {
			online++
		}
	}
	return map[string]any{"t": tick["t"], "up": up, "down": down, "online": online}
}

func (s *Server) nodeOnline(n *store.Node, hasStatus bool, fails int, lastOK int64) bool {
	return n.Enabled && hasStatus && fails < nodeOffline && time.Now().Unix()-lastOK < 60
}

// alertLevel sorts a panel event into info, warn or error.
func alertLevel(kind, msg string) string {
	m := strings.ToLower(msg)
	switch {
	case kind == "core", strings.Contains(m, "could not"), strings.Contains(m, "has expired"), strings.Contains(m, "panic"):
		return "error"
	case strings.Contains(m, "failed"), strings.Contains(m, "not reachable"), strings.Contains(m, "expires in"), strings.Contains(m, "paused"),
		strings.Contains(m, "busy"), strings.Contains(m, "points elsewhere"), strings.Contains(m, "no dns record"):
		return "warn"
	}
	return "info"
}

// livePass compares the world with the last pass and publishes the changes.
// Traffic and users are checked on every pass, the slower things on some
// passes (counted, not by the clock); every runs them all (tests).
func (s *Server) livePass(every bool) {
	ls := &s.live
	ls.mu.Lock()
	defer ls.mu.Unlock()
	pub := func(e live.Event) {
		if ls.primed {
			ls.hub.Publish(e)
		}
	}
	now := time.Now().Unix()
	ls.passes++
	due := func(n, r int) bool { return every || !ls.primed || ls.passes%n == r }

	// who owns which user, refreshed every few seconds (names for the events)
	if ls.owners == nil || due(6, 0) {
		ls.owners, ls.names = map[int64]int64{}, map[int64]string{}
		if users, err := s.St.Users(); err == nil {
			for _, u := range users {
				ls.owners[u.ID], ls.names[u.ID] = u.OwnerID, u.Name
			}
		}
	}

	// traffic: each new engine sample
	if l := s.Mgr.Live(); len(l) > 0 && l[len(l)-1].T != ls.lastT {
		ls.lastT = l[len(l)-1].T
		if t := s.tickOf(-1); t != nil {
			ls.hub.Publish(live.Event{Type: live.Traffic, At: ls.lastT, Data: t})
		}
	}

	// users online and offline
	on := s.Mgr.OnlineUsers(60)
	for id := range on {
		if !ls.online[id] {
			node := int64(0)
			if name := ls.names[id]; name != "" {
				if d := s.Mgr.Devices(name); len(d) > 0 && len(d[0].Via) > 0 {
					node = d[0].Via[0]
				}
			}
			pub(live.Event{Type: live.UserOnline, For: ls.owners[id], Data: map[string]any{"id": id, "name": ls.names[id], "node": node}})
		}
	}
	for id := range ls.online {
		if !on[id] {
			pub(live.Event{Type: live.UserOff, For: ls.owners[id], Data: map[string]any{"id": id, "name": ls.names[id]}})
		}
	}
	ls.online = on

	// servers and relays
	if due(3, 0) {
		if list, err := s.St.Nodes(); err == nil {
			seen := map[int64]bool{}
			for _, n := range list {
				st := s.hub().snapshot(n.ID)
				up := s.nodeOnline(n, st.Status != nil, st.Fails, st.LastOK)
				if old, ok := ls.nodes[n.ID]; !ok || old != up {
					version := ""
					if st.Status != nil {
						version = st.Status.Version
					}
					pub(live.Event{Type: live.NodeState, Data: map[string]any{"id": n.ID, "name": n.Name, "online": up, "lastSeen": max(n.LastSeen, st.LastOK),
						"version": version, "role": n.Role, "error": st.Error}})
				}
				seen[n.ID] = up
			}
			ls.nodes = seen
		}
	}

	// sales: orders created or changed in the last ten minutes
	if due(3, 1) {
		if list, err := s.an().OrdersSince(now - 600); err == nil {
			seen := map[int64]string{}
			for _, o := range list {
				if old, ok := ls.orders[o.ID]; !ok || old != o.Status {
					pub(live.Event{Type: live.Sale, For: o.AdminID, Data: map[string]any{"orderId": o.ID, "code": o.Code, "kind": o.Kind, "plan": o.PlanName,
						"amount": o.Amount, "method": o.Method, "status": o.Status}})
				}
				seen[o.ID] = o.Status
			}
			ls.orders = seen
		}
	}

	// alerts: every new panel event
	if due(2, 0) {
		evs := s.St.Events(30)
		top := ls.lastEv
		for i := len(evs) - 1; i >= 0; i-- {
			e := evs[i]
			if e.ID > ls.lastEv {
				pub(live.Event{Type: live.Alert, At: e.At, Data: map[string]any{"kind": e.Kind, "level": alertLevel(e.Kind, e.Message), "message": e.Message, "id": e.ID}})
			}
			top = max(top, e.ID)
		}
		ls.lastEv = top
	}

	// config checks: each result of a check that finished since the last pass
	if due(5, 0) {
		if h := s.healthLast(); h.At != ls.healthAt {
			if ls.healthAt != 0 {
				for _, r := range h.Results {
					if r.Status == "skip" {
						continue
					}
					pub(live.Event{Type: live.Health, At: h.At, Data: map[string]any{"id": r.InboundID, "name": r.Name, "ok": r.Status == "ok",
						"latencyMs": r.MS, "server": r.Server, "via": r.Via}})
				}
			}
			ls.healthAt = h.At
		}
	}
	ls.primed = true
}

// liveStream serves the live events as server-sent events until the client
// goes: "hello" first, then whatever happens (nothing from before); a comment
// every 15 seconds keeps proxies from closing a quiet stream. Owners and
// admins get every event; a reseller gets their own users' traffic, their
// users coming and going, and their own top-ups.
func (s *Server) liveStream(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		fail(w, 500, "streaming is not supported here")
		return
	}
	a := adminOf(r)
	reseller := a.Role == store.RoleReseller
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache, no-transform")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	ch, done := s.live.hub.Subscribe(64)
	defer done()
	seq := 0
	write := func(e live.Event) bool {
		if e.At == 0 {
			e.At = time.Now().Unix()
		}
		b, err := json.Marshal(e.Data)
		if err != nil {
			return true
		}
		seq++
		if _, err := fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", seq, e.Type, b); err != nil {
			return false
		}
		fl.Flush()
		return true
	}
	fmt.Fprint(w, "retry: 3000\n\n")
	write(live.Event{Type: live.Hello, Data: map[string]any{"version": s.Version, "now": time.Now().Unix()}})
	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.Ending:
			return
		case e := <-ch:
			if reseller {
				switch {
				case e.Type == live.Traffic:
					if t, ok := e.Data.(map[string]any); ok {
						e.Data = s.resellerTick(t, a)
					}
				case e.For != a.ID || (e.Type != live.UserOnline && e.Type != live.UserOff && e.Type != live.Sale):
					continue
				}
			}
			if !write(e) {
				return
			}
		case <-ping.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			fl.Flush()
		}
	}
}
