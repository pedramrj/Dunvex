// Words for the privacy questions on the Protocols page (the server's
// privacy.go), kept apart from i18n.tsx (which spreads them into both
// dictionaries); English must have every Persian key.

export const privacyFa = {
  pvTitle: "حریم خصوصی: تصمیمش با شماست",
  pvAsk_ovpn6: "خط‌های OpenVPN شما ({names}) جلوی IPv6 را نمی‌گیرند: دستگاهی که IPv6 دارد، سایت‌های IPv6 را با آدرس خودش و بیرون از VPN باز می‌کند. از این به بعد IPv6 هم داخل VPN بماند؟ فایل‌هایی که کاربران دارند همچنان کار می‌کنند؛ فقط روتر یا لینوکسی که IPv6 آن خاموش است دیگر وصل نمی‌شود.",
  pvYes_ovpn6: "داخل VPN بماند",
  pvNo_ovpn6: "همین‌طور بماند",
  pvHostHint: "وقتی اینجا یک نام باشد، سرویس‌دهندهٔ اینترنت می‌بیند که دستگاه‌ها هنگام اتصال این نام را می‌پرسند. اگر IP سرور را بنویسید نامی پرسیده نمی‌شود، ولی هر وقت نشانی عوض شود کاربران باید کانفیگ تازه بگیرند.",
};

export const privacyEn: Record<keyof typeof privacyFa, string> = {
  pvTitle: "Privacy: this one is up to you",
  pvAsk_ovpn6: "Your OpenVPN lines ({names}) let IPv6 past the VPN: a device that has IPv6 opens IPv6 sites with its own address. Keep IPv6 inside the VPN from now on? The files your users have keep working; only a router or Linux device whose IPv6 is switched off can no longer connect.",
  pvYes_ovpn6: "Keep it inside",
  pvNo_ovpn6: "Leave it as it is",
  pvHostHint: "While this is a name, the internet provider sees devices ask for it when they connect. With the server's IP no name is asked for, but users then need new configs whenever the address changes.",
};
