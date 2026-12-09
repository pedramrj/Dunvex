// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"io"
	"net"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/core/dvx"
	"github.com/pedramrj/dunvex/core/velox"
	"github.com/pedramrj/dunvex/internal/store"
)

// A real Velox link (the Dunvex app's client dialing this server over loopback)
// carries a user's traffic through the gate to a loopback SOCKS exit, so three
// things hold end to end: a valid userKey is served and its bytes are counted
// against that user, a wrong key is refused, and revoking the user mid-session
// cuts the stream that is open — not only new ones. The fake SOCKS stands in for
// the Xray inbound Velox forwards to in production.
func TestVeloxServeCountsRefusesAndCutsUsers(t *testing.T) {
	socks, stopSocks := veloxFakeSOCKS(t)
	defer stopSocks()

	var key [velox.UserKeyLen]byte
	rand.Read(key[:])
	const uid = 42
	users := []*store.User{{ID: uid, Name: "alice", UserKey: base64.StdEncoding.EncodeToString(key[:])}}
	gate := newVeloxGate(socks, users)

	srv, cl := veloxTestLink(t, gate.handle())
	defer srv.Close()
	defer cl.Close()

	// 1) A valid key: the stream reaches the SOCKS echo and its bytes are
	// attributed to the user, both directions.
	st := veloxOpenStream(t, cl, 30*time.Second)
	veloxWriteHead(t, st, key, "example.com:443")
	payload := make([]byte, 64<<10)
	rand.Read(payload)
	go st.Write(payload)
	got := make([]byte, len(payload))
	st.SetReadDeadline(time.Now().Add(25 * time.Second))
	if _, err := io.ReadFull(st, got); err != nil {
		t.Fatalf("echo through the SOCKS exit: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatal("bytes came back altered through the exit")
	}
	var up, down int64
	for i := 0; i < 60 && (up == 0 || down == 0); i++ {
		u, d := gate.take()
		up, down = up+u[uid], down+d[uid]
		if up == 0 || down == 0 {
			time.Sleep(50 * time.Millisecond)
		}
	}
	if up == 0 || down == 0 {
		t.Fatalf("the user's bytes were not counted: up=%d down=%d", up, down)
	}
	st.Close()

	// 2) A wrong key: the stream is refused. The payload after it would echo
	// back if the key were (wrongly) accepted, so a non-error read is a real
	// failure, not a timeout — a refused stream reads EOF instead.
	bad := veloxOpenStream(t, cl, 15*time.Second)
	var wrong [velox.UserKeyLen]byte
	wrong[0], wrong[len(wrong)-1] = 0xFF, 0xFF
	bad.Write(wrong[:])
	bad.Write([]byte("example.com:443\n"))
	bad.Write([]byte("hello"))
	bad.SetReadDeadline(time.Now().Add(10 * time.Second))
	if _, err := bad.Read(make([]byte, 5)); err == nil {
		t.Fatal("a wrong key was served (its bytes echoed) instead of refused")
	}
	bad.Close()

	// 3) Revoking the user while a stream is live cuts that open stream, and
	// promptly: a read that only returns at its deadline is a timeout, not a
	// cut, so the cut must land well inside the deadline.
	live := veloxOpenStream(t, cl, 15*time.Second)
	veloxWriteHead(t, live, key, "example.com:443")
	live.Write([]byte("ping"))
	live.SetReadDeadline(time.Now().Add(15 * time.Second))
	if _, err := io.ReadFull(live, make([]byte, 4)); err != nil {
		t.Fatalf("the live stream never echoed before revocation: %v", err)
	}
	gate.setUsers(nil) // the panel's next reconcile finds the user revoked
	start := time.Now()
	live.SetReadDeadline(time.Now().Add(15 * time.Second))
	if _, err := live.Read(make([]byte, 1)); err == nil {
		t.Fatal("a revoked user's live stream kept reading; it must be cut")
	}
	if waited := time.Since(start); waited > 5*time.Second {
		t.Fatalf("the live stream was not cut promptly after revocation (waited %v); a timeout is not a cut", waited)
	}
}

// veloxWriteHead writes the head of a Velox stream: the 32-byte userKey, then
// the one-line host:port the app asks the server to reach.
func veloxWriteHead(t *testing.T, c net.Conn, key [velox.UserKeyLen]byte, target string) {
	t.Helper()
	if _, err := c.Write(key[:]); err != nil {
		t.Fatalf("write userKey: %v", err)
	}
	if _, err := c.Write([]byte(target + "\n")); err != nil {
		t.Fatalf("write target: %v", err)
	}
}

// veloxOpenStream opens one stream, waiting for the dvx session to come up.
func veloxOpenStream(t *testing.T, cl *velox.Client, timeout time.Duration) net.Conn {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		st, err := cl.Open()
		if err == nil {
			return st
		}
		if time.Now().After(deadline) {
			t.Fatalf("stream never opened: %v (last error %q)", err, cl.LastError())
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// veloxTestLink stands up a Velox server (with the given stream handler) and a
// client dialing it, both over loopback on free ports.
func veloxTestLink(t *testing.T, handle func(net.Conn)) (*velox.Server, *velox.Client) {
	t.Helper()
	kp, err := dvx.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	psk := dvx.NewPSK()
	udp := veloxFreeUDP(t)
	ep := velox.Endpoint{IP: "127.0.0.1", TLSPort: veloxFreeTCP(t), UDPLo: udp, UDPHi: udp + 1, UDPPorts: 1}
	srv, err := velox.Listen(velox.Config{PSK: psk, Static: kp, Endpoints: []velox.Endpoint{ep}, ServerName: "test.local"}, "127.0.0.1", handle)
	if err != nil {
		t.Fatal(err)
	}
	cl, err := velox.Dial(velox.Config{PSK: psk, ServerPub: kp.Pub, Endpoints: []velox.Endpoint{ep}, ServerName: "test.local"})
	if err != nil {
		srv.Close()
		t.Fatal(err)
	}
	return srv, cl
}

// veloxFakeSOCKS is a minimal SOCKS5 server (no sign-in) that accepts any
// CONNECT and echoes — standing in for the loopback Xray inbound Velox forwards
// to. It returns its address and a stop func.
func veloxFakeSOCKS(t *testing.T) (addr string, stop func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go veloxFakeSOCKSConn(c)
		}
	}()
	return ln.Addr().String(), func() { ln.Close() }
}

func veloxFakeSOCKSConn(c net.Conn) {
	defer c.Close()
	greet := make([]byte, 2) // VER, NMETHODS
	if _, err := io.ReadFull(c, greet); err != nil {
		return
	}
	if _, err := io.ReadFull(c, make([]byte, greet[1])); err != nil {
		return
	}
	c.Write([]byte{5, 0})  // NO-AUTH
	req := make([]byte, 4) // VER, CMD, RSV, ATYP
	if _, err := io.ReadFull(c, req); err != nil {
		return
	}
	var n int
	switch req[3] {
	case 1:
		n = 4
	case 4:
		n = 16
	case 3:
		l := make([]byte, 1)
		if _, err := io.ReadFull(c, l); err != nil {
			return
		}
		n = int(l[0])
	default:
		return
	}
	if _, err := io.ReadFull(c, make([]byte, n+2)); err != nil { // address + port
		return
	}
	c.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0}) // success, bound 0.0.0.0:0
	io.Copy(c, c)                                 // echo whatever the client sends
}

func veloxFreeTCP(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func veloxFreeUDP(t *testing.T) int {
	t.Helper()
	c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).Port
}
