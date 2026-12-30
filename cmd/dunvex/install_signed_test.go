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
	key, signer := instKey(t)
	foreign, _ := instKey(t)
	good := ghtest.Archive("dunvex", []byte("the program"))
	forged := ghtest.Archive("dunvex", []byte("another program"))
	of := func(version string, archive []byte) []byte { return instList(version, instArchive, archive) }
	byUs := func(version string, archive []byte) []byte { return ed25519.Sign(key, of(version, archive)) }
	byOthers := ed25519.Sign(foreign, of("v1.48.0", good))
	const oldSSL = "openssl() { echo 'pkeyutl: Unrecognized flag'; }\n" // it reads no signatures
	const named = "DUNVEX_VERSION=$TAG\n"
	// here is an update: the Dunvex that is on this server says that about a signature
	here := func(says string) string {
		return "printf '%s\\n' '#!/bin/bash' 'case $1 in version) echo \"Dunvex v1.47.0 by Pedram\" ;; signed) echo \"" + says + "\" ;; *) exit 2 ;; esac' >\"$BIN\"; chmod +x \"$BIN\"\n"
	}
	for title, c := range map[string]struct {
		tag       string
		archive   []byte
		list, sig []byte
		server    string // what differs on this server
		installed bool
		says      string
	}{
		"signed":               {"v1.48.0", good, of("v1.48.0", good), byUs("v1.48.0", good), "", true, "signed"},
		"not signed yet":       {"v1.48.0", good, nil, nil, "", false, "not signed yet"},
		"signature taken back": {"v1.48.0", good, of("v1.48.0", good), nil, "", false, "not signed yet"},
		"list taken back":      {"v1.48.0", good, nil, byUs("v1.48.0", good), "", false, "not signed yet"},
		"a foreign key":        {"v1.48.0", good, of("v1.48.0", good), byOthers, "", false, "signature"},
		"another archive":      {"v1.48.0", forged, of("v1.48.0", good), byUs("v1.48.0", good), "", false, "signed list"},
		"another version's":    {"v1.48.0", good, of("v1.47.0", good), byUs("v1.47.0", good), "", false, "signed list"},
		// while keys are being changed, two of them sign
		"signed by two":          {"v1.48.0", good, of("v1.48.0", good), append(byOthers[:64:64], byUs("v1.48.0", good)...), "", true, "signed"},
		"signed by two others":   {"v1.48.0", good, of("v1.48.0", good), append(byOthers[:64:64], byOthers...), "", false, "signature"},
		"signed and something":   {"v1.48.0", good, of("v1.48.0", good), append(byUs("v1.48.0", good), '\n'), "", false, "signature"},
		"from before, named":     {"v1.46.2", good, nil, nil, named, true, "sha256 match"},
		"from before":            {"v1.46.2", good, nil, nil, "", false, "not signed"},
		"named and not signed":   {"v1.48.0", good, nil, nil, named, false, "not signed yet"},
		"unsigned, old openssl":  {"v1.48.0", good, nil, nil, oldSSL, false, "not signed yet"},
		"a first installation":   {"v1.48.0", good, of("v1.48.0", good), byUs("v1.48.0", good), oldSSL, true, "could not be checked"},
		"its archive is another": {"v1.48.0", forged, of("v1.48.0", good), byUs("v1.48.0", good), oldSSL, false, "signed list"},
		"an update":              {"v1.48.0", good, of("v1.48.0", good), byUs("v1.48.0", good), oldSSL + here("signed"), true, "signed, sha256 match"},
		"an update, foreign key": {"v1.48.0", good, of("v1.48.0", good), byOthers, oldSSL + here("not signed"), false, "signature"},
		"an update from v1.46.2": {"v1.48.0", good, of("v1.48.0", good), byUs("v1.48.0", good), oldSSL + here("Dunvex - VPN panel by Pedram"), true, "could not be checked"},
	} {
		t.Run(title, func(t *testing.T) {
			dir := t.TempDir()
			for n, b := range map[string][]byte{instArchive: c.archive, instArchive + ".sha256": []byte(ghtest.Sum(c.archive) + "  " + instArchive + "\n"), release.ListName: c.list, release.SigName: c.sig} {
				if b != nil {
					os.WriteFile(filepath.Join(dir, n), b, 0o644)
				}
			}
			out := instUpdate(t, dir, c.tag, signer, c.server+`(fetch_binary) 2>&1 || echo REFUSED
[ ! -e "$BIN" ] || echo "INSTALLED $(command cat "$BIN")"`)
			if strings.Contains(out, "INSTALLED the program") != c.installed || strings.Contains(out, "REFUSED") == c.installed || !strings.Contains(out, c.says) {
				t.Errorf("want installed %v and something about %q:\n%s", c.installed, c.says, out)
			}
			if c.installed && strings.Contains(out, "could not be checked") != (c.says == "could not be checked") {
				t.Errorf("whether the signature was checked:\n%s", out)
			}
		})
	}
}

const instArchive = "dunvex-linux-amd64.tar.gz"

// instKey is a key of the test's own, and its public half as install.sh has it.
func instKey(t testing.TB) (ed25519.PrivateKey, string) {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKIXPublicKey(pub)
	return key, base64.StdEncoding.EncodeToString(der)
}

// instList is the list of a release with one file.
func instList(version, name string, file []byte) []byte {
	return []byte(release.Header + "\nversion " + version + "\ntime 2026-12-31T10:00:00Z\n\n" + ghtest.Sum(file) + "  " + name + "\n")
}

// instUpdate runs body in the installer's functions: what it downloads lies in dir, and so does its BIN.
func instUpdate(t *testing.T, dir, tag, signer, body string) string {
	t.Helper()
	d := filepath.ToSlash(dir)
	body = `for c in install mv cp chmod mkdir; do unset -f $c; done
curl() { local o="" p="" u="" a; for a in "$@"; do [ "$p" = -o ] && o=$a; p=$a; u=$a; done; command cp "` + d + `/${u##*/}" "$o"; }
SIGNERS=("` + signer + `") TAG=` + tag + ` BIN="` + d + `/bin" STEP_T=10 STEP_N=2
` + body
	// in colours the note of a step stands behind it; without them it does not
	return regexp.MustCompile("\x1b\\[[?0-9;]*[A-Za-z]").ReplaceAllString(installer(t, 200, 36, false, "istanbul", body), "")
}

// GitHub says which release is the newest, and somebody may have the account
// there. So the name has to be one of Dunvex, and the installer goes to an
// older version than the one that is here only where a person named it.
func TestInstallerTakesNoOlderVersion(t *testing.T) {
	for title, c := range map[string]struct {
		newest, named, here string
		takes, says         string
	}{
		"the next one":           {"v1.48.0", "", "v1.47.0", "v1.48.0", ""},
		"the same again":         {"v1.48.0", "", "v1.48.0", "v1.48.0", ""},
		"a first installation":   {"v1.48.0", "", "", "v1.48.0", ""},
		"over a build of one's":  {"v1.48.0", "", "dev", "v1.48.0", ""},
		"ten is more than nine":  {"v1.100.0", "", "v1.99.9", "v1.100.0", ""},
		"an older one":           {"v1.46.2", "", "v1.48.0", "", "older"},
		"an older one, named":    {"v1.48.0", "v1.46.2", "v1.48.0", "v1.46.2", ""},
		"without its v":          {"1.99.0", "", "v1.48.0", "", "1.99.0"},
		"with another one":       {"V1.99.0", "", "", "", "V1.99.0"},
		"something behind it":    {"v1.99.0-rc1", "", "", "", "v1.99.0-rc1"},
		"not whole":              {"v1.99", "", "", "", "v1.99"},
		"named, and it is none":  {"v1.48.0", "1.48.0", "v1.47.0", "", "DUNVEX_VERSION"},
		"nothing came":           {"", "", "v1.47.0", "", "Could not read"},
		"a way out of its place": {"v1.48.0/../../x", "", "", "", "v1.48.0/../../x"},
	} {
		t.Run(title, func(t *testing.T) {
			body := "curl() { echo '  \"tag_name\": \"" + c.newest + "\",'; }\nTAG=\"\" STEP_T=10\n"
			if c.named != "" {
				body += "DUNVEX_VERSION=" + c.named + "\n"
			}
			out := installer(t, 200, 36, true, "istanbul", body+"(find_release "+c.here+"; echo \"TAKES $TAG\") 2>&1 || echo REFUSED")
			if c.takes != "" && !strings.Contains(out, "TAKES "+c.takes+"\n") || c.takes == "" && (!strings.Contains(out, "REFUSED") || !strings.Contains(out, c.says)) {
				t.Errorf("want %q and something about %q:\n%s", c.takes, c.says, out)
			}
		})
	}
}

// Somebody runs the installer while the version of the night is still on
// trial: the kept program stays the one that worked.
func TestInstallerKeepsTheOneThatWorked(t *testing.T) {
	key, signer := instKey(t)
	archive := ghtest.Archive("dunvex", []byte("the program"))
	list := instList("v1.49.0", instArchive, archive)
	for title, c := range map[string]struct{ marker, kept, from string }{
		"on trial":    {`{"from":"v1.47.0","to":"v1.48.0","at":1798600000,"starts":1}`, "the one that worked", "v1.47.0"},
		"cut short":   {`{"from":"v1.47.0","to":"v1.49.0","at":1798600000,"starts":0}`, "the one that worked", "v1.47.0"},
		"it is good":  {"", "echo", "v1.48.0"},
		"another one": {`{"from":"v1.45.0","to":"v1.46.0","at":1798600000,"starts":0}`, "echo", "v1.48.0"},
	} {
		t.Run(title, func(t *testing.T) {
			dir := t.TempDir()
			for n, b := range map[string][]byte{instArchive: archive, instArchive + ".sha256": []byte(ghtest.Sum(archive) + "  " + instArchive + "\n"), release.ListName: list,
				release.SigName: ed25519.Sign(key, list), "bin": []byte("#!/bin/bash\necho 'Dunvex v1.48.0 by Pedram'\n"), "bin.previous": []byte("the one that worked"), "bin.rollback": []byte(c.marker)} {
				if len(b) > 0 {
					os.WriteFile(filepath.Join(dir, n), b, 0o755)
				}
			}
			out := instUpdate(t, dir, "v1.49.0", signer, "(fetch_binary) 2>&1 || echo REFUSED")
			kept, _ := os.ReadFile(filepath.Join(dir, "bin.previous"))
			marker, _ := os.ReadFile(filepath.Join(dir, "bin.rollback"))
			if now, _ := os.ReadFile(filepath.Join(dir, "bin")); string(now) != "the program" || !strings.Contains(string(kept), c.kept) || !strings.Contains(string(marker), `"from":"`+c.from+`","to":"v1.49.0"`) {
				t.Errorf("here is %q, kept %q, noted %s\n%s", now, kept, marker, out)
			}
		})
	}
}

// Where a server's openssl is too old, the installer asks the Dunvex that is
// there. It gets one of two words, and any other answer says that this one
// does not know how.
func TestSignedCommand(t *testing.T) {
	pub, key, _ := ed25519.GenerateKey(nil)
	defer release.Trust(pub)()
	_, foreign, _ := ed25519.GenerateKey(nil)
	list := instList("v1.48.0", instArchive, nil)
	put := func(b []byte) string {
		p := filepath.Join(t.TempDir(), "file")
		os.WriteFile(p, b, 0o600)
		return p
	}
	for title, c := range map[string]struct {
		args []string
		says string
		code int
	}{
		"signed":        {[]string{"v1.48.0", put(list), put(ed25519.Sign(key, list))}, "signed\n", 0},
		"another key":   {[]string{"v1.48.0", put(list), put(ed25519.Sign(foreign, list))}, "not signed\n", 1},
		"another list":  {[]string{"v1.49.0", put(list), put(ed25519.Sign(key, list))}, "not signed\n", 1},
		"no such file":  {[]string{"v1.48.0", put(list), "nowhere"}, "not signed\n", 1},
		"nothing asked": {nil, "", 2},
	} {
		var out strings.Builder
		if code := signedCmd(c.args, &out); code != c.code || out.String() != c.says {
			t.Errorf("%s: %d %q", title, code, out.String())
		}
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
