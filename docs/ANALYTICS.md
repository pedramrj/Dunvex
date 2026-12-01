# Analytics and the live stream: the contract

The panel's Analytics page, the Overview's "This week" widget and the SSH menu's Analytics section read
their numbers through one Go interface, and every live chart reads one event stream. Both are written so
the storage behind them can change (today: the store; later: PostgreSQL 17 with TimescaleDB hypertables,
continuous aggregates and LISTEN/NOTIFY) without the handlers or the panel changing. Keep this file and
the code in step; both branches build against it.

## 1. Where the numbers come from: `analytics.Source`

`internal/analytics/source.go` defines the interface; `*store.Store` implements it today
(`internal/store/analytics.go`, read-only queries on tables the store already keeps). A server reads it
through `s.an()`, which is `Server.Analytics` when set, else the store. To plug another source in:

```go
srv.Analytics = timescale.New(pool) // anything that implements analytics.Source
```

All times are unix seconds. `off` is the viewer's clock in seconds east of UTC (the panel sends `?tz=`
in minutes), so a day bucket starts at the viewer's midnight and an hour bucket on the viewer's hour.
A source may leave out buckets with no data; the handlers fill the holes with zeros.

| Method | Returns | Today (store) | Suggested TimescaleDB source |
|---|---|---|---|
| `TrafficBuckets(userID, since, step, off)` | `[]Bucket{T, Up, Down}`; step 3600 or 86400; userID 0 = everyone | `usage` (hourly per user) | hourly / daily continuous aggregate of the per-minute traffic hypertable; `time_bucket(step, ts, origin => off)` |
| `ActiveUsers(since, step, off)` | `[]Count{T, N}`: users with traffic in each bucket | `COUNT(DISTINCT user_id)` on `usage` | same aggregates, `count(DISTINCT user_id)` |
| `TrafficByHourOfWeek(since, off)` | `[]HourWeek{Dow 0=Sun, Hour, Bytes}` | folded from `usage` | hourly aggregate, `extract(dow/hour)` on the viewer's clock |
| `EventCounts(since, off, match)` | `[]EventCount{T (day), Kind, N}` | `events` | events table (or a hypertable) |
| `DistinctUsers(since, until)` | users with traffic in `[since, until)` | `usage` | hourly aggregate |
| `UserTotals(since, limit)` | `[]UserTotal{ID, Name, Up, Down, Hours}`, biggest first | `usage` ⋈ `users` | hourly aggregate ⋈ users |
| `ISPBreakdown(sinceDay, filter, by, limit)` | `[]ISPPart{Key, CC, Bytes, Users}`; `by` ∈ inbound, asn, cc, via, who, day; `sinceDay` = unix / 86400 | `isp_usage` (daily, kept 92 days) | daily aggregate of a per-minute operator hypertable (asn, cc, inbound, via, who) |
| `EventsSince(since, kind, match, limit)` | `[]Event`, newest first | `events` | events table |
| `OrdersSince(since)` | orders created or paid since | `orders` | orders table |

`ISPFilter` narrows operator stats: `ASN`, `CC`, `Inbound`, `Inbounds` (a server's protocols), `Via`
(a relay; -1 = straight only), `Who` (`"u:<user name>"`).

Entities (users, protocols, nodes, plans, operator names, health) are read from the store directly;
they are not time series.

## 2. The HTTP answers (under the panel's API: `<panel path>api/…`, admin or owner)

### `GET /analytics?range=24h|7d|30d|90d&tz=<minutes east of UTC>`
One answer per range. 24h and 7d use hourly buckets, 30d and 90d daily ones; `prev*` fields are the
same span just before. Top-level keys:

- `range, from, to, step, offset, version, ispKeepDays`
- `traffic`: `series []Bucket` (no holes), `total {up,down}`, `prev {up,down}`, `peak Bucket`,
  `week []HourWeek` (last 28 days), `live []Sample` (the engine's recent samples)
- `users`: `total, statuses{status:n}, online, devices, multiDevice, active []Count (no holes),
  activeCount, prevActive, created []Count, createdCount, prevCreated, expiring{d1,d3,d7,d30},
  nearLimit, top []UserTotal`
- `protocols []`: `id, preset, name, group, remark, port, node, nodeName, enabled, bytes, users,
  lifetime, rateUp, rateDown` (biggest first)
- `servers []`: `id (0 = this server), name, kind (local|server|relay|bridge), online, enabled, bytes,
  users, rateUp, rateDown, inbounds, target, targetName, cpu?, mem?, carriers?`
- `operators []{asn, org, cc, bytes, users}`, `countries []ISPPart`, `ispDays []ISPPart` (by day)
- `devicesNow {total, countries[], operators[], protocols[], servers[]}` (the last five minutes)
- `sales {currency, series []{t, amount, count}, total, count, prevTotal, prevCount, open, buyers,
  byPlan[], byMethod[], byKind[], statuses{}}` (paid orders, by the day they were paid)
- `security {events[], failed[], failedCount, prevFailed, recentFails[], hits[]{day, kind, n},
  hitTotals{blocked, warning, ended, proceed}, hosts[]{host, kind, n}, filter{…}}`
- `health` (the last config check), `system {now, history[], cores[]}`

### `GET /analytics/drill?dim=protocol|server|operator|country|user|plan&key=<id|asn|cc>&range=&tz=`
One thing in the range: `title`, `days []ISPPart` (by day) or `traffic []Bucket` (a user), and
`parts {protocols, operators, countries, users, relays}` (each `[]{key, label, bytes, users, …}`),
which the panel drills into further. `dim=plan` answers `money []{t, amount, count}`, `total`,
`count`, `methods[]`, `orders[]`.

### `GET /analytics/live`
The rates right now, for a client that cannot keep a stream open: `t, live []Sample, inbounds{id:{up,down}},
nodes{id:{up,down}}, online, devices, system`.

### `POST /billing/orders`
Records a sale taken outside the panel: `{kind: "new"|"renew", planId, userId?, amount?, contact?, note?}`;
the order is paid and applied at once and comes back as an order.

## 3. The live stream: `GET /api/live` (server-sent events)

Mux route `GET /live` behind the panel's API prefix, admin or owner, cookie session (EventSource
sends no custom headers; GET needs none). Content type `text/event-stream`, no write timeout.

Every message:

```
id: <n>
event: <type>
data: {"type":"<type>","at":<unix s>,"data":{…}}
```

`retry: 3000` is sent first; `: ping` comments every 15 seconds keep proxies from closing a quiet
stream. The browser reconnects by itself; the panel falls back to polling `/analytics/live` every
3 seconds after three failures in a row and tries the stream again a minute later.

| Event | When | `data` |
|---|---|---|
| `hello` | first, on every stream | `{version, events: [the types below]}` |
| `traffic` | right after `hello`, then on every new engine sample (about every 5 s) | `{t, up, down, online, devices, inbounds: {id: {up, down}}, nodes: {id: {up, down, online}}, system: SystemInfo}` (rates in bytes/s) |
| `user.online` | a user starts moving traffic | `{id, name}` |
| `user.offline` | a user stops (no traffic for 60 s) | `{id, name}` |
| `node.state` | a server or relay comes online, goes offline or its error changes | `{id, name, role, online, error}` |
| `sale` | an order is created or changes status | `{id, code, kind, plan, amount, method, status, createdAt, paidAt}` |
| `alert` | a new panel event (sign-ins, cores, limits, certificates, health, …) | `{id, kind, message, at}` (message in English; the panel translates it) |

The bus is `internal/live` (`Hub.Publish`, `Hub.Subscribe`); the latest `traffic` event is replayed to a
new subscriber. Today `Server.RunLive` (internal/server/live.go) is the publisher: once a second, while
a stream is open, it compares the engine and the database with the last pass and publishes the changes
(no burst of old news on the first pass). A LISTEN/NOTIFY listener can publish the same events to
`Server.LiveHub()` instead; keep the names and payloads above.

## 4. Notice-page views

The blocked, plan-ended and security-warning pages count their views by day and kind (`blocked`,
`ended`, `warning:<list>`, `proceed`) and by site (`internal/notice/hits.go`); the server keeps them in
the setting `notice_hits` (`RunAnalytics`, every two minutes). A database backend may move them to a
table; the `security.hits`, `hitTotals` and `hosts` fields above stay as they are.
