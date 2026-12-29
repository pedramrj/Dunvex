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
	log, _ := os.OpenFile(filepath.Join(filepath.Dir(dir), "gh.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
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
	switch strings.Join(args[:2], " ") {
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
	default:
		fmt.Fprintln(os.Stderr, "unknown command")
		return 1
	}
	return 0
}

// maker is a copy of the repository as far as the sign script needs it, with
// keys of the test's own, a tagged commit and a release that lies in a folder.
type maker struct {
	t        *testing.T
	root     string
	release  string
	commit   string
	key      ed25519.PrivateKey
	files    map[string][]byte
	keyFile  string
	otherKey string
}

func newMaker(t *testing.T) *maker {
	t.Helper()
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("needs node")
	}
	m := &maker{t: t, root: t.TempDir(), files: map[string][]byte{}}
	m.release = filepath.Join(m.root, "published")
	for _, d := range []string{"scripts", "internal/release/keys", "published", "bin", "secret"} {
		os.MkdirAll(filepath.Join(m.root, d), 0o755)
	}
	script, err := os.ReadFile("../../scripts/sign-release.mjs")
	if err != nil {
		t.Fatal(err)
	}
	m.write("scripts/sign-release.mjs", script)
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
	key("dunvex-update-reserve.pub")
	_, m.otherKey = key("")
	t.Cleanup(Trust(m.key.Public().(ed25519.PublicKey)))

	gh := filepath.Join(m.root, "bin", "gh")
	if runtime.GOOS == "windows" {
		gh += ".exe"
	}
	self, _ := os.ReadFile(os.Args[0])
	os.WriteFile(gh, self, 0o755)

	for _, args := range [][]string{{"init", "-q"}, {"add", "scripts"}, {"-c", "user.name=T", "-c", "user.email=t@example.com", "commit", "-q", "-m", "x"}, {"tag", "v1.48.0"}} {
		m.git(args...)
	}
	m.commit = strings.TrimSpace(m.git("rev-parse", "HEAD"))
	for _, arch := range []string{"amd64", "arm64"} {
		m.files["dunvex-linux-"+arch+".tar.gz"] = tgz("dunvex", "Dunvex for "+arch)
		m.files["sing-box-linux-"+arch+".tar.gz"] = tgz("sing-box", "sing-box for "+arch)
	}
	m.publish("v1.48.0", m.commit)
	return m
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

func tgz(name, program string) []byte {
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(program)), Typeflag: tar.TypeReg})
	io.WriteString(tw, program)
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
	manifest := "dunvex " + version + " (" + commit + ")\ngo go1.26.12\nsing-box v1.14.4\n\n"
	for n, b := range m.files {
		line := sum(string(b)) + "  " + n + "\n"
		os.WriteFile(filepath.Join(m.release, n), b, 0o644)
		os.WriteFile(filepath.Join(m.release, n+".sha256"), []byte(line), 0o644)
		manifest += line
	}
	os.WriteFile(filepath.Join(m.release, "BUILD-MANIFEST.txt"), []byte(manifest), 0o644)
}

func (m *maker) has(name string) bool {
	_, err := os.Stat(filepath.Join(m.release, name))
	return err == nil
}

func (m *maker) run(args ...string) (string, error) {
	c := exec.Command("node", append([]string{filepath.Join(m.root, "scripts", "sign-release.mjs")}, args...)...)
	c.Dir = m.root
	c.Env = append(os.Environ(), "DUNVEX_TEST_GH="+m.release, "PATH="+filepath.Join(m.root, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	out, err := c.CombinedOutput()
	return string(out), err
}

func TestSignScript(t *testing.T) {
	m := newMaker(t)

	// a dry run does everything but the upload, also with a throwaway key
	for _, key := range []string{m.keyFile, m.otherKey} {
		out, err := m.run("v1.48.0", "--key", key, "--dry-run")
		if err != nil {
			t.Fatalf("dry run: %v\n%s", err, out)
		}
		if m.has(ListName) || m.has(SigName) {
			t.Fatal("a dry run uploaded something")
		}
	}

	out, err := m.run("v1.48.0", "--key", m.keyFile)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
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

	// a bad release loses its signature
	if out, err := m.run("v1.48.0", "--take-back"); err != nil || m.has(SigName) {
		t.Errorf("take back: %v\n%s", err, out)
	}
}

// What was published must be what was built, from the commit of the tag, and
// the key must be one that servers know.
func TestSignScriptRefuses(t *testing.T) {
	m := newMaker(t)
	amd := "dunvex-linux-amd64.tar.gz"
	for name, c := range map[string]struct {
		change func()
		key    string
		why    string
	}{
		"a file that was changed": {func() { os.WriteFile(filepath.Join(m.release, amd), tgz("dunvex", "forged"), 0o644) }, m.keyFile, amd},
		"a file that is missing":  {func() { os.Remove(filepath.Join(m.release, amd)) }, m.keyFile, amd},
		"a file nobody built":     {func() { os.WriteFile(filepath.Join(m.release, "extra.tar.gz"), []byte("x"), 0o644) }, m.keyFile, "extra.tar.gz"},
		"another version":         {func() { m.publish("v1.47.0", m.commit) }, m.keyFile, "v1.47.0"},
		"another commit":          {func() { m.publish("v1.48.0", strings.Repeat("0", 40)) }, m.keyFile, "commit"},
		"no manifest":             {func() { os.Remove(filepath.Join(m.release, "BUILD-MANIFEST.txt")) }, m.keyFile, "BUILD-MANIFEST.txt"},
		"a key nobody knows":      {func() {}, m.otherKey, "key"},
	} {
		t.Run(name, func(t *testing.T) {
			m.publish("v1.48.0", m.commit)
			c.change()
			out, err := m.run("v1.48.0", "--key", c.key)
			if err == nil || !strings.Contains(out, c.why) {
				t.Errorf("%v, want something about %q:\n%s", err, c.why, out)
			}
			if m.has(ListName) || m.has(SigName) {
				t.Error("it was signed all the same")
			}
		})
	}
}

// For a trial the script signs a folder on this computer, with a key of its own.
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
}
