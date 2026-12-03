# Emergency pack for internet shutdowns

[فارسی در پایین ↓](#بستهٔ-اضطراری-برای-قطعی-اینترنت)

Before an internet shutdown, each user can save one HTML file from their subscription page, or have the Telegram bot
send it to them. The file needs nothing more from the network: with it alone, a device that was set up in time can use
whichever route is still open.

## What is in it

1. **Get ready now.** A checklist for each kind of device (Android, iPhone and iPad, Windows and Mac), with the apps to
   install while the internet is open, chosen for the lines in the pack: v2rayNG and v2rayN for ordinary lines and the
   XDNS and ping tunnels; Hiddify for ordinary, relay, CDN and SSH lines, and Streisand on iPhone for all of those but
   SSH; SlipNet for the dnstt, Slipstream and VayDNS tunnels, only from its GitHub or its Telegram channel; DNSTT.XYZ
   for open tunnels; AmneziaVPN for `.conf` files; OpenVPN Connect for `.ovpn` files. Every device also gets Psiphon,
   and Orbot (phones) or Tor Browser (computers). Then: import the lines and try each once, turn off automatic updates
   and backups, and keep a copy of the file on another device.
2. **During a shutdown.** Try the groups of part 3 in order: each line at most 3 times, one minute apart, and when the
   first line of a group fails 3 times, go on to the next group (its lines usually stop together). If no site abroad
   opens at all, go straight to the DNS tunnels. One device and one app at a time, and never the app's "test all" or
   "real delay", which connect to every line at once. Expect it to be slow: the DNS and ping tunnels are for messages
   and text, not video, video calls or downloads; turn off automatic photo and video downloads in messengers. Do not
   update the subscription in the apps. When the internet is back, get a new pack.
3. **The lines, in the order to try them.** One group per kind of route, the best lines for the user's network first:

   | Group | What | At most |
   | --- | --- | --- |
   | Everyday lines | the two that did best on the user's network this week (the user page's ranking), marked "may not work in a shutdown" | 2 |
   | Through a relay | copies through relays | 4 |
   | Through the CDN | copies at CDN names and clean addresses (not the server's other names) | 4 |
   | DNS tunnels | XDNS, dnstt, Slipstream, VayDNS | 6 |
   | Ping tunnel | xICMP | 2 |

   Each line has its link in a text box (selectable without JavaScript), a copy button, a QR code when the link fits in
   one, the details an app without links needs typed in (for an open DNS tunnel, SSH or OpenVPN), and, for a `.conf` or
   `.ovpn` line, a link that saves the file, which is inside the pack. Before the panel knows the user's network, the
   everyday lines are two of their usual ones. When the service has no shutdown route at all, the pack says so plainly
   and points to Psiphon and Tor.
4. **Psiphon and Tor, apart from the subscription.** Psiphon by email (an empty message to `get@psiphon3.com`, for
   Android and Windows; the reply comes from `noreply@psiphon3.com`) or from the App Store, with a word that Psiphon
   Conduit is Psiphon's own and not a route of the service. Tor Browser; GetTor when the Tor site is blocked
   (`@GetTor_Bot` on Telegram, `gettor@torproject.org`) and the copy of the site at `tor.eff.org`; Orbot for phones
   and Onion Browser on iPhone; and bridges: Snowflake is built into Tor Browser, and WebTunnel and obfs4 bridges come
   from `@GetBridgesBot`, `bridges.torproject.org`, or `bridges@torproject.org` from Gmail or Riseup.

At the top, the pack says that it is the key to the subscription, when it was made, when the subscription ends and how
much data is left, and how to remove it.

## Offline and private by design

- **One file, nothing to load.** No fonts (system fonts only), no pictures, no scripts from elsewhere. QR codes are
  inline SVG; `.conf` and `.ovpn` files are `data:` links inside the file. A pack of five or six lines is 130 to
  155 KB, and 30 to 35 KB as sent (compressed).
- **Nothing loads from the network.** A Content-Security-Policy inside the file (`default-src 'none'`) blocks every
  fetch and lets only the file's own style and script run, by their SHA-256 hashes. Links (app downloads, Psiphon,
  Tor) open only when tapped.
- **Works without JavaScript.** Some viewers run no script (the iOS Files preview, for one): links are selectable text
  and each line is a `<details>` block; the copy buttons are the only script.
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
- Psiphon and Tor may not work in a full shutdown either, and the pack says so.
- The bot sends the pack in the bot's language, not in each user's page language.

Tests: `internal/server/emergency_test.go` (nothing to load, the policy's hashes, the order of the groups, English and
Persian, cut users, the setting) and `internal/bot/pack_test.go`. The pack was also opened in Chromium with the network
off: one request (the file itself), no policy errors, its style and script ran, and the copy buttons worked.

---

# بستهٔ اضطراری برای قطعی اینترنت

پیش از قطعی اینترنت، هر کاربر می‌تواند یک فایل HTML را از صفحهٔ اشتراکش ذخیره کند یا از ربات تلگرام بگیرد. این فایل
دیگر چیزی از شبکه نمی‌خواهد: با همین یک فایل، دستگاهی که به‌موقع آماده شده می‌تواند از هر مسیری که هنوز باز است
استفاده کند.

## در بسته چه هست

۱. **همین حالا آماده شوید.** فهرست آمادگی برای هر نوع دستگاه (اندروید، آیفون و آیپد، ویندوز و مک)، با برنامه‌هایی که
باید تا اینترنت باز است نصب شوند و بر اساس خط‌های همین بسته انتخاب شده‌اند: v2rayNG و v2rayN برای خط‌های معمولی و
تونل‌های XDNS و پینگ؛ Hiddify برای خط‌های معمولی، رله، CDN و SSH، و Streisand روی آیفون برای همین‌ها جز SSH؛ SlipNet
برای تونل‌های dnstt، Slipstream و VayDNS، فقط از گیت‌هاب یا کانال تلگرام خودش؛ DNSTT.XYZ برای تونل‌های باز؛ AmneziaVPN
برای فایل‌های `.conf`؛ OpenVPN Connect برای فایل‌های `.ovpn`. روی همهٔ دستگاه‌ها Psiphon هم هست، و Orbot (گوشی) یا
Tor Browser (رایانه). بعد: خط‌ها را وارد کنید و هر کدام را یک بار امتحان کنید، به‌روزرسانی و پشتیبان‌گیری خودکار را
خاموش کنید و یک نسخه از فایل را روی دستگاه دیگری نگه دارید.

۲. **هنگام قطعی.** دسته‌های بخش ۳ را به ترتیب امتحان کنید: هر خط حداکثر ۳ بار، با یک دقیقه فاصله؛ وقتی اولین خط یک
دسته ۳ بار وصل نشد، سراغ دستهٔ بعدی بروید (خط‌های یک دسته معمولاً با هم از کار می‌افتند). اگر هیچ سایت خارجی باز
نمی‌شود، مستقیم سراغ تونل‌های DNS بروید. هر بار فقط یک دستگاه و یک برنامه، و هرگز «تست همه» یا «Real delay» برنامه،
که هم‌زمان به همهٔ خط‌ها وصل می‌شود. منتظر سرعت کم باشید: تونل‌های DNS و پینگ برای پیام و متن‌اند، نه ویدیو، تماس
تصویری یا دانلود؛ دانلود خودکار عکس و ویدیو را در پیام‌رسان‌ها خاموش کنید. اشتراک را در برنامه‌ها به‌روز نکنید. وقتی
اینترنت برگشت، بستهٔ تازه بگیرید.

۳. **خط‌ها، به ترتیب امتحان.** هر نوع مسیر در دستهٔ خودش، بهترین خط‌ها برای شبکهٔ کاربر اول:

| دسته | چه چیزی | حداکثر |
| --- | --- | --- |
| خط‌های روزمره | دو خطی که این هفته روی شبکهٔ کاربر بهتر کار کرده‌اند (همان رتبه‌بندی صفحهٔ کاربر)، با برچسب «شاید در قطعی کار نکند» | ۲ |
| از راه رله | کپی‌های رله | ۴ |
| از راه CDN | کپی‌ها روی نام‌های CDN و آی‌پی‌های تمیز (نه نام‌های دیگر خود سرور) | ۴ |
| تونل‌های DNS | XDNS، dnstt، Slipstream و VayDNS | ۶ |
| تونل پینگ | xICMP | ۲ |

هر خط این‌ها را دارد: لینکش در یک کادر متنی (بدون جاوااسکریپت هم قابل انتخاب)، دکمهٔ کپی، کد QR اگر لینک در یک کد جا
شود، مشخصاتی که برنامهٔ بدون لینک باید دستی بگیرد (برای تونل DNS باز، SSH یا OpenVPN)، و برای خط‌های `.conf` و `.ovpn`
لینکی که خود فایل را ذخیره می‌کند؛ فایل داخل بسته است. تا وقتی پنل شبکهٔ کاربر را نمی‌شناسد، خط‌های روزمره دو تا از
خط‌های همیشگی او هستند. اگر سرویس هیچ مسیر مخصوص قطعی نداشته باشد، بسته صریح همین را می‌گوید و به Psiphon و Tor ارجاع
می‌دهد.

۴. **Psiphon و Tor، جدا از اشتراک.** Psiphon با ایمیل (یک پیام خالی به `get@psiphon3.com` برای اندروید و ویندوز؛ پاسخ
از `noreply@psiphon3.com` می‌آید) یا از App Store، با این توضیح که Psiphon Conduit مال خود Psiphon است و از مسیرهای
سرویس نیست. Tor Browser؛ GetTor وقتی سایت Tor بسته است (`@GetTor_Bot` در تلگرام و `gettor@torproject.org`) و نسخهٔ
دیگر سایت روی `tor.eff.org`؛ Orbot برای گوشی و Onion Browser روی آیفون؛ و پل‌ها: Snowflake داخل Tor Browser هست و پل
WebTunnel یا obfs4 را از `@GetBridgesBot`، `bridges.torproject.org` یا با ایمیل از Gmail یا Riseup به
`bridges@torproject.org` می‌گیرند.

بالای فایل آمده که این فایل کلید اشتراک است، کی ساخته شده، اشتراک کی تمام می‌شود و چقدر حجم مانده، و چطور پاکش کنند.

## آفلاین و خصوصی از پایه

- **یک فایل، بدون چیزی برای بارگیری.** فونت (فقط فونت‌های سیستم)، تصویر و اسکریپت بیرونی ندارد. کدهای QR به‌صورت SVG
  داخل فایل‌اند و فایل‌های `.conf` و `.ovpn` لینک‌های `data:` داخل همان فایل. بسته‌ای با پنج یا شش خط ۱۳۰ تا ۱۵۵ کیلوبایت
  است و فشرده‌شده ۳۰ تا ۳۵ کیلوبایت فرستاده می‌شود.
- **هیچ چیز از شبکه بارگیری نمی‌شود.** یک Content-Security-Policy داخل فایل (`default-src 'none'`) هر درخواستی را
  می‌بندد و فقط استایل و اسکریپت خود فایل را با هش SHA-256 آن‌ها اجرا می‌کند. لینک‌ها (دانلود برنامه‌ها، Psiphon و
  Tor) فقط با لمس کاربر باز می‌شوند.
- **بدون جاوااسکریپت هم کار می‌کند.** بعضی نمایشگرها (مثل پیش‌نمایش Files در iOS) اسکریپت اجرا نمی‌کنند: لینک‌ها متن
  قابل انتخاب‌اند و هر خط یک بلوک `<details>`؛ تنها اسکریپت، دکمه‌های کپی است.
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
- Psiphon و Tor هم شاید در قطعی کامل کار نکنند و بسته همین را می‌گوید.
- ربات بسته را به زبان خودش می‌فرستد، نه به زبان صفحهٔ هر کاربر.

تست‌ها: `internal/server/emergency_test.go` (چیزی برای بارگیری نیست، هش‌های policy، ترتیب دسته‌ها، فارسی و انگلیسی،
کاربر قطع‌شده، تنظیمات) و `internal/bot/pack_test.go`. بسته در Chromium با شبکهٔ خاموش هم باز شد: فقط یک درخواست (خود
فایل)، بدون خطای policy، استایل و اسکریپتش اجرا شد و دکمه‌های کپی کار کردند.
