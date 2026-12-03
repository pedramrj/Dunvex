# Emergency pack for internet shutdowns

[فارسی در پایین ↓](#بستهٔ-اضطراری-برای-قطعی-اینترنت)

Before an internet shutdown, each user can save one HTML file from their subscription page, or have the Telegram bot
send it to them. The file needs nothing more from the network: with it alone, a device that was set up in time can use
whichever route is still open.

## What is in it

The pack opens on a cover in the user page's style: the brushed-metal plate with the Dunvex emblem, how many shutdown
lines the pack holds, a strip of the six kinds of route with the count of each (lit when the pack has that kind), and
the subscription's name, the day the pack was made, the end date and the data left. Under it come a warning that the
file is the key to the subscription, and a table of contents for its six parts:

1. **Get ready now.** Four steps for while the internet is open (install the apps, import each line and try it once,
   turn off automatic updates and backups, keep a copy of the file on another device), the three ways to import a line
   (link, QR code, and a file for `.conf` and `.ovpn` lines), and the apps for each kind of device (Android, iPhone and
   iPad, Windows and Mac), chosen for the lines in the pack: v2rayNG and v2rayN for ordinary lines and the XDNS and
   ping tunnels; Hiddify for ordinary, relay, CDN, emergency and SSH lines, and Streisand on iPhone for all of those but SSH;
   SlipNet for the dnstt, Slipstream and VayDNS tunnels, only from its GitHub or its Telegram channel; DNSTT.XYZ for
   open tunnels; AmneziaVPN for `.conf` files; OpenVPN Connect for `.ovpn` files. Every device also gets Psiphon, and
   Orbot (phones) or Tor Browser (computers).
2. **During a shutdown.** The order to try, as a ladder of the six groups: when each one helps, how fast it is (from
   "fastest" to "slowest"), and how many lines the pack has for it, or "not in your pack". What to expect on the DNS
   and ping tunnels: messages and text work; video, video calls and downloads do not, so turn off automatic photo and
   video downloads in messengers. And five rules: try the groups of part 3 in order, each line at most 3 times, one
   minute apart, and when the first line of a group fails 3 times, go on to the next group (its lines usually stop
   together); if no site abroad opens at all, go straight to the DNS tunnels (and to the emergency configs, when the pack has them); one device and one app at a time, and
   never the app's "test all" or "real delay", which connect to every line at once; do not update the subscription in
   the apps; when the internet is back, get a new pack and delete the old one.
3. **The lines, in the order to try them.** One group per kind of route, the best lines for the user's network first:

   | Group | What | At most |
   | --- | --- | --- |
   | Everyday lines | the two that did best on the user's network this week (the user page's ranking), marked "may not work in a shutdown" | 2 |
   | Through a relay | copies through relays | 4 |
   | Through the CDN | copies at CDN names and clean addresses (not the server's other names) | 4 |
   | DNS tunnels | XDNS, dnstt, Slipstream, VayDNS | 6 |
   | Ping tunnel | xICMP | 2 |
   | Emergency configs | a relay's own shutdown-only configs, HTTPS on its `.ir` domain and a DNS tunnel under it, named «🆘 قطعی · …»; they answer only once the relay wakes them | 4 |

   Each line opens from its name and has its app, its link in a text box (selectable without JavaScript), a copy
   button, a QR code when the link fits in one, the details an app without links needs typed in (for an open DNS
   tunnel, SSH or OpenVPN), and, for a `.conf` or `.ovpn` line, a button that saves the file, which is inside the pack.
   Before the panel knows the user's network, the everyday lines are two of their usual ones. When the service has no
   shutdown route at all, the pack says so plainly and points to Psiphon and Tor.
4. **Psiphon and Tor, apart from the subscription.** Psiphon by email (an empty message to `get@psiphon3.com`, for
   Android and Windows; the reply comes from `noreply@psiphon3.com`) or from the App Store, with a word that Psiphon
   Conduit is Psiphon's own and not a route of the service. Tor Browser; GetTor when the Tor site is blocked
   (`@GetTor_Bot` on Telegram, `gettor@torproject.org`) and the copy of the site at `tor.eff.org`; Orbot for phones
   and Onion Browser on iPhone; and bridges: Snowflake is built into Tor Browser, and WebTunnel and obfs4 bridges come
   from `@GetBridgesBot`, `bridges.torproject.org`, or `bridges@torproject.org` from Gmail or Riseup.
5. **Common questions.** Why a DNS tunnel is so slow, what to do when no line connects, whether the file updates
   itself, whether to give it to family or a friend (no: it is the user's own key, and Psiphon and Tor are free for
   everyone), whether it is safe to keep on a phone, and which lines an iPhone can use.
6. **Privacy and removal.** What the file holds, that nothing in it reaches the internet on its own, and how to remove
   it; and the support link, when the panel has one set.

## The relays' emergency configs

A relay inside Iran can hold emergency configs ([SHUTDOWN-RELAYS.md](SHUTDOWN-RELAYS.md)), and the pack gives them a group
of their own, last, as the subscription does. The group says what they are and when they come alive: made only for a
shutdown, off and silent until the relay detects one (or the admin wakes them), on the relay's own `.ir` domain so the
way to it never leaves Iran, and with keys that never change, so the copy in the pack still works on the day. Its lines
say which app opens each: the HTTPS one in Hiddify, v2rayNG or Streisand, the DNS one in SlipNet. If they do not answer,
they are not on yet, and the group says to try the other groups and come back. When the pack has them, the rule for a
cut-off internet sends the user straight to them and to the DNS tunnels.

## Offline and private by design

- **One file, nothing to load.** Its fonts and the cover's metal are inside it as data, taken from the panel's own
  build: Vazirmatn and Estedad for the Persian pack, Geist for the English one, the emblem and the brushed plate.
  Nothing comes from elsewhere: QR codes are inline SVG, and `.conf` and `.ovpn` files are `data:` links inside the
  file. A pack of six lines is about 385 KB in Persian and 335 KB in English (about 185 and 150 KB compressed), most of
  it the fonts. A panel without its built web interface (as in tests) makes the same pack with system fonts and a
  plain plate.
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

## Where users get it

- **User page:** a card, "Emergency pack for an internet shutdown", with a download button, in the page's language
  (`/sub/<token>/emergency?lang=fa` or `?lang=en`).
- **Telegram bot:** a "🆘 Emergency pack" button on a linked user's card sends the file, in the bot's language
  (Settings › Telegram bot › Bot language), at most once a minute per chat.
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
- The DNS and ping tunnels may have no iPhone app yet. The pack says so, asks iPhone users to try them in their app
  now, and points to Psiphon and Orbot.
- The ping tunnel (xICMP) is not yet fully tested on phones, and the pack says so.
- The emergency configs answer only once a relay wakes them; until then they look dead, and the pack says so.
- Psiphon and Tor may not work in a full shutdown either, and the pack says so.
- The bot sends the pack in the bot's language, not in each user's page language.

Tests: `internal/server/emergency_test.go` (nothing to load and every `url(` a `data:` one, the policy's hashes and
sources, one style and one script, each language's fonts and the metal taken from the panel's build, every text in both
languages, the order of the groups, English and Persian, cut users, the setting), `internal/server/shutdown_test.go` (the relays' emergency configs, a group of their own, last)
and `internal/bot/pack_test.go`. The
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
شش نوع مسیر با تعداد خط هر کدام (روشن، اگر بسته از آن نوع خط دارد)، و نام اشتراک، روز ساخت بسته، تاریخ پایان و حجم
باقی‌مانده. زیرش هشدار می‌دهد که این فایل کلید اشتراک است، و بعد فهرست شش بخش آن می‌آید:

۱. **همین حالا آماده شوید.** چهار کار برای وقتی که اینترنت باز است (نصب برنامه‌ها، وارد کردن هر خط و یک بار امتحانش،
خاموش کردن به‌روزرسانی و پشتیبان‌گیری خودکار، نگه داشتن نسخه‌ای از فایل روی دستگاه دیگر)، سه راه وارد کردن خط (لینک،
کد QR، و فایل برای خط‌های `.conf` و `.ovpn`)، و برنامه‌های هر نوع دستگاه (اندروید، آیفون و آیپد، ویندوز و مک) که بر اساس
خط‌های همین بسته انتخاب شده‌اند: v2rayNG و v2rayN برای خط‌های معمولی و تونل‌های XDNS و پینگ؛ Hiddify برای خط‌های معمولی،
رله، CDN، اضطراری و SSH، و Streisand روی آیفون برای همین‌ها جز SSH؛ SlipNet برای تونل‌های dnstt، Slipstream و VayDNS، فقط از
گیت‌هاب یا کانال تلگرام خودش؛ DNSTT.XYZ برای تونل‌های باز؛ AmneziaVPN برای فایل‌های `.conf`؛ OpenVPN Connect برای
فایل‌های `.ovpn`. روی همهٔ دستگاه‌ها Psiphon هم هست، و Orbot (گوشی) یا Tor Browser (رایانه).

۲. **هنگام قطعی.** ترتیب امتحان، به شکل نردبانی از شش دسته: هر دسته کی به کار می‌آید، چقدر سریع است (از «سریع‌ترین»
تا «کندترین») و بسته چند خط از آن دارد، یا «در بستهٔ شما نیست». انتظار درست از تونل‌های DNS و پینگ: پیام و متن کار
می‌کند؛ ویدیو، تماس تصویری و دانلود نه، پس دانلود خودکار عکس و ویدیو را در پیام‌رسان‌ها خاموش کنید. و پنج قاعده:
دسته‌های بخش ۳ را به ترتیب امتحان کنید، هر خط حداکثر ۳ بار با یک دقیقه فاصله، و وقتی اولین خط یک دسته ۳ بار وصل نشد
سراغ دستهٔ بعدی بروید (خط‌های یک دسته معمولاً با هم از کار می‌افتند)؛ اگر هیچ سایت خارجی باز نمی‌شود، مستقیم سراغ
تونل‌های DNS (و کانفیگ‌های اضطراری، اگر بسته آن‌ها را دارد) بروید؛ هر بار فقط یک دستگاه و یک برنامه، و هرگز «تست همه» یا «Real delay» برنامه، که هم‌زمان به همهٔ
خط‌ها وصل می‌شود؛ اشتراک را در برنامه‌ها به‌روز نکنید؛ وقتی اینترنت برگشت، بستهٔ تازه بگیرید و قبلی را پاک کنید.

۳. **خط‌ها، به ترتیب امتحان.** هر نوع مسیر در دستهٔ خودش، بهترین خط‌ها برای شبکهٔ کاربر اول:

| دسته | چه چیزی | حداکثر |
| --- | --- | --- |
| خط‌های روزمره | دو خطی که این هفته روی شبکهٔ کاربر بهتر کار کرده‌اند (همان رتبه‌بندی صفحهٔ کاربر)، با برچسب «شاید در قطعی کار نکند» | ۲ |
| از راه رله | کپی‌های رله | ۴ |
| از راه CDN | کپی‌ها روی نام‌های CDN و آی‌پی‌های تمیز (نه نام‌های دیگر خود سرور) | ۴ |
| تونل‌های DNS | XDNS، dnstt، Slipstream و VayDNS | ۶ |
| تونل پینگ | xICMP | ۲ |
| کانفیگ‌های اضطراری | کانفیگ‌های مخصوص قطعی هر رله: HTTPS روی دامنهٔ ‎`.ir`‎ خودش و تونل DNS زیر آن، با نام «🆘 قطعی · …»؛ فقط وقتی رله بیدارشان کند جواب می‌دهند | ۴ |

هر خط با نامش باز می‌شود و این‌ها را دارد: برنامه‌اش، لینکش در یک کادر متنی (بدون جاوااسکریپت هم قابل انتخاب)، دکمهٔ
کپی، کد QR اگر لینک در یک کد جا شود، مشخصاتی که برنامهٔ بدون لینک باید دستی بگیرد (برای تونل DNS باز، SSH یا
OpenVPN)، و برای خط‌های `.conf` و `.ovpn` دکمه‌ای که خود فایل را ذخیره می‌کند؛ فایل داخل بسته است. تا وقتی پنل شبکهٔ
کاربر را نمی‌شناسد، خط‌های روزمره دو تا از خط‌های همیشگی او هستند. اگر سرویس هیچ مسیر مخصوص قطعی نداشته باشد، بسته
صریح همین را می‌گوید و به Psiphon و Tor ارجاع می‌دهد.

۴. **Psiphon و Tor، جدا از اشتراک.** Psiphon با ایمیل (یک پیام خالی به `get@psiphon3.com` برای اندروید و ویندوز؛ پاسخ
از `noreply@psiphon3.com` می‌آید) یا از App Store، با این توضیح که Psiphon Conduit مال خود Psiphon است و از مسیرهای
سرویس نیست. Tor Browser؛ GetTor وقتی سایت Tor بسته است (`@GetTor_Bot` در تلگرام و `gettor@torproject.org`) و نسخهٔ
دیگر سایت روی `tor.eff.org`؛ Orbot برای گوشی و Onion Browser روی آیفون؛ و پل‌ها: Snowflake داخل Tor Browser هست و پل
WebTunnel یا obfs4 را از `@GetBridgesBot`، `bridges.torproject.org` یا با ایمیل از Gmail یا Riseup به
`bridges@torproject.org` می‌گیرند.

۵. **پرسش‌های رایج.** چرا تونل DNS این‌قدر کند است، وقتی هیچ خطی وصل نمی‌شود چه کنند، آیا فایل خودش به‌روز می‌شود،
آیا می‌شود آن را به خانواده یا دوست داد (نه: کلید اشتراک خود کاربر است، و Psiphon و Tor برای همه رایگان‌اند)، آیا نگه
داشتنش روی گوشی امن است، و آیفون با کدام خط‌ها کار می‌کند.

۶. **حریم خصوصی و پاک کردن.** در فایل چه هست، این‌که هیچ‌چیز در آن خودبه‌خود به اینترنت وصل نمی‌شود، و چطور پاکش
کنند؛ و پیوند پشتیبانی، اگر در پنل تنظیم شده باشد.

## کانفیگ‌های اضطراری رله‌ها

رلهٔ داخل ایران می‌تواند کانفیگ اضطراری داشته باشد ([SHUTDOWN-RELAYS.md](SHUTDOWN-RELAYS.md)) و بسته، مثل اشتراک، آن‌ها
را در دستهٔ جدای خودشان و آخر از همه می‌آورد. توضیح دسته می‌گوید این‌ها چه هستند و کی روشن می‌شوند: فقط برای قطعی ساخته
شده‌اند، تا وقتی رله قطعی را تشخیص ندهد (یا مدیر بیدارشان نکند) خاموش و بی‌صدا هستند، روی دامنهٔ ‎`.ir`‎ خود رله کار
می‌کنند پس راه کاربر تا آن‌جا از ایران بیرون نمی‌رود، و کلیدشان عوض نمی‌شود پس نسخهٔ داخل بسته روز قطعی هم کار می‌کند.
هر خط می‌گوید با کدام اپ باز می‌شود: HTTPS با Hiddify، v2rayNG یا Streisand، و DNS با SlipNet. اگر جواب ندادند هنوز
روشن نشده‌اند، و دسته می‌گوید دسته‌های دیگر را امتحان کنند و بعد برگردند. وقتی بسته آن‌ها را دارد، قاعدهٔ «وقتی هیچ
سایت خارجی باز نمی‌شود» کاربر را مستقیم به همین‌ها و تونل‌های DNS می‌فرستد.

## آفلاین و خصوصی از پایه

- **یک فایل، بدون چیزی برای بارگیری.** فونت‌ها و فلز جلد به‌صورت داده داخل خود فایل‌اند و از بیلد خود پنل برداشته
  می‌شوند: Vazirmatn و Estedad برای بستهٔ فارسی، Geist برای بستهٔ انگلیسی، و نشان و پلاک براشیده. هیچ چیز از جای دیگری
  نمی‌آید: کدهای QR به‌صورت SVG داخل فایل‌اند و فایل‌های `.conf` و `.ovpn` لینک‌های `data:` داخل همان فایل. بسته‌ای با
  شش خط به فارسی حدود ۳۸۵ و به انگلیسی حدود ۳۳۵ کیلوبایت است (فشرده‌شده حدود ۱۸۵ و ۱۵۰ کیلوبایت) که بیشترش فونت‌هاست.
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

## کاربر از کجا می‌گیرد

- **صفحهٔ کاربر:** کارت «بستهٔ اضطراری برای قطعی اینترنت» با دکمهٔ دانلود، به زبان صفحه
  (`/sub/<token>/emergency?lang=fa` یا `?lang=en`).
- **ربات تلگرام:** دکمهٔ «🆘 بستهٔ اضطراری» روی کارت کاربرِ متصل، فایل را به زبان ربات (تنظیمات › ربات تلگرام › زبان
  ربات) می‌فرستد؛ برای هر چت حداکثر دقیقه‌ای یک بار.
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
- تونل‌های DNS و پینگ شاید هنوز برنامه‌ای روی آیفون نداشته باشند. بسته همین را می‌گوید، از کاربر آیفون می‌خواهد همین
  حالا آن‌ها را در برنامه‌اش امتحان کند و به Psiphon و Orbot ارجاع می‌دهد.
- تونل پینگ (xICMP) روی گوشی هنوز کامل آزموده نشده و بسته همین را می‌گوید.
- کانفیگ‌های اضطراری فقط وقتی رله بیدارشان کند جواب می‌دهند؛ تا آن موقع مرده به نظر می‌رسند و بسته همین را می‌گوید.
- Psiphon و Tor هم شاید در قطعی کامل کار نکنند و بسته همین را می‌گوید.
- ربات بسته را به زبان خودش می‌فرستد، نه به زبان صفحهٔ هر کاربر.

تست‌ها: `internal/server/emergency_test.go` (چیزی برای بارگیری نیست و هر `url(` از نوع `data:` است، هش‌ها و منبع‌های
policy، فقط یک استایل و یک اسکریپت، فونت‌های هر زبان و فلز جلد از بیلد پنل، همهٔ متن‌ها به هر دو زبان، ترتیب دسته‌ها،
فارسی و انگلیسی، کاربر قطع‌شده، تنظیمات)، `internal/server/shutdown_test.go` (کانفیگ‌های اضطراری رله‌ها در دستهٔ خودشان، آخر از
همه) و `internal/bot/pack_test.go`. بسته در Chromium با شبکهٔ خاموش، روی صفحهٔ
گوشی و رایانه، هم باز شد: فقط یک درخواست (خود فایل)، بدون خطای policy، فونت‌ها، استایل و اسکریپتش اجرا شد، از ۳۲۰
پیکسل به بالا چیزی از کنار صفحه بیرون نزد، دکمه‌های کپی کار کردند، بدون جاوااسکریپت هم کار کرد و روی A4 درست چاپ شد.
