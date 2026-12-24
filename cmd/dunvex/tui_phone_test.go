package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/pedramrj/dunvex/internal/store"
)

// The menu on a phone's SSH client: a narrow screen, a keyboard without Esc,
// Tab or arrow keys, and a finger. These tests use nothing else.

// noLetters are the keys that type nothing, as press calls them. A phone keyboard
// has the first two of them.
var noLetters = map[string]tea.KeyType{
	"enter": tea.KeyEnter, "back": tea.KeyBackspace, "esc": tea.KeyEsc, "tab": tea.KeyTab, "shift+tab": tea.KeyShiftTab, "delete": tea.KeyDelete,
	"up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft, "right": tea.KeyRight,
	"home": tea.KeyHome, "end": tea.KeyEnd, "pgup": tea.KeyPgUp, "pgdown": tea.KeyPgDown, "ctrl+p": tea.KeyCtrlP, "ctrl+r": tea.KeyCtrlR,
}

// press presses keys, one after the other: a letter, space, or one of noLetters.
// Who presses them looks at the screen before each.
func press(m *model, keys ...string) (cmd tea.Cmd) {
	for _, k := range keys {
		msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		if key, ok := noLetters[k]; ok {
			msg = tea.KeyMsg{Type: key}
		} else if k == "space" {
			msg = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
		} else if len(msg.Runes) != 1 {
			panic("there is no key " + k)
		}
		looked(m)
		_, cmd = m.Update(msg)
	}
	return cmd
}

// looked is somebody who has seen what is on the screen now.
func looked(m *model) {
	m.keyed, m.keyAt, m.boxAt, m.shown = false, time.Time{}, time.Time{}, m.modal
}

// inOneRead types letters that the terminal hands over together.
func inOneRead(m *model, letters string) tea.Cmd {
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(letters)})
	return cmd
}

// write types a text letter by letter.
func write(m *model, text string) {
	for _, r := range text {
		press(m, string(r))
	}
}

// screenOf is what the screen shows, without colours. On a phone every line has
// to fit it (the first and last line of the large screen may be wider: the
// library cuts them).
func screenOf(t *testing.T, m *model) []string {
	t.Helper()
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	if m.w >= 64 && m.h >= 18 {
		return lines
	}
	if len(lines) != m.h {
		t.Errorf("%d lines on a screen of %d:\n%s", len(lines), m.h, strings.Join(lines, "\n"))
	}
	for i, l := range lines {
		if w := lipgloss.Width(l); w > m.w {
			t.Errorf("line %d is %d columns wide, the screen is %d: %q", i+1, w, m.w, l)
		}
	}
	return lines
}

func shows(t *testing.T, m *model, texts ...string) {
	t.Helper()
	got := strings.Join(screenOf(t, m), "\n")
	for _, s := range texts {
		if !strings.Contains(got, s) {
			t.Errorf("the screen does not show %q:\n%s", s, got)
		}
	}
}

func showsNot(t *testing.T, m *model, texts ...string) {
	t.Helper()
	got := strings.Join(screenOf(t, m), "\n")
	for _, s := range texts {
		if strings.Contains(got, s) {
			t.Errorf("the screen still shows %q:\n%s", s, got)
		}
	}
}

// tap puts a finger on a text of the screen.
func tap(t *testing.T, m *model, text string) tea.Cmd {
	t.Helper()
	read(m)
	lines := screenOf(t, m)
	for y, l := range lines {
		if i := strings.Index(l, text); i >= 0 {
			_, cmd := m.Update(tea.MouseMsg{X: lipgloss.Width(l[:i]) + lipgloss.Width(text)/2, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
			return cmd
		}
	}
	t.Fatalf("no %q on the screen to tap:\n%s", text, strings.Join(lines, "\n"))
	return nil
}

// read is the time a person takes to look at the screen before the next tap.
func read(m *model) {
	now := m.now
	m.now = func() time.Time { return now().Add(time.Second) }
}

// swipe scrolls with a finger: SSH clients send it as the wheel.
func swipe(m *model, down bool, n int) {
	b := tea.MouseButtonWheelUp
	if down {
		b = tea.MouseButtonWheelDown
	}
	for ; n > 0; n-- {
		m.Update(tea.MouseMsg{X: m.w / 2, Y: m.h / 2, Action: tea.MouseActionPress, Button: b})
	}
}

// finish runs what a command does in the background and gives the menu its result.
func finish(t *testing.T, m *model, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		t.Fatal("nothing was started")
	}
	msgs := []tea.Msg{cmd()}
	if b, ok := msgs[0].(tea.BatchMsg); ok {
		msgs = nil
		for _, c := range b {
			msgs = append(msgs, c())
		}
	}
	for _, msg := range msgs {
		if a, ok := msg.(actionMsg); ok {
			m.Update(a)
			return
		}
	}
	t.Fatalf("no action ran: %v", msgs)
}

// phoneMenus gives each part of a test a menu of its own on one panel.
func phoneMenus(t *testing.T) func(w, h int) *model { return menusOf(sampleMenu(t, 2)) }

func menusOf(base *model) func(w, h int) *model {
	return func(w, h int) *model {
		m := newModel(base.home, base.st)
		m.snap, m.panel = base.snap, base.panel
		m.snap.backups = []backupFile{{"/root/dunvex-backup-20261215-103211.dump", 1 << 20, time.Now()}, {"/root/dunvex-backup-20261201-090000.dump", 1 << 19, time.Now().Add(-14 * 24 * time.Hour)}}
		m.cpu, m.ram, m.disk, m.up, m.down, m.cpuH, m.upH, m.downH = base.cpu, base.ram, base.disk, base.up, base.down, base.cpuH, base.upH, base.downH
		m.Update(tea.WindowSizeMsg{Width: w, Height: h})
		return m
	}
}

// Screens of phone SSH clients: upright with the keyboard open and closed, with
// large and small text, and on the side with the keyboard open.
var phoneSizes = [][2]int{{40, 12}, {40, 14}, {40, 22}, {40, 46}, {44, 26}, {50, 20}, {32, 18}, {96, 12}}

// phonePages are all the pages of the menu and the keys that lead there.
var phonePages = []struct {
	name string
	keys []string
}{
	{"home", nil},
	{"dashboard", []string{"1"}},
	{"users", []string{"2"}},
	{"users filter", []string{"2", "/", "s", "a"}},
	{"users filtered", []string{"2", "/", "s", "a", "enter"}},
	{"user", []string{"2", "enter"}},
	{"user link", []string{"2", "enter", "l"}},
	{"user add data", []string{"2", "enter", "d"}},
	{"user delete", []string{"2", "enter", "x"}},
	{"user new", []string{"2", "n"}},
	{"user new, last step", []string{"2", "n", "a", "enter", "enter", "enter"}},
	{"analytics", []string{"3"}},
	{"protocols", []string{"4"}},
	{"servers", []string{"5"}},
	{"logs", []string{"6"}},
	{"backups", []string{"7"}},
	{"service", []string{"8"}},
	{"service port", []string{"8", "p"}},
	{"service login", []string{"8", "a"}},
	{"service uninstall", []string{"8", "x"}},
	{"network", []string{"9"}},
	{"login", []string{"0"}},
	{"keys", []string{"?"}},
	{"commands", []string{":"}},
	{"commands, searched", []string{":", "r", "e", "s"}},
}

// a key many phone keyboards do not have
var deskKeys = regexp.MustCompile(`(?i)\b(esc|tab|ctrl|pgup|pgdn|pgdown)\b|\^p|[↑↓←→]`)

func TestPhonePagesFitTheScreen(t *testing.T) {
	menu := phoneMenus(t)
	for _, size := range append([][2]int{{pageW, pageH}}, phoneSizes...) {
		for _, p := range phonePages {
			t.Run(fmt.Sprintf("%dx%d %s", size[0], size[1], p.name), func(t *testing.T) {
				m := menu(size[0], size[1])
				for i := 0; i < 30; i++ {
					m.Update(logMsg(fmt.Sprintf("2026-12-15T10:%02d:11+0330 host dunvex[812]: warning: the update check of sing-box did not answer in time (try %d)", i, i)))
				}
				press(m, p.keys...)
				got := strings.Join(screenOf(t, m), "\n")
				if strings.Contains(got, "make the terminal") {
					t.Fatalf("the menu refuses the screen:\n%s", got)
				}
				if k := deskKeys.FindString(got); k != "" {
					t.Errorf("the page tells a phone to press %q:\n%s", k, got)
				}
				// a question shows both its answers
				switch p.name {
				case "user new, last step":
					shows(t, m, "Save", "Cancel")
				case "user delete", "service uninstall":
					shows(t, m, "Cancel", "Yes, remove")
				}
				// the page goes on being whole while it scrolls
				for i := 0; i < 6; i++ {
					swipe(m, true, 3)
					screenOf(t, m)
				}
			})
		}
	}
}

func TestPhoneOpensEverySection(t *testing.T) {
	menu := phoneMenus(t)
	letters := map[string]bool{}
	for i, s := range sections {
		// the number
		m := menu(40, 22)
		shows(t, m, s.name)
		press(m, sectionKey(i))
		if top := screenOf(t, m)[0]; !strings.Contains(top, s.name) {
			t.Errorf("%s opens a page called %q, want %s", sectionKey(i), top, s.name)
		}
		// and back with a letter or Backspace, for a keyboard without Esc
		for _, back := range []string{"h", "back"} {
			press(m, sectionKey(i), back)
			shows(t, m, "Dashboard", "Users", "Login & QR")
		}
		// a letter of its name, so the keyboard can stay on its letters
		found := ""
		for _, r := range strings.ToLower(s.name) {
			m := menu(40, 22)
			press(m, string(r))
			if m.modal == nil && strings.Contains(screenOf(t, m)[0], s.name) {
				found = string(r)
				break
			}
		}
		if found == "" || letters[found] || strings.ContainsAny(found, "jkhq") {
			t.Errorf("%s has no letter of its own: %q", s.name, found)
		}
		letters[found] = true
		// and a tap
		m = menu(40, 22)
		tap(t, m, s.name)
		if top := screenOf(t, m)[0]; !strings.Contains(top, s.name) {
			t.Errorf("a tap on %s opens %q", s.name, top)
		}
		tap(t, m, "home")
		shows(t, m, "Dashboard", "Login & QR")
	}
}

// The commands open a section too, from the first page as from another section.
func TestPhoneCommandsOpenASection(t *testing.T) {
	menu := phoneMenus(t)
	for _, from := range [][]string{nil, {"8"}} {
		m := menu(40, 22)
		press(m, from...)
		press(m, ":")
		write(m, "netw")
		press(m, "enter")
		if top := screenOf(t, m)[0]; !strings.Contains(top, "Network") {
			t.Errorf("from %v the command opens %q", from, top)
		}
	}
}

// On the first page the actions of the section last seen are out of sight, so
// their letters must not work there: "u" opens Users, it does not update.
func TestPhoneFirstPageRunsNothing(t *testing.T) {
	menu := phoneMenus(t)
	for _, k := range strings.Split("rucpabmdxn", "") {
		m := menu(40, 22)
		press(m, "8", "h", k)
		if m.modal != nil {
			t.Errorf("%q on the first page started %q", k, m.modal.title)
		}
	}
	// the filter belongs to a list: it opens it
	m := menu(40, 22)
	press(m, "/")
	write(m, "sara")
	shows(t, m, "sara-iphone")
	showsNot(t, m, "taraneh", "parisa")
}

func TestPhoneLeavesEveryPage(t *testing.T) {
	menu := phoneMenus(t)
	for _, c := range []struct {
		name       string
		open       []string
		back       []string
		see, unsee string
	}{
		{"a user's actions", []string{"2", "enter"}, []string{"q"}, "taraneh", "Renew"},
		{"a user's actions, Backspace", []string{"2", "enter"}, []string{"back"}, "taraneh", "Renew"},
		{"a link", []string{"2", "enter", "l"}, []string{"q"}, "taraneh", "/sub/"},
		{"deleting", []string{"2", "enter", "x"}, []string{"n"}, "taraneh", "Delete"},
		{"deleting, Enter says no", []string{"2", "enter", "x"}, []string{"enter"}, "taraneh", "Delete"},
		{"deleting, Backspace", []string{"2", "enter", "x"}, []string{"back"}, "taraneh", "Delete"},
		{"a new user, at once", []string{"2", "n"}, []string{"enter", "enter", "enter", "n"}, "taraneh", "gigabytes"},
		{"a new port", []string{"8", "p"}, []string{"enter", "n"}, "Uninstall", "restarts on the new port"},
		{"the admin's login", []string{"8", "a"}, []string{"enter", "enter", "n"}, "Uninstall", "Two-step"},
		{"uninstalling", []string{"8", "x"}, []string{"n"}, "Restart", "copied to /root first"},
		{"the filter", []string{"2", "/"}, []string{"back"}, "new", "Backspace"},
		{"the filter, typed", []string{"2", "/", "s", "a", "r", "a"}, []string{"back", "back", "back", "back", "back"}, "taraneh", "Backspace"},
		{"the commands", []string{":"}, []string{"back"}, "Login & QR", "Quit"},
		{"the commands, typed", []string{":", "z", "z"}, []string{"back", "back", "back"}, "Login & QR", "nothing"},
		{"the keys", []string{"?"}, []string{"q"}, "Login & QR", "quit to the shell"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := menu(40, 30)
			m.userSel = 0
			press(m, c.open...)
			if m.modal == nil && !m.palette && !m.filtering {
				t.Fatalf("%v opens nothing", c.open)
			}
			if cmd := press(m, c.back...); cmd != nil {
				if _, quit := cmd().(tea.QuitMsg); quit {
					t.Fatal("that quits the menu")
				}
			}
			if m.modal != nil || m.palette || m.filtering {
				t.Fatalf("still there after %v:\n%s", c.back, strings.Join(screenOf(t, m), "\n"))
			}
			shows(t, m, c.see)
			showsNot(t, m, c.unsee)
		})
	}
}

// q is one step back on every page, so pressing it twice never throws anyone
// out of the menu by accident: only the first page is left with it.
func TestPhoneQuitsOnlyOnTheFirstPage(t *testing.T) {
	m := phoneMenus(t)(40, 22)
	quits := func(key string) bool {
		cmd := press(m, key)
		if cmd == nil {
			return false
		}
		_, quit := cmd().(tea.QuitMsg)
		return quit
	}
	for i, s := range sections {
		press(m, strconv.Itoa((i+1)%10))
		if m.navFocus {
			t.Fatalf("%s did not open", s.name)
		}
		if quits("q") || !m.navFocus {
			t.Errorf("q in %s: not back on the first page", s.name)
		}
		m.navFocus = true
	}
	press(m, "2", "enter", "l") // a link, opened from a user's page
	for _, page := range []string{"the link", "the users"} {
		if quits("q") {
			t.Fatalf("q on %s quits the menu", page)
		}
	}
	if !m.navFocus || m.modal != nil {
		t.Error("not back on the first page")
	}
	if !quits("q") {
		t.Error("q does not quit on the first page")
	}
}

// A filter that was typed and kept can be dropped with one key.
func TestPhoneShowsEveryoneAgain(t *testing.T) {
	m := phoneMenus(t)(40, 30)
	press(m, "2", "/")
	write(m, "sara")
	press(m, "enter")
	shows(t, m, "1 of 12", "sara-iphone")
	press(m, "enter") // the one user found: their actions
	shows(t, m, "sara-iphone", "Renew")
	press(m, "q", "a")
	shows(t, m, "taraneh", "parisa")
	if m.modal != nil {
		t.Errorf("a opened %q", m.modal.title)
	}
}

// Enter goes from field to field and then asks, so a wrong tap on a keyboard
// that has no Esc does not change the admin's password.
func TestPhoneAsksBeforeItSaves(t *testing.T) {
	menu := phoneMenus(t)
	m := menu(40, 22)
	press(m, "2", "n")
	write(m, "nima")
	press(m, "enter", "back", "back") // gigabytes: 50 -> 20
	write(m, "20")
	press(m, "enter", "enter")
	if m.modal == nil || m.modal.kind != "input" {
		t.Fatal("saved before it was asked to")
	}
	shows(t, m, "nima", "20", "Save", "Cancel")
	finish(t, m, press(m, "y"))
	var got *store.User
	us, _ := m.st.Users()
	for _, u := range us {
		if u.Name == "nima" {
			got = u
		}
	}
	if got == nil || got.DataLimit != 20<<30 || got.ExpireAt < time.Now().Unix()+29*86400 {
		t.Fatalf("the new user: %+v", got)
	}
	// Enter again is yes too, and Backspace goes back to the last field
	m = menu(40, 22)
	press(m, "2", "n")
	write(m, "dina")
	press(m, "enter", "enter", "enter", "back", "back", "back")
	write(m, "7")
	press(m, "enter")
	finish(t, m, press(m, "enter"))
	us, _ = m.st.Users()
	got = nil
	for _, u := range us {
		if u.Name == "dina" {
			got = u
		}
	}
	if got == nil || got.ExpireAt > time.Now().Unix()+8*86400 || got.ExpireAt < time.Now().Unix()+6*86400 {
		t.Fatalf("the corrected user: %+v", got)
	}
	// the admin's login: opened by mistake, it can be left without a change
	m.st.UpsertAdmin("boss", "the-old-hash")
	admins := func() (out []string) {
		list, _ := m.st.Admins()
		for _, a := range list {
			out = append(out, a.Username+" "+a.PasswordHash)
		}
		return out
	}
	before := fmt.Sprint(admins())
	m = menu(40, 22)
	press(m, "8", "a", "enter", "enter", "n")
	if after := fmt.Sprint(admins()); after != before || !strings.Contains(before, "the-old-hash") || m.toast != "" {
		t.Errorf("the admins changed: %s, then %s (%s)", before, after, m.toast)
	}
}

// What is typed right after a form opened goes into its first field, on a small
// screen as on a wide one: nobody has to tap on the field first.
func TestFormsTakeWhatIsTypedAtOnce(t *testing.T) {
	menu := phoneMenus(t)
	for _, c := range []struct {
		name string
		page []string // the keys to its line
		key  string
	}{
		{"New user", []string{"2"}, "n"},
		{"Add data", []string{"2", "enter", "j", "j"}, "d"},
		{"Change panel port", []string{"8", "j", "j", "j"}, "p"},
		{"Reset admin login", []string{"8", "j", "j", "j", "j"}, "a"},
	} {
		for _, size := range append([][2]int{{28, 8}, {64, 18}, {140, 42}}, phoneSizes...) {
			ways := map[string]func(m *model){"a key": func(m *model) { press(m, c.key) }}
			if m := menu(size[0], size[1]); m.phone() && c.name != "New user" {
				ways["a finger"] = func(m *model) { tap(t, m, c.name); tap(t, m, c.name) }
			}
			for way, open := range ways {
				m := menu(size[0], size[1])
				press(m, c.page...)
				if open(m); m.modal == nil || m.modal.title != c.name {
					t.Fatalf("%v: %s does not open %s: %+v", size, way, c.name, m.modal)
				}
				before := m.modal.inputs[0].Value()
				write(m, "8443")
				if got := m.modal.inputs[0].Value(); got != before+"8443" {
					t.Errorf("%v: %s, opened with %s: %q, and after typing 8443 %q", size, c.name, way, before, got)
				}
			}
		}
	}
}

// A new password has to be read and copied: it stays on the screen.
func TestPhoneKeepsANewPassword(t *testing.T) {
	m := phoneMenus(t)(40, 22)
	press(m, "8", "a", "enter")
	write(m, "a-new-password-of-some-length")
	press(m, "enter", "y")
	m.Update(toastClear{m.toastAt})
	shows(t, m, "admin", "a-new-password-of-some-length")
	press(m, "q")
	showsNot(t, m, "a-new-password-of-some-length")
	shows(t, m, "Restart")
}

// "No admin yet" sends people to the first-run setup. The menu says it when it
// has read that nobody is there, not when the database gives no answer.
func TestPhoneKnowsThatThereIsNoAdmin(t *testing.T) {
	base := sampleMenu(t, 1)
	read := func() *model {
		m := newModel(base.home, base.st)
		m.Update(tea.WindowSizeMsg{Width: 40, Height: 22})
		m.Update(m.snapCmd()())
		return m
	}
	shows(t, read(), "No admin yet")
	base.st.UpsertAdmin("boss", "a-hash")
	showsNot(t, read(), "No admin yet")
	base.st.Close()
	showsNot(t, read(), "No admin yet")
}

// The links are what people take from here to their browser or a customer:
// all of them is on the screen.
func TestPhoneShowsWholeLinks(t *testing.T) {
	menu := phoneMenus(t)
	whole := func(t *testing.T, m *model, link string) {
		t.Helper()
		if got := strings.ReplaceAll(strings.Join(screenOf(t, m), ""), " ", ""); !strings.Contains(got, link) {
			t.Errorf("%s is not whole:\n%s", link, strings.Join(screenOf(t, m), "\n"))
		}
	}
	for _, size := range phoneSizes {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			m := menu(size[0], size[1])
			m.snap.users = []*store.User{m.snap.users[0]}
			u := m.snap.users[0]
			if err := m.st.NewKeys(u); err != nil {
				t.Fatal(err)
			}
			press(m, "2", "enter", "l")
			whole(t, m, "https://vpn.example.com:2096/sub/"+u.SubToken)

			m = menu(size[0], size[1])
			m.st.SetSetting("setup_token", "0123456789abcdef0123456789abcdef")
			press(m, "0")
			whole(t, m, "https://vpn.example.com:2096/panel/#/setup/0123456789abcdef0123456789abcdef")
		})
	}
}

func TestPhoneTaps(t *testing.T) {
	menu := phoneMenus(t)
	t.Run("a user and an action", func(t *testing.T) {
		m := menu(40, 30)
		press(m, "2")
		tap(t, m, "parisa")
		shows(t, m, "parisa", "Link & QR", "Delete")
		// an action that changes something takes a second tap
		tap(t, m, "Reset usage")
		if m.modal == nil || m.modal.kind != "menu" {
			t.Fatal("one tap ran the action")
		}
		shows(t, m, "tap again")
		tap(t, m, "Reset usage")
		if m.modal == nil || m.modal.kind != "busy" {
			t.Fatalf("the second tap did not run it: %+v", m.modal)
		}
	})
	t.Run("another line is not the second tap", func(t *testing.T) {
		m := menu(40, 30)
		press(m, "8")
		tap(t, m, "Restart")
		tap(t, m, "Update Dunvex")
		if m.modal != nil {
			t.Fatalf("started %q", m.modal.title)
		}
		press(m, "j", "k")
		tap(t, m, "Update Dunvex")
		if m.modal != nil {
			t.Fatalf("started %q after a key in between", m.modal.title)
		}
		tap(t, m, "Update Dunvex")
		if m.modal == nil || m.modal.kind != "busy" {
			t.Fatal("the second tap did not run it")
		}
	})
	t.Run("a tap beside the lines ends the wait too", func(t *testing.T) {
		m := menu(40, 46)
		press(m, "2", "enter")
		tap(t, m, "Reset usage")
		m.Update(tea.MouseMsg{X: 20, Y: 38, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft}) // an empty row
		showsNot(t, m, "tap again")
		tap(t, m, "Reset usage")
		if m.modal == nil || m.modal.kind != "menu" {
			t.Fatal("the tap before the last one still counted")
		}
	})
	t.Run("the buttons", func(t *testing.T) {
		m := menu(40, 30)
		press(m, "2")
		tap(t, m, "new")
		shows(t, m, "New user", "gigabytes")
		tap(t, m, "Cancel")
		showsNot(t, m, "gigabytes")
		tap(t, m, "find")
		write(m, "par")
		showsNot(t, m, "taraneh")
		tap(t, m, "parisa")
		shows(t, m, "Delete")
		tap(t, m, "Delete")
		tap(t, m, "Delete")
		shows(t, m, "Delete parisa?")
		tap(t, m, "Cancel")
		if m.modal != nil {
			t.Fatalf("still there: %+v", m.modal)
		}
	})
	t.Run("fields", func(t *testing.T) {
		m := menu(40, 30)
		press(m, "2", "n")
		tap(t, m, "› 30") // the days
		press(m, "back", "back")
		write(m, "9")
		if got := m.modal.inputs[2].Value(); got != "9" {
			t.Errorf("days = %q after a tap on them", got)
		}
		// there is no name: it says so, and what was typed is still there
		tap(t, m, "Save")
		shows(t, m, "a name of letters", "› 9")
		write(m, "omid")
		press(m, "enter", "enter", "enter")
		finish(t, m, press(m, "y"))
		shows(t, m, "omid added")
	})
	t.Run("a user found", func(t *testing.T) {
		m := menu(40, 30)
		press(m, "2", "/")
		write(m, "par")
		tap(t, m, "parisa")
		press(m, "q", "a") // back in the list, letters are keys again
		shows(t, m, "taraneh")
	})
}

// What an action says is readable: whole, and there until the next key.
func TestPhoneMessages(t *testing.T) {
	m := phoneMenus(t)(40, 22)
	press(m, "8")
	long := "exit status 1: Failed to restart dunvex.service:\nUnit dunvex.service has a bad unit file setting."
	m.Update(actionMsg{err: fmt.Errorf("%s", long)})
	got := strings.Join(strings.Fields(strings.Join(screenOf(t, m), " ")), " ")
	if want := strings.Join(strings.Fields(long), " "); !strings.Contains(got, want) {
		t.Errorf("the message is cut, want %q in:\n%s", want, strings.Join(screenOf(t, m), "\n"))
	}
	m.Update(toastClear{m.toastAt})
	shows(t, m, "has a bad unit file")
	press(m, "j")
	showsNot(t, m, "has a bad unit file")
}

// While older lines of the log are read, new ones do not push them away.
func TestPhoneLogStaysWhereItIsRead(t *testing.T) {
	m := phoneMenus(t)(40, 14)
	line := func(i int) {
		m.Update(logMsg(fmt.Sprintf("2026-12-15T10:%02d:11+0330 host dunvex[812]: line number %d", i, i)))
	}
	for i := 0; i < 40; i++ {
		line(i)
	}
	press(m, "6")
	shows(t, m, "line number 39", "following")
	press(m, "space")
	shows(t, m, "paused")
	showsNot(t, m, "line number 39")
	before := strings.Join(screenOf(t, m)[1:], "\n")
	for i := 40; i < 45; i++ {
		line(i)
	}
	if after := strings.Join(screenOf(t, m)[1:], "\n"); after != before {
		t.Errorf("new lines moved the page from\n%s\nto\n%s", before, after)
	}
	press(m, "f")
	shows(t, m, "line number 44", "following")
}

// The page with the keys says where n means what: on the first page it opens Network.
func TestPhoneKeysSayWhatNDoes(t *testing.T) {
	m := phoneMenus(t)(40, 46)
	press(m, "?")
	if text := strings.Join(strings.Fields(strings.Join(screenOf(t, m), " ")), " "); !strings.Contains(text, "n in Users a new user, in Backups a backup") {
		t.Errorf("the keys are %q", text)
	}
	if press(m, "q", "n"); m.modal != nil || m.navFocus || m.sec != secNetwork {
		t.Errorf("on the first page n opens section %d and %+v", m.sec, m.modal)
	}
	if press(m, "2", "n"); m.modal == nil || m.modal.title != "New user" {
		t.Errorf("in Users n opens %+v", m.modal)
	}
}

// And where / finds a user.
func TestPhoneKeysSayWhereToFind(t *testing.T) {
	menu := phoneMenus(t)
	m := menu(40, 46)
	press(m, "?")
	if text := strings.Join(strings.Fields(strings.Join(screenOf(t, m), " ")), " "); !strings.Contains(text, "/ on the first page and in Users: find a user :") {
		t.Errorf("the keys are %q", text)
	}
	for i, s := range sections {
		m = menu(40, 46)
		if press(m, sectionKey(i), "/"); m.filtering != (section(i) == secUsers) || m.sec != section(i) {
			t.Errorf("in %s / goes to section %d and types a search: %v", s.name, m.sec, m.filtering)
		}
	}
	m = menu(40, 46)
	if press(m, "/"); !m.filtering || m.sec != secUsers || m.navFocus {
		t.Errorf("on the first page / goes to section %d and types a search: %v", m.sec, m.filtering)
	}
}

// Phone keyboards start with a capital, and Persian ones have their own digits.
func TestPhoneKeyboards(t *testing.T) {
	menu := phoneMenus(t)
	m := menu(40, 22)
	press(m, "۲")
	shows(t, m, "family-pack")
	press(m, "N")
	shows(t, m, "New user")
	write(m, "Reza")
	press(m, "enter", "back", "back")
	write(m, "۱۵")
	press(m, "enter", "enter")
	finish(t, m, press(m, "Y"))
	us, _ := m.st.Users()
	for _, u := range us {
		if u.Name == "Reza" {
			if u.DataLimit != 15<<30 {
				t.Errorf("limit %d, want 15 GB", u.DataLimit)
			}
			return
		}
	}
	t.Errorf("Reza was not added: %s", m.toast)
}

// A search finds a name whatever digits were typed, or stand in the note.
func TestPhoneFindsWithAnyDigits(t *testing.T) {
	m := phoneMenus(t)(40, 30)
	m.snap.users[3].Name, m.snap.users[4].Note = "user12", "قرارداد ۱۲"
	press(m, "2")
	for _, typed := range []string{"12", "۱۲", "١٢"} {
		press(m, "/")
		write(m, typed)
		press(m, "enter")
		names := []string{}
		for _, u := range m.visibleUsers() {
			names = append(names, u.Name)
		}
		if len(names) != 2 {
			t.Errorf("%q finds %v, want user12 and the one with the note", typed, names)
		}
		shows(t, m, "2 of 12", "user12", m.snap.users[4].Name)
		press(m, "a")
	}
}

// When the database does not answer the menu says so. It keeps what it read
// before, and it does not tell the owner of hundreds of users that there are
// none.
func TestMenuWhenTheDatabaseDoesNotAnswer(t *testing.T) {
	base := sampleMenu(t, 1)
	menu := menusOf(base)
	phone, wide := menu(40, 46), menu(100, 30)
	press(phone, "2")
	press(wide, "2")
	never := func(w, h int) *model { // a menu that was opened after the database had stopped
		m := newModel(base.home, base.st)
		m.Update(tea.WindowSizeMsg{Width: w, Height: h})
		return m
	}
	phone2, wide2 := never(40, 46), never(100, 30)
	base.st.Close()
	for _, m := range []*model{phone, wide, phone2, wide2} {
		m.Update(m.snapCmd()())
	}
	const said = "atabase does not answer"
	shows(t, phone, said, "taraneh", "12")
	shows(t, wide, said, "taraneh")
	showsNot(t, phone, "No users yet")
	showsNot(t, wide, "o users yet", "0 users")
	press(phone, "h")
	shows(t, phone, said, "of 12 users online")
	for i := range sections {
		press(phone, sectionKey(i))
		shows(t, phone, said)
		press(phone, "h")
	}
	for _, m := range []*model{phone2, wide2} {
		shows(t, m, said)
		showsNot(t, m, "0 of 0", "of 0 users", "0 users", "No admin yet")
		for i := range sections {
			press(m, sectionKey(i))
			shows(t, m, said)
			showsNot(t, m, "0 of 0", "of 0 users", "0 users", "o users yet")
			press(m, "h")
		}
	}
	// on every screen the words fit, and none but "reading" stands for a list
	for _, size := range [][2]int{{pageW, pageH}, {40, 12}, {64, 18}, {80, 24}} {
		m := never(size[0], size[1])
		m.Update(m.snapCmd()())
		for i := range sections {
			press(m, sectionKey(i))
			shows(t, m, "atabase")
			press(m, "h")
		}
		press(m, "2")
		shows(t, m, "reading…")
		if top := strings.TrimSpace(screenOf(t, m)[0]); m.phone() && top != "‹ Users" {
			t.Errorf("the top line counts the users: %q", top)
		}
	}
	// and when it answers again, that goes
	for _, m := range []*model{phone, wide, phone2, wide2} {
		m.Update(snapMsg(base.snap))
		showsNot(t, m, said)
		press(m, "2")
		shows(t, m, "taraneh")
	}
}

// On the smallest screen one row of buttons is left: the ones people look for
// are in it.
func TestPhoneSmallestBar(t *testing.T) {
	menu := phoneMenus(t)
	for _, c := range []struct {
		keys []string
		want []string
	}{
		{nil, []string{"quit", "more"}},
		{[]string{"2"}, []string{"home", "more", "find"}},
		{[]string{"0"}, []string{"home", "more", "copy"}},
		{[]string{"8"}, []string{"home", "more", "run"}},
		{[]string{"2", "enter", "l"}, []string{"close", "more", "copy"}},
	} {
		m := menu(40, 14)
		press(m, c.keys...)
		lines := screenOf(t, m)
		for _, w := range c.want {
			if last := lines[len(lines)-1]; !strings.Contains(last, w) {
				t.Errorf("%v: no %q in %q", c.keys, w, last)
			}
		}
	}
	// where a text is typed, space is a space: the page moves with a tap
	m := menu(40, 14)
	press(m, ":")
	showsNot(t, m, " space ")
	tap(t, m, "More")
	shows(t, m, "Restart service")
	if got := m.pfilter.Value(); got != "" {
		t.Errorf("the tap typed %q", got)
	}
	press(m, "r", "e", "s", "space")
	if got := m.pfilter.Value(); got != "res " {
		t.Errorf("typed %q, want \"res \"", got)
	}
}

func TestPhoneScrolls(t *testing.T) {
	menu := phoneMenus(t)
	t.Run("a long page", func(t *testing.T) {
		m := menu(40, 14)
		press(m, "1")
		first := strings.Join(screenOf(t, m), "\n")
		shows(t, m, "more")
		seen := first
		for i := 0; i < 12 && !strings.Contains(seen, "signed in"); i++ {
			press(m, "space")
			seen += strings.Join(screenOf(t, m), "\n")
		}
		for _, want := range []string{"DOWNLOAD", "TOP USERS", "PROTOCOLS", "RECENT EVENTS", "signed in"} {
			if !strings.Contains(seen, want) {
				t.Errorf("paging through the dashboard never shows %q", want)
			}
		}
		// one key is enough to come back: after the end comes the start
		for i := 0; i < 12 && strings.Join(screenOf(t, m)[1:], "\n") != strings.Join(strings.Split(first, "\n")[1:], "\n"); i++ {
			press(m, "space")
		}
		if got := strings.Join(screenOf(t, m)[1:], "\n"); got != strings.Join(strings.Split(first, "\n")[1:], "\n") {
			t.Errorf("space never comes back to the start:\n%s", got)
		}
		swipe(m, true, 4)
		if strings.Join(screenOf(t, m)[1:], "\n") == strings.Join(strings.Split(first, "\n")[1:], "\n") {
			t.Error("a swipe does not move the page")
		}
	})
	t.Run("a long list", func(t *testing.T) {
		m := menu(40, 14)
		m.snap.users = nil
		for i := 0; i < 112; i++ {
			m.snap.users = append(m.snap.users, &store.User{ID: int64(i + 1), Name: fmt.Sprintf("user-%03d", i), Enabled: true, UsedUp: int64(1000 - i)})
		}
		press(m, "2")
		shows(t, m, "user-000")
		for i := 0; i < 30; i++ {
			press(m, "j")
		}
		shows(t, m, "user-030")
		press(m, "enter")
		shows(t, m, "user-030", "Renew")
		press(m, "q")
		shows(t, m, "user-030")
		swipe(m, true, 400)
		shows(t, m, "user-111")
		press(m, "enter")
		shows(t, m, "Renew")
		press(m, "q", "space")
		shows(t, m, "user-000")
	})
}

// The phone is turned, or its keyboard closes, in the middle of something.
func TestPhoneTurned(t *testing.T) {
	menu := phoneMenus(t)
	for _, p := range phonePages {
		m := menu(40, 20)
		press(m, p.keys...)
		m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
		m.View()
		press(m, "j", "x")
		m.View()
	}
	m := menu(40, 20)
	press(m, "2", "n")
	write(m, "nava")
	press(m, "enter", "enter", "enter") // asked: save?
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	finish(t, m, press(m, "enter")) // the large screen saves with Enter, as ever
	if !strings.Contains(m.toast, "nava added") {
		t.Errorf("after turning the phone: %q", m.toast)
	}
}

// The large screen keeps its ways: its panes, its keys, and messages that go
// by themselves.
func TestDesktopStaysTheSame(t *testing.T) {
	menu := phoneMenus(t)
	for _, size := range [][2]int{{64, 18}, {80, 24}, {140, 42}} {
		m := menu(size[0], size[1])
		for i := range sections {
			press(m, sectionKey(i))
			shows(t, m, "┌─ menu ─", "┌─ dunvex › "+sections[i].name+" ─", "P O W E R E D   B Y   P E D R A M", " DUNVEX ")
		}
	}
	m := menu(100, 30)
	press(m, "2", "h", "n") // letters of a section on screen work from the menu too
	shows(t, m, "New user", "enter save", "esc cancel")
	write(m, "kian")
	finish(t, m, press(m, "enter")) // saves at once
	if !strings.Contains(m.toast, "kian added") {
		t.Errorf("toast %q", m.toast)
	}
	m.Update(toastClear{m.toastAt})
	if m.toast != "" {
		t.Error("the message stays")
	}
	press(m, "8", "R")
	if m.modal != nil {
		t.Errorf("a capital letter started %q", m.modal.title)
	}
	press(m, "a")
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.modal != nil {
		t.Error("esc does not close the box")
	}
}

// Below a page's size the menu says what to do, in words that fit.
func TestTinyScreen(t *testing.T) {
	menu := phoneMenus(t)
	for _, size := range [][2]int{{24, 10}, {40, 5}, {10, 3}, {1, 1}} {
		screenOf(t, menu(size[0], size[1]))
	}
	shows(t, menu(26, 12), "smaller")
}

// Then the page behind those words cannot be seen, so keys and taps do nothing
// to it. Only q steps back and Ctrl+C leaves, and q is not typed into a field
// either.
func TestTinyScreenRunsNothing(t *testing.T) {
	menu := phoneMenus(t)
	for _, p := range phonePages {
		t.Run(p.name, func(t *testing.T) {
			for _, small := range [][2]int{{90, 7}, {27, 30}} {
				m := menu(40, 14)
				press(m, p.keys...)
				resize := func(w, h int) string {
					m.Update(tea.WindowSizeMsg{Width: w, Height: h})
					return strings.Join(screenOf(t, m), "\n")
				}
				before := resize(40, 14)
				resize(small[0], small[1])
				for _, k := range append(strings.Split("rucpabmdxnelzyjkfsh1234567890/:?", ""), "enter", "space", "back") {
					if cmd := press(m, k); cmd != nil {
						t.Errorf("%v: %s starts something", small, k)
					}
				}
				for y := 0; y < small[1]; y++ {
					for i := 0; i < 2; i++ {
						if cmd := tapAt(m, 10, y); cmd != nil {
							t.Errorf("%v: a tap on row %d starts something", small, y)
						}
					}
				}
				swipe(m, true, 5)
				if after := resize(40, 14); after != before {
					t.Fatalf("%v: the page changed from\n%s\nto\n%s", small, before, after)
				}
				// q is one step back, unless it would be typed
				resize(small[0], small[1])
				typing, first := m.palette || m.filtering || m.modal != nil && m.modal.kind == "input" && m.modal.focus < len(m.modal.inputs), m.navFocus && m.modal == nil && !m.palette
				cmd := press(m, "q")
				quit := false
				if cmd != nil {
					_, quit = cmd().(tea.QuitMsg)
				}
				if after := resize(40, 14); quit != first || !first && (after == before) != typing {
					t.Errorf("%v: q quits: %v, the first page: %v, typing: %v; it leaves\n%s", small, quit, first, typing, after)
				}
				resize(small[0], small[1])
				_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
				if cmd == nil {
					t.Fatal("Ctrl+C does nothing")
				} else if _, quit := cmd().(tea.QuitMsg); !quit {
					t.Error("Ctrl+C does not quit")
				}
			}
		})
	}
}

// The database page borrows the terminal, and the library turns touch off when
// it does: the menu turns it on again.
func TestTouchAfterTheTerminalWasBorrowed(t *testing.T) {
	m := phoneMenus(t)(40, 22)
	_, cmd := m.Update(actionMsg{note: "Database: done"})
	want := fmt.Sprintf("%T", tea.EnableMouseCellMotion())
	for _, c := range cmd().(tea.BatchMsg) {
		if fmt.Sprintf("%T", runSoon(c)) == want {
			return
		}
	}
	t.Error("touch stays off after an action")
}

// runSoon runs a command that answers at once; a timer gives nil.
func runSoon(c tea.Cmd) tea.Msg {
	got := make(chan tea.Msg, 1)
	go func() { got <- c() }()
	select {
	case msg := <-got:
		return msg
	case <-time.After(3 * time.Second):
		return nil
	}
}

// A full-screen menu cuts a long link into lines, and a phone copies them as
// lines. On the plain screen the link is one piece.
func TestPhoneCopiesALink(t *testing.T) {
	menu := phoneMenus(t)
	for _, keys := range [][]string{{"0"}, {"2", "enter", "l"}} {
		m := menu(40, 22)
		press(m, keys...)
		cmd := press(m, "c")
		if cmd == nil {
			t.Fatalf("%v: c does nothing", keys)
		}
		if got := fmt.Sprintf("%T", cmd()); got != "tea.execMsg" {
			t.Errorf("%v: c gives %s, want the plain screen", keys, got)
		}
		shows(t, m, "copy")
	}
}
