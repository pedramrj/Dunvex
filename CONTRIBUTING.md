# Contributing

[فارسی در پایین ↓](#مشارکت)

Good fixes, sharper translations and field reports all make Dunvex better. This page is what you need to know first.

| You have | Go to |
| --- | --- |
| A security problem | [Report it privately](.github/SECURITY.md), never in an issue or a pull request |
| Something that does not work | [Report a problem](https://github.com/pedramrj/Dunvex/issues/new/choose) |
| An idea, or a large change in mind | [Suggest it first](https://github.com/pedramrj/Dunvex/issues/new/choose), so nobody writes code that cannot go in |
| A small fix | Open a pull request |

Issues and pull requests are public. Leave out server addresses, domains, subscription links, tokens and users' names, in
text and in screenshots.

## Building it

You need Go 1.26 and Node.js 22.18 or newer.

```bash
cd web && npm ci && npm run build && cd ..
go build -o dunvex ./cmd/dunvex
```

The panel is built into the Go program, so build `web/` first. The tests that need a database start a PostgreSQL of their
own; set `DUNVEX_TEST_POSTGRES` to use yours.

## Before you open a pull request

Continuous integration runs these, and all of them have to pass:

```bash
cd web && npm test && npm run build && cd ..
go vet ./... && go test ./...
go test -race ./...
bash -n install.sh
node scripts/readme/check.mjs   # the front page says the same in every language
```

- **One change per pull request**, with a first line that says what it does for the person who runs Dunvex.
- **A test for every bug you fix**, one that fails without the fix.
- **The guide changes with the feature.** Update the page in [docs/](docs) in the same pull request.
- **Every new text exists in Persian and English.** The other languages follow from English; see
  [Languages](docs/LANGUAGES.md).
- **Protocols are presets.** A new one needs a test against the real core, and its row in
  [Protocols](docs/PROTOCOLS.md).

## Translations

Persian and English are the source languages. The others were written without a native speaker, so a correction from you
is worth a lot: [Languages](docs/LANGUAGES.md) has the glossary, the files and the checks.

The front page exists in several languages too, pictures included. To correct one or to add another, follow
[scripts/readme](scripts/readme/README.md).

## The license of your work

Dunvex is [AGPL-3.0-only](LICENSE) with the terms in [NOTICE](NOTICE). You keep the copyright of what you write. By
contributing you license it under those same terms, and you also allow Pedram to give it out with Dunvex under other
terms. Say so by signing off every commit, which certifies the
[Developer Certificate of Origin](https://developercertificate.org/) as well:

```bash
git commit -s
```

Only send work that is yours to give, and name the source and license of anything you bring along.

---

<div dir="rtl">

# مشارکت

راه‌حل‌های خوب، ترجمه‌های دقیق‌تر و گزارش از شبکهٔ واقعی، همه Dunvex را بهتر می‌کنند. این صفحه چیزهایی است که اول باید بدانید.

| چه دارید | کجا بروید |
| --- | --- |
| مشکل امنیتی | [محرمانه گزارش کنید](.github/SECURITY.md#امنیت)، نه در Issue و نه در Pull Request |
| چیزی که کار نمی‌کند | [گزارش مشکل](https://github.com/pedramrj/Dunvex/issues/new/choose) |
| یک ایده، یا تغییری بزرگ | [اول پیشنهادش کنید](https://github.com/pedramrj/Dunvex/issues/new/choose) تا کسی کدی ننویسد که پذیرفته نمی‌شود |
| یک اصلاح کوچک | یک Pull Request باز کنید |

این صفحه‌ها عمومی‌اند. آدرس سرور، دامنه، لینک اشتراک، توکن و نام کاربران را ننویسید؛ نه در متن و نه در اسکرین‌شات.

## ساختن پروژه

به Go 1.26 و Node.js 22.18 یا تازه‌تر نیاز دارید و دستورهایش همان‌هایی است که بالاتر در بخش انگلیسی آمده. پنل داخل
برنامهٔ Go جا می‌گیرد، پس اول `web/` را بسازید. آزمون‌هایی که دیتابیس می‌خواهند خودشان یک PostgreSQL بالا می‌آورند؛ اگر می‌خواهید از
دیتابیس خودتان استفاده کنند، `DUNVEX_TEST_POSTGRES` را بگذارید.

## پیش از باز کردن Pull Request

همهٔ آزمون‌های بخش انگلیسی باید سبز باشند.

- **هر Pull Request یک تغییر**، با خط اولی که می‌گوید برای کسی که Dunvex را اجرا می‌کند چه می‌کند.
- **برای هر باگی که درست می‌کنید یک آزمون**، آزمونی که بدون اصلاح شما رد شود.
- **راهنما همراه قابلیت عوض می‌شود.** صفحهٔ مربوط در [docs/](docs) را در همان Pull Request به‌روز کنید.
- **هر متن تازه فارسی و انگلیسی دارد.** زبان‌های دیگر از روی انگلیسی ترجمه می‌شوند؛ [زبان‌ها](docs/LANGUAGES.md) را ببینید.
- **هر پروتکل یک پیش‌تنظیم است.** پروتکل تازه آزمون با هستهٔ واقعی می‌خواهد و یک ردیف در
  [پروتکل‌ها](docs/PROTOCOLS.md#پروتکل‌ها).

## ترجمه‌ها

فارسی و انگلیسی زبان‌های اصلی‌اند. بقیه بدون گویشور بومی نوشته شده‌اند، پس اصلاح شما خیلی می‌ارزد: واژه‌نامه، فایل‌ها و
بررسی‌ها در [زبان‌ها](docs/LANGUAGES.md) هستند.

صفحهٔ اول مخزن هم چند زبان دارد، با تصویرهایش. برای اصلاح یا افزودن یک زبان، [scripts/readme](scripts/readme/README.md) را
دنبال کنید.

## لایسنس کار شما

لایسنس Dunvex همان [AGPL-3.0-only](LICENSE) است با شرط‌های [NOTICE](NOTICE). حق آنچه می‌نویسید مال خودتان می‌ماند. با
مشارکت، آن را با همین شرط‌ها در اختیار پروژه می‌گذارید و به Pedram هم اجازه می‌دهید آن را همراه Dunvex با شرط‌های دیگری عرضه
کند. برای گفتنش هر commit را با `git commit -s` امضا کنید که یعنی
[Developer Certificate of Origin](https://developercertificate.org/) را هم تأیید می‌کنید.

فقط کاری را بفرستید که حق دادنش را دارید، و اگر چیزی از جای دیگری آورده‌اید منبع و لایسنسش را بنویسید.

</div>
