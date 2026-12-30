package coremgr

import (
	"archive/zip"
	"bytes"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/ghtest"
	"github.com/pedramrj/dunvex/internal/selfupdate"
	"github.com/pedramrj/dunvex/scripts"
)

// Every core that Dunvex runs has its place in scripts/cores.lock: its version
// and, for each system a release is made for, the file and its SHA-256.
func TestEveryCoreIsPinned(t *testing.T) {
	want := map[string][2]string{
		"xray":              {"XTLS/Xray-core/releases/download/v26.11.9/Xray-linux-64.zip", "XTLS/Xray-core/releases/download/v26.11.9/Xray-linux-arm64-v8a.zip"},
		"sing-box":          {"pedramrj/Dunvex/releases/download/v1.48.0/sing-box-linux-amd64.tar.gz", "pedramrj/Dunvex/releases/download/v1.48.0/sing-box-linux-arm64.tar.gz"},
		"mtg":               {"9seconds/mtg/releases/download/v2.3.0/mtg-2.3.0-linux-amd64.tar.gz", "9seconds/mtg/releases/download/v2.3.0/mtg-2.3.0-linux-arm64.tar.gz"},
		"amneziawg-go":      {"pedramrj/Dunvex/releases/download/v1.48.0/amneziawg-go-linux-amd64.tar.gz", "pedramrj/Dunvex/releases/download/v1.48.0/amneziawg-go-linux-arm64.tar.gz"},
		"mita":              {"enfein/mieru/releases/download/v3.39.0/mita_3.39.0_linux_amd64.tar.gz", "enfein/mieru/releases/download/v3.39.0/mita_3.39.0_linux_arm64.tar.gz"},
		"trusttunnel":       {"TrustTunnel/TrustTunnel/releases/download/v1.3.1/trusttunnel-v1.3.1-linux-x86_64.tar.gz", "TrustTunnel/TrustTunnel/releases/download/v1.3.1/trusttunnel-v1.3.1-linux-aarch64.tar.gz"},
		"usque":             {"Diniboy1123/usque/releases/download/v4.2.1/usque_4.2.1_linux_amd64.zip", "Diniboy1123/usque/releases/download/v4.2.1/usque_4.2.1_linux_arm64.zip"},
		"cloudflared":       {"cloudflare/cloudflared/releases/download/2026.11.2/cloudflared-linux-amd64", "cloudflare/cloudflared/releases/download/2026.11.2/cloudflared-linux-arm64"},
		"slipstream-server": {"EndPositive/slipstream/releases/download/v0.1.1/slipstream-server-v0.1.1-linux-x86_64", "EndPositive/slipstream/releases/download/v0.1.1/slipstream-server-v0.1.1-linux-arm64"},
		"vaydns-server":     {"net2share/vaydns/releases/download/v0.2.8/vaydns-server-linux-amd64", "net2share/vaydns/releases/download/v0.2.8/vaydns-server-linux-arm64"},
	}
	was := Running
	Running = "v1.48.0"
	defer func() { Running = was }()
	if len(want) != len(cores) {
		t.Errorf("%d cores, the test knows %d", len(cores), len(want))
	}
	for name, files := range want {
		for i, arch := range []string{"amd64", "arm64"} {
			p, err := pinned(name, "linux", arch)
			if err != nil {
				t.Error(err)
				continue
			}
			if got := strings.TrimPrefix(p.url(), "https://github.com/"); got != files[i] {
				t.Errorf("%s for %s is at %s, want %s", name, arch, got, files[i])
			}
			if p.own() == (p.sum != "") || !p.own() && !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(p.sum) {
				t.Errorf("%s for %s has the sum %q", name, arch, p.sum)
			}
			if !regexp.MustCompile(`^\d+(\.\d+)+$`).MatchString(p.Version) {
				t.Errorf("%s has the version %q", name, p.Version)
			}
		}
	}
	// the lock is also read by a shell (scripts/build-release.sh)
	for i, line := range strings.Split(scripts.Cores, "\n") {
		if line != "" && !strings.HasPrefix(line, "#") && !regexp.MustCompile(`^[A-Z0-9_]+=[A-Za-z0-9._-]+$`).MatchString(line) {
			t.Errorf("line %d of cores.lock is not NAME=value: %q", i+1, line)
		}
	}
}

func zipped(files map[string]string) []byte {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, n := range slices.Sorted(maps.Keys(files)) {
		f, _ := w.Create(n)
		f.Write([]byte(files[n]))
	}
	w.Close()
	return b.Bytes()
}

// lockWith changes some lines of the lock for a test.
func lockWith(t *testing.T, lines map[string]string) {
	t.Helper()
	was := lock
	lock = maps.Clone(lock)
	maps.Copy(lock, lines)
	t.Cleanup(func() { lock = was })
}

const xrayURL = "https://github.com/XTLS/Xray-core/releases/download/v26.11.9/Xray-linux-64.zip"

// A core comes from the address and with the sum that the release names, and
// nobody is asked for what is newest.
func TestCoreIsTheOneOfTheRelease(t *testing.T) {
	hub, _ := github(t, "v1.48.0")
	bin := folder(t)
	good := zipped(map[string]string{"xray": "xray of the release", "geoip.dat": "ip", "geosite.dat": "site", "README.md": "text"})
	lockWith(t, map[string]string{"XRAY_SHA256_AMD64": ghtest.Sum(good)})

	hub.Serve(xrayURL, zipped(map[string]string{"xray": "another one"}))
	if _, err := fetchCore("xray", "linux", "amd64", bin); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Errorf("a changed file: %v", err)
	}
	if left, _ := os.ReadDir(bin); len(left) > 0 {
		t.Errorf("a refused core left %v", left)
	}
	hub.Serve(xrayURL, good)
	hub.Asked()
	v, err := fetchCore("xray", "linux", "amd64", bin)
	if err != nil || v != "26.11.9" {
		t.Fatalf("%q %v", v, err)
	}
	for name, want := range map[string]string{exe("xray"): "xray of the release", "geoip.dat": "ip", "geosite.dat": "site"} {
		if got := read(t, filepath.Join(bin, name)); got != want {
			t.Errorf("%s holds %q", name, got)
		}
	}
	if asked := hub.Asked(); len(asked) != 1 || asked[0] != xrayURL {
		t.Errorf("asked for %v", asked)
	}
	if _, err := fetchCore("xray", "linux", "riscv64", bin); err == nil {
		t.Error("a system that no release is made for got a core")
	}
	if _, err := fetchCore("nothing", "linux", "amd64", bin); err == nil {
		t.Error("an unknown core was found")
	}
}

// sing-box and amneziawg-go are built with the release and are on its signed
// list: they come from the release that runs here, not from the newest one.
func TestOwnCoresComeFromTheRunningRelease(t *testing.T) {
	hub, _ := github(t, "v1.48.0")
	bin := folder(t)
	awg := ghtest.Archive("amneziawg-go", []byte("awg"))
	files := func(text string) map[string][]byte {
		return map[string][]byte{"sing-box-linux-amd64.tar.gz": ghtest.Archive("sing-box", []byte(text)), "amneziawg-go-linux-amd64.tar.gz": awg}
	}
	hub.Publish("v1.48.0", []byte("x"), []string{"linux/amd64"}, files("sing-box of 1.48"))
	hub.Sign("v1.48.0")
	hub.Publish("v1.49.0", []byte("x"), []string{"linux/amd64"}, files("sing-box of 1.49"))
	hub.Sign("v1.49.0")
	if _, err := fetchCore("sing-box", "linux", "amd64", bin); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(bin, exe("sing-box"))); got != "sing-box of 1.48" {
		t.Errorf("installed %q", got)
	}
	hub.Replace("v1.48.0", "sing-box-linux-amd64.tar.gz", ghtest.Archive("sing-box", []byte("forged")))
	if _, err := fetchCore("sing-box", "linux", "amd64", bin); err == nil || !strings.Contains(err.Error(), "signed") {
		t.Errorf("a forged sing-box: %v", err)
	}
	if got := read(t, filepath.Join(bin, exe("sing-box"))); got != "sing-box of 1.48" {
		t.Errorf("a refused sing-box took the place: %q", got)
	}
}

func TestCompareCores(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{{"26.11.9", "26.12.22", -1}, {"26.11.9", "26.9.30", 1}, {"2026.11.2", "2026.11.2", 0}, {"v3.1.20261116", "3.1.20261116", 0}, {"1.14.4", "1.14.12", -1}, {"", "1.0.0", -1}, {"unknown", "1.0.0", -1}, {"1.15.0-rc.1", "1.14.4", 1}, {"5.0.0", "4.2.1", 1}} {
		if got := compareCores(c.a, c.b); got != c.want {
			t.Errorf("%s and %s: %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

// inUseOn is a bin folder with cores in use. It returns what a server says of them.
func inUseOn(t *testing.T, have map[string]string) (bin string, says func(string) string) {
	t.Helper()
	bin = filepath.Join(folder(t), "bin")
	os.MkdirAll(bin, 0o755)
	for name, v := range have {
		if err := os.WriteFile(filepath.Join(bin, exe(name)), []byte(name+" "+v), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return bin, func(name string) string { return have[name] }
}

// published has the hub serve every core of the lock, with sums that fit.
func coresOn(t *testing.T, hub *ghtest.Hub) {
	t.Helper()
	lines := map[string]string{}
	for _, c := range cores {
		p, err := pinned(c.name, "linux", "amd64")
		if err != nil {
			t.Fatal(err)
		}
		if p.own() {
			continue
		}
		inside := map[string]string{}
		for from, to := range c.inside {
			inside[from] = to + " " + p.Version
		}
		var data []byte
		switch {
		case strings.HasSuffix(p.file, ".zip"):
			data = zipped(inside)
		case strings.HasSuffix(p.file, ".tar.gz"):
			for from, text := range inside {
				data = ghtest.Archive(from, []byte(text))
			}
		default:
			data = []byte(c.name + " " + p.Version)
		}
		hub.Serve(p.url(), data)
		lines[c.key+"_SHA256_AMD64"] = ghtest.Sum(data)
	}
	lockWith(t, lines)
}

// The cores of a new release are fetched before it takes over, and tried with
// the server's own config. Only what is behind is touched: a core that is
// newer than the release's stays, and the release's one is laid aside for the
// case that the newer one does not work with it.
func TestCoresAreMadeReady(t *testing.T) {
	hub, _ := github(t, "v1.48.0")
	coresOn(t, hub)
	bin, says := inUseOn(t, map[string]string{"xray": "26.9.30", "mtg": "2.3.0", "mita": "3.41.0", "trusttunnel": "1.3.0"})
	var tried []string
	refuse := errors.New("rejected the config")
	test := func(name, dir string) error {
		if got := read(t, filepath.Join(dir, exe(name))); !strings.HasPrefix(got, name+" ") {
			t.Errorf("%s was tried in %s, where %q lies", name, dir, got)
		}
		tried = append(tried, name)
		if name == "trusttunnel" {
			return refuse
		}
		return nil
	}
	left, err := makeReady(bin, "linux", "amd64", says, test)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 1 || !errors.Is(left["trusttunnel"], refuse) {
		t.Errorf("left behind: %v", left)
	}
	if slices.Sort(tried); !slices.Equal(tried, []string{"mita", "trusttunnel", "xray"}) {
		t.Errorf("tried %v", tried)
	}
	if l := openShelf(filepath.Join(bin, "next"), "v1.48.0").Cores; len(l) != 2 || !l["mita"].Reserve || l["xray"].Reserve {
		t.Errorf("laid down: %+v", l)
	}
	for _, name := range []string{"xray", "mtg", "mita", "trusttunnel"} {
		if got := read(t, filepath.Join(bin, exe(name))); got != name+" "+says(name) {
			t.Errorf("%s was changed while the server runs: %q", name, got)
		}
	}
	hub.Asked()
	if _, err := makeReady(bin, "linux", "amd64", says, func(string, string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if asked := hub.Asked(); len(asked) != 1 || !strings.Contains(asked[0], "trusttunnel") {
		t.Errorf("what lies ready was fetched again: %v", asked)
	}

	// the new version takes them when it starts
	if got := TakeCores(bin, "v1.47.0"); len(got) != 0 {
		t.Errorf("another version took %v", got)
	}
	took := TakeCores(bin, "v1.48.0")
	if slices.Sort(took); !slices.Equal(took, []string{"trusttunnel 1.3.1", "xray 26.11.9"}) {
		t.Errorf("took %v", took)
	}
	for name, want := range map[string]string{"xray": "xray 26.11.9", "geoip.dat": "geoip.dat 26.11.9", "mita": "mita 3.41.0", "mtg": "mtg 2.3.0"} {
		if got := read(t, filepath.Join(bin, onDisk(name))); got != want {
			t.Errorf("%s is %q, want %q", name, got, want)
		}
	}
	if got := TakeCores(bin, "v1.48.0"); len(got) != 0 {
		t.Errorf("taken twice: %v", got)
	}

	// the night after there is nothing left to do, and the reserve still lies there
	hub.Asked()
	now := func(name string) string {
		return map[string]string{"xray": "26.11.9", "mtg": "2.3.0", "mita": "3.41.0", "trusttunnel": "1.3.1"}[name]
	}
	if left, err := makeReady(bin, "linux", "amd64", now, test); err != nil || len(left) != 0 || len(hub.Asked()) != 0 || len(TakeCores(bin, "v1.48.0")) != 0 {
		t.Errorf("a server that has them all: %v %v", left, err)
	}

	// the newer mita does not work with this version: the laid-aside one takes over
	if !TakeReserve(bin, "v1.48.0", "mita") || read(t, filepath.Join(bin, exe("mita"))) != "mita 3.39.0" {
		t.Error("the reserve was not taken")
	}
	if TakeReserve(bin, "v1.48.0", "mita") || TakeReserve(bin, "v1.48.0", "mtg") {
		t.Error("a reserve that is not there was taken")
	}

	// the version goes back, and its cores with it
	PutCoresBack(bin, "v1.48.0")
	for _, name := range []string{"xray", "mita", "trusttunnel", "mtg"} {
		if got := read(t, filepath.Join(bin, exe(name))); got != name+" "+says(name) {
			t.Errorf("after going back %s is %q", name, got)
		}
	}
	if _, err := os.Stat(filepath.Join(bin, "geoip.dat")); err == nil {
		t.Error("a file that was not there before stayed")
	}
	PutCoresBack(bin, "v1.48.0") // nothing more to put back
	if got := read(t, filepath.Join(bin, exe("xray"))); got != "xray 26.9.30" {
		t.Errorf("going back twice: %q", got)
	}
}

// The cores are what an update can do without at first: they leave room for
// all that is still to come, and are fetched only where there is room for them.
func TestNoRoomForACore(t *testing.T) {
	hub, _ := github(t, "v1.48.0")
	coresOn(t, hub)
	bin, says := inUseOn(t, map[string]string{"xray": "26.9.30", "mtg": "2.2.0"})
	was := selfupdate.Disk
	t.Cleanup(func() { selfupdate.Disk, Leave = was, 0 })
	fine := func(string, string) error { return nil }
	free := int64(200 << 20)
	selfupdate.Disk = func(string) (string, int64, bool) { return "one", free, true }
	Leave = 90 << 20
	hub.Asked()
	left, err := makeReady(bin, "linux", "amd64", says, fine)
	if err != nil || !errors.Is(left["xray"], selfupdate.ErrFull) || !errors.Is(left["mtg"], selfupdate.ErrFull) || len(hub.Asked()) != 0 {
		t.Errorf("left behind: %v %v", left, err)
	}
	Leave = 0
	if left, err := makeReady(bin, "linux", "amd64", says, fine); err != nil || len(left) != 0 {
		t.Errorf("there is room for them: %v %v", left, err)
	}
}

// A core of this release that did not run on a server is not tried again by
// itself: that would cut its users off every night. The next release brings a
// new try, and so does the owner's hand.
func TestRefusedCoreIsLeftAlone(t *testing.T) {
	hub, _ := github(t, "v1.48.0")
	coresOn(t, hub)
	bin, says := inUseOn(t, map[string]string{"mtg": "2.2.0", "xray": "26.9.30"})
	fine := func(string, string) error { return nil }
	Refuse(bin, "v1.48.0", "mtg", errors.New("illegal instruction"))
	left, err := makeReady(bin, "linux", "amd64", says, fine)
	if err != nil || len(left) != 1 || left["mtg"] == nil || !strings.Contains(left["mtg"].Error(), "illegal instruction") {
		t.Errorf("left behind: %v %v", left, err)
	}
	if took := TakeCores(bin, "v1.48.0"); !slices.Equal(took, []string{"xray 26.11.9"}) {
		t.Errorf("took %v", took)
	}
	Running = "v1.49.0"
	if left, err := makeReady(bin, "linux", "amd64", says, fine); err != nil || len(left) != 0 {
		t.Errorf("the next release: %v %v", left, err)
	}
}

// Installing one core by hand follows the same rules: what is there and newer
// stays, what is older is kept for going back.
func TestInstall(t *testing.T) {
	hub, _ := github(t, "v1.48.0")
	bin := folder(t)
	old := string(program(t))
	if err := os.WriteFile(filepath.Join(bin, exe("mtg")), []byte(old), 0o755); err != nil {
		t.Fatal(err)
	}
	p, err := pinned("mtg", runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Skip(err)
	}
	pack := func(name, text string) []byte { return ghtest.Archive(name, []byte(text)) }
	if strings.HasSuffix(p.file, ".zip") {
		pack = func(name, text string) []byte { return zipped(map[string]string{name: text}) }
	}
	good := pack(exe("mtg"), "mtg of the release")
	hub.Serve(p.url(), good)
	if p.sum == "" { // no release is made for this system: GitHub says what the file is
		hub.Serve("https://api.github.com/repos/9seconds/mtg/releases/tags/v2.3.0",
			[]byte(`{"tag_name":"v2.3.0","assets":[{"name":"`+p.file+`","browser_download_url":"`+p.url()+`","digest":"sha256:`+ghtest.Sum(good)+`"}]}`))
	}
	lockWith(t, map[string]string{"MTG_SHA256_AMD64": ghtest.Sum(good), "MTG_SHA256_ARM64": ghtest.Sum(good)})

	for said, want := range map[string]string{"2.3.0 (go1.25)\n": "2.3.0", "2.4.1 (go1.25)\n": "2.4.1"} {
		t.Setenv("DUNVEX_TEST_SAYS", said)
		if v, err := InstallMTG(bin); err != nil || v != want || read(t, filepath.Join(bin, exe("mtg"))) != old {
			t.Errorf("with %q in use: %q %v", said, v, err)
		}
	}
	if asked := hub.Asked(); len(asked) != 0 {
		t.Errorf("fetched without need: %v", asked)
	}
	t.Setenv("DUNVEX_TEST_SAYS", "2.2.8 (go1.24)\n")
	hub.Down(true)
	if _, err := InstallMTG(bin); err == nil || read(t, filepath.Join(bin, exe("mtg"))) != old {
		t.Errorf("a failed download changed something: %v", err)
	}
	hub.Down(false)
	if v, err := InstallMTG(bin); err != nil || v != "2.3.0" || read(t, filepath.Join(bin, exe("mtg"))) != "mtg of the release" {
		t.Fatalf("%q %v", v, err)
	}
	if back := PutCoresBack(bin, "v1.48.0", "mtg"); len(back) != 1 || read(t, filepath.Join(bin, exe("mtg"))) != old {
		t.Errorf("the old one did not come back: %v", back)
	}
	if left, _ := os.ReadDir(bin); len(left) != 1 {
		t.Errorf("something was left in the bin folder: %v", left)
	}
}

// What lay ready for hours is looked at again before it takes over.
func TestAChangedCoreIsNotTaken(t *testing.T) {
	hub, _ := github(t, "v1.48.0")
	coresOn(t, hub)
	bin, says := inUseOn(t, map[string]string{"mtg": "2.2.0"})
	if _, err := makeReady(bin, "linux", "amd64", says, func(string, string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "next", exe("mtg")), []byte("something else"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := TakeCores(bin, "v1.48.0"); len(got) != 0 || read(t, filepath.Join(bin, exe("mtg"))) != "mtg 2.2.0" {
		t.Errorf("took %v", got)
	}
}

// A core that cannot be fetched holds nothing up: the installed one goes on.
func TestCoresThatDoNotCome(t *testing.T) {
	hub, _ := github(t, "v1.48.0")
	coresOn(t, hub)
	hub.Down(true)
	bin, says := inUseOn(t, map[string]string{"mtg": "2.2.0", "xray": "26.9.30"})
	left, err := makeReady(bin, "linux", "amd64", says, func(string, string) error { return nil })
	if err != nil || len(left) != 2 {
		t.Errorf("%v %v", left, err)
	}
	if got := TakeCores(bin, "v1.48.0"); len(got) != 0 {
		t.Errorf("took %v", got)
	}
}

// Where every core takes ages to come in, the update does not fail for it: what
// is there goes on, and the rest is left for another night.
func TestCoresThatTakeTooLong(t *testing.T) {
	hub, _ := github(t, "v1.48.0")
	coresOn(t, hub)
	was := readyWithin
	readyWithin = 0
	defer func() { readyWithin = was }()
	bin, says := inUseOn(t, map[string]string{"mtg": "2.2.0", "xray": "26.9.30"})
	hub.Asked()
	left, err := makeReady(bin, "linux", "amd64", says, func(string, string) error { return nil })
	if err != nil || len(left) != 2 || !strings.Contains(left["mtg"].Error(), "no time") {
		t.Errorf("%v %v", left, err)
	}
	if asked := hub.Asked(); len(asked) != 0 {
		t.Errorf("and yet it asked for %v", asked)
	}
}

// Going back must bring the files back even when the next release has laid new
// ones ready in the meantime.
func TestCoresOfAnotherVersionDoNotMix(t *testing.T) {
	hub, _ := github(t, "v1.48.0")
	coresOn(t, hub)
	bin, says := inUseOn(t, map[string]string{"mtg": "2.2.0"})
	ok := func(string, string) error { return nil }
	if _, err := makeReady(bin, "linux", "amd64", says, ok); err != nil {
		t.Fatal(err)
	}
	Running = "v1.49.0"
	if _, err := makeReady(bin, "linux", "amd64", says, ok); err != nil {
		t.Fatal(err)
	}
	if got := TakeCores(bin, "v1.48.0"); len(got) != 0 {
		t.Errorf("v1.48.0 took what was laid ready for v1.49.0: %v", got)
	}
	if got := TakeCores(bin, "v1.49.0"); len(got) != 1 {
		t.Errorf("v1.49.0 took %v", got)
	}
	PutCoresBack(bin, "v1.48.0")
	if got := read(t, filepath.Join(bin, exe("mtg"))); got != "mtg 2.3.0" {
		t.Errorf("another version's going back changed %q", got)
	}
}

// The app has the same cores built in as the panel puts on the servers.
func TestTheAppHasTheSameCores(t *testing.T) {
	mod, err := os.ReadFile("../../clients/core/go.mod")
	if errors.Is(err, os.ErrNotExist) {
		t.Skip("this source has no app yet")
	}
	if err != nil {
		t.Fatal(err)
	}
	for module, want := range map[string]string{
		"github.com/xtls/xray-core":              lock["XRAY_GOMOD"],
		"github.com/sagernet/sing-box":           lock["SINGBOX_TAG"],
		"github.com/amnezia-vpn/amneziawg-go/v3": lock["AWG_TAG"],
		"github.com/enfein/mieru/v3":             lock["MIERU_TAG"],
		"github.com/net2share/vaydns":            lock["VAYDNS_TAG"],
	} {
		m := regexp.MustCompile(`(?m)^\s*(?:require )?` + regexp.QuoteMeta(module) + ` (\S+)`).FindSubmatch(mod)
		if m == nil || string(m[1]) != want {
			t.Errorf("the app has %s %s, the servers get %s", module, m, want)
		}
	}
}

// The protocols document names the versions that a release brings.
func TestTheDocumentNamesTheCores(t *testing.T) {
	doc, err := os.ReadFile("../../docs/PROTOCOLS.md")
	if err != nil {
		t.Fatal(err)
	}
	line := regexp.MustCompile(`(?m)^Versions checked: .*$`).FindString(string(doc))
	for name, core := range map[string]string{"Xray-core": "xray", "sing-box": "sing-box", "mtg": "mtg", "amneziawg-go": "amneziawg-go", "Mieru (mita)": "mita", "TrustTunnel": "trusttunnel", "Slipstream": "slipstream-server"} {
		if !strings.Contains(line, name+" **v"+CoreVersion(core)+"**") {
			t.Errorf("docs/PROTOCOLS.md does not name %s %s", name, CoreVersion(core))
		}
	}
	if !strings.HasSuffix(lock["XRAY_GOMOD"], "-"+lock["XRAY_COMMIT"]) {
		t.Error("XRAY_GOMOD is not of the commit XRAY_COMMIT")
	}
}
