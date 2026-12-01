//go:build devseed

package engine

import (
	"math"
	"time"

	"github.com/pedramrj/dunvex/internal/store"
)

// seedLive keeps lifelike throughput flowing for the live charts: a slow wave
// with some noise, shared over the enabled protocols, and some users online.
// Without cores the engine's own samples are empty, so those are filled in too.
// Built only with -tags devseed; never part of a release.
func seedLive(m *Manager) {
	wave := func(t int64) (up, down int64) {
		w := math.Sin(float64(t)/47) + 0.6*math.Sin(float64(t)/13+1)
		down = int64(22_000_000 + 7_000_000*w + float64((t*7919)%3_000_000))
		return down/8 + (t*104729)%400_000, down
	}
	for i := int64(0); ; i++ {
		now := time.Now().Unix()
		users, _ := m.Store.Users()
		ins, _ := m.Store.Inbounds()
		m.mu.Lock()
		for k := range m.live {
			if m.live[k].Up == 0 && m.live[k].Down == 0 {
				m.live[k].Up, m.live[k].Down = wave(m.live[k].T)
			}
		}
		if n := len(m.live); n == 0 || now-m.live[n-1].T >= 5 {
			up, down := wave(now)
			m.live = append(m.live, Sample{T: now, Up: up, Down: down})
			if len(m.live) > 360 {
				m.live = m.live[len(m.live)-360:]
			}
		}
		last := m.live[len(m.live)-1]
		m.inRate = map[int64]Sample{}
		var on []*store.Inbound
		for _, in := range ins {
			if in.Enabled && in.NodeID == 0 {
				on = append(on, in)
			}
		}
		tot := int64(len(on) * (len(on) + 1) / 2)
		for k, in := range on {
			share := int64(len(on) - k)
			m.inRate[in.ID] = Sample{T: now, Up: last.Up * share / tot, Down: last.Down * share / tot}
		}
		for k, u := range users {
			if (int64(k)+i/30)%3 != 0 && u.Enabled {
				m.online[u.ID] = now
			}
		}
		m.mu.Unlock()
		time.Sleep(time.Second)
	}
}
