package coremgr

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

// "Update cores" in the SSH menu and `dunvex core install` replace a core while
// it runs. Linux lets nobody write into a program that runs ("text file busy"):
// the new one has to be a file of its own that takes over the name, and the old
// one stays as it is for as long as it runs.
func TestNewCoreLeavesTheRunningOneAlone(t *testing.T) {
	var zipped, tarred bytes.Buffer
	zw := zip.NewWriter(&zipped)
	f, err := zw.Create("core")
	if err != nil {
		t.Fatal(err)
	}
	f.Write([]byte("new"))
	zw.Close()
	gz := gzip.NewWriter(&tarred)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "core-1.0/core", Typeflag: tar.TypeReg, Mode: 0o755, Size: 3}); err != nil {
		t.Fatal(err)
	}
	tw.Write([]byte("new"))
	tw.Close()
	gz.Close()

	names := map[string]string{"core": "core"}
	for kind, extract := range map[string]func(dir string) error{
		"zip":    func(dir string) error { return extractZip(zipped.Bytes(), dir, names) },
		"tar.gz": func(dir string) error { return extractTarGz(tarred.Bytes(), dir, names) },
	} {
		dir := t.TempDir()
		core, running := filepath.Join(dir, "core"), filepath.Join(dir, "running")
		if err := os.WriteFile(core, []byte("old"), 0o755); err != nil {
			t.Fatal(err)
		}
		// a second name for the same file, which is what a process holds on to
		if err := os.Link(core, running); err != nil {
			t.Fatal(err)
		}
		if err := extract(dir); err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		in, _ := os.ReadFile(core)
		old, _ := os.ReadFile(running)
		if string(in) != "new" || string(old) != "old" {
			t.Errorf("%s: in place is %q, and the one that runs reads %q", kind, in, old)
		}
	}
}
