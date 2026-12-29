package protocol

import "github.com/pedramrj/dunvex/internal/store"

// Each preset has two marks, which the panel shows beside it:
//
//   - Content: who else than the server can read what passes on it;
//   - Looks: what somebody on the way takes it for.
//
// Neither hides that a device is connected to this address, when and how much.

// Who else than the server can read what passes ("" nobody).
const (
	ReadByCDN   = "cdn"  // a CDN in front of it: it ends the TLS, and nothing inside encrypts
	ReadByPoser = "app"  // somebody who poses as the server: the apps do not check that it is the right one
	ReadByAll   = "open" // everybody on the way: it has no encryption
)

// What somebody on the way takes a protocol for.
const (
	LooksWeb = "web" // an ordinary HTTPS or QUIC connection to a website
	LooksOdd = "odd" // nothing with a name: random bytes, or far more DNS or ping than usual
	LooksVPN = "vpn" // what it is
)

// PlainHeld is the switch of a line without encryption (SOCKS, HTTP) that keeps
// it out of what users get; the owner still sees it. A new line has it on. In
// an inbound from before it is missing: users have that line, and they keep it
// until the owner says otherwise.
const PlainHeld = "held"

// IsPlain reports whether p has no encryption at all.
func IsPlain(p *Preset) bool { return p != nil && p.Content == ReadByAll }

// Held reports whether in is a line only the owner gets (PlainHeld).
func Held(in *store.Inbound) bool { return IsPlain(Get(in.Preset)) && in.Bool(PlainHeld) }
