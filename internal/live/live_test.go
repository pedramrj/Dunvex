package live

import "testing"

// Events reach every subscriber; a subscriber that does not read loses events
// instead of holding the others up; nothing published before a stream opened
// reaches it; a finished subscription gets nothing more.
func TestHub(t *testing.T) {
	var h Hub
	h.Publish(Event{Type: Traffic, Data: 1})
	a, endA := h.Subscribe(8)
	if len(a) != 0 {
		t.Fatal("an event from before the stream opened was replayed")
	}
	slow, endSlow := h.Subscribe(8)
	h.Publish(Event{Type: Alert, Data: "x"})
	if e := <-a; e.Type != Alert || e.At == 0 {
		t.Fatalf("got %+v", e)
	}
	<-slow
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
