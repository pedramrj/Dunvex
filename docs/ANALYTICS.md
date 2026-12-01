# Analytics and live events: the contract

The panel's charts and live views read two things: **time-bucketed series** (and top-N lists) for the analytics pages,
and a **stream of live events** for the dashboard. This page fixes their shapes, so the UI and the backend can be
built side by side. It is the agreement between the database work (branch `pedram/postgres`) and the panel redesign
(branch `pedram/redesign`).

**Status:**
- `/api/analytics/series` and `/api/analytics/top` (below): agreed shapes, **not implemented yet** (the database
  branch builds them with TimescaleDB). Until then the redesign's page-level answers (section "What the redesign
  reads today") and the older endpoints (`/stats`, `/users/{id}/usage`, the ISP pages) keep working.
- `/api/live`: **implemented** on `pedram/redesign` with an in-process publisher (`internal/live`, `Server.RunLive`);
  the database branch moves its transport to `LISTEN/NOTIFY` without changing the events.
- A shape changes only by editing this page in the same change.

General rules:

- Times are Unix seconds, UTC. A point's `t` is the start of its bucket. Buckets with no data are left out: the
  client draws them as zero.
- Bytes are whole numbers. `up` is client → server, `down` server → client.
- Access follows the session: an owner and an admin see everything; a reseller sees only their own users (series by
  user, server and protocol are limited to their users' traffic; operator and country series are left out for them).
- Errors: `{"error": "…"}` with status 400 (a bad query) or 403.

## Series

`GET /api/analytics/series`

| Parameter | Values | |
| --- | --- | --- |
| `metric` | `traffic`, `online`, `health`, `filter` | what is counted |
| `by` | `total`, `user`, `node`, `inbound`, `path`, `operator`, `country` | the dimension; `total` = everything |
| `id` | the user, node or inbound id; the path key; the operator's ASN; the country code | required unless `by=total` |
| `bucket` | `minute`, `hour`, `day` | default: chosen from the range (below) |
| `from`, `to` | Unix seconds | default: the last 24 hours |

`path` is how traffic went: `direct`, or `relay:<relay node id>`. `node` 0 is the panel's own server.

Buckets and ranges: `minute` for ranges up to 48 hours (raw rows, kept 7 days by default), `hour` up to 90 days
(hourly aggregate), `day` for anything longer (daily aggregate). A range too long for the bucket asked for is a 400.

```json
{
  "metric": "traffic", "by": "user", "id": "42", "bucket": "hour", "from": 1796054400, "to": 1796140800,
  "points": [ { "t": 1796054400, "up": 123456, "down": 9876543 } ]
}
```

The point carries what its metric counts:

| Metric | Point fields |
| --- | --- |
| `traffic` | `up`, `down` (bytes in the bucket) |
| `online` | `users` (most users online at once in the bucket), `devices` (distinct addresses) |
| `health` | `ok`, `fail` (checks), `latencyMs` (median of the successful ones) |
| `filter` | `hits` (blocked requests), `users` (distinct users who hit a filter) |

## Top lists

`GET /api/analytics/top?metric=traffic&by=user&from=…&to=…&limit=10`

`by` is any dimension but `total`; `limit` 1–100 (default 10). Sorted by the total, largest first.

```json
{
  "metric": "traffic", "by": "user", "from": 1796054400, "to": 1796140800,
  "rows": [ { "key": "42", "label": "ali", "up": 123456, "down": 9876543, "total": 9999999 } ]
}
```

`label` is the user's name, the server's or protocol's name, the operator's name (`MTN Irancell`), the country's code,
or `direct` / the relay's name for a path. For `filter`, a row is `{key, label, hits}`; for `health`,
`{key, label, ok, fail, latencyMs}`.

## The store functions behind them

```go
// in internal/store
type SeriesQuery struct {
	Metric string // traffic, online, health, filter
	By     string // total, user, node, inbound, path, operator, country
	ID     string
	Bucket string // minute, hour, day
	From   int64
	To     int64
	Owner  int64 // a reseller: only their users (0 = everyone)
}
type SeriesPoint struct {
	T         int64 `json:"t"`
	Up        int64 `json:"up,omitempty"`
	Down      int64 `json:"down,omitempty"`
	Users     int64 `json:"users,omitempty"`
	Devices   int64 `json:"devices,omitempty"`
	OK        int64 `json:"ok,omitempty"`
	Fail      int64 `json:"fail,omitempty"`
	LatencyMs int64 `json:"latencyMs,omitempty"`
	Hits      int64 `json:"hits,omitempty"`
}
type TopRow struct {
	Key, Label string
	Up, Down, Total, Hits, OK, Fail, LatencyMs int64
}

func (s *Store) Series(ctx context.Context, q SeriesQuery) ([]SeriesPoint, error)
func (s *Store) Top(ctx context.Context, q SeriesQuery, limit int) ([]TopRow, error)
```

With TimescaleDB they read the continuous aggregates (`minute` the hypertables); without it, the same functions read
plain tables with `date_trunc`, so tests and small installs give the same answers.

## Live events

`GET /api/live`: server-sent events (`text/event-stream`), the panel's session cookie. Each message is one event:

```
event: traffic.tick
data: {"t":1796140805,"up":1048576,"down":8388608,"online":312,"nodes":[{"id":0,"up":524288,"down":4194304}]}
```

- A comment line (`: ping`) every 15 seconds keeps proxies open; `retry: 3000` asks the browser to reconnect after
  3 seconds. Events are live only: nothing is replayed after a reconnect (load the series for the past).
- The first event is `hello`: `{"version":"v1.41.0","now":1796140800}`.
- Inside the panel the events travel through PostgreSQL `LISTEN/NOTIFY` (channel `dunvex_events`), so a second panel
  process sees them too. (Today, on `pedram/redesign`: through the in-process bus `internal/live`; a
  LISTEN/NOTIFY listener publishes to `Server.LiveHub()`.)
- Messages also carry an `id:` line (a counter per stream). `data` is the payload itself.

| Event | Data | Who gets it |
| --- | --- | --- |
| `traffic.tick` | `t`, `up`, `down` (bytes since the last tick, every 5 s), `online`, `nodes: [{id, up, down}]` | owner, admin; a reseller gets `{t, up, down, online}` for their users |
| `user.online` | `id`, `name`, `node` | owner, admin; a reseller for their users |
| `user.offline` | `id`, `name` | as above |
| `node.state` | `id`, `name`, `online`, `lastSeen`, `version` | owner, admin |
| `sale` | `orderId`, `code`, `kind`, `plan`, `amount`, `method` | owner, admin; a reseller for their own top-ups |
| `alert` | `kind`, `level` (`info`, `warn`, `error`), `message` | owner, admin |
| `health` | `id` (the check), `name`, `ok`, `latencyMs` | owner, admin |
| `filter.hit` | `userId`, `user`, `category` | owner, admin |

No event carries a user's IP address, keys or links.

### Extra fields the redesign uses (optional; owner and admin only)

These ride along with the agreed fields above; a client must not need them, a publisher may add them.

| Event | Extra fields |
| --- | --- |
| `traffic.tick` | `secs` (the tick's length, for rates), `devices` (connected in the last 5 minutes), `inbounds: [{id, up, down}]` (bytes per protocol), `system` (the panel server's CPU, memory, disk, network: `SystemInfo`), and `online` on each `nodes` entry |
| `node.state` | `role` (`server`, `relay`), `error` (the last error, if any) |
| `sale` | `status` (`pending`, `review`, `paid`, `rejected`, `cancelled`, `expired`) |
| `alert` | `id` (the panel event's id) |
| `health` | `server` (the node a config runs on, `""` = this one), `via` (`cdn`, `relay`, `""`); `id` is the protocol's inbound id |
| `filter.hit` | `site` (the site's host name, never an address). `category` is `blocked`, `ended`, `warning:<list>` (`threats`, `fake`, `custom`) or `proceed` (the user went on after a warning). Today the notice pages cannot tell who the user is, so `userId` is 0 and `user` is `""`; a core-side counter can fill them in. |

In the in-process publisher, `traffic.tick` follows the engine's samples (about every 5 s), the others are
checked once a second while at least one stream is open; on its first pass it only takes stock (no burst of old
news).

## What the redesign reads today (page-level answers)

Until `series` and `top` exist, the redesign's Analytics page reads a few page-level answers, all through one Go
interface so the storage behind them can change:

- `internal/analytics/source.go`: `analytics.Source` — `TrafficBuckets`, `ActiveUsers`, `TrafficByHourOfWeek`,
  `EventCounts` (series); `DistinctUsers`, `UserTotals` (counts, top-N); `ISPBreakdown` (breakdowns by inbound, asn,
  cc, via, who or day); `EventsSince`, `OrdersSince` (records). `*store.Store` implements it
  (`internal/store/analytics.go`, read-only, portable SQL, no schema change); `Server.Analytics` takes another
  source, e.g. one built on `store.Series` / `store.Top` once they exist. Series take `off`, the viewer's clock in
  seconds east of UTC, so day buckets start at the viewer's midnight; the answers fill empty buckets with zeros.
- `GET /api/analytics?range=24h|7d|30d|90d&tz=<minutes east of UTC>` (owner, admin): one answer per range with
  `traffic` (series, totals, previous period, peak, hour-of-week, recent samples), `users` (statuses, online,
  devices, active and new per bucket, expiring, near the limit, top), `protocols`, `servers` (with Bridge carriers),
  `operators`, `countries`, `ispDays`, `devicesNow`, `sales` (revenue per day, by plan, method and kind),
  `security` (event counts, failed sign-ins, notice-page views by day and site, what filtering has on), `health`
  and `system`.
- `GET /api/analytics/drill?dim=protocol|server|operator|country|user|plan&key=…&range=&tz=`: one thing in the range
  with its days and its breakdowns (protocols, operators, countries, users, relays); `plan` answers revenue per day,
  methods and recent orders.
- `GET /api/analytics/live` (owner, admin): the rates now (`t, live[], inbounds{id:{up,down}}, nodes{id:{up,down}},
  online, devices, system`), for a client that cannot keep `/api/live` open and to seed the live charts.
- `POST /api/billing/orders` (owner, admin): records a sale taken outside the panel
  (`{kind: "new"|"renew", planId, userId?, amount?, contact?, note?}`), paid and applied at once.

When `series` and `top` land, these answers can be rebuilt on them (or the page can call them directly); the page
needs, per range: traffic per bucket and in total, the previous period's total, active users per bucket, top users,
protocols, servers, operators and countries, revenue per day, and filter hits per day.

## Notice-page views

The blocked, plan-ended and security-warning pages count their views by day and kind (`blocked`, `ended`,
`warning:<list>`, `proceed`) and by site (`internal/notice/hits.go`); the server keeps them in the setting
`notice_hits` (`RunAnalytics`, every two minutes) and publishes each view as `filter.hit`. The database branch may
move them into the `filter` metric's table; the Analytics page's `security.hits`, `hitTotals` and `hosts` stay.
