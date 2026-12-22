package coremgr

import (
	"regexp"
	"strings"
	"testing"
)

// The code on the installer's screen is that of the function that runs.
func TestEachInstallShowsItsOwnCode(t *testing.T) {
	calls := regexp.MustCompile(`(?m)^func (\w+)\(.*\n\tshow\.Source\("([^"]+)", source, "(\w+)"\)`).FindAllStringSubmatch(source, -1)
	if len(calls) != strings.Count(source, "\tshow.Source(") || len(calls) != 7 {
		t.Fatalf("%d of %d functions show their code in their first line", len(calls), strings.Count(source, "\tshow.Source("))
	}
	for _, c := range calls {
		if c[1] != c[3] || c[2] != "coremgr.go" {
			t.Errorf("%s shows %s of %s", c[1], c[3], c[2])
		}
	}
}
