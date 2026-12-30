package node

import (
	"context"
	"encoding/json"
	"github.com/pedramrj/dunvex/internal/protocol"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xtaci/smux"
)

func TestJoinRoundTrip(t *testing.T) {
	j := Join{URL: "https://panel.example.com/p/api/node-link", Dial: "203.0.113.9:443", Panel: strings.Repeat("ab", 32), Code: strings.Repeat("c", 40)}
	got, err := ParseJoin("  " + j.String() + "\n")
	if err != nil || got != j {
		t.Fatalf("round trip: %+v %v", got, err)
	}
	for _, bad := range []Join{
		{URL: "ftp://panel/x", Panel: j.Panel, Code: j.Code},
		{URL: "https:///x", Panel: j.Panel, Code: j.Code},
		{URL: j.URL, Dial: "nohostport", Panel: j.Panel, Code: j.Code},
		{URL: j.URL, Panel: "short", Code: j.Code},
		{URL: j.URL, Panel: j.Panel, Code: "short"},
	} {
		if _, err := ParseJoin(bad.String()); err == nil {
			t.Errorf("should refuse %+v", bad)
		}
	}
	if _, err := ParseJoin("dvxnode1.abc"); err == nil {
		t.Error("a node token is not a join code")
	}
}

// A joining node dials the panel, and the panel reaches it through that link
// alone: the code goes only to the pinned panel, any other certificate gets
// nothing, and the panel's first push spends the code.
func TestJoinThroughLink(t *testing.T) {
	a, tok, dir := startNode(t)
	ctx := context.Background()
	panel, _, _ := LoadOrCreateCert(filepath.Join(dir, "panel"), "panel-client", "dunvex-panel")
	other, _, _ := LoadOrCreateCert(filepath.Join(dir, "other"), "panel-client", "dunvex-panel")

	links := make(chan *smux.Session, 4)
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/p/api/node-link" || r.Header.Get("Upgrade") != LinkProto || r.Header.Get("X-Dvx-Node") != tok.Fingerprint {
			http.NotFound(w, r)
			return
		}
		conn, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: " + LinkProto + "\r\n\r\n")
		rw.Flush()
		sess, err := smux.Client(&BufConn{Conn: conn, R: rw.Reader}, LinkConfig())
		if err == nil {
			links <- sess
		}
	}))
	defer ts.Close()

	j := Join{URL: ts.URL + "/p/api/node-link", Panel: Fingerprint(panel.Certificate[0]), Code: strings.Repeat("k", 40)}
	if err := JoinWith(a.St, j); err != nil {
		t.Fatal(err)
	}
	if !Paired(a.St) {
		t.Fatal("a joining node trusts its panel from the start")
	}
	cert, fp, _ := LoadOrCreateCert(filepath.Join(dir, "certs"), "agent", "dunvex-node")
	srv := &http.Server{Handler: a.Handler(), TLSConfig: a.TLSConfig(cert)}
	stop := make(chan struct{})
	defer close(stop)
	go a.RunLink(stop, srv, fp)

	var sess *smux.Session
	select {
	case sess = <-links:
	case <-time.After(15 * time.Second):
		t.Fatal("the node did not link to the panel")
	}
	via := func(s *smux.Session) func(context.Context, string, string) (net.Conn, error) {
		return func(context.Context, string, string) (net.Conn, error) { return s.OpenStream() }
	}
	c := NewClientVia("node-link", tok.Fingerprint, panel, via(sess))
	rep, err := c.Join(ctx)
	if err != nil || rep.Code != j.Code || rep.Port != agentPort(a.St) {
		t.Fatalf("join through the link: %+v %v", rep, err)
	}
	if _, err := c.Status(ctx); err != nil {
		t.Fatalf("status through the link: %v", err)
	}
	// another panel's certificate gets nothing through the same link
	if _, err := NewClientVia("node-link", tok.Fingerprint, other, via(sess)).Join(ctx); err == nil {
		t.Fatal("the code went to a panel that is not this node's")
	}
	// and the panel pins the node: a link from another certificate is refused
	if _, err := NewClientVia("node-link", strings.Repeat("00", 32), panel, via(sess)).Status(ctx); err == nil {
		t.Fatal("a node with another certificate was trusted")
	}

	// the panel's push spends the code; asking for it again finds nothing
	a.useLink(&Link{URL: j.URL})
	if l, _ := LoadLink(a.St); l.Code != "" || l.URL != j.URL {
		t.Fatalf("after the push: %+v", l)
	}
	if _, err := c.Join(ctx); err == nil {
		t.Fatal("a spent code was given again")
	}

	// the link comes back by itself after it breaks
	sess.Close()
	select {
	case again := <-links:
		if _, err := NewClientVia("node-link", tok.Fingerprint, panel, via(again)).Status(ctx); err != nil {
			t.Fatalf("status through the new link: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the link did not come back")
	}
}

// A node that belongs to another panel is not taken by a join code.
func TestJoinRefusesAnotherPanel(t *testing.T) {
	a, _, _ := startNode(t)
	a.St.SetSetting(keyPanel, strings.Repeat("12", 32))
	if err := JoinWith(a.St, Join{URL: "https://p.example/x", Panel: strings.Repeat("34", 32), Code: strings.Repeat("c", 40)}); err == nil {
		t.Fatal("a node of another panel joined a new one")
	}
}

// A server that does not know its public address says so when it joins: the
// panel then takes the one that the link comes from.
func TestJoinWithoutAnAddress(t *testing.T) {
	a, _, _ := startNode(t)
	if err := JoinWith(a.St, Join{URL: "https://panel.example.com/p/api/node-link", Panel: strings.Repeat("a", 64), Code: strings.Repeat("k", 40)}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ host, given, want string }{
		{"203.0.113.9", "", "203.0.113.9"},
		{"10.0.0.5", "", ""}, // what its network card has
		{"127.0.0.1", "", ""},
		{"10.0.0.5", "10.0.0.5", "10.0.0.5"}, // given by the owner: the panel is in the same network
	} {
		a.St.SetSetting("node_host", c.given)
		a.Env = func() protocol.Env { return protocol.Env{Host: c.host} }
		w := httptest.NewRecorder()
		a.join(w, httptest.NewRequest("POST", "/", nil))
		var rep JoinReply
		if err := json.Unmarshal(w.Body.Bytes(), &rep); err != nil || rep.Code == "" || rep.Host != c.want {
			t.Errorf("%+v: it says %q (%v)", c, rep.Host, err)
		}
	}
}
