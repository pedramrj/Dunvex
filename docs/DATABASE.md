# The database: PostgreSQL

Dunvex keeps everything (users and their usage, protocols and their keys, servers, settings, sales, the bot and the
support inbox) in **PostgreSQL**, on every role: the panel, its nodes and its relays. Before this version it was a
SQLite file (`data.db`); that file is read once, by the importer that moves it into PostgreSQL, and is then kept as a
backup.

| Role | PostgreSQL | Tuning |
| --- | --- | --- |
| Panel | 17, from the PostgreSQL project's own packages (apt.postgresql.org); the system's own when that repository cannot be reached. With TimescaleDB and pgBackRest (below) | a quarter of the memory as cache (`shared_buffers`, 128 MB to 8 GB), `effective_cache_size` ¾ of it, 60 connections, SSD costs, 16 worker processes |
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
made, address written to `db.dsn`. On a panel it also adds TimescaleDB and point-in-time recovery (below); each one that
cannot be set up (its repository unreachable, say) is reported, and the panel works without it. With `DUNVEX_DB=postgres://user:password@host:5432/dunvex`, a panel uses that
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
start (`journalctl -u dunvex` says why), and `data.db` is untouched. Every updater (the panel, `dunvex update`, the
installer, a node updated by its panel) keeps the old binary, and a new version that does not come up in three starts
puts it back by itself ([UPDATES.md](UPDATES.md)). For the first update to this version, especially on a relay whose
packages come from a mirror, **use the installer's update**, which checks before it switches.

By hand: `dunvex db migrate-to-postgres` (or the SSH menu: Service › **[d] Database**). With an address it moves
`data.db` to that server instead. A database that already holds Dunvex data is not overwritten (`--force` replaces it).

Values PostgreSQL does not store are cleaned and counted: a NUL byte in text, or text that is not valid UTF-8. A number
SQLite kept as text is read as a number; a value that is no number at all stops the import, and nothing changes.

## Moving to another PostgreSQL server

A panel that is on PostgreSQL already takes its data along as a backup:

```bash
systemctl stop dunvex
dunvex db backup /root/move.dump
DUNVEX_DB='postgres://user:password@host:5432/dunvex' dunvex db restore /root/move.dump
dunvex db migrate-to-postgres 'postgres://user:password@host:5432/dunvex'
systemctl start dunvex
```

The fourth line has the panel use the new database from then on. It refuses one that is still empty: the panel would
start anew there, and its setup link would belong to whoever opens it first. The analytics series are not in a backup;
they begin again on the new server.

## Backups and restore

Everything in [BACKUP.md](BACKUP.md) is unchanged for the owner: scheduled backups, the backup before every update,
Telegram and S3 copies, encryption, restore from the list or from a file. What a backup is now:

- **`pg_dump` in its custom format** (compressed): `dunvex-<server>-<time>.dump`, `.dump.enc` when encrypted. pg_dump
  reads one consistent snapshot while the panel keeps writing. It holds the panel's own tables; the analytics series
  (they can grow large), the job queue and the live events' table are left out: point-in-time recovery (below) keeps
  the series, and a restore leaves them as they are. pg_dump and pg_restore come with PostgreSQL's client
  (`postgresql-client-17`); `dunvex db` says when they are missing.
- **A restore** (from the panel, or `dunvex db restore <file>`) runs `pg_restore --clean --single-transaction`: the
  tables are replaced at once, or not at all. A safety copy `before-restore-<time>.dump` is made first. A backup from an
  older Dunvex gets the newer columns afterwards; if that fails, the database from before is put back. A file that is not
  a Dunvex database with an owner account in it is refused before anything changes.
- **A damaged database** cannot be copied, so a restore over it is refused, and says so. Put it back to a moment from
  before the damage (below), or run `dunvex db restore --no-copy <file>`: that restores the backup without the safety copy,
  and what the damaged database still held is gone. One that does not open at all can only go back to a moment.
- **Backups from before PostgreSQL** (`.db`, `.db.gz`, also encrypted) still restore: they go through the importer.
- `dunvex db backup <file.dump>` makes one by hand; uninstalling keeps one in `/root`.

Next to them, a panel's own PostgreSQL has **point-in-time recovery** (pgBackRest, below): back to any second of the last
one to two weeks.

## What PostgreSQL changes for a big panel, and what it does not

**What it gives**

- **Real concurrent writes** (MVCC, row locks): the API, the bot and the collectors no longer queue on one file.
- **Tables of any size**: hourly usage is kept 400 days, which reaches hundreds of millions of rows with tens of
  thousands of active users. PostgreSQL handles that, and can partition such tables by time.
- **Backups that never pause writes**, and the standard tools: replicas, point-in-time recovery, monitoring.
- **What this version builds on it** (below): TimescaleDB for the analytics series, a job queue, live events between
  processes, point-in-time recovery, and a standby server.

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
- **One panel process serves**: a standby server (below) can take over, by hand, when it is lost.
- **Lists load everything**: the users page, the overview and several reports read all users.
- **The real ceiling for users online is the servers' bandwidth**, which only more servers (nodes) raise.

**Next steps that would really let one panel serve many more users**

1. **Measure first**: a load test at 10k / 50k / 100k synthetic users (a session works on this).
2. **Spread users over nodes**: capacity grows with servers; the panel already runs nodes and relays.
3. **An incremental collector**: users in memory, refreshed on change, instead of the whole table every 5 seconds.
4. **Users changed without rebuilding**: live changes for sing-box too, and users in shards so a restart touches one.
5. **Pages and filters in the database** for the users list and reports.
6. **Charts from the series** ([ANALYTICS.md](ANALYTICS.md)) instead of reading the usage tables: done in this version
   for the new analytics pages.
7. **Two panels at once** (with Valkey for shared sessions): the job queue and the live events already work across
   processes.

## TimescaleDB: the analytics series

On a panel, the installer adds **TimescaleDB** to PostgreSQL, from Timescale's own repository
(`packagecloud.io/timescale/timescaledb`, Debian and Ubuntu). That is the full build, under the Timescale License
(free to use, also commercially; it may not be sold as a hosted database service): compression, continuous aggregates
and their policies are in it. The builds some distributions ship are Apache-only and have none of those, so they are
treated like no TimescaleDB at all. It is loaded at start (`shared_preload_libraries`), its telemetry is off, and the
extension is created in the `dunvex` database by the installer (the `dunvex` user cannot).

The series (traffic per user, server, protocol, relay path and operator; users online; config health; filter hits)
are described in [ANALYTICS.md](ANALYTICS.md). With TimescaleDB the per-minute tables are hypertables, compressed after
two days, and the hourly and daily rollups are continuous aggregates; retention policies drop old data (minutes 7
days, hours 90, days 730 by default, changed in the panel or with `PUT /api/analytics/retention`). Without
TimescaleDB, or when its repository cannot be reached, the same series run on plain tables, with the same answers.

The choice is made **once**, at the panel's first start on this version, and kept (`dunvex db` shows it): its tables
are created in one transaction, and if anything fails there, plain tables are used. A panel that started on plain
tables stays on them; TimescaleDB is not added under existing series. The rollups on TimescaleDB can lag up to five
minutes for a minute written late (each is refreshed every 5 minutes, hourly for days).

## The job queue (River)

The panel's periodic and background work runs on **River** (`github.com/riverqueue/river`), a job queue kept in the
same database (its tables start with `river_`; River creates and upgrades them at start).

| Job | Every | |
| --- | --- | --- |
| `backup.scheduled` | minute | takes the scheduled pg_dump backup when it is due |
| `pitr.schedule` | hour | the pgBackRest backup when one is due (a full weekly, a differential daily) |
| `health.check` | minute | the config health check when its schedule says so |
| `isp.file` | minute | the minute's traffic by operator |
| `series.minute` | minute | the analytics series' minute: traffic, users online, filter hits |
| `series.prune` | 6 hours | trims plain-table series (TimescaleDB does it itself) |
| `guard.lists` | hour | refreshes the threat lists |
| `bot.tick` | minute | the Telegram bot's warnings, old trials and daily report |

Periodic jobs are scheduled by the leader only, so two panel processes on one database never run them twice; each is
unique while it waits. Work that should not be lost is a job too: a node that did not update from the panel is tried
again (up to 4 times, waiting longer each time), and a point-in-time backup asked for in the panel runs as one. A job
can be added in the same transaction as the change it belongs to (`Runner.EnqueueTx`): both happen, or neither. When
River cannot start, the panel logs why and runs the same work in its own loops, as before.

## Live events between processes (LISTEN/NOTIFY)

The live stream (`GET /api/live`, [ANALYTICS.md](ANALYTICS.md)) is published in the process that sees an event, and
PostgreSQL's `LISTEN/NOTIFY` (channel `dunvex_events`) carries it to every other panel process on the database. A
process delivers its own events at once and skips them when they come back. An event larger than a notification
(over 7,800 bytes) goes through the unlogged table `live_events`, kept one minute. The listener has its own
connection (`application_name=dunvex-live`) and reconnects on its own; without it a process still serves its own
events.

## Point-in-time recovery (pgBackRest)

Next to the `pg_dump` backups, a panel's own PostgreSQL gets **pgBackRest** with WAL archiving: the database can go
back to **any second** between its oldest kept backup and now, for example to just before a mistake.

- Every finished WAL segment is archived, and at least every **5 minutes** while there are changes
  (`archive_timeout`; a segment switched early is mostly zeros and compresses to almost nothing).
- A **full backup weekly** and a **differential one daily** (the `pitr.schedule` job), compressed (zstd).
- **Two full backups** are kept, with the WAL after the older one: the window is one to two weeks.
- The repository is on the same server (`/var/lib/pgbackrest`): it undoes mistakes and damage, not the loss of the
  server. The `pg_dump` copies sent to Telegram or a bucket cover that ([BACKUP.md](BACKUP.md)).

The installer sets it up on a panel (a panel set up by an earlier version gets it once at its first start on this
one). By hand:

```bash
dunvex db pitr                          # the window, WAL archiving, the backups
dunvex db pitr enable                   # set it up: pgBackRest, archiving (a PostgreSQL restart), a full backup;
                                        # or have it go on where archiving has stopped
dunvex db pitr disable                  # turn it off: its backups stay, and no more WAL goes there. A pgBackRest
                                        # config that you have changed is kept too (as .off), for the next enable
dunvex db pitr backup [full|diff|incr]  # a backup now
dunvex db pitr restore --to "2026-12-02 14:30" [--yes]   # this server's time; or 2026-12-02T11:00:00Z, or Unix seconds
```

**From the panel**: Settings › Backup › **Point-in-time recovery** shows the window, when WAL was last archived and
the backups; pick a moment and **Restore to this moment**. The panel restarts and restores before it opens the
database.

A restore, from the panel or the command line:

1. makes a `pg_dump` copy of the database as it is (`backups/before-restore-pitr-<time>.dump`, in the backups list:
   restoring it undoes the restore). Without that copy (a full disk, no `pg_dump`) there is no restore, unless the
   database is damaged: see below;
2. archives the WAL up to now (`pgbackrest check`: a moment of the last few minutes may still be in WAL not archived);
3. stops PostgreSQL, puts back the files of the last backup before the moment (only those that differ), starts it,
   replays the archived WAL up to the moment, and promotes it (a new timeline);
4. has the panel look at what came back: the database opens, its tables can be brought to this version, and it has an
   owner. A database that the panel cannot use goes back to what it was before (see below);
5. writes the outcome to the panel's log, then takes a differential backup as the new starting point.

After a restore, every moment of the window stays within reach, also one that the restore undid: a later restore puts the
database back to what it was then. So a moment that turns out to be the wrong one is no loss: choose another.

It is the whole PostgreSQL that goes back: if another program keeps a database in the same one, that goes back too.

**A damaged database** (its files cannot be read, or PostgreSQL does not start) is what the archive is for: choose a moment
from before the damage. No copy of such a database can be made first, so the restore goes on without one and says so, on
the server and on the page. When PostgreSQL does not start, or lets nobody in, what it had not archived yet is lost too (the
last 5 minutes at most, while archiving works). If the database was damaged at the chosen moment already, the restore says
that as well: choose an earlier one.

A restore is **all or nothing**, and one that has begun goes to its end:

- A lost SSH connection does not stop `dunvex db pitr restore`, and neither does Ctrl+C once the copy (1) is made; before
  that it gives up, and nothing is changed. It starts the service again whatever happens.
- One that the disk has no room for does not begin. PostgreSQL keeps most of the WAL that it replays (a segment of 16 MB
  for every 5 minutes, or more on a busy panel: about 4.7 GB for a moment 24 hours after its backup), and a full disk would
  stop it half way. The refusal says how much room is needed and how much is free: make room, or choose a moment soon after
  a backup.
- One that fails (a damaged backup, for example), or that brings back a database the panel cannot use (a moment from
  before the panel was set up, for example), is undone: the database goes back to what it was before, and the panel and
  the command say why.
- Going back needs room on the disk as well. Where there is too little, a small backup right before the restore makes
  that way short; if even that does not help, the restore does not begin.
- If going back fails too (another pgBackRest is at work, or a file of that backup is damaged, for example), nobody can
  open the database, and the service tries again and again. When that has failed a few times, the copy of step 1 takes its
  place: the panel is back, but without its latest analytics. `dunvex db pitr restore --to …` can be run meanwhile, also
  with another moment. Only where none of the backups can be read any more, or no copy could be made, does PostgreSQL stay
  down: the service's log (`journalctl -u dunvex`) says why, and names the copy.
- If the archive brings the database back, but not its last changes (a bucket that did not answer at that moment, for
  example), the copy of step 1 takes its place at once: nothing that was changed in the panel right before the restore
  is lost, only the latest analytics are missing.
- One that is cut off all the same (the command killed, the service stopped, the server without power) leaves a database
  that is neither what it was nor what it was at that moment, and that PostgreSQL mostly cannot start with. The service
  goes on with it by itself at its next start (`systemctl start dunvex`): three times at most, then it puts the database
  back to what it was. `dunvex db pitr` says when one waits, and `dunvex db pitr restore` can be run again too, with the
  same moment or another one. `dunvex db restore <file>` is refused until then.

**A panel that v1.46.0 or older left down after such a restore** (it does not start, or asks for a new owner) does not go
back by itself. Update it, then run this on the server, with the time a minute before that restore (the time is in the
name of the copy, `before-restore-pitr-<time>.dump`):

```bash
dunvex db pitr restore --to "2026-12-02 14:29"
```

Do it soon: the archive reaches back one to two weeks, and only the newest three copies from before a restore are kept.
Put that `.dump` file somewhere else first. If the server runs its old version again afterwards, update it once more: an
update that did not come up in three starts is taken back.

### When archiving stops

PostgreSQL keeps every WAL segment until the archive has taken it. So an archive that does not work fills the disk, and
a PostgreSQL without room on its disk goes down. The panel looks after that every 5 minutes:

- **Archiving fails** (nothing has got through for 15 minutes): the panel repairs what it can, such as the rights of
  pgBackRest's files or an archive of a database from before, and tries again every hour. PostgreSQL keeps the WAL
  meanwhile: when the cause is gone, nothing is missing. (If you moved the archive to a bucket or another server, and what
  is there belongs to another database, it is left alone, since another server may still use it. The reason then names the
  command that takes it over.)
- **Archiving is paused**: before that WAL fills the disk (it has taken a fifth of the room there was), PostgreSQL lets go
  of it, and at once where there is no backup yet that it belongs to. The database loses nothing by that, but a restore to
  a moment cannot reach the changes from then on. The panel tries again every hour, and archiving begins again with a new
  backup, as soon as the disk has room for one.

The alerts, the webhooks and the bot say when archiving stops and when it goes on. Settings › Backup and `dunvex db pitr`
show the state and the reason, and there is no restore to a moment until it works. `dunvex db pitr enable` tries at once
and says what is wrong. What pgBackRest says to PostgreSQL stands in PostgreSQL's own log (`pg_lsclusters` names the
file); its other logs are in `/var/log/pgbackrest`. An `archive_command` that somebody else has set up stays as it is, and so
does a pgBackRest config that is not Dunvex's.

**When the disk is full already**, PostgreSQL is down, and the panel with it. Make a little room, and start both again:

```bash
journalctl --vacuum-size=50M       # and: apt-get clean, or old backups moved off the server
systemctl restart postgresql
systemctl restart dunvex
```

The panel does the rest within a few minutes. Never delete files in `pg_wal`: without them PostgreSQL does not start.

## A standby server

Replication runs **only over TLS**: the primary lets the standby in with a `hostssl` rule and the standby connects
with `sslmode=require` (setup stops, saying why, when the primary's `ssl` is off). Payments, wallet moves and order
deliveries commit with `synchronous_commit = on` even though the database runs with it off for everything else.

A second server can follow the panel's PostgreSQL by streaming replication and take its place when the first is
lost. It needs the same PostgreSQL major version, 13 or newer, and the same TimescaleDB version (the helper installs
them).

1. **On the standby**: install Dunvex with the installer (it sets up its own PostgreSQL; it is replaced below).
2. **On the primary** (the panel): `dunvex db standby-setup --standby <the standby's IP>`. It makes a replication user
   with a new password, a replication slot (the WAL the standby still needs is kept: at most 8 GB, and no more than half
   of the free room on the disk, so a standby that is gone cannot fill it), lets that address replicate in `pg_hba.conf`, and has PostgreSQL listen on the
   network (one restart). It prints a **join address**: keep it to yourself. Open the PostgreSQL port to the standby
   only.
3. **On the standby**: `dunvex db standby '<join address>'`. It stops Dunvex there, sets the cluster's files aside
   (`<data>.before-standby-<time>`), copies the primary (`pg_basebackup`) and follows it. It takes no writes.
4. **Watch it**: `dunvex db replication` on either server (the standbys and how far behind they are, or what the
   standby receives).

**Switching** (the primary is lost, or for maintenance):

1. make sure the old primary takes no more writes (stop Dunvex and PostgreSQL there);
2. on the standby: `dunvex db promote`: PostgreSQL becomes the primary, gets point-in-time recovery of its own, and
   the `dunvex` user a new password in `db.dsn`;
3. start Dunvex there (`systemctl enable --now dunvex`) and point the panel's domain at it; the nodes follow the domain.

What the database does not hold stays on each server: certificates (obtained again), and the receipts and support
photos in `<home>` (copy those with `rsync -a /usr/local/dunvex/receipts /usr/local/dunvex/support <standby>:/usr/local/dunvex/`
if they matter). The old primary can come back later as the new one's standby (`standby-setup` on the new primary,
`standby` on the old). `dunvex db standby-drop` on a primary forgets a standby that is gone for good (its slot, user and `pg_hba.conf` lines;
PostgreSQL listens on the server only again).

**Valkey** (the free Redis fork) is not needed for one panel and its standby: it comes when two or more panels serve
at the same time (shared sessions and limits).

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
  A run that is killed or runs out of its `-timeout` leaves its server running; the next run stops it and removes its
  folder (`dunvex-pg-*` in the temporary directory).
- **The dev demo** (`go run -tags devseed ./cmd/dunvex`) starts an embedded PostgreSQL 17 too, keeping its data in
  `<home>/pgdata` between runs.
- **TimescaleDB in tests**: the embedded server has no TimescaleDB, so the series run on plain tables there. With
  `DUNVEX_TEST_POSTGRES` pointing at a server that has it (in `shared_preload_libraries`) and a superuser (each test
  database creates the extension), they run on hypertables and continuous aggregates; `TestSeries` logs which.
- `internal/pglocal` is PostgreSQL on the server (clusters, packages, TimescaleDB, pgBackRest, the standby),
  `internal/jobs` the River runner, `internal/pgbus` the LISTEN/NOTIFY bus.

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
- روی پنل، TimescaleDB از مخزن خود Timescale نصب می‌شود و آمار تحلیلی (ترافیک، کاربران آنلاین، سلامت کانفیگ‌ها
  و فیلترها) در جدول‌های دقیقه‌ای با جمع‌بندی ساعتی و روزانه، فشرده‌سازی و حذف خودکار داده‌های قدیمی نگه داشته
  می‌شود. اگر نصب نشود، همان آمار با جدول‌های معمولی و همان پاسخ‌ها کار می‌کند.
- کارهای دوره‌ای پنل (پشتیبان، بررسی سلامت، آمار اپراتورها، ربات تلگرام و …) با صف کار River در همان پایگاه داده
  اجرا می‌شوند؛ به‌روزرسانی ناموفق نودها چند بار با فاصله دوباره امتحان می‌شود.
- رویدادهای زنده با LISTEN/NOTIFY پستگرس بین پروسه‌های پنل جابه‌جا می‌شوند.
- بازگردانی به هر لحظه (pgBackRest): هر تغییر حداکثر ۵ دقیقه بعد بایگانی می‌شود، هر هفته پشتیبان کامل و هر روز
  پشتیبان تفاضلی گرفته می‌شود، و پایگاه داده را می‌توان از پنل (تنظیمات › پشتیبان) یا با
  `dunvex db pitr restore --to "<زمان>"` به هر ثانیه‌ای در یک تا دو هفتهٔ اخیر برگرداند. کل PostgreSQL برمی‌گردد: اگر
  برنامهٔ دیگری هم در همان PostgreSQL پایگاه داده دارد، آن هم برمی‌گردد. پیش از آن یک نسخه از وضع
  کنونی نگه داشته می‌شود؛ بعد از آن نه قطع شدن SSH کار را متوقف می‌کند و نه Ctrl+C. اگر دیسک برای آن جا
  نداشته باشد، شروع نمی‌شود و می‌گوید چقدر جا لازم است و چقدر خالی است: جا باز کنید، یا لحظه‌ای را انتخاب کنید که کمی
  بعد از یکی از پشتیبان‌ها باشد (برای لحظه‌ای ۲۴ ساعت بعد از پشتیبان، حدود ۴٫۷ گیگابایت). اگر بازگردانی ناموفق بماند،
  یا پنل نتواند با پایگاه دادهٔ آن لحظه کار کند (مثلاً لحظه‌ای پیش از راه‌اندازی پنل)، پایگاه داده به وضع قبلش
  برمی‌گردد و پنل دلیلش را می‌گوید؛ و اگر وسط کار بریده شود (مثلاً سرور خاموش شود)، سرویس در شروع بعدی خودش آن را
  تمام می‌کند (`systemctl start dunvex`). اگر برگشتن به وضع قبل هم نشود، سرویس دوباره و دوباره امتحان می‌کند و بعد از
  چند بار، همان نسخهٔ پیش از بازگردانی را جایش می‌گذارد؛ فقط تازه‌ترین تحلیل ترافیک در آن نیست. اگر بایگانی فقط آخرین
  تغییرهای پیش از بازگردانی را ندهد هم همان نسخه بی‌درنگ جایش می‌نشیند تا هیچ تغییری در پنل گم نشود. PostgreSQL تنها وقتی
  خاموش می‌ماند که هیچ‌کدام از پشتیبان‌های بایگانی خوانده نشود یا نسخه‌ای از پیش نباشد: گزارش سرویس
  (`journalctl -u dunvex`) دلیل و نام آن نسخه را می‌گوید.
- پنلی که نسخهٔ 1.46.0 یا قدیمی‌تر بعد از چنین بازگردانی‌ای خوابانده است (بالا نمی‌آید، یا مالک تازه می‌خواهد) خودش
  برنمی‌گردد. آن را به‌روز کنید و بعد روی سرور، با زمانِ یک دقیقه پیش از آن بازگردانی، این را اجرا کنید:
  `dunvex db pitr restore --to "<زمان>"`. زمانش در نام نسخهٔ `before-restore-pitr-<زمان>.dump` هست. زود انجامش بدهید:
  بایگانی یک تا دو هفته عقب می‌رود و از این نسخه‌ها فقط سه تای آخر می‌ماند؛ اول همان فایل را جای دیگری کپی کنید. اگر بعدش
  سرور دوباره روی نسخهٔ قدیمی بود، یک بار دیگر به‌روزش کنید: به‌روزرسانی‌ای که با سه بار شروع بالا نیاید پس گرفته می‌شود.
- وقتی بایگانی کار نمی‌کند، PostgreSQL تغییرها را برای آن نگه می‌دارد و دیسک کم‌کم پر می‌شود. پنل هر ۵ دقیقه نگاه
  می‌کند: آنچه بتواند خودش درست می‌کند، هر ساعت دوباره امتحان می‌کند، و پیش از پر شدن دیسک بایگانی را نگه می‌دارد تا
  PostgreSQL آن فایل‌ها را پاک کند. از پایگاه داده چیزی کم نمی‌شود، ولی بازگردانی به لحظه‌های بعد از آن ممکن نیست تا
  بایگانی با یک پشتیبان تازه دوباره شروع شود. هشدارها، وبهوک‌ها و ربات، ایستادن و دوباره راه افتادنش را خبر می‌دهند.
  `dunvex db pitr enable` همان لحظه امتحان می‌کند و می‌گوید مشکل چیست، و `dunvex db pitr disable` بایگانی را خاموش
  می‌کند؛ پشتیبان‌هایش می‌مانند، و تنظیم pgBackRest هم اگر خودتان عوضش کرده باشید (با پسوند `.off`). بایگانی‌ای که کس
  دیگری برای این PostgreSQL چیده باشد دست نمی‌خورد. اگر بایگانی را به یک باکت یا سرور دیگر برده باشید و آنچه آنجاست مال
  پایگاه دادهٔ دیگری باشد هم دست نمی‌خورد، چون شاید سرور دیگری هنوز از آن استفاده کند؛ پیام خطا دستور لازم را می‌گوید.
- اگر دیسک از قبل پر شده و PostgreSQL خوابیده است، کمی جا باز کنید (مثلاً `journalctl --vacuum-size=50M` و
  `apt-get clean`، یا انتقال پشتیبان‌های قدیمی)، بعد `systemctl restart postgresql` و `systemctl restart dunvex`. بقیه‌اش
  را پنل در چند دقیقه انجام می‌دهد. هیچ فایلی را در `pg_wal` پاک نکنید: بدون آن‌ها PostgreSQL بالا نمی‌آید.
- برای بردن پنلی که روی PostgreSQL است به یک PostgreSQL دیگر، دستورهای بخش «Moving to another PostgreSQL server» را به
  همان ترتیب اجرا کنید.
- پایگاه دادهٔ آسیب‌دیده (فایل‌هایش خوانده نمی‌شود، یا PostgreSQL بالا نمی‌آید) را به لحظه‌ای پیش از آسیب برگردانید.
  از چنین پایگاه داده‌ای نمی‌شود اول نسخه‌ای گرفت؛ بازگردانی بدون آن انجام می‌شود و همین را می‌گوید. اگر PostgreSQL
  بالا نیاید، تغییرهایی که هنوز بایگانی نشده‌اند از دست می‌روند (اگر بایگانی درست کار می‌کرده، حداکثر ۵ دقیقهٔ آخر). اگر
  پایگاه داده در آن لحظه هم آسیب دیده بود، بازگردانی این را هم می‌گوید؛ لحظه‌ای زودتر را انتخاب کنید. بازگردانی یک فایل
  پشتیبان روی پایگاه دادهٔ آسیب‌دیده انجام نمی‌شود، مگر روی سرور و بدون آن نسخه:
  `dunvex db restore --no-copy <فایل>`. اگر پایگاه داده اصلاً باز نشود، فقط برگرداندن به یک لحظه آن را درست می‌کند.
- سرور آماده‌به‌کار: `dunvex db standby-setup` روی سرور اصلی، `dunvex db standby` روی سرور دوم، و
  `dunvex db promote` برای جابه‌جایی. Valkey فقط وقتی لازم است که دو پنل یا بیشتر هم‌زمان کار کنند.
