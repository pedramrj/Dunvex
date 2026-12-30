// Package engine supervises the proxy cores (Xray, sing-box), builds their
// configs from the database and collects per-user traffic.
package engine

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/process"

	"github.com/pedramrj/dunvex/internal/coremgr"
	"github.com/pedramrj/dunvex/internal/protocol"
)

// Core is one supervised proxy process.
type Core struct {
	Name       string // "xray" or "sing-box"
	BinDir     string
	ConfigPath string
	APIPort    int
	// Live, when set, tries to apply a changed config to the running process
	// without a restart and reports whether that worked.
	Live func(old, cfg []byte) bool
	// OnLine sees every log line; returning true keeps the line out of Logs().
	OnLine func(line string) bool
	// Reserve puts this release's own version in the place of a newer one, and
	// reports whether there was one. It is asked when the core in use does not
	// take the config, or dies at its start.
	Reserve func() bool

	opMu      sync.Mutex // serialises Apply/Restart/Stop so only one process ever runs
	mu        sync.Mutex
	cmd       *exec.Cmd
	wanted    bool // should be running
	startedAt time.Time
	lastErr   string
	restarts  int
	logs      []string
	version   string
	tags      []string
	done      chan struct{}
}

// Bin returns the core executable path.
func (c *Core) Bin() string {
	name := c.Name
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(c.BinDir, name)
}

// Installed reports whether the binary exists.
func (c *Core) Installed() bool {
	st, err := os.Stat(c.Bin())
	return err == nil && !st.IsDir()
}

// Version returns the core version (cached).
func (c *Core) Version() string {
	c.mu.Lock()
	v := c.version
	c.mu.Unlock()
	if v != "" || !c.Installed() {
		return v
	}
	v, tags := coremgr.Says(c.Name, c.BinDir, filepath.Dir(c.ConfigPath))
	if v == "" {
		return ""
	}
	c.mu.Lock()
	c.version, c.tags = v, tags
	c.mu.Unlock()
	return v
}

// HasTag reports whether a sing-box build tag is present.
func (c *Core) HasTag(tag string) bool {
	c.Version()
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, t := range c.tags {
		if t == tag {
			return true
		}
	}
	return false
}

// ResetVersion clears the cached version (after an update).
func (c *Core) ResetVersion() {
	c.mu.Lock()
	c.version, c.tags = "", nil
	c.mu.Unlock()
}

func (c *Core) env() []string {
	env := os.Environ()
	if c.Name == "xray" {
		env = append(env, "XRAY_LOCATION_ASSET="+c.BinDir)
	}
	if c.Name == "sing-box" {
		env = append(env, "ENABLE_DEPRECATED_LEGACY_DNS_SERVERS=true")
	}
	if c.Name == "mita" {
		// mita reads its JSON from our file and is controlled through its own
		// socket, without the "mita" system user its package would create
		env = append(env, "MITA_CONFIG_JSON_FILE="+c.ConfigPath, "MITA_UDS_PATH="+c.Socket(),
			"MITA_INSECURE_UDS=1", "MITA_LOG_NO_TIMESTAMP=1")
	}
	return env
}

// Test validates a config without applying it.
func (c *Core) Test(cfg []byte) error {
	if !c.Installed() {
		return fmt.Errorf("%s is not installed", c.Name)
	}
	tmp := c.ConfigPath + ".test.json"
	if err := os.WriteFile(tmp, cfg, 0o600); err != nil {
		return err
	}
	defer os.Remove(tmp)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var cmd *exec.Cmd
	switch c.Name {
	case "xray":
		cmd = exec.CommandContext(ctx, c.Bin(), "run", "-test", "-c", tmp)
	case "mtg", "mita", "trusttunnel", "usque", "slipstream-server", "vaydns-server", "cloudflared":
		return nil // no check command; Dunvex writes these small configs itself
	default:
		cmd = exec.CommandContext(ctx, c.Bin(), "check", "-c", tmp)
	}
	cmd.Env = c.env()
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s rejected the config: %s", c.Name, lastLines(string(out), 6))
	}
	return nil
}

// Try tries a core that lies in dir and is not in use yet: whether it runs on
// this server, and takes the config that the one in bin runs now. run is the
// folder with the configs.
func Try(name, dir, bin, run string) error {
	if v, _ := coremgr.Says(name, dir, run); v == "" {
		return fmt.Errorf("%s does not run on this server", name)
	}
	cfg, err := os.ReadFile(filepath.Join(run, name+".json"))
	if err != nil {
		return nil // nothing to run yet, or no config that can be tested
	}
	if name == "xray" { // it looks for all lists beside its own
		lists, _ := filepath.Glob(filepath.Join(bin, "*.dat"))
		for _, l := range lists {
			to := filepath.Join(dir, filepath.Base(l))
			if _, err := os.Stat(to); err == nil {
				continue
			}
			b, err := os.ReadFile(l)
			if err != nil || os.WriteFile(to, b, 0o600) != nil {
				return fmt.Errorf("the list %s cannot be read", filepath.Base(l))
			}
			defer os.Remove(to)
		}
	}
	return (&Core{Name: name, BinDir: dir, ConfigPath: filepath.Join(dir, name)}).Test(cfg)
}

// Apply tests a config, writes it and (re)starts the core. An empty cfg stops it.
func (c *Core) Apply(cfg []byte) error {
	c.opMu.Lock()
	defer c.opMu.Unlock()
	if cfg == nil {
		c.stop()
		c.mu.Lock()
		c.lastErr = "" // what went wrong with a core that nothing needs is over
		c.mu.Unlock()
		return nil
	}
	old, _ := os.ReadFile(c.ConfigPath)
	if bytes.Equal(old, cfg) && c.Running() {
		return nil
	}
	err := c.Test(cfg)
	other := err != nil && c.reserve(err.Error())
	if other {
		err = c.Test(cfg)
	}
	if err != nil {
		c.mu.Lock()
		c.lastErr = err.Error()
		c.mu.Unlock()
		return err
	}
	if !other && c.Live != nil && old != nil && c.Running() && c.Live(old, cfg) {
		return os.WriteFile(c.ConfigPath, cfg, 0o600)
	}
	if err := os.WriteFile(c.ConfigPath, cfg, 0o600); err != nil {
		return err
	}
	c.stop()
	return c.start()
}

// reserve goes over to this release's own version of the core.
func (c *Core) reserve(why string) bool {
	if c.Reserve == nil || !c.Reserve() {
		return false
	}
	c.ResetVersion()
	log.Printf("%s: this release's own version takes over: %s", c.Name, why)
	return true
}

// diesAtStart is how soon after its start a core that ends was not able to run.
const diesAtStart = 10 * time.Second

// MitaMetricsDump is where mita keeps its counters between starts.
var MitaMetricsDump = "/var/lib/mita/metrics.pb"

// Socket is the control socket of a core that has one (mita).
func (c *Core) Socket() string { return filepath.Join(filepath.Dir(c.ConfigPath), c.Name+".sock") }

// StartedAt is when the current process started (zero when stopped).
func (c *Core) StartedAt() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cmd == nil {
		return time.Time{}
	}
	return c.startedAt
}

// Running reports whether the process is alive.
func (c *Core) Running() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.alive()
}

// alive is whether the process was started and has not ended (under mu). It
// asks done: exec.Cmd notes the end in a field of its own, and under no lock.
func (c *Core) alive() bool {
	if c.cmd == nil {
		return false
	}
	select {
	case <-c.done:
		return false
	default:
		return true
	}
}

// Restart stops and starts the core with the current config file.
func (c *Core) Restart() error {
	c.opMu.Lock()
	defer c.opMu.Unlock()
	c.stop()
	if _, err := os.Stat(c.ConfigPath); err != nil {
		return nil // nothing to run yet
	}
	return c.start()
}

func (c *Core) start() error {
	if !c.Installed() {
		return fmt.Errorf("%s is not installed", c.Name)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.killStale()
	cmd := exec.Command(c.Bin(), "run", "-c", c.ConfigPath)
	switch c.Name {
	case "mtg":
		cmd = exec.Command(c.Bin(), "run", c.ConfigPath)
	case "trusttunnel":
		cmd = exec.Command(c.Bin(), c.ConfigPath, filepath.Join(filepath.Dir(c.ConfigPath), protocol.TTHostsFile))
	case "usque":
		// WARP over MASQUE as a SOCKS proxy that only this server can reach
		// --always-reconnect keeps the tunnel up: otherwise usque connects only
		// on the first traffic, and that first connection fails
		cmd = exec.Command(c.Bin(), "-c", c.ConfigPath, "socks", "-b", "127.0.0.1", "-p", strconv.Itoa(c.APIPort), "--always-reconnect")
	case "slipstream-server", "vaydns-server", "cloudflared":
		// no config file: its flags, one per line, written by Apply
		cmd = exec.Command(c.Bin(), slipArgs(c.ConfigPath)...)
	case "mita":
		// mita keeps per-user totals in one file and reloads them at start; a
		// crash can bring back older totals, so each start counts from zero
		os.Remove(MitaMetricsDump)
		cmd = exec.Command(c.Bin(), "run")
	}
	cmd.Env = c.env()
	cmd.Dir = c.BinDir
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	if err := cmd.Start(); err != nil {
		c.lastErr = err.Error()
		return err
	}
	c.cmd, c.wanted, c.startedAt, c.lastErr = cmd, true, time.Now(), ""
	os.WriteFile(c.ConfigPath+".pid", []byte(strconv.Itoa(cmd.Process.Pid)), 0o600)
	done := make(chan struct{})
	c.done = done
	began := c.startedAt
	go c.readLogs(pr)
	go func() {
		err := cmd.Wait()
		pw.Close()
		close(done)
		c.mu.Lock()
		unexpected := c.wanted && c.cmd == cmd
		if unexpected {
			c.lastErr = fmt.Sprintf("exited: %v", err)
			c.restarts++
		}
		c.mu.Unlock()
		if unexpected {
			time.Sleep(3 * time.Second)
			c.opMu.Lock()
			c.mu.Lock()
			still := c.wanted && c.cmd == cmd
			c.mu.Unlock()
			if still {
				if logs := strings.Join(c.Logs(), "\n"); time.Since(began) < diesAtStart+3*time.Second && !bindRe.MatchString(logs) {
					c.reserve(fmt.Sprintf("the newer one ended right after its start (%v)", err))
				}
				c.start()
			}
			c.opMu.Unlock()
		}
	}()
	return nil
}

// Stop terminates the core and waits for it to exit.
func (c *Core) Stop() {
	c.opMu.Lock()
	defer c.opMu.Unlock()
	c.stop()
}

func (c *Core) stop() {
	c.mu.Lock()
	cmd, done := c.cmd, c.done
	c.wanted = false
	c.cmd = nil
	c.mu.Unlock()
	if cmd == nil || cmd.Process == nil {
		return
	}
	if runtime.GOOS == "windows" {
		cmd.Process.Kill()
	} else {
		cmd.Process.Signal(os.Interrupt)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		cmd.Process.Kill()
		<-done
	}
}

func (c *Core) readLogs(r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := ansiRe.ReplaceAllString(sc.Text(), "")
		if c.OnLine != nil && c.OnLine(line) {
			continue
		}
		if line = quiet(line); line == "" {
			continue
		}
		c.mu.Lock()
		c.logs = append(c.logs, line)
		if len(c.logs) > 400 {
			c.logs = c.logs[len(c.logs)-400:]
		}
		c.mu.Unlock()
	}
}

// Logs returns the last log lines.
func (c *Core) Logs() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string{}, c.logs...) // [] not null when it has not run
}

// Status is a JSON-friendly snapshot.
type Status struct {
	Name      string `json:"name"`
	Installed bool   `json:"installed"`
	Running   bool   `json:"running"`
	Version   string `json:"version"`
	Uptime    int64  `json:"uptime"`
	Restarts  int    `json:"restarts"`
	Error     string `json:"error"`
	Idle      bool   `json:"idle,omitempty"`    // nothing to serve, so it is stopped on purpose
	BuiltIn   bool   `json:"builtIn,omitempty"` // part of Dunvex itself (nothing to install)
	Old       bool   `json:"old,omitempty"`     // older than the one that belongs to this Dunvex: that one did not come yet
}

// Status returns the current state.
func (c *Core) Status() Status {
	v := c.Version()
	c.mu.Lock()
	defer c.mu.Unlock()
	s := Status{Name: c.Name, Installed: c.Installed(), Version: v, Restarts: c.restarts, Error: c.lastErr}
	if c.alive() {
		s.Running = true
		s.Uptime = int64(time.Since(c.startedAt).Seconds())
	}
	s.Idle = !s.Running && !c.wanted && c.lastErr == ""
	s.Old = coremgr.Older(c.Name, v)
	return s
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(s, "\r", "")), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, " | ")
}

// killStale stops a core left running by a previous Dunvex process (crash or
// hard kill), but only when that PID still runs our own core binary.
func (c *Core) killStale() {
	b, err := os.ReadFile(c.ConfigPath + ".pid")
	if err != nil {
		return
	}
	os.Remove(c.ConfigPath + ".pid")
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid <= 0 {
		return
	}
	p, err := process.NewProcess(int32(pid))
	if err != nil {
		return
	}
	exe, err := p.Exe()
	if err != nil {
		return
	}
	exe = strings.TrimSuffix(exe, " (deleted)") // Linux adds it when an update has replaced the file since
	want, _ := filepath.Abs(c.Bin())
	if strings.EqualFold(filepath.Clean(exe), filepath.Clean(want)) {
		p.Kill()
		time.Sleep(300 * time.Millisecond)
	}
}

var bindRe = regexp.MustCompile(`(?i)listen (?:tcp|udp)[46]? [^ ]*:(\d+).*(?:bind|address already in use|only one usage)`)

// busyPort is the port that the core did not get when it ended because another
// program holds it (0: it runs, or ended for something else).
func (c *Core) busyPort() int {
	if c.Running() {
		return 0
	}
	logs := c.Logs()
	for i := len(logs) - 1; i >= 0 && i >= len(logs)-20; i-- {
		if m := bindRe.FindStringSubmatch(logs[i]); m != nil {
			p, _ := strconv.Atoi(m[1])
			return p
		}
	}
	return 0
}
