// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later
// Additional terms under section 7 of the license: see NOTICE. The author's credit below is one of them.

package main

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/pedramrj/dunvex/internal/store"
)

// The menu on a phone. The panes need 64 columns and 18 rows; a smaller screen
// shows one page at a time instead: the list of sections, then the section that
// is opened, and every question as a page of its own. Phone keyboards often have
// no Esc, Tab or arrow keys, so each page works with letters, digits, Enter,
// Space and Backspace alone, and with a finger: a tap on a line or on a button
// in the last rows.

const (
	panesW, panesH = 64, 18 // the smallest screen for the panes
	pageW, pageH   = 28, 8  // the smallest screen for a page
)

// sectionLetters open the sections from the first page, in their order: a
// letter of each name, so the keyboard can stay on its letters.
const sectionLetters = "duapslbvng"

// phone tells whether the menu shows pages instead of panes.
func (m *model) phone() bool { return m.w > 0 && (m.w < panesW || m.h < panesH) }

// tiny tells whether not even a page fits: only a hint is on the screen then.
func (m *model) tiny() bool { return m.w < pageW || m.h < pageH }

// typing tells whether a letter goes into a text field.
func (m *model) typing() bool {
	if md := m.modal; md != nil {
		return md.kind == "input" && md.focus < len(md.inputs)
	}
	return m.palette || m.filtering
}

// ---------------------------------------------------------------- pages

type action func(m *model) tea.Cmd

// line is one row of a page and what a tap on it does. draw makes its text when
// the row is in view: a panel can have thousands of users.
type line struct {
	text string
	draw func() string
	tap  action
}

// button is a key and its word in the last rows. While a text field takes every
// key, a button has no key and can only be tapped.
type button struct {
	key, word string
	tap       action
	quits     bool // the menu, at one tap
}

// page is what a phone shows: a name on top, lines that scroll, buttons below.
type page struct {
	w       int  // columns for text: the screen without its margins
	top     *int // its first line in view; a section keeps it while a question covers it
	name    string
	red     bool // it asks about something that cannot be undone
	note    string
	noteCol lipgloss.Color
	back    action // a tap on the top line
	fixed   []line // stay under the top line
	lines   []line
	end     bool     // shown from its end: the log
	items   [][2]int // the lines of each thing to choose from
	sel     int      // the chosen one; -1 when there is nothing to choose
	pick    func(m *model, i int)
	yes     int    // the line that says yes to a question; -1 when nothing is asked
	code    [2]int // the lines of the QR code
	buttons []button
}

// page is the page on the screen now.
func (m *model) page() *page {
	p := &page{w: max(pageW, m.w) - 2, top: &m.top, sel: -1, yes: -1, noteCol: colDim}
	switch {
	case m.modal != nil:
		p.top = &m.modal.top
		m.boxPage(p)
	case m.palette:
		p.top = &m.ptop
		m.commandsPage(p)
	case m.navFocus:
		m.databaseState(p)
		m.firstPage(p)
	default:
		m.databaseState(p)
		p.name = sections[m.sec].name
		p.back = goHome
		p.buttons = []button{{key: "h", word: "home", tap: goHome}}
		m.sectionPage(p)
	}
	return p
}

// databaseState says that the readings are old, above those of every section.
func (m *model) databaseState(p *page) {
	if m.snap.silent {
		p.fixed = append(p.fixed, line{text: " " + stWarn.Render("Database does not answer")})
	}
}

// goHome shows a phone's first page, or gives the keys to the menu column. A
// search that is being typed ends and keeps its text, as with Enter.
func goHome(m *model) tea.Cmd {
	m.filtering = false
	m.filter.Blur()
	m.navFocus = true
	return nil
}

func (p *page) add(rows ...string) {
	for _, r := range rows {
		p.lines = append(p.lines, line{text: " " + r})
	}
}

// say adds a paragraph.
func (p *page) say(st lipgloss.Style, text string) {
	for _, r := range wrap(text, p.w) {
		p.add(st.Render(r))
	}
}

// link adds an address, all of it: it is broken at the edge, not shortened. Until
// it is known a word stands there.
func (p *page) link(text string) {
	st := stLight
	if text == "" {
		st = stDim
	}
	for _, r := range strings.Split(ansi.Hardwrap(known(text), p.w, true), "\n") {
		p.add(st.Render(r))
	}
}

// flow adds short texts side by side, as many in a row as fit.
func (p *page) flow(texts ...string) { p.add(flow(p.w, texts...)...) }

// head adds a heading, its readings beside it or, when they do not fit, below.
func (p *page) head(name string, readings ...string) {
	if len(p.lines) > 0 {
		p.add("")
	}
	h := stLabel.Render(strings.ToUpper(name))
	one := strings.Join(append([]string{h}, readings...), "  ")
	if lipgloss.Width(one) <= p.w {
		p.add(one)
		return
	}
	p.add(h)
	p.flow(readings...)
}

// meter is a share of 100 as a row of cells and a figure.
func (p *page) meter(name string, v float64) {
	p.add(stMuted.Render(padTo(name, 8)) + segMeter(v, p.w-13) + stBold.Render(fmt.Sprintf("%4.0f%%", v)))
}

// ranks are names, their shares of the first one and their amounts.
func (p *page) ranks(list []rankRow) {
	nw := 18
	for _, r := range list {
		nw = max(nw, lipgloss.Width(r.name))
	}
	nw = min(nw, max(8, p.w-23))
	for _, r := range list {
		share := float64(r.bytes) / max(float64(list[0].bytes), 1) * 100
		p.add(stText.Render(padTo(trunc(r.name, nw), nw)) + " " + bar(share, p.w-nw-11, r.colour) + stMuted.Render(fmt.Sprintf("%10s", human(uint64(r.bytes)))))
	}
}

// qr adds the QR code of a link, or says what it needs.
func (p *page) qr(link string) {
	if link == "" {
		return
	}
	p.add("")
	if why := nowhere(link); why != "" {
		p.say(stDim, "There is no QR code: "+why+".")
		return
	}
	code, need, _ := qrFor(link, p.w+2, math.MaxInt) // the page scrolls
	if code == nil {
		p.say(stDim, fmt.Sprintf("Its QR code needs %d columns: make the text smaller, or turn the phone.", need))
		return
	}
	p.code = [2]int{len(p.lines), len(p.lines) + len(code)}
	for _, l := range code {
		p.lines = append(p.lines, line{text: strings.Repeat(" ", (p.w+2-lipgloss.Width(code[0]))/2) + l})
	}
}

// entry is a thing in a list: its key or its lamp, its name, a word at the far
// end, and its details below (beside the name on a wide screen).
type entry struct {
	key    string
	lamp   lipgloss.Color
	name   string
	lit    string // a letter in the name that is a key too
	red    bool
	end    string
	endCol lipgloss.Color
	more   string
	now    string // said for the moment in the room of the details
	tap    action
}

// lead is the room before the name.
func (e entry) lead() int {
	switch {
	case e.key != "":
		return lipgloss.Width(e.key) + 4
	case e.lamp != "":
		return 3
	}
	return 1
}

// below are the rows of details under the name; none when they fit beside it.
func (e entry) below(w int) []string {
	if e.more == "" || w >= panesW && e.lead()+max(26, lipgloss.Width(e.name)+2)+lipgloss.Width(e.more)+lipgloss.Width(e.end)+3 <= w {
		return nil
	}
	rows := wrap(e.more, w-e.lead()-1)
	if e.now != "" { // as many rows as before: the lines below stay under a finger
		rows = append([]string{e.now}, make([]string, len(rows)-1)...)
	}
	return rows
}

func (e entry) draw(w int, chosen bool) []string {
	st := func(c lipgloss.Color) lipgloss.Style {
		s := lipgloss.NewStyle().Foreground(c)
		if chosen {
			s = s.Background(colSel)
		}
		return s
	}
	mark := st(colLight).Render(" ")
	if chosen {
		mark = st(colLight).Render("▌") // also seen where a terminal has no such grey
	}
	first := mark
	switch {
	case e.key != "":
		key := stKey.Background(colSel)
		if chosen {
			key = key.Background(colLine2)
		}
		first += key.Render(" "+e.key+" ") + st(colText).Render(" ")
	case e.lamp != "":
		first += st(e.lamp).Render("●") + st(colText).Render(" ")
	}
	name := st(colText).Bold(chosen)
	if e.red {
		name = name.Foreground(colBad)
	}
	end := e.end
	if end != "" {
		end = " " + end
	}
	text := ansi.Truncate(e.name, max(1, w-e.lead()-lipgloss.Width(end)-1), "…")
	if i := strings.Index(strings.ToLower(text), e.lit); e.lit != "" && i >= 0 {
		first += name.Render(text[:i]) + name.Bold(true).Underline(true).Render(text[i:i+1]) + name.Render(text[i+1:])
	} else {
		first += name.Render(text)
	}
	more, beside := st(colDim), e.more
	if chosen {
		more = st(colMuted)
	}
	if e.now != "" {
		more, beside = st(colLight), e.now
	}
	below := e.below(w)
	if e.more != "" && below == nil {
		first += st(colText).Render(strings.Repeat(" ", max(2, 26-lipgloss.Width(text)))) + more.Render(beside)
	}
	first += st(colText).Render(strings.Repeat(" ", max(0, w-lipgloss.Width(first)-lipgloss.Width(end)-1)))
	endCol := e.endCol
	if endCol == "" {
		endCol = colMuted
	}
	rows := []string{first + st(endCol).Render(end+" ")}
	for _, r := range below {
		rows = append(rows, mark+st(colText).Render(strings.Repeat(" ", e.lead()-1))+more.Render(padTo(r, w-e.lead())))
	}
	return rows
}

// show adds an entry that is only read.
func (p *page) show(e entry) { p.put(e, false) }

func (p *page) put(e entry, chosen bool) {
	w := p.w + 2
	for i := 0; i <= len(e.below(w)); i++ {
		i := i
		p.lines = append(p.lines, line{draw: func() string { return e.draw(w, chosen)[i] }, tap: e.tap})
	}
}

// item adds an entry that can be chosen.
func (p *page) item(e entry) {
	from := len(p.lines)
	p.put(e, len(p.items) == p.sel)
	p.items = append(p.items, [2]int{from, len(p.lines)})
}

// accept adds the answer that says yes.
func (p *page) accept(e entry) {
	p.yes = len(p.lines)
	p.item(e)
}

// accepts tells whether line l belongs to that answer.
func (p *page) accepts(l int) bool {
	for _, it := range p.items {
		if it[0] == p.yes {
			return l >= it[0] && l < it[1]
		}
	}
	return false
}

func (p *page) blank(n int) { p.add(make([]string, n)...) }

// together keeps the last two items in view at once: the answers to a question.
func (p *page) together() {
	a, b := &p.items[len(p.items)-2], &p.items[len(p.items)-1]
	a[1], b[0] = b[1], a[0]
}

// wrap breaks a text into rows of w columns. A "·" ends a row rather than begin
// the next one: the space before it does not break.
func wrap(text string, w int) []string {
	rows := ansi.Wrap(strings.ReplaceAll(text, " · ", "\u00a0· "), max(1, w), "")
	return strings.Split(strings.ReplaceAll(rows, "\u00a0", " "), "\n")
}

// ---------------------------------------------------------------- what is on them

// serviceState is the lamp of the service and its word.
func (m *model) serviceState() (string, lipgloss.Color) {
	if m.snap.service == "active" {
		return "● active", colOK
	}
	return "● " + orDash(m.snap.service), colBad
}

// firstPage is the list of sections, with the server's vital signs below it.
func (m *model) firstPage(p *page) {
	p.name = "DUNVEX"
	p.note, p.noteCol = m.serviceState()
	apart := m.h >= 2*len(sections)+10 // the lines of the list, for a finger
	rows := len(sections)
	if apart {
		rows *= 2
	}
	named := m.w >= 40 && m.h >= rows+13 // the name in large letters, where no reading has to leave the screen for it
	if named {
		p.name = "root"
		if m.snap.hostname != "" {
			p.name += "@" + m.snap.hostname
		}
		if m.h >= rows+16 {
			p.fixed = append(p.fixed, line{})
		}
		name := m.name(m.w < 48)
		for _, r := range append(name, "  "+author(lipgloss.Width(name[0])-4), "") {
			p.fixed = append(p.fixed, line{text: strings.Repeat(" ", (m.w-lipgloss.Width(name[0]))/2) + r})
		}
	}
	p.sel, p.pick = m.navSel, func(m *model, i int) { m.navSel, m.sec, m.itemSel = i, section(i), 0 }
	p.buttons = []button{{key: "q", word: "quit", tap: pressing("q"), quits: true}, keyed("?", "keys"), keyed(":", "commands")}
	counts := m.navCounts()
	for i, s := range sections {
		open := func(m *model) tea.Cmd { m.open(section(i)); return nil }
		p.item(entry{key: sectionKey(i), name: s.name, lit: sectionLetters[i : i+1], end: counts[section(i)], tap: open})
		if apart {
			p.lines = append(p.lines, line{tap: open})
		}
	}
	p.add("")
	if m.snap.noAdmin {
		p.say(stWarn, "No admin yet: open Login & QR to finish the setup.")
	}
	reading := func(name string, v float64) string {
		return stDim.Render(name+" ") + stBold.Render(fmt.Sprintf("%.0f%%", v))
	}
	p.flow(reading("cpu", m.cpu), reading("memory", m.ram), reading("disk", m.disk))
	p.flow(stDown.Render("down "+human(uint64(m.down))+"/s"), stUp.Render("up "+human(uint64(m.up))+"/s"))
	if m.snap.ready {
		p.add(stMuted.Render(fmt.Sprintf("%d of %d users online", m.snap.online, len(m.snap.users))))
	}
	if named {
		p.add(stDim.Render("dunvex ") + stFaint.Render("› ") + stMuted.Render(Version))
	} else {
		p.add(stDim.Render("powered by ") + stPale.Bold(true).Render("Pedram") + stDim.Render("  "+Version))
	}
}

// open shows a section.
func (m *model) open(s section) { m.sec, m.navSel, m.itemSel, m.navFocus = s, int(s), 0, false }

func (m *model) sectionPage(p *page) {
	switch m.sec {
	case secDash:
		m.dashPage(p)
	case secUsers:
		m.usersPage(p)
	case secAnalytics:
		m.analyticsPage(p)
	case secProtocols:
		p.note = fmt.Sprintf("%d/%d on", m.protocolsOn(), len(m.snap.inbounds))
		for _, in := range m.snap.inbounds {
			remark, name, group, core := protocolWords(in)
			e := entry{lamp: famColor(group), name: remark, end: portOf(in), endCol: colSky, more: core}
			if remark != name {
				e.more = name + " · " + core
			}
			for _, n := range m.snap.nodes {
				if n.ID == in.NodeID {
					e.more += " · on " + n.Name
				}
			}
			if !in.Enabled {
				e.lamp, e.more = colFaint, e.more+" · off"
			}
			p.show(e)
		}
		p.add("")
		p.say(stDim, "Add or change protocols in the web panel: Protocols.")
	case secServers:
		p.note = strconv.Itoa(len(m.snap.nodes) + 1)
		p.show(entry{lamp: colOK, name: "this server", end: "main", more: fmt.Sprintf("%s · %d protocols", orDash(m.snap.hostname), m.protocolsAt(0))})
		for _, n := range m.snap.nodes {
			c, seen := nodeState(n)
			p.show(entry{lamp: c, name: n.Name, end: nodeRole(n), more: fmt.Sprintf("%s · seen %s · %d protocols", n.Address, seen, m.protocolsAt(n.ID))})
		}
		p.add("")
		p.say(stDim, "Add servers and relays, and see their live state, in the web panel: Servers.")
	case secLogs:
		p.end = true
		p.note, p.noteCol = "● following", colOK
		p.buttons = append(p.buttons, keyed("space", "older"))
		if m.logOff > 0 {
			p.note, p.noteCol = fmt.Sprintf("● paused, %d up", m.logOff), colWarn
			p.buttons = append(p.buttons, keyed("j", "newer"), keyed("f", "follow"))
		}
		p.add(m.logRows(p.w, m.h)...)
	case secBackups:
		p.note = strconv.Itoa(len(m.snap.backups))
		p.buttons = append(p.buttons, keyed("n", "back up now"))
		if len(m.snap.backups) == 0 {
			p.say(stDim, "No backups in /root yet.")
		}
		for _, b := range m.snap.backups {
			p.show(entry{lamp: colLeaf, name: strings.TrimPrefix(b.path, "/root/"), more: human(uint64(b.size)) + " · " + b.at.Format("2006-01-02 15:04")})
		}
		p.add("")
		p.say(stDim, "A backup is a copy of the database in /root. Restore one in the web panel: Settings › Backup.")
	case secService:
		p.note, p.noteCol = m.serviceState()
		p.buttons = append(p.buttons, button{key: "enter", word: "run", tap: tapLit})
		p.sel, p.pick = m.itemSel, func(m *model, i int) { m.itemSel = i }
		for i, a := range serviceActions {
			p.item(m.twice(entry{key: a.key, name: a.name, red: i == len(serviceActions)-1, more: m.serviceDesc(a)[0]},
				func(m *model) { m.itemSel = i }, func(m *model) tea.Cmd { return m.runService(i) }))
		}
	case secNetwork:
		m.networkPage(p)
	case secLogin:
		m.loginPage(p)
	}
}

func (m *model) dashPage(p *page) {
	st := m.statusCounts()
	p.note, p.noteCol = m.serviceState()
	p.meter("cpu", m.cpu)
	p.meter("memory", m.ram)
	p.meter("disk", m.disk)
	online := stDim.Render("reading…")
	if m.snap.ready {
		online = stBold.Render(strconv.Itoa(m.snap.online)) + stDim.Render(fmt.Sprintf(" of %d users", len(m.snap.users)))
	}
	p.add(stMuted.Render(padTo("online", 8)) + online)

	p.head("download", stBold.Render(human(uint64(m.down))+"/s"), stDim.Render("peak "+human(uint64(peak(m.downH)))+"/s"))
	p.add(areaChart(m.downH, p.w, 3, colDown, colDownDeep)...)
	p.head("upload", stBold.Render(human(uint64(m.up))+"/s"), stDim.Render("peak "+human(uint64(peak(m.upH)))+"/s"))
	p.add(areaChart(m.upH, p.w, 3, colUp, colUpDeep)...)

	p.head("traffic · 24 hours")
	p.flow(stDim.Render("today ")+stBold.Render(human(uint64(m.snap.today))), stDim.Render("this month ")+stBold.Render(human(uint64(m.snap.month))))
	p.add(columns(m.hourlyTraffic(), p.w, 3)...)
	p.add(stFaint.Render(hourAxis(24, p.w)))

	p.head("users")
	p.flow(
		pill(strconv.Itoa(st[store.StatusActive])+" active", colOK),
		pill(strconv.Itoa(st[store.StatusPending])+" waiting", colSky),
		pill(strconv.Itoa(st[store.StatusLimited])+" data used up", colWarn),
		pill(strconv.Itoa(st[store.StatusExpired])+" ended", colBad),
		pill(strconv.Itoa(st[store.StatusDisabled])+" off", colDim))
	p.add(stack(p.w, []float64{float64(st[store.StatusActive]), float64(st[store.StatusPending]), float64(st[store.StatusLimited]), float64(st[store.StatusExpired]), float64(st[store.StatusDisabled])},
		[]lipgloss.Color{colOK, colSky, colWarn, colBad, colFaint}))

	if len(m.snap.top) > 0 && m.snap.top[0].Bytes > 0 {
		p.head("top users · 30 days")
		list := []rankRow{}
		for _, t := range m.snap.top {
			list = append(list, rankRow{t.Name, t.Bytes, colLight})
		}
		p.ranks(list)
	}
	p.head("protocols", stBold.Render(fmt.Sprintf("%d/%d", m.protocolsOn(), len(m.snap.inbounds)))+stDim.Render(" on"))
	for _, in := range m.snap.inbounds {
		remark, _, group, _ := protocolWords(in)
		c := famColor(group)
		if !in.Enabled {
			c = colFaint
		}
		p.add(led(c) + " " + stText.Render(padTo(trunc(remark, p.w-9), p.w-9)) + " " + stDim.Render(fmt.Sprintf("%6s", portOf(in))))
	}
	if len(m.snap.events) > 0 {
		p.head("recent events")
		for _, e := range m.snap.events {
			for i, r := range wrap(since(time.Unix(e.At, 0))+"  "+e.Message, p.w-2) {
				lead := "  "
				if i == 0 {
					lead = led(eventColour(e)) + " "
				}
				p.add(lead + stMuted.Render(r))
			}
		}
	}
}

func (m *model) usersPage(p *page) {
	list := m.visibleUsers()
	search := m.filtering || m.filter.Value() != ""
	switch {
	case !m.snap.ready:
	case search:
		p.note = fmt.Sprintf("%d of %d", len(list), len(m.snap.users))
	default:
		p.note = strconv.Itoa(len(list))
	}
	if search {
		p.fixed = append(p.fixed, line{text: " " + m.filter.View(), tap: startFilter})
	}
	if m.filtering {
		p.fixed = append(p.fixed, line{text: " " + stDim.Render(trunc("Backspace on an empty line ends this", p.w))})
		p.buttons = []button{keyed("enter", "done"), {word: "Clear", tap: clearFilter}}
	} else {
		if m.filter.Value() != "" {
			p.buttons = append(p.buttons, keyed("a", "all"))
		}
		p.buttons = append(p.buttons, keyed("/", "find"), keyed("n", "new"), keyed("enter", "open"))
	}
	switch {
	case !m.snap.ready:
		p.say(stDim, "reading…")
	case len(m.snap.users) == 0:
		p.say(stDim, "No users yet: n adds one.")
	case len(list) == 0:
		p.say(stDim, "Nobody has that in their name.")
	}
	p.sel, p.pick = m.userSel, func(m *model, i int) { m.userSel = i }
	now := time.Now().Unix()
	for i, u := range list {
		used, _ := usageOf(u)
		status := u.Status(now)
		p.item(entry{lamp: statusColor(status), name: u.Name, end: statusWord(status), endCol: statusColor(status), more: used + " · " + endOf(u, now),
			tap: func(m *model) tea.Cmd {
				m.userSel, m.filtering = i, false
				m.filter.Blur()
				return m.userActions(u)
			}})
	}
}

func startFilter(m *model) tea.Cmd {
	m.filtering = true
	return m.filter.Focus()
}

func clearFilter(m *model) tea.Cmd {
	m.filtering, m.userSel = false, 0
	m.filter.SetValue("")
	m.filter.Blur()
	return nil
}

func (m *model) analyticsPage(p *page) {
	a := m.snap.an
	if !m.snap.ready {
		p.say(stDim, "reading…")
		return
	}
	fig := func(name, value, sub string) {
		p.add(stLabel.Render(padTo(strings.ToUpper(name), 10)) + stBold.Render(value))
		for _, r := range wrap(sub, p.w-10) {
			p.add(strings.Repeat(" ", 10) + stDim.Render(r))
		}
	}
	fig("traffic", human(uint64(a.week))+"  "+change(a.week, a.weekPrev), "7 days · before "+human(uint64(a.weekPrev)))
	fig("active", strconv.FormatInt(a.active, 10), "users this week")
	fig("revenue", money(a.revenue)+" "+a.currency, fmt.Sprintf("month · %d paid · %d waiting", a.paid, a.waiting))
	fig("sign-ins", strconv.FormatInt(a.failed, 10), "failed · 7 days")

	vals := []float64{}
	for _, b := range a.days {
		vals = append(vals, float64(b.Up+b.Down))
	}
	p.head("traffic · 14 days")
	p.add(columns(vals, p.w, 4)...)
	p.add(stFaint.Render(dayAxis(a.days, p.w)))
	for _, r := range []struct {
		name  string
		parts []rankRow
	}{{"protocols · 7 days", a.protocols}, {"operators · 7 days", a.operators}} {
		p.head(r.name)
		p.ranks(r.parts)
		if len(r.parts) == 0 {
			p.add(stDim.Render("nothing counted yet"))
		}
	}
	p.head("users")
	p.flow(pill(strconv.Itoa(a.newMonth)+" new this month", colLight), pill(strconv.Itoa(a.ending3)+" end within 3 days", colWarn), pill(strconv.Itoa(a.nearLimit)+" over 80% of data", colBad))
	p.add("")
	p.say(stDim, "Every chart and drill-down is in the web panel: Analytics.")
}

// logRows are the last n rows of the log, up to the line logOff from its end. Of
// the first line there may be the end only.
func (m *model) logRows(w, n int) (rows []string) {
	for i := len(m.logs) - 1 - m.logOff; i >= 0 && len(rows) < n; i-- {
		rows = append(logLine(m.logs[i], w), rows...)
	}
	return rows[max(0, len(rows)-n):]
}

// logLine is a line of the log in rows of w columns.
func logLine(l string, w int) []string {
	at, rest, st := logParts(strings.ReplaceAll(l, "\t", " "))
	if _, text, ok := strings.Cut(rest, "]: "); ok { // without the host and the process: they are always the same
		rest = text
	}
	part := wrap(at+" "+rest, w)
	if in := lipgloss.Width(at) + 1; w >= 50 && in < 10 { // room to go on under the text, not under its time
		part = strings.Split(at+" "+strings.Join(wrap(rest, w-in), "\n"+strings.Repeat(" ", in)), "\n")
	}
	for k := range part {
		if k == 0 && strings.HasPrefix(part[0], at) {
			part[0] = stFaint.Render(at) + st.Render(part[0][len(at):])
		} else {
			part[k] = st.Render(part[k])
		}
	}
	return part
}

// logFits is how many lines of the log its page or pane has room for, from line i
// on to the newer ones (step 1) or the older ones (-1). It is one at least.
func (m *model) logFits(i, step int) (n int) {
	w, h := m.inner()
	room := logRoom(w, h)
	if m.phone() {
		p, _, _, rows := m.layout()
		w, room = p.w, rows
	}
	for rows := 0; i >= 0 && i < len(m.logs); i += step {
		if rows += len(logLine(m.logs[i], w)); rows > room && n > 0 {
			break
		}
		n++
	}
	return n
}

func (m *model) networkPage(p *page) {
	p.head("kernel tuning")
	for _, kv := range m.snap.sysctl {
		p.say(stDim, kv[0])
		p.add("  " + stBold.Render(padTo(orDash(kv[1]), 6)) + " " + tuneMark(kv[0], kv[1]))
	}
	p.head("connections", stDim.Render("tcp ")+stBold.Render(strconv.Itoa(m.snap.tcp)), stDim.Render("udp ")+stBold.Render(strconv.Itoa(m.snap.udp)))
	p.head("listening tcp ports")
	ports := []string{}
	for _, port := range m.snap.listen {
		ports = append(ports, stSky.Render(port))
	}
	p.flow(ports...)
	p.head("traffic now")
	p.flow(stDown.Render("down "+human(uint64(m.down))+"/s"), stUp.Render("up "+human(uint64(m.up))+"/s"))
}

func (m *model) loginPage(p *page) {
	link, setup := m.loginLink()
	if link != "" {
		p.buttons = append(p.buttons, keyed("c", "copy link"))
	}
	p.head("panel")
	p.link(m.panel)
	if setup {
		p.head("setup link")
		p.link(link)
		p.say(stMuted, "There is no account yet: open the setup link to choose the username and password.")
	} else {
		p.head("admins")
		p.say(stText, orDash(strings.Join(m.snap.admins, ", ")))
		p.head("password")
		p.say(stText, "hidden · reset it in Service")
		p.head("sub path")
		p.link(m.st.GetSetting("sub_path", "/sub/"))
	}
	p.qr(link)
}

// commandsPage is the command palette.
func (m *model) commandsPage(p *page) {
	closed := func(m *model) tea.Cmd { m.palette = false; return nil }
	p.name, p.back = "Commands", closed
	p.fixed = []line{{text: " " + m.pfilter.View()}, {text: " " + stDim.Render(trunc("Backspace on an empty line ends this", p.w))}}
	p.buttons = []button{{key: "enter", word: "run", tap: tapLit}, {word: "Close", tap: closed}}
	p.sel, p.pick = m.psel, func(m *model, i int) { m.psel = i }
	list := m.filteredCommands()
	for i, c := range list {
		p.item(m.twice(entry{name: c.name}, func(m *model) { m.psel = i }, func(m *model) tea.Cmd { m.palette = false; return c.run(m) }))
	}
	if len(list) == 0 {
		p.say(stDim, "nothing matches")
	}
}

// boxPage is what a large screen shows in a box: a question, an action menu, a
// form, a link, the keys.
func (m *model) boxPage(p *page) {
	md := m.modal
	closed := func(m *model) tea.Cmd { m.modal = nil; return nil }
	p.name, p.red, p.back = md.title, md.danger, closed
	choose := func(m *model, i int) { md.choice = i }
	switch md.kind {
	case "busy":
		p.back = nil
		p.add("", m.spin.View()+" "+stMuted.Render("working… please wait"))
	case "menu":
		p.sel, p.pick = md.choice, choose
		for i, it := range md.items {
			p.item(m.twice(entry{key: it.key, name: it.name, red: it.danger, more: it.desc},
				func(*model) { md.choice = i }, func(m *model) tea.Cmd { m.modal = nil; return it.run(m) }))
		}
		p.buttons = []button{keyed("q", "back"), {key: "enter", word: "run", tap: tapLit}}
	case "confirm":
		if lipgloss.Width(md.title) > p.w-2 {
			p.say(stBold, md.title)
		}
		p.say(stText, strings.ReplaceAll(md.msg, "\n", " "))
		yes := "Confirm"
		if md.danger {
			yes = "Yes, remove"
		}
		no, ok := entry{key: "n", name: "Cancel", tap: closed}, entry{key: "y", name: yes, red: md.danger, tap: pressing("y")}
		p.blank(1 + md.stand.above)
		if md.stand.swap {
			p.sel, p.pick = 1-md.choice, func(_ *model, i int) { md.choice = 1 - i }
			p.accept(ok)
			p.blank(1 + md.stand.between)
			p.item(no)
		} else {
			p.sel, p.pick = md.choice, choose
			p.item(no)
			p.blank(1)
			p.accept(ok)
		}
		p.together()
	case "input":
		m.formPage(p)
	case "show":
		p.buttons = []button{keyed("q", "close"), keyed("c", "copy")}
		if md.token == "" {
			for _, r := range strings.Split(md.msg, "\n") {
				p.say(stText, r)
			}
			break
		}
		if md.link == "" {
			p.buttons = p.buttons[:1]
		}
		p.head("subscription link")
		p.link(md.link)
		p.qr(md.link)
	case "help":
		p.buttons = []button{keyed("q", "close")}
		for _, k := range [][2]string{
			{"1 … 9 0", "open a section; on the first page also the letter underlined in its name"},
			{"h", "back to the first page"},
			{"j  k", "down and up"},
			{"space", "the next screen; after the last, the first"},
			{"enter", "open or run what is lit"},
			{"n", "in Users a new user, in Backups a backup"},
			{"/", "on the first page and in Users: find a user"},
			{":", "all commands: type a part of the name"},
			{"q", "one step back, as backspace; on the first page: quit to the shell"},
		} {
			for i, r := range wrap(k[1], p.w-11) {
				if i > 0 {
					k[0] = ""
				}
				p.add(stKey.Render(padTo(k[0], 11)) + stText.Render(r))
			}
		}
		p.add("")
		p.say(stDim, "A finger works too: tap a line, or a button in the last rows. What changes something takes a second tap.")
	}
}

// formPage asks for one field after the other, and then whether to save.
func (m *model) formPage(p *page) {
	md := m.modal
	n := len(md.inputs)
	focus := func(i int) action { return func(*model) tea.Cmd { return md.focusOn(i) } }
	p.sel, p.pick = md.focus, func(m *model, i int) { md.focusOn(i) }
	if md.msg != "" {
		p.say(stMuted, md.msg)
		p.add("")
	}
	for i, in := range md.inputs {
		from := len(p.lines)
		label := in.Placeholder
		in.Placeholder = "" // it stands above the field
		p.lines = append(p.lines, line{text: " " + stDim.Render(trunc(label, p.w)), tap: focus(i)}, line{text: " " + in.View(), tap: focus(i)})
		p.items = append(p.items, [2]int{from, len(p.lines)})
	}
	p.blank(1 + md.stand.above)
	save, cancel := entry{name: "Save"}, entry{name: "Cancel"}
	if md.focus >= n { // a field takes no letters now
		save.key, cancel.key = "y", "n"
	} else {
		p.buttons = []button{keyed("enter", "next line, then Save")}
	}
	save.tap, cancel.tap = func(m *model) tea.Cmd { return m.submit() }, p.back
	p.accept(save)
	p.item(cancel)
	if md.focus >= n { // the buttons that led here are gone: their rows, and one above, stay empty for a finger that comes down again
		p.blank(2 + m.h/16)
		p.items[n+1][1] = len(p.lines)
	}
	p.together()
}

// ---------------------------------------------------------------- the screen

// keyed is a button that does what its key does.
func keyed(key, word string) button { return button{key: key, word: word, tap: pressing(key)} }

// tapLit is a tap on the button for Enter. It does what a tap on the lit line
// does, so it takes a second one too: that line may be lit only because it is
// the first.
func tapLit(m *model) tea.Cmd {
	if p := m.page(); p.sel >= 0 && p.sel < len(p.items) {
		return p.lines[p.items[p.sel][0]].tap(m)
	}
	return nil
}

func pressing(key string) action {
	msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)}
	switch key {
	case "enter":
		msg = tea.KeyMsg{Type: tea.KeyEnter}
	case "space":
		msg = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
	}
	return func(m *model) tea.Cmd { return m.key(msg) }
}

// twice makes an entry that takes two taps: what it does is not undone with
// another tap, and a finger on a small screen slips.
func (m *model) twice(e entry, pick func(m *model), run action) entry {
	switch {
	case m.tapped != e.name:
	case e.more == "":
		e.end, e.endCol = "tap again", colLight
	default:
		e.now = "tap again to run it"
	}
	e.tap = func(m *model) tea.Cmd {
		if m.tapped == e.name {
			m.tapped = ""
			return run(m)
		}
		pick(m)
		m.tapped = e.name
		return nil
	}
	return e
}

func (b button) width() int {
	if b.key == "" {
		return lipgloss.Width(b.word) + 2
	}
	return lipgloss.Width(b.key) + 3 + lipgloss.Width(b.word)
}

func (b button) draw() string {
	if b.key == "" {
		return keycap(b.word)
	}
	return keycap(b.key) + lipgloss.NewStyle().Background(colBar).Foreground(colMuted).Render(" "+b.word)
}

// bar puts the buttons in rows, n at most; the last ones are left out when they
// do not fit.
func (p *page) bar(n int) (rows [][]button) {
	used := p.w + 2
	for _, b := range p.buttons {
		if used+b.width()+2 > p.w+2 {
			if len(rows) == n {
				break
			}
			rows, used = append(rows, nil), 1
		}
		rows[len(rows)-1] = append(rows[len(rows)-1], b)
		used += b.width() + 2
	}
	return rows
}

// message is what the last action said, whole, above the buttons until the next
// key.
func (m *model) message(w int) []string {
	if m.toast == "" {
		return nil
	}
	word, c := "● done ", colOK
	if m.toastErr {
		word, c = "● failed ", colBad
	}
	rows := m.toastRows(word, w)
	st := lipgloss.NewStyle().Background(colBar)
	for i, r := range rows {
		if i == 0 && strings.HasPrefix(r, word) {
			rows[0] = st.Foreground(c).Render(" "+word) + st.Foreground(colText).Render(padTo(r[len(word):], w+1-lipgloss.Width(word)))
			continue
		}
		rows[i] = st.Foreground(colText).Render(padTo(" "+r, w+2))
	}
	return rows
}

// layout is the page with the rows its message and its buttons take, and the
// room left for its lines.
func (m *model) layout() (p *page, msg []string, bar [][]button, room int) {
	p = m.page()
	h := max(pageH, m.h)
	msg = m.message(p.w)
	fit := func() {
		bar = p.bar(1 + h/16)
		room = max(1, h-1-len(p.fixed)-len(msg)-len(bar))
	}
	fit()
	hidden := len(p.lines) - room
	if m.modal != nil && m.modal.kind == "input" {
		hidden -= len(msg) // the next tap ends the message, and must not move the button under it
	}
	if hidden > 0 && !p.end && len(p.buttons) > 0 {
		more := keyed("space", "more")
		if md := m.modal; md != nil && (md.kind == "input" || md.kind == "confirm") || md == nil && (m.palette || m.filtering) {
			more = button{word: "More", tap: func(m *model) tea.Cmd { m.next(); return nil }} // there a space is typed, or chooses
		}
		p.buttons = append([]button{p.buttons[0], more}, p.buttons[1:]...)
		fit()
	}
	if p.code[1]-p.code[0] > room { // however it scrolls
		hint := page{w: p.w}
		hint.say(stDim, "Close the keyboard to see all of the QR code.")
		p.lines = slices.Insert(p.lines, p.code[0], hint.lines...)
	}
	return p, msg, bar, room
}

// window is the first line in view: the one before, moved just enough to show
// all of what is chosen.
func (p *page) window(room int) int {
	if p.end {
		return max(0, len(p.lines)-room)
	}
	chosen := [2]int{}
	if p.sel >= 0 && p.sel < len(p.items) {
		chosen = p.items[p.sel]
	}
	return inView(*p.top, chosen[0], chosen[1], room, len(p.lines))
}

// spot is a part of the screen and what a tap on it does.
type spot struct {
	x, y, w int
	tap     action
	quits   bool
	accepts bool // the answer that says yes
}

// screen draws the page.
func (m *model) screen() (rows []string, spots []spot) {
	p, msg, bar, room := m.layout()
	put := func(text string, tap action) {
		if tap != nil {
			spots = append(spots, spot{x: 0, y: len(rows), w: p.w + 2, tap: tap})
		}
		rows = append(rows, text)
	}
	band := lipgloss.NewStyle().Background(colBar)
	name, badge := p.name, stBadge
	if p.back != nil {
		name = "‹ " + name
	}
	if p.red {
		badge = badge.Background(colBad)
	}
	name = badge.Render(" " + ansi.Truncate(name, p.w-lipgloss.Width(p.note)-1, "…") + " ")
	put(name+band.Render(strings.Repeat(" ", p.w+1-lipgloss.Width(name)-lipgloss.Width(p.note)))+band.Foreground(p.noteCol).Render(p.note+" "), p.back)
	for _, l := range p.fixed {
		put(l.text, l.tap)
	}
	for i, top := 0, p.window(room); i < room; i++ {
		l := line{}
		if top+i < len(p.lines) {
			l = p.lines[top+i]
		}
		if l.draw != nil {
			l.text = l.draw()
		}
		if put(l.text, l.tap); l.tap != nil {
			spots[len(spots)-1].accepts = p.accepts(top + i)
		}
	}
	for _, r := range msg {
		put(r, nil)
	}
	for _, buttons := range bar {
		text, x := band.Render(" "), 1
		for _, b := range buttons {
			spots = append(spots, spot{x: x - 1, y: len(rows), w: b.width() + 2, tap: b.tap, quits: b.quits})
			text += b.draw() + band.Render("  ")
			x += b.width() + 2
		}
		rows = append(rows, ansi.Truncate(text+band.Render(strings.Repeat(" ", max(0, p.w+2-x))), p.w+2, ""))
	}
	return rows, spots
}

func (m *model) viewPhone() string {
	if m.tiny() {
		rows := wrap("Make the text smaller, or turn the phone.", m.w)
		for len(rows) < m.h {
			rows = append(rows, "")
		}
		return strings.Join(rows[:m.h], "\n")
	}
	rows, _ := m.screen()
	return strings.Join(rows, "\n")
}

// settle brings the menu in line with the screen after each change: the fields
// as wide as it is, and what is chosen in view.
func (m *model) settle() {
	fieldW, filterW, commandW := 34, 0, 0
	if m.phone() {
		filterW = max(pageW, m.w) - 6
		fieldW, commandW = min(fieldW, filterW), filterW
	} else if m.panes() { // their rows without the sign before the text and the cursor behind it
		w, _ := m.inner()
		filterW, commandW = w-3, m.paletteWidth()-7
	}
	width := func(f *textinput.Model, w int) {
		if f.Width != w {
			at := f.Position()
			f.Width = w
			f.CursorEnd() // or it goes on showing all that had room before
			f.SetCursor(at)
		}
	}
	width(&m.filter, filterW)
	width(&m.pfilter, commandW)
	if m.modal != nil {
		for i := range m.modal.inputs {
			width(&m.modal.inputs[i], fieldW)
		}
	}
	if m.logOff > 0 { // the log goes back until its first line is at the top
		m.logOff = min(m.logOff, len(m.logs)-m.logFits(0, 1))
	}
	if !m.phone() {
		if md := m.modal; md != nil && len(md.inputs) > 0 && md.focus >= len(md.inputs) { // a box has no line for Save
			md.focusOn(len(md.inputs) - 1)
		}
		if m.toast != "" && time.Since(m.toastAt) > 6*time.Second { // it came while this was a page
			m.toast = ""
		}
		m.settlePanes()
		return
	}
	m.userSel = max(0, min(m.userSel, len(m.visibleUsers())-1))
	m.logOff = max(0, m.logOff)
	at := int(m.sec)
	if m.navFocus {
		at = -1
	}
	if at != m.at { // another section starts at its top
		m.at, m.top = at, 0
	}
	p, _, _, room := m.layout()
	*p.top = p.window(room)
}

// ---------------------------------------------------------------- keys and fingers

// phoneKey does what a key means on a page. A key it leaves (done is false)
// means the same as on a large screen.
func (m *model) phoneKey(k tea.KeyMsg) (_ tea.KeyMsg, cmd tea.Cmd, done bool) {
	m.toast, m.tapped, m.from = "", "", 0 // the next key ends a message, and the wait for a second tap
	m.fromAt = time.Time{}
	s, md := k.String(), m.modal
	switch {
	case md != nil && md.kind == "input":
		cmd, done = m.formKey(s)
		return k, cmd, done
	case md == nil && m.palette:
		if s == "backspace" && m.pfilter.Value() == "" {
			m.palette = false
			return k, nil, true
		}
		return k, nil, false
	case md == nil && m.filtering:
		if s == "backspace" && m.filter.Value() == "" {
			return k, clearFilter(m), true
		}
		return k, nil, false
	}
	// No text is typed here: a letter is a key. Phone keyboards begin with a
	// capital, and Persian and Arabic ones have their own digits.
	if k.Type == tea.KeyRunes && !k.Paste && !k.Alt {
		s = strings.ToLower(latinDigits(s))
		k.Runes = []rune(s)
	}
	p, _, _, room := m.layout()
	long := len(p.lines) > room
	switch {
	case md != nil:
		reads := md.kind == "show" || md.kind == "help"
		switch {
		case md.kind == "busy":
		case s == "backspace", s == "q":
			m.modal = nil
		case md.kind == "confirm" && (s == "j" || s == "k" || s == " "):
			md.choice = 1 - md.choice
		case md.kind == "show" && s == "c":
			if md.token != "" {
				return k, plainScreen(md.link), true
			}
			return k, plainScreen(md.msg), true
		case s == " " && (md.kind == "menu" || reads && long):
			m.next()
		case reads && long && (s == "j" || s == "down"):
			m.scroll(1)
		case reads && long && (s == "k" || s == "up"):
			m.scroll(-1)
		default:
			return k, nil, false
		}
		return k, nil, true
	case m.navFocus:
		if i := strings.Index(sectionLetters, s); len(s) == 1 && i >= 0 {
			m.open(section(i))
			return k, nil, true
		}
		switch s {
		case "/":
			m.open(secUsers)
			return k, startFilter(m), true
		case " ":
			m.next()
			return k, nil, true
		case "j", "k", "q", ":", "?", "enter", "up", "down", "right", "tab", "ctrl+p", "ctrl+r", "ctrl+b", "1", "2", "3", "4", "5", "6", "7", "8", "9", "0":
			return k, nil, false
		}
		return k, nil, true // the actions of the section last seen are out of sight here
	}
	switch {
	case s == "backspace", s == "q": // as on every page; the first one is left with q
		m.navFocus = true
	case s == " ":
		m.next()
	case s == "f" && m.sec == secLogs:
		m.logOff = 0
	case s == "a" && m.sec == secUsers && m.filter.Value() != "":
		clearFilter(m)
	case s == "c" && m.sec == secLogin:
		link, _ := m.loginLink()
		return k, plainScreen(link), true
	case p.sel < 0 && !p.end && (s == "j" || s == "down"):
		m.scroll(1)
	case p.sel < 0 && !p.end && (s == "k" || s == "up"):
		m.scroll(-1)
	default:
		return k, nil, false
	}
	return k, nil, true
}

// formKey goes through a form with Enter: from field to field, then to Save and
// Cancel. Nothing is saved before that, as a keyboard without Esc could not
// take it back.
func (m *model) formKey(s string) (cmd tea.Cmd, done bool) {
	md := m.modal
	n := len(md.inputs)
	if md.focus < n {
		switch s {
		case "enter", "tab", "down":
			return md.focusOn(md.focus + 1), true
		case "shift+tab", "up":
			return md.focusOn(max(0, md.focus-1)), true
		}
		return nil, false
	}
	switch strings.ToLower(s) {
	case "y", "s":
		return m.submit(), true
	case "n", "q", "c", "esc":
		m.modal = nil
	case "enter":
		if md.focus == n {
			return m.submit(), true
		}
		m.modal = nil
	case "backspace":
		return md.focusOn(n - 1), true
	case "shift+tab", "up", "k":
		return md.focusOn(md.focus - 1), true
	case "tab", "down", "j", " ":
		md.focusOn(n + (md.focus+1-n)%2)
	}
	return nil, true
}

// focusOn puts the cursor in field i; after the fields come Save and Cancel.
func (md *modal) focusOn(i int) tea.Cmd {
	for k := range md.inputs {
		md.inputs[k].Blur()
	}
	md.focus = i
	if i < len(md.inputs) {
		return md.inputs[i].Focus()
	}
	return nil
}

// next shows the next screen of a page, and after the last one the first. In a
// list that fits it chooses the next line; in the log it goes back in time.
func (m *model) next() {
	p, _, _, room := m.layout()
	switch top := p.window(room); {
	case p.end:
		m.logOff += m.logFits(len(m.logs)-1-m.logOff, -1)
	case len(p.lines) <= room:
		if len(p.items) > 0 {
			p.pick(m, (p.sel+1)%len(p.items))
		}
	case top+room >= len(p.lines):
		*p.top = 0
		if len(p.items) > 0 {
			p.pick(m, 0)
		}
	default:
		m.scroll(max(1, room-1))
	}
}

// scroll moves a page by n lines. What is chosen in a list comes along when it
// would leave the screen; the answer that is lit, to a question or at the end of
// a form, stays lit.
func (m *model) scroll(n int) {
	p, _, _, room := m.layout()
	if p.end {
		m.logOff -= n
		return
	}
	top := max(0, min(p.window(room)+n, len(p.lines)-room))
	*p.top = top
	if p.sel < 0 || p.sel >= len(p.items) || p.yes >= 0 && p.sel >= len(p.items)-2 { // the last two are the answers
		return
	}
	i := p.sel
	for i+1 < len(p.items) && p.items[i][0] < top {
		i++
	}
	for i > 0 && p.items[i][1] > top+room {
		i--
	}
	if i != p.sel {
		p.pick(m, i)
	}
}

// place is the page a finger is on.
type place struct {
	box          *modal
	palette, nav bool
	sec          section
}

const (
	sameHand = 2 * time.Second        // a tap this soon after another may be meant for the page before
	toRead   = 300 * time.Millisecond // nobody has read "tap again" sooner than this
	sameRead = 50 * time.Millisecond  // no hand presses a key this soon after the last one
)

// touch is a finger on a page: a tap, or a swipe, which comes as the wheel.
//
// On a slow line people tap again before the screen answers, so the taps after
// the one that opened a page come down on a page they have not seen. As long as
// they follow each other on the same row within sameHand, they only light a
// line; and the answer that accepts a question is never near that row. A line
// that hangs for longer lets several taps through at once, on any row: whatever
// the first of them opened or lit, the others run nothing there.
func (m *model) touch(e tea.MouseMsg) tea.Cmd {
	if m.tiny() {
		return nil
	}
	switch {
	case e.Button == tea.MouseButtonWheelUp:
		m.from = 0
		m.scroll(-1)
	case e.Button == tea.MouseButtonWheelDown:
		m.from = 0
		m.scroll(1)
	case e.Button == tea.MouseButtonLeft && e.Action == tea.MouseActionPress:
		_, spots := m.screen() // as it was when the finger came down
		here, waited, said, from := m.place(), m.tapped, m.toast, m.from
		hit := slices.IndexFunc(spots, func(s spot) bool { return e.Y == s.y && e.X >= s.x && e.X < s.x+s.w })
		again := from > 0 && near(e.Y, from) // where a tap opened this page
		since := m.now().Sub(m.fromAt)       // that tap, or the last one that lit a line there
		if since < toRead && (waited != "" || hit >= 0 && spots[hit].accepts) {
			m.fromAt = m.now()
			return nil
		}
		quick := again && waited == "" && since < sameHand // still the same hand
		m.toast, m.from = "", 0
		var cmd tea.Cmd
		if hit >= 0 {
			if spots[hit].quits && quick {
				return nil // "home" was here: the second of two taps on it
			}
			cmd = spots[hit].tap(m)
		}
		switch {
		case m.tapped == "":
		case m.tapped == waited, quick:
			m.tapped = "" // a tap elsewhere, or still the hand that opened the page: not the first of two
		default:
			m.toast = said // it goes with the second tap: nothing may move between the two
		}
		switch {
		case m.place() != here:
			m.from, m.fromAt = max(1, e.Y), m.now() // 0 is no row here, and a finger on the top line slips to the next
			m.keepOff(e.Y)
		case again && !here.first(): // there only "quit" waits for a tap more, and once
			m.from, m.fromAt = from, m.now()
		case m.tapped != "" && !m.fromAt.IsZero(): // what a key opened was seen: there two taps are two taps
			m.fromAt = m.now()
		}
		return cmd
	}
	return nil
}

func (m *model) place() place {
	p := place{m.modal, m.palette, m.navFocus, m.sec}
	if p.nav {
		p.sec = 0 // there it only follows the line that is lit
	}
	return p
}

// first tells whether it is the list of sections.
func (p place) first() bool { return p.nav && p.box == nil && !p.palette }

// near tells whether two taps can be meant for one spot.
func near(a, b int) bool { return a-b <= 1 && b-a <= 1 }

// stand is where the two answers to a question stand: how many empty rows more
// than usual are above and between them, and whether the one that accepts comes
// first.
type stand struct {
	above, between int
	swap           bool
}

// keepOff stands the answers so that the one that accepts is not near row y,
// where a finger has just opened the question: lower, or, where the screen has
// no room for that, the other way round.
func (m *model) keepOff(y int) {
	md := m.modal
	if md == nil {
		return
	}
	best, most := stand{}, -1
	for _, s := range []stand{{}, {above: 1}, {above: 2}, {above: 3}, {swap: true}, {above: -1, between: 1, swap: true}} {
		md.stand = s
		p, _, _, room := m.layout()
		if p.yes < 0 {
			break
		}
		row, far := p.yes-p.window(room), m.h // out of view is far enough
		if row >= 0 && row < room {
			far = max(1+len(p.fixed)+row-y, y-1-len(p.fixed)-row)
		}
		if s.above > 0 && md.kind == "confirm" && len(p.lines) > room {
			continue // the question itself would leave the screen
		}
		if far > most {
			best, most = s, far
		}
		if far > 1 {
			break
		}
	}
	md.stand = best
}

// latinDigits writes Persian and Arabic digits as 0 to 9.
func latinDigits(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case '۰' <= r && r <= '۹':
			return '0' + r - '۰'
		case '٠' <= r && r <= '٩':
			return '0' + r - '٠'
		}
		return r
	}, s)
}

// ---------------------------------------------------------------- the plain screen

// plainText shows a text outside the full-screen menu until Enter is pressed.
// There the terminal itself wraps a long link, so a phone copies or opens it in
// one piece; in the menu it is cut into lines.
type plainText struct {
	text string
	in   io.Reader
	out  io.Writer
}

func (t *plainText) SetStdin(r io.Reader)  { t.in = r }
func (t *plainText) SetStdout(w io.Writer) { t.out = w }
func (t *plainText) SetStderr(io.Writer)   {}

func (t *plainText) Run() error {
	fmt.Fprintf(t.out, "\n  Hold a finger on it to copy it:\n\n%s\n\n  Enter goes back to the menu ", t.text)
	_, err := bufio.NewReader(t.in).ReadString('\n')
	return err
}

func plainScreen(text string) tea.Cmd {
	if text == "" { // a link that is not known yet
		return nil
	}
	return tea.Exec(&plainText{text: text}, func(error) tea.Msg { return tea.EnableMouseCellMotion() })
}
