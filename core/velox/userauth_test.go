// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package velox

import (
	"bytes"
	"io"
	"net"
	"testing"
	"time"
)

// A user inbound authenticates every stream: the client presents its userKey
// (UserKeyLen raw bytes, inside the already-encrypted dvx session) at the start
// of the stream, then the normal target line. UserInbound wraps the target
// handler with that check. A good key is served; a bad or unreadable key is
// closed after a short random delay, silently (the spec's post-handshake
// rejection layer). These tests stub the delay so they neither sleep nor hide a
// missing one.

// signalDelay is a reject pause for the tests: instead of sleeping it signals on
// a channel that it ran, so a test both avoids the real delay and proves one was
// taken. It is passed to the inbound constructor (userInbound/userInboundID), not
// assigned to a package var, so nothing a per-stream goroutine reads is rewritten
// while that goroutine runs.
func signalDelay() (ran chan struct{}, wait func()) {
	ran = make(chan struct{}, 1)
	return ran, func() {
		select {
		case ran <- struct{}{}:
		default:
		}
	}
}

func TestUserInboundGoodKeyServes(t *testing.T) {
	var key [UserKeyLen]byte
	copy(key[:], bytes.Repeat([]byte{0xAB}, UserKeyLen))
	auth := func(k [UserKeyLen]byte) bool { return k == key }

	served := make(chan string, 1)
	serve := func(c net.Conn) {
		b, _ := io.ReadAll(c) // whatever the client wrote after the key
		served <- string(b)
		c.Close()
	}

	client, stream := net.Pipe()
	go UserInbound(auth, serve)(stream)
	go func() {
		client.Write(key[:])
		client.Write([]byte("the-target-line\n"))
		client.Close()
	}()

	select {
	case got := <-served:
		if got != "the-target-line\n" {
			t.Fatalf("serve saw %q, want the bytes after the key", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("serve was not called for a good key")
	}
}

func TestUserInboundBadKeyRejectsSilently(t *testing.T) {
	auth := func(k [UserKeyLen]byte) bool { return false } // no key is valid

	serveCalled := make(chan struct{}, 1)
	serve := func(c net.Conn) { serveCalled <- struct{}{} }

	delayed, wait := signalDelay()

	client, stream := net.Pipe()
	done := make(chan struct{})
	go func() { userInbound(auth, serve, wait)(stream); close(done) }()
	go func() {
		var bad [UserKeyLen]byte
		client.Write(bad[:])
	}()

	select {
	case <-delayed:
	case <-time.After(2 * time.Second):
		t.Fatal("a bad key was rejected without the timing delay")
	}
	select {
	case <-serveCalled:
		t.Fatal("serve was called for a bad key")
	case <-time.After(100 * time.Millisecond):
	}
	client.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := client.Read(make([]byte, 1)); err == nil {
		t.Fatal("the stream was left open after a bad key")
	}
	<-done // join the per-stream goroutine before returning
}

// UserInboundID is UserInbound with attribution: a good key reaches serve
// together with the matched user id, so the server can count and limit that
// user; a bad key is still closed silently after the delay.
func TestUserInboundIDAttributesUser(t *testing.T) {
	var key [UserKeyLen]byte
	copy(key[:], bytes.Repeat([]byte{0x7C}, UserKeyLen))
	auth := func(k [UserKeyLen]byte) (int64, bool) {
		if k == key {
			return 42, true
		}
		return 0, false
	}
	type res struct {
		id   int64
		body string
	}
	got := make(chan res, 1)
	serve := func(c net.Conn, id int64) {
		b, _ := io.ReadAll(c)
		got <- res{id, string(b)}
		c.Close()
	}

	client, stream := net.Pipe()
	go UserInboundID(auth, serve)(stream)
	go func() {
		client.Write(key[:])
		client.Write([]byte("tgt\n"))
		client.Close()
	}()

	select {
	case r := <-got:
		if r.id != 42 || r.body != "tgt\n" {
			t.Fatalf("serve saw id=%d body=%q, want id 42 and the bytes after the key", r.id, r.body)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("serve was not called for a good key")
	}
}

func TestUserInboundIDBadKeyRejectsSilently(t *testing.T) {
	auth := func(k [UserKeyLen]byte) (int64, bool) { return 0, false }
	serveCalled := make(chan struct{}, 1)
	serve := func(c net.Conn, _ int64) { serveCalled <- struct{}{} }

	delayed, wait := signalDelay()

	client, stream := net.Pipe()
	done := make(chan struct{})
	go func() { userInboundID(auth, serve, wait)(stream); close(done) }()
	go func() {
		var bad [UserKeyLen]byte
		client.Write(bad[:])
	}()

	select {
	case <-delayed:
	case <-time.After(2 * time.Second):
		t.Fatal("a bad key was rejected without the timing delay")
	}
	select {
	case <-serveCalled:
		t.Fatal("serve was called for a bad key")
	case <-time.After(100 * time.Millisecond):
	}
	<-done // join the per-stream goroutine before returning
}

func TestUserInboundShortKeyRejects(t *testing.T) {
	authRan := make(chan struct{}, 1)
	auth := func(k [UserKeyLen]byte) bool { authRan <- struct{}{}; return true }
	serveCalled := make(chan struct{}, 1)
	serve := func(c net.Conn) { serveCalled <- struct{}{} }

	_, wait := signalDelay()

	client, stream := net.Pipe()
	done := make(chan struct{})
	go func() { userInbound(auth, serve, wait)(stream); close(done) }()
	go func() {
		client.Write(make([]byte, UserKeyLen/2)) // fewer bytes than a key, then EOF
		client.Close()
	}()

	select {
	case <-authRan:
		t.Fatal("auth ran on a key that was never fully read")
	case <-serveCalled:
		t.Fatal("serve ran on a truncated key")
	case <-time.After(200 * time.Millisecond):
		// neither fired: a truncated key is rejected before auth, as intended
	}
	<-done // join the per-stream goroutine before returning
}
