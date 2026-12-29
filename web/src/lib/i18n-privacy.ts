// Words for the privacy questions on the Protocols page (the server's
// privacy.go), kept apart from i18n.tsx (which spreads them into both
// dictionaries); English must have every Persian key.

export const privacyFa = {
  pvTitle: "حریم خصوصی: تصمیمش با شماست",
  pvAsk_ovpn6: "خط‌های OpenVPN شما ({names}) جلوی IPv6 را نمی‌گیرند: دستگاهی که IPv6 دارد، سایت‌های IPv6 را با آدرس خودش و بیرون از VPN باز می‌کند. از این به بعد IPv6 هم داخل VPN بماند؟ فایل‌هایی که کاربران دارند همچنان کار می‌کنند؛ فقط روتر یا لینوکسی که IPv6 آن خاموش است دیگر وصل نمی‌شود.",
  pvYes_ovpn6: "داخل VPN بماند",
  pvNo_ovpn6: "همین‌طور بماند",
  pvHostHint: "وقتی اینجا یک نام باشد، سرویس‌دهندهٔ اینترنت می‌بیند که دستگاه‌ها هنگام اتصال این نام را می‌پرسند. اگر IP سرور را بنویسید نامی پرسیده نمی‌شود، ولی هر وقت نشانی عوض شود کاربران باید کانفیگ تازه بگیرند.",
  pvAsk_cdnseal: "CDNی که جلوی {names} است، آنچه از آن رد می‌شود را می‌تواند بخواند: چه کسی وصل می‌شود، به کجا، و هر چیزی که خودش HTTPS نیست. یک خط هم کنارشان اضافه شود که برای خود CDN هم بسته باشد؟ این خط فقط به برنامه‌هایی داده می‌شود که بازش می‌کنند (v2rayNG، v2rayN، Happ و Hiddify نسخهٔ 5.6 به بعد)، کاربران با به‌روزرسانی بعدی اشتراک آن را می‌گیرند و خط‌های فعلی دست نمی‌خورند.",
  pvYes_cdnseal: "اضافه شود",
  pvNo_cdnseal: "نه، همین‌ها کافی است",
  pvCdnReads: "وقتی CDN جلوی این خط باشد، خود CDN می‌تواند آن را بخواند: چه کسی وصل می‌شود، به کجا، و هر چیزی که خودش HTTPS نیست. خط VLESS Encryption · XHTTP · TLS برای CDN هم بسته است.",
  pvCdnReadsPage: "خود CDN می‌تواند این‌ها را بخواند: {names}. یعنی چه کسی وصل می‌شود، به کجا، و هر چیزی که خودش HTTPS نیست. خط‌های VLESS Encryption و VMess برایش بسته‌اند، به شرطی که لینک اشتراک از همان CDN رد نشود.",
  pvSosSeal: "خط‌های با نشان 🔒",
  pvSosSealV: "این رله نمی‌تواند بخواند",
  pvSosOpen: "خط‌های بدون نشان",
  pvSosOpenV: "این رله می‌تواند بخواند",
  pvSosWhen: "خط‌های 🔒 وقتی به کاربران داده می‌شوند که این رله و سرور خارج نسخه فعلی Dunvex را داشته باشند.",
  pvSosPack: "کاربرانی که بسته اضطراری را از قبل ذخیره کرده‌اند باید یک بار دیگر آن را بگیرند.",
};

export const privacyEn: Record<keyof typeof privacyFa, string> = {
  pvTitle: "Privacy: this one is up to you",
  pvAsk_ovpn6: "Your OpenVPN lines ({names}) let IPv6 past the VPN: a device that has IPv6 opens IPv6 sites with its own address. Keep IPv6 inside the VPN from now on? The files your users have keep working; only a router or Linux device whose IPv6 is switched off can no longer connect.",
  pvYes_ovpn6: "Keep it inside",
  pvNo_ovpn6: "Leave it as it is",
  pvHostHint: "While this is a name, the internet provider sees devices ask for it when they connect. With the server's IP no name is asked for, but users then need new configs whenever the address changes.",
  pvAsk_cdnseal: "The CDN in front of {names} can read what passes through it: who connects, where to, and everything that is not HTTPS itself. Add a line beside them that is closed to the CDN too? It goes only to apps that open it (v2rayNG, v2rayN, Happ, Hiddify 5.6 or newer), users get it with their next subscription update, and the present lines stay as they are.",
  pvYes_cdnseal: "Add it",
  pvNo_cdnseal: "No, these are enough",
  pvCdnReads: "With a CDN in front, the CDN itself can read this line: who connects, where to, and everything that is not HTTPS itself. VLESS Encryption · XHTTP · TLS is closed to the CDN too.",
  pvCdnReadsPage: "The CDN itself can read these: {names}. That is who connects, where to, and everything that is not HTTPS itself. VLESS Encryption and VMess lines are closed to it, as long as the subscription link does not pass through the same CDN.",
  pvSosSeal: "Lines marked 🔒",
  pvSosSealV: "this relay cannot read them",
  pvSosOpen: "The other lines",
  pvSosOpenV: "this relay can read them",
  pvSosWhen: "Users get the lines marked 🔒 once this relay and the server abroad run the current version.",
  pvSosPack: "Users who saved the emergency pack before need to download it again.",
};
