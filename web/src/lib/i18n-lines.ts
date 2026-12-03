// Words for the Protocols page's full list (every protocol, the ones not added
// yet ticked on in place) and the Add protocol sheet, kept apart from
// i18n.tsx (which spreads them into both dictionaries); English must have
// every Persian key.

export const linesFa = {
  pcOffTitle: "هنوز اضافه نشده‌اند",
  pcOffHint: "با زدن تیک، با تنظیمات پیش‌فرض اضافه می‌شود؛ برای تنظیمِ پیش از ساختن، روی نامش بزنید.",
  pcAddAria: "افزودن \u2068{name}\u2069",
  pcSetUpAria: "تنظیم و افزودن \u2068{name}\u2069",
  pcOnOffAria: "روشن یا خاموش کردن \u2068{name}\u2069",
  pcAdded: "\u2068{name}\u2069 روی پورت {port} اضافه شد",
  pcAddedNoPort: "\u2068{name}\u2069 اضافه شد",
  pcNeedsTunnel: "دامنهٔ تونل لازم دارد",
  pcDomainFirst: "اول دامنهٔ سرور را بدهید",
  // the Add protocol sheet: what each line is for, in a sentence
  lineWhy_reality: "دامنه لازم ندارد و برای سانسور شبیه بازدید از یک سایت واقعی است؛ برای بیشتر کاربران اولین انتخاب.",
  lineWhy_cdn: "از پشت Cloudflare یا CDN دیگری به سرور می‌رسد، پس آی‌پی سرور پنهان می‌ماند و وقتی آی‌پی بسته شود هم کار می‌کند. دامنه لازم دارد.",
  lineWhy_udp: "روی UDP و QUIC، روی شبکه‌های پرافت سریع است. تونل‌های DNS و پینگ، برای وقتی که اینترنت قطع است، هم اینجا هستند.",
  lineWhy_classic: "پروتکل‌هایی برای برنامه‌های خاص (تلگرام، TrustTunnel، OpenVPN، SSH و Mieru) و برای برنامه‌های قدیمی‌تر.",
  asAdded: "اضافه شده",
  asAddedN: "{n} تا اضافه شده",
  asOneTaken: "روی این سرور هست؛ هر سرور یکی",
  asPortAuto: "خالی: Dunvex یک پورت آزاد برمی‌دارد؛ اگر {port} آزاد باشد همان را.",
  asPortRandom: "خالی: Dunvex یک پورت آزاد برمی‌دارد.",
  asPortNone: "xICMP پورتی باز نمی‌کند؛ این عدد فقط در لینک‌ها می‌آید.",
  asNameHint: "نامی که کاربران در برنامه‌هایشان می‌بینند؛ خالی: نام پروتکل.",
  asRequired: "لازم",
  asFillFirst: "اول «{field}» را بنویسید",
  asNoDomain: "این پروتکل دامنهٔ سرور را لازم دارد و این سرور هنوز دامنه ندارد.",
};

export const linesEn: Record<keyof typeof linesFa, string> = {
  pcOffTitle: "Not added yet",
  pcOffHint: "Tick one to add it with its defaults, or open its name to set it up first.",
  pcAddAria: "Add {name}",
  pcSetUpAria: "Set up and add {name}",
  pcOnOffAria: "Turn {name} on or off",
  pcAdded: "{name} added on port {port}",
  pcAddedNoPort: "{name} added",
  pcNeedsTunnel: "Needs a tunnel domain",
  pcDomainFirst: "Give the server its domain first",
  lineWhy_reality: "No domain needed, and to a censor it looks like a visit to a real site: the first choice for most users.",
  lineWhy_cdn: "Reaches the server through Cloudflare or another CDN, so the server's IP stays hidden and it keeps working when that IP is blocked. Needs a domain.",
  lineWhy_udp: "Over UDP and QUIC: fast on lossy networks. The DNS and ping tunnels, for internet shutdowns, are here too.",
  lineWhy_classic: "Protocols for particular apps (Telegram, TrustTunnel, OpenVPN, SSH and Mieru) and for older apps.",
  asAdded: "Added",
  asAddedN: "{n} added",
  asOneTaken: "Already on this server; one per server",
  asPortAuto: "Empty: Dunvex takes a free port, {port} when it is free.",
  asPortRandom: "Empty: Dunvex takes a free port.",
  asPortNone: "xICMP opens no port; the number only appears in links.",
  asNameHint: "The name users see in their apps; empty: the protocol's name.",
  asRequired: "Required",
  asFillFirst: "Fill in “{field}” first",
  asNoDomain: "This protocol needs the server's domain, and this server has none yet.",
};
