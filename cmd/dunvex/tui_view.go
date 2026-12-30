// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-only
// Additional terms under section 7 of the license: see NOTICE. The author's credit below is one of them.

package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
)

func navWidth(w int) int {
	if w >= 100 {
		return 24
	}
	return 22
}

func rightWidth(w int) int {
	if w >= 156 {
		return 38
	}
	return 0
}

// View is the whole screen, on the menu's own ground.
func (m *model) View() string {
	if m.w == 0 {
		return ""
	}
	defer m.drawn()
	view := m.picture()
	if m.opening > 1 {
		view = tear(view, m.w, m.shake, m.opening-1)
	}
	return onGround(view, m.w)
}

func (m *model) picture() string {
	if m.phone() {
		return m.viewPhone()
	}
	bodyH := m.h - headRows - 1
	nw, rw := navWidth(m.w), rightWidth(m.w)
	w, h := m.inner()
	nav := pane("menu", nw, bodyH, m.navFocus, m.viewNav(nw-4, h))
	rows, part := m.sheet()
	center := part.marks(pane("dunvex › "+sections[m.sec].name, w+4, bodyH, !m.navFocus, strings.Join(rows, "\n")))
	cols := []string{nav, center}
	if rw > 0 {
		cols = append(cols, pane("this server", rw, bodyH, false, m.viewServer(rw-4, h)))
	}
	screen := header(m.w, m.name(false), Version, m.headerState()) + "\n" + lipgloss.JoinHorizontal(lipgloss.Top, cols...) + "\n" + m.statusBar()

	if m.toast != "" {
		screen = m.drawToast(screen)
	}
	if m.palette {
		box := m.viewPalette()
		screen = overlay(screen, box, (m.w-lipgloss.Width(box))/2, max(2, (m.h-lipgloss.Height(box))/2-2))
	}
	if m.modal != nil {
		box := m.viewModal()
		screen = overlay(screen, box, (m.w-lipgloss.Width(box))/2, max(1, (m.h-lipgloss.Height(box))/2-1))
	}
	return screen
}

// inner is the room that a section has in its pane.
func (m *model) inner() (w, h int) {
	return m.w - navWidth(m.w) - rightWidth(m.w) - 4, m.h - headRows - 3
}

// headerState is the far end of the header: the service lamp, the cores and the clock.
func (m *model) headerState() string {
	s := m.snap
	svc := pill("service "+orDash(s.service), colOK)
	if s.service != "active" {
		svc = pill("service "+orDash(s.service), colBad)
	}
	core := func(name string, running, needed bool) string {
		switch {
		case running:
			return led(colOK) + " " + stMuted.Render(name)
		case !needed:
			return led(colFaint) + " " + stDim.Render(name)
		}
		return led(colBad) + " " + stBad.Render(name)
	}
	return svc + "   " + core("xray", s.xray, s.needX) + "  " + core("sing-box", s.sbox, s.needS) + "   " + stPale.Render(time.Now().Format("15:04:05"))
}

// ---------------------------------------------------------------- navigation

// navCounts is the number beside each section that has one.
func (m *model) navCounts() map[section]string {
	counts := map[section]string{}
	if m.snap.ready {
		counts[secUsers] = strconv.Itoa(len(m.snap.users))
		counts[secProtocols] = fmt.Sprintf("%d/%d", m.protocolsOn(), len(m.snap.inbounds))
		counts[secServers] = strconv.Itoa(len(m.snap.nodes) + 1)
		counts[secBackups] = strconv.Itoa(len(m.snap.backups))
		counts[secLogs] = "live"
	}
	return counts
}

func (m *model) protocolsOn() int {
	on := 0
	for _, i := range m.snap.inbounds {
		if i.Enabled {
			on++
		}
	}
	return on
}

func (m *model) viewNav(w, h int) string {
	counts := m.navCounts()
	lines := []string{""}
	for i, s := range sections {
		key := sectionKey(i)
		c := counts[section(i)]
		room := w - 6 - lipgloss.Width(s.name)
		if lipgloss.Width(c) > room { // of "100/120" only those that are on
			c, _, _ = strings.Cut(c, "/")
		}
		if lipgloss.Width(c) > room {
			c = ""
		}
		gap := max(1, room-lipgloss.Width(c))
		switch {
		case i == m.navSel:
			on := lipgloss.NewStyle().Background(colSel) // the section on the screen; a badge while the keyboard is here
			edge, mark, text, count := "▌", on.Foreground(colLight), on.Foreground(colText).Bold(true), on.Foreground(colMuted)
			if m.navFocus {
				edge, mark, text, count = " ", stBadge, stBadge, stBadge
				if noColours() {
					edge = "›"
				}
			}
			lines = append(lines, mark.Render(edge+key+"  ")+text.Render(s.name)+
				count.Render(strings.Repeat(" ", gap)+c+strings.Repeat(" ", room+1-gap-lipgloss.Width(c))))
		default:
			lines = append(lines, " "+stFaint.Render(key)+"  "+stMuted.Render(s.name)+strings.Repeat(" ", gap)+stDim.Render(c)+" ")
		}
	}
	keys := []string{
		" " + keycap("1-0") + stDim.Render(" sections"),
		" " + keycap("↑↓") + stDim.Render(" move"),
		" " + keycap("enter") + stDim.Render(" open"),
		" " + keycap("tab") + stDim.Render(" switch pane"),
		" " + keycap("^p") + stDim.Render(" commands"),
		" " + keycap("?") + stDim.Render(" keys"+strings.Repeat(" ", min(2, w-17))) + keycap("q") + stDim.Render(" quit")}
	lines = append(lines, "")
	if room := h - len(lines); room >= len(keys)+2 {
		lines = append(lines, " "+ss("keys"), "")
	} else { // a low window has them without their label, or only the last ones
		keys = keys[max(0, len(keys)-max(0, room)):]
	}
	return strings.Join(append(lines, keys...), "\n")
}

// sectionKey is the number key of section i (the tenth is 0).
func sectionKey(i int) string {
	if i == 9 {
		return "0"
	}
	return strconv.Itoa(i + 1)
}

// ---------------------------------------------------------------- sections

func (m *model) viewSection(w, h int) string {
	switch m.sec {
	case secDash:
		return m.viewDash(w)
	case secUsers:
		return m.viewUsers(w, h)
	case secAnalytics:
		return m.viewAnalytics(w, h)
	case secProtocols:
		return m.viewProtocols(w, h)
	case secServers:
		return m.viewServers(w, h)
	case secLogs:
		return m.viewLogs(w, h)
	case secBackups:
		return m.viewBackups(w, h)
	case secService:
		return m.viewService(w, h)
	case secNetwork:
		return m.viewNetwork(w)
	case secLogin:
		return m.viewLogin(w, h)
	}
	return ""
}

// heading is a section's printed label with its readings after it: closer
// together where they have no room beside it, and below it where that is not
// enough either.
func heading(w int, name string, readings ...string) []string {
	if len(readings) == 0 {
		return []string{head(name, w).text}
	}
	for _, row := range []string{
		ss(name) + "   " + strings.Join(readings, stFaint.Render("  ·  ")),
		ss(name) + "   " + strings.Join(readings, "   "),
		tight(name) + "  " + strings.Join(readings, "  "),
	} {
		if lipgloss.Width(row) <= w {
			return []string{row}
		}
	}
	return append([]string{head(name, w).text}, flow(w, readings...)...)
}

// flow sets short texts side by side, as many in a row as fit.
func flow(w int, texts ...string) []string { return beside(w, "   ", texts...) }

// beside does the same with something else between them.
func beside(w int, between string, texts ...string) (rows []string) {
	for _, t := range texts {
		if last := len(rows) - 1; last >= 0 && lipgloss.Width(rows[last]+between+t) <= w {
			rows[last] += between + t
		} else if t != "" {
			rows = append(rows, names(w, t)...)
		}
	}
	return rows
}

// note is a sentence under a list. It comes in one or more texts, the fullest
// first: the first one that fits in a row, or else the last one in several.
func note(w int, texts ...string) []string {
	i := slices.IndexFunc(texts, func(t string) bool { return lipgloss.Width(t) < w })
	if i < 0 {
		i = len(texts) - 1
	}
	rows := wrap(texts[i], w-1)
	for k, r := range rows {
		rows[k] = stDim.Render(" " + r)
	}
	return rows
}

// names is the first of some names that fits in w columns, the fullest first, or
// else the last one in several rows. What it has in parentheses goes below first.
func names(w int, texts ...string) []string {
	for _, t := range texts {
		if lipgloss.Width(t) <= w {
			return strings.Split(t, "\n")
		}
	}
	return wrap(strings.Replace(texts[len(texts)-1], " (", "\n(", 1), w)
}

// pairs lists labels, each with its value beside it in a column of their own. A
// value comes in one or more texts, the fullest first. Where none of them has
// room there it stands below its label, whole, and the letters of the labels
// stand closer together where that saves a row.
func pairs(w int, list ...[]string) []string {
	with := func(label func(string) string) []string {
		at := 0
		for _, p := range list {
			at = max(at, 1+lipgloss.Width(label(p[0]))+3)
		}
		rows := []string{}
		for _, p := range list {
			name, texts := " "+label(p[0]), p[1:]
			if i := slices.IndexFunc(texts, func(t string) bool { return at+lipgloss.Width(t) <= w }); i >= 0 {
				rows = append(rows, padTo(name, at)+stBold.Render(texts[i]))
				continue
			}
			rows = append(rows, name)
			text, indent := texts[len(texts)-1], " "
			below := wrap(text, w-1)
			if !strings.Contains(text, " ") { // an address takes the whole width before it goes on in a second row
				if lipgloss.Width(text) >= w {
					indent = ""
				}
				below = strings.Split(ansi.Hardwrap(text, w-len(indent), true), "\n")
			}
			for _, r := range below {
				rows = append(rows, indent+stBold.Render(r))
			}
		}
		return rows
	}
	spaced, closer := with(ss), with(tight)
	if len(closer) < len(spaced) {
		return closer
	}
	return spaced
}

// statusCounts is the number of users in each state.
func (m *model) statusCounts() map[string]int {
	now := time.Now().Unix()
	st := map[string]int{}
	for _, u := range m.snap.users {
		st[u.Status(now)]++
	}
	return st
}

// hourlyTraffic is the traffic of each of the last 24 hours.
func (m *model) hourlyTraffic() []float64 {
	slots := make([]float64, 24)
	now := time.Now().Truncate(time.Hour)
	for _, pt := range m.snap.hourly {
		k := 23 - int(now.Sub(time.Unix(pt.Hour, 0))/time.Hour)
		if k >= 0 && k < 24 {
			slots[k] += float64(pt.Up + pt.Down)
		}
	}
	return slots
}

// protocolWords is an inbound's own name, its protocol, group and core.
func protocolWords(in *store.Inbound) (remark, name, group, core string) {
	name, group, core = in.Preset, "classic", "xray"
	if pr := protocol.Get(in.Preset); pr != nil {
		name, group, core = pr.Name, pr.Group, pr.Engine
	}
	if core == "singbox" {
		core = "sing-box"
	}
	if remark = in.Remark; remark == "" {
		remark = name
	}
	return remark, name, group, core
}

// portOf is where a protocol listens: its port, or "ping" for xICMP, which lives
// in pings and has none.
func portOf(in *store.Inbound) string {
	switch {
	case protocol.HoldsNoPort(protocol.Get(in.Preset)):
		return "ping"
	case in.Port == 0:
		return "—"
	}
	return ":" + strconv.Itoa(in.Port)
}

func eventColour(e store.Event) lipgloss.Color {
	switch e.Kind {
	case "core":
		return colWarn
	case "auth":
		if strings.Contains(e.Message, "failed") {
			return colBad
		}
		return colOK
	case "limit", "user":
		return colViolet
	}
	return colSky
}

func (m *model) viewDash(w int) string {
	st := m.statusCounts()
	// the instruments: four gauges, each with its reading and a note below it
	ram := []string{""}
	if m.snap.memTotal > 0 {
		all := human(m.snap.memTotal)
		ram = []string{human(uint64(m.ram/100*float64(m.snap.memTotal))) + " / " + all, "of " + all, all}
	}
	pct := func(v float64) string { return fmt.Sprintf("%.0f%%", v) }
	cpus, users, active := fmt.Sprintf("%d vCPU", m.snap.cores), fmt.Sprintf("of %d", len(m.snap.users)), fmt.Sprintf(" · %d active", st[store.StatusActive])
	online, of := strconv.Itoa(m.snap.online), []string{users + " users" + active, users + active, users + " users", users}
	if !m.snap.ready {
		online, of = "—", []string{"reading…"}
	}
	lines := append(gauges(w,
		gauge{"cpu", pct(m.cpu), m.cpu, []string{cpus + " · live", cpus}, true},
		gauge{"memory", pct(m.ram), m.ram, ram, true},
		gauge{"disk", pct(m.disk), m.disk, []string{"root file system", "file system", "root"}, true},
		gauge{"online", online, pctOf(m.snap.online, len(m.snap.users)), of, false}), "")

	// live throughput, download and upload side by side
	half := (w - 3) / 2
	dl := areaChart(m.downH, half, 5, colDown, colDownDeep)
	ul := areaChart(m.upH, half, 5, colUp, colUpDeep)
	// the labels by the width alone, or they would jump with the speed
	label, down, up := ss, "download", "upload"
	if half < 44 { // "D O W N L O A D  999.9 MB/s  peak 999.9 MB/s"
		label = tight
	}
	if half < 21 { // "DOWNLOAD  1023.9 MB/s"
		down, up = "down", "up"
	}
	speed := func(name string, now float64, past []float64) string {
		is, was := "  "+stBold.Render(human(uint64(now))+"/s"), stDim.Render("  peak "+human(uint64(peak(past)))+"/s")
		return padTo(fit(half, label(name)+is+was, tight(name)+is+was, tight(name)+is), half)
	}
	lines = append(lines, speed(down, m.down, m.downH)+"   "+speed(up, m.up, m.upH))
	for i := range dl {
		lines = append(lines, dl[i]+"   "+ul[i])
	}
	shown := min(len(m.downH), half)
	caption := fmt.Sprintf("network card · last %ds · a column a second", shown)
	if shown >= 120 {
		caption = fmt.Sprintf("network card · last %d min · a column a second", shown/60)
	}
	lines = append(lines, stFaint.Render(fit(w, caption, "network card · a column a second")), "")

	// traffic in the last 24 hours, one column an hour
	slots := m.hourlyTraffic()
	lines = append(lines, heading(w, "traffic · 24 hours", stDim.Render("today ")+stBold.Render(human(uint64(m.snap.today))), stDim.Render("this month ")+stBold.Render(human(uint64(m.snap.month))))...)
	lines = append(lines, columns(slots, w, 4)...)
	lines = append(lines, stFaint.Render(hourAxis(len(slots), w)))

	// users by status
	lines = append(lines, "")
	lines = append(lines, heading(w, "users",
		pill(strconv.Itoa(st[store.StatusActive])+" active", colOK),
		pill(strconv.Itoa(st[store.StatusPending])+" waiting", colSky),
		pill(strconv.Itoa(st[store.StatusLimited])+" data used up", colWarn),
		pill(strconv.Itoa(st[store.StatusExpired])+" ended", colBad),
		pill(strconv.Itoa(st[store.StatusDisabled])+" off", colDim))...)
	lines = append(lines, stack(w, []float64{float64(st[store.StatusActive]), float64(st[store.StatusPending]), float64(st[store.StatusLimited]), float64(st[store.StatusExpired]), float64(st[store.StatusDisabled])},
		[]lipgloss.Color{colOK, colSky, colWarn, colBad, colFaint}))

	// top users and protocols side by side when there is room
	left, right := []string{}, []string{}
	lw := w
	if w >= 96 {
		lw = (w - 4) / 2
	}
	if len(m.snap.top) > 0 && m.snap.top[0].Bytes > 0 {
		left = append(left, heading(lw, "top users · 30 days")...)
		mx, nw := float64(m.snap.top[0].Bytes), 14
		for _, t := range m.snap.top {
			nw = max(nw, min(lipgloss.Width(t.Name), lw/2))
		}
		for _, t := range m.snap.top {
			for i, r := range names(nw, t.Name) {
				if i > 0 {
					left = append(left, stText.Render(r))
					continue
				}
				left = append(left, stText.Render(padTo(r, nw))+" "+bar(float64(t.Bytes)/mx*100, max(6, lw-13-nw), colLight)+" "+stMuted.Render(fmt.Sprintf("%9s", human(uint64(t.Bytes)))))
			}
		}
	}
	right = append(right, heading(lw, "protocols", stBold.Render(fmt.Sprintf("%d/%d", m.protocolsOn(), len(m.snap.inbounds)))+stDim.Render(" on"))...)
	for _, in := range m.snap.inbounds {
		remark, proto, group, _ := protocolWords(in)
		lamp := led(famColor(group))
		if !in.Enabled {
			lamp = led(colFaint)
		}
		name := []string{remark + " · " + proto, remark} // its own name says which one it is
		if remark == proto {
			name = name[1:]
		}
		for i, r := range names(max(8, lw-12), name...) {
			if i > 0 {
				right = append(right, "  "+stText.Render(r))
				continue
			}
			right = append(right, lamp+" "+stText.Render(padTo(r, max(8, lw-12)))+" "+stDim.Render(fmt.Sprintf("%6s", portOf(in))))
		}
	}
	lines = append(lines, "")
	if w >= 96 {
		for i := 0; i < max(len(left), len(right)); i++ {
			l, r := "", ""
			if i < len(left) {
				l = left[i]
			}
			if i < len(right) {
				r = right[i]
			}
			lines = append(lines, padTo(l, lw)+"    "+r)
		}
	} else {
		lines = append(lines, left...)
		lines = append(lines, "")
		lines = append(lines, right...)
	}

	// recent events
	if len(m.snap.events) > 0 {
		lines = append(lines, "")
		lines = append(lines, heading(w, "recent events")...)
		for _, e := range m.snap.events {
			for i, r := range wrap(e.Message, w-12) {
				lead := strings.Repeat(" ", 10)
				if i == 0 {
					lead = led(eventColour(e)) + " " + stDim.Render(fmt.Sprintf("%-7s", since(time.Unix(e.At, 0)))) + " "
				}
				lines = append(lines, lead+stMuted.Render(r))
			}
		}
	}
	return strings.Join(lines, "\n")
}

// gauge is an instrument of the dashboard: its name, its reading and the share
// of 100 that this is, and a note, the fullest one first.
type gauge struct {
	name, value string
	p           float64
	notes       []string
	level       bool // drawn as one, amber and red towards its end
}

func (g gauge) meter(cells int) string {
	if g.level {
		return segMeter(g.p, cells)
	}
	return bar(g.p, cells, colOK)
}

// gauges are four instruments side by side, each in a box. Where a box is too
// small for its words each has a row instead.
func gauges(w int, all ...gauge) (lines []string) {
	cw := (w - 3) / 4
	inner, boxes := cw-4, []string{}
	for i, g := range all {
		if max(lipgloss.Width(g.name), lipgloss.Width(g.notes[len(g.notes)-1])) > inner {
			boxes = nil
			break
		}
		colour := figure
		if !g.level {
			colour = light
		}
		rows := pixels(g.value, colour)
		// the large figures only when every gauge can show two digits and a percent sign
		if inner < 18 || lipgloss.Width(rows[0]) > inner {
			rows = []string{"", stBold.Render(g.value), ""}
		}
		if i > 0 {
			boxes = append(boxes, " ")
		}
		boxes = append(boxes, card(cw, slices.Concat([]string{head(g.name, inner).text}, rows, []string{g.meter(inner), stDim.Render(fit(inner, g.notes...))})...))
	}
	if boxes != nil {
		return strings.Split(lipgloss.JoinHorizontal(lipgloss.Top, boxes...), "\n")
	}
	note := w / 3
	for _, g := range all {
		lines = append(lines, padTo(tight(g.name), 8)+g.meter(w-16-note)+stBold.Render(fmt.Sprintf("%6s", g.value))+"  "+stDim.Render(fit(note, g.notes...)))
	}
	return lines
}

// hourAxis marks every sixth hour under 24 hourly columns.
func hourAxis(n, w int) string {
	bw, gap := pitch(n, w)
	now := time.Now().Truncate(time.Hour)
	axis := ""
	for i := 0; i < n; i++ {
		t := now.Add(time.Duration(i-n+1) * time.Hour)
		if x := i * (bw + gap); t.Hour()%6 == 0 && x+3 <= w {
			axis = padTo(axis, x) + t.Format("15h")
		}
	}
	return axis
}

func pctOf(a, b int) float64 {
	if b == 0 {
		return 0
	}
	return float64(a) * 100 / float64(b)
}

func peak(v []float64) float64 {
	mx := 0.0
	for _, x := range v {
		mx = max(mx, x)
	}
	return mx
}

func padTo(s string, w int) string {
	return s + strings.Repeat(" ", max(0, w-lipgloss.Width(s)))
}

// stack is one bar split into coloured parts, a hair gap between them.
func stack(w int, parts []float64, cols []lipgloss.Color) string {
	total := 0.0
	for _, p := range parts {
		total += p
	}
	if total == 0 {
		return lipgloss.NewStyle().Foreground(colLine2).Render(strings.Repeat("━", w))
	}
	var b strings.Builder
	used := 0
	for i, p := range parts {
		n := int(p / total * float64(w))
		if i == len(parts)-1 {
			n = w - used
		}
		used += n
		b.WriteString(lipgloss.NewStyle().Foreground(cols[i]).Render(strings.Repeat("━", max(0, n))))
	}
	return b.String()
}

// trunc cuts a text to n columns: some letters take two, some none.
func trunc(s string, n int) string { return ansi.Truncate(s, max(0, n), "…") }

// fit is the first of some texts that fits in w columns. They say the same, the
// fullest first; when none fits, the last one is cut.
func fit(w int, texts ...string) string {
	for _, t := range texts {
		if lipgloss.Width(t) <= w {
			return t
		}
	}
	return ansi.Truncate(texts[len(texts)-1], max(0, w), "…")
}

func statusColor(s string) lipgloss.Color {
	switch s {
	case store.StatusActive:
		return colOK
	case store.StatusPending:
		return colSky
	case store.StatusLimited:
		return colWarn
	case store.StatusExpired:
		return colBad
	case "paused":
		return colViolet
	}
	return colDim
}

func statusWord(s string) string {
	switch s {
	case store.StatusPending:
		return "waiting"
	case store.StatusLimited:
		return "data used"
	case store.StatusExpired:
		return "ended"
	case store.StatusDisabled:
		return "off"
	}
	return s
}

// usageOf is a user's data as "1.2 GB / 50.0 GB", and its share of the limit.
func usageOf(u *store.User) (text string, percent float64) {
	limit := "∞"
	if u.DataLimit > 0 {
		limit = human(uint64(u.DataLimit))
		percent = float64(u.Used()) / float64(u.DataLimit) * 100
	}
	return human(uint64(u.Used())) + " / " + limit, percent
}

// endOf says when a user's time ends.
func endOf(u *store.User, now int64) string {
	switch {
	case u.ExpireAt > 0 && u.ExpireAt <= now:
		return "ended"
	case u.ExpireAt > 0:
		d := (u.ExpireAt - now + 86399) / 86400 // as the panel counts them, with the day that has begun
		if d == 1 {
			return "in 1 day"
		}
		return fmt.Sprintf("in %d days", d)
	case u.DurationDays > 0:
		return strconv.Itoa(u.DurationDays) + "d from use"
	}
	return "never"
}

func (m *model) viewUsers(w, h int) string {
	list := m.visibleUsers()
	lines := []string{}
	if m.filtering || m.filter.Value() != "" {
		lines = append(lines, m.filter.View(), "")
	} else {
		lines = append(lines, keysIn(w, "enter", "actions", "n", "new user", "/", "filter", "↑↓", "move", "tab", "menu"), "")
	}
	long, most := max(16, m.people.long), m.people.most
	bw := max(6, w-79)     // what the other columns and their headings leave
	narrow := w < 80       // small terminals: name, state and usage only
	nw := min(long, 10+bw) // a long name has some of the bar's room
	bw -= nw - 16
	if narrow {
		nw = max(min(16, w-22), min(long, w-13-most))
		lines = append(lines, row(w, false, head("name", nw), head("state", 11), head("usage", w-nw-13)))
	} else {
		lines = append(lines, row(w, false, head("name", nw), head("state", 12), head("usage", bw+21), head("ends", 13), head("devices", w-50-nw-bw)))
	}
	if len(list) == 0 {
		none := " no users yet · press n to add one"
		switch {
		case !m.snap.ready:
			none = " reading…"
		case len(m.snap.users) > 0:
			none = " nobody has that in their name"
		}
		lines = append(lines, "", stDim.Render(none))
		return strings.Join(lines, "\n")
	}
	room := userRoom(h)
	if m.userSel >= len(list) {
		m.userSel = len(list) - 1
	}
	off := inView(m.top, m.userSel, m.userSel+1, room, len(list))
	now := time.Now().Unix()
	for i := off; i < len(list) && i < off+room; i++ {
		u := list[i]
		status := u.Status(now)
		used, p := usageOf(u)
		dev := "any"
		if u.IPLimit > 0 {
			dev = strconv.Itoa(u.IPLimit)
		}
		sel := i == m.userSel && !m.navFocus
		usage := cell{bar(p, bw), lipgloss.NewStyle(), bw}
		if sel {
			n := int(min(p, 100) * float64(bw) / 100)
			usage = cell{strings.Repeat("━", n) + strings.Repeat("─", bw-n), lipgloss.NewStyle(), bw}
		}
		state := cell{"● " + statusWord(status), lipgloss.NewStyle().Foreground(statusColor(status)), 12}
		if narrow {
			state.width = 11
			lines = append(lines, row(w, sel, cell{u.Name, stText, nw}, state, cell{fit(w-nw-13, used, human(uint64(u.Used()))), stMuted, 0}))
			continue
		}
		lines = append(lines, row(w, sel,
			cell{u.Name, stText, nw}, state, usage,
			cell{used, stMuted, 20},
			cell{endOf(u, now), stMuted, 13},
			cell{dev, stDim, 0}))
	}
	return strings.Join(lines, "\n")
}

func famColor(group string) lipgloss.Color {
	switch group {
	case "reality":
		return colRose
	case "cdn":
		return colSky
	case "udp":
		return colWarn
	}
	return colOK
}

// viewProtocols lists the protocols in the fullest way that has room: a table, or
// the name of each protocol below its own, or a row for each with what fits in it.
func (m *model) viewProtocols(w, h int) string {
	servers := map[int64]string{}
	for _, n := range m.snap.nodes {
		servers[n.ID] = n.Name
	}
	type item struct {
		lamp, state                    cell
		name, kind, port, server, core string
	}
	all := []item{}
	longName, longKind, longPort, longCore := 5, 0, 6, 8
	for _, in := range m.snap.inbounds {
		name, kind, group, core := protocolWords(in)
		p := item{cell{"●", lipgloss.NewStyle().Foreground(famColor(group)), 1}, cell{"● on", stOK, 0}, name, kind, portOf(in), servers[in.NodeID], core}
		if !in.Enabled {
			p.state = cell{"○ off", stDim, 0}
		}
		if name != kind {
			longName = max(longName, lipgloss.Width(name))
		}
		if at := lipgloss.Width(p.server + " " + p.port); p.server != "" && at <= 20 {
			longPort = max(longPort, at)
		}
		longKind, longCore = max(longKind, lipgloss.Width(kind)), max(longCore, lipgloss.Width(core))
		all = append(all, p)
	}
	lamp := func(i int) cell { return all[i].lamp }
	state := column{"state", 5, 5, 9, func(i int) cell { return all[i].state }}
	// a protocol on another server has that server's name before its port or, where
	// that has no room, below its own
	full := func(port int, core bool) func() []string {
		return func() []string {
			var cols []column
			at := func(p item) string {
				if both := p.server + " " + p.port; p.server != "" && lipgloss.Width(both) <= cols[2].width {
					return both
				}
				return p.port
			}
			cols = []column{
				{"name", min(14, longName), min(18, longName), 18, func(i int) cell {
					p := all[i]
					if p.server != "" && at(p) == p.port {
						p.name += "\n" + stDim.Render("on "+p.server)
					}
					return cell{p.name, stText, 0}
				}},
				{"protocol", min(24, max(9, longKind)), longKind, 39, func(i int) cell { // 24 for "VLESS · Reality · Vision"
					p := all[i]
					if p.name == p.kind && lipgloss.Width(p.kind) > cols[0].width {
						p.kind = "" // it has no name of its own, and this one takes both columns
					}
					return cell{p.kind, stMuted, 0}
				}},
				{"port", port, port, 9, func(i int) cell { return cell{at(all[i]), stSky, 0} }},
				{"core", longCore, longCore, 9, func(i int) cell { return cell{all[i].core, stDim, 0} }},
				state,
			}
			if !core {
				cols = slices.Delete(cols, 3, 4)
			}
			// below 110 columns the core gives its room to the protocols' names
			if !spread(w, cols) || core && w < 82 && cols[1].width < longKind {
				return nil
			}
			return table(w, len(all), lamp, cols, nil)
		}
	}
	narrow := func(name func(p item) string, more func(i int) []string) func() []string {
		return func() []string {
			return table(w, len(all), lamp, []column{
				{"name", w - 15, 0, 0, func(i int) cell { return cell{name(all[i]), stText, 0} }},
				{"port", 6, 0, 0, func(i int) cell { return cell{all[i].port, stSky, 0} }},
				state,
			}, more)
		}
	}
	below := narrow(func(p item) string { return p.name }, func(i int) (more []string) {
		if all[i].name != all[i].kind {
			more = append(more, all[i].kind)
		}
		if all[i].server != "" {
			more = append(more, "on "+all[i].server)
		}
		return more
	})
	short := narrow(func(p item) string {
		own, texts, where := p.name+" · ", []string{p.name + " · " + p.kind}, ""
		if p.name == p.kind { // it has no name of its own
			own, texts[0] = "", p.kind
		}
		// as much of the protocol's name as fits, in whole words
		for brief, _, _ := strings.Cut(p.kind, " ("); brief != ""; brief = brief[:max(0, strings.LastIndex(brief, " · "))] {
			texts = append(texts, own+brief)
		}
		if own != "" {
			texts = append(texts, p.name)
		}
		if p.server != "" {
			where = " · on " + p.server
		}
		if i := slices.IndexFunc(texts, func(t string) bool { return lipgloss.Width(t+where) <= w-15 }); i >= 0 {
			return texts[i] + where
		}
		return fit(w-15, texts...)
	}, nil)
	lines := roomiest(h, full(longPort, true), full(longPort, false), full(6, false), below, short)
	if len(all) == 0 {
		lines = append(append(lines, ""), note(w, "no protocols yet · add them from the web panel")...)
	}
	groups := flow(w-1, pill("Reality", famColor("reality")), pill("CDN", famColor("cdn")), pill("UDP · QUIC", famColor("udp")), pill("classic", famColor("classic")))
	for i := range groups {
		groups[i] = " " + groups[i]
	}
	return strings.Join(under(h, lines, groups, note(w, "add or change protocols in the web panel · Protocols")), "\n")
}

// ---------------------------------------------------------------- analytics

func (m *model) viewAnalytics(w, h int) string {
	a := m.snap.an
	lines := []string{""}
	if !m.snap.ready {
		return stDim.Render(" reading…")
	}
	// the week in four figures
	before, paid := human(uint64(a.weekPrev)), fmt.Sprintf("month · %d paid", a.paid)
	lines = append(lines, figures(w,
		[]string{"traffic", "active", "revenue", "sign-ins"},
		[]string{human(uint64(a.week)) + "  " + change(a.week, a.weekPrev), strconv.FormatInt(a.active, 10), money(a.revenue) + " " + a.currency, strconv.FormatInt(a.failed, 10)},
		[]string{"7 days · before " + before, "users this week", fmt.Sprintf("%s · %d waiting", paid, a.waiting), "failed · 7 days"},
		[]string{"7 days · before " + before, "users this week", paid, "failed · 7 days"},
		[]string{"before " + before, "users this week", paid, "failed · 7 days"},
		[]string{"7 days", "this week", "month", "failed"})...)

	// 14 days of traffic, one column a day
	vals := []float64{}
	for _, b := range a.days {
		vals = append(vals, float64(b.Up+b.Down))
	}
	lines = append(lines, "")
	lines = append(lines, heading(w, "traffic · 14 days", stDim.Render("one column a day"))...)
	lines = append(lines, columns(vals, w, 5)...)
	lines = append(lines, stFaint.Render(dayAxis(a.days, w)))

	// protocols and operators side by side
	lw := w
	if w >= 96 {
		lw = (w - 4) / 2
	}
	name, meter := rankWidths(lw, a.protocols, a.operators)
	rank := func(title string, parts []rankRow) []string {
		out := heading(lw, title)
		if len(parts) == 0 {
			return append(out, stDim.Render(" nothing counted yet"))
		}
		mx := float64(parts[0].bytes)
		for _, p := range parts {
			for i, r := range names(name, p.name) {
				if i > 0 {
					out = append(out, "  "+stText.Render(r))
					continue
				}
				line := led(p.colour) + " " + stText.Render(padTo(r, name)) + " "
				if meter > 0 {
					line += bar(float64(p.bytes)/max(mx, 1)*100, meter, p.colour) + " "
				}
				out = append(out, line+stMuted.Render(fmt.Sprintf("%9s", human(uint64(p.bytes)))))
			}
		}
		return out
	}
	left, right := rank("protocols · 7 days", a.protocols), rank("operators · 7 days", a.operators)
	lines = append(lines, "")
	if w >= 96 {
		for i := 0; i < max(len(left), len(right)); i++ {
			l, r := "", ""
			if i < len(left) {
				l = left[i]
			}
			if i < len(right) {
				r = right[i]
			}
			lines = append(lines, padTo(l, lw)+"    "+r)
		}
	} else {
		lines = append(lines, left...)
		lines = append(lines, "")
		lines = append(lines, right...)
	}
	lines = append(lines, "")
	lines = append(lines, heading(w, "users", pill(strconv.Itoa(a.newMonth)+" new this month", colLight), pill(strconv.Itoa(a.ending3)+" end within 3 days", colWarn), pill(strconv.Itoa(a.nearLimit)+" over 80% of their data", colBad))...)
	return strings.Join(under(h, lines, note(w, "every chart and drill-down is on the web panel · Analytics")), "\n")
}

// rankWidths is the room for names and for the bars beside them in a row w wide:
// what the longest name needs, up to half of the row, and 24 columns where that
// is less. Where this leaves too little for a bar, the names have its room too.
func rankWidths(w int, lists ...[]rankRow) (name, meter int) {
	for _, r := range slices.Concat(lists...) {
		name = max(name, lipgloss.Width(r.name))
	}
	name = max(18, min(name, max(24, w/2)))
	if meter = max(6, w-16-name); name+13+meter > w {
		return w - 12, 0
	}
	return name, meter
}

// figures sets values side by side, each with its label above it and a note
// below. The notes come in several versions, the fullest first: the first one
// that fits is used. Columns are equal, unless a text needs more than its share.
// Where not even the shortest notes fit, each figure has a row of its own.
func figures(w int, names, values []string, notes ...[]string) []string {
	for n, note := range notes {
		label := ss
		if n == len(notes)-1 {
			label = tight
		}
		width, sum := make([]int, len(names)), 0
		for i := range names {
			width[i] = max(lipgloss.Width(label(names[i])), lipgloss.Width(values[i]), lipgloss.Width(note[i])) + 2
			sum += width[i]
		}
		if sum > w {
			continue
		}
		share := w / len(names)
		equal := slices.Max(width) <= share
		lines := make([]string, 3)
		for i := range names {
			c := share
			if !equal {
				c = width[i] + (w-sum)/len(names)
			}
			for r, text := range []string{label(names[i]), stBold.Render(values[i]), stDim.Render(note[i])} {
				lines[r] += padTo(" "+text, c)
			}
		}
		return lines
	}
	lines := []string{}
	for i := range names {
		line := " " + padTo(tight(names[i]), 8) + "  " + stBold.Render(values[i]) + "  "
		for _, note := range notes {
			if lipgloss.Width(line+note[i]) <= w {
				line += stDim.Render(note[i])
				break
			}
		}
		lines = append(lines, line)
	}
	return lines
}

// dayAxis names every other day under a column for each.
func dayAxis(days []store.Bucket, w int) string {
	axis := ""
	for i := 0; i < len(days); i += 2 {
		bw, gap := pitch(len(days), w)
		if x := i * (bw + gap); x+2 <= w {
			axis = padTo(axis, x) + time.Unix(days[i].T, 0).Format("Mon")[:2]
		}
	}
	return axis
}

// change is the move against the previous period, e.g. "▲ 12%".
func change(now, prev int64) string {
	if prev <= 0 {
		return ""
	}
	d := float64(now-prev) * 100 / float64(prev)
	if d >= 0 {
		return stOK.Render(fmt.Sprintf("▲ %.0f%%", d))
	}
	return stBad.Render(fmt.Sprintf("▼ %.0f%%", -d))
}

// money writes an amount with thousands separators.
func money(v int64) string {
	s := strconv.FormatInt(v, 10)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteRune(',')
		}
		b.WriteRune(r)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

// ---------------------------------------------------------------- servers

// protocolsAt is the number of protocols on a server (0 is this one).
func (m *model) protocolsAt(node int64) int {
	n := 0
	for _, in := range m.snap.inbounds {
		if in.NodeID == node {
			n++
		}
	}
	return n
}

// nodeState is a server's lamp, and when it was last seen.
func nodeState(n *store.Node) (c lipgloss.Color, seen string) {
	switch {
	case !n.Enabled:
		return colDim, "off"
	case n.LastSeen == 0:
		return colWarn, "never"
	case time.Now().Unix()-n.LastSeen > 120:
		return colBad, since(time.Unix(n.LastSeen, 0))
	}
	return colOK, "now"
}

func nodeRole(n *store.Node) string {
	switch {
	case n.IsRelay() && n.IsBridge():
		return "bridge relay"
	case n.IsRelay():
		return "relay"
	}
	return n.Role
}

// viewServers lists the servers in the fullest way that has room, like the protocols.
func (m *model) viewServers(w, h int) string {
	all := []struct {
		lamp                             cell
		name, role, address, seen, count string
	}{{cell{"●", stOK, 1}, "this server", "main", orDash(m.snap.hostname), "now", strconv.Itoa(m.protocolsAt(0))}}
	for _, n := range m.snap.nodes {
		s := all[0]
		colour, seen := nodeState(n)
		s.lamp.style = lipgloss.NewStyle().Foreground(colour)
		if !n.Enabled {
			s.lamp.text = "○"
		}
		s.name, s.role, s.address, s.seen, s.count = n.Name, nodeRole(n), n.Address, seen, strconv.Itoa(m.protocolsAt(n.ID))
		all = append(all, s)
	}
	col := func(name string, most int, cell func(i int) cell) column {
		long := lipgloss.Width(name) + 1
		for i := range all {
			long = max(long, lipgloss.Width(cell(i).text))
		}
		return column{name, long, long, most, cell}
	}
	name := col("name", 18, func(i int) cell {
		if i == 0 {
			return cell{all[i].name, stBold, 0}
		}
		return cell{all[i].name, stText, 0}
	})
	name.width = min(14, name.width) // a longer one can go on in a second row
	role := col("role", 12, func(i int) cell { return cell{all[i].role, stMuted, 0} })
	address := col("address", 22, func(i int) cell { return cell{all[i].address, stMuted, 0} })
	seen := col("seen", 10, func(i int) cell { return cell{all[i].seen, stDim, 0} })
	count := col("protocols", 9, func(i int) cell { return cell{all[i].count, stText, 0} })
	list := func(more func(i int) []string, cols ...column) func() []string {
		return func() []string {
			if !spread(w, cols) {
				return nil
			}
			return table(w, len(all), func(i int) cell { return all[i].lamp }, cols, more)
		}
	}
	below := func(i int) []string { return []string{all[i].role, all[i].address} }
	lines := roomiest(h, list(nil, name, role, address, seen, count), list(below, name, seen, count), list(nil, name, role, seen, count), list(nil, name, seen, count))
	more := []string{"the live state of each server and relay (and their carriers) is on the web panel · Servers", "the live state of each server and relay is on the web panel · Servers"}
	if len(m.snap.nodes) == 0 {
		more = []string{"only this server so far · add servers and relays in the web panel · Servers"}
	}
	return strings.Join(under(h, lines, note(w, more...)), "\n")
}

// ---------------------------------------------------------------- logs, backups, service, network, login

// logParts is a line of the service journal: its time, the rest and the colour
// of what it says.
func logParts(l string) (at, rest string, st lipgloss.Style) {
	at, rest, _ = strings.Cut(l, " ")
	if len(at) > 19 {
		at = at[11:19]
	}
	low := strings.ToLower(rest)
	switch {
	case strings.Contains(low, "error") || strings.Contains(low, "fail") || strings.Contains(low, "panic"):
		return at, rest, stBad
	case strings.Contains(low, "warn"):
		return at, rest, stWarn
	case strings.Contains(low, "started") || strings.Contains(low, "running"):
		return at, rest, stOK
	}
	return at, rest, stMuted
}

// logFootW is what the state of the log and its keys need side by side. With less
// they have two rows, also when it is not paused, or the log would move then.
const logFootW = 72

// logRoom are the rows that the log has in its pane, above its state and keys.
func logRoom(w, h int) int {
	if w < logFootW {
		h--
	}
	return max(3, h-2)
}

func (m *model) viewLogs(w, h int) string {
	state := pill("following", colOK)
	if m.logOff > 0 {
		state = fit(w, pill(fmt.Sprintf("paused · %d lines up · end to follow", m.logOff), colWarn), pill(fmt.Sprintf("paused · %d up · end to follow", m.logOff), colWarn))
	}
	foot := []string{state + "   " + keyHint("↑↓", "scroll", "pgup pgdn", "page")}
	if w < logFootW {
		foot = []string{state, keyHint("↑↓", "scroll", "pgup pgdn", "page")}
	}
	room := logRoom(w, h)
	rows := m.logRows(w, room)
	return strings.Join(slices.Concat(make([]string, room-len(rows)), rows, []string{""}, foot), "\n")
}

// cell is one column of a list row: text, its colour and a fixed width (0 = the rest).
type cell struct {
	text  string
	style lipgloss.Style
	width int
}

// head is the heading of a list's column w wide, the letters closer together
// where the spaced ones have no room.
func head(name string, w int) cell {
	if text := ss(name); lipgloss.Width(text) <= w {
		return cell{text, stDim, w}
	}
	return cell{tight(name), stDim, w}
}

// row lays out cells; a selected row is drawn as one lit bar so no colour breaks it.
func row(w int, selected bool, cells ...cell) string {
	var plain, styled strings.Builder
	used := 0
	for i, c := range cells {
		cw := c.width
		if cw == 0 {
			cw = max(0, w-used)
		}
		t := c.text
		if lipgloss.Width(t) > cw {
			t = ansi.Truncate(t, max(1, cw), "…")
		}
		t += strings.Repeat(" ", max(0, cw-lipgloss.Width(t)))
		if i < len(cells)-1 {
			gap := " "
			if i == 0 && selected && noColours() {
				gap = "›" // nothing else shows it there
			}
			t += gap
			cw++
		}
		used += cw
		plain.WriteString(t)
		styled.WriteString(c.style.Render(t))
	}
	if selected {
		return lipgloss.NewStyle().Background(colSel).Foreground(colText).Bold(true).Render(padTo(trunc(plain.String(), w), w))
	}
	return styled.String()
}

// column is a column of a list: its heading, the least it needs, what its longest
// text needs, the most that it can use, and what stands in it for thing i.
type column struct {
	name              string
	width, text, most int
	cell              func(i int) cell
}

// spread gives what is left of a row w wide to its columns: first what their
// texts need, then the room for headings in spaced capitals, then the most that
// each can use, and the rest to the last one. It tells whether they have room at all.
func spread(w int, cols []column) bool {
	left := w - 1 - len(cols) // the lamp and the spaces
	for _, c := range cols {
		left -= c.width
	}
	if left < 0 {
		return false
	}
	for _, need := range []func(c column) int{
		func(c column) int { return c.text },
		func(c column) int { return min(2*lipgloss.Width(c.name)+1, c.most) },
		func(c column) int { return c.most },
	} {
		for i, c := range cols {
			n := max(0, min(left, need(c)-c.width))
			cols[i].width, left = c.width+n, left-n
		}
	}
	cols[len(cols)-1].width += left
	return true
}

// table lists n things in columns, each with a lamp before it. A text longer than
// its column takes the next one too where that is empty, and else goes on in the
// rows below. What more there is to say of a thing stands under all columns.
func table(w, n int, lamp func(i int) cell, cols []column, more func(i int) []string) []string {
	heads := []cell{{"", stDim, 1}}
	for i, c := range cols {
		h := head(c.name, c.width-1) // one more space than the texts have between them
		if i == len(cols)-1 {
			h = head(c.name, c.width)
		}
		heads = append(heads, cell{h.text, h.style, c.width})
	}
	lines := []string{"", row(w, false, heads...)}
	for i := range n {
		cells, texts, high := []cell{lamp(i)}, [][]string{{lamp(i).text}}, 1
		for k := 0; k < len(cols); {
			c := cols[k].cell(i)
			c.width = cols[k].width
			for k++; k < len(cols) && cols[k].cell(i).text == ""; k++ {
				c.width += 1 + cols[k].width
			}
			rows := names(c.width, c.text)
			cells, texts, high = append(cells, c), append(texts, rows), max(high, len(rows))
		}
		for r := range high {
			for k := range cells {
				cells[k].text = ""
				if r < len(texts[k]) {
					cells[k].text = texts[k][r]
				}
			}
			lines = append(lines, row(w, false, cells...))
		}
		if more == nil {
			continue
		}
		for _, r := range beside(w-2, " · ", more(i)...) {
			lines = append(lines, "  "+stDim.Render(r))
		}
	}
	return lines
}

// roomiest is the first drawing of a list that h rows have room for, or else the
// last one, the smallest.
func roomiest(h int, drawings ...func() []string) (rows []string) {
	for _, draw := range drawings {
		if rows = draw(); rows != nil && len(rows) <= h {
			break
		}
	}
	return rows
}

// under adds what else a page says below its list: each part only where all of
// it has room, or, where the list goes on below its pane, all of them at its end.
func under(h int, lines []string, parts ...[]string) []string {
	long := len(lines) > h
	for _, p := range parts {
		if long || len(lines)+1+len(p) <= h {
			lines = append(append(lines, ""), p...)
		}
	}
	return lines
}

func (m *model) viewBackups(w, h int) string {
	sel := func(i int) bool { return i == m.itemSel && !m.navFocus }
	to := fit(w-27, "copies the database to /root  ·  ctrl+b", "a copy in /root  ·  ctrl+b", "to /root  ·  ctrl+b", "to /root")
	lines := []string{"", row(w, sel(0), cell{"[n]", stKey, 3}, cell{"Back up now", stBold, 22}, cell{to, stDim, 0}), ""}
	if len(m.snap.backups) == 0 {
		lines = append(lines, stDim.Render(" no backups in /root yet"))
	}
	// the name of a file whole, and beside it what has room there: its size and
	// date, or its size, for the name has the date too, or both in a row below
	list := func(two bool) func() (rows []string) {
		return func() (rows []string) {
			for i, b := range m.snap.backups {
				dot, name := cell{"·", stDim, 2}, cell{strings.TrimPrefix(b.path, "/root/"), stText, 0}
				size, date := cell{human(uint64(b.size)), stMuted, 9}, cell{b.at.Format("2006-01-02 15:04"), stDim, 0}
				switch {
				case w >= 73:
					rows = append(rows, row(w, sel(i+1), dot, cell{b.path, stText, 42}, cell{size.text, size.style, 10}, date))
				case w >= 64:
					name.width = min(36, w-30) // some air behind it
					rows = append(rows, row(w, sel(i+1), dot, name, size, date))
				case w >= 47:
					name.width = min(36, w-13)
					rows = append(rows, row(w, sel(i+1), dot, name, size))
				default:
					rows = append(rows, row(w, sel(i+1), dot, name))
					if two {
						rows = append(rows, row(w, sel(i+1), cell{"", stDim, 2}, cell{size.text + " · " + date.text, stDim, 0}))
					}
				}
			}
			return rows
		}
	}
	lines = append(lines, roomiest(h-len(lines), list(true), list(false))...)
	return strings.Join(under(h, lines, note(w, "restore a backup in the web panel: Settings › Backup")), "\n")
}

// serviceDesc is what a service action does, the fullest text first; the
// update says when a newer version is out, the database where it is and the
// login menu whether it is on.
func (m *model) serviceDesc(a serviceAction) []string {
	switch a.key {
	case "u":
		switch v := m.snap.newest; {
		case v != "" && m.snap.newestFailed:
			return []string{v + " did not work here · the next one comes by itself", v + " did not work here"}
		case v != "":
			return []string{v + " is out · otherwise it comes by itself at 4 in the morning", v + " is out · otherwise at 4 in the morning", v + " is out"}
		}
	case "d":
		return databaseWords(m.st.ServerVersion(), m.st.Where())
	case "m":
		if loginMenuIsOn() {
			return []string{"on · opens when root logs in over SSH (press to turn off)", "on · opens when root logs in over SSH", "on · opens when root logs in", "on"}
		}
		return []string{"off · SSH logins go straight to the shell (press to turn on)", "off · SSH logins go to the shell (press to turn on)", "off · SSH logins go to the shell", "off"}
	}
	return a.desc
}

func (m *model) viewService(w, h int) string {
	lines, name := []string{""}, 20
	if w < 82 {
		name = 18 // what the longest one needs
	}
	for i, a := range serviceActions {
		ns := stBold
		if i == len(serviceActions)-1 {
			ns = stBad.Bold(true)
		}
		lines = append(lines, row(w, i == m.itemSel && !m.navFocus, cell{"[" + a.key + "]", stKey, 3}, cell{a.name, ns, name}, cell{fit(w-5-name, m.serviceDesc(a)...), stDim, 0}))
	}
	return strings.Join(under(h, lines, note(w, "press the letter in [ ], or move with ↑↓ and press enter · risky ones ask first", "press the letter in [ ] · risky ones ask first")), "\n")
}

// tuned is what the installer sets in the kernel.
var tuned = map[string]string{"net.ipv4.tcp_congestion_control": "bbr", "net.core.default_qdisc": "fq", "net.ipv4.tcp_fastopen": "3", "net.ipv4.ip_forward": "1"}

func tuneMark(key, value string) string {
	if value != tuned[key] {
		return pill("should be "+tuned[key], colWarn)
	}
	return pill("as it should be", colOK)
}

func (m *model) viewNetwork(w int) string {
	lines := append([]string{""}, heading(w, "kernel tuning")...)
	long := 6
	for _, kv := range m.snap.sysctl {
		long = max(long, lipgloss.Width(kv[1]))
	}
	for _, kv := range m.snap.sysctl {
		key, value, mark := kv[0], stBold.Render(orDash(kv[1])), tuneMark(kv[0], kv[1])
		short := stDim.Render(padTo(key[strings.LastIndex(key, ".")+1:], 22)) // without the group that it is in
		switch {
		case w >= 54+long: // 34 for the key and 17 for "● as it should be"
			lines = append(lines, " "+stDim.Render(padTo(key, 34))+" "+padTo(value, long)+" "+mark)
		case w >= 42+long:
			lines = append(lines, " "+short+" "+padTo(value, long)+" "+mark)
		case kv[1] == tuned[key]:
			lines = append(lines, " "+short+" "+padTo(value, 6)+" "+pill("ok", colOK))
		default:
			lines = append(lines, " "+short+" "+value, "   "+mark)
		}
	}
	lines = append(lines, "")
	lines = append(lines, heading(w, "connections", stDim.Render("tcp ")+stBold.Render(strconv.Itoa(m.snap.tcp)), stDim.Render("udp ")+stBold.Render(strconv.Itoa(m.snap.udp)))...)
	lines = append(lines, "")
	lines = append(lines, heading(w, "listening tcp ports")...)
	line := " "
	for _, p := range m.snap.listen {
		chip := stSky.Render(p) + "  "
		if lipgloss.Width(line)+lipgloss.Width(chip) > w {
			lines = append(lines, line)
			line = " "
		}
		line += chip
	}
	lines = append(lines, line, "")
	return strings.Join(append(lines, heading(w, "traffic now", stDown.Render("down "+human(uint64(m.down))+"/s"), stUp.Render("up "+human(uint64(m.up))+"/s"))...), "\n")
}

// loginLink is the address to open on the login card: the panel's, or the setup
// link while there is no account yet. It is "" until the panel's address is known.
func (m *model) loginLink() (link string, setup bool) {
	link = setupLink(m.st, m.panel)
	if setup = link != ""; !setup || m.panel == "" {
		link = m.panel
	}
	return link, setup
}

// viewLogin is the way into the panel: its address, who signs in, and a QR code
// for the phone. People take the addresses from here with a double-click: none
// is cut and nothing touches them. The code is whole too, or not there.
func (m *model) viewLogin(w, h int) string {
	link, setup := m.loginLink()
	facts := pairs(w, []string{"panel", known(m.panel)}, []string{"admins", strings.Join(m.snap.admins, ", ")},
		[]string{"password", "hidden · reset it in Service"}, []string{"sub path", m.st.GetSetting("sub_path", "/sub/")})
	hint := note(w, "scan to open the panel on your phone")
	if setup {
		facts = pairs(w, []string{"panel", known(m.panel)}, []string{"setup link", known(link)},
			[]string{"account", "not created yet · open the setup link to choose the username and password", "not created yet · open the setup link to create it", "not created yet"})
		hint = note(w, "scan to finish the setup on your phone")
	}
	code, needs := m.codeIn(link, w-1, h-len(facts)-len(hint))
	if link == "" {
		hint = nil
	} else if code == nil {
		hint = note(w, needs)
	}
	free := func() int { return h - len(facts) - len(hint) - len(code) } // rows to spare
	for i := range code {
		code[i] = " " + code[i]
	}
	gap := func(n int) []string { // an empty row, where there are n to spare
		if free() < n {
			return nil
		}
		return []string{""}
	}
	return strings.Join(slices.Concat(gap(2), facts, gap(1), hint, gap(3), code), "\n")
}

// ---------------------------------------------------------------- server card

func (m *model) viewServer(w, h int) string {
	lines := []string{}
	s := m.snap
	row := func(k, v string) string { return padTo(ss(k), 17) + v }
	svc := pill(orDash(s.service), colBad)
	if s.service == "active" {
		svc = pill("active", colOK) + stDim.Render(" "+since(s.since))
	}
	lines = append(lines, "",
		center(stBold.Render("DUNVEX")+stDim.Render("  "+Version), w),
		center(stDim.Render("powered by ")+stPale.Render("Pedram"), w),
		"",
		row("service", svc),
		row("xray", coreWord(s.xray, s.needX)),
		row("sing-box", coreWord(s.sbox, s.needS)),
		"",
		row("host", stText.Render(trunc(orDash(s.hostname), w-14))),
		row("system", stText.Render(trunc(orDash(s.osName), w-14))),
		row("kernel", stMuted.Render(trunc(orDash(s.kernel), w-14))),
		row("cpu", stText.Render(fmt.Sprintf("%d vCPU", s.cores))),
		row("memory", stText.Render(human(s.memTotal))),
		row("booted", stMuted.Render(since(time.Now().Add(-time.Duration(s.uptime)*time.Second))+" ago")))
	panel := []string{"", ss("panel")}
	for _, l := range strings.Split(ansi.Hardwrap(known(m.panel), w, true), "\n") {
		panel = append(panel, stLight.Render(l))
	}
	chart := []string{"", ss(fmt.Sprintf("cpu · last %ds", min(len(m.cpuH), w))), spark(m.cpuH, w, colLeaf)}
	if len(lines)+len(panel)+len(chart) > h { // it does not scroll: without its empty rows, and with nothing in part
		lines = dense(lines)
		for _, part := range [][]string{dense(panel), dense(chart)} {
			if len(lines)+len(part) <= h {
				lines = append(lines, part...)
			}
		}
	} else if lines = slices.Concat(lines, panel, chart); len(emblemSmall)+1+len(lines) <= h {
		emblem := []string{""}
		for _, e := range emblemSmall {
			emblem = append(emblem, strings.Repeat(" ", max(0, (w-21)/2))+e)
		}
		lines = append(emblem, lines...)
	}
	return strings.Join(lines, "\n")
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return s
}

// ---------------------------------------------------------------- status bar, toast, palette, modal

// statusBar is the last row, like the installer's: what this is, how the server
// does, and the keys. What finds no room is left out from the end.
func (m *model) statusBar() string {
	on := lipgloss.NewStyle().Background(colBar)
	seg := func(c lipgloss.Color, s string) string { return on.Foreground(c).Padding(0, 1).Render(s) }
	state := colOK
	if m.snap.service != "active" {
		state = colBad
	}
	left := []string{stBadge.Render(" DUNVEX "), on.Foreground(state).Render(" ●") + seg(colMuted, orDash(m.snap.service))}
	if m.snap.silent {
		left = append(left, seg(colBad, "database does not answer"))
	}
	left = append(left, seg(colDown, "down "+human(uint64(m.down))+"/s"), seg(colUp, "up "+human(uint64(m.up))+"/s"))
	if m.snap.ready && !m.snap.silent {
		left = append(left, seg(colMuted, fmt.Sprintf("%d users · %d online", len(m.snap.users), m.snap.online)))
	}
	keys := func(pairs ...string) string {
		all := []string{}
		for i := 0; i+1 < len(pairs); i += 2 {
			all = append(all, on.Foreground(colLight).Bold(true).Render(pairs[i])+on.Foreground(colMuted).Render(" "+pairs[i+1]))
		}
		return on.Render(" ") + strings.Join(all, on.Render("   ")) + on.Render(" ")
	}
	right := keys("1-0", "sections", "?", "keys", "^p", "commands", "q", "quit")
	room := func() int { return m.w - lipgloss.Width(strings.Join(left, "")) - lipgloss.Width(right) }
	if room() < 0 {
		right = keys("?", "keys", "q", "quit")
	}
	for room() < 0 && len(left) > 2 {
		left = left[:len(left)-1]
	}
	return strings.Join(left, "") + on.Render(strings.Repeat(" ", max(0, room()))) + right
}

// toastRows is what the last action said, after its first word, in rows of w
// columns: whole, or as much of it as half the screen takes.
func (m *model) toastRows(word string, w int) []string {
	rows := wrap(word+strings.Join(strings.Fields(m.toast), " "), w)
	if most := max(2, m.h/2-2); len(rows) > most {
		rows = rows[:most]
		rows[most-1] = trunc(rows[most-1], w-1) + "…"
	}
	return rows
}

func (m *model) drawToast(screen string) string {
	bc, word := colOK, "done"
	if m.toastErr {
		bc, word = colBad, "failed"
	}
	text := stText.Render(strings.Join(m.toastRows("", min(70, m.w-16)), "\n"))
	box := lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(bc).Padding(0, 1).
		Render(lipgloss.JoinHorizontal(lipgloss.Top, pill(word, bc)+"  ", text))
	return overlay(screen, box, m.w-lipgloss.Width(box)-2, m.h-1-lipgloss.Height(box))
}

// paletteWidth is the width of the box with the commands, without its frame.
func (m *model) paletteWidth() int { return min(66, m.w-6) }

func (m *model) viewPalette() string {
	w := m.paletteWidth()
	inner := w - 4
	list := m.filteredCommands()
	title := ss("commands") + " " + stripes(inner-lipgloss.Width(ss("commands"))-1, 0, 0)
	lines := []string{title, "", m.pfilter.View(), ""}
	room, off := m.commandRoom(), 0
	if m.psel >= room {
		off = m.psel - room + 1
	}
	for i := off; i < len(list) && i < off+room; i++ {
		c := list[i]
		gap := max(1, inner-lipgloss.Width(c.name)-lipgloss.Width(c.key)-2)
		var r string
		if i == m.psel {
			on := lipgloss.NewStyle().Background(colSel)
			r = on.Foreground(colLight).Render("▌") + on.Foreground(colText).Bold(true).Render(" "+c.name+strings.Repeat(" ", gap)) + on.Foreground(colMuted).Render(c.key)
		} else {
			r = "  " + stText.Render(c.name) + strings.Repeat(" ", gap) + stDim.Render(c.key)
		}
		lines = append(lines, r)
	}
	if len(list) == 0 {
		lines = append(lines, stDim.Render("nothing matches"))
	}
	lines = append(lines, "", keyHint("↑↓", "choose", "enter", "run", "esc", "close"))
	return span{off, room, len(list)}.mark(lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(colLeaf).Padding(0, 1).Width(w).Render(strings.Join(lines, "\n")))
}

func (m *model) viewModal() string {
	accent := colLeaf
	if m.modal.danger {
		accent = colBad
	}
	rows, pad, part := m.inBox(m.boxLines())
	return part.marks(lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(accent).Padding(pad, 2).Render(strings.Join(rows, "\n")))
}

// boxLines are the lines of the box on the screen, from its title to its keys,
// and how many columns they have.
func (m *model) boxLines() (w int, lines []string) {
	md := m.modal
	w = min(66, m.w-6)
	title := lipgloss.NewStyle().Foreground(colText).Bold(true).Render(md.title)
	if md.danger {
		title = stBad.Bold(true).Render(md.title)
	}
	lines = []string{title, ""}
	switch md.kind {
	case "help":
		keys := func(name string, pairs ...string) {
			lines = append(lines, ss(name))
			for i := 0; i+1 < len(pairs); i += 2 {
				key := pairs[i]
				for _, r := range beside(w-18, " · ", strings.Split(pairs[i+1], " · ")...) {
					lines = append(lines, " "+lipgloss.NewStyle().Foreground(colPale).Bold(true).Width(13).Render(key)+stText.Render(r))
					key = ""
				}
			}
			lines = append(lines, "")
		}
		keys("anywhere",
			"1 … 9  0", "Dashboard, Users, Analytics, Protocols, Servers, Logs, Backups, Service, Network, Login",
			"↑ ↓  enter", "move in the list and open",
			"pgup  pgdn", "scroll a long page · home and end",
			"tab", "switch between the menu and the content",
			"ctrl+p  :", "commands (type to search)",
			"ctrl+r", "restart the service",
			"ctrl+b", "back up the database · n in Backups",
			"?  q", "this help · quit to the shell")
		keys("users (2)",
			"enter", "actions: link and QR, renew, add data, reset, turn on or off, delete",
			"n", "new user",
			"/", "filter")
		keys("service (8)",
			"r u c p d", "restart · update Dunvex · update cores · panel port · database",
			"a b m x", "admin login · back up · SSH menu · uninstall")
		lines = append(lines, stDim.Render("press any key to close"))
	case "busy":
		lines = append(lines, m.spin.View()+" "+stMuted.Render("working… please wait"))
	case "show":
		if md.token != "" {
			return m.linkLines(title)
		}
		for _, l := range strings.Split(md.msg, "\n") {
			lines = append(lines, l)
		}
		lines = append(lines, "", stDim.Render("press any key to close"))
		w = min(max(w, lipgloss.Width(md.msg)+6), m.w-4)
	case "menu":
		for i, it := range md.items {
			mark, on, name, desc := " ", lipgloss.NewStyle(), stText, stDim
			if it.danger {
				name = stBad
			}
			if i == md.choice {
				on = on.Background(colSel)
				mark, name, desc = on.Foreground(colLight).Render("▌"), on.Foreground(colText).Bold(true), on.Foreground(colMuted)
			}
			first := mark + on.Render(" ") + keycap(it.key) + on.Render(" ") + name.Render(it.name) + on.Render("  ")
			at := lipgloss.Width(first) // what goes on in a second row stands there too
			rows := wrap(it.desc, w-4-at)
			for k, r := range rows {
				if k > 0 {
					first = on.Render(strings.Repeat(" ", at))
				}
				if len(rows) > 1 {
					r = padTo(r, w-4-at)
				}
				lines = append(lines, first+desc.Render(r))
			}
		}
		lines = append(lines, "", keyHint("letter", "run", "↑↓", "choose", "enter", "run", "esc", "close"))
	case "confirm":
		for _, l := range strings.Split(md.msg, "\n") {
			lines = append(lines, stText.Render(l))
		}
		btn := func(text string, on bool, c lipgloss.Color) string {
			st := lipgloss.NewStyle().Padding(0, 2).Foreground(colMuted).Background(colBar)
			if on {
				st = st.Foreground(colGround).Background(c).Bold(true)
				if noColours() {
					text = "› " + text
				}
			}
			return st.Render(text)
		}
		ok := "Confirm"
		okc := colLight
		if md.danger {
			ok, okc = "Yes, remove", colBad
		}
		lines = append(lines, "", btn("Cancel", md.choice == 0, colPale)+"  "+btn(ok, md.choice == 1, okc), "", keyHint("←→", "choose", "enter", "confirm", "esc", "cancel"))
	case "input":
		if md.msg != "" {
			lines = append(lines, stMuted.Render(md.msg), "")
		}
		for i := range md.inputs {
			if i == md.focus {
				md.inputs[i].Focus()
			}
			lines = append(lines, stDim.Render(md.inputs[i].Placeholder), md.inputs[i].View(), "")
		}
		lines = append(lines, keyHint("tab", "next field", "enter", "save", "esc", "cancel"))
	}
	return w - 4, lines
}

// linkLines are the lines of the box with a user's link. The QR code is there
// whole or not at all. In a low window the box has nothing but the name beside the
// way out, the link and the code, and one that is lower still has a note instead.
func (m *model) linkLines(title string) (w int, lines []string) {
	w = min(max(62, lipgloss.Width(m.modal.link)), m.w-8) // the link has one row where it can
	link, out := stLight.Render(m.modal.link), stDim.Render("press any key to close")
	if m.modal.link == "" {
		return w, []string{title, "", ss("subscription link"), stDim.Render("reading…"), "", out}
	}
	gap := strings.Repeat(" ", max(2, w-lipgloss.Width(title)-lipgloss.Width(out)))
	low := fold(w, append(beside(w, gap, title, out), link)...)
	code, needs := m.codeIn(m.modal.link, w, m.boxRoom()-len(low))
	if code == nil {
		return w, []string{title, "", ss("subscription link"), link, "", stDim.Render(needs), "", out}
	}
	lines = slices.Concat([]string{title, "", ss("subscription link"), link, ""}, code, []string{"", out})
	if len(dense(fold(w, lines...))) > m.boxRoom() {
		lines = append(low, code...)
	}
	return w, lines
}

// codeIn is the QR code of a link where w columns and h rows are free, whole, or
// else what it needs.
func (m *model) codeIn(link string, w, h int) (code []string, needs string) {
	if why := nowhere(link); why != "" {
		return nil, "no QR code: " + why
	}
	code, wide, high := qrFor(link, w, h)
	switch {
	case code != nil:
	case wide > w:
		needs = fmt.Sprintf("the QR code needs a window %d columns wide", m.w+wide-w)
	default:
		needs = fmt.Sprintf("the QR code needs a window %d rows high", m.h+high-h)
	}
	return code, needs
}

// coreWord is a core's state in a lamp and a word.
func coreWord(running, needed bool) string {
	switch {
	case running:
		return pill("running", colOK)
	case !needed:
		return pill("idle", colFaint)
	}
	return pill("stopped", colBad)
}
