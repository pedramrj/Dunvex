package coremgr

import (
	"regexp"
	"strings"
	"testing"
)

// The code on the installer's screen is that of the function that runs.
func TestEachInstallShowsItsOwnCode(t *testing.T) {
	for file, src := range map[string]string{"coremgr.go": source, "cores.go": coresSource} {
		calls := regexp.MustCompile(`(?m)^func (\w+)\(.*\n\tshow\.Source\("([^"]+)", \w+, "(\w+)"\)`).FindAllStringSubmatch(src, -1)
		if len(calls) != strings.Count(src, "\tshow.Source(") || len(calls) != 1 {
			t.Fatalf("%s: %d of %d functions show their code in their first line", file, len(calls), strings.Count(src, "\tshow.Source("))
		}
		if c := calls[0]; c[1] != c[3] || c[2] != file {
			t.Errorf("%s of %s shows %s of %s", c[1], file, c[3], c[2])
		}
	}
}
