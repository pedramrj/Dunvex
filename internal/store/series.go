package store

// Time series for the panel's charts (docs/ANALYTICS.md). Every metric has a
// per-minute table (<name>_1m) and hourly and daily rollups (<name>_1h,
// <name>_1d) of the same columns. With TimescaleDB the minute tables are
// hypertables (compressed after two days, dropped after the retention) and the
// rollups are continuous aggregates (hourly from the minutes, daily from the
// hours); without it they are plain tables, kept up to date as rows are
// written and trimmed by PruneSeries. Series and Top read them the same way
// either way.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Series retention settings (days), the owner's to change.
const (
	KeySeriesMinuteDays = "series_keep_minutes" // per-minute rows (default 7)
	KeySeriesHourDays   = "series_keep_hours"   // hourly rows (default 90)
	KeySeriesDayDays    = "series_keep_days"    // daily rows (default 730)
)

// a metric: its minute table's columns after ts, and how its rollups add up
type metric struct {
	name string
	keys []string // dimensions (part of the primary key)
	vals []string // values
	agg  []string // per value: sum, or max (a level, like users online)
}

var metrics = []metric{
	{"traffic_user", []string{"user_id", "node_id"}, []string{"up", "down"}, []string{"sum", "sum"}},
	{"traffic_inbound", []string{"inbound_id", "node_id"}, []string{"up", "down"}, []string{"sum", "sum"}},
	{"traffic_isp", []string{"asn", "cc", "inbound_id", "via"}, []string{"bytes"}, []string{"sum"}},
	{"online", nil, []string{"users", "devices"}, []string{"max", "max"}},
	{"health", []string{"inbound_id"}, []string{"ok", "fail", "latency_sum", "latency_n"}, []string{"sum", "sum", "sum", "sum"}},
	{"filter", []string{"category"}, []string{"hits", "users"}, []string{"sum", "max"}},
}

func colType(c string) string {
	if c == "cc" || c == "category" {
		return "TEXT NOT NULL DEFAULT ''"
	}
	return "BIGINT NOT NULL DEFAULT 0"
}

func (m metric) createTable(name string) string {
	cols := []string{"ts TIMESTAMPTZ NOT NULL"}
	for _, c := range append(append([]string{}, m.keys...), m.vals...) {
		cols = append(cols, c+" "+colType(c))
	}
	pk := append([]string{"ts"}, m.keys...)
	return fmt.Sprintf("CREATE TABLE IF NOT EXISTS %s (%s, PRIMARY KEY (%s))", name, strings.Join(cols, ", "), strings.Join(pk, ", "))
}

// Timescale says whether the series run on TimescaleDB (else plain tables).
func (s *Store) Timescale() bool { return s.timescale }

// sqlRunner is a connection or a transaction.
type sqlRunner interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// migrateSeries makes the series tables. TimescaleDB is used when its full
// build (the Timescale License: compression, continuous aggregates and
// policies) is in the database, put there by the installer as a superuser, or
// can be created here. The first time, its tables are made in one transaction:
// when anything fails, the series use plain tables instead. The tables keep
// the choice (a hypertable or not): they never change kind.
func (s *Store) migrateSeries(ctx context.Context, conn *sql.Conn) error {
	mode := seriesEngine(ctx, conn)
	if mode == "" {
		mode = "plain"
		if s.timescaleReady(ctx, conn) {
			tx, err := conn.BeginTx(ctx, nil)
			for i := 0; err == nil && i < len(metrics); i++ {
				if _, err = tx.ExecContext(ctx, metrics[i].createTable(metrics[i].name+"_1m")); err == nil {
					err = s.timescaleMetric(ctx, tx, metrics[i])
				}
			}
			if err == nil {
				err = tx.Commit()
			} else if tx != nil {
				tx.Rollback()
			}
			if err == nil {
				mode = "timescale"
			} else {
				log.Printf("analytics series: TimescaleDB could not be set up (%v); plain tables are used", err)
			}
		}
	}
	s.timescale = mode == "timescale"
	for _, m := range metrics {
		if _, err := conn.ExecContext(ctx, m.createTable(m.name+"_1m")); err != nil {
			return fmt.Errorf("series %s: %w", m.name, err)
		}
		if !s.timescale {
			for _, suf := range []string{"_1h", "_1d"} {
				if _, err := conn.ExecContext(ctx, m.createTable(m.name+suf)); err != nil {
					return fmt.Errorf("series %s: %w", m.name, err)
				}
			}
			continue
		}
		if err := s.timescaleMetric(ctx, conn, m); err != nil {
			return fmt.Errorf("series %s (TimescaleDB): %w", m.name, err)
		}
	}
	return nil
}

// seriesEngine is what the series tables are: "timescale" (hypertables),
// "plain", or "" before they exist.
func seriesEngine(ctx context.Context, conn sqlRunner) string {
	var exists, ext bool
	conn.QueryRowContext(ctx, `SELECT to_regclass('traffic_user_1m') IS NOT NULL,
		EXISTS(SELECT FROM pg_extension WHERE extname = 'timescaledb')`).Scan(&exists, &ext)
	if !exists {
		return ""
	}
	var hyper bool
	if ext {
		conn.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM timescaledb_information.hypertables WHERE hypertable_name = 'traffic_user_1m')`).Scan(&hyper)
	}
	if hyper {
		return "timescale"
	}
	return "plain"
}

// What asks for the extension and what makes it; a test has its own.
var (
	timescaleAsk = `SELECT EXISTS(SELECT FROM pg_extension WHERE extname = 'timescaledb'),
		EXISTS(SELECT FROM pg_available_extensions WHERE name = 'timescaledb')`
	timescaleMake = `CREATE EXTENSION IF NOT EXISTS timescaledb`
)

// timescaleReady: the timescaledb extension is in the database (created now
// when it can be) and is the full build, not the Apache-only one.
func (s *Store) timescaleReady(ctx context.Context, conn *sql.Conn) bool {
	var have, avail bool
	conn.QueryRowContext(ctx, timescaleAsk).Scan(&have, &avail)
	if !have && avail {
		// on a connection of its own: where the library is installed but not loaded
		// at start, PostgreSQL ends the one that asks for it
		_, err := s.DB.ExecContext(ctx, timescaleMake)
		have = err == nil
	}
	if !have {
		return false
	}
	var license string
	conn.QueryRowContext(ctx, `SELECT coalesce(current_setting('timescaledb.license', true), '')`).Scan(&license)
	return license == "timescale"
}

func (s *Store) timescaleMetric(ctx context.Context, conn sqlRunner, m metric) error {
	raw := m.name + "_1m"
	exec := func(q string) error {
		_, err := conn.ExecContext(ctx, q)
		return err
	}
	if err := exec(fmt.Sprintf(`SELECT create_hypertable('%s', 'ts', chunk_time_interval => INTERVAL '1 day', if_not_exists => TRUE, migrate_data => TRUE)`, raw)); err != nil {
		return err
	}
	view := func(name, from, bucket string, ofAggregate bool) string {
		sel := []string{fmt.Sprintf("time_bucket('%s', ts) AS ts", bucket)}
		sel = append(sel, m.keys...)
		for i, v := range m.vals {
			sel = append(sel, fmt.Sprintf("%s(%s) AS %s", m.agg[i], v, v))
		}
		group := []string{"1"}
		for i := range m.keys {
			group = append(group, strconv.Itoa(i+2))
		}
		_ = ofAggregate
		return fmt.Sprintf(`CREATE MATERIALIZED VIEW IF NOT EXISTS %s WITH (timescaledb.continuous, timescaledb.materialized_only = false) AS
			SELECT %s FROM %s GROUP BY %s WITH NO DATA`, name, strings.Join(sel, ", "), from, strings.Join(group, ", "))
	}
	if err := exec(view(m.name+"_1h", raw, "1 hour", false)); err != nil {
		return err
	}
	if err := exec(view(m.name+"_1d", m.name+"_1h", "1 day", true)); err != nil {
		return err
	}
	segment := ""
	if len(m.keys) > 0 {
		segment = fmt.Sprintf(", timescaledb.compress_segmentby = '%s'", m.keys[0])
	}
	for _, q := range []string{
		fmt.Sprintf(`SELECT add_continuous_aggregate_policy('%s_1h', start_offset => INTERVAL '3 hours', end_offset => INTERVAL '1 minute', schedule_interval => INTERVAL '5 minutes', if_not_exists => TRUE)`, m.name),
		fmt.Sprintf(`SELECT add_continuous_aggregate_policy('%s_1d', start_offset => INTERVAL '3 days', end_offset => INTERVAL '1 hour', schedule_interval => INTERVAL '1 hour', if_not_exists => TRUE)`, m.name),
	} {
		if err := exec(q); err != nil {
			return err
		}
	}
	// compression: set once (it cannot change once chunks are compressed)
	var on bool
	conn.QueryRowContext(ctx, `SELECT compression_enabled FROM timescaledb_information.hypertables WHERE hypertable_name = ?`, raw).Scan(&on)
	if !on {
		if err := exec(fmt.Sprintf(`ALTER TABLE %s SET (timescaledb.compress, timescaledb.compress_orderby = 'ts DESC'%s)`, raw, segment)); err != nil {
			return err
		}
	}
	if err := exec(fmt.Sprintf(`SELECT add_compression_policy('%s', INTERVAL '2 days', if_not_exists => TRUE)`, raw)); err != nil {
		return err
	}
	return s.applyRetention(ctx, conn, m)
}

// seriesDays is the retention the owner set (or the default) for a rollup.
func (s *Store) seriesDays(suffix string) int {
	key, def := KeySeriesMinuteDays, 7
	switch suffix {
	case "_1h":
		key, def = KeySeriesHourDays, 90
	case "_1d":
		key, def = KeySeriesDayDays, 730
	}
	if n, err := strconv.Atoi(s.GetSetting(key, "")); err == nil && n >= 1 && n <= 3650 {
		return n
	}
	return def
}

func (s *Store) applyRetention(ctx context.Context, conn sqlRunner, m metric) error {
	for _, suf := range []string{"_1m", "_1h", "_1d"} {
		name := m.name + suf
		conn.ExecContext(ctx, fmt.Sprintf(`SELECT remove_retention_policy('%s', if_exists => TRUE)`, name))
		if _, err := conn.ExecContext(ctx, fmt.Sprintf(`SELECT add_retention_policy('%s', INTERVAL '%d days', if_not_exists => TRUE)`, name, s.seriesDays(suf))); err != nil {
			return err
		}
	}
	return nil
}

// SetSeriesRetention keeps minutes, hours and days of series for the days given.
func (s *Store) SetSeriesRetention(minuteDays, hourDays, dayDays int) error {
	if hourDays < 4 { // the daily rollup is refreshed from the last 3 days of hours
		return fmt.Errorf("keep the hourly series at least 4 days, not %d", hourDays)
	}
	for _, kv := range [][2]any{{KeySeriesMinuteDays, minuteDays}, {KeySeriesHourDays, hourDays}, {KeySeriesDayDays, dayDays}} {
		if n := kv[1].(int); n < 1 || n > 3650 {
			return fmt.Errorf("keep series 1 to 3650 days, not %d", n)
		}
		if err := s.SetSetting(kv[0].(string), strconv.Itoa(kv[1].(int))); err != nil {
			return err
		}
	}
	if !s.timescale {
		return nil
	}
	ctx := context.Background()
	conn, err := s.DB.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	for _, m := range metrics {
		if err := s.applyRetention(ctx, conn, m); err != nil {
			return err
		}
	}
	return nil
}

// RefreshSeries brings the hourly and daily rollups up to date now
// (TimescaleDB refreshes them on its own every 5 minutes and every hour;
// plain tables are always up to date).
func (s *Store) RefreshSeries(ctx context.Context) error {
	if !s.timescale {
		return nil
	}
	for _, m := range metrics {
		for _, suf := range []string{"_1h", "_1d"} {
			if _, err := s.DB.ExecContext(ctx, fmt.Sprintf(`CALL refresh_continuous_aggregate('%s%s', NULL, NULL)`, m.name, suf)); err != nil {
				return fmt.Errorf("refreshing %s%s: %w", m.name, suf, err)
			}
		}
	}
	return nil
}

// PruneSeries drops rows past their retention (plain tables; TimescaleDB does
// it with its policies).
func (s *Store) PruneSeries() error {
	if s.timescale {
		return nil
	}
	for _, m := range metrics {
		for _, suf := range []string{"_1m", "_1h", "_1d"} {
			if _, err := s.DB.Exec(fmt.Sprintf(`DELETE FROM %s%s WHERE ts < now() - make_interval(days => ?)`, m.name, suf), s.seriesDays(suf)); err != nil {
				return err
			}
		}
	}
	return nil
}

// ---------------------------------------------------------------- writing

type seriesKey struct {
	minute int64
	id     int64 // user or inbound
	node   int64
}

// seriesBuf adds up a minute's traffic in memory: the collector runs every few
// seconds, the series keep minutes.
type seriesBuf struct {
	mu      sync.Mutex
	users   map[seriesKey]Traffic
	inbound map[seriesKey]Traffic
}

func (b *seriesBuf) add(now time.Time, node int64, users, inbounds map[int64]Traffic) {
	minute := now.Unix() / 60 * 60
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.users == nil {
		b.users, b.inbound = map[seriesKey]Traffic{}, map[seriesKey]Traffic{}
	}
	for id, t := range users {
		if t.Up != 0 || t.Down != 0 {
			k := seriesKey{minute, id, node}
			x := b.users[k]
			b.users[k] = Traffic{x.Up + t.Up, x.Down + t.Down}
		}
	}
	for id, t := range inbounds {
		if t.Up != 0 || t.Down != 0 {
			k := seriesKey{minute, id, node}
			x := b.inbound[k]
			b.inbound[k] = Traffic{x.Up + t.Up, x.Down + t.Down}
		}
	}
}

// take removes the minutes before `before` (all with before 0).
func (b *seriesBuf) take(before int64) (users, inbounds map[seriesKey]Traffic) {
	b.mu.Lock()
	defer b.mu.Unlock()
	users, inbounds = map[seriesKey]Traffic{}, map[seriesKey]Traffic{}
	for k, v := range b.users {
		if before == 0 || k.minute < before {
			users[k] = v
			delete(b.users, k)
		}
	}
	for k, v := range b.inbound {
		if before == 0 || k.minute < before {
			inbounds[k] = v
			delete(b.inbound, k)
		}
	}
	return
}

// FlushSeries writes the traffic of the minutes that ended (all of it with
// all) into the series. The collector calls it as minutes pass; a periodic
// job and Close make sure nothing waits long.
func (s *Store) FlushSeries(all bool) error {
	before := time.Now().Unix() / 60 * 60
	if all {
		before = 0
	}
	users, inbounds := s.series.take(before)
	if len(users) == 0 && len(inbounds) == 0 {
		return nil
	}
	rowsOf := func(m map[seriesKey]Traffic) [][]any {
		keys := make([]seriesKey, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			a, b := keys[i], keys[j]
			return a.minute < b.minute || a.minute == b.minute && (a.id < b.id || a.id == b.id && a.node < b.node)
		})
		out := make([][]any, 0, len(keys))
		for _, k := range keys {
			out = append(out, []any{time.Unix(k.minute, 0).UTC(), k.id, k.node, m[k].Up, m[k].Down})
		}
		return out
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := s.writeSeries(tx, metrics[0], rowsOf(users)); err != nil {
		return err
	}
	if err := s.writeSeries(tx, metrics[1], rowsOf(inbounds)); err != nil {
		return err
	}
	return tx.Commit()
}

// writeSeries adds rows (ts, keys…, values…) to a metric's minutes, and in
// plain mode to its hours and days too.
func (s *Store) writeSeries(tx *sql.Tx, m metric, rows [][]any) error {
	if len(rows) == 0 {
		return nil
	}
	cols := append(append([]string{"ts"}, m.keys...), m.vals...)
	conflict := func(table string) string {
		var set []string
		for i, v := range m.vals {
			if m.agg[i] == "max" {
				set = append(set, fmt.Sprintf("%s = GREATEST(%s.%s, excluded.%s)", v, table, v, v))
			} else {
				set = append(set, fmt.Sprintf("%s = %s.%s + excluded.%s", v, table, v, v))
			}
		}
		return fmt.Sprintf("ON CONFLICT(%s) DO UPDATE SET %s", strings.Join(append([]string{"ts"}, m.keys...), ", "), strings.Join(set, ", "))
	}
	tables := []string{m.name + "_1m"}
	if !s.timescale {
		tables = append(tables, m.name+"_1h", m.name+"_1d")
	}
	for _, table := range tables {
		list := rows
		if table != m.name+"_1m" { // the same rows, at the hour's or the day's start (rows of one bucket add up first)
			unit := time.Hour
			if strings.HasSuffix(table, "_1d") {
				unit = 24 * time.Hour
			}
			list = rollup(m, rows, unit)
		}
		if err := upsertRows(tx, "INSERT INTO "+table+" ("+strings.Join(cols, ", ")+")", list, conflict(table)); err != nil {
			return err
		}
	}
	return nil
}

// rollup puts rows into buckets of unit (UTC), adding up (or taking the
// largest of) the rows that land in the same bucket with the same keys.
func rollup(m metric, rows [][]any, unit time.Duration) [][]any {
	type acc struct {
		row []any
	}
	idx := map[string]*acc{}
	var order []string
	for _, r := range rows {
		ts := r[0].(time.Time).Truncate(unit)
		key := fmt.Sprint(append([]any{ts.Unix()}, r[1:1+len(m.keys)]...)...)
		a, ok := idx[key]
		if !ok {
			row := append([]any{ts}, r[1:]...)
			idx[key], order = &acc{row}, append(order, key)
			continue
		}
		for i := range m.vals {
			j := 1 + len(m.keys) + i
			x, y := a.row[j].(int64), r[j].(int64)
			if m.agg[i] == "max" {
				a.row[j] = max(x, y)
			} else {
				a.row[j] = x + y
			}
		}
	}
	out := make([][]any, 0, len(order))
	for _, k := range order {
		out = append(out, idx[k].row)
	}
	return out
}

func (s *Store) writeSeriesNow(m metric, rows [][]any) error {
	if len(rows) == 0 {
		return nil
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := s.writeSeries(tx, m, rows); err != nil {
		return err
	}
	return tx.Commit()
}

// RecordOnline keeps how many users (and their devices) were online in a minute.
func (s *Store) RecordOnline(at time.Time, users, devices int) error {
	return s.writeSeriesNow(metrics[3], [][]any{{at.Truncate(time.Minute).UTC(), int64(users), int64(devices)}})
}

// HealthPoint is one config check's result.
type HealthPoint struct {
	InboundID int64
	OK        bool
	LatencyMs int64
}

// RecordHealth keeps a round of config checks.
func (s *Store) RecordHealth(at time.Time, list []HealthPoint) error {
	sum := map[int64][]int64{} // inbound → ok, fail, latency sum, latency n
	var ids []int64
	for _, h := range list {
		v, ok := sum[h.InboundID]
		if !ok {
			v, ids = make([]int64, 4), append(ids, h.InboundID)
			sum[h.InboundID] = v
		}
		if h.OK {
			v[0]++
			v[2] += h.LatencyMs
			v[3]++
		} else {
			v[1]++
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	ts := at.Truncate(time.Minute).UTC()
	rows := make([][]any, 0, len(ids))
	for _, id := range ids {
		v := sum[id]
		rows = append(rows, []any{ts, id, v[0], v[1], v[2], v[3]})
	}
	return s.writeSeriesNow(metrics[4], rows)
}

// RecordFilter keeps a minute's filter hits by category (users: distinct
// users who hit one, 0 when unknown).
func (s *Store) RecordFilter(at time.Time, hits map[string]int64, users map[string]int64) error {
	var cats []string
	for c := range hits {
		cats = append(cats, c)
	}
	sort.Strings(cats)
	ts := at.Truncate(time.Minute).UTC()
	rows := make([][]any, 0, len(cats))
	for _, c := range cats {
		rows = append(rows, []any{ts, c, hits[c], users[c]})
	}
	return s.writeSeriesNow(metrics[5], rows)
}

// recordISP keeps a minute of operator traffic (called with AddISPUsage's rows).
func (s *Store) recordISP(tx *sql.Tx, at time.Time, rows []ISPRow) error {
	type k struct {
		asn          int64
		cc           string
		inbound, via int64
	}
	sum := map[k]int64{}
	var order []k
	for _, r := range rows {
		key := k{int64(r.ASN), r.CC, r.Inbound, r.Via}
		if _, ok := sum[key]; !ok {
			order = append(order, key)
		}
		sum[key] += r.Bytes
	}
	ts := at.Truncate(time.Minute).UTC()
	list := make([][]any, 0, len(order))
	for _, x := range order {
		list = append(list, []any{ts, x.asn, x.cc, x.inbound, x.via, sum[x]})
	}
	return s.writeSeries(tx, metrics[2], list)
}

// ---------------------------------------------------------------- reading

// SeriesQuery picks a series (docs/ANALYTICS.md).
type SeriesQuery struct {
	Metric string // traffic, online, health, filter
	By     string // total, user, node, inbound, path, operator, country
	ID     string
	Bucket string // minute, hour, day ("" = chosen from the range)
	From   int64
	To     int64
	Owner  int64 // a reseller: only their users (0 = everyone)
}

// SeriesPoint is one bucket; only its metric's fields are set.
type SeriesPoint struct {
	T         int64 `json:"t"`
	Up        int64 `json:"up,omitempty"`
	Down      int64 `json:"down,omitempty"`
	Total     int64 `json:"total,omitempty"` // traffic: up + down (operators, countries and paths count only this)
	Users     int64 `json:"users,omitempty"`
	Devices   int64 `json:"devices,omitempty"`
	OK        int64 `json:"ok,omitempty"`
	Fail      int64 `json:"fail,omitempty"`
	LatencyMs int64 `json:"latencyMs,omitempty"` // the average of the successful checks
	Hits      int64 `json:"hits,omitempty"`
}

// TopRow is one row of a top list.
type TopRow struct {
	Key       string `json:"key"`
	Label     string `json:"label"`
	Up        int64  `json:"up,omitempty"`
	Down      int64  `json:"down,omitempty"`
	Total     int64  `json:"total,omitempty"`
	Hits      int64  `json:"hits,omitempty"`
	OK        int64  `json:"ok,omitempty"`
	Fail      int64  `json:"fail,omitempty"`
	LatencyMs int64  `json:"latencyMs,omitempty"`
}

// ErrBadQuery is a series or top query that cannot be answered as asked.
var ErrBadQuery = errors.New("bad analytics query")

func badQuery(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrBadQuery, fmt.Sprintf(format, args...))
}

// bucketStart is the start of the bucket a moment falls in (UTC, as
// time_bucket and the plain rollups align them): a range reads every bucket
// it touches, the one it starts in too.
func bucketStart(unix int64, bucket string) int64 {
	size := map[string]int64{"minute": 60, "hour": 3600, "day": 86400}[bucket]
	if size == 0 {
		return unix
	}
	return unix - ((unix%size)+size)%size
}

// Prepare fills the defaults (the last day, a bucket that fits the range)
// and checks the query; Series does the same, this shows the result.
func (q *SeriesQuery) Prepare(now int64) error { return q.normalize(now) }

// normalize fills the defaults and checks the range against the bucket.
func (q *SeriesQuery) normalize(now int64) error {
	if q.To <= 0 {
		q.To = now
	}
	if q.From <= 0 {
		q.From = q.To - 86400
	}
	if q.From >= q.To {
		return badQuery("from must be before to")
	}
	if q.Metric == "" {
		q.Metric = "traffic"
	}
	if q.By == "" {
		q.By = "total"
	}
	span := q.To - q.From
	if q.Bucket == "" {
		switch {
		case span <= 48*3600:
			q.Bucket = "minute"
			if span > 6*3600 {
				q.Bucket = "hour"
			}
		case span <= 90*86400:
			q.Bucket = "hour"
		default:
			q.Bucket = "day"
		}
	}
	switch q.Bucket {
	case "minute":
		if span > 48*3600 {
			return badQuery("minute buckets go up to 48 hours")
		}
	case "hour":
		if span > 90*86400 {
			return badQuery("hour buckets go up to 90 days")
		}
	case "day":
	default:
		return badQuery("bucket is minute, hour or day")
	}
	if q.By != "total" && q.ID == "" {
		return badQuery("id is needed for by=%s", q.By)
	}
	if q.Owner != 0 && !(q.Metric == "traffic" && (q.By == "total" || q.By == "user" || q.By == "node")) {
		return badQuery("a reseller sees traffic of their users only (by total, user or node)")
	}
	return nil
}

func suffix(bucket string) string {
	switch bucket {
	case "minute":
		return "_1m"
	case "hour":
		return "_1h"
	}
	return "_1d"
}

// seriesSource is the table, the dimension condition and the value columns of a query.
func seriesSource(q SeriesQuery) (table string, cond string, args []any, sel string, err error) {
	suf := suffix(q.Bucket)
	id := q.ID
	num := func() (int64, error) {
		n, e := strconv.ParseInt(id, 10, 64)
		if e != nil {
			return 0, badQuery("id %q is not a number", id)
		}
		return n, nil
	}
	switch q.Metric {
	case "traffic":
		sel = "SUM(up), SUM(down), SUM(up + down)"
		switch q.By {
		case "total", "user", "node":
			table = "traffic_user" + suf
			if q.By != "total" {
				n, e := num()
				if e != nil {
					return "", "", nil, "", e
				}
				col := map[string]string{"user": "user_id", "node": "node_id"}[q.By]
				cond, args = " AND "+col+" = ?", []any{n}
			}
			if q.Owner != 0 {
				cond += " AND user_id IN (SELECT id FROM users WHERE owner_id = ?)"
				args = append(args, q.Owner)
			}
		case "inbound":
			n, e := num()
			if e != nil {
				return "", "", nil, "", e
			}
			table, cond, args = "traffic_inbound"+suf, " AND inbound_id = ?", []any{n}
		case "path", "operator", "country":
			table, sel = "traffic_isp"+suf, "0, 0, SUM(bytes)"
			switch q.By {
			case "path":
				via := int64(0)
				if id != "direct" {
					v, e := strconv.ParseInt(strings.TrimPrefix(id, "relay:"), 10, 64)
					if e != nil {
						return "", "", nil, "", badQuery("path is direct or relay:<id>")
					}
					via = v
				}
				cond, args = " AND via = ?", []any{via}
			case "operator":
				n, e := num()
				if e != nil {
					return "", "", nil, "", e
				}
				cond, args = " AND asn = ?", []any{n}
			default:
				cond, args = " AND cc = ?", []any{strings.ToUpper(id)}
			}
		default:
			return "", "", nil, "", badQuery("by is total, user, node, inbound, path, operator or country")
		}
	case "online":
		if q.By != "total" {
			return "", "", nil, "", badQuery("online is by total only")
		}
		table, sel = "online"+suf, "MAX(users), MAX(devices)"
	case "health":
		table, sel = "health"+suf, "SUM(ok), SUM(fail), COALESCE(ROUND(SUM(latency_sum) / NULLIF(SUM(latency_n), 0)), 0)::bigint"
		switch q.By {
		case "total":
		case "inbound":
			n, e := num()
			if e != nil {
				return "", "", nil, "", e
			}
			cond, args = " AND inbound_id = ?", []any{n}
		default:
			return "", "", nil, "", badQuery("health is by total or inbound")
		}
	case "filter":
		if q.By != "total" {
			return "", "", nil, "", badQuery("filter is by total only (top lists it by category)")
		}
		table, sel = "filter"+suf, "SUM(hits), MAX(users)"
	default:
		return "", "", nil, "", badQuery("metric is traffic, online, health or filter")
	}
	return table, cond, args, sel, nil
}

// Series is a metric over time, one point per bucket with data.
func (s *Store) Series(ctx context.Context, q SeriesQuery) ([]SeriesPoint, error) {
	if err := q.normalize(time.Now().Unix()); err != nil {
		return nil, err
	}
	table, cond, args, sel, err := seriesSource(q)
	if err != nil {
		return nil, err
	}
	all := append([]any{time.Unix(bucketStart(q.From, q.Bucket), 0).UTC(), time.Unix(q.To, 0).UTC()}, args...)
	rows, err := s.DB.QueryContext(ctx, `SELECT EXTRACT(EPOCH FROM ts)::bigint, `+sel+` FROM `+table+
		` WHERE ts >= ? AND ts < ?`+cond+` GROUP BY ts ORDER BY ts`, all...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SeriesPoint{}
	for rows.Next() {
		var p SeriesPoint
		var a, b, c int64
		dest := []any{&p.T, &a, &b}
		if q.Metric == "traffic" || q.Metric == "health" {
			dest = append(dest, &c)
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		switch q.Metric {
		case "traffic":
			p.Up, p.Down, p.Total = a, b, c
		case "online":
			p.Users, p.Devices = a, b
		case "health":
			p.OK, p.Fail, p.LatencyMs = a, b, c
		case "filter":
			p.Hits, p.Users = a, b
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Top ranks a dimension by a metric over a range, largest first.
func (s *Store) Top(ctx context.Context, q SeriesQuery, limit int) ([]TopRow, error) {
	if limit <= 0 || limit > 100 {
		limit = 10
	}
	if q.By == "total" || q.By == "" {
		return nil, badQuery("top needs by=user, node, inbound, path, operator or country (category for filter)")
	}
	q.Bucket, q.ID = "", "-"
	if err := q.normalize(time.Now().Unix()); err != nil {
		return nil, err
	}
	suf, bucket := "_1h", "hour"
	if q.To-q.From > 90*86400 {
		suf, bucket = "_1d", "day"
	}
	from, to := time.Unix(bucketStart(q.From, bucket), 0).UTC(), time.Unix(q.To, 0).UTC()
	var query string
	args := []any{from, to}
	owner := ""
	if q.Owner != 0 {
		owner = " AND user_id IN (SELECT id FROM users WHERE owner_id = ?)"
		args = append(args, q.Owner)
	}
	switch {
	case q.Metric == "traffic" && (q.By == "user" || q.By == "node"):
		col := map[string]string{"user": "user_id", "node": "node_id"}[q.By]
		query = `SELECT ` + col + `::text, SUM(up), SUM(down) FROM traffic_user` + suf + ` WHERE ts >= ? AND ts < ?` + owner + ` GROUP BY 1 ORDER BY SUM(up) + SUM(down) DESC LIMIT ?`
	case q.Metric == "traffic" && q.By == "inbound":
		query = `SELECT inbound_id::text, SUM(up), SUM(down) FROM traffic_inbound` + suf + ` WHERE ts >= ? AND ts < ? GROUP BY 1 ORDER BY SUM(up) + SUM(down) DESC LIMIT ?`
	case q.Metric == "traffic" && (q.By == "path" || q.By == "operator" || q.By == "country"):
		col := map[string]string{"path": "via::text", "operator": "asn::text", "country": "cc"}[q.By]
		query = `SELECT ` + col + `, 0, SUM(bytes) FROM traffic_isp` + suf + ` WHERE ts >= ? AND ts < ? GROUP BY 1 ORDER BY SUM(bytes) DESC LIMIT ?`
	case q.Metric == "filter" && q.By == "category":
		query = `SELECT category, SUM(hits), MAX(users) FROM filter` + suf + ` WHERE ts >= ? AND ts < ? GROUP BY 1 ORDER BY SUM(hits) DESC LIMIT ?`
	case q.Metric == "health" && q.By == "inbound":
		query = `SELECT inbound_id::text, SUM(ok), SUM(fail), COALESCE(ROUND(SUM(latency_sum) / NULLIF(SUM(latency_n), 0)), 0)::bigint FROM health` + suf +
			` WHERE ts >= ? AND ts < ? GROUP BY 1 ORDER BY SUM(fail) DESC, SUM(ok) DESC LIMIT ?`
	default:
		return nil, badQuery("no top list of %s by %s", q.Metric, q.By)
	}
	rows, err := s.DB.QueryContext(ctx, query, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TopRow{}
	for rows.Next() {
		var r TopRow
		var a, b, c int64
		dest := []any{&r.Key, &a, &b}
		if q.Metric == "health" {
			dest = append(dest, &c)
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		switch q.Metric {
		case "traffic":
			r.Up, r.Down, r.Total = a, b, a+b
		case "filter":
			r.Hits = a
		case "health":
			r.OK, r.Fail, r.LatencyMs = a, b, c
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	s.labels(q, out)
	return out, nil
}

// labels names each row's key: a user's or server's name, a protocol's
// remark, an operator, a country, or a path.
func (s *Store) labels(q SeriesQuery, rows []TopRow) {
	name := func(query string, key string) string {
		var v string
		s.DB.QueryRow(query, key).Scan(&v)
		return v
	}
	for i := range rows {
		r := &rows[i]
		r.Label = r.Key
		switch {
		case q.Metric == "traffic" && q.By == "user":
			r.Label = name(`SELECT name FROM users WHERE id::text = ?`, r.Key)
		case q.By == "node" || q.By == "path":
			switch {
			case q.By == "path" && r.Key == "0":
				r.Key, r.Label = "direct", "direct"
			case r.Key == "0":
				r.Label = "this server"
			default:
				if q.By == "path" {
					r.Key = "relay:" + r.Key
				}
				r.Label = name(`SELECT name FROM nodes WHERE id::text = ?`, strings.TrimPrefix(r.Key, "relay:"))
			}
		case q.By == "inbound":
			r.Label = name(`SELECT COALESCE(NULLIF(remark, ''), preset) FROM inbounds WHERE id::text = ?`, r.Key)
		case q.By == "operator":
			r.Label = name(`SELECT org FROM isp_orgs WHERE asn::text = ?`, r.Key)
		}
		if r.Label == "" {
			r.Label = r.Key
		}
	}
}
