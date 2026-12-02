package relay

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// a certificate for the test listeners
func testCert(t *testing.T) tls.Certificate {
	t.Helper()
	ts := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(ts.Close)
	return ts.TLS.Certificates[0]
}

// listen serves each connection with fn until the test ends.
func listen(t *testing.T, fn func(c net.Conn)) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go fn(c)
		}
	}()
	return l.Addr().String()
}

// rst closes a connection with a reset instead of a normal close.
func rst(c net.Conn) {
	if tc, ok := c.(*net.TCPConn); ok {
		tc.SetLinger(0)
	}
	c.Close()
}

// quick is a prober for the test servers, which answer, close or reset at
// once: every wait ends on what the server does, and the timeouts only bound
// a hang (the whole suite stalls a test for seconds). The tests of a timeout
// set their own.
func quick() *Prober {
	return &Prober{Connect: time.Minute, Handshake: time.Minute, After: time.Minute}
}

func TestProbeTLSThatGetsThrough(t *testing.T) {
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("hello")) }))
	defer ts.Close()
	addr := ts.Listener.Addr().String()
	r := quick().Probe(context.Background(), ProbeTarget{InboundID: 7, Network: "tcp", Addr: addr, SNI: "www.example.com"})
	if r.Status != ProbeOK || r.Stage != "" || r.ConnectMS <= 0 || r.TLSMS <= 0 || r.InboundID != 7 || r.Addr != addr || r.SNI != "www.example.com" {
		t.Fatalf("got %+v", r)
	}
}

// slowReads dials like a busy relay, whose reads come late: by the time one
// runs, everything the server sent so far has arrived.
func slowReads(ctx context.Context, network, addr string) (net.Conn, error) {
	var d net.Dialer
	c, err := d.DialContext(ctx, network, addr)
	if err != nil {
		return nil, err
	}
	return lateReader{c}, nil
}

type lateReader struct{ net.Conn }

func (c lateReader) Read(b []byte) (int, error) {
	time.Sleep(50 * time.Millisecond)
	return c.Conn.Read(b)
}

// A server that closes quietly after the handshake (Xray without a fallback
// does) is no block: only a reset is. This one closes without reading, so its
// TCP stack resets the probe's request, and the probe's read may get that
// reset instead of the close: a late read on Windows always does (a busy relay
// reads late), and a close without TLS's close_notify made while the request
// waits unread is a bare reset anywhere.
func TestProbeQuietCloseAfterHandshakeIsOK(t *testing.T) {
	cert := testCert(t)
	for _, notify := range []bool{true, false} {
		addr := listen(t, func(c net.Conn) {
			s := tls.Server(c, &tls.Config{Certificates: []tls.Certificate{cert}})
			if s.Handshake() == nil && notify {
				s.Close() // close_notify, then the TCP close
			}
			c.Close()
		})
		p := quick()
		p.Dial = slowReads
		if r := p.Probe(context.Background(), ProbeTarget{Network: "tcp", Addr: addr, SNI: "a.example"}); r.Status != ProbeOK {
			t.Fatalf("close_notify %v: got %+v", notify, r)
		}
	}
}

// The filter's reset right after the handshake (CDN without ECH, some
// Reality names in Iran).
func TestProbeResetAfterHandshake(t *testing.T) {
	cert := testCert(t)
	addr := listen(t, func(c net.Conn) {
		s := tls.Server(c, &tls.Config{Certificates: []tls.Certificate{cert}})
		if s.Handshake() == nil {
			buf := make([]byte, 64)
			c.SetReadDeadline(time.Now().Add(2 * time.Second))
			s.Read(buf) // the first request, then the reset
		}
		rst(c)
	})
	r := quick().Probe(context.Background(), ProbeTarget{Network: "tcp", Addr: addr, SNI: "blocked.example"})
	if r.Status != ProbeReset || r.Stage != StageAfter || r.TLSMS <= 0 || !Blocked(r.Status) {
		t.Fatalf("got %+v", r)
	}
}

// A name filtered in the handshake: the ClientHello is answered with a reset.
func TestProbeResetDuringHandshake(t *testing.T) {
	addr := listen(t, func(c net.Conn) {
		buf := make([]byte, 1024)
		c.SetReadDeadline(time.Now().Add(2 * time.Second))
		c.Read(buf) // the ClientHello
		rst(c)
	})
	r := quick().Probe(context.Background(), ProbeTarget{Network: "tcp", Addr: addr, SNI: "filtered.example"})
	if r.Status != ProbeReset || r.Stage != StageTLS {
		t.Fatalf("got %+v", r)
	}
}

// A ClientHello the filter drops: the handshake never gets an answer.
func TestProbeHandshakeTimeout(t *testing.T) {
	addr := listen(t, func(c net.Conn) {
		time.Sleep(3 * time.Second)
		c.Close()
	})
	p := quick()
	p.Handshake = 700 * time.Millisecond
	begin := time.Now()
	r := p.Probe(context.Background(), ProbeTarget{Network: "tcp", Addr: addr, SNI: "dropped.example"})
	if r.Status != ProbeTimeout || r.Stage != StageTLS || r.ConnectMS <= 0 {
		t.Fatalf("got %+v", r)
	}
	if time.Since(begin) > 2500*time.Millisecond {
		t.Errorf("took %s, the handshake timeout is 700ms", time.Since(begin))
	}
}

// An address the filter blocks: no answer to the TCP connection.
func TestProbeConnectTimeout(t *testing.T) {
	p := quick()
	p.Connect = 200 * time.Millisecond
	p.Dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
		<-ctx.Done()
		return nil, &net.OpError{Op: "dial", Net: network, Err: ctx.Err()}
	}
	r := p.Probe(context.Background(), ProbeTarget{Network: "tcp", Addr: "203.0.113.9:443", SNI: "x.example"})
	if r.Status != ProbeTimeout || r.Stage != StageTCP || r.ConnectMS != 0 {
		t.Fatalf("got %+v", r)
	}
}

func TestProbeRefused(t *testing.T) {
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := l.Addr().String()
	l.Close()
	r := quick().Probe(context.Background(), ProbeTarget{Network: "tcp", Addr: addr, SNI: "x.example"})
	if r.Status != ProbeRefused || r.Stage != StageTCP || Blocked(r.Status) {
		t.Fatalf("got %+v", r)
	}
}

// The server's own TLS alert means the name reached it.
func TestProbeTLSAlertMeansReached(t *testing.T) {
	addr := listen(t, func(c net.Conn) {
		s := tls.Server(c, &tls.Config{GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
			return nil, errors.New("no certificate for this name")
		}})
		s.Handshake()
		s.Close()
	})
	r := quick().Probe(context.Background(), ProbeTarget{Network: "tcp", Addr: addr, SNI: "other.example"})
	if r.Status != ProbeOK || r.Error == "" {
		t.Fatalf("got %+v", r)
	}
}

func TestProbePlainTCPAndUDP(t *testing.T) {
	addr := listen(t, func(c net.Conn) { time.Sleep(time.Second); c.Close() })
	p := quick()
	if r := p.Probe(context.Background(), ProbeTarget{Network: "tcp", Addr: addr}); r.Status != ProbeOK || r.TLSMS != 0 || r.ConnectMS <= 0 {
		t.Fatalf("plain TCP: %+v", r)
	}
	if r := p.Probe(context.Background(), ProbeTarget{Network: "tcp+udp", Addr: addr}); r.Status != ProbeOK {
		t.Fatalf("TCP and UDP: %+v", r)
	}
	if r := p.Probe(context.Background(), ProbeTarget{Network: "udp", Addr: addr}); r.Status != ProbeSkip {
		t.Fatalf("UDP: %+v", r)
	}
}

// The rounds: one when the panel asks (a new round number) or the configs
// change, else on the schedule; nil turns the check off.
func TestProberRounds(t *testing.T) {
	ts := httptest.NewTLSServer(http.NotFoundHandler())
	defer ts.Close()
	good := ProbeTarget{InboundID: 1, Network: "tcp", Addr: ts.Listener.Addr().String(), SNI: "a.example"}
	p := quick()
	if p.Report() != nil || p.due(time.Now()) {
		t.Fatal("an idle prober has nothing to do")
	}
	p.Apply(&ProbeConfig{Every: 3600, Round: 4, Targets: []ProbeTarget{good}})
	if !p.due(time.Now()) {
		t.Fatal("the first round is due at once")
	}
	p.RunRound(context.Background())
	rep := p.Report()
	if rep == nil || rep.Round != 4 || rep.At == 0 || rep.Running || len(rep.Results) != 1 || rep.Results[0].Status != ProbeOK {
		t.Fatalf("report: %+v", rep)
	}
	if p.due(time.Now()) {
		t.Fatal("nothing changed: the next round waits for the schedule")
	}
	if !p.due(time.Now().Add(time.Hour)) {
		t.Fatal("an hour later the schedule asks for one")
	}
	p.Apply(&ProbeConfig{Every: 3600, Round: 5, Targets: []ProbeTarget{good}})
	if !p.due(time.Now()) {
		t.Fatal("the panel asked for a round now")
	}
	p.RunRound(context.Background())
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	gone := l.Addr().String()
	l.Close()
	p.Apply(&ProbeConfig{Every: 3600, Round: 5, Targets: []ProbeTarget{good, {InboundID: 2, Network: "tcp", Addr: gone}}})
	if !p.due(time.Now()) {
		t.Fatal("a new config gets a round now")
	}
	p.RunRound(context.Background())
	if rep := p.Report(); len(rep.Results) != 2 || rep.Results[1].Status != ProbeRefused {
		t.Fatalf("report: %+v", rep)
	}
	p.Apply(nil)
	if p.Report() != nil || p.due(time.Now()) {
		t.Fatal("off")
	}
}
