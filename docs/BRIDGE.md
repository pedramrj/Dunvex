# The Dunvex Bridge (engine, phase 1)

The Bridge is a resilient, encrypted, multi-carrier tunnel between two Dunvex
servers we own: one inside Iran (the **relay**) and one abroad (the **target**).
Users keep their normal apps and connect to the Iranian relay with the usual
protocols (Reality, Hysteria2, SSH and the rest) — that traffic stays inside the
country. The relay carries their bytes across the border to the target through
the Bridge, over whichever carriers are getting through right now. Because we own
both ends, the carriers can be unusual (raw ICMP, our own TCP, DNS) and need no
support in the user's app.

It exists because, by late 2026, no single protocol survives in Iran: filtering
has moved toward a whitelist (a source-IP allowlist during shutdowns, SNI
blocklists with SNI-to-DNS consistency checks, DPI that reassembles fragmented
ClientHellos, RSTs after Reality handshakes), and on some routes only ICMP
passes. The Bridge's answer is not a better single trick but many carriers at
once, measured every second, with the stream failing over to the healthy ones
faster than the filter can react.

## How it fits Dunvex

Dunvex already has relay servers and reverse tunnels (`internal/relay`, the nodes
in `internal/node`, the Servers page). The Bridge is a **new relay mode,
`bridge`**, beside `forward` and `reverse`. It keeps the reverse tunnel's exact
shape:

- the relay inside Iran opens [smux](https://github.com/xtaci/smux) streams for
  the forwarded ports (every protocol of the target, same ports, TCP and UDP),
- the target abroad accepts those streams and connects them to its own protocols,
- each user's own address rides in the stream header (v1.39), and the target reaches its protocols from a
  loopback alias of that user's own, so devices, device limits, the map and the operator stats see the real user.

The only thing that changes under smux is the transport. Instead of one
pinned-TLS link, the Bridge gives smux a `net.Conn` built as

```
smux  ->  kcp (reliability over lossy carriers)  ->  Transport (multi-carrier)
```

the same pattern the repo already uses for DNS tunnels (kcp + smux over a packet
conn, `internal/dnstt`). So every protocol a relay can forward works over the
Bridge with no per-protocol work, and links that point at the Iranian relay keep
working with every app.

Direction: the target **abroad** is the Bridge client that dials the carriers
toward the relay in Iran (abroad→Iran, the direction filtering leaves alone more
often), and the relay answers. Most of a user's download therefore rides the easy
way, and the constrained Iran→abroad answers are paced under the reported volume
triggers.

## The session layer (`internal/bridge/session.go`)

- **Probe resistance.** The client's opening frame is sealed with a key derived
  from the pre-shared key alone, so without the PSK no valid handshake can be
  forged and the server answers **nothing at all** — no error, no RST, no packet.
  A scanner sees a silent host. A **replayed** handshake is handled too: the
  server remembers the ephemeral keys it has seen and never installs a second
  session from one (which would reset the counter and reuse record nonces), and
  it re-answers only the genuine client still re-sending its Init (same carrier,
  a few seconds), so a replay prober — the kind the GFW runs — gets silence.
- **Authentication + forward secrecy.** The session key mixes the PSK with
  X25519(client ephemeral, relay static). The PSK authenticates; the ephemeral
  gives forward secrecy against a later PSK leak. (A static-key compromise is not
  covered — that would need a server ephemeral and a second round trip, i.e. full
  Noise IK; a later hardening.)
- **Records.** Each frame is ChaCha20-Poly1305 with a per-direction counter nonce
  (never repeats under one key), and the 16-byte sid+seq header is masked
  QUIC-style from the ciphertext, so frames look like random bytes end to end. The
  handshake reply is sealed under a separately derived key, so it never shares the
  record nonce space.
- **Replay protection.** A wide sliding window (4096) drops replays while
  tolerating the deep reordering of frames striped across carriers of very
  different RTT; a different session has a different key, so a captured frame can
  never be replayed into another session.
- **Shaping.** Data frames are padded to a few size buckets (a full data frame
  lands on the top bucket, so bulk packets are not padded while small ones hide
  among a handful of sizes), and the Init and Resp are padded too, so the
  handshake has no fixed size to fingerprint.

## The carriers (`internal/bridge/carrier_*.go`)

Each carrier is a small, independent driver that only moves opaque frames
best-effort; the encryption, health, pacing and failover all sit above it. Turn
on any set.

A carrier never learns its peer on its own. It hands every inbound frame up with
the source it came from, and only the Transport — once that frame authenticates
(a valid Init with a fresh ephemeral, or a record that opens under the session
key) — binds where the carrier sends. So one spoofed or junk packet to a carrier
port can neither redirect the relay's traffic nor draw an answer: the ICMP
answerer replies with data only to the authenticated peer, the fake-TCP server
SYN-ACKs any SYN (as a normal host would) but binds its data peer only on an
authenticated segment, and the CDN listener makes a new WebSocket the active link
only after a frame on it opens (dropping the rest silently, and answering a wrong
path with an ordinary nginx-style 404). Values that would otherwise be constant
across every install — the ICMP echo id, the CDN path — are derived from the
pre-shared key, so there is no fixed marker for a scanner to look for.

| Carrier | Why | Weak point |
| --- | --- | --- |
| **ICMP** (raw sockets) | On the worst days reported, echo was the only thing crossing (net4people #676). A `server-sends-requests` option follows #676's workaround for one-way echo blocks. | ~50k pps cap and a reroute above ~30 MB/s, so it is paced well under (default 22 MB/s). Linux only. |
| **fake-TCP** (raw sockets, paqet-style) | We build our own TCP-looking packets (net4people #570); a firewall rule drops the kernel's RSTs on the port, so stateful DPI sees ordinary PSH/ACK and nothing to lock onto. | Needs root and both ends; Linux only. Prior art read, read-only: `github.com/hanselime/paqet`. |
| **UDP** | The fastest carrier when UDP is open; random-looking framing and padding. | First to die when the filter blocks UDP. |
| **TLS via a CDN, with ECH** | WebSocket inside TLS through a CDN in front of the relay. With ECH on (the CDN's own config from its DNS, or one pasted; see [ECH](#ech-on-the-cdn-carrier)) a filter sees only the CDN's public name. Reached tens of MB/s on some routes. | Throttled to a crawl on at least one phone ISP; depends on the ECH name being allowed. ECH hides the name, not the route. |
| **DNS** | The last resort in a full shutdown; reuses the in-repo dnstt. | Slow, for keeping a thin link alive. |
| **HTTPS polling** | Plain HTTPS POSTs from the relay, held open for an answer, with no WebSocket upgrade (meek and XHTTP style), straight or through a CDN; in the mid-2025 blackout only DNS, HTTP and HTTPS were let through (arXiv 2507.14183). | A round trip per batch of frames: slower than a WebSocket. |
| **Reverse DNS** | The relay asks Iran's own resolvers about a zone the server abroad answers for, so nothing comes in from abroad; DNS through Iranian resolvers was the last thing working in February 2026 (#561). | As slow as the DNS carrier. |

## The scheduler (`internal/bridge/transport.go`)

Probes every second give each carrier a live state — up/down, RTT, loss, last
failure. kcp packets ride the healthiest carrier whose per-carrier cap still has
room; a carrier that misses a few probes in a row is marked down and dropped from
the choice within ~3 seconds, and because kcp retransmits on the next healthy
carrier, **open streams survive a carrier dying**. Each carrier has a byte-rate
cap (a token bucket), plus jitter and padding, so traffic stays under volume
triggers.

## Panel

On the Servers page, a Bridge relay's card shows every carrier live — a state
LED, throughput, RTT, loss and the last failure — in the Signal Console style,
and the settings let you turn carriers on or off and set their ports and caps.

![The Bridge carrier console on the Servers page](bridge-screens/console-full-en.jpg)

![Bridge carrier settings](bridge-screens/settings-carriers-en.jpg)

کنسول حامل‌های پل و تنظیمات آن‌ها، به فارسی:

![کنسول حامل‌های پل](bridge-screens/console-full-fa.jpg)

## Setting one up

1. Install the node on both servers (`bash <(curl … ) node`), as for any relay.
   On the Iranian relay put the agent on a port its datacenter lets in from abroad
   (`DUNVEX_NODE_PORT=2096 bash <(curl … ) node`; see the border test below).
2. In the panel, **Servers → Add server**, paste the Iranian server's token,
   choose **Relay**, set the mode to **Bridge**, and pick the target (this
   server, or another node abroad). Turn on the carriers you want and set their
   ports and caps. The panel generates the Bridge keys and the pre-shared key and
   pushes them to both ends.
3. The relay comes up listening on its carriers; the target abroad dials it and
   the Bridge session forms. The card then shows every carrier live.

The DNS carrier needs a zone whose NS records point at the relay; the CDN carrier
needs a CDN-fronted domain for the relay (empty means dial the relay directly
with its pinned certificate), and can add ECH on top.

## ECH on the CDN carrier

With a CDN in front of the relay (Cloudflare, for example), the CDN carrier can use
Encrypted Client Hello. Set it in the relay's **Bridge settings** on the Servers
page, under the CDN domain:

- **Off**: the carrier sends the CDN domain in the clear in its TLS handshake, as
  any HTTPS site does.
- **From the CDN's DNS**: the panel reads the CDN's own ECH config from the DNS
  HTTPS record of the CDN domain (for a domain on Cloudflare without a record of
  its own, Cloudflare's shared one, public name `cloudflare-ech.com`), looks it up
  again every half hour, and keeps the last good one while DNS fails.
- **Paste a config**: the ECHConfigList in base64, as in the `ech=` value of an
  HTTPS record (the whole record, or a PEM `ECHCONFIG` block, works too).

What ECH hides, and what it does not:

- It hides **one thing: the server name in the ClientHello**. A filter that reads
  the TLS handshake sees the config's public name (`cloudflare-ech.com`) instead of
  the relay's CDN domain, so an SNI blocklist or an SNI whitelist cannot single that
  domain out.
- It does **not** hide the address dialled, the port, the timing or the volume of
  the traffic, and it does not make the route any harder to block. A filter can
  still block the CDN's addresses or the port, block ECH itself (some networks drop
  handshakes to the public name `cloudflare-ech.com` or with the ECH extension), or
  throttle the CDN. ECH is one more option for one carrier, not a way around an IP
  or route block.

The rules the carrier keeps:

- ECH needs the CDN domain (the name it hides) and a CDN that holds the ECH keys,
  so the panel refuses ECH without a CDN domain, with an address in its place, or
  with a pasted config whose public name is the CDN domain itself. Only the side
  that dials (the target abroad) gets the config; the relay's listener needs none,
  since the CDN takes ECH off before the connection reaches the relay.
- With ECH the carrier speaks TLS 1.3 only (ECH does not exist below it) and checks
  the CDN's certificate by name, never by a pin.
- **Accepted** is counted only when the handshake says the CDN took ECH (Go's
  `ConnectionState().ECHAccepted`), not when the extension was merely sent.
- **Rotated**: CDNs change their ECH keys now and then. A CDN that gets an old
  config refuses it and hands back its current one; the carrier first checks the
  CDN's certificate for the public name, then dials again at once with the newer
  config and keeps using it. The relay's card says so, so that a pasted config can
  be replaced; from the CDN's DNS the panel picks the new one up on its next lookup.
- **Rejected**: a CDN that refuses the config and offers nothing newer (the config
  has expired, or ECH is off for the domain) leaves the CDN carrier down, with the
  reason on the relay's card. The carrier **never falls back to sending the name in
  the clear**; the other carriers carry the link meanwhile.
- **Waiting**: from the CDN's DNS with no config found yet, the carrier does not
  dial at all until one arrives.
- A config from the CDN's DNS that changes is handed to the running link without
  restarting it (a restart cuts every user connection through the Bridge). Every
  change the owner makes (ECH on or off, its mode, a pasted config, the CDN domain)
  starts a new link, like any other Bridge setting.

The relay's card shows the ECH state under the Bridge line: the public name a filter
sees, and whether the CDN took the config, refused it, or handed back a newer one.
Update the server abroad too: an older one cannot dial with ECH and does not report
its state.

## Test results (hostile-network namespaces)

The Bridge was tested without an Iranian server, in two Linux network namespaces
("iran" and "abroad") joined by a veth pair, with the iran side playing the
border: it drops or limits protocols to reproduce the reported filtering while a
long download runs abroad→iran, and we watch the Bridge keep it going on whatever
still gets through. (`internal/bridge/lab` + the test script; carriers ICMP,
fake-TCP, UDP and TLS-CDN; the DNS carrier is covered by the Go tests.)

| Scenario | What the border did | Carried by | Throughput | Max reorder |
| --- | --- | --- | --- | --- |
| **Baseline** | nothing | fake-TCP | 79.7 MB/s | 45 |
| **Only ICMP passes** | TCP and UDP cut | ICMP, paced to its cap | 21.4 MB/s | 3 |
| **UDP blocked** | UDP dropped | fake-TCP | 88.7 MB/s | 48 |
| **RST after the TLS handshake** | the CDN carrier's port cut | fake-TCP (+ UDP) | 89.2 MB/s | 54 |
| **Loss + rate cap** (≈40 Mbit/s, 3% loss on the download path) | shaped link | fake-TCP / UDP | 3.2 MB/s | 2 |

In **only ICMP**, every other carrier is down (100% probe loss) and ICMP alone
carries the download — handshake included — held at **21.4 MB/s**: its 22 MB/s cap
biting, so the carrier stays under the ~30 MB/s volume-reroute trigger the
research reports (net4people #676). In **RST after the TLS handshake**, the CDN
carrier is dead but the others never notice. The loss+cap row shows the Bridge
delivering a steady 3.2 MB/s through a 40 Mbit/s link with 3% loss.

The **max reorder** column is how far out of order a frame arrived and was still
accepted (the replay window's high-water mark). With several carriers of very
different RTT active at once it reached the 40s–70s here and over 100 in other
runs — always past the 64 a narrow window would allow, so the replay window is
sized at 4096 to avoid dropping legitimate frames and forcing needless kcp
retransmits.

**Resilience — one long download while carriers die and come back** (40 s,
carriers ICMP + fake-TCP + UDP): 2.7 GB delivered, **68.9 MB/s average** across
two carrier-kill events:

- at ~t5, **fake-TCP and UDP are cut**: the download stalls for **~2 seconds**,
  then fails over to **ICMP** and resumes at its 22 MB/s cap — the open stream
  survives;
- at ~t17, the carriers are **restored**: throughput climbs back to ~80–90 MB/s on
  fake-TCP with **no stall** (a recovered carrier rejoins seamlessly);
- at ~t20, **ICMP is cut**: **no stall at all**, because fake-TCP and UDP were
  already carrying the stream.

These are loopback-veth numbers — upper bounds, not Iran speeds. What they show is
the behaviour: the download keeps going on whatever still passes the border, the
failover is a couple of seconds, a recovered carrier rejoins without a hiccup, and
the ICMP cap holds the carrier under its reroute trigger.

The Go tests also prove the handshake, probe resistance (a wrong key gets
silence), replay rejection, header protection, a full smux-over-kcp-over-UDP
transfer, and failover when a carrier dies mid-transfer: `go test ./internal/bridge/`.

## Across the real border (December 2026)

The Bridge was then run between a relay in an Iranian datacenter and a target in
Germany, with users on an ordinary home connection in Iran. First, what the border
let through, measured before installing anything:

- **Iran → abroad** (connections the Iranian server opens) was wide open: TCP at
  27–33 MB/s, TLS with any SNI at about 19 MB/s, UDP without loss.
- **Abroad → Iran** was an allowlist. TCP came in only on Cloudflare's web ports
  (80, 443, 2052, 2053, 2082, 2083, 2086, 2087, 2095, 2096, 8080, 8443, 8880) plus
  53 and 8000; UDP only on 443, 2053, 3478 and 8443. Echo requests from the server
  abroad, SSH and every other port were dropped silently.

So the default agent port (62050) and the old default carrier ports (UDP 8444,
TLS 8445) could not be reached from abroad. With the agent on 2096 and the
carriers on **fake-TCP 8443, UDP 3478 and ICMP with the relay sending the echo
requests**, all three carriers came up at 76–81 ms with no loss, and the defaults
now use these ports (TLS-CDN moved to 2083, a port Cloudflare also proxies).

The test also found a bug, fixed in v1.38.1: with the relay sending the echo
requests, the relay never learned where to send them, so ICMP stayed down. The
panel now passes the target's address, and failing that the relay takes it from
the first session that authenticates on another carrier.

| Path (home connection in Iran → relay → Bridge → Germany) | Carried by | 20 MB download |
| --- | --- | --- |
| Reality, all carriers | fake-TCP / UDP | 3.5 MB/s |
| Reality XHTTP, all carriers | fake-TCP / UDP | 4.2 MB/s |
| Hysteria2, all carriers | fake-TCP / UDP | 2.6 MB/s |
| Reality, **fake-TCP and UDP cut at the target** | ICMP alone | 2.5 MB/s |
| Reality XHTTP, **fake-TCP and UDP cut** | ICMP alone | 2.2 MB/s |
| *For comparison: Reality straight to Germany* | — | 4.5 MB/s |

On that day the home line itself (about 4.5 MB/s) was the limit, not the Bridge.
With only ICMP crossing, a download still ran at 2.2–2.5 MB/s with about 6% echo
loss under load. When the cut was lifted, fake-TCP and UDP were back up within seconds
and rejoined on their own. After the relay restarts, the target notices the dead session
and redials within the smux keep-alive (about 25–40 seconds).

## Shutdown-ready relays

A Bridge relay can also get ready for a shutdown: it watches its own network (normal, heavy filtering, whitelist,
ping only, full shutdown), wakes the carriers that wait for a worse network, spreads the link over several addresses
abroad within a volume budget, can go through another relay that is whitelisted, and holds emergency configs that every
user already has. See [SHUTDOWN-RELAYS.md](SHUTDOWN-RELAYS.md).

## Limits

No tool stays hidden forever. The aim is to make detection expensive and slow and
to let Dunvex change faster than the filter. During a full shutdown with a
source-IP allowlist, a user whose IP is not allowed cannot reach abroad at all;
the Iranian relay helps only while the user can still reach it (domestic traffic),
which is usually the case. The raw-socket carriers (ICMP, fake-TCP) are
Linux-only; both production ends run Linux.

---

# پل Dunvex (موتور، فاز ۱)

پل یک تونل مقاوم، رمزگذاری‌شده و چندحامله بین دو سرور خودمان است: یکی داخل ایران
(**رله**) و یکی خارج (**مقصد**). کاربر مثل همیشه با اپ‌های معمولی (Reality،
Hysteria2، SSH و بقیه) به سرور داخل ایران وصل می‌شود؛ این ترافیک داخل کشور می‌ماند.
رله بایت‌های او را از راه پل و از سالم‌ترین حامل‌ها از مرز به سرور خارج می‌رساند.
چون هر دو سر دست ماست، حامل‌ها می‌توانند غیرعادی باشند (پینگ خام، TCP دست‌ساز، DNS)
و به اپ کاربر وابسته نیستند.

دلیلش این است که تا اواخر ۲۰۲۶ هیچ پروتکل تکی در ایران دوام نمی‌آورد: فیلترینگ به
سمت فهرست سفید رفته (فهرست IP مبدأ در قطعی‌ها، بلاک‌لیست SNI با تطبیق SNI و DNS،
DPIای که تکه‌های ClientHello را سرهم می‌کند، RST بعد از دست‌دهی Reality) و روی بعضی
مسیرها فقط پینگ رد می‌شود. پاسخ پل یک ترفند بهتر نیست، بلکه چند حامل هم‌زمان است که
هر ثانیه سنجیده می‌شوند و ترافیک سریع‌تر از واکنش فیلتر روی حامل سالم می‌رود.

## جای آن در Dunvex

Dunvex از قبل رله و تونل معکوس دارد (`internal/relay`، نودها در `internal/node`،
صفحهٔ سرورها). پل یک **حالت رلهٔ تازه به نام `bridge`** کنار `forward` و `reverse`
است و دقیقاً شکل تونل معکوس را نگه می‌دارد: رلهٔ داخل ایران برای پورت‌های فوروارد
جریان‌های smux باز می‌کند، مقصد خارج آن‌ها را می‌پذیرد و به پروتکل‌های خودش وصل
می‌کند، و IP واقعی کاربر برای محدودیت دستگاه حفظ می‌شود. تنها چیزی که زیر smux عوض
می‌شود حمل‌ونقل است: به‌جای یک لینک TLS، پل یک `net.Conn` می‌دهد که از
`smux → kcp (اطمینان روی حامل‌های پرافت) → حمل‌ونقل چندحامله` ساخته شده — همان الگویی
که Dunvex برای تونل‌های DNS به کار می‌برد. پس هر پروتکلی که رله فوروارد می‌کند بدون
کار جداگانه روی پل کار می‌کند.

جهت: مقصد **خارج** سمت کلاینت پل است و حامل‌ها را به‌سمت رلهٔ داخل ایران باز می‌کند
(خارج→ایران، جهتی که فیلتر بیشتر رهایش می‌کند) و رله جواب می‌دهد. پس بیشتر دانلود
کاربر از راه آسان می‌رود و جواب‌های جهت سخت (ایران→خارج) زیر آستانه‌های حجمی تنظیم
می‌شوند.

## لایهٔ جلسه

- **بی‌جواب برای کاوشگر:** فریم آغازین با کلیدی که فقط از کلید مشترک ساخته می‌شود
  مهر می‌شود؛ بدون آن کلید هیچ دست‌دهی معتبری ساخته نمی‌شود و سرور **هیچ جوابی**
  نمی‌دهد (نه خطا، نه RST، نه بسته). کاوشگر یک میزبان خاموش می‌بیند.
- **احراز هویت و رازداری پیش‌رو:** کلید جلسه، کلید مشترک را با
  X25519(کلید گذرای کلاینت، کلید ثابت رله) ترکیب می‌کند. کلید مشترک احراز می‌کند و
  کلید گذرا در برابر لو رفتن بعدی کلید مشترک رازداری پیش‌رو می‌دهد. (لو رفتن کلید
  ثابت پوشش داده نمی‌شود؛ آن نیاز به Noise IK کامل دارد و بعداً.)
- **رکوردها:** هر فریم با ChaCha20-Poly1305 و nonce شمارنده در هر جهت (که زیر یک
  کلید تکرار نمی‌شود)؛ هدر ۱۶ بایتی به سبک QUIC از متن رمز پوشانده می‌شود تا فریم‌ها
  سرتاسر شبیه بایت تصادفی باشند.
- **ضد بازپخش:** پنجرهٔ لغزان بازپخش را رد می‌کند؛ هر جلسه کلید جداگانه دارد.
- **شکل‌دهی:** فریم‌ها تا چند اندازهٔ ثابت پر می‌شوند تا بسته‌های کوچک بین چند اندازه
  پنهان شوند.

## حامل‌ها

هر حامل یک درایور کوچک و مستقل است که فقط فریم‌ها را جابه‌جا می‌کند؛ رمزگذاری،
سلامت، تنظیم سرعت و جابه‌جایی بالای آن است. هر مجموعه‌ای را می‌شود روشن کرد.

| حامل | چرا | نقطهٔ ضعف |
| --- | --- | --- |
| **پینگ (ICMP)** | در بدترین روزها تنها چیزی بود که رد شد (#676). گزینهٔ «درخواست از سمت رله» راه‌حل #676 برای بلاک یک‌طرفهٔ پینگ است. | سقف ~۵۰k بسته/ثانیه و تغییر مسیر بالای ~۳۰ مگابایت/ثانیه؛ پس خوب زیر آن نگه داشته می‌شود (پیش‌فرض ۲۲). فقط لینوکس. |
| **TCP خام (مثل paqet)** | بسته‌های TCP را خودمان می‌سازیم (#570)؛ یک قانون فایروال RST کرنل را روی آن پورت می‌اندازد تا DPI حالت‌دار الگوی آشنا نبیند. | root و هر دو سر لازم است؛ فقط لینوکس. |
| **UDP** | سریع‌ترین حامل وقتی UDP باز است؛ قاب و پرکردن تصادفی. | اولین قربانی وقتی UDP بسته شود. |
| **CDN با ECH** | وب‌سوکت در TLS از راه یک CDN جلوی رله. با ECH روشن (پیکربندی خود CDN از DNS آن یا یک پیکربندی دستی؛ [پایین‌تر](#ech-روی-حامل-cdn) را ببین) فیلتر فقط نام عمومی CDN را می‌بیند. روی بعضی مسیرها ده‌ها مگابایت/ثانیه. | روی دست‌کم یک اپراتور موبایل خیلی کند شد؛ به مجاز بودن نام ECH بستگی دارد. ECH نام را پنهان می‌کند، نه مسیر را. |
| **DNS** | آخرین راه در قطعی کامل؛ از dnstt موجود. | کند، برای زنده نگه‌داشتن یک لینک نازک. |
| **HTTPS (پولینگ)** | درخواست‌های سادهٔ POST از رله که برای جواب باز می‌مانند، بدون ارتقای WebSocket (به سبک meek و XHTTP)، مستقیم یا از راه CDN؛ در خاموشی میانهٔ ۲۰۲۵ فقط DNS، HTTP و HTTPS رد می‌شد. | برای هر دسته فریم یک رفت‌وبرگشت: کندتر از WebSocket. |
| **DNS معکوس** | رله از DNSهای خود ایران دربارهٔ زونی می‌پرسد که سرور خارج جوابش را می‌دهد، پس چیزی از خارج وارد نمی‌شود؛ DNS از راه DNSهای ایران آخرین چیزی بود که در بهمن ۱۴۰۴ کار می‌کرد (#561). | به کندی حامل DNS. |

## زمان‌بند

هر ثانیه سنجش، به هر حامل حالت زنده می‌دهد (روشن/خاموش، تأخیر، افت، آخرین خطا).
بسته‌های kcp روی سالم‌ترین حاملی می‌روند که سقفش جا دارد؛ حاملی که چند سنجش پشت هم را
از دست بدهد ظرف ~۳ ثانیه خاموش علامت می‌خورد و از انتخاب کنار می‌رود، و چون kcp روی
حامل بعدی بازارسال می‌کند، **جریان‌های باز با مردن یک حامل قطع نمی‌شوند**. هر حامل سقف
سرعت دارد، به‌علاوهٔ لرزش و پرکردن، تا زیر آستانه‌های حجمی بماند.

## پنل

در صفحهٔ سرورها، کارت رلهٔ پل هر حامل را زنده نشان می‌دهد — LED وضعیت، گذردهی، تأخیر،
افت و آخرین خطا — به سبک Signal Console، و تنظیمات اجازه می‌دهد حامل‌ها را روشن/خاموش
کنی و پورت و سقفشان را بگذاری (تصاویر بالا).

## راه‌اندازی

۱. نود را روی هر دو سرور نصب کن (مثل هر رله). روی رلهٔ ایران ایجنت را روی پورتی بگذار که دیتاسنترش از خارج راه می‌دهد (`DUNVEX_NODE_PORT=2096 bash <(curl … ) node`). ۲. در پنل، **سرورها ← افزودن سرور**،
توکن سرور ایران را بچسبان، **رله** را انتخاب کن، حالت را روی **پل** بگذار و مقصد را
انتخاب کن (همین سرور یا نودی در خارج). حامل‌ها را روشن کن و پورت و سقف بده؛ پنل
کلیدهای پل و کلید مشترک را می‌سازد و به هر دو سر می‌فرستد. ۳. رله روی حامل‌هایش گوش
می‌دهد، مقصد خارج به آن وصل می‌شود و پل برقرار می‌شود.

حامل DNS زونی لازم دارد که رکوردهای NS آن به رله اشاره کند؛ حامل CDN دامنه‌ای از
رله پشت CDN لازم دارد (خالی یعنی اتصال مستقیم به رله با گواهی سنجاق‌شده) و می‌تواند
ECH هم داشته باشد.

## ECH روی حامل CDN

وقتی جلوی رله یک CDN (مثلاً Cloudflare) باشد، حامل CDN می‌تواند از ECH
(Encrypted Client Hello) استفاده کند. آن را در **تنظیمات پل** رله در صفحهٔ سرورها،
زیر دامنهٔ CDN، تنظیم کن:

- **خاموش**: حامل، مثل هر سایت HTTPS، دامنهٔ CDN را آشکار در دست‌دهی TLS می‌فرستد.
- **از DNS خود CDN**: پنل پیکربندی ECH خود CDN را از رکورد HTTPS دامنهٔ CDN
  می‌خواند (برای دامنه‌ای روی Cloudflare که رکورد خودش را ندارد، پیکربندی مشترک
  Cloudflare با نام عمومی `cloudflare-ech.com`)، هر نیم ساعت دوباره نگاه می‌کند و تا
  وقتی DNS جواب ندهد آخرین پیکربندی سالم را نگه می‌دارد.
- **پیکربندی دستی**: ECHConfigList به base64، مثل مقدار `ech=` در رکورد HTTPS
  (خود رکورد کامل یا یک بلوک PEM با `ECHCONFIG` هم پذیرفته می‌شود).

ECH چه چیزی را پنهان می‌کند و چه چیزی را نه:

- فقط **یک چیز را پنهان می‌کند: نام سرور در ClientHello**. فیلتری که دست‌دهی TLS را
  می‌خواند به‌جای دامنهٔ CDN رله، نام عمومی پیکربندی (`cloudflare-ech.com`) را
  می‌بیند؛ پس بلاک‌لیست یا فهرست سفید مبتنی بر SNI نمی‌تواند آن دامنه را جدا کند.
- نشانی مقصد، پورت، زمان‌بندی و حجم ترافیک را **پنهان نمی‌کند** و بستن مسیر را
  سخت‌تر نمی‌کند. فیلتر هنوز می‌تواند نشانی‌های CDN یا پورت را ببندد، خود ECH را
  ببندد (بعضی شبکه‌ها دست‌دهی‌هایی را که به نام عمومی `cloudflare-ech.com` می‌روند یا
  افزونهٔ ECH دارند می‌اندازند) یا CDN را کند کند. ECH یک گزینهٔ دیگر برای یک حامل
  است، نه راهی برای دور زدن بستن IP یا مسیر.

قاعده‌هایی که حامل نگه می‌دارد:

- ECH دامنهٔ CDN را لازم دارد (همان نامی که پنهان می‌شود) و CDNای که کلیدهای ECH
  دستش باشد؛ پس پنل ECH را بدون دامنهٔ CDN، با نشانی IP به‌جای دامنه، یا با پیکربندی
  دستی‌ای که نام عمومی‌اش خود دامنهٔ CDN است نمی‌پذیرد. پیکربندی فقط به سمتی داده
  می‌شود که وصل می‌شود (مقصد خارج)؛ شنوندهٔ رله آن را لازم ندارد، چون CDN پیش از رسیدن
  اتصال به رله ECH را باز می‌کند.
- با ECH حامل فقط TLS 1.3 حرف می‌زند (ECH پایین‌تر از آن وجود ندارد) و گواهی CDN را
  با نام می‌سنجد، نه با سنجاق.
- **پذیرفته** فقط وقتی شمرده می‌شود که خود دست‌دهی بگوید CDN آن را پذیرفته
  (`ConnectionState().ECHAccepted` در Go)، نه وقتی که افزونه فقط فرستاده شده.
- **چرخیده**: CDNها گاهی کلیدهای ECH را عوض می‌کنند. اگر CDN پیکربندی قدیمی بگیرد،
  آن را رد می‌کند و پیکربندی فعلی‌اش را پس می‌دهد؛ حامل اول گواهی CDN را برای نام
  عمومی می‌سنجد، بعد بی‌درنگ با پیکربندی تازه دوباره وصل می‌شود و از همان استفاده
  می‌کند. کارت رله این را نشان می‌دهد تا پیکربندی دستی عوض شود؛ در حالت DNS پنل در
  جست‌وجوی بعدی خودش پیکربندی تازه را برمی‌دارد.
- **رد شده**: اگر CDN پیکربندی را رد کند و چیز تازه‌تری ندهد (پیکربندی منقضی شده یا
  ECH برای آن دامنه خاموش است)، حامل CDN خاموش می‌ماند و دلیلش روی کارت رله می‌آید.
  حامل **هرگز به فرستادن آشکار نام برنمی‌گردد**؛ در این مدت حامل‌های دیگر لینک را
  نگه می‌دارند.
- **در انتظار**: در حالت DNS تا وقتی پیکربندی‌ای پیدا نشده، حامل اصلاً وصل نمی‌شود.
- پیکربندی‌ای که از DNS خود CDN می‌آید، وقتی عوض شود بدون ری‌استارت به لینک در حال
  کار داده می‌شود (هر ری‌استارت همهٔ اتصال‌های کاربران روی پل را قطع می‌کند). هر
  تغییری که مالک می‌دهد (روشن و خاموش کردن ECH، حالت آن، پیکربندی دستی، دامنهٔ CDN)
  مثل هر تنظیم دیگر پل یک لینک تازه می‌سازد.

کارت رله زیر خط پل وضعیت ECH را نشان می‌دهد: نام عمومی‌ای که فیلتر می‌بیند، و اینکه
CDN پیکربندی را پذیرفت، رد کرد یا پیکربندی تازه‌تری پس داد. سرور خارج را هم به‌روز
کن؛ نسخهٔ قدیمی‌تر نمی‌تواند با ECH وصل شود و وضعیتش را گزارش نمی‌دهد.

## نتیجهٔ آزمایش

پل بدون سرور ایران، در دو namespace شبکهٔ لینوکس («iran» و «abroad») که با یک جفت
veth به هم وصل‌اند آزمایش شد؛ سمت iran نقش مرز را بازی می‌کند و پروتکل‌ها را می‌اندازد
یا محدود می‌کند تا فیلترینگ گزارش‌شده را بازسازی کند، در حالی که یک دانلود بلند از
خارج به ایران جریان دارد. جدول نتیجه‌ها بالا در بخش انگلیسی است.

## روی مرز واقعی (آذر ۱۴۰۵)

بعد پل بین یک رله در دیتاسنتری در ایران و مقصدی در آلمان راه افتاد و کاربر از یک
اینترنت خانگی معمولی در ایران وصل شد. اول، چیزی که مرز پیش از نصب رد می‌کرد:

- **ایران ← خارج** (اتصال‌هایی که سرور ایران باز می‌کند) کاملاً باز بود: TCP با
  ۲۷ تا ۳۳ مگابایت بر ثانیه، TLS با هر SNI حدود ۱۹ مگابایت و UDP بدون افت.
- **خارج ← ایران** فهرست سفید بود: TCP فقط روی پورت‌های وب Cloudflare (۸۰، ۴۴۳،
  ۲۰۵۲ تا ۲۰۹۶، ۸۰۸۰، ۸۴۴۳، ۸۸۸۰) به‌علاوهٔ ۵۳ و ۸۰۰۰، و UDP فقط روی ۴۴۳، ۲۰۵۳،
  ۳۴۷۸ و ۸۴۴۳. پینگ از سرور خارج، SSH و بقیهٔ پورت‌ها بی‌صدا دور ریخته می‌شد.

پس پورت پیش‌فرض ایجنت (۶۲۰۵۰) و پورت‌های قبلی حامل‌ها (UDP ۸۴۴۴ و TLS ۸۴۴۵) از
خارج در دسترس نبودند. با ایجنت روی ۲۰۹۶ و حامل‌های **fake-TCP روی ۸۴۴۳، UDP روی
۳۴۷۸ و ICMP با درخواست از سمت رله**، هر سه حامل با ۷۶ تا ۸۱ میلی‌ثانیه و بدون افت
بالا آمدند و پیش‌فرض‌ها حالا همین پورت‌ها هستند (TLS-CDN رفت روی ۲۰۸۳ که Cloudflare
هم آن را پروکسی می‌کند).

این آزمایش یک باگ هم پیدا کرد که در v1.38.1 درست شد: وقتی رله درخواست پینگ را
می‌فرستاد، نمی‌دانست به کجا بفرستد و ICMP بالا نمی‌آمد. حالا پنل نشانی مقصد را
می‌دهد و اگر نداد، رله آن را از اولین جلسهٔ معتبر روی حامل دیگر برمی‌دارد.

| مسیر (اینترنت خانگی ایران ← رله ← پل ← آلمان) | حامل | دانلود ۲۰ مگابایت |
| --- | --- | --- |
| Reality، همهٔ حامل‌ها | fake-TCP / UDP | ۳٫۵ مگابایت بر ثانیه |
| Reality XHTTP، همهٔ حامل‌ها | fake-TCP / UDP | ۴٫۲ |
| Hysteria2، همهٔ حامل‌ها | fake-TCP / UDP | ۲٫۶ |
| Reality، **fake-TCP و UDP در مقصد قطع** | فقط ICMP | ۲٫۵ |
| Reality XHTTP، **fake-TCP و UDP قطع** | فقط ICMP | ۲٫۲ |
| *برای مقایسه: Reality مستقیم به آلمان* | — | ۴٫۵ |

آن روز سقف، خود اینترنت خانگی بود (حدود ۴٫۵ مگابایت)، نه پل. وقتی فقط پینگ از
مرز رد می‌شد، دانلود باز هم با ۲٫۲ تا ۲٫۵ مگابایت و حدود ۶٪ افت پینگ زیر بار ادامه
داشت. وقتی قطعی برداشته شد، fake-TCP و UDP ظرف چند ثانیه برگشتند و خودشان دوباره
وارد شدند. بعد از ری‌استارت رله، مقصد جلسهٔ مرده را می‌فهمد و در مهلت keep-alive
(حدود ۲۵ تا ۴۰ ثانیه) دوباره وصل می‌شود.

## آمادگی برای قطعی

رلهٔ پل می‌تواند برای قطعی هم آماده شود: شبکهٔ خودش را می‌پاید (عادی، فیلترینگ سنگین، لیست سفید، فقط پینگ، قطعی
کامل)، حامل‌هایی را که منتظر شبکهٔ بدترند بیدار می‌کند، لینک را زیر سقف حجم میان چند آدرس خارجی پخش می‌کند، می‌تواند
از رلهٔ دیگری که در لیست سفید است بگذرد، و کانفیگ‌های اضطراری‌ای دارد که همهٔ کاربران از قبل دارند.
[SHUTDOWN-RELAYS.md](SHUTDOWN-RELAYS.md) را ببینید.

## محدودیت‌ها

هیچ ابزاری برای همیشه پنهان نمی‌ماند؛ هدف این است که تشخیص گران و کند باشد و Dunvex
سریع‌تر از فیلتر عوض شود. در قطعی کامل با فهرست سفید IP، کاربری که IPش مجاز نیست اصلاً
به خارج نمی‌رسد؛ رلهٔ ایران فقط تا وقتی کمک می‌کند که کاربر بتواند به آن برسد. حامل‌های
سوکت خام (پینگ، TCP خام) فقط لینوکس‌اند؛ هر دو سر تولید لینوکس‌اند.
