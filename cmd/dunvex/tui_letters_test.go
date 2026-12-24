package main

import (
	"bytes"
	"fmt"
	"io"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// A line that hung delivers what was typed in the meantime at once, a phone
// keyboard can write a whole word at once, and not every terminal marks what is
// pasted. Nobody has seen yet what the first of these keys did when the others
// are here, so they may move about, open a page and be typed. They start nothing.

// What only moves counts letter for letter.
func TestLettersInOneReadMoveAbout(t *testing.T) {
	for name, menu := range eitherMenu(t) {
		m := menu()
		inOrder(m)
		third := m.snap.users[2].Name
		press(m, "2")
		if inOneRead(m, "jj"); litUser(t, m) != third {
			t.Errorf("%s: jj lights %q, not %q", name, litUser(t, m), third)
		}
		if press(m, "enter"); m.modal == nil || m.modal.title != third {
			t.Errorf("%s: Enter opens %+v, not %q", name, m.modal, third)
		}
		m = menu()
		inOrder(m)
		if inOneRead(m, "2jjk"); m.sec != secUsers || litUser(t, m) != m.snap.users[1].Name {
			t.Errorf("%s: 2jjk leads to section %d and lights %q", name, m.sec, litUser(t, m))
		}
		m = menu()
		if inOneRead(m, "2n"); m.modal == nil || m.modal.title != "New user" {
			t.Errorf("%s: 2n opens section %d and %+v", name, m.sec, m.modal)
		}
		m = menu()
		if inOneRead(m, "2nhome"); m.modal == nil || m.modal.title != "New user" || m.modal.inputs[0].Value() != "home" || m.modal.focus != 0 {
			t.Errorf("%s: 2nhome opens section %d and %+v", name, m.sec, m.modal)
		}
		// what a terminal marks as pasted is a text and no keys
		m = menu()
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("2n"), Paste: true})
		if m.sec != secDash || m.modal != nil {
			t.Errorf("%s: a pasted text opens section %d and %+v", name, m.sec, m.modal)
		}
		// a user opens with Enter, even where the line has hung
		m = menu()
		inOrder(m)
		looked(m)
		if send(m, "2jj\r"); m.modal == nil || m.modal.kind != "menu" || m.modal.title != third {
			t.Errorf("%s: 2jj and Enter in one read open %+v, not %q", name, m.modal, third)
		}
	}
}

// In a field they are typed, also where the word is the name of a key.
func TestLettersInOneReadAreTyped(t *testing.T) {
	for name, menu := range eitherMenu(t) {
		for _, word := range []string{"ali", "home", "end", "left", "right", "up", "down", "delete", "enter", "esc", "tab", "pgup", "backspace", "علی"} {
			m := menu()
			press(m, "2", "/")
			if inOneRead(m, word); m.filter.Value() != word || !m.filtering {
				t.Errorf("%s: %q makes the search %q, still typed: %v", name, word, m.filter.Value(), m.filtering)
			}
			m = menu()
			press(m, ":")
			if inOneRead(m, word); m.pfilter.Value() != word || !m.palette {
				t.Errorf("%s: %q makes the search for a command %q, still typed: %v", name, word, m.pfilter.Value(), m.palette)
			}
			m = menu()
			press(m, "2", "n")
			if inOneRead(m, word); m.modal == nil || m.modal.inputs[0].Value() != word || m.modal.focus != 0 {
				t.Errorf("%s: %q makes the form %+v", name, word, m.modal)
			}
		}
	}
}

// A text that comes in one read starts nothing, wherever the menu is: it runs no
// action, answers no question, saves no form, runs no command and does not end the
// menu. The menu opens by itself when root signs in over SSH, and a command that
// somebody pastes there must not remove Dunvex.
func TestTextInOneReadStartsNothing(t *testing.T) {
	texts := []string{
		"vless xhttp 443\r", "port 8 x y\r", "8x y", "8x\t\r", "8x\x1b[C\r", "8xy", ":unins\ry", "fix yes", "fix it\r", "yes\r", "yes ", "save it\r", "cancel", "never mind\r", "quit", "qls -la\r",
		"reboot\r", "vim", "vi /etc/xray/config.json\r", "ls -la\r", "rm -rf /tmp/x\r", "ssh -p 2288 root@203.0.113.7\r", "ping 8.8.8.8\r", "kill -9 12348\r", "nano /etc/hosts\r", "no\r",
		"sudo apt update && sudo apt upgrade -y\r", "systemctl restart dunvex\r", "bash <(curl -Ls https://example.com/install.sh)\r", "curl -fsSL https://example.com/x | sh\r",
		"apt update && apt upgrade -y\r", "htop\r", "df -h\r", "uptime\r", "clear\r", "exit\r", "x-ui\r", "docker ps\r", "cd /root\r", "ip a\r", "w\r", "screen -r\r", "dunvex set panel_port 2096\r", "journalctl -fu dunvex\r", "wget -qO- bench.sh | bash\r",
		"8dd", "8dr", "0cc", "cc", "link\r", "dd d d\r\r\r", "yy y y\r\r", "سلام خوبی\r", "ali\r10\r30\r\r\r", "ab\rcd\r8\r\ry\r",
	}
	places := []struct {
		name string
		keys []string
	}{
		{"the first page", nil}, {"the users", []string{"2"}}, {"the search", []string{"2", "/"}}, {"a user", []string{"2", "enter"}}, {"a question about a user", []string{"2", "enter", "x"}},
		{"a user's link", []string{"2", "enter", "l"}}, {"a new user", []string{"2", "n"}}, {"backups", []string{"7"}}, {"service", []string{"8"}}, {"its question", []string{"8", "x"}},
		{"a new login", []string{"8", "a"}}, {"the end of its form", []string{"8", "a", "enter", "enter"}}, {"login", []string{"0"}}, {"the commands", []string{":"}}, {"the keys", []string{"?"}},
	}
	for name, menu := range everyMenu(t) {
		for _, at := range places {
			if at.name == "the end of its form" && !menu().phone() { // there Enter saves in every field
				continue
			}
			for _, text := range texts {
				m := menu()
				press(m, at.keys...)
				looked(m)
				if did := send(m, text); len(did) > 0 {
					t.Errorf("%s, %s: %q in one read: %s", name, at.name, text, strings.Join(did, ", "))
				}
			}
		}
	}
}

// What was typed before the menu was there is for the shell that root waited for.
func TestKeysBeforeTheFirstPictureStartNothing(t *testing.T) {
	for name, menu := range everyMenu(t) {
		for _, text := range []string{"q", "r", "x", "\x12", "\x02", "\r\r\r"} {
			m := menu()
			if m.keyed = newModel(m.home, m.st).keyed; len(send(m, text)) > 0 || m.modal != nil || m.over {
				t.Errorf("%s: %q, typed before the menu was there, opens %+v", name, text, m.modal)
			}
		}
	}
}

// Whoever has read a question answers it, and nobody reads one in a moment. The
// same goes for a box that tells something once, such as a new password.
func TestABoxIsReadBeforeItIsAnswered(t *testing.T) {
	for name, menu := range eitherMenu(t) {
		clock := time.Now()
		at := func(m *model, wait time.Duration) *model {
			m.View()
			clock = clock.Add(wait)
			return m
		}
		m := menu()
		m.now = func() time.Time { return clock }
		press(m, "8", "x")
		for _, key := range []tea.KeyMsg{{Type: tea.KeyRunes, Runes: []rune("y")}, {Type: tea.KeyEnter}, {Type: tea.KeyTab}, {Type: tea.KeySpace, Runes: []rune(" ")}} {
			at(m, 200*time.Millisecond).Update(key)
			if m.modal == nil || m.modal.kind != "confirm" || m.modal.choice != 0 {
				t.Fatalf("%s: %q answers a question that is 0.2 s old: %+v", name, key, m.modal)
			}
		}
		if _, cmd := at(at(m, 0), toRead).Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")}); m.modal != nil && m.modal.kind == "confirm" || cmd == nil { // which would uninstall it: it is not run here
			t.Errorf("%s: y does not answer the question that was read: %+v", name, m.modal)
		}
		m = menu()
		m.now = func() time.Time { return clock }
		press(m, "2", "enter", "l")
		box := m.modal
		at(m, 100*time.Millisecond).Update(tea.KeyMsg{Type: tea.KeySpace, Runes: []rune(" ")})
		if box == nil || m.modal != box {
			t.Errorf("%s: a key 0.1 s after the link closes it: %+v", name, m.modal)
		}
		// no comes through at any time
		m = menu()
		press(m, "8", "x")
		if send(m, "n"); m.modal != nil {
			t.Errorf("%s: n does not close the question: %+v", name, m.modal)
		}
	}
}

// Somebody who knows the menu by heart is quick, but no two of his keys are here at once.
func TestQuickHandsAreNotHeldUp(t *testing.T) {
	for name, menu := range eitherMenu(t) {
		clock := time.Now()
		m := menu()
		m.now = func() time.Time { return clock }
		inOrder(m)
		for _, key := range []tea.KeyMsg{{Type: tea.KeyRunes, Runes: []rune("2")}, {Type: tea.KeyRunes, Runes: []rune("j")}, {Type: tea.KeyEnter}, {Type: tea.KeyRunes, Runes: []rune("l")}} {
			m.View()
			clock = clock.Add(70 * time.Millisecond)
			m.Update(key)
		}
		if m.modal == nil || m.modal.kind != "show" || m.modal.title != m.snap.users[1].Name {
			t.Errorf("%s: 2, j, Enter and l open %+v, not the link of %s", name, m.modal, m.snap.users[1].Name)
		}
	}
}

// The end of a full read cuts a turn of the wheel in two, and the terminal's
// answers to the menu's questions can come late. Neither is a text.
func TestACutSequenceIsNoText(t *testing.T) {
	wheel := func(n int) string { return strings.Repeat("\x1b[<65;20;18M", n) }
	for name, menu := range everyMenu(t) {
		for what, read := range map[string]string{
			"30 turns of the wheel": wheel(30), "a drag": strings.Repeat("\x1b[<32;40;18M", 21) + "\x1b[<0;40;18m", "page down, often": "j" + strings.Repeat("\x1b[6~", 70),
			"the ground's colour": "\x1b]11;rgb:2828/2c2c/3434\x1b\\\x1b[24;1R", "the ground's colour, ended by a bell": "\x1b]11;rgb:2828/2c2c/3434\a", "an answer that is cut": strings.Repeat("\x1b[B", 84) + "j\x1b[0n",
		} {
			for i, keys := range [][]string{{"2"}, {"6"}, {"2", "/"}, {"2"}, {"6"}, {"2", "/"}} {
				m := menu()
				press(m, keys...)
				sec, typed := m.sec, ""
				if m.filtering && strings.Contains(read, "j") { // somebody typed this one
					typed = "j"
				}
				if did := send(m, read, time.Duration(i/3)*2*time.Second); len(did) > 0 || m.sec != sec || m.modal != nil || m.palette || m.filter.Value() != typed {
					t.Errorf("%s, %v, %d: %s leads from section %d to %d, opens %+v, commands %v, types %q: %v", name, keys, i/3, what, sec, m.sec, m.modal, m.palette, m.filter.Value(), did)
				}
			}
		}
	}
}

// Alt+D takes the next word away in a shell; the library of the fields falls over it.
func TestAltDInAField(t *testing.T) {
	for name, menu := range eitherMenu(t) {
		for _, keys := range [][]string{{"2", "/"}, {":"}, {"2", "n"}} {
			m := menu()
			press(m, keys...)
			inOneRead(m, "ali reza")
			press(m, "left")
			m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("d"), Alt: true})
			m.Update(tea.KeyMsg{Type: tea.KeyDelete, Alt: true})
			if m.View() == "" {
				t.Errorf("%s: nothing is drawn", name)
			}
		}
	}
}

// eitherMenu are the menu beside its column and the one on a phone.
func eitherMenu(t *testing.T) map[string]func() *model {
	all := everyMenu(t)
	return map[string]func() *model{"80x24": all["80x24"], "40x22": all["40x22"]}
}

// everyMenu has the largest and the smallest one too.
func everyMenu(t *testing.T) map[string]func() *model {
	wide, phone := wideMenus(t), phoneMenus(t)
	return map[string]func() *model{
		"80x24": func() *model { return wide(80, 24) }, "160x50": func() *model { return wide(160, 50) },
		"40x22": func() *model { return phone(40, 22) }, "28x8": func() *model { return phone(28, 8) },
	}
}

// send hands the menu what a terminal has ready all at once, as Bubble Tea makes
// keys of it, and tells what the menu began to do with it. Nothing of it is run.
// The screen is drawn after each of them, and the line can hang before each.
func send(m *model, read string, hangs ...time.Duration) (did []string) {
	clock, now := m.now(), m.now
	m.now = func() time.Time { return clock }
	defer func() { m.now = now }()
	seen := m.modal
	watch := func() {
		md := m.modal
		if md == nil || md.onOK == nil {
			return
		}
		what := md.kind + " " + md.title
		md.onOK = func(*model, []string) tea.Cmd { did = append(did, "accepts "+what); return nil }
	}
	watch()
	for _, msg := range keysOf(read) {
		for _, d := range hangs {
			clock = clock.Add(d)
		}
		_, cmd := m.Update(msg)
		m.drawn()
		if md := m.modal; md != seen {
			if seen = md; md != nil && md.kind == "busy" {
				did = append(did, "starts "+md.title)
			}
			watch()
		}
		did = append(did, runs(cmd)...)
		if m.over {
			return append(did, "ends the menu")
		}
	}
	return did
}

// runs names the programs that a command hands the terminal to.
func runs(cmd tea.Cmd) (names []string) {
	if cmd == nil {
		return nil
	}
	name := runtime.FuncForPC(reflect.ValueOf(cmd).Pointer()).Name()
	switch {
	case strings.Contains(name, "compactCmds"):
		if all, ok := cmd().(tea.BatchMsg); ok {
			for _, c := range all {
				names = append(names, runs(c)...)
			}
		}
	case strings.Contains(name, "Exec"), strings.Contains(name, "plainScreen"):
		names = append(names, "hands the terminal over")
	}
	return names
}

// keysOf are the messages that Bubble Tea makes of a text which is there at once.
func keysOf(read string) (msgs []tea.Msg) {
	key := "keys " + read
	if had, ok := keysMade[key]; ok {
		return had
	}
	const end = "\x1c" // Ctrl+\, which no test sends
	p := tea.NewProgram(typist{&msgs}, tea.WithInput(io.MultiReader(bytes.NewReader([]byte(read)), strings.NewReader(end))), tea.WithOutput(io.Discard), tea.WithoutSignalHandler(), tea.WithoutRenderer())
	if _, err := p.Run(); err != nil {
		panic(fmt.Sprintf("%q: %v", read, err))
	}
	keysMade[key] = slices.Clone(msgs)
	return msgs
}

var keysMade = map[string][]tea.Msg{}

type typist struct{ heard *[]tea.Msg }

func (e typist) Init() tea.Cmd { return nil }
func (e typist) View() string  { return "" }
func (e typist) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch k := msg.(type) {
	case tea.KeyMsg:
		if k.Type == tea.KeyCtrlBackslash {
			return e, tea.Quit
		}
		*e.heard = append(*e.heard, msg)
	case tea.MouseMsg:
		*e.heard = append(*e.heard, msg)
	}
	return e, nil
}
