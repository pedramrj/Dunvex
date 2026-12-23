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
The first scheduled backup waits five minutes after the panel starts, and until the panel has its owner account: there
is nothing to keep before that. A scheduled backup that fails is a `backup` event, and the next try waits 15 minutes,
then 30, then an hour and so on, up to the schedule itself: a cause that stays, such as a missing `pg_dump` or a full
disk, does not dump the database and alert you every minute.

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
(`.tar`, `.dump`, `.db`, `.db.gz`, or any of them encrypted, `.enc`). An encrypted file opens with the saved
passphrase, or the panel asks for it. Dunvex keeps a copy of the current database (`before-restore-…`, the last three
are kept), restarts and puts the backup in place. Everything changed after the backup is gone.

A restore is **all or nothing**:

- The whole file is checked first. One that is not a Dunvex backup, is cut off or damaged, has no owner account in it (it
  was made before the panel was set up: it would leave the panel empty and ask for a new owner), or was made by a newer
  version of Dunvex (v1.47 on v1.46; a later fix, v1.46.3 on v1.46.1, is fine) is refused, with the reason. Nothing
  changes and the panel does not restart. After an update that was taken back, the panel's own backups stay its own.
- The database and the files go in together. If either cannot, both stay as they were, and the page says why. A restore
  cut off in the middle (the server lost power, say) runs again from the beginning at the next start, three times at
  most.
- When the database is damaged, no copy of it can be kept, so the restore is refused and the page says that. Go back to a
  moment from before the damage (below), or run `dunvex db restore --no-copy <file>` on the server to restore the backup
  without that copy.
- The page shows how the last restore went, and the events keep it. The accounts come from the backup too: when it does
  not know your sign-in, the sign-in page says that the backup is restored and asks for the username and password from it.
- The users' keys and links come from the backup as well. Who got **New keys** after it was made has the old ones again:
  press it for them once more.

The same holds for `dunvex db restore <file>`: it refuses such a file before it stops the service, and once the service
is stopped it finishes even if the SSH connection is lost. If the server goes down or the command is killed in the
middle, the service finishes it at its next start, and running the command again starts the service too. A second restore
asked for meanwhile waits for the first.

On a **new server**: install Dunvex, sign in, open Settings › Backup › Restore from a file, and pick the backup. Then
point the domain (or the users' links) at the new address: links follow the server's address in Settings.

## Users from another panel

A backup of 3X-UI, Marzban or Hiddify Manager is not a Dunvex backup: it holds that panel's users, not a Dunvex panel.
**Bring users from another panel**, on the same page, reads it and adds its users to those already here; nothing here is
replaced. Giving such a file to **Restore** opens it there too. First the page shows what would come in, under which
names, and what stays behind with the reason. Nothing changes until you press **Bring users**, and then all of them come
in, or none.

- **What comes**: the users with their data limit and what they used, their expiry (or the days that start with the
  first connection), the reset period, whether they are on, their note, and their subscription links. 3X-UI's device
  limit comes too, and from Hiddify the date the current period began.
- **The old links keep working** once their domain and port reach this server. They open the same user here, whatever the
  user is called, until that user gets **New keys**. Then they have ended, also when the same backup is given again.
  (Links that v1.45 closed are the exception: it did not keep whose they were. Give the backup first, then **New keys**.)
- **Names**: Dunvex names are Latin letters, digits, `_`, `-` and `.`. A Persian or Arabic name is written in Latin
  letters (بهرام کاوه becomes `Bahram_Kaveh`) and the old name goes to the user's note. Two users never share a name.
- **Who is who**: a user is joined to one who is already here only by their old link, their UUID, what an earlier import
  kept of them, or the very same name; a name that was rewritten in Latin letters proves nothing, and neither does one
  that two users of the backup have. What is kept is whose each old link was, also once it is closed, and hashes: from
  3X-UI of the name and password they had there (of the password alone if they had no name) and of the link id that
  3X-UI made for them, which is in its backup also when its subscriptions are off; from Marzban of the name with that
  panel's key; from Hiddify of the UUID. Importing the same file again, or a newer backup of the same panel, adds nobody
  twice, as long as one of these is still the same.
- **With the very same name you choose**: the same person, a new name, or leave them out. The answer is for everybody
  the page asks about. Who was joined by an earlier answer stays joined while the page asks about somebody new. To
  change an answer, close that panel's old links and give its file again: the page asks once more, and a new name then
  gives these people users of their own, which their old links open. (A panel whose links moved to another port or path
  has two entries there: close both. Two panels that had one address are one entry: give both files again, in any
  order.) About people without an old link it asks every time.
- **People who came in with Dunvex 1.45 or older** are known again by their UUID and their link id, also after you
  closed their links here. The page asks about people from 3X-UI without a UUID who had no link id, had one that was
  typed by hand, or whose links were closed while 1.45 was running, which forgot whose they were. All that is left of
  them is their name, or the old name in a user's note. If that fits more than one user here, somebody with an old link
  comes in as a new user, so that the link does not open another person's account.
- **A link id in two panels**: 3X-UI lets its owner type the id in a link by hand, so two panels may have given out the
  same one. It goes on opening the user who had it here first, also after you closed the links and gave the files again.
  The other comes in without it, and the page says how many need their new link.
- **What stays behind**, from Hiddify: its admins (they sign in there by a secret link, here by a name and password), the
  users' links to its Telegram bot, their WireGuard and SSH keys, its proxies, templates, outbounds, other servers,
  certificates, tags and settings. These belong to the old server, and Dunvex has its own. Users deleted in Hiddify are
  left out.
- Only names that are the old server's own can be added to Domains with a certificate; the names of other sites it hid
  behind, of its other servers, or used for DNS alone, cannot.

## Point-in-time recovery

A panel whose PostgreSQL is on its own server also archives every change (pgBackRest): **Point-in-time recovery** on
the same page puts the database back to any second of the last one to two weeks, for example to just before a
mistake. It shows the window, when the last change was archived and its own backups (a full one weekly, a
differential one daily; **Back up now** takes one). Pick a moment and **Restore to this moment**: the panel keeps a
copy of the database as it is (`before-restore-pitr-…` in the list above: restoring it undoes this), restarts, and
restores before it serves again. The page waits for it and says how it went. A restore that the server's disk has no room
for does not begin (the page says how much it needs), one that fails is undone, and one that is cut off is finished at the
panel's next start. One that brings back a database the panel cannot use is undone too: at a moment from before the
panel was set up, for example, it would be empty. A database that is damaged cannot be copied: it goes back without that
copy, and the page says so. These backups stay on the server: the ones above, sent off it, are what a lost server needs.

When archiving stops, the page and the alerts say so and why, and there is no restore to a moment until it works again.
The panel tries that by itself every hour, and never lets the disk fill up for it.
See [DATABASE.md](DATABASE.md).

A pg_dump backup holds the panel's own tables; the analytics series are left out (point-in-time recovery keeps them).

## API

All owner only.

| Method | Path | |
| --- | --- | --- |
| GET | `/backups` | Settings (secrets left out), the backups on the server, recent runs, the next one (0 until the panel has an owner), and `lastRestore`: `at`, `from`, `rows`, or the `error` that stopped it (nothing was changed, unless it is `broken` too: then the database from before did not go back either, or files of the backup are still here). `lastMoment` is the last restore to a moment (`at`, `target`, the `error` when it did not go through, which also says what the database is now: mostly what it was before, and a `note` when there is no copy of the database from before it), and `restoring` says whether a restore of either kind is being prepared or waits for the restart: ask for it when the answer to one got lost |
| PUT | `/backups/settings` | `hours`, `keep`, `telegram`, `passphrase` / `clearPassphrase`, `s3` (`endpoint`, `region`, `bucket`, `prefix`, `access`, `secret`) / `clearS3` |
| POST | `/backups` | Make one now; `{"offsite": true}` sends it too |
| POST | `/backups/check-bucket` | Write a test file to a bucket (the saved secret when none is given) |
| GET | `/backups/{name}` | Download one |
| DELETE | `/backups/{name}` | Delete one |
| POST | `/backups/{name}/restore` | Restore it (`{"passphrase": …}` when it is encrypted with another one). 200 means that the file is good and the panel restarts to restore it; `lastRestore` then says how it went |
| GET | `/restore` | Whether a restore may begin: 200, or 403 with `code` `step_up` when the password has to be confirmed first (`POST /account/step-up`, `{"password": …, "code": …}`). Ask before you send a large file: over plain HTTP a refusal in the middle of it gets lost |
| POST | `/restore` | Restore an uploaded file (form fields `file`, `passphrase`). A file that cannot be restored is a 400, and nothing changes: `needPassphrase` when it does not open, `panel`, `title` and `users` when it is another panel's (give it to `/migrate/read`) |
| GET | `/backup` | A fresh plain `.db`, as before |
| GET | `/backups/pitr` | Point-in-time recovery: `enabled` (or `reason`), `state` of the archiving (`on`, `fails` or `paused`, with `why`), the window `from`–`to`, `archived` / `failed` (when WAL was last archived, the last failure), `backups`, a `pending` restore, the `last` one |
| POST | `/backups/pitr/restore` | `{"to": <Unix seconds>}`: restore to that moment at the restart that follows (409: WAL archiving fails or is paused, the archive lacks the changes from then, or the disk has no room for it) |
| POST | `/backups/pitr/backup` | `{"type": "full" \| "diff" \| "incr"}`: a backup now (in the background) |
