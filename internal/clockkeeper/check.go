package clockkeeper

import (
	"context"
	"net"
	"time"
)

// NTPServers are asked whether NTP gets through from a server.
var NTPServers = []string{"time.cloudflare.com", "pool.ntp.org", "time.google.com"}

// KernelState is what the kernel knows about this machine's clock
// (ErrUnsupported off Linux).
func KernelState() (KernelStatus, error) { return systemKernel{}.Status() }

// Read reads the time from sites (DefaultSites when none) the way the keeper
// does, without touching the clock.
func Read(ctx context.Context, sites []string) (Estimate, []Result, error) {
	if len(sites) == 0 {
		sites = DefaultSites
	}
	res := Measure(ctx, sites)
	est, err := combine(samplesOf(res))
	return est, res, err
}

// Why names the Problem behind a failed Read, with the error behind it.
func Why(err error, res []Result) (problem, detail string) { return classify(err, res) }

// Shared is what the Dunvex process that keeps this machine's clock last
// found (false: none does, or it has not said lately).
func Shared() (State, bool) { return newHostLock().Peek() }

// NTPAnswers sends one SNTP request (UDP port 123) to each server at once
// and returns the first that answered within timeout: whether NTP gets
// through from here. It only asks; it never sets the clock.
func NTPAnswers(ctx context.Context, servers []string, timeout time.Duration) (string, bool) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	got := make(chan string, len(servers))
	for _, s := range servers {
		go func() {
			if sntpAnswers(ctx, s) {
				got <- s
			} else {
				got <- ""
			}
		}()
	}
	for range servers {
		if s := <-got; s != "" {
			return s, true
		}
	}
	return "", false
}

func sntpAnswers(ctx context.Context, server string) bool {
	var d net.Dialer
	c, err := d.DialContext(ctx, "udp", net.JoinHostPort(server, "123"))
	if err != nil {
		return false
	}
	defer c.Close()
	if dl, ok := ctx.Deadline(); ok {
		c.SetDeadline(dl)
	}
	req := make([]byte, 48)
	req[0] = 0x23 // no leap warning, version 4, client
	if _, err := c.Write(req); err != nil {
		return false
	}
	buf := make([]byte, 128)
	for {
		n, err := c.Read(buf)
		if err != nil {
			return false
		}
		if n >= 48 && buf[0]&7 == 4 { // a server's answer (a "kiss of death" too: NTP got through)
			return true
		}
	}
}
