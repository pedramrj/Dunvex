package show

import (
	"bytes"
	"io"
	"os"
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
	show.Source("x.go", file, "Two")
	c.n++
}

func short[T any](v T) T { return v }

func last() {
}
`

func TestAFunctionIsShownWhole(t *testing.T) {
	got := shown(t, true, func() { Source("x.go", file, "One") })
	want := "\x1e@ x.go One\n\x1e| func One(a int) string {\n\x1e| \tif a > 0 {\n\x1e| \t\treturn \"}\"\n\x1e| \t}\n\x1e| \treturn \"\"\n\x1e| }\n" +
		"\x1e+ x.go Two\n\x1e| func (c *Two) Two() {\n\x1e| \tc.n++\n\x1e| }\n" +
		"\x1e+ x.go short\n\x1e| func short[T any](v T) T { return v }\n\x1e+ x.go last\n\x1e| func last() {\n\x1e| }\n"
	if got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
	// a method; what comes after it starts at the top of the file again
	got = shown(t, true, func() { Source("x.go", file, "Two") })
	if now, later, _ := strings.Cut(got, "\x1e+"); now != "\x1e@ x.go Two\n\x1e| func (c *Two) Two() {\n\x1e| \tc.n++\n\x1e| }\n" ||
		strings.Count(later, "\x1e+") != 2 || !strings.HasSuffix(later, "\x1e+ x.go One\n"+want[len("\x1e@ x.go One\n"):strings.Index(want, "\x1e+")]) {
		t.Errorf("a method: %q", got)
	}
	long := file + strings.Repeat("\nfunc more() {\n\ta++\n}\n", 1000)
	if n := strings.Count(shown(t, true, func() { Source("x.go", long, "One") }), "\n"); n < ahead || n > ahead+100 {
		t.Errorf("%d lines for later", n)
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
	run := func() {
		c := exec.Command(os.Args[0], "-test.list", "AsItRuns") // this program itself: it is there wherever the test is
		c.Args[0] = "show"
		said, err = Run(c)
	}
	got := shown(t, true, run)
	if err != nil || len(said) == 0 || got != "\x1e$ show -test.list AsItRuns\n"+string(said) {
		t.Errorf("shown %q, given back %q, %v", got, said, err)
	}
	was := string(said)
	if got := shown(t, false, run); got != "" || string(said) != was || err != nil {
		t.Errorf("without a screen: shown %q, given back %q, %v", got, said, err)
	}
}

func TestACommandIsShownShort(t *testing.T) {
	for cmd, want := range map[string]string{
		"apt-get -y -q -o DPkg::Lock::Timeout=600 install postgresql-17":                                                              "apt-get -y -q install postgresql-17",
		"runuser -u postgres -- pgbackrest --config=/etc/pgbackrest.conf --stanza=dunvex --log-level-console=info --type=full backup": "pgbackrest --stanza=dunvex --type=full backup",
		"pg_ctlcluster 17 main restart": "pg_ctlcluster 17 main restart",
		"runuser -u postgres psql":      "runuser -u postgres psql",
	} {
		if got := words(strings.Fields(cmd)); got != want {
			t.Errorf("%s\nis shown as %q, want %q", cmd, got, want)
		}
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
