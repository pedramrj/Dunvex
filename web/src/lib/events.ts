import { readable, readableTail } from "./errors";

// Panel events are stored in English by the server. This turns the known
// messages into Persian for the Persian interface; anything unknown is shown
// as it is, left to right.

const iso = (s: string) => "⁨" + s + "⁩"; // keep names, IPs and versions in their own direction
const fd = (s: string) => s.replace(/\d/g, (d) => "۰۱۲۳۴۵۶۷۸۹"[+d]);

const roles: Record<string, string> = { owner: "مالک", admin: "مدیر", reseller: "نماینده فروش" };
const states: Record<string, string> = { active: "فعال", disabled: "غیرفعال", expired: "منقضی", limited: "حجم‌تمام", paused: "متوقف" };
const pay: Record<string, string> = { card: "کارت به کارت", zarinpal: "زرین‌پال", usdt: "تتر", wallet: "کیف پول", manual: "ثبت دستی" };
const reasons: Record<string, string> = { "wrong password": "رمز اشتباه", "wrong two-step code": "کد دومرحله‌ای اشتباه" };
const bulk: Record<string, string> = { enable: "فعال‌سازی", disable: "غیرفعال‌سازی", delete: "حذف", reset: "صفر کردن مصرف", extend: "تمدید", "add-data": "افزودن حجم" };

type Rule = [RegExp, (m: string[]) => string];

const rules: Rule[] = [
  [/^order (\S+) paid \((\w+), (\d+)\) and applied$/, (m) => `سفارش ${iso(m[1])} پرداخت (${pay[m[2]] ?? iso(m[2])}، ${fd(m[3])}) و اعمال شد`],
  [/^order (\S+) \((.*), (\d+)\) sent a receipt; it waits for approval$/, (m) => `سفارش ${iso(m[1])} (${iso(m[2])}، ${fd(m[3])}) رسید فرستاد و منتظر تأیید است`],
  [/^order (\S+) rejected by (.+)$/, (m) => `سفارش ${iso(m[1])} را ${iso(m[2])} رد کرد`],
  [/^(.+) recorded a sale: (.*) \((\d+)\)$/, (m) => `${iso(m[1])} یک فروش ثبت کرد: ${iso(m[2])} (${fd(m[3])})`],
  [/^user (.+) added from the SSH menu$/, (m) => `کاربر ${iso(m[1])} از منوی SSH افزوده شد`],
  [/^user (.+) deleted from the SSH menu$/, (m) => `کاربر ${iso(m[1])} از منوی SSH حذف شد`],
  [/^user (.+) changed from the SSH menu \((.+)\)$/, (m) => `کاربر ${iso(m[1])} از منوی SSH تغییر کرد (${iso(m[2])})`],
  [/^admin (.+) signed in from (.+)$/, (m) => `${iso(m[1])} از ${iso(m[2])} وارد شد`],
  [/^owner account (.+) created from (.+)$/, (m) => `حساب مالک ${iso(m[1])} از ${iso(m[2])} ساخته شد`],
  [/^(.+) signed out a session of (.+) \((.+), (.+)\)$/, (m) => `${iso(m[1])} نشست ${iso(m[2])} (${iso(m[3])}، ${iso(m[4])}) را بست`],
  [/^(.+) signed out a session \((.+), (.+)\)$/, (m) => `${iso(m[1])} یک نشست (${iso(m[2])}، ${iso(m[3])}) را بست`],
  [/^(.+) signed out (\d+) other session\(s\)$/, (m) => `${iso(m[1])} از ${fd(m[2])} نشست دیگر خارج شد`],
  [/^(.+) created the API key "(.*)"$/, (m) => `${iso(m[1])} کلید API ${iso(m[2])} را ساخت`],
  [/^(.+) deleted the API key "(.*)"$/, (m) => `${iso(m[1])} کلید API ${iso(m[2])} را حذف کرد`],
  [/^(.+) added the server (.+) \((.+)\)$/, (m) => `${iso(m[1])} سرور ${iso(m[2])} (${iso(m[3])}) را افزود`],
  [/^server (.+) was added and paired$/, (m) => `سرور ${iso(m[1])} اضافه و جفت شد`],
  [/^server (.+) is not reachable: (.+)$/, (m) => { const r = readable(m[2], "fa"); return `سرور ${iso(m[1])} در دسترس نیست: ${r.known ? r.text : iso(m[2])}`; }],
  [/^server (.+) is reachable again$/, (m) => `سرور ${iso(m[1])} دوباره در دسترس است`],
  [/^(.+) removed the server (.+) and its protocols$/, (m) => `${iso(m[1])} سرور ${iso(m[2])} و پروتکل‌هایش را حذف کرد`],
  [/^failed sign-in for "(.*)" from (.+) \((.+)\)$/, (m) => `ورود ناموفق ${iso(m[1])} از ${iso(m[2])} (${reasons[m[3]] ?? iso(m[3])})`],
  [/^(.+) added admin (.+) \((.+)\)$/, (m) => `${iso(m[1])} مدیر ${iso(m[2])} را با نقش ${roles[m[3]] ?? iso(m[3])} افزود`],
  [/^(.+) removed admin (.+)$/, (m) => `${iso(m[1])} مدیر ${iso(m[2])} را حذف کرد`],
  [/^(.+) turned on two-step login$/, (m) => `${iso(m[1])} ورود دومرحله‌ای را روشن کرد`],
  [/^(.+) turned off two-step login$/, (m) => `${iso(m[1])} ورود دومرحله‌ای را خاموش کرد`],
  [/^(.+) was still connected after losing access; Xray restarted to disconnect it$/, (m) => `${iso(m[1])} پس از قطع دسترسی هنوز وصل بود؛ Xray برای قطع آن دوباره راه افتاد`],
  [/^(.+): port (\d+) is busy, that protocol was paused$/, (m) => `${iso(m[1])}: پورت ${iso(m[2])} اشغال است و این پروتکل متوقف شد`],
  [/^(.+) updated to (.+)$/, (m) => `${iso(m[1])} به نسخهٔ ${iso(m[2])} به‌روز شد`],
  [/^(.+) added on port (\d+)$/, (m) => `${iso(m[1])} روی پورت ${iso(m[2])} اضافه شد`],
  [/^inbound on port (\d+) removed$/, (m) => `ورودی پورت ${iso(m[1])} حذف شد`],
  [/^(.+) used (\d+) devices at once \(limit (\d+)\) and is paused for (\d+) minutes$/, (m) =>
    `${iso(m[1])} هم‌زمان با ${fd(m[2])} دستگاه وصل شد (سقف ${fd(m[3])}) و ${fd(m[4])} دقیقه متوقف شد`],
  [/^settings updated$/, () => "تنظیمات به‌روز شد"],
  [/^certificate issued for (.+)$/, (m) => `گواهی برای ${iso(m[1])} صادر شد`],
  [/^no certificate for (.+) yet: (.+)$/, (m) => `برای ${iso(m[1])} هنوز گواهی نیست: ${iso(m[2])}`],
  [/^the certificate could not be renewed: (.+)$/, (m) => `گواهی تمدید نشد: ${iso(m[1])}`],
  [/^the certificate for (.+) expires in (\d+) days$/, (m) => `گواهی ${iso(m[1])} تا ${fd(m[2])} روز دیگر تمام می‌شود`],
  [/^the certificate for (.+) has expired$/, (m) => `گواهی ${iso(m[1])} تمام شده است`],
  [/^domain (.+): it has no DNS record \(or the domain has ended\)$/, (m) => `دامنهٔ ${iso(m[1])} رکورد DNS ندارد (یا دامنه تمام شده است)`],
  [/^domain (.+): it points elsewhere \((.+)\)$/, (m) => `دامنهٔ ${iso(m[1])} به جای دیگری اشاره می‌کند (${iso(m[2])})`],
  [/^domain (.+): it is proxied by Cloudflare; turn the orange cloud off for a direct name$/, (m) => `دامنهٔ ${iso(m[1])} پشت ابر نارنجی کلادفلر است؛ برای نام مستقیم آن را خاموش کنید`],
  [/^domain (.+): it points straight at this server; turn Cloudflare's proxy on for a CDN name$/, (m) => `دامنهٔ ${iso(m[1])} مستقیم به این سرور می‌رسد؛ برای نام CDN پروکسی کلادفلر را روشن کنید`],
  [/^domain (.+): it does not point at Cloudflare \((.+)\)$/, (m) => `دامنهٔ ${iso(m[1])} به کلادفلر اشاره نمی‌کند (${iso(m[2])})`],
  [/^domain (.+) points where it should again$/, (m) => `دامنهٔ ${iso(m[1])} دوباره درست اشاره می‌کند`],
  [/^the domain (.+) expires at its registrar in (\d+) days; renew it there$/, (m) => `ثبت دامنهٔ ${iso(m[1])} تا ${fd(m[2])} روز دیگر تمام می‌شود؛ آن را نزد ثبت‌کننده تمدید کنید`],
  [/^the domain (.+) has expired at its registrar$/, (m) => `ثبت دامنهٔ ${iso(m[1])} تمام شده است`],
  [/^(\d+) domain\(s\) moved to the Domains page$/, (m) => `${fd(m[1])} دامنه به صفحهٔ دامنه‌ها منتقل شد`],
  [/^the domains follow settings changed outside the panel$/, () => "دامنه‌ها از تنظیماتی که بیرون از پنل عوض شده بود پیروی کردند"],
  [/^(.+) changed the domains \((\d+)\)$/, (m) => `${iso(m[1])} دامنه‌ها را تغییر داد (${fd(m[2])})`],
  [/^(.+) kept a Cloudflare token for the domains$/, (m) => `${iso(m[1])} یک توکن کلادفلر برای دامنه‌ها نگه داشت`],
  [/^(.+) removed the kept Cloudflare token$/, (m) => `${iso(m[1])} توکن کلادفلر را پاک کرد`],
  [/^(.+) pointed (.+) at this server through Cloudflare$/, (m) => `${iso(m[1])} نام ${iso(m[2])} را با کلادفلر به این سرور وصل کرد`],
  [/^(.+) asked for a certificate$/, (m) => `${iso(m[1])} گواهی خواست`],
  [/^(\d+) TLS protocol\(s\) now use (.+) as their name$/, (m) => `${fd(m[1])} پروتکل TLS اکنون نام ${iso(m[2])} را دارند`],
  [/^(.+) put (.+) behind Cloudflare$/, (m) => `${iso(m[1])} نام ${iso(m[2])} را پشت کلادفلر برد`],
  [/^(.+) changed from Telegram \((.+)\)$/, (m) => `${iso(m[1])} از تلگرام تغییر کرد (${iso(m[2])})`],
  [/^(.+) connected for the first time; plan of (\d+) days started$/, (m) => `${iso(m[1])} برای اولین بار وصل شد و طرح ${fd(m[2])} روزه شروع شد`],
  [/^(.+) created (\d+) user\(s\) \((.+)\)$/, (m) => `${iso(m[1])} ${fd(m[2])} کاربر ساخت (${iso(m[3])})`],
  [/^(\d+) user\(s\) created \((.+)\)$/, (m) => `${fd(m[1])} کاربر ساخته شد (${iso(m[2])})`],
  [/^(.+) is now (\w+) and was disconnected$/, (m) => `${iso(m[1])} ${states[m[2]] ?? iso(m[2])} شد و اتصالش قطع شد`],
  [/^(.+) is now (\w+)$/, (m) => `${iso(m[1])} ${states[m[2]] ?? iso(m[2])} شد`],
  [/^(.+) linked Telegram$/, (m) => `${iso(m[1])} تلگرام را وصل کرد`],
  [/^(.+) wrote to support: \[photo\] ?(.*)$/s, (m) => `${iso(m[1])} به پشتیبانی عکس فرستاد${m[2] ? ": " + iso(m[2]) : ""}`],
  [/^(.+) wrote to support: (.*)$/s, (m) => `${iso(m[1])} به پشتیبانی نوشت: ${iso(m[2])}`],
  [/^(.+) changed the support inbox \((on|off)\)$/, (m) => `${iso(m[1])} تنظیمات پشتیبانی را تغییر داد (${m[2] === "on" ? "روشن" : "خاموش"})`],
  [/^(.+) usage reset \((.+)\)$/, (m) => `مصرف ${iso(m[1])} صفر شد (${iso(m[2])})`],
  [/^(.+): bulk (\S+) on (\d+) user\(s\)$/, (m) => `${iso(m[1])}: ${bulk[m[2]] ?? iso(m[2])} گروهی روی ${fd(m[3])} کاربر`],
  [/^credentials of (.+) regenerated$/, (m) => `اعتبار اتصال ${iso(m[1])} از نو ساخته شد`],
  [/^user (.+) created from Telegram$/, (m) => `کاربر ${iso(m[1])} از تلگرام ساخته شد`],
  [/^user (.+) deleted from Telegram$/, (m) => `کاربر ${iso(m[1])} از تلگرام حذف شد`],
  [/^user (.+) deleted$/, (m) => `کاربر ${iso(m[1])} حذف شد`],
];

/** The event text for the current language, and the direction to show it in. */
export function eventText(message: string, lang: string): { text: string; dir: "rtl" | "ltr" } {
  if (lang === "fa") {
    for (const [re, fa] of rules) {
      const m = re.exec(message);
      if (m) return { text: fa(m), dir: "rtl" };
    }
  }
  return { text: readableTail(message, "en"), dir: "ltr" };
}
