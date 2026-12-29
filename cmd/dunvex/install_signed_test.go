package main

import (
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/ghtest"
	"github.com/pedramrj/dunvex/internal/release"
)

// The installer fetches from the same places as an update, or from the mirror
// that somebody named to it, so it looks at the signature as well, wherever the
// server's openssl can read one.
func TestInstallerChecksTheSignature(t *testing.T) {
	if out, _ := exec.Command(instBash(t), "-c", "openssl pkeyutl -help 2>&1").CombinedOutput(); !strings.Contains(string(out), "-rawin") {
		t.Skip("needs an openssl from 3.0 on")
	}
	pub, key, _ := ed25519.GenerateKey(nil)
	_, foreign, _ := ed25519.GenerateKey(nil)
	der, _ := x509.MarshalPKIXPublicKey(pub)
	const name = "dunvex-linux-amd64.tar.gz"
	good := ghtest.Archive("dunvex", []byte("the program"))
	forged := ghtest.Archive("dunvex", []byte("another program"))
	list := func(version string, archive []byte) []byte {
		return []byte(release.Header + "\nversion " + version + "\ntime 2026-12-31T10:00:00Z\n\n" + ghtest.Sum(archive) + "  " + name + "\n")
	}
	for title, c := range map[string]struct {
		tag       string
		archive   []byte
		list, sig []byte
		old       bool // the server's openssl reads no signatures
		installed bool
		says      string
	}{
		"signed":               {"v1.48.0", good, list("v1.48.0", good), ed25519.Sign(key, list("v1.48.0", good)), false, true, "signed"},
		"not signed yet":       {"v1.48.0", good, nil, nil, false, false, "not signed yet"},
		"signature taken back": {"v1.48.0", good, list("v1.48.0", good), nil, false, false, "not signed yet"},
		"a foreign key":        {"v1.48.0", good, list("v1.48.0", good), ed25519.Sign(foreign, list("v1.48.0", good)), false, false, "signature"},
		"another archive":      {"v1.48.0", forged, list("v1.48.0", good), ed25519.Sign(key, list("v1.48.0", good)), false, false, "signed list"},
		"another version's":    {"v1.48.0", good, list("v1.47.0", good), ed25519.Sign(key, list("v1.47.0", good)), false, false, "signed list"},
		"from before":          {"v1.46.2", good, nil, nil, false, true, "sha256 match"},
		"an old openssl":       {"v1.48.0", good, nil, nil, true, true, "too old"},
	} {
		t.Run(title, func(t *testing.T) {
			dir := t.TempDir()
			for n, b := range map[string][]byte{name: c.archive, name + ".sha256": []byte(ghtest.Sum(c.archive) + "  " + name + "\n"), release.ListName: c.list, release.SigName: c.sig} {
				if b != nil {
					os.WriteFile(filepath.Join(dir, n), b, 0o644)
				}
			}
			body := `for c in install mv cp chmod mkdir; do unset -f $c; done
curl() { local o="" p="" u="" a; for a in "$@"; do [ "$p" = -o ] && o=$a; p=$a; u=$a; done; command cp "` + filepath.ToSlash(dir) + `/${u##*/}" "$o"; }
SIGNERS=("` + base64.StdEncoding.EncodeToString(der) + `") TAG=` + c.tag + ` BIN="` + filepath.ToSlash(dir) + `/bin" STEP_T=10 STEP_N=2
`
			if c.old {
				body += "openssl() { echo 'pkeyutl: Unrecognized flag'; }\n"
			}
			body += `(fetch_binary) 2>&1 || echo REFUSED
[ ! -e "$BIN" ] || echo "INSTALLED $(command cat "$BIN")"`
			// in colours the note of a step stands behind it; without them it does not
			out := regexp.MustCompile("\x1b\\[[?0-9;]*[A-Za-z]").ReplaceAllString(installer(t, 200, 36, false, "istanbul", body), "")
			if strings.Contains(out, "INSTALLED the program") != c.installed || strings.Contains(out, "REFUSED") == c.installed || !strings.Contains(out, c.says) {
				t.Errorf("want installed %v and something about %q:\n%s", c.installed, c.says, out)
			}
		})
	}
}

// The keys in the installer are the ones that the program has built in.
func TestInstallerKnowsTheSameKeys(t *testing.T) {
	src, err := os.ReadFile("../../install.sh")
	if err != nil {
		t.Fatal(err)
	}
	line := regexp.MustCompile(`(?m)^SIGNERS=\((.*)\)$`).FindStringSubmatch(string(src))
	if line == nil {
		t.Fatal("install.sh names no keys")
	}
	var want []string
	for _, f := range []string{"dunvex-update.pub", "dunvex-update-reserve.pub"} {
		b, err := os.ReadFile("../../internal/release/keys/" + f)
		if err != nil {
			t.Fatal(err)
		}
		want = append(want, `"`+strings.Split(string(b), "\n")[1]+`"`)
	}
	if line[1] != strings.Join(want, " ") {
		t.Errorf("install.sh has %s\nthe program has %s", line[1], strings.Join(want, " "))
	}
}
