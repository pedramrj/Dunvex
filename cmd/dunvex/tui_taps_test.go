package main

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// A finger on a slow SSH line: the screen does not answer, so it comes down
// again, and the taps reach a page that its owner has not seen yet.

func tapAt(m *model, x, y int) tea.Cmd {
	_, cmd := m.Update(tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	return cmd
}

// rowsOf are the rows of the screen that belong to item i of the page.
func rowsOf(m *model, i int) (rows []int) {
	p, _, _, room := m.layout()
	top := p.window(room)
	for l := max(top, p.items[i][0]); l < min(top+room, p.items[i][1]); l++ {
		rows = append(rows, 1+len(p.fixed)+l-top)
	}
	return rows
}

// hammer taps one spot again and again. It tells the question that this
// answered with yes, if any: nothing is really done.
func hammer(m *model, x, y int) (accepted string) {
	for i := 0; i < 9 && accepted == ""; i++ {
		if md := m.modal; md != nil && md.onOK != nil {
			title := md.title
			md.onOK = func(*model, []string) tea.Cmd { accepted = title; return nil }
		}
		tapAt(m, x, y)
	}
	return accepted
}

// However often one spot is tapped, that does not delete a user, uninstall
// Dunvex or save a form: the answer that accepts never comes up under the
// finger, or beside it.
func TestPhoneQuickTapsAcceptNothing(t *testing.T) {
	menu := phoneMenus(t)
	last := func(m *model) int { p, _, _, _ := m.layout(); return len(p.items) - 1 }
	named := func(name string) func(m *model) int {
		return func(*model) int {
			for i, a := range serviceActions {
				if a.name == name {
					return i
				}
			}
			t.Fatalf("no action %q", name)
			return 0
		}
	}
	for _, c := range []struct {
		name string
		keys []string
		item func(m *model) int
	}{
		{"Delete", []string{"2", "enter", "k"}, last},
		{"Uninstall", []string{"8", "k"}, last},
		{"Uninstall, from the commands", []string{":", "u", "n", "i", "n"}, last},
		{"Reset admin login", []string{"8", "j", "j", "j", "j"}, named("Reset admin login")},
		{"Change panel port", []string{"8", "j", "j", "j"}, named("Change panel port")},
	} {
		t.Run(c.name, func(t *testing.T) {
			asked := 0
			for _, w := range []int{28, 32, 36, 40, 43, 46, 50, 56, 63, 64, 72, 78, 80, 92, 99, 110} {
				for _, h := range []int{8, 9, 10, 11, 12, 13, 14, 15, 17, 20, 22, 27, 34, 46} {
					if w >= panesW && h >= panesH {
						continue
					}
					open := func() *model { m := menu(w, h); press(m, c.keys...); return m }
					m := open()
					spots := [][2]int{}
					for _, y := range rowsOf(m, c.item(m)) {
						spots = append(spots, [2]int{9, y})
					}
					lines := screenOf(t, m)
					if i := strings.Index(lines[h-1], " run"); i >= 0 {
						spots = append(spots, [2]int{lipgloss.Width(lines[h-1][:i]) + 2, h - 1})
					}
					for _, s := range spots {
						m := open()
						if what := hammer(m, s[0], s[1]); what != "" {
							t.Errorf("%dx%d: taps on row %d answered %q with yes", w, h, s[1], what)
						}
						asked++
						// nor does a finger that comes down a row beside the last one
						for _, beside := range []int{-1, 1} {
							m := open()
							tapAt(m, s[0], s[1])
							tapAt(m, s[0], s[1])
							if y := s[1] + beside; y < h && m.modal != nil && m.modal.onOK != nil {
								if what := hammer(m, s[0], y); what != "" {
									t.Errorf("%dx%d: taps on row %d and then beside it, on %d, answered %q with yes", w, h, s[1], y, what)
								}
							}
						}
					}
				}
			}
			if asked < 200 {
				t.Errorf("only %d spots tried", asked)
			}
		})
	}
}

// The same question, opened as ever, has its answers where they always are, and
// both answers work by finger and by key wherever they are.
func TestPhoneAnswersInAnyOrder(t *testing.T) {
	menu := phoneMenus(t)
	for _, size := range [][2]int{{40, 10}, {40, 12}, {80, 12}, {46, 9}, {40, 22}} {
		ask := func(byFinger bool) *model {
			m := menu(size[0], size[1])
			press(m, "8", "k")
			if byFinger {
				y := rowsOf(m, len(serviceActions)-1)[0]
				tapAt(m, 9, y)
				tapAt(m, 9, y)
			} else {
				press(m, "enter")
			}
			if m.modal == nil || m.modal.kind != "confirm" {
				t.Fatalf("%v: no question", size)
			}
			return m
		}
		for _, byFinger := range []bool{false, true} {
			for _, c := range []struct {
				answer func(m *model)
				yes    bool
			}{
				{func(m *model) { tap(t, m, "Yes, remove") }, true},
				{func(m *model) { tap(t, m, "Cancel") }, false},
				{func(m *model) { press(m, "y") }, true},
				{func(m *model) { press(m, "n") }, false},
				{func(m *model) { press(m, "enter") }, false}, // Cancel is what is lit
				{func(m *model) { press(m, "j", "enter") }, true},
				{func(m *model) { press(m, "space", "k", "enter") }, false},
			} {
				m := ask(byFinger)
				shows(t, m, "Cancel", "Yes, remove")
				lit := ""
				for _, l := range screenOf(t, m) {
					if strings.Contains(l, "▌") {
						lit += l
					}
				}
				if !strings.Contains(lit, "Cancel") || strings.Contains(lit, "Yes") {
					t.Errorf("%v: lit is %q, want Cancel", size, lit)
				}
				yes := false
				m.modal.onOK = func(*model, []string) tea.Cmd { yes = true; return nil }
				c.answer(m)
				if yes != c.yes || m.modal != nil {
					t.Errorf("%v: answered %v, want %v (the question: %v)", size, yes, c.yes, m.modal)
				}
			}
		}
	}
}

// The taps that follow the one that opened a page fall on its lines. They may
// light one of them, but three do not run it: it would turn a user off who was
// only to be looked at.
func TestPhoneQuickTapsOnlyOpen(t *testing.T) {
	menu := phoneMenus(t)
	for _, size := range [][2]int{{32, 18}, {40, 14}, {40, 22}, {40, 46}, {46, 24}, {60, 12}, {80, 12}} {
		for y := 1; y < size[1]-1; y++ {
			m := menu(size[0], size[1])
			press(m, "2")
			tapAt(m, 9, y)
			if m.modal == nil || m.modal.kind != "menu" {
				continue
			}
			user := m.modal
			for i := 2; i <= 3; i++ {
				if cmd := tapAt(m, 9, y); cmd != nil || m.modal != user {
					t.Errorf("%v: tap %d on the row of %s ran something: %+v", size, i, user.title, m.modal)
				}
			}
		}
		for i, s := range sections {
			m := menu(size[0], size[1])
			for k := 0; k < i; k++ {
				press(m, "j")
			}
			y := rowsOf(m, i)[0]
			for n := 1; n <= 3; n++ {
				if cmd := tapAt(m, 9, y); m.modal != nil && m.modal.kind != "menu" || cmd != nil {
					t.Errorf("%v: tap %d on %s ran something: %+v", size, n, s.name, m.modal)
				}
			}
		}
	}
	// one more tap does, after the line has said so
	m := menu(40, 22)
	press(m, "2")
	tapAt(m, 9, 8) // a user, and on their page "Reset usage"
	tapAt(m, 9, 8)
	showsNot(t, m, "tap again")
	tapAt(m, 9, 8)
	shows(t, m, "tap again")
	if tapAt(m, 9, 8); m.modal == nil || m.modal.title != "Saving" {
		t.Errorf("the line under the finger can never be run: %+v", m.modal)
	}
	// and what a key opened is as ever: two taps
	m = menu(40, 22)
	press(m, "8")
	tap(t, m, "Back up now")
	if tap(t, m, "Back up now"); m.modal == nil || m.modal.kind != "busy" {
		t.Error("two taps do not run a line of a page that a key opened")
	}
}

// Nothing moves under a finger between two taps: whatever was tapped before,
// two taps on a line run that line.
func TestPhoneTwoTapsRunAnyLine(t *testing.T) {
	menu := phoneMenus(t)
	for _, page := range []struct {
		name string
		keys []string
	}{{"Service", []string{"8"}}, {"a user", []string{"2", "enter"}}, {"the commands", []string{":"}}} {
		t.Run(page.name, func(t *testing.T) {
			for _, w := range []int{28, 32, 36, 40, 44, 50, 60, 80} {
				for _, h := range []int{14, 46} {
					if w >= panesW && h >= panesH {
						continue
					}
					open := func(end bool) *model {
						m := menu(w, h)
						press(m, page.keys...)
						if end {
							m.Update(tea.KeyMsg{Type: tea.KeyUp}) // from the first line to the last
						}
						m.say("Saved /root/dunvex-backup-20261216-010203.dump · 1.2 MB", nil) // what the last action said
						m.settle()
						return m
					}
					for _, end := range []bool{false, true} {
						all := open(end)
						p, _, _, _ := all.layout()
						for a := range p.items {
							for b := range p.items {
								if a == b || len(rowsOf(all, a)) == 0 || len(rowsOf(all, b)) == 0 || page.name == "the commands" && (a > b+2 || b > a+2) {
									continue
								}
								m := open(end)
								ra, rb := rowsOf(m, a), rowsOf(m, b)
								tapAt(m, 9, ra[0])
								if rb = rowsOf(m, b); len(rb) == 0 {
									continue
								}
								first := m.tapped
								y := rb[len(rb)-1]
								tapAt(m, 9, y)
								lit := m.tapped
								cmd := tapAt(m, 9, y)
								if lit == "" || lit == first || m.tapped != "" || cmd == nil && m.modal == nil && m.palette {
									t.Errorf("%dx%d (at the end: %v): after a tap on %d, two taps on row %d of %d: lit %q, then %q waits", w, h, end, a, y, b, lit, m.tapped)
								}
							}
						}
					}
				}
			}
		})
	}
}

// What changes something takes a second tap, also from the button that runs
// the line that is lit: nobody tapped that line.
func TestPhoneRunButton(t *testing.T) {
	menu := phoneMenus(t)
	button := func(t *testing.T, m *model) tea.Cmd {
		t.Helper()
		lines := screenOf(t, m)
		for y := len(lines) - 1; y > 0; y-- {
			if i := strings.Index(lines[y], "run"); i >= 0 {
				return tapAt(m, lipgloss.Width(lines[y][:i])+1, y)
			}
		}
		t.Fatalf("no button:\n%s", strings.Join(lines, "\n"))
		return nil
	}
	t.Run("Service", func(t *testing.T) {
		m := menu(40, 30)
		tap(t, m, "Service")
		if button(t, m); m.modal != nil {
			t.Fatalf("one tap started %q", m.modal.title)
		}
		shows(t, m, "tap again")
		if button(t, m); m.modal == nil || m.modal.title != "Restarting dunvex.service" {
			t.Fatalf("two taps did not run the line: %+v", m.modal)
		}
	})
	t.Run("a user", func(t *testing.T) {
		m := menu(40, 30)
		press(m, "2", "enter", "j") // Renew
		if button(t, m); m.modal == nil || m.modal.kind != "menu" {
			t.Fatal("one tap ran the action")
		}
		if button(t, m); m.modal == nil || m.modal.kind != "busy" {
			t.Fatal("two taps did not run it")
		}
	})
	t.Run("the commands", func(t *testing.T) {
		m := menu(40, 30)
		press(m, ":")
		write(m, "restart")
		if button(t, m); m.modal != nil || !m.palette {
			t.Fatalf("one tap ran the command: %+v", m.modal)
		}
		shows(t, m, "tap again")
		if button(t, m); m.modal == nil || m.modal.kind != "busy" {
			t.Fatal("two taps did not run it")
		}
		m = menu(40, 30)
		press(m, ":")
		write(m, "zzz")
		button(t, m) // there is nothing to run
		shows(t, m, "nothing matches")
	})
	t.Run("a line and then the button", func(t *testing.T) {
		m := menu(40, 30)
		press(m, "8")
		tap(t, m, "Back up now")
		if button(t, m); m.modal == nil || m.modal.title != "Backing up the database" {
			t.Fatalf("the button did not run the line that was tapped: %+v", m.modal)
		}
	})
	t.Run("Enter runs at once", func(t *testing.T) {
		m := menu(40, 30)
		if press(m, "8", "enter"); m.modal == nil || m.modal.kind != "busy" {
			t.Fatal("Enter did not run the line")
		}
	})
}

// The top line goes back wherever it is tapped, also while a name is typed into
// the search.
func TestPhoneTopLineWhileSearching(t *testing.T) {
	menu := phoneMenus(t)
	m := menu(40, 30)
	press(m, "2")
	tap(t, m, "find")
	write(m, "sa")
	tap(t, m, "‹ Users")
	if got := m.filter.Value(); got != "sa" {
		t.Errorf("the tap made the search %q", got)
	}
	if !m.navFocus || m.filtering {
		t.Errorf("not back on the first page:\n%s", strings.Join(screenOf(t, m), "\n"))
	}
	// there the letters are keys again, and the search is still there
	press(m, "u")
	shows(t, m, fmt.Sprintf("of %d", len(m.snap.users)), "sara-iphone")
	press(m, "a")
	shows(t, m, "taraneh")
	// every section has its way back
	for i, s := range sections {
		m := menu(40, 30)
		press(m, sectionKey(i))
		if tap(t, m, "‹ "+s.name); !m.navFocus {
			t.Errorf("a tap on the top line of %s does not go back", s.name)
		}
	}
}
