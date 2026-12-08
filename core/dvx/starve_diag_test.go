// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package dvx

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"testing"
	"time"
)

// CPU-starvation diagnostic: drive a clean, loss-free bonded link while the
// process is starved of CPU, and watch what the receiver-timed loss estimate
// reports and whether anything that acts on it (the carrier scheduler via
// sendable, and Health -> Lynx via CarriersUp) moves.
//
// The estimate is receiver-timed: loss = 1 - dRecvF/dSent over each ~200 ms
// report window (path.onReport). When the receive path is starved, frames are
// late rather than lost, so dRecvF lags dSent and the window reads apparent
// loss on a link that drops nothing. This test measures how high that phantom
// loss climbs and whether it reaches a decision.
//
// Run pinned to one core with a burner on the same core, e.g. on Windows:
//
//	go test -c -o dvx.test.exe ./core/dvx/
//	# burner on CPU 0, then the test pinned to CPU 0:
//	DVX_STARVE=1 ./dvx.test.exe -test.run TestStarveCleanLink -test.v
//
// Or self-contained, modelling a 1-vCPU box: DVX_STARVE_PROCS=1 pins the Go
// runtime to one thread and DVX_STARVE_BURN=N adds N busy goroutines.
func TestStarveCleanLink(t *testing.T) {
	if os.Getenv("DVX_STARVE") == "" {
		t.Skip("set DVX_STARVE=1 to run the CPU-starvation diagnostic")
	}

	// Optional self-contained starvation knobs, so the repro does not depend on
	// external CPU affinity being wired up.
	if v, _ := strconv.Atoi(os.Getenv("DVX_STARVE_PROCS")); v > 0 {
		old := runtime.GOMAXPROCS(v)
		defer runtime.GOMAXPROCS(old)
		t.Logf("GOMAXPROCS set to %d (was %d)", v, old)
	}
	stopBurn := make(chan struct{})
	defer close(stopBurn)
	nburn, _ := strconv.Atoi(os.Getenv("DVX_STARVE_BURN"))
	// Bursty mode models CPU-starvation hiccups: spin hard (freezing the receive
	// path under GOMAXPROCS=1) then briefly yield, so a report window overlaps a
	// freeze and reads late frames as loss — the asymmetric fast-sender/frozen-
	// receiver regime that drives phantom loss high.
	bursty := os.Getenv("DVX_STARVE_BURST") != ""
	for i := 0; i < nburn; i++ {
		go func() {
			x := 0
			for {
				select {
				case <-stopBurn:
					return
				default:
				}
				if bursty {
					end := time.Now().Add(180 * time.Millisecond)
					for time.Now().Before(end) {
						x++
						_ = x % 7
					}
					time.Sleep(30 * time.Millisecond)
				} else {
					x++
					_ = x % 7
				}
			}
		}()
	}
	if nburn > 0 {
		t.Logf("%d burner goroutine(s) running (bursty=%v)", nburn, bursty)
	}

	// Clean, loss-free bonded link: two carriers, 20 ms one-way. Rate per carrier
	// defaults to 1.5 MB/s; a higher rate puts more frames in flight per report
	// window, so a receive freeze reads as more apparent loss.
	rate := int64(1_500_000)
	if v, _ := strconv.Atoi(os.Getenv("DVX_STARVE_RATE")); v > 0 {
		rate = int64(v) * 1_000_000
	}
	// Optional deterministic receive-path freeze on carrier 0 of the responder
	// (the side that receives the pushed data and whose recv counts the initiator
	// reads as loss). This models the carrier read loop itself being CPU-starved:
	// frames pile up unread, so recv lags and the window reads high loss. The
	// freeze stays short of a full report round so some frames still arrive each
	// round (dRecvF>0) -- i.e. high *partial* phantom loss, not a total stall.
	frz, _ := strconv.Atoi(os.Getenv("DVX_STARVE_FREEZE")) // ms the read loop freezes
	every, _ := strconv.Atoi(os.Getenv("DVX_STARVE_FREEZE_EVERY"))
	if every <= 0 {
		every = 250
	}
	psk, kp := keys(t)
	var ia, ra []CarrierOpt
	for i := 0; i < 2; i++ {
		lk := MemOpts{Delay: 20 * time.Millisecond, RateBps: rate}
		a, b := MemPair(fmt.Sprint("m", i), lk, lk)
		ia = append(ia, CarrierOpt{Carrier: a})
		var rb Carrier = b
		if frz > 0 && i == 0 {
			rb = &stutterCarrier{Carrier: b, freeze: time.Duration(frz) * time.Millisecond, every: time.Duration(every) * time.Millisecond}
		}
		ra = append(ra, CarrierOpt{Carrier: rb})
	}
	if frz > 0 {
		t.Logf("carrier 0 receive path freezes %dms every %dms", frz, every)
	}
	l, err := Listen(Config{PSK: psk, Static: kp, Carriers: ra, InitRate: rate})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	startSink(l, 1<<20) // reads 1 MB then drains the rest forever
	c, err := Dial(Config{PSK: psk, ServerPub: kp.Pub, Carriers: ia, InitRate: rate}, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	// Keep the link saturated for the whole window; Write blocks on the window
	// so this self-paces instead of bursting.
	stopW := make(chan struct{})
	go func() {
		buf := make([]byte, 32<<10)
		for {
			select {
			case <-stopW:
				return
			default:
			}
			if _, err := c.Write(buf); err != nil {
				return
			}
		}
	}()
	defer close(stopW)

	// Sample the live stats the real system would feed to Lynx.
	var peakSess, peakCar float64
	downSeen, stallSeen, upEverFalse := false, false, false
	minCarriersUp := 1 << 30
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(150 * time.Millisecond)
		st := c.tr.Stats()
		h := st.Health()
		if st.LossPct > peakSess {
			peakSess = st.LossPct
		}
		var carLoss float64
		cols := ""
		for j, cs := range st.Carriers {
			if cs.LossPct > carLoss {
				carLoss = cs.LossPct
			}
			if cs.Down {
				downSeen = true
			}
			if cs.Stalled {
				stallSeen = true
			}
			cols += fmt.Sprintf(" c%d{up%v dn%v st%v r%d l%.0f%%}", j, cs.Up, cs.Down, cs.Stalled, cs.RateBps/1000, cs.LossPct)
		}
		if carLoss > peakCar {
			peakCar = carLoss
		}
		if !h.Up {
			upEverFalse = true
		}
		if h.CarriersUp < minCarriersUp {
			minCarriersUp = h.CarriersUp
		}
		t.Logf("sessLoss%4.0f%% up%v cup%d/%d rtt%4dms del%7d |%s",
			st.LossPct, h.Up, h.CarriersUp, h.Carriers, h.RTTMs, h.DeliveredBps, cols)
	}
	t.Logf("SUMMARY peakSessionLoss=%.0f%% peakCarrierLoss=%.0f%% downSeen=%v stalledSeen=%v minCarriersUp=%d healthUpEverFalse=%v",
		peakSess, peakCar, downSeen, stallSeen, minCarriersUp, upEverFalse)
}

// stutterCarrier wraps a carrier and periodically freezes its receive path,
// modelling a CPU-starved read loop: delivered frames pile up unread so the
// peer's recv counts lag and the loss estimate reads the lateness as loss. Its
// last field is touched only by the single delivery goroutine the wrapped
// carrier drives recv from, so it needs no lock.
type stutterCarrier struct {
	Carrier
	freeze, every time.Duration
	last          time.Time
}

func (s *stutterCarrier) Start(recv func([]byte, any)) error {
	return s.Carrier.Start(func(f []byte, src any) {
		if now := time.Now(); now.Sub(s.last) >= s.every {
			s.last = now
			time.Sleep(s.freeze)
		}
		recv(f, src)
	})
}
