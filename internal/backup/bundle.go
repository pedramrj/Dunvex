package backup

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/pedramrj/dunvex/internal/store"
)

// A full backup is a bundle: a plain tar (`tar -tf` lists it) with
//
//	manifest.json   what is in it, each file's size and SHA-256
//	database.dump   the database (pg_dump)
//	certs/…         the panel's identity that paired nodes pin, and its certificates
//	receipts/…      the shop's payment receipts
//	support/…       photos sent to support
//
// so a restore on a new server gets back control of the nodes and the media
// too, not only the rows. It is encrypted as a whole when a passphrase is set.

// BundleFormat is the bundle layout's version.
const BundleFormat = 1

// Version is the running Dunvex ("v1.46.0"), set by main: backups say which one
// made them.
var Version string

// newer says whether a release is of a later version than the running one. Later
// fixes of the same version (v1.46.3 on v1.46.1) are not.
func newer(release string) bool {
	var a, b, x, y int
	if _, err := fmt.Sscanf(release, "v%d.%d.", &a, &b); err != nil {
		return false // a development build, or not known
	}
	if _, err := fmt.Sscanf(Version, "v%d.%d.", &x, &y); err != nil {
		return false
	}
	return a > x || a == x && b > y
}

// Manifest describes a bundle.
type Manifest struct {
	Format       int          `json:"format"`
	Dunvex       string       `json:"dunvex,omitempty"` // the version that made it
	Created      int64        `json:"created"`
	Server       string       `json:"server,omitempty"`
	Files        []BundleFile `json:"files"`
	MediaSkipped bool         `json:"mediaSkipped,omitempty"` // receipts and photos left out (a copy small enough for Telegram)
}

// BundleFile is one file of a bundle.
type BundleFile struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// Folder kinds of a bundle.
const (
	DirCerts    = "certs"
	DirReceipts = "receipts"
	DirSupport  = "support"
)

// isMedia reports whether a folder holds media (left out of a small copy).
func isMedia(dir string) bool { return dir == DirReceipts || dir == DirSupport }

// IsBundle reports whether data (decrypted) is a bundle.
func IsBundle(data []byte) bool { return len(data) > 262 && string(data[257:262]) == "ustar" }

// makeBundle packs the database and the folders (name → path on disk).
func makeBundle(db []byte, dirs map[string]string, media bool, server string, now time.Time) ([]byte, Manifest, error) {
	type entry struct {
		name string
		data []byte
	}
	entries := []entry{{"database.dump", db}}
	names := make([]string, 0, len(dirs))
	for n := range dirs {
		names = append(names, n)
	}
	sort.Strings(names)
	skipped := false
	for _, n := range names {
		if isMedia(n) && !media {
			skipped = true
			continue
		}
		root := dirs[n]
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					return nil // a folder nothing was put in yet
				}
				return err
			}
			if !d.Type().IsRegular() {
				return nil // folders are made on restore; links are never followed
			}
			rel, err := filepath.Rel(root, p)
			if err != nil {
				return err
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			entries = append(entries, entry{path.Join(n, filepath.ToSlash(rel)), b})
			return nil
		})
		if err != nil {
			return nil, Manifest{}, fmt.Errorf("reading %s: %v", n, err)
		}
	}
	man := Manifest{Format: BundleFormat, Dunvex: Version, Created: now.Unix(), Server: server, MediaSkipped: skipped}
	for _, e := range entries {
		sum := sha256.Sum256(e.data)
		man.Files = append(man.Files, BundleFile{Path: e.name, Size: int64(len(e.data)), SHA256: hex.EncodeToString(sum[:])})
	}
	mj, _ := json.MarshalIndent(man, "", "  ")
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, e := range append([]entry{{"manifest.json", mj}}, entries...) {
		if err := tw.WriteHeader(&tar.Header{Name: e.name, Mode: 0o600, Size: int64(len(e.data)), ModTime: now, Format: tar.FormatUSTAR}); err != nil {
			return nil, Manifest{}, err
		}
		if _, err := tw.Write(e.data); err != nil {
			return nil, Manifest{}, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, Manifest{}, err
	}
	return buf.Bytes(), man, nil
}

// Unpacked is a backup ready to restore.
type Unpacked struct {
	Plain    []byte            // the whole backup, without its encryption
	DB       []byte            // what store.RestoreFile loads
	Files    map[string][]byte // a bundle's other files, by path in it (checked against the manifest)
	Manifest *Manifest         // nil for a database-only backup
}

// Unpack opens a backup in any of its forms: a bundle, or a database-only
// file (plain, gzipped, encrypted). A bundle's files are checked against its
// manifest; a damaged or unknown one is refused.
func Unpack(data []byte, pass string) (*Unpacked, error) {
	plain, err := decrypt(data, pass)
	if err != nil {
		return nil, err
	}
	if !IsBundle(plain) {
		db, err := Open(plain, "")
		if err != nil {
			return nil, err
		}
		return &Unpacked{Plain: plain, DB: db}, nil
	}
	tr := tar.NewReader(bytes.NewReader(plain))
	files := map[string][]byte{}
	var man *Manifest
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("the backup is damaged: %v", err)
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		name := path.Clean(h.Name)
		if strings.HasPrefix(name, "/") || strings.HasPrefix(name, "..") || strings.Contains(name, "/../") {
			return nil, fmt.Errorf("the backup has a file outside its folders: %s", h.Name)
		}
		b, err := io.ReadAll(io.LimitReader(tr, 2<<30))
		if err != nil {
			return nil, fmt.Errorf("the backup is damaged: %v", err)
		}
		if name == "manifest.json" {
			man = &Manifest{}
			if err := json.Unmarshal(b, man); err != nil {
				return nil, fmt.Errorf("the backup's manifest is damaged: %v", err)
			}
			continue
		}
		files[name] = b
	}
	if man == nil {
		return nil, store.ErrNotDunvex
	}
	if man.Format > BundleFormat || newer(man.Dunvex) {
		return nil, store.ErrNewer
	}
	for _, f := range man.Files {
		b, ok := files[f.Path]
		sum := sha256.Sum256(b)
		if !ok || int64(len(b)) != f.Size || hex.EncodeToString(sum[:]) != f.SHA256 {
			return nil, fmt.Errorf("the backup is damaged: %s does not match its manifest", f.Path)
		}
	}
	db, err := Open(files["database.dump"], "")
	if err != nil {
		return nil, err
	}
	delete(files, "database.dump")
	return &Unpacked{Plain: plain, DB: db, Files: files, Manifest: man}, nil
}

// FreeName is base+ext, or base-2+ext, base-3+ext and so on when that one is
// taken, so two copies kept in the same second never overwrite each other.
func FreeName(base, ext string) string {
	p := base + ext
	for i := 2; i < 1000; i++ {
		if _, err := os.Stat(p); errors.Is(err, fs.ErrNotExist) {
			return p
		}
		p = fmt.Sprintf("%s-%d%s", base, i, ext)
	}
	return p
}

// placed is a file that a restore puts into the panel's folders.
type placed struct {
	Path string `json:"path"`
	Kept string `json:"kept,omitempty"` // a copy of the one it replaces ("": none was there)
	data []byte
}

// placing says where a bundle's files go (name in the bundle → path on disk),
// and touches nothing. The panel's identity (what paired nodes pin) is always
// put back, the replaced one kept beside it; other certificates and the media go
// only where nothing is in their place, so a newer certificate or receipt on
// this server is never overwritten.
func placing(files map[string][]byte, dirs map[string]string, now time.Time) ([]placed, error) {
	stamp := now.Format("20060102-150405")
	var ps []placed
	for _, name := range slices.Sorted(maps.Keys(files)) {
		b := files[name]
		top, rest, ok := strings.Cut(name, "/")
		root := dirs[top]
		if !ok || root == "" || rest == "" {
			continue // not something this version restores
		}
		target := filepath.Join(root, filepath.FromSlash(rest))
		if rel, err := filepath.Rel(root, target); err != nil || strings.HasPrefix(rel, "..") {
			return nil, fmt.Errorf("the backup has a file outside its folders: %s", name)
		}
		identity := top == DirCerts && strings.HasPrefix(path.Base(name), "panel-client.")
		switch cur, err := os.ReadFile(target); {
		case errors.Is(err, fs.ErrNotExist):
			ps = append(ps, placed{Path: target, data: b})
		case !identity || err == nil && bytes.Equal(cur, b):
			continue
		case err != nil:
			return nil, fmt.Errorf("keeping the current %s: %v", name, err)
		default:
			ps = append(ps, placed{Path: target, Kept: FreeName(target+".before-restore-"+stamp, ""), data: b})
		}
	}
	return ps, nil
}

// place puts the files there. Until it returns, one may be cut short when the
// power goes: they have to be listed on the disk before (see staged.Files).
func place(ps []placed) error {
	dirs := map[string]bool{}
	for _, p := range ps {
		dir := filepath.Dir(p.Path)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		if p.Kept != "" {
			cur, err := os.ReadFile(p.Path)
			if err == nil {
				err = replaceFile(p.Kept, cur)
			}
			if err != nil {
				return fmt.Errorf("keeping the current %s: %v", filepath.Base(p.Path), err)
			}
		}
		if err := os.WriteFile(p.Path, p.data, 0o600); err != nil {
			return fmt.Errorf("writing %s: %v", filepath.Base(p.Path), err)
		}
		dirs[dir] = true
	}
	for dir := range dirs {
		flush(dir)
	}
	return nil
}

// errFilesStay is the other failure a restore cannot undo (see
// store.ErrNotPutBack): what it put into the panel's folders.
var errFilesStay = errors.New("files of the backup could not be taken out again")

// takeBack undoes place, as far as that came: a file that was replaced comes
// back itself, and one that was added goes. Done twice, it does nothing more.
func takeBack(ps []placed) error {
	var stays error
	for _, p := range slices.Backward(ps) {
		var err error
		if p.Kept == "" {
			err = os.Remove(p.Path)
		} else {
			err = os.Rename(p.Kept, p.Path) // in one step, or the copy stays
			os.Remove(p.Kept + ".part")
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) && stays == nil {
			stays = fmt.Errorf("%w (%v)", errFilesStay, err)
		}
	}
	return stays
}
