// Package live is the panel's live event bus: whatever happens (traffic
// ticks, users going online or offline, a server's state, a sale, an alert) is
// published once and reaches every open live stream (GET /api/live, as
// server-sent events). Today an in-process publisher in the server feeds it;
// a database notifier (PostgreSQL LISTEN/NOTIFY) can publish the same events
// instead. docs/ANALYTICS.md lists the events and their payloads.
package live

import (
	"sync"
	"time"
)

// Event names (docs/ANALYTICS.md has each payload).
const (
	Hello      = "hello"       // sent first on every stream
	Traffic    = "traffic"     // a traffic tick: rates now, online, devices, the machine
	UserOnline = "user.online" // a user started moving traffic
	UserOff    = "user.offline"
	NodeState  = "node.state" // a server or relay came online, went offline or changed its error
	Sale       = "sale"       // an order was created or changed status
	Alert      = "alert"      // a new panel event (sign-ins, cores, limits, certificates…)
)

// Event is one thing that happened. Data is JSON-encoded as it is.
type Event struct {
	Type string `json:"type"`
	At   int64  `json:"at"`
	Data any    `json:"data"`
}

// Hub fans events out to subscribers. Its zero value is ready.
type Hub struct {
	mu   sync.Mutex
	subs map[chan Event]struct{}
	last map[string]Event // the latest event of each sticky type, replayed to new subscribers
}

// sticky types are replayed to a new subscriber so its charts start full.
var sticky = map[string]bool{Traffic: true}

// Publish sends e to every subscriber; one that is behind loses the event
// rather than holding the others up.
func (h *Hub) Publish(e Event) {
	if e.At == 0 {
		e.At = time.Now().Unix()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if sticky[e.Type] {
		if h.last == nil {
			h.last = map[string]Event{}
		}
		h.last[e.Type] = e
	}
	for c := range h.subs {
		select {
		case c <- e:
		default:
		}
	}
}

// Subscribe returns a channel of events (the latest sticky ones first) and a
// function that ends the subscription.
func (h *Hub) Subscribe(buf int) (<-chan Event, func()) {
	c := make(chan Event, max(buf, 8))
	h.mu.Lock()
	if h.subs == nil {
		h.subs = map[chan Event]struct{}{}
	}
	h.subs[c] = struct{}{}
	for _, e := range h.last {
		select {
		case c <- e:
		default:
		}
	}
	h.mu.Unlock()
	var once sync.Once
	return c, func() {
		once.Do(func() {
			h.mu.Lock()
			delete(h.subs, c)
			h.mu.Unlock()
		})
	}
}

// Listeners is how many streams are open (the publisher idles at zero).
func (h *Hub) Listeners() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs)
}
