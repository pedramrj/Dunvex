// Words for a lost connection and for safe bulk changes, kept apart from
// i18n.tsx (which spreads them into both dictionaries); English must have
// every Persian key.

export const safetyFa = {
  connNoAnswer: "سرور پنل جواب نداد: اینترنت قطع است یا سرور در حال راه‌اندازی دوباره است.",
  connDownTitle: "به سرور پنل دسترسی نیست",
  connDownBody: "ورود شما باطل نشده است؛ به‌محض برقراری اتصال، پنل باز می‌شود.",
  connRetryIn: "تلاش دوباره تا {n} ثانیهٔ دیگر",
  connRetryNow: "الان امتحان کن",
  connBanner: "اتصال به سرور قطع شد و در حال وصل شدن دوباره است. آنچه می‌بینید مال {ago} است.",
  connRetry: "دوباره",
  bkHidden: "{n} مورد از انتخاب با فیلتر فعلی دیده نمی‌شوند",
  bkClearHidden: "برداشتن پنهان‌ها از انتخاب",
  bkConfirmTitle: "{action} برای {n} کاربر",
  bkConfirmBody: "این کار روی همهٔ کاربران انتخاب‌شده انجام می‌شود:",
  bkHiddenWarn: "{n} نفر از این‌ها با فیلتر فعلی در فهرست دیده نمی‌شوند.",
  bkMore: "و {n} نفر دیگر",
  spWeb: "صفحهٔ اشتراک",
  spWebHint: "این گفتگو از صفحهٔ اشتراک آمده است؛ پاسخ همان‌جا دیده می‌شود و به ربات تلگرام نیاز ندارد.",
};

export const safetyEn: Record<keyof typeof safetyFa, string> = {
  connNoAnswer: "The panel's server did not answer: the network is down or it is restarting.",
  connDownTitle: "Can't reach the panel's server",
  connDownBody: "You are still signed in; the panel opens as soon as the connection is back.",
  connRetryIn: "Trying again in {n} s",
  connRetryNow: "Try now",
  connBanner: "The connection to the server was lost; reconnecting. What you see is from {ago}.",
  connRetry: "Retry",
  bkHidden: "{n} selected are hidden by the current filters",
  bkClearHidden: "Unselect hidden",
  bkConfirmTitle: "{action}: {n} users",
  bkConfirmBody: "This applies to every selected user:",
  bkHiddenWarn: "{n} of them are not shown by the current filters.",
  bkMore: "and {n} more",
  spWeb: "Subscription page",
  spWebHint: "This conversation came from the subscription page; the answer shows there and needs no Telegram bot.",
};
