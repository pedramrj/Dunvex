// Package release tells a genuine release of Dunvex from any other file.
//
// Every release carries RELEASE-LIST.txt: its version, the time it was signed,
// and the name and SHA-256 of each of its files. RELEASE-LIST.txt.sig is the
// Ed25519 signature of that list, made on the maker's own computer
// (scripts/sign-release.mjs) with a key that GitHub never sees. The panel, a
// server and the command line install nothing that such a list does not name:
// servers update themselves every night, so whoever got hold of the GitHub
// account must still not be able to hand them a program.
//
// Two public keys are built in, the one in use and a reserve. A release signed
// with either can bring a program with other keys, so a key is replaced by an
// ordinary update.
package release

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	_ "embed"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	// ListName and SigName are the names of the two files in a release.
	ListName = "RELEASE-LIST.txt"
	SigName  = ListName + ".sig"
	// Header is the first line of a list.
	Header = "Dunvex release list 1"
	// MaxList is far more than a list needs.
	MaxList = 64 << 10
)

// ErrUnsigned: there is no list, or no signature. A release is like that for
// the minutes until it is signed, and again when it was taken back.
var ErrUnsigned = errors.New("the release is not signed")

// ErrForged: there is a signature, and it is not Dunvex's.
var ErrForged = errors.New("the signature is not Dunvex's: nothing of it is installed")

//go:embed keys/dunvex-update.pub
var keyInUse []byte

//go:embed keys/dunvex-update-reserve.pub
var keyInReserve []byte

var keys = []ed25519.PublicKey{mustKey(keyInUse), mustKey(keyInReserve)}

func mustKey(text []byte) ed25519.PublicKey {
	block, _ := pem.Decode(text)
	if block == nil {
		panic("release: a built-in key is no PEM")
	}
	k, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		panic("release: a built-in key cannot be read: " + err.Error())
	}
	return k.(ed25519.PublicKey)
}

// Trust has a test use keys of its own, and returns the way back. A program
// outside a test cannot change what it trusts.
func Trust(k ...ed25519.PublicKey) (back func()) {
	if !testing.Testing() {
		panic("release: only tests bring keys of their own")
	}
	was := keys
	keys = k
	return func() { keys = was }
}

// List is a signed list of a release's files.
type List struct {
	Version  string
	Time     time.Time
	files    map[string]string // name → SHA-256 in hex
	raw, sig []byte
}

var (
	versionLine = regexp.MustCompile(`^v\d{1,5}\.\d{1,5}\.\d{1,5}$`)
	// a file of the release, or a program inside one of its archives ("archive:program")
	fileLine = regexp.MustCompile(`^([0-9a-f]{64})  ([A-Za-z0-9][A-Za-z0-9._-]{0,99}(?::[A-Za-z0-9][A-Za-z0-9._-]{0,99})?)$`)
)

// MaxSig is the most that a signature file holds: four signatures of 64 bytes,
// one after another. One is the rule. While keys are being changed, the old one
// and the new one both sign, so that a server which missed a release still
// knows one of them.
const MaxSig = 4 * ed25519.SignatureSize

// signed says whether one of the signatures is by a key that this Dunvex knows.
func signed(list, sigs []byte) bool {
	if len(sigs) > MaxSig || len(sigs)%ed25519.SignatureSize != 0 {
		return false
	}
	for sig := range slices.Chunk(sigs, ed25519.SignatureSize) {
		if slices.ContainsFunc(keys, func(k ed25519.PublicKey) bool { return ed25519.Verify(k, list, sig) }) {
			return true
		}
	}
	return false
}

// Open checks the signature of a list and reads it. Nothing of a list is
// looked at before its signature holds.
func Open(list, sig []byte) (*List, error) {
	if len(list) == 0 || len(sig) == 0 {
		return nil, ErrUnsigned
	}
	if len(list) > MaxList || !signed(list, sig) {
		return nil, ErrForged
	}
	lines := strings.Split(strings.TrimSuffix(string(list), "\n"), "\n")
	if len(lines) < 5 || lines[0] != Header {
		return nil, errors.New("this is not a list that this Dunvex can read")
	}
	l := &List{files: map[string]string{}, raw: bytes.Clone(list), sig: bytes.Clone(sig)}
	var ok bool
	if l.Version, ok = strings.CutPrefix(lines[1], "version "); !ok || !versionLine.MatchString(l.Version) {
		return nil, errors.New("the list names no version")
	}
	at, ok := strings.CutPrefix(lines[2], "time ")
	t, err := time.Parse(time.RFC3339, at)
	if !ok || err != nil {
		return nil, errors.New("the list has no time")
	}
	l.Time = t.UTC()
	if lines[3] != "" {
		return nil, errors.New("the list has no empty line before its files")
	}
	for _, line := range lines[4:] {
		m := fileLine.FindStringSubmatch(line)
		if m == nil {
			return nil, fmt.Errorf("the list has a line that is no file: %.80q", line)
		}
		if l.files[m[2]] != "" {
			return nil, fmt.Errorf("the list names %s twice", m[2])
		}
		l.files[m[2]] = m[1]
	}
	return l, nil
}

// Raw is the list and its signature as they were signed, to be handed on.
func (l *List) Raw() (list, sig []byte) { return l.raw, l.sig }

// Sum is the SHA-256 of a file, in hex ("": the list does not name it). The
// program inside an archive is "archive.tar.gz:program".
func (l *List) Sum(name string) string { return l.files[name] }

// Check says whether data is the file of that name.
func (l *List) Check(name string, data []byte) error {
	want := l.files[name]
	if want == "" {
		return fmt.Errorf("%s is not on the signed list of %s", name, l.Version)
	}
	got := sha256.Sum256(data)
	if hex.EncodeToString(got[:]) != want {
		return fmt.Errorf("%s is not the file that was signed for %s", name, l.Version)
	}
	return nil
}

// Follows says whether a server that runs the version given may take this
// release: never an older one than it runs, whoever signed it. A development
// build takes any.
func (l *List) Follows(running string) error {
	if IsRelease(running) && Compare(l.Version, running) < 0 {
		return fmt.Errorf("%s is older than %s, which runs here", l.Version, running)
	}
	return nil
}

// Program is the name of Dunvex itself on a list, for a system like linux and amd64.
func Program(goos, goarch string) string { return Archive(goos, goarch) + ":dunvex" }

// Archive is the file of a release that holds Dunvex for a system.
func Archive(goos, goarch string) string { return "dunvex-" + goos + "-" + goarch + ".tar.gz" }

// ---------------------------------------------------------------- versions

// IsRelease tells a release ("v1.48.0") from a development build.
func IsRelease(v string) bool {
	_, ok := parse(v)
	return ok
}

// Compare compares two versions (-1, 0, 1). Anything that is no version, like
// a development build, counts as older than a release.
func Compare(a, b string) int {
	pa, oka := parse(a)
	pb, okb := parse(b)
	switch {
	case !oka && !okb:
		return 0
	case !oka:
		return -1
	case !okb:
		return 1
	}
	return slices.Compare(pa[:], pb[:])
}

func parse(v string) ([3]int, bool) {
	var out [3]int
	v = strings.TrimPrefix(v, "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

// ---------------------------------------------------------------- kept lists

// keepLists is how many lists stay: the running version, the one before it and one more.
const keepLists = 3

// Keep writes the list and its signature into dir, and drops the ones of
// versions long gone.
func (l *List) Keep(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	base := filepath.Join(dir, l.Version)
	for name, data := range map[string][]byte{base + ".txt": l.raw, base + ".txt.sig": l.sig} {
		if err := os.WriteFile(name+".new", data, 0o644); err != nil {
			return err
		}
		if err := os.Rename(name+".new", name); err != nil {
			return err
		}
	}
	files, _ := filepath.Glob(filepath.Join(dir, "v*.txt"))
	slices.SortFunc(files, func(a, b string) int { return Compare(keptVersion(b), keptVersion(a)) })
	for i, f := range files {
		if i >= keepLists {
			os.Remove(f)
			os.Remove(f + ".sig")
		}
	}
	return nil
}

func keptVersion(path string) string { return strings.TrimSuffix(filepath.Base(path), ".txt") }

// Kept opens the list of a version that Keep wrote (ErrUnsigned: there is none).
func Kept(dir, version string) (*List, error) {
	if !versionLine.MatchString(version) {
		return nil, ErrUnsigned
	}
	list, _ := os.ReadFile(filepath.Join(dir, version+".txt"))
	sig, _ := os.ReadFile(filepath.Join(dir, version+".txt.sig"))
	l, err := Open(list, sig)
	if err == nil && l.Version != version {
		return nil, fmt.Errorf("the list kept for %s is that of %s", version, l.Version)
	}
	return l, err
}
