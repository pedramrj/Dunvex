package main

import (
	"errors"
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

	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
)

// The menu on a computer's terminal, 64 columns or more: no text runs into the
// next one, and nothing that the menu says itself is cut, at any width.

// wideWidths are all of them up to 112 columns, where every column counts, and some above.
var wideWidths = func() (all []int) {
	for w := panesW; w <= 112; w++ {
		all = append(all, w)
	}
	return append(all, 120, 124, 128, 140, 155, 156, 160, 162, 200)
}()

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
		u.ID, u.Name = int64(i+1), fmt.Sprintf("guest-%d", i)
		s.users = append(s.users, &u)
	}
	s.hostname, s.cores, s.memTotal, s.online = "ubuntu-4gb-hel1-2", 4, 8<<30, 32 // not those of the computer that runs the test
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
		_, l, ok := strings.Cut(strings.ReplaceAll(l, "┃", "│"), "││") // the edge of a page that goes on is heavier
		if !ok {
			t.Fatalf("no page beside the menu at %d columns", m.w)
		}
		l, _, _ = strings.Cut(l, "││") // the box of this server, on the widest screens
		out = append(out, strings.TrimSuffix(l, "│"))
	}
	return out
}

// listed are the rows of each thing in a list, from its lamp down to the next one.
func listed(rows []string) (things [][]string) {
	for _, row := range rows {
		text := strings.TrimSpace(row)
		if text == "" && things != nil {
			break
		}
		if strings.HasPrefix(text, "●") || strings.HasPrefix(text, "○") {
			things = append(things, nil)
		}
		if n := len(things); n > 0 {
			things[n-1] = append(things[n-1], row)
		}
	}
	return things
}

// says tells whether some rows have all words of a text, in their order: it may
// go on in the next row, beside others.
func says(rows []string, text string) bool {
	want := strings.Fields(text)
	for _, word := range strings.Fields(strings.Join(rows, " ")) {
		if len(want) > 0 && word == want[0] {
			want = want[1:]
		}
	}
	return len(want) == 0
}

// ownDots are the menu's own texts that have the sign of a cut one in them.
var ownDots = strings.NewReplacer("reading…", "", "working…", "", "1 … 9", "")

func isCut(row string) bool { return strings.Contains(ownDots.Replace(row), "…") }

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
		m := menu(w, 60)
		m.open(secUsers)
		want := []string{"NAME", "STATE", "USAGE", "ENDS", "DEVICES"}
		if w < 108 { // name, state and usage only
			want = want[:3]
		}
		rows := content(t, m)
		if got := columnsOf(rows[2]); !slices.Equal(got, want) {
			t.Errorf("%d columns: the users' headings are %q, want %q", w, got, want)
		}
		for _, key := range []string{"enter actions", "n new user", "/ filter"} {
			if !strings.Contains(rows[0], key) {
				t.Errorf("%d columns: no %q above the users: %q", w, key, rows[0])
			}
		}

		// protocols and servers stand in a table where it has room, and else have
		// their details below their names, as on a phone
		m.open(secProtocols)
		rows = content(t, m)
		want = []string{"NAME", "PROTOCOL", "PORT", "CORE", "STATE"}
		got := columnsOf(rows[1])
		if w >= 80 && !slices.Equal(got, want) && (w >= 110 || !slices.Equal(got, []string{"NAME", "PROTOCOL", "PORT", "STATE"})) {
			t.Errorf("%d columns: the protocols' headings are %q", w, got)
		}
		things := listed(rows)
		if len(things) != len(m.snap.inbounds) {
			t.Fatalf("%d columns: %d protocols on the page, not %d:\n%s", w, len(things), len(m.snap.inbounds), strings.Join(rows, "\n"))
		}
		for i, in := range m.snap.inbounds {
			remark, proto, _, _ := protocolWords(in)
			facts := []string{remark, proto, ":" + strconv.Itoa(in.Port), "on"}
			if in.Preset == "vless-xicmp" {
				facts[2] = "ping"
			}
			if !in.Enabled {
				facts[3] = "off"
			}
			if in.NodeID == 7 {
				facts = append(facts, "frankfurt")
			}
			for _, fact := range facts {
				if !says(things[i], fact) && (fact != "on" || w >= 80) { // below that only what is off says so
					t.Errorf("%d columns: %s does not say %q:\n%s", w, in.Preset, fact, strings.Join(things[i], "\n"))
				}
			}
			if w >= 100 && in.NodeID == 7 && !strings.Contains(things[i][0], "VLESS · Reality · Vision ") {
				t.Errorf("%d columns: the name of a common protocol takes two rows:\n%s", w, strings.Join(things[i], "\n"))
			}
		}

		m.open(secServers)
		rows = content(t, m)
		if got, want := columnsOf(rows[1]), []string{"NAME", "ROLE", "ADDRESS", "SEEN", "PROTOCOLS"}; !slices.Equal(got, want) && (w >= 82 || !slices.Equal(got, []string{"NAME", "SEEN", "PROTOCOLS"})) {
			t.Errorf("%d columns: the servers' headings are %q, want %q", w, got, want)
		}
		m.snap.nodes = append(m.snap.nodes[:1:1], &store.Node{ID: 8, Name: "tehran", Address: "relay.a-long-name.example.com", Enabled: true, Role: store.RoleRelay, RelayMode: store.RelayBridge, LastSeen: time.Now().Add(-(123*24 + 23) * time.Hour).Unix()},
			&store.Node{ID: 9, Name: "spare", Address: "198.51.100.7", Role: store.RoleServer})
		things = listed(content(t, m))
		for i, facts := range [][]string{{"this server", "main", "ubuntu-4gb-hel1-2", "14"}, {"frankfurt", "203.0.113.40:62050", "now", "1"},
			{"tehran", "bridge relay", "relay.a-long-name.example.com", "123d 23h", "0"}, {"spare", "server", "198.51.100.7", "off", "0"}} {
			for _, fact := range facts {
				if i >= len(things) || !says(things[i], fact) {
					t.Errorf("%d columns: nowhere %q of %s:\n%s", w, fact, facts[0], strings.Join(content(t, m), "\n"))
				}
			}
		}
	}
	// room to spare goes to the headings first: they are in spaced capitals, as all
	// labels of the menu, and far enough apart to be read as five words
	spaced := regexp.MustCompile(`N A M E {3,}P R O T O C O L {3,}P O R T {3,}(C O R E {3,})?S T A T E`)
	for w := 100; w <= 120; w++ {
		m := menu(w, 36)
		for _, list := range [][]*store.Inbound{nil, starters()} {
			if m.snap.inbounds = list; list != nil && w >= 105 && w < 112 {
				continue // the column for the core takes this room
			}
			m.open(secProtocols)
			if heads := content(t, m)[1]; !spaced.MatchString(heads) {
				t.Errorf("%d columns, %d protocols: they are headed %q", w, len(list), heads)
			}
		}
	}
	// as wide as most terminals are opened: everything in full
	m := menu(120, 36)
	m.open(secUsers)
	shows(t, m, "U S A G E", "E N D S", "D E V I C E S")
	m.snap.nodes = nil
	m.open(secProtocols)
	shows(t, m, "trusttunnel", "VLESS Encryption · XHTTP (post-quantum)", "S T A T E")
	// the protocols that a new panel starts with are all on the smallest screen
	// that people have, in a table; from 100 columns up each in one row, and from
	// 110 up their cores stand beside them
	for _, w := range []int{80, 100, 105, 109, 110} {
		m := menu(w, 24)
		m.snap.inbounds = starters()
		m.open(secProtocols)
		rows := content(t, m)
		if got := columnsOf(rows[1]); len(got) < 4 {
			t.Errorf("%d columns: a new panel's protocols are headed %q", w, got)
		}
		things := listed(rows)
		if len(things) != 8 || !says(things[0], "VLESS · Reality · Vision (universal)") || !says(things[7], "VLESS · xICMP (ping tunnel) ping on") && !says(things[7], "VLESS · xICMP ping on (ping tunnel)") {
			t.Errorf("%d columns: not all of a new panel's protocols:\n%s", w, strings.Join(rows, "\n"))
		}
		if w >= 100 {
			shows(t, m, "VLESS · Reality · Vision (universal) ", " :51821 ", " ping ")
		}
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

// The sentence below a list is whole, or not there at all: a low page does not end in the middle of it.
func TestWideNotesAreWhole(t *testing.T) {
	menu := wideMenus(t)
	for _, w := range []int{64, 72, 80, 92, 100, 109} {
		for h := panesH; h <= 60; h++ {
			m := menu(w, h)
			for s, sentence := range map[section][2]string{
				secAnalytics: {"every chart", "· Analytics"}, secProtocols: {"add or change", "· Protocols"}, secServers: {"the live state", "· Servers"},
				secBackups: {"restore a backup", "› Backup"}, secService: {"press the letter", "ask first"},
			} {
				m.open(s)
				page := strings.Join(strings.Fields(strings.Join(content(t, m), " ")), " ")
				if begins, ends := strings.Contains(page, sentence[0]), strings.Contains(page, sentence[1]); begins != ends {
					t.Errorf("%dx%d, %s: the sentence below begins: %v, ends: %v", w, h, sections[s].name, begins, ends)
				} else if h == 60 && !begins {
					t.Errorf("%dx%d, %s: no sentence below", w, h, sections[s].name)
				}
			}
		}
	}
}

// starters are the protocols that a new panel has.
func starters() (list []*store.Inbound) {
	for i, p := range [][2]string{{"vless-reality-universal", "Reality"}, {"hysteria2", "Hysteria2"}, {"vless-reality-xhttp", "Reality XHTTP"}, {"mtproto", "Telegram"},
		{"trusttunnel", "TrustTunnel"}, {"amneziawg", "AmneziaWG"}, {"mieru", "Mieru"}, {"vless-xicmp", "xICMP"}} {
		list = append(list, &store.Inbound{ID: int64(i + 1), Preset: p[0], Remark: p[1], Port: 51821, Enabled: true})
	}
	return list
}

// On a low page a list says less of each thing rather than lose one of them.
func TestWideListsOnALowPage(t *testing.T) {
	menu := wideMenus(t)
	for _, w := range wideWidths {
		m := menu(w, panesH)
		m.snap.inbounds, m.snap.nodes, m.snap.backups = starters(), nil, nil
		for i := range 8 {
			m.snap.nodes = append(m.snap.nodes, &store.Node{ID: int64(i + 1), Name: fmt.Sprintf("bridge-%d", i+1), Address: fmt.Sprintf("bridge-%d.example.com:62050", i+1), Role: store.RoleRelay, RelayMode: store.RelayBridge, Enabled: true})
			m.snap.backups = append(m.snap.backups, backupFile{fmt.Sprintf("/root/dunvex-backup-2026121%d-103211.dump", i), 1 << 20, time.Now()})
		}
		m.open(secProtocols)
		rows := content(t, m)
		for _, in := range m.snap.inbounds {
			if !slices.ContainsFunc(rows, func(r string) bool {
				return strings.Contains(r, in.Remark) && strings.Contains(r, portOf(in)) && strings.Contains(r, "● on")
			}) {
				t.Errorf("%d columns: %s with its port and state is not on a low page:\n%s", w, in.Remark, strings.Join(rows, "\n"))
			}
		}
		// and as much of what it is as fits beside its name, in whole words
		text, known := map[int]string{64: "Reality · VLESS", 72: "Reality · VLESS · Reality", 80: "Reality · VLESS · Reality · Vision"}[w]
		if known && !slices.ContainsFunc(rows, func(r string) bool { return strings.Contains(r, " "+text+"  ") }) {
			t.Errorf("%d columns: no %q on a low page:\n%s", w, text, strings.Join(rows, "\n"))
		}
		m.open(secServers)
		rows = content(t, m)
		for _, n := range m.snap.nodes {
			if !slices.ContainsFunc(rows, func(r string) bool { return strings.Contains(r, n.Name) && strings.Contains(r, "never") }) {
				t.Errorf("%d columns: %s is not on a low page:\n%s", w, n.Name, strings.Join(rows, "\n"))
			}
		}
		m.open(secBackups)
		rows = content(t, m)
		for _, b := range m.snap.backups {
			if name := filepath.Base(b.path); !slices.ContainsFunc(rows, func(r string) bool { return strings.Contains(r, name) }) {
				t.Errorf("%d columns: %s is not on a low page:\n%s", w, name, strings.Join(rows, "\n"))
			}
		}
	}
}

func TestWideFiguresSayWhatFits(t *testing.T) {
	menu := wideMenus(t)
	for _, w := range wideWidths {
		m := menu(w, 36)
		for _, server := range []struct {
			memory uint64
			users  int
			money  int64
			in     string
		}{{8 << 30, 54, 82, "USD"}, {1006 << 20, 1234, 123456000, "Toman"}, {128 << 30, 12345, 98765432, "Toman"}} {
			m.snap.memTotal, m.snap.an.revenue, m.snap.an.currency = server.memory, server.money, server.in
			for len(m.snap.users) < server.users {
				m.snap.users = append(m.snap.users, m.snap.users[1])
			}
			m.open(secDash)
			rows := content(t, m)
			all := rows[:slices.IndexFunc(rows, func(r string) bool { return strings.TrimSpace(r) == "" })] // the four gauges
			facts := []string{"CPU", "4 vCPU", "MEMORY", human(server.memory), "DISK", "ONLINE", "of " + strconv.Itoa(server.users)}
			if w <= 112 { // with more room the figures are drawn, not written
				facts = append(facts, "22%", "37%", "24%", "32")
			}
			for _, fact := range facts {
				if text := strings.Join(columnsOf(strings.ReplaceAll(strings.Join(all, "  "), "│", "  ")), " "); !strings.Contains(text, fact) {
					t.Errorf("%d columns: no gauge says %q:\n%s", w, fact, strings.Join(all, "\n"))
				}
			}

			m.open(secAnalytics)
			rows = content(t, m)[1:]
			heads, values, notes := columnsOf(rows[0]), columnsOf(rows[1]), columnsOf(rows[2])
			names, revenue := []string{"TRAFFIC", "ACTIVE", "REVENUE", "SIGN-INS"}, money(server.money)+" "+server.in
			if slices.Equal(heads, names) {
				if !slices.Contains(values, revenue) || len(notes) != 4 || !slices.Equal(starts(rows[2]), starts(rows[0])) {
					t.Errorf("%d columns: the figures of Analytics do not stand in columns:\n%s", w, strings.Join(rows[:3], "\n"))
				}
				continue
			}
			if w >= 84 || w >= 80 && server.in == "USD" {
				t.Errorf("%d columns: the figures of Analytics have room side by side:\n%s", w, strings.Join(rows[:4], "\n"))
			}
			for i, name := range names { // a row for each: its label, its value and its note
				if texts := columnsOf(rows[i]); len(texts) < 3 || texts[0] != name || name == "REVENUE" && texts[1] != revenue {
					t.Errorf("%d columns: the figure %s is %q", w, name, texts)
				}
			}
		}
	}
	m := menu(120, 36)
	m.open(secDash)
	shows(t, m, fmt.Sprintf("of 54 · %d active", m.statusCounts()[store.StatusActive]))
	m.open(secAnalytics)
	shows(t, m, "7 days · before 258.0 GB", "users this week", "month · 21 paid · 1 waiting", "failed · 7 days")
}

// wideStates are the pages of the menu in all their states, and how to get there.
func wideStates(hook string) map[string]func(m *model) {
	keys := func(keys ...string) func(m *model) { return func(m *model) { press(m, keys...) } }
	states := map[string]func(m *model){
		"Dashboard, not read yet": func(m *model) { m.snap.ready, m.snap.users = false, nil; m.open(secDash) },
		"Users, not read yet":     func(m *model) { m.snap.ready, m.snap.users = false, nil; m.open(secUsers) },
		"Users, none":             func(m *model) { m.snap.users = nil; m.open(secUsers) },
		"Users, a search":         keys("2", "/", "g", "u"),
		"Users, nobody found":     keys("2", "/", "g", "u", "z", "z"),
		"Analytics, no names":     func(m *model) { m.snap.an = noNames(m.snap); m.open(secAnalytics) },
		"Protocols, none":         func(m *model) { m.snap.inbounds = nil; m.open(secProtocols) },
		"Protocols, no names":     func(m *model) { m.snap.inbounds = unnamed(); m.open(secProtocols) },
		"Dashboard, no names":     func(m *model) { m.snap.inbounds = unnamed(); m.open(secDash) },
		"Servers, only this one":  func(m *model) { m.snap.nodes = nil; m.open(secServers) },
		"Live logs, paused":       func(m *model) { m.open(secLogs); m.logOff = 123 },
		"Backups, none":           func(m *model) { m.snap.backups = nil; m.open(secBackups) },
		"Service, no menu":        func(m *model) { loginMenuScript = hook + ".off"; m.open(secService) },
		"Login, no account yet":   func(m *model) { m.st.SetSetting("setup_token", "0123456789abcdef0123456789abcdef"); m.open(secLogin) },
		"no answer":               func(m *model) { m.snap.silent = true; m.open(secDash) },
		"a service that stopped":  func(m *model) { m.snap.service, m.snap.xray = "deactivating", false; m.open(secDash) },
		"a user's actions":        keys("2", "enter"),
		"a user's link":           keys("2", "enter", "l"),
		"more data":               keys("2", "enter", "d"),
		"deleting a user":         keys("2", "enter", "x"),
		"a new user":              keys("2", "n"),
		"a new port":              keys("8", "p"),
		"a new login":             keys("8", "a"),
		"uninstalling":            keys("8", "x"),
		"at work":                 func(m *model) { m.busy("Updating Xray and sing-box", nil) },
		"the keys":                keys("?"),
		"the commands":            keys(":"),
		"a message":               func(m *model) { m.say("Saved /root/dunvex-backup-20261215-103211.dump · 1.2 MB", nil) },
		"a refusal": func(m *model) {
			m.say("", errors.New("Xray not updated, nothing was stopped: Get \"https://api.github.com/repos/XTLS/Xray-core/releases/latest\": context deadline exceeded"))
		},
	}
	for i, s := range sections {
		states[s.name] = func(m *model) { m.open(section(i)) }
	}
	return states
}

// unnamed are all protocols there are, none with a name of its own and one on another server.
func unnamed() (list []*store.Inbound) {
	for i, p := range protocol.All() {
		list = append(list, &store.Inbound{ID: int64(i + 1), Preset: p.ID, Port: 51821, Enabled: true, NodeID: int64(i%2) * 7})
	}
	return list
}

// noNames has shares of such protocols, and an operator that is called what its network is registered as.
func noNames(s snapshot) analyticsSnap {
	s.an.protocols, s.an.operators = nil, []rankRow{{"Iran Telecommunication Company PJS", 80 << 30, colSky}, {"MCI", 1023 << 20, colLight}}
	for i, p := range protocol.All() {
		s.an.protocols = append(s.an.protocols, rankRow{p.Name, int64(90-i) << 30, famColor(p.Group)})
	}
	return s.an
}

// inUse is a menu on a server that has been running for a while.
func inUse(m *model) {
	m.panel, m.snap.osName, m.snap.kernel = "http://203.0.113.140:20530/x7k2p9q4w1ab/", "ubuntu 24.04", "6.8.0-155-generic"
	m.snap.since, m.snap.uptime = time.Now().Add(-(123*24+23)*time.Hour), (123*24+23)*3600
	m.snap.admins, m.snap.tcp, m.snap.udp = []string{"pedram · owner"}, 1234, 98
	m.snap.sysctl = [][2]string{{"net.ipv4.tcp_congestion_control", "cubic"}, {"net.core.default_qdisc", "pfifo_fast"}, {"net.ipv4.tcp_fastopen", "3"}, {"net.ipv4.ip_forward", ""}}
	m.snap.listen = []string{"22/tcp", "443/tcp", "2053/tcp", "8443/tcp", "10085/tcp", "20530/tcp", "20531/tcp", "42001/tcp"}
	m.snap.events = []store.Event{{At: time.Now().Unix(), Kind: "auth", Message: "pedram signed in from 203.0.113.17"},
		{At: time.Now().Add(-47 * time.Hour).Unix(), Kind: "user", Message: "office-1 used 4 devices at once (limit 3) and is paused for 10 minutes"}}
	m.down, m.up = 1023.9*(1<<20), 1023.9*(1<<20)
	m.downH, m.upH, m.cpuH = []float64{m.down}, []float64{m.up}, make([]float64, 240)
	for i := range 200 {
		m.logs = append(m.logs, fmt.Sprintf("2026-12-15T10:21:%02d+0330 ubuntu-4gb-hel1-2 dunvex[812]: %s", i%60, logged[i%len(logged)]))
	}
}

var logged = []string{"core xray started", "warning: the update check of sing-box did not answer in time, it is tried again in ten minutes", "failed sign-in for \"root\" from 198.51.100.12"}

// On every terminal that has panes each page has its words to the end, in all
// its states: no heading, figure, note, hint or protocol is cut, and none touches
// the text beside it. A lower window shows the same pages as a phone.
func TestWidePagesKeepTheirWordsWhole(t *testing.T) {
	once(t)
	menu := wideMenus(t)
	defer func(hook string) { loginMenuScript = hook }(loginMenuScript)
	hook := filepath.Join(t.TempDir(), "dunvex.sh")
	if err := os.WriteFile(hook, []byte("# Dunvex"), 0o600); err != nil {
		t.Fatal(err)
	}
	// after a label in capitals stands a space, and before a lamp too, if not a sign of the row that is chosen
	touching := regexp.MustCompile(`([A-Z&] ){2}[A-Z][^ │…]|[^ │▌›]●`)
	// begins with what stands between two texts, as after a server without a role
	parted := regexp.MustCompile(`(│|^) +· .`)
	for name, open := range wideStates(hook) {
		menu(80, 24).st.SetSetting("setup_token", "")
		for _, w := range wideWidths {
			for _, h := range []int{160, 24, panesH, 12} {
				if list, _, _ := strings.Cut(name, ","); (h == 24 || h == panesH) && list != "Protocols" && list != "Servers" && list != "Backups" {
					continue // the others say the same on a low page
				}
				loginMenuScript = hook
				m := menu(w, h)
				inUse(m)
				open(m)
				rows := screenOf(t, m)
				if m.phone() { // with the lines that are not in view
					p := m.page()
					for _, l := range append(p.fixed, p.lines...) {
						if l.draw != nil {
							l.text = l.draw()
						}
						rows = append(rows, ansi.Strip(l.text))
					}
				} else if h < 160 && m.modal == nil && !m.palette {
					rows = append(rows, wholePage(t, m)...)
				}
				for _, row := range rows {
					switch {
					case isCut(row):
						t.Errorf("%dx%d, %s: a row is cut: %q", w, h, name, row)
					case lipgloss.Width(row) > w:
						t.Errorf("%dx%d, %s: a row is %d columns wide: %q", w, h, name, lipgloss.Width(row), row)
					case touching.MatchString(row):
						t.Errorf("%dx%d, %s: two texts touch: %q", w, h, name, row)
					case parted.MatchString(row) && !strings.Contains(row, "dunvex-backup-"):
						t.Errorf("%dx%d, %s: a row begins with a separator: %q", w, h, name, row)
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

// The log goes by pages that leave no line out, however many rows each one has,
// and back until its first line is at the top.
func TestWideLogLeavesNoLineOut(t *testing.T) {
	menu, number := wideMenus(t), regexp.MustCompile(`line \d+\.`)
	for _, size := range [][2]int{{64, 12}, {64, 18}, {64, 24}, {80, 24}, {99, 30}, {109, 24}, {120, 36}, {200, 60}} {
		m := menu(size[0], size[1])
		m.logs = nil
		for i := range 150 {
			m.logs = append(m.logs, fmt.Sprintf("2026-12-15T10:%02d:11+0330 host dunvex[812]: line %d.%s", i%60, i, strings.Repeat(" and some more words", i%9)))
		}
		m.open(secLogs)
		inView := func() []string { return number.FindAllString(strings.Join(screenOf(t, m), "\n"), -1) }
		for _, key := range []string{"pgup", "pgdown"} {
			seen, at := map[string]bool{}, -1
			for i := 0; i < 300 && at != m.logOff; i++ {
				for _, line := range inView() {
					seen[line] = true
				}
				at = m.logOff
				press(m, key)
			}
			if len(seen) != len(m.logs) || at != m.logOff {
				t.Errorf("%v: %s goes past %d of %d lines and ends %d lines up", size, key, len(m.logs)-len(seen), len(m.logs), m.logOff)
			}
		}
		if last := inView(); !slices.Contains(last, "line 149.") {
			t.Errorf("%v: after the last page down there is no newest line, but %q", size, last)
		}
		for range 2 * len(m.logs) {
			press(m, "up")
		}
		if first := inView(); !slices.Contains(first, "line 0.") || !slices.Contains(first, "line 1.") {
			t.Errorf("%v: at the top of the log are the lines %q", size, first)
		}
	}
}

// A narrow page says less, and still what matters.
func TestWidePagesSayWhatMatters(t *testing.T) {
	menu := wideMenus(t)
	defer func(hook string) { loginMenuScript = hook }(loginMenuScript)
	hook := filepath.Join(t.TempDir(), "dunvex.sh")
	if err := os.WriteFile(hook, []byte("# Dunvex"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, w := range wideWidths {
		loginMenuScript = hook
		m := menu(w, 60)
		inUse(m)
		page := func(s section) []string { m.open(s); return content(t, m) }
		of := func(rows []string, name string) []string { // the row with this name, and the one below
			i := slices.IndexFunc(rows, func(r string) bool { return strings.Contains(r, name) })
			if i < 0 {
				t.Fatalf("%d columns: no %q:\n%s", w, name, strings.Join(rows, "\n"))
			}
			return rows[i : i+2]
		}
		expect := func(rows []string, texts ...string) {
			t.Helper()
			for _, text := range texts {
				if !says(rows, text) {
					t.Errorf("%d columns: nowhere %q:\n%s", w, text, strings.Join(rows, "\n"))
				}
			}
		}
		// what an action does to the login and to the data, and whether the login menu is on
		rows := page(secService)
		if login := of(rows, "Reset admin login")[0]; !strings.Contains(login, "2FA off") {
			t.Errorf("%d columns: nothing says that 2FA goes off: %q", w, login)
		}
		if last := of(rows, "Uninstall")[0]; !strings.Contains(last, "a backup") && !strings.Contains(last, "is backed up") {
			t.Errorf("%d columns: nothing says that there will be a backup: %q", w, last)
		}
		expect(of(rows, "Menu at SSH login")[:1], "on")
		expect(of(rows, "Database")[:1], "PostgreSQL")
		loginMenuScript = hook + ".off"
		expect(of(page(secService), "Menu at SSH login")[:1], "off")
		// what the kernel has, and what it should have
		rows = page(secNetwork)
		expect(of(rows, "tcp_congestion_control"), "cubic should be bbr")
		expect(of(rows, "default_qdisc"), "pfifo_fast should be fq")
		expect(of(rows, "ip_forward"), "— should be 1")
		if ok := of(rows, "tcp_fastopen")[:1]; !says(ok, "3 as it should be") && !says(ok, "3 ok") {
			t.Errorf("%d columns: nothing says that tcp_fastopen is right: %q", w, ok)
		}
		marks := map[int]bool{} // the verdicts beside the values stand in a column
		for _, row := range rows {
			if before, _, ok := strings.Cut(row, "●"); ok && strings.TrimSpace(before) != "" {
				marks[lipgloss.Width(before)] = true
			}
		}
		if len(marks) != 1 {
			t.Errorf("%d columns: the verdicts do not stand in a column:\n%s", w, strings.Join(rows, "\n"))
		}
		// a backup by the name that it has in /root
		rows = page(secBackups)
		if !strings.Contains(of(rows, "20261215")[0], "dunvex-backup-20261215-103211.dump") {
			t.Errorf("%d columns: the name of a backup is not whole:\n%s", w, strings.Join(rows, "\n"))
		}
		expect(of(rows, "20261215"), "1.0 MB")
		expect(of(rows, "Back up now")[:1], "/root")
		// the end of the log, and every line of it whole
		rows = page(secLogs)
		expect(rows, "following", "↑↓ scroll", "pgup pgdn page")
		tight := func(s string) string { return strings.Join(strings.Fields(s), "") } // a row can end at a hyphen
		for _, text := range logged {
			if !strings.Contains(tight(strings.Join(rows, " ")), tight(text)) {
				t.Errorf("%d columns: not all of the line %q:\n%s", w, text, strings.Join(rows, "\n"))
			}
		}
		for _, row := range rows[:len(rows)-3] { // what goes on in a second row stands under its text, where there is room for that
			if w >= 80 && !regexp.MustCompile(`^ (\d\d:\d\d:\d\d| {9}\S|\s*$)`).MatchString(row) {
				t.Errorf("%d columns: a row of the log begins at the time of another: %q", w, row)
			}
		}
		m.logOff = 123
		expect(content(t, m), "paused", "123", "end to follow")
	}
}

// The label of the upload stands over its own chart, however fast the line is.
func TestWideSpeedsStandOverTheirCharts(t *testing.T) {
	menu := wideMenus(t)
	down, up := regexp.MustCompile(`D O W N L O A D|DOWN`), regexp.MustCompile(`U P L O A D|UP`)
	for _, w := range wideWidths {
		first := ""
		for _, speed := range []float64{900, 9.9 * (1 << 20), 1023.9 * (1 << 20)} {
			m := menu(w, 60)
			m.down, m.up, m.downH, m.upH = speed, speed, nil, nil
			for range 240 {
				m.downH, m.upH = append(m.downH, speed), append(m.upH, speed)
			}
			m.open(secDash)
			rows := content(t, m)
			i := slices.IndexFunc(rows, down.MatchString)
			if i < 0 {
				t.Fatalf("%d columns: no download on the dashboard", w)
			}
			chart, at := starts(rows[i+5]), up.FindStringIndex(rows[i])
			if at == nil || len(chart) != 2 || lipgloss.Width(rows[i][:at[0]]) != chart[1] {
				t.Errorf("%d columns, %s/s: the upload does not stand over its chart:\n%s\n%s", w, human(uint64(speed)), rows[i], rows[i+5])
			}
			if word := columnsOf(rows[i])[0]; first == "" {
				first = word
			} else if word != first {
				t.Errorf("%d columns: the label changes with the speed, from %q to %q", w, first, word)
			}
		}
	}
}

// In a box as in a page: what goes on in a second row stands below its own text,
// not at the edge of the box.
func TestWideBoxesKeepTheirColumns(t *testing.T) {
	menu := wideMenus(t)
	for _, box := range []struct{ keys, edge []string }{
		{[]string{"?"}, []string{"Keys", "A N Y W H E R E", "U S E R S   ( 2 )", "S E R V I C E   ( 8 )", "press any key to close"}},
		{[]string{"2", "enter"}, []string{"family-pack", "▌  l  Link & QR  the subscription link to send", "letter run  ·  ↑↓ choose  ·  enter run  ·  esc close"}},
	} {
		for _, w := range wideWidths {
			m := menu(w, 60)
			press(m, box.keys...)
			edge := []string{} // the rows that begin there
			for _, row := range strings.Split(ansi.Strip(m.viewModal()), "\n") {
				if text := strings.TrimPrefix(row, "│  "); text != row && !strings.HasPrefix(text, " ") {
					edge = append(edge, strings.TrimRight(text, " │"))
				}
			}
			if !slices.Equal(edge, box.edge) {
				t.Errorf("%d columns, %v: at the edge of the box stand %q, not %q", w, box.keys, edge, box.edge)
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

// The menu counts the days that a user has left as the panel's page does (view in
// internal/server/api.go): the day that has begun is one of them.
func TestDaysLeftAsOnThePanel(t *testing.T) {
	const now, day = 1_798_000_000, 86400
	for _, c := range []struct {
		left int64
		want string
	}{
		{30 * day, "in 30 days"}, {30*day - 1, "in 30 days"}, {29*day + 1, "in 30 days"}, {29 * day, "in 29 days"},
		{2 * day, "in 2 days"}, {day + 1, "in 2 days"}, {day, "in 1 day"}, {1, "in 1 day"}, {0, "ended"}, {-day, "ended"},
	} {
		if got := endOf(&store.User{ExpireAt: now + c.left}, now); got != c.want {
			t.Errorf("with %d seconds left it says %q, not %q", c.left, got, c.want)
		}
	}
	if got := endOf(&store.User{DurationDays: 30}, now); got != "30d from use" {
		t.Errorf("before the first use it says %q", got)
	}
	if got := endOf(&store.User{}, now); got != "never" {
		t.Errorf("without an end it says %q", got)
	}
}

// Nobody can scan a QR code with a piece missing: the page shows all of it, or
// says how large the window has to be.
func TestLoginCodeIsWholeOrSaysWhatItNeeds(t *testing.T) {
	menu := wideMenus(t)
	for _, size := range [][2]int{{64, 18}, {64, 60}, {68, 24}, {80, 24}, {100, 30}, {110, 36}, {120, 30}, {120, 36}, {156, 40}} {
		for _, token := range []string{"", "0123456789abcdef0123456789abcdef"} {
			m := menu(size[0], size[1])
			m.panel = "http://203.0.113.140:20530/x7k2p9q4w1ab/"
			m.st.SetSetting("setup_token", token)
			m.open(secLogin)
			asks := func() (int, string) { return codeNeeds(strings.Join(content(t, m), " ")) }
			for range 2 { // once for the width, once for the height
				n, what := asks()
				if n == 0 {
					break
				}
				side := &m.w
				if what == "rows high" {
					side = &m.h
				}
				*side = n - 1
				if less, _ := asks(); less == 0 {
					t.Errorf("%v: it asks for %d %s, and one less is enough", size, n, what)
				}
				*side = n
			}
			code, wide := 0, 0
			for _, row := range content(t, m) {
				if strings.Contains(row, "▀▀▀▀▀▀▀▀▀▀") {
					code, wide = code+1, max(wide, lipgloss.Width(strings.TrimSpace(row)))
				}
			}
			if n, _ := asks(); wide < 25 || code != (wide+1)/2 || n != 0 {
				t.Errorf("%v, at %dx%d: the code is %d columns wide and %d rows high:\n%s", size, m.w, m.h, wide, code, strings.Join(content(t, m), "\n"))
			}
			if link, _ := m.loginLink(); scan(t, m.View()) != link {
				t.Errorf("%v, at %dx%d: the code says %q, and the link is %q", size, m.w, m.h, scan(t, m.View()), link)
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

// A long name of a user has the room that is free beside it, or a second row.
func TestWideNamesHaveTheRoomThereIs(t *testing.T) {
	menu := wideMenus(t)
	long, longest := "guest-of-the-house-1", "a-name-with-as-many-letters-as-there-are" // 40 is the most that the menu takes
	for _, w := range wideWidths {
		m := menu(w, 90)
		m.snap.users, m.snap.top = slices.Clone(m.snap.users), slices.Clone(m.snap.top)
		for i, name := range []string{long, longest} {
			u := *m.snap.users[i]
			u.Name = name
			m.snap.users[i], m.snap.top[i].Name = &u, name
		}
		m.open(secUsers)
		rows := content(t, m)
		for _, name := range []string{long, longest} {
			// what the other columns need: 32, and from 80 columns up, where there are two more of them, 69
			page := w - navWidth(w) - rightWidth(w) - 4
			room := page < 80 && page >= len(name)+32 || page >= len(name)+69
			if room && !slices.ContainsFunc(rows, func(r string) bool { return strings.Contains(r, name+" ") }) {
				t.Errorf("%d columns: %s is not whole in the list of the users:\n%s", w, name, strings.Join(rows[:6], "\n"))
			}
		}
		lamps := map[int]bool{}
		for _, r := range rows[3:] {
			if before, _, ok := strings.Cut(r, "●"); ok {
				lamps[lipgloss.Width(before)] = true
			}
		}
		if heads := columnsOf(rows[2]); len(lamps) != 1 || len(heads) != 3 && (w < 108 || len(heads) != 5) {
			t.Errorf("%d columns: the users do not stand in columns, headed %q:\n%s", w, heads, strings.Join(rows[:9], "\n"))
		}
		m.open(secDash)
		rows = content(t, m)
		for _, name := range []string{long, longest} {
			i := slices.IndexFunc(rows, func(r string) bool { return strings.HasPrefix(r, " "+name[:10]) })
			if i < 0 {
				t.Fatalf("%d columns: no %s on the dashboard:\n%s", w, name, strings.Join(rows, "\n"))
			}
			got := strings.Fields(rows[i])[0]
			for k := i + 1; len(got) < len(name) && strings.TrimSpace(rows[k]) != ""; k++ { // it goes on below
				got += strings.Fields(rows[k])[0]
			}
			if got != name {
				t.Errorf("%d columns: %s is not whole among the top users:\n%s", w, name, strings.Join(rows[i:i+3], "\n"))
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
