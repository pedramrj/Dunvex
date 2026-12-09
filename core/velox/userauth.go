// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package velox

import (
	"crypto/rand"
	"encoding/binary"
	"io"
	"net"
	"time"
)

// User inbounds: a phone's Dunvex app dials a node or relay directly and
// authenticates as one user. The endpoint's shared psk (checked during the
// carrier/dvx handshake, before any session exists) only proves the dialer
// knows the server; it is the same for every subscriber, so it cannot tell one
// user from another. Inside the established, encrypted dvx session the app
// presents a per-user secret — the userKey — at the start of every stream, the
// way Trojan sends its password per connection. The server validates it against
// the user store, so it can attribute, limit and revoke a single user.
//
// Rejection has two layers, and they are separate:
//   - Before the dvx handshake, a probe that fails the psk path never becomes a
//     session: vtls splices it to the decoy site (see vtls_listener.go). That is
//     the only point at which splicing is possible.
//   - After the handshake the stream is already dvx, so it cannot be spliced. A
//     missing, malformed, revoked or over-limit userKey is answered by closing
//     the stream after a short random delay, saying nothing — so a subscriber
//     who turns prober cannot tell a wrong key from a dead port, nor enumerate
//     valid keys by how fast the close comes.
//
// This file owns the second layer. The first lives in the vtls listener.

// UserKeyLen is the length in bytes of a userKey as it travels on the wire: the
// raw secret, at the very start of every user-inbound stream, inside the
// ChaCha20-Poly1305 record layer. The panel stores and hands it out base64, but
// base64 is only for the subscription entry; on the wire it is these raw bytes.
const UserKeyLen = 32

// UserAuth decides whether a presented userKey belongs to a user who may use
// this inbound right now (known, enabled, not expired, under their limits). It
// returns false for every other case. Implementations MUST compare the key in
// constant time (crypto/subtle.ConstantTimeCompare) against each candidate, so
// the decision leaks nothing through its own timing; UserInbound adds a random
// delay on top only to blur the accept/reject distinction, not to hide a
// variable-time compare.
type UserAuth func(key [UserKeyLen]byte) bool

// authReadTimeout bounds how long the server waits for the key at the start of
// a stream, so a client that opens a stream and never sends one cannot pin a
// goroutine. serve sets its own deadlines once it takes over.
const authReadTimeout = 15 * time.Second

// rejectDelay pauses before a silent reject. It is a package var so tests can
// stub it; nothing else writes it.
var rejectDelay = func() { time.Sleep(randDelay(50, 200)) }

// randDelay returns min + [0,span) milliseconds, drawn from crypto/rand so the
// jitter needs no seeding and carries no predictable pattern. If the read ever
// fails it falls back to the floor, which is still a non-zero pause.
func randDelay(minMS, spanMS int) time.Duration {
	var b [2]byte
	if _, err := rand.Read(b[:]); err != nil {
		return time.Duration(minMS) * time.Millisecond
	}
	return time.Duration(minMS+int(binary.BigEndian.Uint16(b[:]))%spanMS) * time.Millisecond
}

// UserInbound wraps a per-stream target handler with userKey authentication,
// giving a handler to pass straight to velox.Listen (dvx.Serve already runs it
// in its own goroutine per stream). It reads the UserKeyLen-byte key from the
// front of the stream and validates it with auth. On success it hands the
// stream — now positioned just past the key — to serve, which owns and closes
// it from there (as serveTarget does). On any failure (an unreadable key or a
// rejected one) it pauses for a short random time and closes the stream, with
// no reply; serve is never called and sees nothing.
func UserInbound(auth UserAuth, serve func(net.Conn)) func(net.Conn) {
	return UserInboundID(
		func(key [UserKeyLen]byte) (int64, bool) { return 0, auth(key) },
		func(c net.Conn, _ int64) { serve(c) },
	)
}

// UserAuthID is UserAuth with attribution: on a match it also names the user,
// so the server can count, limit and revoke that one user's traffic. ok is
// false (and id is meaningless) for every non-match. Like UserAuth it MUST
// compare the key in constant time against each candidate.
type UserAuthID func(key [UserKeyLen]byte) (id int64, ok bool)

// UserInboundID is UserInbound with attribution. On a good key it hands serve
// the stream — positioned just past the key — together with the matched user
// id, and serve owns and closes it from there. On any failure (an unreadable or
// rejected key) it pauses for a short random time and closes the stream with no
// reply; serve is never called. The wire is identical to UserInbound: the
// client still sends only the UserKeyLen-byte key, so attribution is a
// server-side concern alone and needs no change from the app.
func UserInboundID(auth UserAuthID, serve func(c net.Conn, id int64)) func(net.Conn) {
	return func(c net.Conn) {
		var key [UserKeyLen]byte
		c.SetReadDeadline(time.Now().Add(authReadTimeout))
		if _, err := io.ReadFull(c, key[:]); err != nil {
			rejectDelay()
			c.Close()
			return
		}
		c.SetReadDeadline(time.Time{}) // clear it; serve sets its own
		id, ok := auth(key)
		if !ok {
			rejectDelay()
			c.Close()
			return
		}
		serve(c, id)
	}
}
