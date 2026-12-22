package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/pedramrj/dunvex/internal/store"
)

// The menu on a computer's terminal, 64 columns or more: no text runs into the
// next one, and from 110 columns up nothing that the menu says itself is cut.

var wideWidths = []int{64, 72, 80, 92, 99, 100, 109, 110, 112, 120, 124, 128, 140, 155, 156, 160, 162, 200}

// wideMenus gives each part of a test a menu of its own on one panel: fifteen
// protocols (the longest names, one on another server, one without a port) and
// 54 users.
func wideMenus(t *testing.T) func(w, h int) *model {
	base := sampleMenu(t, 2)
	s := &base.snap
	s.nodes = []*store.Node{{ID: 7, Name: "frankfurt", Address: "203.0.113.40:62050", Enabled: true, LastSeen: time.Now().Unix()}}
	s.inbounds = nil
	for i, p := range []store.Inbound{
		{Preset: "vless-reality-vision", Remark: "Main", Port: 2443}, {Preset: "trusttunnel", Port: 443}, {Preset: "vless-xicmp", Remark: "xICMP"},
		{Preset: "vless-enc-xhttp", Remark: "Post-quantum", Port: 8081}, {Preset: "amneziawg", Remark: "Amnezia", Port: 51821}, {Preset: "tuic", Port: 4445},
		{Preset: "vless-reality-vision", Remark: "Far", Port: 12443, NodeID: 7}, {Preset: "mtproto", Remark: "Telegram", Port: 8444}, {Preset: "naive", Port: 8445},
		{Preset: "hysteria2", Port: 4446}, {Preset: "mieru", Port: 26915}, {Preset: "anytls", Port: 4447}, {Preset: "trojan-tls", Port: 2083},
		{Preset: "shadowsocks-2022", Remark: "Backup", Port: 8388}, {Preset: "ssh", Port: 2222},
	} {
		p.ID, p.Enabled = int64(100+i), i != 14
		s.inbounds = append(s.inbounds, &p)
	}
	for i := len(s.users); i < 54; i++ {
		u := *s.users[i%12]
		u.Name = fmt.Sprintf("guest-%d", i)
		s.users = append(s.users, &u)
	}
	s.cores, s.memTotal, s.online = 4, 8<<30, 32
	s.an.week, s.an.weekPrev = 290<<30, 258<<30
	s.an.active, s.an.revenue, s.an.currency, s.an.paid, s.an.waiting, s.an.failed = 54, 82, "USD", 21, 1, 3
	s.events = []store.Event{{At: time.Now().Unix(), Kind: "auth", Message: "pedram signed in"}}
	return func(w, h int) *model {
		m := menusOf(base)(w, h)
		m.cpu, m.ram, m.disk = 22, 37, 24
		return m
	}
}

// columnsOf are the texts of a row that stand at least two spaces apart. A
// label in spaced capitals counts as its word.
func columnsOf(row string) []string {
	out := []string{}
	for _, c := range regexp.MustCompile(` {2,}`).Split(strings.Trim(row, " │"), -1) {
		if strings.ToUpper(c) == c && regexp.MustCompile(`^(\S )+\S$`).MatchString(c) {
			c = strings.ReplaceAll(c, " ", "")
		}
		out = append(out, c)
	}
	return out
}

// content are the rows of the page beside the menu column.
func content(t *testing.T, m *model) []string {
	t.Helper()
	out := []string{}
	for _, l := range screenOf(t, m)[headRows+1 : m.h-2] {
		_, l, ok := strings.Cut(l, "││")
		if !ok {
			t.Fatalf("no page beside the menu at %d columns", m.w)
		}
		l, _, _ = strings.Cut(l, "││") // the box of this server, on the widest screens
		out = append(out, strings.TrimSuffix(l, "│"))
	}
	return out
}

// starts are the places where the texts of a row begin.
func starts(row string) (at []int) {
	for _, i := range regexp.MustCompile(`\S+( \S+)*`).FindAllStringIndex(row, -1) {
		at = append(at, lipgloss.Width(row[:i[0]]))
	}
	return at
}

func TestWideMenuColumnCutsNoCount(t *testing.T) {
	menu := wideMenus(t)
	for _, w := range wideWidths {
		for _, many := range []int{15, 130} {
			m := menu(w, 36)
			for len(m.snap.inbounds) < many {
				m.snap.inbounds = append(m.snap.inbounds, m.snap.inbounds[0])
			}
			want := map[section]string{secUsers: "54", secProtocols: "14/15", secServers: "2", secBackups: "2", secLogs: "live"}
			if w < 100 { // two columns less
				want[secProtocols], want[secLogs] = "14", ""
			}
			if many == 130 { // "129/130" never fits: those that are on
				want[secProtocols] = "129"
			}
			for at := range sections {
				for _, focus := range []bool{true, false} {
					m.sec, m.navSel, m.navFocus = section(at), at, focus
					screen := screenOf(t, m)
					for i, s := range sections {
						row, _, _ := strings.Cut(screen[headRows+2+i], "││")
						got := strings.Join(strings.Fields(strings.Trim(row, "│▌› ")), " ")
						if text := strings.TrimSpace(sectionKey(i) + " " + s.name + " " + want[section(i)]); got != text {
							t.Errorf("%d columns, %s open: the menu says %q, want %q", w, sections[at].name, got, text)
						}
					}
				}
			}
			for at, s := range sections { // a click opens the row it lands on
				m.Update(tea.MouseMsg{X: 4, Y: headRows + 2 + at, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
				if m.sec != section(at) {
					t.Errorf("%d columns: a click on %q opened %q", w, s.name, sections[m.sec].name)
				}
			}
		}
	}
}

func TestWideListsHaveWholeHeadings(t *testing.T) {
	menu := wideMenus(t)
	for _, w := range wideWidths {
		m := menu(w, 36)
		m.open(secUsers)
		want := []string{"NAME", "STATE", "USAGE", "ENDS", "DEVICES"}
		if w < 108 { // name, state and usage only
			want = want[:3]
		}
		rows := content(t, m)
		if got := columnsOf(rows[2]); !slices.Equal(got, want) {
			t.Errorf("%d columns: the users' headings are %q, want %q", w, got, want)
		}
		for _, row := range rows[3:] {
			if strings.Contains(row, "…") {
				t.Errorf("%d columns: a user's row is cut: %q", w, row)
			}
		}

		m.open(secProtocols)
		rows = content(t, m)
		got := columnsOf(rows[1])
		for _, h := range []string{"NAME", "PORT", "STATE"} {
			if !slices.Contains(got, h) {
				t.Errorf("%d columns: the protocols' headings are %q, without %q", w, got, h)
			}
		}
		if w >= 110 && !slices.Equal(got, []string{"NAME", "PROTOCOL", "PORT", "CORE", "STATE"}) {
			t.Errorf("%d columns: the protocols' headings are %q", w, got)
		}
		for i, in := range m.snap.inbounds {
			port, state := fmt.Sprintf(":%d", in.Port), "● on"
			switch {
			case in.Preset == "vless-xicmp":
				port = "ping"
			case in.NodeID == 7 && w >= 100: // in smaller terminals the server's name may be cut, its port never
				port = "frankfurt :12443"
			}
			if !in.Enabled {
				state = "○ off"
			}
			if row := rows[2+i]; !strings.Contains(row, " "+port+" ") || !strings.HasSuffix(strings.TrimSpace(row), state) {
				t.Errorf("%d columns: %s has %q, want %q and %q", w, in.Preset, row, port, state)
			} else if w >= 100 && in.Preset == "vless-reality-vision" && !strings.Contains(row, "VLESS · Reality · Vision ") {
				t.Errorf("%d columns: the name of a common protocol is cut: %q", w, row)
			}
		}
	}
	for _, w := range wideWidths {
		if w < 110 {
			continue
		}
		m := menu(w, 36)
		m.open(secServers)
		if got, want := columnsOf(content(t, m)[1]), []string{"NAME", "ROLE", "ADDRESS", "SEEN", "PROTOCOLS"}; !slices.Equal(got, want) {
			t.Errorf("%d columns: the servers' headings are %q, want %q", w, got, want)
		}
	}
	// as wide as most terminals are opened: everything in full
	m := menu(120, 36)
	m.open(secUsers)
	shows(t, m, "U S A G E", "E N D S", "D E V I C E S")
	m.snap.nodes = nil
	m.open(secProtocols)
	shows(t, m, "trusttunnel", "VLESS Encryption · XHTTP (post-quantum)", "S T A T E")
	// from 100 columns up the names of the protocols that a new panel starts
	// with are whole, and from 110 up their cores stand beside them
	for _, w := range []int{100, 105, 109, 110} {
		m := menu(w, 36)
		m.snap.inbounds = nil
		for i, p := range []string{"vless-reality-universal", "hysteria2", "vless-reality-xhttp", "mtproto", "trusttunnel", "amneziawg", "mieru", "vless-xicmp"} {
			m.snap.inbounds = append(m.snap.inbounds, &store.Inbound{ID: int64(i + 1), Preset: p, Remark: "Number " + strconv.Itoa(i+1), Port: 51821, Enabled: true})
		}
		m.open(secProtocols)
		shows(t, m, "VLESS · Reality · Vision (universal) ", " :51821 ", " ping ")
		if w >= 110 {
			shows(t, m, "trusttunnel ● on")
		}
	}
}

// xICMP lives in pings: it has no port to show, on any screen.
func TestMenuShowsNoPortWhereThereIsNone(t *testing.T) {
	menu := wideMenus(t)
	for _, size := range [][2]int{{120, 90}, {80, 120}, {44, 160}} {
		m := menu(size[0], size[1])
		for _, sec := range []section{secDash, secProtocols} {
			m.open(sec)
			shows(t, m, "ping")
			for _, row := range screenOf(t, m) {
				if regexp.MustCompile(`:0\b`).MatchString(row) && strings.Contains(row, "ICMP") {
					t.Errorf("%dx%d, %s: %q", size[0], size[1], sections[sec].name, row)
				}
			}
		}
	}
}

func TestWideFiguresSayWhatFits(t *testing.T) {
	menu := wideMenus(t)
	for _, w := range wideWidths {
		m := menu(w, 36)
		m.snap.memTotal = 128 << 30
		for _, users := range []int{54, 12345} {
			if w < 80 {
				break // the boxes are too small there
			}
			for len(m.snap.users) < users {
				m.snap.users = append(m.snap.users, m.snap.users[1])
			}
			m.open(secDash)
			for _, row := range content(t, m)[1:7] { // the four boxes
				if strings.Contains(row, "…") {
					t.Errorf("%d columns, %d users: a box of the dashboard is cut: %q", w, users, row)
				}
			}
			shows(t, m, fmt.Sprintf("of %d", users))
		}
		m.open(secAnalytics)
		rows := content(t, m)[1:4]
		if w >= 80 && strings.Contains(strings.Join(rows, ""), "…") {
			t.Errorf("%d columns: the figures of Analytics are cut:\n%s", w, strings.Join(rows, "\n"))
		}
		if got := columnsOf(rows[0]); w >= 80 && !slices.Equal(got, []string{"TRAFFIC", "ACTIVE", "REVENUE", "SIGN-INS"}) {
			t.Errorf("%d columns: the figures are headed %q", w, got)
		}
		if w >= 80 && !slices.Equal(starts(rows[2]), starts(rows[0])) {
			t.Errorf("%d columns: the lines of Analytics do not stand under their labels:\n%s", w, strings.Join(rows, "\n"))
		}
	}
	m := menu(120, 36)
	m.open(secDash)
	shows(t, m, fmt.Sprintf("of 54 · %d active", m.statusCounts()[store.StatusActive]))
	m.open(secAnalytics)
	shows(t, m, "7 days · before 258.0 GB", "users this week", "month · 21 paid · 1 waiting", "failed · 7 days")
}

// From 110 columns up no page cuts a word of its own or a link, and at no width
// does a label touch the value beside it. Names may be cut, so the protocols
// with the longest ones are left out here.
func TestWidePagesKeepTheirWordsWhole(t *testing.T) {
	menu := wideMenus(t)
	defer func(hook string) { loginMenuScript = hook }(loginMenuScript)
	hook := filepath.Join(t.TempDir(), "dunvex.sh")
	if err := os.WriteFile(hook, []byte("# Dunvex"), 0o600); err != nil {
		t.Fatal(err)
	}
	long := func(in *store.Inbound) bool {
		_, name, _, _ := protocolWords(in)
		return lipgloss.Width(in.Remark+" · "+name) > 34
	}
	touching := regexp.MustCompile(`([A-Z&] ){2}[A-Z][^ │…]`)
	for _, w := range wideWidths {
		for _, fresh := range []bool{false, true} { // a panel in use, and one without an owner or another server
			m := menu(w, 60)
			m.panel, m.snap.hostname, m.snap.osName, m.snap.kernel = "http://203.0.113.140:20530/x7k2p9q4w1ab/", "vps", "ubuntu 24.04", "6.8.0-155-generic"
			m.snap.since, m.snap.uptime = time.Now().Add(-(123*24+23)*time.Hour), (123*24+23)*3600
			m.down, m.up = 1023.9*(1<<20), 1023.9*(1<<20)
			m.downH, m.upH, m.cpuH = []float64{m.down}, []float64{m.up}, make([]float64, 240)
			m.snap.inbounds = slices.DeleteFunc(slices.Clone(m.snap.inbounds), long)
			m.st.SetSetting("setup_token", "")
			loginMenuScript = hook
			if fresh {
				m.snap.nodes = nil
				m.st.SetSetting("setup_token", "0123456789abcdef0123456789abcdef")
				loginMenuScript = hook + ".off"
			}
			for at, s := range sections {
				m.open(section(at))
				for _, row := range screenOf(t, m)[3:] {
					if touching.MatchString(row) {
						t.Errorf("%d columns, %s: a label touches what stands beside it: %q", w, s.name, row)
					}
					if w >= 110 && strings.Contains(row, "…") {
						t.Errorf("%d columns, %s: a row is cut: %q", w, s.name, row)
					}
				}
			}
		}
	}
	// a server says more of its database than the one of a test
	if got := fit(57, databaseWords("17.12 (Ubuntu 17.12-1.pgdg24.04+1)", "postgres://dunvex:xxxxx@127.0.0.1:5432/dunvex?sslmode=disable")...); got != "PostgreSQL 17.12 · 127.0.0.1:5432/dunvex" {
		t.Errorf("at 110 columns Service says of the database: %q", got)
	}
	// one reading a second, one column each
	m := menu(156, 60)
	m.cpuH = make([]float64, 240)
	shows(t, m, "C P U   ·   L A S T   3 4 S")
}

// The label of the upload stands over its own chart, however fast the line is.
func TestWideSpeedsStandOverTheirCharts(t *testing.T) {
	menu := wideMenus(t)
	for _, w := range wideWidths {
		for _, speed := range []float64{900, 9.9 * (1 << 20), 1023.9 * (1 << 20)} {
			m := menu(w, 60)
			m.down, m.up, m.downH, m.upH = speed, speed, nil, nil
			for range 240 {
				m.downH, m.upH = append(m.downH, speed), append(m.upH, speed)
			}
			m.open(secDash)
			rows := content(t, m)
			i := slices.IndexFunc(rows, func(r string) bool { return strings.Contains(r, "D O W N L O A D") || strings.Contains(r, "DOWNLOAD") })
			if i < 0 {
				t.Fatalf("%d columns: no download on the dashboard", w)
			}
			chart := starts(rows[i+5])
			up := regexp.MustCompile(`U P L O A D|UPLOAD`).FindStringIndex(rows[i])
			if up == nil || len(chart) != 2 || lipgloss.Width(rows[i][:up[0]]) != chart[1] {
				t.Errorf("%d columns, %s/s: the upload does not stand over its chart:\n%s\n%s", w, human(uint64(speed)), rows[i], rows[i+5])
			}
		}
	}
}

// takes is how many double-clicks it needs to take a text from the screen: one
// when it stands in a row with only spaces around it, and one more for every row
// in which it goes on. 0: it does not stand there like that.
func takes(rows []string, text string) int {
	for i, row := range rows {
		if slices.Contains(strings.Fields(row), text) {
			return 1
		}
		rest := text
		for n, row := range rows[i:] {
			words := strings.Fields(row)
			if len(words) == 0 || n > 0 && len(words) > 1 || !strings.HasPrefix(rest, words[len(words)-1]) {
				break
			}
			if rest = rest[len(words[len(words)-1]):]; rest == "" {
				return n + 1
			}
		}
	}
	return 0
}

// People take the setup link from this page with a double-click, and whoever
// has it owns the panel. So no label touches it, it is whole, and it goes on in
// a second row only where the page is narrower than the link.
func TestLoginLinksStandAlone(t *testing.T) {
	menu := wideMenus(t)
	for w := 46; w <= 200; w++ {
		for _, panel := range []string{"http://192.0.2.1:443/x7k2p9q4w1ab/", "http://203.0.113.140:20530/x7k2p9q4w1ab/", "https://a-long-name-for-a-panel.example.com:20530/x7k2p9q4w1ab/"} {
			for _, token := range []string{"", "0123456789abcdef0123456789abcdef"} {
				m := menu(w, 60)
				m.panel, m.snap.admins = panel, []string{"pedram"}
				m.st.SetSetting("setup_token", token)
				m.open(secLogin)
				room, rows := w-2, []string(nil) // on a phone's page
				if m.phone() {
					rows = screenOf(t, m)
				} else {
					room, rows = w-navWidth(w)-rightWidth(w)-4, content(t, m)
				}
				labels, alone, says := []string{"panel", "admins", "password", "sub path"}, []string{panel, "pedram", "/sub/", "hidden"}, "hidden · reset it in Service"
				if token != "" {
					labels, alone, says = []string{"panel", "setup link"}, []string{panel, panel + "#/setup/" + token}, "not created yet"
					switch {
					case m.phone():
						says = "no account yet: open the setup link to choose"
					case w >= 110:
						says += " · open the setup link to c"
					}
				}
				all := strings.Join(strings.Fields(strings.Join(rows, " ")), " ")
				for _, name := range labels {
					if !strings.Contains(all, ansi.Strip(tight(name))) && !strings.Contains(all, strings.Join(strings.Fields(ansi.Strip(ss(name))), " ")) {
						t.Errorf("%d columns: no label %q", w, name)
					}
				}
				for _, text := range alone {
					if got, want := takes(rows, text), (len(text)+room-1)/room; got != want {
						t.Errorf("%d columns: it takes %d double-clicks to have %s, want %d:\n%s", w, got, text, want, strings.Join(rows[:12], "\n"))
					}
				}
				if !strings.Contains(all, says) {
					t.Errorf("%d columns: nowhere %q:\n%s", w, says, strings.Join(rows[:12], "\n"))
				}
			}
		}
	}
}

// Nobody can scan a QR code with a piece missing: the page shows all of it, or
// says how large the window has to be.
func TestLoginCodeIsWholeOrSaysWhatItNeeds(t *testing.T) {
	menu := wideMenus(t)
	needs := regexp.MustCompile(`needs a window (\d+) (columns wide|rows high)`)
	for _, size := range [][2]int{{64, 18}, {64, 60}, {68, 24}, {80, 24}, {100, 30}, {110, 36}, {120, 30}, {120, 36}, {156, 40}} {
		for _, token := range []string{"", "0123456789abcdef0123456789abcdef"} {
			m := menu(size[0], size[1])
			m.panel = "http://203.0.113.140:20530/x7k2p9q4w1ab/"
			m.st.SetSetting("setup_token", token)
			m.open(secLogin)
			asks := func() []string {
				return needs.FindStringSubmatch(strings.Join(strings.Fields(strings.Join(content(t, m), " ")), " "))
			}
			for range 2 { // once for the width, once for the height
				need := asks()
				if need == nil {
					break
				}
				n, _ := strconv.Atoi(need[1])
				side := &m.w
				if need[2] == "rows high" {
					side = &m.h
				}
				if *side = n - 1; asks() == nil {
					t.Errorf("%v: it asks for %d %s, and one less is enough", size, n, need[2])
				}
				*side = n
			}
			code, wide := 0, 0
			for _, row := range content(t, m) {
				if strings.Contains(row, "▀▀▀▀▀▀▀▀▀▀") {
					code, wide = code+1, max(wide, lipgloss.Width(strings.TrimSpace(row)))
				}
			}
			if wide < 25 || code != (wide+1)/2 || asks() != nil {
				t.Errorf("%v, at %dx%d: the code is %d columns wide and %d rows high:\n%s", size, m.w, m.h, wide, code, strings.Join(content(t, m), "\n"))
			}
		}
	}
}

// On the smallest screen with a menu column the commands have fewer rows, and the chosen one is
// always among them.
func TestWidePaletteFits(t *testing.T) {
	menu := wideMenus(t)
	for _, h := range []int{panesH, panesH + 1, 20, 22, 24, 40} {
		m := menu(80, h)
		m.Update(tea.KeyMsg{Type: tea.KeyCtrlP})
		if !m.palette {
			t.Fatal("no list of commands")
		}
		for i, c := range m.filteredCommands() {
			m.psel = i
			got := strings.Join(screenOf(t, m), "\n")
			if !strings.Contains(got, "▌ "+c.name) || !strings.Contains(got, "choose") {
				t.Errorf("%d rows: %q is chosen, and not on the screen:\n%s", h, c.name, got)
				break
			}
		}
	}
}

// Names of any length, in scripts whose letters are two columns wide or have no width of their own:
// no row is wider than the screen, in either layout.
func TestNamesNeverWidenTheScreen(t *testing.T) {
	menu := wideMenus(t)
	names := []string{strings.Repeat("family-", 9) + "x", strings.Repeat("用户名字非常长的", 4), strings.Repeat("خانه‌ی‌ما-", 7), "a", "عمو", "张伟"}
	for _, size := range [][2]int{{40, 40}, {41, 36}, {47, 46}, {64, 12}, {65, 14}, {66, 16}, {85, 16}, {120, 14}, {64, 18}, {80, 24}, {126, 46}, {132, 46}, {180, 50}} {
		m := menu(size[0], size[1])
		m.snap.users, m.snap.inbounds, m.snap.nodes = slices.Clone(m.snap.users[:12]), slices.Clone(m.snap.inbounds), slices.Clone(m.snap.nodes)
		for i := range m.snap.users {
			u := *m.snap.users[i]
			u.Name = names[i%len(names)]
			m.snap.users[i] = &u
		}
		for i := range m.snap.inbounds {
			in := *m.snap.inbounds[i]
			in.Remark = names[i%len(names)]
			m.snap.inbounds[i] = &in
		}
		for i := range m.snap.nodes {
			n := *m.snap.nodes[i]
			n.Name = names[i%len(names)]
			m.snap.nodes[i] = &n
		}
		for i := range m.snap.top {
			m.snap.top[i].Name = names[i%len(names)]
		}
		for _, keys := range [][]string{{"1"}, {"2"}, {"2", "?"}, {"2", ":"}, {"3"}, {"4"}, {"5"}, {"7"}} {
			m.modal, m.palette = nil, false
			press(m, keys...)
			rows := screenOf(t, m)
			for i, l := range rows {
				if w := lipgloss.Width(l); w > m.w && i > 0 && i < len(rows)-1 {
					t.Errorf("%v, %v: row %d is %d columns wide: %q", size, keys, i+1, w, l)
					break
				}
			}
		}
	}
}

// The shares of the top users begin in one column, whatever script their names are in.
func TestTopUsersStandInColumns(t *testing.T) {
	m := wideMenus(t)(120, 60)
	for i, name := range []string{"ali", "用户名字非常长的用户", "张伟"} {
		m.snap.top = append(m.snap.top[:i:i], append([]store.TopUser{{Name: name, Bytes: int64(3-i) << 30}}, m.snap.top[min(i+1, len(m.snap.top)):]...)...)
	}
	press(m, "1")
	at, n := 0, 0
	for _, l := range content(t, m) {
		if i := strings.Index(l, "━"); i > 0 && regexp.MustCompile(`^ (ali|用户名|张伟)`).MatchString(l) {
			if n++; at == 0 {
				at = lipgloss.Width(l[:i])
			}
			if w := lipgloss.Width(l[:i]); w != at {
				t.Errorf("a share begins at column %d, the first one at %d: %q", w, at, l)
			}
		}
	}
	if n != 3 {
		t.Errorf("%d of the three users are on the page", n)
	}
}

// A box over a text of letters two columns wide may cover half of one on both sides.
func TestBoxOverWideLetters(t *testing.T) {
	for x := range 34 {
		if got := overlay(strings.Repeat("字", 20), "│box│", x, 0); lipgloss.Width(got) != 40 || !strings.Contains(got, "│box│") {
			t.Errorf("at %d the row is %d columns wide, not 40: %q", x, lipgloss.Width(got), ansi.Strip(got))
		}
	}
}
