// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package velox is Dunvex Velox, the engine for normal days, when Iran→abroad
// is open. Orientation is the opposite of Nox: the relay inside Iran dials and
// the server abroad listens, because that is the direction that gets out in
// normal and volume tiers.
//
// A Velox link is a set of endpoints (foreign IPs, usually several servers),
// and on each endpoint two carriers under the dvx session layer: vudp (UDP
// that hops ports within a per-server set) and vtls (TCP that looks like a
// real TLS 1.3 session and splices strangers to a decoy site). dvx bonds all
// the carriers of all the endpoints, so traffic is spread across IPs and TCP
// takes over when UDP is throttled, with no decision needed. Each foreign IP
// has a volume budget so no IP is burnt; the scheduler prefers the least-worn.
package velox

import (
	"context"
	"errors"
	"net"
	"sync"
	"time"

	"github.com/pedramrj/dunvex/core"
	"github.com/pedramrj/dunvex/core/dvx"
)

// Endpoint is one foreign server: an IP and the ports for its two carriers.
type Endpoint struct {
	IP       string // the server's IP (the group label for stats and the budget)
	UDPLo    int    // low end of the vudp port set (0: 20000)
	UDPHi    int    // high end (0: 60000)
	UDPPorts int    // size of the vudp port set (0: 16)
	TLSPort  int    // the vtls TCP port (0: 443)
}

// Config is one end of a Velox link.
type Config struct {
	PSK        []byte
	Static     dvx.KeyPair // the server abroad (listens)
	ServerPub  [32]byte    // the relay (dials): the server's static public key
	Endpoints  []Endpoint
	ServerName string // vtls SNI the relay sends and the decoy expects (e.g. the server's domain)
	Dest       string // server side: host:port of the real site strangers are spliced to
	Budgets    *dvx.Budgets
	Label      string
	Logf       func(format string, args ...any)
}

// Velox tuning on top of dvx's defaults: foreign links are fast and low-loss,
// so the first pacing rate is higher and the reorder wait short.
const (
	initRate     = 2 << 20
	reorderMax   = 60 * time.Millisecond
	deadAfter    = 60 * time.Second
	volumeWindow = dvx.DefaultBudgetWindow
	volumeLimit  = dvx.DefaultBudgetLimit
)

func (c Config) budgets() *dvx.Budgets {
	if c.Budgets != nil {
		return c.Budgets
	}
	return dvx.NewBudgets(volumeLimit, volumeWindow)
}

func (c Config) logf() func(string, ...any) {
	if c.Logf != nil {
		return c.Logf
	}
	return func(f string, a ...any) { core.Logf("velox: "+f, a...) }
}

// ---------------------------------------------------------------- relay side

// Client is the relay's side: it dials every endpoint's carriers under one dvx
// session and opens streams to the server abroad.
type Client struct {
	k     *dvx.Keeper
	pool  *dvx.Pool
	unreg func()
}

// Dial keeps a Velox session to the server abroad up and opens streams on it.
func Dial(c Config) (*Client, error) {
	if c.ServerPub == ([32]byte{}) {
		return nil, errors.New("velox: the relay needs the server's public key")
	}
	if len(c.Endpoints) == 0 {
		return nil, errors.New("velox: no endpoints configured")
	}
	cl := &Client{pool: dvx.NewPool(deadAfter)}
	budgets := c.budgets()
	logf := c.logf()
	cl.k = dvx.Keep(func(ctx context.Context) (*dvx.Conn, error) {
		opts, err := clientCarriers(c, budgets)
		if err != nil {
			return nil, err
		}
		return dvx.DialContext(ctx, dvx.Config{
			PSK: c.PSK, ServerPub: c.ServerPub, Carriers: opts,
			FEC: dvx.FECAuto, InitRate: initRate, ReorderMax: reorderMax, Logf: logf,
		})
	}, deadAfter, func(ctx context.Context, conn *dvx.Conn) {
		cl.pool.Add(conn)
		core.Logf("velox: session to %d endpoints is up", len(c.Endpoints))
		<-ctx.Done()
	})
	cl.unreg = core.Register("velox", "dial", c.Label, cl.state)
	return cl, nil
}

func (cl *Client) state() string {
	if up, _, _, _ := cl.k.State(); !up {
		return "dialling"
	}
	return "up"
}

// Open opens a stream to the server abroad.
func (cl *Client) Open() (net.Conn, error) { return cl.pool.Open() }

// Stats is the session's state (empty while there is none).
func (cl *Client) Stats() dvx.Stats {
	if conn := cl.k.Conn(); conn != nil {
		return conn.Stats()
	}
	return dvx.Stats{Role: "initiator"}
}

// Health condenses Stats for Lynx.
func (cl *Client) Health() dvx.Health { return cl.Stats().Health() }

// LastError is why the last dial failed ("" once a session is up).
func (cl *Client) LastError() string {
	_, _, e, _ := cl.k.State()
	return e
}

// Close stops the client.
func (cl *Client) Close() error {
	cl.unreg()
	cl.k.Close()
	cl.pool.Close()
	return nil
}

// clientCarriers builds the relay-side carriers for every endpoint.
func clientCarriers(c Config, budgets *dvx.Budgets) ([]dvx.CarrierOpt, error) {
	var opts []dvx.CarrierOpt
	for _, e := range c.Endpoints {
		ip := net.ParseIP(e.IP)
		if ip == nil {
			if addrs, err := net.LookupIP(e.IP); err == nil {
				for _, a := range addrs {
					if v4 := a.To4(); v4 != nil {
						ip = v4
						break
					}
				}
			}
		}
		if ip == nil {
			continue
		}
		bud := budgets.For(e.IP)
		ports := PortSet(c.PSK, c.ServerPub, e.UDPLo, e.UDPHi, e.UDPPorts)
		udp := newVUDPClient("vudp", ip, ports)
		opts = append(opts, dvx.CarrierOpt{Carrier: udp, Kind: "vudp", Group: e.IP, Budget: bud})

		tlsPort := e.TLSPort
		if tlsPort == 0 {
			tlsPort = 443
		}
		addr := net.JoinHostPort(ip.String(), itoa(tlsPort))
		tls := newVTLSDialer("vtls", addr, vtlsParams{serverName: c.ServerName, serverPub: c.ServerPub, keyTag: KeyTag(c.ServerPub), psk: c.PSK})
		opts = append(opts, dvx.CarrierOpt{Carrier: tls, Kind: "vtls", Group: e.IP, Priority: -1, Budget: bud})
	}
	if len(opts) == 0 {
		return nil, errors.New("velox: no endpoint resolved to an address")
	}
	return opts, nil
}

// ---------------------------------------------------------------- abroad side

// Server is the side abroad: it listens on every endpoint's carriers, accepts
// the relay's session and hands each stream the relay opens to handle.
type Server struct {
	carriers []dvx.Carrier
	l        *dvx.Listener
	unreg    func()
	done     chan struct{}
	once     sync.Once
	handle   func(net.Conn)
}

// Listen starts the server abroad. bind is the local IP to listen on (empty:
// all). handle gets every stream the relay opens.
func Listen(c Config, bind string, handle func(net.Conn)) (*Server, error) {
	if c.Static == (dvx.KeyPair{}) {
		return nil, errors.New("velox: the server needs its static key pair")
	}
	ip := net.ParseIP(bind) // nil means all interfaces
	var opts []dvx.CarrierOpt
	s := &Server{done: make(chan struct{}), handle: handle}
	for _, e := range c.Endpoints {
		ports := PortSet(c.PSK, c.Static.Pub, e.UDPLo, e.UDPHi, e.UDPPorts)
		udp := newVUDPServer("vudp", ip, ports)
		s.carriers = append(s.carriers, udp)
		opts = append(opts, dvx.CarrierOpt{Carrier: udp, Kind: "vudp", Group: e.IP})

		tlsPort := e.TLSPort
		if tlsPort == 0 {
			tlsPort = 443
		}
		vl, err := listenVTLS("vtls", net.JoinHostPort(bind, itoa(tlsPort)), c.Static.Priv, c.PSK, c.Dest)
		if err != nil {
			s.closeCarriers()
			return nil, err
		}
		s.carriers = append(s.carriers, vl)
		opts = append(opts, dvx.CarrierOpt{Carrier: vl, Kind: "vtls", Group: e.IP, Priority: -1})
	}
	l, err := dvx.Listen(dvx.Config{
		PSK: c.PSK, Static: c.Static, Carriers: opts,
		FEC: dvx.FECAuto, InitRate: initRate, ReorderMax: reorderMax, Logf: c.logf(),
	})
	if err != nil {
		s.closeCarriers()
		return nil, err
	}
	s.l = l
	s.unreg = core.Register("velox", "listen", c.Label, s.state)
	go s.accept()
	core.Logf("velox: listening for the relay on %d endpoints", len(c.Endpoints))
	return s, nil
}

func (s *Server) accept() {
	for {
		conn, err := s.l.AcceptConn()
		if err != nil {
			select {
			case <-s.done:
				return
			default:
			}
			time.Sleep(200 * time.Millisecond)
			continue
		}
		go func() {
			core.Logf("velox: the relay's session is up")
			err := dvx.Serve(context.Background(), conn, deadAfter, s.handle)
			core.Logf("velox: the relay's session ended: %v", err)
		}()
	}
}

func (s *Server) state() string {
	if s.l.Stats().Established {
		return "up"
	}
	return "waiting"
}

// Stats is the carriers' and most recent session's state.
func (s *Server) Stats() dvx.Stats { return s.l.Stats() }

// Health condenses Stats.
func (s *Server) Health() dvx.Health { return s.l.Stats().Health() }

// Close stops the server.
func (s *Server) Close() error {
	s.once.Do(func() {
		close(s.done)
		s.unreg()
	})
	err := s.l.Close()
	s.closeCarriers()
	return err
}

func (s *Server) closeCarriers() {
	for _, c := range s.carriers {
		c.Close()
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [10]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
