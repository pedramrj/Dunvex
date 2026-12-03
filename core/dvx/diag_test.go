// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package dvx

// Lab diagnostics: a timeline of the queue, kcp's timers and every pacer while
// data flows. Run with DVX_DIAG=1 go test -v -run Diag ./core/dvx/.

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/xtaci/kcp-go/v5"
)

func TestDiagBonding(t *testing.T) {
	diag(t, MemOpts{Delay: 20 * time.Millisecond, RateBps: 1_500_000}, 2, 16<<20)
}
func TestDiagLoss(t *testing.T) { diag(t, MemOpts{Delay: 30 * time.Millisecond, Loss: 0.05}, 1, 8<<20) }

func diag(t *testing.T, lk MemOpts, links int, n int) {
	if os.Getenv("DVX_DIAG") == "" {
		t.Skip("set DVX_DIAG=1 to run the lab diagnostics")
	}
	psk, kp := keys(t)
	var ia, ra []CarrierOpt
	var ends []*MemCarrier
	for i := 0; i < links; i++ {
		a, b := MemPair(fmt.Sprint("m", i), lk, lk)
		ia, ra = append(ia, CarrierOpt{Carrier: a}), append(ra, CarrierOpt{Carrier: b})
		ends = append(ends, a)
	}
	l, err := Listen(Config{PSK: psk, Static: kp, Carriers: ra})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	startSink(l, n)
	c, err := Dial(Config{PSK: psk, ServerPub: kp.Pub, Carriers: ia}, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	kcp.DefaultSnmp.Reset()
	stop := make(chan struct{})
	var lines []string
	go func() {
		tk := time.NewTicker(100 * time.Millisecond)
		defer tk.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tk.C:
			}
			s := c.tr.cur.Load()
			sn := kcp.DefaultSnmp.Copy()
			var ps []string
			for _, p := range s.paths {
				r, d, lo := p.snapshot()
				_, cl := p.fecLoss()
				ps = append(ps, fmt.Sprintf("r%.2f d%.2f l%.0f%% cl%.1f%% rtt%d m%d dn%v st%v", r/1e6, d/1e6, lo*100, cl*100, p.srtt.Load()/1e6, p.mode, p.down.Load(), p.stalled.Load()))
			}
			lines = append(lines, fmt.Sprintf("q%4d srtt%4d rto%4d par%5d rto#%5d fast#%4d | %s", len(s.sendq), c.GetSRTT(), c.GetRTO(), s.parity.Load(), sn.LostSegs, sn.FastRetransSegs, strings.Join(ps, " | ")))
		}
	}()
	got := push(t, c, n, 30*time.Second)
	close(stop)
	for _, ln := range lines {
		t.Log(ln)
	}
	t.Logf("rate %.2f MB/s", got/1e6)
	sn := kcp.DefaultSnmp.Copy()
	s := c.tr.cur.Load()
	t.Logf("kcp OutSegs %d Retrans %d Repeat(dups at receiver) %d Lost %d Fast %d Early %d | dvx dupDrop %d parity %d | links %d %d", sn.OutSegs, sn.RetransSegs, sn.RepeatSegs, sn.LostSegs, sn.FastRetransSegs, sn.EarlyRetransSegs, s.dupDrop.Load(), s.parity.Load(), len(ends), 0)
}
