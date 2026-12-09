// Words for the servers' clocks (internal/clockkeeper): where each server's
// time comes from, how far off it is, and the switch in Settings. Kept apart
// from i18n.tsx (which spreads them into both dictionaries); English must
// have every Persian key.

export const clockFa = {
  clock: "ساعت",
  clockNtp: "NTP درستش نگه می‌دارد",
  clockHttps: "Dunvex از روی سایت‌های HTTPS درستش نگه می‌دارد",
  clockHttpsHome: "Dunvex از روی سایت‌های داخل کشور درستش نگه می‌دارد",
  clockWaiting: "در انتظار NTP",
  clockUnkept: "چیزی درستش نگه نمی‌دارد",
  clockOffNote: "نگه‌داشتن ساعت در تنظیمات خاموش است",
  clockBehind: "{t} عقب",
  clockAhead: "{t} جلو",
  clockOnTime: "سر وقت",
  clockFixed: "{ago} به اندازهٔ {d} درست شد",
  clockPrTls: "آن‌قدر جابه‌جاست که گواهی‌های TLS سایت‌ها منقضی به نظر می‌رسند: یک بار ساعت را دستی تنظیم کنید؛ از آن به بعد Dunvex نگهش می‌دارد",
  clockPrUnreach: "هیچ‌کدام از سایت‌های زمان جواب نمی‌دهند",
  clockPrFew: "سایت‌های زمانِ کمی جواب می‌دهند",
  clockPrDisagree: "سایت‌های زمان با هم نمی‌خوانند",
  clockPrPerm: "Dunvex اجازهٔ تنظیم ساعت این سرور را ندارد",
  clockPrKernel: "هستهٔ سیستم تنظیم ساعت را نپذیرفت",
  clockWarnTitle: "ساعت این سرور درست نیست",
  clockWarnHint: "با ساعت نادرست اتصال‌ها می‌افتند: TLS وقتی گواهی‌ها منقضی به نظر برسند، Dvx و Velox از دو دقیقه اختلاف، Shadowsocks 2022 از سی ثانیه و MTProto از پنج ثانیه.",
  clockKeep: "ساعت سرورها را درست نگه دار",
  clockKeepHint: "جایی که NTP بسته است، Dunvex ساعت هر سرور را از روی زمانی که سایت‌های بزرگ HTTPS می‌دهند تنظیم می‌کند (در قطعی اینترنت، از روی سایت‌های داخل کشور). به ساعتی که NTP درستش نگه می‌دارد دست نمی‌زند.",
};

export const clockEn: typeof clockFa = {
  clock: "Clock",
  clockNtp: "kept by NTP",
  clockHttps: "kept by Dunvex from HTTPS sites",
  clockHttpsHome: "kept by Dunvex from the country's own sites",
  clockWaiting: "waiting for NTP",
  clockUnkept: "nothing keeps it right",
  clockOffNote: "clock keeping is off in Settings",
  clockBehind: "{t} behind",
  clockAhead: "{t} ahead",
  clockOnTime: "on time",
  clockFixed: "corrected by {d} {ago}",
  clockPrTls: "so far off that the sites' TLS certificates look expired: set the time by hand once, and Dunvex keeps it from then on",
  clockPrUnreach: "none of the time sites answers",
  clockPrFew: "too few time sites answer",
  clockPrDisagree: "the time sites disagree",
  clockPrPerm: "Dunvex is not allowed to set this server's clock",
  clockPrKernel: "the system refused to set the clock",
  clockWarnTitle: "This server's clock is off",
  clockWarnHint: "Connections fail on a clock that is off: TLS once certificates look expired, Dvx and Velox past two minutes, Shadowsocks 2022 past thirty seconds, MTProto past five.",
  clockKeep: "Keep the servers' clocks right",
  clockKeepHint: "Where NTP is blocked, Dunvex sets each server's clock from the time large HTTPS sites give (in a shutdown, from the country's own sites). It never touches a clock NTP keeps.",
};
