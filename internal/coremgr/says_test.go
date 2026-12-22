package coremgr

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// The test's own program stands in for a core: it says what DUNVEX_TEST_SAYS has.
func TestMain(m *testing.M) {
	if text, ok := os.LookupEnv("DUNVEX_TEST_SAYS"); ok {
		fmt.Print(text)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// Whoever installs sing-box reads its version, not where it was built.
func TestSays(t *testing.T) {
	for text, want := range map[string]string{
		"sing-box version 1.12.4\n\nEnvironment: go1.25.1 linux/amd64\nTags: with_quic\n": "1.12.4",
		"sing-box version 1.12.4":        "1.12.4",
		"":                               "dunvex-build",
		"exec format error\n":            "dunvex-build",
		"cannot say its version today\n": "dunvex-build",
	} {
		t.Setenv("DUNVEX_TEST_SAYS", text)
		if got := says(os.Args[0], "dunvex-build"); got != want {
			t.Errorf("after %q it is %q, want %q", text, got, want)
		}
	}
	if got := says(filepath.Join(t.TempDir(), "none"), "dunvex-build"); got != "dunvex-build" {
		t.Errorf("a program that is not there is %q", got)
	}
}
