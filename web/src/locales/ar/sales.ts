import type { Dict } from "../../lib/i18n";

export default {
  shSearch: "رمز الطلب أو المشتري أو الباقة أو مرجع الدفع",
  shPeriodAll: "كل الأوقات",
  shPeriodToday: "اليوم",
  shPeriod7: "٧ أيام",
  shPeriod30: "٣٠ يومًا",
  shPeriodMonth: "الشهر",
  shPrevMonth: "الشهر السابق",
  shNextMonth: "الشهر التالي",
  shCount: "الطلبات: {n}",
  shPaid: "المدفوعة: {n}",
  shReceived: "المستلَم",
  shFromWallets: "من محافظ الموزّعين",
  shUndelivered: "مدفوعة ولم تُطبَّق بعد: {n}",
  shExportPage: "تصدير هذه الصفحة ({n})",
  shExportAll: "تصدير الكل ({n})",
  shExportHint: "«هذه الصفحة» تحفظ الصفوف المحمّلة على الشاشة فقط؛ أما «الكل» فيجلب من الخادم كل طلب تختاره هذه المرشّحات.",
  shStale: "تعذّر التحديث ({err})؛ ما تراه هو آخر بيانات وصلت.",
  shRetry: "إعادة المحاولة",
  shNoMatch: "لا توجد طلبات تطابق هذه المرشّحات",
  shWalletCsv: "تصدير كل المعاملات",
} satisfies Partial<Dict>;
