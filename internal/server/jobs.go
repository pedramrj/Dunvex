package server

// The panel's periodic and background work, as jobs for the runner in
// internal/jobs (River on PostgreSQL). Without the runner the loops of old
// (RunBackups, RunISP, RunHealthChecks, the bot's ticker…) do the same work.

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/pedramrj/dunvex/internal/jobs"
	"github.com/pedramrj/dunvex/internal/selfupdate"
)

// nodeUpdateJob is a server to bring to the panel's version.
type nodeUpdateJob struct {
	Node int64  `json:"node"`
	Who  string `json:"who"`
}

// JobList is what the runner runs for this panel. tick is the bot's minute
// (nil without a bot).
func (s *Server) JobList(tick func()) ([]jobs.Periodic, []jobs.Task) {
	s.hookFilterHits()
	periodic := []jobs.Periodic{
		{Name: "backup.scheduled", Every: time.Minute, Timeout: 30 * time.Minute, Run: func(context.Context) error { return s.backups().Tick() }},
		{Name: "isp.file", Every: time.Minute, Run: func(context.Context) error { s.ISPTick(); return nil }},
		{Name: "health.check", Every: time.Minute, Timeout: 30 * time.Minute, Run: func(context.Context) error { s.HealthTick(); return nil }},
		{Name: "guard.lists", Every: time.Hour, RunOnStart: true, Run: func(context.Context) error { s.Mgr.GuardCheck(); return nil }},
		{Name: "series.minute", Every: time.Minute, Run: func(context.Context) error { return s.SeriesMinute() }},
		{Name: "series.prune", Every: 6 * time.Hour, RunOnStart: true, Run: func(context.Context) error { return s.St.PruneSeries() }},
		{Name: "pitr.schedule", Every: time.Hour, Timeout: 6 * time.Hour, RunOnStart: true, Run: s.PITRTick},
		{Name: "notify.tick", Every: time.Minute, Run: func(context.Context) error { s.NoticeTick(); return nil }},
	}
	if tick != nil {
		periodic = append(periodic, jobs.Periodic{Name: "bot.tick", Every: time.Minute, Run: func(context.Context) error { tick(); return nil }})
	}
	tasks := []jobs.Task{{
		Name: "pitr.backup", Attempts: 1, Timeout: 6 * time.Hour,
		Run: func(ctx context.Context, payload json.RawMessage) error {
			var j pitrBackupJob
			if err := json.Unmarshal(payload, &j); err != nil {
				return err
			}
			c, reason := s.pitrCluster()
			if reason != "" {
				return errors.New(reason)
			}
			err := s.pitrBackup(c, j.Type)
			if err != nil {
				s.St.Log("backup", "the %s point-in-time backup failed: %v", j.Type, err)
			}
			return err
		},
	}, {
		Name: "node.update", Attempts: 4, Timeout: oneLasts,
		Run: func(ctx context.Context, payload json.RawMessage) error {
			var j nodeUpdateJob
			if err := json.Unmarshal(payload, &j); err != nil {
				return err
			}
			n, err := s.St.NodeByID(j.Node)
			if err != nil {
				return nil // the server is gone: nothing to do
			}
			if v := s.viewNode(n, nil); v.Update == nil || v.Update.Newer {
				return nil // up to date by now
			}
			if failedUpdates(s.St)[n.ID].Version == s.Version {
				return nil // it was there meanwhile, and did not work
			}
			if err := selfupdate.Unproved(); err != nil {
				return err
			}
			res := s.updateAndProve(ctx, ctx, n, nil)
			if res.never() || res.open {
				return errors.New(res.Error) // tried again
			}
			s.report(j.Who, false, []nodeUpdateResult{res}, nil)
			return nil
		},
	}}
	return periodic, tasks
}

// SeriesMinute writes the minute's analytics series: traffic that the
// collector added up, users and devices online, and filter hits.
func (s *Server) SeriesMinute() error {
	now := time.Now()
	err := s.St.FlushSeries(false)
	devices := 0
	for _, n := range s.Mgr.DeviceCounts() {
		devices += n
	}
	if e := s.St.RecordOnline(now, len(s.Mgr.OnlineUsers(60)), devices); err == nil {
		err = e
	}
	s.snapshotTick(now) // the replay's picture of the hour, once an hour
	s.filterMu.Lock()
	hits := s.filterHits
	s.filterHits = nil
	s.filterMu.Unlock()
	if len(hits) > 0 {
		if e := s.St.RecordFilter(now, hits, nil); err == nil {
			err = e
		}
	}
	return err
}

// RunSeries writes the analytics series' minutes (and trims them, and takes
// the scheduled point-in-time backups) until stop closes, when there is no
// job runner to do it.
func (s *Server) RunSeries(stop <-chan struct{}) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	pruned := time.Time{}
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			s.SeriesMinute()
			if time.Since(pruned) > 6*time.Hour {
				s.St.PruneSeries()
				pruned = time.Now()
			}
			if time.Now().Minute() == 7 { // hourly: a point-in-time backup when one is due
				go s.PITRTick(context.Background())
			}
		}
	}
}
