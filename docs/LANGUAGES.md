# Languages

Dunvex speaks nine languages. Persian and English are its source languages; every other language is translated from
the English text. Each admin works in their own language, calendar and time zone, and each user reads their page,
the shop, the emergency pack and the bot's pack in theirs.

## The languages

| Code | Language | Direction | Digits on screen | Calendars | Status | Review |
| --- | --- | --- | --- | --- | --- | --- |
| `fa` | فارسی (Persian) | right to left | Persian ۰–۹ | Persian (Solar Hijri), Gregorian | complete | source language |
| `en` | English | left to right | 0–9 | Gregorian | complete | source language |
| `zh` | 简体中文 (Chinese, Simplified) | left to right | 0–9 | Gregorian | complete | **needs a native speaker's review** |
| `ru` | Русский (Russian) | left to right | 0–9 | Gregorian | complete | **needs a native speaker's review** |
| `ar` | العربية (Arabic) | right to left | Arabic-Indic ٠–٩ | Gregorian, Hijri | complete | **needs a native speaker's review** |
| `tr` | Türkçe (Turkish) | left to right | 0–9 | Gregorian | complete | **needs a native speaker's review** |
| `ur` | اردو (Urdu) | right to left | 0–9 | Gregorian | started | **needs a native speaker's review** |
| `my` | မြန်မာ (Burmese) | left to right | Burmese ၀–၉ | Gregorian | started | **needs a native speaker's review** |
| `tk` | Türkmen dili (Turkmen, Latin script) | left to right | 0–9 | Gregorian | started | **needs a native speaker's review** |

- **Complete:** every text of every surface: the panel, users' pages, the shop, the emergency pack, the Telegram bot
  and the presets' descriptions.
- **Started:** the language is in the registry with its digits, separators, dates, plural rules and fonts, and the
  whole emergency pack is translated. Everything else shows in English until it is translated.
- The panel's language picker says **needs a native speaker's review** beside every language that has not had one,
  and **partly in English** beside a language that is not complete. Users' pages list each language by its own name.

Every translation other than Persian and English was written without a native speaker. A native speaker who reads a
language through, in the panel and on a user page, a shop order and an emergency pack, can mark it reviewed: set
`Reviewed: true` in both registries (below) and add a line here with the reviewer and the date.

## Who sees which language

- **Admins:** each admin picks a language, a calendar and a time zone in **Settings › Appearance** (`PUT
  /account/prefs`). They stay with the account, so another browser opens the same way. Before an admin picks one, the
  panel opens in its own language (`panel_lang`), else in the browser's.
- **Users** (their page, the shop, the emergency pack): the language picked with the switch at the top of the page,
  kept on the user's account; else the panel's language for users (**Settings › Panel › Language of users' pages
  and emergency pack**, `user_lang`); else the browser's; else English. A link with `?lang=` picks one too.
- **Telegram bot:** the bot writes in its own language (**Settings › Telegram bot › Bot language**). The emergency pack
  it sends is in the language the user picked on their page, else in the bot's.
- **Time zones:** a user's dates (expiry, orders, the usage chart's days and hours, the pack's dates) are in the
  user's own time zone, else the panel's time zone for users (`default_tz`), else UTC. An admin's dates are in the
  admin's own time zone.
- **A panel made before languages:** the first time it starts with this version it keeps Persian, Tehran's time and
  its Toman prices exactly as they were. A new panel starts in its owner's language and time zone, and sells in the
  currency of that language's main country (Toman for Persian, yuan for Chinese, rubles for Russian, lira for
  Turkish, rupees for Urdu, dollars otherwise; see [Sales and payments](BILLING.md)).

## Numbers and dates

- Each language writes numbers with its own digits and its own separators (CLDR): `۱۲٬۳۴۵٫۶` in Persian,
  `١٢٬٣٤٥٫٦` in Arabic, `12 345,6` in Russian, `12.345,6` in Turkish, `၁၂,၃၄၅.၆` in Burmese. Data, exports (CSV)
  and the API always use ASCII digits, and so does what a form field shows.
- A field for a number, the bot and the SSH menu read the digits of any keyboard, with `.`, `,`, `٫` or `/` before the
  decimals: `50.5`, `50,5`, `۵۰٫۵` and `۵۰/۵` are the same. Thousands may stand apart (`1 500`, `۱٬۵۰۰`), but not with
  a space in a line for the bot, where spaces part one number from the next. `1,500` is 1500 to some and one and a half
  to others, so it is read as an amount of money only; elsewhere write `1500`.
- What is no number is never taken for 0, because 0 is "no limit" in many places, and not for the default of a field that
  may stay empty either. The field is marked and Save waits for a number (a few fields go back to their usual one
  instead); the bot shows again how to write it.
- A number written into a translation follows the same rule when it is a quantity (`٧ أيام`, `۵ مگابایت`). A version,
  a port or a code that users type or look for in an app (`Hiddify 4.0.5`, port `9909`, `TRC20`) may stay in ASCII
  digits.
- The panel, and the live parts of a user's page (the usage chart's dates, "updated … ago", the map's country names),
  format with the browser's own locale data. Chrome has none for Burmese and Turkmen, so in Chrome those show ASCII
  digits and English month and country names; a browser that carries locale data for them shows them in the language.
  The rest of a user's page, the shop and the emergency pack are formatted on the server, the same in every browser.
- In a right-to-left language, a text not translated yet shows in English isolated left to right (`U+2066`…`U+2069`),
  so its punctuation and numbers stay in place on the right-to-left page. Only the panel and the pages' own text
  tables do this, never a config's name or a bot message.
- Persian dates use the Persian (Solar Hijri) calendar; an admin can switch to the Gregorian one. Arabic can switch to
  the Hijri calendar: Dunvex uses its tabular form (`islamic-civil`), which can be a day away from a calendar that
  follows the moon's sighting or Umm al-Qura. Every other language uses the Gregorian calendar.
- Counts use each language's plural forms: one in Chinese and Burmese, three in Russian (one, few, many), six in
  Arabic (zero, one, two, few, many, other), two in the rest. Arabic's zero, one and two may say the number in words.

## Fonts and typography

| Script | Languages | Face | In Dunvex |
| --- | --- | --- | --- |
| Latin, Cyrillic | `en`, `tr`, `tk`, `ru` | Geist | bundled (OFL) |
| Arabic | `fa`, `ar`, `ur` | Estedad or Vazirmatn (Settings › Appearance) | bundled (OFL) |
| Han (Simplified) | `zh` | the device's: PingFang SC, Hiragino Sans GB, Microsoft YaHei, Noto Sans CJK SC, Source Han Sans SC | not bundled |
| Myanmar | `my` | the device's: Myanmar Text, Noto Sans Myanmar, Myanmar Sangam MN, Padauk | not bundled |
| Codes, links, keys | all | JetBrains Mono | bundled (OFL) |

- Estedad and Vazirmatn carry every Arabic and Urdu letter. Urdu is set in their Naskh style; Nastaliq, the style
  Urdu readers expect in print, would need a Nastaliq face (Noto Nastaliq Urdu is OFL), not bundled yet.
- Chinese and Burmese use the device's own faces, so they look a little different on each system. Bundling Noto
  Sans SC and Noto Sans Myanmar would make them the same everywhere, at the cost of several megabytes for Chinese
  alone. The emergency pack carries no face for these two languages either, so their packs are the smallest.
- The bundled JetBrains Mono has no Cyrillic and no Turkish or Turkmen letters such as ğ, İ, ş, ň, ž; codes and links
  in those letters fall back to the device's monospace face.
- Arabic script and Burmese are never letter-spaced or set in capitals: letter-spacing breaks the joins between
  Arabic letters and the stacks of Burmese ones. Their lines are taller in the panel (1.85 for Arabic script, 1.9 for
  Burmese), and their smallest text is 13px (Chinese 12px). On users' pages and in the shop, a panel title or a
  user's name in Arabic script drops the spaced capitals that Latin labels use.
- Right to left (`fa`, `ar`, `ur`): layouts use logical CSS properties, arrows and chevrons are mirrored, and
  numbers, links and codes are isolated so their punctuation stays in place. The usage chart on a user's page draws
  its days from right to left.

## Names that stay as they are

The product, protocols, apps, networks, payment networks and technical abbreviations are never translated: Dunvex,
VLESS, Reality, Hysteria2, WireGuard, Xray, sing-box, v2rayNG, Hiddify, Telegram, Cloudflare, CDN, DNS, TLS, QR, USDT,
TON and the like, and the research the country profiles cite (OONI, Censored Planet, GFW Report) with its licence
(CC BY-NC-SA 4.0). The full list is `Untranslatable` in [`internal/i18n/check.go`](../internal/i18n/check.go); the
checks below take those names out before they look at a translation. Everything around them is translated, and
Turkish words that happen to match English ones (Port, Panel, Bot, Disk, Normal, Beta) are allowed to.

## Glossary

The words the translations use for the panel's main ideas. A reviewer who changes one should change it everywhere.

| English | 简体中文 | Русский | العربية | Türkçe |
| --- | --- | --- | --- | --- |
| Subscription | 订阅 | Подписка | الاشتراك | Abonelik |
| Subscription link | 订阅链接 | Ссылка на подписку | رابط الاشتراك | Abonelik bağlantısı |
| Configs | 配置 | Конфиги | الإعدادات | Yapılandırmalar |
| Servers | 服务器 | Серверы | الخوادم | Sunucular |
| Node | 节点 | Узел | عقدة | Düğüm |
| Relays | 中转 | Ретрансляторы | المُرحِّلات | Aktarıcılar |
| Users | 用户 | Пользователи | المستخدمون | Kullanıcılar |
| Plans | 套餐 | Тарифы | الباقات | Paketler |
| Renewal | 续费 | Продление | تجديد | Yenileme |
| Top up | 充值 | Пополнить | شحن | Bakiye yükle |
| Wallet | 钱包 | Кошелёк | المحفظة | Cüzdan |
| Orders | 订单 | Заказы | الطلبات | Siparişler |
| Devices | 设备 | Устройства | الأجهزة | Cihazlar |
| Usage | 用量 | Расход | الاستهلاك | Kullanım |
| Traffic | 流量 | Трафик | حركة البيانات | Trafik |
| Unlimited | 不限 | Без ограничений | غير محدود | Sınırsız |
| Free trial | 免费试用 | Бесплатный пробный период | تجربة مجانية | Ücretsiz deneme |
| Panel | 面板 | Панель | اللوحة | Panel |
| Settings | 设置 | Настройки | الإعدادات | Ayarlar |
| Emergency pack | 应急包 | Аварийный пакет | حزمة الطوارئ | Acil durum paketi |
| Emergency configs | 应急配置 | Аварийные конфиги | إعدادات الطوارئ | Acil durum yapılandırmaları |
| Time zone | 时区 | Часовой пояс | المنطقة الزمنية | Saat dilimi |
| Calendar | 日历 | Календарь | التقويم | Takvim |
| Currency | 货币 | Валюта | العملة | Para birimi |

The languages started so far, in the emergency pack:

| English | اردو | မြန်မာ | Türkmen dili |
| --- | --- | --- | --- |
| Emergency pack | ایمرجنسی پیک | အရေးပေါ်အထုပ် | Gyssagly bukja |
| Emergency configs | ایمرجنسی کنفیگز | အရေးပေါ်လိုင်းများ | Gyssagly liniýalar |
| Subscription | سبسکرپشن | စာရင်းသွင်းမှု | Abunalyk |
| Relay | ریلے | ကြားခံ | Aralyk |
| Data left | باقی ڈیٹا | ကျန်ရှိသော ဒေတာ | Galan trafik |
| Ends | ختم ہونے کی تاریخ | ကုန်ဆုံးရက် | Gutarýar |
| Link | لنک | လင့်ခ် | Salgy |
| Copy | کاپی کریں | ကူးယူရန် | Göçür |
| for a shutdown | انٹرنیٹ کی بندش کے لیے | အင်တာနက်ဖြတ်တောက်မှုအတွက် | internetiň öçürilmegi üçin |

For the reviewers:

- **Arabic:** "Configs" and "Settings" are both الإعدادات. Telling them apart (for example ملفات الإعداد for configs)
  is a reviewer's call.
- **Chinese:** Cloudflare's "Proxied" is 已代理, the word of Cloudflare's Chinese dashboard; worth checking against it.
- **Russian:** "Конфиги" is the word users of these apps say; "конфигурации" is the formal one.
- **Urdu:** numbers use Latin digits, as most apps in Pakistan do; Urdu's own digits (۰–۹) are a reviewer's call.
- **Turkmen:** written in the Latin alphabet, the country's official one.

## Adding or changing a text

- **The panel:** add the key to the Persian and English dictionaries (`web/src/lib/i18n.tsx` or a
  `web/src/lib/i18n-*.ts` file), then to every complete language's file in `web/src/locales/<code>/`. A sentence with a
  count (`{n} lines`) gets every plural form in `web/src/locales/<code>/forms.ts`.
- **Users' surfaces:** add the Persian and English pair to its table in `internal/server` (`pageText`, `shopText`,
  `packText`…), then the sentence to `internal/server/texts_<code>.go`, or to `pack_<code>.go` for the emergency pack.
  The bot's texts are in `internal/bot/texts_<code>.go` and the presets' in `internal/protocol/presets_<code>.go`.
- **The emergency pack is in every language**, complete or started: a pack sentence missing in any language fails the
  build.
- **A new meaning gets a new key.** When a sentence changes what it says, give it a new key and delete the old one
  everywhere, so the checks list every language that needs the new text. A typo fix keeps its key.

The checks run with `go test ./...`: `TestPanelTranslations` and `TestPanelForms` (the panel), `TestUserTextTranslations`
(users' page, shop and pack), `TestBotTranslations`, `TestPresetTranslations`, `TestWebLanguagesAgree` (the two
registries agree) and `TestWebListJoins` (the panel joins lists as the server does). Each translation must exist (for a complete language), keep the English sentence's values and
markup (`%s`, `{n}`, `<b>`…), not be the English left as it was, and be written mostly in its own script.
`TestTranslationChecksFail` proves the checks catch each of these. The TypeScript build rejects a key in a language
file that the source dictionaries do not have.

## Adding a language

1. The registry: `internal/i18n/i18n.go` (`All`) and `web/src/lib/langs.ts`, with the code, the language's own name,
   direction, script, locale tag, digits and calendars. Start with `Complete` and `Reviewed` off.
2. Its numbers and words: separators, byte and data units (`internal/i18n/numbers.go`), list joins and plural rules
   (`text.go`, `check.go`; the panel's copy of the joins is `listJoins` in `web/src/lib/langs.ts`), month and weekday
   names and "ago" (`dates.go`), and every country's name (`internal/regions/names.go`).
3. Its fonts, when its script is new: the stacks in `web/src/styles.css` and the pack's faces in
   `internal/server/emergency.go`.
4. The emergency pack first (`internal/server/pack_<code>.go`): the build requires it.
5. Then the rest: `web/src/locales/<code>/` (and its loader in `web/src/lib/i18n.tsx`),
   `internal/server/texts_<code>.go`, `internal/bot/texts_<code>.go` and `internal/protocol/presets_<code>.go`. Turn
   `Complete` on when every surface is done: from then on a missing text fails the build.
6. A new panel's currency in that language: `BaseForLang` in `internal/billing`.
