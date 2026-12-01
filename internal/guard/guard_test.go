package guard

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/geodata"
)

func TestParse(t *testing.T) {
	in := `# Title: test
! adblock comment
evil.example
0.0.0.0 phish.example   # hosts form
*.wild.example
EVIL.example
not a domain!
localhost
bad..name
x.y_z.example
`
	got, err := Parse(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, ",") != "evil.example,phish.example,wild.example,x.y_z.example" {
		t.Errorf("%v", got)
	}
}

func TestMatchAndHost(t *testing.T) {
	l := []string{"bad.co.uk", "evil.example", "phish.example"}
	for host, want := range map[string]string{
		"evil.example": "evil.example", "a.b.evil.example": "evil.example", "notevil.example": "",
		"x.bad.co.uk": "bad.co.uk", "co.uk": "", "example": "", "good.example": "",
	} {
		if got := Match(l, host); got != want {
			t.Errorf("%s: %q", host, got)
		}
	}
	for in, want := range map[string]string{"Evil.Example:80": "evil.example", "evil.example.": "evil.example", "[::1]:443": "::1", " a.b ": "a.b"} {
		if got := Host(in); got != want {
			t.Errorf("Host(%q) = %q", in, got)
		}
	}
}

func TestUpdate(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		switch r.URL.Path {
		case "/threats":
			fmt.Fprintln(w, "# list\nevil.example\nphish.example")
		case "/fake":
			fmt.Fprintln(w, "fakeshop.example")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	old := Sources
	Sources = []Source{{"threats", srv.URL + "/threats", 2, "t"}, {"fake", srv.URL + "/fake", 1, "f"}}
	defer func() { Sources = old }()

	d := &DB{Dir: t.TempDir()}
	if !d.Due([]string{"threats", "fake"}) {
		t.Error("an empty folder is due")
	}
	changed, err := d.Update([]string{"threats", "fake"}, srv.Client())
	if err != nil || !changed {
		t.Fatalf("first update: %v %v", changed, err)
	}
	if got := d.Have([]string{"threats", "fake", "other"}); strings.Join(got, ",") != "threats,fake" {
		t.Errorf("have %v", got)
	}
	ds, err := geodata.Site(d.DatPath(), "THREATS")
	if err != nil || len(ds) != 2 || ds[0].Kind != geodata.Suffix {
		t.Errorf("site list: %v %v", ds, err)
	}
	if l, name := d.Lookup("www.Phish.example", []string{"threats", "fake"}); l != "threats" || name != "phish.example" {
		t.Errorf("lookup: %s %s", l, name)
	}
	if l, _ := d.Lookup("fakeshop.example", []string{"threats"}); l != "" {
		t.Error("a list not asked for answered")
	}
	if st := d.Status(); st.Counts["threats"] != 2 || st.Counts["fake"] != 1 || st.Updated == 0 || st.Error != "" {
		t.Errorf("status %+v", st)
	}
	stamp := d.Stamp()
	// a second download with nothing new leaves everything as it was
	time.Sleep(10 * time.Millisecond)
	d.lastTry = time.Time{}
	if changed, err := d.Update([]string{"threats", "fake"}, srv.Client()); changed || err != nil || d.Stamp() != stamp {
		t.Errorf("unchanged lists: %v %v", changed, err)
	}
	if d.Due([]string{"threats", "fake"}) {
		t.Error("fresh lists are not due")
	}
	// a broken feed keeps the last copy
	Sources[0].URL = srv.URL + "/gone"
	d.lastTry = time.Time{}
	if changed, err := d.Update([]string{"threats"}, srv.Client()); changed || err == nil {
		t.Errorf("broken feed: %v %v", changed, err)
	}
	if l, _ := d.Lookup("evil.example", []string{"threats"}); l != "threats" {
		t.Error("the last copy was lost")
	}
	if _, err := os.Stat(d.DatPath()); err != nil {
		t.Error(err)
	}
}
