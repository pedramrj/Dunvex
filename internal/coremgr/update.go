package coremgr

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/pedramrj/dunvex/internal/release"
	"github.com/pedramrj/dunvex/internal/selfupdate"
)

// Running is the version of this Dunvex (set by main).
var Running = ""

// Home is Dunvex's folder (set by main). The signed lists of releases are kept there.
var Home = ""

func lists() string { return filepath.Join(Home, "releases") }

// Update is a release of Dunvex that this program may take. Only a
// development build takes one without a signed list.
type Update struct {
	Version string
	List    *release.List
	from    *published // what GitHub says about it (nil: not asked yet)
}

// Newest is the newest release, if this program may take it. One that is not
// signed (release.ErrUnsigned) is not there yet, or not there any more.
func Newest() (*Update, error) {
	r, err := latest(Repo)
	if err != nil {
		return nil, err
	}
	return offered(r)
}

// Tagged is the release of a version. The list of one that was here before is
// kept, so GitHub is only asked for what is still missing.
func Tagged(version string) (*Update, error) {
	if Home != "" {
		if l, err := release.Kept(lists(), version); err == nil {
			return &Update{Version: version, List: l}, nil
		}
	}
	r, err := about(Repo, "tags/"+version)
	if err != nil {
		return nil, err
	}
	return offered(r)
}

// Offered says whether a release that runs here is still offered: one that lost
// its signature is release.ErrUnsigned.
func Offered(version string) error {
	if !release.IsRelease(version) {
		return nil
	}
	r, err := about(Repo, "tags/"+version)
	if err != nil {
		return err
	}
	if _, ok := r.asset(release.SigName); !ok {
		return fmt.Errorf("%s: %w", version, release.ErrUnsigned)
	}
	return nil
}

// LatestDunvex is the version of the newest release that this program may take.
func LatestDunvex() (string, error) {
	r, err := Newest()
	if err != nil {
		return "", err
	}
	return r.Version, nil
}

// offered reads the signed list of a release and keeps it.
func offered(r *published) (*Update, error) {
	var parts [2][]byte
	for i, name := range []string{release.ListName, release.SigName} {
		if a, ok := r.asset(name); ok {
			b, err := download(a)
			if err != nil {
				return nil, fmt.Errorf("the signed list of %s: %w", r.Tag, err)
			}
			parts[i] = b
		}
	}
	l, err := release.Open(parts[0], parts[1])
	switch {
	case errors.Is(err, release.ErrUnsigned) && !release.IsRelease(Running):
		return &Update{Version: r.Tag, from: r}, nil
	case err != nil:
		return nil, fmt.Errorf("%s: %w", r.Tag, err)
	case l.Version != r.Tag:
		return nil, fmt.Errorf("%s carries the signed list of %s", r.Tag, l.Version)
	}
	if Home != "" {
		if err := l.Keep(lists()); err != nil {
			return nil, fmt.Errorf("keeping the signed list of %s: %w", r.Tag, err)
		}
	}
	return &Update{Version: r.Tag, List: l, from: r}, nil
}

// DunvexBinary downloads the program of a version for this server's system,
// with the signed list that vouches for it.
func DunvexBinary(version string) ([]byte, *release.List, error) {
	r, err := Tagged(version)
	if err != nil {
		return nil, nil, err
	}
	b, err := r.Program(runtime.GOOS, runtime.GOARCH)
	return b, r.List, err
}

// Program downloads Dunvex itself for a system.
func (r *Update) Program(goos, goarch string) ([]byte, error) {
	name := release.Archive(goos, goarch)
	data, err := r.file(name)
	if err != nil {
		return nil, err
	}
	bin, err := member(data, "dunvex")
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return bin, r.check(goos, goarch, bin)
}

// file downloads a file of the release and checks it: against what GitHub says
// about it, and against the signed list.
func (r *Update) file(name string) ([]byte, error) {
	if r.from == nil {
		from, err := about(Repo, "tags/"+r.Version)
		if err != nil {
			return nil, err
		}
		r.from = from
	}
	a, ok := r.from.asset(name)
	if !ok {
		return nil, fmt.Errorf("%s is not in Dunvex %s", name, r.Version)
	}
	data, err := verified(r.from, a)
	if err != nil {
		return nil, err
	}
	if r.List != nil {
		if err := r.List.Check(name, data); err != nil {
			return nil, err
		}
	}
	return data, nil
}

// check holds a program against the signed list.
func (r *Update) check(goos, goarch string, bin []byte) error {
	if r.List == nil {
		return nil
	}
	return r.List.Check(release.Program(goos, goarch), bin)
}

// follows refuses a version older than the running one.
func (r *Update) follows() error {
	if r.List == nil {
		return nil
	}
	return r.List.Follows(Running)
}

// fetch brings the release's program beside the running one, checks it and
// runs it once. Nothing of the running one is touched. A program that lies
// there already is not fetched again.
func (r *Update) fetch(exe string) error {
	if err := r.follows(); err != nil {
		return err
	}
	next := nextTo(exe)
	if r.List != nil {
		if b, err := os.ReadFile(next); err == nil && r.check(runtime.GOOS, runtime.GOARCH, b) == nil {
			return nil
		}
	}
	bin, err := r.Program(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return err
	}
	if err := os.WriteFile(next, bin, 0o755); err != nil {
		os.Remove(next)
		return err
	}
	if v, err := ProgramVersion(next); err != nil || v != r.Version {
		os.Remove(next)
		return fmt.Errorf("the new program does not run as Dunvex %s (%s %v)", r.Version, v, err)
	}
	return nil
}

// Prepare does everything that takes time, while the running one goes on: the
// program is fetched, and it gets the cores that belong to it ready. left says
// which cores it will have to do without at first, and why.
func (r *Update) Prepare() (left map[string]string, err error) {
	exe, err := selfupdate.Exe()
	if err != nil {
		return nil, err
	}
	return r.prepare(exe)
}

func (r *Update) prepare(exe string) (map[string]string, error) {
	if err := r.fetch(exe); err != nil {
		return nil, err
	}
	return ReadyBy(context.Background(), nextTo(exe))
}

// ReadyBy has a program that waits to take over get its own cores ready: it
// knows best which ones belong to it (MakeReady). It opens no database. When it
// runs out of time, it starts with those that are here.
func ReadyBy(ctx context.Context, program string) (left map[string]string, err error) {
	ctx, cancel := context.WithTimeout(ctx, time.Hour)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, "--home", Home, "core", "prepare")
	cmd.WaitDelay = 10 * time.Second
	lent, stop := lend()
	defer stop()
	if lent != "" {
		cmd.Env = append(os.Environ(), lentWays+"="+lent)
	}
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil { // what came so far lies ready the next time
		return map[string]string{"set of cores": "there was no time left for others"}, nil
	}
	if err != nil {
		if !release.IsRelease(Running) {
			return nil, nil // a development build may go to a version that does not know this yet
		}
		return nil, fmt.Errorf("the new program could not get its cores ready: %v %s", err, strings.TrimSpace(string(out)))
	}
	left = map[string]string{}
	for _, line := range strings.Split(strings.ReplaceAll(string(out), "\r", ""), "\n") {
		if rest, ok := strings.CutPrefix(line, "left "); ok {
			name, why, _ := strings.Cut(rest, " ")
			left[name] = why
		}
	}
	return left, nil
}

// Swap puts the fetched program in the place of the running one. The running
// one is kept and can come back by itself (internal/selfupdate).
func (r *Update) Swap() error {
	exe, err := selfupdate.Exe()
	if err != nil {
		return err
	}
	return r.swap(exe)
}

func (r *Update) swap(exe string) error {
	if err := r.follows(); err != nil {
		return err
	}
	// it may have lain there since the evening
	next := nextTo(exe)
	b, err := os.ReadFile(next)
	if err != nil {
		return fmt.Errorf("Dunvex %s was not fetched: %w", r.Version, err)
	}
	if err := r.check(runtime.GOOS, runtime.GOARCH, b); err != nil {
		os.Remove(next)
		return err
	}
	if r.here(exe) { // somebody else was faster
		os.Remove(next)
		return nil
	}
	if err := selfupdate.Prepare(exe, Running, r.Version); err != nil {
		return err
	}
	return selfupdate.Put(next, exe)
}

// here says that the program in place is the one of this release already.
func (r *Update) here(exe string) bool {
	b, err := os.ReadFile(exe)
	return err == nil && r.List != nil && r.check(runtime.GOOS, runtime.GOARCH, b) == nil
}

// ErrHere: there is nothing to update.
var ErrHere = errors.New("the newest version is here already")

// UpdateSelf puts the newest release in the place of this program. While that
// one is still on trial, it changes nothing.
func UpdateSelf() (string, error) {
	if err := selfupdate.Unproved(); err != nil {
		return "", err
	}
	r, err := Newest()
	if err != nil {
		return "", err
	}
	exe, err := selfupdate.Exe()
	if err != nil {
		return "", err
	}
	if r.here(exe) {
		return r.Version, ErrHere
	}
	if _, err := r.prepare(exe); err != nil {
		return "", err
	}
	return r.Version, r.swap(exe)
}

// nextTo is where a new program waits, beside the running one.
func nextTo(path string) string {
	if runtime.GOOS == "windows" {
		return strings.TrimSuffix(path, ".exe") + ".next.exe"
	}
	return path + ".next"
}

var versionRe = regexp.MustCompile(`Dunvex (v?[0-9][0-9A-Za-z.\-+]*|dev)`)

// ProgramVersion runs a program's "version" command and reads what it says: a
// file that does not run on this server never takes the place of one that does.
func ProgramVersion(path string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "version").CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("the new binary does not run on this server: %v %s", err, strings.TrimSpace(string(out)))
	}
	m := versionRe.FindStringSubmatch(string(out))
	if m == nil {
		return "", fmt.Errorf("the new binary is not Dunvex (%q)", strings.TrimSpace(string(out)))
	}
	return m[1], nil
}

// verified downloads a file of a release and checks it against GitHub's digest
// or, without one, the release's own <name>.sha256: a file with neither is
// refused rather than installed unchecked.
func verified(r *published, a asset) ([]byte, error) {
	if !strings.HasPrefix(a.Digest, "sha256:") {
		if s, ok := r.asset(a.Name + ".sha256"); ok {
			sum, err := download(s)
			if err != nil {
				return nil, fmt.Errorf("the checksum of %s: %v", a.Name, err)
			}
			if f := strings.Fields(string(sum)); len(f) > 0 && len(f[0]) == 64 {
				a.Digest = "sha256:" + strings.ToLower(f[0])
			}
		}
	}
	if !strings.HasPrefix(a.Digest, "sha256:") {
		return nil, fmt.Errorf("%s in %s has no published checksum: not installing it", a.Name, r.Tag)
	}
	return download(a)
}

// member is one program of an archive.
func member(archive []byte, name string) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err != nil {
			return nil, fmt.Errorf("it holds no %s", name)
		}
		if filepath.Base(h.Name) == name && h.Typeflag == tar.TypeReg {
			return io.ReadAll(io.LimitReader(tr, 256<<20))
		}
	}
}
