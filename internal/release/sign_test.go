package release

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// The test's own program stands in for GitHub's command line (gh): the folder
// in DUNVEX_TEST_GH is the release.
func TestMain(m *testing.M) {
	if dir := os.Getenv("DUNVEX_TEST_GH"); dir != "" {
		os.Exit(fakeGH(dir, os.Args[1:]))
	}
	os.Exit(m.Run())
}

func fakeGH(dir string, args []string) int {
	root := filepath.Dir(dir)
	log, _ := os.OpenFile(filepath.Join(root, "gh.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	fmt.Fprintln(log, strings.Join(args, " "))
	log.Close()
	after := func(flag string) string {
		for i, a := range args {
			if a == flag && i+1 < len(args) {
				return args[i+1]
			}
		}
		return ""
	}
	copyTo := func(from, to string) {
		b, _ := os.ReadFile(from)
		os.WriteFile(filepath.Join(to, filepath.Base(from)), b, 0o644)
	}
	const repo = "api repos/pedramrj/Dunvex/git/"
	switch strings.Join(args[:2], " ") {
	case repo + "ref/tags/v1.48.0": // a tag that has a message names an object of its own, and this one the commit
		fmt.Print(`{"object":{"type":"tag","sha":"abc"}}`)
	case repo + "tags/abc":
		commit, _ := os.ReadFile(filepath.Join(root, "github-tag"))
		fmt.Printf(`{"object":{"type":"commit","sha":"%s"}}`, commit)
	case "release download":
		files, _ := filepath.Glob(filepath.Join(dir, "*"))
		for _, f := range files {
			copyTo(f, after("--dir"))
		}
	case "release upload":
		for _, f := range args[3:] {
			if !strings.HasPrefix(f, "--") && filepath.IsAbs(f) {
				copyTo(f, dir)
			}
		}
	case "release delete-asset":
		if os.Remove(filepath.Join(dir, args[3])) != nil {
			fmt.Fprintln(os.Stderr, "asset not found")
			return 1
		}
	case "release edit": // hidden or for everybody to see
		signed, _ := filepath.Glob(filepath.Join(dir, ListName+"*"))
		switch strings.Join(args[2:], " ") {
		case "v1.48.0 --draft=false --repo pedramrj/Dunvex":
			if len(signed) != 2 {
				fmt.Fprintln(os.Stderr, "everybody sees a release that is not signed")
				return 1
			}
			os.Remove(filepath.Join(root, "draft"))
		case "v1.48.0 --draft=true --repo pedramrj/Dunvex":
			os.WriteFile(filepath.Join(root, "draft"), nil, 0o644)
		default:
			fmt.Fprintln(os.Stderr, "unknown flags")
			return 1
		}
	default:
		fmt.Fprintln(os.Stderr, "unknown command")
		return 1
	}
	return 0
}

// The build of the test's repository: small, and the same every time. The real
// one (scripts/build-release.sh) leaves the same kinds of files in dist.
const smallBuild = `#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
echo "== the small build"
[ ! -e made/broken ] || { echo "the compiler does not like line 7" >&2; exit 1; }
mkdir dist && cp made/*.gz dist
cp "made/country-$DBIP_COUNTRY_MONTH" dist/geoip-country.bin.gz
cp "made/city-$DBIP_CITY_MONTH" dist/geoip-city.bin.gz
cd dist
for f in *.gz; do echo "$(sha256sum < "$f" | cut -d' ' -f1)  $f" > "$f.sha256"; done
{ echo "dunvex $VERSION ($(git rev-parse HEAD))"; echo "go $(go env GOVERSION)"; echo "sing-box v1.14.4"; echo; cat *.sha256; } > BUILD-MANIFEST.txt
`

// maker is a copy of the repository as far as the sign script needs it, with
// keys of the test's own, a small build, a tagged commit and a release that
// lies in a folder: what GitHub made of the tag.
type maker struct {
	t        *testing.T
	root     string
	release  string
	temp     string
	commit   string
	key      ed25519.PrivateKey
	reserve  ed25519.PrivateKey
	files    map[string][]byte
	keyFile  string
	otherKey string

	node        string // the version of the Node that is installed
	reserveFile string
	goVersion   string // what the manifest says of the workflow's Go
}

func newMaker(t *testing.T) *maker {
	t.Helper()
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("needs node")
	}
	m := &maker{t: t, root: t.TempDir(), temp: t.TempDir(), files: map[string][]byte{}, goVersion: runtime.Version()}
	m.release = filepath.Join(m.root, "published")
	for _, d := range []string{"scripts", "internal/release/keys", "published", "bin", "secret", "made", "app"} {
		os.MkdirAll(filepath.Join(m.root, d), 0o755)
	}
	script, err := os.ReadFile("../../scripts/sign-release.mjs")
	if err != nil {
		t.Fatal(err)
	}
	m.write("scripts/sign-release.mjs", script)
	m.write("scripts/build-release.sh", []byte(smallBuild))
	node, err := exec.Command("node", "--version").Output()
	if err != nil {
		t.Fatal(err)
	}
	m.node = strings.TrimSpace(strings.TrimPrefix(string(node), "v"))
	m.tools(strings.TrimPrefix(runtime.Version(), "go"))
	key := func(name string) (ed25519.PrivateKey, string) {
		pub, key, _ := ed25519.GenerateKey(nil)
		if name != "" {
			der, _ := x509.MarshalPKIXPublicKey(pub)
			m.write("internal/release/keys/"+name, pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
		}
		der, _ := x509.MarshalPKCS8PrivateKey(key)
		file := fmt.Sprintf("secret/%x.pem", pub[:4])
		m.write(file, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
		return key, filepath.Join(m.root, file)
	}
	m.key, m.keyFile = key("dunvex-update.pub")
	m.reserve, m.reserveFile = key("dunvex-update-reserve.pub")
	_, m.otherKey = key("")
	t.Cleanup(Trust(m.key.Public().(ed25519.PublicKey)))

	gh := filepath.Join(m.root, "bin", "gh")
	if runtime.GOOS == "windows" {
		gh += ".exe"
	}
	self, _ := os.ReadFile(os.Args[0])
	os.WriteFile(gh, self, 0o755)

	// what comes out here was packed at another time than what GitHub has published
	for _, arch := range []string{"amd64", "arm64"} {
		for name, program := range map[string]string{"dunvex": "Dunvex for " + arch, "sing-box": "sing-box for " + arch} {
			m.write("made/"+name+"-linux-"+arch+".tar.gz", tgz(file{name, program}))
		}
	}
	for _, month := range []string{"2026-10", "2026-11"} {
		m.write("made/country-"+month, countryData(month))
		m.write("made/city-"+month, cityData(month))
	}
	m.git("init", "-q")
	m.tag()
	m.asBuilt()
	return m
}

// tools writes down which Go the release is built with; Node is the one that is installed.
func (m *maker) tools(goVersion string) {
	m.write("scripts/tools.lock", []byte("# the test's own\nGO_VERSION="+goVersion+"\nNODE_VERSION="+m.node+"\n"))
}

// The data of DB-IP begins with its month, in the words of scripts/geoipgen and scripts/geocitygen.
func countryData(month string) []byte {
	return zipped("DVXGEO1 DB-IP Country Lite " + month + " · db-ip.com · CC BY 4.0 which address is where")
}

func cityData(month string) []byte {
	return zipped("DVXCITY DB-IP IP to City Lite and ASN Lite " + month + " (db-ip.com, CC BY 4.0) which address is where")
}

func zipped(text string) []byte {
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	io.WriteString(gz, text)
	gz.Close()
	return b.Bytes()
}

// tag commits the source and gives the commit the tag, here and on GitHub.
func (m *maker) tag() {
	m.git("add", "scripts", "made")
	m.git("-c", "user.name=T", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "x")
	m.git("tag", "-f", "v1.48.0")
	m.commit = strings.TrimSpace(m.git("rev-parse", "HEAD"))
	m.write("github-tag", []byte(m.commit))
}

// asBuilt publishes what the workflow has honestly built from the tag.
func (m *maker) asBuilt() {
	clear(m.files)
	for _, arch := range []string{"amd64", "arm64"} {
		m.files["dunvex-linux-"+arch+".tar.gz"] = tgzOf(packing{owner: 1001, at: time.Unix(1.8e9, 0), mode: 0o755}, file{"dunvex", "Dunvex for " + arch})
		m.files["sing-box-linux-"+arch+".tar.gz"] = tgzOf(packing{owner: 1001, at: time.Unix(1.8e9, 0), mode: 0o755}, file{"sing-box", "sing-box for " + arch})
	}
	m.files["geoip-country.bin.gz"], m.files["geoip-city.bin.gz"] = countryData("2026-11"), cityData("2026-10")
	m.publish("v1.48.0", m.commit)
	m.write("draft", nil) // nobody sees it yet
}

func (m *maker) write(name string, data []byte) {
	if err := os.WriteFile(filepath.Join(m.root, name), data, 0o644); err != nil {
		m.t.Fatal(err)
	}
}

func (m *maker) git(args ...string) string {
	m.t.Helper()
	c := exec.Command("git", args...)
	c.Dir = m.root
	out, err := c.CombinedOutput()
	if err != nil {
		m.t.Fatalf("git %v: %v %s", args, err, out)
	}
	return string(out)
}

type file struct{ name, text string }

// packing is what differs between two archives of the same files.
type packing struct {
	owner int
	at    time.Time
	mode  int64
}

func tgz(files ...file) []byte { return tgzOf(packing{mode: 0o755}, files...) }

func tgzOf(p packing, files ...file) []byte {
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	for _, f := range files {
		tw.WriteHeader(&tar.Header{Name: f.name, Mode: p.mode, Uid: p.owner, ModTime: p.at, Size: int64(len(f.text)), Typeflag: tar.TypeReg})
		io.WriteString(tw, f.text)
	}
	tw.Close()
	gz.Close()
	return b.Bytes()
}

// publish writes the release as scripts/build-release.sh leaves it.
func (m *maker) publish(version, commit string) {
	old, _ := filepath.Glob(filepath.Join(m.release, "*"))
	for _, f := range old {
		os.Remove(f)
	}
	manifest := "dunvex " + version + " (" + commit + ")\ngo " + m.goVersion + "\nsing-box v1.14.4\n\n"
	for n, b := range m.files {
		line := sum(string(b)) + "  " + n + "\n"
		os.WriteFile(filepath.Join(m.release, n), b, 0o644)
		os.WriteFile(filepath.Join(m.release, n+".sha256"), []byte(line), 0o644)
		manifest += line
	}
	os.WriteFile(filepath.Join(m.release, "BUILD-MANIFEST.txt"), []byte(manifest), 0o644)
}

// hidden: the release is a draft, which nobody sees.
func (m *maker) hidden() bool {
	_, err := os.Stat(filepath.Join(m.root, "draft"))
	return err == nil
}

func (m *maker) has(name string) bool {
	_, err := os.Stat(filepath.Join(m.release, name))
	return err == nil
}

func (m *maker) run(args ...string) (string, error) {
	c := exec.Command("node", append([]string{filepath.Join(m.root, "scripts", "sign-release.mjs")}, args...)...)
	c.Dir = m.root
	c.Env = append(os.Environ(), "DUNVEX_TEST_GH="+m.release, "PATH="+filepath.Join(m.root, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"),
		"TMPDIR="+m.temp, "TMP="+m.temp, "TEMP="+m.temp, "GOPROXY=off")
	out, err := c.CombinedOutput()
	return string(out), err
}

// left names what a run has left in the folder for temporary files.
func (m *maker) left() (names []string) {
	filepath.WalkDir(m.temp, func(path string, d fs.DirEntry, _ error) error {
		if path != m.temp {
			names = append(names, d.Name())
		}
		return nil
	})
	return names
}

func TestSignScript(t *testing.T) {
	m := newMaker(t)

	// a dry run does everything but the upload, also with a throwaway key, and says where the list and its signature lie
	for _, key := range []string{m.keyFile, m.otherKey} {
		out, err := m.run("v1.48.0", "--key", key, "--dry-run")
		if err != nil {
			t.Fatalf("dry run: %v\n%s", err, out)
		}
		if m.has(ListName) || m.has(SigName) || !m.hidden() {
			t.Fatal("a dry run uploaded something")
		}
		left := m.left()
		if len(left) != 3 || !strings.Contains(out, left[0]) {
			t.Fatalf("a dry run leaves %v, want a folder with the two files that it names:\n%s", left, out)
		}
		os.RemoveAll(filepath.Join(m.temp, left[0]))
	}

	// GitHub packed its archives at another time than the build here: only what is in them counts
	out, err := m.run("v1.48.0", "--key", m.keyFile)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if m.hidden() {
		t.Errorf("it is signed, and still nobody sees it:\n%s", out)
	}
	list, _ := os.ReadFile(filepath.Join(m.release, ListName))
	sig, _ := os.ReadFile(filepath.Join(m.release, SigName))
	l, err := Open(list, sig)
	if err != nil {
		t.Fatalf("what the script signed does not open here: %v\n%s", err, list)
	}
	if l.Version != "v1.48.0" || time.Since(l.Time) > time.Hour || time.Until(l.Time) > time.Minute {
		t.Errorf("the list is of %s, %s", l.Version, l.Time)
	}
	for n, b := range m.files {
		if err := l.Check(n, b); err != nil {
			t.Error(err)
		}
	}
	for _, arch := range []string{"amd64", "arm64"} {
		if err := l.Check(Program("linux", arch), []byte("Dunvex for "+arch)); err != nil {
			t.Error(err)
		}
	}
	if strings.Contains(out, "PRIVATE") {
		t.Error("the script shows the key")
	}
	if !strings.Contains(out, "the small build") {
		t.Errorf("the script does not say what it builds:\n%s", out)
	}

	// a signature for each key, one after the other
	if out, err := m.run("v1.48.0", "--key", m.keyFile, "--key", m.reserveFile); err != nil {
		t.Fatalf("two keys: %v\n%s", err, out)
	}
	list, _ = os.ReadFile(filepath.Join(m.release, ListName))
	sig, _ = os.ReadFile(filepath.Join(m.release, SigName))
	if len(sig) != 2*ed25519.SignatureSize || !ed25519.Verify(m.key.Public().(ed25519.PublicKey), list, sig[:64]) ||
		!ed25519.Verify(m.reserve.Public().(ed25519.PublicKey), list, sig[64:]) {
		t.Errorf("two keys do not make two signatures: %d bytes", len(sig))
	}

	// a bad release loses its signature, and nobody sees it any more
	if out, err := m.run("v1.48.0", "--take-back"); err != nil || m.has(SigName) || !m.hidden() {
		t.Errorf("take back: %v\n%s", err, out)
	}
	if left := m.left(); len(left) > 0 {
		t.Errorf("it leaves %v behind", left)
	}
}

// The signature says that the maker has built every program himself. Whatever
// his own build does not explain he does not sign, and the script names it.
func TestSignScriptRefuses(t *testing.T) {
	m := newMaker(t)
	amd, core, data := "dunvex-linux-amd64.tar.gz", "sing-box-linux-arm64.tar.gz", "geoip-country.bin.gz"
	// whoever holds the GitHub account changes a file, and its sum and the manifest with it
	swap := func(name string, b []byte) func() {
		return func() { m.files[name] = b; m.publish("v1.48.0", m.commit) }
	}
	put := func(name string, b []byte) func() {
		return func() { os.WriteFile(filepath.Join(m.release, name), b, 0o644) }
	}
	genuine := file{"dunvex", "Dunvex for amd64"}
	for name, c := range map[string]struct {
		change func()
		why    string
		args   []string // else the maker's key
	}{
		"a forged program, with a manifest that fits": {change: swap(amd, tgz(file{"dunvex", "the thief's program"})), why: amd},
		"a forged program of the same size":           {change: swap(amd, tgz(file{"dunvex", strings.ToUpper(genuine.text)})), why: amd},
		"a forged core, with a manifest that fits":    {change: swap(core, tgz(file{"sing-box", "the thief's core"})), why: core},
		"forged data, with a manifest that fits":      {change: swap(data, append(countryData("2026-11"), 0)), why: data},
		"a second program under the same name":        {change: swap(amd, tgz(genuine, file{"dunvex", "the thief's program"})), why: amd},
		"a file beside the program":                   {change: swap(amd, tgz(genuine, file{"../etc/cron.d/x", "* * * * * root x"})), why: amd},
		"a program with more rights":                  {change: swap(amd, tgzOf(packing{mode: 0o4755}, genuine)), why: amd},
		"no archive at all":                           {change: swap(amd, []byte("not packed")), why: amd},
		"an unknown file that the manifest names":     {change: swap("extra.tar.gz", tgz(genuine)), why: "extra.tar.gz"},
		"an unknown file that sounds like the app":    {change: swap("Dunvex-Apple.gz", tgz(genuine)), why: "Dunvex-Apple.gz"},
		"an unknown file":                             {change: put("extra.tar.gz", tgz(genuine)), why: "extra.tar.gz"},
		"a file that was changed":                     {change: put(amd, tgz(file{"dunvex", "forged"})), why: amd},
		"a sum that does not fit":                     {change: put(core+".sha256", []byte(sum("x")+"  "+core+"\n")), why: core + ".sha256"},
		"a sum of nothing":                            {change: put("extra.sha256", []byte(sum("x")+"  extra\n")), why: "extra.sha256"},
		"a file that is missing":                      {change: func() { os.Remove(filepath.Join(m.release, amd)) }, why: amd},
		"a program that the manifest forgets too":     {change: func() { delete(m.files, core); m.publish("v1.48.0", m.commit) }, why: core},
		"no manifest":                                 {change: func() { os.Remove(filepath.Join(m.release, "BUILD-MANIFEST.txt")) }, why: "BUILD-MANIFEST.txt"},
		"another version":                             {change: func() { m.publish("v1.47.0", m.commit) }, why: "v1.47.0"},
		"another commit":                              {change: func() { m.publish("v1.48.0", strings.Repeat("0", 40)) }, why: "commit"},
		"another commit behind the tag on GitHub":     {change: func() { m.write("github-tag", []byte(strings.Repeat("0", 40))) }, why: "GitHub"},
		"a tag that this repository does not have":    {change: func() { m.git("tag", "-d", "v1.48.0") }, why: "no tag v1.48.0"},
		"other tools than the tag names":              {change: func() { m.goVersion = "go1.25.1"; m.publish("v1.48.0", m.commit) }, why: "go1.25.1"},
		"a Go that is neither here nor to be had":     {change: func() { m.tools("1.26.99"); m.tag(); m.asBuilt() }, why: "Go 1.26.99 is not on this computer"},
		"a source that does not build": {change: func() {
			m.write("made/broken", nil)
			m.tag()
			m.asBuilt()
		}, why: "line 7"},
		"a key nobody knows":                    {change: func() {}, why: "key", args: []string{"--key", m.otherKey}},
		"one known key and one that nobody has": {change: func() {}, why: "key", args: []string{"--key", m.keyFile, "--key", m.otherKey}},
		"a way around the build":                {change: func() {}, why: "--skip-build", args: []string{"--key", m.keyFile, "--skip-build"}},
	} {
		t.Run(name, func(t *testing.T) {
			os.Remove(filepath.Join(m.root, "made", "broken"))
			m.goVersion = runtime.Version()
			m.tools(strings.TrimPrefix(runtime.Version(), "go"))
			m.tag()
			m.asBuilt()
			c.change()
			if c.args == nil {
				c.args = []string{"--key", m.keyFile}
			}
			out, err := m.run(append([]string{"v1.48.0"}, c.args...)...)
			if err == nil || !strings.Contains(out, "Not signed") || !strings.Contains(out, c.why) {
				t.Errorf("%v, want something about %q:\n%s", err, c.why, out)
			}
			if m.has(ListName) || m.has(SigName) || !m.hidden() {
				t.Error("it was signed all the same")
			}
			if left := m.left(); len(left) > 0 {
				t.Errorf("it leaves %v behind", left)
			}
		})
	}
}

// The packages of the app are built on the maker's computer and cannot be made
// again to the byte. The published ones have to be the finished ones there.
func TestSignScriptWithTheApp(t *testing.T) {
	m := newMaker(t)
	app, windows, note := filepath.Join(m.root, "app"), "Dunvex-App-Windows.exe", "Dunvex-App.json"
	for n, text := range map[string]string{windows: "the app for Windows", note: "{}"} {
		os.WriteFile(filepath.Join(m.release, n), []byte(text), 0o644)
	}
	refuses := func(name, why string, args ...string) {
		t.Helper()
		out, err := m.run(append([]string{"v1.48.0", "--key", m.keyFile}, args...)...)
		if err == nil || !strings.Contains(out, why) || m.has(SigName) {
			t.Errorf("%s: %v, want something about %q:\n%s", name, err, why, out)
		}
	}
	refuses("without the folder", "Dunvex-App")
	m.write("app/"+note, []byte("{}"))
	refuses("a package that is not here", windows, "--app", app)
	m.write("app/"+windows, []byte("the app as it was built"))
	refuses("a package that is another one here", windows, "--app", app)

	m.write("app/"+windows, []byte("the app for Windows"))
	if out, err := m.run("v1.48.0", "--key", m.keyFile, "--app", app); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	list, _ := os.ReadFile(filepath.Join(m.release, ListName))
	sig, _ := os.ReadFile(filepath.Join(m.release, SigName))
	l, err := Open(list, sig)
	if err != nil {
		t.Fatal(err)
	}
	for n, text := range map[string]string{windows: "the app for Windows", note: "{}"} {
		if err := l.Check(n, []byte(text)); err != nil {
			t.Error(err)
		}
	}
}

// For a trial the script signs a folder on this computer as it is. A key that
// servers know has no place there: they would take the folder for a release.
func TestSignScriptForATrial(t *testing.T) {
	m := newMaker(t)
	m.publish("v1.48.0", strings.Repeat("0", 40))
	out, err := m.run("v1.48.0", "--dir", m.release, "--key", m.otherKey)
	if err != nil || !m.has(ListName) || !m.has(SigName) {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(out, "trial") {
		t.Errorf("nothing says that servers do not know this key:\n%s", out)
	}
	if b, _ := os.ReadFile(filepath.Join(m.root, "gh.log")); len(b) > 0 {
		t.Errorf("GitHub was asked: %s", b)
	}
	m.publish("v1.48.0", m.commit)
	if out, err := m.run("v1.48.0", "--dir", m.release, "--key", m.keyFile); err == nil || m.has(SigName) {
		t.Errorf("a folder that nobody built was signed with a key that servers know: %v\n%s", err, out)
	}
}

// The exact Go and Node stand in one place. A workflow that names one itself
// would build something that no other computer can make again.
func TestOneVersionOfTheTools(t *testing.T) {
	for _, name := range []string{"ci.yml", "release.yml"} {
		b, err := os.ReadFile("../../.github/workflows/" + name)
		if err != nil {
			t.Fatal(err)
		}
		named := 0
		for i, line := range strings.Split(string(b), "\n") {
			tool, version, ok := strings.Cut(strings.TrimSpace(line), "-version:")
			if !ok || tool != "go" && tool != "node" {
				continue
			}
			named++
			if want := "${{ steps.tools.outputs." + strings.ToUpper(tool) + "_VERSION }}"; strings.TrimSpace(version) != want {
				t.Errorf("%s:%d names the version itself: %s", name, i+1, line)
			}
		}
		if named < 2 {
			t.Errorf("%s sets up no Go and Node", name)
		}
	}
}
