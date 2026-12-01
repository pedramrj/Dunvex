package live

import "testing"

// A new subscriber gets the latest traffic tick first; a subscriber that does
// not read loses events instead of holding the others up; a finished
// subscription gets nothing more.
func TestHub(t *testing.T) {
	var h Hub
	h.Publish(Event{Type: Traffic, Data: 1})
	h.Publish(Event{Type: Traffic, Data: 2})
	h.Publish(Event{Type: Alert, Data: "before"})
	a, endA := h.Subscribe(8)
	if e := <-a; e.Type != Traffic || e.Data != 2 || e.At == 0 {
		t.Fatalf("replay = %+v", e)
	}
	slow, endSlow := h.Subscribe(8)
	<-slow // the replayed tick
	for i := 0; i < 50; i++ {
		h.Publish(Event{Type: Alert, Data: i})
	}
	if n := len(a); n != 8 {
		t.Fatalf("buffered %d, want 8 (the rest dropped)", n)
	}
	if h.Listeners() != 2 {
		t.Fatalf("listeners = %d", h.Listeners())
	}
	endA()
	endA()
	endSlow()
	if h.Listeners() != 0 {
		t.Fatalf("listeners after ending = %d", h.Listeners())
	}
}
