<div align="center">

<img src="web/public/brand/dunvex-logo-512.png" alt="Dunvex" width="200">

**A light, all-in-one VPN panel: every line, one interchange.**

Xray and sing-box behind one panel, with 39 protocol presets, exact per-user accounting and a one-line install.

[![Latest release](https://img.shields.io/github/v/release/pedramrj/Dunvex?style=flat-square&label=release&labelColor=0f172a&color=3b82f6)](https://github.com/pedramrj/Dunvex/releases/latest)
[![License: AGPL-3.0-or-later](https://img.shields.io/badge/license-AGPL--3.0--or--later-3b82f6?style=flat-square&labelColor=0f172a)](LICENSE)
[![Linux on amd64 and arm64](https://img.shields.io/badge/linux-amd64%20%7C%20arm64-3b82f6?style=flat-square&labelColor=0f172a)](#install)

[English](#english) &nbsp;|&nbsp; [فارسی](#فارسی)

</div>

<br>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screens/overview-en-dark.webp">
  <img src="docs/screens/overview-en-light.webp" alt="The Dunvex Overview: live traffic, server resources, the network on a globe and config quality">
</picture>

<p align="center"><sub>The Overview, shown with sample data.</sub></p>

## English

Dunvex runs Xray and sing-box side by side behind a single panel. One command installs it on a fresh server. From
there it serves the panel, the subscription page and Reality on the same port, counts every user's traffic exactly
across both cores, and grows from one server to several servers and relays while each user keeps a single
subscription.

### Install

```bash
bash <(curl -Ls https://raw.githubusercontent.com/pedramrj/Dunvex/main/install.sh)
```

Run it as root on Ubuntu, Debian, CentOS, AlmaLinux, Rocky Linux, Fedora or Arch, on amd64 or arm64. The installer
logs each step with download progress and a checksum check, then prints the panel address and a **one-time setup
link**, also as a QR code. Open the link and choose your own username and password: there is no generated password to
copy, and `dunvex info` shows the link again until it has been used.

The first install already serves every protocol that needs no domain: VLESS Reality and Reality XHTTP, TrustTunnel
and the Telegram proxy on TCP 443, Hysteria2 on UDP 443, AmneziaWG and Mieru on a port each, and the xICMP ping
tunnel. Add a user and share the link; switch off whatever you do not need on the Protocols page. The CDN protocols
and the DNS tunnels need a domain of your own and are added later.

**One port for everything.** The panel, the subscription page and Reality share TCP 443. A connection that names a
Reality SNI goes to Reality and everything else reaches the panel, so a stranger who opens the IP sees nothing but an
empty 404. Hysteria2 takes UDP 443 and looks like ordinary HTTP/3. Other Reality protocols can join 443 under their
own SNI; protocols that need a TLS certificate keep a port of their own.

### Run it from SSH

The same one-line command takes `update` to install the latest release, `node` to prepare another server for this
panel (it prints a token for **Servers&nbsp;› Add server**), or `uninstall` to remove Dunvex after backing up its database.

`dunvex menu` opens a full-screen control centre, and opens by itself when root logs in over SSH (`q` drops to the
shell; `dunvex login-menu off` stops it). Its ten sections are a live dashboard (CPU, RAM and disk, download and
upload charts, 24-hour traffic, users, protocols and recent events), Users, Analytics, Protocols, Servers, Live logs,
Backups, Service, Network, and a login card with a QR code. Keys `1` to `9` and `0` open them, and the letter in
brackets runs an action (in Service: `r` restart, `u` update, `c` cores, `p` panel port, `a` admin login, `b` back
up, `m` menu at SSH login, `d` database, `x` uninstall). `Ctrl+P` opens a command palette and `?` lists every key.
Risky actions ask first, and the mouse works too.

In a phone's SSH app the menu shows one page at a time, made for a screen 40 columns wide. A section opens with its
number, with the letter underlined in its name, or with a tap; `Space` shows more, `q` goes one step back, and a link can
be copied in one piece. Nothing needs Esc, Tab, Ctrl or the arrow keys. The installer fits that screen too: what is too
long goes on in the next line, and the setup link stands alone, ready to copy.

Set `DUNVEX_PLAIN=1` for plain installer output. If the server cannot reach GitHub, copy the binary over and install
from it with `DUNVEX_BINARY=/root/dunvex bash install.sh`.

### Protocols

Thirty-nine presets, thirty ready and nine in beta, each validated against the real cores: Xray 26.11, sing-box 1.14,
mtg 2.3, amneziawg-go 3.1, mita 3.39 and TrustTunnel 1.3.

| Family | Presets |
| --- | --- |
| Reality | VLESS with Vision, Vision universal, XHTTP or gRPC; Trojan |
| TLS and CDN | VLESS over XHTTP, WebSocket, HTTPUpgrade or gRPC; Trojan over WebSocket or TLS; VMess over WebSocket, with or without TLS; post-quantum VLESS Encryption over XHTTP, which also works behind a CDN on HTTP ports |
| QUIC and UDP | Hysteria2 on Xray, or on sing-box with a masquerade site, obfuscated with Salamander or the experimental Gecko; TUIC v5; VMess over mKCP |
| VPN | WireGuard; AmneziaWG 3.1 and 2.0, WireGuard that DPI does not recognise, with a `.conf` file and QR code per user; OpenVPN over UDP or TCP, with an `.ovpn` file for OpenVPN Connect, OpenVPN GUI, Tunnelblick and routers, each user signing in with their own name and password |
| Looks like HTTPS | NaiveProxy, AnyTLS, ShadowTLS v3, and TrustTunnel, AdGuard's HTTP/2 and HTTP/3 VPN for its own apps and Shadowrocket, which can share 443 with the panel and Reality |
| Shadowsocks and proxies | Shadowsocks 2022, Shadowsocks for Outline, SOCKS5, HTTP |
| Shutdowns | DNS tunnels (XDNS, dnstt, Slipstream and VayDNS) sharing port 53, with any resolver you name, including a domestic one that still answers during a shutdown; the xICMP ping tunnel for networks where only ping gets through; and an emergency pack: one offline file each user saves beforehand, with these routes, what to install, and how to reach Psiphon and Tor |
| Also | Mieru over TCP or UDP, with no fixed pattern, for Clash.Meta apps, Karing and Exclave; a built-in SSH proxy for Hiddify, SlipNet, Clash.Meta, sing-box, NetMod and HTTP Injector; the MTProto Telegram proxy, which can share 443 |

In beta: OpenVPN, the four DNS tunnels, xICMP, VLESS Encryption and VMess over mKCP. Each protocol, the apps that open
it and what was tested are in [docs/PROTOCOLS.md](docs/PROTOCOLS.md).

### Users and subscriptions

- **Accounts.** Data limits, expiry dates, a clock that starts on first connection, daily, weekly or monthly resets,
  per-protocol access and bulk actions. Your own tags (`vip`, `family`, a city) filter the Users page alongside users
  running out, never connected, unlimited or under a reseller, and any action then applies to exactly that group.
  See [Users](docs/USERS.md).
- **Live changes.** Adding, limiting or renewing a user reaches Xray at once, without disconnecting anyone else.
- **Device limits.** Set how many devices may connect at once, and see each user's connected addresses.
- **Exact usage.** Traffic is counted per user across both cores, with hourly history, live speed and who is online.
- **Subscriptions that fit the app.** Links, Clash Meta and sing-box JSON, plus whole Xray configs with routing and DNS
  for v2rayNG, v2rayN and Streisand. The user page has QR codes and one-tap import for Hiddify, v2rayNG, Happ,
  Streisand, V2Box, Shadowrocket, NekoBox, sing-box and Clash. See [Xray JSON](docs/XRAY-JSON.md).
- **Ordered by operator.** Dunvex learns which protocol and path, straight or through which relay, carries traffic
  for users on each operator, and lists every user's configs in that order for their own operator.

### Sales and support

- **Sales.** Plans sold in a web shop, through the Renew button on every user page and in the Telegram bot, in one
  currency or several (Toman, Rial, dollars, USDT, rubles, yuan, lira, dirhams, rupees or your own), with a price per
  plan in each. Payment by card to card (a receipt photo approved in one tap), ZarinPal (verified online, with a test
  mode), USDT on TRON or TON, or Toncoin (found on the chain automatically, with no account or API key). Resellers top
  up a wallet and pay for each user from it at their own discount. See [Sales](docs/BILLING.md).
- **Telegram bot.** Status, users, a one-line new user, renewals, backups, alerts and a daily report; users receive
  usage warnings.
- **Free trial.** Someone new to the bot gets a short subscription in one tap, with the data, hours, devices and
  protocols you choose, once per Telegram account, behind an optional channel to join and a daily cap. When it ends
  the bot offers a plan, trials nobody bought are removed, and the panel counts how many bought.
  See [Free trial](docs/TRIAL.md).
- **Broadcast.** One message to everyone, the active users, those running out or ended, or users you pick, with each
  person's name, days and data filled in, a live preview, a test to yourself and progress you can stop. Resellers
  reach only their own users. See [Broadcast](docs/BROADCAST.md).
- **App notifications.** The same audiences, through Telegram, the Dunvex app or both: a title and text in any of the
  app's nine languages, what tapping it does, a priority, a send time and an end, delivered and read counts, and taking
  it back. The panel delivers them itself, with no Google or other service, over the subscription's own addresses. Automatic
  ones too: the subscription ending, data at 80% and 100%, a new app version, a relay in shutdown mode, a new server.
  See [Notifications to the Dunvex app](docs/NOTIFICATIONS.md).
- **Support inbox.** Users write to the bot's support line in text or pictures. Each person becomes one conversation
  on the Support page, beside their subscription; answers go back through the bot, receipts show when a message
  reached the team, was opened and was answered, and you can reply from Telegram too. See [Support](docs/SUPPORT.md).

### Servers and relays

- **Several servers.** Run the installer with `node` on another server and paste its token under
  **Servers&nbsp;› Add server**. Each protocol runs where you choose, users get one subscription covering every server, and
  their usage, devices and limits are counted in one place. Panel and nodes talk over mutual TLS with pinned
  certificates; a node can have its own domain and Let's Encrypt certificate, so NaiveProxy and the CDN protocols run
  there too, and nodes update to the panel's version in one click, even without GitHub. See [Servers](docs/NODES.md).
- **Relays.** A server inside a censoring country (Iran, China, Russia…) in front of one abroad forwards every protocol unchanged, TCP and UDP, encrypted end to
  end. Users get an extra config through it, or only through it, and the Servers page shows each relayed port with
  its traffic and delay. In reverse mode the server abroad connects to the relay over pinned TLS links, so nothing has
  to connect out of the country. Reverse relays and the Bridge carry each user's own address, so devices, limits and the live
  map see the real user. See [Relays](docs/RELAY.md).
- **Bridge.** An encrypted tunnel between a relay inside the country and the server abroad that runs over several carriers at
  once (ICMP, fake TCP, UDP, TLS through a CDN, and DNS) and fails over to whichever is getting through.
  See [Bridge](docs/BRIDGE.md).
- **Shutdown-ready relays.** A Bridge relay watches its own network and, when a shutdown comes, wakes the carriers
  and the emergency configs (on its own domain in that country, `.ir` in Iran) that wait for one; it spreads its link over several addresses
  abroad and can go through a whitelisted relay. See [Shutdown-ready relays](docs/SHUTDOWN-RELAYS.md).
- **Domains.** Every name of the panel on one page: direct names, CDN names and subscription-only names. Each name's
  DNS is checked, with a one-click fix through Cloudflare; one Let's Encrypt certificate covers them all, validated
  over HTTP or Cloudflare DNS and renewed by itself, and a server without a domain can certify its IP.
  See [Domains](docs/DOMAINS.md).
- **CDN helper.** The CDN protocols behind Cloudflare, with configs through the CDN name plus one per clean address.
  A check tries the DNS, each protocol through the CDN and straight to the server, and each clean address, and
  explains Cloudflare's errors; one click with your own API token, never saved, creates the proxied record and fixes
  SSL/TLS and WebSockets. See [CDN](docs/CDN.md).

### Routing and anti-censorship

- **Countries.** A profile for each country that censors: Iran, China, Russia, Turkmenistan, Myanmar, Pakistan,
  Turkey, the Gulf states, Egypt, Belarus, Vietnam, Uzbekistan, Kazakhstan, Venezuela, Cuba and Ethiopia. Each user's
  and relay's country, set by you or found from their address on the server itself, decides the order of their
  configs, the sites that open directly, the emergency configs they get and what the panel advises, with every
  finding dated and sourced. See [Countries](docs/COUNTRIES.md).
- **Routing and WARP.** Block ads, adult sites, torrents or your own domains. Send the served countries' own sites
  direct, block them or route them through WARP on the server, or keep each user's country's sites off the VPN on the
  phone in sing-box and Clash subscriptions.
  One click registers a free Cloudflare WARP device for chosen sites (AI, Google, Netflix) or for everything, for all
  servers at once or for each server on its own. See [Routing](docs/ROUTING.md).
- **Filtering and safety.** Site lists, domains and IPs blocked for everyone behind a branded "not available" page; a
  kids' VPN for users with the children's tag; a "your plan has ended" page while users stay connected for a few
  days; and a security engine that warns before phishing, malware and scam sites, with the reason, and opens them
  only if the user chooses to. See [Filtering](docs/FILTERING.md).
- **Anti-censorship options.** ECH, with this server's own keys on its TLS protocols or the CDN's ECH on configs
  through it; multiplexing with Xray's Mux.Cool, or sing-box's with TCP Brutal; WireGuard noise; XHTTP with upload
  and download on separate paths through the CDN; and the TLS fragment for every TLS and Reality config. Each reaches
  only the apps that read it. See [Anti-censorship](docs/ANTI-CENSORSHIP.md).
- **Config health.** Every config users receive, on every server and in every CDN and relay copy, is tried from the
  server with the same cores the apps use, every few hours and on demand. Relays inside a country run a check of
  their own, so you also see each config the way a network there does. A config that stops working, or works again,
  reaches Telegram, webhooks and Prometheus. See [Config health](docs/CONFIG-HEALTH.md).

### Operations

- **Backups.** Every 6 hours by default and before each update, compressed and rotated on the server, and sent off it
  to the bot's admins on Telegram and to an S3-compatible bucket (R2, ArvanCloud, B2, MinIO, AWS), optionally
  encrypted with a passphrase. Restore from the list or a file in two clicks; a copy that did not leave the server
  raises an alert. See [Backups](docs/BACKUP.md).
- **PostgreSQL.** The panel, its nodes and relays keep their data in PostgreSQL set up by the installer (17 on a panel,
  a light instance on nodes and relays), with a generated password kept only on the server. Updating from a version
  on SQLite moves `data.db` in, checks the counts and keeps the file. See [Database](docs/DATABASE.md).
- **Updates that step back.** A release installs only when it matches its published SHA-256. The previous binary
  stays beside the new one, and a version that fails to come up three times in a row hands control back to it.
  Updating every server starts with one and moves on only once it answers. See [Updates](docs/UPDATES.md).
- **Server clocks.** The panel, nodes and relays keep their own clocks right where NTP is blocked or a shutdown cuts it
  off, from the time well-known HTTPS sites give (the country's own sites in a shutdown), and never against a working
  NTP. The Servers page shows each server's clock and warns before connections start failing. See [Server clocks](docs/CLOCK.md).
- **Webhooks and metrics.** Every event (users limited or expired, servers offline, core errors, sign-ins, orders)
  goes to your own endpoint as signed JSON, or to Slack and Discord, with retries and a delivery log. `/api/metrics`
  gives Prometheus users, traffic, protocol and core health, server resources, certificate expiry and relays, behind
  a read-only API key. See [Integrations](docs/INTEGRATIONS.md).
- **Self-healing.** A busy port pauses only its own protocol, and a crashed core restarts itself. Reality keys and an
  SNI tester, Let's Encrypt or pinned self-signed certificates, and self-update are built in.

### Access and security

- **Roles.** Owner, admin and reseller, where resellers manage only their own users within a user and data quota,
  plus two scoped team roles: Support (the inbox, reading users) and Finance (orders, receipts, wallets, exports).
- **Sign-in.** Two-step login with TOTP, and passkeys (a fingerprint, face, phone or security key instead of a
  password) when the panel is opened by a domain over HTTPS. Sensitive actions, such as a restore, changing admins,
  creating an API key or deleting users in bulk, ask for the password again after ten minutes.
- **Sessions and API keys.** Every signed-in browser is listed and can be signed out from anywhere. API keys are
  read-only or full, with an expiry, for scripts and bots. See [API](docs/API.md).
- **Audit trail.** Owners see every change made in the panel or through the API, and every refused attempt, newest
  first. See [Audit trail](docs/AUDIT.md).

### The panel

A control-room interface: KPI cards with live sparklines, a live network scene on a map, a globe or an equipment
rack, server resources, config quality, zoomable analytics with CSV export, live logs, an alert centre, a security
page and a full-screen mission wall. `Ctrl/Cmd+K` opens a command palette. Navy, OLED and Light themes, density and
font choices, and a presentation mode that blurs every secret, on phones too, at WCAG AA contrast. The map of where
users connect from comes from an offline lookup on the server itself (DB-IP country data, CC BY 4.0); addresses are
never sent anywhere.

### Languages and time zones

Dunvex speaks Persian, English, Chinese, Russian, Arabic and Turkish on every surface: the panel, users' pages, the
shop, the emergency pack and the bot. Urdu, Burmese and Turkmen have the emergency pack so far, and English for the
rest. Each admin picks a language, a calendar (Persian, Gregorian, or Hijri in Arabic) and a time zone; each user
reads their page in their own language, digits and time zone. Arabic, Persian and Urdu are set right to left. The
translations beyond Persian and English still need a native speaker's review. See [Languages](docs/LANGUAGES.md).

### Documentation

| Connecting | Servers | Users and operations |
| --- | --- | --- |
| [Protocols](docs/PROTOCOLS.md)<br>[Anti-censorship](docs/ANTI-CENSORSHIP.md)<br>[Countries](docs/COUNTRIES.md)<br>[Filtering in Iran, late 2026](docs/IRAN-2026.md)<br>[Emergency pack for shutdowns](docs/EMERGENCY.md)<br>[DNS tunnels](docs/DNS-TUNNELS.md)<br>[xICMP ping tunnel](docs/XICMP.md)<br>[SSH proxy](docs/SSH.md)<br>[Xray JSON and TLS fragment](docs/XRAY-JSON.md)<br>[Routing and WARP](docs/ROUTING.md)<br>[Filtering and safety](docs/FILTERING.md) | [Servers (nodes)](docs/NODES.md)<br>[Relays and reverse tunnels](docs/RELAY.md)<br>[Bridge](docs/BRIDGE.md)<br>[Domains](docs/DOMAINS.md)<br>[CDN helper](docs/CDN.md)<br>[Config health](docs/CONFIG-HEALTH.md)<br>[Updates](docs/UPDATES.md)<br>[Server clocks](docs/CLOCK.md)<br>[Backups](docs/BACKUP.md)<br>[Database](docs/DATABASE.md) | [Users and tags](docs/USERS.md)<br>[Sales and payments](docs/BILLING.md)<br>[Free trial](docs/TRIAL.md)<br>[Broadcast](docs/BROADCAST.md)<br>[App notifications](docs/NOTIFICATIONS.md)<br>[Support inbox](docs/SUPPORT.md)<br>[Webhooks and metrics](docs/INTEGRATIONS.md)<br>[API](docs/API.md)<br>[Audit trail](docs/AUDIT.md)<br>[Languages](docs/LANGUAGES.md)<br>[Roadmap](docs/ROADMAP.md) |

### Build from source

```bash
cd web && npm ci && npm run build && cd ..
go build -o dunvex ./cmd/dunvex
```

### License

Dunvex is licensed under the **GNU AGPL-3.0-or-later**, © 2026 Pedram. Anyone who changes Dunvex, or runs a changed
version for other people, must publish its full source under the same license and keep the author's name. The
Dunvex name and logo — and the names Dunvex Core, Dunvex Nox, Dunvex Velox and Dunvex Lynx — are not covered by the
AGPL. See [LICENSE](LICENSE) and [NOTICE](NOTICE).

<br>

---

## فارسی

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screens/overview-fa-dark.webp">
  <img src="docs/screens/overview-fa-light.webp" alt="نمای کلی Dunvex: ترافیک زنده، منابع سرور، شبکه روی کره و کیفیت کانفیگ‌ها">
</picture>

<p align="center"><sub>نمای کلی، با دادهٔ نمونه.</sub></p>

پنل Dunvex هسته‌های Xray و sing-box را کنار هم و پشت یک پنل اجرا می‌کند. با یک دستور روی سرور تازه نصب می‌شود؛ از آن
به بعد پنل، صفحهٔ اشتراک و Reality را روی یک پورت ارائه می‌دهد، مصرف هر کاربر را در هر دو هسته دقیق می‌شمارد و از یک
سرور به چند سرور و رله گسترش پیدا می‌کند، در حالی که هر کاربر همان یک اشتراک را نگه می‌دارد.

### نصب

```bash
bash <(curl -Ls https://raw.githubusercontent.com/pedramrj/Dunvex/main/install.sh)
```

با دسترسی root روی Ubuntu، Debian، CentOS، AlmaLinux، Rocky Linux، Fedora یا Arch و روی amd64 یا arm64 اجرا کنید.
نصب‌کننده هر مرحله را با نوار دانلود و بررسی checksum نشان می‌دهد و در پایان آدرس پنل و یک **لینک راه‌اندازی
یک‌بارمصرف** (همراه با QR) می‌دهد. لینک را باز کنید و نام کاربری و رمز دلخواه خودتان را بگذارید؛ رمز تصادفی‌ای برای کپی
کردن در کار نیست و تا وقتی لینک استفاده نشده، `dunvex info` دوباره نشانش می‌دهد.

نصب اول همهٔ پروتکل‌هایی را که دامنه لازم ندارند آماده دارد: VLESS Reality و Reality XHTTP، TrustTunnel و پراکسی
تلگرام روی TCP 443، Hysteria2 روی UDP 443، AmneziaWG و Mieru هر کدام روی یک پورت، و تونل پینگ xICMP. کاربر بسازید و
لینک را بفرستید؛ هرچه را نخواستید در صفحهٔ «پروتکل‌ها» خاموش کنید. پروتکل‌های CDN و تونل‌های DNS دامنهٔ خودتان را
لازم دارند و بعداً اضافه می‌شوند.

**یک پورت برای همه.** پنل، صفحهٔ اشتراک و Reality روی TCP 443 شریک‌اند: اتصالی که SNI مربوط به Reality را دارد به
Reality می‌رسد و بقیه به پنل، پس کسی که IP را باز کند فقط یک صفحهٔ خالی 404 می‌بیند. Hysteria2 روی UDP 443 است و
شبیه HTTP/3 معمولی دیده می‌شود. پروتکل‌های Reality دیگر هم با SNI خودشان روی ۴۴۳ می‌آیند؛ پروتکل‌هایی که گواهی TLS
لازم دارند پورت جدا می‌گیرند.

### مدیریت از SSH

همان دستور یک‌خطی با `update` آخرین نسخه را نصب می‌کند، با `node` سرور دیگری را برای همین پنل آماده می‌کند (توکنی
می‌دهد که در «سرورها&nbsp;› افزودن سرور» گذاشته می‌شود) و با `uninstall` بعد از پشتیبان‌گیری از دیتابیس، Dunvex را حذف
می‌کند.

دستور `dunvex menu` یک مرکز کنترل تمام‌صفحه باز می‌کند که وقتی root از SSH وارد می‌شود خودش هم باز می‌شود (با `q` به
شل می‌روید؛ `dunvex login-menu off` خاموشش می‌کند). ده بخش دارد: داشبورد زنده (CPU، RAM و دیسک، نمودار دانلود و آپلود،
ترافیک ۲۴ ساعت، کاربران، پروتکل‌ها و رویدادهای اخیر)، کاربران، تحلیل، پروتکل‌ها، سرورها، لاگ زنده، پشتیبان‌ها، سرویس،
شبکه و کارت ورود با QR. کلیدهای `1` تا `9` و `0` بخش‌ها را باز می‌کنند و حرف داخل کروشه همان کار را انجام می‌دهد (در بخش
سرویس: `r` ری‌استارت، `u` به‌روزرسانی، `c` هسته‌ها، `p` پورت پنل، `a` ورود مدیر، `b` پشتیبان، `m` منو هنگام ورود
SSH، `d` دیتابیس، `x` حذف). کلید `Ctrl+P` پالت فرمان را باز می‌کند و `?` همهٔ کلیدها را نشان می‌دهد. کارهای پرخطر
اول تأیید می‌گیرند و ماوس هم کار می‌کند.

در برنامهٔ SSH گوشی، منو هر بار یک صفحه نشان می‌دهد که برای نمایشگری به پهنای ۴۰ ستون ساخته شده است. هر بخش با شماره‌اش،
با حرفی از نامش که زیرش خط دارد یا با لمس باز می‌شود؛ `Space` ادامهٔ صفحه را نشان می‌دهد، `q` یک قدم به عقب برمی‌گردد و
لینک‌ها را می‌شود یک‌جا کپی کرد. هیچ‌جا به Esc، Tab، Ctrl یا کلیدهای جهت نیازی نیست. خود نصب‌کننده هم در همین پهنا جا
می‌شود: متن‌های بلند در خط بعد ادامه پیدا می‌کنند و لینک راه‌اندازی تنها در خط خودش می‌آید تا یک‌جا کپی شود.

برای خروجی سادهٔ نصب‌کننده `DUNVEX_PLAIN=1` را بگذارید. اگر گیت‌هاب روی سرور بسته است، فایل باینری را منتقل کنید و با
`DUNVEX_BINARY=/root/dunvex bash install.sh` از همان فایل نصب کنید.

### پروتکل‌ها

۳۹ پروتکل آماده، ۳۰ پایدار و ۹ آزمایشی، که همه با هسته‌های واقعی آزموده شده‌اند: Xray 26.11، sing-box 1.14، mtg 2.3،
amneziawg-go 3.1، mita 3.39 و TrustTunnel 1.3.

<div dir="rtl">

| خانواده | پروتکل‌ها |
| --- | --- |
| Reality | VLESS با Vision، Vision همه‌کاره (universal)، XHTTP یا gRPC؛ و Trojan |
| TLS و CDN | VLESS روی XHTTP، WebSocket، HTTPUpgrade یا gRPC؛ Trojan روی WebSocket یا TLS؛ VMess روی WebSocket با TLS یا بدون آن؛ و VLESS Encryption پساکوانتومی روی XHTTP که پشت CDN روی پورت‌های HTTP هم کار می‌کند |
| QUIC و UDP | Hysteria2 روی Xray، یا روی sing-box با سایت پوششی، با مبهم‌سازی Salamander یا Gecko آزمایشی؛ TUIC v5؛ و VMess روی mKCP |
| VPN | WireGuard؛ AmneziaWG نسخهٔ 3.1 و 2.0، وایرگاردی که فیلترینگ تشخیصش نمی‌دهد، با فایل `‎.conf` و QR برای هر کاربر؛ و OpenVPN روی UDP یا TCP با فایل `‎.ovpn` برای OpenVPN Connect، OpenVPN GUI، Tunnelblick و روترها، که هر کاربر با نام و رمز خودش واردش می‌شود |
| شبیه سایت HTTPS | NaiveProxy، AnyTLS، ShadowTLS v3 و TrustTunnel، VPN مبتنی بر HTTP/2 و HTTP/3 از AdGuard برای برنامه‌های خودش و Shadowrocket، که پورت ۴۴۳ را با پنل و Reality شریک می‌شود |
| Shadowsocks و پراکسی | Shadowsocks 2022، Shadowsocks برای Outline، SOCKS5 و HTTP |
| قطعی اینترنت | تونل‌های DNS ‏(XDNS، dnstt، Slipstream و VayDNS) روی پورت مشترک ۵۳ با هر resolver که بخواهید، حتی resolver داخلی‌ای که هنگام قطعی هنوز جواب می‌دهد؛ تونل پینگ xICMP برای شبکه‌ای که فقط پینگ از آن رد می‌شود؛ و بستهٔ اضطراری: یک فایل آفلاین که هر کاربر از قبل ذخیره می‌کند، با همین مسیرها، برنامه‌هایی که باید نصب کند و راه رسیدن به Psiphon و Tor |
| دیگر | Mieru روی TCP یا UDP، بدون الگوی ثابت، برای برنامه‌های Clash.Meta، Karing و Exclave؛ پراکسی SSH داخلی برای Hiddify، SlipNet، Clash.Meta، sing-box، NetMod و HTTP Injector؛ و پراکسی MTProto تلگرام که پورت ۴۴۳ را شریک می‌شود |

</div>

پروتکل‌های آزمایشی: OpenVPN، چهار تونل DNS، xICMP، VLESS Encryption و VMess روی mKCP. هر پروتکل، برنامه‌هایی که
بازش می‌کنند و آنچه آزموده شده در [docs/PROTOCOLS.md](docs/PROTOCOLS.md) آمده است.

### کاربران و اشتراک

- **حساب کاربران.** حجم، تاریخ انقضا، شروع از اولین اتصال، صفر شدن روزانه، هفتگی یا ماهانه، دسترسی جدا برای هر پروتکل
  و عملیات گروهی. برچسب‌های خودتان (`vip`، خانواده، یک شهر) کنار فیلترهای «رو به اتمام»، «هرگز وصل‌نشده»، «حجم
  نامحدود» و «نماینده» صفحهٔ کاربران را فیلتر می‌کنند و هر عملیات دقیقاً روی همان دسته انجام می‌شود.
  راهنما: [کاربران](docs/USERS.md)
- **تغییر زنده.** ساختن، محدود کردن یا تمدید کاربر بی‌درنگ به Xray می‌رسد و هیچ کاربر دیگری قطع نمی‌شود.
- **محدودیت دستگاه.** تعداد دستگاه‌های هم‌زمان هر کاربر را تعیین کنید و آدرس‌های متصلش را ببینید.
- **مصرف دقیق.** ترافیک هر کاربر در هر دو هسته شمرده می‌شود، با تاریخچهٔ ساعتی، سرعت لحظه‌ای و فهرست آنلاین‌ها.
- **اشتراک متناسب با برنامه.** لینک‌ها، Clash Meta و sing-box JSON، به‌علاوهٔ کانفیگ کامل Xray با مسیریابی و DNS برای
  v2rayNG، v2rayN و Streisand. صفحهٔ کاربر QR و افزودن یک‌لمسی برای Hiddify، v2rayNG، Happ، Streisand، V2Box،
  Shadowrocket، NekoBox، sing-box و Clash دارد. راهنما: [Xray JSON](docs/XRAY-JSON.md)
- **ترتیب بر اساس اپراتور.** پنل یاد می‌گیرد کدام پروتکل و مسیر (مستقیم یا از کدام رله) برای کاربران هر اپراتور ترافیک
  می‌رساند و کانفیگ‌های هر کاربر را برای اپراتور خودش به همان ترتیب می‌چیند.

### فروش و پشتیبانی

- **فروش.** فروش پلن در فروشگاه وب، با دکمهٔ «تمدید» روی صفحهٔ هر کاربر و داخل ربات تلگرام، با یک ارز یا چند ارز
  (تومان، ریال، دلار، تتر، روبل، یوآن، لیر، درهم، روپیه یا ارز دلخواه) و قیمت جدا برای هر پلن در هر ارز. پرداخت
  کارت‌به‌کارت (عکس رسید و تأیید با یک لمس)، زرین‌پال (تأیید آنلاین، با حالت آزمایشی)، تتر روی شبکهٔ ترون یا TON، یا
  تون‌کوین (پیدا شدن خودکار روی بلاک‌چین، بی حساب کاربری و کلید API). نماینده‌ها کیف پولشان را شارژ می‌کنند و هزینهٔ
  هر کاربر با تخفیف خودشان از آن کم می‌شود. راهنما: [فروش](docs/BILLING.md)
- **ربات تلگرام.** وضعیت، کاربران، ساخت کاربر با یک خط، تمدید، پشتیبان، هشدار و گزارش روزانه؛ کاربران هم هشدار مصرف
  می‌گیرند.
- **تست رایگان.** کسی که تازه به ربات می‌آید با یک لمس اشتراکی کوتاه می‌گیرد (حجم، ساعت، دستگاه و پروتکل‌ها به انتخاب
  شما)، هر حساب تلگرام فقط یک بار، با عضویت اختیاری در کانال و سقف روزانه. وقتی تمام شود ربات پلن پیشنهاد می‌کند، تست‌هایی
  که به خرید نرسیدند پاک می‌شوند و پنل می‌شمارد چند نفر خریدند. راهنما: [تست رایگان](docs/TRIAL.md)
- **پیام همگانی.** یک پیام برای همه، کاربران فعال، کسانی که اشتراکشان رو به پایان یا تمام شده، یا کاربرانی که خودتان
  انتخاب می‌کنید؛ با نام، روز و حجم ماندهٔ هر نفر، پیش‌نمایش زنده، ارسال آزمایشی برای خودتان و نوار پیشرفت با دکمهٔ
  توقف. نماینده‌ها فقط به کاربران خودشان پیام می‌دهند. راهنما: [پیام همگانی](docs/BROADCAST.md)
- **اعلان برنامه.** همان گروه‌ها، از راه تلگرام، برنامهٔ Dunvex یا هر دو: عنوان و متن به هر کدام از نه زبان برنامه،
  کاری که لمسش می‌کند، اهمیت، زمان ارسال و پایان، شمار رسیده و خوانده، و پس گرفتن. خود پنل می‌رساندشان، بی گوگل یا سرویس
  دیگر، از همان آدرس‌های اشتراک. خودکار هم: پایان نزدیک اشتراک، مصرف ۸۰ و ۱۰۰ درصد حجم، نسخهٔ تازهٔ برنامه، رفتن رله به
  حالت قطعی و سرور تازه. راهنما: [اعلان برنامه](docs/NOTIFICATIONS.md)
- **صندوق پشتیبانی.** کاربران در خط پشتیبانی ربات متن یا عکس می‌فرستند. هر نفر یک گفتگو در صفحهٔ پشتیبانی دارد، کنار
  مشخصات اشتراکش؛ جواب شما از راه ربات برمی‌گردد، رسیدها نشان می‌دهند پیام کی به تیم رسید، باز شد و جواب گرفت، و از خود
  تلگرام هم می‌شود جواب داد. راهنما: [پشتیبانی](docs/SUPPORT.md)

### سرورها و رله‌ها

- **چند سرور.** نصب‌کننده را روی سرور دیگر با `node` اجرا کنید و توکنش را در «سرورها&nbsp;› افزودن سرور» بگذارید. هر پروتکل
  روی سروری که انتخاب می‌کنید اجرا می‌شود؛ کاربر یک اشتراک با همهٔ سرورها می‌گیرد و مصرف، دستگاه‌ها و محدودیت‌هایش یکجا
  شمرده می‌شود. پنل و سرورها با TLS دوطرفه و گواهی‌های سنجاق‌شده با هم حرف می‌زنند؛ هر سرور می‌تواند دامنه و گواهی
  Let's Encrypt خودش را داشته باشد تا NaiveProxy و پروتکل‌های CDN هم رویش اجرا شوند، و سرورها با یک کلیک به نسخهٔ پنل
  به‌روز می‌شوند، حتی بدون دسترسی به گیت‌هاب. راهنما: [سرورها](docs/NODES.md)
- **رله.** یک سرور داخل کشوری که فیلتر می‌کند (ایران، چین، روسیه…) جلوی سرور خارج همهٔ پروتکل‌ها را بدون تغییر رد می‌کند (TCP و UDP، با رمزگذاری از گوشی تا
  سرور مقصد). کاربران یک کانفیگ اضافه از راه رله می‌گیرند (یا فقط از راه رله) و صفحهٔ سرورها هر پورت رله را با ترافیک
  و تأخیرش نشان می‌دهد. در حالت معکوس سرور خارج با لینک‌های TLS سنجاق‌شده به رله وصل می‌شود و هیچ اتصالی از داخل کشور به
  خارج لازم نیست. رلهٔ معکوس و پل آدرس خود کاربر را می‌رسانند، پس دستگاه‌ها، محدودیت‌ها و نقشهٔ زنده کاربر واقعی را
  می‌بینند. راهنما: [رله](docs/RELAY.md)
- **پل (Bridge).** تونلی رمزگذاری‌شده بین رلهٔ داخل کشور و سرور خارج که هم‌زمان روی چند حامل (ICMP، TCP ساختگی، UDP، TLS
  از راه CDN و DNS) کار می‌کند و خودش به حاملی می‌رود که در آن لحظه رد می‌شود. راهنما: [پل](docs/BRIDGE.md)
- **آمادگی رله برای قطعی.** رلهٔ پل شبکهٔ خودش را می‌پاید و روز قطعی حامل‌ها و کانفیگ‌های اضطراری (روی دامنهٔ خودش
  در همان کشور، ‎`.ir`‎ در ایران) را که منتظر قطعی‌اند بیدار می‌کند؛ لینکش را میان چند آدرس خارجی پخش می‌کند و می‌تواند از رلهٔ مجاز دیگری بگذرد.
  راهنما: [آمادگی رله برای قطعی](docs/SHUTDOWN-RELAYS.md)
- **دامنه‌ها.** همهٔ نام‌های پنل در یک صفحه: نام‌های مستقیم، نام‌های CDN و نام‌های فقط اشتراک. DNS هر نام بررسی و با
  یک کلیک از راه کلادفلر درست می‌شود؛ یک گواهی Let's Encrypt همه را پوشش می‌دهد، با تأیید HTTP یا DNS کلادفلر و تمدید
  خودکار، و سرور بدون دامنه برای آی‌پی خودش گواهی می‌گیرد. راهنما: [دامنه‌ها](docs/DOMAINS.md)
- **دستیار CDN.** پروتکل‌های CDN پشت کلادفلر، با کانفیگ از راه نام CDN و یکی هم برای هر آی‌پی تمیز. بررسی، DNS، هر
  پروتکل از راه CDN و مستقیم و هر آی‌پی تمیز را امتحان می‌کند و خطاهای کلادفلر را توضیح می‌دهد؛ با یک کلیک و توکن API
  خودتان (که ذخیره نمی‌شود) رکورد DNS پروکسی ساخته و SSL/TLS و WebSockets درست می‌شود. راهنما: [CDN](docs/CDN.md)

### مسیریابی و ضدفیلتر

- **کشورها.** یک پروفایل برای هر کشوری که فیلتر می‌کند: ایران، چین، روسیه، ترکمنستان، میانمار، پاکستان، ترکیه،
  کشورهای خلیج فارس، مصر، بلاروس، ویتنام، ازبکستان، قزاقستان، ونزوئلا، کوبا و اتیوپی. کشور هر کاربر و هر رله، که شما
  تعیین می‌کنید یا خود سرور از روی نشانی‌اش پیدا می‌کند، ترتیب کانفیگ‌ها، سایت‌هایی که مستقیم باز می‌شوند، کانفیگ‌های
  اضطراری و توصیه‌های پنل را تعیین می‌کند؛ هر یافته تاریخ و منبع دارد. راهنما: [کشورها](docs/COUNTRIES.md)
- **مسیریابی و WARP.** مسدود کردن تبلیغات، سایت‌های بزرگسال، تورنت یا دامنه‌های دلخواه. سایت‌های داخلی کشورهای
  سرویس‌گرفته روی سرور مستقیم، مسدود یا از WARP، یا سایت‌های کشور هر کاربر روی گوشی بیرون از VPN (در اشتراک sing-box
  و Clash). ثبت دستگاه رایگان WARP کلادفلر با
  یک کلیک برای سایت‌های انتخابی (هوش مصنوعی، گوگل، نتفلیکس) یا همهٔ ترافیک، برای همهٔ سرورها با هم یا هر سرور جدا.
  راهنما: [مسیریابی](docs/ROUTING.md)
- **فیلترینگ و امنیت.** مسدود کردن دسته‌ای سایت‌ها، دامنه‌ها و IPها برای همه با صفحهٔ «دسترسی ممکن نیست» با نام و
  لوگوی سرویس؛ VPN کودک برای کاربرانی که برچسب کودک دارند؛ صفحهٔ «اشتراک شما تمام شده» در حالی که کاربر چند روز وصل
  می‌ماند؛ و موتور امنیتی که پیش از سایت‌های فیشینگ، بدافزار و کلاه‌برداری با دلیل هشدار می‌دهد و فقط با انتخاب خود
  کاربر بازشان می‌کند. راهنما: [فیلترینگ و امنیت](docs/FILTERING.md)
- **گزینه‌های ضدفیلتر.** ECH (با کلید خود سرور روی پروتکل‌های TLS آن، یا ECH خود CDN روی کانفیگ‌هایی که از آن
  می‌گذرند)، مالتی‌پلکس (Mux.Cool در Xray و مالتی‌پلکس sing-box با TCP Brutal)، نویز وایرگارد، XHTTP با آپلود و
  دانلود از دو راه جدا از راه CDN، و Fragment برای همهٔ کانفیگ‌های TLS و Reality. هرکدام فقط به برنامه‌هایی می‌رسد که
  آن را می‌خوانند. راهنما: [ضدفیلتر](docs/ANTI-CENSORSHIP.md)
- **سلامت کانفیگ‌ها.** هر کانفیگی که کاربران می‌گیرند، روی هر سرور و در هر نسخهٔ CDN و رله، از خود سرور با همان
  هسته‌هایی که برنامه‌ها به کار می‌برند امتحان می‌شود؛ هر چند ساعت یک بار و هر وقت بخواهید. رله‌های داخل هر کشور هم آزمون
  خودشان را دارند تا هر کانفیگ را همان‌طور ببینید که شبکه‌ای در آن کشور می‌بیند. کانفیگی که از کار بیفتد یا دوباره درست
  شود به تلگرام، وب‌هوک‌ها و Prometheus خبر داده می‌شود. راهنما: [سلامت کانفیگ‌ها](docs/CONFIG-HEALTH.md)

### نگهداری

- **پشتیبان‌گیری.** به‌طور پیش‌فرض هر ۶ ساعت و پیش از هر به‌روزرسانی؛ فشرده و چرخشی روی سرور، و بیرون از سرور برای
  مدیران ربات در تلگرام و در یک باکت سازگار با S3 ‏(R2، ابر آروان، B2، MinIO، AWS)، با رمزگذاری اختیاری با عبارت عبور.
  بازگردانی از فهرست یا از فایل با دو کلیک؛ نسخه‌ای که از سرور بیرون نرسد هشدار می‌دهد. راهنما: [پشتیبان‌گیری](docs/BACKUP.md)
- **پایگاه دادهٔ PostgreSQL.** پنل، سرورها و رله‌ها داده‌شان را در PostgreSQL نگه می‌دارند که نصب‌کننده آماده‌اش
  می‌کند (روی پنل نسخهٔ ۱۷ و روی سرور و رله نسخه‌ای سبک)، با رمزی تصادفی که فقط روی سرور می‌ماند. به‌روزرسانی از نسخهٔ
  SQLite فایل `data.db` را با شمارش ردیف‌ها منتقل می‌کند و خود فایل را نگه می‌دارد. راهنما: [دیتابیس](docs/DATABASE.md)
- **به‌روزرسانی‌ای که برمی‌گردد.** نسخهٔ تازه فقط وقتی نصب می‌شود که با SHA-256 منتشرشده‌اش بخواند. نسخهٔ قبلی کنار
  نسخهٔ تازه می‌ماند و اگر نسخهٔ تازه سه بار پشت سر هم بالا نیاید، کار به نسخهٔ قبلی برمی‌گردد. «به‌روزرسانی همه» اول یک
  سرور را به‌روز می‌کند و فقط وقتی آن جواب داد سراغ بقیه می‌رود. راهنما: [به‌روزرسانی](docs/UPDATES.md)
- **ساعت سرورها.** پنل، سرورها و رله‌ها جایی که NTP بسته است یا قطعی اینترنت آن را می‌بُرد، ساعت خودشان را از روی زمانی که
  سایت‌های شناخته‌شدهٔ HTTPS می‌دهند درست نگه می‌دارند (در قطعی از سایت‌های داخل کشور) و هرگز در برابر NTPِ سالم کاری
  نمی‌کنند. صفحهٔ سرورها ساعت هر سرور را نشان می‌دهد و پیش از آن‌که اتصال‌ها بیفتند هشدار می‌دهد. راهنما: [ساعت سرورها](docs/CLOCK.md)
- **وب‌هوک و آمار.** هر رویداد (محدود یا منقضی شدن کاربران، قطع شدن سرورها، خطای هسته‌ها، ورودها، سفارش‌ها) با JSON
  امضاشده به برنامهٔ خودتان یا به Slack و Discord می‌رود، با تلاش دوباره و فهرست ارسال‌ها. مسیر ‎`/api/metrics`‎ برای
  Prometheus کاربران، ترافیک، سلامت پروتکل‌ها و هسته‌ها، منابع سرورها، انقضای گواهی‌ها و رله‌ها را با یک کلید API
  فقط‌خواندنی می‌دهد. راهنما: [وب‌هوک و آمار](docs/INTEGRATIONS.md)
- **خودترمیم.** پورت اشغال فقط پروتکل خودش را متوقف می‌کند و هسته‌ای که از کار بیفتد خودش دوباره بالا می‌آید. کلیدهای
  Reality و آزمایشگر SNI، گواهی Let's Encrypt یا گواهی خودامضای سنجاق‌شده و به‌روزرسانی خود پنل هم در آن هست.

### دسترسی و امنیت

- **نقش‌ها.** مالک، مدیر و نماینده (نماینده فقط کاربران خودش را با سقف کاربر و حجم مدیریت می‌کند)، و دو نقش تیمی با
  دامنهٔ محدود: پشتیبانی (صندوق پشتیبانی و دیدن کاربران) و مالی (سفارش‌ها، رسیدها، کیف پول‌ها و خروجی‌ها).
- **ورود.** ورود دو مرحله‌ای (TOTP) و کلید عبور (اثر انگشت، چهره، گوشی یا کلید سخت‌افزاری به‌جای رمز) وقتی پنل با
  دامنه روی HTTPS باز شود. کارهای حساس، مثل بازگردانی پشتیبان، تغییر مدیران، ساخت کلید API یا حذف گروهی کاربران، بعد
  از ده دقیقه دوباره رمز می‌خواهند.
- **نشست‌ها و کلید API.** همهٔ مرورگرهای واردشده را ببینید و از هر جا ببندید؛ کلید API فقط‌خواندنی یا کامل، با تاریخ
  انقضا، برای اسکریپت و ربات. راهنما: [API](docs/API.md)
- **گزارش کارها.** مالک هر تغییری را که در پنل یا از راه API انجام شده، و هر تلاش ردشده را، از تازه به قدیم می‌بیند.
  راهنما: [گزارش کارهای ادمین‌ها](docs/AUDIT.md)

### خود پنل

رابطی به سبک اتاق کنترل: کارت‌های آماری با نمودار زنده، صحنهٔ زندهٔ شبکه روی نقشه، کره یا رک تجهیزات، منابع سرور،
کیفیت کانفیگ‌ها، تحلیل ترافیک با زوم و خروجی CSV، لاگ زنده، مرکز اعلان‌ها، صفحهٔ امنیت و حالت دیوار نمایش. پالت فرمان
با `Ctrl/Cmd+K`؛ پوستهٔ سرمه‌ای، OLED و روشن؛ انتخاب تراکم و فونت؛ و حالت ارائه که همهٔ اطلاعات حساس را محو
می‌کند؛ روی گوشی هم، با کنتراست WCAG AA. نقشهٔ محل اتصال کاربران با جستجوی آفلاین روی
خود سرور کشیده می‌شود (دادهٔ کشورهای DB-IP با مجوز CC BY 4.0) و هیچ آدرسی به جایی فرستاده نمی‌شود.

### زبان‌ها و منطقهٔ زمانی

Dunvex در همه‌جا فارسی، انگلیسی، چینی، روسی، عربی و ترکی حرف می‌زند: پنل، صفحهٔ کاربران، فروشگاه، بستهٔ اضطراری و ربات.
اردو، برمه‌ای و ترکمنی فعلاً بستهٔ اضطراری را دارند و بقیه به انگلیسی است. هر ادمین زبان، تقویم (شمسی، میلادی، یا
قمری در عربی) و منطقهٔ زمانی خودش را انتخاب می‌کند و هر کاربر صفحه‌اش را به زبان، ارقام و ساعت خودش می‌بیند. فارسی،
عربی و اردو راست‌به‌چپ‌اند. ترجمه‌های غیر از فارسی و انگلیسی هنوز بازبینی گویشور بومی لازم دارند. راهنما:
[زبان‌ها](docs/LANGUAGES.md)

### راهنماها

<div dir="rtl">

| اتصال | سرورها | کاربران و نگهداری |
| --- | --- | --- |
| [پروتکل‌ها](docs/PROTOCOLS.md)<br>[ضدفیلتر](docs/ANTI-CENSORSHIP.md)<br>[کشورها](docs/COUNTRIES.md)<br>[فیلترینگ ایران، پاییز ۱۴۰۵](docs/IRAN-2026.md)<br>[بستهٔ اضطراری برای قطعی](docs/EMERGENCY.md)<br>[تونل‌های DNS](docs/DNS-TUNNELS.md)<br>[تونل پینگ xICMP](docs/XICMP.md)<br>[پراکسی SSH](docs/SSH.md)<br>[اشتراک Xray JSON و Fragment](docs/XRAY-JSON.md)<br>[مسیریابی و WARP](docs/ROUTING.md)<br>[فیلترینگ و امنیت](docs/FILTERING.md) | [سرورها](docs/NODES.md)<br>[رله و تونل معکوس](docs/RELAY.md)<br>[پل](docs/BRIDGE.md)<br>[دامنه‌ها](docs/DOMAINS.md)<br>[دستیار CDN](docs/CDN.md)<br>[سلامت کانفیگ‌ها](docs/CONFIG-HEALTH.md)<br>[به‌روزرسانی](docs/UPDATES.md)<br>[ساعت سرورها](docs/CLOCK.md)<br>[پشتیبان‌گیری](docs/BACKUP.md)<br>[دیتابیس](docs/DATABASE.md) | [کاربران و برچسب‌ها](docs/USERS.md)<br>[فروش و پرداخت](docs/BILLING.md)<br>[تست رایگان](docs/TRIAL.md)<br>[پیام همگانی](docs/BROADCAST.md)<br>[اعلان برنامه](docs/NOTIFICATIONS.md)<br>[صندوق پشتیبانی](docs/SUPPORT.md)<br>[وب‌هوک و آمار](docs/INTEGRATIONS.md)<br>[API](docs/API.md)<br>[گزارش کارهای ادمین‌ها](docs/AUDIT.md)<br>[زبان‌ها](docs/LANGUAGES.md)<br>[نقشهٔ راه](docs/ROADMAP.md) |

</div>

### ساخت از سورس

```bash
cd web && npm ci && npm run build && cd ..
go build -o dunvex ./cmd/dunvex
```

### لایسنس

لایسنس Dunvex ‏**GNU AGPL-3.0-or-later** است و حق آن از ۲۰۲۶ برای Pedram محفوظ است. هر کس آن را تغییر دهد یا نسخهٔ
تغییریافته را به‌صورت سرویس در اختیار دیگران بگذارد، باید کد کامل همان نسخه را با همین لایسنس منتشر کند و نام سازنده را
حفظ کند. نام و لوگوی Dunvex و نام‌های Dunvex Core، Dunvex Nox، Dunvex Velox و Dunvex Lynx شامل این لایسنس نیستند. جزئیات در [LICENSE](LICENSE) و [NOTICE](NOTICE).

<br>

---

<p align="center"><sub>Dunvex © 2026 Pedram, licensed AGPL-3.0-or-later. The cores are downloaded at install time and keep their own licenses; see <a href="NOTICE">NOTICE</a>.</sub></p>
