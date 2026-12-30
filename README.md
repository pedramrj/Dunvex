<picture>
  <source media="(min-width: 720px)" srcset="docs/readme/hero-en.svg">
  <img src="docs/readme/hero-en-phone.svg" width="100%" alt="Dunvex: every line, one interchange. Nine protocol lines run into a filter whose gates close one by one, and the lines still open keep feeding Dunvex and the world behind it.">
</picture>

<p align="center">
  <b>English</b> &nbsp;&nbsp;|&nbsp;&nbsp; <a href="README.fa.md">فارسی</a> &nbsp;&nbsp;|&nbsp;&nbsp; <a href="README.ru.md">Русский</a> &nbsp;&nbsp;|&nbsp;&nbsp; <a href="README.zh.md">简体中文</a>
</p>

<h3 align="center">The VPN panel for networks that close</h3>

<p align="center">
  One command puts a complete VPN service on an empty Linux server: 41 protocol presets,
  one link per customer across every server, and tunnels for the days when only DNS or ping is left.
</p>

<p align="center">
  <a href="https://github.com/pedramrj/Dunvex/releases/latest"><img src="https://img.shields.io/github/v/release/pedramrj/Dunvex?style=flat-square&label=release&labelColor=16181c&color=2f6af0" alt="Latest release"></a>
  <a href="https://github.com/pedramrj/Dunvex/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/pedramrj/Dunvex/ci.yml?branch=main&style=flat-square&label=tests&labelColor=16181c&color=2f6af0" alt="Tests"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0--only-2f6af0?style=flat-square&labelColor=16181c" alt="License: AGPL-3.0-only"></a>
  <a href="#install"><img src="https://img.shields.io/badge/linux-amd64%20%7C%20arm64-2f6af0?style=flat-square&labelColor=16181c" alt="Linux on amd64 and arm64"></a>
</p>

```bash
bash <(curl -Ls https://raw.githubusercontent.com/pedramrj/Dunvex/main/install.sh)
```

<picture>
  <source media="(min-width: 720px)" srcset="docs/readme/tour-en.svg">
  <img src="docs/readme/tour-en-phone.svg" width="100%" alt="A tour of the Dunvex panel: the live network on a map and a globe, every protocol drawn as a line, protocols tested from inside Iran and Russia, the users, the page each customer gets on a phone, and the analytics.">
</picture>

<p align="center"><sub>The real panel, filled with sample data.</sub></p>

## Why Dunvex

- **One port.** The panel, the subscription page and Reality share TCP 443 when it is free. Without your secret path, a
  visitor sees a plain 404 or the website Reality borrows.
- **Seen from inside.** Relays in a censoring country try your TCP configs from their own network, as far as the TLS
  handshake. When one gets blocked there, your Telegram bot tells you.
- **The right order for every operator.** Dunvex measures how much traffic its Xray and sing-box configs carry on each
  operator (ISP), directly and through relays, and lists the strongest first for that operator's users.
- **Ready before the shutdown.** DNS tunnels, a ping tunnel and an offline emergency pack wait for the day they are
  needed, and so does a Bridge with several carriers ready to take over.
- **One link per customer.** Servers and relays join with one command. The subscription stays the same, and usage,
  devices and limits are counted in one place.
- **Move in without new links.** Bring your users from a 3X-UI, Marzban or Hiddify Manager backup, with their limits and
  usage. Once the old domain and port lead to this server, the subscription links your users already have will still
  open.
- **The shop is built in.** Plans, card receipts, crypto, resellers, free trials, a Telegram bot and a support inbox.
- **Your users stay yours.** Their IP addresses are looked up on your own server. The Dunvex app, still being built,
  gets its notifications straight from that server, with no Google or other service in between.

## Install

Run the command above as root on Ubuntu, Debian or Fedora, or on release 9 and newer of CentOS Stream, AlmaLinux and
Rocky Linux, on amd64 or arm64.

1. You see everything it does: the steps, the code that runs and what each command prints. A finished part turns green;
   one that fails turns red and says why. The installer checks the server, downloads and verifies the release, sets up
   PostgreSQL, the cores and the network, and opens the ports if ufw or firewalld is on.
2. It ends with a **one-time setup link**, plus its QR code if the terminal has at least 26 rows and 50 columns. Open
   the link and choose your own username and password; there is no generated password to copy.
3. The panel starts on plain HTTP. Under **Domains**, get a certificate for your domain or for the server's IP, then
   turn HTTPS on in **Settings**.
4. Add a user and share the link. Eight protocols that need no domain are already on: VLESS Reality, Reality XHTTP,
   TrustTunnel and the Telegram proxy on TCP 443, Hysteria2 on UDP 443, AmneziaWG and Mieru on a port each, and the
   xICMP ping tunnel.

<picture>
  <source media="(min-width: 720px)" srcset="docs/readme/terminal.svg">
  <img src="docs/readme/terminal-phone.svg" width="100%" alt="Dunvex in a terminal: one command installs the panel in ten steps, with the running code and its output on the screen, then dunvex menu opens the control centre, with the server's live load, traffic, users, analytics and protocols.">
</picture>

<p align="center"><sub>A real installation, shortened, and the SSH menu with sample data.</sub></p>

On the panel's server, `dunvex menu` opens the control centre, and it starts by itself when root signs in over SSH. From
it you can add a user, renew one, add data and show the link with its QR code. Its ten sections answer to the keys
<kbd>1</kbd> to <kbd>0</kbd>, <kbd>Ctrl</kbd>+<kbd>P</kbd> opens a command palette, and <kbd>?</kbd> shows the keys. The
menu asks before it uninstalls Dunvex or deletes a user. In a phone's SSH app, on a screen 40 columns wide, it shows one
page at a time. Open a section with its number, its underlined letter or a tap; <kbd>Space</kbd> shows more, and
<kbd>q</kbd> goes back.

<details>
<summary><b>Update, add a server, uninstall, and other ways to install</b></summary>

<br>

Put one of these words after the install command:

| Word | What it does |
| --- | --- |
| `update` | Installs the latest release. |
| `node` | Makes this machine one more server. **Servers › Add server** gives you the whole command, with a one-time code. The new server dials out to your panel, so joining needs no open port on it. |
| `uninstall` | Saves a database backup in `/root`, then removes Dunvex. PostgreSQL and its database stay on the server. |

Put these before the install command:

| Setting | What it does |
| --- | --- |
| `DUNVEX_USER`, `DUNVEX_PASS`, `DUNVEX_PORT` | Set your login and the panel's port at install time, so nothing is asked afterwards. |
| `DUNVEX_DB=postgres://…` | Uses an empty PostgreSQL database of your own. |
| `DUNVEX_BINARY=/root/dunvex` | Installs a binary you copied over, when the server cannot download Dunvex. The cores still come from GitHub. |
| `DUNVEX_PLAIN=1` | Plain output, without colours or motion. |

If your connection drops during the installation, run the same command again: it goes on from there.

On the server, `dunvex info` shows the setup link again until it has been used, and `dunvex login-menu off` keeps the
menu from opening at sign-in. Locked out? `dunvex admin <username>` gives the owner's account this username and a new
password, and turns off its two-step sign-in.

</details>

## Protocols

41 presets, 30 stable and 11 in beta, tested with Xray 26.11, sing-box 1.14, mtg 2.3, amneziawg-go 3.1, mita 3.39 and
TrustTunnel 1.3.

| Family | Presets |
| --- | --- |
| **Reality** | VLESS with Vision, Vision (universal), XHTTP or gRPC; Trojan |
| **TLS and CDN** | VLESS over XHTTP, WebSocket, HTTPUpgrade or gRPC; Trojan over TLS or WebSocket; VMess over WebSocket, with or without TLS; post-quantum VLESS Encryption over XHTTP |
| **QUIC and UDP** | Hysteria2 on Xray or sing-box, with port hopping and Salamander or Gecko obfuscation, or a masquerade site on sing-box; TUIC v5; VMess over mKCP |
| **VPN** | AmneziaWG 3.1 and 2.0, WireGuard, OpenVPN over UDP or TCP |
| **Looks like HTTPS** | NaiveProxy, AnyTLS, ShadowTLS v3, TrustTunnel, MASQUE |
| **Shadowsocks and proxies** | Shadowsocks 2022, Shadowsocks for Outline, SOCKS5, HTTP |
| **For shutdowns** | DNS tunnels (XDNS, dnstt, Slipstream, VayDNS) sharing port 53, and the xICMP ping tunnel |
| **And** | Mieru over TCP or UDP, SSH, the MTProto Telegram proxy, and Velox for the Dunvex app |

In beta: OpenVPN, the four DNS tunnels, xICMP, VLESS Encryption, VMess over mKCP, MASQUE and Velox. Two presets still
wait for their traffic test: NaiveProxy and VayDNS. Notes on apps, limits and tests are in
[Protocols](docs/PROTOCOLS.md).

An **entry network** can sit between a user and your server, so the filter sees only that network. The exit address is
still your server's, usage is still counted and data limits still apply. Psiphon, WARP, Tor or a proxy of your own is
chained inside the apps that support it (Psiphon and Tor only in Hiddify). A Cloudflare Tunnel or Worker carries the CDN
protocols and needs no special app.

## When the network closes

A network closes in stages. Dunvex keeps something ready for each one.

| What still gets out | What Dunvex sends through it |
| --- | --- |
| **Most things**, except what is blacklisted | Reality, Hysteria2, AmneziaWG and the rest, with the ones seen carrying traffic on the user's operator first |
| **Less every week**, as foreign addresses get blocked | Configs through a CDN's clean addresses or an entry network, relays inside the country, and a Bridge spread over several addresses abroad |
| **Only a whitelist** | Emergency configs on the relay's own domestic domain, carried abroad by the Bridge over TLS, through a CDN or a relay that is still allowed |
| **Only DNS** | XDNS, dnstt, Slipstream and VayDNS, through the resolver you choose, public or domestic, as long as it still looks up names abroad |
| **Only ping** | The xICMP tunnel, and the Bridge over ICMP |
| **Nothing** | No software crosses a closed gateway. The servers abroad keep redialling their relays, and the link comes back when a path opens |

A relay in Bridge mode watches its own network. When that network narrows to a whitelist or closes, the relay wakes the
Bridge's carriers and the emergency configs your users already hold. Each user can save the **emergency pack**
beforehand: one offline file with these routes, what to install, and how to reach Psiphon and Tor. Read on in
[Shutdown-ready relays](docs/SHUTDOWN-RELAYS.md) and [Emergency pack](docs/EMERGENCY.md).

Measured in December 2026 from a home line in Iran, through a relay and the Bridge to Germany: Reality ran at
3.5&nbsp;MB/s with fake TCP, UDP and ping open, and at 2.5&nbsp;MB/s after we cut the first two and left the Bridge only
ping. The same line reached Germany directly at 4.5&nbsp;MB/s. The method and every number are in
[Bridge](docs/BRIDGE.md#across-the-real-border-december-2026).

## How it is built

<picture>
  <source media="(min-width: 720px)" srcset="docs/readme/layers-en.svg">
  <img src="docs/readme/layers-en-phone.svg" width="100%" alt="Dunvex opened into its three layers: the panel, the board with its engines (Xray, sing-box, AmneziaWG, Mieru, MTProto, TrustTunnel and Dunvex Core), and below them the servers and relays.">
</picture>

One Go program holds the panel, the users' pages, the shop, the Telegram bot and the API, with PostgreSQL beside it. The
external cores run as separate processes, which Dunvex configures, watches and restarts; SSH, dnstt and Velox are built
in. Servers and relays run the same program, as agents, and speak to the panel over mutual TLS with pinned certificates.
If the panel goes down, they keep serving from their own copy of the data and hand over the usage when it returns.

The project also has its own engines. **Dunvex Core** is a family of three: Velox and Nox share one session layer with
forward secrecy, adaptive loss recovery and padding that differs on every install, and Lynx will choose between them.

| Engine | Its job, and where it stands |
| --- | --- |
| **Velox**<br>the swift one | Normal days: TCP that looks like HTTPS and UDP that hops ports, joined in one session, with a real website for anyone who probes the TCP port.<br>**Beta**, server side only: no app can use it until the Dunvex app is released. |
| **Nox**<br>the night | The worst days: one session carried over ping, DNS, CDN and UDP together.<br>**In the lab**; the Bridge does this job today. |
| **Lynx**<br>the keen-eyed | Reading what both measure, telling which stage the network is at, and moving the traffic.<br>**In the lab**, not connected to the relays yet. |

The design, the threat model and its limits are in [Dunvex Core](docs/CORE.md).

## Everything in the panel

<details>
<summary><b>Users and subscriptions</b></summary>

<br>

- **Accounts.** Data limits, expiry dates, a clock that starts on the first connection, daily, weekly or monthly resets,
  access per protocol, and bulk actions on any tag or filter. [Tags and filters](docs/USERS.md)
- **Live changes.** A user you add or renew is live on Xray's VLESS, VMess, Trojan, Shadowsocks and Hysteria2 within
  seconds, with no restart.
- **Usage.** Each user's traffic added up across protocols and servers, with hourly history, live speed and online
  status. Everything is counted per user except the Telegram proxy and any DNS tunnel left without a password.
- **Devices.** The addresses connected now, and a limit on devices at the same time. Mieru and the DNS and ping tunnels
  show no address, so they do not count.
- **Subscriptions that fit the app.** Links, Clash Meta profiles, sing-box JSON, and whole Xray configs with routing and
  DNS for v2rayNG, v2rayN and Streisand. Each app can have its own subscription link, with only the configs it is known
  to open. The user's page has QR codes and one-tap import for Hiddify, v2rayNG, Happ, Streisand, V2Box, Shadowrocket,
  Karing, Stash, sing-box, FlClash, Clash Verge Rev and Clash Party. [Xray JSON](docs/XRAY-JSON.md)
- **Moving in.** Users of 3X-UI, Marzban and Hiddify Manager come over from a backup with their data limits, usage and
  expiry, and from 3X-UI their device limits too.

</details>

<details>
<summary><b>Sales and support</b></summary>

<br>

- **Shop.** Plans are sold in a web shop, through the Renew button on each user's page and in the Telegram bot. Prices
  are in one currency or several: Toman, Rial, dollars, USDT, roubles, yuan, lira, UAE dirhams, Pakistani rupees or your
  own. [Sales](docs/BILLING.md)
- **Payments.** Card to card, with the receipt approved in one tap; ZarinPal, verified online; USDT on TRON or TON and
  Toncoin, found on the chain automatically with no account and no API key.
- **Recharge page.** Turn it on, and a user whose plan has ended can still connect for a few days, but can reach only
  your shop and support.
- **Resellers.** They top up a wallet and pay for each user from it, at the reseller discount you set.
- **Telegram bot.** Status, a new user in one line, renewals, backups, alerts and a daily report for you; data and
  expiry warnings for the users who linked their Telegram.
- **Free trial.** A short subscription in one tap, once per Telegram account, with the limits you choose, an optional
  channel to join and a daily cap. [Free trial](docs/TRIAL.md)
- **Broadcast.** Through Telegram or the Dunvex app, to everyone who linked one of them or to a group you pick, with
  each person's name, days and data filled in, a preview and a test to yourself. [Broadcast](docs/BROADCAST.md),
  [App notifications](docs/NOTIFICATIONS.md)
- **Support inbox.** Users write to the bot or from their own subscription page, each conversation sits beside their
  subscription, and you answer from the panel or from Telegram. [Support](docs/SUPPORT.md)

</details>

<details>
<summary><b>Servers, relays and domains</b></summary>

<br>

- **Several servers.** Run one command on the new machine and it joins by itself; then choose where each protocol runs.
  Servers follow the panel's version in one click: one goes first, and the rest follow only after it comes back healthy.
  [Servers](docs/NODES.md)
- **Relays.** A server inside a censoring country forwards your protocols unchanged to one abroad, and their own
  encryption ends only there. In reverse mode the server abroad dials in, so nothing has to connect out of the country.
  NaiveProxy, CDN configs and the DNS and ping tunnels do not go through relays. [Relays](docs/RELAY.md)
- **Bridge.** An encrypted tunnel between a relay and the server abroad. It runs over ICMP, fake TCP, UDP, DNS, and TLS
  through a CDN, and moves to whichever gets through. [Bridge](docs/BRIDGE.md)
- **IP wear.** Iran was reported to block an address after 50 GB or 4 days. Each server shows how worn its address is by
  that measure, and you get an alert when it is time for a new one.
- **Domains.** Every name on one page, with its DNS checked and fixed through Cloudflare in one click. One Let's Encrypt
  certificate covers the names you choose for the panel's server and renews itself; other servers get their own, and a
  server without a domain can get one for its IP. You are warned before a certificate runs out.
  [Domains](docs/DOMAINS.md)
- **CDN helper.** Tries each of the panel server's CDN protocols through the CDN name, then uses one that works to try
  each clean address. It explains Cloudflare's errors and repairs the zone with your own token, which it saves only if
  you ask. Once the panel has HTTPS, the CDN protocols can share its port, each on its own path. [CDN](docs/CDN.md)

</details>

<details>
<summary><b>Routing and anti-censorship</b></summary>

<br>

- **Countries.** Nineteen profiles: Iran, China, Russia, Turkmenistan, Myanmar, Pakistan, Turkey, the UAE, Saudi Arabia,
  Qatar, Oman, Egypt, Belarus, Vietnam, Uzbekistan, Kazakhstan, Venezuela, Cuba and Ethiopia. Every finding comes with
  its source. [Countries](docs/COUNTRIES.md)
- **Routing and WARP.** Block ads, adult sites, torrents or your own list; keep a country's own sites direct; send
  chosen sites or everything through a free Cloudflare WARP device, registered in one click. AmneziaWG and the Telegram
  proxy go around these rules. [Routing](docs/ROUTING.md)
- **Filtering and safety.** Block sites, run a children's VPN by tag, and stop phishing, malware and scam sites. Over
  HTTP the visitor sees a branded page with the reason; over HTTPS the connection is closed.
  [Filtering](docs/FILTERING.md)
- **Options.** ECH, multiplexing, WireGuard noise, XHTTP with separate upload and download, and TLS fragments, each
  written in the form the supporting apps expect. Reality can also use your own domain, with a real HTTPS site behind
  it. [Anti-censorship](docs/ANTI-CENSORSHIP.md)
- **Config health.** Configs are tried every three hours on every server, in their CDN and relay copies too, with the
  same cores the apps use. Those without a test client yet, such as AmneziaWG, Mieru, TrustTunnel and the Telegram
  proxy, show as not tested. [Config health](docs/CONFIG-HEALTH.md)

</details>

<details>
<summary><b>Operations</b></summary>

<br>

- **Backups.** Every six hours, kept on the server and sent to your Telegram bot and any S3-compatible bucket you
  connect, encrypted if you like. An update from the panel makes one first, and a restore goes in whole or not at all.
  [Backups](docs/BACKUP.md)
- **Back to any moment.** Where pgBackRest can be installed, the panel's database can return to any second of the last
  one to two weeks. A second server can follow it live and take its place with `dunvex db promote`.
  [Database](docs/DATABASE.md)
- **Updates every night.** At 4 in the morning the panel brings itself and all its servers to the newest release. This is
  always on. Only a release that Dunvex signed gets installed, and one that does not work on a server gives way to the
  version before it. With v1.46.2 or older, press the update button one last time.
  [Updates](docs/UPDATES.md)
- **PostgreSQL.** Set up by the installer on panels, servers and relays, with a password that never leaves the machine.
- **Server clocks.** Where NTP is blocked, each server takes the time from well-known HTTPS sites, because a wrong clock
  breaks connections. [Server clocks](docs/CLOCK.md)
- **Webhooks and metrics.** Every event as signed JSON, or to Slack and Discord, and `/api/metrics` for Prometheus.
  [Integrations](docs/INTEGRATIONS.md)
- **Self-healing.** A busy port pauses only its own protocol, and a crashed core restarts by itself.

</details>

<details>
<summary><b>Access and security</b></summary>

<br>

- **Roles.** Owner, admin and reseller, plus Support and Finance for a team. Resellers see only their own users, within
  their quota.
- **Sign-in.** Two-step codes, and passkeys once the panel has a domain with HTTPS. Sensitive actions ask for the
  password again after ten minutes.
- **Sessions and API keys.** Sign out any browser from anywhere; read-only or full keys, with an expiry if you set one.
  [API](docs/API.md)
- **Audit trail.** Every change made in the panel or through the API, and every change that was refused, kept for 180
  days. [Audit trail](docs/AUDIT.md)

</details>

<details>
<summary><b>The interface and its languages</b></summary>

<br>

The panel is laid out like a control room: the live network on a map, a globe or an equipment rack, usage charts that
zoom, analytics you can click into, live logs, an alert centre and a full-screen Mission control.
<kbd>Ctrl</kbd>/<kbd>Cmd</kbd>+<kbd>K</kbd> opens a command palette, the themes are Navy, OLED and Light, and a
presentation mode covers addresses, domains, links, keys, QR codes and customers' messages for screens and screenshots.

The panel, the users' pages, the shop, the emergency pack and the bot are available in Persian, English, Chinese,
Russian, Arabic and Turkish. Urdu, Burmese and Turkmen have the emergency pack so far. In the panel and on their own
page, each person gets their own language, digits, calendar and time zone, and the layout runs right to left where the
script needs it. Translations beyond Persian and English still want a native speaker's eye, and corrections are welcome.
[Languages](docs/LANGUAGES.md)

</details>

## Documentation

| Subject | Guides |
| --- | --- |
| **Connecting** | [Protocols](docs/PROTOCOLS.md) · [Anti-censorship](docs/ANTI-CENSORSHIP.md) · [Countries](docs/COUNTRIES.md) · [Filtering in Iran, late 2026](docs/IRAN-2026.md) · [Routing and WARP](docs/ROUTING.md) · [Filtering and safety](docs/FILTERING.md) · [Xray JSON and TLS fragment](docs/XRAY-JSON.md) · [SSH proxy](docs/SSH.md) |
| **Shutdowns** | [Emergency pack](docs/EMERGENCY.md) · [Shutdown-ready relays](docs/SHUTDOWN-RELAYS.md) · [Bridge](docs/BRIDGE.md) · [DNS tunnels](docs/DNS-TUNNELS.md) · [xICMP ping tunnel](docs/XICMP.md) · [Dunvex Core](docs/CORE.md) |
| **Servers** | [Servers](docs/NODES.md) · [Relays and reverse tunnels](docs/RELAY.md) · [Domains](docs/DOMAINS.md) · [CDN helper](docs/CDN.md) · [Config health](docs/CONFIG-HEALTH.md) · [Server clocks](docs/CLOCK.md) |
| **Users and sales** | [Tags and filters](docs/USERS.md) · [Sales and payments](docs/BILLING.md) · [Free trial](docs/TRIAL.md) · [Broadcast](docs/BROADCAST.md) · [App notifications](docs/NOTIFICATIONS.md) · [Support inbox](docs/SUPPORT.md) |
| **Operations** | [Updates](docs/UPDATES.md) · [Backups](docs/BACKUP.md) · [Database](docs/DATABASE.md) · [Audit trail](docs/AUDIT.md) · [Webhooks and metrics](docs/INTEGRATIONS.md) · [API](docs/API.md) · [Analytics API](docs/ANALYTICS.md) |
| **Project** | [Languages](docs/LANGUAGES.md) · [Roadmap](docs/ROADMAP.md) · [Contributing](CONTRIBUTING.md) · [Security](.github/SECURITY.md) |

## Build from source

With Go 1.26 and Node.js 22:

```bash
cd web && npm ci && npm run build && cd ..
go build -o dunvex ./cmd/dunvex
```

[Contributing](CONTRIBUTING.md) explains the tests and how the pictures on this page are drawn. Report a security
problem [privately](.github/SECURITY.md), never in a public issue.

## License

**GNU AGPL-3.0-only**, © 2026 Pedram. You may use, study, change and share Dunvex. Whoever shares a changed version,
or runs one for other people, must offer them its full source under the same license, keep the author's credit in the
interface and give it a name of its own. The terms are in [LICENSE](LICENSE) and [NOTICE](NOTICE); the Dunvex name, the
logo and the names Dunvex Core, Nox, Velox and Lynx are covered by [TRADEMARKS](TRADEMARKS.md), not by the AGPL. Any
other terms come from Pedram alone, in writing.

<br>

<p align="center">
  If Dunvex keeps a line open for you, a ★ helps the next person find it.
</p>

<p align="center"><sub>Made by <a href="https://github.com/pedramrj">Pedram</a>. The cores are downloaded at install time or when first needed, and keep their own licenses.</sub></p>
