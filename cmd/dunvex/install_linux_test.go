//go:build linux

package main

import (
	"crypto/ed25519"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"

	"golang.org/x/sys/unix"

	"github.com/pedramrj/dunvex/internal/release"
)

// A first installation has the whole screen: its steps, the code at work, what
// the commands print and what fails, in red. These tests run install.sh as it
// is, on a terminal of a phone's or a computer's size, in a small world of its
// own: every program it calls is a stand-in, and every path is in a folder of
// the test.

// conPrograms are the stand-ins. The dunvex one says what the real one says to
// the screen (see internal/show), and leaves the page with the login data.
var conPrograms = map[string]string{
	"id":           `[ "$1" = -un ] && echo root || echo 0`,
	"hostname":     `echo istanbul`,
	"nproc":        `echo 2`,
	"sysctl":       `:`,
	"openssl":      `exec /usr/bin/openssl "$@"`,
	"iptables":     `:`,
	"ufw":          `exit 1`,
	"firewall-cmd": `exit 1`,
	"runuser":      `echo "runuser $*" >>"$W/calls"; case "$*" in *'SHOW archive_command'*) cat "$W/archives" 2>/dev/null ;; esac`,
	"systemctl":    `echo "systemctl $*" >>"$W/calls"`,
	"mktemp":       `[[ " ${FAIL:-} " != *" tmp "* ]] || [ "$1" != -d ] || { echo "mktemp: failed to create directory: No space left on device" >&2; exit 1; }; exec /usr/bin/mktemp "$@"`,
	"head":         `[[ " ${FAIL:-} " != *" full "* ]] || [ "$1" != -c ] || { echo "head: write error: No space left on device" >&2; exit 1; }; exec /usr/bin/head "$@"`,
	"curl": `
T=$W/dunvex-linux-$A.tar.gz; o="" u=""
for a in "$@"; do [ "${p:-}" = -o ] && o=$a; p=$a; u=$a; done
case " $* " in *" -fsSIL "*) printf 'HTTP/2 200\r\ncontent-length: %s\r\n' "$(stat -c %s "$T")"; exit 0 ;; esac
case $u in
*api.github.com*) echo '  "tag_name": "v1.47.0",' ;;
*RELEASE-LIST.txt*) cp "$W/${u##*/}" "$o" ;;
*.sha256) (cd "$W" && sha256sum "${T##*/}") >"$o" ;;
*) head -c 2000 "$T" >"$o"; sleep 0.4; cp "$T" "$o" ;;
esac`,
	"dunvex": `
say() { [ "${DUNVEX_SHOW:-}" != 1 ] || printf '\x1e%s\n' "$@" >&2; }
fails() { [[ " ${FAIL:-} " == *" $1 "* ]]; }
case $1 in
version) echo "Dunvex v1.47.0" ;;
db)
  if [ "$2" = backup ]; then
    echo "dunvex db backup" >>"$W/calls"
    if fails backup; then echo "pg_dump: error: connection to server failed" >&2; exit 1; fi
    echo dump >"$3"; exit 0
  fi
  umask >"$W/umask"
  echo "• Installing PostgreSQL ..."
  say '@ pglocal.go InstallPackages' '| func InstallPackages(role string, out io.Writer) error {' '|   return Apt("install", "postgresql")' '| }'
  say '+ pglocal.go Later' '| func Later() {' '|   if written := "` + conLater + `"; len(written) > 0 {' '|     return' '|   }' '| }'
  say '$ apt-get -y -q install postgresql'
  sleep 0.3
  for i in $(seq 60); do echo "Get:$i http://archive.example/ubuntu noble/main amd64 package-$i amd64 1.$i-1ubuntu0.1 [$i kB]"; done
  sleep 0.5
  if fails lock; then echo "E: Could not get lock /var/lib/dpkg/lock-frontend. It is held by process 1234 (unattended-upgr)"; exit 1; fi
  sleep "${SLOW:-0.5}"
  echo "• Tuning PostgreSQL 17 for a panel (3911 MB of memory) ..."
  echo "• TimescaleDB for the analytics series ..."
  sleep 0.4
  if fails timescale; then echo "  ! TimescaleDB is not installed: 503 Service Unavailable"; else echo "  ✓ TimescaleDB 2.32.3"; fi
  echo "• Point-in-time recovery (pgBackRest, WAL archiving) ..."
  sleep 0.4
  echo "  ✓ every change archived (at most 5m0s later), a full backup weekly and a differential daily, in /var/lib/pgbackrest"
  echo "  ✓ PostgreSQL 17 on 127.0.0.1:5432, database and user dunvex, a new password in db.dsn (root only)"
  touch "$W/db-done" "$DUNVEX_HOME/db.dsn"
  ;;
node)
  if [ "$2" = init ] && ! printf '%s\n' "${@:3}" >"$W/args"; then exit 1; fi
  if [ "$2" = serve ] || [ -e "$W/owner" ]; then echo "This node is paired with a panel."; exit 0; fi
  printf '    Agent:     198.51.100.7:62050\n    Token:     %s\n' '` + conToken + `'
  ;;
info)
  printf '    Panel:     %s\n' '` + instPanel + `'
  if [ -e "$W/owner" ]; then echo "    Username:  owner"; else printf '    Setup:     %s\n' '` + instLink + `'; fi
  ;;
setup)
  printf '%s\n' "${@:2}" >"$W/args"
  for c in Xray-core sing-box "mtg (Telegram proxy)" "amneziawg-go (AmneziaWG)" "mita (Mieru)" "the TrustTunnel endpoint" "GeoIP country data"; do
    echo "• Downloading $c ..."
    say '> GET https://github.com/someone/something/releases/download/v1.2.3/'"${c%% *}"'-linux-64.zip' '% 1000000 9000000'
    sleep 0.15
    say '% 9000000 9000000'
    n=${c%% *}; case $c in Xray*) n=Xray ;; *Trust*) n=trusttunnel ;; esac
    if fails "$n"; then echo "  ! $n: 503 Service Unavailable"; else echo "  ✓ $n 1.2.3"; fi
  done
  echo "• Turning on the protocols that need no domain ..."
  echo "  ✓ starter inbounds: 5 protocols (port 443) + AmneziaWG (port 42738) + Mieru (port 26915) + xICMP"
  printf '    Panel:     %s\n    Setup:     %s\n    Username:  (you choose it on the first visit)\n    Password:  %s\n' '` + instPanel + `' '` + instLink + `' '` + conSecret + `'
  ;;
qr) printf '\e[38;5;16;48;5;231m%s\e[0m\n' "▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀" ;;
esac`,
}

const (
	conSecret = "correct-horse-battery"
	conToken  = "dvxnode1.c3RhbmQtaW4tdG9rZW4"
	conLater  = "this is written while the work lasts"
)

// conWorld makes the folder with the installer and everything it finds.
func conWorld(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	put := func(name, text string, mode os.FileMode) {
		p := filepath.Join(dir, name)
		if err := errors.Join(os.MkdirAll(filepath.Dir(p), 0o755), os.WriteFile(p, []byte(text), mode)); err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile("../../install.sh")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	for _, c := range [][2]string{
		{`HOME_DIR="/usr/local/dunvex"`, `HOME_DIR="` + dir + `/home"`},
		{`BIN="/usr/local/bin/dunvex"`, `BIN="` + dir + `/bin/dunvex"`},
		{`UNIT="/etc/systemd/system/dunvex.service"`, `UNIT="` + dir + `/dunvex.service"`},
		{`/tmp/dunvex-install`, dir + `/tmp/dunvex-install`},
		{`/etc/sysctl.d/99-dunvex.conf`, dir + `/sysctl.conf`},
		{`/etc/profile.d/dunvex.sh`, dir + `/profile.sh`},
		{`/root/dunvex-backup`, dir + `/dunvex-backup`},
		{`/etc/os-release`, dir + `/os-release`},
	} {
		if !strings.Contains(src, c[0]) {
			t.Fatalf("install.sh has no %s any more", c[0])
		}
		src = strings.ReplaceAll(src, c[0], c[1])
	}
	key, signer := instKey(t)
	put("install.sh", regexp.MustCompile("(?m)^SIGNERS=.*$").ReplaceAllLiteralString(src, `SIGNERS=("`+signer+`")`), 0o755)
	put("os-release", "ID=ubuntu\nVERSION_ID=\"24.04\"\nPRETTY_NAME=\"Ubuntu 24.04.5 LTS\"\n", 0o644)
	put("tmp/.keep", "", 0o644)
	put("bin/.keep", "", 0o644)
	head := "#!/bin/bash\nW='" + dir + "'; case $(uname -m) in aarch64) A=arm64 ;; *) A=amd64 ;; esac\n"
	for name, text := range conPrograms {
		if name == "dunvex" {
			put(name, head+text+"\n", 0o755)
		} else {
			put("fake/"+name, head+text+"\n", 0o755)
		}
	}
	arch := "amd64"
	if out, _ := exec.Command("uname", "-m").Output(); strings.TrimSpace(string(out)) == "aarch64" {
		arch = "arm64"
	}
	name := "dunvex-linux-" + arch + ".tar.gz"
	if out, err := exec.Command("tar", "-C", dir, "-czf", filepath.Join(dir, name), "dunvex").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	archive, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	list := instList("v1.47.0", name, archive)
	put(release.ListName, string(list), 0o644)
	put(release.SigName, string(ed25519.Sign(key, list)), 0o644)
	return dir
}

// conTerm is a terminal: what is on it, and what must never happen on it.
type conTerm struct {
	w, h       int
	main, full []([]rune) // the normal screen with all that scrolled away, and the one that the installer opens
	on         bool       // that one is shown
	r, c       int
	past       bool // the last column is written: the next letter would start a new line
	hidden     bool // the cursor
	rest       string
	raw        strings.Builder // all that was written to the whole screen
	last       string          // how it looked when it closed
	seen       map[string]bool // the words that were looked for and were there at some time
	wrong      []string
	asked      int  // how often it was asked whether it is there
	between    bool // the window has just got another size: the picture on its way is still the old one
}

var conSeq = regexp.MustCompile(`^\x1b\[([?0-9;]*)([A-Za-z])`)

func (s *conTerm) row(r int) []rune {
	g := &s.main
	if s.on {
		g = &s.full
	}
	for len(*g) <= r {
		*g = append(*g, nil)
	}
	for len((*g)[r]) < s.w {
		(*g)[r] = append((*g)[r], ' ')
	}
	return (*g)[r]
}

func (s *conTerm) text() string {
	g, lines := s.main, []string{}
	if s.on {
		g = s.full
	}
	for _, r := range g {
		lines = append(lines, strings.TrimRight(string(r), " "))
	}
	return strings.Join(lines, "\n")
}

func (s *conTerm) bad(format string, args ...any) {
	if len(s.wrong) < 5 && !s.between {
		s.wrong = append(s.wrong, fmt.Sprintf(format, args...))
	}
}

// feed takes what came from the installer, and returns how many questions
// ("are you there?") were in it.
func (s *conTerm) feed(text string) (asked int) {
	text = s.rest + text
	s.rest = ""
	if s.on {
		s.raw.WriteString(text)
	}
	for len(text) > 0 {
		if text[0] == '\x1b' {
			m := conSeq.FindStringSubmatch(text)
			if m == nil {
				if len(text) > 24 {
					s.bad("a sequence that this terminal does not know: %q", text[:24])
					text = text[1:]
					continue
				}
				s.rest = text // the rest of it is still to come
				return asked
			}
			text = text[len(m[0]):]
			n := []int{}
			for _, p := range strings.Split(strings.TrimPrefix(m[1], "?"), ";") {
				v, _ := strconv.Atoi(p)
				n = append(n, v)
			}
			switch m[2] {
			case "m":
			case "n":
				asked++
				s.asked++
			case "H":
				if m[1] == "" {
					n = []int{1, 1}
				}
				if len(n) < 2 || n[0] < 1 || n[1] < 1 || n[0] > s.h || n[1] > s.w {
					s.bad("a place outside of %dx%d: %q", s.w, s.h, m[1])
					continue
				}
				s.r, s.c, s.past = n[0]-1, n[1]-1, false
			case "A":
				s.r, s.past = max(0, s.r-max(1, n[0])), false
			case "K":
				row := s.row(s.r)
				for i := s.c; i < len(row); i++ {
					row[i] = ' '
				}
			case "J":
				if s.between = false; s.on {
					if now := s.text(); strings.TrimSpace(now) != "" {
						s.last = now
					}
					s.full = nil
				}
			case "h", "l":
				switch n[0] {
				case 25:
					s.hidden = m[2] == "l"
				case 1049:
					if s.on && m[2] == "l" && strings.TrimSpace(s.text()) != "" {
						s.bad("its last picture stays on a terminal without a second screen")
					}
					s.on, s.past = m[2] == "h", false
					if s.on {
						s.full = nil
						s.raw.WriteString(text)
					} else {
						s.r, s.c = max(0, len(s.main)-1), 0
					}
				}
			default:
				s.bad("a sequence that this terminal does not know: %q", m[0])
			}
			continue
		}
		if !utf8.FullRuneInString(text) {
			s.rest = text
			return asked
		}
		ch, k := utf8.DecodeRuneInString(text)
		text = text[k:]
		switch {
		case ch == '\r':
			s.c, s.past = 0, false
		case ch == '\n':
			s.past = false
			if s.r++; s.on && s.r >= s.h {
				s.bad("the picture scrolls")
				s.r = s.h - 1
			}
		case ch < ' ':
		default:
			if s.past {
				if s.on {
					s.bad("row %d is written past its end, at %q", s.r+1, ch)
				}
				s.past, s.c = false, 0
				if s.r++; s.on {
					s.r = min(s.r, s.h-1)
				}
			}
			s.row(s.r)[s.c] = ch
			if s.c++; s.c == s.w {
				s.c, s.past = s.w-1, true
			}
		}
	}
	return asked
}

// conRun is one installation to its end.
type conRun struct {
	w, h   int
	args   []string
	env    []string
	key    bool                      // a key is pressed at once: no pauses for the eye
	mute   bool                      // the terminal never answers
	late   time.Duration             // its answers take this long
	untold bool                      // no signal says that the connection is broken
	strict bool                      // the shell keeps new files to their owner
	words  []string                  // looked for on the whole screen while it is there
	during func(s *conTerm, tty int) // asked after every piece
}

// conInstall runs the installer on a terminal and returns that terminal and how
// the installer ended. The connection breaks when during closes the terminal.
func conInstall(t *testing.T, dir string, o conRun) (*conTerm, error) {
	t.Helper()
	tty, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Skip("no terminals here: ", err)
	}
	open := true
	defer func() {
		if open {
			unix.Close(tty)
		}
	}()
	n, err := unix.IoctlGetInt(tty, unix.TIOCGPTN)
	if err = errors.Join(err, unix.IoctlSetPointerInt(tty, unix.TIOCSPTLCK, 0),
		unix.IoctlSetWinsize(tty, unix.TIOCSWINSZ, &unix.Winsize{Row: uint16(o.h), Col: uint16(o.w)})); err != nil {
		t.Fatal(err)
	}
	line, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	before, err := unix.IoctlGetTermios(int(line.Fd()), unix.TCGETS)
	if err != nil {
		t.Fatal(err)
	}
	c := exec.Command("bash", append([]string{filepath.Join(dir, "install.sh")}, o.args...)...)
	if o.untold {
		c.Args = append([]string{"bash", "-c", `trap '' HUP; exec bash "$0" "$@"`}, c.Args[1:]...)
	}
	if o.strict {
		c.Args = append([]string{"bash", "-c", `umask 077; exec bash "$0" "$@"`}, c.Args[1:]...)
	}
	c.Stdin, c.Stdout, c.Stderr = line, line, line
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	c.Env = append(append(os.Environ(), "PATH="+dir+"/fake:"+os.Getenv("PATH"), "TERM=xterm-256color", "LC_ALL=C.UTF-8",
		"TMPDIR="+dir+"/tmp", "DUNVEX_DB=", "DUNVEX_PLAIN=", "NO_COLOR=", "DUNVEX_VERSION=", "DUNVEX_GITHUB_PROXY=", "COLUMNS=", "LINES="), o.env...)
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { ended <- c.Wait() }()

	s := &conTerm{w: o.w, h: o.h, seen: map[string]bool{}}
	buf, over, limit := make([]byte, 1<<16), false, time.Now().Add(2*time.Minute)
	var due []time.Time // the answers on their way
	if o.key {
		unix.Write(tty, []byte("x"))
	}
	for !over && time.Now().Before(limit) {
		select {
		case err = <-ended:
			over = true // what it wrote last is still to be read
			line.Close()
		default:
		}
		for {
			for ; len(due) > 0 && !time.Now().Before(due[0]); due = due[1:] {
				unix.Write(tty, []byte("\x1b[0n"))
			}
			fds := []unix.PollFd{{Fd: int32(tty), Events: unix.POLLIN}}
			if k, _ := unix.Poll(fds, 20); k <= 0 || fds[0].Revents&unix.POLLIN == 0 {
				break
			}
			k, _ := unix.Read(tty, buf)
			if k <= 0 {
				break
			}
			for asked := s.feed(string(buf[:k])); asked > 0 && !o.mute; asked-- {
				due = append(due, time.Now().Add(o.late))
			}
			if now := s.text(); s.on {
				for _, w := range o.words {
					s.seen[w] = s.seen[w] || strings.Contains(now, w)
				}
			}
			if o.during != nil {
				o.during(s, tty)
				if _, err := unix.IoctlGetInt(tty, unix.TIOCGPTN); err != nil { // the connection is broken
					open = false
					line.Close()
					select {
					case err = <-ended:
						return s, err
					case <-time.After(30 * time.Second):
						t.Fatal("the installer does not end when its connection breaks")
					}
				}
			}
		}
	}
	if !over {
		all, _ := exec.Command("ps", "-eo", "pid,ppid,stat,wchan:24,etime,args").Output() // what it waits for
		var mine []string
		for _, l := range strings.Split(string(all), "\n") {
			if strings.Contains(l, dir) || strings.Contains(l, fmt.Sprint(" ", c.Process.Pid, " ")) {
				mine = append(mine, l)
			}
		}
		c.Process.Kill()
		t.Fatalf("no end after two minutes; the screen shows\n%s\nand these run\n%s", s.text(), strings.Join(mine, "\n"))
	}
	line, lerr := os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|syscall.O_NOCTTY, 0)
	if lerr == nil {
		if after, err := unix.IoctlGetTermios(int(line.Fd()), unix.TCGETS); err == nil && *after != *before {
			t.Error("the terminal is not as it was: a shell would not show what is typed")
		}
		line.Close()
	}
	if s.on || s.hidden {
		t.Errorf("the terminal stays on the installer's screen (%v) or without a cursor (%v)", s.on, s.hidden)
	}
	for _, w := range s.wrong {
		t.Errorf("at %dx%d: %s", o.w, o.h, w)
	}
	conLeft(t, dir)
	return s, err
}

// hangUp breaks the connection as the login shell of an SSH session sees it: everything that runs there is told so.
func hangUp(tty int) {
	if group, err := unix.IoctlGetInt(tty, unix.TIOCGPGRP); err == nil && group > 1 {
		unix.Kill(-group, unix.SIGHUP)
	}
	unix.Close(tty)
}

// conLeft reports files that an installation has forgotten.
func conLeft(t *testing.T, dir string) {
	t.Helper()
	if left, _ := filepath.Glob(filepath.Join(dir, "tmp", "[^.]*")); len(left) > 0 {
		t.Errorf("files stay behind: %v", left)
	}
}

// conCode is what the installer ended with.
func conCode(err error) int {
	var end *exec.ExitError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &end):
		return end.ExitCode()
	}
	return -1
}

// conMust reports what of these words is missing on a screen.
func conMust(t *testing.T, where, screen string, words ...string) {
	t.Helper()
	for _, w := range words {
		if !strings.Contains(screen, w) {
			t.Errorf("%s: %q is not there:\n%s", where, w, screen)
			return
		}
	}
}

var conSteps = []string{"PROBE", "RELEASE", "FETCH", "VERIFY", "UNPACK", "DB", "CORES", "TUNE", "SHIELD", "SERVICE"}

func conDone(steps ...string) (all []string) {
	for _, s := range steps {
		all = append(all, "✔ "+s)
	}
	return all
}

// On every screen that is large enough, the whole installation is to be seen:
// nothing runs over an edge, all steps end green, and the login data stay off
// the screen until it closes.
func TestInstallerConsoleOnEveryScreen(t *testing.T) {
	t.Parallel()
	for _, c := range []conRun{
		{w: 36, h: 16, mute: true},
		{w: 38, h: 18, key: true},
		{w: 40, h: 30},
		{w: 46, h: 20},
		{w: 46, h: 34},
		{w: 60, h: 18, key: true},
		{w: 76, h: 24},
		{w: 80, h: 24, key: true, mute: true},
		{w: 104, h: 18},
		{w: 120, h: 36},
		{w: 200, h: 60, key: true},
	} {
		t.Run(fmt.Sprintf("%dx%d", c.w, c.h), func(t *testing.T) {
			t.Parallel()
			c.words = []string{"apt-get", "InstallPackages", "Get:60 noble/main", "Xray", "POWERED BY PEDRAM", "P O W E R E D   B Y   P E D R A M"}
			s, err := conInstall(t, conWorld(t), c)
			if err != nil {
				t.Fatalf("%v\n%s", err, s.text())
			}
			conMust(t, "at the end", s.last, append(conDone(conSteps...), "100%", "10/10", "Dunvex is online")...)
			if !strings.Contains(s.last, "ACCESS GRANTED") && !strings.Contains(s.last, "A C C E S S   G R A N T E D") {
				t.Errorf("no last word:\n%s", s.last)
			}
			for i, w := range c.words[:4] {
				if !s.seen[w] && (i > 0 || c.h > 20) { // where code and output share one place, the command goes by fast
					t.Errorf("%q was never on the screen", w)
				}
			}
			if !s.seen[c.words[4]] && !s.seen[c.words[5]] {
				t.Error("nobody's name is below the logo")
			}
			if raw := s.raw.String(); strings.Contains(raw, "/setup/") || strings.Contains(raw, conSecret) {
				t.Error("the login data were on the screen")
			}
			after := s.text()
			conMust(t, "afterwards", after, "ACCESS GRANTED", instPanel, "dunvex menu")
			for _, step := range conSteps {
				if !strings.Contains(after, step) {
					t.Errorf("the step %s is not in what stays:\n%s", step, after)
				}
			}
		})
	}
}

// A window with more rows than the opening has code for: it writes two lines at
// a time, and their number may be even or odd.
func TestInstallerConsoleOnAHighWindow(t *testing.T) {
	t.Parallel()
	for _, more := range []string{"", "  :\n"} {
		t.Run(fmt.Sprintf("%d more", len(more)), func(t *testing.T) {
			t.Parallel()
			dir := conWorld(t)
			b, _ := os.ReadFile(filepath.Join(dir, "install.sh"))
			os.WriteFile(filepath.Join(dir, "install.sh"), []byte(strings.Replace(string(b), "\ndo_install() {\n", "\ndo_install() {\n"+more, 1)), 0o755)
			s, err := conInstall(t, dir, conRun{w: 130, h: 150})
			if err != nil {
				t.Fatalf("%v\n%s", err, s.text())
			}
			conMust(t, "afterwards", s.text(), "ACCESS GRANTED", instPanel)
		})
	}
}

// What does not work is red, with its reason, and stays in what the terminal
// keeps. The installation goes on without a part, and stops at a step.
func TestInstallerConsoleShowsWhatFails(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{36, 16}, {46, 24}, {46, 34}, {120, 36}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			t.Parallel()
			t.Run("a part", func(t *testing.T) {
				t.Parallel()
				s, err := conInstall(t, conWorld(t), conRun{w: size[0], h: size[1], env: []string{"FAIL=mtg timescale"}, key: true})
				if err != nil {
					t.Fatalf("%v\n%s", err, s.text())
				}
				conMust(t, "at the end", s.last, "✔ PROBE", "✖ DB", "✖ CORES", "✔ SERVICE", "2 parts are missing")
				conMust(t, "afterwards", strings.Join(strings.Fields(s.text()), " "), "✖ TimescaleDB is not installed: 503 Service Unavailable", "✖ mtg: 503 Service Unavailable",
					"✖ missing: mtg", "dunvex core install", "ACCESS GRANTED")
			})
			t.Run("a step", func(t *testing.T) {
				t.Parallel()
				s, err := conInstall(t, conWorld(t), conRun{w: size[0], h: size[1], env: []string{"FAIL=lock"}, key: true})
				var end *exec.ExitError
				if !errors.As(err, &end) || end.ExitCode() != 1 {
					t.Fatalf("it ends with %v", err)
				}
				conMust(t, "at the end", s.last, "✔ UNPACK", "✖ DB", "PROBE")
				if !strings.Contains(s.last, "STOPPED") && !strings.Contains(s.last, "S T O P P E D") {
					t.Errorf("no last word:\n%s", s.last)
				}
				after := s.text()
				conMust(t, "afterwards", strings.Join(strings.Fields(after), " "), "database failed", "Could not get lock")
				if strings.Contains(after, "Get:1 ") || strings.Contains(after, "InstallPackages") {
					t.Errorf("more than the last lines of the step stay:\n%s", after)
				}
			})
		})
	}
}

// While a part takes its time the code goes on, and a window that gets another
// size gets another picture.
func TestInstallerConsoleGoesOn(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{46, 34}, {120, 36}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			t.Parallel()
			var turned bool
			s, err := conInstall(t, conWorld(t), conRun{w: size[0], h: size[1], env: []string{"SLOW=9"}, words: []string{"› Later", conLater[:12]},
				during: func(s *conTerm, tty int) {
					if turned || !s.seen["› Later"] || !s.seen[conLater[:12]] {
						return
					}
					turned = true
					s.w, s.h, s.between = 80, 24, true
					s.main, s.full = nil, nil // a terminal lays its lines out again
					unix.IoctlSetWinsize(tty, unix.TIOCSWINSZ, &unix.Winsize{Row: 24, Col: 80})
				}})
			if err != nil {
				t.Fatalf("%v\n%s", err, s.text())
			}
			if !turned {
				t.Fatal("the code stood still while PostgreSQL was installed")
			}
			conMust(t, "at the end", s.last, append(conDone(conSteps...), "100%")...)
		})
	}
}

// A connection that breaks does not break the installation: the step that runs
// goes on to its end, nothing stays behind, and the same command goes on from
// there.
func TestInstallerConsoleLosesItsConnection(t *testing.T) {
	t.Parallel()
	for _, untold := range []bool{false, true} {
		t.Run(fmt.Sprintf("untold %v", untold), func(t *testing.T) {
			t.Parallel()
			conLoses(t, untold)
		})
	}
}

func conLoses(t *testing.T, untold bool) {
	dir := conWorld(t)
	o := conRun{w: 46, h: 34, key: true, untold: untold, env: []string{"SLOW=3"}, words: []string{"Get:60 noble/main"}}
	o.during = func(s *conTerm, tty int) {
		if s.seen[o.words[0]] {
			hangUp(tty)
		}
	}
	if _, err := conInstall(t, dir, o); err == nil {
		t.Error("the installer ended as if everything were done")
	}
	if _, err := os.Stat(filepath.Join(dir, "db-done")); err == nil {
		t.Fatal("the step was over before the connection broke: this shows nothing")
	}
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(dir, "db-done")); err == nil {
			break
		} else if time.Now().After(end) {
			t.Fatal("the database's step ended with the connection")
		}
	}
	conLeft(t, dir)
	s, err := conInstall(t, dir, conRun{w: 46, h: 34, key: true})
	if err != nil {
		t.Fatalf("again: %v\n%s", err, s.text())
	}
	conMust(t, "again", s.last, append(conDone(conSteps...), "100%")...)
}

// Now and then bash does not notice that a command in the background has ended.
// The system knows: what is over but not yet taken away does not run any more.
func TestInstallerSeesThatACommandEnded(t *testing.T) {
	b, err := os.ReadFile("../../install.sh")
	if err != nil {
		t.Fatal(err)
	}
	ask := regexp.MustCompile(`(?s)\nalive\(\) \{.*?\n\}\n`).FindString(string(b))
	if ask == "" {
		t.Fatal("install.sh asks in another way now")
	}
	alive := func(pid int) bool {
		out, err := exec.Command("bash", "-c", "set -euo pipefail"+ask+"if alive "+strconv.Itoa(pid)+"; then echo runs; else echo over; fi").CombinedOutput()
		if s := strings.TrimSpace(string(out)); err != nil || s != "runs" && s != "over" {
			t.Fatalf("%v: %s", err, out)
		}
		return strings.TrimSpace(string(out)) == "runs"
	}
	c := exec.Command("sleep", "60")
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	pid := c.Process.Pid
	if !alive(pid) {
		t.Error("a command that runs is taken for one that is over")
	}
	c.Process.Kill()
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) { // it is over, and nobody has asked how it ended
		if stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid)); err != nil {
			t.Fatal(err)
		} else if strings.Contains(string(stat), ") Z ") {
			break
		} else if time.Now().After(end) {
			t.Fatalf("it does not end: %s", stat)
		}
	}
	if alive(pid) {
		t.Error("the installer would wait for ever for a command that is over")
	}
	c.Wait()
	if alive(pid) {
		t.Error("a command that is gone still runs")
	}
}

// Ctrl+C says where it stopped, and that the same command goes on.
func TestInstallerConsoleIsStopped(t *testing.T) {
	t.Parallel()
	o := conRun{w: 46, h: 34, key: true, env: []string{"SLOW=5"}, words: []string{"Get:60 noble/main"}}
	pressed := false
	o.during = func(s *conTerm, tty int) {
		if !pressed && s.seen[o.words[0]] {
			pressed = true
			unix.Write(tty, []byte{3})
		}
	}
	s, err := conInstall(t, conWorld(t), o)
	var end *exec.ExitError
	if !errors.As(err, &end) || end.ExitCode() != 130 {
		t.Fatalf("it ends with %v", err)
	}
	conMust(t, "afterwards", s.text(), "Stopped at DB", "Run the same command again")
}

// Signals and keys at the wrong moment. A trap that ends the script while it reads brings some
// versions of bash down, and a second Ctrl+C must not break into the closing of the screen.
func TestInstallerConsoleTakesKeysCalmly(t *testing.T) {
	t.Parallel()
	const db, end = "Get:60 noble/main", "Dunvex is online"
	for _, c := range []struct {
		name, at string
		keys     []string
		code     int
		after    string
	}{
		{"Ctrl+C twice", db, []string{"\x03", "\x03"}, 130, "Stopped at DB"},
		{"Ctrl+C in the download", "MB/s", []string{"\x03"}, 130, "Stopped at FETCH"},
		{"Ctrl+C when all is done", end, []string{"\x03", "\x03"}, 0, "ACCESS GRANTED"}, // nothing is left to stop: the login data come at once
		{"Ctrl+S and Ctrl+Z", db, []string{"\x13", "\x1a"}, 0, "ACCESS GRANTED"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			o, n, next := conRun{w: 46, h: 34, key: c.at == db, env: []string{"SLOW=2"}, words: []string{c.at}}, 0, time.Time{}
			o.during = func(s *conTerm, tty int) {
				if s.seen[c.at] && n < len(c.keys) && time.Now().After(next) {
					unix.Write(tty, []byte(c.keys[n]))
					n, next = n+1, time.Now().Add(60*time.Millisecond)
				}
			}
			s, err := conInstall(t, conWorld(t), o)
			if conCode(err) != c.code || n == 0 {
				t.Fatalf("it ends with %v after %d keys:\n%s", err, n, s.text())
			}
			conMust(t, "afterwards", s.text(), c.after)
		})
	}
}

// The window changes its size all the time, as when its edge is dragged or a phone's keyboard comes
// and goes: no step fails because of that.
func TestInstallerConsoleInAMovingWindow(t *testing.T) {
	t.Parallel()
	for i := range 4 {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			t.Parallel()
			small, next := false, time.Time{}
			s, err := conInstall(t, conWorld(t), conRun{w: 120, h: 36, key: true, during: func(s *conTerm, tty int) {
				if now := time.Now(); now.After(next) { // the terminal of this test keeps the larger size
					small, next = !small, now.Add(15*time.Millisecond)
					size := unix.Winsize{Row: 36, Col: 120}
					if small {
						size = unix.Winsize{Row: 34, Col: 118}
					}
					unix.IoctlSetWinsize(tty, unix.TIOCSWINSZ, &size)
				}
			}})
			if err != nil {
				t.Fatalf("%v\n%s", err, s.text())
			}
			conMust(t, "afterwards", s.text(), "ACCESS GRANTED", instPanel)
		})
	}
}

// Over a slow line the pictures go on waiting for the terminal: they would pile up on it.
func TestInstallerConsoleOnASlowLine(t *testing.T) {
	t.Parallel()
	s, err := conInstall(t, conWorld(t), conRun{w: 80, h: 24, late: 600 * time.Millisecond})
	if err != nil {
		t.Fatalf("%v\n%s", err, s.text())
	}
	if s.asked < 20 {
		t.Errorf("the terminal was asked %d times only", s.asked)
	}
}

// Nobody saw the end: the connection broke just then. The same command shows the way in again, as
// long as nobody has used it.
func TestInstallerShowsTheLoginAgain(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, last, want string
		args             []string
	}{
		{"panel", "Dunvex is online", instLink, nil},
		{"node", "waiting for its panel", conToken, []string{"node"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir := conWorld(t)
			o := conRun{w: 120, h: 36, key: true, args: c.args, words: []string{c.last}}
			o.during = func(s *conTerm, tty int) {
				if s.seen[c.last] {
					hangUp(tty)
				}
			}
			if s, _ := conInstall(t, dir, o); strings.Contains(s.text(), c.want) {
				t.Fatal("the end was there: this shows nothing")
			}
			again := conRun{w: 120, h: 36, key: true, args: c.args}
			s, err := conInstall(t, dir, again)
			if err != nil {
				t.Fatalf("%v\n%s", err, s.text())
			}
			conMust(t, "again", s.text(), "UPDATED", c.want)
			os.WriteFile(filepath.Join(dir, "owner"), nil, 0o600)
			if s, err = conInstall(t, dir, again); err != nil || strings.Contains(s.text(), c.want) {
				t.Errorf("once it is used (%v):\n%s", err, s.text())
			}
			if strings.Contains(s.text(), "dunvex info") != (c.args == nil) { // where the panel is, for its owner
				t.Errorf("%s: the way to its address:\n%s", c.name, s.text())
			}
		})
	}
}

// What the installer itself cannot do is not lost with its screen.
func TestInstallerSaysWhatItCannotDo(t *testing.T) {
	t.Parallel()
	for name, o := range map[string]conRun{
		"a picture": {w: 46, h: 34, key: true, env: []string{"FAIL=tmp"}},
		"lines":     {w: 80, h: 24, env: []string{"FAIL=tmp", "DUNVEX_PLAIN=1"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, err := conInstall(t, conWorld(t), o)
			if conCode(err) != 1 {
				t.Errorf("it ends with %v", err)
			}
			text := strings.ReplaceAll(s.text(), "│", " ") // on a phone it takes two lines
			conMust(t, "afterwards", strings.Join(strings.Fields(text), " "), "No space left on device")
		})
	}
	t.Run("no room at all", func(t *testing.T) {
		t.Parallel()
		s, err := conInstall(t, conWorld(t), conRun{w: 46, h: 34, key: true, env: []string{"FAIL=full"}})
		if conCode(err) != 1 {
			t.Errorf("it ends with %v", err)
		}
		conMust(t, "afterwards", s.text(), "No space left in /tmp")
	})
	t.Run("a program that does not run", func(t *testing.T) {
		t.Parallel()
		dir := conWorld(t)
		file := filepath.Join(dir, "copied-by-hand")
		os.WriteFile(file, []byte("x"), 0o644)
		s, err := conInstall(t, dir, conRun{w: 120, h: 36, key: true, env: []string{"DUNVEX_BINARY=" + file}})
		if conCode(err) != 1 {
			t.Errorf("it ends with %v", err)
		}
		conMust(t, "afterwards", s.text(), "not an executable file")
	})
}

// A name and a password reach the program as they were written.
func TestInstallerPassesThePasswordOn(t *testing.T) {
	t.Parallel()
	dir, pass := conWorld(t), "Pa$$w0rd it's (a) \"b\" > c; d & e `f` *"
	s, err := conInstall(t, dir, conRun{w: 80, h: 24, key: true, env: []string{"DUNVEX_USER=the owner", "DUNVEX_PASS=" + pass}})
	if err != nil {
		t.Fatalf("%v\n%s", err, s.text())
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "args")); string(got) != "--user\nthe owner\n--pass\n"+pass+"\n" {
		t.Errorf("the program got %q", got)
	}
}

// PostgreSQL, apt and pgBackRest read, as users of their own, what the installer and its programs
// write: a shell that keeps new files to their owner must not close that to them. What is secret
// stays closed.
func TestInstallerIsNotAsStrictAsItsShell(t *testing.T) {
	t.Parallel()
	dir := conWorld(t)
	if s, err := conInstall(t, dir, conRun{w: 80, h: 24, key: true, strict: true}); err != nil {
		t.Fatalf("%v\n%s", err, s.text())
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "umask")); strings.TrimSpace(string(b)) != "0022" {
		t.Errorf("its programs run with umask %s", b)
	}
	for name, want := range map[string]os.FileMode{"home": 0o700, "home/install-info.txt": 0o600, "bin/dunvex": 0o755} {
		fi, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if got := fi.Mode().Perm(); got != want {
			t.Errorf("%s is %o, want %o", name, got, want)
		}
	}
}

// Without the screen a step goes on too when the connection breaks.
func TestInstallerLinesLoseTheirConnection(t *testing.T) {
	t.Parallel()
	dir := conWorld(t)
	conInstall(t, dir, conRun{w: 80, h: 24, env: []string{"DUNVEX_PLAIN=1", "SLOW=2"}, during: func(s *conTerm, tty int) {
		if strings.Contains(s.text(), "DB database") {
			time.Sleep(400 * time.Millisecond) // the step is on its way
			hangUp(tty)
		}
	}})
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(dir, "db-done")); err == nil {
			break
		} else if time.Now().After(end) {
			t.Fatal("the database's step ended with the connection")
		}
	}
	conLeft(t, dir)
}

// Uninstall makes its copy first: when that fails, everything stays as it is.
func TestUninstallCopiesFirst(t *testing.T) {
	t.Parallel()
	for _, fails := range []bool{false, true} {
		t.Run(fmt.Sprintf("fails %v", fails), func(t *testing.T) {
			t.Parallel()
			dir := conWorld(t)
			if s, err := conInstall(t, dir, conRun{w: 80, h: 24, key: true}); err != nil {
				t.Fatalf("%v\n%s", err, s.text())
			}
			unit := filepath.Join(dir, "dunvex.service")
			if b, _ := os.ReadFile(unit); !strings.Contains(string(b), "\nStartLimitIntervalSec=0\n\n[Service]\n") {
				t.Errorf("systemd may refuse to start it:\n%s", b)
			}
			own := filepath.Join(unit+".d", "starts.conf") // what Dunvex itself puts beside the service
			if err := errors.Join(os.Mkdir(unit+".d", 0o755), os.WriteFile(own, []byte("[Unit]\nStartLimitIntervalSec=0\n"), 0o644)); err != nil {
				t.Fatal(err)
			}
			calls := filepath.Join(dir, "calls")
			os.Remove(calls)
			o := conRun{w: 80, h: 24, key: true, args: []string{"uninstall"}}
			if fails {
				o.env = []string{"FAIL=backup"}
			}
			s, err := conInstall(t, dir, o)
			b, _ := os.ReadFile(calls)
			_, there := os.Stat(filepath.Join(dir, "bin", "dunvex"))
			if fails {
				if conCode(err) != 1 || strings.Contains(string(b), "disable") || there != nil {
					t.Errorf("without a copy: %v, still there: %v\n%s\n%s", err, there == nil, b, s.text())
				}
				return
			}
			copied, stopped := strings.Index(string(b), "db backup"), strings.Index(string(b), "systemctl disable")
			if err != nil || copied < 0 || stopped < copied || there == nil {
				t.Errorf("%v, still there: %v\n%s\n%s", err, there == nil, b, s.text())
			}
			if _, err := os.Stat(unit + ".d"); err == nil {
				t.Error("it left its settings for systemd")
			}
		})
	}
}

// PostgreSQL stays, and nobody clears the archive of its WAL away any more: so nothing goes there
// from then on, whatever version is taken off. An archive of the owner's own goes on.
func TestUninstallEndsTheArchive(t *testing.T) {
	t.Parallel()
	const own = "pgbackrest --config=/etc/pgbackrest/dunvex-17-main.conf --stanza=dunvex archive-push %p"
	for _, c := range []struct{ name, dsn, archives, port string }{
		{"on", "postgres://dunvex:Se-cret_1@127.0.0.1:5433/dunvex?sslmode=disable", own, "5433"},
		{"the usual port", "postgres://dunvex:x@localhost/dunvex", own, "5432"},
		{"off", "postgres://dunvex:x@127.0.0.1:5432/dunvex?sslmode=disable", "(disabled)", ""},
		{"somebody else's", "postgres://dunvex:x@127.0.0.1:5432/dunvex?sslmode=disable", "wal-g wal-push %p", ""},
		{"a database elsewhere", "postgres://dunvex:x@203.0.113.9:5432/dunvex", own, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir := conWorld(t)
			if s, err := conInstall(t, dir, conRun{w: 80, h: 24, key: true}); err != nil {
				t.Fatalf("%v\n%s", err, s.text())
			}
			os.WriteFile(filepath.Join(dir, "home", "db.dsn"), []byte(c.dsn+"\n"), 0o600)
			os.WriteFile(filepath.Join(dir, "archives"), []byte(c.archives+"\n"), 0o644)
			calls := filepath.Join(dir, "calls")
			os.Remove(calls)
			if s, err := conInstall(t, dir, conRun{w: 80, h: 24, key: true, args: []string{"uninstall"}}); err != nil {
				t.Fatalf("%v\n%s", err, s.text())
			}
			b, _ := os.ReadFile(calls)
			var changed string
			for _, l := range strings.Split(string(b), "\n") {
				if strings.Contains(l, "ALTER SYSTEM") {
					changed += l
				}
			}
			if c.port == "" && changed != "" {
				t.Errorf("it changed %s", changed)
			}
			if c.port != "" && (!strings.Contains(changed, "-p "+c.port+" ") || !strings.Contains(changed, "archive_command = '/bin/true'") || !strings.Contains(changed, "archive_mode = 'off'") || !strings.Contains(changed, "pg_reload_conf")) {
				t.Errorf("the archive goes on:\n%s", b)
			}
		})
	}
}

// Too small a screen, no colours, an update: the lines are the look, as before.
func TestInstallerWithoutTheConsole(t *testing.T) {
	t.Parallel()
	for name, o := range map[string]conRun{
		"small": {w: 34, h: 30, key: true},
		"low":   {w: 80, h: 15, key: true},
		"plain": {w: 80, h: 24, env: []string{"DUNVEX_PLAIN=1"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, err := conInstall(t, conWorld(t), o)
			if err != nil {
				t.Fatalf("%v\n%s", err, s.text())
			}
			if s.raw.Len() > 0 {
				t.Error("it opened a screen of its own")
			}
			after := s.text()
			i := slices.IndexFunc(conSteps, func(step string) bool { return !strings.Contains(after, step) })
			if i >= 0 || !strings.Contains(after, "ACCESS GRANTED") {
				t.Errorf("something is missing, step %d:\n%s", i, after)
			}
		})
	}
	t.Run("update", func(t *testing.T) {
		t.Parallel()
		dir := conWorld(t)
		if s, err := conInstall(t, dir, conRun{w: 80, h: 24, key: true}); err != nil {
			t.Fatalf("%v\n%s", err, s.text())
		}
		s, err := conInstall(t, dir, conRun{w: 80, h: 24, key: true})
		if err != nil {
			t.Fatalf("%v\n%s", err, s.text())
		}
		if s.raw.Len() > 0 {
			t.Error("an update opened a screen of its own")
		}
		conMust(t, "an update", s.text(), "UPDATED")
	})
}
