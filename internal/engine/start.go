package engine

import (
	"cmp"
	"fmt"
	"log"
	"math"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/mem"

	"github.com/pedramrj/dunvex/internal/porthop"
)

// While Dunvex starts, people are away. So the cores start together, what
// Dunvex serves itself opens beside them, and only then somebody looks, once,
// whether a core found its port taken.

// seats is how many cores may start at the same time. Each one reads its lists
// and tries its config first, which a small server does not bear from all of
// them at once.
func seats() int {
	if m, err := mem.VirtualMemory(); err == nil && m.Total < 1500<<20 {
		return 2
	}
	return min(runtime.NumCPU()+1, 4)
}

// atOnce does the jobs in their order, so many at the same time.
func atOnce(seats int, jobs []func()) {
	next := make(chan func())
	var wg sync.WaitGroup
	for range seats {
		wg.Go(func() {
			for job := range next {
				job()
			}
		})
	}
	for _, job := range jobs {
		next <- job
	}
	close(next)
	wg.Wait()
}

// coreJob is a core with the config it gets (nil: it stops).
type coreJob struct {
	core *Core
	cfg  []byte
	used int64 // what went through its lines so far
}

// coreJobs are the cores with their configs, the ones that people use most
// first. usque goes before all: it is small, and the others send to WARP
// through it.
func (m *Manager) coreJobs(b built) []coreJob {
	jobs := []coreJob{
		{m.Usque, b.usque, math.MaxInt64},
		{m.Xray, b.xray, b.used["xray"]},
		{m.SingBox, b.singbox, b.used["singbox"]},
		{m.MTG, b.mtg, b.used["mtg"]},
		{m.Mita, b.mita, b.used["mita"]},
		{m.TT, nil, b.used["trusttunnel"]},
		{m.Slip, b.slip, b.used["slipstream"]},
		{m.Vay, b.vay, b.used["vaydns"]},
	}
	if b.tt != nil {
		jobs[5].cfg = b.tt.Main
	}
	slices.SortStableFunc(jobs, func(a, b coreJob) int { return cmp.Compare(b.used, a.used) })
	return jobs
}

// startCores brings the cores to their configs, so many at the same time. It
// returns those that it started, and what went wrong with others, by name.
func (m *Manager) startCores(b built, seats int) (started []*Core, errs map[string]string) {
	errs = map[string]string{}
	if b.tt != nil {
		if err := m.writeTTFiles(b.tt); err != nil {
			errs[m.TT.Name] = err.Error()
		}
	}
	var mu sync.Mutex
	var jobs []func()
	for _, j := range m.coreJobs(b) {
		if errs[j.core.Name] != "" {
			continue
		}
		jobs = append(jobs, func() {
			before := j.core.StartedAt()
			err := j.core.Apply(j.cfg)
			at := j.core.StartedAt()
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs[j.core.Name] = err.Error()
			} else if !at.IsZero() && !at.Equal(before) {
				started = append(started, j.core)
			}
		})
	}
	atOnce(seats, jobs)
	return started, errs
}

// parkBusy waits, once for all the cores that were started: a port that
// another program holds makes the whole core exit. It parks the lines on such
// ports, for the cores to start again without them, and reports whether there
// are any.
func (m *Manager) parkBusy(started []*Core) bool {
	if len(started) == 0 {
		return false
	}
	for i, ended := 0, 0; i < 15 && ended < 3; i++ { // the others have a moment more when one has ended
		time.Sleep(100 * time.Millisecond)
		if slices.ContainsFunc(started, func(c *Core) bool { return !c.Running() }) {
			ended++
		}
	}
	busy := false
	for _, c := range started {
		port := c.busyPort()
		if port == 0 {
			continue
		}
		m.mu.Lock()
		m.badPorts[port] = fmt.Sprintf("port %d is used by another program on this server; choose another port", port)
		m.mu.Unlock()
		m.Store.Log("core", "%s: port %d is busy, that protocol was paused", c.Name, port)
		busy = true
	}
	return busy
}

// openDoors opens what this program serves itself: the routes of the panel's
// port, AmneziaWG, SSH, Velox, the DNS tunnels, the CDN front and the decoy. It
// returns what went wrong, by inbound, and with AmneziaWG.
func (m *Manager) openDoors(b built) (errs map[int64]string, awg string) {
	errs = map[int64]string{}
	if m.OnRoutes != nil {
		m.OnRoutes(b.routes)
	}
	if err := m.awgApply(b.awg); err != nil {
		awg = err.Error()
		errs[b.awg.inbound] = awg
	}
	if m.OnUDP != nil {
		m.OnUDP(b.udp) // again: a port a core just gave up can be taken now
	}
	for id, e := range m.dnsttApply(b.dnstt) {
		if id < 0 { // a relay's sealed line, no inbound
			log.Printf("sealed emergency DNS of relay %d: %s", -id, e)
			continue
		}
		errs[id] = e
	}
	if e := m.sshApply(b.ssh); e != "" {
		errs[b.ssh.inbound] = e
	}
	for id, e := range m.veloxApply(b.velox) {
		errs[id] = e
	}
	for id, e := range m.dnsApply(b.dns, true) {
		errs[id] = e
	}
	m.dnsSnapshot()
	m.applyFront(b, errs)
	m.applyDecoy(b, errs)
	if err := porthop.Apply(b.hops); err != nil {
		for _, id := range b.hopIn {
			errs[id] = err.Error()
		}
	}
	return errs, awg
}

// stop ends everything, together: a restart takes as long as the slowest one
// needs to end, not as long as all of them.
func (m *Manager) stop() {
	all := []func(){m.Xray.Stop, m.SingBox.Stop, m.MTG.Stop, m.Mita.Stop, m.TT.Stop, m.Usque.Stop, m.Slip.Stop, m.Vay.Stop, m.AWG.Stop,
		m.stopDNS, m.stopSSH, m.stopVelox, func() { m.decoy.Close() }, porthop.Close}
	atOnce(len(all), all)
}
