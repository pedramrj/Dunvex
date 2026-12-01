package server

// GET /analytics/series and /analytics/top (docs/ANALYTICS.md): the time
// series and top lists, read from the store's series (TimescaleDB, or plain
// tables). A reseller gets their own users' traffic.

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/pedramrj/dunvex/internal/store"
)

func seriesQueryOf(r *http.Request) store.SeriesQuery {
	v := r.URL.Query()
	num := func(k string) int64 {
		n, _ := strconv.ParseInt(v.Get(k), 10, 64)
		return n
	}
	q := store.SeriesQuery{Metric: v.Get("metric"), By: v.Get("by"), ID: v.Get("id"), Bucket: v.Get("bucket"), From: num("from"), To: num("to")}
	if a := adminOf(r); a != nil && a.Role == store.RoleReseller {
		q.Owner = a.ID
	}
	return q
}

func seriesFail(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrBadQuery) {
		fail(w, 400, err.Error())
		return
	}
	fail(w, 500, err.Error())
}

func (s *Server) analyticsSeries(w http.ResponseWriter, r *http.Request) {
	q := seriesQueryOf(r)
	if err := q.Prepare(time.Now().Unix()); err != nil {
		seriesFail(w, err)
		return
	}
	pts, err := s.St.Series(r.Context(), q)
	if err != nil {
		seriesFail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"metric": q.Metric, "by": q.By, "id": q.ID, "bucket": q.Bucket, "from": q.From, "to": q.To, "points": pts})
}

func (s *Server) analyticsTop(w http.ResponseWriter, r *http.Request) {
	q := seriesQueryOf(r)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	rows, err := s.St.Top(r.Context(), q, limit)
	if err != nil {
		seriesFail(w, err)
		return
	}
	if q.To <= 0 {
		q.To = time.Now().Unix()
	}
	if q.From <= 0 {
		q.From = q.To - 86400
	}
	writeJSON(w, 200, map[string]any{"metric": q.Metric, "by": q.By, "from": q.From, "to": q.To, "rows": rows})
}

// seriesRetention reads or sets how long the series are kept (owner).
func (s *Server) seriesRetention(w http.ResponseWriter, r *http.Request) {
	days := func(k string, def int) int {
		n, err := strconv.Atoi(s.St.GetSetting(k, ""))
		if err != nil || n < 1 {
			return def
		}
		return n
	}
	if r.Method == http.MethodPut {
		var in struct{ Minutes, Hours, Days int }
		if err := readJSON(r, &in); err != nil {
			fail(w, 400, "bad JSON")
			return
		}
		if err := s.St.SetSeriesRetention(in.Minutes, in.Hours, in.Days); err != nil {
			fail(w, 400, err.Error())
			return
		}
		s.St.Log("settings", "%s set the analytics series to keep minutes %d, hours %d and days %d days", adminOf(r).Username, in.Minutes, in.Hours, in.Days)
	}
	writeJSON(w, 200, map[string]any{"minutes": days(store.KeySeriesMinuteDays, 7), "hours": days(store.KeySeriesHourDays, 90),
		"days": days(store.KeySeriesDayDays, 730), "timescale": s.St.Timescale()})
}
