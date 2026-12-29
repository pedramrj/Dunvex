package relay

// Emergency configs: what users inside the relay's country connect to when
// nothing abroad is reachable any more. They point at the relay itself, which
// stays reachable inside the country, and look like domestic traffic: HTTPS to
// the relay's own name under the country's domain (.ir in Iran) (the name, the address and a real certificate all match), and a
// DNS tunnel whose zone is under that name. The relay ends each and hands the
// stream on to the target over its tunnel (the Bridge, or the reverse tunnel),
// to a protocol of the target's that only listens on loopback: VLESS over
// WebSocket for the HTTPS one, a SOCKS port that signs users in for the DNS one.
//
// Whoever holds the relay can read what passes on those two. Beside each stands
// a sealed one it cannot open: inside the same HTTPS, VLESS that is encrypted up
// to the target (nothing to do here, the target tells the two apart by their
// path), and a second DNS zone whose queries go to the target as they come.
//
// They sleep, listening on nothing, until the network gets bad enough (From)
// or the admin wakes them (Force); their keys never change, so the configs
// users saved months ago still open on the day they are needed.

import (
	"crypto/tls"
	"errors"
	"log"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pedramrj/dunvex/internal/dnsmux"
	"github.com/pedramrj/dunvex/internal/dnstt"
	"github.com/pedramrj/dunvex/internal/util"
)

// EmergencyConfig is a relay's emergency configs (in NetConfig).
type EmergencyConfig struct {
	Domain    string `json:"domain"`              // the relay's own name (A record: the relay's address)
	HTTPSPort int    `json:"httpsPort,omitempty"` // where the HTTPS one listens (443)
	WSPort    int    `json:"wsPort,omitempty"`    // the target's loopback port of VLESS over WebSocket
	DNSZone   string `json:"dnsZone,omitempty"`   // the DNS one's zone (NS: a name that points to the relay)
	DNSPriv   string `json:"dnsPriv,omitempty"`   // its dnstt private key (hex), never rotated
	DNSPort   int    `json:"dnsPort,omitempty"`   // UDP, 53
	SocksPort int    `json:"socksPort,omitempty"` // the target's loopback SOCKS port that signs users in
	// the sealed DNS one: its zone (under DNSZone) and the target's UDP port that
	// answers for it, with a key only the target has
	SealedZone string `json:"sealedZone,omitempty"`
	SealedPort int    `json:"sealedPort,omitempty"`
	From       int    `json:"from,omitempty"`  // the least NetState they wake at (0: whitelist)
	Force      bool   `json:"force,omitempty"` // awake whatever the state
	Email      string `json:"email,omitempty"` // for Let's Encrypt: the relay gets Domain's certificate itself
}

func (c *EmergencyConfig) from() NetState {
	if c.From <= 0 {
		return NetWhitelist
	}
	return NetState(c.From)
}

// EmergencyStat is how they are, for the panel.
type EmergencyStat struct {
	Awake   bool   `json:"awake"`
	Since   int64  `json:"since,omitempty"`
	HTTPS   string `json:"https,omitempty"` // empty when it serves, else why not
	DNS     string `json:"dns,omitempty"`
	Streams int64  `json:"streams"` // handed to the target since they woke
	// the certificate of Domain, which the relay keeps itself
	CertError  string `json:"certError,omitempty"`
	CertExpiry int64  `json:"certExpiry,omitempty"`
}

type emergencyRun struct {
	cfg     EmergencyConfig
	open    func(kind byte, port int, src net.IP) (net.Conn, error)
	tls     net.Listener
	udp     net.PacketConn
	up      net.Listener     // loopback: the dnstt server's streams come in here
	mux     *dnsmux.Mux      // port 53 between the two zones (nil without a sealed one)
	loop    []net.PacketConn // loopback: the queries of each zone
	streams atomic.Int64
	bytes   atomic.Int64
	httpsE  string
	dnsE    string
	since   int64
	wg      sync.WaitGroup
}

// emergencyListen is where port 53 can be bound: systemd-resolved holds
// 127.0.0.53:53, so not "every address" there (as the engine's DNS ports).
func emergencyListen(port int) string {
	host := ""
	if port == 53 {
		host = util.OutboundIP()
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}

func startEmergency(cfg EmergencyConfig, open func(kind byte, port int, src net.IP) (net.Conn, error)) *emergencyRun {
	e := &emergencyRun{cfg: cfg, open: open, since: time.Now().Unix()}
	if cfg.Domain != "" && cfg.WSPort > 0 {
		port := cfg.HTTPSPort
		if port == 0 {
			port = 443
		}
		tc := &tls.Config{MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"},
			GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
				if CertFor != nil {
					if c := CertFor(cfg.Domain); c != nil {
						return c, nil
					}
				}
				return nil, errors.New("no certificate for " + cfg.Domain + " yet")
			}}
		if CertFor == nil || CertFor(cfg.Domain) == nil {
			e.httpsE = "no certificate for " + cfg.Domain + " yet"
		}
		if ln, err := tls.Listen("tcp", ":"+strconv.Itoa(port), tc); err != nil {
			e.httpsE = err.Error()
		} else {
			e.tls = ln
			e.wg.Add(1)
			go e.acceptTLS(ln)
		}
	}
	if cfg.DNSZone != "" && cfg.DNSPriv != "" && cfg.SocksPort > 0 {
		if err := e.startDNS(); err != nil {
			e.dnsE = err.Error()
		}
	}
	return e
}

func (e *emergencyRun) acceptTLS(ln net.Listener) {
	defer e.wg.Done()
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		go func() {
			defer c.Close()
			c.SetDeadline(time.Now().Add(15 * time.Second))
			if err := c.(*tls.Conn).Handshake(); err != nil {
				return
			}
			c.SetDeadline(time.Time{})
			var src net.IP
			if a, ok := c.RemoteAddr().(*net.TCPAddr); ok {
				src = a.IP
			}
			e.hand(c, e.cfg.WSPort, src)
		}()
	}
}

func (e *emergencyRun) startDNS() error {
	key, err := dnstt.DecodeKey(e.cfg.DNSPriv)
	if err != nil {
		return err
	}
	up, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	port := e.cfg.DNSPort
	if port == 0 {
		port = 53
	}
	udp, err := net.ListenPacket("udp", emergencyListen(port))
	if err != nil {
		up.Close()
		return err
	}
	e.up, e.udp = up, udp
	mine := udp
	if e.cfg.SealedZone != "" && e.cfg.SealedPort > 0 {
		if mine, err = e.splitDNS(udp); err != nil {
			up.Close()
			udp.Close()
			return err
		}
	}
	go func() {
		if err := dnstt.Run(key, e.cfg.DNSZone, up.Addr().String(), mine); err != nil && !errors.Is(err, net.ErrClosed) {
			log.Printf("relay: emergency DNS: %v", err)
		}
	}()
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		for {
			c, err := up.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				e.hand(c, e.cfg.SocksPort, nil)
			}()
		}
	}()
	return nil
}

// splitDNS shares port 53 between the zone this relay answers for, whose
// queries come out of the socket it returns, and the sealed one, whose queries
// go to the target.
func (e *emergencyRun) splitDNS(udp net.PacketConn) (net.PacketConn, error) {
	mine, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	far, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		mine.Close()
		return nil, err
	}
	e.loop = []net.PacketConn{mine, far}
	e.mux = dnsmux.New(udp)
	if err := e.mux.SetZones(map[string]string{e.cfg.DNSZone: mine.LocalAddr().String(), e.cfg.SealedZone: far.LocalAddr().String()}); err != nil {
		mine.Close()
		far.Close()
		return nil, err
	}
	go e.mux.Serve()
	e.wg.Add(1)
	go e.passDNS(far)
	return mine, nil
}

// passDNS sends the sealed zone's queries through the tunnel as they come and
// brings the answers back. One stream carries them all (they come from one
// socket, the mux's); a stream that broke is opened again by the next query.
func (e *emergencyRun) passDNS(far net.PacketConn) {
	defer e.wg.Done()
	var st net.Conn
	gone := make(chan net.Conn, 1) // the stream whose answers ended
	defer func() {
		if st != nil {
			st.Close()
		}
	}()
	buf := make([]byte, 64<<10)
	var tried time.Time
	for {
		n, from, err := far.ReadFrom(buf)
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil { // e.g. Windows reports an earlier answer's ICMP "port unreachable" here
			time.Sleep(time.Millisecond)
			continue
		}
		select {
		case c := <-gone:
			if c == st {
				st = nil
			}
		default:
		}
		if st == nil {
			if time.Since(tried) < 200*time.Millisecond {
				continue // the tunnel is down: the tunnel's client asks again
			}
			tried = time.Now()
			c, err := e.open('u', e.cfg.SealedPort, nil)
			if err != nil {
				continue
			}
			st = c
			e.streams.Add(1)
			e.wg.Add(1)
			go func() {
				defer e.wg.Done()
				back := make([]byte, 64<<10)
				for {
					k, err := readFrame(c, back)
					if err != nil {
						c.Close()
						select {
						case gone <- c:
						default:
						}
						return
					}
					e.bytes.Add(int64(k))
					far.WriteTo(back[:k], from)
				}
			}()
		}
		st.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if writeFrame(st, buf[:n]) != nil {
			st.Close()
			st = nil
			continue
		}
		e.bytes.Add(int64(n))
	}
}

// hand pipes one user's stream to the target's loopback port over the tunnel.
func (e *emergencyRun) hand(c net.Conn, port int, src net.IP) {
	t, err := e.open('t', port, src)
	if err != nil {
		return
	}
	defer t.Close()
	e.streams.Add(1)
	done := make(chan struct{})
	go func() { pipe(t, c, &e.bytes); close(done) }()
	pipe(c, t, &e.bytes)
	<-done
}

func (e *emergencyRun) stop() {
	if e.tls != nil {
		e.tls.Close()
	}
	if e.mux != nil {
		e.mux.Close()
	}
	if e.udp != nil {
		e.udp.Close()
	}
	for _, c := range e.loop {
		c.Close()
	}
	if e.up != nil {
		e.up.Close()
	}
	e.wg.Wait()
}

func (e *emergencyRun) stat() *EmergencyStat {
	return &EmergencyStat{Awake: true, Since: e.since, HTTPS: e.httpsE, DNS: e.dnsE, Streams: e.streams.Load()}
}

// ---------------------------------------------------------------- the relay

// shutdownState is what the relay keeps for the network state: the Bridge
// config the panel sent (its dormant carriers wake with the state), the state
// in force, and the emergency configs.
type shutdownState struct {
	mu     sync.Mutex
	brBase *BridgeServerConfig
	level  NetState
	ecfg   *EmergencyConfig
	erun   *emergencyRun
}

// SetNetState puts a network state in force: the Bridge's dormant carriers
// and the emergency configs wake or sleep with it.
func (r *Relay) SetNetState(s NetState) {
	r.sd.mu.Lock()
	changed := r.sd.level != s
	r.sd.level = s
	base := r.sd.brBase
	r.sd.mu.Unlock()
	if changed {
		r.applyBridgeServer(base.atLevel(s))
	}
	r.syncEmergency()
}

// ApplyEmergency sets (or with nil removes) the emergency configs.
func (r *Relay) ApplyEmergency(cfg *EmergencyConfig) {
	r.sd.mu.Lock()
	r.sd.ecfg = cfg
	r.sd.mu.Unlock()
	r.syncEmergency()
}

// syncEmergency wakes, restarts or puts to sleep the emergency configs.
func (r *Relay) syncEmergency() {
	r.sd.mu.Lock()
	defer r.sd.mu.Unlock()
	cfg := r.sd.ecfg
	awake := cfg != nil && (cfg.Force || r.sd.level >= cfg.from())
	run := r.sd.erun
	if run != nil && (!awake || run.cfg != *cfg) {
		run.stop()
		r.sd.erun, run = nil, nil
	}
	if awake && run == nil {
		r.sd.erun = startEmergency(*cfg, r.tunnelOpen)
	}
}

// EmergencyStat is how the emergency configs are (nil when there are none).
func (r *Relay) EmergencyStat() *EmergencyStat {
	r.sd.mu.Lock()
	defer r.sd.mu.Unlock()
	if r.sd.ecfg == nil {
		return nil
	}
	if r.sd.erun == nil {
		return &EmergencyStat{}
	}
	return r.sd.erun.stat()
}

// BridgeHealth reports whether the Bridge has a link and the kinds of its
// healthy carriers, for the network probes.
func (r *Relay) BridgeHealth() (bool, string) {
	b := r.br.Load()
	if b == nil || !b.hasLinks() {
		return false, ""
	}
	kinds := ""
	for _, c := range b.lis.Stats() {
		if c.Up {
			kinds += " " + kindOf(c.Name)
		}
	}
	return true, kinds
}

// kindOf is a carrier's kind from the name it reports ("udp 203.0.113.7").
func kindOf(name string) string {
	for i := 0; i < len(name); i++ {
		if name[i] == ' ' {
			return name[:i]
		}
	}
	return name
}

// atLevel is the config with the network state the relay sees.
func (c *BridgeServerConfig) atLevel(s NetState) *BridgeServerConfig {
	if c == nil {
		return nil
	}
	cp := *c
	cp.Level = int(s)
	return &cp
}
