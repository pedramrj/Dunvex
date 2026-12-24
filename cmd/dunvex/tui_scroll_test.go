package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/pedramrj/dunvex/internal/store"
)

// The menu's panes in a window that is lower than what they have to say: every
// row comes into view, and the frame says how many are out of sight.

// lowWindows are the sizes that SSH clients open with, and smaller ones.
var lowWindows = [][2]int{{64, 18}, {64, 24}, {80, 24}, {100, 30}, {120, 30}, {160, 30}}

var aboveView, belowView = regexp.MustCompile(`pgup (\d+) above`), regexp.MustCompile(`pgdn (\d+) below`)

// outOfSight reads from the lower edge of a frame how many rows are above and
// below those in view.
func outOfSight(edge string) (above, below int) {
	number := func(found []string) (n int) {
		if found != nil {
			n, _ = strconv.Atoi(found[1])
		}
		return n
	}
	return number(aboveView.FindStringSubmatch(edge)), number(belowView.FindStringSubmatch(edge))
}

// paneEdge is the lower edge of the panes.
func paneEdge(t *testing.T, m *model) string { return screenOf(t, m)[m.h-2] }

// wholePage are all rows of the page beside the menu column, from its top to its end.
func wholePage(t *testing.T, m *model) []string {
	t.Helper()
	press(m, "home")
	rows := content(t, m)
	for above, below := outOfSight(paneEdge(t, m)); below > 0; {
		was := above
		press(m, "pgdown")
		if above, below = outOfSight(paneEdge(t, m)); above <= was {
			t.Fatalf("%dx%d, %s: pgdown leaves the page where it is", m.w, m.h, sections[m.sec].name)
		}
		view := content(t, m)
		rows = append(rows, view[len(view)-(above-was):]...)
	}
	return rows
}

// Every row of a page comes into view, one at a time or a page at a time, and
// goes again. A page that goes on says how far, and at its end nothing moves.
func TestLongPagesScroll(t *testing.T) {
	once(t)
	menu := wideMenus(t)
	events, charts := "office-1 used 4 devices at once (limit 3) and is paused for 10 minutes", "every chart and drill-down is on the web panel · Analytics"
	for _, page := range [][2]string{ // and what it ends with
		{"Dashboard", events}, {"Dashboard, no names", events}, {"Analytics", charts}, {"Analytics, no names", charts},
		{"Protocols, no names", "add or change protocols in the web panel · Protocols"}, {"Network", "down up"},
	} {
		for _, size := range lowWindows {
			// the chart of the last day moves on at the full hour: no page is compared across it
			if left := time.Until(time.Now().Truncate(time.Hour).Add(time.Hour)); left < 10*time.Second {
				time.Sleep(left)
			}
			m := menu(size[0], size[1])
			inUse(m)
			m.snap.events = []store.Event{{At: time.Now().Unix(), Kind: "auth", Message: "pedram signed in"}, {At: time.Now().Unix(), Kind: "limit", Message: events}}
			wideStates("")[page[0]](m)
			room := len(content(t, m))
			rows := wholePage(t, m)
			if !says(rows[max(0, len(rows)-room):], page[1]) {
				t.Errorf("%v, %s: its end %q does not come into view", size, page[0], page[1])
				continue
			}
			most := len(rows) - room
			at := func(top int, keys ...string) {
				t.Helper()
				press(m, keys...)
				if got := content(t, m); !slices.Equal(got, rows[top:top+room]) {
					t.Fatalf("%v, %s: after %v the page is not at row %d of %d, it shows\n%s", size, page[0], keys, top, len(rows), strings.Join(got, "\n"))
				}
				if above, below := outOfSight(paneEdge(t, m)); above != top || below != most-top {
					t.Fatalf("%v, %s: after %v the frame says %d above and %d below, not %d and %d", size, page[0], keys, above, below, top, most-top)
				}
			}
			at(0, "home")
			if size[1] <= 24 {
				for top := 1; top <= most; top++ {
					at(top, "down")
				}
				at(most, "j")
				for top := most - 1; top >= 0; top-- {
					at(top, "up")
				}
				at(0, "k")
			}
			for top := 0; top < most; { // the last row in view is the first one of the next page
				top = min(top+room-1, most)
				at(top, "pgdown")
			}
			at(most, "pgdown")
			for top := most; top > 0; {
				top = max(0, top-room+1)
				at(top, "pgup")
			}
			at(0, "pgup")
			at(most, "end")
			at(0, "home")
			at(most, "G")
		}
	}
}

// The frame of a page that goes on: the heavier part of its edge moves from the
// top to the end with it, and nothing else about the frame changes. A page that
// fits has the plain frame.
func TestFrameOfALongPage(t *testing.T) {
	menu := wideMenus(t)
	for _, size := range append(lowWindows, [2]int{120, 60}, [2]int{160, 60}) {
		for i, s := range sections {
			m := menu(size[0], size[1])
			inUse(m)
			m.open(section(i))
			plain := strings.NewReplacer("┃", "│", "─", "")
			for _, key := range []string{"home", "down", "pgdown", "end", "up"} { // next to both ends too
				press(m, key)
				screen := screenOf(t, m)
				above, below := outOfSight(screen[m.h-2])
				edge := []int{} // the rows with the heavier part
				for y, row := range screen[headRows : m.h-1] {
					if lipgloss.Width(row) != m.w {
						t.Fatalf("%v, %s: a row of the panes is %d columns wide: %q", size, s.name, lipgloss.Width(row), row)
					}
					if n := strings.Count(row, "┃"); n > 1 || n == 1 && (y == 0 || y > m.h-headRows-3) {
						t.Fatalf("%v, %s: the mark is out of place: %q", size, s.name, row)
					} else if n == 1 {
						edge = append(edge, y-1)
					}
				}
				last := m.h - headRows - 4 // the last row in the frame
				switch {
				case above+below == 0:
					if words := strings.Trim(plain.Replace(screen[m.h-2]), "└┘"); len(edge) > 0 || strings.Contains(words, "pg") {
						t.Errorf("%v, %s fits, but its frame has the mark at %v and says %q", size, s.name, edge, words)
					}
					continue
				case len(edge) == 0 || edge[len(edge)-1]-edge[0] != len(edge)-1 || len(edge) > last:
					t.Errorf("%v, %s, %s: %d above and %d below, but the mark is at %v", size, s.name, key, above, below, edge)
					continue
				}
				if (above == 0) != (edge[0] == 0) || (below == 0) != (edge[len(edge)-1] == last) {
					t.Errorf("%v, %s, %s: %d above and %d below, the mark reaches from %d to %d of %d", size, s.name, key, above, below, edge[0], edge[len(edge)-1], last)
				}
			}
		}
	}
}

// From the menu column a page goes on with pgdown and the wheel, while the arrow
// keys still go through the sections. Each section starts at its top.
func TestPagesFromTheMenuColumn(t *testing.T) {
	menu := wideMenus(t)
	m := menu(80, 24)
	top := func(what string, s section) {
		t.Helper()
		above, below := outOfSight(paneEdge(t, m))
		if m.sec != s || above != 0 || below == 0 {
			t.Errorf("%s: %s shows, %d rows above and %d below", what, sections[m.sec].name, above, below)
		}
	}
	scrolled := func(what string) {
		t.Helper()
		if above, _ := outOfSight(paneEdge(t, m)); above == 0 || !m.navFocus {
			t.Errorf("%s: %d rows above, the keyboard is in the menu: %v", what, above, m.navFocus)
		}
	}
	top("at the start", secDash)
	press(m, "pgdown")
	scrolled("pgdown")
	press(m, "down")
	press(m, "up")
	top("another section and back", secDash)
	press(m, "end")
	scrolled("end")
	press(m, "3")
	top("the key 3", secAnalytics)
	press(m, "tab", "end", "1")
	top("the key 1", secDash)
	press(m, "tab")
	swipe(m, true, 1)
	scrolled("the wheel")
	m.Update(tea.MouseMsg{X: 4, Y: headRows + 2 + int(secAnalytics), Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	top("a click", secAnalytics)
	press(m, "pgdown")
	scrolled("pgdown")
	press(m, ":")
	write(m, "dash")
	press(m, "enter")
	top("a command", secDash)

	// what nobody sees does not change from there: a list that fits has a choice
	// that shows only when the keyboard is in it
	m.sec, m.navSel, m.navFocus = secService, int(secService), true
	press(m, "end", "pgdown")
	swipe(m, true, 3)
	if m.itemSel != 0 {
		t.Errorf("from the menu column %q was chosen", serviceActions[m.itemSel].name)
	}
}

// The wheel moves a page by three rows, and a list or the log by one thing. At
// an end it stops.
func TestWheelInThePanes(t *testing.T) {
	menu := wideMenus(t)
	above := func(m *model) int { n, _ := outOfSight(paneEdge(t, m)); return n }
	m := menu(80, 24)
	press(m, "1")
	for _, turn := range []struct {
		down bool
		n    int
		want int
	}{{true, 1, 3}, {true, 2, 9}, {false, 1, 6}, {false, 9, 0}} {
		if swipe(m, turn.down, turn.n); above(m) != turn.want {
			t.Errorf("%d turns of the wheel (down: %v): %d rows above, not %d", turn.n, turn.down, above(m), turn.want)
		}
	}
	press(m, "end")
	last := above(m)
	if swipe(m, true, 3); above(m) != last {
		t.Errorf("past the end: %d rows above, not %d", above(m), last)
	}
	press(m, "8")
	if swipe(m, true, 40); m.itemSel != len(serviceActions)-1 {
		t.Errorf("Service: the wheel goes round, to %d", m.itemSel)
	}
	if swipe(m, false, 1); m.itemSel != len(serviceActions)-2 {
		t.Errorf("Service: the wheel chooses %d", m.itemSel)
	}
	for i := range 90 {
		m.logs = append(m.logs, fmt.Sprintf("2026-12-15T10:00:11+0330 host dunvex[812]: line %d", i))
	}
	press(m, "6")
	if swipe(m, false, 2); m.logOff != 2 {
		t.Errorf("the wheel moves the log by %d lines, not 2", m.logOff)
	}
	if press(m, "home"); !strings.Contains(strings.Join(content(t, m), "\n"), "line 0") {
		t.Errorf("home does not show the first line of the log:\n%s", strings.Join(content(t, m), "\n"))
	}
	press(m, "end")
	shows(t, m, "following", "line 89")
	press(m, "tab", "pgup") // from the menu column too
	shows(t, m, "paused")
}

// Beside the menu column too the lines that are being read stay where they are
// when new ones come. A log that is followed goes on.
func TestPausedLogStaysInPlace(t *testing.T) {
	menu := wideMenus(t)
	line := regexp.MustCompile(`line \d+$`)
	for _, size := range [][2]int{{64, 18}, {80, 24}, {120, 36}} {
		m := menu(size[0], size[1])
		add := func(from, to int) {
			for i := from; i < to; i++ {
				m.Update(logMsg(fmt.Sprintf("2026-12-15T10:00:11+0330 host dunvex[812]: line %d", i)))
			}
		}
		lines := func() (found []string) {
			for _, row := range content(t, m) {
				if l := line.FindString(strings.TrimSpace(row)); l != "" {
					found = append(found, l)
				}
			}
			return found
		}
		add(0, 90)
		press(m, "6")
		for _, pause := range []func(){func() { press(m, "pgup") }, func() { swipe(m, false, 3) }, func() { press(m, "home") }} {
			press(m, "end")
			add(len(m.logs), len(m.logs)+1)
			if got := lines(); len(got) < 5 || got[len(got)-1] != fmt.Sprintf("line %d", len(m.logs)-1) {
				t.Fatalf("%v: the log does not follow: %q", size, got)
			}
			pause()
			reading, up := lines(), m.logOff
			add(len(m.logs), len(m.logs)+7)
			if got := lines(); !slices.Equal(got, reading) {
				t.Errorf("%v: %q was being read, and after seven new lines it is %q", size, reading, got)
			}
			shows(t, m, fmt.Sprintf("paused · %d", up+7))
		}
		// the oldest lines go when there are too many, also those that are being read
		add(len(m.logs), 2000)
		press(m, "home")
		add(2000, 2003)
		if got := lines(); len(got) < 5 || got[0] != "line 3" {
			t.Errorf("%v: the log begins with %q", size, got)
		}
	}
}

// usersInView are the names on the page of the users, and the one that is chosen.
func usersInView(t *testing.T, m *model) (names []string, chosen string) {
	t.Helper()
	for _, row := range content(t, m) {
		if !strings.Contains(row, "●") {
			continue
		}
		name := strings.Fields(strings.ReplaceAll(row, "›", " "))[0]
		if names = append(names, name); strings.Contains(row, "›●") {
			chosen = name
		}
	}
	return names, chosen
}

// The users go by pages too. The one that is chosen is always in view, and the
// list only moves when it has to.
func TestUsersByPages(t *testing.T) {
	menu := wideMenus(t)
	for _, size := range lowWindows {
		m := menu(size[0], size[1])
		all := []string{}
		for _, u := range m.visibleUsers() {
			all = append(all, u.Name)
		}
		press(m, "2")
		first, _ := usersInView(t, m)
		room := len(first)
		at := func(top, chosen int, keys ...string) {
			t.Helper()
			press(m, keys...)
			names, name := usersInView(t, m)
			if !slices.Equal(names, all[top:top+room]) || name != all[chosen] {
				t.Fatalf("%v: after %v from %s to %s are in view and %q is chosen, not from %s to %s and %s", size, keys, names[0], names[len(names)-1], name, all[top], all[top+room-1], all[chosen])
			}
			if above, below := outOfSight(paneEdge(t, m)); above != top || below != len(all)-room-top {
				t.Fatalf("%v: after %v the frame says %d above and %d below, not %d and %d", size, keys, above, below, top, len(all)-room-top)
			}
		}
		at(0, 0)
		for i := 1; i < len(all); i++ {
			at(max(0, i-room+1), i, "down")
		}
		at(len(all)-room, len(all)-2, "up")
		at(0, 0, "home")
		at(room-1, room-1, "pgdown")
		at(room-2, room-2, "up")
		at(0, 0, "pgup")
		at(len(all)-room, len(all)-1, "end")
		at(len(all)-room, len(all)-1, "pgdown")
		press(m, "home", "tab", "pgdown") // from the menu column the list goes on as well
		if names, name := usersInView(t, m); !slices.Equal(names, all[room-1:2*room-1]) || name != "" {
			t.Errorf("%v: from the menu column pgdown shows %v and %q as chosen", size, names, name)
		}
		press(m, "tab", "/") // a search starts at its top
		write(m, "guest")
		if names, name := usersInView(t, m); names[0] != name || !strings.HasPrefix(name, "guest-") {
			t.Errorf("%v: a search shows %v and %q as chosen", size, names, name)
		}
	}
}

// However many backups there are, the one that is chosen is in view.
func TestLongListOfBackups(t *testing.T) {
	menu := wideMenus(t)
	chosen := regexp.MustCompile(`(?:· |\[n\])›(?:/root/)?(\S+)`)
	for _, size := range lowWindows {
		m := menu(size[0], size[1])
		m.snap.backups = nil
		names := []string{"Back"} // up now
		for i := range 60 {
			names = append(names, fmt.Sprintf("dunvex-backup-202612%02d-1032%02d.dump", 28-i/3, i))
			m.snap.backups = append(m.snap.backups, backupFile{"/root/" + names[i+1], 1 << 20, time.Now()})
		}
		press(m, "7")
		at := func(i int, keys ...string) (above, below int) {
			t.Helper()
			press(m, keys...)
			found := chosen.FindStringSubmatch(strings.Join(content(t, m), "\n"))
			if found == nil || found[1] != names[i] {
				t.Fatalf("%v: after %v %q is chosen, not %q:\n%s", size, keys, found, names[i], strings.Join(content(t, m), "\n"))
			}
			return outOfSight(paneEdge(t, m))
		}
		if above, below := at(0); above != 0 || below == 0 {
			t.Fatalf("%v: at the start %d rows above and %d below", size, above, below)
		}
		for i := 1; i < len(names); i++ {
			at(i, "down")
		}
		if above, below := at(len(names) - 1); above == 0 || below != 0 || !says(content(t, m), "restore a backup in the web panel: Settings › Backup") {
			t.Errorf("%v: the last one is chosen, but %d rows are above, %d below:\n%s", size, above, below, strings.Join(content(t, m), "\n"))
		}
		if above, _ := at(0, "down"); above != 0 { // the list goes round
			t.Errorf("%v: %d rows are above the first one", size, above)
		}
		at(len(names)-1, "up")
		if above, _ := at(0, "home"); above != 0 {
			t.Errorf("%v: %d rows are above the first one", size, above)
		}
		room := len(content(t, m))
		at(room-1, "pgdown")
		at(2*room-2, "pgdown")
		at(room-1, "pgup")
		at(len(names)-1, "end")
		swipe(m, true, 2)
		at(len(names) - 1) // the wheel does not go round
	}
}

// When backups are gone in another reading, the last one that is left is lit, and
// the keys go on from there.
func TestFewerBackups(t *testing.T) {
	menu := wideMenus(t)
	fewer := func() *model {
		m := menu(80, 24)
		m.snap.backups = nil
		for i := range 60 {
			m.snap.backups = append(m.snap.backups, backupFile{fmt.Sprintf("/root/dunvex-backup-202612%02d-1032%02d.dump", 28-i/3, i), 1 << 20, time.Now()})
		}
		press(m, "7", "end")
		s := m.snap
		s.backups = s.backups[:30]
		m.Update(snapMsg(s))
		return m
	}
	lit := func(m *model) string {
		found := regexp.MustCompile(`· ›(\S+)`).FindStringSubmatch(strings.Join(content(t, m), "\n"))
		if found == nil {
			return ""
		}
		return found[1]
	}
	name := func(m *model, i int) string { return strings.TrimPrefix(m.snap.backups[i].path, "/root/") }
	m := fewer()
	if got := lit(m); got != name(m, 29) {
		t.Errorf("%q is lit, not the last one, %s", got, name(m, 29))
	}
	if press(m, "up"); lit(m) != name(m, 28) {
		t.Errorf("up goes to %q, not to %s", lit(m), name(m, 28))
	}
	m = fewer()
	above, _ := outOfSight(paneEdge(t, m))
	press(m, "pgup")
	if now, _ := outOfSight(paneEdge(t, m)); now >= above || lit(m) != name(m, 13) {
		t.Errorf("page up goes from row %d to row %d, and %q is lit, not %s", above, now, lit(m), name(m, 13))
	}
}

// boxRows are the rows of the box on the screen, frame and all.
func boxRows(t *testing.T, m *model) []string {
	t.Helper()
	box := strings.Split(ansi.Strip(m.viewModal()), "\n")
	screen := screenOf(t, m)
	at := slices.IndexFunc(screen, func(row string) bool { return strings.Contains(row, box[0]) })
	for i, row := range box {
		if at < 1 || at+i >= len(screen) || !strings.Contains(screen[at+i], row) {
			t.Fatalf("%dx%d: row %d of the box, %q, is not on the screen:\n%s", m.w, m.h, i, row, strings.Join(screen, "\n"))
		}
	}
	return box
}

// textsOf are the texts of a box, without its frame and its empty rows.
func textsOf(rows []string) (texts []string) {
	for _, row := range rows[1 : len(rows)-1] {
		if text := strings.Trim(row, " │┃"); text != "" {
			texts = append(texts, text)
		}
	}
	return texts
}

// A box is on the screen from edge to edge in every window. One that is too high
// gives up its empty rows, and only a text that is still too long scrolls.
func TestBoxesInALowWindow(t *testing.T) {
	once(t)
	menu := wideMenus(t)
	defer func(hook string) { loginMenuScript = hook }(loginMenuScript)
	hook := filepath.Join(t.TempDir(), "dunvex.sh")
	if err := os.WriteFile(hook, []byte("# Dunvex"), 0o600); err != nil {
		t.Fatal(err)
	}
	seen := 0
	for name, open := range wideStates(hook) {
		for _, w := range []int{64, 72, 80, 100, 160} {
			loginMenuScript = hook
			high := menu(w, 39) // here all of them fit
			open(high)
			if high.modal == nil || high.modal.link != "" { // that one changes with the window: tui_qr_test.go
				continue
			}
			seen++
			want := textsOf(boxRows(t, high))
			for h := panesH; h < 39; h++ {
				m := menu(w, h)
				open(m)
				box := boxRows(t, m)
				got := textsOf(box)
				if above, below := outOfSight(box[len(box)-1]); above+below > 0 {
					if m.modal.kind != "help" {
						t.Fatalf("%dx%d: the box of %s does not fit", w, h, name)
					}
					if len(box) != h-1 || strings.Contains(strings.Join(got, "\n"), "press any key") {
						t.Errorf("%dx%d: a box that scrolls has %d rows and says %q", w, h, len(box), got[len(got)-1])
					}
					title, last := got[0], got[len(got)-1]
					all := got[:len(got)-1]
					for ; below > 0; below-- {
						press(m, "down")
						now := boxRows(t, m)
						next := textsOf(now)
						if next[0] != title || next[len(next)-1] != last {
							t.Fatalf("%dx%d: the first and the last row move: %q, %q", w, h, next[0], next[len(next)-1])
						}
						if _, rest := outOfSight(now[len(now)-1]); rest != below-1 {
							t.Fatalf("%dx%d: %d rows below, and a row further %d", w, h, below, rest)
						}
						all = append(all, next[len(next)-2])
					}
					got = append(all, want[len(want)-1])
				}
				if !slices.Equal(got, want) {
					t.Fatalf("%dx%d: the box of %s says\n%s\nnot\n%s", w, h, name, strings.Join(got, "\n"), strings.Join(want, "\n"))
				}
			}
		}
	}
	if seen < 40 {
		t.Errorf("only %d boxes were looked at", seen)
	}
}

// The keys are all in view in the window that a terminal opens with. In a
// smaller one they scroll, and every key that does not scroll closes them.
func TestKeysInALowWindow(t *testing.T) {
	menu := wideMenus(t)
	for _, size := range [][2]int{{80, 24}, {120, 30}} {
		m := menu(size[0], size[1])
		press(m, "?")
		shows(t, m, "Keys", "pgup", "A N Y W H E R E", "admin login · back up · SSH menu · uninstall", "press any key to close")
		if press(m, "down"); m.modal != nil {
			t.Errorf("%v: a key does not close the box that has nothing out of sight", size)
		}
	}
	m := menu(64, 18)
	press(m, "?")
	above := func() int {
		if m.modal == nil {
			t.Fatal("the box is closed")
		}
		box := boxRows(t, m)
		n, _ := outOfSight(box[len(box)-1])
		return n
	}
	press(m, "end")
	last := above()
	for _, step := range []struct {
		key  string
		want int
	}{{"home", 0}, {"up", 0}, {"down", 1}, {"j", 2}, {"k", 1}, {"up", 0}, {"pgdown", min(last, 12)}, {"end", last}, {"down", last}, {"pgdown", last}, {"up", last - 1}, {"pgup", max(0, last-13)}, {"G", last}, {"home", 0}} {
		if press(m, step.key); above() != step.want {
			t.Errorf("after %s %d rows are above, not %d", step.key, above(), step.want)
		}
	}
	shows(t, m, "any other key closes")
	before := m.top
	if swipe(m, true, 1); above() != 3 || m.top != before {
		t.Errorf("a turn of the wheel moves the box by %d rows, not 3, and the page behind it from row %d to %d", above(), before, m.top)
	}
	if swipe(m, false, 9); above() != 0 {
		t.Errorf("the wheel leaves %d rows above", above())
	}
	for _, key := range []string{"esc", "enter", "q", "x"} {
		press(m, "down", key)
		if m.modal != nil {
			t.Errorf("%s does not close the keys", key)
		}
		if press(m, "?"); above() != 0 {
			t.Errorf("the keys open at row %d", above())
		}
	}
	// a larger window has room for all of them
	press(m, "end")
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	shows(t, m, "ctrl+p", "press any key to close")
	if above() != 0 {
		t.Errorf("%d rows are still above", above())
	}
}

// The box with the keys has every letter of the Service section, no other, and for
// each of them its name. The one letter of Backups stands with ctrl+b.
func TestKeysNameEveryAction(t *testing.T) {
	m := wideMenus(t)(100, 40)
	press(m, "?")
	rows := textsOf(boxRows(t, m))
	i, end := slices.Index(rows, "S E R V I C E   ( 8 )"), len(rows)-1
	if i < 0 || rows[end] != "press any key to close" {
		t.Fatalf("no keys of the Service section in %q", rows)
	}
	letters, names := []string{}, []string{}
	for _, row := range rows[i+1 : end] {
		if part := regexp.MustCompile(` {2,}`).Split(row, 2); len(part) == 2 { // or it goes on with the names of the row before
			letters, row = append(letters, strings.Fields(part[0])...), part[1]
		}
		names = append(names, strings.Split(row, " · ")...)
	}
	if len(letters) != len(serviceActions) || len(names) != len(letters) {
		t.Fatalf("the box has the letters %q and the names %q for %d actions", letters, names, len(serviceActions))
	}
	for _, a := range serviceActions {
		k := slices.Index(letters, a.key)
		if k < 0 {
			t.Errorf("%s, %s, is not in the box", a.key, a.name)
		} else if word, _, _ := strings.Cut(names[k], " "); !strings.Contains(strings.ToLower(a.name), strings.ToLower(word)) {
			t.Errorf("%s is %q in the box, and it does %q", a.key, names[k], a.name)
		}
	}
	for _, size := range [][2]int{{100, 40}, {80, 24}, {64, 40}} {
		m = wideMenus(t)(size[0], size[1])
		press(m, "?")
		shows(t, m, "back up the database · n in Backups")
	}
	if press(m, "esc", "7", "n"); m.modal == nil || m.modal.title != "Backing up the database" {
		t.Errorf("n in Backups opens %+v", m.modal)
	}
}

// Not even a link that is longer than its box is cut: it scrolls to its end.
func TestLinkHigherThanTheWindow(t *testing.T) {
	m := wideMenus(t)(64, 18)
	m.st.SetSetting("sub_base_url", "https://"+strings.Repeat("a-long-name.", 60)+"example.com:8443")
	defer m.st.SetSetting("sub_base_url", "")
	press(m, "2", "enter", "l")
	if m.modal == nil || m.modal.kind != "show" {
		t.Fatal("no link")
	}
	ends := func() bool {
		return strings.Contains(strings.Join(textsOf(boxRows(t, m)), ""), "example.com:8443/sub/")
	}
	if ends() {
		t.Fatal("the end of the link is in view: it is not long enough")
	}
	if press(m, "end"); m.modal == nil || !ends() {
		t.Error("the end of the link never comes into view")
	}
}

// A page stays full when the window grows or it gets shorter, and a menu whose
// size is not known yet takes keys.
func TestPagesThatChange(t *testing.T) {
	menu := wideMenus(t)
	m := menu(64, 18)
	press(m, "1", "end")
	for _, size := range [][2]int{{80, 24}, {120, 36}, {64, 24}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		above, below := outOfSight(paneEdge(t, m))
		if rows := content(t, m); above == 0 || below == 0 && strings.TrimSpace(rows[len(rows)-1]) == "" {
			t.Errorf("%v: %d above, %d below, the page ends with %q", size, above, below, rows[len(rows)-1])
		}
	}
	m = menu(80, 24)
	m.snap.inbounds = unnamed()
	press(m, "4", "end")
	if above, _ := outOfSight(paneEdge(t, m)); above == 0 {
		t.Fatal("the protocols do not scroll")
	}
	fewer := m.snap
	fewer.inbounds = fewer.inbounds[:5]
	m.Update(snapMsg(fewer))
	if above, below := outOfSight(paneEdge(t, m)); above+below != 0 || strings.TrimSpace(content(t, m)[1]) == "" {
		t.Errorf("five protocols: %d rows above, %d below:\n%s", above, below, strings.Join(content(t, m), "\n"))
	}
	press(m, "end", "down", "home")

	early := newModel(m.home, m.st) // keys typed ahead come before the size of the window
	press(early, "pgdown", "down", "2", "pgdown", "down", "end", "7", "end", "down", "?", "down", "end", "x", "1", "tab", "end")
	swipe(early, true, 2)
	early.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	shows(t, early, "┌─ menu ─")
}

// The menu column has no more room than the pages. In a low window it leaves out
// the first of its keys, as the sections show their numbers, and none in part.
func TestMenuColumnNamesItsKeys(t *testing.T) {
	menu := wideMenus(t)
	keys := []string{"1-0 sections", "↑↓ move", "enter open", "tab switch pane", "^p commands", "? keys q quit"}
	for _, w := range []int{64, 80, 100, 160} {
		for h := panesH; h <= 40; h++ {
			m := menu(w, h)
			screen := screenOf(t, m)
			column := []string{}
			for _, row := range screen[headRows+1 : m.h-2] {
				row, _, _ = strings.Cut(row, "││")
				column = append(column, strings.Join(strings.Fields(strings.Trim(row, "│")), " "))
			}
			for i, s := range sections {
				if !strings.Contains(column[i+1], s.name) {
					t.Fatalf("%dx%d: %q stands in the place of %s", w, h, column[i+1], s.name)
				}
			}
			below := slices.DeleteFunc(column[len(sections)+1:], func(row string) bool { return row == "" })
			want := keys[max(0, len(keys)-max(0, h-headRows-3-len(sections)-2)):]
			if len(below) > 0 && below[0] == "K E Y S" {
				below = below[1:]
			} else if h >= 27 {
				t.Errorf("%dx%d: the keys have no label: %q", w, h, below)
			}
			if !slices.Equal(below, want) {
				t.Errorf("%dx%d: the column names %q, not %q", w, h, below, want)
			}
		}
	}
}

// The menu and the page stand side by side from 64 columns, and "this server"
// beside them from 156, as DESIGN.md says.
func TestPanesSideBySide(t *testing.T) {
	menu := wideMenus(t)
	for w, want := range map[int]int{64: 2, 120: 2, 155: 2, 156: 3, 200: 3} {
		frames := screenOf(t, menu(w, 40))[headRows]
		if n := strings.Count(frames, "┌"); n != want || strings.Contains(frames, "this server") != (want == 3) {
			t.Errorf("%d columns: %d panes, not %d: %q", w, n, want, frames)
		}
	}
}

// The facts about this server come before its emblem.
func TestServerPaneInALowWindow(t *testing.T) {
	menu := wideMenus(t)
	emblem := strings.TrimSpace(ansi.Strip(emblemSmall[len(emblemSmall)/2]))
	for _, h := range []int{24, 27, 30, 36, 45} {
		m := menu(160, h)
		inUse(m)
		screen := strings.Join(screenOf(t, m), "\n")
		for _, fact := range []string{"powered by Pedram", "S E R V I C E", "K E R N E L", "B O O T E D", "P A N E L", "http://203.0.113.140:20530/", "C P U   ·   L A S T"} {
			if !strings.Contains(screen, fact) {
				t.Errorf("160x%d: the server's pane does not show %q", h, fact)
			}
		}
		if h == 45 && !strings.Contains(screen, emblem) {
			t.Error("the emblem is gone from a high window")
		}
	}
}

// The panel's address is there whole or not at all, as somebody may copy it, and
// no label stands there without what it names.
func TestServerPaneShowsNothingInPart(t *testing.T) {
	menu := wideMenus(t)
	for _, panel := range []string{"http://203.0.113.140:20530/", "http://203.0.113.140:20530/x7k2p9q4w1ab/", "https://panel.a-long-name.example.com:20530/x7k2p9q4w1ab/and-more/"} {
		for h := panesH; h <= 45; h++ {
			m := menu(160, h)
			inUse(m)
			m.panel = panel
			rows := []string{}
			for _, row := range screenOf(t, m)[headRows+1 : m.h-2] {
				row = strings.ReplaceAll(row, "┃", "│")
				rows = append(rows, strings.TrimSpace(strings.Trim(row[strings.LastIndex(row, "││")+len("││"):], "│")))
			}
			below := func(label string) (part []string) { // what stands below a label, or nil without the label
				i := slices.IndexFunc(rows, func(row string) bool { return strings.HasPrefix(row, label) })
				for k := i + 1; i >= 0 && k < len(rows) && rows[k] != "" && !strings.HasPrefix(rows[k], "C P U"); k++ {
					part = append(part, rows[k])
				}
				if i >= 0 && part == nil {
					t.Errorf("160x%d: nothing stands below %q", h, label)
				}
				return part
			}
			address := below("P A N E L")
			if got := strings.Join(address, ""); address != nil && got != panel {
				t.Errorf("160x%d: the address is %q, not %q", h, got, panel)
			}
			chart := below("C P U   ·   L A S T")
			for _, fact := range []string{"powered by Pedram", "S E R V I C E", "S I N G - B O X", "M E M O R Y", "B O O T E D"} {
				if !slices.ContainsFunc(rows, func(row string) bool { return strings.HasPrefix(row, fact) }) {
					t.Errorf("160x%d: %q is not there", h, fact)
				}
			}
			if room := h - 7 - 11; room >= 1+(len(panel)+33)/34 && address == nil || h >= 24 && chart == nil { // the address goes before the chart
				t.Errorf("160x%d: the address is %q and the chart %q", h, address, chart)
			}
		}
	}
}

// The commands show in the same way that there are more of them.
func TestCommandsGoOn(t *testing.T) {
	m := wideMenus(t)(80, 24)
	mark := func() (rows []int) {
		for y, row := range strings.Split(ansi.Strip(m.viewPalette()), "\n") {
			if strings.HasSuffix(row, "┃") {
				rows = append(rows, y)
			}
		}
		return rows
	}
	press(m, ":")
	first := mark()
	press(m, "up") // to the last one
	last := mark()
	if len(first) == 0 || len(last) != len(first) || first[0] != 1 || last[0] <= first[0] {
		t.Errorf("the mark is at %v, and at the end of the list at %v", first, last)
	}
	all := len(m.commands())
	for _, step := range []struct {
		key  string
		want int
	}{{"pgup", all - 12}, {"pgup", max(0, all-23)}, {"pgup", 0}, {"pgdown", 11}, {"pgdown", min(22, all-1)}, {"pgdown", all - 1}} { // twelve are in view
		if press(m, step.key); m.psel != step.want {
			t.Errorf("after %s command %d of %d is chosen, not %d", step.key, m.psel, all, step.want)
		}
	}
	if swipe(m, false, 2); m.psel != all-3 {
		t.Errorf("two turns of the wheel choose command %d of %d", m.psel, all)
	}
	if swipe(m, true, 9); m.psel != all-1 {
		t.Errorf("the wheel goes round, to command %d", m.psel)
	}
	if write(m, "back"); len(mark()) != 0 {
		t.Errorf("one command is left, and the mark is at %v", mark())
	}
	if write(m, "zz"); len(m.filteredCommands()) != 0 {
		t.Fatal("something matches")
	}
	press(m, "pgdown", "pgup")
	if swipe(m, true, 1); m.psel != 0 {
		t.Errorf("nothing matches, and command %d is chosen", m.psel)
	}
}
