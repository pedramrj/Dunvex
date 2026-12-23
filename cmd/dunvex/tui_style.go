// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later
// Additional terms under section 7 of the license: see NOTICE. The author's credit below is one of them.

package main

import (
	"slices"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// The login menu goes on where the installer ends: a black ground of its own,
// the installer's greens, and the name in the same light with its author below
// it. A colour that is no green says something: amber asks for a look, red is a
// fault, sky and violet tell things apart. They are the 256 of every terminal,
// by number: over SSH hardly one says that it has more, and what Lip Gloss makes
// of other dark colours there is black. Only glyphs one column wide in every
// Linux terminal are used (box drawing, block elements, the bullet): no emoji,
// no dingbats.
const (
	colGround = lipgloss.Color("16")
	colText   = lipgloss.Color("255")
	colMuted  = lipgloss.Color("151")
	colDim    = lipgloss.Color("108")
	colFaint  = lipgloss.Color("65")
	colLine2  = lipgloss.Color("237")
	colPale   = lipgloss.Color("194")
	colLeaf   = lipgloss.Color("35")
	colLight  = lipgloss.Color("48") // what is lit, and what is well
	colSky    = lipgloss.Color("81")
	colViolet = lipgloss.Color("141")
	colRose   = lipgloss.Color("205")
	colOK     = colLight
	colWarn   = lipgloss.Color("214")
	colBad    = lipgloss.Color("203")
	colSel    = lipgloss.Color("22")
	colBar    = lipgloss.Color("235")

	// the two ways of the traffic
	colDown, colDownDeep = colLight, lipgloss.Color("29")
	colUp, colUpDeep     = colSky, lipgloss.Color("24")
)

var (
	stText  = lipgloss.NewStyle().Foreground(colText)
	stBold  = lipgloss.NewStyle().Foreground(colText).Bold(true)
	stMuted = lipgloss.NewStyle().Foreground(colMuted)
	stDim   = lipgloss.NewStyle().Foreground(colDim)
	stFaint = lipgloss.NewStyle().Foreground(colFaint)
	stPale  = lipgloss.NewStyle().Foreground(colPale)
	stSky   = lipgloss.NewStyle().Foreground(colSky)
	stLight = lipgloss.NewStyle().Foreground(colLight)
	stOK    = lipgloss.NewStyle().Foreground(colOK)
	stWarn  = lipgloss.NewStyle().Foreground(colWarn)
	stBad   = lipgloss.NewStyle().Foreground(colBad)
	stDown  = lipgloss.NewStyle().Foreground(colDown)
	stUp    = lipgloss.NewStyle().Foreground(colUp)
	stKey   = lipgloss.NewStyle().Foreground(colPale).Bold(true)
	// a badge: black letters on a colour, as the installer's last row begins
	stLeaf  = lipgloss.NewStyle().Foreground(colLeaf)
	stBadge = lipgloss.NewStyle().Foreground(colGround).Background(colLight).Bold(true)
	// a printed label: small capitals, spaced (Latin only)
	stLabel = lipgloss.NewStyle().Foreground(colDim).Bold(true)
)

// ss prints a console label: capitals with a thin space between letters.
func ss(s string) string {
	r := []rune(strings.ToUpper(s))
	var b strings.Builder
	for i, c := range r {
		switch {
		case c == ' ':
			b.WriteString("   ") // words stand three spaces apart
			continue
		case i > 0 && r[i-1] != ' ':
			b.WriteRune(' ')
		}
		b.WriteRune(c)
	}
	return stLabel.Render(b.String())
}

// tight is the same label without the spaces, for a narrow place.
func tight(s string) string { return stLabel.Render(strings.ToUpper(s)) }

// ---------------------------------------------------------------- gradients

// stripes is a hairline rule (kept under its old name for the palette title).
func stripes(n, _, _ int) string {
	if n <= 0 {
		return ""
	}
	return lipgloss.NewStyle().Foreground(colLine2).Render(strings.Repeat("─", n))
}

// ---------------------------------------------------------------- pixel wordmark

var glyphs = map[rune][]string{
	'D': {"#####.", "##..##", "##..##", "##..##", "##..##", "#####."},
	'U': {"##..##", "##..##", "##..##", "##..##", "##..##", ".####."},
	'N': {"##...##", "###..##", "####.##", "##.####", "##..###", "##...##"},
	'V': {"##...##", "##...##", ".##.##.", ".##.##.", "..###..", "...#..."},
	'E': {"######", "##....", "#####.", "##....", "##....", "######"},
	'X': {"##...##", ".##.##.", "..###..", "..###..", ".##.##.", "##...##"},
	'0': {".###.", "##.##", "##.##", "##.##", "##.##", ".###."},
	'1': {".##", "###", ".##", ".##", ".##", ".##"},
	'2': {"####.", "...##", "..##.", ".##..", "##...", "#####"},
	'3': {"####.", "...##", ".###.", "...##", "...##", "####."},
	'4': {"##.##", "##.##", "#####", "...##", "...##", "...##"},
	'5': {"#####", "##...", "####.", "...##", "...##", "####."},
	'6': {".###.", "##...", "####.", "##.##", "##.##", ".###."},
	'7': {"#####", "...##", "..##.", ".##..", ".##..", ".##.."},
	'8': {".###.", "##.##", ".###.", "##.##", "##.##", ".###."},
	'9': {".###.", "##.##", "##.##", ".####", "...##", ".###."},
	'%': {"##...#", "##..##", "...##.", "..##..", ".##.##", "##..##"},
	'/': {"...#", "..#.", "..#.", ".#..", ".#..", "#..."},
	' ': {"..", "..", "..", "..", "..", ".."},
}

// light is the shading of the name, from above: as the installer writes it.
// figure is a calmer one, for numbers.
var (
	light  = []string{"194", "120", "48"}
	figure = []string{"255", "194", "157"}
)

// pixels draws text in the pixel font as three rows of half blocks, each row
// in its own colour (top to bottom).
func pixels(text string, rows []string) []string {
	var px [6]string
	for i, ch := range text {
		g, ok := glyphs[ch]
		if !ok {
			continue
		}
		for r := 0; r < 6; r++ {
			if i > 0 {
				px[r] += "."
			}
			px[r] += g[r]
		}
	}
	w := len(px[0])
	out := make([]string, 3)
	for tr := 0; tr < 3; tr++ {
		st := lipgloss.NewStyle().Foreground(lipgloss.Color(rows[min(tr, len(rows)-1)]))
		var b strings.Builder
		for x := 0; x < w; x++ {
			top, bot := px[tr*2][x] == '#', px[tr*2+1][x] == '#'
			switch {
			case top && bot:
				b.WriteString("█")
			case top:
				b.WriteString("▀")
			case bot:
				b.WriteString("▄")
			default:
				b.WriteString(" ")
			}
		}
		out[tr] = st.Render(b.String())
	}
	return out
}

// smallName is the name for a phone, as the installer writes it there.
var smallName = []string{
	"██▀█▄ ██ ██ ██▄ ██ ██ ██ ██▀▀▀ ▀█▄█▀",
	"██ ██ ██ ██ ██▀▄██ ██ ██ ██▀▀   ▄█▄ ",
	"██▄█▀ ▀███▀ ██ ▀██  ▀█▀  ██▄▄▄ ██ ██",
}

// name is the menu's name in large letters, with two empty columns on both
// sides: disturbed for a moment, and still else.
func (m *model) name(small bool) []string {
	rows := slices.Clone(smallName)
	if !small {
		rows = pixels("DUNVEX", light)
		for i, r := range rows {
			rows[i] = ansi.Strip(r)
		}
	}
	if m.opening > 1 || m.shaking > 1 {
		return shaken(rows, m.shake)
	}
	for i, r := range rows {
		rows[i] = "  " + lipgloss.NewStyle().Foreground(lipgloss.Color(light[i])).Render(r) + "  "
	}
	return rows
}

// author is whose work it is: below the name, as wide as the name, with a rule
// on both sides where there is room for one.
func author(w int) string {
	const text = "P O W E R E D   B Y   P E D R A M"
	n := (w - len(text) - 2) / 2
	if n < 2 {
		return center(stBold.Render(text), w)
	}
	return stLeaf.Render(strings.Repeat("─", n)) + " " + stBold.Render(text) + " " + stLeaf.Render(strings.Repeat("─", w-len(text)-2-n))
}

// headRows is the height of the header: the name, and its author below it.
const headRows = 4

// header is the top band: the name with its author, and the live state at the
// far end (lamps, clock).
func header(width int, name []string, version, state string) string {
	lines := append(slices.Clone(name), "  "+author(lipgloss.Width(name[0])-4))
	for i, left := range lines {
		right := ""
		switch i {
		case 1:
			right = state
		case 2:
			right = stDim.Render("dunvex ") + stFaint.Render("› ") + stMuted.Render(version)
		}
		if gap := width - lipgloss.Width(left) - lipgloss.Width(right) - 2; gap > 0 {
			lines[i] = left + strings.Repeat(" ", gap) + right
		}
	}
	return strings.Join(lines, "\n")
}

// ---------------------------------------------------------------- the screen itself

// onGround paints the menu's own ground: every cell of the screen, whatever the
// terminal's colours are.
func onGround(view string, w int) string {
	seq := lipgloss.ColorProfile().Color(string(colGround)).Sequence(true)
	if seq == "" {
		return view
	}
	on := "\x1b[" + seq + "m"
	rows := strings.Split(view, "\n")
	for i, r := range rows {
		r = strings.ReplaceAll(strings.ReplaceAll(r, "\x1b[m", "\x1b[0m"), "\x1b[0m", "\x1b[0m"+on)
		rows[i] = on + r + strings.Repeat(" ", max(0, w-lipgloss.Width(r))) + "\x1b[0m"
	}
	return strings.Join(rows, "\n")
}

// ---------------------------------------------------------------- panes

// pane draws a hairline frame with its title on the top edge, as the installer
// titles its code and its output; the frame is lit when the pane has the
// keyboard.
func pane(title string, w, h int, active bool, body string) string {
	if w < 4 || h < 3 {
		return ""
	}
	bc, what := colLine2, stDim
	if active {
		bc, what = colLeaf, stBold
	}
	border := lipgloss.NewStyle().Foreground(bc)
	inner := w - 2
	t := ""
	if title != "" { // "in › what"
		if in, name, ok := strings.Cut(title, " › "); ok {
			t = " " + stDim.Render(in) + stFaint.Render(" › ") + what.Render(name) + " "
		} else {
			t = " " + what.Render(title) + " "
		}
	}
	tw := lipgloss.Width(t)
	if tw > inner-2 {
		t, tw = "", 0
	}
	top := border.Render("┌─") + t + border.Render(strings.Repeat("─", max(0, inner-1-tw))+"┐")
	lines := strings.Split(body, "\n")
	out := []string{top}
	for i := 0; i < h-2; i++ {
		l := ""
		if i < len(lines) {
			l = lines[i]
		}
		l = ansi.Truncate(l, inner-2, "…")
		out = append(out, border.Render("│")+" "+l+strings.Repeat(" ", max(0, inner-2-lipgloss.Width(l)))+" "+border.Render("│"))
	}
	out = append(out, border.Render("└"+strings.Repeat("─", inner)+"┘"))
	return strings.Join(out, "\n")
}

// overlay places fg on bg with its top-left corner at (x, y).
func overlay(bg, fg string, x, y int) string {
	bl := strings.Split(bg, "\n")
	fl := strings.Split(fg, "\n")
	for i, f := range fl {
		row := y + i
		if row < 0 || row >= len(bl) {
			continue
		}
		b := bl[row]
		fw := lipgloss.Width(f)
		left := ansi.Truncate(b, x, "")
		if pad := x - lipgloss.Width(left); pad > 0 {
			left += strings.Repeat(" ", pad)
		}
		right := ansi.TruncateLeft(b, x+fw, "")
		if lipgloss.Width(right) > max(0, lipgloss.Width(b)-x-fw) { // the box covers half of a letter two columns wide
			right = " " + ansi.TruncateLeft(b, x+fw+1, "")
		}
		bl[row] = left + "\x1b[0m" + f + "\x1b[0m" + right
	}
	return strings.Join(bl, "\n")
}

// led is a state lamp, said in words beside it by the caller.
func led(c lipgloss.Color) string { return lipgloss.NewStyle().Foreground(c).Render("●") }

// zone is the colour of a share: green, amber from 75%, red from 90%.
func zone(p float64) lipgloss.Color {
	switch {
	case p >= 90:
		return colBad
	case p >= 75:
		return colWarn
	}
	return colOK
}

// ramp is the light of the installer's bar, from its beginning to its end.
var ramp = []lipgloss.Color{"22", "28", "35", "41", "48", "84", "121", "158"}

// segMeter is a level in the light of the installer's bar: lighter towards its
// end, amber from 75% and red from 90%, and dots for what is left. Half as high
// as a row, so that levels below each other stay apart.
func segMeter(p float64, cells int) string {
	if cells <= 0 {
		return ""
	}
	p = min(100, max(0, p))
	lit := int(p*float64(cells)/100 + 0.5)
	if p > 0 && lit == 0 {
		lit = 1
	}
	var b strings.Builder
	for i := 0; i < cells; i++ {
		at := float64(i+1) * 100 / float64(cells)
		switch {
		case i >= lit:
			b.WriteString(lipgloss.NewStyle().Foreground(colLine2).Render("·"))
		case zone(at) != colOK:
			b.WriteString(lipgloss.NewStyle().Foreground(zone(at)).Render("▄"))
		default:
			b.WriteString(lipgloss.NewStyle().Foreground(ramp[min(len(ramp)-1, i*len(ramp)/max(1, lit))]).Render("▄"))
		}
	}
	return b.String()
}

// bar is a slim share bar in one colour (the zone colour when none is given).
func bar(p float64, w int, c ...lipgloss.Color) string {
	if w <= 0 {
		return ""
	}
	p = min(100, max(0, p))
	n := int(p*float64(w)/100 + 0.5)
	col := zone(p)
	if len(c) > 0 {
		col = c[0]
	}
	return lipgloss.NewStyle().Foreground(col).Render(strings.Repeat("━", n)) +
		lipgloss.NewStyle().Foreground(colLine2).Render(strings.Repeat("━", w-n))
}

// spark is a block sparkline of the last values, scaled to the largest.
func spark(vals []float64, w int, c lipgloss.Color) string {
	levels := []rune("▁▂▃▄▅▆▇█")
	if len(vals) > w {
		vals = vals[len(vals)-w:]
	}
	mx := 0.0
	for _, v := range vals {
		mx = max(mx, v)
	}
	var b strings.Builder
	pad := w - len(vals)
	b.WriteString(lipgloss.NewStyle().Foreground(colLine2).Render(strings.Repeat("▁", pad)))
	var run strings.Builder
	for _, v := range vals {
		k := 0
		if mx > 0 {
			k = int(v / mx * float64(len(levels)-1))
		}
		run.WriteRune(levels[k])
	}
	b.WriteString(lipgloss.NewStyle().Foreground(c).Render(run.String()))
	return b.String()
}

// pill is a lamp and its word.
func pill(text string, fg lipgloss.Color) string {
	return led(fg) + " " + lipgloss.NewStyle().Foreground(fg).Render(text)
}

// keycap is a key drawn as a small lit cap.
func keycap(k string) string {
	return lipgloss.NewStyle().Foreground(colLight).Background(colSel).Bold(true).Render(" " + k + " ")
}

// keyHint renders "key action" pairs.
func keyHint(pairs ...string) string { return keyHints("  ·  ", pairs...) }

func keyHints(between string, pairs ...string) string {
	parts := []string{}
	for i := 0; i+1 < len(pairs); i += 2 {
		parts = append(parts, stKey.Render(pairs[i])+" "+stDim.Render(pairs[i+1]))
	}
	return strings.Join(parts, stFaint.Render(between))
}

// keysIn are key hints in a row w wide: closer together where they have no room,
// and without the last ones where that is not enough.
func keysIn(w int, pairs ...string) string {
	for n := len(pairs); n > 2; n -= 2 {
		for _, between := range []string{"  ·  ", " · "} {
			if row := keyHints(between, pairs[:n]...); lipgloss.Width(row) <= w {
				return row
			}
		}
	}
	return keyHint(pairs[:2]...)
}

// areaChart draws the last w values as a filled area h rows tall in one
// colour, the newest at the right; the top cell of each column is the bright
// line, the body a deeper shade.
func areaChart(vals []float64, w, h int, line, body lipgloss.Color) []string {
	if len(vals) > w {
		vals = vals[len(vals)-w:]
	}
	mx := 0.0
	for _, v := range vals {
		mx = max(mx, v)
	}
	levels := []rune(" ▁▂▃▄▅▆▇█")
	pad := w - len(vals)
	out := make([]string, h)
	for row := 0; row < h; row++ {
		var b strings.Builder
		if pad > 0 {
			if row == h-1 {
				b.WriteString(lipgloss.NewStyle().Foreground(colLine2).Render(strings.Repeat("▁", pad)))
			} else {
				b.WriteString(strings.Repeat(" ", pad))
			}
		}
		for _, v := range vals {
			units := 0.0
			if mx > 0 {
				units = v / mx * float64(h*8)
			}
			fill := units - float64((h-1-row)*8)
			k := 0
			switch {
			case fill >= 8:
				k = 8
			case fill > 0:
				k = int(fill)
			}
			if k == 0 && row == h-1 {
				k = 1
			}
			c := body
			if fill > 0 && fill <= 8 { // the crest of the column
				c = line
			}
			b.WriteString(lipgloss.NewStyle().Foreground(c).Render(string(levels[k])))
		}
		out[row] = b.String()
	}
	return out
}

// pitch is the width of each of n columns in a chart w wide, and the gap after it.
func pitch(n, w int) (bw, gap int) {
	bw = min(3, max(1, (w+1)/n-1))
	if bw == 1 && w < n*2 {
		return bw, 0
	}
	return bw, 1
}

// columns draws one block column per value (scaled to the largest), height
// rows tall, with a gap between columns when there is room. The last one has
// none after it: with columns as wide as the page, that would cut the newest off.
func columns(vals []float64, w, height int) []string {
	n := len(vals)
	if n == 0 {
		return make([]string, height)
	}
	bw, gap := pitch(n, w)
	mx := 0.0
	for _, v := range vals {
		mx = max(mx, v)
	}
	levels := []rune(" ▁▂▃▄▅▆▇█")
	out := make([]string, height)
	base := lipgloss.NewStyle().Foreground(colLine2)
	for row := 0; row < height; row++ {
		st := lipgloss.NewStyle().Foreground(ramp[4-min(4, row*4/height)]) // lighter towards the top
		var b strings.Builder
		for i, v := range vals {
			if i > 0 {
				b.WriteString(strings.Repeat(" ", gap))
			}
			units := 0.0
			if mx > 0 {
				units = v / mx * float64(height*8)
			}
			fill := units - float64((height-1-row)*8)
			k := 0
			switch {
			case fill >= 8:
				k = 8
			case fill > 0:
				k = int(fill)
			}
			if k == 0 && row == height-1 {
				b.WriteString(base.Render(strings.Repeat("▁", bw)))
				continue
			}
			b.WriteString(st.Render(strings.Repeat(string(levels[k]), bw)))
		}
		out[row] = b.String()
	}
	return out
}

// card is a small framed box used for the gauges.
func card(w int, lines ...string) string {
	return pane("", w, len(lines)+2, false, strings.Join(lines, "\n"))
}
