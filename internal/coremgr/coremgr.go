// Package coremgr downloads and updates the proxy cores from GitHub releases.
package coremgr

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/pedramrj/dunvex/internal/geoip"
	"github.com/pedramrj/dunvex/internal/show"
)

//go:embed coremgr.go
var source string // for the installer's screen

// Repo of Dunvex itself (its releases also carry a sing-box build with per-user stats).
const Repo = "pedramrj/Dunvex"

// Direct is how GitHub is reached (nil: as usual). Tests put a GitHub of their
// own here.
var Direct http.RoundTripper

// proxyURL lets servers with poor GitHub access use a mirror prefix, e.g. https://ghfast.top/
func proxyURL(u string) string {
	if p := os.Getenv("DUNVEX_GITHUB_PROXY"); p != "" && strings.HasPrefix(u, "https://github.com/") {
		return strings.TrimRight(p, "/") + "/" + u
	}
	return u
}

type asset struct {
	Name   string `json:"name"`
	URL    string `json:"browser_download_url"`
	Digest string `json:"digest"` // "sha256:<hex>" (GitHub adds this for new uploads)
	Size   int64  `json:"size"`
}

// published is what GitHub says about a release.
type published struct {
	Tag    string  `json:"tag_name"`
	Assets []asset `json:"assets"`
}

// asset is the file of that name.
func (r *published) asset(name string) (asset, bool) {
	for _, a := range r.Assets {
		if a.Name == name {
			return a, true
		}
	}
	return asset{}, false
}

// about asks GitHub about a release: "latest" or "tags/<tag>".
func about(ways []Way, repo, which string) (*published, error) {
	h := http.Header{"Accept": {"application/vnd.github+json"}}
	if t := os.Getenv("GITHUB_TOKEN"); t != "" {
		h.Set("Authorization", "Bearer "+t)
	}
	var r *published
	_, err := get(ways, "https://api.github.com/repos/"+repo+"/releases/"+which, h, 0, nil, func(b []byte) error {
		r = &published{}
		if err := json.Unmarshal(b, r); err != nil {
			return err
		}
		if tag, ok := strings.CutPrefix(which, "tags/"); r.Tag == "" || ok && r.Tag != tag {
			return errors.New("this is no page about it")
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("GitHub API %s %s: %w", repo, which, err)
	}
	return r, nil
}

func download(a asset) ([]byte, error) {
	show.Get(proxyURL(a.URL))
	data, err := get(known(), a.URL, nil, a.Size, show.Body, func(b []byte) error {
		sum := sha256.Sum256(b)
		if want, ok := strings.CutPrefix(a.Digest, "sha256:"); ok && hex.EncodeToString(sum[:]) != want {
			return errors.New("checksum mismatch")
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", a.Name, err)
	}
	return data, nil
}

func exe(n string) string {
	if runtime.GOOS == "windows" {
		return n + ".exe"
	}
	return n
}

// writeAtomic writes a file next to the target and renames it in place.
func writeAtomic(path string, data []byte, mode os.FileMode) error {
	tmp := path + ".new"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		os.Remove(tmp) // a full disk leaves half of it
		return err
	}
	if runtime.GOOS == "windows" {
		os.Remove(path)
	}
	return os.Rename(tmp, path)
}

func extractZip(data []byte, dir string, names map[string]string) error {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	os.MkdirAll(dir, 0o755)
	found := 0
	for _, f := range zr.File {
		base := filepath.Base(f.Name)
		out, ok := names[base]
		if !ok || f.FileInfo().IsDir() {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return err
		}
		if err := writeAtomic(filepath.Join(dir, out), b, 0o755); err != nil {
			return err
		}
		found++
	}
	if found == 0 {
		return fmt.Errorf("archive did not contain the expected files")
	}
	return nil
}

func extractTarGz(data []byte, dir string, names map[string]string) error {
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	os.MkdirAll(dir, 0o755)
	found := 0
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		out, ok := names[filepath.Base(h.Name)]
		if !ok || h.Typeflag != tar.TypeReg {
			continue
		}
		b, err := io.ReadAll(tr)
		if err != nil {
			return err
		}
		if err := writeAtomic(filepath.Join(dir, out), b, 0o755); err != nil {
			return err
		}
		found++
	}
	if found == 0 {
		return fmt.Errorf("archive did not contain the expected files")
	}
	return nil
}

// GeoIPFile is the offline country data, kept in the Dunvex home folder.
const GeoIPFile = "geoip-country.bin.gz"

// InstallGeoIP downloads the country data published with the newest Dunvex
// release (built from DB-IP's free database) into dir, checking it first.
func InstallGeoIP(dir string) (string, error) {
	show.Source("coremgr.go", source, "InstallGeoIP")
	u, err := Newest()
	if err != nil {
		return "", err
	}
	data, err := u.file(GeoIPFile)
	if err != nil {
		return "", err
	}
	db, err := geoip.Read(bytes.NewReader(data))
	if err != nil {
		return "", fmt.Errorf("%s: %w", GeoIPFile, err)
	}
	if err := writeAtomic(filepath.Join(dir, GeoIPFile), data, 0o644); err != nil {
		return "", err
	}
	src := db.Source
	if city, err := installGeoCity(u, dir); err == nil && city != "" {
		src += "; " + city
	}
	return src, nil
}

// GeoCityFile is the optional city and network data (cities on the world map,
// the network each user connects from), kept next to the country data.
const GeoCityFile = "geoip-city.bin.gz"

// installGeoCity downloads the city data when the release publishes it. It is
// optional: older releases do not have it and the map then shows countries.
func installGeoCity(u *Update, dir string) (string, error) {
	if _, ok := u.asset(GeoCityFile); !ok {
		return "", nil
	}
	data, err := u.file(GeoCityFile)
	if err != nil {
		return "", err
	}
	db, err := geoip.ReadCity(bytes.NewReader(data))
	if err != nil {
		return "", fmt.Errorf("%s: %w", GeoCityFile, err)
	}
	return db.Source, writeAtomic(filepath.Join(dir, GeoCityFile), data, 0o644)
}
