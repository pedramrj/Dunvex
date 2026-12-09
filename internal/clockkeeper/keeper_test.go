package clockkeeper

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeKernel stands in for the system clock: the tests never touch the real
// one. A slew shows in Slewing until a test moves it on.
type fakeKernel struct {
	mu     sync.Mutex
	st     KernelStatus
	err    error // from Status
	setErr error // from Slew and Step
	slews  []time.Duration
	steps  []time.Duration
}

func (f *fakeKernel) Status() (KernelStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.st, f.err
}

func (f *fakeKernel) Slew(d time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.setErr != nil {
		return f.setErr
	}
	f.slews = append(f.slews, d)
	f.st.Slewing = d
	return nil
}

func (f *fakeKernel) Step(d time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.setErr != nil {
		return f.setErr
	}
	f.steps = append(f.steps, d)
	return nil
}

func (f *fakeKernel) set(fn func(*KernelStatus)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(&f.st)
}

// fakeSites answers readings without a network.
type fakeSites struct {
	calls  [][]string
	answer func(site string) Result
}

func (f *fakeSites) measure(ctx context.Context, sites []string) []Result {
	f.calls = append(f.calls, sites)
	var out []Result
	for _, s := range sites {
		r := f.answer(s)
		r.Site = s
		out = append(out, r)
	}
	return out
}

func allAt(off, margin time.Duration) func(string) Result {
	return func(string) Result { return Result{Sample: Sample{Offset: off, Margin: margin}} }
}

type testLock struct{}

func (testLock) Hold() bool          { return true }
func (testLock) Held() bool          { return true }
func (testLock) Publish(State)       {}
func (testLock) Peek() (State, bool) { return State{}, false }

type rig struct {
	k    *Keeper
	fk   *fakeKernel
	fs   *fakeSites
	now  *time.Time
	logs []string
}

// newRig is a keeper on a fake kernel and fake sites, on a machine up for
// uptime, with the kernel saying the clock is unsynchronized.
func newRig(t *testing.T, cfg Config, uptime time.Duration, answer func(string) Result) *rig {
	t.Setenv("DUNVEX_CLOCK", "")
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	r := &rig{fk: &fakeKernel{st: KernelStatus{MaxError: 16 * time.Second}}, fs: &fakeSites{answer: answer}, now: &now}
	r.k = New(Options{
		Kernel:  r.fk,
		Measure: r.fs.measure,
		Now:     func() time.Time { return now },
		Uptime:  func() time.Duration { return uptime },
		Logf:    func(f string, a ...any) { r.logs = append(r.logs, fmt.Sprintf(f, a...)); t.Logf(f, a...) },
		lock:    testLock{},
	})
	r.k.SetConfig(cfg)
	return r
}

func (r *rig) tick()                 { r.k.tick(context.Background()) }
func (r *rig) after(d time.Duration) { *r.now = r.now.Add(d); r.tick() }
func (r *rig) readings() int         { return len(r.fs.calls) }
func (r *rig) moved() int            { return len(r.fk.slews) + len(r.fk.steps) }
func (r *rig) state() State          { return r.k.State() }
func (r *rig) expectNoChange(t *testing.T) {
	t.Helper()
	if r.moved() != 0 {
		t.Fatalf("the clock was moved: slews %v, steps %v", r.fk.slews, r.fk.steps)
	}
}

func TestKeeperLeavesAClockNTPKeepsAlone(t *testing.T) {
	r := newRig(t, Config{}, 48*time.Hour, allAt(5*time.Second, 10*time.Millisecond))
	r.fk.set(func(s *KernelStatus) {
		*s = KernelStatus{Synced: true, MaxError: 30 * time.Millisecond, Offset: 2 * time.Millisecond, EstError: time.Millisecond}
	})
	for range 120 { // two hours
		r.after(Tick)
	}
	if r.readings() != 0 {
		t.Fatalf("read the sites %d times while NTP kept the clock", r.readings())
	}
	r.expectNoChange(t)
	st := r.state()
	if st.Source != SourceNTP || !st.Known || st.OffsetMS != 2 || st.Level != "" {
		t.Errorf("state %+v", st)
	}
}

func TestKeeperWaitsAfterBootThenActs(t *testing.T) {
	r := newRig(t, Config{}, time.Minute, allAt(3*time.Second, 20*time.Millisecond))
	r.tick()
	if st := r.state(); r.readings() != 0 || st.Source != SourceUnsynced || !st.Waiting || st.Level != "" {
		t.Fatalf("right after boot: %d readings, state %+v", r.readings(), st)
	}
	for range 9 {
		r.after(Tick)
	}
	if r.readings() != 0 {
		t.Fatalf("read the sites %d times within the grace period", r.readings())
	}
	r.after(Tick) // ten minutes unsynchronized
	if r.readings() != 1 {
		t.Fatalf("%d readings after the grace period, want 1", r.readings())
	}
	if !slices.Equal(r.fk.steps, []time.Duration{3 * time.Second}) || len(r.fk.slews) != 0 {
		t.Fatalf("3 s off should step once: steps %v slews %v", r.fk.steps, r.fk.slews)
	}
	st := r.state()
	if st.Source != SourceHTTPS || !st.Known || st.OffsetMS != 0 || st.AdjustMS != 3000 || !st.Stepped || st.Adjusts != 1 {
		t.Errorf("after the step: %+v", st)
	}
	if !slices.ContainsFunc(r.logs, func(l string) bool { return strings.Contains(l, "stepped the clock +3s") }) {
		t.Errorf("the step is not in the log: %q", r.logs)
	}
}

func TestKeeperActsAtOnceOnALongUnsyncedClock(t *testing.T) {
	r := newRig(t, Config{}, 3*24*time.Hour, allAt(-2*time.Second, 20*time.Millisecond))
	r.tick()
	if r.readings() != 1 || !slices.Equal(r.fk.steps, []time.Duration{-2 * time.Second}) {
		t.Fatalf("readings %d, steps %v", r.readings(), r.fk.steps)
	}
}

func TestKeeperNTPComingBackWithinTheGraceStopsIt(t *testing.T) {
	r := newRig(t, Config{}, time.Minute, allAt(3*time.Second, 20*time.Millisecond))
	r.tick()
	r.after(5 * time.Minute)
	r.fk.set(func(s *KernelStatus) { s.Synced, s.MaxError = true, 40*time.Millisecond })
	for range 30 {
		r.after(Tick)
	}
	if r.readings() != 0 {
		t.Fatalf("%d readings", r.readings())
	}
	if st := r.state(); st.Source != SourceNTP {
		t.Errorf("state %+v", st)
	}
}

func TestKeeperSlewsSmallOffsetsStepsLargeOnesAndLeavesTinyOnes(t *testing.T) {
	ms := time.Millisecond
	for _, c := range []struct {
		off, margin time.Duration
		slew, step  bool
	}{
		{30 * ms, 15 * ms, false, false},   // within the dead band
		{120 * ms, 100 * ms, false, false}, // what the reading cannot tell from right
		{300 * ms, 20 * ms, true, false},
		{-450 * ms, 20 * ms, true, false},
		{SlewLimit, 10 * ms, true, false},
		{SlewLimit + ms, 10 * ms, false, true},
		{-90 * time.Second, 30 * ms, false, true},
	} {
		r := newRig(t, Config{}, 48*time.Hour, allAt(c.off, c.margin))
		r.tick()
		if got := len(r.fk.slews) == 1; got != c.slew {
			t.Errorf("%v ±%v: slewed %v", c.off, c.margin, r.fk.slews)
		}
		if got := len(r.fk.steps) == 1; got != c.step {
			t.Errorf("%v ±%v: stepped %v", c.off, c.margin, r.fk.steps)
		}
		if c.slew && r.fk.slews[0] != c.off || c.step && r.fk.steps[0] != c.off {
			t.Errorf("%v: moved by the wrong amount (%v, %v)", c.off, r.fk.slews, r.fk.steps)
		}
		if st := r.state(); st.Source != SourceHTTPS || !st.Known {
			t.Errorf("%v: state %+v", c.off, st)
		}
	}
}

func TestKeeperWaitsForItsOwnSlew(t *testing.T) {
	r := newRig(t, Config{}, 48*time.Hour, allAt(300*time.Millisecond, 20*time.Millisecond))
	r.tick()
	if len(r.fk.slews) != 1 {
		t.Fatalf("slews %v", r.fk.slews)
	}
	if st := r.state(); st.OffsetMS != 300 {
		t.Errorf("while the slew starts: offset %d ms", st.OffsetMS)
	}
	r.fk.set(func(s *KernelStatus) { s.Slewing = 270 * time.Millisecond })
	r.after(Tick)
	if st := r.state(); st.OffsetMS != 270 || st.Source != SourceHTTPS {
		t.Errorf("while it slews: %+v", st)
	}
	r.fk.set(func(s *KernelStatus) { s.Slewing = 0 }) // done
	r.after(10 * time.Minute)
	if st := r.state(); st.OffsetMS != 0 || st.Source != SourceHTTPS {
		t.Errorf("after the slew: %+v", st)
	}
	if r.readings() != 1 || len(r.fk.slews) != 1 {
		t.Errorf("readings %d, slews %v: nothing more before the next reading is due", r.readings(), r.fk.slews)
	}
}

func TestKeeperLeavesAClockSomethingElseCorrects(t *testing.T) {
	r := newRig(t, Config{}, 48*time.Hour, allAt(2*time.Second, 20*time.Millisecond))
	r.fk.set(func(s *KernelStatus) { s.Slewing = 800 * time.Millisecond }) // OpenNTPD or htpdate at work
	for range 60 {
		r.after(Tick)
	}
	if r.readings() != 0 {
		t.Fatalf("%d readings while another program slewed the clock", r.readings())
	}
	r.expectNoChange(t)
}

func TestKeeperOffOnlyWatches(t *testing.T) {
	r := newRig(t, Config{Off: true}, 48*time.Hour, allAt(10*time.Second, 20*time.Millisecond))
	for range 60 {
		r.after(Tick)
	}
	if r.readings() != 0 {
		t.Fatalf("%d readings while off", r.readings())
	}
	r.expectNoChange(t)
	if st := r.state(); st.Source != SourceUnsynced || !st.Off || st.Waiting || st.Level != "warn" {
		t.Errorf("state %+v (level %q)", st, st.Level)
	}

	r2 := newRig(t, Config{}, 48*time.Hour, allAt(10*time.Second, 20*time.Millisecond))
	t.Setenv("DUNVEX_CLOCK", "off") // the machine's own switch
	r2.k.envOff = Disabled()
	r2.tick()
	if r2.readings() != 0 || !r2.state().Off {
		t.Errorf("DUNVEX_CLOCK=off: %d readings, state %+v", r2.readings(), r2.state())
	}
}

func TestKeeperTurningItOnActsAtOnce(t *testing.T) {
	r := newRig(t, Config{Off: true}, 48*time.Hour, allAt(4*time.Second, 20*time.Millisecond))
	r.tick()
	r.k.SetConfig(Config{})
	select {
	case <-r.k.kick:
	default:
		t.Fatal("a new config should wake the loop")
	}
	r.tick()
	if len(r.fk.steps) != 1 {
		t.Fatalf("steps %v", r.fk.steps)
	}
}

func TestKeeperFallsBackToDomesticSitesInAShutdown(t *testing.T) {
	cfg := Config{Foreign: []string{"www.google.com:443", "www.apple.com:443"}, Domestic: []string{"www.aparat.com:443", "www.digikala.com:443", "www.irna.ir:443"}}
	r := newRig(t, cfg, 48*time.Hour, func(site string) Result {
		if slices.Contains(cfg.Foreign, site) {
			return Result{Err: errors.New("dial tcp: i/o timeout")}
		}
		return Result{Sample: Sample{Offset: 1500 * time.Millisecond, Margin: 40 * time.Millisecond}}
	})
	r.tick()
	if len(r.fs.calls) != 2 || !slices.Equal(r.fs.calls[0], cfg.Foreign) || !slices.Equal(r.fs.calls[1], cfg.Domestic) {
		t.Fatalf("asked %v", r.fs.calls)
	}
	if !slices.Equal(r.fk.steps, []time.Duration{1500 * time.Millisecond}) {
		t.Fatalf("steps %v", r.fk.steps)
	}
	if st := r.state(); !st.Domestic || st.Sites != 3 || st.Source != SourceHTTPS {
		t.Errorf("state %+v", st)
	}
}

func TestKeeperDoesNotAskAtHomeWhenAbroadAnswers(t *testing.T) {
	r := newRig(t, Config{Domestic: []string{"www.aparat.com:443"}}, 48*time.Hour, allAt(800*time.Millisecond, 30*time.Millisecond))
	r.tick()
	if len(r.fs.calls) != 1 || !slices.Equal(r.fs.calls[0], DefaultSites) {
		t.Errorf("asked %v", r.fs.calls)
	}
	if st := r.state(); st.Domestic {
		t.Errorf("state %+v", st)
	}
}

func TestKeeperReportsAClockTooFarOffForTLS(t *testing.T) {
	expired := fmt.Errorf("tls: failed to verify certificate: %w", x509.CertificateInvalidError{Reason: x509.Expired})
	r := newRig(t, Config{}, 48*time.Hour, func(string) Result { return Result{Err: expired} })
	r.tick()
	r.expectNoChange(t)
	st := r.state()
	if st.Problem != ProblemTLSClock || st.Source != SourceUnsynced || st.Level != "bad" {
		t.Errorf("state %+v (level %q)", st, st.Level)
	}
}

func TestKeeperReportsWhatItCannotDo(t *testing.T) {
	for _, c := range []struct {
		answer  func(string) Result
		problem string
	}{
		{func(string) Result { return Result{Err: errors.New("dial tcp: no route to host")} }, ProblemUnreachable},
		{func(s string) Result {
			if s == DefaultSites[0] {
				return Result{Sample: Sample{Offset: time.Second, Margin: 10 * time.Millisecond}}
			}
			return Result{Err: errors.New("timeout")}
		}, ProblemTooFew},
		{func(s string) Result {
			off := time.Second
			if s == DefaultSites[0] || s == DefaultSites[1] {
				off = 9 * time.Second
			}
			return Result{Sample: Sample{Offset: off, Margin: 10 * time.Millisecond}}
		}, ProblemDisagree},
	} {
		r := newRig(t, Config{}, 48*time.Hour, c.answer)
		r.tick()
		r.expectNoChange(t)
		if st := r.state(); st.Problem != c.problem || st.Detail == "" || st.Source != SourceUnsynced {
			t.Errorf("want %s: state %+v", c.problem, st)
		}
	}
}

func TestKeeperWithoutPermissionSaysSo(t *testing.T) {
	r := newRig(t, Config{}, 48*time.Hour, allAt(3*time.Second, 20*time.Millisecond))
	r.fk.setErr = fmt.Errorf("adjtimex: %w", os.ErrPermission)
	r.tick()
	st := r.state()
	if st.Problem != ProblemPermission || st.Source != SourceUnsynced || !st.Known || st.OffsetMS != 3000 || st.Level != "warn" {
		t.Errorf("state %+v", st)
	}
}

func TestKeeperRereadsOnSchedule(t *testing.T) {
	answer := allAt(10*time.Millisecond, 10*time.Millisecond)
	r := newRig(t, Config{}, 48*time.Hour, func(s string) Result { return answer(s) })
	r.tick()
	if r.readings() != 1 {
		t.Fatal(r.readings())
	}
	r.after(Resync - Tick)
	if r.readings() != 1 {
		t.Fatalf("read again before %v", Resync)
	}
	r.after(Tick)
	if r.readings() != 2 {
		t.Fatalf("not read again after %v", Resync)
	}
	// the sites stop answering: retries back off, and the reading stops
	// vouching for the clock once it is old
	answer = func(string) Result { return Result{Err: errors.New("timeout")} }
	r.after(Resync)
	if r.readings() != 3 || r.state().Problem != ProblemUnreachable || r.state().Source != SourceHTTPS {
		t.Fatalf("readings %d, state %+v", r.readings(), r.state())
	}
	r.after(Retry)
	if r.readings() != 4 {
		t.Fatalf("no retry after %v: %d", Retry, r.readings())
	}
	r.after(Retry)
	if r.readings() != 4 {
		t.Fatalf("the second retry should wait twice as long: %d", r.readings())
	}
	r.after(Retry)
	if r.readings() != 5 {
		t.Fatalf("readings %d", r.readings())
	}
	r.after(Valid)
	if st := r.state(); st.Source != SourceUnsynced || st.Known || st.Level != "warn" {
		t.Errorf("an old reading still vouches: %+v", st)
	}
}

func TestKeeperDropsAReadingWhenNTPGetsThroughMeanwhile(t *testing.T) {
	r := newRig(t, Config{}, 48*time.Hour, nil)
	r.fs.answer = func(string) Result {
		r.fk.set(func(s *KernelStatus) { s.Synced, s.MaxError = true, 20*time.Millisecond })
		return Result{Sample: Sample{Offset: 3 * time.Second, Margin: 20 * time.Millisecond}}
	}
	r.tick()
	r.expectNoChange(t)
	if st := r.state(); st.Source != SourceNTP {
		t.Errorf("state %+v", st)
	}
}

func TestKeeperOnAnUnsupportedSystem(t *testing.T) {
	r := newRig(t, Config{}, 48*time.Hour, allAt(3*time.Second, 20*time.Millisecond))
	r.fk.err = ErrUnsupported
	r.tick()
	r.expectNoChange(t)
	if st := r.state(); st.Source != SourceUnknown || st.Problem != "" || st.Level != "" {
		t.Errorf("state %+v", st)
	}
}

func TestLevels(t *testing.T) {
	for _, c := range []struct {
		st   State
		want string
	}{
		{State{Source: SourceNTP, Known: true, OffsetMS: 1}, ""},
		{State{Source: SourceHTTPS, Known: true, OffsetMS: -1999}, ""},
		{State{Source: SourceHTTPS, Known: true, OffsetMS: 2500}, "warn"},
		{State{Source: SourceHTTPS, Known: true, OffsetMS: -45_000}, "bad"},
		{State{Source: SourceUnsynced, Waiting: true}, ""},
		{State{Source: SourceUnsynced}, "warn"},
		{State{Source: SourceUnsynced, Problem: ProblemTLSClock}, "bad"},
		{State{Source: SourceUnknown}, ""},
		{State{}, ""},
	} {
		if got := c.st.level(); got != c.want {
			t.Errorf("%+v: level %q, want %q", c.st, got, c.want)
		}
	}
}

// The panel reads the state and the node agent changes the config while the
// keeper runs; under go test -race this checks that they share nothing
// unlocked.
func TestKeeperRunsBesideItsReaders(t *testing.T) {
	r := newRig(t, Config{}, 48*time.Hour, allAt(3*time.Second, 20*time.Millisecond))
	stop, done := make(chan struct{}), make(chan struct{})
	go func() { defer close(done); r.k.Run(stop) }()
	var readers sync.WaitGroup
	for range 4 {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for {
				select {
				case <-done:
					return
				default:
					_ = r.k.State()
					time.Sleep(100 * time.Microsecond)
				}
			}
		}()
	}
	deadline := time.Now().Add(10 * time.Second)
	for i := 0; r.k.State().Adjusts == 0; i++ {
		if time.Now().After(deadline) {
			break
		}
		// a new list each time: each change wakes the keeper for a look
		r.k.SetConfig(Config{Domestic: []string{fmt.Sprintf("www.site%d.example:443", i%2)}})
		time.Sleep(time.Millisecond)
	}
	close(stop)
	<-done
	readers.Wait()
	if st := r.state(); st.Source != SourceHTTPS || st.Adjusts != 1 || !slices.Equal(r.fk.steps, []time.Duration{3 * time.Second}) {
		t.Errorf("while running beside readers: steps %v, state %+v", r.fk.steps, st)
	}
}
