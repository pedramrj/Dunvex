package pglocal

import (
	"regexp"
	"strings"
	"testing"
)

// The code on the installer's screen is that of the function that runs.
func TestEachStepShowsItsOwnCode(t *testing.T) {
	n := 0
	for file, src := range map[string]string{"pglocal.go": source, "pitr.go": pitrSource} {
		calls := regexp.MustCompile(`(?m)^func (?:\([^)]*\) )?(\w+)\(.*\n\tshow\.Source\("([^"]+)", \w+, "(\w+)"\)`).FindAllStringSubmatch(src, -1)
		if len(calls) != strings.Count(src, "\tshow.Source(") {
			t.Errorf("%s: %d of %d functions show their code in their first line", file, len(calls), strings.Count(src, "\tshow.Source("))
		}
		for _, c := range calls {
			if c[1] != c[3] || c[2] != file {
				t.Errorf("%s shows %s of %s", c[1], c[3], c[2])
			}
		}
		n += len(calls)
	}
	if n != 3 {
		t.Errorf("%d functions show their code", n)
	}
}

func TestWhatPgBackRestSaysIsWrong(t *testing.T) {
	for out, want := range map[string]string{
		"2026-12-22 14:00:01.123 P00  ERROR: [082]: WAL segment 000000010000000000000001 was not archived before the 60000ms timeout\n" +
			"                                    HINT: check the archive_command to ensure that all options are correct (especially --stanza).\n" +
			"2026-12-22 14:00:01.124 P00   INFO: check command end: aborted with exception [082]\n": "[082]: WAL segment 000000010000000000000001 was not archived before the 60000ms timeout",
		"runuser: failed to execute pgbackrest: No such file or directory\n": "runuser: failed to execute pgbackrest: No such file or directory",
		"": "",
	} {
		if got := complaint([]byte(out)); got != want {
			t.Errorf("%q\nwant %q", got, want)
		}
	}
}
