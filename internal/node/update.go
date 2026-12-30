package node

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/pedramrj/dunvex/internal/coremgr"
	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/release"
	"github.com/pedramrj/dunvex/internal/selfupdate"
)

// ErrLate: the time that the panel gave for an update was over before the
// change, so this server stays as it is.
var ErrLate = errors.New("there was no time left for the change")

// MaxBinary caps an uploaded Dunvex binary.
const MaxBinary = 200 << 20

// update replaces this node's Dunvex with the panel's: either the binary the
// panel sends (when it runs on the same system), or the release the panel
// names, from GitHub. The node checks that it is a signed release (genuine),
// that it runs and is the version asked for, swaps it in, and restarts. The
// panel says how many seconds there are for that; one from before v1.47 does not.
func (a *Agent) update(w http.ResponseWriter, r *http.Request) {
	end := endOf(r)
	a.upd.Lock()
	defer a.upd.Unlock()
	if err := selfupdate.Unproved(); err != nil {
		reply(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	want := strings.TrimSpace(r.Header.Get("X-Dunvex-Version"))
	var data []byte
	var list *release.List
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/octet-stream") {
		b, err := io.ReadAll(io.LimitReader(r.Body, MaxBinary+1))
		if err != nil {
			reply(w, http.StatusBadRequest, map[string]string{"error": "the binary did not arrive: " + err.Error()})
			return
		}
		if len(b) > MaxBinary {
			reply(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "the binary is too large"})
			return
		}
		sum := sha256.Sum256(b)
		if got := hex.EncodeToString(sum[:]); !strings.EqualFold(got, r.Header.Get("X-Dunvex-SHA256")) {
			reply(w, http.StatusBadRequest, map[string]string{"error": "the binary was damaged on the way (checksum mismatch)"})
			return
		}
		data = b
		if h := r.Header.Get("X-Dunvex-List"); h != "" {
			raw, _ := base64.StdEncoding.DecodeString(h)
			sig, _ := base64.StdEncoding.DecodeString(r.Header.Get("X-Dunvex-Signature"))
			if list, err = release.Open(raw, sig); err != nil {
				reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
				return
			}
		}
	} else {
		var in struct {
			Version string `json:"version"`
		}
		json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in)
		want = strings.TrimSpace(in.Version)
		if !strings.HasPrefix(want, "v") {
			reply(w, http.StatusBadRequest, map[string]string{"error": "no release version to download"})
			return
		}
		download := a.Download
		if download == nil {
			download = coremgr.DunvexBinary
		}
		b, l, err := download(want)
		if errors.Is(err, coremgr.ErrOutOfReach) { // the addresses are for the log only
			log.Printf("node: %v", err)
			err = coremgr.ErrOutOfReach
		}
		if err != nil {
			reply(w, http.StatusBadGateway, map[string]string{"error": "could not download Dunvex " + want + ": " + err.Error()})
			return
		}
		data, list = b, l
	}
	if err := a.genuine(list, want, data); err != nil {
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	got, err := a.install(data, want, end)
	if err = selfupdate.Full(err); err != nil {
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	log.Printf("node: updated from %s to %s, restarting", a.Version, got)
	a.St.Log("update", "Dunvex updated from %s to %s by the panel", a.Version, got)
	reply(w, http.StatusOK, map[string]string{"version": got, "from": a.Version})
	if a.Restart != nil {
		go func() { time.Sleep(time.Second); a.Restart() }()
	}
}

// genuine says whether this server may install a program: a signed release of
// the version asked for, and never one older than it runs. A development build
// takes what its panel sends.
func (a *Agent) genuine(l *release.List, want string, bin []byte) error {
	switch {
	case !release.IsRelease(a.Version):
		return nil
	case l == nil:
		return errors.New("no signed list came with " + want + ": this server installs signed releases only")
	case l.Version != want:
		return fmt.Errorf("the signed list is that of %s, not of %s", l.Version, want)
	}
	if err := l.Follows(a.Version); err != nil {
		return err
	}
	return l.Check(release.Program(runtime.GOOS, runtime.GOARCH), bin)
}

// install writes the binary next to the running one, checks it and swaps it in
// before the end (zero: whenever it is ready). Before anything is written,
// there has to be room for it and for a copy of the running one.
func (a *Agent) install(data []byte, want string, end time.Time) (string, error) {
	exe := a.Executable
	if exe == "" {
		p, err := selfupdate.Exe()
		if err != nil {
			return "", err
		}
		exe = p
	}
	tmp, running := exe+".update", int64(0)
	if st, err := os.Stat(exe); err == nil {
		running = st.Size()
	}
	os.Remove(tmp) // one that was cut short
	if err := selfupdate.Room(map[string]int64{filepath.Dir(exe): int64(len(data)) + running}); err != nil {
		return "", err
	}
	if err := os.WriteFile(tmp, data, 0o755); err != nil {
		os.Remove(tmp)
		return "", fmt.Errorf("cannot write the new binary: %w", err)
	}
	check := a.CheckBinary
	if check == nil {
		check = coremgr.ProgramVersion
	}
	got, err := check(tmp)
	if err == nil && want != "" && got != want {
		err = fmt.Errorf("the new binary is %s, not %s", got, want)
	}
	if err == nil && a.CheckBinary == nil { // the new version gets its own cores ready while this one goes on
		ctx, cancel := context.Background(), func() {}
		if !end.IsZero() {
			ctx, cancel = context.WithDeadline(ctx, end.Add(-time.Minute))
		}
		var left map[string]string
		left, err = coremgr.ReadyBy(ctx, tmp, running)
		cancel()
		for name, why := range left {
			log.Printf("node: %s starts with the %s that is here: %s", got, name, why)
		}
	}
	if err == nil && !end.IsZero() && !time.Now().Round(0).Before(end) {
		err = ErrLate
	}
	if err != nil {
		os.Remove(tmp)
		return "", err
	}
	// the current binary is kept, and comes back on its own if the new one
	// does not come up or does not do its work here (internal/selfupdate)
	if a.Mgr != nil {
		if err := a.Mgr.KeepProof(engine.Proof{To: got}); err != nil {
			os.Remove(tmp)
			return "", err
		}
	}
	if err := selfupdate.Prepare(exe, a.Version, got); err != nil {
		os.Remove(tmp)
		return "", err
	}
	if err := selfupdate.Put(tmp, exe); err != nil {
		os.Remove(tmp)
		return "", fmt.Errorf("cannot replace the running binary: %w", err)
	}
	return got, nil
}

// ErrNoRelease: the panel is not a release build, so nodes on another
// system cannot fetch its version from GitHub.
var ErrNoRelease = errors.New("this panel is a development build: nodes on another system cannot download it")
