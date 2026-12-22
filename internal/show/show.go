// Package show tells the installer's screen what the program does while it
// works: the function that runs, the commands it gives, what they print, what
// it fetches and how much of that is here. install.sh asks for it with
// DUNVEX_SHOW=1 and reads it from stderr, where each of these lines begins
// with the character 0x1e. Without that, nothing is written.
package show

import (
	"bytes"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"
)

// On says whether the installer's screen is there.
var On = os.Getenv("DUNVEX_SHOW") == "1"

// where the lines go
var out io.Writer = os.Stderr

func say(kind byte, text string) {
	if On {
		fmt.Fprintf(out, "\x1e%c %s\n", kind, text)
	}
}

// Line is one line of output, for work that prints nothing itself.
func Line(text string) {
	if On {
		fmt.Fprintln(out, text)
	}
}

// Source shows the code of a function; src is the file it is in. The functions
// after it come along: the screen goes on with them while the work lasts.
func Source(file, src, name string) {
	if !On {
		return
	}
	all := functions(src)
	at := slices.IndexFunc(all, func(f function) bool { return f.name == name })
	if at < 0 {
		return
	}
	page('@', file, name, all[at].text)
	lines := 0
	for i := 1; i < len(all) && lines < ahead; i++ {
		f := all[(at+i)%len(all)]
		page('+', file, f.name, f.text)
		lines += strings.Count(f.text, "\n") + 1
	}
}

// ahead is about how many lines are given for later: enough for some minutes
const ahead = 250

type function struct{ name, text string }

var (
	head  = regexp.MustCompile(`(?m)^func (?:\([^)]*\) )?(\w+)[(\[].*$`)
	shows = regexp.MustCompile(`(?m)^\tshow\.Source\(.*\n`)
)

// functions are those of a Go file, in its order. The line that shows a
// function is left out of it: it is no part of the work.
func functions(src string) (all []function) {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	for _, m := range head.FindAllStringSubmatchIndex(src, -1) {
		text := src[m[0]:m[1]]
		if !strings.HasSuffix(text, "}") { // not all in one line
			text = src[m[0]:]
			if end := strings.Index(text, "\n}\n"); end >= 0 {
				text = text[:end+2]
			}
		}
		all = append(all, function{src[m[2]:m[3]], shows.ReplaceAllString(text, "")})
	}
	return all
}

var password = regexp.MustCompile(`(?i)(password\s+)('[^']*'|\S+)`)

// SQL shows statements that are about to run, without any password in them.
func SQL(file, sql string) {
	if On {
		page('@', file, "postgres", password.ReplaceAllString(sql, "$1'…'"))
	}
}

// page shows code now ('@') or keeps it for later ('+').
func page(when byte, file, name, text string) {
	if text = strings.TrimSpace(text); text == "" {
		return
	}
	say(when, file+" "+name)
	for _, line := range strings.Split(text, "\n") {
		say('|', line)
	}
}

// Run runs a command and gives back what it printed, as CombinedOutput does.
// The screen shows the command, and its lines as they come.
func Run(c *exec.Cmd) ([]byte, error) {
	if !On {
		return c.CombinedOutput()
	}
	say('$', words(c.Args))
	var b bytes.Buffer
	c.Stdout = io.MultiWriter(&b, out)
	c.Stderr = c.Stdout
	err := c.Run()
	return b.Bytes(), err
}

// words is a command without who runs it and without the options that say
// nothing about the work: a phone's line has room for what is left.
func words(args []string) string {
	var w []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case i == 0 && a == "runuser" && slices.Contains(args, "--"):
			i = slices.Index(args, "--")
		case a == "-o":
			i++
		case strings.HasPrefix(a, "--config="), strings.HasPrefix(a, "--log-level-"):
		default:
			w = append(w, a)
		}
	}
	return strings.Join(w, " ")
}

// Get shows a request, without the name and password an address may carry.
func Get(address string) {
	if u, err := url.Parse(address); On && err == nil {
		u.User, u.RawQuery = nil, ""
		say('>', "GET "+u.String())
	}
}

// Body is what comes in answer to a request, size bytes in all: the screen
// shows how much of it is here.
func Body(r io.Reader, size int64) io.Reader {
	if !On || size <= 0 {
		return r
	}
	return &body{Reader: r, size: size}
}

type body struct {
	io.Reader
	size, got int64
	said      time.Time
}

func (b *body) Read(p []byte) (int, error) {
	n, err := b.Reader.Read(p)
	b.got += int64(n)
	if now := time.Now(); err != nil || now.Sub(b.said) > 100*time.Millisecond {
		b.said = now
		say('%', fmt.Sprintf("%d %d", b.got, b.size))
	}
	return n, err
}
