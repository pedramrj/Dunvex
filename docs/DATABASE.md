# The database: PostgreSQL

Dunvex keeps everything (users and their usage, protocols and their keys, servers, settings, sales, the bot and the
support inbox) in **PostgreSQL**, on every role: the panel, its nodes and its relays. Before this version it was a
SQLite file (`data.db`); that file is read once, by the importer that moves it into PostgreSQL, and is then kept as a
backup.

| Role | PostgreSQL | Tuning |
| --- | --- | --- |
| Panel | 17, from the PostgreSQL project's own packages (apt.postgresql.org); the system's own when that repository cannot be reached | a quarter of the memory as cache (`shared_buffers`, 128 MB to 8 GB), `effective_cache_size` ¾ of it, 60 connections, SSD costs |
| Node, relay | the system's own (Ubuntu 24.04: 16, 22.04: 14, Debian 12: 15), from the usual mirrors | light: 16 MB cache, 20 connections, no parallel workers, one autovacuum worker |

A node or relay holds only a synced copy (its panel's protocols and users), so its PostgreSQL stays small. Measured on
Ubuntu 24.04 with the node tuning (PostgreSQL 16, idle, a node's tables in it): **about 16 MB of memory** (proportional
set size of its 6 processes; their resident sizes add up to about 60 MB because they share the cache), **44 MB** of
binaries and **42 MB** of data on disk. Each connection in use adds a few MB; a node opens a handful.

The database listens on `127.0.0.1` only. Its user `dunvex` gets a new 32-character random password, written only to
`/usr/local/dunvex/db.dsn` (mode 0600, root). It is never printed, logged or sent anywhere; every message shows the
address as `postgres://dunvex:xxxxx@127.0.0.1:5432/dunvex`.

The database `dunvex` uses UTF-8 with the C collation (text compares and sorts byte by byte, as before), and
`synchronous_commit = off`. A commit then waits for its write, not for the disk: a crash of PostgreSQL or Dunvex loses
nothing, while a power cut or kernel crash may lose about the last half second of writes, never corrupting anything.
SQLite was set up the same way before (WAL, `synchronous=NORMAL`).

## Installing

```bash
bash <(curl -Ls https://raw.githubusercontent.com/pedramrj/Dunvex/main/install.sh)        # a panel
bash <(curl -Ls https://raw.githubusercontent.com/pedramrj/Dunvex/main/install.sh) node   # a node or relay
```

The installer sets PostgreSQL up before anything uses it: installed if missing, tuned for the role, database and user
made, address written to `db.dsn`. With `DUNVEX_DB=postgres://user:password@host:5432/dunvex`, a panel uses that
(empty) database on another server instead. PostgreSQL that is already on the server is used as it is: Dunvex makes
its own role and database there and leaves the server's settings alone.

By hand: `dunvex db install-postgres [--role panel|node]` does the same on an installed server.

## Moving from a version on SQLite

**The safe way: the installer's update.** `bash install.sh update` (also what `install.sh` does on a server where
Dunvex is installed):

1. downloads the new version next to the old one, without replacing it;
2. sets PostgreSQL up (the old version keeps running meanwhile);
3. stops the service and moves `data.db` into PostgreSQL: a copy of `data.db` goes to
   `backups/dunvex-before-postgres-<time>.db` first, every table is copied in one transaction that commits only when
   each table holds as many rows as in the file, and `data.db` is then renamed `data.db.imported-<time>`;
4. puts the new version in place and starts it.

If any step fails, nothing changes: the new version is removed, `data.db` is untouched and the old version starts
again. (Tested with a v1.40.1 install made by its own installer: the move, and a move that fails.)

**The panel's update button and `dunvex update` work too.** The new version starts, finds no database address, sets
PostgreSQL up on its own server, and imports `data.db` the same way before it serves anything. If that fails it does not
start (`journalctl -u dunvex` says why), and `data.db` is untouched; the old binary is not kept by those updaters, so
going back means reinstalling the old release. For the first update to this version, especially on a relay whose
packages come from a mirror, **use the installer's update**, which checks before it switches.

By hand: `dunvex db migrate-to-postgres` (or the SSH menu: Service › **[d] Database**). With an address it moves the
data to that server instead. A database that already holds Dunvex data is not overwritten (`--force` replaces it).

Values PostgreSQL does not store are cleaned and counted: a NUL byte in text, or text that is not valid UTF-8. A number
SQLite kept as text is read as a number; a value that is no number at all stops the import, and nothing changes.

## Backups and restore

Everything in [BACKUP.md](BACKUP.md) is unchanged for the owner: scheduled backups, the backup before every update,
Telegram and S3 copies, encryption, restore from the list or from a file. What a backup is now:

- **`pg_dump` in its custom format** (compressed): `dunvex-<server>-<time>.dump`, `.dump.enc` when encrypted. pg_dump
  reads one consistent snapshot while the panel keeps writing. pg_dump and pg_restore come with PostgreSQL's client
  (`postgresql-client-17`); `dunvex db` says when they are missing.
- **A restore** (from the panel, or `dunvex db restore <file>`) runs `pg_restore --clean --single-transaction`: the
  tables are replaced at once, or not at all. A safety copy `before-restore-<time>.dump` is made first. A backup from an
  older Dunvex gets the newer columns afterwards.
- **Backups from before PostgreSQL** (`.db`, `.db.gz`, also encrypted) still restore: they go through the importer.
- `dunvex db backup <file.dump>` makes one by hand; uninstalling keeps one in `/root`.

PostgreSQL's own tools work alongside: `pg_dump`, `psql`, a replica, and (planned, below) WAL archiving for
point-in-time recovery.

## What PostgreSQL changes for a big panel, and what it does not

**What it gives**

- **Real concurrent writes** (MVCC, row locks): the API, the bot and the collectors no longer queue on one file.
- **Tables of any size**: hourly usage is kept 400 days, which reaches hundreds of millions of rows with tens of
  thousands of active users. PostgreSQL handles that, and can partition such tables by time.
- **Backups that never pause writes**, and the standard tools: replicas, point-in-time recovery, monitoring.
- **The ground for what comes next** (below): TimescaleDB for traffic series, a job queue, live events, a standby
  panel.

**What it costs**

A statement is now a round trip to a server instead of a call into a file in the same process. The writes that run
for every user every few seconds (traffic counters, operator stats) go in batches of 500 rows per statement for this
reason: one statement per user made a 20,000-user tick take about 8.5 seconds over a local server (measured on this
code with MySQL, the same shape of cost), longer than the 5 seconds between ticks.

Measured with 20,000 users (`DUNVEX_TEST_SCALE=20000 go test -run TestScaleCost -v ./internal/store`; PostgreSQL 17
embedded on the development machine with commits not waiting for the disk, as the `dunvex` database is set up; SQLite
as before, in WSL on the same machine):

| 20,000 users | SQLite (before) | PostgreSQL 17 |
| --- | --- | --- |
| one collector tick, every user with traffic | 0.13 s | 0.8 s (batched) |
| read every user (`Users()`) | 0.14 s | 0.12 s |
| create users one by one | 0.1 ms each | 0.3 ms each |

So PostgreSQL is **not faster** for the panel's own hottest work: a tick costs about six times as much (still well
inside its 5 seconds). What it buys is concurrency, size and the tools around it, not speed.

**What it does not change** (each limits a big panel before the database does)

- **The traffic collector runs every 5 seconds** and reads every user (`Users()`, the whole table) to apply the counters.
- **The core configs hold every user**: Xray and sing-box configs list every user in every inbound they may use. User-only
  changes reach Xray live (VLESS, VMess, Trojan, Shadowsocks, Hysteria); other changes, and sing-box, restart the core.
- **Nodes get the whole user list**: every 10 seconds the panel rebuilds each node's state from all users (it pushes it
  only when it changed, or every 5 minutes).
- **One panel process**: it is the single point of failure until a standby exists (below).
- **Lists load everything**: the users page, the overview and several reports read all users.
- **The real ceiling for users online is the servers' bandwidth**, which only more servers (nodes) raise.

**Next steps that would really let one panel serve many more users**

1. **Measure first**: a load test at 10k / 50k / 100k synthetic users (a session works on this).
2. **Spread users over nodes**: capacity grows with servers; the panel already runs nodes and relays.
3. **An incremental collector**: users in memory, refreshed on change, instead of the whole table every 5 seconds.
4. **Users changed without rebuilding**: live changes for sing-box too, and users in shards so a restart touches one.
5. **Pages and filters in the database** for the users list and reports.
6. **Traffic series in TimescaleDB** with hourly and daily aggregates (planned, below).
7. **A standby panel** on a streaming replica (planned, below).

## Planned on this base (not in this version yet)

The owner's target architecture builds on PostgreSQL; each part is its own piece of work:

- **TimescaleDB** on the panel (same database): per-minute usage and traffic per user, server, protocol, relay path and
  operator, health checks and filter hits as hypertables, with hourly and daily continuous aggregates, compression and
  retention. The series and the store functions are agreed in [ANALYTICS.md](ANALYTICS.md); without the extension the
  same functions run on plain tables.
- **A job queue** (River, on PostgreSQL) for the periodic and background work, with transactional enqueueing and
  retries.
- **Live events** through `LISTEN/NOTIFY`, served at `GET /api/live` (server-sent events): names and payloads in
  [ANALYTICS.md](ANALYTICS.md).
- **pgBackRest with WAL archiving** for point-in-time recovery, next to the `pg_dump` backups.
- **A standby panel**: a CLI helper that makes a streaming replica on a second server. Valkey (the free Redis fork)
  comes only when two or more panels run.

## For developers

- `internal/store` uses pgx (`github.com/jackc/pgx/v5`, pure Go) through `database/sql`. Its SQL keeps `?` for
  arguments: a thin wrapper around the driver numbers them `$1, $2, …` (leaving quotes and comments alone, so the
  jsonb `?` operators cannot be used; `jsonb_exists()` does the same), and adds `RETURNING id` to an `INSERT` into a
  table with a serial id, so `Result.LastInsertId` works. Upserts are PostgreSQL's own `ON CONFLICT … DO UPDATE`; a
  column of the target table is named with the table (`usage.up + excluded.up`).
- The schema is in `store.go` and the `…Tables` lists; a new table goes there, a new column into `addedColumns`
  (`ALTER TABLE … ADD COLUMN IF NOT EXISTS`; a column written `INTEGER` becomes `BIGINT`). Migrations run under an
  advisory lock, so two processes starting at once do not race. The importer and the backups pick new tables up.
- **Tests need no setup**: each test package runs an embedded PostgreSQL 17 (`github.com/fergusstrange/embedded-postgres`,
  binaries downloaded once from Maven Central into `~/.embedded-postgres-go`, Windows included), and each test gets an
  empty database of its own (`internal/pgtest`). `DUNVEX_TEST_POSTGRES=postgres://user:pw@host:5432/postgres` (a user
  that may create databases) uses a real server instead; the embedded server has no `pg_dump`, so the backup round
  trips run only there. A package's tests start it with `func TestMain(m *testing.M) { os.Exit(pgtest.Main(m)) }`.
- **The dev demo** (`go run -tags devseed ./cmd/dunvex`) starts an embedded PostgreSQL 17 too, keeping its data in
  `<home>/pgdata` between runs.

## خلاصه به فارسی

- داده‌های Dunvex حالا روی همهٔ نقش‌ها (پنل، نود و رله) در PostgreSQL است. روی پنل PostgreSQL 17 از مخزن خود پروژه
  نصب می‌شود. روی نود و رله، نسخهٔ خود سیستم با تنظیم سبک نصب می‌شود: در حالت بیکار حدود ۱۶ مگابایت حافظه، ۴۴
  مگابایت فایل برنامه و ۴۲ مگابایت داده (اندازه‌گیری روی Ubuntu 24.04).
- رمز پایگاه داده تصادفی است و فقط در `/usr/local/dunvex/db.dsn` می‌ماند (فقط برای root). پایگاه داده فقط روی
  `127.0.0.1` گوش می‌دهد.
- برای اولین به‌روزرسانی از نسخهٔ SQLite، از `bash install.sh update` استفاده کنید. نصب‌کننده اول PostgreSQL را
  آماده می‌کند، بعد داده را با شمارش ردیف‌ها منتقل می‌کند، و فقط پس از آن برنامهٔ جدید را جایگزین می‌کند. اگر
  مرحله‌ای شکست بخورد، چیزی عوض نمی‌شود و نسخهٔ قدیم کار خود را ادامه می‌دهد. یک کپی از `data.db` در پوشهٔ
  پشتیبان می‌ماند و خود فایل هم با نام `data.db.imported-<زمان>` نگه داشته می‌شود.
- پشتیبان‌ها با `pg_dump` ساخته می‌شوند (`.dump`). تلگرام، S3، رمزگذاری و بازگردانی مثل قبل کار می‌کنند.
  پشتیبان‌های قدیمی SQLite هم بازگردانی می‌شوند.
- PostgreSQL نوشتن هم‌زمان واقعی و جدول‌های بزرگ را ممکن می‌کند، ولی هر نوشتن یک رفت‌وبرگشت به سرور است. محدودیت‌های
  اصلی مقیاس (جمع‌آوری آمار هر ۵ ثانیه، کانفیگ‌هایی که همهٔ کاربران را دارند، یک پروسهٔ پنل و پهنای باند سرورها)
  سر جایشان می‌مانند.
- این بخش‌ها هنوز ساخته نشده‌اند و هر کدام کار جداگانه‌ای است: TimescaleDB، صف کارها (River)، رویدادهای زنده،
  pgBackRest و سرور پشتیبان آماده‌به‌کار.
