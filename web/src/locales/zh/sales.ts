import type { Dict } from "../../lib/i18n";

export default {
  shSearch: "订单号、买家、套餐或付款参考号",
  shPeriodAll: "全部时间",
  shPeriodToday: "今天",
  shPeriod7: "7 天",
  shPeriod30: "30 天",
  shPeriodMonth: "月",
  shPrevMonth: "上个月",
  shNextMonth: "下个月",
  shCount: "{n} 个订单",
  shPaid: "{n} 个已付款",
  shReceived: "已收款",
  shFromWallets: "来自代理商钱包",
  shUndelivered: "{n} 个已付款但尚未生效",
  shExportPage: "导出本页（{n}）",
  shExportAll: "导出全部 {n} 个",
  shExportHint: "“导出本页”只保存屏幕上已加载的行；“导出全部”会从服务器取出这些筛选条件选中的每一个订单。",
  shStale: "无法刷新（{err}）；你看到的是最后收到的数据。",
  shRetry: "重试",
  shNoMatch: "没有符合这些筛选条件的订单",
  shWalletCsv: "导出所有交易",
} satisfies Partial<Dict>;
