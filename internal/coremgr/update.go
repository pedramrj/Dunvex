package coremgr

import (
	"archive/tar"
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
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
	passed  bool       // GitHub itself is out of reach: the signed list says it all

	// Beside is what else is written here before the change, in bytes by
	// folder: there has to be room for that too.
	Beside map[string]int64
}

// Newest is the newest release, if this program may take it. One that is not
// signed (release.ErrUnsigned) is not there yet, or not there any more.
func Newest() (*Update, error) { return find("latest") }

// find looks for a release of Dunvex: "latest", or "tags/<version>". What
// GitHub says itself, directly or over WARP, is the answer. What a server
// passes on is only that server's word: all of them are asked, each has to
// bring the signed list along, and the highest version whose signature holds
// counts. So one that was broken into can hide no release.
func find(which string) (*Update, error) {
	var own, others []Way
	for _, w := range known() {
		if w.Passes {
			others = append(others, w)
		} else {
			own = append(own, w)
		}
	}
	r, err := about(own, Repo, which)
	if err == nil {
		return offered(r)
	}
	if !errors.Is(err, ErrOutOfReach) {
		return nil, err
	}
	var errs several
	errors.As(err, &errs)
	errs = slices.Clone(errs)
	var best *Update
	var by Way
	for _, w := range others {
		u, err := w.vouched(which)
		if err != nil {
			errs = append(errs, w.failed(err))
		} else if best == nil || release.Compare(u.Version, best.Version) > 0 {
			best, by = u, w
		}
	}
	if best != nil {
		by.worked()
		return best, best.keep()
	}
	for _, why := range []error{release.ErrForged, release.ErrUnsigned} {
		for _, err := range errs {
			if errors.Is(err, why) {
				return nil, err
			}
		}
	}
	return nil, fmt.Errorf("%w: %w", ErrOutOfReach, errs)
}

// vouched is a release as a server passes it on, with the signed list that
// comes the same way. Of what the server says, only that list counts.
func (w Way) vouched(which string) (*Update, error) {
	version, ok := strings.CutPrefix(which, "tags/")
	if !ok {
		r, err := about([]Way{w}, Repo, which)
		if err != nil {
			return nil, err
		}
		version = r.Tag
	}
	var parts [2][]byte
	for i, name := range []string{release.ListName, release.SigName} {
		what := site + version + "/" + name
		if !takes(what) {
			return nil, fmt.Errorf("%.40q is no version", version)
		}
		b, err := w.get(what, nil, nil, 0)
		if a := (answered{}); err != nil && !(errors.As(err, &a) && a.code == http.StatusNotFound) {
			return nil, fmt.Errorf("the signed list of %s: %w", version, err)
		}
		parts[i] = b
	}
	l, err := release.Open(parts[0], parts[1])
	if err == nil && l.Version != version {
		err = fmt.Errorf("it carries the signed list of %s", l.Version)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", version, err)
	}
	return &Update{Version: version, List: l, passed: true}, nil
}

// keep keeps the signed list, for the other servers.
func (r *Update) keep() error {
	if Home == "" {
		return nil
	}
	if err := r.List.Keep(lists()); err != nil {
		return fmt.Errorf("keeping the signed list of %s: %w", r.Version, err)
	}
	return nil
}

// asset is a file of the release, with its digest: as GitHub says it, or where
// GitHub is out of reach as the signed list does.
func (r *Update) asset(name string) (asset, bool) {
	switch {
	case r.from != nil:
		return r.from.asset(name)
	case r.passed && r.List != nil && r.List.Sum(name) != "":
		return asset{Name: name, URL: site + r.Version + "/" + name, Digest: "sha256:" + r.List.Sum(name)}, true
	}
	return asset{}, false
}

// Tagged is the release of a version. The list of one that was here before is
// kept, so GitHub is only asked for what is still missing.
func Tagged(version string) (*Update, error) {
	if Home != "" {
		if l, err := release.Kept(lists(), version); err == nil {
			return &Update{Version: version, List: l}, nil
		}
	}
	return find("tags/" + version)
}

// Offered says whether a release that runs here is still offered: one that lost
// its signature is release.ErrUnsigned.
func Offered(version string) error {
	if !release.IsRelease(version) {
		return nil
	}
	_, err := find("tags/" + version)
	return err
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
	u := &Update{Version: r.Tag, List: l, from: r}
	return u, u.keep()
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
// about it, and against the signed list. Where only servers bring it, nobody
// but the list says what it has to be.
func (r *Update) file(name string) ([]byte, error) {
	if r.from == nil && !r.passed {
		own := slices.DeleteFunc(known(), func(w Way) bool { return w.Passes })
		from, err := about(own, Repo, "tags/"+r.Version)
		switch {
		case err == nil:
			r.from = from
		case r.List != nil && errors.Is(err, ErrOutOfReach):
			r.passed = true
		default:
			return nil, err
		}
	}
	a, ok := r.asset(name)
	if !ok {
		return nil, fmt.Errorf("%s is not in Dunvex %s", name, r.Version)
	}
	data, err := verified(cmp.Or(r.from, &published{Tag: r.Version}), a)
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

// toCome is what the change still writes once the new program lies ready, in
// bytes by folder: a copy of the running one, and what goes Beside.
func (r *Update) toCome(exe string) map[string]int64 {
	need := map[string]int64{filepath.Dir(exe): size(exe)}
	for dir, n := range r.Beside {
		need[dir] += n
	}
	return need
}

// Room says whether there is room for that (selfupdate.ErrFull).
func (r *Update) Room() error {
	exe, err := selfupdate.Exe()
	if err != nil {
		return err
	}
	return selfupdate.Room(r.toCome(exe))
}

func size(path string) int64 {
	if st, err := os.Stat(path); err == nil {
		return st.Size()
	}
	return 0
}

// fetch brings the release's program beside the running one, checks it and
// runs it once. Nothing of the running one is touched. A program that lies
// there already is not fetched again. Before anything is written, there has to
// be room for all of the change.
func (r *Update) fetch(exe string) error {
	if err := r.follows(); err != nil {
		return err
	}
	next, whole := nextTo(exe), false
	if r.List != nil {
		b, err := os.ReadFile(next)
		whole = err == nil && r.check(runtime.GOOS, runtime.GOARCH, b) == nil
	}
	need := r.toCome(exe)
	if !whole { // it may be a little larger than the running one
		need[filepath.Dir(exe)] += max(0, size(exe)/10*11-size(next))
	}
	if err := selfupdate.Room(need); err != nil || whole {
		return err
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
	leave := int64(0)
	for _, n := range r.toCome(exe) {
		leave += n
	}
	return ReadyBy(context.Background(), nextTo(exe), leave)
}

// ReadyBy has a program that waits to take over get its own cores ready: it
// knows best which ones belong to it (MakeReady). It opens no database. When it
// runs out of time or of room, it starts with those that are here. leave is how
// many bytes the rest of the change still needs on the disk.
func ReadyBy(ctx context.Context, program string, leave int64) (left map[string]string, err error) {
	ctx, cancel := context.WithTimeout(ctx, time.Hour)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, "--home", Home, "core", "prepare", strconv.FormatInt(leave, 10))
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

// Drop throws away what was fetched for a change that failed (why). Where the
// disk is full, its cores go too: others need that room now.
func (r *Update) Drop(why error) {
	if exe, err := selfupdate.Exe(); err == nil {
		os.Remove(nextTo(exe))
	}
	if errors.Is(why, selfupdate.ErrFull) && Home != "" {
		os.RemoveAll(filepath.Join(Home, "bin", "next"))
	}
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
	if _, err = r.prepare(exe); err == nil {
		err = r.swap(exe)
	}
	if err = selfupdate.Full(err); err != nil {
		r.Drop(err)
		return "", err
	}
	return r.Version, nil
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
