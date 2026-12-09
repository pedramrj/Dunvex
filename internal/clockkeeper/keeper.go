// Package clockkeeper keeps a server's clock right where NTP cannot reach.
//
// While the kernel says a time daemon (systemd-timesyncd, chrony, ntpd) has
// the clock synchronized, the keeper only watches. When the clock has gone
// unsynchronized for a while (NTP's UDP port 123 is often blocked, inside a
// country or by a provider), it reads the time from the Date headers of a
// few large HTTPS sites, the way htpdate does, and slews or steps the clock
// to match. During an internet shutdown, when the sites abroad are out of
// reach, it falls back to the country's own sites from its profile.
//
// Clocks matter here: Dvx and Velox refuse handshakes from a clock more than
// two minutes off, Shadowsocks 2022 more than 30 seconds, MTProto more than
// five, and TLS fails outright once certificates look expired.
package clockkeeper

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

// Where a clock's time comes from, as the panel shows it.
const (
	SourceNTP      = "ntp"          // the kernel says a time daemon keeps it synchronized
	SourceHTTPS    = "dunvex-https" // Dunvex checked it against HTTPS sites (and corrected it if it had to)
	SourceUnsynced = "unsynced"     // nothing vouches for it now
	SourceUnknown  = "unknown"      // this system cannot say (not Linux)
)

// Why the keeper could not check or correct the clock.
const (
	ProblemTLSClock    = "tls_clock"   // the sites' certificates look expired or not yet valid: the clock is far off
	ProblemUnreachable = "unreachable" // no time site answered
	ProblemTooFew      = "too_few"     // too few sites answered (a jump over an hour needs three)
	ProblemDisagree    = "disagree"    // the sites that answered did not agree
	ProblemPermission  = "permission"  // not allowed to set the clock (root, or CAP_SYS_TIME in a container)
	ProblemKernel      = "kernel"      // the kernel refused the clock call
)

// DefaultSites are read for the time when a server has no list of its own
// (the foreign sites of the country profiles).
var DefaultSites = []string{"www.google.com:443", "www.cloudflare.com:443", "www.microsoft.com:443", "www.apple.com:443"}

// How the keeper paces itself.
const (
	Tick      = time.Minute            // the kernel's sync state is read this often
	Grace     = 10 * time.Minute       // unsynchronized this long (or since boot) before Dunvex acts
	Resync    = 30 * time.Minute       // a clock Dunvex keeps is read again this often
	Retry     = 5 * time.Minute        // after a failed reading, doubling up to Resync
	Valid     = 2 * Resync             // a reading vouches for the clock this long
	DeadBand  = 50 * time.Millisecond  // offsets this small (beyond the reading's margin) are left alone
	SlewLimit = 500 * time.Millisecond // corrections up to this are slewed; larger ones step
	BigStep   = time.Hour              // a correction beyond this needs three sites that agree

	measureTimeout = 90 * time.Second      // one reading of every site, abroad and at home
	jumpLimit      = 20 * time.Millisecond // the wall clock moving apart from the monotonic one by more: someone set it
)

// How far off a clock may be before the panel warns about it.
const (
	WarnOffset = 2 * time.Second  // MTProto refuses past 5 s
	BadOffset  = 30 * time.Second // Shadowsocks 2022 refuses past 30 s, Dvx and Velox past 120 s
)

// Config is what the panel decides for a server's keeper.
type Config struct {
	Off      bool     `json:"off,omitempty"`      // only watch: never read the time from sites or correct the clock
	Foreign  []string `json:"foreign,omitempty"`  // HTTPS sites (host:port) read for the time (empty: DefaultSites)
	Domestic []string `json:"domestic,omitempty"` // the country's own sites, for when the ones abroad are out of reach
}

func (c Config) equal(o Config) bool {
	return c.Off == o.Off && slices.Equal(c.Foreign, o.Foreign) && slices.Equal(c.Domestic, o.Domestic)
}

// State is what the keeper knows about the clock, for the panel.
type State struct {
	Source     string `json:"source"`                // Source*
	Off        bool   `json:"off,omitempty"`         // clock keeping is turned off in the panel: Dunvex only watches
	Waiting    bool   `json:"waiting,omitempty"`     // unsynchronized only briefly: NTP gets its chance before Dunvex acts
	Known      bool   `json:"known,omitempty"`       // offset_ms holds a reading
	OffsetMS   int64  `json:"offset_ms,omitempty"`   // how far the clock is behind true time, ms (negative: ahead)
	MarginMS   int64  `json:"margin_ms,omitempty"`   // ± how sure that is, ms
	CheckedAt  int64  `json:"checked_at,omitempty"`  // unix ms of the last reading from HTTPS sites that worked
	Sites      int    `json:"sites,omitempty"`       // how many sites agreed in it
	Domestic   bool   `json:"domestic,omitempty"`    // they were the country's own sites (abroad was out of reach)
	AdjustedAt int64  `json:"adjusted_at,omitempty"` // unix ms of Dunvex's last correction
	AdjustMS   int64  `json:"adjust_ms,omitempty"`   // its size, ms (positive: the clock went forward)
	Stepped    bool   `json:"stepped,omitempty"`     // it jumped the clock rather than slewing it
	Adjusts    int    `json:"adjusts,omitempty"`     // corrections since the server started
	Problem    string `json:"problem,omitempty"`     // Problem*: why Dunvex could not check or correct the clock
	Detail     string `json:"detail,omitempty"`      // the error behind the problem
	// Level grades the clock for the panel and the apps: "" (fine, or
	// cannot say), "warn" or "bad" (connections fail)
	Level string `json:"level,omitempty"`
}

// Offset is how far the clock is behind true time, when a reading says.
func (s State) Offset() (time.Duration, bool) {
	return time.Duration(s.OffsetMS) * time.Millisecond, s.Known
}

// level grades the clock (State.Level).
func (s State) level() string {
	if s.Source == SourceUnknown || s.Source == "" {
		return ""
	}
	if s.Problem == ProblemTLSClock {
		return "bad"
	}
	if off, ok := s.Offset(); ok {
		switch off = abs(off); {
		case off >= BadOffset:
			return "bad"
		case off >= WarnOffset:
			return "warn"
		}
	}
	if s.Source == SourceUnsynced && !s.Waiting {
		return "warn" // nothing vouches for the clock
	}
	return ""
}

// Kernel is the system clock: what the kernel knows about its sync, and the
// two ways to correct it. The real one is adjtimex on Linux; the tests use a
// fake, so no test ever touches the clock of the machine running it.
type Kernel interface {
	Status() (KernelStatus, error)
	Slew(d time.Duration) error // move the clock by d gradually (the kernel's adjtime: 0.5 ms a second)
	Step(d time.Duration) error // move the clock by d at once
}

// KernelStatus is the kernel's view of the clock.
type KernelStatus struct {
	Synced   bool          // a time daemon has it synchronized (the kernel's error bound is under 16 s)
	MaxError time.Duration // that bound
	EstError time.Duration // the daemon's estimate of the error
	Offset   time.Duration // what the kernel's phase-locked loop still corrects (a daemon's doing)
	Slewing  time.Duration // what an adjtime slew still has to move the clock (0: none runs)
}

// hostLock makes one Dunvex process per machine the one that keeps its
// clock (a panel and a node, or two nodes, may share a server); the others
// show what it found.
type hostLock interface {
	Hold() bool          // this process keeps the clock (it takes the lock the first time)
	Held() bool          // it does
	Publish(State)       // the holder shares what it found
	Peek() (State, bool) // the others read it
}

// ErrUnsupported is a system whose clock the keeper cannot read or set.
var ErrUnsupported = errors.New("clock keeping works on Linux only")

// Options are what a Keeper runs on; the zero value is the real machine.
type Options struct {
	Kernel  Kernel                                             // nil: adjtimex (Linux)
	Measure func(ctx context.Context, sites []string) []Result // nil: the HTTPS sites' Date headers
	Now     func() time.Time                                   // nil: time.Now
	Uptime  func() time.Duration                               // nil: the system's uptime
	Config  func() Config                                      // read before each check (nil: SetConfig gives it)
	Logf    func(format string, args ...any)                   // nil: log.Printf

	lock hostLock // nil: the machine-wide lock (tests: one process alone)
}

// Keeper keeps one machine's clock. Run drives it; State and SetConfig are
// safe from any goroutine.
type Keeper struct {
	kernel  Kernel
	measure func(ctx context.Context, sites []string) []Result
	now     func() time.Time
	uptime  func() time.Duration
	cfgFn   func() Config
	logf    func(format string, args ...any)
	lock    hostLock
	envOff  bool // DUNVEX_CLOCK=off: this process only watches

	mu   sync.Mutex
	cfg  Config
	st   State
	kick chan struct{}

	// the loop's own (only Run touches these)
	unsynced   time.Time // since when the kernel says unsynchronized (zero: synchronized)
	saidSync   string    // what the log last said about the kernel's state
	saidCheck  string    // ... and about the readings
	lastTry    time.Time // the last reading
	failures   int       // readings in a row that failed
	good       time.Time // the last reading that worked
	kept       bool      // ... and the clock was right after it (close enough, or corrected)
	margin     time.Duration
	sites      int
	domestic   bool
	residual   time.Duration // how far off the clock is now, as far as Dunvex knows
	slewBy     time.Duration // a slew Dunvex started and has not seen end
	slewAt     time.Time
	adjustedAt time.Time
	adjustBy   time.Duration
	stepped    bool
	adjusts    int
	problem    string
	detail     string
}

// New makes a keeper; Run starts it.
func New(o Options) *Keeper {
	k := &Keeper{kernel: o.Kernel, measure: o.Measure, now: o.Now, uptime: o.Uptime, cfgFn: o.Config,
		logf: o.Logf, lock: o.lock, kick: make(chan struct{}, 1), envOff: Disabled()}
	if k.kernel == nil {
		k.kernel = systemKernel{}
	}
	if k.measure == nil {
		k.measure = Measure
	}
	if k.now == nil {
		k.now = time.Now
	}
	if k.uptime == nil {
		k.uptime = systemUptime
	}
	if k.logf == nil {
		k.logf = log.Printf
	}
	if k.lock == nil {
		k.lock = newHostLock()
	}
	k.st = State{Source: SourceUnknown}
	return k
}

// Disabled tells whether the environment turns the keeper off for this
// process (DUNVEX_CLOCK=off), for machines whose clock something else owns.
func Disabled() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("DUNVEX_CLOCK")), "off")
}

// Run keeps the clock until stop closes.
func (k *Keeper) Run(stop <-chan struct{}) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	t := time.NewTicker(Tick)
	defer t.Stop()
	for {
		k.tick(ctx)
		select {
		case <-stop:
			return
		case <-t.C:
		case <-k.kick:
		}
	}
}

// State is what the keeper last found.
func (k *Keeper) State() State {
	if k == nil {
		return State{Source: SourceUnknown}
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.st
}

// SetConfig replaces what the panel decided (a node's keeper gets it with
// each state the panel sends); a change is acted on at once.
func (k *Keeper) SetConfig(c Config) {
	if k == nil {
		return
	}
	k.mu.Lock()
	changed := !k.cfg.equal(c)
	k.cfg = c
	k.mu.Unlock()
	if changed {
		select {
		case k.kick <- struct{}{}:
		default:
		}
	}
}

func (k *Keeper) config() Config {
	var c Config
	if k.cfgFn != nil {
		c = k.cfgFn()
	} else {
		k.mu.Lock()
		c = k.cfg
		k.mu.Unlock()
	}
	if k.envOff {
		c.Off = true
	}
	return c
}

// tick is one look at the clock: it reads the kernel, and when no time
// daemon has kept the clock for a while (and it is time to), reads the time
// from the sites and corrects the clock.
func (k *Keeper) tick(ctx context.Context) {
	cfg := k.config()
	now := k.now()
	ks, kerr := k.kernel.Status()
	shared := false
	defer func() { k.publish(now, ks, kerr, cfg, shared) }()
	if kerr != nil {
		return
	}
	if ks.Synced {
		if !k.unsynced.IsZero() && k.saidSync != "" {
			k.say(&k.saidSync, "ntp", "clock: NTP keeps this clock again; Dunvex leaves it alone")
		}
		k.unsynced, k.problem, k.detail, k.failures, k.saidCheck = time.Time{}, "", "", 0, ""
		return
	}
	if k.unsynced.IsZero() {
		k.unsynced = now
		if k.uptime() >= Grace {
			k.unsynced = now.Add(-Grace) // unsynchronized well after boot: no time daemon is about to fix it
		}
	}
	if cfg.Off {
		k.problem, k.detail = "", ""
		k.say(&k.saidSync, "off", "clock: NTP does not keep this clock and Dunvex's clock keeping is turned off")
		return
	}
	if now.Sub(k.unsynced) < Grace {
		return // just booted, or NTP only just lost it: the time daemon gets its chance first
	}
	if !k.lock.Hold() {
		shared = true // another Dunvex process on this machine keeps the clock
		return
	}
	k.say(&k.saidSync, "keep", "clock: NTP does not keep this clock (is UDP port 123 blocked?); Dunvex keeps it from HTTPS sites")
	if k.slewBy != 0 {
		if ks.Slewing != 0 && k.ours(now, ks.Slewing) {
			return // the slew Dunvex started still runs
		}
		k.slewBy, k.residual = 0, 0 // done (or replaced)
	}
	if ks.Slewing != 0 || abs(ks.Offset) > DeadBand {
		// something else corrects the clock (OpenNTPD, htpdate, ntpd without
		// the kernel's discipline): it is being kept, so leave it be
		k.say(&k.saidCheck, "busy", "clock: another program is correcting this clock; Dunvex leaves it alone")
		return
	}
	if !k.due(now) {
		return
	}
	k.lastTry = now
	start := time.Now()
	est, dom, res, err := k.measureAll(ctx, cfg)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		k.failures++
		k.problem, k.detail = classify(err, res)
		k.say(&k.saidCheck, "fail:"+k.problem, "clock: cannot check the time: %s", k.detail)
		return
	}
	// the clock may have changed while the sites were read: a time daemon got
	// through, something began to correct it, or someone set it
	if again, err := k.kernel.Status(); err == nil {
		ks = again
		if again.Synced || again.Slewing != 0 {
			return
		}
	}
	if wallJumped(start) {
		k.lastTry = time.Time{} // read again at the next tick
		return
	}
	k.failures, k.problem, k.detail = 0, "", ""
	k.good, k.margin, k.sites, k.domestic, k.kept, k.residual = now, est.Margin, est.Sites, dom, false, est.Offset
	k.correct(now, est)
}

// correct moves the clock by what the sites agreed on, when that is more
// than the reading can tell from right.
func (k *Keeper) correct(now time.Time, est Estimate) {
	off := est.Offset
	from := fmt.Sprintf("%d of %d HTTPS sites", est.Sites, est.Answered)
	if k.domestic {
		from += ", the country's own"
	}
	if abs(off) <= DeadBand+est.Margin {
		k.kept = true
		k.say(&k.saidCheck, "ok", "clock: within %s (±%s) of %s; nothing to correct", fmtAbs(off), fmtAbs(est.Margin), from)
		return
	}
	step := abs(off) > SlewLimit
	var err error
	if step {
		err = k.kernel.Step(off)
	} else {
		err = k.kernel.Slew(off)
	}
	if err != nil {
		k.problem, k.detail = ProblemKernel, err.Error()
		if errors.Is(err, os.ErrPermission) {
			k.problem = ProblemPermission
		}
		k.failures++
		k.say(&k.saidCheck, "fail:"+k.problem, "clock: the clock is %s %s (±%s, by %s) but cannot be set: %v", fmtAbs(off), behind(off), fmtAbs(est.Margin), from, err)
		return
	}
	k.kept = true
	k.adjustBy, k.stepped = off, step
	k.adjusts++
	verb := "slewing"
	if step {
		verb = "stepped"
		k.residual = 0
		// the wall clock moved: the times shown from it start again from the
		// new one (the intervals run on the monotonic clock, which a step
		// leaves alone)
		now = k.now()
		k.good, k.lastTry = now, now
	} else {
		k.slewBy, k.slewAt = off, now
	}
	k.adjustedAt = now
	k.logf("clock: %s the clock %s (it was %s %s, ±%s, by %s)", verb, fmtDur(off), fmtAbs(off), behind(off), fmtAbs(est.Margin), from)
	k.saidCheck = "adjusted" // the next reading that finds it right says so
}

// ours tells whether the slew still running is the one Dunvex started.
func (k *Keeper) ours(now time.Time, left time.Duration) bool {
	if k.slewBy == 0 || (left > 0) != (k.slewBy > 0) || abs(left) > abs(k.slewBy) {
		return false
	}
	// the kernel slews 0.5 ms a second: done by then, with room to spare
	return now.Sub(k.slewAt) <= abs(k.slewBy)*2000+2*Tick
}

// due tells whether it is time to read the sites again.
func (k *Keeper) due(now time.Time) bool {
	if k.lastTry.IsZero() {
		return true
	}
	wait := Resync
	if k.failures > 0 {
		wait = min(Retry<<min(k.failures-1, 4), Resync)
	}
	return now.Sub(k.lastTry) >= wait
}

// measureAll reads the sites abroad, then, when they do not settle it (out
// of reach in a shutdown, or in disagreement), the country's own as well.
func (k *Keeper) measureAll(ctx context.Context, cfg Config) (Estimate, bool, []Result, error) {
	ctx, cancel := context.WithTimeout(ctx, measureTimeout)
	defer cancel()
	foreign := cfg.Foreign
	if len(foreign) == 0 {
		foreign = DefaultSites
	}
	res := k.measure(ctx, foreign)
	est, err := combine(samplesOf(res))
	if err == nil || len(cfg.Domestic) == 0 || ctx.Err() != nil {
		return est, false, res, err
	}
	all := append(res, k.measure(ctx, cfg.Domestic)...)
	est, err = combine(samplesOf(all))
	return est, err == nil, all, err
}

// classify names why a reading failed, with the error behind it.
func classify(err error, res []Result) (string, string) {
	for _, r := range res {
		if r.Err != nil && isClockTLS(r.Err) {
			return ProblemTLSClock, clip(r.Site + ": " + r.Err.Error())
		}
	}
	answered, first := 0, ""
	for _, r := range res {
		if r.Err == nil {
			answered++
		} else if first == "" {
			first = r.Site + ": " + r.Err.Error()
		}
	}
	switch {
	case answered == 0:
		return ProblemUnreachable, clip(first)
	case errors.Is(err, errDisagree):
		return ProblemDisagree, clip(fmt.Sprintf("%v (%d of %d sites answered)", err, answered, len(res)))
	}
	return ProblemTooFew, clip(fmt.Sprintf("%v (%d of %d sites answered)", err, answered, len(res)))
}

// publish sets the state the panel sees.
func (k *Keeper) publish(now time.Time, ks KernelStatus, kerr error, cfg Config, shared bool) {
	var st State
	if shared {
		if s, ok := k.lock.Peek(); ok {
			st = s
			st.Off = cfg.Off
		} else {
			st = k.compose(now, ks, kerr, cfg)
		}
		st.Level = st.level()
	} else {
		st = k.compose(now, ks, kerr, cfg)
		st.Level = st.level()
		if kerr == nil && !ks.Synced && !cfg.Off && k.lock.Held() {
			k.lock.Publish(st)
		}
	}
	k.mu.Lock()
	k.st = st
	k.mu.Unlock()
}

// compose is the state from the kernel's view and what the keeper did.
func (k *Keeper) compose(now time.Time, ks KernelStatus, kerr error, cfg Config) State {
	st := State{Off: cfg.Off, Adjusts: k.adjusts}
	if !k.adjustedAt.IsZero() {
		st.AdjustedAt, st.AdjustMS, st.Stepped = k.adjustedAt.UnixMilli(), k.adjustBy.Milliseconds(), k.stepped
	}
	if !k.good.IsZero() {
		st.CheckedAt, st.Sites, st.Domestic = k.good.UnixMilli(), k.sites, k.domestic
	}
	switch {
	case kerr != nil:
		st.Source = SourceUnknown
		if !errors.Is(kerr, ErrUnsupported) {
			st.Problem, st.Detail = ProblemKernel, clip(kerr.Error())
		}
		return st
	case ks.Synced:
		st.Source, st.Known = SourceNTP, true
		st.OffsetMS, st.MarginMS = ks.Offset.Milliseconds(), ks.EstError.Milliseconds()
		return st
	}
	st.Source = SourceUnsynced
	st.Problem, st.Detail = k.problem, k.detail
	if !k.good.IsZero() && now.Sub(k.good) <= Valid {
		st.Known = true
		st.OffsetMS, st.MarginMS = k.current(ks).Milliseconds(), k.margin.Milliseconds()
		if k.kept && !cfg.Off {
			st.Source = SourceHTTPS
		}
	}
	if st.Source == SourceUnsynced && !cfg.Off && st.Problem == "" && !k.unsynced.IsZero() && now.Sub(k.unsynced) < Grace {
		st.Waiting = true
	}
	return st
}

// current is how far off the clock is now: what a slew still has to move
// it, or what the last reading left.
func (k *Keeper) current(ks KernelStatus) time.Duration {
	if k.slewBy != 0 && ks.Slewing != 0 {
		return ks.Slewing
	}
	return k.residual
}

// say logs a line when what it says differs from what was said last.
func (k *Keeper) say(last *string, key, format string, args ...any) {
	if *last == key {
		return
	}
	*last = key
	k.logf(format, args...)
}

// wallJumped tells whether the wall clock moved apart from the monotonic one
// since start: someone set the clock.
func wallJumped(start time.Time) bool {
	end := time.Now()
	d := end.Round(0).Sub(start.Round(0)) - end.Sub(start)
	return abs(d) > jumpLimit
}

func abs(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

// fmtDur writes an offset with its sign, to the millisecond.
func fmtDur(d time.Duration) string {
	sign := "+"
	if d < 0 {
		sign = "-"
	}
	return sign + abs(d).Round(time.Millisecond).String()
}

func fmtAbs(d time.Duration) string { return abs(d).Round(time.Millisecond).String() }

// behind says which way an offset (true time − the clock) puts the clock.
func behind(off time.Duration) string {
	if off < 0 {
		return "ahead"
	}
	return "behind"
}

func clip(s string) string {
	if len(s) > 300 {
		return s[:300] + "…"
	}
	return s
}
