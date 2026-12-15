package main

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/pedramrj/dunvex/internal/store"
)

// The menu on a computer's terminal, 64 columns or more: what it prints itself
// is never cut and never runs into the next text.

var wideWidths = []int{64, 72, 80, 92, 99, 100, 109, 110, 112, 120, 128, 140, 155, 156, 160, 200}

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
	for _, l := range screenOf(t, m)[4 : m.h-2] {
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
						row, _, _ := strings.Cut(screen[5+i], "││")
						got := strings.Join(strings.Fields(strings.Trim(row, "│● ")), " ")
						if text := strings.TrimSpace(sectionKey(i) + " " + s.name + " " + want[section(i)]); got != text {
							t.Errorf("%d columns, %s open: the menu says %q, want %q", w, sections[at].name, got, text)
						}
					}
				}
			}
			for at, s := range sections { // a click opens the row it lands on
				m.Update(tea.MouseMsg{X: 4, Y: 5 + at, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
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
