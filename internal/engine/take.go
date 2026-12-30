package engine

import (
	"errors"
	"fmt"
	"log"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/pedramrj/dunvex/internal/coremgr"
)

// ReadyCores fetches the cores of this release that this server lacks and
// tries them with its own configs. What runs is not touched (TakeCores puts
// them in place), and what is left behind goes on as it is.
func (m *Manager) ReadyCores() (left map[string]error, err error) {
	bin, run := m.Xray.BinDir, filepath.Dir(m.Xray.ConfigPath)
	return coremgr.MakeReady(bin, run, func(name, dir string) error { return Try(name, dir, bin, run) })
}

// TakeCores puts the cores that were made ready into use while everything
// else goes on: only the ones that change are started again. One that does not
// run here gives way to the one before it, and is not tried again by itself.
func (m *Manager) TakeCores() (took []string, back map[string]error) {
	bin := m.Xray.BinDir
	ran := m.RunningCores()
	if took = coremgr.TakeCores(bin, coremgr.Running); len(took) == 0 {
		return nil, nil
	}
	names := make([]string, len(took))
	for i, t := range took {
		names[i], _, _ = strings.Cut(t, " ")
	}
	back = m.Renewed(names, ran)
	return slices.DeleteFunc(took, func(t string) bool { name, _, _ := strings.Cut(t, " "); return back[name] != nil }), back
}

// CatchUp gets the cores of this release that this server could not get before,
// and puts them into use, unless the end has come (zero: there is none): then
// they lie ready for the next time. swap is held while cores change. It names
// the ones that came, each with its version.
func (m *Manager) CatchUp(swap sync.Locker, end time.Time) (came []string) {
	left, err := m.ReadyCores()
	if err != nil {
		log.Printf("update: the cores of this version: %v", err)
		return nil
	}
	for name, why := range left {
		log.Printf("update: %s stays as it is: %v", name, why)
	}
	swap.Lock()
	defer swap.Unlock()
	if !end.IsZero() && !time.Now().Round(0).Before(end) {
		log.Printf("update: there was no time left for new cores")
		return nil
	}
	came, back := m.TakeCores()
	for name, why := range back {
		m.Store.Log("core", "the new %s did not run here, so the previous one came back: %v", name, why)
	}
	return came
}

// CoreFile is where the program of a core lies.
func (m *Manager) CoreFile(program string) string {
	return (&Core{Name: program, BinDir: m.Xray.BinDir}).Bin()
}

// RunningCores are the programs of the cores that run now.
func (m *Manager) RunningCores() map[string]bool {
	ran := map[string]bool{}
	for _, c := range m.supervised() {
		ran[c.name()] = c.Running()
	}
	return ran
}

// Renewed starts cores again whose programs were replaced. Where one ran
// before (ran) and the new one does not, the one before it comes back; back
// says why.
func (m *Manager) Renewed(names []string, ran map[string]bool) (back map[string]error) {
	bin := m.Xray.BinDir
	back = m.restart(names, ran)
	if len(back) == 0 {
		return back
	}
	failed := slices.Sorted(maps.Keys(back))
	for _, name := range failed {
		coremgr.Refuse(bin, coremgr.Running, name, back[name])
	}
	coremgr.PutCoresBack(bin, coremgr.Running, failed...)
	for name, err := range m.restart(failed, ran) {
		back[name] = fmt.Errorf("%w; the one before it does not run either: %v", back[name], err)
	}
	return back
}

// supervisedCore is a core that this manager starts and stops.
type supervisedCore interface {
	Running() bool
	Stop()
	ResetVersion()
	StartedAt() time.Time
	Status() Status
	Logs() []string
	name() string
}

func (c *Core) name() string { return c.Name }

// awgCore is AmneziaWG under the name of its program.
type awgCore struct{ *Manager }

func (a awgCore) name() string         { return "amneziawg-go" }
func (a awgCore) Running() bool        { return a.AWG.Running() }
func (a awgCore) Status() Status       { return a.awgStatus() }
func (a awgCore) Stop()                { a.AWG.Stop() }
func (a awgCore) ResetVersion()        { a.AWG.ResetVersion() }
func (a awgCore) StartedAt() time.Time { return time.Unix(int64(a.AWG.Starts()), 0) } // a new value for every start
func (a awgCore) Logs() []string       { return a.AWG.Logs() }

func (m *Manager) supervised() []supervisedCore {
	return []supervisedCore{m.Xray, m.SingBox, m.MTG, m.Mita, m.TT, m.Usque, m.Slip, m.Vay, awgCore{m}}
}

func (m *Manager) stopNamed(names []string) {
	for _, c := range m.supervised() {
		if slices.Contains(names, c.name()) {
			c.Stop()
			c.ResetVersion()
		}
	}
}

// startUp is how long a core has to go on after its start to count as running.
const startUp = 3 * time.Second

// restart starts cores again with the files that lie there now, and says
// which of those that ran before do not run any more, and why.
func (m *Manager) restart(names []string, ran map[string]bool) map[string]error {
	m.applyMu.Lock()
	m.collect() // their counters begin again from zero
	m.applyMu.Unlock()
	m.stopNamed(names)
	m.Apply()
	since := map[string]time.Time{}
	for _, c := range m.supervised() {
		since[c.name()] = c.StartedAt()
	}
	time.Sleep(startUp)
	_, errs := m.Errors()
	failed := map[string]error{}
	for _, c := range m.supervised() {
		n := c.name()
		if !slices.Contains(names, n) || !ran[n] || c.Running() && c.StartedAt().Equal(since[n]) {
			continue
		}
		why := errs[strings.TrimSuffix(n, "-go")]
		if why == "" {
			why = lastLines(strings.Join(c.Logs(), "\n"), 3)
		}
		if why == "" {
			why = "it did not start"
		}
		failed[n] = errors.New(why)
	}
	return failed
}
