package backup

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/store"
)

func dumpBytes() []byte { return append(append([]byte{}, store.DumpMagic...), []byte("…rows…")...) }

// A bundle carries the database and the folders, checked on the way back.
func TestBundleRoundTrip(t *testing.T) {
	src := t.TempDir()
	certs, receipts := filepath.Join(src, "certs"), filepath.Join(src, "receipts")
	os.MkdirAll(certs, 0o700)
	os.MkdirAll(filepath.Join(receipts, "2026"), 0o700)
	os.WriteFile(filepath.Join(certs, "panel-client.crt"), []byte("CERT-A"), 0o600)
	os.WriteFile(filepath.Join(certs, "panel-client.key"), []byte("KEY-A"), 0o600)
	os.WriteFile(filepath.Join(receipts, "2026", "r1.jpg"), []byte("JPEG"), 0o600)
	dirs := map[string]string{DirCerts: certs, DirReceipts: receipts, DirSupport: filepath.Join(src, "support")} // support: none yet
	db := dumpBytes()

	for _, pass := range []string{"", "a long passphrase"} {
		b, man, err := makeBundle(db, dirs, true, "vpn.example.com", time.Unix(1_800_000_000, 0))
		if err != nil {
			t.Fatal(err)
		}
		if !IsBundle(b) || len(man.Files) != 4 || man.MediaSkipped {
			t.Fatalf("bundle: %v %+v", IsBundle(b), man)
		}
		if pass != "" {
			b, _ = Encrypt(b, pass)
		}
		up, err := Unpack(b, pass)
		if err != nil {
			t.Fatal(err)
		}
		if string(up.DB) != string(db) || string(up.Files["certs/panel-client.key"]) != "KEY-A" || string(up.Files["receipts/2026/r1.jpg"]) != "JPEG" {
			t.Errorf("unpacked (%q): %v", pass, up.Files)
		}
	}
	// one changed byte is refused
	b, _, _ := makeBundle(db, dirs, true, "", time.Now())
	i := strings.Index(string(b), "KEY-A")
	b[i] = 'X'
	if _, err := Unpack(b, ""); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Errorf("a damaged bundle: %v", err)
	}
	// the small copy (for Telegram) has no media
	small, man, _ := makeBundle(db, dirs, false, "", time.Now())
	up, _ := Unpack(small, "")
	if !man.MediaSkipped || up.Files["receipts/2026/r1.jpg"] != nil || up.Files["certs/panel-client.crt"] == nil {
		t.Errorf("small copy: %+v", man)
	}
	// an older, database-only backup still opens
	if up, err := Unpack(gz(db), ""); err != nil || up.Manifest != nil || string(up.DB) != string(db) {
		t.Errorf("database-only: %v", err)
	}
}

// A backup says which Dunvex made it. One of a later version may hold what this
// one does not know, so it is refused; a later fix of the same version is not.
func TestABackupOfANewerDunvexIsRefused(t *testing.T) {
	t.Cleanup(func() { store.Release = "" })
	made := func(by string) []byte {
		store.Release = by
		b, man, err := makeBundle(dumpBytes(), nil, true, "", time.Now())
		if err != nil || man.Dunvex != by {
			t.Fatalf("%+v %v", man, err)
		}
		return b
	}
	for _, c := range []struct {
		by, here string
		refused  bool
	}{
		{"v1.47.0", "v1.46.3", true},
		{"v2.0.0", "v1.46.3", true},
		{"v1.100.0", "v1.46.3", true},
		{"v1.46.9", "v1.46.3", false},
		{"v1.46.3", "v1.46.3", false},
		{"v1.9.0", "v1.46.3", false},
		{"v0.99.0", "v1.0.0", false},
		{"", "v1.46.3", false}, // from before it was written there
		{"dev", "v1.46.3", false},
		{"v1.47.0", "dev", false},
		{"v1.47.0-test", "v1.46.3", true},
	} {
		b := made(c.by)
		store.Release = c.here
		if _, err := Unpack(b, ""); errors.Is(err, store.ErrNewer) != c.refused || !c.refused && err != nil {
			t.Errorf("made by %q, on %q: %v", c.by, c.here, err)
		}
	}
}

func putFiles(files map[string][]byte, dirs map[string]string, now time.Time) ([]placed, error) {
	ps, err := placing(files, dirs, now)
	if err != nil {
		return nil, err
	}
	return ps, place(ps)
}

// Restoring files: the identity is put back (the replaced one kept), nothing
// newer is overwritten, and nothing leaves its folder.
func TestRestoreFiles(t *testing.T) {
	dst := t.TempDir()
	certs, receipts := filepath.Join(dst, "certs"), filepath.Join(dst, "receipts")
	os.MkdirAll(certs, 0o700)
	os.MkdirAll(receipts, 0o700)
	os.WriteFile(filepath.Join(certs, "panel-client.crt"), []byte("CERT-NEW-SERVER"), 0o600)
	os.WriteFile(filepath.Join(certs, "vpn.example.com.crt"), []byte("RENEWED"), 0o600)
	os.WriteFile(filepath.Join(receipts, "r1.jpg"), []byte("KEEP"), 0o600)
	dirs := map[string]string{DirCerts: certs, DirReceipts: receipts}
	files := map[string][]byte{
		"certs/panel-client.crt":    []byte("CERT-A"),
		"certs/vpn.example.com.crt": []byte("OLDER"),
		"receipts/r1.jpg":           []byte("FROM-BACKUP"),
		"receipts/r2.jpg":           []byte("R2"),
	}
	if _, err := putFiles(files, dirs, time.Unix(1_800_000_000, 0)); err != nil {
		t.Fatal(err)
	}
	read := func(p string) string { b, _ := os.ReadFile(p); return string(b) }
	if read(filepath.Join(certs, "panel-client.crt")) != "CERT-A" {
		t.Error("the identity was not restored")
	}
	if kept, _ := filepath.Glob(filepath.Join(certs, "panel-client.crt.before-restore-*")); len(kept) != 1 || read(kept[0]) != "CERT-NEW-SERVER" {
		t.Errorf("the replaced identity should be kept: %v", kept)
	}
	if read(filepath.Join(certs, "vpn.example.com.crt")) != "RENEWED" || read(filepath.Join(receipts, "r1.jpg")) != "KEEP" || read(filepath.Join(receipts, "r2.jpg")) != "R2" {
		t.Error("a newer file was overwritten, or a missing one not added")
	}
	if _, err := putFiles(map[string][]byte{"receipts/../../escape": []byte("x")}, dirs, time.Now()); err == nil {
		t.Error("a file outside its folder was written")
	}
}

// The way back puts the old files themselves back, and never deletes what the
// restore did not make, also where something that is not a file is in the way.
func TestRestoreFilesUndo(t *testing.T) {
	root := t.TempDir()
	t.Cleanup(func() { // Windows keeps a replaced file for as long as its virus scanner reads it
		for i := 0; os.RemoveAll(root) != nil && i < 100; i++ {
			time.Sleep(20 * time.Millisecond)
		}
	})
	certs, receipts := filepath.Join(root, "certs"), filepath.Join(root, "receipts")
	for _, dir := range []string{certs, receipts, filepath.Join(certs, "panel-client.key"), filepath.Join(receipts, "r1.jpg")} {
		os.MkdirAll(dir, 0o700)
	}
	os.WriteFile(filepath.Join(certs, "panel-client.crt"), []byte("MINE"), 0o600)
	dirs := map[string]string{DirCerts: certs, DirReceipts: receipts}
	list := func() string {
		var out []string
		for _, dir := range []string{certs, receipts} {
			es, _ := os.ReadDir(dir)
			for _, e := range es {
				if strings.HasSuffix(e.Name(), ".tmp") { // the scanner's, see above
					continue
				}
				b, _ := os.ReadFile(filepath.Join(dir, e.Name()))
				out = append(out, e.Name()+"="+string(b))
			}
		}
		return strings.Join(out, " ")
	}
	before := list()

	// receipts: what is there stays, whatever it is
	ps, err := putFiles(map[string][]byte{"certs/panel-client.crt": []byte("THEIRS"), "receipts/r1.jpg": []byte("x"), "receipts/r2.jpg": []byte("x")}, dirs, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if now := list(); !strings.HasPrefix(now, "panel-client.crt=THEIRS panel-client.crt.before-restore-") || !strings.HasSuffix(now, " panel-client.key= r1.jpg= r2.jpg=x") {
		t.Errorf("restored: %s", now)
	}
	for range 2 { // (a start that is killed while it takes them back leaves the rest to the next one)
		if err := takeBack(ps); err != nil {
			t.Fatal(err)
		}
		if now := list(); now != before {
			t.Errorf("after the way back: %s", now)
		}
	}

	// an identity that cannot be read cannot be kept: no restore
	if _, err := putFiles(map[string][]byte{"certs/panel-client.crt": []byte("THEIRS"), "certs/panel-client.key": []byte("THEIRS")}, dirs, time.Now()); err == nil {
		t.Error("replaced what it could not read")
	}
	if now := list(); now != before {
		t.Errorf("after a restore that failed: %s", now)
	}
}

// Copies kept in the same second get names of their own instead of
// overwriting one another (two restores in a row, say).
func TestFreeName(t *testing.T) {
	base := filepath.Join(t.TempDir(), "before-restore-20261202-162725")
	want := []string{base + ".dump", base + "-2.dump", base + "-3.dump"}
	for _, w := range want {
		got := FreeName(base, ".dump")
		if got != w {
			t.Fatalf("FreeName = %s, want %s", got, w)
		}
		if err := os.WriteFile(got, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if !Valid(filepath.Base(want[1])) {
		t.Fatalf("%s is not a valid backup name", filepath.Base(want[1]))
	}
	keep := filepath.Join(filepath.Dir(base), "panel-client.key.before-restore-20261202-162725")
	os.WriteFile(keep, []byte("first"), 0o600)
	if got := FreeName(keep, ""); got != keep+"-2" {
		t.Fatalf("a kept identity would be overwritten: %s", got)
	}
}
