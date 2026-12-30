package server

// The nightly update: at four in the morning, on the owner's clock, this panel
// and all its servers come to the newest release, the same way as by the
// button (rollout.go). There is no switch for it, here or anywhere else. What
// takes long is done before: as soon as a new version is out, it is fetched
// and tried beside the running one.

import (
	"cmp"
	"context"
	"log"
	"time"

	"github.com/pedramrj/dunvex/internal/coremgr"
	"github.com/pedramrj/dunvex/internal/i18n"
	"github.com/pedramrj/dunvex/internal/regions"
	"github.com/pedramrj/dunvex/internal/release"
	"github.com/pedramrj/dunvex/internal/store"
)

const (
	nightly    = "nightly update" // who it is in the events
	nightAt    = 4                // o'clock
	nightLasts = 3 * time.Hour    // what is not done by then waits for the next night

	nightSaidSetting = "update_said" // the night's last line, so that no night repeats it
)

// ownerZone is the time zone the owner chose, else that of the country the
// panel serves.
func (s *Server) ownerZone() *time.Location {
	return i18n.Location(cmp.Or(s.St.GetSetting(store.SettingDefaultTZ, ""), regions.Zone(s.regionDefault())))
}

// nextFour is the next four o'clock in the morning after now, on the clocks of loc.
func nextFour(now time.Time, loc *time.Location) time.Time {
	now = now.In(loc)
	at := time.Date(now.Year(), now.Month(), now.Day(), nightAt, 0, 0, 0, loc)
	if !at.After(now) {
		at = time.Date(now.Year(), now.Month(), now.Day()+1, nightAt, 0, 0, 0, loc)
	}
	return at
}

// struckFour says whether it struck four between two looks at the clock. When
// they lie far apart the server slept, or its clock was put forward: that night
// is over, and the next one does it.
func struckFour(last, now time.Time, loc *time.Location) bool {
	last, now = last.Round(0), now.Round(0) // as the clock on the wall says
	return !now.Before(nextFour(last, loc)) && now.Sub(last) <= 10*time.Minute
}

// isNight says whether what began at four may go on.
func (s *Server) isNight() bool {
	loc := s.ownerZone()
	now := s.clock().In(loc)
	at := time.Date(now.Year(), now.Month(), now.Day(), nightAt, 0, 0, 0, loc)
	return !now.Before(at) && now.Sub(at) < nightLasts
}

// RunNightly watches the clock until stop closes.
func (s *Server) RunNightly(stop <-chan struct{}) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { <-stop; cancel() }()
	for last := s.clock(); ; {
		next := nextFour(last, s.ownerZone()).Sub(last.Round(0)) // on the second at four
		if !s.pause(ctx, max(time.Millisecond, min(next, time.Minute))) {
			return
		}
		last = s.tick(ctx, last)
	}
}

// tick is one look at the clock. At four it updates; at any other time it only
// gets ready what the next night will need. It returns the time of its look.
func (s *Server) tick(ctx context.Context, last time.Time) time.Time {
	now := s.clock()
	if struckFour(last, now, s.ownerZone()) {
		s.night(ctx)
	} else if tag, _, _ := s.latestRelease(false); release.IsRelease(s.Version) && compareVersions(s.Version, tag) < 0 && failedUpdates(s.St)[0].Version != tag {
		s.getReady(tag)
	}
	return now
}

func (s *Server) night(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, nightLasts)
	defer cancel()
	res, err := s.rollOut(ctx, nightly)
	switch {
	case err != nil: // somebody is at it with the button
		log.Printf("nightly update: %v", err)
	case res.Version != "" && s.Restart != nil:
		s.Restart()
	}
}

// getReady fetches the new version and tries it in the background, once; after
// a failure again an hour later.
func (s *Server) getReady(tag string) {
	r := &s.roll
	if !r.prep.TryLock() {
		return
	}
	if r.ready == tag || s.clock().Sub(r.tried) < time.Hour {
		r.prep.Unlock()
		return
	}
	r.tried = s.clock()
	go func() {
		defer r.prep.Unlock()
		up, err := coremgr.Newest()
		if err == nil {
			_, err = up.Prepare()
		}
		if err != nil {
			log.Printf("update: getting %s ready: %v", tag, err)
			return
		}
		r.ready = up.Version
	}()
}
