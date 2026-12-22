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

// Source shows the code of a function; src is the file it is in.
func Source(file, src, name string) {
	if On {
		page(file, name, cut(src, name))
	}
}

// cut is a function's text in a Go file ("" when it is not there).
func cut(src, name string) string {
	at := regexp.MustCompile(`(?m)^func (\([^)]*\) )?` + regexp.QuoteMeta(name) + `\(`).FindStringIndex(src)
	if at == nil {
		return ""
	}
	text := src[at[0]:]
	if end := strings.Index(text, "\n}\n"); end >= 0 {
		text = text[:end+2]
	}
	return text
}

var password = regexp.MustCompile(`(?i)(password\s+)('[^']*'|\S+)`)

// SQL shows statements that are about to run, without any password in them.
func SQL(file, sql string) {
	if On {
		page(file, "postgres", password.ReplaceAllString(sql, "$1'…'"))
	}
}

func page(file, name, text string) {
	if text = strings.TrimSpace(text); text == "" {
		return
	}
	say('@', file+" "+name)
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
	say('$', strings.Join(c.Args, " "))
	var b bytes.Buffer
	c.Stdout = io.MultiWriter(&b, out)
	c.Stderr = c.Stdout
	err := c.Run()
	return b.Bytes(), err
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
