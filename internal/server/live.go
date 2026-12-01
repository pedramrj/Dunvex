package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/pedramrj/dunvex/internal/live"
	"github.com/pedramrj/dunvex/internal/store"
)

// The live stream (GET /live under the panel's API, as server-sent events):
// traffic ticks, users online and offline, servers' state, sales and alerts,
// for the live charts. RunLive is the in-process publisher that feeds it by
// watching the engine and the database; a database notifier (LISTEN/NOTIFY)
// can publish the same events to the hub instead. docs/ANALYTICS.md has the
// events and their payloads.

type liveState struct {
	hub live.Hub

	mu     sync.Mutex
	primed bool
	lastT  int64                 // the engine sample last published
	online map[int64]bool        // users online at the last pass
	nodes  map[int64]nodeLiveRow // servers' state at the last pass
	orders map[int64]string      // recent orders' status at the last pass
	lastEv int64                 // the newest event published
	passes int
}

type nodeLiveRow struct {
	online bool
	err    string
}

// LiveHub is the live stream's bus, for other publishers.
func (s *Server) LiveHub() *live.Hub { return &s.live.hub }

// RunLive publishes what changed, once a second, while a stream is open.
func (s *Server) RunLive(stop <-chan struct{}) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			if s.live.hub.Listeners() == 0 {
				s.live.mu.Lock()
				s.live.primed = false // start afresh, without a burst of old news
				s.live.mu.Unlock()
				continue
			}
			s.livePass()
		}
	}
}

// trafficTick is the "traffic" event's payload: the rates right now.
func (s *Server) trafficTick() map[string]any {
	var up, down, t int64
	if l := s.Mgr.Live(); len(l) > 0 {
		up, down, t = l[len(l)-1].Up, l[len(l)-1].Down, l[len(l)-1].T
	}
	inbounds := map[string]any{}
	if list, err := s.St.Inbounds(); err == nil {
		for _, in := range list {
			if r := s.Mgr.InboundRate(in.ID); r.Up != 0 || r.Down != 0 {
				inbounds[strconv.FormatInt(in.ID, 10)] = map[string]int64{"up": r.Up, "down": r.Down}
			}
		}
	}
	nodes := map[string]any{}
	if list, err := s.St.Nodes(); err == nil {
		for _, n := range list {
			l := s.hub().snapshot(n.ID)
			nodes[strconv.FormatInt(n.ID, 10)] = map[string]any{"up": l.RateUp, "down": l.RateDown, "online": s.nodeOnline(n, l.Status != nil, l.Fails, l.LastOK)}
		}
	}
	devices := 0
	for _, n := range s.Mgr.DeviceCounts() {
		devices += n
	}
	return map[string]any{"t": t, "up": up, "down": down, "online": len(s.Mgr.OnlineUsers(60)), "devices": devices,
		"inbounds": inbounds, "nodes": nodes, "system": s.Sys.Get()}
}

func (s *Server) nodeOnline(n *store.Node, hasStatus bool, fails int, lastOK int64) bool {
	return n.Enabled && hasStatus && fails < nodeOffline && time.Now().Unix()-lastOK < 60
}

// livePass compares the world with the last pass and publishes the changes.
func (s *Server) livePass() {
	ls := &s.live
	ls.mu.Lock()
	defer ls.mu.Unlock()
	pub := func(typ string, data any) {
		if ls.primed {
			ls.hub.Publish(live.Event{Type: typ, Data: data})
		}
	}
	ls.passes++
	now := time.Now().Unix()

	// traffic: each new engine sample
	if l := s.Mgr.Live(); len(l) > 0 && l[len(l)-1].T != ls.lastT {
		ls.lastT = l[len(l)-1].T
		ls.hub.Publish(live.Event{Type: live.Traffic, Data: s.trafficTick()})
	}

	// users online and offline
	on := s.Mgr.OnlineUsers(60)
	name := func(id int64) string {
		if u, err := s.St.UserByID(id); err == nil {
			return u.Name
		}
		return ""
	}
	for id := range on {
		if !ls.online[id] {
			pub(live.UserOnline, map[string]any{"id": id, "name": name(id)})
		}
	}
	for id := range ls.online {
		if !on[id] {
			pub(live.UserOff, map[string]any{"id": id, "name": name(id)})
		}
	}
	ls.online = on

	// servers and relays, every few seconds
	if ls.passes%3 == 0 || !ls.primed {
		if list, err := s.St.Nodes(); err == nil {
			seen := map[int64]nodeLiveRow{}
			for _, n := range list {
				l := s.hub().snapshot(n.ID)
				row := nodeLiveRow{s.nodeOnline(n, l.Status != nil, l.Fails, l.LastOK), l.Error}
				if old, ok := ls.nodes[n.ID]; !ok || old != row {
					pub(live.NodeState, map[string]any{"id": n.ID, "name": n.Name, "role": n.Role, "online": row.online, "error": row.err})
				}
				seen[n.ID] = row
			}
			ls.nodes = seen
		}
	}

	// sales: orders created or changed in the last ten minutes
	if ls.passes%3 == 1 || !ls.primed {
		if list, err := s.an().OrdersSince(now - 600); err == nil {
			seen := map[int64]string{}
			for _, o := range list {
				if old, ok := ls.orders[o.ID]; !ok || old != o.Status {
					pub(live.Sale, map[string]any{"id": o.ID, "code": o.Code, "kind": o.Kind, "plan": o.PlanName, "amount": o.Amount,
						"method": o.Method, "status": o.Status, "createdAt": o.CreatedAt, "paidAt": o.PaidAt})
				}
				seen[o.ID] = o.Status
			}
			ls.orders = seen
		}
	}

	// alerts: every new panel event
	if ls.passes%2 == 0 || !ls.primed {
		evs := s.St.Events(30)
		top := ls.lastEv
		for i := len(evs) - 1; i >= 0; i-- {
			e := evs[i]
			if e.ID > ls.lastEv {
				pub(live.Alert, map[string]any{"id": e.ID, "kind": e.Kind, "message": e.Message, "at": e.At})
			}
			top = max(top, e.ID)
		}
		ls.lastEv = top
	}
	ls.primed = true
}

// liveStream serves the live events as server-sent events until the client
// goes: "hello" first, then a traffic tick, then whatever happens; a comment
// every 15 seconds keeps proxies from closing a quiet stream.
func (s *Server) liveStream(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		fail(w, 500, "streaming is not supported here")
		return
	}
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
		b, err := json.Marshal(e)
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
	write(live.Event{Type: live.Hello, Data: map[string]any{"version": s.Version, "events": []string{live.Traffic, live.UserOnline, live.UserOff, live.NodeState, live.Sale, live.Alert}}})
	write(live.Event{Type: live.Traffic, Data: s.trafficTick()})
	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case e := <-ch:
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
