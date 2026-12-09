package relay

// "Seen from [country]": a relay inside a served country tries the configs of the servers
// abroad from its own network, the way a user's app would start them, and
// reports which ones the filter lets through. It needs no account: a TCP
// connection and, for TLS and Reality, a TLS handshake with the config's
// name (SNI) are enough to see what the filter does, because the filter acts
// on those (an address blocked, a name reset right after the handshake, a
// handshake that never gets an answer). The panel sends only addresses,
// ports and names, never a user's keys or passwords.

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Probe outcomes.
const (
	ProbeOK      = "ok"      // the connection (and the TLS handshake) went through and stayed up
	ProbeReset   = "reset"   // reset (RST) during or right after the handshake
	ProbeTimeout = "timeout" // no answer: the packets were dropped
	ProbeRefused = "refused" // the server answered that nothing listens on the port
	ProbeError   = "error"   // anything else (a name that does not resolve…)
	ProbeSkip    = "skip"    // not tested from the relay (UDP, DNS and ping tunnels)
)

// Where a probe failed.
const (
	StageTCP   = "tcp"   // the TCP connection: the address or port is blocked
	StageTLS   = "tls"   // the TLS handshake: usually the name (SNI) is filtered
	StageAfter = "after" // right after the handshake, as the filter does to CDN without ECH and some Reality names
)

// ProbeTarget is one config as the relay tests it.
type ProbeTarget struct {
	InboundID int64  `json:"inboundId"`
	Network   string `json:"network"`       // tcp, udp or tcp+udp
	Addr      string `json:"addr"`          // host:port the app dials
	SNI       string `json:"sni,omitempty"` // the TLS name it sends ("" = no TLS)
}

// ProbeConfig is what the panel asks of a relay. Nil turns the check off.
type ProbeConfig struct {
	Every   int           `json:"every"` // seconds between rounds
	Round   int64         `json:"round"` // a number the panel raises to ask for a round now
	Targets []ProbeTarget `json:"targets"`
}

// ProbeResult is the outcome for one target.
type ProbeResult struct {
	InboundID int64  `json:"inboundId"`
	Addr      string `json:"addr"`
	SNI       string `json:"sni,omitempty"`
	Status    string `json:"status"`
	Stage     string `json:"stage,omitempty"`     // where it failed
	ConnectMS int    `json:"connectMs,omitempty"` // the TCP connection's round trip
	TLSMS     int    `json:"tlsMs,omitempty"`     // the TLS handshake
	Error     string `json:"error,omitempty"`
}

// ProbeReport is the relay's last finished round.
type ProbeReport struct {
	At      int64         `json:"at"`      // when it finished (0 = none yet)
	Round   int64         `json:"round"`   // the panel's round number it answered
	Running bool          `json:"running"` // a round is under way
	Results []ProbeResult `json:"results"`
}

// Blocked reports whether a status means the filter stopped the config.
func Blocked(status string) bool { return status == ProbeReset || status == ProbeTimeout }

// Probe timings: the defaults of Prober.
const (
	probeConnect  = 6 * time.Second // to connect
	probeTLS      = 8 * time.Second // to finish the handshake
	probeAfter    = 2 * time.Second // to see whether a reset follows the handshake
	probeParallel = 6
)

// Prober runs the rounds on a relay.
type Prober struct {
	// Dial makes the TCP connection (nil = net.Dialer); tests replace it.
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
	// Timeouts (0 = the defaults above).
	Connect, Handshake, After time.Duration

	mu      sync.Mutex
	cfg     *ProbeConfig
	hash    string // of the targets the last round tested
	report  ProbeReport
	running bool
	kick    chan struct{}
}

// NewProber makes an idle prober.
func NewProber() *Prober { return &Prober{kick: make(chan struct{}, 1)} }

// Apply takes the panel's settings; nil stops the check and forgets the results.
func (p *Prober) Apply(cfg *ProbeConfig) {
	p.mu.Lock()
	if cfg == nil || len(cfg.Targets) == 0 {
		p.cfg, p.hash, p.report = nil, "", ProbeReport{}
	} else {
		c := *cfg
		c.Targets = append([]ProbeTarget(nil), cfg.Targets...)
		p.cfg = &c
	}
	p.mu.Unlock()
	p.poke()
}

func (p *Prober) poke() {
	if p.kick == nil {
		return
	}
	select {
	case p.kick <- struct{}{}:
	default:
	}
}

// Report is the last finished round (nil when the check is off).
func (p *Prober) Report() *ProbeReport {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cfg == nil {
		return nil
	}
	r := p.report
	r.Running = p.running
	r.Results = append([]ProbeResult{}, p.report.Results...)
	return &r
}

func targetsHash(list []ProbeTarget) string {
	b, _ := json.Marshal(list)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

// due reports whether a round should start now: one was asked for, the
// configs changed, or the last one is older than the schedule.
func (p *Prober) due(now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	c := p.cfg
	if c == nil || p.running {
		return false
	}
	switch {
	case p.report.At == 0, c.Round != p.report.Round, targetsHash(c.Targets) != p.hash:
		return true
	case c.Every > 0:
		return now.Sub(time.Unix(p.report.At, 0)) >= time.Duration(c.Every)*time.Second
	}
	return false
}

// Run checks every few seconds whether a round is due, until stop closes.
func (p *Prober) Run(stop <-chan struct{}) {
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		if p.due(time.Now()) {
			p.RunRound(context.Background())
		}
		select {
		case <-stop:
			return
		case <-t.C:
		case <-p.kick:
			time.Sleep(time.Second) // let a burst of changes settle
		}
	}
}

// RunRound tests every target now and keeps the report.
func (p *Prober) RunRound(ctx context.Context) {
	p.mu.Lock()
	if p.cfg == nil || p.running {
		p.mu.Unlock()
		return
	}
	cfg := *p.cfg
	p.running = true
	p.mu.Unlock()

	out := make([]ProbeResult, len(cfg.Targets))
	sem := make(chan struct{}, probeParallel)
	var wg sync.WaitGroup
	for i, t := range cfg.Targets {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			out[i] = p.Probe(ctx, t)
		}()
	}
	wg.Wait()

	p.mu.Lock()
	p.running = false
	if p.cfg != nil { // not turned off meanwhile
		p.report = ProbeReport{At: time.Now().Unix(), Round: cfg.Round, Results: out}
		p.hash = targetsHash(cfg.Targets)
	}
	p.mu.Unlock()
}

func dur(d, def time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return def
}

// Probe tests one target.
func (p *Prober) Probe(ctx context.Context, t ProbeTarget) ProbeResult {
	r := ProbeResult{InboundID: t.InboundID, Addr: t.Addr, SNI: t.SNI}
	if !strings.Contains(t.Network, "tcp") {
		r.Status, r.Error = ProbeSkip, "UDP: the relay tests TCP connections only"
		return r
	}

	// the TCP connection: an address or port the filter blocks ends here
	begin := time.Now()
	conn, err := p.dial(ctx, t.Addr)
	if err != nil {
		r.Status, r.Stage, r.Error = classify(err, StageTCP)
		return r
	}
	defer conn.Close()
	r.ConnectMS = ms(time.Since(begin))
	if t.SNI == "" {
		r.Status = ProbeOK // no TLS: an open connection is all the app's start shows the filter
		return r
	}

	// the TLS handshake with the config's name, as the app starts it
	begin = time.Now()
	tc, err := p.handshake(ctx, conn, t.SNI)
	if err != nil {
		var alert tls.AlertError
		if errors.As(err, &alert) || strings.Contains(err.Error(), "remote error: tls:") {
			// the server itself answered (an alert): the name got through the filter
			r.Status, r.Error = ProbeOK, "the server answered the handshake with an alert: "+err.Error()
			return r
		}
		r.Status, r.Stage, r.Error = classify(err, StageTLS)
		return r
	}
	r.TLSMS = ms(time.Since(begin))

	// right after the handshake: the filter resets some names here (CDN
	// without ECH, some Reality names). A browser-like first request; an
	// answer, a quiet connection or a normal close all mean it got through.
	conn.SetDeadline(time.Now().Add(dur(p.After, probeAfter)))
	tc.Write([]byte("GET / HTTP/1.1\r\nHost: " + t.SNI + "\r\nUser-Agent: Mozilla/5.0\r\nAccept: */*\r\n\r\n"))
	buf := make([]byte, 512)
	_, err = tc.Read(buf)
	if err != nil && isReset(err) && !p.closesByItself(ctx, t) {
		r.Status, r.Stage, r.Error = ProbeReset, StageAfter, "reset right after the TLS handshake"
		return r
	}
	r.Status = ProbeOK
	return r
}

// closesByItself takes a second look when the request was reset. A server
// that closes right after the handshake, without reading, causes that reset
// itself: its TCP stack resets a request that reaches the closed socket, or
// that is still unread at the close (the reset then replaces the FIN), and
// Windows drops what the relay had not read before a reset, close_notify and
// FIN included. So a second connection sends nothing after the handshake:
// such a server closes it on its own (or speaks first), while a filtered name
// gets no answer or the reset again; servers wait longer than the after
// window for a first request (Xray 4s).
func (p *Prober) closesByItself(ctx context.Context, t ProbeTarget) bool {
	conn, err := p.dial(ctx, t.Addr)
	if err != nil {
		return false
	}
	defer conn.Close()
	tc, err := p.handshake(ctx, conn, t.SNI)
	if err != nil {
		return false
	}
	conn.SetDeadline(time.Now().Add(dur(p.After, probeAfter)))
	_, err = tc.Read(make([]byte, 512))
	return err == nil || (!isReset(err) && !isTimeout(err))
}

// dial makes the TCP connection.
func (p *Prober) dial(ctx context.Context, addr string) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, dur(p.Connect, probeConnect))
	defer cancel()
	if p.Dial != nil {
		return p.Dial(ctx, "tcp", addr)
	}
	var d net.Dialer
	return d.DialContext(ctx, "tcp", addr)
}

// handshake starts TLS with the config's name over conn, as the app does. The
// certificate is not checked: Reality answers with the borrowed site's, and
// only what the filter does matters here.
func (p *Prober) handshake(ctx context.Context, conn net.Conn, sni string) (*tls.Conn, error) {
	tc := tls.Client(conn, &tls.Config{ServerName: sni, InsecureSkipVerify: true, MinVersion: tls.VersionTLS12,
		NextProtos: []string{"h2", "http/1.1"}})
	conn.SetDeadline(time.Now().Add(dur(p.Handshake, probeTLS)))
	return tc, tc.HandshakeContext(ctx)
}

func ms(d time.Duration) int { return max(int(d.Milliseconds()), 1) }

// classify turns a dial or handshake error into an outcome.
func classify(err error, stage string) (status, where, msg string) {
	switch {
	case isReset(err):
		if stage == StageTLS {
			return ProbeReset, stage, "reset during the TLS handshake"
		}
		return ProbeReset, stage, "the connection was reset"
	case isTimeout(err):
		if stage == StageTLS {
			return ProbeTimeout, stage, "the TLS handshake got no answer"
		}
		return ProbeTimeout, stage, "no answer to the connection"
	case isRefused(err):
		return ProbeRefused, stage, "nothing listens on the port"
	case errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF):
		if stage == StageTLS {
			return ProbeReset, stage, "the connection was closed during the TLS handshake"
		}
	}
	m := err.Error()
	if i := strings.LastIndex(m, ": "); i >= 0 && len(m)-i < 120 {
		m = m[i+2:]
	}
	return ProbeError, stage, m
}

func isTimeout(err error) bool {
	var ne net.Error
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrDeadlineExceeded) ||
		(errors.As(err, &ne) && ne.Timeout()) || strings.Contains(err.Error(), "i/o timeout")
}

func isReset(err error) bool {
	m := err.Error()
	return errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ECONNABORTED) ||
		strings.Contains(m, "connection reset") || strings.Contains(m, "forcibly closed") || strings.Contains(m, "broken pipe")
}

func isRefused(err error) bool {
	m := err.Error()
	return errors.Is(err, syscall.ECONNREFUSED) || strings.Contains(m, "connection refused") || strings.Contains(m, "actively refused")
}
