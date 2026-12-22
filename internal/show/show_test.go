package show

import (
	"bytes"
	"io"
	"os/exec"
	"strings"
	"testing"
)

// shown is what the screen gets while f runs.
func shown(t *testing.T, on bool, f func()) string {
	t.Helper()
	var b bytes.Buffer
	was, to := On, out
	On, out = on, &b
	defer func() { On, out = was, to }()
	f()
	return b.String()
}

const file = `package x

// One is the first.
func One(a int) string {
	if a > 0 {
		return "}"
	}
	return ""
}

func (c *Two) Two() {
}
`

func TestAFunctionIsShownWhole(t *testing.T) {
	got := shown(t, true, func() { Source("x.go", file, "One") })
	want := "\x1e@ x.go One\n\x1e| func One(a int) string {\n\x1e| \tif a > 0 {\n\x1e| \t\treturn \"}\"\n\x1e| \t}\n\x1e| \treturn \"\"\n\x1e| }\n"
	if got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
	if got := shown(t, true, func() { Source("x.go", file, "Two") }); got != "\x1e@ x.go Two\n\x1e| func (c *Two) Two() {\n\x1e| }\n" {
		t.Errorf("a method: %q", got)
	}
	if got := shown(t, true, func() { Source("x.go", file, "Three") }); got != "" {
		t.Errorf("a function that is not there: %q", got)
	}
}

func TestNoPasswordIsShown(t *testing.T) {
	for _, sql := range []string{
		"CREATE ROLE dunvex LOGIN PASSWORD 'geheim'",
		"alter role dunvex password  'geheim';",
		"SELECT format('ALTER ROLE x PASSWORD %L', 1);\nALTER ROLE dunvex WITH PASSWORD 'geheim' LOGIN;",
		"ALTER ROLE dunvex PASSWORD geheim;",
	} {
		if got := shown(t, true, func() { SQL("role.sql", sql) }); got == "" || strings.Contains(got, "geheim") {
			t.Errorf("%s\nis shown as %q", sql, got)
		}
	}
	got := shown(t, true, func() { Get("https://me:geheim@mirror.example/https://github.com/x/y.zip?token=geheim") })
	if got != "\x1e> GET https://mirror.example/https://github.com/x/y.zip\n" {
		t.Errorf("a request: %q", got)
	}
}

func TestACommandPrintsAsItRuns(t *testing.T) {
	var said []byte
	var err error
	run := func() { said, err = Run(exec.Command("go", "env", "GOOS", "GOARCH")) }
	got := shown(t, true, run)
	if err != nil || len(said) == 0 || got != "\x1e$ go env GOOS GOARCH\n"+string(said) {
		t.Errorf("shown %q, given back %q, %v", got, said, err)
	}
	was := string(said)
	if got := shown(t, false, run); got != "" || string(said) != was || err != nil {
		t.Errorf("without a screen: shown %q, given back %q, %v", got, said, err)
	}
}

func TestADownloadSaysHowMuchIsHere(t *testing.T) {
	text := strings.Repeat("x", 100000)
	read := func(size int64) func() {
		return func() {
			if b, err := io.ReadAll(Body(strings.NewReader(text), size)); err != nil || string(b) != text {
				t.Errorf("%d bytes came, %v", len(b), err)
			}
		}
	}
	if got := shown(t, true, read(100000)); !strings.HasSuffix(got, "\x1e% 100000 100000\n") {
		t.Errorf("the last word is %q", got[max(0, len(got)-60):])
	}
	if got := shown(t, true, read(-1)); got != "" {
		t.Errorf("of an unknown size: %q", got)
	}
	if got := shown(t, false, read(100000)); got != "" {
		t.Errorf("without a screen: %q", got)
	}
}

func TestNothingIsShownUnasked(t *testing.T) {
	got := shown(t, false, func() {
		Source("x.go", file, "One")
		SQL("x.sql", "SELECT 1")
		Get("https://example.com")
	})
	if got != "" {
		t.Errorf("%q", got)
	}
}
