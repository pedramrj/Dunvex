package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// A finger on a slow SSH line: the screen does not answer, so it comes down
// again, and the taps reach a page that its owner has not seen yet.

// once leaves a test that tries every row of every screen to the run without the race detector: it takes minutes there,
// and nothing in it runs at the same time.
func once(t *testing.T) {
	t.Helper()
	if withRace {
		t.Skip("the run without the race detector has it")
	}
}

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
	once(t)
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

// smallScreens are sizes from the smallest screen to those that just miss the
// panes, on both sides.
func smallScreens() (sizes [][2]int) {
	for _, w := range []int{28, 36, 40, 50, 63, 78, 99} {
		for _, h := range []int{8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 20} {
			if w < panesW || h < panesH {
				sizes = append(sizes, [2]int{w, h})
			}
		}
	}
	return sizes
}

// findButton finds a button in the last rows by its word.
func findButton(t *testing.T, m *model, word string) (x, y int, there bool) {
	t.Helper()
	lines := screenOf(t, m)
	for y := len(lines) - 1; y > 0; y-- {
		if i := strings.Index(lines[y], word); i >= 0 {
			return lipgloss.Width(lines[y][:i]) + 1, y, true
		}
	}
	return 0, 0, false
}

// A swipe over a question, also over one that is longer than the screen, does
// not change the answer: the one that was lit still is, and Enter takes it.
func TestPhoneSwipeKeepsTheAnswer(t *testing.T) {
	menu := phoneMenus(t)
	for _, c := range []struct {
		name string
		page []string // the keys to the page that asks it, and to its line there
	}{
		{"Delete", []string{"2", "enter", "j", "j", "j", "j", "j"}},
		{"Uninstall", []string{"8", "j", "j", "j", "j", "j", "j", "j", "j"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			for _, size := range smallScreens() {
				if size[1] > 12 {
					continue // all of it fits there
				}
				from := func() *model {
					m := menu(size[0], size[1])
					m.visibleUsers()[0].Name = "mohammadreza.karimi@example.com"
					press(m, c.page...)
					return m
				}
				ways := []func(m *model){func(m *model) { press(m, "x") }}
				m := from()
				for _, y := range rowsOf(m, m.page().sel) {
					ways = append(ways, func(m *model) { tapAt(m, 9, y); tapAt(m, 9, y) })
				}
				for way, open := range ways {
					for _, yes := range []bool{false, true} {
						m, accepted := from(), false
						if open(m); m.modal == nil || m.modal.kind != "confirm" {
							t.Fatalf("%v: way %d does not ask", size, way)
						}
						md := m.modal
						md.onOK = func(*model, []string) tea.Cmd { accepted = true; return nil }
						if yes {
							press(m, "j")
						}
						lit := func() string {
							for _, l := range screenOf(t, m) {
								if strings.HasPrefix(l, "▌") {
									return l
								}
							}
							return ""
						}
						before := lit()
						if strings.Contains(before, "Cancel") == yes {
							t.Fatalf("%v, asked in way %d: %q is lit", size, way, before)
						}
						for i, down := range []bool{false, false, true, true, true, false} {
							if swipe(m, down, 1+i%3); lit() != before {
								t.Errorf("%v, asked in way %d: %q was lit, and after swipe %d %q", size, way, before, i+1, lit())
								break
							}
						}
						if press(m, "enter"); accepted != yes || m.modal != nil {
							t.Errorf("%v, asked in way %d: Enter on %q: accepted %v", size, way, before, accepted)
						}
					}
				}
			}
		})
	}
}

// At Save and Cancel a letter is a key, "y" or "n". A swipe leaves the light
// there: back in a field the same letter would be typed.
func TestPhoneSwipeStaysAtSave(t *testing.T) {
	menu := phoneMenus(t)
	for _, c := range []struct {
		name string
		keys []string
	}{
		{"New user", []string{"2", "n"}},
		{"Add data", []string{"2", "enter", "d"}},
		{"Change panel port", []string{"8", "p"}},
		{"Reset admin login", []string{"8", "a"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			for _, size := range smallScreens() {
				for _, key := range []string{"y", "n"} {
					m, saved := menu(size[0], size[1]), false
					press(m, c.keys...)
					md := m.modal
					md.inputs[0].SetValue("12")
					md.onOK = func(*model, []string) tea.Cmd { saved = true; return nil }
					fields := func() (all string) {
						for _, in := range md.inputs {
							all += "/" + in.Value()
						}
						return all
					}
					for md.focus < len(md.inputs) {
						press(m, "enter")
					}
					if key == "n" {
						press(m, "j") // from Save to Cancel
					}
					lit, typed := md.focus, fields()
					for i, down := range []bool{false, false, true, true, false} {
						if swipe(m, down, 1+i); md.focus != lit {
							t.Errorf("%v: swipe %d leads from line %d of the form to %d", size, i+1, lit+1, md.focus+1)
							break
						}
						shows(t, m, "Save", "Cancel")
					}
					if press(m, key); fields() != typed || m.modal != nil || saved != (key == "y") {
						t.Errorf("%v: %q after a swipe: the fields were %s and are %s, saved %v, still there %v", size, key, typed, fields(), saved, m.modal != nil)
					}
				}
			}
		})
	}
}

// The buttons that lead through a form are gone at Save and Cancel. A finger
// that comes down again where one of them was, or a row beside it, does not
// save the form and does not throw away what was typed. Both answers are in
// view there and take one tap. A form that was refused, and says why, is no
// different.
func TestPhoneFormButtonTappedTooOften(t *testing.T) {
	once(t)
	menu := phoneMenus(t)
	for _, c := range []struct {
		name string
		page []string // the keys to the page that opens it, and to its line there
		key  string
	}{
		{"New user", []string{"2"}, "n"},
		{"Add data", []string{"2", "enter", "j", "j"}, "d"},
		{"Change panel port", []string{"8", "j", "j", "j"}, "p"},
		{"Reset admin login", []string{"8", "j", "j", "j", "j"}, "a"},
	} {
		t.Run(c.name, func(t *testing.T) {
			tried := 0
			for _, size := range smallScreens() {
				from := func() *model { m := menu(size[0], size[1]); press(m, c.page...); return m }
				ways := []func(m *model){func(m *model) { press(m, c.key) }}
				if m := from(); c.name == "New user" {
					if x, y, ok := findButton(t, m, " new"); ok {
						ways = append(ways, func(m *model) { tapAt(m, x, y) })
					}
				} else {
					for _, y := range rowsOf(m, m.page().sel) {
						ways = append(ways, func(m *model) { tapAt(m, 9, y); tapAt(m, 9, y) })
					}
				}
				for way, open := range ways {
					for _, word := range []string{"next line", "More", "next line, once refused"} {
						m, saved := from(), false
						open(m)
						md := m.modal
						md.inputs[0].SetValue("12")
						word, refused := strings.CutSuffix(word, ", once refused")
						if refused {
							md.onOK = func(m *model, _ []string) tea.Cmd {
								m.say("", errors.New("a name of letters, digits and . _ - @ (up to 40)"))
								return nil
							}
							for m.toast == "" {
								press(m, "enter")
							}
						}
						md.onOK = func(*model, []string) tea.Cmd { saved = true; return nil }
						x, y, ok := findButton(t, m, word)
						for i := 0; ok && i < 9 && md.focus < len(md.inputs); i++ {
							if tapAt(m, x, y); saved || m.modal != md {
								t.Fatalf("%v, opened in way %d, refused %v: tap %d on %q on row %d: saved %v, still there %v", size, way, refused, i+1, word, y, saved, m.modal == md)
							}
						}
						if md.focus < len(md.inputs) {
							continue // there is no such button, or it does not lead to the end
						}
						for _, row := range []int{y, y, y - 1, y + 1} {
							if row < size[1] {
								tapAt(m, x, row)
							}
							if saved || m.modal != md || md.inputs[0].Value() != "12" {
								t.Fatalf("%v, opened in way %d, refused %v: %q was on row %d, and one tap more on %d: saved %v, still there %v", size, way, refused, word, y, row, saved, m.modal == md)
							}
						}
						shows(t, m, "Save", "Cancel")
						answer := []string{"Save", "Cancel"}[tried%2]
						if tap(t, m, answer); m.modal != nil || saved != (answer == "Save") {
							t.Errorf("%v, opened in way %d: a tap on %s: saved %v, still there %v", size, way, answer, saved, m.modal != nil)
						}
						tried++
					}
				}
			}
			if tried < 100 {
				t.Errorf("only %d tried", tried)
			}
		})
	}
}

// "quit" stands on the first page where a section has "home". Two taps on
// "home" do not close the menu, and whoever wants to leave right after coming
// home needs one tap more, not two.
func TestPhoneTwoTapsOnHomeStay(t *testing.T) {
	menu := phoneMenus(t)
	quits := func(cmd tea.Cmd) bool {
		if cmd == nil {
			return false
		}
		_, quit := cmd().(tea.QuitMsg)
		return quit
	}
	over := 0 // the times that "quit" came up under the finger
	for _, size := range append([][2]int{{28, 8}}, phoneSizes...) {
		for i, s := range sections {
			m := menu(size[0], size[1])
			press(m, sectionKey(i))
			x, y, ok := findButton(t, m, "home")
			if !ok {
				t.Fatalf("%v: no way home from %s", size, s.name)
			}
			if tapAt(m, x, y); !m.navFocus {
				t.Fatalf("%v: a tap on home does not leave %s", size, s.name)
			}
			home := m.place()
			qx, qy, ok := findButton(t, m, "quit")
			if !ok {
				t.Fatalf("%v: no way out on the first page", size)
			}
			if quits(tapAt(m, x, y)) {
				t.Errorf("%v: two taps on home in %s close the menu", size, s.name)
				continue
			}
			if m.place() != home {
				continue // the second one opened what is there
			}
			if qy == y {
				over++
			}
			if !quits(tapAt(m, qx, qy)) {
				t.Errorf("%v: the first page, reached from %s, cannot be left with one tap more", size, s.name)
			}
		}
	}
	if over < 50 {
		t.Errorf("only %d times quit was where home had been", over)
	}
	// nothing else holds it up: not the start, not another way home, not a tap in between
	for _, before := range []func(m *model){
		func(m *model) {},
		func(m *model) { press(m, "2", "h") },
		func(m *model) { press(m, "2"); tap(t, m, "‹ Users") },
		func(m *model) { press(m, "2"); tap(t, m, "home"); press(m, "j") },
		func(m *model) { press(m, "2"); tap(t, m, "home"); tap(t, m, "DUNVEX") },
	} {
		m := menu(40, 22)
		if before(m); !quits(tap(t, m, "quit")) {
			t.Errorf("one tap on quit does not leave the menu:\n%s", strings.Join(screenOf(t, m), "\n"))
		}
	}
}

// "quit" takes one tap, whatever was tapped before. Only for a moment after a
// tap that led to the first page it takes one more, as that one may be the first
// of two: "home" and "close" stand where "quit" comes up.
func TestPhoneQuitTakesOneTap(t *testing.T) {
	const ms = time.Millisecond
	clock, menu, tried := time.Now(), phoneMenus(t), map[string]int{}
	quits := func(m *model, x, y int) bool {
		page := m.place()
		cmd := tapAt(m, x, y)
		return cmd != nil && m.place() == page && cmd() == tea.Quit()
	}
	for _, size := range append([][2]int{{28, 8}}, phoneSizes...) {
		for _, c := range []struct{ key, button string }{ // the page that is opened, and what is tapped there
			{"8", "home"}, {"?", "close"}, {":", "Close"}, {"", "more"},
		} {
			for _, wait := range []time.Duration{0, 400 * ms, 900 * ms, 1900 * ms, 2100 * ms, time.Hour} {
				m := menu(size[0], size[1])
				m.now = func() time.Time { return clock }
				if c.key != "" {
					press(m, c.key)
				}
				x, y, ok := findButton(t, m, c.button)
				if !ok {
					continue
				}
				tried[c.button]++
				tapAt(m, x, y)
				clock = clock.Add(wait)
				if c.key != "" && wait < 2*time.Second {
					if quits(m, x, y) {
						t.Errorf("%v: two taps on %q, %v apart, close the menu", size, c.button, wait)
					}
					continue
				}
				if x, y, ok = findButton(t, m, "quit"); !ok || !quits(m, x, y) {
					t.Errorf("%v: %v after a tap on %q one tap on quit does not leave the menu", size, wait, c.button)
				}
			}
		}
	}
	for _, button := range []string{"home", "close", "Close", "more"} {
		if tried[button] < 24 {
			t.Errorf("%q was there only %d times", button, tried[button])
		}
	}
}

// The taps that follow the one that opened a page fall on its lines. They may
// light one of them, but as long as they come one right after the other they do
// not run it, however many they are: it would turn a user off who was only to
// be looked at.
func TestPhoneQuickTapsOnlyOpen(t *testing.T) {
	clock, menus := time.Now(), phoneMenus(t)
	menu := func(w, h int) *model {
		m := menus(w, h)
		m.now = func() time.Time { return clock }
		return m
	}
	for _, size := range [][2]int{{32, 18}, {40, 14}, {40, 22}, {40, 46}, {46, 24}, {60, 12}, {80, 12}} {
		for y := 1; y < size[1]-1; y++ {
			m := menu(size[0], size[1])
			press(m, "2")
			tapAt(m, 9, y)
			if m.modal == nil || m.modal.kind != "menu" {
				continue
			}
			user := m.modal
			for i := 2; i <= 9; i++ {
				clock = clock.Add(900 * time.Millisecond)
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
			for n := 1; n <= 9; n++ {
				clock = clock.Add(900 * time.Millisecond)
				if cmd := tapAt(m, 9, y); m.modal != nil && m.modal.kind != "menu" || cmd != nil {
					t.Errorf("%v: tap %d on %s ran something: %+v", size, n, s.name, m.modal)
				}
			}
		}
		// the way back on the top line opens a page too, and the finger may slip off it
		m := menu(size[0], size[1])
		press(m, "8", "p")
		if tapAt(m, 9, 0); m.modal != nil {
			t.Fatalf("%v: the top line does not lead back", size)
		}
		for n := 2; n <= 9; n++ {
			clock = clock.Add(900 * time.Millisecond)
			if cmd := tapAt(m, 9, 1); m.modal != nil || cmd != nil {
				t.Errorf("%v: tap %d, just below the way back, ran something: %+v", size, n, m.modal)
			}
		}
	}
	// after a pause two taps do, and the line says so in between
	for _, quick := range []int{0, 1, 2, 3, 8} {
		m := menu(40, 22)
		press(m, "2")
		for i := 0; i <= quick; i++ { // a user, and on their page "Reset usage"
			tapAt(m, 9, 8)
		}
		showsNot(t, m, "tap again")
		clock = clock.Add(2100 * time.Millisecond)
		tapAt(m, 9, 8)
		shows(t, m, "tap again")
		clock = clock.Add(300 * time.Millisecond)
		if tapAt(m, 9, 8); m.modal == nil || m.modal.title != "Saving" {
			t.Errorf("the line under the finger can never be run: %+v", m.modal)
		}
	}
	// and what a key opened is as ever: two taps
	m := menu(40, 22)
	press(m, "8")
	tap(t, m, "Back up now")
	if tap(t, m, "Back up now"); m.modal == nil || m.modal.kind != "busy" {
		t.Error("two taps do not run a line of a page that a key opened")
	}
	// however fast they are, and also when a finger was there before the key
	m = menu(40, 22)
	tapAt(m, 9, rowsOf(m, 1)[0])
	clock = clock.Add(time.Minute)
	press(m, "8")
	line := rowsOf(m, slices.IndexFunc(serviceActions, func(a serviceAction) bool { return a.name == "Back up now" }))[0]
	tapAt(m, 9, line)
	clock = clock.Add(120 * time.Millisecond)
	if tapAt(m, 9, line); m.modal == nil || m.modal.kind != "busy" {
		t.Errorf("two quick taps do not run a line of a page that a key opened: %+v", m.modal)
	}
}

// A line that hangs holds the taps up and lets them through together, long
// after the one that opened the page. They run nothing either: nobody had the
// time to read "tap again" between two of them.
func TestPhoneHeldUpTapsOnlyOpen(t *testing.T) {
	once(t)
	const ms = time.Millisecond
	clock, menus := time.Now(), phoneMenus(t)
	menu := func(w, h int, keys ...string) *model {
		m := menus(w, h)
		m.now = func() time.Time { return clock }
		press(m, keys...)
		return m
	}
	for _, waits := range [][]time.Duration{ // before the second tap, the third and so on
		{1200 * ms, 5 * ms},
		{1200 * ms, 1200 * ms},
		{1900 * ms, 1900 * ms, 1900 * ms, 5 * ms, 1900 * ms},
		{2500 * ms, 5 * ms, 5 * ms, 5 * ms, 5 * ms, 5 * ms, 5 * ms, 5 * ms},
		{time.Minute, 5 * ms, 100 * ms, 290 * ms, 5 * ms},
	} {
		t.Run(fmt.Sprint(waits), func(t *testing.T) {
			try := func(m *model, name string, y int) {
				before := m.place()
				tapAt(m, 9, y)
				page := m.place()
				if page == before {
					t.Fatalf("%dx%d: a tap on %s, on row %d, opens nothing", m.w, m.h, name, y)
				}
				for i, wait := range waits {
					clock = clock.Add(wait)
					if cmd := tapAt(m, 9, y); cmd != nil || m.place() != page {
						t.Errorf("%dx%d: tap %d on row %d, where %s was, came %v after the one before and ran something: %+v", m.w, m.h, i+2, y, name, wait, m.modal)
						return
					}
				}
			}
			for _, size := range [][2]int{{32, 18}, {40, 14}, {40, 22}, {40, 46}, {46, 24}, {60, 12}, {80, 12}} {
				w, h := size[0], size[1]
				list := menu(w, h, "2")
				for i, u := range list.visibleUsers() {
					for _, y := range rowsOf(list, i) {
						try(menu(w, h, "2"), u.Name, y)
					}
				}
				first := menu(w, h)
				try(first, "Service", rowsOf(first, int(secService))[0])
				ask := menu(w, h, "8", "x") // Service comes back when it is answered
				try(ask, "Cancel", rowsOf(ask, ask.page().sel)[0])
			}
		})
	}
	// nor when they fall on other rows than the first, with a swipe between them or without: the wrong user was
	// tapped, or the finger went for a line of the page that it still saw
	for _, size := range [][2]int{{32, 18}, {40, 22}, {80, 12}} {
		w, h := size[0], size[1]
		for _, from := range []struct {
			name string
			keys []string
		}{{"a user", []string{"2"}}, {"the sections", nil}} {
			for a := 1; a < h-2; a++ {
				for b := 1; b < h; b++ {
					for _, c := range []struct {
						swiped bool
						after  time.Duration // the first tap came through, and only the others were held up
					}{{false, 0}, {true, 0}, {false, 1200 * ms}, {false, 2500 * ms}} {
						if (c.swiped || c.after > 0) && (a+b)%3 != 0 { // a third of the pairs shows it
							continue
						}
						m := menu(w, h, from.keys...)
						before := m.place()
						if tapAt(m, 9, a); m.place() == before || m.modal != nil && m.modal.kind != "menu" {
							continue
						}
						page := m.place()
						if c.swiped {
							swipe(m, true, 1)
						}
						clock = clock.Add(c.after)
						for i := 2; i <= 5; i++ {
							clock = clock.Add(2 * ms)
							if cmd := tapAt(m, 9, b); m.place() != page { // it led to another page: that is no harm
								if m.modal != nil && (m.modal.kind == "busy" || m.modal.onOK != nil && m.modal.kind == "confirm") {
									t.Errorf("%dx%d, %s: tap %d on row %d after one on row %d (%+v) ran something: %+v", w, h, from.name, i, b, a, c, m.modal)
								}
								break
							} else if cmd != nil && m.toast == "" && !m.filtering { // the button that searches is no harm either
								t.Errorf("%dx%d, %s: tap %d on row %d after one on row %d (%+v) ran something", w, h, from.name, i, b, a, c)
								break
							}
						}
					}
				}
			}
		}
	}
	// and nobody says yes to a question that came up a moment ago
	for _, size := range [][2]int{{32, 18}, {40, 14}, {40, 22}, {40, 46}, {46, 24}} {
		w, h := size[0], size[1]
		for _, q := range []struct{ name, key string }{{"Uninstall", "8"}, {"Reset admin login", "8"}} {
			m := menu(w, h, q.key)
			for i := 0; rowsOf(m, slices.IndexFunc(serviceActions, func(a serviceAction) bool { return a.name == q.name })) == nil && i < 20; i++ {
				swipe(m, true, 1)
			}
			tap(t, m, q.name)
			clock = clock.Add(5 * ms)
			if tap(t, m, q.name); m.modal == nil || m.modal.onOK == nil {
				t.Fatalf("%dx%d: two taps do not open %q", w, h, q.name)
			}
			said := false
			m.modal.onOK = func(*model, []string) tea.Cmd { said = true; return nil }
			_, spots := m.screen()
			for _, s := range spots {
				if s.accepts {
					clock = clock.Add(5 * ms)
					tapAt(m, 9, s.y)
				}
			}
			if said || m.modal == nil {
				t.Errorf("%dx%d: a tap that came with the one that opened %q said yes to it", w, h, q.name)
			}
		}
	}
	// nor when the first of them slips off the line, to a row where nothing is
	for _, size := range [][2]int{{32, 12}, {36, 11}, {40, 8}, {40, 12}, {46, 10}, {63, 11}} {
		m, x, y := menu(size[0], size[1], "2"), size[0]-1, size[1]-2 // the end of the last line above the buttons
		tapAt(m, x, y)
		user := m.modal
		if user == nil || user.kind != "menu" {
			t.Fatalf("%v: a tap on row %d opens no user", size, y)
		}
		clock = clock.Add(2500 * ms)
		for i, row := range []int{y + 1, y, y, y} {
			if cmd := tapAt(m, x, row); cmd != nil || m.modal != user {
				t.Errorf("%v: tap %d, on row %d after one on row %d beside it, ran something: %+v", size, i+2, row, y+1, m.modal)
				break
			}
			clock = clock.Add(5 * ms)
		}
	}
	// what the line says is true: one tap more runs it, once it could be read
	for _, read := range []time.Duration{300 * ms, 1500 * ms, 10 * time.Second} {
		m := menu(40, 22, "2")
		tapAt(m, 9, 8) // a user, and on their page "Reset usage"
		m.say("Saved", nil)
		clock = clock.Add(2500 * ms)
		tapAt(m, 9, 8)
		shows(t, m, "tap again", "Saved")
		before := strings.Join(screenOf(t, m), "\n")
		clock = clock.Add(5 * ms)
		tapAt(m, 9, 8)
		if after := strings.Join(screenOf(t, m), "\n"); after != before {
			t.Errorf("a tap that came together with the first changed the screen from\n%s\nto\n%s", before, after)
		}
		clock = clock.Add(read)
		if tapAt(m, 9, 8); m.modal == nil || m.modal.title != "Saving" {
			t.Errorf("a tap %v later does not run the line: %+v", read, m.modal)
		}
	}
	// and so is what the line beside it says, when that one is tapped instead
	m := menu(80, 12, "2")
	tapAt(m, 9, 4)
	clock = clock.Add(2100 * ms)
	for _, y := range []int{4, 5} { // "Reset usage" on a user's page, and "Turn off" below it
		tapAt(m, 9, y)
		clock = clock.Add(500 * ms)
	}
	if m.tapped != "Turn off" {
		t.Errorf("%q waits for the second tap, not the line that was tapped last", m.tapped)
	}
	if tapAt(m, 9, 5); m.modal == nil || m.modal.title != "Saving" {
		t.Errorf("the line beside the first one cannot be run: %+v", m.modal)
	}
}

// Nothing moves under a finger between two taps: whatever was tapped before,
// two taps on a line run that line.
func TestPhoneTwoTapsRunAnyLine(t *testing.T) {
	once(t)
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
		read(m)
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
