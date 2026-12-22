package store

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"
)

// The series answer the same on TimescaleDB and on plain tables: run with
// DUNVEX_TEST_POSTGRES on a server that has timescaledb (and a role that may
// create it) for the first, with the embedded server for the second.
func TestSeries(t *testing.T) {
	st := openTest(t)
	t.Logf("series on TimescaleDB: %v", st.Timescale())
	ctx := context.Background()
	seller := &Admin{Username: "seller", PasswordHash: "h", Role: RoleReseller, Enabled: true}
	st.CreateAdmin(seller)
	ali := &User{Name: "ali", UUID: "1", SubToken: "t1", Enabled: true}
	sara := &User{Name: "sara", UUID: "2", SubToken: "t2", Enabled: true, OwnerID: seller.ID}
	st.CreateUser(ali)
	st.CreateUser(sara)
	in := &Inbound{Preset: "vless", Remark: "main", Port: 443}
	st.CreateInbound(in)
	n := &Node{Name: "de-1", Address: "1.2.3.4", Fingerprint: "f"}
	st.CreateNode(n)

	now := time.Now().Truncate(time.Minute)
	m1, m2 := now.Add(-2*time.Minute), now.Add(-time.Minute)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	// two collector ticks in one minute add up; the next minute is its own point
	must(st.AddTraffic(m1, map[int64]Traffic{ali.ID: {Up: 10, Down: 100}}, map[int64]Traffic{in.ID: {Up: 10, Down: 100}}))
	must(st.AddTraffic(m1.Add(5*time.Second), map[int64]Traffic{ali.ID: {Up: 1, Down: 10}, sara.ID: {Up: 2, Down: 20}}, nil))
	must(st.AddTraffic(m2, map[int64]Traffic{ali.ID: {Up: 5, Down: 50}}, nil))
	if ok, err := st.AddNodeTraffic(n.ID, 1, m2, map[int64]Traffic{sara.ID: {Up: 3, Down: 30}}, nil); !ok || err != nil {
		t.Fatal(ok, err)
	}
	must(st.AddISPUsage([]ISPRow{{Day: now.Unix() / 86400, ASN: 44244, CC: "IR", Inbound: in.ID, Via: 0, Who: "ali", Bytes: 700},
		{Day: now.Unix() / 86400, ASN: 44244, CC: "IR", Inbound: in.ID, Via: n.ID, Who: "sara", Bytes: 300}}))
	st.SetISPOrg(44244, "MTN Irancell", "IR")
	must(st.RecordOnline(m1, 2, 3))
	must(st.RecordOnline(m1.Add(10*time.Second), 1, 1)) // the larger of the minute stays
	must(st.RecordHealth(m2, []HealthPoint{{InboundID: in.ID, OK: true, LatencyMs: 100}, {InboundID: in.ID, OK: true, LatencyMs: 300}, {InboundID: in.ID}}))
	must(st.RecordFilter(m2, map[string]int64{"adult": 4, "malware": 1}, map[string]int64{"adult": 2}))
	must(st.FlushSeries(true))
	must(st.RefreshSeries(ctx)) // TimescaleDB: the rollups as they are after their next refresh

	from, to := now.Add(-time.Hour).Unix(), now.Add(time.Minute).Unix()
	q := func(sq SeriesQuery) []SeriesPoint {
		t.Helper()
		if sq.From == 0 {
			sq.From, sq.To = from, to
		}
		pts, err := st.Series(ctx, sq)
		if err != nil {
			t.Fatalf("%+v: %v", sq, err)
		}
		return pts
	}
	if p := q(SeriesQuery{Bucket: "minute"}); len(p) != 2 || p[0].T != m1.Unix() || p[0].Up != 13 || p[0].Down != 130 ||
		p[1].Up != 8 || p[1].Down != 80 || p[1].Total != 88 {
		t.Fatalf("total by minute: %+v", p)
	}
	for _, b := range []string{"hour", "day"} {
		var up, down int64
		for _, p := range q(SeriesQuery{Bucket: b, From: now.Add(-48 * time.Hour).Unix()}) {
			up, down = up+p.Up, down+p.Down
		}
		if up != 21 || down != 210 {
			t.Fatalf("total by %s: %d %d", b, up, down)
		}
	}
	if p := q(SeriesQuery{By: "user", ID: itoa(sara.ID), Bucket: "minute"}); len(p) != 2 || p[0].Up != 2 || p[1].Up != 3 {
		t.Fatalf("sara: %+v", p)
	}
	if p := q(SeriesQuery{By: "node", ID: itoa(n.ID), Bucket: "minute"}); len(p) != 1 || p[0].Down != 30 {
		t.Fatalf("through the node: %+v", p)
	}
	if p := q(SeriesQuery{By: "inbound", ID: itoa(in.ID), Bucket: "minute"}); len(p) != 1 || p[0].Down != 100 {
		t.Fatalf("inbound: %+v", p)
	}
	if p := q(SeriesQuery{By: "path", ID: "relay:" + itoa(n.ID), Bucket: "minute"}); len(p) != 1 || p[0].Total != 300 {
		t.Fatalf("path: %+v", p)
	}
	if p := q(SeriesQuery{By: "operator", ID: "44244"}); len(p) != 1 || p[0].Total != 1000 {
		t.Fatalf("operator: %+v", p)
	}
	if p := q(SeriesQuery{By: "country", ID: "ir"}); len(p) != 1 || p[0].Total != 1000 {
		t.Fatalf("country: %+v", p)
	}
	if p := q(SeriesQuery{Metric: "online", Bucket: "minute"}); len(p) != 1 || p[0].Users != 2 || p[0].Devices != 3 {
		t.Fatalf("online: %+v", p)
	}
	if p := q(SeriesQuery{Metric: "health", By: "inbound", ID: itoa(in.ID), Bucket: "hour"}); len(p) != 1 || p[0].OK != 2 || p[0].Fail != 1 || p[0].LatencyMs != 200 {
		t.Fatalf("health: %+v", p)
	}
	if p := q(SeriesQuery{Metric: "filter", Bucket: "minute"}); len(p) != 1 || p[0].Hits != 5 || p[0].Users != 2 {
		t.Fatalf("filter: %+v", p)
	}
	// a reseller sees their users only
	if p := q(SeriesQuery{Owner: seller.ID, Bucket: "minute"}); len(p) != 2 || p[0].Up != 2 || p[1].Up != 3 {
		t.Fatalf("reseller: %+v", p)
	}
	if _, err := st.Series(ctx, SeriesQuery{Owner: seller.ID, By: "inbound", ID: "1"}); !errors.Is(err, ErrBadQuery) {
		t.Fatalf("reseller by inbound: %v", err)
	}
	for _, bad := range []SeriesQuery{{By: "user"}, {Bucket: "minute", From: 1, To: 1 + 3*86400}, {Metric: "x"}, {By: "path", ID: "nowhere"}} {
		if _, err := st.Series(ctx, bad); !errors.Is(err, ErrBadQuery) {
			t.Errorf("%+v: %v", bad, err)
		}
	}

	top := func(sq SeriesQuery) []TopRow {
		t.Helper()
		sq.From, sq.To = from, to
		rows, err := st.Top(ctx, sq, 10)
		if err != nil {
			t.Fatalf("top %+v: %v", sq, err)
		}
		return rows
	}
	if r := top(SeriesQuery{By: "user"}); len(r) != 2 || r[0].Label != "ali" || r[0].Total != 176 || r[1].Label != "sara" {
		t.Fatalf("top users: %+v", r)
	}
	if r := top(SeriesQuery{By: "node"}); len(r) != 2 || r[0].Label != "this server" || r[1].Label != "de-1" {
		t.Fatalf("top nodes: %+v", r)
	}
	if r := top(SeriesQuery{By: "path"}); len(r) != 2 || r[0].Key != "direct" || r[1].Key != "relay:"+itoa(n.ID) || r[1].Label != "de-1" {
		t.Fatalf("top paths: %+v", r)
	}
	if r := top(SeriesQuery{By: "operator"}); len(r) != 1 || r[0].Label != "MTN Irancell" || r[0].Total != 1000 {
		t.Fatalf("top operators: %+v", r)
	}
	if r := top(SeriesQuery{By: "inbound"}); len(r) != 1 || r[0].Label != "main" {
		t.Fatalf("top inbounds: %+v", r)
	}
	if r := top(SeriesQuery{Metric: "filter", By: "category"}); len(r) != 2 || r[0].Key != "adult" || r[0].Hits != 4 {
		t.Fatalf("top filter: %+v", r)
	}
	if r := top(SeriesQuery{Metric: "health", By: "inbound"}); len(r) != 1 || r[0].Fail != 1 || r[0].LatencyMs != 200 {
		t.Fatalf("top health: %+v", r)
	}
	if r := top(SeriesQuery{By: "user", Owner: seller.ID}); len(r) != 1 || r[0].Label != "sara" {
		t.Fatalf("reseller top: %+v", r)
	}

	// retention
	if err := st.SetSeriesRetention(1, 4, 1); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSeriesRetention(0, 4, 1); err == nil {
		t.Fatal("a zero retention")
	}
	if err := st.SetSeriesRetention(1, 3, 1); err == nil {
		t.Fatal("hours kept shorter than the daily rollup's refresh")
	}
	if !st.Timescale() {
		old := time.Now().Add(-6 * 24 * time.Hour) // past the 4 days of hours kept
		must(st.RecordOnline(old, 9, 9))
		must(st.PruneSeries())
		if p := q(SeriesQuery{Metric: "online", Bucket: "hour", From: old.Add(-time.Hour).Unix(), To: old.Add(time.Hour).Unix()}); len(p) != 0 {
			t.Fatalf("pruned: %+v", p)
		}
	}
}

// A range reads the bucket it starts in too: traffic at 10:59 is in the top
// list and the hourly series of 11:00:05 back to 10:00:05.
func TestSeriesRangeStart(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	u := &User{Name: "u", UUID: "1", SubToken: "t1", Enabled: true}
	st.CreateUser(u)
	hour := time.Now().UTC().Truncate(time.Hour).Add(-2 * time.Hour)
	if err := st.AddTraffic(hour.Add(59*time.Minute), map[int64]Traffic{u.ID: {Up: 1, Down: 2}}, nil); err != nil {
		t.Fatal(err)
	}
	if err := st.FlushSeries(true); err != nil {
		t.Fatal(err)
	}
	st.RefreshSeries(ctx)
	from, to := hour.Add(5*time.Second).Unix(), hour.Add(time.Hour+5*time.Second).Unix()
	rows, err := st.Top(ctx, SeriesQuery{By: "user", From: from, To: to}, 10)
	if err != nil || len(rows) != 1 || rows[0].Total != 3 {
		t.Fatalf("top: %+v %v", rows, err)
	}
	for _, b := range []string{"minute", "hour", "day"} {
		pts, err := st.Series(ctx, SeriesQuery{Bucket: b, From: from, To: to})
		if err != nil || len(pts) != 1 || pts[0].Total != 3 {
			t.Fatalf("%s: %+v %v", b, pts, err)
		}
	}
	for in, want := range map[int64]int64{3605: 3600, 3600: 3600, -1: -3600, 0: 0} {
		if got := bucketStart(in, "hour"); got != want {
			t.Errorf("bucketStart(%d) = %d, not %d", in, got, want)
		}
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// TimescaleDB may be installed and not loaded at start (PostgreSQL 16 and older
// refused to set it up): PostgreSQL then ends the connection that asks for the
// extension. The panel starts all the same, with plain tables.
func TestSeriesWhereTimescaleIsNotLoaded(t *testing.T) {
	ask, create := timescaleAsk, timescaleMake
	t.Cleanup(func() { timescaleAsk, timescaleMake = ask, create })
	timescaleAsk, timescaleMake = `SELECT false, true`, `SELECT pg_terminate_backend(pg_backend_pid())`
	st := openTest(t)
	if st.Timescale() {
		t.Error("the series say that they run on TimescaleDB")
	}
	var tables int
	if err := st.DB.QueryRow(`SELECT count(*) FROM pg_tables WHERE tablename LIKE 'traffic_user_1%'`).Scan(&tables); err != nil || tables != 3 {
		t.Errorf("%d plain tables of traffic_user, want 3 (%v)", tables, err)
	}
}
