package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// install.sh draws its steps and its closing card itself. These tests run the
// script's own functions in bash, without anything that touches a server, and
// read what a terminal of a given size shows: a phone's SSH app has 40 to 56
// columns.

const (
	instPanel  = "https://203.0.113.24:2096/h3Kd9w8x/"
	instLink   = instPanel + "#/setup/7Qm2xVd4Lr8tBn5KpW3sYc6HfJ9gRz1T"
	instBackup = "/root/dunvex-backup-20261215-201500.dump"
	instInfo   = "/usr/local/dunvex/install-info.txt"
)

var instToken = "dvxnode1." + strings.Repeat("eyJob3N0IjoiMjAzLjAuMTEz", 8)

// instStub stands in for the server: nothing of it is read, changed or asked.
const instStub = `
tput() { case $1 in cols) echo $W ;; lines) echo $H ;; *) echo 256 ;; esac; }
stty() { echo "$H $W"; }
id() { echo root; }
hostname() { echo "$HOST"; }
date() { echo "2026-12-15 20:15 UTC"; }
sed() { command sed "${@//\/usr\/local\/dunvex/$TDIR}"; }
cat() { command cat "${@//\/usr\/local\/dunvex/$TDIR}"; }
for c in systemctl apt-get dnf yum pacman apk zypper ufw firewall-cmd sysctl install mv cp chmod mkdir; do eval "$c() { :; }"; done
curl() { # a download that takes a moment
  case " $* " in
  *" -fsSIL "*) printf 'HTTP/2 200\r\ncontent-length: 17000000\r\n' ;;
  *)
    local o="" n
    while [ $# -gt 0 ]; do [ "$1" = -o ] && o=$2; shift; done
    for n in 1 2 3; do head -c 5000000 /dev/zero >>"$o"; sleep 0.12; done
    ;;
  esac
}
CLOCK_NOTE="NTP (UDP port 123) gets no answer here: Dunvex keeps this server's clock itself, from HTTPS sites (see: dunvex clock)"
dunvex_here() {
  case $1 in
  qr) local n; for n in 1 2 3; do printf '\e[38;5;16;48;5;231m%s\e[0m\n' "▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀"; done ;;
  clock) echo "$CLOCK_NOTE" ;;
  esac
}
`

// instDB is what the program says while it sets the database up.
const instDB = `"• Tuning PostgreSQL 17 for a panel (3911 MB of memory) ..." "  ✓ TimescaleDB 2.32.3" "  ✓ every change archived (at most 5m0s later)" "  ✓ PostgreSQL 17 on 127.0.0.1:5432, a new password in db.dsn"`

// instSteps are the notes of an installation, as do_install gives them.
const instSteps = `
STEP_T=10
STEP_N=1; step_ok PROBE "host" "Ubuntu 24.04.5 LTS · amd64 · 2 vCPU · 3.8 GB"
STEP_N=2; step_ok RELEASE "latest release" "$TAG"
STEP_N=3; step_ok FETCH "dunvex $TAG (amd64)" "16.2 MB · 2s"
STEP_N=4; step_ok VERIFY "checksum" "sha256 match"
STEP_N=5; step_ok UNPACK "install binary" "0s"
STEP_N=6; LOG=$(mktemp); printf '%s\n' ` + instDB + ` >"$LOG"; step_ok DB "database" "$(db_note panel)"; rm -f "$LOG"
STEP_N=7; step_ok CORES "cores and admin" "cores + geoip + 8 protocols"
STEP_N=8; step_ok TUNE "network tuning" "bbr · fq · fast open"
STEP_N=9; step_ok SHIELD "firewall" "443 42738 26915 · tcp + udp"
STEP_N=10; step_ok SERVICE "start service" "systemd · dunvex.service"
`

// instEnds are the closing screens: a panel, a node, a node that joins by itself, an update and a step that failed.
const instEnds = `
finale_install
finale_node
finale_join
printf '%s\n' "VERSION|v1.45.0 → $TAG" "SERVICE|active" | box "$G" "▓▓ UPDATED ▓▓  Dunvex $TAG"
printf '%s\n' "Reading package lists..." "E: Could not get lock /var/lib/dpkg/lock-frontend. It is held by process 1234 (unattended-upgr)" >"$LOG"
STEP_N=6
( step_fail DB "database" "database failed" ) || true
`

// instBash is a bash for the script; on Windows Git's, never the one that starts WSL.
func instBash(t *testing.T) string {
	if runtime.GOOS == "windows" {
		p := filepath.Join(os.Getenv("ProgramFiles"), "Git", "bin", "bash.exe")
		if _, err := os.Stat(p); err != nil {
			t.Skip("needs Git Bash")
		}
		return p
	}
	p, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("needs bash")
	}
	return p
}

// installer runs body in install.sh's own functions, on a screen of w columns and h rows.
func installer(t *testing.T, w, h int, plain bool, host, body string) string {
	t.Helper()
	b, err := os.ReadFile("../../install.sh")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	// everything but the checks of the platform and the command at the end
	from, to := strings.Index(src, "[ \"$(id -u)\" -eq 0 ] || die"), strings.Index(src, "\nhost_line() {")
	end := strings.LastIndex(src, "\ncase \"${1:-install}\" in")
	if from < 0 || to < from || end < to {
		t.Fatal("install.sh has another shape now: look at what this test takes out of it")
	}
	src = src[:from] + src[to:end]
	if !plain { // it looks for a terminal, and here is none
		if !strings.Contains(src, "\nFANCY=0\n") {
			t.Fatal("install.sh sets its look in another way now")
		}
		src = strings.Replace(src, "\nFANCY=0\n", "\nFANCY=1\n", 1)
	}
	dir := t.TempDir()
	src = strings.ReplaceAll(src, "/etc/os-release", filepath.ToSlash(dir)+"/os-release")
	for name, text := range map[string]string{
		"os-release": "ID=ubuntu\nVERSION_ID=24.04\nPRETTY_NAME=\"Ubuntu 24.04.5 LTS\"\n",
		"install-info.txt": "  ✓ starter inbounds: 5 protocols (port 443) + AmneziaWG (port 42738) + Mieru (port 26915) + xICMP\n" +
			"    Panel:     " + instPanel + "\n    Setup:     " + instLink + "\n    Username:  (you choose it on the first visit)\n    Password:  (you choose it on the first visit)\n",
		"node-info.txt": "  Agent:  203.0.113.24:62050\n  Token:  " + instToken + "\n",
		"run.sh": fmt.Sprintf("W=%d H=%d HOST=%s TDIR='%s'\n", w, h, host, filepath.ToSlash(dir)) + instStub + src +
			"\nSKIP=1 TAG=v1.45.1 ARCH=amd64 BIN=dunvex_here MODE_LABEL='deploying dunvex'\n" + body,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	c := exec.Command(instBash(t), filepath.ToSlash(dir)+"/run.sh")
	c.Env = append(os.Environ(), "LC_ALL=C.UTF-8", "TERM=xterm-256color", "DUNVEX_DB=")
	var errs strings.Builder
	c.Stderr = &errs
	out, err := c.Output()
	if err != nil || errs.Len() > 0 {
		t.Fatalf("at %d columns: %v\n%s", w, err, errs.String())
	}
	return string(out)
}

// instScreen is what a terminal made of some output: its rows at the end, and
// every state of a row that was drawn again (a step that runs).
type instScreen struct{ rows, redrawn []string }

var instCSI = regexp.MustCompile(`^\x1b\[([?0-9;]*)([A-Za-z])`)

func instShow(t *testing.T, out string) (s instScreen) {
	t.Helper()
	if i, j := strings.Index(out, "\x1b[?1049h"), strings.Index(out, "\x1b[?1049l"); i >= 0 && j > i {
		out = out[:i] + out[j:] // an installation has a screen of its own: see install_linux_test.go
	}
	grid := [][]rune{nil}
	r, c := 0, 0
	for len(out) > 0 {
		if m := instCSI.FindStringSubmatch(out); m != nil {
			out = out[len(m[0]):]
			switch m[2] {
			case "m", "h", "l":
			case "K":
				grid[r] = grid[r][:min(c, len(grid[r]))]
			case "A":
				n, _ := strconv.Atoi(m[1])
				r = max(0, r-n)
			default:
				t.Fatalf("a sequence this test does not know: %q", m[0])
			}
			continue
		}
		ch := []rune(out[:min(4, len(out))])[0]
		out = out[len(string(ch)):]
		switch ch {
		case '\x1b':
			t.Fatalf("a sequence this test does not know: %q", out[:min(12, len(out))])
		case '\r':
			if line := strings.TrimRight(string(grid[r]), " "); line != "" {
				s.redrawn = append(s.redrawn, line)
			}
			c = 0
		case '\n':
			if r++; r == len(grid) {
				grid = append(grid, nil)
			}
			c = 0
		default:
			if ansi.StringWidth(string(ch)) != 1 {
				t.Fatalf("%q is not one column wide everywhere", ch)
			}
			for len(grid[r]) <= c {
				grid[r] = append(grid[r], ' ')
			}
			grid[r][c] = ch
			c++
		}
	}
	for _, row := range grid {
		s.rows = append(s.rows, strings.TrimRight(string(row), " "))
	}
	return s
}

// Every line fits, on a phone held upright (40 to 56 columns) as on a wider
// screen, and what is too long goes on in the next line between two words, never
// inside one. A link, a token or a path longer than the screen stays in one
// piece, alone in its line and from its first column, so a terminal copies it
// whole.
func TestInstallerFitsTheScreen(t *testing.T) {
	t.Parallel()
	// a whole installation with everything that moves, then the closing screens
	body := "banner\nSKIP=0; show_word; SKIP=1\n" + instSteps + `
STEP_N=2; download https://example.com/dunvex.tar.gz "$TDIR/dunvex.tar.gz" FETCH "dunvex $TAG (amd64)"
TASK_NOTE="sha256 match" task VERIFY "checksum" sleep 0.2
db_step panel
` + instEnds + `
finale_uninstall "` + instBackup + `"
( die "DUNVEX_DB: use postgres://user:password@host:5432/database (or leave it out to install PostgreSQL here)" ) || true
`
	for _, c := range []struct {
		w, h int
		host string
	}{
		{30, 12, "istanbul"}, // large letters and the keyboard open
		{40, 16, "vmi1234567.contaboserver.example.net"},
		{46, 34, "istanbul"},
		{50, 30, "vmi1234567.contaboserver.example.net"},
		{56, 34, "istanbul"},
		{66, 20, "istanbul"},
		{80, 24, "vmi1234567.contaboserver.example.net"},
		{109, 40, "istanbul"},
		{110, 36, "istanbul"},
		{120, 36, "istanbul"},
	} {
		t.Run(fmt.Sprintf("%dx%d", c.w, c.h), func(t *testing.T) {
			t.Parallel()
			w := c.w
			s := instShow(t, installer(t, w, c.h, false, c.host, body))
			whole := map[string]bool{instLink: true, instToken: true, instInfo: true, instBackup: true, instPanel: true, "postgres://user:password@host:5432/database": true}
			for _, row := range s.rows {
				if n := ansi.StringWidth(row); n > w && !whole[row] {
					t.Errorf("a line of %d columns: %q", n, row)
				}
			}
			for _, row := range s.redrawn { // a full line would start a new one, at every turn of the spinner
				if n := ansi.StringWidth(row); n > w-1 {
					t.Errorf("a line of %d columns is drawn again in place: %q", n, row)
				}
			}
			rows := "\n" + strings.Join(s.rows, "\n") + "\n"
			for _, one := range []string{instLink, instToken, instInfo, instBackup, instPanel,
				"latest release", "dunvex v1.45.1 (amd64)", "cores and admin", "start service", // the labels, then the notes
				"Ubuntu 24.04.5 LTS", "2 vCPU", "3.8 GB", "sha256 match", "127.0.0.1", "tuned for a panel", "TimescaleDB", "point-in-time recovery",
				"8 protocols", "fast open", "443 42738 26915", "tcp + udp", "dunvex.service", "AmneziaWG :42738", "Mieru :26915", "2026-12-15 20:15 UTC",
				"ubuntu 24.04", "deploying dunvex", "ACCESS GRANTED", "NODE READY", "203.0.113.24:62050", "dunvex menu", "dunvex node token", "github.com/pedramrj/Dunvex"} {
				if !strings.Contains(rows, one) && w >= 40 {
					t.Errorf("not in one piece on the screen: %q", one)
				}
			}
			text := " " + strings.Join(strings.Fields(strings.Join(s.rows, " ")), " ") + " "
			for _, all := range []string{"open the setup link and choose your own username + password", "panel › Servers › Add server, paste the token",
				"joining by itself, through any firewall", "NTP (UDP port 123) gets no answer here: Dunvex keeps this server's clock itself, from HTTPS sites (see: dunvex clock)",
				"Dunvex removed. Database backed up to " + instBackup, "P O W E R E D B Y P E D R A M", "VPN CONTROL PANEL",
				"use postgres://user:password@host:5432/database (or leave it out to install PostgreSQL here)"} {
				if !strings.Contains(text, all) {
					t.Errorf("not on the screen as it should read: %q", all)
				}
			}
			if len(instLink) > w && !strings.Contains(rows, "\n"+instLink+"\n") {
				t.Error("the setup link does not stand alone in its line: a phone would copy more than the link")
			}
			word := "╚═════╝  ╚═════╝ ╚═╝  ╚═══╝  ╚═══╝  ╚══════╝╚═╝  ╚═╝" // its last row
			if w < 52 {
				word = "██▄█▀ ▀███▀ ██ ▀██  ▀█▀  ██▄▄▄ ██ ██"
			}
			if w < 36 {
				word = "D U N V E X"
			}
			if n := strings.Count(rows, word+"\n"); n != 2 {
				t.Errorf("the wordmark is there %d times, want 2: the still one and the one out of noise", n)
			}
			if n := strings.Count(rows, "✔"); n != 14 { // ten steps, the three that move and the last line
				t.Errorf("%d check marks, want 14", n)
			}
		})
	}
}

// A note that has no room behind its step goes below it on a wide screen too, as
// the one of the database does: 106 columns after the 60 of the step.
func TestInstallerPutsLongNotesBelowTheirStep(t *testing.T) {
	t.Parallel()
	const step, note = "  [06/10] ⟩ DB      database ............................ ✔", "PostgreSQL · 127.0.0.1 · tuned for a panel · new password in db.dsn · TimescaleDB"
	for w, want := range map[int][]string{
		110: {step, "            " + note, "            point-in-time recovery"},
		120: {step, "            " + note + " · point-in-time recovery"},
		165: {step, "            " + note + " · point-in-time recovery"},
		166: {step + " " + note + " · point-in-time recovery"},
	} {
		t.Run(fmt.Sprintf("%d columns", w), func(t *testing.T) {
			t.Parallel()
			rows := instShow(t, installer(t, w, 36, false, "istanbul", instSteps)).rows
			from := slices.IndexFunc(rows, func(r string) bool { return strings.HasPrefix(r, "  [06/10]") })
			to := slices.IndexFunc(rows, func(r string) bool { return strings.HasPrefix(r, "  [07/10]") })
			if from < 0 || to < from || !slices.Equal(rows[from:to], want) {
				t.Errorf("the step reads\n%s\nwant\n%s", strings.Join(rows, "\n"), strings.Join(want, "\n"))
			}
		})
	}
}

// The note of the database names what the program says it did: nothing of what could not be
// set up, nor what an earlier run may have done.
func TestInstallerNamesWhatTheDatabaseGot(t *testing.T) {
	t.Parallel()
	for said, want := range map[string]string{
		instDB: "PostgreSQL · 127.0.0.1 · tuned for a panel · new password in db.dsn · TimescaleDB · point-in-time recovery",
		`"• PostgreSQL is already installed: using it" "  ! TimescaleDB is not installed ( 503 ): plain tables" "  ! not set up ( 503 ): pg_dump files only" "  ✓ PostgreSQL 16 on 127.0.0.1:5432, a new password in db.dsn"`: "PostgreSQL · 127.0.0.1 · new password in db.dsn",
		`"• This server already has its database: PostgreSQL 17"`: "PostgreSQL · 127.0.0.1",
	} {
		s := instShow(t, installer(t, 200, 36, false, "istanbul", `STEP_T=10; STEP_N=6; LOG=$(mktemp); printf '%s\n' `+said+` >"$LOG"; step_ok DB "database" "$(db_note panel)"; rm -f "$LOG"`))
		if rows := strings.Join(s.rows, "\n"); !strings.HasSuffix(strings.TrimSpace(rows), "✔ "+want) {
			t.Errorf("the program says %s\nthe step says %s", said, rows)
		}
	}
}

// From 110 columns up, and without colours at any width, the lines of the
// installer are what they were in v1.46.0, byte for byte. A change there has to
// be on purpose: then take the new sums.
func TestInstallerOnAWideScreenIsUnchanged(t *testing.T) {
	t.Parallel()
	short := "CLOCK_NOTE='Dunvex keeps the clock itself'\n" + strings.Replace(instSteps, instDB, `"• Tuning PostgreSQL 17 for a panel (3911 MB of memory) ..."`, 1)
	for _, c := range []struct {
		w     int
		plain bool
		sum   string
	}{
		{110, false, "b6c774d0f5f9ec3a"},
		{160, false, "058c19336af3c5ca"},
		{40, true, "d0fa4ccaf1c91eae"},
		{120, true, "9e2d28917994127b"},
	} {
		t.Run(fmt.Sprintf("%d columns, plain %v", c.w, c.plain), func(t *testing.T) {
			t.Parallel()
			steps := short
			if c.plain {
				steps = instSteps
			}
			out := installer(t, c.w, 36, c.plain, "istanbul", "banner\n"+steps+"STEP_N=6; step_head DB database; printf '\\n'\n"+instEnds)
			if sum := fmt.Sprintf("%x", sha256.Sum256([]byte(out)))[:16]; sum != c.sum {
				t.Errorf("the look changed: %s", sum)
			}
		})
	}
}
