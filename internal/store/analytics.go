package store

import (
	"fmt"
	"strings"
)

// Read-only queries for the Analytics page. They only read tables other parts
// of the store already keep (usage, isp_usage, orders, events, users) and use
// plain SQL (integer arithmetic, GROUP BY, placeholders), so they need nothing
// of their own from the database.

// Bucket is one time bucket of a series: t is its start (unix seconds).
type Bucket struct {
	T    int64 `json:"t"`
	Up   int64 `json:"up"`
	Down int64 `json:"down"`
}

// TrafficBuckets sums usage into buckets of step seconds (3600 or 86400)
// since `since`. off shifts the bucket edges to the viewer's clock (seconds
// east of UTC), so a day starts at the viewer's midnight. userID 0 = everyone.
func (s *Store) TrafficBuckets(userID, since, step, off int64) ([]Bucket, error) {
	if step < 3600 {
		step = 3600
	}
	q := `SELECT (hour*3600+?)/? AS b, COALESCE(SUM(up),0), COALESCE(SUM(down),0) FROM usage WHERE hour>=?`
	args := []any{off, step, since / 3600}
	if userID > 0 {
		q += ` AND user_id=?`
		args = append(args, userID)
	}
	rows, err := s.DB.Query(q+` GROUP BY b ORDER BY b`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Bucket{}
	for rows.Next() {
		var b Bucket
		if err := rows.Scan(&b.T, &b.Up, &b.Down); err != nil {
			return nil, err
		}
		b.T = b.T*step - off
		out = append(out, b)
	}
	return out, rows.Err()
}

// Count is one bucket of a count.
type Count struct {
	T int64 `json:"t"`
	N int64 `json:"n"`
}

// ActiveUsers counts the users with any traffic in each bucket.
func (s *Store) ActiveUsers(since, step, off int64) ([]Count, error) {
	if step < 3600 {
		step = 3600
	}
	rows, err := s.DB.Query(`SELECT (hour*3600+?)/? AS b, COUNT(DISTINCT user_id) FROM usage
		WHERE hour>=? AND up+down>0 GROUP BY b ORDER BY b`, off, step, since/3600)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Count{}
	for rows.Next() {
		var c Count
		if err := rows.Scan(&c.T, &c.N); err != nil {
			return nil, err
		}
		c.T = c.T*step - off
		out = append(out, c)
	}
	return out, rows.Err()
}

// HourWeek is the traffic of one weekday and hour of the viewer's clock
// (dow 0 = Sunday).
type HourWeek struct {
	Dow   int   `json:"dow"`
	Hour  int   `json:"hour"`
	Bytes int64 `json:"bytes"`
}

// TrafficByHourOfWeek folds the usage since `since` onto one week.
func (s *Store) TrafficByHourOfWeek(since, off int64) ([]HourWeek, error) {
	// 1 January 1970 was a Thursday: day index 0 is weekday 4
	rows, err := s.DB.Query(`SELECT ((hour*3600+?)/86400+4)%7 AS dw, ((hour*3600+?)%86400)/3600 AS hh,
		COALESCE(SUM(up+down),0) FROM usage WHERE hour>=? GROUP BY dw, hh`, off, off, since/3600)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HourWeek{}
	for rows.Next() {
		var h HourWeek
		if err := rows.Scan(&h.Dow, &h.Hour, &h.Bytes); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// UserTotal is one user's traffic in a period.
type UserTotal struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Up    int64  `json:"up"`
	Down  int64  `json:"down"`
	Hours int64  `json:"hours"` // hours with traffic
}

// UserTotals ranks users by traffic since `since` (limit 0 = all).
func (s *Store) UserTotals(since int64, limit int) ([]UserTotal, error) {
	q := `SELECT u.id, u.name, COALESCE(SUM(g.up),0) AS su, COALESCE(SUM(g.down),0) AS sd, COUNT(*) FROM usage g
		JOIN users u ON u.id=g.user_id WHERE g.hour>=? GROUP BY u.id, u.name ORDER BY SUM(g.up)+SUM(g.down) DESC`
	args := []any{since / 3600}
	if limit > 0 {
		q += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []UserTotal{}
	for rows.Next() {
		var t UserTotal
		if err := rows.Scan(&t.ID, &t.Name, &t.Up, &t.Down, &t.Hours); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ISPFilter narrows operator stats; zero fields match everything.
type ISPFilter struct {
	ASN      uint32
	CC       string
	Inbound  int64
	Inbounds []int64 // any of these (a server's protocols)
	Via      int64   // -1: straight only
	Who      string
}

func (f ISPFilter) where(since int64) (string, []any) {
	w := []string{"day>=?"}
	args := []any{since}
	if f.ASN > 0 {
		w, args = append(w, "asn=?"), append(args, f.ASN)
	}
	if f.CC != "" {
		w, args = append(w, "cc=?"), append(args, f.CC)
	}
	if f.Inbound > 0 {
		w, args = append(w, "inbound_id=?"), append(args, f.Inbound)
	}
	if len(f.Inbounds) > 0 {
		marks := strings.TrimSuffix(strings.Repeat("?,", len(f.Inbounds)), ",")
		w = append(w, "inbound_id IN ("+marks+")")
		for _, id := range f.Inbounds {
			args = append(args, id)
		}
	}
	switch {
	case f.Via > 0:
		w, args = append(w, "via=?"), append(args, f.Via)
	case f.Via < 0:
		w = append(w, "via=0")
	}
	if f.Who != "" {
		w, args = append(w, "who=?"), append(args, f.Who)
	}
	return " WHERE " + strings.Join(w, " AND "), args
}

// ISPPart is one slice of operator stats: Key is the inbound, ASN, country,
// relay, "who" or day it is grouped by.
type ISPPart struct {
	Key   string `json:"key"`
	CC    string `json:"cc,omitempty"`
	Bytes int64  `json:"bytes"`
	Who   int64  `json:"users"`
}

var ispGroups = map[string]string{
	"inbound": "inbound_id", "asn": "asn", "cc": "cc", "via": "via", "who": "who", "day": "day",
}

// ISPBreakdown sums operator stats since `since` (a day number), grouped by
// one of inbound, asn, cc, via, who or day, the biggest first (day: in order).
func (s *Store) ISPBreakdown(since int64, f ISPFilter, by string, limit int) ([]ISPPart, error) {
	col, ok := ispGroups[by]
	if !ok {
		return nil, fmt.Errorf("unknown grouping %q", by)
	}
	where, args := f.where(since)
	q := `SELECT ` + col + `, MAX(cc), COALESCE(SUM(bytes),0) AS b, COUNT(DISTINCT who) FROM isp_usage` + where + ` GROUP BY ` + col
	if by == "day" {
		q += ` ORDER BY ` + col
	} else {
		q += ` ORDER BY b DESC`
	}
	if limit > 0 {
		q += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ISPPart{}
	for rows.Next() {
		var p ISPPart
		var key any
		if err := rows.Scan(&key, &p.CC, &p.Bytes, &p.Who); err != nil {
			return nil, err
		}
		switch v := key.(type) {
		case []byte:
			p.Key = string(v)
		default:
			p.Key = fmt.Sprint(v)
		}
		if by == "cc" {
			p.CC = p.Key
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// EventCount is how many events of a kind fell on one day bucket.
type EventCount struct {
	T    int64  `json:"t"`
	Kind string `json:"kind"`
	N    int64  `json:"n"`
}

// EventCounts counts events by kind and day since `since`; match narrows to
// messages containing it (case as stored).
func (s *Store) EventCounts(since, off int64, match string) ([]EventCount, error) {
	q := `SELECT (at+?)/86400 AS d, kind, COUNT(*) FROM events WHERE at>=?`
	args := []any{off, since}
	if match != "" {
		q += ` AND message LIKE ?`
		args = append(args, "%"+match+"%")
	}
	rows, err := s.DB.Query(q+` GROUP BY d, kind ORDER BY d`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []EventCount{}
	for rows.Next() {
		var e EventCount
		if err := rows.Scan(&e.T, &e.Kind, &e.N); err != nil {
			return nil, err
		}
		e.T = e.T*86400 - off
		out = append(out, e)
	}
	return out, rows.Err()
}

// EventsSince lists the events since `since` whose message contains match,
// newest first.
func (s *Store) EventsSince(since int64, kind, match string, limit int) ([]Event, error) {
	q := `SELECT id, at, kind, message FROM events WHERE at>=?`
	args := []any{since}
	if kind != "" {
		q, args = q+` AND kind=?`, append(args, kind)
	}
	if match != "" {
		q, args = q+` AND message LIKE ?`, append(args, "%"+match+"%")
	}
	if limit <= 0 || limit > 2000 {
		limit = 500
	}
	rows, err := s.DB.Query(q+` ORDER BY id DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		var e Event
		if err := rows.Scan(&e.ID, &e.At, &e.Kind, &e.Message); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// OrdersSince lists every order created since `since` (for sales stats).
func (s *Store) OrdersSince(since int64) ([]*Order, error) {
	rows, err := s.DB.Query(`SELECT `+orderCols+` FROM orders WHERE created_at>=? OR paid_at>=? ORDER BY id`, since, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Order{}
	for rows.Next() {
		o, err := scanOrder(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// DistinctUsers counts the users with any traffic in [since, until).
func (s *Store) DistinctUsers(since, until int64) int64 {
	var n int64
	s.DB.QueryRow(`SELECT COUNT(DISTINCT user_id) FROM usage WHERE hour>=? AND hour<? AND up+down>0`,
		since/3600, (until+3599)/3600).Scan(&n)
	return n
}
