// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later
// Additional terms under section 7 of the license: see NOTICE. The author's credit below is one of them.

package main

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// The login menu wears the panel's look, Signal Console: an anodized-black
// ground, warm printed ink, a brushed-platinum mark, one action blue and LED
// colours for state. Lip Gloss lowers the colours to 256 or 16 when a terminal
// has fewer. Only glyphs one column wide in every Linux terminal are used (box
// drawing, block elements, the bullet): no emoji, no dingbats.
var (
	colText    = lipgloss.Color("#ECE9E2")
	colMuted   = lipgloss.Color("#AAA69C")
	colDim     = lipgloss.Color("#8A867D")
	colFaint   = lipgloss.Color("#4A4D55")
	colLine2   = lipgloss.Color("#2D3138")
	colPlat    = lipgloss.Color("#CDD2DA")
	colPlat2   = lipgloss.Color("#8E95A1")
	colBlue    = lipgloss.Color("#2F6AF0")
	colElec    = lipgloss.Color("#3D8BFF")
	colCyan    = lipgloss.Color("#24CFD2")
	colViolet  = lipgloss.Color("#9085E9")
	colOK      = lipgloss.Color("#3AD48A")
	colWarn    = lipgloss.Color("#FFB23F")
	colBad     = lipgloss.Color("#FF4F5E")
	colSel     = lipgloss.Color("#1D2025")
	colBar     = lipgloss.Color("#17191D")
	colSurface = lipgloss.Color("#121317")
)

var (
	stText  = lipgloss.NewStyle().Foreground(colText)
	stBold  = lipgloss.NewStyle().Foreground(colText).Bold(true)
	stMuted = lipgloss.NewStyle().Foreground(colMuted)
	stDim   = lipgloss.NewStyle().Foreground(colDim)
	stFaint = lipgloss.NewStyle().Foreground(colFaint)
	stPlat  = lipgloss.NewStyle().Foreground(colPlat)
	stCyan  = lipgloss.NewStyle().Foreground(colCyan)
	stElec  = lipgloss.NewStyle().Foreground(colElec)
	stOK    = lipgloss.NewStyle().Foreground(colOK)
	stWarn  = lipgloss.NewStyle().Foreground(colWarn)
	stBad   = lipgloss.NewStyle().Foreground(colBad)
	stKey   = lipgloss.NewStyle().Foreground(colPlat).Bold(true)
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

// metal is the brushed-platinum shading of the mark: light along the top edge,
// a darker band, a soft return, as on the DV emblem.
var metal = []string{"#F4F5F7", "#B9BFC9", "#8E95A1"}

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

func wordmarkRows() []string { return pixels("DUNVEX", metal) }

// header is the top band: the platinum mark, the console's name and maker,
// then the live state at the far end (lamps, host, clock).
func header(width int, version, state string) string {
	logo := wordmarkRows()
	sub := []string{
		ss("signal console") + stFaint.Render("  ·  ") + stDim.Render(version),
		stPlat.Render("Dunvex") + stDim.Render(" by ") + stPlat.Bold(true).Render("Pedram"),
		"",
	}
	lines := []string{}
	for i, r := range logo {
		left := "  " + r + "   " + sub[i]
		right := ""
		if i == 1 {
			right = state
		}
		gap := width - lipgloss.Width(left) - lipgloss.Width(right) - 2
		if gap < 1 {
			right, gap = "", max(0, width-lipgloss.Width(left))
		}
		lines = append(lines, left+strings.Repeat(" ", gap)+right)
	}
	return strings.Join(lines, "\n")
}

// ---------------------------------------------------------------- panes

// pane draws a machined panel: a rounded hairline frame, the title printed in
// spaced capitals on the top edge, a platinum key light when the pane has the
// keyboard.
func pane(title string, w, h int, active bool, body string) string {
	if w < 4 || h < 3 {
		return ""
	}
	bc := colLine2
	if active {
		bc = colPlat2
	}
	border := lipgloss.NewStyle().Foreground(bc)
	inner := w - 2
	t := ""
	if title != "" {
		lamp := stFaint.Render("●")
		if active {
			lamp = stElec.Render("●")
		}
		t = " " + lamp + " " + ss(title) + " "
	}
	tw := lipgloss.Width(t)
	if tw > inner-2 {
		t, tw = "", 0
	}
	top := border.Render("╭─") + t + border.Render(strings.Repeat("─", max(0, inner-1-tw))+"╮")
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
	out = append(out, border.Render("╰"+strings.Repeat("─", inner)+"╯"))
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

// segMeter is the console's level meter: lit cells up to p (each cell in the
// colour of its own zone), unlit cells faint.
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
		if i < lit {
			b.WriteString(lipgloss.NewStyle().Foreground(zone(float64(i+1) * 100 / float64(cells))).Render("▌"))
		} else {
			b.WriteString(lipgloss.NewStyle().Foreground(colLine2).Render("▌"))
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
	return lipgloss.NewStyle().Foreground(colText).Background(colSel).Bold(true).Render(" " + k + " ")
}

// keyHint renders "key action" pairs.
func keyHint(pairs ...string) string {
	parts := []string{}
	for i := 0; i+1 < len(pairs); i += 2 {
		parts = append(parts, stKey.Render(pairs[i])+" "+stDim.Render(pairs[i+1]))
	}
	return strings.Join(parts, stFaint.Render("  ·  "))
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
// rows tall, with a gap between columns when there is room.
func columns(vals []float64, w, height int, c lipgloss.Color) []string {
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
	st := lipgloss.NewStyle().Foreground(c)
	base := lipgloss.NewStyle().Foreground(colLine2)
	for row := 0; row < height; row++ {
		var b strings.Builder
		for _, v := range vals {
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
				b.WriteString(base.Render(strings.Repeat("▁", bw)) + strings.Repeat(" ", gap))
				continue
			}
			b.WriteString(st.Render(strings.Repeat(string(levels[k]), bw)) + strings.Repeat(" ", gap))
		}
		out[row] = b.String()
	}
	return out
}

// card is a small framed box used for the gauges.
func card(w int, lines ...string) string {
	return pane("", w, len(lines)+2, false, strings.Join(lines, "\n"))
}
