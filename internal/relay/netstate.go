package relay

// The relay's view of its own network. Every round it tries a few addresses
// abroad (TCP, then a TLS handshake), a few inside its country, a ping
// abroad, and a lookup that only a resolver reaching abroad can answer, and
// it looks at its Bridge. From that it names the state the country's network
// is in, as seen from this server:
//
//	normal     abroad answers
//	filtered   abroad connects, but most TLS handshakes are cut or reset
//	whitelist  abroad is cut for this server, yet its Bridge still gets out
//	           over a carrier that is not DNS (through a hop on the allowlist)
//	ping       only ping gets out
//	shutdown   nothing gets out but DNS through the resolvers (or not even that)
//
// A new state has to hold for a few minutes before it counts, and going back
// toward normal has to hold twice as long: the internet tends to flicker on
// and off before it is really back. Carriers and emergency configs that wait
// for a worse state (When, EmergencyConfig.From) wake when it counts and go
// back to sleep when it ends. The admin can hold any state from the panel, to
// test.

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"net"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
)

// NetState is how bad the network looks from the relay (higher is worse).
type NetState int

const (
	NetNormal NetState = iota
	NetFiltered
	NetWhitelist
	NetPing
	NetShutdown
)

var netNames = []string{"normal", "filtered", "whitelist", "ping", "shutdown"}

func (s NetState) String() string {
	if s >= 0 && int(s) < len(netNames) {
		return netNames[s]
	}
	return "normal"
}

// ParseNetState reads a state name; ok is false for anything else ("auto").
func ParseNetState(name string) (NetState, bool) {
	for i, n := range netNames {
		if n == name {
			return NetState(i), true
		}
	}
	return NetNormal, false
}

// NetConfig is what the panel sends a relay about its network (State.Net).
type NetConfig struct {
	Mode     string   `json:"mode,omitempty"`     // "auto" or "": detect; "off": no probes, normal; a state's name: hold it
	Foreign  []string `json:"foreign,omitempty"`  // host:port abroad, tried over TCP and TLS
	Domestic []string `json:"domestic,omitempty"` // host:port inside the relay's country, tried over TCP
	Ping     []string `json:"ping,omitempty"`     // addresses abroad to ping
	Lookup   []string `json:"lookup,omitempty"`   // zones abroad: a random name under each is looked up
	EverySec int      `json:"every,omitempty"`    // seconds between rounds (60: a light, ordinary-looking load)
	HoldSec  int      `json:"hold,omitempty"`     // seconds a new state must last before it counts (180)

	Emergency *EmergencyConfig `json:"emergency,omitempty"`
}

// Defaults for a NetConfig that leaves a list empty (a panel from before the
// countries): sites abroad that Iran's filter normally lets through, sites in
// Iran, and public resolvers abroad. The panel sends the lists of the relay's
// country (internal/regions).
var (
	DefaultForeign  = []string{"www.google.com:443", "www.microsoft.com:443", "www.apple.com:443", "www.cloudflare.com:443"}
	DefaultDomestic = []string{"www.aparat.com:443", "www.digikala.com:443", "www.shaparak.ir:443", "www.irna.ir:443"}
	DefaultPing     = []string{"8.8.8.8", "1.1.1.1", "9.9.9.9"}
	DefaultLookup   = []string{"example.com", "example.net"}
)

func (c NetConfig) withDefaults() NetConfig {
	if len(c.Foreign) == 0 {
		c.Foreign = DefaultForeign
	}
	if len(c.Domestic) == 0 {
		c.Domestic = DefaultDomestic
	}
	if len(c.Ping) == 0 {
		c.Ping = DefaultPing
	}
	if len(c.Lookup) == 0 {
		c.Lookup = DefaultLookup
	}
	if c.EverySec <= 0 {
		c.EverySec = 60
	}
	if c.HoldSec <= 0 {
		c.HoldSec = 180
	}
	return c
}

// Round is one round of probes.
type Round struct {
	At         int64  `json:"at"`
	Foreign    int    `json:"foreign"`    // addresses abroad tried
	ForeignTCP int    `json:"foreignTcp"` // of them: TCP connected
	ForeignTLS int    `json:"foreignTls"` // of them: the TLS handshake finished
	Reset      int    `json:"reset"`      // of them: connected, then the handshake was reset or cut
	DomesticN  int    `json:"domesticN"`
	Domestic   int    `json:"domestic"` // reached
	PingN      int    `json:"pingN"`
	Ping       int    `json:"ping"` // answered
	LookupN    int    `json:"lookupN"`
	Lookup     int    `json:"lookup"`              // answered from abroad (an answer, even "no such name")
	BridgeUp   bool   `json:"bridgeUp"`            // the Bridge has a link
	BridgeVia  string `json:"bridgeVia,omitempty"` // the healthy carriers it has, by kind
}

func half(n, of int) bool { return of > 0 && 2*n >= of }

// Classify names the state one round shows. known is false when the relay's
// own network looks down (nothing at home answers either): no verdict then.
func Classify(r Round) (s NetState, known bool) {
	switch {
	case half(r.ForeignTLS, r.Foreign):
		return NetNormal, true
	case half(r.ForeignTCP, r.Foreign):
		return NetFiltered, true
	case half(r.Ping, r.PingN):
		return NetPing, true
	}
	if r.DomesticN > 0 && !half(r.Domestic, r.DomesticN) {
		return NetNormal, false
	}
	if r.BridgeUp && bridgeOutsideDNS(r.BridgeVia) {
		return NetWhitelist, true
	}
	return NetShutdown, true
}

// bridgeOutsideDNS reports whether a healthy Bridge carrier is not a DNS one.
func bridgeOutsideDNS(via string) bool {
	for _, k := range strings.Fields(via) {
		if k != "dns" && k != "rdns" {
			return true
		}
	}
	return false
}

// NetChange is one change of state.
type NetChange struct {
	At   int64  `json:"at"`
	From string `json:"from"`
	To   string `json:"to"`
	Why  string `json:"why"` // "detected", "held by the admin", "released"
}

// NetReport is the relay's network state for the panel (node Status).
type NetReport struct {
	State     string         `json:"state"`              // in force now
	Since     int64          `json:"since"`              // unix seconds
	Mode      string         `json:"mode"`               // "auto" or the state the admin holds
	Detected  string         `json:"detected,omitempty"` // what the probes say, held or not
	Pending   string         `json:"pending,omitempty"`  // a new state waiting out its hold
	Last      *Round         `json:"last,omitempty"`
	History   []NetChange    `json:"history,omitempty"` // newest last
	Emergency *EmergencyStat `json:"emergency,omitempty"`
}

// netHistoryMax is how many changes the relay remembers.
const netHistoryMax = 50

// NetWatch decides the state from rounds of probes, with hysteresis.
type NetWatch struct {
	mu       sync.Mutex
	cfg      NetConfig
	state    NetState // in force
	since    time.Time
	detected NetState // the last verdict that held
	cand     NetState // a verdict waiting out its hold
	candAt   time.Time
	last     *Round
	history  []NetChange
	onChange func(NetState)
	now      func() time.Time
	kick     chan struct{}
	enabled  bool // a config arrived: this server is a relay
}

// NewNetWatch makes a watcher that calls onChange whenever the state in force
// changes (from its own goroutine or Apply's).
func NewNetWatch(onChange func(NetState)) *NetWatch {
	w := &NetWatch{onChange: onChange, now: time.Now, kick: make(chan struct{}, 1)}
	w.since, w.candAt = w.now(), w.now()
	return w
}

// Apply takes a new config from the panel; a held state applies at once.
func (w *NetWatch) Apply(cfg NetConfig) {
	w.mu.Lock()
	w.cfg, w.enabled = cfg, true
	fire := w.settle("")
	w.mu.Unlock()
	fire()
	select {
	case w.kick <- struct{}{}:
	default:
	}
}

// Disable stops the watch (the server is no longer a relay): the state goes
// back to normal, so whatever waits for a shutdown sleeps.
func (w *NetWatch) Disable() {
	w.mu.Lock()
	w.enabled, w.cfg, w.detected, w.cand = false, NetConfig{}, NetNormal, NetNormal
	fire := w.settle("released")
	w.mu.Unlock()
	fire()
}

// Enabled reports whether the watch runs (a relay's).
func (w *NetWatch) Enabled() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.enabled
}

// Config is the config last applied.
func (w *NetWatch) Config() NetConfig {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.cfg
}

// State is the state in force now.
func (w *NetWatch) State() NetState {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.state
}

// Observe takes one round of probes.
func (w *NetWatch) Observe(r Round) {
	w.mu.Lock()
	w.last = &r
	now := w.now()
	v, known := Classify(r)
	switch {
	case !known:
		w.cand, w.candAt = w.detected, now // no verdict: what was pending starts over
	case v == w.detected:
		w.cand, w.candAt = v, now
	case v != w.cand:
		w.cand, w.candAt = v, now
	default:
		hold := time.Duration(w.cfg.withDefaults().HoldSec) * time.Second
		if v < w.detected {
			hold *= 2 // better again: make sure it is really back
		}
		if now.Sub(w.candAt) >= hold {
			w.detected = v
		}
	}
	fire := w.settle("detected")
	w.mu.Unlock()
	fire()
}

// settle puts the right state in force (w.mu held) and returns what to call
// once the lock is let go.
func (w *NetWatch) settle(why string) func() {
	want := w.detected
	held, isHeld := ParseNetState(w.cfg.Mode)
	if isHeld {
		want, why = held, "held by the admin"
	} else if w.cfg.Mode == "off" {
		want, why = NetNormal, "watch turned off"
	} else if why == "" {
		why = "released"
	}
	if want == w.state {
		return func() {}
	}
	now := w.now()
	w.history = append(w.history, NetChange{At: now.Unix(), From: w.state.String(), To: want.String(), Why: why})
	if len(w.history) > netHistoryMax {
		w.history = w.history[len(w.history)-netHistoryMax:]
	}
	w.state, w.since = want, now
	cb := w.onChange
	return func() {
		if cb != nil {
			cb(want)
		}
	}
}

// Report is the state for the panel.
func (w *NetWatch) Report() *NetReport {
	w.mu.Lock()
	defer w.mu.Unlock()
	mode := "auto"
	if _, ok := ParseNetState(w.cfg.Mode); ok || w.cfg.Mode == "off" {
		mode = w.cfg.Mode
	}
	r := &NetReport{State: w.state.String(), Since: w.since.Unix(), Mode: mode, Detected: w.detected.String(),
		Last: w.last, History: append([]NetChange(nil), w.history...)}
	if w.cand != w.detected {
		r.Pending = w.cand.String()
	}
	return r
}

// Run probes every round until stop closes. probe does one round (nil: the
// real probes with bridge telling how the Bridge is).
func (w *NetWatch) Run(stop <-chan struct{}, probe func(ctx context.Context, cfg NetConfig) Round) {
	for {
		if !w.Enabled() || w.Config().Mode == "off" {
			select { // not a relay (yet), or the admin turned the watch off: nothing to watch
			case <-stop:
				return
			case <-w.kick:
			}
			continue
		}
		cfg := w.Config().withDefaults()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		r := probe(ctx, cfg)
		cancel()
		w.Observe(r)
		select {
		case <-stop:
			return
		case <-w.kick:
		case <-time.After(time.Duration(cfg.EverySec) * time.Second):
		}
	}
}

// ---------------------------------------------------------------- probes

// ProbeRound does one real round of probes at once. bridge reports whether the
// Bridge has a link and the kinds of its healthy carriers.
func ProbeRound(ctx context.Context, cfg NetConfig, bridge func() (bool, string)) Round {
	r := Round{At: time.Now().Unix(), Foreign: len(cfg.Foreign), DomesticN: len(cfg.Domestic), PingN: len(cfg.Ping), LookupN: len(cfg.Lookup)}
	var mu sync.Mutex
	var wg sync.WaitGroup
	count := func(p *int) { mu.Lock(); *p++; mu.Unlock() }
	for _, a := range cfg.Foreign {
		wg.Add(1)
		go func(a string) {
			defer wg.Done()
			tcp, ok, reset := tryTLS(ctx, a)
			if tcp {
				count(&r.ForeignTCP)
			}
			if ok {
				count(&r.ForeignTLS)
			}
			if reset {
				count(&r.Reset)
			}
		}(a)
	}
	for _, a := range cfg.Domestic {
		wg.Add(1)
		go func(a string) {
			defer wg.Done()
			if tryTCP(ctx, a) {
				count(&r.Domestic)
			}
		}(a)
	}
	for _, a := range cfg.Ping {
		wg.Add(1)
		go func(a string) {
			defer wg.Done()
			if tryPing(ctx, a) {
				count(&r.Ping)
			}
		}(a)
	}
	for _, z := range cfg.Lookup {
		wg.Add(1)
		go func(z string) {
			defer wg.Done()
			if tryLookup(ctx, z) {
				count(&r.Lookup)
			}
		}(z)
	}
	wg.Wait()
	if bridge != nil {
		r.BridgeUp, r.BridgeVia = bridge()
	}
	return r
}

func tryTCP(ctx context.Context, addr string) bool {
	d := net.Dialer{Timeout: 6 * time.Second}
	c, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// tryTLS connects, then shakes hands; reset is a handshake cut after the
// connection was made, the filter's usual way.
func tryTLS(ctx context.Context, addr string) (tcp, ok, reset bool) {
	d := net.Dialer{Timeout: 6 * time.Second}
	c, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return false, false, false
	}
	defer c.Close()
	host, _, _ := net.SplitHostPort(addr)
	c.SetDeadline(time.Now().Add(6 * time.Second))
	tc := tls.Client(c, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
	if err := tc.HandshakeContext(ctx); err != nil {
		var ne net.Error
		cut := errors.Is(err, syscall.ECONNRESET) || errors.Is(err, net.ErrClosed) || strings.Contains(err.Error(), "EOF") ||
			(errors.As(err, &ne) && ne.Timeout())
		return true, false, cut
	}
	return true, true, false
}

// tryLookup asks the system's resolver about a random name under zone. Only a
// resolver that reaches the zone's servers abroad can answer (with "no such
// name"); a cached answer cannot, since nobody asked for this name before.
func tryLookup(ctx context.Context, zone string) bool {
	b := make([]byte, 6)
	rand.Read(b)
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	_, err := net.DefaultResolver.LookupHost(ctx, "dvx"+hex.EncodeToString(b)+"."+zone)
	var de *net.DNSError
	return err == nil || (errors.As(err, &de) && de.IsNotFound)
}

// tryPing sends one echo request and waits for its reply. Root uses a raw
// socket; otherwise the kernel's unprivileged ICMP sockets, where allowed.
func tryPing(ctx context.Context, addr string) bool {
	ip := net.ParseIP(addr)
	if ip == nil || ip.To4() == nil {
		return false
	}
	network, to := "ip4:icmp", net.Addr(&net.IPAddr{IP: ip})
	c, err := icmp.ListenPacket(network, "0.0.0.0")
	if err != nil {
		network, to = "udp4", &net.UDPAddr{IP: ip}
		if c, err = icmp.ListenPacket(network, "0.0.0.0"); err != nil {
			return false
		}
	}
	defer c.Close()
	id := int(time.Now().UnixNano() & 0xffff)
	msg := icmp.Message{Type: ipv4.ICMPTypeEcho, Body: &icmp.Echo{ID: id, Seq: 1, Data: []byte("dunvex-netstate")}}
	b, err := msg.Marshal(nil)
	if err != nil {
		return false
	}
	if _, err := c.WriteTo(b, to); err != nil {
		return false
	}
	deadline := time.Now().Add(4 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	c.SetReadDeadline(deadline)
	buf := make([]byte, 1500)
	for {
		n, from, err := c.ReadFrom(buf)
		if err != nil {
			return false
		}
		m, err := icmp.ParseMessage(1, buf[:n])
		if err != nil || m.Type != ipv4.ICMPTypeEchoReply {
			continue
		}
		var fip net.IP
		switch a := from.(type) {
		case *net.IPAddr:
			fip = a.IP
		case *net.UDPAddr:
			fip = a.IP
		}
		if fip != nil && fip.Equal(ip) {
			return true
		}
	}
}
