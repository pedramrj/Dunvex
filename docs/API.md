# Dunvex API

Everything the panel does goes through this JSON API, so scripts and bots can do it too.

## Address

```
http(s)://<server>:<panel port>/<panel path>/api/<endpoint>
```

For example `http://203.0.113.10:443/kzqpagpimgim/api/users`. The panel path is the secret part of the
panel address (`dunvex info` shows it).

## Signing in with an API key

Make a key in the panel under **Security › API keys**. It is shown once; copy it then.

```bash
curl -H "Authorization: Bearer dvx_…" http://203.0.113.10:443/kzqpagpimgim/api/users
```

- A key acts as the admin who made it, with that admin's role (owner, admin, reseller, or the scope of a Support or
  Finance team member).
- A **read-only** key can only use `GET`.
- No key can manage accounts, sessions, other keys or admins, or restore a backup. Those need a
  person signed in to the panel.
- Keys can expire (30, 90 or 365 days, or never). Deleting a key stops it at once.
- Only a SHA-256 of each key is stored on the server.

Requests from the browser panel use the session cookie and must send `X-Dunvex: 1` on changes;
requests with an API key do not need that header.

## Endpoints

Role: **R** any admin (resellers see only their own users), **A** admin or owner, **O** owner only.

| Method | Path | Role | What it does |
|---|---|---|---|
| GET | `/overview` | R | Dashboard numbers: users, traffic, devices, cores, and this server's `clock` ([CLOCK.md](CLOCK.md)) |
| GET | `/status` | R | Server load, live speed, core state |
| GET | `/diagnostics` | R | What a problem report to the makers of Dunvex may carry: the version and newest release; for admins also the system, cores and protocols by catalog id with counts (no address, domain, port, name or error text) |
| GET | `/events?limit=200` | A | Event log |
| GET | `/network/geo` | A | The server's own location |
| GET | `/network/clients` | A | Devices of the last 5 minutes by country (counts only, looked up offline) |
| GET | `/nodes` | A | Other servers with their state; a relay also has `country` (the owner's choice, `""` = from its address) and `region` (the country it stands in); each server's status has its `clock` ([CLOCK.md](CLOCK.md)) |
| POST | `/nodes` | O | Add a server: `{"name":"Frankfurt","token":"dvxnode1.…"}` (pairs at once); a relay adds `"role":"relay","relayTarget":0,"relayShift":0,"relayOnly":false` and may add `"country":"RU"` (see [RELAY.md](RELAY.md)) |
| PUT | `/nodes/{id}` | O | Rename, change the address or the domain (`"domain":"de.example.com"`), set a relay's country (`"country":"RU"`, `""` = from its address), or turn a server off and on |
| PUT | `/nodes/{id}/names` | O | A server's or relay's other names, configs through each (see [NODES.md](NODES.md)) |
| POST | `/nodes/{id}/point` | O | Make one of its names point at it through Cloudflare |
| POST | `/nodes/{id}/update` · `/nodes/update` | O | Bring one node, or every node that is behind, to the panel's version (see [NODES.md](NODES.md)) |
| DELETE | `/nodes/{id}` | O | Remove a server and its protocols (the node is released) |
| POST | `/nodes/{id}/sync` | A | Sync a server now |
| GET | `/users` | R | All users with usage and status, and the country each is counted in (`"country":{"code":"IR","from":"detected"}`, `from` being `user`, `tag`, `detected`, `seen` or `default`); `?tag=vip&tag=iran` keeps users with every tag (see [USERS.md](USERS.md)) |
| GET | `/users/tags` | R | The tags in use and how many users carry each, the most used first |
| POST | `/users` | R | Create users: `{"name":"sara","dataLimit":32212254720,"durationDays":30,"ipLimit":2,"tags":["vip"]}` |
| POST | `/users/bulk` | R | Act on many users at once; `"action":"tag"` or `"untag"` with `"tag":"vip"` adds or removes a tag |
| GET | `/users/{id}` | R | One user, with connected devices |
| PUT | `/users/{id}` | R | Change a user (limit, expiry, protocols, note, `"region":"RU"` for the user's country with `""` to find it by itself…) |
| DELETE | `/users/{id}` | R | Delete a user |
| POST | `/users/{id}/reset` | R | Reset the user's usage |
| POST | `/users/{id}/regenerate` | R | New keys for every protocol and a new subscription link. All from before ends, also the links of an old panel, but not what has one link for everybody (see [USERS.md](USERS.md#new-keys)) |
| GET | `/users/{id}/usage` | R | Hourly usage history |
| GET | `/users/{id}/configs` | R | Share links and subscription address. `held`: a line that users do not get (SOCKS, HTTP); only the owner and the admins see it here, resellers and support do not. `content`: who else can read it (`relay` the server inside the country, `app`, `open`) |
| GET | `/presets` | A | Every protocol preset and its fields, and what it hides: `content` (who else can read it: `cdn`, `app` whoever poses as the server, `open` everyone on the way, none: nobody) and `looks` (`web`, `odd`, `vpn`) |
| GET | `/presets/ready` | A | What the server has for the protocols that depend on it: `{"domain":true}` once it has its own domain (the CDN protocols need it) |
| GET | `/inbounds` | A | Inbounds with their errors |
| POST | `/inbounds` | A | Add an inbound: `{"preset":"vless-reality-universal","port":443,"params":{"sni":"www.speedtest.net"},"nodeId":0}` (`nodeId`: the server, 0 = this one) |
| PUT | `/inbounds/{id}` | A | Change an inbound. `params.names` picks the names that give configs (`["@direct","cdn2.example.com","@relay:3"]`; empty = all) |
| GET | `/inbounds/{id}/names` | A | Every way to reach the inbound (`options`: `key`, `kind` `direct`/`cdn`/`mirror`/`name`/`relay`, `name`, `label`, `server`) and the keys it picked |
| DELETE | `/inbounds/{id}` | A | Remove an inbound |
| GET | `/privacy` | A | The privacy questions that wait for the owner (`asks`: `key`, `names`); empty when there is nothing to ask |
| POST | `/privacy` | A | Answer one: `{"key":"ovpn6","yes":true}` (`ovpn6` IPv6 inside OpenVPN, `plain` users go on getting the SOCKS and HTTP lines, `cdnseal` a CDN line the CDN cannot read); the answer is kept and the question does not come back |
| POST | `/tools/sni` | A | Test Reality SNI candidates |
| GET | `/tools/qr?text=…` | R | QR code (SVG) |
| GET | `/cores` | A | Xray and sing-box versions and state |
| POST | `/cores/apply` | A | Rebuild and reload the core configs |
| GET | `/cores/{name}/logs` | A | Recent core log lines |
| GET | `/cores/{name}/config` | O | The generated core config |
| POST | `/cores/{name}/install` | O | Install or update a core |
| GET / PUT | `/settings` | O | Read or change settings |
| GET | `/broadcasts` | R | Broadcast audiences, the bot's state and the history; see [BROADCAST.md](BROADCAST.md) |
| POST | `/broadcasts` | R | Send a message to users through the Telegram bot (or a test to the bot's admins); `"audience":"tag","tag":"vip"` reaches one tag; `"channel":"app"` or `"both"` sends to the Dunvex app |
| POST | `/broadcasts/count` | R | How many of the picked users the bot can reach |
| POST | `/broadcasts/{id}/cancel` | R | Stop the running broadcast |
| POST | `/broadcasts/app/{id}/cancel` | R | Take back a notification to the Dunvex app; see [NOTIFICATIONS.md](NOTIFICATIONS.md) |
| GET / PUT | `/notify/settings` | O | The app's automatic notifications and how often it checks |
| GET | `/backups` | O | Backup settings, the backups on the server, recent runs, whether a restore is under way and how the last ones went; see [BACKUP.md](BACKUP.md) |
| PUT | `/backups/settings` | O | Schedule, rotation, Telegram, passphrase, S3 bucket |
| POST | `/backups` | O | Make a backup now (`{"offsite": true}` sends it to Telegram and the bucket) |
| POST | `/backups/check-bucket` | O | Write a test file to an S3-compatible bucket |
| GET / DELETE | `/backups/{name}` | O | Download or delete a stored backup |
| POST | `/backups/{name}/restore` | O | Restore a stored backup (the panel restarts) |
| GET / POST | `/restore` | O | Whether a restore may begin (the password may have to be confirmed first), or restore an uploaded backup (the panel restarts) |
| GET / PUT | `/trial` | O | The bot's free trial: settings, numbers and the latest trials; see [TRIAL.md](TRIAL.md) |
| GET | `/support` | R | The support inbox: conversations, counts and the bot's state; the rest is in [SUPPORT.md](SUPPORT.md) |
| GET | `/support/threads/{id}` | R | One conversation with the user beside it and its messages |
| POST | `/support/threads/{id}/reply` | R | Answer through the bot: `{"text":"…"}` or a form with `text` and `photo` |
| GET / PUT | `/support/settings` | O | Support on/off, guests, alerts, rate and length limits, retention, the note |
| GET | `/backup` | O | Download the database |
| GET | `/migrate` | O | Users brought from other panels: each import with its old links' addresses and how many links it keeps working, and the server's public address |
| POST | `/migrate/read` | O | Read another panel's backup (3X-UI, Marzban, Hiddify Manager) as a form with `file` and optional `links` (old subscription links, one per line); answers what would come in, how many are already here (`here`), may be here (`clashes`: by the very same name, an earlier answer or an old note) or get a new name (`renamed`), about whom you decide (`asked`: `user`, `name`, `as`, `before`, `answer`), and what stays behind (`left`: `code`, `n`); changes nothing |
| POST | `/migrate/import` | O | Bring the users of a read backup in: `{"id":"…","onClash":"link","answers":{"12":"rename"},"domains":true}` (`onClash`: `link`, `rename` or `skip`, for everybody in `asked`; `answers` says it for one of them, by their `user`; `domains` adds the old links' names with a certificate): all of them, or none; answers `created`, `linked`, `skipped`, `renamed` and `left` as it turned out. Their old links keep working |
| DELETE | `/migrate/{id}` | O | Forget an import: its old links stop opening and the names kept only for them leave Domains. Whose links they were is remembered, so that the next backup of that panel finds the same people |
| GET / POST | `/update` | O | Check for, or install, a new Dunvex version |
| GET | `/versions` | A | Every server's version against the newest release (`?check=1` looks it up now); `night`: the next night brings what is behind up to date, `failed`: the newest one did not work on the panel's server |
| POST | `/versions/update` | O | Update everything: this server first (it restarts, the others follow), else the others now |
| POST | `/users/{id}/renew` | R | Renew a user with a plan: `{"planId":1}` |
| GET / PUT | `/routing` | O | Blocking, the served countries' own sites (`domestic`, `clientDomestic`), how the servers look site names up (`names`) and WARP; the rest is in [ROUTING.md](ROUTING.md) and the filtering in [FILTERING.md](FILTERING.md) |
| POST | `/routing/guard/update` | O | Download the security engine's threat lists now |
| GET | `/notice/preview` | R | A notice page as users see it: `?kind=blocked\|ended\|warning&lang=fa\|en&mode=fear\|calm` |
| GET | `/metrics` | A | Prometheus metrics (a read-only API key is enough); see [INTEGRATIONS.md](INTEGRATIONS.md) |
| GET | `/health` | A | The last config health report; see [CONFIG-HEALTH.md](CONFIG-HEALTH.md) |
| POST | `/health/check` | A | Start a config health check now (it runs in the background) |
| GET | `/signals` | A | "Seen from" the relays' countries (the relays with their `country`, each config's last result per relay), every server's IP wear and OONI's view (`ooni`); see [COUNTRIES.md](COUNTRIES.md) and [IRAN-2026.md](IRAN-2026.md). `/iran` is its older name and still answers, here and below |
| PUT | `/signals` | O | `{"every": 30, "wearGB": 50, "wearDays": 4, "ooni": false}`: the check's schedule in minutes (0, 10, 30, 60, 180, 360; 0 = off), the wear threshold, and whether to look the configs' names up in OONI's public data (off by default) |
| POST | `/signals/check` | A | Ask every relay for a round now (409 while the check is off) |
| POST | `/signals/wear/{id}/reset` | O | Start a server's wear count again (`0` = this server, else a node id) |
| GET | `/regions` | A | The countries: those served, the default, a country per tag, every profile with how many users and relays it has, and the users seen this week in countries that have a profile but are not served; see [COUNTRIES.md](COUNTRIES.md) |
| PUT | `/regions` | O | `{"served": ["IR","RU"], "default": "IR", "tags": {"moscow": "RU"}}`, any of them: at least one country, the default among those served, and only codes that have a profile |
| GET / POST | `/webhooks` | O | Webhooks; editing, tests and deliveries are in [INTEGRATIONS.md](INTEGRATIONS.md) |
| GET / PUT | `/domains` | O | Every name, its DNS check, the certificate; the rest (`/domains/check`, `/domains/cert`, `/domains/cloudflare`, `/domains/point`) is in [DOMAINS.md](DOMAINS.md) |
| GET / PUT | `/cdn` | O | The first CDN name (or `?name=` another): links through it and its clean addresses; `POST /cdn/check` and `POST /cdn/cloudflare` are in [CDN.md](CDN.md) |
| GET | `/billing/plans` · `/billing/orders` · `/wallet` | R | Plans, orders and your wallet; the rest is in [BILLING.md](BILLING.md) |

Signed-in panel only (not API keys): `/me`, `/account`, `/account/2fa/*`, `/account/sessions` (list,
`DELETE /account/sessions/{id}`, `POST /account/sessions/others`), `/account/keys`, `/admins`, `/restore`,
the restores of stored backups, and `POST /migrate/import`.

Errors come back as `{"error": "…"}` with a 4xx or 5xx status.
