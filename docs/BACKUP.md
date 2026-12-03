# Backups

A backup is the panel's database: users and their usage, protocols and their keys, servers, routing, settings,
sales and the bot. Certificates are not in it: a new server gets its own again. With a backup, a lost server costs
only the time to install Dunvex on a new one and restore.

## What a backup holds (v1.43)

A backup is a **bundle**: a plain tar (`tar -tf dunvex-….tar` lists it) with `manifest.json` (each file's size and
SHA-256), `database.dump` (pg_dump), `certs/` (the panel's identity that paired nodes pin, and its certificates),
`receipts/` (payment receipts) and `support/` (photos sent to support). With a passphrase the whole bundle is
encrypted (`.tar.enc`). Restoring one on a **new server** gives it back control of the nodes (they pin the old
identity) and the media, not only the rows.

- On restore the identity is always put back (the replaced one is kept as `panel-client.*.before-restore-<time>`);
  other certificates and media are added only where nothing is in their place, so a newer certificate or receipt is
  never overwritten. A bundle whose files do not match its manifest is refused.
- Telegram takes files up to 50 MB: a bigger bundle goes there **without its media** (the caption says so); the full
  copy stays on the server and in the bucket.
- From SSH: `dunvex db restore <file>` takes bundles too; for an encrypted one set
  `DUNVEX_BACKUP_PASSPHRASE=…` first.
- Older database-only backups (`.dump`, `.db`, `.db.gz`) still restore as before.

## Automatic backups

**Settings › Backup**. By default Dunvex takes a backup **every 6 hours** (1, 2, 3, 6, 12 or 24, or only by hand) and
keeps the newest **14** on the server (1 to 500), in `<home>/backups`. It also takes one **before every panel update**.
The first scheduled backup waits five minutes after the panel starts. A scheduled backup that fails is a `backup` event,
and the next try waits 15 minutes, then 30, then an hour and so on, up to the schedule itself: a cause that stays, such
as a missing `pg_dump` or a full disk, does not dump the database and alert you every minute.

Each backup is a consistent copy of the database made by `pg_dump` (its custom format, compressed):
`dunvex-<server>-<date>-<time>.dump`. Backups from before PostgreSQL (`.db`, `.db.gz`) still restore. See
[DATABASE.md](DATABASE.md).

## Off the server

A copy that stays on the server is lost with it. Two places take copies:

- **Telegram**: each scheduled backup goes to the bot's admins as a file (on by default once the bot is set up). The
  daily report then no longer attaches one of its own. Telegram takes files up to 50 MB from bots.
- **An S3-compatible bucket**: Cloudflare R2, ArvanCloud, Backblaze B2, MinIO, AWS or any other. Give the endpoint
  (`https://…`), the bucket, the region (`auto` for R2; `us-east-1` when empty), an access key and its secret, and
  optionally a folder. **Check** writes a small test file, so you know the settings work before a backup needs them.
  Dunvex signs its uploads itself (Signature Version 4, checked against AWS's own published example). Use a private
  bucket and a key for this alone, and a lifecycle rule to remove old copies there.

**Back up and send** makes one now and sends it too. A backup that could not reach Telegram or the bucket stays on the
server, and the failure is a `backup` event: an alert in the bot and for webhooks that follow it. The **Recent backups**
list shows where each copy went (server, Telegram, bucket) and why one did not.

## Encryption

With a **passphrase** (8 characters or more), every backup is encrypted (AES-256-GCM with a key made by scrypt) and
named `….db.gz.enc`: the copies on the server, in Telegram and in the bucket. Without the passphrase they do not
open, and a changed file is refused, not half-restored.

The panel keeps the passphrase so scheduled backups can use it. **Keep it somewhere off the server too**: on a new
server, an encrypted backup needs it. Removing the passphrase makes later backups plain again; older encrypted copies
still need the old one.

## Restore

From the list (**Restore** next to a backup), or **Restore from a file** with a backup from Telegram or the bucket
(`.db`, `.db.gz` or `.db.gz.enc`). An encrypted file opens with the saved passphrase, or the panel asks for it.
Dunvex keeps a copy of the current database (`before-restore-…`, the last three are kept), puts the backup in place
and restarts. Everything changed after the backup is gone.

On a **new server**: install Dunvex, sign in, open Settings › Backup › Restore from a file, and pick the backup. Then
point the domain (or the users' links) at the new address: links follow the server's address in Settings.

## Point-in-time recovery

A panel whose PostgreSQL is on its own server also archives every change (pgBackRest): **Point-in-time recovery** on
the same page puts the database back to any second of the last one to two weeks, for example to just before a
mistake. It shows the window, when the last change was archived and its own backups (a full one weekly, a
differential one daily; **Back up now** takes one). Pick a moment and **Restore to this moment**: the panel keeps a
copy of the database as it is (`before-restore-pitr-…` in the list above: restoring it undoes this), restarts, and
restores before it serves again. These backups stay on the server: the
ones above, sent off it, are what a lost server needs. See [DATABASE.md](DATABASE.md).

A pg_dump backup holds the panel's own tables; the analytics series are left out (point-in-time recovery keeps them).

## API

All owner only.

| Method | Path | |
| --- | --- | --- |
| GET | `/backups` | Settings (secrets left out), the backups on the server, recent runs, the next one |
| PUT | `/backups/settings` | `hours`, `keep`, `telegram`, `passphrase` / `clearPassphrase`, `s3` (`endpoint`, `region`, `bucket`, `prefix`, `access`, `secret`) / `clearS3` |
| POST | `/backups` | Make one now; `{"offsite": true}` sends it too |
| POST | `/backups/check-bucket` | Write a test file to a bucket (the saved secret when none is given) |
| GET | `/backups/{name}` | Download one |
| DELETE | `/backups/{name}` | Delete one |
| POST | `/backups/{name}/restore` | Restore it (`{"passphrase": …}` when it is encrypted with another one) |
| POST | `/restore` | Restore an uploaded file (form fields `file`, `passphrase`) |
| GET | `/backup` | A fresh plain `.db`, as before |
| GET | `/backups/pitr` | Point-in-time recovery: `enabled` (or `reason`), the window `from`–`to`, `archived` / `failed` (when WAL was last archived, the last failure), `backups`, a `pending` restore, the `last` one |
| POST | `/backups/pitr/restore` | `{"to": <Unix seconds>}`: restore to that moment at the restart that follows |
| POST | `/backups/pitr/backup` | `{"type": "full" \| "diff" \| "incr"}`: a backup now (in the background) |
