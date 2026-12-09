package clockkeeper

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// simClock is a pacer whose time moves only when a reading waits or a
// request travels.
type simClock struct{ t time.Time }

func (c *simClock) Now() time.Time { return c.t }

func (c *simClock) Sleep(ctx context.Context, d time.Duration) error {
	c.t = c.t.Add(d)
	return nil
}

// simSite is a server with a true clock, seen from a local clock theta
// behind it: a request takes rtt there and back, and the server writes its
// Date at the fraction at of the way (0.5: a symmetric path).
func simSite(c *simClock, theta, rtt time.Duration, at float64) func(context.Context) (observation, error) {
	return func(context.Context) (observation, error) {
		t0 := c.t
		server := t0.Add(time.Duration(float64(rtt) * at)).Add(theta)
		c.t = t0.Add(rtt)
		return observation{t0: t0, t1: c.t, date: server.Truncate(time.Second)}, nil
	}
}

func TestRefineFindsTheOffsetBelowASecond(t *testing.T) {
	start := time.Unix(1_765_270_000, 123_456_789) // a local clock in the middle of a second
	for _, theta := range []time.Duration{0, 437 * time.Millisecond, -737 * time.Millisecond, 2300 * time.Millisecond,
		1999 * time.Millisecond, -3*time.Hour + 123*time.Millisecond, 50 * time.Millisecond} {
		for _, rtt := range []time.Duration{0, 30 * time.Millisecond, 150 * time.Millisecond} {
			for _, at := range []float64{0.5, 0.1, 0.9} {
				name := fmt.Sprintf("theta=%v/rtt=%v/at=%v", theta, rtt, at)
				c := &simClock{t: start}
				s, err := refine(context.Background(), c, simSite(c, theta, rtt, at))
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				if d := abs(s.Offset - theta); d > s.Margin {
					t.Errorf("%s: read %v ±%v, off by %v", name, s.Offset, s.Margin, d)
				}
				// a Date header has whole seconds; the reading must still get well below one
				if s.Margin > rtt+15*time.Millisecond {
					t.Errorf("%s: margin %v is wider than the round trip allows", name, s.Margin)
				}
				if s.Probes > maxProbes {
					t.Errorf("%s: %d requests", name, s.Probes)
				}
			}
		}
	}
}

func TestRefineStopsAtTheRoundTrip(t *testing.T) {
	c := &simClock{t: time.Unix(1_765_270_000, 0)}
	s, err := refine(context.Background(), c, simSite(c, 400*time.Millisecond, 300*time.Millisecond, 0.5))
	if err != nil {
		t.Fatal(err)
	}
	if s.Probes >= maxProbes {
		t.Errorf("a long round trip should end the reading early, took %d requests", s.Probes)
	}
}

func TestRefineGivesUpOnASiteThatContradictsItself(t *testing.T) {
	c := &simClock{t: time.Unix(1_765_270_000, 250_000_000)}
	a := simSite(c, 0, 20*time.Millisecond, 0.5)
	b := simSite(c, 1500*time.Millisecond, 20*time.Millisecond, 0.5) // a second server behind the same name, 1.5 s off
	n := 0
	_, err := refine(context.Background(), c, func(ctx context.Context) (observation, error) {
		n++
		if n%2 == 1 {
			return a(ctx)
		}
		return b(ctx)
	})
	if !errors.Is(err, errUnsteady) {
		t.Fatalf("got %v, want errUnsteady", err)
	}
}

func TestRefineRetriesOnceThenKeepsWhatItHas(t *testing.T) {
	c := &simClock{t: time.Unix(1_765_270_000, 0)}
	good := simSite(c, 700*time.Millisecond, 10*time.Millisecond, 0.5)
	n := 0
	s, err := refine(context.Background(), c, func(ctx context.Context) (observation, error) {
		n++
		switch n {
		case 1:
			return observation{}, errCached // the first answer was a cached one
		case 2, 3, 4:
			return good(ctx)
		}
		return observation{}, errors.New("connection reset") // later ones fail: keep the three that worked
	})
	if err != nil {
		t.Fatal(err)
	}
	if abs(s.Offset-700*time.Millisecond) > s.Margin {
		t.Errorf("read %v ±%v", s.Offset, s.Margin)
	}

	n = 0
	_, err = refine(context.Background(), c, func(context.Context) (observation, error) {
		n++
		return observation{}, errors.New("dial tcp: i/o timeout")
	})
	if err == nil || n != 2 {
		t.Errorf("a site that never answers: %v after %d requests (want an error after 2)", err, n)
	}
}

func sample(site string, off, margin time.Duration) Sample {
	return Sample{Site: site, Offset: off, Margin: margin}
}

func TestCombineTakesTheMedianAndDropsOutliers(t *testing.T) {
	ms := time.Millisecond
	e, err := combine([]Sample{
		sample("a", 1200*ms, 20*ms),
		sample("b", 1210*ms, 25*ms),
		sample("c", 1190*ms, 30*ms),
		sample("d", 5*time.Hour, 20*ms), // a site whose clock is wrong
	})
	if err != nil {
		t.Fatal(err)
	}
	if e.Sites != 3 || e.Answered != 4 {
		t.Errorf("sites %d of %d, want 3 of 4", e.Sites, e.Answered)
	}
	if abs(e.Offset-1200*ms) > 15*ms {
		t.Errorf("offset %v, want about 1.2s", e.Offset)
	}
	// the three windows overlap in [1.185s, 1.22s]: the estimate is that window
	if e.Margin > 20*ms {
		t.Errorf("margin %v: the overlap of the windows is narrower", e.Margin)
	}
}

func TestCombineKeepsSubSecondPrecision(t *testing.T) {
	ms := time.Millisecond
	e, err := combine([]Sample{sample("a", 237*ms, 12*ms), sample("b", 244*ms, 9*ms)})
	if err != nil {
		t.Fatal(err)
	}
	if e.Offset < 235*ms || e.Offset > 249*ms || e.Margin > 10*ms {
		t.Errorf("got %v ±%v", e.Offset, e.Margin)
	}
}

func TestCombineCoversWindowsThatDoNotOverlap(t *testing.T) {
	ms := time.Millisecond
	e, err := combine([]Sample{sample("a", 100*ms, 10*ms), sample("b", 160*ms, 10*ms), sample("c", 130*ms, 5*ms)})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []time.Duration{100 * ms, 160 * ms, 130 * ms} {
		if abs(e.Offset-s) > e.Margin {
			t.Errorf("%v ±%v leaves out a site at %v", e.Offset, e.Margin, s)
		}
	}
}

func TestCombineRefusesTooFewOrDisagreeing(t *testing.T) {
	ms := time.Millisecond
	if _, err := combine([]Sample{sample("a", 3*time.Second, 10*ms)}); !errors.Is(err, errTooFew) {
		t.Errorf("one site: %v", err)
	}
	if _, err := combine(nil); !errors.Is(err, errTooFew) {
		t.Errorf("no site: %v", err)
	}
	// two and two: no majority
	_, err := combine([]Sample{sample("a", 0, 10*ms), sample("b", 5*ms, 10*ms), sample("c", 8*time.Second, 10*ms), sample("d", 8*time.Second, 10*ms)})
	if !errors.Is(err, errDisagree) {
		t.Errorf("two against two: %v", err)
	}
	// a jump over an hour needs three
	if _, err := combine([]Sample{sample("a", 2*time.Hour, 10*ms), sample("b", 2*time.Hour, 10*ms)}); !errors.Is(err, errBigStep) {
		t.Errorf("two sites for two hours: %v", err)
	}
	if _, err := combine([]Sample{sample("a", 2*time.Hour, 10*ms), sample("b", 2*time.Hour, 10*ms), sample("c", 2*time.Hour, 10*ms)}); err != nil {
		t.Errorf("three sites for two hours: %v", err)
	}
}

func TestSiteURL(t *testing.T) {
	for in, want := range map[string]string{
		"www.google.com:443":  "https://www.google.com/",
		"www.example.ir:8443": "https://www.example.ir:8443/",
		"vk.com":              "https://vk.com/",
		"[2001:db8::1]:443":   "https://[2001:db8::1]/",
	} {
		if got := siteURL(in); got != want {
			t.Errorf("siteURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestProbeReadsTheDateAndRefusesCachedOrMissingOnes(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {})
	mux.HandleFunc("/cached", func(w http.ResponseWriter, r *http.Request) { w.Header().Set("Age", "120") })
	mux.HandleFunc("/nodate", func(w http.ResponseWriter, r *http.Request) { w.Header()["Date"] = nil })
	srv := httptest.NewTLSServer(mux)
	defer srv.Close()

	ob, err := probe(context.Background(), srv.Client(), srv.URL+"/")
	if err != nil {
		t.Fatal(err)
	}
	// the server's clock is this one: the window must hold an offset of 0
	if lo, hi := ob.date.Sub(ob.t1), ob.date.Add(time.Second).Sub(ob.t0); lo > 0 || hi < 0 {
		t.Errorf("window [%v, %v] leaves out 0", lo, hi)
	}
	if _, err := probe(context.Background(), srv.Client(), srv.URL+"/cached"); !errors.Is(err, errCached) {
		t.Errorf("a cached reply: %v", err)
	}
	if _, err := probe(context.Background(), srv.Client(), srv.URL+"/nodate"); !errors.Is(err, errNoDate) {
		t.Errorf("no Date: %v", err)
	}
}

func TestClockTLSErrorsAreRecognized(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	// a client whose clock is decades ahead sees the server's certificate expired
	c := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool,
		Time: func() time.Time { return time.Date(2150, 1, 1, 0, 0, 0, 0, time.UTC) }}}}
	_, err := probe(context.Background(), c, srv.URL+"/")
	if err == nil || !isClockTLS(err) {
		t.Fatalf("an expired certificate: %v (clock error: %v)", err, isClockTLS(err))
	}
	if isClockTLS(errors.New("dial tcp: i/o timeout")) {
		t.Error("a timeout is not a clock error")
	}
	if isClockTLS(x509.UnknownAuthorityError{}) {
		t.Error("an unknown authority is not a clock error")
	}
}
