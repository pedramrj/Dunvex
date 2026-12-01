// Package live is the panel's live event bus: whatever happens (traffic
// ticks, users going online or offline, a server's state, a sale, an alert, a
// config check, a filter hit) is published once and reaches every open live
// stream (GET /api/live, as server-sent events). Today an in-process publisher
// in the server feeds it; a database notifier (PostgreSQL LISTEN/NOTIFY) can
// publish the same events instead. docs/ANALYTICS.md lists the events, their
// payloads and who gets each.
package live

import (
	"sync"
	"time"
)

// Event names (docs/ANALYTICS.md has each payload).
const (
	Hello      = "hello"        // sent first on every stream
	Traffic    = "traffic.tick" // bytes moved since the last tick (about every 5 s), online users, servers
	UserOnline = "user.online"  // a user started moving traffic
	UserOff    = "user.offline" // a user stopped
	NodeState  = "node.state"   // a server or relay came online or went offline
	Sale       = "sale"         // an order was created or changed status
	Alert      = "alert"        // a new panel event (sign-ins, cores, limits, certificates…)
	Health     = "health"       // a config check's result
	FilterHit  = "filter.hit"   // a user's request was blocked or warned about
)

// Event is one thing that happened. Data is JSON-encoded as it is.
type Event struct {
	Type string `json:"type"`
	At   int64  `json:"at"`
	Data any    `json:"data"`
	// For is the reseller (admin id) who may see this event besides the owner
	// and the admins (their user, their top-up); 0: owner and admins only.
	For int64 `json:"-"`
}

// Hub fans events out to subscribers. Its zero value is ready. Events are live
// only: nothing is kept for a stream that opens later.
type Hub struct {
	mu     sync.Mutex
	subs   map[chan Event]struct{}
	remote func(Event)
}

// SetRemote also hands every published event to a transport (PostgreSQL
// NOTIFY, see internal/pgbus) that brings it to the other panel processes;
// they Deliver it to their streams. This process's streams get it directly
// either way. nil: this process only.
func (h *Hub) SetRemote(remote func(Event)) {
	h.mu.Lock()
	h.remote = remote
	h.mu.Unlock()
}

// Publish sends e to every subscriber, and to the other processes through the
// remote transport when one is set; a subscriber that is behind loses the
// event rather than holding the others up.
func (h *Hub) Publish(e Event) {
	if e.At == 0 {
		e.At = time.Now().Unix()
	}
	h.Deliver(e)
	h.mu.Lock()
	remote := h.remote
	h.mu.Unlock()
	if remote != nil {
		remote(e)
	}
}

// Deliver sends e to this process's subscribers.
func (h *Hub) Deliver(e Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.subs {
		select {
		case c <- e:
		default:
		}
	}
}

// Subscribe returns a channel of events and a function that ends the
// subscription.
func (h *Hub) Subscribe(buf int) (<-chan Event, func()) {
	c := make(chan Event, max(buf, 8))
	h.mu.Lock()
	if h.subs == nil {
		h.subs = map[chan Event]struct{}{}
	}
	h.subs[c] = struct{}{}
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
