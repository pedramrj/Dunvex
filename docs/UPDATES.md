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
3. **The new version proves itself.** It has three starts to come up; a restart that somebody asks for is not counted.
   Then the database, the panel's port, the cores and the configs that answered before have to answer again, within six
   minutes. A config counts against the version only when it fails twice, a minute apart, and one that leads over
   somebody else (a CDN, a relay, a Bridge, WARP, an entry network) never does by itself. Else the version before it
   comes back, and with it the cores it ran with. No night tries that version on this server again: the next one is
   installed by itself, and **Update now** still takes this one. Until it has proved itself, `dunvex update`, the SSH
   menu and the button say so and change nothing.
4. **The other servers follow.** One of them goes first, alone. Once it has proved itself the others follow, three at a
   time, and the relays inside a country go last, one after another. A server that the version does not get to is named
   with the reason, the next one takes its place, and the night after it comes last. The others keep the version they
   have only when the new one was installed on that first server, or on a relay, and did not prove itself there. A
   server that cannot be reached gets the new version the next night.

The night ends at seven, for the servers too. Whoever is left is named once and gets the new version the next night, and
so does a server that was off. Nothing is made up by day. A panel that goes off in the middle of it goes on where it was
as soon as it runs again.

**Room on the disk.** Before anything is written, a server looks whether the new program, a copy of the one in use and
the backup fit on its disk, with 100 MB to spare. Where they do not, nothing changes there, the line of that night says
so, and the next night tries again.

**Where GitHub is blocked** the panel goes through WARP, or its servers abroad fetch the files and pass them on. It asks
on every way what the newest release is, and the highest one with a valid signature counts, so an old answer from one
server holds nobody up. Where no way leads to GitHub the panel says so once, without a sound. After a week it says it
with one, and then once a week: turn on WARP or add a server abroad.

The other servers get the program from the panel and fetch their cores themselves. A core that does not arrive stays as
it is. The server tries again every night, and its card on the Servers page says which core is still the old one.

## What you see of it

The Servers page and the SSH menu name the newer version soon after it is out. Afterwards one line in the events and in
the Telegram bot says what went where and which cores are new, or what failed and why. A night in which nothing went
wrong is told without a sound.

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
3. **نسخه تازه خودش را ثابت می‌کند.** سه بار فرصت دارد بالا بیاید. اگر خودتان سرور یا پنل را دوباره راه بیندازید، حساب
   نمی‌شود. بعد دیتابیس، پورت پنل، هسته‌ها و کانفیگ‌هایی که پیش از آن جواب می‌دادند باید تا شش دقیقه دوباره جواب بدهند. یک
   کانفیگ فقط وقتی به پای نسخه تازه نوشته می‌شود که دو بار با یک دقیقه فاصله جواب ندهد. کانفیگی که از راه دیگری می‌گذرد (CDN،
   رله، Bridge، WARP یا شبکه ورودی) به تنهایی هیچ وقت حساب نمی‌شود. اگر نسخه تازه خودش را ثابت نکند، نسخه قبلی با هسته‌های
   خودش برمی‌گردد. شب‌های بعد آن نسخه روی این سرور دوباره امتحان نمی‌شود. نسخه بعدی خودکار نصب می‌شود و دکمه
   **به‌روزرسانی اکنون** همین نسخه را هم نصب می‌کند. تا وقتی امتحان تمام نشده، دستور `dunvex update`، منوی SSH و دکمه پنل
   همین را می‌گویند و چیزی را عوض نمی‌کنند.
4. **سرورهای دیگر.** اول فقط یک سرور به‌روز می‌شود. وقتی خودش را ثابت کرد بقیه سه تا سه تا به‌روز می‌شوند و رله‌های داخل کشور آخر
   از همه، یکی پس از دیگری. اگر نسخه تازه به سروری نرسد، نام آن سرور با دلیلش گفته می‌شود، سرور بعدی جایش را می‌گیرد و خودش
   شب بعد آخر از همه نوبت دارد. فقط وقتی نسخه تازه روی همان سرور اول یا روی یک رله نصب شود و خودش را آنجا ثابت نکند،
   بقیه روی نسخه‌ای که دارند می‌مانند. سروری که در دسترس نباشد شب بعد به‌روز می‌شود.

کار شبانه ساعت هفت تمام می‌شود، برای سرورهای دیگر هم. نام سروری که مانده باشد یک بار گفته می‌شود و شب بعد به‌روز می‌شود. سروری
که آن شب خاموش بوده باشد هم همین‌طور. در روز چیزی جبران نمی‌شود. اگر پنل وسط کار خاموش شود، همین که دوباره روشن شد از همان‌جا
ادامه می‌دهد.

**جای خالی روی دیسک.** هر سرور پیش از هر کاری نگاه می‌کند که برنامه تازه، یک کپی از برنامه فعلی و پشتیبان روی دیسکش جا بشود و
۱۰۰ مگابایت هم خالی بماند. اگر جا نباشد، روی آن سرور چیزی عوض نمی‌شود، خبر همان شب این را می‌گوید و شب بعد دوباره امتحان می‌شود.

**جایی که گیت‌هاب بسته است** پنل از WARP می‌گذرد یا سرورهای خارج فایل‌ها را می‌گیرند و به پنل می‌دهند. پنل آخرین نسخه را از همه
راه‌ها می‌پرسد و بالاترین نسخه‌ای را قبول می‌کند که امضایش درست باشد. پس جواب قدیمی یک سرور کسی را عقب نگه نمی‌دارد. اگر هیچ
راهی به گیت‌هاب نباشد، پنل یک بار بی‌صدا خبر می‌دهد. بعد از یک هفته با صدا خبر می‌دهد و از آن به بعد هفته‌ای یک بار. در این
حالت WARP را روشن کنید یا یک سرور خارج از کشور اضافه کنید.

سرورهای دیگر برنامه را از خود پنل می‌گیرند و هسته‌هایشان را خودشان دانلود می‌کنند. هسته‌ای که دانلود نشود عوض نمی‌شود. سرور هر
شب دوباره امتحان می‌کند و کارت آن در صفحه سرورها می‌گوید کدام هسته هنوز قدیمی است.

## چه می‌بینید

صفحه سرورها و منوی SSH کمی بعد از آمدن نسخه تازه نامش را نشان می‌دهند. بعد از کار هم یک خط در رویدادها و در ربات تلگرام می‌گوید
کدام نسخه روی کدام سرورها نصب شد و کدام هسته‌ها تازه‌اند، یا چه چیزی انجام نشد و چرا. اگر آن شب مشکلی نبوده باشد، این خبر بی‌صدا
می‌آید.

## به‌روزرسانی دستی

دستور `dunvex update` و گزینه **Update Dunvex** در منوی SSH همان سرور را به‌روز می‌کنند، حتی وقتی پنل خاموش است. سرورهای
دیگر شب بعد به‌روز می‌شوند.

برای برگشت به نسخه قبلی این دستور را روی سرور اجرا کنید:

```bash
systemctl stop dunvex && cp /usr/local/bin/dunvex.previous /usr/local/bin/dunvex && systemctl start dunvex
```

شب بعد دوباره آخرین نسخه نصب می‌شود.
