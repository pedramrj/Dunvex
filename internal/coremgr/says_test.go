package coremgr

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The test's own program stands in for a core or a new Dunvex: it says what
// DUNVEX_TEST_SAYS has, notes in the file DUNVEX_TEST_GIVEN what it was told,
// and fails when that ends in DUNVEX_TEST_EXIT.
func TestMain(m *testing.M) {
	if text, ok := os.LookupEnv("DUNVEX_TEST_SAYS"); ok {
		told := strings.Join(os.Args[1:], " ")
		if path := os.Getenv("DUNVEX_TEST_GIVEN"); path != "" {
			f, _ := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
			fmt.Fprintln(f, told)
			if what := os.Getenv("DUNVEX_TEST_BORROWS"); what != "" && strings.HasSuffix(told, "core prepare") {
				fmt.Fprintln(f, borrows(what))
			}
			f.Close()
		}
		fmt.Print(text)
		if end := os.Getenv("DUNVEX_TEST_EXIT"); end != "" && strings.HasSuffix(told, end) {
			os.Exit(3)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// borrows says what each of the ways that somebody lends this program brings.
func borrows(what string) string {
	var out []string
	for _, w := range Borrowed() {
		b, err := w.get(what, nil, nil, 0)
		if err != nil {
			b = []byte(err.Error())
		}
		out = append(out, w.Name+map[bool]string{true: " passes on"}[w.Passes]+": "+string(b))
	}
	return strings.Join(out, ", ")
}

// folder is a test's own one. Windows holds on to a program for a moment after
// it ran, so it is taken away with patience.
func folder(t testing.TB) string {
	t.Helper()
	dir := t.TempDir()
	t.Cleanup(func() {
		for i := 0; i < 100 && os.RemoveAll(dir) != nil; i++ {
			time.Sleep(100 * time.Millisecond)
		}
	})
	return dir
}

// Each core has its own way to say its version.
func TestSays(t *testing.T) {
	bin := folder(t)
	for _, c := range cores {
		if err := os.WriteFile(filepath.Join(bin, exe(c.name)), program(t), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct{ core, text, want string }{
		{"xray", "Xray 26.11.9 (Xray, Penetrates Everything.) 676eaf6 (go1.26.0 linux/amd64)\nA unified platform for anti-censorship.\n", "26.11.9"},
		{"sing-box", "sing-box version 1.12.4\n\nEnvironment: go1.25.1 linux/amd64\nTags: with_quic,with_v2ray_api\n", "1.12.4"},
		{"sing-box", "", ""},
		{"mtg", "2.3.0 (go1.25.0: 2026-11-03T07:50:52Z on 1a2b3c)\n", "2.3.0"},
		{"amneziawg-go", "amneziawg-go 0.0.20250522\n\nUserspace AmneziaWG daemon for linux-amd64.\n", "0.0.20250522"},
		{"mita", "INFO 3.39.0\n", "3.39.0"},
		{"trusttunnel", "1.3.1\n", "1.3.1"},
		{"usque", "loading the config\nusque version: v4.2.1\ncommit: 1a2b3c\n", "4.2.1"},
		{"cloudflared", "cloudflared version 2026.11.2 (built 2026-11-18-1512 UTC)\n", "2026.11.2"},
		{"slipstream-server", "slipstream-server 0.1\n", "0.1"},
		{"vaydns-server", "what it prints does not matter", ""},
	} {
		t.Setenv("DUNVEX_TEST_SAYS", c.text)
		if got, _ := Says(c.core, bin, bin); got != c.want {
			t.Errorf("%s says %q, read as %q, want %q", c.core, c.text, got, c.want)
		}
	}
	t.Setenv("DUNVEX_TEST_SAYS", "sing-box version 1.12.4\nTags: with_quic,with_v2ray_api\n")
	if _, tags := Says("sing-box", bin, bin); len(tags) != 2 || tags[1] != "with_v2ray_api" {
		t.Errorf("the tags of sing-box: %q", tags)
	}
	if err := os.WriteFile(filepath.Join(bin, exe("amneziawg-go")+".version"), []byte("v3.1.20261116\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, _ := Says("amneziawg-go", bin, bin); got != "v3.1.20261116" {
		t.Errorf("amneziawg-go with its version beside it: %q", got)
	}
	if got, _ := Says("xray", folder(t), bin); got != "" {
		t.Errorf("a core that is not there says %q", got)
	}
}

// What the real program of every core says at the version in cores.lock, word
// for word. Whoever moves a pin puts in what the new program says: a core that
// is read as another version than its own is fetched and started again every
// night, with a message and a cut for the people on it.
func TestEveryCoreIsReadAsItsOwnVersion(t *testing.T) {
	said := map[string]string{
		"xray":              "Xray 26.11.9 (Xray, Penetrates Everything.) 676eaf6 (go1.27.3 linux/amd64)\nA unified platform for anti-censorship.\n",
		"sing-box":          "sing-box version 1.14.4\n\nEnvironment: go1.26.11 linux/amd64\nTags: with_gvisor,with_quic,with_v2ray_api\n",
		"mtg":               "2.3.0 (go1.26.10: 2026-11-03T07:30:43Z on 5899a2f5b3bda263a885c3da450388a198f67cda, modules checksum c8hKLxV6kHEM+x/PbW1pzJ7KxO+fa1Gv85iraBnUggs=)\n",
		"amneziawg-go":      "amneziawg-go 0.0.20250522\n\nUserspace AmneziaWG daemon for linux-amd64.\nInformation available at https://amnezia.org\n",
		"mita":              "3.39.0\n",
		"trusttunnel":       "1.3.1\n",
		"usque":             "usque version: v4.2.1\nCommit: 1a2b3c\nBuild Date: 2026-11-02T10:11:12Z\n",
		"cloudflared":       "cloudflared version 2026.11.2 (built 2026-11-18-1512 UTC)\n",
		"slipstream-server": "slipstream-server 0.1\n", // 0.1.1 still calls itself so
		"vaydns-server":     "flag provided but not defined: -version\n",
	}
	was := Running
	Running = "v1.48.0"
	t.Cleanup(func() { Running = was })
	github(t, "v1.48.0") // it has no core to give: one that is asked for stays behind
	bin := folder(t)
	sums := map[string]string{}
	for _, c := range cores {
		file := filepath.Join(bin, onDisk(c.name))
		if err := os.WriteFile(file, program(t), 0o755); err != nil {
			t.Fatal(err)
		}
		if c.inside == nil { // the download is the program itself
			sums[c.key+"_SHA256_AMD64"] = Sum(file)
		}
	}
	lockWith(t, sums)
	if err := os.WriteFile(filepath.Join(bin, onDisk("amneziawg-go")+".version"), []byte(lock["AWG_TAG"]+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	read := func(name string) string {
		t.Setenv("DUNVEX_TEST_SAYS", said[name])
		v, _ := saysOn(name, "linux", "amd64", bin, bin)
		return v
	}
	for _, c := range cores {
		if said[c.name] == "" {
			t.Errorf("nobody wrote down what %s says", c.name)
			continue
		}
		if v := read(c.name); compareCores(v, CoreVersion(c.name)) != 0 || Older(c.name, v) {
			t.Errorf("%s %s says %q and is read as %q", c.name, CoreVersion(c.name), said[c.name], v)
		}
	}
	left, err := makeReady(bin, "linux", "amd64", read, func(string, string) error { return nil })
	if err != nil || len(left) != 0 {
		t.Errorf("the night would fetch again: %v %v", left, err)
	}
}

// The file alone does not make a core of this release run here: Slipstream
// needs a library that older systems lack.
func TestTheRightFileThatDoesNotRunSaysNothing(t *testing.T) {
	bin := folder(t)
	file := filepath.Join(bin, onDisk("slipstream-server"))
	if err := os.WriteFile(file, program(t), 0o755); err != nil {
		t.Fatal(err)
	}
	lockWith(t, map[string]string{"SLIPSTREAM_SHA256_AMD64": Sum(file)})
	t.Setenv("DUNVEX_TEST_SAYS", "error while loading shared libraries: libcrypto.so.3")
	t.Setenv("DUNVEX_TEST_EXIT", "--version")
	if v, _ := saysOn("slipstream-server", "linux", "amd64", bin, bin); v != "" {
		t.Errorf("it is read as %q", v)
	}
}
