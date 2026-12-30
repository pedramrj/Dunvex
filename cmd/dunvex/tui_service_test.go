package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// The Service section on a server that exists only in the test: there is no
// systemd, and nothing is downloaded.

// fakeServer stands behind a menu.
type fakeServer struct {
	did   []string         // what the menu did to it, in order
	fails map[string]error // what does not work there: a program, or a command
	fresh bool             // it has the right programs already
}

func (s *fakeServer) behind(m *model) {
	m.shell = func(name string, args ...string) (string, error) {
		c := name + " " + strings.Join(args, " ")
		s.did = append(s.did, c)
		return "", s.fails[c]
	}
	m.programs = nil
	for i, p := range corePrograms {
		p.install = func(bin string) (string, error) {
			if err := s.fails[p.name]; err != nil {
				return "", err
			}
			if !s.fresh {
				s.did = append(s.did, p.name)
				os.MkdirAll(bin, 0o755)
				os.WriteFile(filepath.Join(bin, p.name), []byte(fmt.Sprint(len(s.did), time.Now())), 0o755)
			}
			return fmt.Sprintf("%d.0", i+1), nil
		}
		m.programs = append(m.programs, p)
	}
}

// squeeze takes the spaces and frames out of a text: a message goes on in the
// next row wherever there is no room.
func squeeze(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(s, "│", " ")), "")
}

// said is what the message on the screen says, squeezed.
func said(t *testing.T, m *model) string {
	t.Helper()
	rows := screenOf(t, m)
	if !m.phone() { // a box over the page: drawn without the page here
		rows = strings.Split(ansi.Strip(m.drawToast(strings.Repeat("\n", m.h-1))), "\n")
	}
	return squeeze(strings.Join(rows, " "))
}

// "Update cores" never stops the service. An owner who reaches the server
// through his own VPN is cut off by the stop, a phone loses its connection in
// the minutes of the downloads, and the menu ends with the connection: then
// nobody starts the service again. A restart is finished by systemd.
func TestUpdateCoresNeverStopsTheService(t *testing.T) {
	menu := phoneMenus(t)
	why := errors.New(`Get "https://api.example.com/releases/latest": dial tcp: lookup api.example.com on 127.0.0.53:53: no such host`)
	restart := "systemctl restart dunvex"
	for _, c := range []struct {
		name  string
		fails map[string]error
		did   []string
		says  string
	}{
		{"all of it works", nil,
			[]string{"Xray", "sing-box", "Telegram proxy", "AmneziaWG", "Mieru", "TrustTunnel", restart},
			"done Xray 1.0 · sing-box 2.0"},
		{"they are the right ones already", nil, nil, // nobody is cut off for nothing
			"done Xray 1.0 · sing-box 2.0 · in use already"},
		{"the first download fails", map[string]error{"Xray": why}, nil,
			"failed Xray not updated, nothing was stopped: " + why.Error()},
		{"the second one fails", map[string]error{"sing-box": why}, []string{"Xray"},
			"failed sing-box not updated, nothing was stopped: " + why.Error() + "; the next restart uses Xray 1.0"},
		{"some fail that not everybody needs", map[string]error{"AmneziaWG": why, "TrustTunnel": why},
			[]string{"Xray", "sing-box", "Telegram proxy", "Mieru", restart},
			"done Xray 1.0 · sing-box 2.0 · not updated: AmneziaWG, TrustTunnel"},
		{"the restart fails", map[string]error{restart: errors.New("exit status 5: Unit dunvex.service not found.")},
			[]string{"Xray", "sing-box", "Telegram proxy", "AmneziaWG", "Mieru", "TrustTunnel", restart},
			"failed exit status 5: Unit dunvex.service not found."},
	} {
		for _, size := range [][2]int{{40, 22}, {80, 24}, {140, 42}} {
			t.Run(fmt.Sprintf("%s, %dx%d", c.name, size[0], size[1]), func(t *testing.T) {
				m, s := menu(size[0], size[1]), fakeServer{fails: c.fails, fresh: strings.HasSuffix(c.says, "already")}
				s.behind(m)
				finish(t, m, press(m, "8", "c"))
				if !slices.Equal(s.did, c.did) {
					t.Errorf("the menu did:\n  %s\nwant:\n  %s", strings.Join(s.did, "\n  "), strings.Join(c.did, "\n  "))
				}
				word := "done "
				if m.toastErr {
					word = "failed "
				}
				if got := word + m.toast; got != c.says {
					t.Errorf("the message: %s\nwant: %s", got, c.says)
				}
				if got := said(t, m); !strings.Contains(got, squeeze(c.says)) {
					t.Errorf("on the screen: %s\nwant: %s", got, squeeze(c.says))
				}
			})
		}
	}
}

// Until that restart a core runs on from its old file, and Linux says so in its
// path. It is not a core that stopped.
func TestCoreThatRunsFromItsOldFile(t *testing.T) {
	m := sampleMenu(t, 2)
	_, bin, _ := paths(m.home)
	m.running = func(path string) bool { return path == filepath.Join(bin, "xray")+" (deleted)" }
	m.Update(m.snapCmd()())
	if !m.snap.xray || m.snap.sbox {
		t.Errorf("Xray runs from its old file and sing-box does not run; the menu says %v and %v", m.snap.xray, m.snap.sbox)
	}
}

// The line for the update says when a newer version is out, and that the night brings it by itself.
func TestMenuSaysWhatTheNightDoes(t *testing.T) {
	was := Version
	t.Cleanup(func() { Version = was })
	m := sampleMenu(t, 2)
	is := func(what, want string) {
		t.Helper()
		m.Update(m.snapCmd()())
		if got := m.serviceDesc(serviceActions[1])[0]; got != want {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}
	const usual = "download the latest release"
	Version = "v1.47.0"
	is("the panel has not looked yet", usual)
	m.st.SetSetting("update_newest", "v1.48.0")
	is("a newer one is out", "v1.48.0 is out · otherwise it comes by itself at 4 in the morning")
	m.st.SetSetting("update_failed", `{"0":{"version":"v1.48.0","why":"xray does not run"}}`)
	is("it did not work here", "v1.48.0 did not work here · the next one comes by itself")
	Version = "v1.48.0"
	is("this is the newest", usual)
	Version = "dev"
	is("a development build", usual)
}

// "Uninstall" fetches the installer: when that fails nothing is removed, and the menu does not say so.
func TestUninstallThatCannotBeFetched(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no bash")
	}
	for name, c := range map[string]struct {
		curl string
		fine bool
	}{
		"no way to GitHub": {"echo 'curl: (6) Could not resolve host' >&2; exit 6", false},
		"it stops":         {"echo 'exit 3'", false},
		"done":             {"echo '[ \"$1\" = uninstall ]'", true},
	} {
		c1 := exec.Command("bash", "-c", "curl() { "+c.curl+"; }; "+uninstallScript)
		got := uninstalled(c1.Run())
		if (got.err == nil) != c.fine || !got.quit {
			t.Errorf("%s: %+v", name, got)
		}
		if !c.fine && !strings.Contains(got.err.Error(), "not removed") {
			t.Errorf("%s: the menu says %q", name, got.err)
		}
	}
}
