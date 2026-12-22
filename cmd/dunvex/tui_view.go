// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later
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
	cw := m.w - nw - rw
	nav := pane("menu", nw, bodyH, m.navFocus, m.viewNav(nw-4))
	center := pane("dunvex › "+sections[m.sec].name, cw, bodyH, !m.navFocus, m.viewSection(cw-4, bodyH-2))
	cols := []string{nav, center}
	if rw > 0 {
		cols = append(cols, pane("this server", rw, bodyH, false, m.viewServer(rw-4)))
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

func (m *model) viewNav(w int) string {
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
	lines = append(lines, "", " "+ss("keys"), "",
		" "+keycap("1-0")+stDim.Render(" sections"),
		" "+keycap("↑↓")+stDim.Render(" move"),
		" "+keycap("enter")+stDim.Render(" open"),
		" "+keycap("tab")+stDim.Render(" switch pane"),
		" "+keycap("^p")+stDim.Render(" commands"),
		" "+keycap("?")+stDim.Render(" keys  ")+keycap("q")+stDim.Render(" quit"))
	return strings.Join(lines, "\n")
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
		return m.viewAnalytics(w)
	case secProtocols:
		return m.viewProtocols(w)
	case secServers:
		return m.viewServers(w)
	case secLogs:
		return m.viewLogs(w, h)
	case secBackups:
		return m.viewBackups(w)
	case secService:
		return m.viewService(w)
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
func flow(w int, texts ...string) []string {
	rows := []string{}
	for _, t := range texts {
		if last := len(rows) - 1; last >= 0 && lipgloss.Width(rows[last])+3+lipgloss.Width(t) <= w {
			rows[last] += "   " + t
		} else {
			rows = append(rows, t)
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
	// the instrument row: four gauges
	gap := 1
	cw := (w - 3*gap) / 4
	ram := []string{""}
	if m.snap.memTotal > 0 {
		all := human(m.snap.memTotal)
		ram = []string{human(uint64(m.ram/100*float64(m.snap.memTotal))) + " / " + all, "of " + all, all}
	}
	// sub is the line under the figure, the fullest form first
	gauge := func(name string, sub []string, value string, colour []string, p float64, meter bool) string {
		rows := pixels(value, colour)
		// the large figures only when every gauge can show two digits and a percent sign
		if cw-4 < 18 || lipgloss.Width(rows[0]) > cw-4 {
			rows = []string{"", stBold.Render(value), ""}
		}
		lines := []string{head(name, cw-4).text}
		lines = append(lines, rows...)
		if meter {
			lines = append(lines, segMeter(p, cw-4))
		} else {
			lines = append(lines, bar(p, cw-4, colOK))
		}
		lines = append(lines, stDim.Render(fit(cw-4, sub...)))
		return card(cw, lines...)
	}
	pct := func(v float64) string { return fmt.Sprintf("%.0f%%", v) }
	cpus, users, active := fmt.Sprintf("%d vCPU", m.snap.cores), fmt.Sprintf("of %d", len(m.snap.users)), fmt.Sprintf(" · %d active", st[store.StatusActive])
	online, of := strconv.Itoa(m.snap.online), []string{users + " users" + active, users + active, users + " users", users}
	if !m.snap.ready {
		online, of = "—", []string{"reading…"}
	}
	cards := lipgloss.JoinHorizontal(lipgloss.Top,
		gauge("cpu", []string{cpus + " · live", cpus}, pct(m.cpu), figure, m.cpu, true), " ",
		gauge("memory", ram, pct(m.ram), figure, m.ram, true), " ",
		gauge("disk", []string{"root file system", "file system", "root"}, pct(m.disk), figure, m.disk, true), " ",
		gauge("online", of, online, light, pctOf(m.snap.online, len(m.snap.users)), false))
	lines := []string{cards, ""}

	// live throughput, download and upload side by side
	half := (w - 3) / 2
	dl := areaChart(m.downH, half, 5, colDown, colDownDeep)
	ul := areaChart(m.upH, half, 5, colUp, colUpDeep)
	label := ss
	if half < 44 { // "D O W N L O A D  999.9 MB/s  peak 999.9 MB/s": by the width alone, or it would jump with the speed
		label = tight
	}
	speed := func(name string, now float64, past []float64) string {
		is, was := "  "+stBold.Render(human(uint64(now))+"/s"), stDim.Render("  peak "+human(uint64(peak(past)))+"/s")
		return padTo(fit(half, label(name)+is+was, tight(name)+is+was, tight(name)+is), half)
	}
	lines = append(lines, speed("download", m.down, m.downH)+"   "+speed("upload", m.up, m.upH))
	for i := range dl {
		lines = append(lines, dl[i]+"   "+ul[i])
	}
	shown := min(len(m.downH), half)
	caption := fmt.Sprintf("network card · last %ds · a column a second", shown)
	if shown >= 120 {
		caption = fmt.Sprintf("network card · last %d min · a column a second", shown/60)
	}
	lines = append(lines, stFaint.Render(caption), "")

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
		mx := float64(m.snap.top[0].Bytes)
		for _, t := range m.snap.top {
			val := human(uint64(t.Bytes))
			left = append(left, stText.Render(padTo(trunc(t.Name, 14), 14))+" "+bar(float64(t.Bytes)/mx*100, max(6, lw-27), colLight)+" "+stMuted.Render(fmt.Sprintf("%9s", val)))
		}
	}
	right = append(right, heading(lw, "protocols", stBold.Render(fmt.Sprintf("%d/%d", m.protocolsOn(), len(m.snap.inbounds)))+stDim.Render(" on"))...)
	for _, in := range m.snap.inbounds {
		_, name, group, _ := protocolWords(in)
		if in.Remark != "" {
			name = in.Remark + " · " + name
		}
		lamp := led(famColor(group))
		if !in.Enabled {
			lamp = led(colFaint)
		}
		right = append(right, lamp+" "+stText.Render(padTo(trunc(name, max(8, lw-12)), max(8, lw-12)))+" "+stDim.Render(fmt.Sprintf("%6s", portOf(in))))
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
			lines = append(lines, led(eventColour(e))+" "+stDim.Render(fmt.Sprintf("%-7s", since(time.Unix(e.At, 0))))+" "+stMuted.Render(trunc(e.Message, w-12)))
		}
	}
	return strings.Join(lines, "\n")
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
		if d := (u.ExpireAt - now) / 86400; d > 0 {
			return fmt.Sprintf("in %d days", d)
		}
		return "today"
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
		lines = append(lines, keyHint("enter", "actions", "n", "new user", "/", "filter", "↑↓", "move", "tab", "menu"), "")
	}
	bw := max(6, w-79) // what the other columns and their headings leave
	narrow := w < 80   // small terminals: name, state and usage only
	nw := min(16, w-22)
	if narrow {
		lines = append(lines, row(w, false, head("name", nw), head("state", 11), head("usage", w-nw-13)))
	} else {
		lines = append(lines, row(w, false, head("name", 16), head("state", 12), head("usage", bw+21), head("ends", 13), head("devices", w-66-bw)))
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
	room := max(3, h-4)
	if m.userSel >= len(list) {
		m.userSel = len(list) - 1
	}
	off := 0
	if m.userSel >= room {
		off = m.userSel - room + 1
	}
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
			cell{u.Name, stText, 16}, state, usage,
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

func (m *model) viewProtocols(w int) string {
	// a protocol on another server has that server's name before its port
	servers := map[int64]string{}
	for _, n := range m.snap.nodes {
		servers[n.ID] = n.Name
	}
	name, kind, port, core, state := 18, 24, 6, 8, 5 // the least each column needs, 24 for "VLESS · Reality · Vision"
	longKind, longPort := 0, 0
	for _, in := range m.snap.inbounds {
		_, proto, _, engine := protocolWords(in)
		longKind, core = max(longKind, lipgloss.Width(proto)), max(core, lipgloss.Width(engine))
		if s := servers[in.NodeID]; s != "" {
			longPort = max(longPort, lipgloss.Width(s+" "+portOf(in)))
		}
	}
	// Six more go to the lamp and the spaces. A terminal of less than 110 columns
	// goes without the core when the protocols' names need its room, and a small
	// one without a column of its own for the protocol too.
	left := w - 6 - name - kind - port - core - state
	if left < 0 || w < 82 && kind+left < longKind {
		left, core = left+core+1, 0
	}
	if left < 0 {
		left, name, kind = left+2+kind+1, 16, 0
	}
	// what is left is given out in this order
	give := func(width *int, most int) {
		n := max(0, min(left, most-*width))
		*width, left = *width+n, left-n
	}
	give(&port, min(20, longPort))
	if kind > 0 {
		give(&kind, longKind)
	}
	give(&port, 9) // the headings with their spaces
	if core > 0 {
		give(&core, 9)
	}
	if kind > 0 {
		give(&state, 9)
		give(&kind, 39)
	} else {
		give(&name, w)
	}
	state += left
	list := func(cells ...cell) string {
		return row(w, false, slices.DeleteFunc(cells, func(c cell) bool { return c.width == 0 })...)
	}
	lines := []string{"", list(cell{"", stDim, 1}, head("name", name), head("protocol", kind), head("port", port), head("core", core), head("state", state))}
	for _, in := range m.snap.inbounds {
		remark, proto, group, engine := protocolWords(in)
		if kind == 0 && remark != proto {
			remark += " · " + proto
		}
		at := portOf(in)
		if s := servers[in.NodeID]; s != "" {
			at = ansi.Truncate(s, max(1, port-1-lipgloss.Width(at)), "…") + " " + at
		}
		on := cell{"● on", stOK, state}
		if !in.Enabled {
			on = cell{"○ off", stDim, state}
		}
		lines = append(lines, list(
			cell{"●", lipgloss.NewStyle().Foreground(famColor(group)), 1},
			cell{remark, stText, name},
			cell{proto, stMuted, kind},
			cell{at, stSky, port},
			cell{engine, stDim, core},
			on))
	}
	if len(m.snap.inbounds) == 0 {
		lines = append(lines, "")
		lines = append(lines, note(w, "no protocols yet · add them from the web panel")...)
	}
	lines = append(lines, "", " "+pill("Reality", famColor("reality"))+"   "+pill("CDN", famColor("cdn"))+"   "+pill("UDP · QUIC", famColor("udp"))+"   "+pill("classic", famColor("classic")), "")
	return strings.Join(append(lines, note(w, "add or change protocols in the web panel · Protocols")...), "\n")
}

// ---------------------------------------------------------------- analytics

func (m *model) viewAnalytics(w int) string {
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
	name := nameWidth(lw, a.protocols, a.operators)
	rank := func(title string, parts []rankRow) []string {
		out := heading(lw, title)
		if len(parts) == 0 {
			return append(out, stDim.Render(" nothing counted yet"))
		}
		mx := float64(parts[0].bytes)
		for _, p := range parts {
			out = append(out, led(p.colour)+" "+stText.Render(padTo(trunc(p.name, name), name))+" "+bar(float64(p.bytes)/max(mx, 1)*100, max(6, lw-16-name), p.colour)+" "+stMuted.Render(fmt.Sprintf("%9s", human(uint64(p.bytes)))))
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
	lines = append(lines, "")
	lines = append(lines, note(w, "every chart and drill-down is on the web panel · Analytics")...)
	return strings.Join(lines, "\n")
}

// nameWidth is the room for names beside their shares in a row w wide: what the
// longest one needs, up to half of the row, and 24 columns where that is less.
// Protocols without a name of their own differ at the end only.
func nameWidth(w int, lists ...[]rankRow) int {
	longest := 0
	for _, r := range slices.Concat(lists...) {
		longest = max(longest, lipgloss.Width(r.name))
	}
	return max(18, min(longest, max(24, w/2), w-22))
}

// figures sets values side by side, each with its label above it and a note
// below. The notes come in several versions, the fullest first: the first one
// that fits is used. Columns are equal, unless a text needs more than its share.
func figures(w int, names, values []string, notes ...[]string) []string {
	label, width, sum := ss, make([]int, len(names)), 0
	for {
		sum = 0
		for i := range names {
			width[i] = max(lipgloss.Width(label(names[i])), lipgloss.Width(values[i]), lipgloss.Width(notes[0][i])) + 2
			sum += width[i]
		}
		if sum <= w || len(notes) == 1 {
			break
		}
		if notes = notes[1:]; len(notes) == 1 {
			label = tight
		}
	}
	share := w / len(names)
	equal := sum > w || slices.Max(width) <= share
	lines := make([]string, 3)
	for i := range names {
		c := share
		if !equal {
			c = width[i] + (w-sum)/len(names)
		}
		for r, text := range []string{label(names[i]), stBold.Render(values[i]), stDim.Render(notes[0][i])} {
			lines[r] += padTo(" "+ansi.Truncate(text, c-2, "…"), c)
		}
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

func (m *model) viewServers(w int) string {
	lines := []string{"", row(w, false, cell{"", stDim, 1}, cell{ss("name"), stDim, 18}, cell{ss("role"), stDim, 12}, cell{ss("address"), stDim, 22}, cell{ss("seen"), stDim, 10}, head("protocols", w-68))}
	host := orDash(m.snap.hostname)
	lines = append(lines, row(w, false, cell{"●", stOK, 1}, cell{"this server", stBold, 18}, cell{"main", stMuted, 12}, cell{host, stMuted, 22}, cell{"now", stDim, 10}, cell{strconv.Itoa(m.protocolsAt(0)), stText, 0}))
	for _, n := range m.snap.nodes {
		colour, seen := nodeState(n)
		lamp := cell{"●", lipgloss.NewStyle().Foreground(colour), 1}
		if !n.Enabled {
			lamp.text = "○"
		}
		lines = append(lines, row(w, false, lamp, cell{n.Name, stText, 18}, cell{nodeRole(n), stMuted, 12}, cell{n.Address, stMuted, 22}, cell{seen, stDim, 10}, cell{strconv.Itoa(m.protocolsAt(n.ID)), stText, 0}))
	}
	more := []string{"the live state of each server and relay (and their carriers) is on the web panel · Servers", "the live state of each server and relay is on the web panel · Servers"}
	if len(m.snap.nodes) == 0 {
		more = []string{"only this server so far · add servers and relays in the web panel · Servers"}
	}
	lines = append(lines, "")
	return strings.Join(append(lines, note(w, more...)...), "\n")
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

func (m *model) viewLogs(w, h int) string {
	room := max(3, h-2)
	end := len(m.logs) - m.logOff
	if end < 0 {
		end = 0
	}
	start := max(0, end-room)
	lines := []string{}
	for _, l := range m.logs[start:end] {
		at, rest, st := logParts(l)
		lines = append(lines, stFaint.Render(at)+" "+st.Render(rest))
	}
	for len(lines) < room {
		lines = append([]string{""}, lines...)
	}
	state := pill("following", colOK)
	if m.logOff > 0 {
		state = pill(fmt.Sprintf("paused · %d lines up · end to follow", m.logOff), colWarn)
	}
	lines = append(lines, "", state+"   "+keyHint("↑↓", "scroll", "pgup pgdn", "page"))
	return strings.Join(lines, "\n")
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

func (m *model) viewBackups(w int) string {
	sel := func(i int) bool { return i == m.itemSel && !m.navFocus }
	lines := []string{"", row(w, sel(0), cell{"[n]", stKey, 3}, cell{"Back up now", stBold, 22}, cell{"copies the database to /root  ·  ctrl+b", stDim, 0}), ""}
	if len(m.snap.backups) == 0 {
		lines = append(lines, stDim.Render(" no backups in /root yet"))
	}
	for i, b := range m.snap.backups {
		lines = append(lines, row(w, sel(i+1), cell{"·", stDim, 2}, cell{b.path, stText, 42}, cell{human(uint64(b.size)), stMuted, 10}, cell{b.at.Format("2006-01-02 15:04"), stDim, 0}))
	}
	lines = append(lines, "")
	return strings.Join(append(lines, note(w, "restore a backup in the web panel: Settings › Backup")...), "\n")
}

// serviceDesc is what a service action does, the fullest text first; the
// database says where it is and the login menu whether it is on.
func (m *model) serviceDesc(a serviceAction) []string {
	switch a.key {
	case "d":
		return databaseWords(m.st.ServerVersion(), m.st.Where())
	case "m":
		if loginMenuIsOn() {
			return []string{"on · opens when root logs in over SSH (press to turn off)"}
		}
		return []string{"off · SSH logins go straight to the shell (press to turn on)", "off · SSH logins go to the shell (press to turn on)"}
	}
	return []string{a.desc}
}

func (m *model) viewService(w int) string {
	lines := []string{""}
	for i, a := range serviceActions {
		ns := stBold
		if i == len(serviceActions)-1 {
			ns = stBad.Bold(true)
		}
		lines = append(lines, row(w, i == m.itemSel && !m.navFocus, cell{"[" + a.key + "]", stKey, 3}, cell{a.name, ns, 20}, cell{fit(w-25, m.serviceDesc(a)...), stDim, 0}))
	}
	lines = append(lines, "")
	return strings.Join(append(lines, note(w, "press the letter in [ ], or move with ↑↓ and press enter · risky ones ask first")...), "\n")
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
	for _, kv := range m.snap.sysctl {
		lines = append(lines, fmt.Sprintf(" %s %s %s", stDim.Render(fmt.Sprintf("%-34s", kv[0])), stBold.Render(fmt.Sprintf("%-6s", orDash(kv[1]))), tuneMark(kv[0], kv[1])))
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
// link while there is no account yet.
func (m *model) loginLink() (link string, setup bool) {
	if link := setupLink(m.st, m.panel); link != "" && m.panel != "…" {
		return link, true
	}
	return m.panel, false
}

// viewLogin is the way into the panel: its address, who signs in, and a QR code
// for the phone. People take the addresses from here with a double-click: none
// is cut and nothing touches them. The code is whole too, or not there.
func (m *model) viewLogin(w, h int) string {
	link, setup := m.loginLink()
	facts := pairs(w, []string{"panel", m.panel}, []string{"admins", strings.Join(m.snap.admins, ", ")},
		[]string{"password", "hidden · reset it in Service"}, []string{"sub path", m.st.GetSetting("sub_path", "/sub/")})
	hint := note(w, "scan to open the panel on your phone")
	if setup {
		facts = pairs(w, []string{"panel", m.panel}, []string{"setup link", link},
			[]string{"account", "not created yet · open the setup link to choose the username and password", "not created yet · open the setup link to create it", "not created yet"})
		hint = note(w, "scan to finish the setup on your phone")
	}
	code, need := qrFor(link, w-1)
	free := func() int { return h - len(facts) - len(hint) - len(code) } // rows to spare
	if code == nil {
		hint = note(w, fmt.Sprintf("the QR code needs a window %d columns wide", m.w+need-(w-1)))
	} else if n := free(); n < 0 {
		hint, code = note(w, fmt.Sprintf("the QR code needs a window %d rows high", m.h-n)), nil
	}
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

func (m *model) viewServer(w int) string {
	lines := []string{""}
	for _, e := range emblemSmall {
		lines = append(lines, strings.Repeat(" ", max(0, (w-21)/2))+e)
	}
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
		row("booted", stMuted.Render(since(time.Now().Add(-time.Duration(s.uptime)*time.Second))+" ago")),
		"",
		ss("panel"))
	for _, l := range strings.Split(ansi.Hardwrap(m.panel, w, true), "\n") {
		lines = append(lines, stLight.Render(l))
	}
	lines = append(lines, "",
		ss(fmt.Sprintf("cpu · last %ds", min(len(m.cpuH), w))),
		spark(m.cpuH, w, colLeaf),
	)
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

func (m *model) viewPalette() string {
	w := min(66, m.w-6)
	inner := w - 4
	list := m.filteredCommands()
	title := ss("commands") + " " + stripes(inner-lipgloss.Width(ss("commands"))-1, 0, 0)
	lines := []string{title, "", m.pfilter.View(), ""}
	room := max(1, min(12, m.h-10)) // beside its own eight rows
	off := 0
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
	return lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(colLeaf).Padding(0, 1).Width(w).Render(strings.Join(lines, "\n"))
}

func (m *model) viewModal() string {
	md := m.modal
	w := min(66, m.w-6)
	accent := colLeaf
	if md.danger {
		accent = colBad
	}
	title := lipgloss.NewStyle().Foreground(colText).Bold(true).Render(md.title)
	if md.danger {
		title = stBad.Bold(true).Render(md.title)
	}
	lines := []string{title, ""}
	switch md.kind {
	case "help":
		k := func(key, what string) string {
			return " " + lipgloss.NewStyle().Foreground(colPale).Bold(true).Width(13).Render(key) + stText.Render(what)
		}
		lines = append(lines,
			ss("anywhere"),
			k("1 … 9  0", "Dashboard, Users, Analytics, Protocols, Servers,"),
			k("", "Logs, Backups, Service, Network, Login"),
			k("↑ ↓  enter", "move in the list and open"),
			k("tab", "switch between the menu and the content"),
			k("ctrl+p  :", "commands (type to search)"),
			k("ctrl+r", "restart the service"),
			k("ctrl+b", "back up the database"),
			k("?", "this help"),
			k("q", "quit to the shell"),
			"",
			ss("users (2)"),
			k("enter", "actions: link and QR, renew, add data, reset,"),
			k("", "turn on or off, delete"),
			k("n", "new user"),
			k("/", "filter"),
			"",
			ss("service (8)"),
			k("r u c p", "restart · update Dunvex · update cores · panel port"),
			k("a b m x", "admin login · back up · SSH menu · uninstall"),
			"", stDim.Render("press any key to close"))
	case "busy":
		lines = append(lines, m.spin.View()+" "+stMuted.Render("working… please wait"))
	case "show":
		for _, l := range strings.Split(md.msg, "\n") {
			lines = append(lines, l)
		}
		lines = append(lines, "", stDim.Render("press any key to close"))
		w = min(max(w, lipgloss.Width(md.msg)+6), m.w-4)
	case "menu":
		for i, it := range md.items {
			name := stText.Render(it.name)
			if it.danger {
				name = stBad.Render(it.name)
			}
			r := "  " + keycap(it.key) + " " + name + "  " + stDim.Render(it.desc)
			if i == md.choice {
				on := lipgloss.NewStyle().Background(colSel)
				r = on.Foreground(colLight).Render("▌") + on.Render(" ") + keycap(it.key) + on.Render(" ") + on.Foreground(colText).Bold(true).Render(it.name) + on.Render("  ") + on.Foreground(colMuted).Render(it.desc)
				r = padTo(r, w-6)
			}
			lines = append(lines, r)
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
	return lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(accent).Padding(1, 2).Width(w).Render(strings.Join(lines, "\n"))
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
