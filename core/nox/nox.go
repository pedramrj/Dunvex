// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package nox is Dunvex Nox, the border tunnel for the worst days: the
// internet cut to an allowlist, to ping, or to DNS. It is the next generation
// of the Bridge: the same carriers (ICMP, fake TCP, UDP, TLS through a CDN,
// DNS, and whatever carriers the relay adds later) under the dvx session
// layer, which bonds them instead of using one at a time, repairs loss with
// adaptive FEC, keeps a session alive across a carrier change, and paces each
// carrier below the rate at which the border notices it.
//
// The roles are the Bridge's: the relay inside Iran listens (it is the dvx
// responder and opens the streams), the server abroad dials it (the initiator,
// which accepts the streams and connects them to its protocols), because
// abroad-to-Iran is the direction the border lets through in a shutdown.
//
// Nox does not build carriers itself: whoever embeds it (the relay, the node
// agent, the dunvex-core program) builds them and hands them in with their
// Spec, so the engine stays free of Dunvex's internal packages.
package nox

import (
	"context"
	"errors"
	"net"
	"sync"
	"time"

	"github.com/pedramrj/dunvex/core"
	"github.com/pedramrj/dunvex/core/dvx"
)

// Spec is one carrier as the panel describes it. The fields and JSON names are
// the Bridge's carrier spec, plus a packet-rate cap, so a relay's Bridge
// carriers can be moved to Nox unchanged.
type Spec struct {
	Kind     string `json:"kind"` // udp, icmp, faketcp, tls-cdn, dns, …
	Priority int    `json:"priority"`
	CapMBps  int    `json:"capMBps,omitempty"` // 0: the kind's default ceiling
	CapPPS   int    `json:"capPps,omitempty"`  // 0: the kind's default ceiling
	Port     int    `json:"port,omitempty"`

	ServerRequests bool `json:"serverRequests,omitempty"` // icmp: the relay sends the requests

	Path       string `json:"path,omitempty"`       // tls-cdn
	ServerName string `json:"serverName,omitempty"` // tls-cdn
	ECH        string `json:"ech,omitempty"`        // tls-cdn
	PinSHA     string `json:"pinSha,omitempty"`     // tls-cdn

	Zone string `json:"zone,omitempty"` // dns
}

// Shaping is the ceiling Nox keeps one kind of carrier under by default.
type Shaping struct {
	CapBps int64
	CapPPS int
	Why    string
}

// Shapes are the default ceilings per carrier kind, from field reports of the
// Iranian border (docs/CORE.md, "Threat model"). A spec's own caps replace them.
var Shapes = map[string]Shaping{
	"icmp": {CapBps: 27_000_000, CapPPS: 45_000,
		Why: "above about 30 MB/s, or 50–55 thousand packets a second, ICMP from one host is rerouted or dropped"},
	"dns": {CapPPS: 600,
		Why: "a resolver that sees a client ask far more than people do rate-limits it and logs it"},
	"rdns": {CapPPS: 600,
		Why: "the reverse DNS carrier goes through the same resolvers"},
}

// Shape returns the caps one spec runs under.
func Shape(s Spec) (capBps int64, capPPS int) {
	d := Shapes[s.Kind]
	capBps, capPPS = d.CapBps, d.CapPPS
	if s.CapMBps > 0 {
		capBps = int64(s.CapMBps) * 1_000_000
	}
	if s.CapPPS > 0 {
		capPPS = s.CapPPS
	}
	return capBps, capPPS
}

// Carrier is one built carrier with the spec it was built from.
type Carrier struct {
	Carrier dvx.Carrier
	Spec    Spec
	Budget  dvx.Meter // optional volume budget
}

// Options turns built carriers into dvx carrier options with Nox's shaping.
func Options(cs []Carrier) []dvx.CarrierOpt {
	out := make([]dvx.CarrierOpt, 0, len(cs))
	for _, c := range cs {
		if c.Carrier == nil {
			continue
		}
		bps, pps := Shape(c.Spec)
		kind := c.Spec.Kind
		if kind == "" {
			kind = c.Carrier.Name()
		}
		out = append(out, dvx.CarrierOpt{Carrier: c.Carrier, Kind: kind, Priority: c.Spec.Priority, CapBps: bps, CapPPS: pps, Budget: c.Budget})
	}
	return out
}

// Config is one end of a Nox link.
type Config struct {
	PSK       []byte
	Static    dvx.KeyPair // the relay (listens)
	ServerPub [32]byte    // the server abroad (dials): the relay's public key
	Carriers  []Carrier
	Standby   bool // start in standby (Lynx wakes it)
	Label     string
	Logf      func(format string, args ...any)
}

// The Nox profile on top of dvx's defaults: border paths start slower and
// mix very different round trips (ICMP next to DNS), so the first pacing rate
// is lower and the reorder wait may grow further.
const (
	initRate   = 256 << 10
	reorderMax = 200 * time.Millisecond
	deadAfter  = 90 * time.Second
)

func (c Config) dvx() dvx.Config {
	logf := c.Logf
	if logf == nil {
		logf = func(f string, a ...any) { core.Logf("nox: "+f, a...) }
	}
	return dvx.Config{
		PSK: c.PSK, Static: c.Static, ServerPub: c.ServerPub, Carriers: Options(c.Carriers),
		FEC: dvx.FECAuto, InitRate: initRate, ReorderMax: reorderMax, Standby: c.Standby, Logf: logf,
	}
}

// ---------------------------------------------------------------- relay side

// Server is the relay's side: it listens on the carriers, accepts the server
// abroad (one or several sessions) and opens streams to it.
type Server struct {
	l     *dvx.Listener
	pool  *dvx.Pool
	unreg func()
	done  chan struct{}
	once  sync.Once
}

// Listen starts the relay's side.
func Listen(c Config) (*Server, error) {
	if c.Static == (dvx.KeyPair{}) {
		return nil, errors.New("nox: the relay needs its static key pair")
	}
	l, err := dvx.Listen(c.dvx())
	if err != nil {
		return nil, err
	}
	s := &Server{l: l, pool: dvx.NewPool(deadAfter), done: make(chan struct{})}
	s.unreg = core.Register("nox", "listen", c.Label, s.state)
	go s.accept()
	core.Logf("nox: listening on %d carriers", len(c.Carriers))
	return s, nil
}

func (s *Server) accept() {
	for {
		c, err := s.l.AcceptConn()
		if err != nil {
			select {
			case <-s.done:
				return
			default:
			}
			time.Sleep(200 * time.Millisecond)
			continue
		}
		if err := s.pool.Add(c); err == nil {
			core.Logf("nox: a session from abroad is up (%d now)", s.pool.Len())
		}
	}
}

func (s *Server) state() string {
	if s.l.Stats().Standby {
		return "standby"
	}
	if s.pool.Len() > 0 {
		return "up"
	}
	return "waiting"
}

// Open opens a stream to the server abroad.
func (s *Server) Open() (net.Conn, error) { return s.pool.Open() }

// Links is the number of sessions from abroad.
func (s *Server) Links() int { return s.pool.Len() }

// Stats is the state of the carriers and the most recent session.
func (s *Server) Stats() dvx.Stats { return s.l.Stats() }

// Health condenses Stats for Lynx.
func (s *Server) Health() dvx.Health {
	h := s.l.Stats().Health()
	h.Up = h.Up && s.pool.Len() > 0
	return h
}

// SetStandby switches every session between active and standby probing.
func (s *Server) SetStandby(on bool) { s.l.SetStandby(on) }

// Close stops listening and closes every session.
func (s *Server) Close() error {
	s.once.Do(func() {
		close(s.done)
		s.unreg()
	})
	s.pool.Close()
	return s.l.Close()
}

// ---------------------------------------------------------------- abroad side

// Client is the side abroad: it keeps a session to the relay up and hands
// every stream the relay opens to handle.
type Client struct {
	k     *dvx.Keeper
	unreg func()
}

// Dial starts keeping a session to the relay up. handle gets each stream the
// relay opens (it is the server's job to connect it to a local protocol).
func Dial(c Config, handle func(net.Conn)) (*Client, error) {
	if c.ServerPub == ([32]byte{}) {
		return nil, errors.New("nox: the server abroad needs the relay's public key")
	}
	cfg := c.dvx()
	cl := &Client{}
	cl.k = dvx.Keep(func(ctx context.Context) (*dvx.Conn, error) {
		return dvx.DialContext(ctx, cfg)
	}, deadAfter, func(ctx context.Context, conn *dvx.Conn) {
		core.Logf("nox: session to the relay is up")
		err := dvx.Serve(ctx, conn, deadAfter, handle)
		core.Logf("nox: session to the relay ended: %v", err)
	})
	cl.k.SetStandby(c.Standby)
	cl.unreg = core.Register("nox", "dial", c.Label, cl.state)
	return cl, nil
}

func (c *Client) state() string {
	up, _, _, _ := c.k.State()
	switch {
	case !up:
		return "dialling"
	case c.Health().Standby:
		return "standby"
	}
	return "up"
}

// Stats is the session's state (empty while there is none).
func (c *Client) Stats() dvx.Stats {
	if conn := c.k.Conn(); conn != nil {
		return conn.Stats()
	}
	return dvx.Stats{Role: "initiator"}
}

// Health condenses Stats.
func (c *Client) Health() dvx.Health { return c.Stats().Health() }

// LastError is why the last dial failed ("" once a session is up).
func (c *Client) LastError() string {
	_, _, e, _ := c.k.State()
	return e
}

// SetStandby switches the session between active and standby probing.
func (c *Client) SetStandby(on bool) { c.k.SetStandby(on) }

// Close stops the client.
func (c *Client) Close() error {
	c.unreg()
	c.k.Close()
	return nil
}
