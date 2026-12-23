// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later
// Additional terms under section 7 of the license: see NOTICE. The author's credit below is one of them.

package main

// The login menu: like Hiddify's, the Dunvex control centre opens by itself
// when root logs in over SSH. A small script in /etc/profile.d starts it for
// interactive SSH logins only, so scp, sftp, `ssh host command`, su and
// automation never see it, and q in the menu drops to the shell as usual. It
// is on by default; `dunvex login-menu off` turns it off, and that choice
// survives updates (a marker in the Dunvex home).

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// loginMenuScript is where the login hook lives (a var for tests).
var loginMenuScript = "/etc/profile.d/dunvex.sh"

func loginMenuOffMarker(home string) string { return filepath.Join(home, "login-menu-off") }

// shQuote quotes s for a POSIX shell.
func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// loginMenuBody is the profile.d script that opens the menu with this binary
// and home. DUNVEX_NO_MENU keeps a shell started from inside the menu (or by
// hand) from opening it again; tmux and screen sessions are left alone.
func loginMenuBody(bin, home string) []byte {
	return []byte(`# Dunvex (by Pedram): opens the Dunvex control centre when root logs in over SSH.
# Press q in the menu to reach the shell. Turn it off: dunvex login-menu off
if [ -n "${SSH_TTY:-}" ] && [ -z "${DUNVEX_NO_MENU:-}${TMUX:-}${STY:-}" ] && [ "$(id -u)" = 0 ] && [ -t 0 ] && [ -t 1 ] && [ -x ` + shQuote(bin) + ` ]; then
  case $- in
    *i*) DUNVEX_NO_MENU=1 ` + shQuote(bin) + ` --home ` + shQuote(home) + ` menu ;;
  esac
fi
`)
}

// loginMenuSupported reports whether this system has a profile.d to hook.
func loginMenuSupported() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	fi, err := os.Stat(filepath.Dir(loginMenuScript))
	return err == nil && fi.IsDir()
}

// loginMenuOn writes the login hook and forgets an earlier "off".
func loginMenuOn(home string) error {
	if !loginMenuSupported() {
		return errors.New("this system has no /etc/profile.d to open the menu from")
	}
	bin, err := os.Executable()
	if err != nil {
		return err
	}
	if p, err := filepath.EvalSymlinks(bin); err == nil {
		bin = p
	}
	abs, err := filepath.Abs(home)
	if err != nil {
		return err
	}
	body := loginMenuBody(bin, abs)
	if old, err := os.ReadFile(loginMenuScript); err != nil || !bytes.Equal(old, body) {
		if err := os.WriteFile(loginMenuScript, body, 0o644); err != nil {
			return err
		}
	}
	os.Chmod(loginMenuScript, 0o644) // every user's shell reads it, also when a strict umask wrote it
	if err := os.Remove(loginMenuOffMarker(home)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// loginMenuOff removes the login hook and remembers the choice.
func loginMenuOff(home string) error {
	if err := os.Remove(loginMenuScript); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.WriteFile(loginMenuOffMarker(home), []byte("the menu does not open at SSH login (dunvex login-menu on)\n"), 0o600)
}

// loginMenuIsOn reports whether the hook is in place.
func loginMenuIsOn() bool {
	b, err := os.ReadFile(loginMenuScript)
	return err == nil && bytes.Contains(b, []byte("Dunvex"))
}

// ensureLoginMenu puts the hook in place when the service starts, unless the
// owner turned it off: new installs get it, and so do updated ones.
func ensureLoginMenu(home string) {
	if !loginMenuSupported() || os.Geteuid() != 0 {
		return
	}
	if _, err := os.Stat(loginMenuOffMarker(home)); err == nil {
		return
	}
	if err := loginMenuOn(home); err != nil {
		log.Printf("login menu: %v", err)
	}
}

// loginMenuCmd is `dunvex login-menu [on|off|status]`.
func loginMenuCmd(home string, args []string) error {
	what := "status"
	if len(args) > 0 {
		what = args[0]
	}
	switch what {
	case "on":
		if err := loginMenuOn(home); err != nil {
			return err
		}
		fmt.Println("On: the Dunvex menu opens when root logs in over SSH (press q in it for the shell).")
	case "off":
		if err := loginMenuOff(home); err != nil {
			return err
		}
		fmt.Println("Off: SSH logins go straight to the shell. Open the menu any time with: dunvex menu")
	case "status":
		if loginMenuIsOn() {
			fmt.Println("on: the Dunvex menu opens when root logs in over SSH (dunvex login-menu off to stop it)")
		} else {
			fmt.Println("off: SSH logins go straight to the shell (dunvex login-menu on to open the menu there)")
		}
	default:
		return errors.New("usage: dunvex login-menu [on|off|status]")
	}
	return nil
}
