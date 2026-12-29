# Shutdown-ready relays

[فارسی در پایین ↓](#آمادگی-رله-برای-قطعی)

A relay inside a censoring country (Iran, Russia, China…) in **Bridge** mode ([BRIDGE.md](BRIDGE.md)) gets ready for a
shutdown while the internet is still open, and acts on its own when one comes, since the panel abroad cannot reach it
then:

- it watches its own network and tells five states apart;
- carriers that would only draw attention on a normal day sleep until the network gets bad enough;
- the link abroad can spread over several addresses of the server abroad, each under a volume budget, or go through
  another relay that is whitelisted;
- every user already holds **emergency configs** for it, which answer only in a shutdown.

All of it is in the relay's settings (**Servers › the relay › Relay settings › Ready for a shutdown**), and the relay's
card shows its network live. What it checks and how its configs are named follow the relay's country
([RELAY.md](RELAY.md#the-relays-country), [COUNTRIES.md](COUNTRIES.md)); the measurements quoted here come from Iran.

## The relay watches its own network

Once a minute the relay tries four well-known sites abroad (a TCP connection, then a TLS handshake), four sites inside
its country (TCP; both lists come from the country's profile), pings three public resolvers abroad, looks up two names abroad, and checks whether its Bridge is up and over
which carriers. From that round it reads the network's state:

| State | What the relay saw |
| --- | --- |
| **Normal** | Most sites abroad finish a TLS handshake. |
| **Heavy filtering** | Most sites abroad connect, but their TLS handshakes are cut. |
| **Whitelist** | Nothing abroad answers the relay, but the server abroad still reaches it: the Bridge is up over a carrier that is not DNS. |
| **Ping only** | No TCP abroad, but pings abroad come back. |
| **Full shutdown** | Nothing abroad answers, and the Bridge has at most its DNS carriers. |

When the sites inside the country do not answer either, the relay's own line is down and proves nothing, so the state stays as
it was; and one dead server abroad is never taken for a shutdown, since most of several have to fail. A new state counts
only after it has held for three minutes, and going back toward normal takes six, so a bad minute flips nothing. The
card on the Servers page shows the state and since when, what the last check saw, and the recent changes and why
(detected, held by the admin, released).

The admin can turn the watch off (the relay then stays Normal and sends no probes) or hold any state by hand, from the
card or the settings. Holding **Full shutdown** wakes everything that waits for one, which is how to test it before the
day; choosing **Automatic** again hands back to the checks.

## Carriers that wait for a worse network

Every Bridge carrier has a **Runs at** setting: always (the default), or only from a state on, such as *Whitelist or
worse*. The relay starts a sleeping carrier when the network gets that bad and stops it once it is better again, so a
carrier that would stand out on a normal day is not there to be found. The reverse DNS carrier runs from Whitelist by
default.

## Two new carriers

| Carrier | How it works | Why |
| --- | --- | --- |
| **HTTPS polling** | The relay sends plain HTTPS requests (no WebSocket upgrade; meek and XHTTP style) to the server abroad, which answers each with what it has waiting. Straight to the server's address with its pinned certificate, or through a CDN name with a matching SNI. Its port is opened on the server abroad (default 2096). | In the mid-2025 blackout only DNS, HTTP and HTTPS were let through (arXiv 2507.14183). Nothing has to come in from abroad. |
| **Reverse DNS** | The relay is the DNS client: it asks its own network's resolvers (or the ones set) about a zone whose authoritative server is the server abroad, which answers on its port 53 (the dnstt code in the repo). | DNS through Iranian resolvers was the last thing working in February 2026 (net4people #561). A thin link, with nothing coming in from abroad. |

Reverse DNS needs a zone of its own, whose NS record points at the server abroad (not at the relay), apart from the DNS
carrier's zone.

## Several addresses abroad, each with a volume budget

In Iran, an address abroad that carried Reality was blocked after about 50 GB or 4 days, while moving to fresh addresses every
~50 GB kept working ([IRAN-2026.md](IRAN-2026.md)). List more addresses of the server abroad (each must reach the same
server) and set the budget (default 50 GB per 4 days, over a rolling window). The UDP carrier gets one lane per address
and the polling carrier one client per address; the scheduler sends over an address only while its budget has room and
spreads traffic over the ones that do. When every address has spent its budget, the best one carries on: a link that
stops is worse than an address over its budget.

## Through another relay

When the server abroad can no longer reach this relay's address but another relay inside the same country is
whitelisted (an allowlisted datacenter or a business line), choose that relay as the **hop**; the panel refuses a hop
in another country. The hop runs plain port forwards for this
relay: the UDP and direct TLS carriers from abroad reach it through the hop, and its polling requests go out through
it. The hop's own carriers and users are untouched, and the panel refuses a port the hop already uses.

## Emergency configs

For each relay with an emergency domain, every user gets configs that sleep until a shutdown:

- **HTTPS**: VLESS over WebSocket inside TLS, on the relay's own domain in its country (`.ir` in Iran, `.ru` in Russia,
  `.cn` in China…) with a real Let's Encrypt certificate, so the name and the address match as for any site of that
  country. Opens in Hiddify, v2rayNG, Streisand and similar apps.
- **DNS** (optional): a dnstt tunnel whose zone is `t.<domain>`, so the path from the user to the relay never leaves
  the country. Opens in SlipNet.

Each comes twice, and the two differ in one thing: who can read what passes.

| Config | Ends on | The relay can read it | Opens in |
|---|---|---|---|
| HTTPS 🔒 | the server abroad: VLESS Encryption (ML-KEM-768 with X25519) inside the TLS | no | v2rayNG, v2rayN, Happ, Hiddify from 5.6.0 |
| DNS 🔒 | the server abroad: the relay passes the queries of the zone `s.t.<domain>` on unopened | no | SlipNet |
| HTTPS | the relay | yes | every app that opens VLESS |
| DNS | the relay | yes | SlipNet |

The relay is never sent the keys of the 🔒 ones, and an app refuses a relay that pretends to be the server abroad. The
other two are the configs of earlier versions: links and packs that users saved keep working. The HTTPS 🔒 one needs the
current version of Dunvex on the server abroad, the DNS 🔒 one on the relay too; until then users get only the others. No
new DNS record is needed. The DNS 🔒 one is slower than the other, since each query goes on to the server abroad.
The relay still sees who connects to it, when and how much.

For the configs without 🔒 the relay ends the TLS (or the DNS tunnel) itself and hands each stream over the Bridge to the
server abroad. Loopback inbounds serve all of them there; users sign in as always (their UUID, or their name and password for the DNS ones). Before a
shutdown the relay listens on nothing for them, so there is nothing to scan and block early. They wake when the network
reaches the level set (default *Whitelist or worse*) or when the admin wakes them, and sleep again once it is better.
Their keys (the WebSocket paths, the VLESS Encryption key and the dnstt keys) are made once per relay and never rotate, so configs saved months
earlier still work when the subscription cannot be refreshed.

In the subscription they come last, named «🆘 قطعی · ‹relay› · HTTPS» and «🆘 قطعی · ‹relay› · DNS» for a relay in Iran
and «🆘 SOS · ‹relay› · HTTPS» and «🆘 SOS · ‹relay› · DNS» elsewhere, the 🔒 ones first. When the panel serves several countries, each
user gets only those of the relays in the user's own country. The plain subscription carries the HTTPS one; the DNS one is a SlipNet profile on the user page and in the emergency pack, like
every `slipnet://` profile. The emergency pack shows them as a group of their own, last ([EMERGENCY.md](EMERGENCY.md)).
Only users whose subscription is live and who may use the server abroad get them.

To set them up:

1. Pick a domain on the country's own domain (`.ir` in Iran) and host its DNS **inside the country** (ArvanCloud, for
   example, in Iran): DNS hosted abroad does not answer in a shutdown. In mainland China a site needs an ICP filing, and
   so does this domain ([Cloudflare's docs](https://developers.cloudflare.com/china-network/concepts/icp/)); the
   relay's settings say so.
2. Create the records the settings show: `A <domain>` → the relay's address, and with the DNS tunnel also
   `A ns.<domain>` → the relay's address and `NS t.<domain>` → `ns.<domain>`.
3. Keep port 80 of the relay open: the relay gets the certificate itself (HTTP-01), renews it a month before it ends and
   tries again every hour after a failure. The card shows the certificate's end date, or why it failed. Let's Encrypt
   cannot be reached in a shutdown, so the certificate lasts at least about a month into one.
4. The HTTPS port is chosen once (443 when the relay forwards nothing there, else 8443, 2053, 2083, 2087, 2096 or 9443)
   and kept, since saved configs carry it.
5. The DNS config points straight at the relay on port 53 (the relay answers for `t.<domain>` itself); set a resolver
   inside the country instead, with its port, if users can reach only that.
6. Test before the day: **Wake them now** on the card wakes them whatever the network; turn it off afterwards.

## The relay's clock

A shutdown cuts NTP from abroad as well, and a relay whose clock drifts more than two minutes off loses its Bridge and
the Dvx, Nox and Velox handshakes (Shadowsocks 2022 fails at 30 seconds). The relay keeps its clock itself: from
well-known HTTPS sites abroad and, once those stop answering, from its country's own sites (the ones its network watch
uses). It keeps the list the panel sent last, so a shutdown that cuts it off from the panel changes nothing. Its card on
the Servers page shows the clock and where its time comes from, and warns from two seconds off. See
[CLOCK.md](CLOCK.md).

## Design notes: not built

- **Ping emergency config.** A ping-tunnel config to the relay was part of the design. It needs the relay to run the
  ping tunnel's server side and hand its streams to the Bridge, which has not been tested on a relay yet; the pack's
  ping group (copies of the server's own xICMP inbounds) is unchanged.
- **Bale Meet carrier for whitelist mode.** Bale calls stay inside the whitelist, and kulikov0/whitelist-bypass-iran
  carries data through a Bale Meet call ([IRAN-2026.md](IRAN-2026.md)). As a Bridge carrier, the relay and the server
  abroad would each join a meeting and pass Bridge frames (already encrypted by the session layer, so the meeting key
  in the link does not matter) through a WebRTC data channel, or a media track if data channels are cut, under the
  SFU's ~6.5 Mbps per track. The transport half is built and tested: `internal/bridge/carrier_webrtc.go` is a pion
  data-channel carrier that meets the `bridge.Carrier` method set (one unordered, no-retransmit channel, since the kcp
  layer above makes the stream reliable) and takes a `Signaler` for the handshake; `carrier_webrtc_test.go` connects two
  of them over an in-process stand-in and passes frames both ways. It is beta and wired nowhere — no relay enables it
  and no panel shows it, because it has no real `Signaler` yet. No third-party code was reused: it is written fresh on
  pion/webrtc. What still waits: a real `Signaler` that carries the offer and answer inside a Bale meeting (as
  kulikov0/whitelist-bypass-iran does), which needs a Bale account and can only be worked out and tested inside Iran; if
  any of that project's code is reused, check its licence and credit it in `NOTICE`. A Bale account is made with a phone
  number, and the service is domestic and under Iranian rules, so the account's owner is identifiable: a panel that ever
  exposes this must tell the admin to use a dedicated number, never a personal one, and to treat the account as
  burnable. To finish it: two Bale accounts (the admin's, dedicated numbers), the meeting sign-in and the `Signaler`
  over it, the pion client on both ends, and a test inside Iran in whitelist mode, with the user's go-ahead.
- **A relay through Google's services** was not built: it would work against Google's terms and limits. (Google turned
  off domain fronting in 2018, and the remaining way — repurposing a Google product as a traffic relay — breaks
  Google's terms and gets the account closed, so it is not shipped as a carrier.)
- **Rejected after research:** GRE, IPIP, 6to4 and plain WireGuard (cut after a few packets on many routes in 2026);
  Backhaul, Rathole and GOST (the reverse relay and the Bridge already cover them); XDRIVE (Google Drive was blocked in
  whitelist mode); Starlink.

## What only a test inside the country can show

The states were tested with simulated probe rounds, the new carriers over loopback, and the emergency configs from the
user's TLS and DNS tunnel on the relay to the loopback port of the server abroad. Whether the checks read a real
shutdown right, whether reverse DNS gets through the country's resolvers, whether HTTPS polling survives a real
blackout, and whether users reach the emergency configs during one can be seen only inside the country. Only Iran has
been measured so far; in the other countries the relay's checks use the profile's sites and nothing more is known yet.

Tests: `internal/relay/netstate_test.go` (the states, the hold, the admin's override, sleeping carriers, the emergency
configs asleep and awake), `internal/bridge/shutdown_carriers_test.go` (polling, reverse DNS, address lanes, budgets),
`internal/server/shutdown_test.go` (what the panel sends each end, the hop, the configs last in the subscription and in
the pack, refused settings), `internal/node/shutdown_test.go` (the relay keeps all of it across a restart),
`internal/engine/shutdown_test.go` (the target's inbounds for them), `internal/relay/sealed_test.go` and
`internal/server/sealed_relay_test.go` (the 🔒 configs: with a real Xray at both ends, a relay that keeps what it passes
on finds the site in the plain config and not in the 🔒 one) and `internal/bridge/carrier_webrtc_test.go` (the
WebRTC transport carrier over an in-process stand-in).

---

# آمادگی رله برای قطعی

رلهٔ داخل کشوری با سانسور (ایران، روسیه، چین…) در حالت **پل** ([BRIDGE.md](BRIDGE.md)) پیش از قطعی، وقتی اینترنت هنوز باز است، آماده می‌شود و روز قطعی
خودش تصمیم می‌گیرد، چون آن روز پنل خارج به آن نمی‌رسد:

- شبکهٔ خودش را می‌پاید و پنج وضعیت را از هم تشخیص می‌دهد؛
- حامل‌هایی که در روز عادی فقط جلب توجه می‌کنند، تا وقتی شبکه به‌قدر کافی بد نشده خواب‌اند؛
- لینک خارج می‌تواند میان چند آدرس سرور خارج پخش شود، هر کدام زیر سقف حجم، یا از رلهٔ دیگری که در لیست سفید است
  بگذرد؛
- همهٔ کاربران از قبل **کانفیگ‌های اضطراری** این رله را دارند که فقط در قطعی جواب می‌دهند.

همهٔ این‌ها در تنظیمات رله است (**سرورها › رله › تنظیمات رله › آمادگی برای قطعی**) و کارت رله وضعیت شبکه‌اش را زنده
نشان می‌دهد. آن‌چه رله می‌سنجد و نام کانفیگ‌هایش از کشور رله پیروی می‌کند ([RELAY.md](RELAY.md#کشور-رله)،
[COUNTRIES.md](COUNTRIES.md#پروفایل-کشورها))؛ سنجش‌هایی که این‌جا آمده از ایران است.

## رله شبکهٔ خودش را می‌پاید

رله هر دقیقه چهار سایت شناخته‌شدهٔ خارجی را امتحان می‌کند (اتصال TCP و بعد دست‌دهی TLS)، چهار سایت داخل کشورش را
(TCP؛ هر دو فهرست از پروفایل کشور می‌آید)، سه DNS عمومی خارجی را پینگ می‌کند، دو نام خارجی را می‌پرسد و می‌بیند پلش وصل است یا نه و با کدام حامل‌ها. از
همین دور، وضعیت شبکه را می‌خواند:

| وضعیت | آن‌چه رله دید |
| --- | --- |
| **عادی** | بیشتر سایت‌های خارجی دست‌دهی TLS را تمام می‌کنند. |
| **فیلترینگ سنگین** | بیشتر سایت‌های خارجی وصل می‌شوند، ولی دست‌دهی TLS آن‌ها قطع می‌شود. |
| **لیست سفید** | هیچ چیز خارجی به رله جواب نمی‌دهد، ولی سرور خارج هنوز به آن می‌رسد: پل با حاملی غیر از DNS وصل است. |
| **فقط پینگ** | TCP به خارج نیست، ولی پینگ خارج جواب می‌دهد. |
| **قطعی کامل** | هیچ چیز خارجی جواب نمی‌دهد و پل حداکثر حامل‌های DNS را دارد. |

اگر سایت‌های داخل کشور هم جواب ندهند، خط خود رله قطع است و چیزی را ثابت نمی‌کند، پس وضعیت همان می‌ماند که بود؛ و
خراب شدن یک سرور خارجی هیچ‌وقت قطعی حساب نمی‌شود، چون باید بیشتر چند سرور با هم از دست بروند. وضعیت تازه فقط بعد از
سه دقیقه ثبات حساب می‌شود و برگشت به سمت عادی شش دقیقه طول می‌کشد، پس یک دقیقهٔ بد چیزی را عوض نمی‌کند. کارت رله در
صفحهٔ سرورها وضعیت و زمان شروعش، آخرین سنجش، و تغییرهای اخیر با دلیلشان (تشخیص خودکار، به دست مدیر، رها شد) را نشان
می‌دهد.

مدیر می‌تواند از کارت یا تنظیمات پایش را خاموش کند (رله آن‌وقت همیشه «عادی» است و چیزی نمی‌سنجد) یا هر وضعیتی را
دستی نگه دارد. نگه داشتن **قطعی کامل** هر چیزی را که منتظر قطعی است بیدار می‌کند و راه آزمودن آن پیش از روز قطعی همین
است؛ انتخاب دوبارهٔ **خودکار** کار را به سنجش‌ها برمی‌گرداند.

## حامل‌هایی که منتظر شبکهٔ بدترند

هر حامل پل تنظیمی به نام **روشن در** دارد: همیشه (پیش‌فرض)، یا فقط از یک وضعیت به بعد، مثلاً *لیست سفید و بدتر*.
رله حامل خوابیده را وقتی شبکه به آن حد رسید روشن می‌کند و وقتی بهتر شد خاموشش می‌کند، پس حاملی که در روز عادی به چشم
می‌آید آن روز اصلاً نیست که پیدا شود. حامل DNS معکوس به‌طور پیش‌فرض از لیست سفید روشن می‌شود.

## دو حامل تازه

| حامل | چطور کار می‌کند | چرا |
| --- | --- | --- |
| **HTTPS (پولینگ)** | رله درخواست‌های سادهٔ HTTPS (بدون ارتقای WebSocket، به سبک meek و XHTTP) به سرور خارج می‌فرستد و سرور هر بار با آن‌چه منتظر است جواب می‌دهد. مستقیم به آدرس سرور با گواهی سنجاق‌شده، یا از راه یک نام CDN با SNI هم‌خوان. پورتش روی سرور خارج باز می‌شود (پیش‌فرض ۲۰۹۶). | در خاموشی میانهٔ ۲۰۲۵ فقط DNS، HTTP و HTTPS رد می‌شد (arXiv 2507.14183). لازم نیست چیزی از خارج وارد شود. |
| **DNS معکوس** | رله کلاینت DNS است: از DNSهای شبکهٔ خودش (یا آن‌هایی که تنظیم شده) دربارهٔ زونی می‌پرسد که سرور اصلی‌اش سرور خارج است و آن سرور روی پورت ۵۳ خودش جواب می‌دهد (همان کد dnstt مخزن). | DNS از راه DNSهای ایران آخرین چیزی بود که در بهمن ۱۴۰۴ کار می‌کرد (net4people #561). لینکی نازک، بی آن‌که چیزی از خارج وارد شود. |

DNS معکوس زون خودش را لازم دارد که رکورد NS آن به سرور خارج اشاره کند (نه به رله) و با زون حامل DNS فرق داشته باشد.

## چند آدرس خارجی، هر کدام با سقف حجم

در ایران، آدرس خارجی‌ای که Reality می‌برد بعد از حدود ۵۰ گیگ یا ۴ روز بسته شد، ولی رفتن به آدرس تازه هر ~۵۰ گیگ جواب داد
([IRAN-2026.md](IRAN-2026.md)). آدرس‌های دیگر سرور خارج را بنویسید (همه باید به همان سرور برسند) و سقف را تعیین کنید
(پیش‌فرض ۵۰ گیگ در ۴ روز، در پنجره‌ای غلتان). حامل UDP برای هر آدرس یک مسیر می‌گیرد و حامل پولینگ برای هر آدرس یک
کلاینت؛ زمان‌بند فقط تا وقتی سقف یک آدرس جا دارد از آن می‌فرستد و ترافیک را میان آدرس‌های جادار پخش می‌کند. اگر سقف
همهٔ آدرس‌ها پر شد، بهترینشان ادامه می‌دهد: لینکی که بایستد بدتر از آدرسی است که از سقفش گذشته.

## گذر از رلهٔ دیگر

اگر سرور خارج دیگر به آدرس این رله نمی‌رسد ولی رلهٔ دیگری در داخل همان کشور در لیست سفید است (دیتاسنتر مجاز یا
خط تجاری)، آن رله را به‌عنوان **گذرگاه** انتخاب کنید؛ پنل گذرگاهی در کشور دیگر را نمی‌پذیرد. گذرگاه برای این رله فقط پورت فوروارد می‌کند: حامل‌های UDP و TLS
مستقیم از خارج از راه گذرگاه به این رله می‌رسند و درخواست‌های پولینگ این رله از راه آن بیرون می‌روند. حامل‌ها و
کاربران خود گذرگاه دست نمی‌خورند و پنل پورتی را که گذرگاه از قبل استفاده می‌کند نمی‌پذیرد.

## کانفیگ‌های اضطراری

برای هر رله‌ای که دامنهٔ اضطراری دارد، هر کاربر کانفیگ‌هایی می‌گیرد که تا قطعی خواب‌اند:

- **HTTPS**: VLESS روی WebSocket داخل TLS، روی دامنهٔ خود رله در کشورش (‎`.ir`‎ در ایران، ‎`.ru`‎ در روسیه، ‎`.cn`‎ در
  چین…) با گواهی واقعی Let's Encrypt، پس نام و آدرس مثل هر سایت همان کشور با هم می‌خوانند. با Hiddify، v2rayNG،
  Streisand و اپ‌های مشابه باز می‌شود.
- **DNS** (اختیاری): تونل dnstt با زون ‎`t.<domain>`‎، پس راه کاربر تا رله هیچ‌وقت از کشور بیرون نمی‌رود. با SlipNet باز
  می‌شود.

هر کدام دو بار می‌آید و فرقشان یک چیز است: چه کسی می‌تواند محتوا را بخواند.

| کانفیگ | کجا باز می‌شود | رله می‌تواند بخواند | با چه برنامه‌ای |
|---|---|---|---|
| HTTPS 🔒 | سرور خارج: VLESS Encryption (ML-KEM-768 با X25519) داخل TLS | نه | v2rayNG، v2rayN، Happ، Hiddify از نسخه ۵٫۶٫۰ |
| DNS 🔒 | سرور خارج: رله پرس‌وجوهای زون ‎`s.t.<domain>`‎ را باز نکرده رد می‌کند | نه | SlipNet |
| HTTPS | رله | بله | هر برنامه‌ای که VLESS را باز می‌کند |
| DNS | رله | بله | SlipNet |

کلید کانفیگ‌های 🔒 هیچ‌وقت به رله فرستاده نمی‌شود و برنامه رله‌ای را که خودش را جای سرور خارج جا بزند نمی‌پذیرد. دو کانفیگ
دیگر همان‌های نسخه‌های قبل‌اند: لینک‌ها و بسته‌هایی که کاربران ذخیره کرده‌اند کار می‌کنند. HTTPS 🔒 نسخه فعلی Dunvex را روی سرور
خارج می‌خواهد و DNS 🔒 روی رله هم؛ تا آن وقت کاربران فقط دو تای دیگر را می‌گیرند. رکورد DNS تازه‌ای لازم نیست. DNS 🔒 از آن
یکی کندتر است، چون هر پرس‌وجو تا سرور خارج می‌رود. رله باز هم می‌بیند چه کسی، کی و چقدر به آن وصل می‌شود.

برای کانفیگ‌های بدون 🔒، رله خودش TLS (یا تونل DNS) را باز می‌کند و هر جریان را از راه پل به سرور خارج می‌دهد. آن‌جا
ورودی‌های محلی (loopback) به همه سرویس می‌دهند؛ کاربر مثل همیشه وارد می‌شود (با UUID، یا برای DNS با نام و رمزش). پیش از قطعی، رله برای
آن‌ها روی هیچ پورتی گوش نمی‌دهد، پس چیزی برای اسکن و بستن زودهنگام نیست. وقتی شبکه به حد تعیین‌شده برسد (پیش‌فرض
*لیست سفید و بدتر*) یا مدیر بیدارشان کند بیدار می‌شوند و وقتی شبکه بهتر شد دوباره می‌خوابند. کلیدهایشان (مسیرهای
WebSocket، کلید VLESS Encryption و کلیدهای dnstt) برای هر رله یک بار ساخته می‌شود و هیچ‌وقت عوض نمی‌شود، پس کانفیگی که ماه‌ها پیش ذخیره شده
وقتی اشتراک به‌روز نمی‌شود هم کار می‌کند.

در اشتراک آخر از همه می‌آیند، با نام «🆘 قطعی · ‹رله› · HTTPS» و «🆘 قطعی · ‹رله› · DNS» برای رله‌ای در ایران و
«🆘 SOS · ‹رله› · HTTPS» و «🆘 SOS · ‹رله› · DNS» در جاهای دیگر، اول 🔒 ها. وقتی پنل چند کشور را پوشش می‌دهد، هر کاربر فقط
کانفیگ‌های رله‌های کشور خودش را می‌گیرد. اشتراک ساده کانفیگ HTTPS را دارد؛ کانفیگ DNS پروفایل SlipNet است و مثل همهٔ پروفایل‌های ‎`slipnet://`‎ در صفحهٔ کاربر و بستهٔ اضطراری می‌آید.
بستهٔ اضطراری آن‌ها را در دستهٔ جدای خودشان، آخر از همه، نشان می‌دهد ([EMERGENCY.md](EMERGENCY.md)). فقط کاربرانی
که اشتراکشان فعال است و اجازهٔ استفاده از سرور خارج را دارند آن‌ها را می‌گیرند.

راه‌اندازی:

۱. دامنه‌ای روی دامنهٔ خود کشور بگیرید (‎`.ir`‎ در ایران) و DNS آن را **داخل همان کشور** میزبانی کنید (در ایران مثلاً
ابر آروان): DNS خارجی در قطعی جواب نمی‌دهد. در چین (به‌جز هنگ‌کنگ و ماکائو) سایت ثبت ICP می‌خواهد و این دامنه هم
([مستندات Cloudflare](https://developers.cloudflare.com/china-network/concepts/icp/))؛ تنظیمات رله این را می‌گوید.

۲. رکوردهایی را که تنظیمات نشان می‌دهد بسازید: ‎`A <domain>`‎ به آدرس رله، و با تونل DNS همچنین ‎`A ns.<domain>`‎ به آدرس
رله و ‎`NS t.<domain>`‎ به ‎`ns.<domain>`‎.

۳. پورت ۸۰ رله را باز نگه دارید: رله خودش گواهی را می‌گیرد (HTTP-01)، یک ماه پیش از پایانش تمدیدش می‌کند و بعد از هر
شکست ساعتی یک بار دوباره امتحان می‌کند. کارت رله تاریخ پایان گواهی یا دلیل شکست را نشان می‌دهد. در قطعی به Let's
Encrypt نمی‌شود رسید، پس گواهی دست‌کم حدود یک ماه از قطعی را پوشش می‌دهد.

۴. پورت HTTPS یک بار انتخاب می‌شود (۴۴۳ اگر رله آن‌جا چیزی فوروارد نمی‌کند، وگرنه ۸۴۴۳، ۲۰۵۳، ۲۰۸۳، ۲۰۸۷، ۲۰۹۶ یا
۹۴۴۳) و می‌ماند، چون کانفیگ‌های ذخیره‌شده آن را دارند.

۵. کانفیگ DNS مستقیم به پورت ۵۳ رله اشاره می‌کند (رله خودش برای ‎`t.<domain>`‎ جواب می‌دهد)؛ اگر کاربران فقط به یک
DNS داخل کشور می‌رسند، آن را با پورتش به‌جایش بگذارید.

۶. پیش از روز قطعی امتحان کنید: **همین حالا بیدار شوند** روی کارت، بدون توجه به وضعیت شبکه بیدارشان می‌کند؛ بعد
خاموشش کنید.

## ساعت رله

قطعی، NTP خارج را هم می‌بُرد، و رله‌ای که ساعتش بیش از دو دقیقه جابه‌جا شود پل و دست‌دادن‌های Dvx، Nox و Velox را از
دست می‌دهد (Shadowsocks 2022 از سی ثانیه به بالا می‌افتد). رله ساعتش را خودش نگه می‌دارد: از روی سایت‌های شناخته‌شدهٔ
HTTPS در خارج و، وقتی آن‌ها دیگر جواب ندهند، از روی سایت‌های خود کشورش (همان‌هایی که پایش شبکه‌اش به کار می‌برد). آخرین
فهرستی را که پنل فرستاده نگه می‌دارد، پس قطعی‌ای که آن را از پنل جدا کند چیزی را عوض نمی‌کند. کارتش در صفحهٔ سرورها
ساعتش و منبع زمانش را نشان می‌دهد و از دو ثانیه اختلاف هشدار می‌دهد. راهنما: [CLOCK.md](CLOCK.md)

## یادداشت طراحی: ساخته نشد

- **کانفیگ اضطراری پینگ.** کانفیگ تونل پینگ به رله بخشی از طرح بود. لازمه‌اش این است که رله سمت سرور تونل پینگ را
  اجرا کند و جریان‌هایش را به پل بدهد، که هنوز روی رله آزموده نشده است؛ دستهٔ پینگ بستهٔ اضطراری (کپی‌های ورودی‌های
  xICMP خود سرور) همان است که بود.
- **حامل بله‌میت برای حالت لیست سفید.** تماس‌های بله داخل لیست سفید می‌مانند و kulikov0/whitelist-bypass-iran داده را
  از راه یک تماس بله‌میت رد می‌کند ([IRAN-2026.md](IRAN-2026.md)). به‌عنوان حامل پل، رله و سرور خارج هر کدام وارد یک
  جلسه می‌شوند و فریم‌های پل را (که لایهٔ جلسه از قبل رمزگذاری کرده، پس کلید جلسه در لینک اهمیتی ندارد) از کانال
  دادهٔ WebRTC، یا اگر کانال داده بسته بود از یک ترک رسانه، زیر سقف ~۶٫۵ مگابیت بر ثانیهٔ هر ترک SFU رد می‌کنند. نیمهٔ ترابرد ساخته و آزموده شد: `internal/bridge/carrier_webrtc.go` یک حامل کانال‌دادهٔ pion است که
  مجموعهٔ متدهای `bridge.Carrier` را برآورده می‌کند (یک کانال بی‌ترتیب و بدون بازارسال، چون لایهٔ kcp بالادست جریان را
  قابل‌اتکا می‌کند) و برای دست‌دادن یک `Signaler` می‌گیرد؛ `carrier_webrtc_test.go` دو نمونه را از راه یک جایگزین
  درون‌فرایندی به هم وصل می‌کند و فریم را در هر دو جهت رد می‌کند. بتا است و به جایی وصل نیست — هیچ رله‌ای روشنش نمی‌کند و
  در هیچ پنلی دیده نمی‌شود، چون هنوز `Signaler` واقعی ندارد. از کد شخص دیگری استفاده نشد: تازه و روی pion/webrtc نوشته
  شده. آن‌چه می‌ماند: یک `Signaler` واقعی که offer و answer را داخل یک جلسهٔ بله رد کند (همان کاری که
  kulikov0/whitelist-bypass-iran می‌کند)، که حساب بله می‌خواهد و فقط داخل ایران درمی‌آید و آزموده می‌شود؛ اگر از کد آن
  پروژه استفاده شد، پروانه‌اش را بررسی و در `NOTICE` به آن اعتبار بدهید. حساب بله با شمارهٔ تلفن ساخته می‌شود و این
  سرویس داخلی و زیر قوانین ایران است، پس صاحب حساب شناسایی‌پذیر است: هر پنلی که روزی این را عرضه کند باید به مدیر بگوید
  شمارهٔ جدا بگذارد، نه شخصی، و حساب را سوختنی بداند. برای تمام کردنش: دو حساب بله (از مدیر، با شماره‌های جدا)، ورود به
  جلسه و `Signaler` روی آن، کلاینت pion در هر دو سر، و آزمایش داخل ایران در حالت لیست سفید، با اجازهٔ کاربر.
- **رله از راه سرویس‌های گوگل** ساخته نشد: با شرایط و محدودیت‌های گوگل در تضاد است. (گوگل در ۲۰۱۸ دامنه‌فرانتینگ را بست،
  و تنها راه مانده — تبدیل یک محصول گوگل به رلهٔ ترافیک — شرایط گوگل را زیر پا می‌گذارد و حساب را به بسته‌شدن می‌کشاند،
  پس به‌عنوان حامل عرضه نمی‌شود.)
- **کنار گذاشته‌شده پس از بررسی:** GRE، IPIP، 6to4 و WireGuard ساده (در ۲۰۲۶ روی بسیاری از مسیرها بعد از چند بسته
  قطع می‌شوند)؛ Backhaul، Rathole و GOST (رلهٔ معکوس و پل کارشان را می‌کنند)؛ XDRIVE (گوگل‌درایو در حالت لیست سفید بسته
  بود)؛ استارلینک.

## آن‌چه فقط آزمایش داخل کشور نشان می‌دهد

وضعیت‌ها با دورهای سنجش شبیه‌سازی‌شده آزموده شدند، حامل‌های تازه روی loopback، و کانفیگ‌های اضطراری از TLS و تونل DNS
کاربر روی رله تا پورت محلی سرور خارج. این‌که سنجش‌ها یک قطعی واقعی را درست می‌خوانند، DNS معکوس از DNSهای کشور رد
می‌شود، پولینگ HTTPS در یک خاموشی واقعی دوام می‌آورد و کاربران در آن روز به کانفیگ‌های اضطراری می‌رسند، فقط داخل
خود کشور دیده می‌شود. تا امروز فقط ایران سنجیده شده است؛ در کشورهای دیگر سنجش‌های رله سایت‌های پروفایل را به کار
می‌برند و بیش از این هنوز معلوم نیست.
