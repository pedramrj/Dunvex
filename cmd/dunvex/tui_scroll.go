// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later
// Additional terms under section 7 of the license: see NOTICE.

package main

import (
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// The panes and the boxes in a window that is lower than what they have to say.
// A page scrolls in its frame; a box gives up its empty rows first. The frame
// tells how much is out of sight, and looks different only then.

// panes tells whether the menu and the page stand side by side: not on a phone,
// and not before the size of the window is known.
func (m *model) panes() bool { return m.w >= panesW && m.h >= panesH }

// inView is the first row in view of a list: the one before, moved just enough
// to show rows from to to, those of what is chosen.
func inView(top, from, to, room, all int) int {
	if to > from {
		top = min(max(top, to-room), from)
	}
	return max(0, min(top, all-room))
}

// span is the part of a page or of a list that is in view: its first row, how
// many have room, and how many there are.
type span struct{ top, room, all int }

// by is how many rows a key moves it; 0 is a key that means something else.
func (s span) by(key string) int {
	switch key {
	case "up", "k":
		return -1
	case "down", "j":
		return 1
	case "pgup": // the first row in view becomes the last one
		return 1 - s.room
	case "pgdown":
		return s.room - 1
	case "home":
		return -s.all
	case "end", "G":
		return s.all
	}
	return 0
}

// mark makes a part of a frame's right edge heavier: where the rows in view stand
// among all of them. It touches an end only when nothing is out of sight there.
func (s span) mark(frame string) string {
	more, track := s.all-s.room, lipgloss.Height(frame)-2
	if more <= 0 {
		return frame
	}
	size := max(1, track*s.room/s.all)
	at := (track - size) * s.top / more
	if s.top > 0 {
		at = max(at, 1)
	}
	if s.top < more {
		at = min(at, track-size-1)
	}
	return overlay(frame, strings.TrimSuffix(strings.Repeat(stLight.Render("┃")+"\n", size), "\n"), lipgloss.Width(frame)-1, 1+at)
}

// marks says on the lower edge too how many rows are out of sight, and which keys
// bring them.
func (s span) marks(frame string) string {
	keys := []string{}
	if s.top > 0 {
		keys = append(keys, "pgup", fmt.Sprintf("%d above", s.top))
	}
	if below := s.all - s.room - s.top; below > 0 {
		keys = append(keys, "pgdn", fmt.Sprintf("%d below", below))
	}
	if len(keys) == 0 {
		return frame
	}
	text := " " + keyHints("   ", keys...) + " "
	return overlay(s.mark(frame), text, lipgloss.Width(frame)-2-lipgloss.Width(text), lipgloss.Height(frame)-1)
}

// ---------------------------------------------------------------- pages

// sheet is the section on the screen: the rows that its pane shows, and which
// part of the page they are. The users draw only those in view, as there can be
// thousands, and the log says itself how far it goes.
func (m *model) sheet() (rows []string, s span) {
	w, h := m.inner()
	rows = strings.Split(m.viewSection(w, h), "\n")
	from, to := 0, 0 // what is chosen
	switch m.sec {
	case secLogs:
		return rows, s
	case secUsers:
		s = span{room: userRoom(h), all: len(m.visibleUsers())}
		s.top = inView(m.top, m.userSel, m.userSel+1, s.room, s.all)
		return rows, s
	case secBackups: // in a list that goes on each one has a row, below "Back up now"
		from, to = m.itemSel+2, m.itemSel+3
		if m.itemSel == 0 {
			from, to = 0, 3
		}
		if m.itemSel == len(m.snap.backups) { // with what the page says below it
			to = len(rows)
		}
	}
	s = span{inView(m.top, from, to, h, len(rows)), h, len(rows)}
	return rows[s.top:min(s.top+h, s.all)], s
}

// userRoom are the rows for users in their pane, below the keys and the heading.
func userRoom(h int) int { return max(3, h-4) }

// roll moves a page by n rows, and what is chosen in it with them. From the menu
// column it moves only what is out of sight: nobody sees a choice from there.
func (m *model) roll(n int) {
	if n == 0 || !m.panes() {
		return
	}
	_, s := m.sheet()
	if m.navFocus && s.all <= s.room {
		return
	}
	m.top = inView(s.top+n, 0, 0, s.room, s.all)
	choose := func(sel *int, all int) { *sel = max(0, min(*sel+n, all-1)) }
	switch m.sec {
	case secUsers:
		choose(&m.userSel, s.all)
	case secBackups:
		choose(&m.itemSel, len(m.snap.backups)+1)
	case secService:
		choose(&m.itemSel, len(serviceActions))
	}
}

// wheel is a turn of the mouse's wheel: three rows of a page or of a text that is
// too long for its box, and one thing of a list or one line of the log.
func (m *model) wheel(n int) {
	switch {
	case m.modal != nil:
		m.modal.top += 3 * n
	case m.palette:
		m.command(n)
	case m.sec == secLogs:
		m.logOff = max(0, m.logOff-n)
	case m.sec == secUsers, m.sec == secBackups, m.sec == secService:
		m.roll(n)
	default:
		m.roll(3 * n)
	}
}

// commandRoom are the commands that have room in their box, beside its own eight rows.
func (m *model) commandRoom() int { return max(1, min(12, m.h-10)) }

// command chooses the command n below the one that is chosen, or the last one there is.
func (m *model) command(n int) {
	m.psel = max(0, min(m.psel+n, len(m.filteredCommands())-1))
}

// settlePanes keeps the rows in view within the page and within the box above it.
func (m *model) settlePanes() {
	if at := int(m.sec); at != m.at { // another section starts at its top
		m.at, m.top = at, 0
	}
	if !m.panes() {
		return
	}
	if m.sec == secBackups { // there can be fewer than before
		m.itemSel = min(m.itemSel, len(m.snap.backups))
	}
	if m.top > 0 || m.sec == secUsers || m.sec == secBackups { // in these it follows what is chosen
		_, part := m.sheet()
		m.top = part.top
	}
	if m.modal != nil && m.modal.top != 0 {
		_, _, part := m.inBox(m.boxLines())
		m.modal.top = part.top
	}
}

// ---------------------------------------------------------------- boxes

// dense are rows without the empty ones.
func dense(rows []string) []string {
	return slices.DeleteFunc(rows, func(r string) bool { return strings.TrimSpace(ansi.Strip(r)) == "" })
}

// fold are lines as they stand in a box, w columns wide.
func fold(w int, lines ...string) []string {
	return strings.Split(lipgloss.NewStyle().Width(w).Render(strings.Join(lines, "\n")), "\n")
}

// boxRoom are the rows that a box can have: the window's without the first one,
// which stays in view, and the two of its frame.
func (m *model) boxRoom() int { return m.h - 3 }

// inBox are the rows of a box as they stand in its frame, w columns wide, and how
// many empty ones the frame has above and below them. The first of its lines is
// the title and the last one names its keys. A box that is too high for the window
// gives up its empty rows, and a text that still is scrolls between those two.
func (m *model) inBox(w int, lines []string) (rows []string, pad int, s span) {
	rows, pad = fold(w, lines...), 1
	room := m.boxRoom()
	if len(rows)+2 > room {
		pad = 0
	}
	if len(rows) > room {
		rows = dense(rows)
	}
	if len(rows) <= room || m.modal.kind != "help" && m.modal.kind != "show" { // the others have room without their empty rows
		return rows, pad, s
	}
	title, last := len(fold(w, lines[0])), len(rows)-1
	s = span{room: room - title - 1, all: last - title}
	s.top = inView(m.modal.top, 0, 0, s.room, s.all)
	return slices.Concat(rows[:title], rows[title+s.top:title+s.top+s.room], fold(w, stDim.Render("any other key closes"))), pad, s
}
