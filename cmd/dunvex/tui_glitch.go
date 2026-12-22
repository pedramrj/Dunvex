// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later
// Additional terms under section 7 of the license: see NOTICE.

package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// The menu's disturbances: as it opens the picture comes apart for a moment, and
// now and then its name does, as in the installer. They are for the eye only:
// everything stays where it is and works all the while, and a key ends the
// opening. They cost a slow line dear, so the terminal is asked once whether it is
// there, after the first picture; without an answer in quickLine all stands still.
const (
	quickLine       = 300 * time.Millisecond
	slowLine        = time.Second // an answer that takes longer does not come any more
	openingPictures = 8
	shakingPictures = 5
)

type (
	askMsg    struct{}
	glitchMsg struct{}
	lateMsg   struct{}
)

func after(d time.Duration, msg tea.Msg) tea.Cmd {
	return tea.Tick(d, func(time.Time) tea.Msg { return msg })
}

// startGlitches asks the terminal, unless the owner wants a plain output.
func startGlitches() tea.Cmd {
	if os.Getenv("NO_COLOR") != "" || os.Getenv("DUNVEX_PLAIN") != "" || noColours() {
		return nil
	}
	return after(150*time.Millisecond, askMsg{})
}

// noColours tells whether the terminal shows none: what is chosen gets a sign there.
func noColours() bool { return lipgloss.ColorProfile() == termenv.Ascii }

// ask sends the question that every terminal answers with "I am well".
func (m *model) ask() tea.Cmd {
	m.asked = time.Now()
	return tea.Batch(after(slowLine, lateMsg{}), func() tea.Msg {
		os.Stdout.WriteString("\x1b[5n")
		return nil
	})
}

// hold keeps the menu open while the answer is on its way, as it would go to the
// shell. It is there in a moment, and the menu ends with it.
func (m *model) hold(_ tea.Model, msg tea.Msg) tea.Msg {
	if _, quit := msg.(tea.QuitMsg); !quit || m.asked.IsZero() || time.Since(m.asked) > slowLine {
		return msg
	}
	m.leaving = true
	return nil
}

// heard takes a message that nobody else has a use for: Bubble Tea has no name
// for the answer of the terminal, but passes it on.
func (m *model) heard(msg tea.Msg) tea.Cmd {
	s, ok := msg.(fmt.Stringer)
	if !ok || m.asked.IsZero() || s.String() != fmt.Sprintf("?CSI%+v?", []byte("0n")) {
		return nil
	}
	quick := time.Since(m.asked) < quickLine
	m.asked = time.Time{}
	if m.leaving {
		return tea.Quit
	}
	if !quick {
		return nil
	}
	m.opening = openingPictures
	return after(0, glitchMsg{})
}

// glitch goes on to the next picture.
func (m *model) glitch() tea.Cmd {
	m.shake++
	switch {
	case m.opening > 1:
		m.opening--
		return after(55*time.Millisecond, glitchMsg{})
	case m.shaking > 1:
		m.shaking--
		return after(60*time.Millisecond, glitchMsg{})
	case m.opening == 0 && m.shaking == 0 && m.modal == nil && !m.palette && !m.filtering:
		m.shaking = shakingPictures
		return after(60*time.Millisecond, glitchMsg{})
	}
	m.opening, m.shaking = 0, 0
	return after(time.Duration(6+m.shake%5)*time.Second, glitchMsg{})
}

// dice gives numbers below n; the same seed gives the same ones.
func dice(seed int) func(n int) int {
	return func(n int) int {
		seed = (seed*1103515245 + 12345) & 0x7fffffff
		return (seed >> 12) % max(1, n)
	}
}

// the colours of a signal that comes apart
const signalCyan, signalPink = "51", "199"

// tear moves some rows of a picture aside: about parts of ten.
func tear(view string, w, seed, parts int) string {
	next, rows := dice(seed), strings.Split(view, "\n")
	for i, r := range rows {
		if next(10) >= parts || strings.TrimSpace(ansi.Strip(r)) == "" {
			continue
		}
		text := strings.Repeat(" ", 1+next(6)) + ansi.Strip(r)
		if next(2) == 0 {
			text = ansi.TruncateLeft(ansi.Strip(r), 1+next(6), "")
		}
		c := []lipgloss.Color{signalCyan, signalPink, colText, colLight}[next(4)]
		rows[i] = lipgloss.NewStyle().Foreground(c).Render(padTo(ansi.Truncate(text, w, ""), w))
	}
	return strings.Join(rows, "\n")
}

// shaken is a name as a disturbed screen has it, two columns wider on both
// sides: its rows moved, the colours apart, and at times a torn piece.
func shaken(rows []string, seed int) []string {
	const torn = "█▓▒░#%&@$<>/\\"
	next, out := dice(seed), make([]string, len(rows))
	for i, r := range rows {
		letters := []rune("      " + r + "      ")
		by, apart := next(5)-2, 1+next(2)
		from, to := 0, 0
		if next(3) == 0 {
			from = 4 + next(len(letters)-16)
			to = from + 4 + next(12)
		}
		var b, run strings.Builder
		was := ""
		put := func(c string, ch rune) {
			if c != was && run.Len() > 0 {
				b.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color(was)).Render(run.String()))
				run.Reset()
			}
			was = c
			run.WriteRune(ch)
		}
		for k := 4; k < len(letters)-4; k++ {
			at := func(d int) rune { return letters[k-by+d] }
			switch {
			case k >= from && k < to:
				put(light[next(3)], []rune(torn)[next(13)])
			case at(0) != ' ':
				put(light[i], at(0))
			case at(apart) != ' ':
				put(signalCyan, at(apart))
			case at(-apart) != ' ':
				put(signalPink, at(-apart))
			default:
				put(was, ' ')
			}
		}
		b.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color(was)).Render(run.String()))
		out[i] = b.String()
	}
	return out
}
