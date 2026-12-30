package main

import (
	"bufio"
	"cmp"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/mem"
	psnet "github.com/shirou/gopsutil/v4/net"

	"github.com/pedramrj/dunvex/internal/coremgr"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/server"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/util"
)

// ---------------------------------------------------------------- sections

type section int

const (
	secDash section = iota
	secUsers
	secAnalytics
	secProtocols
	secServers
	secLogs
	secBackups
	secService
	secNetwork
	secLogin
)

var sections = []struct{ icon, name string }{
	{"", "Dashboard"}, {"", "Users"}, {"", "Analytics"}, {"", "Protocols"}, {"", "Servers"},
	{"", "Live logs"}, {"", "Backups"}, {"", "Service"}, {"", "Network"}, {"", "Login & QR"},
}

type serviceAction struct {
	key, name string
	desc      []string // what it does, the fullest text first; serviceDesc has those of the others
}

// Every action has a letter: pressing it in the Service section runs it, no arrows needed.
var serviceActions = []serviceAction{
	{"r", "Restart service", []string{"restart dunvex and its cores", "and its cores"}},
	{"u", "Update Dunvex", []string{"download the latest release", "latest release"}},
	{"c", "Update cores", []string{"the ones that belong to this version", "Xray, sing-box"}},
	{"p", "Change panel port", []string{"move the panel to another port", "to another port"}},
	{"a", "Reset admin login", []string{"new username and password (turns 2FA off)", "new name and password, 2FA off", "turns 2FA off"}},
	{"b", "Back up now", []string{"copy the database to /root", "a copy in /root"}},
	{"m", "Menu at SSH login", nil},
	{"d", "Database", nil},
	{"x", "Uninstall", []string{"remove Dunvex (the database is backed up)", "remove Dunvex, keep a backup", "keeps a backup"}},
}

// ---------------------------------------------------------------- data

type backupFile struct {
	path string
	size int64
	at   time.Time
}

type snapshot struct {
	records
	silent     bool // the database did not answer: the records are from before
	service    string
	since      time.Time
	xray, sbox bool
	backups    []backupFile
	hostname   string
	osName     string
	kernel     string
	cores      int
	memTotal   uint64
	uptime     uint64
	sysctl     [][2]string
	tcp, udp   int
	listen     []string
}

// records are what a snapshot has from the database.
type records struct {
	ready        bool // read at least once
	needX, needS bool
	users        []*store.User
	inbounds     []*store.Inbound
	top          []store.TopUser
	hourly       []store.UsagePoint
	today, month int64
	online       int
	admins       []string
	noAdmin      bool // read, not guessed from an empty list
	events       []store.Event
	nodes        []*store.Node
	an           analyticsSnap
	newest       string // a newer Dunvex than this one ("": none)
	newestFailed bool   // it did not work on this server
}

type sampleMsg struct {
	cpu, ram, disk float64
	sent, recv     uint64
	at             time.Time
}
type snapMsg snapshot
type logMsg string
type panelMsg string
type actionMsg struct {
	note string
	err  error
	quit bool
}
type toastClear struct{ at time.Time }

// ---------------------------------------------------------------- modal

type modal struct {
	kind   string // confirm | input | busy | menu | show | help
	items  []menuItem
	title  string
	msg    string
	token  string // show: of the user whose link it shows, with its QR code, instead of msg
	link   string // that link; "" until the panel's address is known
	danger bool
	choice int // confirm: 0 cancel, 1 ok
	inputs []textinput.Model
	focus  int
	onOK   func(m *model, vals []string) tea.Cmd
	top    int   // the first line in view where it has no room for all
	stand  stand // where its answers are there
}

// ---------------------------------------------------------------- model

type model struct {
	home     string
	st       *store.Store
	w, h     int
	sec      section
	navFocus bool
	navSel   int

	cpu, ram, disk float64
	down, up       float64
	cpuH, downH    []float64
	upH            []float64
	lastSent       uint64
	lastRecv       uint64
	lastNet        time.Time
	ticks          int

	snap  snapshot
	panel string

	filter    textinput.Model
	filtering bool
	userSel   int
	people    people

	logs   []string
	logOff int
	logCh  chan string
	logCmd *exec.Cmd

	itemSel int

	palette bool
	pfilter textinput.Model
	psel    int

	modal *modal
	spin  spinner.Model

	toast    string
	toastErr bool
	toastAt  time.Time

	// the page: the section it shows (-1: a phone's list of them) and the first
	// line in view of it and, on a phone, of the palette; there too what waits for
	// a second tap, the row where a tap opened the page (0: a key did, or it has
	// been used elsewhere since) and when a finger was there last
	at, top, ptop int
	tapped        string
	from          int
	fromAt        time.Time
	now           func() time.Time // the clock for that; a test has its own

	// the disturbances of the picture: when the terminal was asked whether it is
	// there, the pictures still to come of the opening and of the name, and the
	// number of the next one
	asked                   time.Time
	leaving                 bool // the menu ends with the answer
	over                    bool // it was told to quit
	opening, shaking, shake int

	// when the screen last answered a key, and showed the open box for the first time: see tooSoon
	keyed        bool // what the last key did is not drawn yet
	shown        *modal
	keyAt, boxAt time.Time
	cut          rune // the first key of a sequence that a full read has cut, [ or ]

	// what the menu does to the server; a test has its own
	shell    func(name string, args ...string) (string, error)
	running  func(bin string) bool
	programs []program // what "Update cores" fetches
}

func newModel(home string, st *store.Store) *model {
	f := newField()
	f.Prompt = "/ "
	f.Placeholder = "filter users"
	pf := newField()
	pf.Prompt = "> "
	pf.Placeholder = "Type to filter"
	pf.PromptStyle = stSky
	pf.PlaceholderStyle = stDim
	sp := spinner.New(spinner.WithSpinner(spinner.MiniDot), spinner.WithStyle(stSky))
	m := &model{home: home, st: st, navFocus: true, filter: f, pfilter: pf, spin: sp, now: time.Now, keyed: true,
		shell: shell, running: procRunning, programs: corePrograms}
	m.logCh = make(chan string, 256)
	return m
}

// newField is a text field without Alt+D, over which its library (bubbles v1.0.0)
// falls when the cursor is before the last letter.
func newField() textinput.Model {
	f := textinput.New()
	f.KeyMap.DeleteWordForward.SetEnabled(false)
	return f
}

func (m *model) Init() tea.Cmd {
	return tea.Batch(m.sampleCmd(), m.snapCmd(), m.startLogs(), m.panelCmd(), m.spin.Tick, startGlitches())
}

func (m *model) sampleCmd() tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg {
		s := sampleMsg{at: time.Now()}
		if p, err := cpu.Percent(0, false); err == nil && len(p) > 0 {
			s.cpu = p[0]
		}
		if v, err := mem.VirtualMemory(); err == nil {
			s.ram = v.UsedPercent
		}
		if d, err := disk.Usage("/"); err == nil {
			s.disk = d.UsedPercent
		}
		if io, err := psnet.IOCounters(false); err == nil && len(io) > 0 {
			s.sent, s.recv = io[0].BytesSent, io[0].BytesRecv
		}
		return s
	})
}

func (m *model) panelCmd() tea.Cmd {
	st := m.st
	return func() tea.Msg { return panelMsg(panelURL(st)) }
}

// snapCmd gathers everything slower than a sample, off the UI goroutine.
func (m *model) snapCmd() tea.Cmd {
	home, st, running := m.home, m.st, m.running
	return func() tea.Msg {
		var s snapshot
		out, _ := exec.Command("systemctl", "is-active", "dunvex").Output()
		s.service = strings.TrimSpace(string(out))
		if out, err := exec.Command("systemctl", "show", "-p", "ActiveEnterTimestamp", "--value", "dunvex").Output(); err == nil {
			if t, err := time.Parse("Mon 2006-01-02 15:04:05 MST", strings.TrimSpace(string(out))); err == nil {
				s.since = t
			}
		}
		_, binDir, _ := paths(home)
		// after an update a core runs on from its old file until the next restart, and
		// Linux adds a word to the path of that one
		runs := func(core string) bool {
			bin := filepath.Join(binDir, core)
			return running(bin) || running(bin+" (deleted)")
		}
		s.xray, s.sbox = runs("xray"), runs("sing-box")
		now := time.Now()
		canConnect := 0
		if us, err := st.Users(); err == nil {
			s.users = us
			for _, u := range us {
				if u.CanConnect(now.Unix()) {
					canConnect++
				}
				if u.LastOnlineAt > now.Unix()-120 {
					s.online++
				}
			}
		} else {
			s.silent = true
		}
		if ib, err := st.Inbounds(); err == nil {
			s.inbounds = ib
			for _, i := range ib {
				if !i.Enabled {
					continue
				}
				if pr := protocol.Get(i.Preset); pr != nil && pr.Engine == "singbox" {
					s.needS = true
				} else {
					s.needX = true
				}
			}
		}
		s.needS = s.needS && canConnect > 0
		s.top, _ = st.TopUsers(now.Add(-30*24*time.Hour).Unix(), 6)
		s.events = st.Events(8)
		s.newest, s.newestFailed = server.Newer(st, Version)
		s.hourly, _ = st.UsageSeries(0, now.Add(-24*time.Hour).Unix())
		midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		u, d := st.TotalSince(midnight.Unix())
		s.today = u + d
		u, d = st.TotalSince(time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location()).Unix())
		s.month = u + d
		if list, err := st.Admins(); err == nil {
			for _, a := range list {
				s.admins = append(s.admins, a.Username+" · "+a.Role)
			}
		}
		s.noAdmin = st.NoAdmin()
		matches, _ := filepath.Glob("/root/dunvex-backup-*.dump")
		old, _ := filepath.Glob("/root/dunvex-backup-*.db") // from before PostgreSQL
		matches = append(matches, old...)
		for _, p := range matches {
			if fi, err := os.Stat(p); err == nil {
				s.backups = append(s.backups, backupFile{p, fi.Size(), fi.ModTime()})
			}
		}
		sort.Slice(s.backups, func(i, j int) bool { return s.backups[i].at.After(s.backups[j].at) })
		if hi, err := host.Info(); err == nil {
			s.hostname, s.osName, s.kernel, s.uptime = hi.Hostname, hi.Platform+" "+hi.PlatformVersion, hi.KernelVersion, hi.Uptime
		}
		if c, err := cpu.Counts(true); err == nil {
			s.cores = c
		}
		if v, err := mem.VirtualMemory(); err == nil {
			s.memTotal = v.Total
		}
		for _, k := range []string{"net.ipv4.tcp_congestion_control", "net.core.default_qdisc", "net.ipv4.tcp_fastopen", "net.ipv4.ip_forward"} {
			v, _ := os.ReadFile("/proc/sys/" + strings.ReplaceAll(k, ".", "/"))
			s.sysctl = append(s.sysctl, [2]string{k, strings.TrimSpace(string(v))})
		}
		if c, err := psnet.Connections("tcp"); err == nil {
			s.tcp = len(c)
			ports := map[string]bool{}
			for _, x := range c {
				if x.Status == "LISTEN" {
					ports[strconv.Itoa(int(x.Laddr.Port))+"/tcp"] = true
				}
			}
			for p := range ports {
				s.listen = append(s.listen, p)
			}
		}
		if c, err := psnet.Connections("udp"); err == nil {
			s.udp = len(c)
		}
		sort.Slice(s.listen, func(i, j int) bool { return portNum(s.listen[i]) < portNum(s.listen[j]) })
		s.nodes, _ = st.Nodes()
		s.an = readAnalytics(st, s.users)
		s.ready = !s.silent
		return snapMsg(s)
	}
}

func portNum(s string) int { n, _ := strconv.Atoi(strings.SplitN(s, "/", 2)[0]); return n }

// startLogs follows the service journal into a channel.
func (m *model) startLogs() tea.Cmd {
	c := exec.Command("journalctl", "-u", "dunvex", "-n", "200", "-f", "--no-pager", "-o", "short-iso")
	pr, pw, err := os.Pipe()
	if err == nil {
		c.Stdout, c.Stderr = pw, pw
		if c.Start() == nil {
			m.logCmd = c
			pw.Close()
			go func() {
				r := bufio.NewScanner(pr)
				r.Buffer(make([]byte, 64<<10), 1<<20)
				for r.Scan() {
					m.logCh <- r.Text()
				}
			}()
		}
	}
	return m.waitLog()
}

func (m *model) waitLog() tea.Cmd {
	ch := m.logCh
	return func() tea.Msg { return logMsg(<-ch) }
}

func (m *model) say(note string, err error) {
	if err != nil {
		m.toast, m.toastErr = err.Error(), true
	} else {
		m.toast, m.toastErr = note, false
	}
	m.toastAt = time.Now()
}

func toastLater(at time.Time) tea.Cmd {
	return tea.Tick(5*time.Second, func(time.Time) tea.Msg { return toastClear{at} })
}

// ---------------------------------------------------------------- actions

func (m *model) busy(title string, fn func() (string, error)) tea.Cmd {
	m.modal = &modal{kind: "busy", title: title}
	return tea.Batch(m.spin.Tick, func() tea.Msg { n, err := fn(); return actionMsg{note: n, err: err} })
}

func (m *model) runService(i int) tea.Cmd {
	home, st, shell := m.home, m.st, m.shell
	switch i {
	case 0:
		return m.busy("Restarting dunvex.service", func() (string, error) {
			if _, err := shell("systemctl", "restart", "dunvex"); err != nil {
				return "", err
			}
			time.Sleep(1500 * time.Millisecond)
			s, err := shell("systemctl", "is-active", "dunvex")
			return "Service " + s, err
		})
	case 1:
		return m.busy("Updating Dunvex", func() (string, error) {
			tag, err := coremgr.UpdateSelf()
			if errors.Is(err, coremgr.ErrHere) {
				return tag + " is the newest, and it is here already", nil
			}
			if err != nil {
				return "", err
			}
			_, err = shell("systemctl", "restart", "dunvex")
			return "Updated to " + tag + " · restart the menu to use it", err
		})
	case 2:
		programs := m.programs
		return m.busy("Updating Xray and sing-box", func() (string, error) {
			_, binDir, _ := paths(home)
			return updateCores(programs, binDir, shell)
		})
	case 3:
		m.modal = &modal{kind: "input", title: "Change panel port", msg: "The panel restarts on the new port.",
			inputs: []textinput.Model{field("port", st.GetSetting("panel_port", ""))},
			onOK: func(m *model, v []string) tea.Cmd {
				p, err := strconv.Atoi(latinDigits(strings.TrimSpace(v[0])))
				if err != nil || p < 1 || p > 65535 {
					m.say("", fmt.Errorf("invalid port %q", v[0]))
					return toastLater(m.toastAt)
				}
				if err := checkPanelPort(st, p); err != nil {
					m.say("", err)
					return toastLater(m.toastAt)
				}
				return m.busy("Moving the panel to port "+strconv.Itoa(p), func() (string, error) {
					if err := st.SetSetting("panel_port", strconv.Itoa(p)); err != nil {
						return "", err
					}
					_, err := shell("systemctl", "restart", "dunvex")
					return "Panel now on port " + strconv.Itoa(p), err
				})
			}}
		return m.modal.inputs[0].Focus()
	case 4:
		user := "admin"
		if a, err := st.FirstAdmin(); err == nil {
			user = a.Username
		}
		m.modal = &modal{kind: "input", title: "Reset admin login", msg: "Leave the password empty for a random one. Two-step login turns off.",
			inputs: []textinput.Model{field("username", user), field("password", "")},
			onOK: func(m *model, v []string) tea.Cmd {
				name, pass := strings.TrimSpace(v[0]), strings.TrimSpace(v[1])
				if name == "" {
					name = "admin"
				}
				if pass == "" {
					pass = util.RandomString(14)
				}
				err := resetAdmin(st, name, pass)
				if err == nil && m.phone() { // copying a password from a phone's screen takes a while
					m.modal = &modal{kind: "show", title: "New admin login", msg: "username\n" + name + "\n\npassword\n" + pass}
					return nil
				}
				m.say("Admin "+name+" · password "+pass, err)
				return toastLater(m.toastAt)
			}}
		return m.modal.inputs[0].Focus()
	case 5:
		return m.backupNow()
	case 6:
		on := !loginMenuIsOn()
		return m.busy("Menu at SSH login", func() (string, error) {
			if on {
				return "On: this menu opens when root logs in over SSH", loginMenuOn(home)
			}
			return "Off: SSH logins go straight to the shell", loginMenuOff(home)
		})
	case 7:
		return m.databaseAction()
	case 8:
		m.modal = &modal{kind: "confirm", title: "Uninstall Dunvex", danger: true,
			msg: "This stops the service and removes Dunvex from this server.\nThe database is copied to /root first.",
			onOK: func(m *model, _ []string) tea.Cmd {
				return tea.ExecProcess(exec.Command("bash", "-c", uninstallScript), func(err error) tea.Msg { return uninstalled(err) })
			}}
	}
	return nil
}

// uninstallScript has the installer remove Dunvex. Without pipefail a download
// that fails counts as an empty script that did its work.
const uninstallScript = "set -o pipefail; curl -fsSL https://raw.githubusercontent.com/pedramrj/Dunvex/main/install.sh | bash -s uninstall"

func uninstalled(err error) actionMsg {
	if err != nil {
		err = fmt.Errorf("Dunvex is not removed: the installer did not come from GitHub, or it stopped (%w)", err)
	}
	return actionMsg{note: "Dunvex removed", err: err, quit: true}
}

// program is one that "Update cores" fetches.
type program struct {
	name     string
	install  func(binDir string) (version string, err error)
	optional bool // the update goes on without it
}

var corePrograms = []program{
	{"Xray", coremgr.InstallXray, false},
	{"sing-box", coremgr.InstallSingBox, false},
	{"Telegram proxy", coremgr.InstallMTG, true},
	{"AmneziaWG", coremgr.InstallAWG, true},
	{"Mieru", coremgr.InstallMita, true},
	{"TrustTunnel", coremgr.InstallTrustTunnel, true},
}

// updateCores puts the new programs in place while the service runs, and only
// then has systemd restart it, which goes on without the menu. A menu that stops
// the service itself may not be there to start it again: it ends with the
// connection, and the stop cuts off an owner who comes in through his own VPN.
// Where every program is the right one already, nothing is started again.
func updateCores(programs []program, binDir string, shell func(name string, args ...string) (string, error)) (string, error) {
	var fresh, old []string
	before := filesIn(binDir)
	for _, p := range programs {
		v, err := p.install(binDir)
		switch {
		case err != nil && p.optional:
			old = append(old, p.name)
		case err != nil:
			err = fmt.Errorf("%s not updated, nothing was stopped: %w", p.name, err)
			if len(fresh) > 0 {
				err = fmt.Errorf("%w; the next restart uses %s", err, strings.Join(fresh, " and "))
			}
			return "", err
		case !p.optional:
			fresh = append(fresh, p.name+" "+v)
		}
	}
	note := strings.Join(fresh, " · ")
	if len(old) > 0 {
		note += " · not updated: " + strings.Join(old, ", ")
	}
	if filesIn(binDir) == before {
		return note + " · in use already", nil
	}
	_, err := shell("systemctl", "restart", "dunvex")
	return note, err
}

// filesIn is what lies in a folder: another text when one of the files changes.
func filesIn(dir string) string {
	var b strings.Builder
	es, _ := os.ReadDir(dir)
	for _, e := range es {
		if fi, err := e.Info(); err == nil && !e.IsDir() {
			fmt.Fprintln(&b, e.Name(), fi.Size(), fi.ModTime())
		}
	}
	return b.String()
}

// databaseAction shows the database, or moves an old data.db into PostgreSQL:
// `dunvex db ...` runs in the terminal so every step shows. The menu closes
// after a move, as its database changed under it.
func (m *model) databaseAction() tea.Cmd {
	exe, err := os.Executable()
	if err != nil {
		m.say("", err)
		return toastLater(m.toastAt)
	}
	sub, title, quit := "status", "Database", false
	if db, _, _ := paths(m.home); util.FileExists(db) {
		sub, title, quit = "migrate-to-postgres", "Move data.db into PostgreSQL", true
	}
	// a fixed script; nothing typed reaches it
	script := `"$0" "$@"; s=$?; printf '\n  press Enter to go back '; read -r _; exit $s`
	c := exec.Command("bash", "-c", script, exe, "--home", m.home, "db", sub)
	return tea.ExecProcess(c, func(err error) tea.Msg {
		if err != nil {
			return actionMsg{err: fmt.Errorf("%s did not finish: %v", title, err)}
		}
		return actionMsg{note: title + ": done", quit: quit}
	})
}

func (m *model) backupNow() tea.Cmd {
	st := m.st
	return m.busy("Backing up the database", func() (string, error) {
		path := fmt.Sprintf("/root/dunvex-backup-%s.dump", time.Now().Format("20060102-150405"))
		if err := st.Backup(path); err != nil {
			return "", err
		}
		fi, err := os.Stat(path)
		if err != nil {
			return "", err
		}
		return "Saved " + path + " · " + human(uint64(fi.Size())), nil
	})
}

func field(placeholder, value string) textinput.Model {
	t := newField()
	t.Placeholder = placeholder
	t.Prompt = "› "
	t.PromptStyle = stSky
	t.Width = 34
	t.SetValue(value) // after the width, or a long one shows whole
	return t
}

// resetAdmin is `dunvex admin` without printing: SSH access is the recovery path, so 2FA turns off.
func resetAdmin(st *store.Store, name, pass string) error {
	h, err := server.HashPassword(pass)
	if err != nil {
		return err
	}
	st.SetSetting("setup_token", "") // SSH recovery also ends a pending first-run setup
	if a, err := st.FirstAdmin(); err == nil {
		a.Username, a.PasswordHash, a.TOTPSecret, a.Enabled = name, h, "", true
		return st.SaveAdmin(a)
	}
	return st.UpsertAdmin(name, h)
}

// ---------------------------------------------------------------- palette

type command struct {
	name, key string
	run       func(m *model) tea.Cmd
}

func (m *model) commands() []command {
	goTo := func(s section) func(m *model) tea.Cmd {
		return func(m *model) tea.Cmd {
			m.sec, m.navSel, m.itemSel = s, int(s), 0
			m.navFocus = m.navFocus && !m.phone() // there the list of sections is a page of its own
			return nil
		}
	}
	cs := []command{}
	for i, s := range sections {
		cs = append(cs, command{"Go to " + s.name, sectionKey(i), goTo(section(i))})
	}
	for i, a := range serviceActions {
		i := i
		key := "8 then " + a.key
		switch i {
		case 0:
			key = "ctrl+r"
		case 5:
			key = "ctrl+b"
		}
		cs = append(cs, command{a.name, key, func(m *model) tea.Cmd { return m.runService(i) }})
	}
	cs = append(cs, command{"Quit", "q", (*model).quit})
	return cs
}

func (m *model) filteredCommands() []command {
	q := strings.ToLower(strings.TrimSpace(m.pfilter.Value()))
	out := []command{}
	for _, c := range m.commands() {
		if q == "" || strings.Contains(strings.ToLower(c.name), q) {
			out = append(out, c)
		}
	}
	return out
}

// ---------------------------------------------------------------- update

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if k, ok := msg.(tea.KeyMsg); ok {
		k, ok = m.whole(k)
		switch several := k.Type == tea.KeyRunes && len(k.Runes) > 1 && !k.Paste; {
		case !ok || !several && m.tooSoon(k):
			m.keyed, m.shown = true, nil // more is on its way: the open box has to stand still before it is read
			return m, nil
		case several:
			return m, m.letters(k)
		}
		m.keyed, msg = true, k
	}
	if !slices.IsSortedFunc(m.people.sorted, byUsage) { // somebody was changed in place
		m.people = people{}
	}
	_, cmd := m.update(msg)
	m.settle()
	return m, cmd
}

// drawn notes when a person can have seen what the last key did, and the open box.
func (m *model) drawn() {
	if m.keyed {
		m.keyed, m.keyAt = false, m.now()
	}
	if m.shown != m.modal {
		m.shown, m.boxAt = m.modal, m.now()
	}
}

// tooSoon tells whether a key was on its way before anybody can have seen what
// the one before it did. A line that hung and a pasted text bring many keys at
// once, and not every terminal marks what is pasted. Such a key may move about,
// open a page, be typed and say no. It starts nothing and answers nothing, and a
// box that nobody has read stays: it may show a new password, and only once.
func (m *model) tooSoon(k tea.KeyMsg) bool {
	s, md := k.String(), m.modal
	behind := m.keyed || m.now().Sub(m.keyAt) < sameRead
	unread := md != nil && (md.kind == "confirm" || md.kind == "show") && (md != m.shown || m.now().Sub(m.boxAt) < toRead)
	is := func(keys string) bool { return strings.Contains(" "+keys+" ", " "+s+" ") }
	switch moves := is("up down left right pgup pgdown home end tab shift+tab j k"); {
	case s == "ctrl+c" || !behind && !unread:
		return false
	case m.typing():
		return s == "enter" && !m.filtering
	case md != nil && md.kind == "confirm":
		return !is("n q esc backspace")
	case md != nil:
		return unread || !moves && s != "esc"
	case s == "enter": // these two open what is lit
		return !m.navFocus && m.sec != secUsers
	case s == "n":
		return m.sec != secUsers
	default:
		return !moves && !is("1 2 3 4 5 6 7 8 9 0 / : ? esc ctrl+p")
	}
}

// letters are those that came in one read. In a field they are a text, even where
// they spell the name of a key. Elsewhere each is a key of its own, up to the
// first one that would do more than move about: then they are a word, and no keys.
func (m *model) letters(k tea.KeyMsg) tea.Cmd {
	cmds := []tea.Cmd{}
	m.keyed = true // no hand presses two keys in one read
	for i := range k.Runes {
		one, text := tea.KeyMsg{Type: tea.KeyRunes, Runes: k.Runes[i : i+1], Alt: k.Alt}, m.typing()
		if text {
			one.Runes, one.Paste = k.Runes[i:], true
		}
		over := !text && m.tooSoon(one)
		_, cmd := m.Update(one)
		cmds = append(cmds, cmd)
		if text || over {
			break
		}
	}
	return tea.Batch(cmds...)
}

// restOf is what follows Alt+[ and Alt+] when they are the start of a sequence.
var restOf = map[rune]*regexp.Regexp{'[': regexp.MustCompile("^[0-?]+[ -/]*[@-~]"), ']': regexp.MustCompile("^[0-9]+;.*")}

// whole takes away what is left of a sequence; the menu has no key like it. The
// end of a full read can cut a turn of the wheel in two, and the terminal's answer
// about its colours can come late: Bubble Tea makes Alt+[ and Alt+] of the start of
// these, and letters of the rest, which come next however long the line hangs.
func (m *model) whole(k tea.KeyMsg) (tea.KeyMsg, bool) {
	rest := restOf[m.cut]
	m.cut = 0
	switch s := string(k.Runes); {
	case k.Type != tea.KeyRunes || k.Paste:
	case k.Alt && (s == "[" || s == "]" || s == "\\"): // the last one ends an answer
		m.cut = k.Runes[0]
		return k, false
	case !k.Alt && rest != nil:
		k.Runes = []rune(strings.TrimPrefix(s, rest.FindString(s)))
		return k, len(k.Runes) > 0
	}
	return k, true
}

// quit ends the menu. What is typed from then on is for the shell.
func (m *model) quit() tea.Cmd {
	m.over = true
	return tea.Quit
}

func (m *model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		return m, nil

	case sampleMsg:
		m.cpu, m.ram, m.disk = msg.cpu, msg.ram, msg.disk
		if !m.lastNet.IsZero() && msg.sent >= m.lastSent && msg.recv >= m.lastRecv {
			dt := msg.at.Sub(m.lastNet).Seconds()
			if dt > 0 {
				m.up = float64(msg.sent-m.lastSent) / dt
				m.down = float64(msg.recv-m.lastRecv) / dt
			}
		}
		m.lastSent, m.lastRecv, m.lastNet = msg.sent, msg.recv, msg.at
		m.cpuH = push(m.cpuH, m.cpu)
		m.downH = push(m.downH, m.down)
		m.upH = push(m.upH, m.up)
		m.ticks++
		cmds := []tea.Cmd{m.sampleCmd()}
		if m.ticks%3 == 0 {
			cmds = append(cmds, m.snapCmd())
		}
		return m, tea.Batch(cmds...)

	case snapMsg:
		if msg.silent { // no answer is not an empty panel
			msg.records = m.snap.records
		}
		m.onUser(func() { m.snap = snapshot(msg) })
		return m, nil

	case panelMsg:
		m.panel = string(msg)
		if md := m.modal; md != nil && md.token != "" { // the open box can have waited for it
			md.link = subLink(m.st, m.panel, md.token)
		}
		return m, nil

	case logMsg:
		m.logs = append(m.logs, string(msg))
		if len(m.logs) > 2000 {
			m.logs = m.logs[len(m.logs)-2000:]
		}
		if m.logOff > 0 {
			m.logOff++ // what is being read stays in place
		}
		return m, m.waitLog()

	case actionMsg:
		m.modal = nil
		m.say(msg.note, msg.err)
		if msg.quit && msg.err == nil {
			return m, m.quit()
		}
		// a program that borrowed the terminal (the database page) leaves the mouse off
		return m, tea.Batch(tea.EnableMouseCellMotion, m.snapCmd(), m.panelCmd(), toastLater(m.toastAt))

	case toastClear:
		if msg.at.Equal(m.toastAt) && !m.phone() { // there it stays until the next key
			m.toast = ""
		}
		return m, nil

	case spinner.TickMsg:
		var c tea.Cmd
		m.spin, c = m.spin.Update(msg)
		return m, c

	case askMsg:
		return m, m.ask()

	case lateMsg:
		if m.leaving {
			return m, tea.Quit
		}
		return m, nil

	case glitchMsg:
		return m, m.glitch()

	case tea.MouseMsg:
		m.opening = min(m.opening, 1)
		return m, m.mouse(msg)

	case tea.KeyMsg:
		m.opening = min(m.opening, 1)
		return m, m.key(msg)
	}
	return m, m.heard(msg)
}

func push(h []float64, v float64) []float64 {
	h = append(h, v)
	if len(h) > 240 {
		h = h[len(h)-240:]
	}
	return h
}

func (m *model) key(k tea.KeyMsg) tea.Cmd {
	s := k.String()
	if s == "ctrl+c" {
		return m.quit()
	}
	if m.over {
		return nil
	}
	if m.phone() {
		if m.tiny() && (s != "q" || m.typing()) {
			return nil
		}
		var cmd tea.Cmd
		var done bool
		if k, cmd, done = m.phoneKey(k); done {
			return cmd
		}
		s = k.String()
	}
	// modal first
	if md := m.modal; md != nil {
		switch md.kind {
		case "busy":
			return nil
		case "help", "show":
			if m.panes() {
				_, _, part := m.inBox(m.boxLines())
				if n := part.by(s); part.all > 0 && n != 0 { // it scrolls
					md.top = part.top + n
					return nil
				}
			}
			m.modal = nil
			return nil
		case "menu":
			switch s {
			case "esc", "q":
				m.modal = nil
			case "up", "k", "shift+tab":
				md.choice = (md.choice - 1 + len(md.items)) % len(md.items)
			case "down", "j", "tab":
				md.choice = (md.choice + 1) % len(md.items)
			case "enter":
				it := md.items[md.choice]
				m.modal = nil
				return it.run(m)
			default:
				for _, it := range md.items {
					if s == it.key {
						m.modal = nil
						return it.run(m)
					}
				}
			}
			return nil
		case "confirm":
			switch s {
			case "esc", "n":
				m.modal = nil
			case "left", "right", "tab", "h", "l":
				md.choice = 1 - md.choice
			case "y":
				md.choice = 1
				fallthrough
			case "enter":
				m.modal = nil
				if md.choice == 1 && md.onOK != nil {
					return md.onOK(m, nil)
				}
			}
			return nil
		case "input":
			switch s {
			case "esc":
				m.modal = nil
				return nil
			case "tab", "down":
				md.inputs[md.focus].Blur()
				md.focus = (md.focus + 1) % len(md.inputs)
				return md.inputs[md.focus].Focus()
			case "shift+tab", "up":
				md.inputs[md.focus].Blur()
				md.focus = (md.focus - 1 + len(md.inputs)) % len(md.inputs)
				return md.inputs[md.focus].Focus()
			case "enter":
				return m.submit()
			}
			var c tea.Cmd
			md.inputs[md.focus], c = md.inputs[md.focus].Update(k)
			return c
		}
	}
	// command palette
	if m.palette {
		list := m.filteredCommands()
		switch s {
		case "esc", "ctrl+p":
			m.palette = false
			return nil
		case "up", "shift+tab":
			if len(list) > 0 {
				m.psel = (m.psel - 1 + len(list)) % len(list)
			}
			return nil
		case "down", "tab":
			if len(list) > 0 {
				m.psel = (m.psel + 1) % len(list)
			}
			return nil
		case "pgup", "pgdown":
			m.command(span{room: m.commandRoom()}.by(s))
			return nil
		case "enter":
			m.palette = false
			if m.psel < len(list) {
				return list[m.psel].run(m)
			}
			return nil
		}
		text := m.pfilter.Value()
		var c tea.Cmd
		if m.pfilter, c = m.pfilter.Update(k); m.pfilter.Value() != text { // other commands, from the first one on
			m.psel = 0
		}
		return c
	}
	// user filter
	if m.filtering {
		switch s {
		case "esc":
			m.filtering = false
			m.onUser(func() { m.filter.SetValue("") })
			m.filter.Blur()
			return nil
		case "enter":
			m.filtering = false
			m.filter.Blur()
			return nil
		// a text has no use for these, and the screen names them all the time
		case "up", "down", "pgup", "pgdown":
			return m.contentKey(s)
		case "tab", "ctrl+p":
			m.filtering = false
			m.filter.Blur()
		default:
			text := m.filter.Value()
			var c tea.Cmd
			if m.filter, c = m.filter.Update(k); m.filter.Value() != text { // other matches, from the first one on
				m.userSel = 0
			}
			return c
		}
	}
	// global keys
	switch s {
	case "q":
		return m.quit()
	case "ctrl+p", ":":
		m.palette, m.psel, m.ptop = true, 0, 0
		m.pfilter.SetValue("")
		return m.pfilter.Focus()
	case "ctrl+r":
		return m.runService(0)
	case "ctrl+b":
		return m.backupNow()
	case "tab":
		m.navFocus = !m.navFocus
		return nil
	case "1", "2", "3", "4", "5", "6", "7", "8", "9", "0":
		n, _ := strconv.Atoi(s)
		if n == 0 {
			n = 10
		}
		m.sec, m.navSel, m.itemSel = section(n-1), n-1, 0
		m.navFocus = false
		return nil
	case "/":
		if m.sec == secUsers {
			m.navFocus = false
			return startFilter(m)
		}
	case "?":
		m.modal = &modal{kind: "help", title: "Keys"}
		return nil
	}
	// letters of the section on screen
	switch m.sec {
	case secService:
		for i, a := range serviceActions {
			if s == a.key {
				m.itemSel, m.navFocus = i, false
				return m.runService(i)
			}
		}
	case secBackups:
		if s == "n" {
			return m.backupNow()
		}
	case secUsers:
		if s == "n" {
			return m.newUser()
		}
	}
	if m.navFocus {
		switch s {
		case "up", "k":
			m.navSel = (m.navSel - 1 + len(sections)) % len(sections)
			m.sec, m.itemSel = section(m.navSel), 0
		case "down", "j":
			m.navSel = (m.navSel + 1) % len(sections)
			m.sec, m.itemSel = section(m.navSel), 0
		case "enter", "right", "l":
			m.navFocus = false
		case "pgup", "pgdown", "home", "end": // from here too these mean the page
			return m.contentKey(s)
		}
		return nil
	}
	// content focus
	switch s {
	case "left", "h", "esc":
		m.navFocus = true
		return nil
	}
	return m.contentKey(s)
}

// submit hands a form's fields to its action.
func (m *model) submit() tea.Cmd {
	md := m.modal
	vals := []string{}
	for _, in := range md.inputs {
		vals = append(vals, in.Value())
	}
	m.modal = nil
	cmd := md.onOK(m, vals)
	if m.phone() && m.modal == nil && m.toast != "" && m.toastErr { // refused: typing it all again is hard there
		m.modal = md
		return md.focusOn(0)
	}
	return cmd
}

func (m *model) contentKey(s string) tea.Cmd {
	move := func(n, total int) {
		if total == 0 {
			m.itemSel = 0
			return
		}
		m.itemSel = (m.itemSel + n + total) % total
	}
	switch m.sec {
	case secUsers:
		total := len(m.visibleUsers())
		switch s {
		case "up", "k":
			if m.userSel > 0 {
				m.userSel--
			}
			return nil
		case "down", "j":
			if m.userSel < total-1 {
				m.userSel++
			}
			return nil
		case "enter":
			if list := m.visibleUsers(); m.userSel < len(list) {
				return m.userActions(list[m.userSel])
			}
		}
	case secLogs:
		switch s {
		case "up", "k":
			m.logOff++
		case "down", "j":
			if m.logOff > 0 {
				m.logOff--
			}
		case "pgup": // a page, whatever its lines take
			m.logOff += m.logFits(len(m.logs)-1-m.logOff, -1)
		case "pgdown":
			m.logOff = max(0, m.logOff-m.logFits(len(m.logs)-m.logOff, 1))
		case "home":
			m.logOff = len(m.logs)
		case "end", "G":
			m.logOff = 0
		}
		return nil
	case secBackups:
		switch s {
		case "up", "k":
			move(-1, len(m.snap.backups)+1)
			return nil
		case "down", "j":
			move(1, len(m.snap.backups)+1)
			return nil
		case "enter", "n":
			if m.itemSel == 0 || s == "n" {
				return m.backupNow()
			}
		}
	case secService:
		switch s {
		case "up", "k":
			move(-1, len(serviceActions))
			return nil
		case "down", "j":
			move(1, len(serviceActions))
			return nil
		case "enter":
			return m.runService(m.itemSel)
		}
	}
	if m.panes() { // a phone scrolls in its own way
		_, part := m.sheet()
		m.roll(part.by(s))
	}
	return nil
}

func (m *model) mouse(e tea.MouseMsg) tea.Cmd {
	if m.over {
		return nil
	}
	if m.phone() {
		return m.touch(e)
	}
	switch e.Button {
	case tea.MouseButtonWheelUp:
		m.wheel(-1)
	case tea.MouseButtonWheelDown:
		m.wheel(1)
	case tea.MouseButtonLeft:
		if e.Action != tea.MouseActionPress || m.modal != nil || m.palette {
			return nil
		}
		// the sections start below the header, the frame and an empty line
		row := e.Y - headRows - 2
		if e.X < navWidth(m.w) && row >= 0 && row < len(sections) {
			m.navSel, m.sec, m.itemSel = row, section(row), 0
			return goHome(m) // to the menu column, also out of a search
		}
	}
	return nil
}

// people are the users as their page lists them. A panel can have thousands, and
// to put them in order and to measure their names is most of the work there: it is
// done once for each reading, and the search once for each text.
type people struct {
	read       []*store.User // the reading that the rest is from
	sorted     []*store.User
	long, most int // how wide the longest name and the longest usage are
	text       string
	found      []*store.User // those with that text in their name or note
}

// visibleUsers are the users in the order of their usage, or those of them whom
// the search finds.
func (m *model) visibleUsers() []*store.User {
	plain := func(s string) string { return strings.ToLower(latinDigits(s)) }
	p, all, text := &m.people, m.snap.users, plain(strings.TrimSpace(m.filter.Value()))
	anew := len(p.read) != len(all) || len(all) > 0 && &p.read[0] != &all[0]
	if anew {
		*p = people{read: all, sorted: slices.SortedFunc(slices.Values(all), byUsage)}
		for _, u := range all {
			used, _ := usageOf(u)
			p.long, p.most = max(p.long, lipgloss.Width(u.Name)), max(p.most, lipgloss.Width(used))
		}
	}
	if anew || p.text != text {
		p.text, p.found = text, p.sorted
		if text != "" {
			p.found = nil
			for _, u := range p.sorted {
				if strings.Contains(plain(u.Name), text) || strings.Contains(plain(u.Note), text) {
					p.found = append(p.found, u)
				}
			}
		}
	}
	return p.found
}

// byUsage puts who has used most first. Those who have used the same stand in the
// order in which they were added, and do not trade places when others change.
func byUsage(a, b *store.User) int {
	return cmp.Or(cmp.Compare(b.Used(), a.Used()), cmp.Compare(a.ID, b.ID))
}

// onUser makes the list of the users another one and leaves the light on the user
// who has it, or on its row when that user is gone. From the menu column nobody
// is lit, and the same rows stay in view.
func (m *model) onUser(change func()) {
	if m.sec != secUsers || m.navFocus {
		change()
		return
	}
	lit := int64(-1)
	if list := m.visibleUsers(); m.userSel < len(list) {
		lit = list[m.userSel].ID
	}
	change()
	if i := slices.IndexFunc(m.visibleUsers(), func(u *store.User) bool { return u.ID == lit }); i >= 0 {
		m.userSel = i
	}
}

func (m *model) stop() {
	if m.logCmd != nil && m.logCmd.Process != nil {
		m.logCmd.Process.Kill()
	}
}
