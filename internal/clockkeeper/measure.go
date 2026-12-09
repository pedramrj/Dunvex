package clockkeeper

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/http/httptrace"
	"slices"
	"strings"
	"sync"
	"time"
)

// Sample is one site's reading of how far the local clock is off.
type Sample struct {
	Site   string
	Offset time.Duration // true time − the local clock (positive: the clock is behind)
	Margin time.Duration // the true offset lies within Offset ± Margin
	RTT    time.Duration // the shortest round trip seen
	Probes int           // requests it took
}

// Result is one site's reading, or why it gave none.
type Result struct {
	Sample
	Err error
}

// Estimate is what the sites agree on.
type Estimate struct {
	Offset   time.Duration // true time − the local clock
	Margin   time.Duration // ± how sure
	Sites    int           // sites that agreed
	Answered int           // sites that answered at all
}

var (
	errTooFew   = errors.New("too few sites answered")
	errDisagree = errors.New("the sites do not agree on the time")
	errBigStep  = errors.New("a correction of over an hour needs three sites that agree")
	errUnsteady = errors.New("the site's Date header contradicts itself")
	errNoTiming = errors.New("the request was not timed")
	errCached   = errors.New("the reply came from a cache")
	errNoDate   = errors.New("the reply has no usable Date header")
	errJump     = errors.New("the clock was set during the request")
	errSlow     = errors.New("the site took too long to answer")
)

const (
	maxProbes    = 8                      // requests to one site at most
	minWidth     = 4 * time.Millisecond   // narrower than this tells nothing more
	serverSlop   = 5 * time.Millisecond   // large sites keep their own clocks this close
	maxRTT       = 5 * time.Second        // slower answers say too little about the time
	minGap       = 20 * time.Millisecond  // the least wait before a scheduled request
	outlierSlack = 500 * time.Millisecond // a site further than this (beyond its margin) from the median is wrong
	minMargin    = 5 * time.Millisecond
	userAgent    = "Mozilla/5.0 (compatible; Dunvex clock check)"
)

// observation is one request: the local clock just before it went out and
// when the reply began, and the server's Date (whole seconds).
type observation struct {
	t0, t1 time.Time
	date   time.Time
}

// pacer is the time a reading runs on: the real clock, or a fake in tests.
type pacer interface {
	Now() time.Time
	Sleep(ctx context.Context, d time.Duration) error
}

type realPacer struct{}

func (realPacer) Now() time.Time { return time.Now() }

func (realPacer) Sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// refine reads one site's time the way htpdate does. A Date header has whole
// seconds only, and the server wrote it at some moment between the request
// leaving and the reply arriving, so one answer puts the offset in a window
// a second (and a round trip) wide. Each next request is timed to reach the
// server just as its second would tick over if the offset were the middle of
// that window: the Date it shows (the old second or the new one) halves the
// window. Eight requests narrow it to about the round trip.
func refine(ctx context.Context, p pacer, probe func(context.Context) (observation, error)) (Sample, error) {
	var lo, hi, rtt time.Duration
	have := false
	n, resets := 0, 0
	var lastErr error
	for n < maxProbes {
		if have {
			width := hi - lo
			if width <= max(rtt*5/4, minWidth) {
				break // a round trip is as close as a Date header can tell
			}
			mid := lo + width/2
			at := p.Now().Add(rtt/2 + mid) // the server's clock when a request sent now arrives, if the offset is mid
			wait := at.Truncate(time.Second).Add(time.Second).Sub(at)
			if wait < minGap {
				wait += time.Second
			}
			if err := p.Sleep(ctx, wait); err != nil {
				return Sample{}, err
			}
		}
		n++
		ob, err := probe(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return Sample{}, ctx.Err()
			}
			lastErr = err
			if !have && n >= 2 {
				break // the site does not answer (or only with what cannot be used)
			}
			if have {
				break // keep what the earlier answers showed
			}
			continue
		}
		r := ob.t1.Sub(ob.t0)
		if r < 0 || r > maxRTT {
			lastErr = errSlow
			continue
		}
		if !have || r < rtt {
			rtt = r
		}
		nlo, nhi := ob.date.Sub(ob.t1), ob.date.Add(time.Second).Sub(ob.t0)
		switch {
		case !have:
			lo, hi, have = nlo, nhi, true
		case nlo > hi || nhi < lo:
			// the site contradicts itself (a stale Date, or servers behind
			// one name whose clocks differ): start again from this answer
			resets++
			if resets > 2 {
				return Sample{}, errUnsteady
			}
			lo, hi = nlo, nhi
		default:
			lo, hi = max(lo, nlo), min(hi, nhi)
		}
	}
	if !have {
		if lastErr == nil {
			lastErr = errNoDate
		}
		return Sample{}, lastErr
	}
	return Sample{Offset: lo + (hi-lo)/2, Margin: (hi-lo)/2 + serverSlop, RTT: rtt, Probes: n}, nil
}

// combine is what the sites agree on: the median, with the sites far from
// it dropped (a site whose clock is wrong, or a cache), then the narrowest
// window every remaining site allows. Two sites that agree are the least,
// and more than half of those that answered; a jump over an hour needs three.
func combine(samples []Sample) (Estimate, error) {
	e := Estimate{Answered: len(samples)}
	if len(samples) < 2 {
		return e, errTooFew
	}
	med := median(samples)
	var in []Sample
	for _, s := range samples {
		if abs(s.Offset-med) <= outlierSlack+s.Margin {
			in = append(in, s)
		}
	}
	e.Sites = len(in)
	if len(in) < 2 || 2*len(in) <= len(samples) {
		return e, errDisagree
	}
	lo, hi := in[0].Offset-in[0].Margin, in[0].Offset+in[0].Margin
	for _, s := range in[1:] {
		lo, hi = max(lo, s.Offset-s.Margin), min(hi, s.Offset+s.Margin)
	}
	if lo <= hi {
		e.Offset, e.Margin = lo+(hi-lo)/2, (hi-lo)/2
	} else {
		// their windows do not overlap (a site's clock is a little off): the
		// median, with a margin that covers them all
		e.Offset = median(in)
		for _, s := range in {
			e.Margin = max(e.Margin, abs(s.Offset-e.Offset)+s.Margin)
		}
	}
	e.Margin = max(e.Margin, minMargin)
	if abs(e.Offset) > BigStep && e.Sites < 3 {
		return e, errBigStep
	}
	return e, nil
}

func median(samples []Sample) time.Duration {
	offs := make([]time.Duration, len(samples))
	for i, s := range samples {
		offs[i] = s.Offset
	}
	slices.Sort(offs)
	m := len(offs) / 2
	if len(offs)%2 == 1 {
		return offs[m]
	}
	return offs[m-1] + (offs[m]-offs[m-1])/2
}

func samplesOf(res []Result) []Sample {
	var out []Sample
	for _, r := range res {
		if r.Err == nil {
			out = append(out, r.Sample)
		}
	}
	return out
}

// Measure reads the time from every site at once, over HTTPS with the
// certificates checked (a man in the middle cannot move the clock), and
// returns what each said.
func Measure(ctx context.Context, sites []string) []Result {
	out := make([]Result, len(sites))
	var wg sync.WaitGroup
	for i, site := range sites {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, err := measureSite(ctx, site)
			s.Site = site
			out[i] = Result{Sample: s, Err: err}
		}()
	}
	wg.Wait()
	return out
}

func measureSite(ctx context.Context, site string) (Sample, error) {
	tr := &http.Transport{
		Proxy:                 nil, // the server's own path to the site
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
		MaxIdleConnsPerHost:   1, // one kept-alive connection: each request costs a round trip only
		IdleConnTimeout:       30 * time.Second,
		DisableCompression:    true,
	}
	defer tr.CloseIdleConnections()
	client := &http.Client{
		Transport:     tr,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	url := siteURL(site)
	return refine(ctx, realPacer{}, func(ctx context.Context) (observation, error) {
		return probe(ctx, client, url)
	})
}

// probe sends one HEAD request and times it.
func probe(ctx context.Context, c *http.Client, url string) (observation, error) {
	var mu sync.Mutex
	var t0, t1 time.Time
	trace := &httptrace.ClientTrace{
		WroteRequest: func(httptrace.WroteRequestInfo) {
			mu.Lock()
			t0 = time.Now()
			mu.Unlock()
		},
		GotFirstResponseByte: func() {
			mu.Lock()
			t1 = time.Now()
			mu.Unlock()
		},
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), http.MethodHead, url, nil)
	if err != nil {
		return observation{}, err
	}
	req.Header.Set("Cache-Control", "no-cache")
	req.Header.Set("Pragma", "no-cache")
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.Do(req)
	if err != nil {
		return observation{}, err
	}
	resp.Body.Close()
	mu.Lock()
	a, b := t0, t1
	mu.Unlock()
	if a.IsZero() || b.IsZero() {
		return observation{}, errNoTiming
	}
	if age := strings.TrimSpace(resp.Header.Get("Age")); age != "" && age != "0" {
		return observation{}, errCached // its Date is when the origin wrote it, not now
	}
	date, err := http.ParseTime(resp.Header.Get("Date"))
	if err != nil {
		return observation{}, errNoDate
	}
	if j := b.Round(0).Sub(a.Round(0)) - b.Sub(a); abs(j) > time.Millisecond {
		return observation{}, errJump
	}
	return observation{t0: a, t1: b, date: date}, nil
}

// siteURL is a host:port as an https:// address.
func siteURL(site string) string {
	host, port, err := net.SplitHostPort(site)
	if err != nil {
		host, port = site, ""
	}
	if port != "" && port != "443" {
		host = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return "https://" + host + "/"
}

// isClockTLS tells whether err is a certificate that is expired or not yet
// valid: when the sites all say so, the local clock is what is wrong.
func isClockTLS(err error) bool {
	var ci x509.CertificateInvalidError
	return errors.As(err, &ci) && ci.Reason == x509.Expired
}
