package server

import (
	"cmp"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/backup"
	"github.com/pedramrj/dunvex/internal/coremgr"
	"github.com/pedramrj/dunvex/internal/coretest"
	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/ghtest"
	"github.com/pedramrj/dunvex/internal/i18n"
	"github.com/pedramrj/dunvex/internal/jobs"
	"github.com/pedramrj/dunvex/internal/node"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/regions"
	"github.com/pedramrj/dunvex/internal/selfupdate"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
)

// Four in the morning is what the owner's clock on the wall says.
func TestFourOClock(t *testing.T) {
	at := func(zone, s string) time.Time {
		v, err := time.ParseInLocation("2006-01-02 15:04:05", s, i18n.Location(zone))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, c := range []struct{ zone, now, next string }{
		{"Asia/Tehran", "2026-12-30 03:59:59", "2026-12-30T00:30:00Z"},
		{"Asia/Tehran", "2026-12-30 04:00:00", "2026-12-31T00:30:00Z"}, // it is under way
		{"Asia/Tehran", "2026-12-30 12:00:00", "2026-12-31T00:30:00Z"},
		{"Asia/Shanghai", "2026-12-30 12:00:00", "2026-12-30T20:00:00Z"},
		{"Europe/Berlin", "2026-03-28 12:00:00", "2026-03-29T02:00:00Z"}, // summer time begins in that night
		{"Europe/Berlin", "2026-10-24 12:00:00", "2026-10-25T03:00:00Z"}, // and ends
	} {
		now := at(c.zone, c.now)
		if got := nextFour(now, i18n.Location(c.zone)).UTC().Format(time.RFC3339); got != c.next {
			t.Errorf("after %s in %s comes %s, want %s", c.now, c.zone, got, c.next)
		}
	}
	tehran := i18n.Location("Asia/Tehran")
	for _, c := range []struct {
		last, now string
		want      bool
	}{
		{"2026-12-30 03:59:30", "2026-12-30 04:00:00", true},
		{"2026-12-30 04:00:00", "2026-12-30 04:01:00", false}, // once a night
		{"2026-12-30 03:58:00", "2026-12-30 04:03:00", true},  // a machine under load
		{"2026-12-30 01:00:00", "2026-12-30 09:00:00", false}, // it slept through the night: the next one, never by day
		{"2026-12-30 14:00:00", "2026-12-30 14:01:00", false},
	} {
		if got := struckFour(at("Asia/Tehran", c.last), at("Asia/Tehran", c.now), tehran); got != c.want {
			t.Errorf("from %s to %s: %v", c.last, c.now, got)
		}
	}

	// no time zone chosen: that of the country the panel serves
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	srv := &Server{St: st}
	st.SetSetting(store.SettingDefaultTZ, "") // as the settings page keeps it when none is chosen
	for _, p := range regions.All() {
		st.SetSetting(regions.ServedKey, p.Code)
		st.SetSetting(regions.DefaultKey, p.Code)
		if z := srv.ownerZone(); z == time.UTC {
			t.Errorf("%s has no time zone", p.Code)
		}
	}
	st.SetSetting(store.SettingDefaultTZ, "Europe/Moscow")
	if z := srv.ownerZone(); z.String() != "Europe/Moscow" {
		t.Errorf("the owner chose Moscow's time: %s", z)
	}
}

// night is a panel on v1.47.0 with a made-up GitHub, a clock of the test's own
// and a program that may be replaced.
type night struct {
	*Server
	hub      *ghtest.Hub
	exe      string
	at       hands // what its clock says
	restarts atomic.Int32

	order   sync.Mutex
	asked   []string // the servers that an update was sent to, in that order
	updated []string // those that took it, in that order
	proving *aServer // the one that still has to prove itself
	fetched []string // the servers that were asked to fetch something from GitHub
	cores   []string // the servers that were asked to fetch their cores again
}

// hands are those of the test's clock. A look at GitHub in the background reads
// them while the night moves them on.
type hands struct {
	mu sync.Mutex
	t  time.Time
}

func (h *hands) now() time.Time {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.t
}

func (h *hands) set(t time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.t = t
}

func (h *hands) add(d time.Duration) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.t = h.t.Add(d)
}

func newNight(t *testing.T) *night {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	st.SetSetting(store.SettingDefaultTZ, "Asia/Tehran")
	tools := t.TempDir()
	coretest.Put(t, tools, "pg_dump", "17", "")
	t.Setenv("DUNVEX_PG_BIN", tools)
	n := &night{hub: github(t, "v1.47.0")}
	n.at.set(time.Date(2026, 12, 29, 21, 0, 0, 0, i18n.Location("Asia/Tehran")))
	n.exe = coretest.Put(t, filepath.Join(dir, "program"), "dunvex", "v1.47.0", "")
	selfupdate.Program = n.exe
	t.Cleanup(func() { selfupdate.Program = "" })
	n.Server = &Server{Home: dir, Version: "v1.47.0", St: st, Sys: sysinfo.NewOfflineSampler(), Restart: func() { n.restarts.Add(1) }}
	n.Server.Mgr = engine.NewManager(st, filepath.Join(dir, "bin"), filepath.Join(dir, "run"), func() protocol.Env { return n.Env() })
	n.roll.now = func() time.Time { return n.at.now() }
	n.roll.wait = func(ctx context.Context, d time.Duration) bool { n.at.add(d); return ctx.Err() == nil }
	return n
}

// out publishes and signs a version whose program does what fault says.
func (n *night) out(t *testing.T, version, fault string) {
	n.hub.Publish(version, coretest.Program(t, version, fault), []string{runtime.GOOS + "/" + runtime.GOARCH}, nil)
	n.hub.Sign(version)
}

// until lets the clock run on, minute by minute, until it says hour:minute.
func (n *night) until(hour, minute int) {
	end := time.Date(n.at.now().Year(), n.at.now().Month(), n.at.now().Day(), hour, minute, 0, 0, n.at.now().Location())
	if !end.After(n.at.now()) {
		end = end.AddDate(0, 0, 1)
	}
	for last := n.at.now(); n.at.now().Before(end); {
		n.at.add(time.Minute)
		last = n.tick(context.Background(), last)
	}
}

func (n *night) said(kind string) string {
	var b strings.Builder
	for _, e := range n.St.Events(50) {
		if e.Kind == kind {
			b.WriteString(e.Message + "\n")
		}
	}
	return b.String()
}

// farHub is a GitHub that is filtered: the way there breaks off, each time at
// another port. After opens is over, it answers.
type farHub struct {
	port  atomic.Int32
	opens func(*http.Request) bool
	hub   http.RoundTripper
}

func (f *farHub) RoundTrip(r *http.Request) (*http.Response, error) {
	if f.opens != nil && f.opens(r) {
		return f.hub.RoundTrip(r)
	}
	return nil, fmt.Errorf("read tcp 10.0.0.1:%d->140.82.121.%d:443: read: connection reset by peer", 40000+f.port.Add(1), f.port.Load()%9)
}

// A panel that cannot reach GitHub says so once, in one sentence without an
// address, then after a week with the way out, and then every week. Which
// address did not answer is another one every night, and stands in the log.
func TestNightsWithoutGitHub(t *testing.T) {
	const first, week = "nightly update: GitHub could not be reached\n", "nightly update: this panel has not been able to get new versions from GitHub for a week\n"
	n := newNight(t)
	n.out(t, "v1.47.0", "")
	far := &farHub{hub: n.hub}
	coremgr.Direct = far
	night := func() string {
		n.at.set(time.Date(n.at.now().Year(), n.at.now().Month(), n.at.now().Day()+1, nightAt, 0, 0, 0, n.at.now().Location()))
		before := n.said("update")
		n.night(context.Background())
		return strings.TrimSuffix(n.said("update"), before)
	}
	for i := 1; i <= 15; i++ {
		want := map[int]string{1: first, 7: week, 14: week}[i]
		if got := night(); got != want {
			t.Errorf("night %d says %q, want %q", i, got, want)
		}
	}
	far.opens = func(*http.Request) bool { return true }
	if got := night(); got != "" { // and there is nothing new
		t.Errorf("it is open again: %q", got)
	}
	far.opens = nil
	if got := night(); got != first {
		t.Errorf("closed again: %q", got)
	}
	if _, err := n.rollOut(context.Background(), "boss"); err == nil || err.Error() != "GitHub could not be reached" {
		t.Errorf("the button hears %v", err)
	}
	if _, _, err := n.latestRelease(true); err != "GitHub could not be reached" {
		t.Errorf("the page says %q", err)
	}

	// its pages open, and its files do not
	far.opens = func(r *http.Request) bool { return !strings.Contains(r.URL.Path, ".tar.gz") }
	night() // it counts from here on
	n.out(t, "v1.48.0", "")
	if got := night(); got != "nightly update: Dunvex v1.48.0 was not installed: GitHub could not be reached\n" {
		t.Errorf("the files do not come: %q", got)
	}
	if got := night(); got != "" {
		t.Errorf("the night after: %q", got)
	}

	// what else there is to say is not told twice either
	berlin := []nodeUpdateResult{{Name: "Berlin", Error: "the program did not arrive"}}
	n.St.SetSetting(blindSetting, "")
	before := n.said("update")
	for range 3 {
		n.report(nightly, false, berlin, coremgr.ErrOutOfReach)
	}
	if got := strings.TrimSuffix(n.said("update"), before); got != "nightly update: GitHub could not be reached; the update of Berlin failed: the program did not arrive\n" {
		t.Errorf("three nights with a server: %q", got)
	}
}

// The cores that come with a version, or that a night still fetches, stand in
// the one line of that night. They are no fault, so nobody is woken.
func TestCoresOfTheNight(t *testing.T) {
	n := newNight(t)
	n.out(t, "v1.47.0", "")
	took := []string{"sing-box 1.14.2", "xray 26.11.9"}
	n.St.SetSettings(map[string]string{pendingNodesSetting: "v1.47.0", updateBySetting: nightly})
	NewCores(n.St, "v1.47.0", took)
	if got := n.said("update") + n.said("core"); got != "" {
		t.Errorf("too early: %q", got)
	}
	n.report(nightly, true, nil, nil)
	n.report("boss", true, nil, nil) // once
	if got := n.said("update"); got != "boss: Dunvex v1.47.0 is on this server\nnightly update: Dunvex v1.47.0 is on this server; new cores here: sing-box 1.14.2, xray 26.11.9\n" {
		t.Errorf("the cores of a version: %q", got)
	}
	n.St.SetSetting(pendingNodesSetting, "")
	NewCores(n.St, "v1.47.0", took[:1]) // the version came by hand: no other line follows
	if got := n.said("update"); !strings.HasPrefix(got, "new cores here: sing-box 1.14.2\n") {
		t.Errorf("by hand: %q", got)
	}

	// one that did not come with the version comes the next night
	is := coremgr.CoreVersion("xray")
	xray := coretest.Put(t, n.Mgr.Xray.BinDir, "xray", "26.9.30", "")
	coretest.Lay(t, n.Mgr.Xray.BinDir, "v1.47.0", "xray", is, "")
	n.at.set(time.Date(2026, 12, 30, nightAt, 0, 0, 0, n.at.now().Location()))
	n.night(context.Background())
	if got := n.said("update"); coretest.Version(xray) != is || !strings.HasPrefix(got, "nightly update: new cores here: xray "+is+"\n") || n.said("core") != "" {
		t.Errorf("Xray %s is in use, and it says %q %q", coretest.Version(xray), got, n.said("core"))
	}
}

// A server that could not fetch its cores is asked every night to try again.
func TestServersFetchTheirCoresAgain(t *testing.T) {
	n := newNight(t)
	n.out(t, "v1.47.0", "")
	for name, old := range map[string]bool{"Berlin": true, "Paris": false, "Vienna": true, "Tehran": true} {
		role := store.RoleServer
		if name == "Tehran" {
			role = store.RoleRelay
		}
		x := n.server(t, name, role, "v1.47.0")
		x.old, x.gone = old, name == "Vienna"
	}
	n.Server.hub().round()
	for i := 1; i <= 2; i++ {
		n.at.set(time.Date(2026, 12, 29+i, nightAt, 0, 0, 0, n.at.now().Location()))
		n.night(context.Background())
		got := slices.Sorted(slices.Values(n.cores))
		want := slices.Sorted(slices.Values(slices.Repeat([]string{"Berlin", "Tehran"}, i)))
		if !slices.Equal(got, want) {
			t.Errorf("after night %d the cores were asked of %v, want %v", i, got, want)
		}
	}
}

func updates(s *Server) (n int) {
	for _, r := range s.backups().Runs() {
		if r.Reason == backup.ReasonUpdate && r.Error == "" {
			n++
		}
	}
	return n
}

// The night: in the evening the new version is fetched and tried while
// everybody goes on, and at four only the change is left.
func TestNightlyUpdate(t *testing.T) {
	n := newNight(t)
	n.until(22, 0)
	if n.restarts.Load() != 0 {
		t.Fatal("there was nothing to update to")
	}
	n.out(t, "v1.48.0", "")
	n.until(3, 59)
	next := strings.TrimSuffix(n.exe, ".exe") + ".next" + filepath.Ext(n.exe)
	for i := 0; i < 100 && coretest.Version(next) != "v1.48.0"; i++ {
		time.Sleep(50 * time.Millisecond) // it is fetched while the clock goes on
	}
	if got := coretest.Version(next); got != "v1.48.0" {
		t.Errorf("a minute to four, ready is %q", got)
	}
	if n.restarts.Load() != 0 || coretest.Version(n.exe) != "v1.47.0" || updates(n.Server) != 0 {
		t.Error("it was changed before four")
	}
	n.until(4, 0)
	if n.restarts.Load() != 1 || coretest.Version(n.exe) != "v1.48.0" || updates(n.Server) != 1 {
		t.Errorf("at four: %d restarts, the program is %s, %d backups; %s", n.restarts.Load(), coretest.Version(n.exe), updates(n.Server), n.said("update"))
	}
	if m := selfupdate.Pending(); m == nil || m.To != "v1.48.0" {
		t.Errorf("it has nothing to prove: %+v", m)
	}
	if n.St.GetSetting(pendingNodesSetting, "") != "v1.48.0" || n.St.GetSetting(updateBySetting, "") != nightly {
		t.Error("the other servers will not follow")
	}
}

// A disk without room stops an update before it writes anything, and people
// hear one sentence, once. Where the room ends in between, what was fetched
// goes. With room again, the next night brings the version.
func TestNoRoomAtNight(t *testing.T) {
	n := newNight(t)
	n.out(t, "v1.47.0", "")
	n.out(t, "v1.48.0", "")
	free, was := int64(105<<20), selfupdate.Disk
	selfupdate.Disk = func(string) (string, int64, bool) { return "one", free, true }
	t.Cleanup(func() { selfupdate.Disk = was })
	night := func() {
		n.at.set(time.Date(n.at.now().Year(), n.at.now().Month(), n.at.now().Day()+1, nightAt, 0, 0, 0, n.at.now().Location()))
		n.night(context.Background())
	}
	const full = "nightly update: Dunvex v1.48.0 was not installed: there is not enough room on the disk\n"
	left := func() (files []string) {
		es, _ := os.ReadDir(filepath.Dir(n.exe))
		for _, e := range es {
			files = append(files, e.Name())
		}
		if _, err := os.Stat(filepath.Join(n.Home, "bin", "next")); err == nil {
			files = append(files, "cores")
		}
		return files
	}
	os.Truncate(n.exe, 20<<20)
	for range 2 {
		if night(); n.restarts.Load() != 0 {
			t.Fatal("it was installed where there is no room for it")
		}
	}
	if s := n.said("update"); s != full || updates(n.Server) != 0 || len(left()) != 1 {
		t.Errorf("said: %q, %d backups, and there lies %v", s, updates(n.Server), left())
	}

	free = 1 << 30
	tools := os.Getenv("DUNVEX_PG_BIN")
	coretest.Put(t, tools, "pg_dump", "17", "could not write to file: No space left on device")
	os.MkdirAll(filepath.Join(n.Home, "bin", "next"), 0o755)
	n.St.SetSetting(nightSaidSetting, "")
	night()
	if s := strings.TrimSuffix(n.said("update"), full); s != full || len(left()) != 1 || n.restarts.Load() != 0 {
		t.Errorf("the backup found no room: said %q, and there lies %v", s, left())
	}

	coretest.Put(t, tools, "pg_dump", "17", "")
	if night(); n.restarts.Load() != 1 || coretest.Version(n.exe) != "v1.48.0" {
		t.Errorf("with room again: %s, said %s", coretest.Version(n.exe), n.said("update"))
	}
}

// A version that comes out during the day waits for the night, and a server
// that was off at four waits for the next one. The owner's button does not.
func TestNeverByDay(t *testing.T) {
	n := newNight(t)
	n.at.set(time.Date(2026, 12, 30, 4, 5, 0, 0, i18n.Location("Asia/Tehran")))
	n.out(t, "v1.48.0", "")
	n.until(23, 0)
	if n.restarts.Load() != 0 {
		t.Fatal("it was updated by day")
	}
	if res, err := n.rollOut(context.Background(), "boss"); err != nil || res.Version != "v1.48.0" || coretest.Version(n.exe) != "v1.48.0" {
		t.Errorf("the button: %+v %v, the program is %s", res, err, coretest.Version(n.exe))
	}
}

// aServer is another server of the panel, made up: it answers as one does.
type aServer struct {
	*store.Node
	mu      sync.Mutex
	version string
	gone    bool             // it does not answer
	dies    bool             // it takes the new version and does not come back
	spoils  *atomic.Int32    // the new version spoils this config there
	sent    string           // the panel sent it back, because
	proves  int              // how often it is asked until its new version has proved itself
	fails   string           // and then it goes back by itself, because
	back    *selfupdate.Back // what it says about that
	early   bool             // another server was updated while it still had to prove itself
	blocked bool             // it cannot reach GitHub
	arch    string           // its system ("": the panel's)
	got     string           // the program that the panel sent
	refuses string           // it does not take the program, because
	breaks  bool             // the connection breaks off while the program is on its way
	mute    bool             // it takes the program, and its answer gets lost
	once    bool             // it refuses only once
	stale   int              // how often it is still seen as it was before the update
	next    string           // and then it runs this
	old     bool             // it still has a core from before
}

func (n *night) server(t *testing.T, name, role, version string) *aServer {
	t.Helper()
	x := &aServer{version: version}
	cert, print, err := node.LoadOrCreateCert(t.TempDir(), "agent", "dunvex-node")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		x.mu.Lock()
		defer x.mu.Unlock()
		if x.gone {
			http.Error(w, "{}", 500)
			return
		}
		switch r.URL.Path {
		case "/update":
			n.order.Lock()
			n.asked = append(n.asked, name)
			n.order.Unlock()
			if x.breaks {
				io.CopyN(io.Discard, r.Body, 1<<20)
				panic(http.ErrAbortHandler)
			}
			body, _ := io.ReadAll(r.Body)
			if x.refuses != "" {
				w.WriteHeader(422)
				json.NewEncoder(w).Encode(map[string]string{"error": x.refuses})
				if x.once {
					x.refuses = ""
				}
				return
			}
			version := r.Header.Get("X-Dunvex-Version")
			if version != "" {
				x.got = string(body)
			} else { // it is to fetch the program itself
				var in struct{ Version string }
				json.Unmarshal(body, &in)
				if version = in.Version; x.blocked {
					w.WriteHeader(502)
					json.NewEncoder(w).Encode(map[string]string{"error": "could not download Dunvex " + version + ": i/o timeout"})
					return
				}
			}
			if x.next = version; x.stale == 0 {
				x.version, x.next, x.back = version, "", nil
			}
			x.gone = x.dies
			if x.spoils != nil {
				x.spoils.Store(always)
			}
			n.order.Lock()
			n.updated = append(n.updated, name)
			if n.proving != nil {
				n.proving.early = true
			}
			if x.proves > 0 {
				n.proving = x
			}
			n.order.Unlock()
			if x.mute {
				panic(http.ErrAbortHandler)
			}
			json.NewEncoder(w).Encode(map[string]string{"version": version})
		case "/cores":
			n.order.Lock()
			n.cores = append(n.cores, name)
			n.order.Unlock()
			io.WriteString(w, "{}")
		case "/fetch":
			n.order.Lock()
			n.fetched = append(n.fetched, name)
			n.order.Unlock()
			if x.blocked {
				http.Error(w, "i/o timeout", 502)
				return
			}
			n.hub.Pass(w, r)
		case "/back":
			var in struct{ Why string }
			json.NewDecoder(r.Body).Decode(&in)
			x.version, x.sent = "v1.47.0", in.Why
			if x.spoils != nil {
				x.spoils.Store(0)
			}
			io.WriteString(w, "{}")
		case "/status", "/state":
			if x.next != "" {
				if x.stale--; x.stale <= 0 {
					x.version, x.next, x.back = x.next, "", nil
				}
			}
			if x.proves > 0 && x.version == "v1.48.0" {
				if x.proves--; x.proves == 0 {
					n.order.Lock()
					n.proving = nil
					n.order.Unlock()
					if x.fails != "" {
						x.version, x.back = "v1.47.0", &selfupdate.Back{Version: "v1.48.0", To: "v1.47.0", Why: x.fails, At: time.Now().Unix()}
					}
				}
			}
			cores := []engine.Status{{Name: "xray", Installed: true, Version: "26.9.30", Old: x.old}, {Name: "sing-box", Installed: true, Version: "1.14.2"}}
			json.NewEncoder(w).Encode(node.Status{Cores: cores, Version: x.version, OS: runtime.GOOS, Arch: cmp.Or(x.arch, runtime.GOARCH), Time: time.Now().Unix(), Proving: x.proves > 0 && x.version == "v1.48.0", Back: x.back})
		default:
			io.WriteString(w, "{}")
		}
	}))
	ts.TLS = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13}
	ts.StartTLS()
	t.Cleanup(ts.Close)
	x.Node = &store.Node{Name: name, Address: "127.0.0.1", AgentPort: ts.Listener.Addr().(*net.TCPAddr).Port, Fingerprint: print, Enabled: true, Role: role}
	if err := n.St.CreateNode(x.Node); err != nil {
		t.Fatal(err)
	}
	return x
}

func (x *aServer) runs() string {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.version
}

// servers is a panel that runs the newest release, with servers that do not
// yet. The last of them cannot be reached.
func servers(t *testing.T) (n *night, all map[string]*aServer) {
	n = newNight(t)
	n.Version, coremgr.Running = "v1.48.0", "v1.48.0"
	coretest.Put(t, filepath.Dir(n.exe), "dunvex", "v1.48.0", "")
	n.out(t, "v1.48.0", "")
	all = map[string]*aServer{}
	for _, name := range []string{"Tehran", "Frankfurt", "Shiraz", "Helsinki", "Vienna"} {
		role := store.RoleServer
		if name == "Tehran" || name == "Shiraz" {
			role = store.RoleRelay
		}
		all[name] = n.server(t, name, role, "v1.47.0")
	}
	all["Vienna"].gone = true
	n.Server.hub().round()
	// the panel looks at its servers all the time
	stop := make(chan struct{})
	t.Cleanup(func() { close(stop) })
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(20 * time.Millisecond):
				n.Server.hub().round()
			}
		}
	}()
	wait := n.roll.wait
	n.roll.wait = func(ctx context.Context, d time.Duration) bool {
		time.Sleep(50 * time.Millisecond)
		return wait(ctx, d)
	}
	return n, all
}

// At night the other servers come to the panel's version: one alone first, and
// the relays inside the country after a server abroad runs it.
func TestServersAtNight(t *testing.T) {
	n, all := servers(t)
	n.until(4, 0)
	if got := strings.Join(n.updated, " "); got != "Frankfurt Helsinki Tehran Shiraz" {
		t.Errorf("updated in this order: %s", got)
	}
	if s := n.said("update"); s != "nightly update: Dunvex v1.48.0 is on Frankfurt, Helsinki, Tehran, Shiraz; not in reach: Vienna\n" {
		t.Errorf("said: %s", s)
	}
	// Vienna was away: it gets the version the next night, not by day
	all["Vienna"].mu.Lock()
	all["Vienna"].gone = false
	all["Vienna"].mu.Unlock()
	n.until(3, 59)
	if v := all["Vienna"].runs(); v != "v1.47.0" {
		t.Errorf("by day Vienna came to %s", v)
	}
	n.until(4, 0)
	if v := all["Vienna"].runs(); v != "v1.48.0" {
		t.Errorf("the next night Vienna runs %s", v)
	}
}

// Where the first server does not come back, nobody else is touched; where a
// relay does not, no other relay is.
func TestOneDoesNotComeBack(t *testing.T) {
	n, all := servers(t)
	all["Frankfurt"].dies = true
	n.until(4, 0)
	if got := strings.Join(n.updated, " "); got != "Frankfurt" {
		t.Errorf("updated: %s", got)
	}
	if s := n.said("update"); s != "nightly update: the update of Frankfurt failed: it did not come back on v1.48.0 within 9m0s; so it was not sent to Helsinki, Tehran, Shiraz; not in reach: Vienna\n" {
		t.Errorf("said: %s", s)
	}

	n, all = servers(t)
	all["Tehran"].dies = true
	n.until(4, 0)
	if got := strings.Join(n.updated, " "); got != "Frankfurt Helsinki Tehran" {
		t.Errorf("updated: %s", got)
	}
}

// A server that cannot take the program says nothing about the version: it is
// named with its reason, and all the others get the version. With the next
// version it is the last in line.
func TestAServerThatCannotTakeIt(t *testing.T) {
	const full = "cannot write the new binary: write /usr/local/bin/dunvex.update: no space left on device" // as v1.46.2 says it
	for _, c := range []struct{ name, next string }{
		{"Frankfurt", "Helsinki Frankfurt Tehran Shiraz"},
		{"Tehran", "Frankfurt Helsinki Shiraz Tehran"},
	} {
		n, all := servers(t)
		all[c.name].refuses = full
		n.until(4, 0)
		for name, x := range all {
			if v := x.runs(); name != c.name && name != "Vienna" && v != "v1.48.0" {
				t.Errorf("%s stays on %s, because %s cannot take the program", name, v, c.name)
			}
		}
		if s := n.said("update"); !strings.Contains(s, "; the update of "+c.name+" failed: there is not enough room on the disk; not in reach: Vienna\n") {
			t.Errorf("said: %s", s)
		}

		n.Version, coremgr.Running, n.asked = "v1.49.0", "v1.49.0", nil
		n.out(t, "v1.49.0", "")
		n.until(4, 0)
		if got := strings.Join(n.asked, " "); got != c.next {
			t.Errorf("the next version was sent to %s, want %s", got, c.next)
		}
	}
}

// The same holds where the program does not arrive. Where only the answer got
// lost, the server may have the new version, and it has to prove itself.
func TestTheConnectionBreaksOff(t *testing.T) {
	n, all := servers(t)
	n.SelfBinary = func() ([]byte, error) { return make([]byte, 64<<20), nil }
	all["Frankfurt"].breaks = true
	n.until(4, 0)
	if got := strings.Join(n.updated, " "); got != "Helsinki Tehran Shiraz" {
		t.Errorf("without Frankfurt: %s", got)
	}
	if s := n.said("update"); !strings.Contains(s, "the update of Frankfurt failed: ") || strings.Contains(s, "127.0.0.1") {
		t.Errorf("said: %s", s)
	}

	n, all = servers(t)
	all["Frankfurt"].mute = true
	n.until(4, 0)
	if s := n.said("update"); !strings.Contains(s, "is on Frankfurt, Helsinki, Tehran, Shiraz") {
		t.Errorf("Frankfurt runs %s, and it said: %s", all["Frankfurt"].runs(), s)
	}

	n, all = servers(t)
	all["Frankfurt"].mute, all["Frankfurt"].dies = true, true
	n.until(4, 0)
	if s := n.said("update"); !strings.Contains(s, "it did not come back on v1.48.0 within 9m0s; so it was not sent to Helsinki, Tehran, Shiraz") {
		t.Errorf("updated %v, and it said: %s", n.updated, s)
	}
}

// The button tries a version again that did not work on a server. What the
// server says about the time before is no answer to this one.
func TestTheButtonTriesAgain(t *testing.T) {
	before := &selfupdate.Back{Version: "v1.48.0", To: "v1.47.0", Why: "sing-box does not run", At: 100}
	press := func(n *night) {
		n.Server.hub().round()
		n.report("boss", false, n.updateBehind(context.Background(), "boss"), nil)
	}
	n, all := servers(t)
	all["Frankfurt"].back, all["Frankfurt"].stale = before, 20
	press(n)
	if s := n.said("update"); !strings.Contains(s, "is on Frankfurt, Helsinki, Tehran, Shiraz") {
		t.Errorf("Frankfurt runs %s, and it said: %s", all["Frankfurt"].runs(), s)
	}

	n, all = servers(t) // and it fails again
	all["Frankfurt"].back, all["Frankfurt"].stale, all["Frankfurt"].proves, all["Frankfurt"].fails = before, 20, 30, "xray does not run"
	press(n)
	if s := n.said("update"); !strings.Contains(s, "did not work on Frankfurt, so v1.47.0 is back: xray does not run") || len(n.asked) != 1 {
		t.Errorf("sent to %v, and it said: %s", n.asked, s)
	}
}

// After the button, the queue goes on where the version never got to, and
// nowhere else. It says that a version is somewhere once it has proved itself.
func TestTheQueueAfterTheButton(t *testing.T) {
	press := func(prepare func(*aServer)) (n *night, helsinki *aServer, task jobs.Task) {
		n, all := servers(t)
		_, tasks := n.JobList(nil)
		runner, err := jobs.Start(context.Background(), n.St.DSN(), n.St.DB, nil, tasks)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(runner.Stop)
		n.Jobs = runner
		for _, x := range tasks {
			if x.Name == "node.update" {
				task = x
			}
		}
		prepare(all["Helsinki"])
		n.updateBehind(context.Background(), "boss")
		return n, all["Helsinki"], task
	}

	early := make(chan bool, 1)
	n, helsinki, _ := press(func(x *aServer) {
		x.refuses, x.once, x.proves = "the binary was damaged on the way (checksum mismatch)", true, 30
		x.Node.Role = store.RoleServer
	})
	n.St.OnLog = func(kind, msg string) {
		if kind == "update" && strings.Contains(msg, "boss: Dunvex v1.48.0 is on Helsinki") {
			helsinki.mu.Lock()
			early <- helsinki.proves > 0
			helsinki.mu.Unlock()
		}
	}
	select {
	case e := <-early:
		if e {
			t.Error("it said that the version is on Helsinki before that was certain")
		}
	case <-time.After(time.Minute):
		t.Errorf("Helsinki runs %s, and it said: %s", helsinki.runs(), n.said("update"))
	}

	n, helsinki, task := press(func(x *aServer) { x.proves, x.fails = 30, "sing-box does not run" })
	var queued int
	n.St.DB.QueryRow("SELECT count(*) FROM river_job WHERE kind = 'dunvex.task'").Scan(&queued)
	payload, _ := json.Marshal(nodeUpdateJob{Node: helsinki.ID, Who: "boss"})
	if err := task.Run(context.Background(), payload); err != nil || queued != 0 {
		t.Errorf("a server that went back: %d in the queue, the task says %v", queued, err)
	}
	if asked := strings.Count(strings.Join(n.asked, " "), "Helsinki"); asked != 1 || n.said("update") != "" {
		t.Errorf("it got the version %d times, and it said: %s", asked, n.said("update"))
	}
}

// The button of one server answers as soon as that has the program. How it
// went stands in the events, once that is certain.
func TestTheButtonOfOneServer(t *testing.T) {
	n, all := servers(t)
	press := func(name string) int {
		r, w := httptest.NewRequest("POST", "/", nil), httptest.NewRecorder()
		r.SetPathValue("id", strconv.FormatInt(all[name].ID, 10))
		n.updateNodeVersion(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, &store.Admin{Username: "boss"})))
		return w.Code
	}
	hears := func(want string) {
		t.Helper()
		for i := 0; i < 600 && !strings.Contains(n.said("update"), want); i++ {
			time.Sleep(50 * time.Millisecond)
		}
		if s := n.said("update"); !strings.Contains(s, want) {
			t.Errorf("said: %q, want %q", s, want)
		}
	}
	x := all["Frankfurt"]
	x.proves, x.fails = 30, "sing-box does not run"
	if code := press("Frankfurt"); code != 200 || n.said("update") != "" {
		t.Errorf("answered %d, and it said already: %s", code, n.said("update"))
	}
	hears("boss: Dunvex v1.48.0 did not work on Frankfurt, so v1.47.0 is back: sing-box does not run")
	if failedUpdates(n.St)[x.ID].Version != "v1.48.0" {
		t.Error("the next night would try it there again")
	}
	if code := press("Helsinki"); code != 200 {
		t.Errorf("answered %d", code)
	}
	hears("boss: Dunvex v1.48.0 is on Helsinki")
	all["Tehran"].refuses = "no space left on device"
	if code := press("Tehran"); code != 400 {
		t.Errorf("a server that refuses it: answered %d", code)
	}
	hears("boss: the update of Tehran failed: there is not enough room on the disk")
}

// Who follows is noted before the program changes, so a panel that is cut off
// right after that still knows it. Where the program stays, nobody follows.
func TestWhoFollowsIsNotedFirst(t *testing.T) {
	n := newNight(t)
	n.out(t, "v1.48.0", "")
	for _, q := range []string{
		"CREATE FUNCTION cut() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'cut off'; END $$",
		"CREATE TRIGGER cut BEFORE INSERT OR UPDATE ON settings FOR EACH ROW WHEN (NEW.key = '" + pendingNodesSetting + "' AND NEW.value <> '') EXECUTE FUNCTION cut()",
	} {
		if _, err := n.St.DB.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := n.rollOut(context.Background(), "boss"); err == nil || coretest.Version(n.exe) != "v1.47.0" {
		t.Errorf("nobody would follow, and here runs %s: %v", coretest.Version(n.exe), err)
	}
	n.St.DB.Exec("DROP TRIGGER cut ON settings")

	if err := os.MkdirAll(filepath.Join(n.exe+".previous", "full"), 0o755); err != nil { // the change fails
		t.Fatal(err)
	}
	if _, err := n.rollOut(context.Background(), "boss"); err == nil || coretest.Version(n.exe) != "v1.47.0" || n.St.GetSetting(pendingNodesSetting, "") != "" {
		t.Errorf("here runs %s, and %q would follow it: %v", coretest.Version(n.exe), n.St.GetSetting(pendingNodesSetting, ""), err)
	}
}

// A panel that is cut off while its servers update goes on where it was: it
// asks nobody twice, and in the end it names them all.
func TestThePanelIsCutOffInBetween(t *testing.T) {
	start := func(prepare func(all map[string]*aServer)) (n *night, all map[string]*aServer, cutOff func(when func() bool)) {
		n, all = servers(t)
		n.at.set(time.Date(2026, 12, 30, 4, 1, 0, 0, i18n.Location("Asia/Tehran")))
		n.St.SetSettings(map[string]string{pendingNodesSetting: "v1.48.0", updateBySetting: nightly})
		prepare(all)
		return n, all, func(when func() bool) {
			t.Helper()
			stop := make(chan struct{})
			go func() {
				for !when() {
					time.Sleep(5 * time.Millisecond)
				}
				close(stop)
			}()
			if n.finishUpdate(stop); n.said("update") != "" {
				t.Errorf("it was cut off, and said: %s", n.said("update"))
			}
		}
	}
	got := func(n *night, name string) bool {
		n.order.Lock()
		defer n.order.Unlock()
		return slices.Contains(n.updated, name)
	}

	n, all, cutOff := start(func(all map[string]*aServer) { all["Helsinki"].proves = 40 })
	cutOff(func() bool { return got(n, "Helsinki") }) // Frankfurt has it, and Helsinki proves it
	n.finishUpdate(make(chan struct{}))
	if s := n.said("update"); s != "nightly update: Dunvex v1.48.0 is on this server, Frankfurt, Helsinki, Tehran, Shiraz; not in reach: Vienna\n" {
		t.Errorf("said: %s", s)
	}
	if got := strings.Join(n.asked, " "); got != "Frankfurt Helsinki Tehran Shiraz" {
		t.Errorf("it was sent to %s", got)
	}
	n.report(nightly, false, n.updateBehind(context.Background(), nightly), nil)
	if s := n.said("update"); strings.Count(s, "\n") != 1 {
		t.Errorf("told again: %s", s)
	}

	// it did not work there, and nobody was there to hear it
	n, all, cutOff = start(func(all map[string]*aServer) {
		all["Frankfurt"].proves, all["Frankfurt"].fails = 40, "sing-box does not run"
	})
	cutOff(func() bool { return got(n, "Frankfurt") })
	for i := 0; i < 600 && all["Frankfurt"].runs() != "v1.47.0"; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	n.finishUpdate(make(chan struct{}))
	if s := n.said("update"); s != "nightly update: Dunvex v1.48.0 is on this server; Dunvex v1.48.0 did not work on Frankfurt, so v1.47.0 is back: sing-box does not run; so it was not sent to Helsinki, Tehran, Shiraz; not in reach: Vienna\n" {
		t.Errorf("said: %s", s)
	}
	if len(n.asked) != 1 || failedUpdates(n.St)[all["Frankfurt"].ID].Version != "v1.48.0" {
		t.Errorf("it was sent to %v, and the next night would try it there again", n.asked)
	}

	// what this panel tests from outside is tested after its start as well
	n, all, cutOff = start(func(all map[string]*aServer) { all["Frankfurt"].proves = 40 })
	ids, silent, _ := n.configs(t, all["Frankfurt"].ID)
	cutOff(func() bool { return got(n, "Frankfurt") })
	silent[ids[0]].Store(always)
	n.finishUpdate(make(chan struct{}))
	if s := n.said("update"); !strings.Contains(s, "Dunvex v1.48.0 did not work on Frankfurt, so v1.47.0 is back: no answer any more from ") {
		t.Errorf("a config that is silent since: %s", s)
	}
}

// A release that was taken back goes to no other server.
func TestTakenBackVersionStaysHere(t *testing.T) {
	n, _ := servers(t)
	n.hub.Unsign("v1.48.0")
	n.until(4, 0)
	if len(n.updated) != 0 {
		t.Errorf("updated: %v", n.updated)
	}
	// and when GitHub does not answer at all, the servers still get it
	n, _ = servers(t)
	n.hub.Down(true)
	n.until(4, 0)
	if len(n.updated) != 4 {
		t.Errorf("without GitHub: %v", n.updated)
	}
}

// After the panel's own update the others follow, but only once the new
// version has proved itself, and never by day.
func TestOthersFollowThePanel(t *testing.T) {
	n, _ := servers(t)
	n.at.set(time.Date(2026, 12, 30, 4, 1, 0, 0, i18n.Location("Asia/Tehran")))
	follow := func(who string) {
		n.updated = nil
		n.St.SetSettings(map[string]string{pendingNodesSetting: "v1.48.0", updateBySetting: who})
		n.finishUpdate(make(chan struct{}))
		if n.St.GetSetting(pendingNodesSetting, "") != "" {
			t.Error("it would follow up again")
		}
	}
	selfupdate.Prepare(n.exe, "v1.47.0", "v1.48.0")
	wait, looks := n.roll.wait, 0
	n.roll.wait = func(ctx context.Context, d time.Duration) bool {
		n.order.Lock()
		if selfupdate.Pending() != nil && len(n.updated) != 0 {
			t.Error("the others followed a version that had not proved itself")
		}
		n.order.Unlock()
		if looks++; looks == 60 { // longer than it waits for servers that are away
			selfupdate.MarkGood()
		}
		return wait(ctx, d)
	}
	follow(nightly)
	if got := strings.Join(n.updated, " "); got != "Frankfurt Helsinki Tehran Shiraz" {
		t.Errorf("then: %s", got)
	}
	if s := n.said("update"); !strings.Contains(s, "is on this server, Frankfurt") {
		t.Errorf("said: %s", s)
	}

	n, _ = servers(t) // the panel was off, and comes up at noon
	n.at.set(time.Date(2026, 12, 30, 12, 0, 0, 0, i18n.Location("Asia/Tehran")))
	if follow(nightly); len(n.updated) != 0 {
		t.Errorf("by day: %v", n.updated)
	}
	if s := n.said("update"); !strings.Contains(s, "is on this server; left for the next night: Frankfurt, Helsinki, Tehran, Shiraz; not in reach: Vienna") {
		t.Errorf("said: %s", s)
	}
	if follow("boss"); len(n.updated) != 4 {
		t.Errorf("after the button: %v", n.updated)
	}

	n, all := servers(t) // it strikes seven while the first of them proves itself
	n.at.set(time.Date(2026, 12, 30, 6, 55, 45, 0, i18n.Location("Asia/Tehran")))
	all["Frankfurt"].proves = 30
	if follow(nightly); strings.Join(n.updated, " ") != "Frankfurt" {
		t.Errorf("after seven it was sent to %v", n.updated)
	}
	if s := n.said("update"); !strings.Contains(s, "is on this server, Frankfurt; left for the next night: Helsinki, Tehran, Shiraz; not in reach: Vienna") {
		t.Errorf("said: %s", s)
	}

	n, _ = servers(t) // the button of a version before v1.47 leaves nobody's name
	if follow(""); len(n.updated) != 4 || !strings.HasPrefix(n.said("update"), "Dunvex v1.48.0 is on this server, ") {
		t.Errorf("after the button of an older version: %v, said: %s", n.updated, n.said("update"))
	}
}

// What is not done by seven on the owner's clock waits for the next night, and
// is named: this server's own change, however long it took to get there, and
// that of the others.
func TestTheNightEndsAtSeven(t *testing.T) {
	n := newNight(t)
	n.out(t, "v1.48.0", "")
	n.until(3, 59)
	n.restoring.Add(1)
	wait := n.roll.wait
	n.roll.wait = func(ctx context.Context, d time.Duration) bool {
		if n.restoring.Swap(0) != 0 { // the machine was paused, and it is day when it goes on
			n.at.add(4 * time.Hour)
		}
		return wait(ctx, d)
	}
	n.until(4, 0)
	if s := n.said("update"); n.restarts.Load() != 0 || coretest.Version(n.exe) != "v1.47.0" || s != "nightly update: left for the next night: this server\n" {
		t.Errorf("at %s: %d restarts, the program is %s, and it said: %s", n.at.now().Format("15:04"), n.restarts.Load(), coretest.Version(n.exe), s)
	}
	n.until(4, 0)
	if n.restarts.Load() != 1 || coretest.Version(n.exe) != "v1.48.0" {
		t.Errorf("the next night: %d restarts, the program is %s", n.restarts.Load(), coretest.Version(n.exe))
	}

	n, all := servers(t)
	var passed atomic.Bool
	after := n.roll.wait
	n.roll.wait = func(ctx context.Context, d time.Duration) bool {
		if all["Frankfurt"].runs() == "v1.48.0" && !passed.Swap(true) { // it took so long to get there
			n.at.add(3 * time.Hour)
		}
		return after(ctx, d)
	}
	n.until(4, 0)
	if got := strings.Join(n.updated, " "); got != "Frankfurt" {
		t.Errorf("by day it was sent to %s", got)
	}
	if s := n.said("update"); s != "nightly update: Dunvex v1.48.0 is on Frankfurt; left for the next night: Helsinki, Tehran, Shiraz; not in reach: Vienna\n" {
		t.Errorf("said: %s", s)
	}
	n.until(4, 0)
	if got := strings.Join(n.updated, " "); got != "Frankfurt Helsinki Tehran Shiraz" {
		t.Errorf("the next night: %s", got)
	}

	n, all = servers(t) // a server that was not done in time stays as it is, and says so
	all["Frankfurt"].refuses, all["Frankfurt"].once = node.ErrLate.Error(), true
	n.until(4, 0)
	if s := n.said("update"); s != "nightly update: Dunvex v1.48.0 is on Helsinki, Tehran, Shiraz; left for the next night: Frankfurt; not in reach: Vienna\n" {
		t.Errorf("said: %s", s)
	}
	if n.until(4, 0); all["Frankfurt"].runs() != "v1.48.0" {
		t.Errorf("the next night Frankfurt runs %s", all["Frankfurt"].runs())
	}
}

// Work that an update would cut off is waited for, up to an hour.
func TestNightWaitsForWork(t *testing.T) {
	n := newNight(t)
	n.out(t, "v1.48.0", "")
	n.until(3, 59)
	n.restoring.Add(1)
	wait := n.roll.wait
	n.roll.wait = func(ctx context.Context, d time.Duration) bool {
		if n.at.now().Hour() == 4 && n.at.now().Minute() >= 20 {
			n.restoring.Store(0)
		}
		if n.restarts.Load() != 0 {
			t.Error("the restore was cut off")
		}
		return wait(ctx, d)
	}
	n.until(4, 0)
	if n.restarts.Load() != 1 || n.at.now().Hour() != 4 || n.at.now().Minute() < 20 {
		t.Errorf("after the restore: %d restarts at %s", n.restarts.Load(), n.at.now())
	}

	n = newNight(t)
	n.out(t, "v1.48.0", "")
	n.until(3, 59)
	n.old.change.Lock() // an import that does not end
	n.until(4, 0)
	n.old.change.Unlock()
	if n.restarts.Load() != 0 || coretest.Version(n.exe) != "v1.47.0" || n.at.now().Hour() > 5 || !strings.Contains(n.said("update"), "import") {
		t.Errorf("an hour is over: %d restarts at %s; %s", n.restarts.Load(), n.at.now(), n.said("update"))
	}
}

// What was fetched in the evening is not installed when the maker has taken
// the signature away until four.
func TestTakenBackBeforeFour(t *testing.T) {
	n := newNight(t)
	n.out(t, "v1.48.0", "")
	n.until(3, 59)
	n.hub.Unsign("v1.48.0")
	n.until(5, 10)
	if n.restarts.Load() != 0 || coretest.Version(n.exe) != "v1.47.0" {
		t.Error("a release that was taken back was installed")
	}
	if s := n.said("update"); s != "" {
		t.Errorf("nothing happened, and it says %q", s)
	}
}

// Nobody can switch the night off: not with any setting that the panel takes,
// and there is no other place where it asks for leave.
func TestNoSwitch(t *testing.T) {
	for _, v := range []string{"false", "0", "off", ""} {
		n := newNight(t)
		for _, k := range editableSettings {
			if k != store.SettingDefaultTZ {
				n.St.SetSetting(k, v)
			}
		}
		n.out(t, "v1.48.0", "")
		n.until(4, 1)
		if n.restarts.Load() != 1 {
			t.Errorf("with every setting at %q there is no night: %s", v, n.said("update"))
		}
	}
	for _, f := range []string{"nightly.go", "rollout.go", "proof.go", "ways.go", "versions.go", "../coremgr/update.go", "../coremgr/cores.go"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "Getenv") || strings.Contains(string(b), "LookupEnv") {
			t.Errorf("%s asks the environment", f)
		}
	}
}
