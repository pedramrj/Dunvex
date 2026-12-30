package release

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"
)

// newKey makes a throwaway pair and has the test trust it.
func newKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(Trust(pub))
	return key
}

func sum(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// madeList is a list as scripts/sign-release.mjs writes it.
func madeList(version string) []byte {
	return []byte(Header + "\nversion " + version + "\ntime 2026-12-31T10:00:00Z\n\n" +
		sum("archive") + "  dunvex-linux-amd64.tar.gz\n" +
		sum("program") + "  dunvex-linux-amd64.tar.gz:dunvex\n")
}

func TestTwoKeysAreBuiltIn(t *testing.T) {
	if len(keys) != 2 {
		t.Fatalf("%d keys are built in, want the one in use and the reserve", len(keys))
	}
	for i, k := range keys {
		if len(k) != ed25519.PublicKeySize {
			t.Errorf("key %d has %d bytes", i, len(k))
		}
	}
	if keys[0].Equal(keys[1]) {
		t.Error("the reserve is the key in use")
	}
}

func TestSignedListOpens(t *testing.T) {
	key := newKey(t)
	raw := madeList("v1.48.0")
	l, err := Open(raw, ed25519.Sign(key, raw))
	if err != nil {
		t.Fatal(err)
	}
	if l.Version != "v1.48.0" || !l.Time.Equal(time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("read %s of %s", l.Version, l.Time)
	}
	if err := l.Check("dunvex-linux-amd64.tar.gz", []byte("archive")); err != nil {
		t.Errorf("the archive as published: %v", err)
	}
	if err := l.Check("dunvex-linux-amd64.tar.gz:dunvex", []byte("program")); err != nil {
		t.Errorf("the program in it: %v", err)
	}
	if err := l.Check("dunvex-linux-amd64.tar.gz", []byte("another one")); err == nil {
		t.Error("another archive under that name passed")
	}
	if err := l.Check("sing-box-linux-amd64.tar.gz", []byte("archive")); err == nil {
		t.Error("a file that the list does not name passed")
	}
}

// The reserve key opens a list as the key in use does: that is how a lost key
// is replaced by an ordinary update.
func TestEitherKeyOpensAList(t *testing.T) {
	one, _, _ := ed25519.GenerateKey(nil)
	two, key, _ := ed25519.GenerateKey(nil)
	t.Cleanup(Trust(one, two))
	raw := madeList("v1.48.0")
	if _, err := Open(raw, ed25519.Sign(key, raw)); err != nil {
		t.Errorf("signed with the second key: %v", err)
	}
}

// While keys are being changed, the old one and the new one both sign: their
// signatures stand one after another. A server that knows one of them can read
// the list, and one that knows none cannot.
func TestSeveralSignatures(t *testing.T) {
	key := newKey(t)
	raw := madeList("v1.48.0")
	good := ed25519.Sign(key, raw)
	others := make([]byte, 0, 4*ed25519.SignatureSize)
	for range 4 {
		_, k, _ := ed25519.GenerateKey(nil)
		others = append(others, ed25519.Sign(k, raw)...)
	}
	for at := range 4 {
		sigs := append(append(append([]byte{}, others[:at*64]...), good...), others[(at+1)*64:]...)
		l, err := Open(raw, sigs)
		if err != nil {
			t.Errorf("the good one is number %d: %v", at+1, err)
			continue
		}
		if _, sig := l.Raw(); string(sig) != string(sigs) {
			t.Error("not all of them are handed on")
		}
	}
	for name, sigs := range map[string][]byte{
		"none of them is known":       others,
		"five of them":                append(append([]byte{}, others...), good...),
		"a good one with something":   append(append([]byte{}, good...), '\n'),
		"half a one before it":        append(append([]byte{}, others[:32]...), good...),
		"a good one across the seams": append(append(append([]byte{}, others[:32]...), good...), others[:32]...),
	} {
		if _, err := Open(raw, sigs); !errors.Is(err, ErrForged) {
			t.Errorf("%s: %v, want ErrForged", name, err)
		}
	}
}

func TestForgedListStaysShut(t *testing.T) {
	key := newKey(t)
	_, other, _ := ed25519.GenerateKey(nil)
	raw := madeList("v1.48.0")
	sig := ed25519.Sign(key, raw)
	flipped := append([]byte{}, sig...)
	flipped[7] ^= 1
	for name, c := range map[string]struct{ raw, sig []byte }{
		"another version under the same signature": {[]byte(strings.Replace(string(raw), "v1.48.0", "v1.49.0", 1)), sig},
		"another sum under the same signature":     {[]byte(strings.Replace(string(raw), sum("program"), sum("forged"), 1)), sig},
		"signed with a key nobody knows":           {raw, ed25519.Sign(other, raw)},
		"a damaged signature":                      {raw, flipped},
		"half a signature":                         {raw, sig[:32]},
		"a line more at the end":                   {append(append([]byte{}, raw...), '\n'), sig},
	} {
		if _, err := Open(c.raw, c.sig); !errors.Is(err, ErrForged) {
			t.Errorf("%s: %v, want ErrForged", name, err)
		}
	}
	for name, c := range map[string]struct{ raw, sig []byte }{
		"no signature": {raw, nil}, "no list": {nil, sig}, "nothing": {nil, nil},
	} {
		if _, err := Open(c.raw, c.sig); !errors.Is(err, ErrUnsigned) {
			t.Errorf("%s: %v, want ErrUnsigned", name, err)
		}
	}
}

// What a key signed by mistake is no list yet: it must also read as one.
func TestSignedNonsenseStaysShut(t *testing.T) {
	key := newKey(t)
	good := string(madeList("v1.48.0"))
	for name, raw := range map[string]string{
		"another document":       "Dunvex v1.48.0\n",
		"a list of the future":   strings.Replace(good, Header, "Dunvex release list 2", 1),
		"no version":             strings.Replace(good, "version v1.48.0\n", "", 1),
		"a development version":  strings.Replace(good, "v1.48.0", "dev", 1),
		"half a version":         strings.Replace(good, "v1.48.0", "v1.48", 1),
		"no time":                strings.Replace(good, "time 2026-12-31T10:00:00Z\n", "", 1),
		"no files":               good[:strings.Index(good, "\n\n")+2],
		"a sum too short":        strings.Replace(good, sum("archive"), sum("archive")[:60], 1),
		"a path instead of name": strings.Replace(good, "  dunvex-linux-amd64.tar.gz\n", "  ../dunvex\n", 1),
		"one name twice":         good + sum("again") + "  dunvex-linux-amd64.tar.gz\n",
		"a list without an end":  good + strings.Repeat("a", MaxList),
	} {
		if _, err := Open([]byte(raw), ed25519.Sign(key, []byte(raw))); err == nil {
			t.Errorf("%s was read as a list", name)
		}
	}
}

func TestNeverAnOlderVersion(t *testing.T) {
	key := newKey(t)
	for _, c := range []struct {
		list, running string
		ok            bool
	}{
		{"v1.48.0", "v1.47.3", true},
		{"v1.48.0", "v1.48.0", true}, // the same once more: a repair
		{"v1.48.0", "v1.48.1", false},
		{"v1.9.0", "v1.10.0", false},
		{"v2.0.0", "v1.99.99", true},
		{"v1.48.0", "dev", true}, // a development build takes any
	} {
		raw := madeList(c.list)
		l, err := Open(raw, ed25519.Sign(key, raw))
		if err != nil {
			t.Fatal(err)
		}
		if err := l.Follows(c.running); (err == nil) != c.ok {
			t.Errorf("%s over %s: %v", c.list, c.running, err)
		}
	}
}

func TestCompare(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"v1.17.0", "v1.17.0", 0}, {"v1.17.0", "v1.18.0", -1}, {"v1.18.1", "v1.18.0", 1}, {"v1.9.9", "v1.10.0", -1},
		{"dev", "v1.0.0", -1}, {"v1.0.0", "dev", 1}, {"dev", "", 0}, {"v1.18.0-rc1", "v1.18.0", 0},
	} {
		if got := Compare(c.a, c.b); got != c.want {
			t.Errorf("Compare(%s, %s) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
	if IsRelease("dev") || IsRelease("") || !IsRelease("v1.48.0") {
		t.Error("a release is told from a development build by its version")
	}
}

// A list is kept beside the program, so that the panel can hand it to its
// servers later. What lies there is opened like one that came over the net.
func TestKeptList(t *testing.T) {
	key := newKey(t)
	dir := t.TempDir()
	if _, err := Kept(dir, "v1.48.0"); !errors.Is(err, ErrUnsigned) {
		t.Errorf("nothing kept yet: %v", err)
	}
	for _, v := range []string{"v1.45.0", "v1.46.0", "v1.47.0", "v1.48.0"} {
		raw := madeList(v)
		l, err := Open(raw, ed25519.Sign(key, raw))
		if err != nil {
			t.Fatal(err)
		}
		if err := l.Keep(dir); err != nil {
			t.Fatal(err)
		}
	}
	l, err := Kept(dir, "v1.48.0")
	if err != nil || l.Version != "v1.48.0" {
		t.Fatalf("kept: %v %v", l, err)
	}
	if raw, sig := l.Raw(); string(raw) != string(madeList("v1.48.0")) || len(sig) != ed25519.SignatureSize {
		t.Error("what was kept is not what was signed")
	}
	if _, err := Kept(dir, "v1.45.0"); err == nil {
		t.Error("the lists of versions long gone are kept for ever")
	}
	if _, err := Kept(dir, "../v1.48.0"); err == nil {
		t.Error("a path was taken for a version")
	}
}
