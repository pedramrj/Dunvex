package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/pedramrj/dunvex/internal/clockkeeper"
)

// clockCmd shows how this server's clock is kept (dunvex clock): what the
// kernel says, whether NTP gets through, what the running Dunvex found and
// what the HTTPS sites say now. It only reads; it never sets the clock.
// With --install-note it prints the installer's note, and only when NTP is
// blocked here.
func clockCmd(args []string) error {
	note := false
	for _, a := range args {
		switch a {
		case "--install-note":
			note = true
		default:
			return fmt.Errorf("usage: dunvex clock [--install-note]")
		}
	}
	if note {
		if s := clockNote(); s != "" {
			fmt.Println(s)
		}
		return nil
	}

	ks, kerr := clockkeeper.KernelState()
	switch {
	case kerr != nil:
		fmt.Println("kernel:  cannot say:", kerr)
	case ks.Synced:
		fmt.Printf("kernel:  synchronized by a time daemon (error bound %s)\n", ks.MaxError.Round(time.Millisecond))
	default:
		fmt.Println("kernel:  not synchronized: no time daemon keeps this clock")
	}

	if s, ok := clockkeeper.NTPAnswers(context.Background(), clockkeeper.NTPServers, 3*time.Second); ok {
		fmt.Printf("NTP:     %s answers (UDP port 123 gets through)\n", s)
	} else {
		fmt.Printf("NTP:     no answer from %s (UDP port 123 blocked?)\n", strings.Join(clockkeeper.NTPServers, ", "))
	}

	if st, ok := clockkeeper.Shared(); ok {
		fmt.Println("Dunvex: ", sharedLine(st))
	} else if kerr == nil && !ks.Synced && clockkeeper.Disabled() {
		fmt.Println("Dunvex:  DUNVEX_CLOCK=off: this process only watches")
	}

	fmt.Printf("HTTPS:   reading the time from %s…\n", strings.Join(clockkeeper.DefaultSites, ", "))
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	est, res, err := clockkeeper.Read(ctx, nil)
	if err != nil {
		problem, detail := clockkeeper.Why(err, res)
		fmt.Printf("HTTPS:   no reading: %s (%s)\n", problemText(problem), detail)
		return nil
	}
	fmt.Printf("HTTPS:   this clock is %s (±%s; %d of %d sites agree)\n", offsetText(est.Offset), est.Margin.Round(time.Millisecond), est.Sites, est.Answered)
	return nil
}

// clockNote is the installer's note about the clock: when no time daemon has
// it synchronized and NTP gets no answer, Dunvex keeps it itself ("" when NTP
// works, or the system cannot say).
func clockNote() string {
	ks, err := clockkeeper.KernelState()
	if err != nil || ks.Synced {
		return ""
	}
	if _, ok := clockkeeper.NTPAnswers(context.Background(), clockkeeper.NTPServers, 3*time.Second); ok {
		return "" // NTP gets through: the time daemon has it in a moment
	}
	return "NTP (UDP port 123) gets no answer here: Dunvex keeps this server's clock itself, from HTTPS sites (see: dunvex clock)"
}

// sharedLine is what the Dunvex service that keeps this clock last found.
func sharedLine(st clockkeeper.State) string {
	var parts []string
	switch {
	case st.Off:
		parts = append(parts, "clock keeping is turned off in the panel: Dunvex only watches")
	case st.Source == clockkeeper.SourceHTTPS:
		parts = append(parts, "keeps this clock from HTTPS sites")
	case st.Waiting:
		parts = append(parts, "waits a few minutes for NTP before it acts")
	default:
		parts = append(parts, "keeps this clock, but cannot vouch for it now")
	}
	if st.CheckedAt != 0 {
		from := "sites"
		if st.Domestic {
			from = "of the country's own sites (the ones abroad are out of reach)"
		}
		parts = append(parts, fmt.Sprintf("checked %s ago against %d %s", ago(st.CheckedAt), st.Sites, from))
	}
	if st.AdjustedAt != 0 {
		how := "slewed"
		if st.Stepped {
			how = "stepped"
		}
		parts = append(parts, fmt.Sprintf("%s by %s %s ago (%d since it started)", how, signed(time.Duration(st.AdjustMS)*time.Millisecond), ago(st.AdjustedAt), st.Adjusts))
	}
	if st.Problem != "" {
		parts = append(parts, problemText(st.Problem)+" ("+st.Detail+")")
	}
	return strings.Join(parts, "; ")
}

// problemText says what a clockkeeper.Problem* means.
func problemText(p string) string {
	switch p {
	case clockkeeper.ProblemTLSClock:
		return "the sites' certificates look expired or not yet valid, so this clock is far off: set it by hand (date -s), then Dunvex keeps it"
	case clockkeeper.ProblemUnreachable:
		return "no site answered"
	case clockkeeper.ProblemTooFew:
		return "too few sites answered"
	case clockkeeper.ProblemDisagree:
		return "the sites did not agree"
	case clockkeeper.ProblemPermission:
		return "not allowed to set the clock (it needs root, or CAP_SYS_TIME in a container)"
	case clockkeeper.ProblemKernel:
		return "the kernel refused"
	}
	return p
}

// offsetText says how far off the clock is (off: true time minus the clock).
func offsetText(off time.Duration) string {
	switch {
	case off > 0:
		return off.Round(time.Millisecond).String() + " behind"
	case off < 0:
		return (-off).Round(time.Millisecond).String() + " ahead"
	}
	return "right"
}

func signed(d time.Duration) string {
	if d < 0 {
		return "-" + (-d).String()
	}
	return "+" + d.String()
}

// ago is how long ago unix-millisecond time ms was.
func ago(ms int64) string {
	d := time.Since(time.UnixMilli(ms))
	if d < time.Minute {
		return d.Round(time.Second).String()
	}
	return d.Round(time.Minute).String()
}
