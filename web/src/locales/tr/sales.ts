import type { Dict } from "../../lib/i18n";

export default {
  shSearch: "Sipariş kodu, alıcı, paket veya ödeme referansı",
  shPeriodAll: "Tüm zamanlar",
  shPeriodToday: "Bugün",
  shPeriod7: "7 gün",
  shPeriod30: "30 gün",
  shPeriodMonth: "Ay",
  shPrevMonth: "Önceki ay",
  shNextMonth: "Sonraki ay",
  shCount: "{n} sipariş",
  shPaid: "{n} ödendi",
  shReceived: "Alınan",
  shFromWallets: "Bayi cüzdanlarından",
  shUndelivered: "{n} ödendi ama henüz uygulanmadı",
  shExportPage: "Bu sayfayı dışa aktar ({n})",
  shExportAll: "Tümünü dışa aktar ({n})",
  shExportHint: "“Bu sayfa” yalnızca ekrana yüklenen satırları kaydeder; “tümü” bu filtrelerin seçtiği her siparişi sunucudan alır.",
  shStale: "Yenilenemedi ({err}); gördüğünüz, gelen son veridir.",
  shRetry: "Tekrar dene",
  shNoMatch: "Bu filtrelere uyan sipariş yok",
  shWalletCsv: "Tüm işlemleri dışa aktar",
} satisfies Partial<Dict>;
