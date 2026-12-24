package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"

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

// A panel can have thousands of users. Putting them in order and measuring their
// names is done once for a reading, not for every key, turn of the wheel or tick
// of the spinner: with a hundred times the users a message takes no more memory.
func TestUsersAreSortedOnceForAReading(t *testing.T) {
	m := wideMenus(t)(80, 24)
	press(m, "2")
	few, many := map[string]float64{}, map[string]float64{}
	for _, c := range []struct {
		users int
		takes map[string]float64
	}{{54, few}, {5400, many}} {
		thousands(m, c.users)
		press(m, "home")
		for what, do := range map[string]func(){
			"a tick of the spinner": func() { m.Update(spinner.TickMsg{}) },
			"a line of the log":     func() { m.Update(logMsg("2026-12-15T10:00:11+0330 host dunvex[812]: one more")) },
			"down":                  func() { press(m, "down") },
			"up":                    func() { press(m, "up") },
			"page down":             func() { m.Update(tea.KeyMsg{Type: tea.KeyPgDown}) },
			"a turn of the wheel":   func() { swipe(m, true, 1) },
		} {
			c.takes[what] = testing.AllocsPerRun(3, func() { do(); m.View() })
		}
	}
	for what := range few {
		if many[what] > few[what]+500 {
			t.Errorf("%s: %.0f allocations with 54 users and %.0f with 5400", what, few[what], many[what])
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
