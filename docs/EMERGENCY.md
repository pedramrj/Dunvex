# Emergency pack for internet shutdowns

[فارسی در پایین ↓](#بستهٔ-اضطراری-برای-قطعی-اینترنت)

Before an internet shutdown, each user can save one HTML file from their subscription page, or have the Telegram bot
send it to them. The file needs nothing more from the network: with it alone, a device that was set up in time can use
whichever route is still open.

## What is in it

The pack opens on a cover in the user page's style: the brushed-metal plate with the Dunvex emblem, how many shutdown
lines the pack holds, a strip of the eight kinds of route with the count of each (lit when the pack has that kind; two
rows on a phone), and the subscription's name, the day the pack was made, the end date and the data left. Under it come a warning that the
file is the key to the subscription, and a table of contents for its six parts:

1. **Get ready now.** Four steps for while the internet is open (install the apps, import each line and try it once,
   turn off automatic updates and backups, keep a copy of the file on another device), and up to three more when the
   pack has lines through another network: install and try the app a local line goes through; connect each WARP and
   Psiphon line once in Hiddify, which registers its WARP device and keeps the Psiphon servers it finds, neither of
   which can happen in a shutdown; and update the subscription in Clash Meta, sing-box and v2rayNG (with its Xray
   address), which get the WARP and local-port routes only that way, each from the address made for that app. Then
   the three ways to import a line (link, QR code, and a file for `.conf` and `.ovpn` lines), and the apps for each
   kind of device (Android, iPhone and iPad, Windows and Mac), chosen for the lines in the pack from the subscription
   page's own list of apps (`internal/server/apps.go`), so the page and the pack never disagree. Of the apps that
   import a link, the free one that opens the most of the pack's kinds of line comes first on each device, never
   Hiddify while another opens any, then the ones that open the kinds still left, free before paid. Lines through
   another network open only in Hiddify, so when the pack has some, Hiddify follows the first app on every device (or
   comes first) and says so (4.0.5 or newer; WARP MASQUE 5 or newer). Each app says which of the pack's lines it opens
   (and from which version, where that matters), with its download links from the same list; each line names the
   listed apps that open it. Apps of their own, also from that list: TrustTunnel for TrustTunnel lines; SlipNet for
   the dnstt, Slipstream and VayDNS tunnels, from its GitHub or its Telegram channel; DNSTT.XYZ for open tunnels;
   AmneziaWG for `.conf` files; OpenVPN Connect for `.ovpn` files. For a local line, the app it goes through comes
   right before Psiphon (Oblivion Desktop on computers, Geph on Android and computers), or Orbot on Android, Tor
   Browser or Psiphon for Windows gets a note for it. Every device also gets Psiphon, and Orbot (phones) or Tor Browser
   (computers). The pack holds no subscription address, so the address the page makes for each app is not in it: its
   lines are imported one by one.
2. **During a shutdown.** First a box, *In ‹the user's country›*, with up to four tips from that country's profile
   ([COUNTRIES.md](COUNTRIES.md)): that it has cut the internet off entirely before (save the file and install the
   apps now), that it has narrowed the internet to a whitelist of domestic sites (the relay lines and emergency configs
   have the best chance then), that mobile data goes first (try home or office Wi-Fi), that lines through Cloudflare
   are often blocked or slowed there (try the relay lines first), or that UDP and QUIC are sometimes blocked (move on
   from Hysteria and TUIC); a country with none of these gets no box. Then the order to try, as a ladder of the eight
   groups: when each one helps, how fast it is (from
   "fastest" to "slowest"), and how many lines the pack has for it, or "not in your pack". What to expect on the DNS
   and ping tunnels: messages and text work; video, video calls and downloads do not, so turn off automatic photo and
   video downloads in messengers. And six rules: try the groups of part 3 in order, each line at most 3 times, one
   minute apart, and when the first line of a group fails 3 times, go on to the next group (its lines usually stop
   together); if no site abroad opens at all, go straight to the DNS tunnels (and to the emergency configs, when the pack has them); one device and one app at a time, and
   never the app's "test all" or "real delay", which connect to every line at once; do not update the subscription in
   the apps; keep the device's clock right, with date and time set to automatic and the date, time and time zone
   checked, since most lines fail with a wrong clock and some a minute off (when the clock cannot set itself in a
   shutdown, set it by hand from a clock you trust; [CLOCK.md](CLOCK.md) gives the limits); when the internet is back,
   get a new pack and delete the old one.
3. **The lines, in the order to try them.** One group per kind of route, the best lines for the user's network first:

   | Group | What | At most |
   | --- | --- | --- |
   | Everyday lines | the two that did best on the user's network this week (the user page's ranking), marked "may not work in a shutdown" | 2 |
   | Through a relay | copies through relays | 4 |
   | Through the CDN | copies at CDN names and clean addresses (not the server's other names) | 4 |
   | Through Cloudflare's tunnel | copies through the server's named Cloudflare tunnel (up to 2), then its Worker (1): plain links, which name their apps like any line | 3 |
   | Through another network | one line per network, its best protocol for the user among those Hiddify opens (never Reality on Xray): WARP, WARP MASQUE, Psiphon, a local app's port, the service's own proxy; marked "Hiddify only" | 5 |
   | DNS tunnels | XDNS, dnstt, Slipstream, VayDNS | 6 |
   | Ping tunnel | xICMP | 2 |
   | Emergency configs | a relay's own shutdown-only configs, HTTPS on its domain in its country (`.ir` in Iran) and a DNS tunnel under it, named «🆘 قطعی · …» for a relay in Iran and «🆘 SOS · …» elsewhere; only the relays in the user's country; they answer only once the relay wakes them; the ones the relay cannot read come first, marked 🔒 | 8 |

   Each line opens from its name and has its app, its link in a text box (selectable without JavaScript), a copy
   button, a QR code when the link fits in one, the details an app without links needs typed in (for an open DNS
   tunnel, SSH, OpenVPN or MASQUE), and, for a `.conf` or `.ovpn` line, a button that saves the file, which is inside
   the pack. A MASQUE line also says to take v2rayNG's newest pre-release while its newest release on GitHub is older
   than 2.4, and that v2rayN 8.0 takes it typed in. A line through another network also says which Hiddify it needs and, for a local port, the app to turn on first and
   how to set it up (see [Entry networks in the pack](#entry-networks-in-the-pack)). Before the panel knows the user's
   network, the everyday lines are two of their usual ones. When the service has no
   shutdown route at all, the pack says so plainly and points to Psiphon and Tor.
4. **Psiphon and Tor, apart from the subscription.** Psiphon by email (an empty message to `get@psiphon3.com`, for
   Android and Windows; the reply comes from `noreply@psiphon3.com`) or from the App Store, with a word that Psiphon
   Conduit is Psiphon's own and not a route of the service. Tor Browser; GetTor when the Tor site is blocked
   (`@GetTor_Bot` on Telegram, `gettor@torproject.org`) and the copy of the site at `tor.eff.org`; Orbot for phones
   and Onion Browser on iPhone; and bridges: Snowflake is built into Tor Browser, and WebTunnel and obfs4 bridges come
   from `@GetBridgesBot`, `bridges.torproject.org`, or `bridges@torproject.org` from Gmail or Riseup.
5. **Common questions.** Why a DNS tunnel is so slow, what to do when no line connects, whether the file updates
   itself, whether to give it to family or a friend (no: it is the user's own key, and Psiphon and Tor are free for
   everyone), whether it is safe to keep on a phone, and which lines an iPhone can use (part 1 lists its apps and each
   line names them; a local-port line does not work there). When the pack has them, also why some lines say "Hiddify
   only", and why there is no quick-tunnel or Tor line.
6. **Privacy and removal.** What the file holds, that nothing in it reaches the internet on its own, and how to remove
   it; and the support link, when the panel has one set.

## Entry networks in the pack

When the panel's entry networks are on (Entry networks page), the pack carries their copies in two groups of their own,
after the CDN:

| Entry copy | Opens in | In a shutdown |
| --- | --- | --- |
| Cloudflare Tunnel, named | the apps of its kind, which the line names | while Cloudflare can be reached from the user's country; works even if the server's address is blocked; not in a complete cut |
| Cloudflare Worker, own name | the apps of its kind (WebSocket lines) | same as the tunnel |
| Cloudflare Worker, workers.dev | the apps of its kind (WebSocket lines) | often filtered in Iran even before a shutdown (the group says so to users in Iran) |
| Quick tunnel (trycloudflare.com) | the apps of its kind | not in the pack: the address changes when the server restarts |
| WARP, WARP MASQUE | pack: Hiddify 4.0.5+ (MASQUE 5+); Clash Meta, sing-box, v2rayNG (its Xray address) only by subscription | only while Cloudflare's WARP addresses stay open; connect once beforehand |
| Psiphon | Hiddify 4.0.5+ | Psiphon has its own ways around blocking; try after the Cloudflare lines |
| Local port (Oblivion 8086, Tor Browser 9150, Orbot 9050, Geph 9909, Psiphon for Windows) | Hiddify 4.0.5+ with that app on; not on iPhone | as good as that app (Orbot or Tor Browser with a bridge, Geph, Psiphon) |
| Custom link | Hiddify 4.0.5+ | while that proxy can be reached |
| Tor (Hiddify's own) | Hiddify | not in the pack: no bridges |

When the international internet is cut completely, none of these works: only the DNS and ping tunnels may.

A local-port line names the app to turn on first and how to set it up, chosen by the port: Oblivion Desktop
(Configuration = None, Proxy Port 8086; its default, Tun, does not work), Tor Browser (open and connected, with a
Snowflake or WebTunnel bridge if Tor is blocked), Orbot (Power User Mode, which starts it without its own VPN, with a
Snowflake or Meek bridge if Tor is blocked), Geph (without its VPN mode), Psiphon for Windows when the entry's name
says Psiphon (Settings › Local Proxy Ports › SOCKS), or any other app by its name and port. That app is listed on the
devices it runs on, with a note for its line; none on iPhone, where no app opens a port for another.

Admin side: the local entry takes one port. Use 8086 for Oblivion Desktop (Configuration = None), 9150 for Tor Browser,
9050 for Orbot (Power User Mode) or 9909 for Geph. For Psiphon for Windows, pick a port, give the entry a name with
"Psiphon" in it, and tell users to type the port in Local Proxy Ports › SOCKS.

The Hiddify-only lines are built on the user's straight lines that Hiddify opens. Reality on Xray is not one (no
sing-box app reaches it), so a server with only that line gets no Hiddify-only lines in the pack: add VLESS · Reality ·
Vision (universal) for them.

## The relays' emergency configs

A relay inside a censoring country can hold emergency configs ([SHUTDOWN-RELAYS.md](SHUTDOWN-RELAYS.md)), and the pack
gives them a group of their own, last, as the subscription does. The group says what they are and when they come
alive: made only for a shutdown, off and silent until the relay detects one (or the admin wakes them), on the relay's
own domain in the user's country (`.ir` in Iran) so the way to it never leaves the country, and with keys that never
change, so the copy in the pack still works on the day. The texts name the user's country and its domain; when the
panel serves several countries, the group holds only the relays in the user's own country. Each of
its lines names the apps that open it, as every line does: the HTTPS one the VPN apps the pack lists for it, the DNS
one SlipNet. If they do not answer, they are not on yet, and the group says to try the other groups and come back.

A line others can read says so in its own card: one without encryption (SOCKS, HTTP, when the owner gives them out) and one
whose app does not check the server (Slipstream). Among the DNS tunnels those whose app checks it come first.

Where the servers know them, each emergency config has a second one marked 🔒, and these come first: they stay encrypted up to the server
abroad. The group says so, and every line without 🔒 says that the server inside the country can read what passes on it.
The ones users have in an older pack are the readable ones and keep working; the 🔒 ones need a fresh download of the
pack.

When the pack has them, the rule for a cut-off internet sends the user straight to them and to the DNS tunnels.

## The user's country

The pack is written for the user's country, worked out as for the subscription
([COUNTRIES.md](COUNTRIES.md#a-users-country-a-relays-country)): the tips box in part 2, the country's name and domain
in the texts about the relays and their emergency configs, the workers.dev warning only for Iran, and, when the panel
serves several countries, only the emergency configs of the relays in that country. A pack sent by the bot has no
request to look at, so it goes by the country set on the user or on a tag, else the one the subscription was last
fetched from, else the default. A panel that serves Iran alone makes the pack it made before, with the Iran tips
added.

## Offline and private by design

- **One file, nothing to load.** Its fonts and the cover's metal are inside it as data, taken from the panel's own
  build: Vazirmatn and Estedad for the Persian, Arabic and Urdu packs, Geist for the English, Russian, Turkish and
  Turkmen ones, the emblem and the brushed plate; the Chinese and Burmese packs use the device's own fonts.
  Nothing comes from elsewhere: QR codes are inline SVG, and `.conf` and `.ovpn` files are `data:` links inside the
  file. A pack of six lines is about 385 KB in Persian and 335 KB in English (about 185 and 150 KB compressed), most of
  it the fonts; the Chinese and Burmese packs carry none and are much smaller. A panel without its built web
  interface (as in tests) makes the same pack with system fonts and a plain plate.
- **Nothing loads from the network.** A Content-Security-Policy inside the file (`default-src 'none'`) blocks every
  fetch and lets only the file's own style and script run, by their SHA-256 hashes; fonts and pictures may come only
  from `data:` inside the file (`font-src data:; img-src data:`). Links (app downloads, Psiphon, Tor) open only when
  tapped.
- **Works without JavaScript.** Some viewers run no script (the iOS Files preview, for one): links are selectable text
  and each line is a `<details>` block. The only script is the copy buttons, which stay hidden when no script runs,
  and opening every line before printing.
- **Made to read and to print.** On screen it is dark like the user page, from 320 px phones to wide screens, every
  text has a contrast of 4.5:1 or more, and its motion stays off for users who ask for less. On paper it prints black
  on white, with every line and answer open, each line's full link beside its QR code, and no buttons.
- **Nothing kept by a browser.** Sent as `Content-Disposition: attachment` with `Cache-Control: no-store`, and the
  download sets no cookie (`?lang=` picks the language of that file only). On the user's device the pack leaves the
  file itself and its line in the browser's downloads, or its message in the bot chat, and the pack says to delete
  those to remove it. It holds the same lines the user's subscription gives them, and nothing else of the panel.
- **Static on purpose.** The pack carries no subscription address, so no app updates itself over the emergency route,
  and nothing in it probes the lines.
- **No pack for a cut user.** A user whose data or time has run out, or who is disabled, gets none: the link answers
  403, the page shows no button, and neither does the bot (an old button answers that there is no pack).

## Languages

The pack is in nine languages: Persian, English, Chinese, Russian, Arabic, Turkish, Urdu, Burmese and Turkmen. Each
one is whole: every language has every sentence of the pack, and the build fails when one is missing, even in a
language whose panel and pages are still partly in English. Each pack is set in its language's direction (right to
left for Persian, Arabic and Urdu), and writes numbers in its digits and dates in its calendar (the Persian calendar
in Persian), in the user's time zone. The translations beyond Persian and English still need a native speaker's
review; see [Languages](LANGUAGES.md).

## Where users get it

- **User page:** a card, "Emergency pack for an internet shutdown", with a download button, in the page's language
  (`/sub/<token>/emergency?lang=fa`, `?lang=en`, `?lang=zh`… any of the nine).
- **Telegram bot:** a "🆘 Emergency pack" button on a linked user's card sends the file in the language the user
  picked on their page, else in the bot's (Settings › Telegram bot › Bot language), at most once a minute per chat.
- **Settings › Subscription › Emergency pack for internet shutdowns** turns it off for everyone (`sub_emergency`). It
  is on by default.

## DNS routes: keeping the load low

The research behind this pack warns that on DNS routes, mass connections and automatic downloads can take the route
from other users. So the pack keeps what each user asks of them small: static profiles only (no updates over the
route), no automatic probing, each line at most 3 tries one minute apart, one device and one app at a time, no "test
all", a plain word on the quality (messages and text, not video or downloads), and a reminder to turn off automatic
downloads, updates and backups. These are instructions to the user and enforce nothing: the links are the same as on
the user page.

## Limits

- The pack is a snapshot, and lines change: it tells users to get a new one when the internet is back.
- Some DNS and ping tunnels have no iPhone app: SlipNet's are Android only, and no listed iPhone app is known to open
  the ping tunnel. When the pack carries one that no iPhone app in it opens, it says so, asks iPhone users to try it
  in their app now, and points to Psiphon and Orbot.
- The ping tunnel (xICMP) is not yet fully tested on phones, and the pack says so.
- The emergency configs answer only once a relay wakes them; until then they look dead, and the pack says so.
- Psiphon and Tor may not work in a full shutdown either, and the pack says so.
- The lines through another network open only in Hiddify 4.0.5 or newer (WARP MASQUE: 5). Clash Meta, sing-box and
  v2rayNG get the same routes only through the subscription, which cannot refresh in a shutdown, so the pack asks
  users to update it beforehand.
- A local-port line does not work on iPhone. Whether Hiddify for iOS runs the Psiphon and WARP chains is not yet
  checked on an iPhone: the pack only asks iPhone users to try them now.
- A user who has never picked a language on their page gets the bot's pack in the bot's language.

Tests: `internal/server/emergency_test.go` (nothing to load and every `url(` a `data:` one, the policy's hashes and
sources, one style and one script, each language's fonts and the metal taken from the panel's build, every text in Persian
and English, the order of the groups, English and Persian, cut users, the setting; the apps chosen for each device and
the ones each line names, with Hiddify on every device for the lines through another network and a local line's app
right before Psiphon; with entry networks on, the tunnel's two lines and then the Worker's, each naming its apps, one
line per other network on a protocol Hiddify opens, with what each needs, no quick-tunnel or Tor
line, the CDN's own lines kept, and nothing of them when they are off), `internal/server/shutdown_test.go` (the
relays' emergency configs, a group of their own, last, each line naming its apps), `internal/server/sealed_relay_test.go`
(the 🔒 ones first, the readable ones marked, in every language), `internal/server/texts_lang_test.go`
(every sentence of the pack in all nine languages, with the same values and markup, in each language's own script),
`internal/server/regions_test.go` (the tips of Russia, Iran and China, no placeholder left, and each user getting only
the emergency configs of the relays in their country) and `internal/bot/pack_test.go`. The
pack was also opened in Chromium with the network off, on phone and computer screens: one request (the file itself), no
policy errors, its fonts, style and script ran, nothing spilled sideways from 320 px up, the copy buttons worked, it
worked without JavaScript, and it printed cleanly on A4.

---

# بستهٔ اضطراری برای قطعی اینترنت

پیش از قطعی اینترنت، هر کاربر می‌تواند یک فایل HTML را از صفحهٔ اشتراکش ذخیره کند یا از ربات تلگرام بگیرد. این فایل
دیگر چیزی از شبکه نمی‌خواهد: با همین یک فایل، دستگاهی که به‌موقع آماده شده می‌تواند از هر مسیری که هنوز باز است
استفاده کند.

## در بسته چه هست

بسته با جلدی به سبک صفحهٔ کاربر باز می‌شود: پلاک فلز براشیده با نشان Dunvex، تعداد خط‌های مخصوص قطعی در بسته، نواری از
هشت نوع مسیر با تعداد خط هر کدام (روشن، اگر بسته از آن نوع خط دارد؛ روی گوشی در دو ردیف)، و نام اشتراک، روز ساخت بسته، تاریخ پایان و حجم
باقی‌مانده. زیرش هشدار می‌دهد که این فایل کلید اشتراک است، و بعد فهرست شش بخش آن می‌آید:

۱. **همین حالا آماده شوید.** چهار کار برای وقتی که اینترنت باز است (نصب برنامه‌ها، وارد کردن هر خط و یک بار امتحانش،
خاموش کردن به‌روزرسانی و پشتیبان‌گیری خودکار، نگه داشتن نسخه‌ای از فایل روی دستگاه دیگر)، و تا سه کار دیگر وقتی بسته
خطی از راه شبکهٔ دیگر دارد: نصب و یک بار امتحان برنامه‌ای که خط پورت محلی از آن رد می‌شود؛ یک بار وصل کردن هر خط WARP
و Psiphon در Hiddify، که دستگاه WARP را ثبت می‌کند و سرورهایی را که Psiphon پیدا می‌کند نگه می‌دارد، و هیچ‌کدام در قطعی
ممکن نیست؛ و به‌روز کردن اشتراک در Clash Meta، sing-box و v2rayNG (با نشانی Xray خودش)، که مسیرهای WARP و پورت محلی را
فقط از همین راه می‌گیرند، هر کدام با نشانی‌ای که برای همان برنامه ساخته شده. بعد سه راه وارد کردن خط (لینک، کد QR، و
فایل برای خط‌های `.conf` و `.ovpn`)، و برنامه‌های هر نوع دستگاه (اندروید، آیفون و آیپد، ویندوز و مک) که بر اساس خط‌های
همین بسته از فهرست برنامه‌های خودِ صفحهٔ اشتراک (`internal/server/apps.go`) انتخاب می‌شوند، تا صفحه و بسته هیچ‌وقت با هم
فرق نکنند. از برنامه‌هایی که لینک را وارد می‌کنند، روی هر دستگاه اول برنامهٔ رایگانی می‌آید که بیشترِ انواع خط‌های بسته را
باز می‌کند، و تا برنامهٔ دیگری چیزی باز کند هیچ‌وقت Hiddify اول نیست؛ بعد برنامه‌هایی که انواعِ باقی‌مانده را باز می‌کنند،
اول رایگان‌ها. خط‌های شبکهٔ دیگر فقط در Hiddify باز می‌شوند، پس وقتی بسته از آن‌ها دارد، Hiddify روی همهٔ دستگاه‌ها بعد از
برنامهٔ اول می‌آید (یا خودش اول است) و همین را می‌گوید (نسخهٔ ۴٫۰٫۵ به بعد؛ WARP MASQUE از نسخهٔ ۵). هر برنامه می‌گوید
کدام خط‌های بسته را باز می‌کند (و هرجا مهم باشد، از کدام نسخه)، با پیوندهای دانلودش از همان فهرست؛ و هر خط برنامه‌هایی از
این فهرست را که بازش می‌کنند نام می‌برد. برنامه‌های مخصوص، آن‌ها هم از همان فهرست: TrustTunnel برای خط‌های TrustTunnel؛
SlipNet برای تونل‌های dnstt، Slipstream و VayDNS، از گیت‌هاب یا کانال تلگرام خودش؛ DNSTT.XYZ برای تونل‌های باز؛ AmneziaWG
برای فایل‌های `.conf`؛ OpenVPN Connect برای فایل‌های `.ovpn`. برای خط پورت محلی، برنامه‌ای که خط از آن رد می‌شود درست
پیش از Psiphon می‌آید (Oblivion Desktop روی رایانه، Geph روی اندروید و رایانه)، یا کنار Orbot اندروید، Tor Browser یا
Psiphon ویندوز یادداشتی برایش می‌آید. روی همهٔ دستگاه‌ها Psiphon هم هست، و Orbot (گوشی) یا Tor Browser (رایانه). در بسته
نشانی اشتراک نیست، پس نشانی‌ای که صفحه برای هر برنامه می‌سازد هم در آن نیست: خط‌هایش یکی‌یکی وارد می‌شوند.

۲. **هنگام قطعی.** اول کادری با عنوان *در ‹کشور کاربر›* و حداکثر چهار نکته از پروفایل همان کشور
   ([COUNTRIES.md](COUNTRIES.md#پروفایل-کشورها)): این‌که آن کشور پیش‌تر اینترنت را کامل قطع کرده (فایل را همین حالا
   ذخیره و برنامه‌ها را نصب کنید)، اینترنت را به فهرست سفیدی از سایت‌های داخلی محدود کرده (آن روزها خط‌های رله و
   کانفیگ‌های اضطراری بیشترین شانس را دارند)، اینترنت همراه زودتر قطع می‌شود (با وای‌فای خانه یا محل کار امتحان کنید)،
   خط‌های کلادفلر آن‌جا زیاد بسته یا کند می‌شوند (اول خط‌های رله)، یا UDP و QUIC گاهی بسته می‌شود (از Hysteria و TUIC
   بگذرید)؛ کشوری که هیچ‌کدام را ندارد کادری نمی‌گیرد. بعد ترتیب امتحان، به شکل نردبانی از هشت دسته: هر دسته کی به کار می‌آید، چقدر سریع است (از «سریع‌ترین»
تا «کندترین») و بسته چند خط از آن دارد، یا «در بستهٔ شما نیست». انتظار درست از تونل‌های DNS و پینگ: پیام و متن کار
می‌کند؛ ویدیو، تماس تصویری و دانلود نه، پس دانلود خودکار عکس و ویدیو را در پیام‌رسان‌ها خاموش کنید. و شش قاعده:
دسته‌های بخش ۳ را به ترتیب امتحان کنید، هر خط حداکثر ۳ بار با یک دقیقه فاصله، و وقتی اولین خط یک دسته ۳ بار وصل نشد
سراغ دستهٔ بعدی بروید (خط‌های یک دسته معمولاً با هم از کار می‌افتند)؛ اگر هیچ سایت خارجی باز نمی‌شود، مستقیم سراغ
تونل‌های DNS (و کانفیگ‌های اضطراری، اگر بسته آن‌ها را دارد) بروید؛ هر بار فقط یک دستگاه و یک برنامه، و هرگز «تست همه» یا «Real delay» برنامه، که هم‌زمان به همهٔ
خط‌ها وصل می‌شود؛ اشتراک را در برنامه‌ها به‌روز نکنید؛ ساعت دستگاه را درست نگه دارید، یعنی تاریخ و زمان روی خودکار و
تاریخ، ساعت و منطقهٔ زمانی درست، چون بیشتر خط‌ها با ساعت نادرست وصل نمی‌شوند و بعضی حتی با یک دقیقه اختلاف (اگر ساعت در قطعی
خودش تنظیم نمی‌شود، دستی و از روی ساعتی که به آن اطمینان دارید تنظیمش کنید؛ محدودیت‌ها در
[CLOCK.md](CLOCK.md#ساعت-سرورها) آمده است)؛ وقتی اینترنت برگشت، بستهٔ تازه بگیرید و قبلی را پاک کنید.

۳. **خط‌ها، به ترتیب امتحان.** هر نوع مسیر در دستهٔ خودش، بهترین خط‌ها برای شبکهٔ کاربر اول:

| دسته | چه چیزی | حداکثر |
| --- | --- | --- |
| خط‌های روزمره | دو خطی که این هفته روی شبکهٔ کاربر بهتر کار کرده‌اند (همان رتبه‌بندی صفحهٔ کاربر)، با برچسب «شاید در قطعی کار نکند» | ۲ |
| از راه رله | کپی‌های رله | ۴ |
| از راه CDN | کپی‌ها روی نام‌های CDN و آی‌پی‌های تمیز (نه نام‌های دیگر خود سرور) | ۴ |
| از راه تونل کلادفلر | کپی‌ها از راه تونل نام‌دار کلادفلر سرور (تا ۲) و بعد Worker آن (۱): لینک‌های معمولی که مثل هر خط برنامه‌هایشان را نام می‌برند | ۳ |
| از راه شبکهٔ دیگر | یک خط برای هر شبکه، با بهترین پروتکلش برای کاربر از میان آن‌هایی که Hiddify باز می‌کند (هرگز Reality روی Xray): WARP، WARP MASQUE، Psiphon، پورت یک برنامهٔ محلی، پروکسی خود سرویس؛ با برچسب «فقط Hiddify» | ۵ |
| تونل‌های DNS | XDNS، dnstt، Slipstream و VayDNS | ۶ |
| تونل پینگ | xICMP | ۲ |
| کانفیگ‌های اضطراری | کانفیگ‌های مخصوص قطعی هر رله: HTTPS روی دامنهٔ خودش در کشورش (‎`.ir`‎ در ایران) و تونل DNS زیر آن، با نام «🆘 قطعی · …» برای رله‌ای در ایران و «🆘 SOS · …» در جاهای دیگر؛ فقط رله‌های کشور کاربر؛ فقط وقتی رله بیدارشان کند جواب می‌دهند؛ آن‌هایی که رله نمی‌تواند بخواند اول می‌آیند، با نشان 🔒 | ۸ |

هر خط با نامش باز می‌شود و این‌ها را دارد: برنامه‌اش، لینکش در یک کادر متنی (بدون جاوااسکریپت هم قابل انتخاب)، دکمهٔ
کپی، کد QR اگر لینک در یک کد جا شود، مشخصاتی که برنامهٔ بدون لینک باید دستی بگیرد (برای تونل DNS باز، SSH،
OpenVPN یا MASQUE)، و برای خط‌های `.conf` و `.ovpn` دکمه‌ای که خود فایل را ذخیره می‌کند؛ فایل داخل بسته است. خط
MASQUE این را هم می‌گوید که تا وقتی جدیدترین نسخهٔ v2rayNG در گیت‌هاب قدیمی‌تر از ۲٫۴ است، جدیدترین پیش‌انتشارش را
بگیرید، و در v2rayN نسخهٔ ۸٫۰ مشخصاتش دستی وارد می‌شود. خط شبکهٔ
دیگر این را هم می‌گوید که کدام Hiddify لازم است و، برای پورت محلی، کدام برنامه را باید اول روشن کرد و چطور (بخش
«شبکه‌های ورودی در بسته» را ببینید). تا وقتی پنل شبکهٔ کاربر را نمی‌شناسد، خط‌های روزمره دو تا از خط‌های همیشگی او هستند. اگر سرویس هیچ مسیر مخصوص قطعی نداشته باشد، بسته
صریح همین را می‌گوید و به Psiphon و Tor ارجاع می‌دهد.

۴. **Psiphon و Tor، جدا از اشتراک.** Psiphon با ایمیل (یک پیام خالی به `get@psiphon3.com` برای اندروید و ویندوز؛ پاسخ
از `noreply@psiphon3.com` می‌آید) یا از App Store، با این توضیح که Psiphon Conduit مال خود Psiphon است و از مسیرهای
سرویس نیست. Tor Browser؛ GetTor وقتی سایت Tor بسته است (`@GetTor_Bot` در تلگرام و `gettor@torproject.org`) و نسخهٔ
دیگر سایت روی `tor.eff.org`؛ Orbot برای گوشی و Onion Browser روی آیفون؛ و پل‌ها: Snowflake داخل Tor Browser هست و پل
WebTunnel یا obfs4 را از `@GetBridgesBot`، `bridges.torproject.org` یا با ایمیل از Gmail یا Riseup به
`bridges@torproject.org` می‌گیرند.

۵. **پرسش‌های رایج.** چرا تونل DNS این‌قدر کند است، وقتی هیچ خطی وصل نمی‌شود چه کنند، آیا فایل خودش به‌روز می‌شود،
آیا می‌شود آن را به خانواده یا دوست داد (نه: کلید اشتراک خود کاربر است، و Psiphon و Tor برای همه رایگان‌اند)، آیا نگه
داشتنش روی گوشی امن است، و آیفون با کدام خط‌ها کار می‌کند (برنامه‌هایش در بخش ۱ آمده و هر خط نامشان را می‌برد؛ خط پورت
محلی آنجا کار نمی‌کند). اگر بسته چنین خط‌هایی داشته باشد، این‌که چرا کنار بعضی خط‌ها نوشته «فقط Hiddify» و چرا خطی از تونل سریع یا Tor در بسته نیست.

۶. **حریم خصوصی و پاک کردن.** در فایل چه هست، این‌که هیچ‌چیز در آن خودبه‌خود به اینترنت وصل نمی‌شود، و چطور پاکش
کنند؛ و پیوند پشتیبانی، اگر در پنل تنظیم شده باشد.

## شبکه‌های ورودی در بسته

وقتی شبکه‌های ورودی پنل روشن‌اند (صفحهٔ شبکه‌های ورودی)، بسته کپی‌های آن‌ها را در دو دستهٔ جدا، بعد از CDN، می‌آورد:

| کپی ورودی | در کدام برنامه باز می‌شود | در قطعی |
| --- | --- | --- |
| تونل کلادفلر، با نام | برنامه‌های نوع خودش، که خط نامشان را می‌برد | تا وقتی کلادفلر از کشور کاربر در دسترس است؛ حتی اگر نشانی سرور بسته شود کار می‌کند؛ در قطع کامل نه |
| Worker کلادفلر، با نام خودتان | برنامه‌های نوع خودش (خط‌های WebSocket) | مثل تونل |
| Worker کلادفلر، روی workers.dev | برنامه‌های نوع خودش (خط‌های WebSocket) | در ایران اغلب حتی پیش از قطعی فیلتر است (دسته این را به کاربران ایران می‌گوید) |
| تونل سریع (trycloudflare.com) | برنامه‌های نوع خودش | در بسته نیست: نشانی‌اش هر بار که سرور دوباره روشن شود عوض می‌شود |
| WARP و WARP MASQUE | در بسته: Hiddify نسخهٔ ۴٫۰٫۵ به بعد (MASQUE: ۵ به بعد)؛ Clash Meta، sing-box و v2rayNG (با نشانی Xray خودش) فقط از راه اشتراک | فقط تا وقتی نشانی‌های WARP کلادفلر باز باشند؛ از قبل یک بار وصل شوید |
| Psiphon | Hiddify نسخهٔ ۴٫۰٫۵ به بعد | Psiphon راه‌های خودش را برای دور زدن فیلتر دارد؛ بعد از خط‌های کلادفلر امتحان کنید |
| پورت محلی (Oblivion ۸۰۸۶، Tor Browser ۹۱۵۰، Orbot ۹۰۵۰، Geph ۹۹۰۹، Psiphon ویندوز) | Hiddify نسخهٔ ۴٫۰٫۵ به بعد، وقتی آن برنامه روشن است؛ نه روی آیفون | به خوبیِ همان برنامه (Orbot یا Tor Browser با پل، Geph، Psiphon) |
| لینک دلخواه | Hiddify نسخهٔ ۴٫۰٫۵ به بعد | تا وقتی آن پروکسی در دسترس است |
| Tor (خود Hiddify) | Hiddify | در بسته نیست: پل ندارد |

وقتی اینترنت بین‌المللی کاملاً قطع است، هیچ‌کدام از این‌ها کار نمی‌کند: شاید فقط تونل‌های DNS و پینگ کار کنند.

خط پورت محلی برنامه‌ای را که باید اول روشن شود و تنظیمش را می‌گوید، که بر اساس پورت انتخاب می‌شود: Oblivion Desktop
(«پیکربندی» روی None و «پورت پروکسی» ۸۰۸۶؛ پیش‌فرضش، Tun، کار نمی‌کند)، Tor Browser (باز و وصل، و اگر Tor بسته است
با پل Snowflake یا WebTunnel)، Orbot (با Power User Mode که آن را بدون VPN خودش روشن می‌کند، و اگر Tor بسته است با پل
Snowflake یا Meek)، Geph (بدون حالت VPN)، Psiphon ویندوز وقتی نام ورودی Psiphon را دارد (تنظیمات › «پراکسی پورت محلی» ›
SOCKS)، یا هر برنامهٔ دیگر با نام و پورتش. همان برنامه در فهرست دستگاه‌هایی که رویشان کار می‌کند، با یادداشتی برای
خطش، آمده است؛ روی آیفون نه، چون آنجا هیچ برنامه‌ای برای برنامهٔ دیگر پورت باز نمی‌کند.

سمت مدیر: ورودی محلی یک پورت می‌گیرد. برای Oblivion Desktop پورت ۸۰۸۶ (با «پیکربندی» روی None)، برای Tor Browser
۹۱۵۰، برای Orbot ۹۰۵۰ (با Power User Mode) یا برای Geph ۹۹۰۹ را بگذارید. برای Psiphon ویندوز یک پورت انتخاب کنید،
نامی با «Psiphon» به ورودی بدهید، و به کاربران بگویید همان پورت را در «پراکسی پورت محلی» › SOCKS وارد کنند.

خط‌های «فقط Hiddify» روی خط‌های مستقیم کاربر ساخته می‌شوند که Hiddify بازشان می‌کند. Reality روی Xray از آن‌ها نیست (هیچ برنامهٔ
sing-box به آن نمی‌رسد)، پس سروری که فقط همین خط را دارد در بسته هیچ خط «فقط Hiddify» ندارد: برای آن‌ها
VLESS · Reality · Vision (universal) را اضافه کنید.

## کانفیگ‌های اضطراری رله‌ها

رلهٔ داخل کشوری با سانسور می‌تواند کانفیگ اضطراری داشته باشد ([SHUTDOWN-RELAYS.md](SHUTDOWN-RELAYS.md)) و بسته، مثل اشتراک، آن‌ها
را در دستهٔ جدای خودشان و آخر از همه می‌آورد. توضیح دسته می‌گوید این‌ها چه هستند و کی روشن می‌شوند: فقط برای قطعی ساخته
شده‌اند، تا وقتی رله قطعی را تشخیص ندهد (یا مدیر بیدارشان نکند) خاموش و بی‌صدا هستند، روی دامنهٔ خود رله در کشور کاربر
(‎`.ir`‎ در ایران) کار می‌کنند پس راه کاربر تا آن‌جا از کشور بیرون نمی‌رود، و کلیدشان عوض نمی‌شود پس نسخهٔ داخل بسته روز
قطعی هم کار می‌کند. متن‌ها نام کشور کاربر و دامنه‌اش را می‌برند؛ وقتی پنل چند کشور را پوشش می‌دهد، دسته فقط رله‌های
کشور خود کاربر را دارد.
هر خط، مثل همهٔ خط‌ها، می‌گوید با کدام اپ‌ها باز می‌شود: HTTPS با اپ‌های VPN که بسته برایش نام می‌برد، و DNS با SlipNet.
اگر جواب ندادند هنوز روشن نشده‌اند، و دسته می‌گوید دسته‌های دیگر را امتحان کنند و بعد برگردند. وقتی بسته آن‌ها را دارد،
قاعدهٔ «وقتی هیچ سایت خارجی باز نمی‌شود» کاربر را مستقیم به همین‌ها و تونل‌های DNS می‌فرستد.

خطی که دیگران می‌توانند بخوانند همین را در کارت خودش می‌گوید: خط بدون رمزنگاری (SOCKS و HTTP، وقتی صاحب پنل آن‌ها را به کاربران
می‌دهد) و خطی که برنامه‌اش سرور را بررسی نمی‌کند (Slipstream). بین تونل‌های DNS آن‌هایی که برنامه‌شان سرور را بررسی می‌کند اول می‌آیند.

جایی که سرورها آن را بشناسند، هر کانفیگ اضطراری یک نسخه دوم با نشان 🔒 دارد و این‌ها اول می‌آیند: تا سرور خارج رمز می‌مانند. توضیح دسته
همین را می‌گوید و هر خط بدون 🔒 می‌گوید سرور داخل کشور می‌تواند محتوایش را بخواند. کانفیگ‌های بسته‌های قدیمی همان‌هایی‌اند که
رله می‌تواند بخواند و همچنان کار می‌کنند؛ برای 🔒 ها باید بسته را دوباره گرفت.

## کشور کاربر

بسته برای کشور کاربر نوشته می‌شود، که مثل اشتراک به دست می‌آید
([COUNTRIES.md](COUNTRIES.md#کشور-کاربر-کشور-رله)): کادر نکته‌ها در بخش ۲، نام و دامنهٔ کشور در متن‌های رله‌ها و
کانفیگ‌های اضطراری‌شان، هشدار workers.dev فقط برای ایران، و وقتی پنل چند کشور را پوشش می‌دهد، فقط کانفیگ‌های اضطراری
رله‌های همان کشور. بسته‌ای که ربات می‌فرستد درخواستی برای نگاه کردن ندارد، پس کشوری را می‌گیرد که روی کاربر یا یکی از
برچسب‌هایش تعیین شده، وگرنه کشوری که اشتراک آخرین بار از آن گرفته شد، وگرنه کشور پیش‌فرض. پنلی که فقط ایران را پوشش
می‌دهد همان بستهٔ قبلی را می‌سازد، به‌اضافهٔ نکته‌های ایران.

## آفلاین و خصوصی از پایه

- **یک فایل، بدون چیزی برای بارگیری.** فونت‌ها و فلز جلد به‌صورت داده داخل خود فایل‌اند و از بیلد خود پنل برداشته
  می‌شوند: Vazirmatn و Estedad برای بسته‌های فارسی، عربی و اردو، Geist برای بسته‌های انگلیسی، روسی، ترکی و
  ترکمنی، و نشان و پلاک براشیده؛ بسته‌های چینی و برمه‌ای با فونت‌های خود دستگاه نوشته می‌شوند. هیچ چیز از جای دیگری
  نمی‌آید: کدهای QR به‌صورت SVG داخل فایل‌اند و فایل‌های `.conf` و `.ovpn` لینک‌های `data:` داخل همان فایل. بسته‌ای با
  شش خط به فارسی حدود ۳۸۵ و به انگلیسی حدود ۳۳۵ کیلوبایت است (فشرده‌شده حدود ۱۸۵ و ۱۵۰ کیلوبایت) که بیشترش فونت‌هاست؛ بسته‌های چینی و برمه‌ای فونتی ندارند و خیلی کوچک‌ترند.
  پنلی که رابط وب ساخته‌شده ندارد (مثل تست‌ها)، همین بسته را با فونت‌های سیستم و پلاک ساده می‌سازد.
- **هیچ چیز از شبکه بارگیری نمی‌شود.** یک Content-Security-Policy داخل فایل (`default-src 'none'`) هر درخواستی را
  می‌بندد و فقط استایل و اسکریپت خود فایل را با هش SHA-256 آن‌ها اجرا می‌کند؛ فونت و تصویر فقط از `data:` داخل خود
  فایل مجازند (`font-src data:; img-src data:`). لینک‌ها (دانلود برنامه‌ها، Psiphon و Tor) فقط با لمس کاربر باز می‌شوند.
- **بدون جاوااسکریپت هم کار می‌کند.** بعضی نمایشگرها (مثل پیش‌نمایش Files در iOS) اسکریپت اجرا نمی‌کنند: لینک‌ها متن
  قابل انتخاب‌اند و هر خط یک بلوک `<details>`. تنها اسکریپت، دکمه‌های کپی است (که بدون اسکریپت پنهان می‌مانند) و باز
  کردن همهٔ خط‌ها پیش از چاپ.
- **برای خواندن و چاپ.** روی صفحه مثل صفحهٔ کاربر تیره است، از گوشی ۳۲۰ پیکسلی تا صفحه‌های پهن، کنتراست همهٔ متن‌ها
  ۴٫۵ به ۱ یا بیشتر است و برای کسی که حرکت کمتر خواسته، حرکت‌ها خاموش می‌ماند. روی کاغذ سیاه روی سفید چاپ می‌شود: همهٔ
  خط‌ها و پاسخ‌ها باز، لینک کامل هر خط کنار کد QR آن، و بدون دکمه.
- **چیزی در مرورگر نمی‌ماند.** با `Content-Disposition: attachment` و `Cache-Control: no-store` فرستاده می‌شود و دانلود
  هیچ کوکی‌ای نمی‌گذارد (`?lang=` زبان را فقط برای همان فایل انتخاب می‌کند). روی دستگاه کاربر فقط خود فایل می‌ماند و
  ردش در فهرست دانلودهای مرورگر یا پیامش در گفت‌وگو با ربات، و بسته می‌گوید برای پاک کردنش همین‌ها را حذف کنند. همان
  خط‌هایی در آن است که اشتراک کاربر به او می‌دهد و چیز دیگری از پنل در آن نیست.
- **عمداً ثابت.** بسته نشانی اشتراک را ندارد، پس هیچ برنامه‌ای از مسیر اضطراری خودش را به‌روز نمی‌کند و هیچ چیز در
  آن خط‌ها را آزمایش نمی‌کند.
- **کاربر قطع‌شده بسته نمی‌گیرد.** کاربری که حجم یا مدتش تمام شده یا غیرفعال است بسته نمی‌گیرد: لینک ۴۰۳ می‌دهد، صفحه
  دکمه را نشان نمی‌دهد و ربات هم نشان نمی‌دهد (دکمهٔ قدیمی جواب می‌دهد که بسته‌ای در دسترس نیست).

## زبان‌ها

بسته به نُه زبان است: فارسی، انگلیسی، چینی، روسی، عربی، ترکی، اردو، برمه‌ای و ترکمنی. هر کدام کامل است: هر زبان همهٔ
جمله‌های بسته را دارد و اگر یکی کم باشد بیلد شکست می‌خورد، حتی در زبانی که پنل و صفحه‌هایش هنوز بخشی انگلیسی‌اند. هر
بسته با جهت زبان خودش چیده می‌شود (فارسی، عربی و اردو راست‌به‌چپ)، عددها را با ارقام همان زبان و تاریخ‌ها را با تقویم
آن (در فارسی تقویم شمسی) و به ساعت منطقهٔ زمانی کاربر می‌نویسد. ترجمه‌های غیر از فارسی و انگلیسی هنوز بازبینی
گویشور بومی لازم دارند؛ راهنما: [زبان‌ها](LANGUAGES.md).

## کاربر از کجا می‌گیرد

- **صفحهٔ کاربر:** کارت «بستهٔ اضطراری برای قطعی اینترنت» با دکمهٔ دانلود، به زبان صفحه
  (`/sub/<token>/emergency?lang=fa`، `?lang=en`، `?lang=zh`… هر کدام از نُه زبان).
- **ربات تلگرام:** دکمهٔ «🆘 بستهٔ اضطراری» روی کارت کاربرِ متصل، فایل را به زبانی که کاربر روی صفحه‌اش انتخاب کرده، و
  اگر نکرده به زبان ربات (تنظیمات › ربات تلگرام › زبان ربات)، می‌فرستد؛ برای هر چت حداکثر دقیقه‌ای یک بار.
- **تنظیمات › اشتراک › بستهٔ اضطراری برای قطعی اینترنت** آن را برای همه خاموش می‌کند (`sub_emergency`). پیش‌فرض روشن
  است.

## مسیرهای DNS: کم نگه داشتن بار

پژوهش پشت این بسته هشدار می‌دهد که روی مسیرهای DNS، اتصال‌های انبوه و دانلود خودکار می‌تواند فرصت استفاده را از بقیهٔ
کاربران بگیرد. برای همین بسته درخواست هر کاربر از این مسیرها را کم نگه می‌دارد: فقط پروفایل ثابت (بدون به‌روزرسانی از
این مسیر)، بدون آزمایش خودکار، هر خط حداکثر ۳ بار با یک دقیقه فاصله، هر بار یک دستگاه و یک برنامه، بدون «تست همه»،
حرف صریح دربارهٔ کیفیت (پیام و متن، نه ویدیو و دانلود)، و یادآوری خاموش کردن دانلود، به‌روزرسانی و پشتیبان‌گیری
خودکار. این‌ها راهنمایی برای کاربرند و چیزی را اجبار نمی‌کنند: لینک‌ها همان لینک‌های صفحهٔ کاربرند.

## محدودیت‌ها

- بسته عکسی از همان لحظه است و خط‌ها عوض می‌شوند؛ خودش می‌گوید وقتی اینترنت برگشت، بستهٔ تازه بگیرید.
- بعضی تونل‌های DNS و پینگ برنامه‌ای روی آیفون ندارند: تونل‌های SlipNet فقط برای اندروید است و برای تونل پینگ هیچ
  برنامهٔ آیفونِ این فهرست شناخته نیست. وقتی بسته تونلی دارد که هیچ برنامهٔ آیفونِ داخلش بازش نمی‌کند، همین را می‌گوید،
  از کاربر آیفون می‌خواهد همین حالا آن را در برنامه‌اش امتحان کند و به Psiphon و Orbot ارجاع می‌دهد.
- تونل پینگ (xICMP) روی گوشی هنوز کامل آزموده نشده و بسته همین را می‌گوید.
- کانفیگ‌های اضطراری فقط وقتی رله بیدارشان کند جواب می‌دهند؛ تا آن موقع مرده به نظر می‌رسند و بسته همین را می‌گوید.
- Psiphon و Tor هم شاید در قطعی کامل کار نکنند و بسته همین را می‌گوید.
- خط‌های شبکهٔ دیگر فقط در Hiddify نسخهٔ ۴٫۰٫۵ یا جدیدتر باز می‌شوند (WARP MASQUE: ۵). Clash Meta، sing-box و v2rayNG
  همین مسیرها را فقط از راه اشتراک می‌گیرند که در قطعی به‌روز نمی‌شود، پس بسته از کاربر می‌خواهد آن را از قبل به‌روز کند.
- خط پورت محلی روی آیفون کار نمی‌کند. این‌که Hiddify آیفون زنجیره‌های Psiphon و WARP را اجرا می‌کند یا نه، هنوز روی
  آیفون بررسی نشده: بسته فقط از کاربر آیفون می‌خواهد همین حالا امتحانشان کند.
- کاربری که هیچ‌وقت روی صفحه‌اش زبانی انتخاب نکرده، بستهٔ ربات را به زبان ربات می‌گیرد.

تست‌ها: `internal/server/emergency_test.go` (چیزی برای بارگیری نیست و هر `url(` از نوع `data:` است، هش‌ها و منبع‌های
policy، فقط یک استایل و یک اسکریپت، فونت‌های هر زبان و فلز جلد از بیلد پنل، همهٔ متن‌ها به فارسی و انگلیسی، ترتیب دسته‌ها،
فارسی و انگلیسی، کاربر قطع‌شده، تنظیمات؛ برنامه‌هایی که برای هر دستگاه انتخاب می‌شوند و برنامه‌هایی که هر خط نام می‌برد،
با Hiddify روی همهٔ دستگاه‌ها برای خط‌های شبکهٔ دیگر و برنامهٔ خط پورت محلی درست پیش از Psiphon؛ با شبکه‌های ورودی
روشن: دو خط تونل و بعد خط Worker، هر کدام با نام برنامه‌هایش، یک خط برای هر شبکهٔ دیگر روی پروتکلی که Hiddify باز می‌کند، با آنچه لازم دارد، بدون خط تونل سریع و Tor، خط‌های خود CDN سر جایشان، و هیچ‌کدام وقتی خاموش‌اند)،
`internal/server/shutdown_test.go` (کانفیگ‌های اضطراری رله‌ها در دستهٔ خودشان، آخر از همه، و هر خط با نام اپ‌هایش)،
`internal/server/sealed_relay_test.go` (اول 🔒 ها و نشان روی بقیه، به همه زبان‌ها)،
`internal/server/texts_lang_test.go` (همهٔ جمله‌های بسته به هر نُه زبان، با همان مقدارها و نشانه‌گذاری، به خط خود هر
زبان)، `internal/server/regions_test.go` (نکته‌های روسیه، ایران و چین، هیچ جای‌خالی پرنشده، و هر کاربر فقط با
کانفیگ‌های اضطراری رله‌های کشور خودش) و `internal/bot/pack_test.go`. بسته در Chromium با شبکهٔ خاموش، روی صفحهٔ
گوشی و رایانه، هم باز شد: فقط یک درخواست (خود فایل)، بدون خطای policy، فونت‌ها، استایل و اسکریپتش اجرا شد، از ۳۲۰
پیکسل به بالا چیزی از کنار صفحه بیرون نزد، دکمه‌های کپی کار کردند، بدون جاوااسکریپت هم کار کرد و روی A4 درست چاپ شد.
