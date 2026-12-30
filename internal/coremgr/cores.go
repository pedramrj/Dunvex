package coremgr

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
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
	"github.com/pedramrj/dunvex/internal/show"
	"github.com/pedramrj/dunvex/scripts"
)

//go:embed cores.go
var coresSource string // for the installer's screen

// core is a program that Dunvex runs. Each belongs to the release: its version
// and, where it comes from its maker, the SHA-256 of its files are in
// scripts/cores.lock, which is built into the program. A server gets exactly
// the ones that were tested with the Dunvex it runs, never "the newest".
type core struct {
	name string // its file in the bin folder
	key  string // its name in the list
	repo string // its maker's releases ("": built with Dunvex, in the same release)
	// file is the name of its file for a system ("": there is none)
	file func(tag, version, goos, goarch string) string
	// inside is what is taken out of an archive, and what it is called in the
	// bin folder (nil: the file is the program itself)
	inside map[string]string
}

// upstreamSingBox is sing-box's own build, for development on another system.
const upstreamSingBox = "SagerNet/sing-box"

func linuxOnly(name func(tag, version, goarch string) string) func(tag, version, goos, goarch string) string {
	return func(tag, version, goos, goarch string) string {
		if goos != "linux" {
			return ""
		}
		return name(tag, version, goarch)
	}
}

var cores = []*core{
	{name: "xray", key: "XRAY", repo: "XTLS/Xray-core", inside: map[string]string{"xray": "xray", "geoip.dat": "geoip.dat", "geosite.dat": "geosite.dat"},
		file: func(_, _, goos, goarch string) string {
			return map[string]string{
				"linux/amd64": "Xray-linux-64.zip", "linux/arm64": "Xray-linux-arm64-v8a.zip", "linux/arm": "Xray-linux-arm32-v7a.zip",
				"windows/amd64": "Xray-windows-64.zip", "windows/arm64": "Xray-windows-arm64-v8a.zip",
				"darwin/arm64": "Xray-macos-arm64-v8a.zip", "darwin/amd64": "Xray-macos-64.zip",
			}[goos+"/"+goarch]
		}},
	// Dunvex's build of sing-box is upstream's source with per-user statistics
	{name: "sing-box", key: "SINGBOX", inside: map[string]string{"sing-box": "sing-box"},
		file: linuxOnly(func(_, _, goarch string) string { return "sing-box-linux-" + goarch + ".tar.gz" })},
	// the MTProto proxy for Telegram, by 9seconds (MIT)
	{name: "mtg", key: "MTG", repo: "9seconds/mtg", inside: map[string]string{"mtg": "mtg"},
		file: func(_, version, goos, goarch string) string {
			if goarch == "arm" {
				goarch = "armv7"
			}
			if goos == "windows" {
				return "mtg-" + version + "-windows-" + goarch + ".zip"
			}
			return "mtg-" + version + "-" + goos + "-" + goarch + ".tar.gz"
		}},
	// the AmneziaWG server, by Amnezia (MIT). It says an old version of itself, so the real one lies next to it.
	{name: "amneziawg-go", key: "AWG", inside: map[string]string{"amneziawg-go": "amneziawg-go", "amneziawg-go.version": "amneziawg-go.version"},
		file: linuxOnly(func(_, _, goarch string) string { return "amneziawg-go-linux-" + goarch + ".tar.gz" })},
	// the Mieru server, by enfein (GPL-3.0)
	{name: "mita", key: "MIERU", repo: "enfein/mieru", inside: map[string]string{"mita": "mita"},
		file: linuxOnly(func(_, version, goarch string) string { return "mita_" + version + "_linux_" + goarch + ".tar.gz" })},
	// the TrustTunnel endpoint, by AdGuard (Apache-2.0)
	{name: "trusttunnel", key: "TRUSTTUNNEL", repo: "TrustTunnel/TrustTunnel", inside: map[string]string{"trusttunnel_endpoint": "trusttunnel"},
		file: linuxOnly(func(tag, _, goarch string) string {
			return "trusttunnel-" + tag + "-linux-" + strings.NewReplacer("amd64", "x86_64", "arm64", "aarch64").Replace(goarch) + ".tar.gz"
		})},
	// the open-source WARP client that runs Cloudflare's MASQUE tunnel as a local SOCKS proxy, by Diniboy1123 (MIT)
	{name: "usque", key: "USQUE", repo: "Diniboy1123/usque", inside: map[string]string{"usque": "usque"},
		file: linuxOnly(func(_, version, goarch string) string { return "usque_" + version + "_linux_" + goarch + ".zip" })},
	// Cloudflare Tunnel, which the tunnel entry network runs, by Cloudflare (Apache-2.0)
	{name: "cloudflared", key: "CLOUDFLARED", repo: "cloudflare/cloudflared",
		file: linuxOnly(func(_, _, goarch string) string { return "cloudflared-linux-" + goarch })},
	// the Slipstream server, by EndPositive (Apache-2.0). Its builds need glibc and OpenSSL 3 (Ubuntu 22.04+, Debian 12+).
	{name: "slipstream-server", key: "SLIPSTREAM", repo: "EndPositive/slipstream",
		file: linuxOnly(func(tag, _, goarch string) string {
			return "slipstream-server-" + tag + "-linux-" + strings.Replace(goarch, "amd64", "x86_64", 1)
		})},
	// the VayDNS server (net2share, CC0), a dnstt fork with a lighter wire format and a choice of DNS record type
	{name: "vaydns-server", key: "VAYDNS", repo: "net2share/vaydns",
		file: linuxOnly(func(_, _, goarch string) string { return "vaydns-server-linux-" + goarch })},
}

// lock is scripts/cores.lock: lines of NAME=value, which the release build reads too.
var lock = func() map[string]string {
	m := map[string]string{}
	for _, line := range strings.Split(scripts.Cores, "\n") {
		if name, value, ok := strings.Cut(strings.TrimSpace(line), "="); ok && !strings.HasPrefix(name, "#") {
			m[name] = value
		}
	}
	return m
}()

// CoreVersion is the version of a core that belongs to this release ("": there
// is no such core).
func CoreVersion(name string) string {
	for _, c := range cores {
		if c.name == name {
			return strings.TrimPrefix(lock[c.key+"_TAG"], "v")
		}
	}
	return ""
}

// Older says whether a core of that version comes before the one that belongs
// to the release that runs here. A development build takes what it finds.
func Older(name, version string) bool {
	want := CoreVersion(name)
	return release.IsRelease(Running) && version != "" && want != "" && compareCores(version, want) < 0
}

// pin is the one file that belongs to this release, for a core and a system.
type pin struct {
	*core
	Version        string // without the v
	tag, file, sum string
}

func pinned(name, goos, goarch string) (pin, error) {
	i := slices.IndexFunc(cores, func(c *core) bool { return c.name == name })
	if i < 0 {
		return pin{}, fmt.Errorf("Dunvex runs no core named %s", name)
	}
	c := cores[i]
	if name == "sing-box" && goos != "linux" { // for development: upstream's own build
		up := *c
		up.repo = upstreamSingBox
		up.file = func(_, version, goos, goarch string) string {
			return "sing-box-" + version + "-" + goos + "-" + goarch + map[string]string{"windows": ".zip"}[goos] + map[string]string{"darwin": ".tar.gz"}[goos]
		}
		c = &up
	}
	p := pin{core: c, tag: lock[c.key+"_TAG"], sum: lock[c.key+"_SHA256_"+strings.ToUpper(goarch)]}
	p.Version = strings.TrimPrefix(p.tag, "v")
	p.file = c.file(p.tag, p.Version, goos, goarch)
	if goos != "linux" {
		p.sum = ""
	}
	if p.file == "" || p.tag == "" {
		return pin{}, fmt.Errorf("there is no %s for %s/%s", name, goos, goarch)
	}
	return p, nil
}

// own says whether the core is built with Dunvex: its file is on the signed
// list of the same release then.
func (p pin) own() bool { return p.repo == "" }

// is says whether a file is the one that belongs to this release, by its sum.
// The lock has the sum of the download, so that only tells for a core that is
// downloaded as the bare program.
func (p pin) is(path string) bool { return p.sum != "" && p.inside == nil && Sum(path) == p.sum }

func (p pin) url() string {
	if p.own() {
		return "https://github.com/" + Repo + "/releases/download/" + Running + "/" + p.file
	}
	return "https://github.com/" + p.repo + "/releases/download/" + p.tag + "/" + p.file
}

func (p pin) download() ([]byte, error) {
	switch {
	case p.own():
		u, err := ours()
		if err != nil {
			return nil, err
		}
		return u.file(p.file)
	case p.sum != "":
		return download(asset{Name: p.file, URL: p.url(), Digest: "sha256:" + p.sum})
	}
	// no release is made for this system: the same version, with what GitHub says about it
	r, err := about(known(), p.repo, "tags/"+p.tag)
	if err != nil {
		return nil, err
	}
	a, ok := r.asset(p.file)
	if !ok {
		return nil, fmt.Errorf("%s is not in %s %s", p.file, p.repo, p.tag)
	}
	return verified(r, a)
}

// ours is the release that runs here. A development build takes the newest.
func ours() (*Update, error) {
	if release.IsRelease(Running) {
		return Tagged(Running)
	}
	return Newest()
}

// fetchCore puts this release's version of a core into dir.
func fetchCore(name, goos, goarch, dir string) (string, error) {
	show.Source("cores.go", coresSource, "fetchCore")
	p, err := pinned(name, goos, goarch)
	if err != nil {
		return "", err
	}
	data, err := p.download()
	if err != nil {
		return "", err
	}
	names := map[string]string{}
	for from, to := range p.inside {
		names[from], names[from+".exe"] = onDisk(to), onDisk(to)
	}
	switch {
	case p.inside == nil:
		os.MkdirAll(dir, 0o755)
		err = writeAtomic(filepath.Join(dir, onDisk(p.name)), data, 0o755)
	case strings.HasSuffix(p.file, ".zip"):
		err = extractZip(data, dir, names)
	default:
		err = extractTarGz(data, dir, names)
	}
	return p.Version, err
}

// onDisk is what a file of a core is called here.
func onDisk(name string) string {
	if strings.Contains(name, ".") {
		return name // data, no program
	}
	return exe(name)
}

// files are the names of all files a core has in the bin folder.
func (c *core) files() []string {
	if c.inside == nil {
		return []string{onDisk(c.name)}
	}
	var out []string
	for _, to := range c.inside {
		out = append(out, onDisk(to))
	}
	slices.Sort(out)
	return out
}

// Says is the version that the core in a folder names itself, and the build
// tags of a sing-box ("": it is not there, or it does not run here). run is the
// folder with the configs of the server.
func Says(name, bin, run string) (version string, tags []string) {
	return saysOn(name, runtime.GOOS, runtime.GOARCH, bin, run)
}

func saysOn(name, goos, goarch, bin, run string) (version string, tags []string) {
	path := filepath.Join(bin, onDisk(name))
	p, _ := pinned(name, goos, goarch)
	args := []string{"version"}
	switch name {
	case "vaydns-server": // it names none: it is known by its file
		if p.is(path) {
			return p.Version, nil
		}
		return "", nil
	case "amneziawg-go": // it says an old number: the real one lies next to it
		if b, err := os.ReadFile(path + ".version"); err == nil {
			return strings.TrimSpace(string(b)), nil
		}
		args = []string{"--version"}
	case "mtg", "trusttunnel", "slipstream-server":
		args = []string{"--version"}
	case "usque":
		args = []string{"-c", filepath.Join(run, "usque.json"), "version"}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, args...).CombinedOutput()
	if err != nil {
		return "", nil
	}
	if p.is(path) { // whatever it calls itself: Slipstream 0.1.1 says 0.1
		return p.Version, nil
	}
	lines := strings.Split(strings.ReplaceAll(string(out), "\r", ""), "\n")
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if t, ok := strings.CutPrefix(l, "Tags:"); ok {
			for _, t := range strings.Split(strings.TrimSpace(t), ",") {
				tags = append(tags, strings.TrimSpace(t))
			}
		}
		if v, ok := strings.CutPrefix(l, "usque version: "); ok && name == "usque" {
			lines[0] = "usque version " + strings.TrimPrefix(v, "v")
		}
	}
	f := strings.Fields(lines[0])
	switch {
	case len(f) == 0:
	case name == "mtg":
		version = f[0] // "2.3.0 (go1.x, …)"
	case name == "xray" && len(f) >= 2, name == "amneziawg-go" && len(f) >= 2:
		version = f[1]
	case name == "trusttunnel", name == "mita", len(f) < 3: // "1.3.1", a log line that ends in "3.39.0"
		version = f[len(f)-1]
	default:
		version = f[2]
	}
	return version, tags
}

// inUse is the version of a core that a server has ("": it does not run that
// one, "unknown": it cannot be told, which counts as older than any other).
func inUse(name, bin, run string) string {
	if _, err := os.Stat(filepath.Join(bin, onDisk(name))); err != nil {
		return ""
	}
	v, tags := Says(name, bin, run)
	// upstream's sing-box counts no user's traffic: it gives way to Dunvex's build, however new it is
	if v == "" || name == "sing-box" && runtime.GOOS == "linux" && !slices.Contains(tags, "with_v2ray_api") {
		return "unknown"
	}
	return v
}

var numbered = regexp.MustCompile(`^v?(\d+(?:\.\d+)*)(.*)$`)

// compareCores compares two versions of a core (-1, 0, 1). One that cannot be
// read is older than any other.
func compareCores(a, b string) int {
	parse := func(v string) (nums []int, rest string) {
		m := numbered.FindStringSubmatch(v)
		if m == nil {
			return nil, ""
		}
		for _, n := range strings.Split(m[1], ".") {
			i, _ := strconv.Atoi(n)
			nums = append(nums, i)
		}
		return nums, m[2]
	}
	na, ra := parse(a)
	nb, rb := parse(b)
	switch c := slices.Compare(na, nb); {
	case c != 0:
		return c
	case ra != "" && rb == "": // 1.15.0-rc.1 comes before 1.15.0
		return -1
	case ra == "" && rb != "":
		return 1
	}
	return strings.Compare(ra, rb)
}

// ---------------------------------------------------------------- the change

// Beside the cores in use there are up to four shelves in the bin folder:
//
//	next      fetched and tried, waiting for the Dunvex they belong to
//	reserve   this release's version of a core that is newer here
//	previous  what was in use before, for going back
//	refused   no files: the cores of this release that did not run here
type shelf struct {
	Dunvex string           `json:"dunvex"` // the version that its cores belong to
	Cores  map[string]*laid `json:"cores"`
}

type laid struct {
	Version string            `json:"version"`
	Reserve bool              `json:"reserve,omitempty"`
	Files   map[string]string `json:"files,omitempty"` // name → SHA-256 ("": there was no such file)
	Why     string            `json:"why,omitempty"`   // it was refused
}

const manifest = "cores.json"

// openShelf reads a shelf. One of another version is empty.
func openShelf(dir, version string) shelf {
	var s shelf
	if b, err := os.ReadFile(filepath.Join(dir, manifest)); err == nil {
		json.Unmarshal(b, &s)
	}
	if s.Dunvex != version || s.Cores == nil {
		return shelf{Dunvex: version, Cores: map[string]*laid{}}
	}
	return s
}

func (s shelf) save(dir string) error {
	if len(s.Cores) == 0 {
		return os.RemoveAll(dir)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(s, "", " ")
	return writeAtomic(filepath.Join(dir, manifest), b, 0o600)
}

// Sum is the SHA-256 of a file ("": it is not there).
func Sum(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// whole says whether every file of a core is what it was when it was laid
// down, in one of the folders given.
func (l *laid) whole(dirs ...string) bool {
	for f, sum := range l.Files {
		if !slices.ContainsFunc(dirs, func(d string) bool { return Sum(filepath.Join(d, f)) == sum }) {
			return false
		}
	}
	return len(l.Files) > 0
}

// Install puts this release's version of a core into the bin folder. One that
// is there already is kept and can come back (PutCoresBack), and one that is
// newer stays (see MakeReady).
func Install(name, bin string) (string, error) {
	if has := inUse(name, bin, ""); has != "" && compareCores(has, CoreVersion(name)) >= 0 {
		return has, nil
	}
	i := slices.IndexFunc(cores, func(c *core) bool { return c.name == name })
	if i < 0 {
		return "", fmt.Errorf("Dunvex runs no core named %s", name)
	}
	tmp := filepath.Join(bin, "fetched")
	defer os.RemoveAll(tmp)
	v, err := fetchCore(name, runtime.GOOS, runtime.GOARCH, tmp)
	if err != nil {
		return "", err
	}
	return v, take(bin, Running, name, tmp, cores[i].lay(tmp, v, false))
}

func InstallXray(bin string) (string, error)        { return Install("xray", bin) }
func InstallSingBox(bin string) (string, error)     { return Install("sing-box", bin) }
func InstallMTG(bin string) (string, error)         { return Install("mtg", bin) }
func InstallAWG(bin string) (string, error)         { return Install("amneziawg-go", bin) }
func InstallMita(bin string) (string, error)        { return Install("mita", bin) }
func InstallTrustTunnel(bin string) (string, error) { return Install("trusttunnel", bin) }
func InstallUsque(bin string) (string, error)       { return Install("usque", bin) }
func InstallCloudflared(bin string) (string, error) { return Install("cloudflared", bin) }
func InstallSlipstream(bin string) (string, error)  { return Install("slipstream-server", bin) }
func InstallVaydns(bin string) (string, error)      { return Install("vaydns-server", bin) }

// readyWithin is how long MakeReady goes on fetching: the program that waits for
// it gives it an hour (ReadyBy).
var readyWithin = 40 * time.Minute

// MakeReady fetches the cores of this release that a server lacks and tries
// each with the server's own config (test, for the core that lies in dir),
// while the ones in use go on. TakeCores puts them in place. A core that the
// server does not run is not fetched: it comes when it is needed. What is left
// behind goes on as it is.
//
// A core that is newer than this release's one stays: nobody is moved down
// without need. The release's one is laid aside for that need (TakeReserve).
func MakeReady(bin, run string, test func(name, dir string) error) (left map[string]error, err error) {
	return makeReady(bin, runtime.GOOS, runtime.GOARCH, func(name string) string { return inUse(name, bin, run) }, test)
}

// Leave is how many bytes the cores have to leave free, for what the change
// writes after them (set by main).
var Leave int64

func makeReady(bin, goos, goarch string, says func(name string) string, test func(name, dir string) error) (map[string]error, error) {
	next, reserve := filepath.Join(bin, "next"), filepath.Join(bin, "reserve")
	ready, aside, refused := openShelf(next, Running), openShelf(reserve, Running), openShelf(filepath.Join(bin, "refused"), Running)
	if len(ready.Cores) == 0 {
		os.RemoveAll(next) // another version's
	}
	left := map[string]error{}
	start := time.Now()
	for _, c := range cores {
		has := says(c.name)
		older := compareCores(has, CoreVersion(c.name))
		if has == "" || older == 0 {
			delete(ready.Cores, c.name)
			continue
		}
		if l := ready.Cores[c.name]; l != nil && l.whole(next) {
			l.Reserve = older > 0
			continue
		}
		if l := aside.Cores[c.name]; older > 0 && l != nil && l.whole(reserve) {
			continue
		}
		if l := refused.Cores[c.name]; l != nil {
			left[c.name] = fmt.Errorf("%s did not run on this server: %s", l.Version, l.Why)
			continue
		}
		delete(ready.Cores, c.name)
		if time.Since(start) >= readyWithin {
			left[c.name] = errors.New("there was no time left to fetch it")
			continue
		}
		if err := selfupdate.Room(map[string]int64{bin: c.takes(bin) + Leave}); err != nil {
			left[c.name] = err
			continue
		}
		v, err := fetchCore(c.name, goos, goarch, next)
		if err == nil {
			err = test(c.name, next)
		}
		if err != nil {
			left[c.name] = err
			for _, f := range c.files() {
				os.Remove(filepath.Join(next, f))
			}
			continue
		}
		ready.Cores[c.name] = c.lay(next, v, older > 0)
		if err := ready.save(next); err != nil {
			return left, err
		}
	}
	return left, ready.save(next)
}

// takes is how much room a new version of a core may need, going by the one
// that is in a folder.
func (c *core) takes(dir string) (n int64) {
	for _, f := range c.files() {
		n += size(filepath.Join(dir, f))
	}
	return max(n/2*3, 32<<20)
}

// lay notes what a folder holds of a core.
func (c *core) lay(dir, version string, reserve bool) *laid {
	l := &laid{Version: version, Reserve: reserve, Files: map[string]string{}}
	for _, f := range c.files() {
		if sum := Sum(filepath.Join(dir, f)); sum != "" {
			l.Files[f] = sum
		}
	}
	return l
}

// Waiting are the cores that lie ready for the version that runs.
func Waiting(bin string) []string {
	var out []string
	for name, l := range openShelf(filepath.Join(bin, "next"), Running).Cores {
		if !l.Reserve {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// TakeCores puts what MakeReady laid down for this version into use, and keeps
// what was there. A Dunvex does it when it starts, before its cores do.
func TakeCores(bin, version string) (took []string) {
	next, reserve := filepath.Join(bin, "next"), filepath.Join(bin, "reserve")
	ready := openShelf(next, version)
	if len(ready.Cores) == 0 {
		return nil
	}
	aside := openShelf(reserve, version)
	if len(aside.Cores) == 0 {
		os.RemoveAll(reserve)
	}
	for _, name := range slices.Sorted(maps.Keys(ready.Cores)) {
		l := ready.Cores[name]
		if l.Reserve {
			if l.whole(next) && os.MkdirAll(reserve, 0o755) == nil {
				for f := range l.Files {
					move(filepath.Join(next, f), filepath.Join(reserve, f))
				}
				aside.Cores[name] = l
			}
			continue
		}
		// one that was cut short in the middle goes on where it was
		if l.whole(next, bin) && take(bin, version, name, next, l) == nil {
			took = append(took, name+" "+l.Version)
		}
	}
	aside.save(reserve)
	os.RemoveAll(next)
	return took
}

// TakeReserve puts this release's version of a core in the place of a newer
// one, which this release does not get along with here.
func TakeReserve(bin, version, name string) bool {
	reserve := filepath.Join(bin, "reserve")
	aside := openShelf(reserve, version)
	l := aside.Cores[name]
	if l == nil || !l.whole(reserve, bin) || take(bin, version, name, reserve, l) != nil {
		return false
	}
	delete(aside.Cores, name)
	aside.save(reserve)
	return true
}

// Refuse notes that this release's version of a core did not run here.
// MakeReady leaves it alone then: every try would cut people off. The next
// release brings another try, and Install does.
func Refuse(bin, version, name string, why error) {
	dir := filepath.Join(bin, "refused")
	s := openShelf(dir, version)
	s.Cores[name] = &laid{Version: CoreVersion(name), Why: why.Error()}
	s.save(dir)
}

// take moves the files of a core from a shelf into use. What was in use when
// this version came is kept, and only that.
func take(bin, version, name, from string, l *laid) error {
	previous := filepath.Join(bin, "previous")
	old := openShelf(previous, version)
	if len(old.Cores) == 0 {
		os.RemoveAll(previous) // that of the version before
	}
	if old.Cores[name] == nil {
		if err := os.MkdirAll(previous, 0o755); err != nil {
			return err
		}
		was := &laid{Files: map[string]string{}}
		for f := range l.Files {
			sum := Sum(filepath.Join(bin, f))
			if sum != "" {
				if err := keep(filepath.Join(bin, f), filepath.Join(previous, f)); err != nil {
					return err
				}
			}
			was.Files[f] = sum
		}
		old.Cores[name] = was
		if err := old.save(previous); err != nil {
			return err
		}
	}
	for f, sum := range l.Files {
		if err := move(filepath.Join(from, f), filepath.Join(bin, f)); err != nil && Sum(filepath.Join(bin, f)) != sum {
			return err
		}
	}
	return nil
}

// move puts a file in the place of another. A program that runs goes on with
// its old file. Windows does not allow that, but it lets the old file go aside.
func move(from, to string) error {
	err := os.Rename(from, to)
	if err == nil || runtime.GOOS != "windows" || os.IsNotExist(err) {
		return err
	}
	aside := to + ".old-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	gone := os.Rename(to, aside)
	for i := 0; i < 30; i++ { // and it holds on to a program for a moment after it ran
		if err = os.Rename(from, to); err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err != nil && gone == nil {
		os.Rename(aside, to)
	}
	old, _ := filepath.Glob(to + ".old-*")
	for _, f := range old {
		os.Remove(f) // one that still runs is taken away the next time
	}
	return err
}

// keep gives a file a second name. It costs no room, and a program that runs
// goes on. Where that is not possible it is copied.
func keep(path, as string) error {
	os.Remove(as)
	if os.Link(path, as) == nil {
		return nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return writeAtomic(as, b, 0o755)
}

// PutCoresBack puts the cores that a version replaced into use again: all of
// them, when the version itself goes back, or only the ones named.
func PutCoresBack(bin, version string, names ...string) (back []string) {
	previous := filepath.Join(bin, "previous")
	old := openShelf(previous, version)
	for _, name := range slices.Sorted(maps.Keys(old.Cores)) {
		if len(names) > 0 && !slices.Contains(names, name) {
			continue
		}
		ok := true
		for f, sum := range old.Cores[name].Files {
			to := filepath.Join(bin, f)
			if sum == "" {
				os.Remove(to)
			} else if move(filepath.Join(previous, f), to) != nil && Sum(to) != sum {
				ok = false
			}
		}
		if ok {
			back = append(back, name)
		}
		delete(old.Cores, name)
	}
	if len(names) == 0 {
		for _, dir := range []string{"next", "reserve"} {
			if s := openShelf(filepath.Join(bin, dir), version); len(s.Cores) > 0 {
				os.RemoveAll(filepath.Join(bin, dir))
			}
		}
	}
	if len(back) > 0 {
		old.save(previous)
	}
	return back
}
