# Server clocks

Dunvex keeps the clock right on every server it runs on: the panel, each node and each relay, also where NTP cannot
get through.

A clock that is off loses connections. TLS fails once the certificates look expired or not yet valid; Dvx, Nox, Velox,
VMess and the Bridge refuse a handshake more than two minutes off; Mieru refuses some connections from two minutes and
all of them from four; Shadowsocks 2022 refuses past 30 seconds and the Telegram proxy (MTProto) past five. REALITY has
no time limit as Dunvex sets it up, so its lines keep working while a clock is off. NTP (UDP port 123) is blocked by
some providers and in some countries, and inside a country during a shutdown, so a server can drift with nothing to fix
it. Dunvex does it itself, from the time HTTPS sites give, the way `htpdate` does, with nothing to install.

## Never against NTP

- **It watches first.** Once a minute Dunvex reads the kernel's view of the clock (`adjtimex`; the same test
  `timedatectl` makes: synchronized while the kernel's error bound is under 16 seconds). While a time daemon
  (systemd-timesyncd, chrony, ntpd) keeps the clock synchronized, Dunvex does nothing but report "kept by NTP".
- **It waits.** When the clock is not synchronized, Dunvex gives the time daemon 10 minutes first. A server that has
  been up longer than that and is still not synchronized is not about to be, so there it acts at once.
- **It steps aside.** It leaves alone a clock another program is correcting (an `adjtime` slew running, or the kernel
  still correcting for a daemon), and drops a reading when NTP got through or someone set the clock while it was
  reading the sites.
- **One per machine.** When a panel and a node, or two nodes, share a server, only one of them corrects its clock
  (a lock in `/run`); the others show what it found.

## How it reads the time

- **Four sites** abroad: `www.google.com`, `www.cloudflare.com`, `www.microsoft.com` and `www.apple.com`. Plain HTTPS
  `HEAD` requests with the certificates checked, no proxy and no cache: an answer a cache kept (`Age`) is refused.
- **Below a second.** A `Date` header has whole seconds only. Dunvex times each request so the site's second turns at
  a known point and narrows the site's offset to about its round trip, in up to eight requests.
- **The sites must agree.** It takes the median of the sites, drops any more than half a second (and its own margin)
  away from it, and needs at least two that agree and more than half of those that answered. A correction of more
  than an hour needs three.
- **How often.** Every 30 minutes while it keeps the clock. After a failed reading it tries again in 5 minutes, then
  10, 20, up to 30.

## How it corrects

| Off by | What Dunvex does |
| --- | --- |
| up to 50 ms (beyond the reading's margin) | nothing |
| up to half a second | **slews** it: the kernel moves the clock 0.5 ms a second, so it never jumps or runs backwards |
| more | **steps** it at once (`ADJ_SETOFFSET`, inside the kernel) |

Each correction goes to the service's log (`journalctl -u dunvex`) and to the panel's event log.

## In a shutdown

When the sites abroad do not answer, or do not agree, Dunvex asks the country's own sites as well: the domestic
sites of the country's profile ([COUNTRIES.md](COUNTRIES.md)), the same ones a relay's network watch uses. The panel
then shows "kept by Dunvex from the country's own sites". A relay's country is the one set on the relay, else the
one its address is in; the panel's own and a node's, the one its address is in. A server keeps the list the panel
sent it last, so it still has it when a shutdown cuts it off from the panel.

## When it cannot

It never guesses. When it cannot read the time or set the clock, it says why:

| Problem | What it means | What to do |
| --- | --- | --- |
| The sites' certificates look expired or not yet valid | The clock is so far off (hours, days, years) that TLS fails, so the time cannot be read safely | Set the time once by hand (`date -u -s 'YYYY-MM-DD HH:MM:SS'`); Dunvex keeps it from then on |
| No time site answers | The server reaches none of them (abroad nor at home) | Check that the server can make HTTPS connections out |
| Too few sites answer, or they disagree | Not enough to be sure | It tries again later on its own |
| Not allowed to set the clock | A container without `CAP_SYS_TIME`, or not run as root | Give it the capability, or keep the clock on the host |
| The kernel refused the call | `adjtimex` failed for another reason | The detail shows the kernel's error; it tries again on its own |

## In the panel

- **Servers:** each server's card shows its clock: how far off it is and where its time comes from (NTP, Dunvex from
  HTTPS sites, or nothing). A clock that is off gets a **Clock** badge and a warning that says what is wrong. The
  panel's own clock is on its card and on the Overview's **Server health**.
- **Thresholds:** a warning from 2 seconds off; bad from 30 seconds, or when TLS fails; a warning too for a clock that
  nothing keeps (NTP is not synchronized, and Dunvex cannot check it or is turned off). The server grades its own clock
  (`level` below), so the panel and the apps show the same grade.
- **Event log:** a correction, a clock going wrong, and the clock right again, once each.
- **Off:** Settings › Server › *Keep the servers' clocks right* (on by default) turns it off on every server: Dunvex
  then only watches and shows the clocks. On one machine only, put `DUNVEX_CLOCK=off` in the service's environment
  (`systemctl edit dunvex`, then `[Service]` and `Environment=DUNVEX_CLOCK=off`).

## From the shell

`dunvex clock` shows what the kernel says, whether NTP answers, what the running service found, and what the HTTPS
sites say now. It changes nothing.

The installer says it once: when NTP is not synchronized after the install and UDP port 123 gets no answer, it notes
that Dunvex keeps the clock itself. It installs nothing for it.

## In the API

The Overview (`GET /overview`) has `clock`, and each server's status on the Servers page (`GET /nodes`) has
`status.clock`:

| Field | |
| --- | --- |
| `source` | `ntp`, `dunvex-https`, `unsynced` or `unknown` (the system cannot say) |
| `level` | `""` fine (or cannot say), `warn`, or `bad` (connections fail) |
| `known`, `offset_ms`, `margin_ms` | how far the clock is behind true time (negative: ahead), ± how sure |
| `checked_at`, `sites`, `domestic` | the last reading that worked (unix ms), how many sites agreed, whether they were the country's own |
| `adjusted_at`, `adjust_ms`, `stepped`, `adjusts` | the last correction (unix ms), its size, whether it stepped, and how many since the start |
| `waiting`, `off` | NTP still gets its chance; clock keeping is turned off |
| `problem`, `detail` | `tls_clock`, `unreachable`, `too_few`, `disagree`, `permission` or `kernel`, and the error behind it |

A phone whose clock is off fails the same way: its date and time should be set automatically. WireGuard and AmneziaWG
also refuse a device whose clock was set back after a handshake, until its clock passes that handshake's time again or
WireGuard restarts on the server. The emergency pack tells users to set the clock automatically, or by hand from a clock
they trust when it cannot set itself in a shutdown ([EMERGENCY.md](EMERGENCY.md)).

---

# ساعت سرورها

Dunvex ساعت همهٔ سرورهایی را که رویشان اجرا می‌شود درست نگه می‌دارد: پنل، هر سرور و هر رله، حتی جایی که NTP راه ندارد.

ساعت نادرست اتصال‌ها را می‌اندازد. TLS وقتی گواهی‌ها منقضی یا هنوز نامعتبر به نظر برسند از کار می‌افتد؛ Dvx، Nox،
Velox، VMess و پل دست‌دادنی را که بیش از دو دقیقه اختلاف داشته باشد رد می‌کنند؛ Mieru بعضی از اتصال‌ها را از دو دقیقه و
همه را از چهار دقیقه به بالا رد می‌کند؛ Shadowsocks 2022 از سی ثانیه و پراکسی تلگرام (MTProto) از پنج ثانیه به بالا.
REALITY آن‌طور که Dunvex تنظیمش می‌کند محدودیت زمانی ندارد، پس خط‌هایش با ساعت نادرست هم کار می‌کنند. بعضی دیتاسنترها و
بعضی کشورها NTP (پورت UDP شمارهٔ ۱۲۳) را می‌بندند و در قطعی اینترنت داخل کشور هم بسته است، پس ساعت سرور ممکن است
بی‌آن‌که چیزی درستش کند جابه‌جا شود. Dunvex این کار را خودش می‌کند، از روی زمانی که سایت‌های HTTPS می‌دهند (مثل
`htpdate`) و بی‌آن‌که چیزی نصب شود.

## هرگز در برابر NTP

- **اول فقط نگاه می‌کند.** Dunvex هر دقیقه وضعیت ساعت را از هسته می‌خواند (`adjtimex`؛ همان آزمونی که `timedatectl`
  می‌کند: تا وقتی کران خطای هسته زیر ۱۶ ثانیه است، ساعت همگام است). تا وقتی یک سرویس زمان (systemd-timesyncd، chrony،
  ntpd) ساعت را همگام نگه می‌دارد، Dunvex کاری جز گزارش «NTP درستش نگه می‌دارد» نمی‌کند.
- **صبر می‌کند.** وقتی ساعت همگام نیست، Dunvex اول ده دقیقه به سرویس زمان فرصت می‌دهد. سروری که بیش از این روشن بوده و
  هنوز همگام نیست قرار هم نیست بشود، پس آن‌جا Dunvex بی‌درنگ دست به کار می‌شود.
- **کنار می‌کشد.** به ساعتی که برنامهٔ دیگری دارد درستش می‌کند دست نمی‌زند (وقتی تنظیم تدریجی `adjtime` در جریان است یا
  هسته هنوز برای یک سرویس زمان اصلاح می‌کند) و اگر وسط خواندن سایت‌ها NTP برسد یا کسی ساعت را عوض کند، آن خوانش را دور
  می‌ریزد.
- **یکی برای هر ماشین.** وقتی پنل و یک سرور، یا دو سرور، روی یک ماشین‌اند، فقط یکی‌شان ساعت را تنظیم می‌کند (با یک قفل
  در `/run`) و بقیه همان را نشان می‌دهند که او یافته است.

## زمان را چطور می‌خواند

- **چهار سایت** خارجی: `www.google.com`، `www.cloudflare.com`، `www.microsoft.com` و `www.apple.com`. درخواست‌های سادهٔ
  HTTPS از نوع `HEAD` با بررسی گواهی، بدون پراکسی و بدون کش: پاسخی که از کش آمده باشد (`Age`) پذیرفته نمی‌شود.
- **دقیق‌تر از یک ثانیه.** سرآیند `Date` فقط ثانیهٔ کامل دارد. Dunvex زمان هر درخواست را طوری می‌چیند که ثانیهٔ سایت در
  نقطه‌ای معلوم عوض شود و اختلاف هر سایت را با حداکثر هشت درخواست تا حدود زمان رفت‌وبرگشت تنگ می‌کند.
- **سایت‌ها باید هم‌نظر باشند.** میانهٔ سایت‌ها را می‌گیرد، هر سایتی را که بیش از نیم ثانیه (به‌اضافهٔ حاشیهٔ خطای
  خودش) با میانه فاصله دارد کنار می‌گذارد و دست‌کم دو سایت هم‌نظر می‌خواهد که بیش از نیمی از جواب‌دهنده‌ها باشند. اصلاح
  بیش از یک ساعت سه سایت هم‌نظر لازم دارد.
- **هر چند وقت.** تا وقتی ساعت را نگه می‌دارد هر سی دقیقه. بعد از خوانشی که نشد، پنج دقیقهٔ بعد دوباره، بعد ده، بیست، تا
  سی دقیقه.

## چطور درستش می‌کند

| اختلاف | Dunvex چه می‌کند |
| --- | --- |
| تا ۵۰ میلی‌ثانیه (بیش از حاشیهٔ خطای خوانش) | هیچ |
| تا نیم ثانیه | **تدریجی** تنظیمش می‌کند: هسته ساعت را ثانیه‌ای نیم میلی‌ثانیه جابه‌جا می‌کند، پس ساعت هرگز نمی‌پرد و عقب نمی‌رود |
| بیشتر | یک‌باره **می‌پراند** (`ADJ_SETOFFSET`، درون هسته) |

هر اصلاح در لاگ سرویس (`journalctl -u dunvex`) و در رویدادهای پنل ثبت می‌شود.

## در قطعی اینترنت

وقتی سایت‌های خارجی جواب ندهند یا با هم نخوانند، Dunvex از سایت‌های خود کشور هم می‌پرسد: سایت‌های داخلی پروفایل آن
کشور ([COUNTRIES.md](COUNTRIES.md))، همان‌هایی که پایش شبکهٔ رله به کار می‌برد. آن‌وقت پنل می‌نویسد «Dunvex از روی
سایت‌های داخل کشور درستش نگه می‌دارد». کشور رله همانی است که روی رله گذاشته شده و اگر نه، کشوری که آدرسش در آن است؛
کشور پنل و هر سرور، کشوری که آدرسش در آن است. هر سرور آخرین فهرستی را که پنل فرستاده نگه می‌دارد، پس وقتی قطعی آن را
از پنل جدا می‌کند هم فهرست را دارد.

## وقتی نمی‌تواند

هرگز حدس نمی‌زند. وقتی نتواند زمان را بخواند یا ساعت را تنظیم کند، می‌گوید چرا:

| مشکل | یعنی | چه باید کرد |
| --- | --- | --- |
| گواهی سایت‌ها منقضی یا هنوز نامعتبر به نظر می‌رسد | ساعت آن‌قدر جابه‌جاست (ساعت‌ها، روزها، سال‌ها) که TLS می‌افتد و زمان را نمی‌شود امن خواند | یک بار ساعت را دستی تنظیم کنید (`date -u -s 'YYYY-MM-DD HH:MM:SS'`)؛ از آن به بعد Dunvex نگهش می‌دارد |
| هیچ سایت زمانی جواب نمی‌دهد | سرور به هیچ‌کدام (نه خارجی، نه داخلی) نمی‌رسد | ببینید سرور می‌تواند اتصال HTTPS به بیرون بزند |
| سایت‌های کمی جواب می‌دهند یا با هم نمی‌خوانند | برای اطمینان کافی نیست | بعداً خودش دوباره امتحان می‌کند |
| اجازهٔ تنظیم ساعت را ندارد | کانتینری بدون `CAP_SYS_TIME`، یا اجرا نه با root | این دسترسی را بدهید، یا ساعت را روی میزبان نگه دارید |
| هسته درخواست را رد کرد | `adjtimex` به دلیل دیگری شکست خورد | جزئیات، خطای هسته را نشان می‌دهد؛ خودش دوباره امتحان می‌کند |

## در پنل

- **سرورها:** کارت هر سرور ساعتش را نشان می‌دهد: چقدر اختلاف دارد و زمانش از کجا می‌آید (NTP، Dunvex از روی سایت‌های
  HTTPS، یا هیچ). ساعتی که جابه‌جاست نشان **ساعت** و هشداری می‌گیرد که می‌گوید چه چیزی درست نیست. ساعت خود پنل روی
  کارت خودش و در «سلامت سرور» صفحهٔ نمای کلی است.
- **آستانه‌ها:** هشدار از دو ثانیه اختلاف؛ وضعیت بد از سی ثانیه یا وقتی TLS بیفتد؛ و هشدار برای ساعتی که چیزی درستش
  نگه نمی‌دارد (NTP همگام نیست و Dunvex هم نمی‌تواند بسنجدش یا خاموش است). خود سرور ساعتش را درجه‌بندی می‌کند (`level`
  در پایین)، پس پنل و برنامه‌ها یک درجه را نشان می‌دهند.
- **رویدادها:** هر اصلاح، جابه‌جا شدن ساعت و درست شدن دوباره‌اش، هر کدام یک بار.
- **خاموش کردن:** تنظیمات › سرور › *ساعت سرورها را درست نگه دار* (پیش‌فرض روشن) آن را روی همهٔ سرورها خاموش می‌کند؛
  آن‌وقت Dunvex فقط ساعت‌ها را می‌پاید و نشان می‌دهد. برای فقط یک ماشین، `DUNVEX_CLOCK=off` را در محیط سرویس بگذارید
  (`systemctl edit dunvex`، بعد `[Service]` و `Environment=DUNVEX_CLOCK=off`).

## از خط فرمان

`dunvex clock` نشان می‌دهد هسته چه می‌گوید، NTP جواب می‌دهد یا نه، سرویس در حال اجرا چه یافته و سایت‌های HTTPS همین حالا
چه می‌گویند. چیزی را عوض نمی‌کند.

نصب‌کننده یک بار می‌گوید: اگر بعد از نصب NTP همگام نباشد و پورت UDP شمارهٔ ۱۲۳ جوابی نگیرد، یادآوری می‌کند که Dunvex
خودش ساعت را نگه می‌دارد. برای این کار چیزی نصب نمی‌کند.

## در API

نمای کلی (`GET /overview`) فیلد `clock` دارد و وضعیت هر سرور در صفحهٔ سرورها (`GET /nodes`) فیلد `status.clock`؛
فیلدها همان‌هایی‌اند که در جدول بخش انگلیسی آمده است.

گوشی‌ای که ساعتش جابه‌جاست هم همین‌طور وصل نمی‌شود: تاریخ و ساعت گوشی باید روی خودکار باشد. WireGuard و AmneziaWG
دستگاهی را هم که ساعتش بعد از یک دست‌دادن عقب کشیده شده رد می‌کنند، تا وقتی ساعتش دوباره از زمان آن دست‌دادن بگذرد یا
WireGuard روی سرور دوباره راه بیفتد. بستهٔ اضطراری به کاربران می‌گوید ساعت را روی خودکار بگذارند، یا اگر در قطعی خودش
تنظیم نمی‌شود، دستی و از روی ساعتی که به آن اطمینان دارند تنظیمش کنند ([EMERGENCY.md](EMERGENCY.md)).
