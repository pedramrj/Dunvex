package main

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// A line that hung delivers what was typed in the meantime at once, a phone
// keyboard can write a whole word at once, and not every terminal marks what is
// pasted. Bubble Tea makes one message of all letters of a read.

// Each of them is a key of its own.
func TestLettersInOneReadAreKeys(t *testing.T) {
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

// Nobody has read a question that one letter of a read opens, so the others do
// not answer it. And what comes after q was typed for the shell.
func TestLettersInOneReadAnswerNothing(t *testing.T) {
	for name, menu := range eitherMenu(t) {
		m := menu()
		if inOneRead(m, "8xy"); m.modal == nil || m.modal.kind != "confirm" || m.modal.choice != 0 {
			t.Errorf("%s: 8xy leads to %+v, not to the question", name, m.modal)
		}
		if cmd := press(m, "y"); m.modal != nil || cmd == nil { // which would uninstall it: it is not run here
			t.Errorf("%s: y does not answer the question: %+v", name, m.modal)
		}
		m = menu()
		press(m, "2", "enter")
		if inOneRead(m, "xy"); m.modal == nil || m.modal.kind != "confirm" {
			t.Errorf("%s: xy leads to %+v, not to the question", name, m.modal)
		}
		m = menu()
		cmd := inOneRead(m, "q8r")
		if cmd == nil {
			t.Fatalf("%s: q8r does not quit", name)
		}
		if _, ok := cmd().(tea.QuitMsg); !ok || m.sec != secDash || m.modal != nil {
			t.Errorf("%s: q8r leads to section %d and %+v", name, m.sec, m.modal)
		}
		if press(m, "8", "r"); m.sec != secDash || m.modal != nil {
			t.Errorf("%s: after q the keys lead to section %d and %+v", name, m.sec, m.modal)
		}
	}
}

// eitherMenu are the menu beside its column and the one on a phone.
func eitherMenu(t *testing.T) map[string]func() *model {
	wide, phone := wideMenus(t), phoneMenus(t)
	return map[string]func() *model{"80x24": func() *model { return wide(80, 24) }, "40x22": func() *model { return phone(40, 22) }}
}
