# Updates that take themselves back

**Every night at 4 o'clock, in the owner's time zone, the panel brings itself and all its servers to the newest release.
This is always on: there is no switch for it, neither in the panel nor in the settings of a server.** Filters change
from one day to the next, and a server that stays on an old version stops getting through sooner or later. Whoever does
not want to wait presses **Update now** on the Servers page. It does the same, at once.

**v1.46.2 and older do not do this yet.** Their owner presses the update button one last time, and from then on it
goes by itself.

## What gets installed

- **Only what Dunvex signed.** Every release has a list of its files with their SHA-256 (`RELEASE-LIST.txt`), signed
  on the maker's own computer with a key that GitHub never sees. Before he signs he builds the release there once more,
  from his own source, and he signs only when GitHub has published the same programs, to the byte. The panel, the
  servers and the SSH menu have the public key built in and install nothing that the list does not name. Somebody who
  got hold of the GitHub account can publish files that no server installs, and he can delay a release. He cannot hand a
  program to a server that runs Dunvex. GitHub's own SHA-256 of each file has to match as well.
- **Never an older version** than the one that runs.
- **A release can be taken back.** Without its signature a release does not exist for any server, so whoever has not
  installed it yet will not.
- **The same cores for the same release.** `scripts/cores.lock` names every core with its version and SHA-256, and an
  update brings each server to them. `BUILD-MANIFEST.txt` says what a release was built from.

## How it goes

1. **Before.** As soon as the panel sees a new release it fetches it, checks it, runs it once beside the one in use and
   has it get its cores ready. Nobody notices.
2. **At four.** A backup, the new program and a restart. That takes a few seconds, and connections come back by
   themselves. A backup, a restore or an import under way is waited for. The clock is the one of **Users' time zone** in
   the settings, or where none is chosen, that of the country the panel serves.
3. **The new version proves itself.** It has three starts to come up. Then the database, the panel's port, the cores
   and the configs that answered before have to answer again, within six minutes. Else the version before it comes back,
   and with it the cores it ran with. No night tries that version on this server again: the next one is installed by
   itself, and **Update now** still takes this one.
4. **The other servers follow.** One of them goes first, alone. Once it has proved itself the others follow, three at a
   time, and the relays inside a country go last, one after another. Where the first one fails, the others keep the
   version they have. A server that cannot be reached gets the new version the next night.

What is not done by seven o'clock waits for the next night, and so does a night the server was off. Nothing is made up
by day.

**Where GitHub is blocked** the panel goes through WARP, or one of its servers abroad fetches the files and passes them
on. Whoever brings them, only the signature counts. The other servers get the program from the panel and fetch their
cores themselves. A core that does not arrive stays as it is.

## What you see of it

The Servers page and the SSH menu name the newer version soon after it is out. Afterwards one line in the events and in
the Telegram bot says what went where, or what failed and why.

## By hand

`dunvex update` and **Update Dunvex** in the SSH menu update the server they run on, also while the panel is down. The
other servers follow the next night.

To go back: `systemctl stop dunvex && cp /usr/local/bin/dunvex.previous /usr/local/bin/dunvex && systemctl start dunvex`.
The next night brings the newest release again.

---

# به‌روزرسانی‌ای که خودش برمی‌گردد

**پنل هر شب ساعت ۴ بامداد به وقت مالک، خودش و همه سرورهایش را به آخرین نسخه می‌رساند. این کار همیشه روشن است و نه در
پنل و نه در تنظیمات سرور گزینه‌ای برای خاموش کردنش نیست.** فیلترینگ روز به روز عوض می‌شود و سروری که روی نسخه قدیمی بماند
دیر یا زود از دسترس کاربرانش خارج می‌شود. اگر نمی‌خواهید تا شب صبر کنید، در صفحه سرورها دکمه **به‌روزرسانی اکنون** را بزنید.
همان کار همان لحظه انجام می‌شود.

**نسخه ۱٫۴۶٫۲ و قدیمی‌تر هنوز این کار را نمی‌کنند.** مالک آن‌ها برای آخرین بار دکمه به‌روزرسانی را می‌زند و از آن به بعد همه
چیز خودکار است.

## چه چیزی نصب می‌شود

- **فقط چیزی که Dunvex امضا کرده است.** هر نسخه فهرستی از فایل‌هایش با SHA-256 هر کدام دارد (`RELEASE-LIST.txt`). این فهرست
  روی کامپیوتر سازنده امضا می‌شود، با کلیدی که هیچ وقت به گیت‌هاب نمی‌رود. سازنده پیش از امضا همان نسخه را از کد خودش روی
  کامپیوتر خودش دوباره می‌سازد و فقط وقتی امضا می‌کند که برنامه‌های روی گیت‌هاب بایت به بایت همان باشند. پنل، سرورها و منوی
  SSH کلید عمومی را در خود دارند و چیزی را که در فهرست نیست نصب نمی‌کنند. کسی که به حساب گیت‌هاب دست پیدا کند می‌تواند فایلی
  منتشر کند که هیچ سروری نصبش نمی‌کند، یا یک نسخه را عقب بیندازد. ولی نمی‌تواند به سروری که Dunvex دارد برنامه‌ای بدهد.
  SHA-256 خود گیت‌هاب هم باید برای هر فایل بخواند.
- **هیچ وقت نسخه‌ای قدیمی‌تر** از نسخه‌ای که کار می‌کند نصب نمی‌شود.
- **پس گرفتن یک نسخه شدنی است.** نسخه بدون امضا برای هیچ سروری وجود ندارد، پس هر سروری که هنوز نصبش نکرده دیگر نصبش نمی‌کند.
- **هر نسخه هسته‌های خودش را دارد.** `scripts/cores.lock` نسخه و SHA-256 هر هسته را مشخص می‌کند و به‌روزرسانی هر سرور را به
  همان‌ها می‌رساند. `BUILD-MANIFEST.txt` می‌گوید هر نسخه از چه ساخته شده است.

## روند کار

1. **پیش از ساعت چهار.** پنل همین که نسخه تازه را ببیند آن را می‌گیرد، بررسی می‌کند، یک بار کنار نسخه فعلی اجرا می‌کند و
   هسته‌هایش را آماده می‌کند. کسی متوجه نمی‌شود.
2. **ساعت چهار.** یک پشتیبان گرفته می‌شود، برنامه عوض می‌شود و پنل دوباره راه می‌افتد. این کار چند ثانیه طول می‌کشد و
   اتصال‌ها خودشان برمی‌گردند. اگر پشتیبان‌گیری، بازگردانی یا انتقال کاربران در جریان باشد، پنل صبر می‌کند تا تمام شود.
   ساعت از گزینه **منطقه زمانی کاربران** در تنظیمات می‌آید و اگر خالی باشد ساعت کشوری است که پنل برایش کار می‌کند.
3. **نسخه تازه خودش را ثابت می‌کند.** سه بار فرصت دارد بالا بیاید. بعد دیتابیس، پورت پنل، هسته‌ها و کانفیگ‌هایی که پیش از آن
   جواب می‌دادند باید تا شش دقیقه دوباره جواب بدهند. اگر نشد، نسخه قبلی با هسته‌های خودش برمی‌گردد. شب‌های بعد آن نسخه روی این
   سرور دوباره امتحان نمی‌شود. نسخه بعدی خودکار نصب می‌شود و دکمه **به‌روزرسانی اکنون** همین نسخه را هم نصب می‌کند.
4. **سرورهای دیگر.** اول فقط یک سرور به‌روز می‌شود. وقتی خودش را ثابت کرد بقیه سه تا سه تا به‌روز می‌شوند و رله‌های داخل کشور آخر
   از همه، یکی پس از دیگری. اگر سرور اول موفق نشود، بقیه روی همان نسخه‌ای که دارند می‌مانند. سروری که در دسترس نباشد شب بعد
   به‌روز می‌شود.

هر کاری که تا ساعت هفت تمام نشود به شب بعد می‌ماند. اگر سرور آن شب خاموش بوده باشد هم همین‌طور است. در روز چیزی جبران
نمی‌شود.

**جایی که گیت‌هاب بسته است** پنل از WARP می‌گذرد یا یکی از سرورهای خارج فایل‌ها را می‌گیرد و به پنل می‌دهد. فایل از هر راهی
بیاید فقط امضا اعتبار دارد. سرورهای دیگر برنامه را از خود پنل می‌گیرند و هسته‌هایشان را خودشان دانلود می‌کنند. هسته‌ای که
دانلود نشود عوض نمی‌شود.

## چه می‌بینید

صفحه سرورها و منوی SSH کمی بعد از آمدن نسخه تازه نامش را نشان می‌دهند. بعد از کار هم یک خط در رویدادها و در ربات تلگرام می‌گوید
کدام نسخه روی کدام سرورها نصب شد یا چه چیزی انجام نشد و چرا.

## به‌روزرسانی دستی

دستور `dunvex update` و گزینه **Update Dunvex** در منوی SSH همان سرور را به‌روز می‌کنند، حتی وقتی پنل خاموش است. سرورهای
دیگر شب بعد به‌روز می‌شوند.

برای برگشت به نسخه قبلی این دستور را روی سرور اجرا کنید:

```bash
systemctl stop dunvex && cp /usr/local/bin/dunvex.previous /usr/local/bin/dunvex && systemctl start dunvex
```

شب بعد دوباره آخرین نسخه نصب می‌شود.
