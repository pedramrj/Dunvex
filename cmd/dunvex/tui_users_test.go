package main

import (
	"cmp"
	"fmt"
	"math"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/pedramrj/dunvex/internal/store"
)

// The list of the users: who is chosen in it when its order changes, the search,
// and what it costs with thousands of them.

// reading gives the menu a new reading of the server, with other users in it.
func reading(m *model, change func(users []*store.User) []*store.User) {
	s := m.snap
	s.users = nil
	for _, u := range m.snap.users {
		v := *u
		s.users = append(s.users, &v)
	}
	s.users = change(s.users)
	m.Update(snapMsg(s))
}

// uses is a reading in which one user has used so many gigabytes.
func uses(m *model, name string, gb int64) {
	reading(m, func(users []*store.User) []*store.User {
		for _, u := range users {
			if u.Name == name {
				u.UsedUp, u.UsedDown = 0, gb<<30
			}
		}
		return users
	})
}

// inOrder is a reading in which the first user has used most, and each one less than the one before.
func inOrder(m *model) {
	reading(m, func(users []*store.User) []*store.User {
		for i, u := range users {
			u.UsedUp, u.UsedDown = 0, int64(len(users)-i)<<30
		}
		return users
	})
}

// litUser is the user whose row is lit, beside the menu column or on a phone.
func litUser(t *testing.T, m *model) string {
	t.Helper()
	if !m.phone() {
		_, name := usersInView(t, m)
		return name
	}
	for _, row := range screenOf(t, m) {
		if rest, ok := strings.CutPrefix(row, "▌"); ok {
			return strings.Fields(strings.Trim(rest, " ●"))[0]
		}
	}
	return ""
}

// The users stand in the order of their usage, and every reading changes it. The
// light stays on the one who was chosen, and Enter opens that one: in its box r,
// z and e act without a question.
func TestChoiceStaysOnItsUser(t *testing.T) {
	wide, phone := wideMenus(t), phoneMenus(t)
	for _, size := range [][2]int{{64, 18}, {80, 24}, {120, 36}, {46, 34}, {40, 14}} {
		m := wide(size[0], size[1])
		if m.phone() {
			m = phone(size[0], size[1])
		}
		inOrder(m)
		press(m, "2", "j", "j", "j")
		name := m.snap.users[3].Name
		is := func(what, want string) {
			t.Helper()
			if got := litUser(t, m); got != want {
				t.Fatalf("%v, %s: %q is lit, not %q", size, what, got, want)
			}
			press(m, "enter")
			if m.modal == nil || m.modal.title != want {
				t.Fatalf("%v, %s: Enter does not open %q but %+v", size, what, want, m.modal)
			}
			m.modal = nil
		}
		is("chosen", name)
		uses(m, name, 0) // as after "Reset usage"
		is("with no usage", name)
		uses(m, name, 500)
		is("with the most", name)
		uses(m, m.snap.users[8].Name, 900)
		is("overtaken", name)
		row := m.userSel
		reading(m, func(users []*store.User) []*store.User {
			return slices.DeleteFunc(users, func(u *store.User) bool { return u.Name == name })
		})
		if m.userSel != row { // that user is gone
			t.Errorf("%v: the light goes from row %d to row %d", size, row, m.userSel)
		}
		is("gone", m.visibleUsers()[row].Name)
	}
}

// Those who have used the same stand in the order in which they were added, and
// do not trade places when others use something.
func TestEqualUsersKeepTheirPlaces(t *testing.T) {
	m := wideMenus(t)(120, 60) // in its sample four or five have used the same, each time
	press(m, "2")
	for _, i := range []int{53, 20, 7, 30} {
		uses(m, m.snap.users[i].Name, int64(i))
		want := slices.Clone(m.snap.users)
		slices.SortStableFunc(want, func(a, b *store.User) int { return cmp.Compare(b.Used(), a.Used()) })
		got, _ := usersInView(t, m)
		for k, name := range got {
			if name != want[k].Name {
				t.Fatalf("row %d has %s, not %s", k, name, want[k].Name)
			}
		}
	}
}

// From the menu column nobody is lit, and nobody is followed: the page shows the
// same rows, whoever stands in them.
func TestNobodyIsFollowedFromTheMenuColumn(t *testing.T) {
	m := wideMenus(t)(80, 24)
	inOrder(m)
	press(m, "down") // the keyboard stays in the column
	first := m.snap.users[0].Name
	uses(m, first, 0)
	names, lit := usersInView(t, m)
	if above, _ := outOfSight(paneEdge(t, m)); above != 0 || lit != "" || names[0] != m.snap.users[1].Name {
		t.Errorf("%d rows are above, %q is lit, and the list begins with %q", above, lit, names[0])
	}
}

// thousands is a reading with so many users, each with a name and a usage of its own.
func thousands(m *model, n int) {
	reading(m, func(users []*store.User) []*store.User {
		many := []*store.User{}
		for i := range n {
			u := *users[i%len(users)]
			u.ID, u.Name, u.UsedUp, u.UsedDown = int64(i+1), fmt.Sprintf("guest-%d", i), 0, int64(i*7919%n)<<20
			many = append(many, &u)
		}
		return many
	})
}

// memory is how many bytes a step takes, after the first time: the least of a few,
// as something else can run at the same time.
func memory(step func()) uint64 {
	step()
	least := uint64(math.MaxUint64)
	for range 4 {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		step()
		runtime.ReadMemStats(&after)
		least = min(least, after.TotalAlloc-before.TotalAlloc)
	}
	return least
}

// A panel can have thousands of users. Putting them in order, measuring their names
// and searching them is done once for a reading or a text, not for every key, turn
// of the wheel or tick of the spinner: with a hundred times the users a message
// takes no more memory. A new list of 5400 is one of 40 KB at least.
func TestUsersAreSortedOnceForAReading(t *testing.T) {
	m := wideMenus(t)(80, 24)
	few, many := map[string]uint64{}, map[string]uint64{}
	for _, c := range []struct {
		users int
		takes map[string]uint64
	}{{54, few}, {5400, many}} {
		press(m, "2")
		thousands(m, c.users)
		for _, text := range []string{"", "guest"} {
			if text != "" {
				press(m, "/")
				write(m, text)
			}
			for what, do := range map[string]func(){
				"a tick of the spinner": func() { m.Update(spinner.TickMsg{}) },
				"a line of the log":     func() { m.Update(logMsg("2026-12-15T10:00:11+0330 host dunvex[812]: one more")) },
				"down":                  func() { press(m, "down") },
				"up":                    func() { press(m, "up") },
				"page down":             func() { press(m, "pgdown") },
				"a turn of the wheel":   func() { swipe(m, true, 1) },
			} {
				c.takes[what+", searching "+strconv.Quote(text)] = memory(func() { do(); m.View() })
			}
		}
		press(m, "esc")
	}
	for what := range few {
		if many[what] > few[what]+25<<10 {
			t.Errorf("%s: %d bytes with 54 users and %d with 5400", what, few[what], many[what])
		}
	}

	// and every change is seen: another reading, another text, a user who is changed in place
	inOrder(m)
	first := func(want string) {
		t.Helper()
		press(m, "home")
		if got, _ := usersInView(t, m); len(got) == 0 || got[0] != want {
			t.Errorf("the list begins with %q, not %s", got, want)
		}
	}
	first("guest-0")
	uses(m, "guest-5000", 7777)
	first("guest-5000")
	m.snap.users[4000].UsedDown = 9999 << 30
	first("guest-4000")
	press(m, "/")
	write(m, "guest-53")
	if n := len(m.visibleUsers()); n != 1+10+100 {
		t.Errorf("%d users are found, not 111", n)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if n := len(m.visibleUsers()); n != 5400 {
		t.Errorf("%d users are there after the search, not 5400", n)
	}
}

// While a name is typed the frame names the keys for a page, and they show the
// next or the last page of the matches. A key that types nothing leaves the list where it is.
func TestSearchGoesByPages(t *testing.T) {
	m := wideMenus(t)(80, 24)
	inOrder(m)
	press(m, "2", "/")
	write(m, "guest") // 42 matches, and 13 have room
	at := func(what string, above, below int) {
		t.Helper()
		if a, b := outOfSight(paneEdge(t, m)); a != above || b != below || !m.filtering || m.filter.Value() != "guest" {
			t.Errorf("%s: %d rows above and %d below, not %d and %d; the search is %q", what, a, b, above, below, m.filter.Value())
		}
		if litUser(t, m) == "" {
			t.Errorf("%s: nobody is lit", what)
		}
	}
	key := func(k tea.KeyType) { m.Update(tea.KeyMsg{Type: k}) }
	at("at first", 0, 29)
	key(tea.KeyPgDown)
	at("page down", 12, 17)
	key(tea.KeyPgDown)
	at("page down again", 24, 5)
	key(tea.KeyPgDown)
	at("at the end", 29, 0)
	key(tea.KeyPgUp)
	at("page up", 17, 12)
	swipe(m, true, 3)
	at("three turns of the wheel", 20, 9)
	key(tea.KeyLeft)
	key(tea.KeyRight)
	at("the cursor moves", 20, 9)
	if write(m, "-5"); m.filter.Value() != "guest-5" || litUser(t, m) != "guest-50" {
		t.Errorf("with another letter the search is %q and %q is lit", m.filter.Value(), litUser(t, m))
	}
	press(m, "enter", "enter")
	if m.modal == nil || m.modal.title != "guest-50" {
		t.Errorf("Enter opens %+v", m.modal)
	}
}

// The menu column and the foot go on naming the arrows, tab and ctrl+p while a name
// is typed, and a text has no use for them: they do what is said there.
func TestKeysNamedWhileASearchIsTyped(t *testing.T) {
	menu := wideMenus(t)
	typing := func() *model {
		m := menu(110, 30)
		inOrder(m)
		press(m, "2", "/")
		write(m, "guest")
		return m
	}
	m := typing()
	for _, step := range []struct{ key, lit string }{{"down", "guest-13"}, {"down", "guest-14"}, {"up", "guest-13"}, {"up", "guest-12"}, {"up", "guest-12"}, {"down", "guest-13"}} {
		if press(m, step.key); litUser(t, m) != step.lit || !m.filtering || m.filter.Value() != "guest" {
			t.Fatalf("%s lights %q, not %s; the search is %q, still typed: %v", step.key, litUser(t, m), step.lit, m.filter.Value(), m.filtering)
		}
	}
	if write(m, "-2"); litUser(t, m) != "guest-20" {
		t.Errorf("another text begins with %q", litUser(t, m))
	}
	m = typing()
	if press(m, "tab"); m.filtering || m.filter.Focused() || !m.navFocus || m.sec != secUsers || m.filter.Value() != "guest" {
		t.Errorf("tab: typed %v, menu column %v, section %d, text %q", m.filtering, m.navFocus, m.sec, m.filter.Value())
	}
	if press(m, "down"); m.sec != secAnalytics {
		t.Errorf("after tab down goes to section %d", m.sec)
	}
	m = typing()
	if press(m, "down", "ctrl+p"); !m.palette || m.filtering || m.filter.Value() != "guest" {
		t.Fatalf("ctrl+p: commands %v, typed %v, text %q", m.palette, m.filtering, m.filter.Value())
	}
	if press(m, "esc"); m.palette || litUser(t, m) != "guest-13" {
		t.Errorf("after the commands %q is lit", litUser(t, m))
	}
	press(m, "/", "ctrl+p", "enter") // "Go to Dashboard" is the first of them
	if press(m, "3"); m.sec != secAnalytics || m.filter.Value() != "guest" {
		t.Errorf("after a command the keys lead to section %d, and the text is %q", m.sec, m.filter.Value())
	}

	// a phone names none of them there, but some have these keys, and they do the same
	for _, key := range []string{"tab", "ctrl+p"} {
		m = menu(40, 46)
		inOrder(m)
		press(m, "2", "/")
		write(m, "guest")
		if press(m, "down", "down", "up"); litUser(t, m) != "guest-13" || m.userSel != 1 || !m.filtering {
			t.Errorf("on a phone the arrows light %q, still typed: %v", litUser(t, m), m.filtering)
		}
		if press(m, key); m.filtering || m.filter.Value() != "guest" || m.userSel != 1 || m.navFocus != (key == "tab") || m.palette != (key == "ctrl+p") {
			t.Errorf("on a phone %s: typed %v, text %q, row %d, first page %v, commands %v", key, m.filtering, m.filter.Value(), m.userSel, m.navFocus, m.palette)
		}
	}
}

// Only another text begins the commands anew: a key that types nothing leaves the
// choice where it is.
func TestCommandsKeepTheirChoice(t *testing.T) {
	for name, menu := range eitherMenu(t) {
		m := menu()
		lit := func() string { return m.filteredCommands()[m.psel].name }
		press(m, ":")
		write(m, "re")
		press(m, "down", "down")
		for _, k := range []string{"right", "left", "home", "end", "ctrl+r", "delete"} {
			if press(m, k); lit() != "Reset admin login" || m.pfilter.Value() != "re" {
				t.Errorf("%s: after %s %q is lit, and the text is %q", name, k, lit(), m.pfilter.Value())
			}
		}
		if write(m, "s"); m.psel != 0 {
			t.Errorf("%s: with another letter command %d is lit", name, m.psel)
		}
		m = menu()
		press(m, ":", "pgdown")
		was := lit()
		if press(m, "end"); m.psel == 0 || lit() != was {
			t.Errorf("%s: end goes from %q to %q", name, was, lit())
		}
	}
}

// A click on a section while a name is typed ends the typing and keeps the text.
// The keys then go where they can be seen to go.
func TestClickEndsTheSearch(t *testing.T) {
	m := wideMenus(t)(80, 24)
	click := func(s section) {
		m.Update(tea.MouseMsg{X: 4, Y: headRows + 2 + int(s), Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	}
	press(m, "2", "/")
	write(m, "gu")
	if click(secDash); m.sec != secDash || !m.navFocus || m.filtering || m.filter.Focused() || m.filter.Value() != "gu" {
		t.Fatalf("section %d, menu column %v, typing %v and %v, text %q", m.sec, m.navFocus, m.filtering, m.filter.Focused(), m.filter.Value())
	}
	if press(m, "down"); m.sec != secUsers {
		t.Errorf("down goes to section %d", m.sec)
	}
	if press(m, "3"); m.sec != secAnalytics || m.filter.Value() != "gu" {
		t.Errorf("3 goes to section %d, the text is %q", m.sec, m.filter.Value())
	}
	if cmd := press(m, "q"); cmd == nil {
		t.Error("q does not quit")
	} else if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Error("q does something else than to quit")
	}
	m = wideMenus(t)(80, 24)
	press(m, "2", "/")
	if click(secUsers); m.filtering || !m.navFocus {
		t.Error("a click on Users goes on with the typing")
	}
}

// A search that begins in the menu column takes the keyboard to the page, and so
// it does in a window that gets as small as a phone's.
func TestSearchFromTheMenuColumn(t *testing.T) {
	menu := wideMenus(t)
	m := menu(80, 24)
	inOrder(m)
	press(m, "down", "/")
	write(m, "guest")
	if press(m, "enter"); m.navFocus || litUser(t, m) != "guest-12" {
		t.Fatalf("after Enter the keyboard is in the menu column: %v, and %q is lit", m.navFocus, litUser(t, m))
	}
	if press(m, "down"); m.sec != secUsers || litUser(t, m) != "guest-13" {
		t.Errorf("down goes to section %d, and %q is lit", m.sec, litUser(t, m))
	}

	m = menu(80, 24)
	press(m, "down", "/")
	m.Update(tea.WindowSizeMsg{Width: 40, Height: 22})
	write(m, "guest-3")
	shows(t, m, "Users", "/ guest-3", "guest-30")
}

// A text that is longer than its field shows the part around the cursor, also when
// the window gets small while the cursor is not at its end.
func TestLongTextInASmallWindow(t *testing.T) {
	menu := wideMenus(t)
	text := "abcdefghijklmnopqrstuvwxyz0123456789ABCD"
	given := field("username", text) // a form can open with one, as the one for a new login
	if shown := ansi.Strip(given.View()); lipgloss.Width(shown) > given.Width+3 || !strings.Contains(shown, "D") {
		t.Errorf("a field of %d columns shows %q", given.Width, shown)
	}
	for _, keys := range [][]string{{":"}, {"2", "/"}, {"2", "n"}} { // the commands, the search and a form
		for _, move := range []tea.KeyType{tea.KeyLeft, tea.KeyHome, tea.KeyEnd} {
			m := menu(120, 30)
			press(m, keys...)
			write(m, text)
			m.Update(tea.KeyMsg{Type: move})
			m.Update(tea.WindowSizeMsg{Width: 33, Height: 20})
			at := map[tea.KeyType]string{tea.KeyLeft: "D", tea.KeyHome: "a", tea.KeyEnd: "D"}[move]
			found := ""
			for _, row := range screenOf(t, m) { // it ends the test when a row is too wide
				if part := regexp.MustCompile(`[a-zA-Z0-9]{12,}`).FindString(row); strings.Contains(text, part) && part != "" {
					found = part
				}
			}
			if !strings.Contains(found, at) {
				t.Errorf("%q, key %v: the field shows %q, without the cursor at %q", keys, move, found, at)
			}
		}
	}
}

// Beside the menu column too a long text scrolls in its field with the cursor.
func TestLongSearchBesideTheMenu(t *testing.T) {
	menu := wideMenus(t)
	text := "abcdefghijklmnopqrstuvwxyz0123456789ABCD" // no name has more letters
	field := func(m *model, prompt string) string {
		for _, row := range screenOf(t, m) {
			if part := regexp.MustCompile(regexp.QuoteMeta(prompt) + ` ([a-zA-Z0-9]+)…?`).FindStringSubmatch(row); part != nil {
				return part[1]
			}
		}
		t.Fatalf("no field on the screen:\n%s", strings.Join(screenOf(t, m), "\n"))
		return ""
	}
	for _, w := range []int{64, 66, 70, 80, 120} {
		m := menu(w, 24)
		press(m, "2", "/")
		write(m, text)
		for _, step := range []struct {
			key, text string
			start     bool
		}{{"", text, false}, {"back", text[:39], false}, {"x", text[:39] + "x", false}, {"home", text[:39] + "x", true}, {"end", text[:39] + "x", false}} {
			if step.key != "" {
				press(m, step.key)
			}
			shown := field(m, "/")
			if m.filter.Value() != step.text || len(shown) < min(len(step.text), w-30) || step.start && !strings.HasPrefix(step.text, shown) || !step.start && !strings.HasSuffix(step.text, shown) {
				t.Errorf("%d columns, %q: the field shows %q of %q", w, step.key, shown, step.text)
			}
		}
		m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		m.Update(tea.WindowSizeMsg{Width: 64, Height: 18})
		if shown := field(m, "/"); !strings.HasSuffix(text[:39]+"x", shown) {
			t.Errorf("in a window that got small the field shows %q", shown)
		}
	}
	m := menu(64, 18) // the commands: their box does not grow with the text either
	press(m, ":")
	write(m, "zz")
	high := lipgloss.Height(m.viewPalette())
	write(m, text+text)
	if shown := field(m, ">"); !strings.HasSuffix(text, shown[len(shown)-30:]) || lipgloss.Height(m.viewPalette()) != high {
		t.Errorf("the box of the commands has %d rows, not %d, and its field shows %q", lipgloss.Height(m.viewPalette()), high, shown)
	}
}

// Whoever was lit among the matches is lit in the whole list when the search ends.
func TestChoiceStaysWhenTheSearchEnds(t *testing.T) {
	m := wideMenus(t)(80, 24)
	inOrder(m)
	press(m, "2", "/")
	write(m, "guest")
	swipe(m, true, 9)
	name := litUser(t, m)
	if m.Update(tea.KeyMsg{Type: tea.KeyEsc}); name == "" || litUser(t, m) != name || len(m.visibleUsers()) != 54 {
		t.Errorf("%q was lit among the matches, and in the list of %d it is %q", name, len(m.visibleUsers()), litUser(t, m))
	}
}
