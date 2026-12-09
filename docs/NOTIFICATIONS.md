# Notifications to the Dunvex app

[فارسی در پایین ↓](#اعلان-به-کاربران-برنامهٔ-dunvex)

The panel sends notifications to its users' Dunvex app (Android, Windows, Linux): messages an admin writes on the
**Broadcast** page, and automatic ones the owner turns on in **Settings › App notifications**. Nothing sits in between:
no Google (Firebase), Apple, Telegram or any other service or account. The app asks the panel itself, at the same
address it refreshes the subscription from, so notifications reach users in Iran and, during a shutdown, through the
relay inside Iran.

## Sending one

On **Broadcast**, **Send through** picks the way: **Telegram** (as before), **Dunvex app**, or **Both**. Without a
Telegram bot the page still works, for the app alone.

- **Who gets it**: the same audiences as Telegram (everyone, active, running out, ended, picked users, a tag), and
  **by plan**: the users whose latest purchase was that plan. The big number on each audience is who the channel
  reaches now: for the app, the users whose app checked in during the last 30 days; for both, those with Telegram
  linked or the app. The others still get the notification if they open the app before it ends.
- **Title and text**: a tab for Persian and one for English, and **+ Another language** for Chinese, Russian, Arabic,
  Turkish, Urdu, Burmese or Turkmen (in each, a title up to 100 characters and the text up to 1000). One language is
  enough. The app shows its own language; where you wrote nothing in it, users see the English, or the first language
  you wrote when there is no English. `{name}`, `{days}` (days left) and `{data}` (data left) are filled in for each
  user, with Persian digits in Persian text.
- **When tapped**: just open it; **Renew** (the shop's renewal page for that user, or their subscription page when the
  shop is off); **Open a link** (a whole `http://` or `https://` address); **Update the app** (to the build in the
  panel's apps folder); **The 🆘 configs**; or **Show a server** (one of the panel's lines; owner and admins).
- **Priority**: low (silent, in the inbox only), normal (a regular notification) or high (with sound, above the rest).
- **When**: now, or later (up to 60 days ahead). A later one goes to whoever is in the audience at that time.
- **Ends**: never, or at a set time (up to a year). Once it ends it leaves the apps' inboxes.
- **Both**: the app gets the notification, and the Telegram bot sends the title in bold with the text under it, in the
  bot's language (**Settings › Telegram**) when you wrote that one, else in English, else in the first language you
  wrote, with the **My account** button when it is on. While another broadcast is
  being sent, the Telegram half waits and goes after it (for up to 6 hours). **Send me a test** sends the Telegram half
  to the bot's admins; the preview shows the app's side.

The preview shows the notification as a phone shows it and as the app's inbox lists it, in the language whose tab is
open, for a sample user.

**App notifications**, under the form, lists what was sent: the audience, the channel, the priority, what tapping it
does, the languages it was written in, and for each one the **recipients**, how many apps **received** it and how many
users **read** it. **Take back**
removes it from every app's inbox (and from the phone's notifications), and one not sent yet never goes; its Telegram
half stops too while it is still being sent. Resellers reach only their own users and see only their own
notifications.

## Automatic notifications

The owner turns these on in **Settings › App notifications**. The panel sends each by itself, once per event, and takes
it back when it no longer holds:

| Notification | When | Leaves the inbox | Priority | Fills in |
| --- | --- | --- | --- | --- |
| Subscription ending | N days before the subscription's time ends (3 by default, 1 to 30); not for a plan of N days or less | after a renewal | normal | `{name}` `{days}` `{data}` |
| 80% of data used | 80% of the subscription's data is used | after a renewal or a usage reset | normal | `{name}` `{days}` `{data}` |
| Data used up | the data ran out | after a renewal or a usage reset | high | `{name}` `{days}` |
| New app version | the panel's apps folder (`<home>/apps/release.json`, written by the app's release tool) holds a build newer than the user's app | once the app is updated, or a newer build takes its place | normal | `{version}` |
| Relay in shutdown mode | a relay's network switches to internet-shutdown mode: to the users who connect through it; tapping it opens the 🆘 configs when that relay has them | when the relay's network returns, or after a day | high | `{relay}` |
| New server or line | a new server or line (Reality, CDN, UDP…) is switched on: to the users allowed to use it; tapping it opens it in the app's server list | after 7 days | normal | `{server}` |

The first four are looked at when the user's app checks in (at most once a minute per user). The other two follow the
events: the shutdown notice when the panel hears the relay's new state, new servers and lines at the panel's
once-a-minute look (the first look after the panel starts only notes what is there). Each has a default wording in all
nine of the app's languages (Persian, English, Chinese, Russian, Arabic, Turkish, Urdu, Burmese, Turkmen). Under
**Wording**, pick a language: a text written there replaces that language's default, and an empty one keeps it (a ✎
marks the languages you changed). The page shows how many each one sent,
how many were received and read, the latest update, shutdown and new-server notices with **Take back**, and who has the
app: users in the last 30 days, their platforms and versions, and the build in the apps folder.

**Background check** sets how often an app that is not connected asks for notifications: every 30 minutes by default
(15 to 360). While connected, a notification arrives within seconds.

## How it gets there

The app asks `<subscription address>/notify`, so it reaches the panel wherever the subscription does: the panel's name,
its CDN and subscription names, and, while connected, through the tunnel (in a shutdown, through the relay inside
Iran).

- After each subscription refresh it asks once.
- While connected it keeps one request open, up to 50 seconds; the panel answers the moment something is new.
- When not connected it checks in the background, every **Background check** minutes (Android's WorkManager; the tray
  app on Windows and Linux).

The subscription token in the address is the only credential. The panel learns the app's version and platform (from its
User-Agent) and when it last asked, nothing else. Each subscription may ask 120 times in 10 minutes, with at most 4
requests held at once.

When the panel runs as more than one process (the job runner apart from the web server), a notification another process
starts (a scheduled one, or an automatic one from the minute's look) reaches the held requests at their next turn, within
50 seconds; one an admin sends now, or a shutdown notice, wakes them at once in the process that sends it.

Delivered and read counts stay with each notification. A user's copy is removed 30 days after it ended or was taken back
(its counts are kept), and so are the copies and app records of removed users; the newest 200 notifications written by
admins are kept; an automatic notice for an event goes half a year after its last copy. An app that has not asked for
30 days may keep a notification that was taken back meanwhile, until it ends. The tables (`app_notices`,
`app_notice_targets`, `app_clients`) are in the panel's backups.

The 🆘 configs and how to use them stay in the [emergency pack](EMERGENCY.md); the shutdown notice only points the app's
users to them.

## For the app: the contract (v1)

### Asking

```
GET <subscription address>/notify?since=<cursor>&wait=<seconds>&read=<ids>
User-Agent: Dunvex/<app version> (<platform>; <form factor>)
Accept: application/json
Accept-Encoding: gzip
```

- `<subscription address>` is the address the app refreshes the profile from, without its query and fragment:
  `…/sub/<token>`, `…/sub/<token>/dunvex` and `…/sub/<token>/app/dunvex` all work.
- If the answer is not the JSON below (an old link from another panel), ask `<webPage>/notify` once (`webPage` from the
  native format). If neither is JSON, the panel has no notifications (an older Dunvex): do not ask for that profile
  again until its next refresh.

| Parameter | Meaning |
| --- | --- |
| `since` | the `cursor` of the last answer; `0` or absent on the first check (gives every notification still current) |
| `wait` | seconds to hold the request when nothing is new (long-poll), at most `poll.wait`; `0` answers at once |
| `read` | comma-separated ids the user opened since the last report (at most 50); send them soon, a `wait=0` request is fine |

### The answer (200, `application/json`)

```json
{
  "v": 1,
  "cursor": 9041,
  "items": [
    {
      "id": 9040,
      "at": 1765190000,
      "priority": "high",
      "title": {"en": "Renew before Friday", "fa": "تا جمعه تمدید کنید"},
      "body": {"en": "3 days left. Renew now to keep your plan.", "fa": "۳ روز مانده است. همین حالا تمدید کنید."},
      "action": {"type": "renew", "url": "https://example.org/shop/?renew=…"},
      "expires": 1765794800,
      "auto": "",
      "read": false
    }
  ],
  "withdrawn": [8122],
  "more": false,
  "poll": {"wait": 50, "next": 0, "every": 1800}
}
```

| Field | Meaning |
| --- | --- |
| `v` | the contract's version (1); a higher one the app does not know: stop asking |
| `cursor` | send it back as `since` next time (an integer; keep it per profile). Lower than the `since` sent: the panel's notifications were reset (a restore, or another panel); drop that profile's inbox and take this answer as a fresh start |
| `items` | new since `since`, oldest first, at most 50 |
| `more` | more are waiting: ask again at once |
| `withdrawn` | ids taken back, or no longer true (the renewal warning after a renewal, the update notice once the app is updated): remove them from the inbox and dismiss their system notification |
| `poll.wait` | the longest hold the panel accepts now |
| `poll.next` | seconds before the next request while connected (`0`: right away; `10` when this subscription already holds too many requests) |
| `poll.every` | seconds between background checks when not connected |

| Item field | Meaning |
| --- | --- |
| `id` | unique per user and delivery; dedupe by it (an answer can repeat an item when the one before was lost) |
| `at` | when it was sent (Unix seconds) |
| `priority` | `low`: inbox only (a badge, no system notification); `normal`: a system notification; `high`: heads-up, with sound |
| `title`, `body` | plain text (no HTML, no Markdown) by language code, already filled in for this user (see **Languages** below); a title is at most 100 characters, a body 1000 |
| `action` | what tapping it does (below); absent: text only |
| `expires` | Unix seconds; drop it from the inbox after that (`0`: it stays) |
| `auto` | `""` for a message an admin wrote; else the rule that sent it: `expiry`, `data80`, `data100`, `update`, `shutdown`, `server` |
| `read` | the panel already has a read report for it (another device, or before a reinstall) |

Errors: `429` with `Retry-After` (seconds): wait that long. Anything else, or an answer that is not this JSON: back off
(5 s, 15 s, 1 min, … up to 5 min).

### Languages

`title` and `body` are objects keyed by language code: `fa`, `en`, `zh`, `ru`, `ar`, `tr`, `ur`, `my`, `tk`.

- Show the app's own language; when it is not a key, show `en`. `en` is always there.
- The keys are `en` and the languages the notification was written in; an automatic one has all nine. Both objects have
  the same keys, and every key holds text (`""` only as below).
- Where one of the two was not written in a key's language, that key holds the English, else the first language written
  in the order above. When an admin wrote no English, `en` therefore holds another language's text (Persian first):
  take the direction (right to left or not) from the text itself, never from the key.
- A notification may have no title or no text: then `title` (or `body`) is `""` in every language, never both.
- `{days}` and `{data}` come with Persian digits in Persian text only.

Written as a title in Persian and English and a text in Persian only, with a title and text in Russian, it arrives as:

```json
"title": {"fa": "تعمیرات امشب", "en": "Maintenance tonight", "ru": "Сегодня ночью техработы"},
"body": {"fa": "سرورها ساعت ۲ بامداد دوباره راه می‌افتند.", "en": "سرورها ساعت ۲ بامداد دوباره راه می‌افتند.", "ru": "Серверы перезапустятся в 02:00."}
```

### Actions

| `type` | Fields | What the app does |
| --- | --- | --- |
| `link` | `url` (http or https) | opens it in the browser |
| `renew` | `url` | opens the renewal page (the shop's renewal link for this user, else the user's page) |
| `update` | `version` | opens the app's update screen for the build in the native format's `app` |
| `emergency` | `relay` (optional) | offers the 🆘 configs (group `sos`), that relay's first |
| `server` | `key`, `country`, `name` | opens the server list on the config whose `key` is `key` or starts with `key/` (a line's copies through relays); with no match, on the configs of `country` |

An unknown type: text only.

### When the app asks

1. After every profile refresh: `wait=0`.
2. While connected: one long-poll loop per profile, through the tunnel (the core's local proxy), with `wait=poll.wait`,
   the next request `poll.next` seconds after an answer.
3. Not connected: a background check every `poll.every` seconds (at least 15 minutes): Android WorkManager periodic
   work with a network constraint; Windows and Linux: a timer in the tray app. `wait=0`.
4. Recommended: when a background check fails (blocked, or a shutdown) and the core can make one request through a
   config without starting the VPN, try once through the configs in group order (`relay` before `sos`). In a shutdown
   that reaches the panel through a relay inside Iran.

### System notifications (suggested)

- Android channels: `dunvex.messages` (normal importance) and `dunvex.important` (high, heads-up). `low` gets no system
  notification. Android 13 and newer: ask for notifications the first time a `normal` or `high` item arrives, not at
  install.
- Windows: a toast (`high` with sound); Linux: libnotify (`high` as critical). Tapping opens the inbox item and runs its
  action.
- Each item at most once as a system notification (by `id`), across restarts too; `withdrawn` dismisses it.

## API

| Method | Path | Role | |
| --- | --- | --- | --- |
| GET | `/broadcasts?days=7` | R | Also each audience's `app` and `either` counts, `plans`, the app `notices` with `total`, `delivered` and `read`, and `app` (`users`, `release`) |
| POST | `/broadcasts` | R | `"channel": "app"` or `"both"`, with `app`: `title` and `body` (objects by language code, `{"en": "…", "fa": "…"}`; at least one text), `action` (`{"type": …}` or null), `priority`, `startAt` (0 = now), `expireAt` (0 = never); `"audience": "plan"` with `plan` (its id). `"test": true` sends a "both"'s Telegram half to the bot's admins. Answers 202 with the notification |
| POST | `/broadcasts/app/{id}/cancel` | R | Take a notification back |
| GET / PUT | `/notify/settings` | O | The automatic notifications: `rules` (`expiry`, `data80`, `data100`, `update`, `shutdown`, `server`, each `on`, `days`, `priority`, and the owner's own `title` and `body` by language code), `every` (minutes); GET adds `defaults` (each rule's wording in all nine languages and its `fields`), `stats`, `recent` and `app` |
| GET | `/sub/<token>/notify` | the token | The app's notifications (above) |

---

# اعلان به کاربران برنامهٔ Dunvex

[English above ↑](#notifications-to-the-dunvex-app)

پنل برای برنامهٔ Dunvex کاربرانش (اندروید، ویندوز، لینوکس) اعلان می‌فرستد: پیام‌هایی که مدیر در صفحهٔ **پیام همگانی**
می‌نویسد، و اعلان‌های خودکاری که مالک در **تنظیمات › اعلان‌های برنامه** روشن می‌کند. هیچ واسطه‌ای در کار نیست: نه گوگل
(Firebase)، نه اپل، نه تلگرام و نه هیچ سرویس یا حساب دیگری. برنامه اعلان‌ها را از خود پنل می‌پرسد، از همان آدرسی که
اشتراک را با آن به‌روز می‌کند؛ پس در ایران هم می‌رسد و در قطعی اینترنت از راه رلهٔ داخل ایران.

## فرستادن اعلان

در **پیام همگانی**، گزینهٔ **از چه راهی** راه را انتخاب می‌کند: **تلگرام** (مثل قبل)، **برنامهٔ Dunvex** یا **هر دو**.
بدون ربات تلگرام هم صفحه کار می‌کند، فقط برای برنامه.

- **به چه کسانی**: همان گروه‌های تلگرام (همه، فعال‌ها، رو به پایان، تمام‌شده‌ها، کاربران انتخاب‌شده، یک برچسب) و **با
  بسته**: کاربرانی که آخرین خریدشان آن بسته بوده است. عدد درشت هر گروه کسانی‌اند که این راه همین حالا به آن‌ها می‌رسد:
  برای برنامه، کاربرانی که برنامه‌شان در ۳۰ روز گذشته سر زده است؛ برای هر دو، کسانی که تلگرامشان وصل است یا برنامه را
  دارند. بقیه هم اگر پیش از پایان اعلان برنامه را باز کنند، آن را می‌گیرند.
- **عنوان و متن**: یک زبانه برای فارسی و یکی برای انگلیسی، و **+ زبان دیگر** برای چینی، روسی، عربی، ترکی، اردو، برمه‌ای
  یا ترکمنی (در هر زبان عنوان تا ۱۰۰ نویسه و متن تا ۱۰۰۰). یک زبان کافی است. برنامه زبان خودش را نشان می‌دهد؛ برای زبانی
  که ننوشته‌اید انگلیسی نشان داده می‌شود، و اگر انگلیسی هم ننوشته باشید، اولین زبانی که نوشته‌اید. `{name}`، `{days}`
  (روزهای مانده) و `{data}` (حجم مانده) برای هر کاربر پر می‌شوند، در متن فارسی با رقم فارسی.
- **با لمس اعلان**: فقط باز شود؛ **تمدید اشتراک** (صفحهٔ تمدید فروشگاه برای همان کاربر، یا اگر فروشگاه خاموش است صفحهٔ
  اشتراکش)؛ **باز کردن لینک** (آدرس کامل با `http://` یا `https://`)؛ **به‌روزرسانی برنامه** (به نسخهٔ پوشهٔ برنامه‌های
  پنل)؛ **کانفیگ‌های 🆘**؛ یا **نشان دادن یک سرور** (یکی از خط‌های پنل؛ برای مالک و مدیرها).
- **اهمیت**: کم (بی‌صدا، فقط در صندوق)، عادی (اعلان معمولی) یا بالا (با صدا و بالای بقیه).
- **زمان ارسال**: همین حالا یا بعداً (تا ۶۰ روز بعد). اعلانِ بعداً به کسانی می‌رسد که آن موقع در گروه‌اند.
- **پایان**: بی‌پایان یا در زمان مشخص (تا یک سال). پس از پایان از صندوق برنامه‌ها برداشته می‌شود.
- **هر دو**: اعلان به برنامه می‌رسد و ربات تلگرام هم عنوان را پررنگ و متن را زیرش می‌فرستد، به زبان ربات (**تنظیمات ›
  تلگرام**) اگر به آن زبان نوشته باشید، وگرنه به انگلیسی، وگرنه به اولین زبانی که نوشته‌اید، و اگر روشن باشد با دکمهٔ
  **حساب من**. اگر پیام همگانی دیگری در حال ارسال باشد، نیمهٔ تلگرام صبر می‌کند و
  بعد از آن می‌رود (تا ۶ ساعت). **ارسال آزمایشی به من** نیمهٔ تلگرام را برای مدیران ربات می‌فرستد؛ پیش‌نمایش سمت برنامه
  را نشان می‌دهد.

پیش‌نمایش، اعلان را همان‌طور که روی گوشی دیده می‌شود و در صندوق برنامه می‌آید نشان می‌دهد، به زبان زبانه‌ای که باز است
و برای یک کاربر نمونه.

بخش **اعلان‌های برنامه** زیر فرم، فرستاده‌ها را نشان می‌دهد: گروه، راه، اهمیت، کاری که لمسش می‌کند، زبان‌هایی که به
آن‌ها نوشته شده، و برای هرکدام
**گیرنده‌ها**، چند برنامه آن را **گرفتند** و چند کاربر **خواندند**. **پس گرفتن** آن را از صندوق همهٔ برنامه‌ها (و از
اعلان‌های گوشی) برمی‌دارد، و اگر هنوز نرفته باشد دیگر نمی‌رود؛ نیمهٔ تلگرامش هم اگر در حال ارسال باشد، می‌ایستد.
نماینده‌ها فقط به کاربران خودشان می‌فرستند و فقط اعلان‌های خودشان را می‌بینند.

## اعلان‌های خودکار

مالک این‌ها را در **تنظیمات › اعلان‌های برنامه** روشن می‌کند. پنل هرکدام را خودش می‌فرستد، برای هر رویداد یک بار، و
وقتی دیگر درست نیست پس می‌گیرد:

| اعلان | کِی | کِی از صندوق می‌رود | اهمیت | جای‌گذاری |
| --- | --- | --- | --- | --- |
| پایان نزدیک اشتراک | N روز پیش از پایان زمان اشتراک (پیش‌فرض ۳، از ۱ تا ۳۰)؛ نه برای بسته‌ای که خودش N روز یا کمتر است | بعد از تمدید | عادی | `{name}` `{days}` `{data}` |
| مصرف ۸۰٪ حجم | وقتی ۸۰٪ حجم اشتراک مصرف شد | بعد از تمدید یا صفر شدن مصرف | عادی | `{name}` `{days}` `{data}` |
| تمام شدن حجم | وقتی حجم تمام شد | بعد از تمدید یا صفر شدن مصرف | بالا | `{name}` `{days}` |
| نسخهٔ تازهٔ برنامه | وقتی پوشهٔ برنامه‌های پنل (`<home>/apps/release.json`، که ابزار انتشار برنامه می‌نویسد) نسخه‌ای تازه‌تر از برنامهٔ کاربر دارد | بعد از به‌روزرسانی، یا وقتی نسخهٔ تازه‌تری جایش بیاید | عادی | `{version}` |
| رفتن رله به حالت قطعی | وقتی شبکهٔ یک رله به حالت قطعی اینترنت می‌رود، برای کسانی که از آن رله وصل می‌شوند؛ اگر آن رله کانفیگ 🆘 دارد، لمسش آن‌ها را باز می‌کند | وقتی شبکهٔ رله برگردد، یا پس از یک روز | بالا | `{relay}` |
| سرور یا خط تازه | وقتی سرور یا خط تازه‌ای (Reality، CDN، UDP و …) روشن می‌شود، برای کسانی که اجازهٔ استفاده از آن را دارند؛ لمسش آن را در فهرست سرورهای برنامه باز می‌کند | پس از ۷ روز | عادی | `{server}` |

چهار تای اول هر بار که برنامهٔ کاربر سر می‌زند بررسی می‌شوند (برای هر کاربر حداکثر دقیقه‌ای یک بار). دو تای دیگر دنبال
رویدادند: اعلان قطعی وقتی پنل وضع تازهٔ رله را می‌شنود، و سرور و خط تازه در بررسی دقیقه‌ای پنل (اولین بررسی پس از روشن
شدن پنل فقط آن‌چه هست را یادداشت می‌کند). هرکدام متن پیش‌فرضی به هر نه زبان برنامه دارد (فارسی، انگلیسی، چینی، روسی،
عربی، ترکی، اردو، برمه‌ای، ترکمنی). در **متن اعلان** زبانی را انتخاب کنید: متنی که آن‌جا بنویسید جای پیش‌فرض همان زبان
را می‌گیرد و خالی گذاشتن، پیش‌فرض را نگه می‌دارد (زبان‌هایی که عوض کرده‌اید با ✎ مشخص‌اند). صفحه نشان می‌دهد هرکدام چند
تا فرستاده و چند تا رسیده و خوانده شده،
آخرین اعلان‌های نسخهٔ تازه، قطعی و سرور تازه را با دکمهٔ **پس گرفتن**، و این‌که چه کسانی برنامه را دارند: کاربران ۳۰
روز گذشته، سیستم‌عامل‌ها و نسخه‌هایشان، و نسخهٔ پوشهٔ برنامه‌ها.

**بررسی در پس‌زمینه** تعیین می‌کند برنامه‌ای که وصل نیست هر چند وقت اعلان‌ها را بپرسد: پیش‌فرض هر ۳۰ دقیقه (از ۱۵ تا
۳۶۰). وقتی وصل است، اعلان در چند ثانیه می‌رسد.

## چطور می‌رسد

برنامه `<آدرس اشتراک>/notify` را می‌پرسد، پس هر جا اشتراک برسد این هم می‌رسد: نام خود پنل، نام‌های CDN و اشتراک، و
وقتی وصل است از داخل تونل (در قطعی، از راه رلهٔ داخل ایران).

- بعد از هر به‌روزرسانی اشتراک یک بار می‌پرسد.
- وقتی وصل است یک درخواست را تا ۵۰ ثانیه باز نگه می‌دارد؛ پنل همان لحظه که چیز تازه‌ای باشد جواب می‌دهد.
- وقتی وصل نیست در پس‌زمینه می‌پرسد، هر چند دقیقه که **بررسی در پس‌زمینه** گفته است (WorkManager در اندروید؛ برنامهٔ
  کنار ساعت در ویندوز و لینوکس).

توکن اشتراک در آدرس تنها مدرک است. پنل فقط نسخه و سیستم‌عامل برنامه (از User-Agent) و زمان آخرین پرسش را می‌فهمد. هر
اشتراک در ۱۰ دقیقه ۱۲۰ بار می‌تواند بپرسد و حداکثر ۴ درخواستش هم‌زمان باز می‌ماند.

وقتی پنل چند پردازه دارد (اجرای کارهای زمان‌بندی‌شده جدا از وب‌سرور)، اعلانی که پردازهٔ دیگری راه می‌اندازد (زمان‌بندی‌شده
یا خودکارِ بررسی دقیقه‌ای) در نوبت بعدی درخواست‌های باز، حداکثر تا ۵۰ ثانیه، می‌رسد؛ اعلانی که مدیر همین حالا می‌فرستد
یا اعلان قطعی، درخواست‌های همان پردازه را فوری بیدار می‌کند.

شمار رسیده و خوانده با هر اعلان می‌ماند. نسخهٔ هر کاربر ۳۰ روز پس از پایان یا پس گرفتن پاک می‌شود (شمارش می‌ماند)، و
نسخه‌ها و سابقهٔ برنامهٔ کاربران حذف‌شده هم؛ ۲۰۰ اعلان آخری که مدیرها نوشته‌اند می‌ماند؛ اعلان خودکار یک رویداد نیم سال
پس از رفتن آخرین نسخه‌اش پاک می‌شود. برنامه‌ای که ۳۰ روز نپرسیده ممکن است اعلانی را که در این مدت پس گرفته شده تا
پایانش نگه دارد. جدول‌ها (`app_notices`، `app_notice_targets`، `app_clients`) در پشتیبان پنل هستند.

کانفیگ‌های 🆘 و راه استفاده از آن‌ها در [بستهٔ اضطراری](EMERGENCY.md) می‌ماند؛ اعلان قطعی فقط کاربران برنامه را به آن‌ها
راه می‌نماید.

## برای برنامه: قرارداد (نسخهٔ ۱)

### پرسیدن

```
GET <subscription address>/notify?since=<cursor>&wait=<seconds>&read=<ids>
User-Agent: Dunvex/<app version> (<platform>; <form factor>)
Accept: application/json
Accept-Encoding: gzip
```

- `<subscription address>` همان آدرسی است که برنامه پروفایل را با آن به‌روز می‌کند، بی query و fragment:
  `…/sub/<token>`، `…/sub/<token>/dunvex` و `…/sub/<token>/app/dunvex` همه کار می‌کنند.
- اگر جواب JSON زیر نبود (لینکی قدیمی از پنلی دیگر)، یک بار `<webPage>/notify` را بپرسید (`webPage` از قالب بومی). اگر
  هیچ‌کدام JSON نبود، پنل اعلان ندارد (Dunvex قدیمی): تا به‌روزرسانی بعدی آن پروفایل دیگر نپرسید.

| پارامتر | معنی |
| --- | --- |
| `since` | `cursor` جواب قبلی؛ در اولین پرسش `0` یا خالی (همهٔ اعلان‌های هنوز جاری را می‌دهد) |
| `wait` | چند ثانیه درخواست باز بماند وقتی چیز تازه‌ای نیست (long-poll)، حداکثر `poll.wait`؛ `0` یعنی فوری جواب بده |
| `read` | شناسه‌هایی که کاربر از گزارش قبلی باز کرده، با ویرگول (حداکثر ۵۰)؛ زود بفرستید، یک درخواست `wait=0` کافی است |

### جواب (200، `application/json`)

نمونه همان JSON بخش انگلیسی است.

| فیلد | معنی |
| --- | --- |
| `v` | نسخهٔ قرارداد (۱)؛ نسخهٔ بالاتری که برنامه نمی‌شناسد: دیگر نپرسید |
| `cursor` | دفعهٔ بعد به‌عنوان `since` برگردانید (عدد صحیح، برای هر پروفایل جدا). اگر کمتر از `since` فرستاده‌شده بود، اعلان‌های پنل از نو شروع شده‌اند (بازگردانی پشتیبان یا پنلی دیگر): صندوق آن پروفایل را خالی کنید و این جواب را شروع تازه بگیرید |
| `items` | تازه‌ها از `since` به بعد، قدیمی‌تر اول، حداکثر ۵۰ |
| `more` | باز هم هست: فوری دوباره بپرسید |
| `withdrawn` | شناسه‌هایی که پس گرفته شده‌اند یا دیگر درست نیستند (هشدار تمدید پس از تمدید، اعلان نسخهٔ تازه پس از به‌روزرسانی): از صندوق بردارید و اعلان سیستمی‌شان را ببندید |
| `poll.wait` | بیشترین زمان باز ماندنی که پنل الان می‌پذیرد |
| `poll.next` | چند ثانیه بعد درخواست بعدی، وقتی وصل است (`0`: فوری؛ `10` وقتی این اشتراک از قبل درخواست باز زیادی دارد) |
| `poll.every` | فاصلهٔ بررسی‌های پس‌زمینه وقتی وصل نیست، به ثانیه |

| فیلد هر اعلان | معنی |
| --- | --- |
| `id` | برای هر کاربر و هر بار رساندن یکتا؛ تکراری‌ها را با آن کنار بگذارید (اگر جواب قبلی گم شده باشد، اعلانی تکرار می‌شود) |
| `at` | زمان فرستادن (ثانیهٔ یونیکس) |
| `priority` | `low`: فقط در صندوق (نشان روی آیکون، بی اعلان سیستمی)؛ `normal`: اعلان سیستمی؛ `high`: اعلان فوری با صدا |
| `title`، `body` | متن ساده (بی HTML و Markdown) با کد زبان، از پیش برای همین کاربر پرشده (بخش **زبان‌ها** را پایین‌تر ببینید)؛ عنوان حداکثر ۱۰۰ نویسه و متن ۱۰۰۰ |
| `action` | کاری که لمسش می‌کند (پایین‌تر)؛ نبودنش: فقط متن |
| `expires` | ثانیهٔ یونیکس؛ پس از آن از صندوق بردارید (`0`: می‌ماند) |
| `auto` | `""` برای پیامی که مدیر نوشته؛ وگرنه قاعده‌ای که آن را فرستاده: `expiry`، `data80`، `data100`، `update`، `shutdown`، `server` |
| `read` | پنل گزارش خوانده شدنش را دارد (از دستگاهی دیگر، یا پیش از نصب دوباره) |

خطاها: `429` با `Retry-After` (به ثانیه): همان‌قدر صبر کنید. هر چیز دیگر، یا جوابی که این JSON نیست: با فاصلهٔ رو به
افزایش دوباره بپرسید (۵ ثانیه، ۱۵ ثانیه، ۱ دقیقه، … تا ۵ دقیقه).

### زبان‌ها

`title` و `body` شیءهایی با کد زبان‌اند: `fa`، `en`، `zh`، `ru`، `ar`، `tr`، `ur`، `my`، `tk`.

- زبان خود برنامه را نشان دهید؛ اگر آن کد نبود، `en` را. `en` همیشه هست.
- کدها `en` و زبان‌هایی‌اند که اعلان به آن‌ها نوشته شده؛ اعلان خودکار هر نه تا را دارد. هر دو شیء کدهای یکسان دارند و
  زیر هر کد متن هست (`""` فقط در حالت پایین).
- اگر یکی از این دو به زبان یک کد نوشته نشده باشد، زیر آن کد انگلیسی می‌آید، وگرنه اولین زبانی که نوشته شده به ترتیب
  بالا. پس وقتی مدیر انگلیسی ننوشته، `en` متن زبانی دیگر را دارد (اول فارسی): جهت متن (راست به چپ یا نه) را از خود متن
  بگیرید، هرگز از کد.
- اعلان ممکن است عنوان یا متن نداشته باشد: آن‌وقت `title` (یا `body`) در همهٔ زبان‌ها `""` است، هرگز هر دو.
- `{days}` و `{data}` فقط در متن فارسی با رقم فارسی می‌آیند.

نمونه‌اش در بخش انگلیسی است: عنوانی به فارسی و انگلیسی و متنی فقط به فارسی، با عنوان و متن روسی.

### کارهای لمس

| `type` | فیلدها | کاری که برنامه می‌کند |
| --- | --- | --- |
| `link` | `url` (http یا https) | در مرورگر باز می‌کند |
| `renew` | `url` | صفحهٔ تمدید را باز می‌کند (لینک تمدید فروشگاه برای این کاربر، وگرنه صفحهٔ کاربر) |
| `update` | `version` | صفحهٔ به‌روزرسانی برنامه را برای نسخهٔ `app` قالب بومی باز می‌کند |
| `emergency` | `relay` (اختیاری) | کانفیگ‌های 🆘 (گروه `sos`) را پیشنهاد می‌کند، اول مال همان رله |
| `server` | `key`، `country`، `name` | فهرست سرورها را روی کانفیگی باز می‌کند که `key` آن برابر `key` است یا با `key/` شروع می‌شود (نسخه‌های رله‌ای یک خط)؛ اگر نبود، روی کانفیگ‌های `country` |

نوع ناشناخته: فقط متن.

### برنامه کِی می‌پرسد

1. پس از هر به‌روزرسانی پروفایل: `wait=0`.
2. وقتی وصل است: برای هر پروفایل یک حلقهٔ long-poll از داخل تونل (پراکسی محلی هسته)، با `wait=poll.wait`، و درخواست بعدی
   `poll.next` ثانیه پس از هر جواب.
3. وقتی وصل نیست: بررسی پس‌زمینه هر `poll.every` ثانیه (حداقل ۱۵ دقیقه): کار دوره‌ای WorkManager با شرط شبکه در
   اندروید؛ زمان‌سنج برنامهٔ کنار ساعت در ویندوز و لینوکس. `wait=0`.
4. پیشنهاد: اگر بررسی پس‌زمینه شکست خورد (مسدود یا قطعی) و هسته می‌تواند بی روشن کردن VPN یک درخواست از راه یک کانفیگ
   بفرستد، یک بار از راه کانفیگ‌ها به ترتیب گروه امتحان کنید (`relay` پیش از `sos`). در قطعی، این از راه رلهٔ داخل ایران
   به پنل می‌رسد.

### اعلان‌های سیستمی (پیشنهاد)

- کانال‌های اندروید: `dunvex.messages` (اهمیت عادی) و `dunvex.important` (بالا، فوری). `low` اعلان سیستمی ندارد. اندروید
  ۱۳ به بعد: اجازهٔ اعلان را اولین باری بخواهید که اعلانی `normal` یا `high` می‌رسد، نه هنگام نصب.
- ویندوز: toast (`high` با صدا)؛ لینوکس: libnotify (`high` با فوریت critical). لمس، همان اعلان صندوق را باز می‌کند و
  کارش را انجام می‌دهد.
- هر اعلان حداکثر یک بار به‌عنوان اعلان سیستمی (با `id`)، پس از راه‌اندازی دوباره هم؛ `withdrawn` آن را می‌بندد.

## API

همان جدول بخش انگلیسی: `GET /broadcasts` و `POST /broadcasts` (با `channel` و `app`)، `POST /broadcasts/app/{id}/cancel`،
`GET` و `PUT /notify/settings` (برای مالک)، و `GET /sub/<token>/notify` برای برنامه.
