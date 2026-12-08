import type { Dict } from "../../lib/i18n";

export default {
  shSearch: "Код заказа, покупатель, тариф или номер платежа",
  shPeriodAll: "За всё время",
  shPeriodToday: "Сегодня",
  shPeriod7: "7 дней",
  shPeriod30: "30 дней",
  shPeriodMonth: "Месяц",
  shPrevMonth: "Предыдущий месяц",
  shNextMonth: "Следующий месяц",
  shCount: "Заказов: {n}",
  shPaid: "Оплачено: {n}",
  shReceived: "Получено",
  shFromWallets: "Из кошельков реселлеров",
  shUndelivered: "Оплачено, но ещё не применено: {n}",
  shExportPage: "Экспорт этой страницы ({n})",
  shExportAll: "Экспорт всех ({n})",
  shExportHint: "«Эта страница» сохраняет только строки, загруженные на экран; «все» — каждый заказ, который эти фильтры выбирают на сервере.",
  shStale: "Не удалось обновить ({err}); вы видите последние полученные данные.",
  shRetry: "Повторить",
  shNoMatch: "Нет заказов, подходящих под эти фильтры",
  shWalletCsv: "Экспорт всех транзакций",
} satisfies Partial<Dict>;
