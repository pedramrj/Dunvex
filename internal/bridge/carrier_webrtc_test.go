package bridge

import (
	"sync"
	"testing"
	"time"
)

// memSignaler is an in-process Signaler for tests: a crossed pair stands in for
// the Bale meeting, carrying the SDP offer and answer between two carriers on
// one host. It is the "local WebRTC stand-in" the transport is tested against.
type memSignaler struct {
	offerer bool
	out     chan []byte
	in      chan []byte
	once    sync.Once
	closed  chan struct{}
}

func newMemSignalerPair() (offer, answer *memSignaler) {
	a, b := make(chan []byte, 4), make(chan []byte, 4)
	offer = &memSignaler{offerer: true, out: a, in: b, closed: make(chan struct{})}
	answer = &memSignaler{offerer: false, out: b, in: a, closed: make(chan struct{})}
	return
}

func (m *memSignaler) Offerer() bool           { return m.offerer }
func (m *memSignaler) Incoming() <-chan []byte { return m.in }

func (m *memSignaler) Send(msg []byte) error {
	b := append([]byte(nil), msg...)
	select {
	case m.out <- b:
	case <-m.closed:
	}
	return nil
}

func (m *memSignaler) Close() error {
	m.once.Do(func() { close(m.closed) })
	return nil
}

// waitUp waits until the carrier's data channel opens, or fails the test.
func waitUp(t *testing.T, c *WebRTCCarrier, who string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if c.Up() {
			return
		}
		if e := c.lastError(); e != nil {
			t.Fatalf("%s carrier failed its handshake: %s", who, e.msg)
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("%s carrier did not come up within the deadline", who)
}

// TestWebRTCCarrierRoundTrip connects two carriers over the in-process signaler
// and checks that frames flow both ways.
func TestWebRTCCarrierRoundTrip(t *testing.T) {
	so, sa := newMemSignalerPair()
	offerer, err := NewWebRTCCarrier("webrtc", so, nil)
	if err != nil {
		t.Fatal(err)
	}
	answerer, err := NewWebRTCCarrier("webrtc", sa, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer offerer.Close()
	defer answerer.Close()

	gotOfferer := make(chan []byte, 1)
	gotAnswerer := make(chan []byte, 1)
	if err := offerer.Start(func(f []byte, _ any) { gotOfferer <- append([]byte(nil), f...) }); err != nil {
		t.Fatal(err)
	}
	if err := answerer.Start(func(f []byte, _ any) { gotAnswerer <- append([]byte(nil), f...) }); err != nil {
		t.Fatal(err)
	}

	waitUp(t, offerer, "offerer")
	waitUp(t, answerer, "answerer")

	recv := func(ch chan []byte, want string) {
		t.Helper()
		select {
		case got := <-ch:
			if string(got) != want {
				t.Fatalf("got %q, want %q", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("no frame %q arrived", want)
		}
	}

	if err := offerer.Send([]byte("from-offerer")); err != nil {
		t.Fatalf("offerer send: %v", err)
	}
	recv(gotAnswerer, "from-offerer")

	if err := answerer.Send([]byte("from-answerer")); err != nil {
		t.Fatalf("answerer send: %v", err)
	}
	recv(gotOfferer, "from-answerer")

	if e := offerer.lastError(); e != nil {
		t.Fatalf("offerer reported an error after a good handshake: %s", e.msg)
	}
}

// TestWebRTCCarrierNeedsSignaler: the carrier cannot be built without a signaler.
func TestWebRTCCarrierNeedsSignaler(t *testing.T) {
	if _, err := NewWebRTCCarrier("webrtc", nil, nil); err == nil {
		t.Fatal("expected an error without a signaler")
	}
}

// TestWebRTCCarrierSendBeforeUp: Send fails cleanly before the channel opens.
func TestWebRTCCarrierSendBeforeUp(t *testing.T) {
	so, _ := newMemSignalerPair()
	c, err := NewWebRTCCarrier("webrtc", so, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Send([]byte("x")); err == nil {
		t.Fatal("expected Send to fail before the data channel is up")
	}
}
