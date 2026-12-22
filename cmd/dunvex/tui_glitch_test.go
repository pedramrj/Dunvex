package main

import (
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// inColour draws a test's screens as a terminal with 256 colours has them.
func inColour(t *testing.T) {
	t.Helper()
	was := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	t.Cleanup(func() { lipgloss.SetColorProfile(was) })
}

// ear is a program that only keeps what Bubble Tea passes on.
type ear struct{ heard *[]tea.Msg }

func (e ear) Init() tea.Cmd { return nil }
func (e ear) View() string  { return "" }
func (e ear) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	*e.heard = append(*e.heard, msg)
	if k, ok := msg.(tea.KeyMsg); ok && k.String() == "q" {
		return e, tea.Quit
	}
	return e, nil
}

// answer is what a program hears when a terminal answers "\x1b[5n".
func answer(t *testing.T) tea.Msg {
	t.Helper()
	msgs := []tea.Msg{}
	p := tea.NewProgram(ear{&msgs}, tea.WithInput(strings.NewReader("\x1b[0nq")), tea.WithOutput(io.Discard), tea.WithoutSignalHandler())
	if _, err := p.Run(); err != nil {
		t.Fatal(err)
	}
	for _, msg := range msgs {
		if s, ok := msg.(fmt.Stringer); ok && strings.HasPrefix(s.String(), "?CSI") {
			return msg
		}
	}
	t.Fatalf("Bubble Tea does not pass on the answer: %v", msgs)
	return nil
}

// Every cell of the menu has its own ground, whatever colours the terminal has.
func TestMenuStandsOnItsOwnGround(t *testing.T) {
	inColour(t)
	menu := phoneMenus(t)
	const on = "\x1b[48;5;16m"
	for _, size := range [][2]int{{20, 6}, {40, 14}, {48, 34}, {64, 18}, {120, 36}, {170, 48}} {
		m := menu(size[0], size[1])
		for _, keys := range []string{"", "2", "0", "?", ":"} {
			if keys != "" {
				press(m, keys)
			}
			for i, row := range strings.Split(m.View(), "\n") {
				if n := lipgloss.Width(row); n != size[0] {
					t.Fatalf("%v, %q: row %d is %d columns wide", size, keys, i, n)
				}
				body := strings.TrimSuffix(row, "\x1b[0m")
				if !strings.HasPrefix(body, on) || strings.Count(body, "\x1b[0m") != strings.Count(body, "\x1b[0m"+on) || strings.Contains(body, "\x1b[m") {
					t.Fatalf("%v, %q: row %d loses its ground: %q", size, keys, i, row)
				}
			}
			if m.modal != nil || m.palette {
				m.modal, m.palette = nil, false
			}
		}
	}
}

// The picture comes apart only where the terminal answers at once.
func TestMenuGlitchesOnAQuickLineOnly(t *testing.T) {
	menu, well := phoneMenus(t), answer(t)
	for name, c := range map[string]struct {
		asked time.Duration // before the answer; 0: not asked
		want  int
	}{
		"at once":   {time.Millisecond, openingPictures},
		"late":      {2 * quickLine, 0},
		"not asked": {0, 0},
	} {
		m := menu(120, 36)
		if c.asked > 0 {
			m.asked = time.Now().Add(-c.asked)
		}
		_, cmd := m.Update(well)
		if m.opening != c.want || (cmd != nil) != (c.want > 0) {
			t.Errorf("%s: %d pictures of the opening, want %d", name, m.opening, c.want)
		}
		if _, again := m.Update(well); again != nil {
			t.Errorf("%s: a second answer starts it again", name)
		}
	}
	for _, name := range []string{"NO_COLOR", "DUNVEX_PLAIN"} {
		t.Run(name, func(t *testing.T) {
			inColour(t)
			if startGlitches() == nil {
				t.Error("the terminal is not asked")
			}
			t.Setenv(name, "1")
			if startGlitches() != nil {
				t.Error("the terminal is asked for a plain output too")
			}
		})
	}
}

// While it comes apart the screen keeps its size, everything on it works, and
// afterwards it is what it was.
func TestMenuGlitchesAreOnlySeen(t *testing.T) {
	inColour(t)
	menu := phoneMenus(t)
	for _, size := range [][2]int{{40, 22}, {48, 40}, {64, 18}, {140, 42}} {
		m := menu(size[0], size[1])
		still, torn := ansi.Strip(m.name(false)[0]), 0
		m.opening = openingPictures
		for n := 0; m.opening > 0; n++ {
			if n > 20 {
				t.Fatalf("%v: the opening does not end", size)
			}
			rows := strings.Split(m.View(), "\n")
			if len(rows) != size[1] {
				t.Fatalf("%v: %d rows in the opening", size, len(rows))
			}
			for i, row := range rows {
				if lipgloss.Width(row) != size[0] {
					t.Fatalf("%v: row %d of the opening is %d columns wide", size, i, lipgloss.Width(row))
				}
			}
			for _, seed := range []int{n, n + 50} {
				for _, small := range []bool{true, false} {
					m.shake = seed
					for _, row := range m.name(small) {
						if want := lipgloss.Width(menu(size[0], size[1]).name(small)[0]); lipgloss.Width(row) != want {
							t.Fatalf("a disturbed name is %d columns wide, want %d", lipgloss.Width(row), want)
						}
					}
				}
			}
			if ansi.Strip(m.name(false)[0]) != still {
				torn++
			}
			m.glitch()
		}
		if torn < 3 {
			t.Errorf("%v: the name stands still in all but %d pictures", size, torn)
		}
		if got := ansi.Strip(m.name(false)[0]); got != still {
			t.Errorf("%v: the name stays disturbed: %q", size, got)
		}
		// now and then the name alone, but never while something is asked or typed
		for i := 0; i < 3; i++ {
			m.glitch()
			for n := 0; m.shaking > 0; n++ {
				if n > 20 {
					t.Fatalf("%v: the name does not come to rest", size)
				}
				m.glitch()
			}
		}
		press(m, "?")
		if m.glitch(); m.shaking > 0 {
			t.Errorf("%v: the name moves behind a box", size)
		}
		// a key ends the opening, and does what it always does
		m = menu(size[0], size[1])
		m.opening = openingPictures
		press(m, "2")
		if m.opening > 1 || m.sec != secUsers || m.navFocus {
			t.Errorf("%v: after 2 the opening goes on (%d), or Users is not open", size, m.opening)
		}
	}
}

// The last row ends with the way out at every width.
func TestMenuStatusBarFits(t *testing.T) {
	m := phoneMenus(t)(120, 36)
	for _, silent := range []bool{false, true} {
		for w := panesW; w < 220; w++ {
			m.w, m.snap.silent, m.down, m.up = w, silent, 1023.9*(1<<20), 1023.9*(1<<20)
			bar := ansi.Strip(m.statusBar())
			if lipgloss.Width(bar) != w || !strings.HasSuffix(bar, "q quit ") || !strings.HasPrefix(bar, " DUNVEX  ● active ") {
				t.Fatalf("%d columns: %q", w, bar)
			}
			if silent != strings.Contains(bar, "database does not answer") {
				t.Fatalf("%d columns, silent %v: %q", w, silent, bar)
			}
			if w >= 130 && !strings.Contains(bar, "commands") {
				t.Fatalf("%d columns: %q", w, bar)
			}
		}
	}
}

// The first page of a phone has the name in large letters where nothing has to
// leave the screen for it, and whose work it is everywhere.
func TestPhoneFirstPageHasTheName(t *testing.T) {
	menu := phoneMenus(t)
	large := 0
	for _, w := range []int{40, 44, 47, 48, 52, 63} {
		for h := 18; h <= 60; h++ {
			m := menu(w, h)
			m.snap.noAdmin = false
			rows := screenOf(t, m)
			all := strings.Join(rows, "\n")
			if !strings.Contains(all, "P E D R A M") {
				if h == 23 || h >= 33 {
					t.Errorf("%dx%d: no name in large letters\n%s", w, h, all)
				}
				if h >= 20 && !strings.Contains(all, "powered by Pedram") {
					t.Errorf("%dx%d: nothing says whose work it is\n%s", w, h, all)
				}
				continue
			}
			large++
			for _, want := range []string{"1  Dashboard", "0  Login & QR", "cpu ", "down ", "users online", "dunvex › "} {
				if !strings.Contains(all, want) {
					t.Errorf("%dx%d: %q left the screen for the name\n%s", w, h, want, all)
				}
			}
		}
	}
	if large == 0 {
		t.Error("the name is nowhere in large letters")
	}
}

// Without colours (NO_COLOR, or a terminal that has none) what is chosen has a sign of its own, and
// nothing comes apart.
func TestMenuWithoutColours(t *testing.T) {
	menu := phoneMenus(t) // tests have no colours
	if startGlitches() != nil {
		t.Error("a terminal without colours is asked too")
	}
	differ := func(what string, m *model, change func()) {
		t.Helper()
		before := m.View()
		if change(); m.View() == before {
			t.Errorf("%s: nothing shows which one is chosen", what)
		}
	}
	m := menu(110, 36)
	for sign, focus := range map[string]bool{"›1  Dashboard": true, "▌1  Dashboard": false} {
		m.navFocus = focus
		shows(t, m, sign)
	}
	press(m, "2")
	differ("the users", m, func() { m.userSel++ })
	press(m, "7")
	differ("the backups", m, func() { m.itemSel++ })
	press(m, "2", "enter", "x")
	if m.modal == nil || m.modal.kind != "confirm" {
		t.Fatal("no question on the screen")
	}
	differ("a question", m, func() { m.modal.choice = 1 - m.modal.choice })
}

// The answer of a slow line comes after the owner has left the menu: the menu ends when it is there,
// or after a second, so that it does not land in the shell.
func TestMenuWaitsForTheAnswer(t *testing.T) {
	menu, well := phoneMenus(t), answer(t)
	quits := func(cmd tea.Cmd) bool {
		if cmd == nil {
			return false
		}
		_, yes := cmd().(tea.QuitMsg)
		return yes
	}
	m := menu(110, 36)
	if m.hold(m, tea.QuitMsg{}) == nil {
		t.Error("a menu that has asked nothing does not end")
	}
	m.ask()
	if m.hold(m, tea.QuitMsg{}) != nil {
		t.Fatal("the menu ends while the answer is on its way")
	}
	if _, cmd := m.Update(well); !quits(cmd) {
		t.Error("the menu does not end with the answer")
	}
	if m.opening != 0 {
		t.Error("the opening begins as the menu ends")
	}

	m = menu(110, 36)
	m.ask()
	m.hold(m, tea.QuitMsg{})
	if _, cmd := m.Update(lateMsg{}); !quits(cmd) {
		t.Error("without an answer the menu does not end")
	}
	m = menu(110, 36)
	m.ask()
	if _, cmd := m.Update(lateMsg{}); cmd != nil {
		t.Error("a menu that nobody left ends")
	}
	m.asked = time.Now().Add(-2 * time.Second)
	if m.hold(m, tea.QuitMsg{}) == nil {
		t.Error("the menu waits for an answer that does not come any more")
	}
}
