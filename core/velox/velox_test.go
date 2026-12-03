// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package velox

import (
	"bytes"
	"crypto/rand"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/core/dvx"
)

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func freeUDPPort(t *testing.T) int {
	t.Helper()
	c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).Port
}

func echoHandler(c net.Conn) {
	defer c.Close()
	io.Copy(c, c)
}

// A real Velox link over loopback: the relay dials, the server abroad listens,
// a 1 MiB echo crosses over the bonded vudp and vtls carriers.
func TestVeloxEndToEnd(t *testing.T) {
	kp, err := dvx.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	psk := dvx.NewPSK()
	tlsPort := freePort(t)
	// Pin the vudp port set to a single free loopback port for the test.
	udpPort := freeUDPPort(t)
	ep := Endpoint{IP: "127.0.0.1", TLSPort: tlsPort, UDPLo: udpPort, UDPHi: udpPort + 1, UDPPorts: 1}

	srv, err := Listen(Config{PSK: psk, Static: kp, Endpoints: []Endpoint{ep}, ServerName: "test.local"}, "127.0.0.1", echoHandler)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	cl, err := Dial(Config{PSK: psk, ServerPub: kp.Pub, Endpoints: []Endpoint{ep}, ServerName: "test.local"})
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()

	st := openWithRetry(t, cl, 20*time.Second)
	defer st.Close()
	msg := make([]byte, 1<<20)
	rand.Read(msg)
	st.SetDeadline(time.Now().Add(20 * time.Second))
	go st.Write(msg)
	got := make([]byte, len(msg))
	if _, err := io.ReadFull(st, got); err != nil {
		t.Fatalf("echo: %v", err)
	}
	if !bytes.Equal(got, msg) {
		t.Fatal("echo differs")
	}
	h := cl.Health()
	t.Logf("health: up=%v carriersUp=%d/%d rtt=%dms", h.Up, h.CarriersUp, h.Carriers, h.RTTMs)
}

// openWithRetry opens a stream, waiting for the session to come up.
func openWithRetry(t *testing.T, cl *Client, timeout time.Duration) net.Conn {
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

// A stranger connecting to the vtls port is spliced byte-for-byte to the decoy
// site and sees exactly what the decoy sends, never a Velox tell.
func TestVTLSStrangerSplicedToDecoy(t *testing.T) {
	// A fake "decoy": a TCP server that greets and echoes.
	decoy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer decoy.Close()
	const greeting = "DECOY/1.0 hello\n"
	go func() {
		for {
			c, err := decoy.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				c.Write([]byte(greeting))
				io.Copy(c, c)
			}()
		}
	}()

	kp, _ := dvx.GenerateKey()
	vl, err := listenVTLS("vtls", "127.0.0.1:0", kp.Priv, dvx.NewPSK(), decoy.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	vl.Start(func([]byte, any) {})
	defer vl.Close()

	raw, err := net.Dial("tcp", vl.ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	// Send bytes that are not a sealed ClientHello.
	raw.Write([]byte("GET / HTTP/1.1\r\nHost: x\r\n\r\n"))
	raw.SetReadDeadline(time.Now().Add(5 * time.Second))
	buf := make([]byte, len(greeting))
	if _, err := io.ReadFull(raw, buf); err != nil {
		t.Fatalf("reading decoy greeting: %v", err)
	}
	if string(buf) != greeting {
		t.Fatalf("stranger did not reach the decoy: got %q", buf)
	}
	// The decoy then echoes the stranger's own bytes back through the splice,
	// so what comes next is the request we sent — proof the pipe is two-way.
	echoed := make([]byte, 4)
	if _, err := io.ReadFull(raw, echoed); err != nil {
		t.Fatalf("reading echoed bytes: %v", err)
	}
	if string(echoed) != "GET " {
		t.Fatalf("splice did not forward the stranger's bytes: got %q", echoed)
	}
}

// PortSet is deterministic for a given PSK and key, and within range.
func TestPortSetDeterministic(t *testing.T) {
	kp, _ := dvx.GenerateKey()
	psk := dvx.NewPSK()
	a := PortSet(psk, kp.Pub, 20000, 30000, 16)
	b := PortSet(psk, kp.Pub, 20000, 30000, 16)
	if len(a) == 0 || !intsEqual(a, b) {
		t.Fatalf("PortSet not deterministic: %v vs %v", a, b)
	}
	for _, p := range a {
		if p < 20000 || p >= 30000 {
			t.Fatalf("port %d out of range", p)
		}
	}
	other, _ := dvx.GenerateKey()
	if intsEqual(a, PortSet(psk, other.Pub, 20000, 30000, 16)) {
		t.Fatal("two servers got the same port set")
	}
}

func intsEqual(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TCP carries the whole transfer when UDP never comes up (a blocked-UDP day).
func TestVeloxFallsBackToTLSWhenUDPBlocked(t *testing.T) {
	kp, _ := dvx.GenerateKey()
	psk := dvx.NewPSK()
	tlsPort := freePort(t)
	// Point vudp at a port nothing listens on, so only vtls works.
	ep := Endpoint{IP: "127.0.0.1", TLSPort: tlsPort, UDPLo: 1, UDPHi: 2, UDPPorts: 1}
	srv, err := Listen(Config{PSK: psk, Static: kp, Endpoints: []Endpoint{ep}, ServerName: "test.local"}, "127.0.0.1", echoHandler)
	if err != nil {
		// Binding UDP port 1 as a non-root user fails; skip if so.
		if strings.Contains(err.Error(), "permission") || strings.Contains(err.Error(), "denied") {
			t.Skip("cannot bind low UDP port in this environment")
		}
		t.Fatal(err)
	}
	defer srv.Close()
	cl, err := Dial(Config{PSK: psk, ServerPub: kp.Pub, Endpoints: []Endpoint{ep}, ServerName: "test.local"})
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	st := openWithRetry(t, cl, 25*time.Second)
	defer st.Close()
	msg := make([]byte, 256<<10)
	rand.Read(msg)
	st.SetDeadline(time.Now().Add(20 * time.Second))
	go st.Write(msg)
	got := make([]byte, len(msg))
	if _, err := io.ReadFull(st, got); err != nil {
		t.Fatalf("echo over vtls only: %v", err)
	}
	if !bytes.Equal(got, msg) {
		t.Fatal("echo differs")
	}
}
