# Relay servers (v1.15) and reverse tunnels (v1.16)

A **relay** is a second server, usually inside a censoring country (Iran, China, Russia…), that users connect to
instead of the server abroad. It passes their traffic, unchanged, to the server that runs the protocols. Users reach
a domestic address (often faster and less filtered), and only the relay talks to the server abroad.

The relay runs no protocols and holds no keys: the protocols' encryption goes end to end, from the phone to the
target server. Usage, limits and expiry are still counted on the target, exactly as before.

Two things are readable on the relay all the same:

- **SOCKS and HTTP** have no encryption of their own, so the relay sees what anybody on the way sees.
- **The emergency configs without 🔒.** The relay ends their TLS or DNS tunnel itself and can read what passes. The ones
  marked 🔒 beside them stay encrypted up to the target server, with keys the relay never gets
  ([SHUTDOWN-RELAYS.md](SHUTDOWN-RELAYS.md#emergency-configs)).

## Setting one up

1. On the relay server run the node installer: `bash <(curl -Ls https://raw.githubusercontent.com/pedramrj/Dunvex/main/install.sh) node`
   (on a server that cannot reach GitHub, copy the `dunvex` binary and use `DUNVEX_BINARY`).
   Inside an Iranian datacenter, put the agent on a port that datacenter lets in from abroad:
   `DUNVEX_NODE_PORT=2096 bash <(curl -Ls https://raw.githubusercontent.com/pedramrj/Dunvex/main/install.sh) node`.
   Measured on a Tehran datacenter (Dec 2026), only Cloudflare's web ports came in from abroad (TCP 80, 443,
   2052–2096, 8080, 8443, 8880, plus 53 and 8000; UDP 443, 2053, 3478, 8443), so the default agent port 62050 was
   unreachable from the panel. In other countries, check first which ports the datacenter lets in from abroad.
2. In the panel: **Servers › Add server**, paste the token, choose **Relay**, and pick the **target server**: this
   panel's server or one of your nodes.
3. If the panel serves more than one country, check the relay's country on its card (see
   [The relay's country](#the-relays-country)).

The panel and the relay talk over mutual TLS with pinned certificates, as with any node.

## Forward, reverse or bridge

- **Forward** (default): the relay connects to the target server for each user connection.
- **Reverse**: the target server connects to the relay instead and keeps a few links open to the relay's **tunnel
  port**; user connections travel back over those links. Nothing ever connects from the relay to the server abroad,
  which helps when connections from the relay's country to abroad are blocked or slow while the other direction
  still works.
- **Bridge**: the same shape as reverse, but the one TLS link is replaced by the **Dunvex Bridge**, a resilient
  multi-carrier tunnel (ICMP, fake-TCP, UDP, TLS through a CDN with optional ECH, DNS) that probes every second and
  fails over on its own. For the worst conditions, when no single protocol survives the border. See
  [BRIDGE.md](BRIDGE.md).

A Bridge relay with a CDN in front can give its CDN carrier **ECH** in the relay's Bridge settings: the CDN's own
config from its DNS, or a pasted one. Only the side that dials (the target abroad) gets the config. ECH hides one
thing, the relay's CDN domain in the TLS ClientHello: a filter sees the CDN's public name (such as
`cloudflare-ech.com`) instead. It does not hide the address, the port, the timing or the volume, and **the route can
still be blocked**. When the CDN refuses the config, the CDN carrier stays down rather than send the name in the
clear. See [ECH on the CDN carrier](BRIDGE.md#ech-on-the-cdn-carrier).

The reverse links are TLS 1.3 to the relay's own certificate (the same one the panel pins for the relay), plus a
32-character secret the panel makes for each relay. Many user connections share each link (multiplexed with
[smux](https://github.com/xtaci/smux), MIT), and the links reconnect by themselves. The target server reaches only
the ports of the protocols it relays, never anything else on itself. The relay's card shows the tunnel: how many
links are up and where they come from.

The tunnel port must be open on the relay and differ from the protocols' ports (with a port shift, from the shifted
ones). The target can be this panel's server or a node; a node keeps its links even after a restart.

## What it forwards

Every protocol of the target, on the same port, TCP and UDP as the protocol needs (Reality, XHTTP, Trojan,
Hysteria2, TUIC, WireGuard, AmneziaWG, OpenVPN, Mieru, TrustTunnel, the Telegram proxy and the rest). When the target's
protocols change, the relay follows within seconds.

Not forwarded: **NaiveProxy** (apps dial its domain, not an address), the **DNS tunnels** (XDNS, dnstt and
Slipstream work through DNS records), the **ping tunnel** (xICMP has no port to forward) and **CDN configs** (they already go through the CDN's address).

The relay also keeps a few ports for itself: its agent (the panel's link), a reverse relay's tunnel port, and a
Bridge relay's carrier ports. A target protocol whose port on the relay (its port plus the shift) lands on one of
them, on the same TCP or UDP side, is neither forwarded nor offered through that relay, so it cannot cut the relay
off; the relay's card on the Servers page lists it with what holds the port. Move the protocol or the relay's port,
or give the relay a port shift. (For example the gRPC CDN preset defaults to 2096, the port suggested for the agent
of a relay inside Iran, and Trojan WebSocket to 8443, the Bridge's fake-TCP port.)

## Options

- **Port shift**: the relay listens on each of the target's ports plus this number. With 1000, the target's 443 is
  the relay's 1443. Useful when a port is already taken on the relay (a website on 443, for example).
- **Only through the relay**: users get only the relay's configs for the target; its direct configs are left out.

## Names on the relay (v1.41)

The globe on a relay's card (**Domains and names**) takes several domains for the relay's one address, for example
`ir1.example.com` and `ir2.example.com`. Each name with **Gives configs** on adds one more copy of every relayed config
at that name (`Dunvex · Tehran · Line 1 · Reality`); a label names the copy. With **Configs only through the names**
users get no config with the relay's bare IP: when the relay's address changes, only the DNS record changes and
users keep their configs.

Each name shows what its DNS says (it should point at the relay), **Check all** looks again, and **Add in Cloudflare**
makes the record with the Cloudflare token kept on the Domains page (DNS only, never proxied: a CDN in front of a
relay would reach the relay, not the protocols). The Domains page lists every relay's and server's names with their
state.

## What users get

Each relayed protocol appears once more in the subscription and on the user page, named after the relay (for
example `Dunvex · Tehran · Reality`), with the relay's address and port. AmneziaWG gets its own `.conf` for the
relay, and OpenVPN its own `.ovpn` (at the relay's first name when it is given only by its names). Clash and sing-box profiles include the relayed configs too.

## The Servers page

A relay's card shows its target, every forwarded port with its state (listening, or why not), open connections,
bytes in each direction and the delay from the relay to the target (or that the target is unreachable).

A relay also tries the configs of the servers abroad from its own network ("seen from" its country, for example
"Seen from Iran"): the TCP connection and the TLS handshake with each config's name, on a schedule, with no user
keys. Its card shows how many got through in its last round; the Protocols cards and the servers show which are
blocked. See [COUNTRIES.md](COUNTRIES.md) and, for Iran, [IRAN-2026.md](IRAN-2026.md).

## The relay's country

A relay stands in one country. The owner sets it under **Servers › the relay › Relay's country**; left on *From its
address*, it is the country of the relay's address (DB-IP Lite, looked up on the panel's own server) when the panel
serves that country, else the panel's default (Settings › Countries). A panel that serves Iran alone puts every relay
in Iran, as before. The country decides:

- where the relay's checks are seen from ("Seen from Russia", for example);
- which sites its network watch compares to tell a normal day from filtering, a whitelist or a shutdown: four inside
  the country and four abroad, from the country's profile;
- who gets its emergency configs: when the panel serves several countries, the 🆘 configs in a subscription are those
  of the relays in the user's own country. Their names start with «🆘 قطعی · » for a relay in Iran and «🆘 SOS · »
  elsewhere;
- where its configs come for users in other countries: when the panel serves several, they get them after the rest
  (a config that carried traffic on the user's operator this week keeps its place);
- its emergency domain: a name on the country's own domain, which in China needs an ICP filing (see
  [SHUTDOWN-RELAYS.md](SHUTDOWN-RELAYS.md));
- its hop: a relay chained to another for its shutdown configs must stand in the same country.

See [COUNTRIES.md](COUNTRIES.md) for the profiles.

## Good to know

- **Reverse and Bridge relays carry each user's own address (v1.39).** The relay puts the user's address in the
  tunnel's stream header, and the target reaches its protocols from a loopback address of that user's own
  (127.77.x.y); every core then tells devices apart by itself, and Dunvex maps the alias back. So devices, device
  limits, the live map (the user's own city, with a line to the relay and the relay's trunk to its server) and the
  operator stats see the real user. A target older than v1.39 gets the old header until it is updated.
- In **forward** mode the target still sees users' connections coming from the relay's address: device limits count
  all of a user's devices through one relay as one device, and the map shows them at the relay. Use reverse or
  Bridge mode for full user details.
- The relay needs its ports open in its own firewall. In forward mode it must be able to reach the target; in reverse
  mode the target must be able to reach the relay's tunnel port.
- A relay runs no routing rules and never registers WARP: those belong to the server that runs the protocols.
- A relay cannot point at another relay, and a server with protocols must be emptied before it becomes a relay.

## API

`POST /nodes` and `PUT /nodes/{id}` take `"role": "relay"`, `"relayTarget"` (0 = this server, else a node id),
`"relayShift"`, `"relayOnly"`, `"relayMode"` (`forward`, `reverse` or `bridge`), `"relayPort"` (the tunnel port in
reverse mode) and `"country"` (a two-letter code with a profile, such as `"RU"`; `""` = from its address; any other
code is refused with "there is no profile for the country …"). `GET /nodes` gives each relay `country` (the owner's
choice) and `region` (the country in effect). In bridge mode they also take `"bridge"`: `{ "carriers": [{ "kind", "on", "priority", "capMBps",
"port", "serverRequests" }], "tlsDomain", "dnsZone", "ech", "echConfig" }`, where `ech` is `""` (off), `"dns"` (the
CDN's own config from its DNS) or `"set"` (the base64 `echConfig`). A relay's status lists its `forwards`, in reverse
mode its `tunnel`, and in bridge mode its `bridge` (every carrier's live state). In `GET /nodes` a bridge relay's
`bridgeClient` is the target's side of the Bridge (its own report when the target is another server), with `ech`:
`{ "state", "publicName", "source", "error", "at" }`, the state being `new`, `waiting`, `accepted`, `rotated`,
`rejected` or `failed`. See [BRIDGE.md](BRIDGE.md).

---

# رله‌ها

بخش‌های بالا هنوز ترجمهٔ فارسی کامل ندارند؛ این بخش‌ها می‌گویند رله چه چیزی را می‌تواند بخواند، و کشور رله و ECH پل را.

## رله چه چیزی را می‌تواند بخواند

رله پروتکلی اجرا نمی‌کند و کلیدی ندارد: رمز پروتکل‌ها از گوشی تا سرور مقصد می‌رسد. دو چیز با این حال روی رله خواندنی است:

- **SOCKS و HTTP** از خودشان رمزی ندارند، پس رله همان را می‌بیند که هر کسی سر راه می‌بیند.
- **کانفیگ‌های اضطراری بدون 🔒.** رله خودش TLS یا تونل DNS آن‌ها را باز می‌کند و می‌تواند محتوایشان را بخواند. آن‌هایی که کنارشان با
  نشان 🔒 می‌آیند تا سرور مقصد رمز می‌مانند و کلیدشان هیچ‌وقت به رله نمی‌رسد ([SHUTDOWN-RELAYS.md](SHUTDOWN-RELAYS.md)).

## کشور رله

هر رله در یک کشور است. صاحب پنل آن را در **سرورها › رله › کشور رله** تعیین می‌کند؛ اگر روی
*از روی آدرس* بماند، کشورِ آدرس رله است (DB-IP Lite، که روی سرور خود پنل جست‌وجو می‌شود)
به شرطی که پنل آن کشور را پوشش دهد، وگرنه کشور پیش‌فرض پنل (تنظیمات › کشورها). پنلی که فقط
ایران را پوشش می‌دهد مثل قبل همهٔ رله‌ها را در ایران می‌گذارد. کشور رله این‌ها را تعیین می‌کند:

- بررسی‌های رله «دید از» کجاست (مثلاً «دید از روسیه»)؛
- پایش شبکهٔ رله کدام سایت‌ها را مقایسه می‌کند تا روز عادی را از فیلتر، لیست سفید یا قطعی
  تشخیص دهد: چهار سایت داخل کشور و چهار سایت خارج، از پروفایل همان کشور؛
- کانفیگ‌های اضطراری‌اش به چه کسی می‌رسد: وقتی پنل چند کشور را پوشش می‌دهد، کانفیگ‌های 🆘
  هر اشتراک مال رله‌های کشور خود کاربر است. نامشان برای رله‌ای در ایران با «🆘 قطعی · » و
  جاهای دیگر با «🆘 SOS · » شروع می‌شود؛
- جای کانفیگ‌هایش برای کاربرانِ کشورهای دیگر: وقتی پنل چند کشور را پوشش می‌دهد، آن‌ها این
  کانفیگ‌ها را بعد از بقیه می‌گیرند (کانفیگی که این هفته روی اپراتور کاربر ترافیک رسانده جایش را نگه می‌دارد)؛
- دامنهٔ اضطراری‌اش: نامی روی دامنهٔ خود کشور، که در چین ثبت ICP لازم دارد (نگاه کنید به
  [SHUTDOWN-RELAYS.md](SHUTDOWN-RELAYS.md))؛
- رلهٔ میانی‌اش: رله‌ای که برای کانفیگ‌های قطعی به رلهٔ دیگری زنجیر می‌شود باید با آن در یک
  کشور باشد.

پروفایل‌ها در [COUNTRIES.md](COUNTRIES.md#پروفایل-کشورها).

## ECH روی حامل CDN پل

حامل CDN رلهٔ پل، وقتی جلوی رله یک CDN باشد، می‌تواند از ECH استفاده کند: در **تنظیمات
پل** رله (صفحهٔ سرورها)، زیر دامنهٔ CDN، حالت **از DNS خود CDN** یا **پیکربندی دستی** را
انتخاب کن. پیکربندی فقط به سمتی داده می‌شود که وصل می‌شود (سرور خارج)؛ شنوندهٔ رله آن
را لازم ندارد.

ECH فقط **نام سرور در ClientHello** را پنهان می‌کند: فیلتر به‌جای دامنهٔ CDN رله نام عمومی
CDN (مثلاً `cloudflare-ech.com`) را می‌بیند. نشانی، پورت، زمان‌بندی و حجم ترافیک پنهان
نمی‌ماند و **مسیر هنوز می‌تواند بسته شود**. اگر CDN پیکربندی را رد کند، حامل CDN خاموش
می‌ماند و هرگز نام را آشکار نمی‌فرستد. جزئیات در [BRIDGE.md](BRIDGE.md#ech-روی-حامل-cdn).

در API، تنظیمات `bridge` دو فیلد دیگر هم می‌گیرد: `ech` (خالی یعنی خاموش، `dns` یا
`set`) و `echConfig` (base64، برای `set`). کارت رله وضعیت ECH را از گزارش سرور مقصد
نشان می‌دهد (`bridgeClient.ech`).
