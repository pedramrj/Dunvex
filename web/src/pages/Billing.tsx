import { useCallback, useEffect, useMemo, useState } from "react";
import { BadgeCheck, CalendarDays, Check, ChevronLeft, ChevronRight, Clock, CreditCard, Download, ExternalLink, Pencil, Plus, Receipt, Search, ShoppingBag, Trash2, Wallet, X } from "lucide-react";
import { api, BASE, type BillingSettings, type BillingSummary, type Inbound, type Order, type OrderStatus, type OrderTotals, type Plan, type WalletTx } from "../lib/api";
import { firstGap, gigabytesText, given, planLimits, readPaid, type Typed } from "../lib/digits";
import { ago, bytes, cx, date, dateTime } from "../lib/format";
import { monthLabel, monthRange, periodBounds, type Period } from "../lib/period";
import { usePaged } from "../lib/usePaged";
import { useI18n, type Key, type Lang } from "../lib/i18n";
import { Badge, Button, Checkbox, ConfirmButton, CopyField, Dialog, Dot, Empty, ErrorState, FillFirst, IconButton, Input, KV, Label, Needed, Panel, Segmented, Select, Sheet, Skeleton, StatCard, Tabs, Textarea, Toggle, useToast } from "../components/ui";
import { type User } from "../lib/api";
import { PageHead, useSession } from "../App";
import { BUILTIN, currencyLabel, inputText, parseAmount, plainAmount, useMoney, type Currency } from "../lib/money";
import { shortName } from "../components/NetworkMap";

export const orderColor: Record<OrderStatus, string> = {
  pending: "var(--warn)", review: "var(--color-violet)", paid: "var(--ok)", rejected: "var(--bad)", cancelled: "var(--text3)", expired: "var(--text3)",
};

export function OrderBadge({ status }: { status: OrderStatus }) {
  const { t } = useI18n();
  return <Badge color={orderColor[status]}><Dot color={orderColor[status]} size={6} pulse={status === "review"} />{t(("orderStatus_" + status) as Key)}</Badge>;
}

type Tab = "orders" | "plans" | "payments" | "wallets";

/** Selling subscriptions: orders to approve, plans, how buyers pay, resellers' wallets. */
export function BillingPage() {
  const { t, n } = useI18n();
  const { me } = useSession();
  const m = useMoney();
  const owner = me.admin.role === "owner";
  const [sum, setSum] = useState<BillingSummary | null>(null);
  const [err, setErr] = useState("");
  const [tab, setTab] = useState<Tab>("orders");
  const load = useCallback(() => api<BillingSummary>("billing").then(setSum).catch((e) => setErr(e.message)), []);
  useEffect(() => {
    load();
    const id = setInterval(load, 15000);
    return () => clearInterval(id);
  }, [load]);
  if (!sum) return err ? <ErrorState message={err} onRetry={load} /> : <Skeleton className="h-96" />;
  const s = sum.stats;
  return (
    <>
      <PageHead title={t("sales")} sub={sum.settings.shop ? <span className="text-ink3">{t("shopLink")}</span> : t("shopWebHint")}
        action={sum.settings.shop ? <Button icon={<ExternalLink className="size-4" />} onClick={() => window.open(sum.shopUrl, "_blank", "noopener")}>{t("openShop")}</Button> : undefined} />
      {sum.settings.shop && <CopyField value={sum.shopUrl} className="mb-5 max-w-xl" />}
      <div className="grid gap-[var(--gap)] grid-cols-2 sm:grid-cols-3 mb-[var(--gap)]">
        <StatCard dense icon={<ShoppingBag className="size-[18px]" />} label={t("todaySales")} value={<span className="num">{m.amount(s.todayTotal)} <span className="text-[13px] font-normal text-ink3">{m.label()}</span></span>} sub={n(s.todayCount) + " " + t("orderUnit", s.todayCount)} accent="var(--ok)" />
        <StatCard dense icon={<CalendarDays className="size-[18px]" />} label={t("monthSales")} value={<span className="num">{m.amount(s.monthTotal)} <span className="text-[13px] font-normal text-ink3">{m.label()}</span></span>} sub={n(s.monthCount) + " " + t("orderUnit", s.monthCount)} />
        <StatCard dense icon={<Clock className="size-[18px]" />} label={t("waitingApproval")} value={<span className="num">{n(s.review)}</span>} accent={s.review ? "var(--color-violet)" : "var(--text3)"} onClick={() => setTab("orders")} className="col-span-2 sm:col-span-1" />
      </div>
      <Tabs value={tab} onChange={setTab} className="mb-[var(--gap)]" items={[
        { id: "orders", label: t("ordersTab"), count: s.review || undefined },
        { id: "plans", label: t("plansTab") },
        ...(owner ? [{ id: "payments" as Tab, label: t("paymentsTab") }] : []),
        ...((owner || me.admin.role === "finance") && sum.settings.wallet ? [{ id: "wallets" as Tab, label: t("walletsTab") }] : []),
      ]} />
      {tab === "orders" && <Orders onChange={load} />}
      {tab === "plans" && <Plans wallet={sum.settings.wallet} editable={me.admin.role !== "finance"} />}
      {tab === "payments" && owner && <Payments initial={sum.settings} onSaved={load} />}
      {tab === "wallets" && (owner || me.admin.role === "finance") && <Wallets />}
    </>
  );
}

// ---------------------------------------------------------------- orders

const ORDERS_PAGE = 50;
type StatusFilter = "review" | "open" | "paid" | "";

function Orders({ onChange }: { onChange: () => void }) {
  const m = useMoney();
  const { t, lang, n } = useI18n();
  const [filter, setFilter] = useState<StatusFilter>("review");
  const [q, setQ] = useState("");
  const [query, setQuery] = useState(""); // q, once typing pauses
  const [period, setPeriod] = useState<Period>({ mode: "all", month: 0 });
  const [open, setOpen] = useState<Order | null>(null);
  const [recording, setRecording] = useState(false);
  const [totals, setTotals] = useState<OrderTotals | null>(null);
  useEffect(() => { const id = setTimeout(() => setQuery(q.trim()), 300); return () => clearTimeout(id); }, [q]);
  const params = useMemo(() => {
    const p = new URLSearchParams();
    if (filter) p.set("status", filter);
    if (query) p.set("q", query);
    const b = periodBounds(period, lang);
    if (b.from) p.set("from", String(b.from));
    if (b.to) p.set("to", String(b.to));
    return p.toString();
  }, [filter, query, period, lang]);
  const orders = usePaged<Order>("billing/orders?" + params, ORDERS_PAGE, 10000);
  const loadTotals = useCallback(() => api<OrderTotals>("billing/orders/totals?" + params).then(setTotals).catch(() => {}), [params]);
  useEffect(() => {
    setTotals(null);
    loadTotals();
    const id = setInterval(loadTotals, 10000);
    return () => clearInterval(id);
  }, [loadTotals]);
  const done = () => { orders.refresh(); loadTotals(); onChange(); };
  const list = orders.list;
  const month = monthRange(period.month, lang).from;
  const filtered = !!query || period.mode !== "all";
  return (
    <Panel pad={false}>
      <div className="flex flex-col gap-3 p-[var(--pad)] pb-3">
        <div className="flex flex-wrap items-center gap-3">
          <Segmented value={filter} onChange={setFilter} options={[
            { value: "review", label: t("filterWaiting") }, { value: "open", label: t("filterOpen") },
            { value: "paid", label: t("filterPaid") }, { value: "", label: t("all") },
          ]} />
          <Button size="sm" variant="primary" className="ms-auto" icon={<Plus className="size-4" />} onClick={() => setRecording(true)}>{t("slRecord")}</Button>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <label className="relative min-w-0 flex-1 basis-60 max-w-md">
            <Search className="size-4 text-ink3 absolute top-1/2 -translate-y-1/2 start-3 pointer-events-none" aria-hidden />
            <Input type="search" className="ps-9" placeholder={t("shSearch")} aria-label={t("shSearch")} value={q} onChange={(e) => setQ(e.target.value)} />
          </label>
          <Segmented value={period.mode} onChange={(mode) => setPeriod((p) => ({ ...p, mode }))} options={[
            { value: "all", label: t("shPeriodAll") }, { value: "today", label: t("shPeriodToday") },
            { value: "7d", label: t("shPeriod7") }, { value: "30d", label: t("shPeriod30") }, { value: "month", label: t("shPeriodMonth") },
          ]} />
          {period.mode === "month" && (
            <span className="inline-flex items-center gap-1">
              <IconButton label={t("shPrevMonth")} onClick={() => setPeriod((p) => ({ ...p, month: p.month - 1 }))}><ChevronLeft className="size-4 rtl:rotate-180" /></IconButton>
              <span className="min-w-28 text-center text-[13px] font-medium">{monthLabel(month, lang)}</span>
              <IconButton label={t("shNextMonth")} disabled={period.month >= 0} onClick={() => setPeriod((p) => ({ ...p, month: Math.min(0, p.month + 1) }))}><ChevronRight className="size-4 rtl:rotate-180" /></IconButton>
            </span>
          )}
        </div>
        {totals && (
          <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-[12.5px] text-ink3">
            <span>{t("shCount").replace("{n}", n(totals.count))}</span>
            {filter !== "paid" && <span>{t("shPaid").replace("{n}", n(totals.paid))}</span>}
            <span>{t("shReceived")}: <span className="num font-semibold text-ink">{m.amount(totals.received)}</span> {m.label()}
              {totals.byCurrency?.map((c) => <span key={c.currency}> · <span className="num font-semibold text-ink">{m.amount(c.received, c.currency)}</span> {m.label(c.currency)}</span>)}</span>
            {totals.fromWallets > 0 && <span>{t("shFromWallets")}: <span className="num">{m.amount(totals.fromWallets)}</span> {m.label()}</span>}
            {totals.undelivered > 0 && <span className="text-bad">{t("shUndelivered").replace("{n}", n(totals.undelivered))}</span>}
            <span className="ms-auto flex flex-wrap items-center gap-2" title={t("shExportHint")}>
              <Button size="sm" variant="quiet" icon={<Download className="size-4" />} disabled={!list?.length} onClick={() => list && exportOrders(list, m.cur)}>{t("shExportPage").replace("{n}", n(list?.length ?? 0))}</Button>
              <a href={BASE + "billing/orders/export?" + params} download aria-disabled={!totals.count} className={cx(!totals.count && "pointer-events-none opacity-50")}>
                <Button size="sm" variant="soft" icon={<Download className="size-4" />} tabIndex={-1}>{t("shExportAll").replace("{n}", n(totals.count))}</Button>
              </a>
            </span>
          </div>
        )}
        {orders.stale && (
          <p role="status" className="flex flex-wrap items-center gap-2 text-[12.5px] text-warn">
            {t("shStale").replace("{err}", orders.stale)}
            <Button size="sm" variant="quiet" onClick={orders.refresh}>{t("shRetry")}</Button>
          </p>
        )}
      </div>
      <RecordSale open={recording} onClose={() => setRecording(false)} onDone={() => { setRecording(false); setFilter("paid"); done(); }} />
      {orders.err ? <div className="p-[var(--pad)] pt-0"><ErrorState message={orders.err} onRetry={orders.reload} /></div>
        : !list ? <div className="p-[var(--pad)]"><Skeleton className="h-40" /></div>
        : list.length === 0 ? <Empty icon={<Receipt className="size-6" />} title={filtered ? t("shNoMatch") : t("noOrders")} />
        : (
        <ul className="divide-y divide-hair">
          {list.map((o) => (
            <li key={o.id}>
              <button onClick={() => setOpen(o)} className="w-full text-start flex flex-wrap items-center gap-x-4 gap-y-1 px-[var(--pad)] py-3 hover:bg-fg/[.03] transition-colors">
                <span className="mono text-[13px] font-semibold w-24" dir="ltr">{o.code}</span>
                <span className="min-w-0 flex-1">
                  <span className="line-clamp-2 text-[13.5px] font-medium">{t(("orderKind_" + o.kind) as Key)}{o.planName && " · " + o.planName}</span>
                  <span className={cx("block truncate text-[12px] text-ink3", !o.userName && !o.adminName && "sensitive")} dir="auto">{o.userName || o.adminName || o.contact || "—"}</span>
                </span>
                <span className="num text-[13.5px] font-semibold">{m.amount(o.amount, o.currency)} <span className="text-ink3 font-normal text-[12px]">{m.label(o.currency)}</span></span>
                <span className="text-[12px] text-ink3 w-24">{t(("method_" + o.method) as Key)}</span>
                <OrderBadge status={o.status} />
                <span className="text-[12px] text-ink3 w-20 text-end" title={dateTime(o.paidAt || o.createdAt, lang)}>{ago(o.paidAt || o.createdAt, lang)}</span>
              </button>
            </li>
          ))}
        </ul>
      )}
      {list && orders.more && (
        <div className="p-3 flex justify-center"><Button size="sm" variant="quiet" loading={orders.loadingMore} onClick={orders.loadMore}>{t("loadMore")}</Button></div>
      )}
      {open && <OrderSheet order={open} onClose={() => setOpen(null)} onDone={() => { setOpen(null); done(); }} />}
    </Panel>
  );
}

function OrderSheet({ order: o, onClose, onDone }: { order: Order; onClose: () => void; onDone: () => void }) {
  const { t, lang, n } = useI18n();
  const m = useMoney();
  const toast = useToast();
  const [busy, setBusy] = useState("");
  const [reason, setReason] = useState("");
  const [rejecting, setRejecting] = useState(false);
  const act = (what: "approve" | "reject" | "cancel") => {
    setBusy(what);
    api<Order>(`billing/orders/${o.id}/${what}`, { method: "POST", body: what === "reject" ? { reason } : {} })
      .then(() => { toast(what === "approve" ? t("approved") : t("rejected")); onDone(); })
      .catch((e) => toast(e.message, "error"))
      .finally(() => setBusy(""));
  };
  const openStatus = o.status === "pending" || o.status === "review" || o.status === "rejected" || o.status === "expired";
  const canApprove = o.method !== "wallet" && openStatus;
  return (
    <Sheet open onClose={onClose} title={<span dir="ltr" className="mono">{o.code}</span>} sub={t(("orderKind_" + o.kind) as Key) + (o.planName ? " · " + o.planName : "")}
      footer={canApprove ? (
        <div className="flex flex-wrap gap-2 w-full">
          <Button variant="primary" loading={busy === "approve"} icon={<Check className="size-4" />} onClick={() => act("approve")}>{t("approve")}</Button>
          {(o.status === "pending" || o.status === "review") && <Button loading={busy === "reject"} icon={<X className="size-4" />} onClick={() => setRejecting(true)}>{t("reject")}</Button>}
          {o.status === "pending" && <ConfirmButton onConfirm={() => act("cancel")}>{t("cancelOrder")}</ConfirmButton>}
        </div>
      ) : undefined}>
      <div className="flex flex-col gap-5">
        <div className="flex flex-wrap items-center gap-2"><OrderBadge status={o.status} />{o.status === "paid" && !o.doneAt && <Badge color="var(--bad)">{t("notApplied")}</Badge>}</div>
        {o.status === "paid" && !o.doneAt && (
          <p role="status" className="text-[12.5px] leading-6 text-bad">
            {t("deliverRetrying").replace("{n}", n(o.deliverTries ?? 0))}
            {o.deliverError && <span className="block text-ink3" dir="auto">{o.deliverError}</span>}
          </p>
        )}
        <div className="grid grid-cols-2 gap-4">
          <KV label={t("amountField")}><span className="num">{m.amount(o.amount, o.currency)}</span> {m.label(o.currency)}</KV>
          <KV label={t("payMethod")}>{t(("method_" + o.method) as Key)}{o.cryptoAmount && <span className="num text-ink3" dir="ltr"> · {o.cryptoAmount} {o.method === "ton" ? "TON" : "USDT"}</span>}</KV>
          <KV label={t("buyer")}><span className={cx(!o.userName && !o.adminName && "sensitive")} dir="auto">{o.userName || o.adminName || o.contact || "—"}</span></KV>
          <KV label={o.paidAt ? t("paidAt") : t("created")}>{date(o.paidAt || o.createdAt, lang)}</KV>
          {o.contact && o.userName && <KV label={t("note")}><span className="sensitive" dir="auto">{o.contact}</span></KV>}
          {o.payRef && <KV label={t("payRef")}><span className="mono sensitive text-[12px] break-all" dir="ltr">{o.payRef}</span></KV>}
        </div>
        {o.receiptNote && <KV label={t("trackingNote")}><span className="mono sensitive" dir="auto">{o.receiptNote}</span></KV>}
        {o.receipt && (
          <div>
            <Label>{t("receipt")}</Label>
            <a href={`${BASE}billing/orders/${o.id}/receipt`} target="_blank" rel="noopener" className="block mt-1.5">
              <img src={`${BASE}billing/orders/${o.id}/receipt`} alt={t("receipt")} className="sensitive max-h-[420px] w-auto rounded-2xl border border-hair bg-fg/[.03]" />
            </a>
          </div>
        )}
        {o.note && <KV label={t("note")}><span className="sensitive" dir="auto">{o.note}</span></KV>}
        {o.kind !== "topup" && o.method !== "wallet" && <div><Label>{t("orderPage")}</Label><CopyField value={o.page} className="mt-1.5" /></div>}
        {o.userId > 0 && o.status === "paid" && <a className="text-primary2 text-[13px] hover:underline" href={`#/users/${o.userId}`}>{o.userName}</a>}
      </div>
      <Dialog open={rejecting} onClose={() => setRejecting(false)} title={t("reject")} danger
        footer={<><Button onClick={() => setRejecting(false)}>{t("cancel")}</Button><Button variant="danger" loading={busy === "reject"} onClick={() => { setRejecting(false); act("reject"); }}>{t("reject")}</Button></>}>
        <Label>{t("rejectReason")}</Label>
        <Input value={reason} onChange={(e) => setReason(e.target.value)} maxLength={200} className="mt-1.5" autoFocus />
      </Dialog>
    </Sheet>
  );
}

// ---------------------------------------------------------------- plans

const emptyPlan: Plan = { id: 0, name: "", note: "", price: 0, dataLimit: 0, days: 30, ipLimit: 0, inboundIds: [], startOnFirstUse: true, enabled: true, sort: 0, createdAt: 0 };

function Plans({ wallet, editable = true }: { wallet: boolean; editable?: boolean }) {
  const { t, lang, n } = useI18n();
  const m = useMoney();
  const toast = useToast();
  const [list, setList] = useState<Plan[] | null>(null);
  const [edit, setEdit] = useState<Plan | null>(null);
  const [err, setErr] = useState("");
  const load = useCallback(() => api<Plan[]>("billing/plans").then((l) => { setList(l); setErr(""); }).catch((e) => setErr(e.message)), []);
  useEffect(() => { load(); }, [load]);
  const del = (p: Plan) => api(`billing/plans/${p.id}`, { method: "DELETE" }).then(() => { toast(t("deleted")); load(); }).catch((e) => toast(e.message, "error"));
  if (!list) return err ? <ErrorState message={err} onRetry={load} /> : <Skeleton className="h-40" />;
  return (
    <>
      {editable && <div className="flex justify-end mb-3"><Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setEdit({ ...emptyPlan })}>{t("newPlan")}</Button></div>}
      {list.length === 0 ? (
        <Panel><Empty icon={<ShoppingBag className="size-6" />} title={t("noPlans")} hint={t("noPlansHint")}
          action={editable ? <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setEdit({ ...emptyPlan })}>{t("newPlan")}</Button> : undefined} /></Panel>
      ) : (
        <div className="grid gap-[var(--gap)] sm:grid-cols-2 xl:grid-cols-3">
          {list.map((p) => (
            <Panel key={p.id} className={cx(!p.enabled && "opacity-70")}>
              <div className="flex items-start gap-3">
                <div className="min-w-0 flex-1">
                  <div className="text-[16px] font-bold truncate">{p.name}</div>
                  <div className="text-[22px] font-bold mt-1 num">{m.amount(p.price)} <span className="text-[13px] font-normal text-ink3">{m.label()}</span></div>
                  {m.info.currencies.some((c) => c !== m.base && p.prices?.[c]) && (
                    <div className="text-[12.5px] text-ink3 mt-0.5 num">{m.info.currencies.filter((c) => c !== m.base && p.prices?.[c]).map((c) => m.fmt(p.prices![c], c)).join(" · ")}</div>
                  )}
                </div>
                <Badge color={p.enabled ? "var(--ok)" : "var(--text3)"}>{p.enabled ? t("forSale") : t("hidden")}</Badge>
              </div>
              <div className="flex flex-wrap gap-x-4 gap-y-1 mt-3 text-[13px] text-ink2">
                <span>{p.dataLimit ? bytes(p.dataLimit, lang) : t("unlimited")}</span>
                <span>{p.days ? n(p.days) + " " + t("days", p.days) : t("unlimited")}</span>
                {p.ipLimit > 0 && <span>{n(p.ipLimit)} {t("devices", p.ipLimit)}</span>}
                {p.startOnFirstUse && p.days > 0 && <span className="text-ink3">{t("startOnFirst")}</span>}
              </div>
              {wallet && <div className="text-[12.5px] text-ink3 mt-2">{t("resellerPrice")}: <span className="num">{m.amount(p.resellerPrice ?? p.price)}</span> {m.label()}</div>}
              {p.note && <div className="text-[12.5px] text-ink3 mt-2 line-clamp-2">{p.note}</div>}
              <div className="flex gap-1 mt-3 -mb-1">
                {editable && <IconButton label={t("edit")} onClick={() => setEdit({ ...p })}><Pencil className="size-4" /></IconButton>}
                {editable && <ConfirmButton icon={<Trash2 className="size-4" />} onConfirm={() => del(p)}>{t("delete")}</ConfirmButton>}
              </div>
            </Panel>
          ))}
        </div>
      )}
      {edit && <PlanSheet plan={edit} onClose={() => setEdit(null)} onSaved={() => { setEdit(null); load(); }} />}
    </>
  );
}

function PlanSheet({ plan, onClose, onSaved }: { plan: Plan; onClose: () => void; onSaved: () => void }) {
  const { t, n, lang } = useI18n();
  const toast = useToast();
  const m = useMoney();
  const [p, setP] = useState(plan);
  // what is typed in each currency's field, read when saving ("5." stays as typed)
  const [prices, setPrices] = useState<Record<string, string>>(() =>
    Object.fromEntries(m.info.currencies.map((c) => [c, inputText(c === m.base ? plan.price : plan.prices?.[c] ?? 0, m.cur(c))])));
  // the limits as typed: an empty field is not 0, which means "no limit"; so a new plan asks for its data
  const [limits, setLimits] = useState({ gb: plan.id ? gigabytesText(plan.dataLimit) : "", days: String(plan.days), devices: String(plan.ipLimit) });
  const [inbounds, setInbounds] = useState<Inbound[]>([]);
  const [busy, setBusy] = useState(false);
  useEffect(() => { api<Inbound[]>("inbounds").then(setInbounds).catch(() => {}); }, []);
  const set = <K extends keyof Plan>(k: K, v: Plan[K]) => setP((x) => ({ ...x, [k]: v }));
  const amounts = Object.fromEntries(m.info.currencies.map((c) => [c, parseAmount(prices[c] ?? "", m.cur(c))]));
  const { dataLimit: data, days, ipLimit: devices } = planLimits(limits, plan);
  // another currency may stay empty: the plan is not sold in it
  const gap: Key | undefined = firstGap({ price: Object.values(amounts).includes(null) ? null : amounts[m.base] || null, dataLimit: data, duration: days, deviceLimit: devices });
  const save = () => {
    if (gap) return;
    setBusy(true);
    const { [m.base]: price, ...others } = amounts;
    const body = { ...p, price, prices: others, dataLimit: data, days, ipLimit: devices };
    api<Plan>(p.id ? `billing/plans/${p.id}` : "billing/plans", { method: p.id ? "PUT" : "POST", body })
      .then(() => { toast(t("saved")); onSaved(); })
      .catch((e) => toast(e.message, "error"))
      .finally(() => setBusy(false));
  };
  return (
    <Sheet open onClose={onClose} title={p.id ? t("editPlan") : t("newPlan")}
      footer={<div className="flex items-center gap-2 min-w-0"><Button variant="primary" loading={busy} disabled={!!gap} onClick={save}>{t("save")}</Button><Button onClick={onClose}>{t("cancel")}</Button><FillFirst gap={gap} /></div>}>
      <div className="flex flex-col gap-4">
        <label><Label>{t("planName")}</Label><Input value={p.name} maxLength={60} onChange={(e) => set("name", e.target.value)} autoFocus /></label>
        {m.info.currencies.map((c) => (
          <label key={c}><Label hint={amounts[c] ? m.fmt(amounts[c], c) : amounts[c] === null || c === m.base ? <Needed /> : t("priceOtherHint")}>{t("priceIn").replace("{c}", m.label(c))}</Label>
            <Input inputMode="decimal" className="num" dir="ltr" value={prices[c] ?? ""} aria-invalid={amounts[c] === null || undefined} onChange={(e) => { const v = e.target.value; setPrices((x) => ({ ...x, [c]: v })); }} /></label>
        ))}
        <div className="grid grid-cols-2 items-end gap-3">
          <label><Label hint={data === null ? <Needed /> : data ? bytes(data, lang, 2) : t("unlimited")}>{t("dataGB")}</Label>
            <Input type="number" min={0} className="num" dir="ltr" value={limits.gb} onChange={(e) => setLimits({ ...limits, gb: e.target.value })} /></label>
          <label><Label hint={days === null ? <Needed /> : days ? n(days) + " " + t("days", days) : t("unlimited")}>{t("daysField")}</Label>
            <Input type="number" min={0} inputMode="numeric" className="num" dir="ltr" value={limits.days} onChange={(e) => setLimits({ ...limits, days: e.target.value })} /></label>
        </div>
        <label><Label hint={devices === null ? <Needed /> : devices ? n(devices) + " " + t("devices", devices) : t("unlimited")}>{t("devicesField")}</Label>
          <Input type="number" min={0} max={100} inputMode="numeric" className="num" dir="ltr" value={limits.devices} onChange={(e) => setLimits({ ...limits, devices: e.target.value })} /></label>
        <Toggle checked={p.startOnFirstUse} onChange={(v) => set("startOnFirstUse", v)} label={t("startOnFirst")} />
        <Toggle checked={p.enabled} onChange={(v) => set("enabled", v)} label={t("forSale")} />
        {inbounds.length > 0 && (
          <div>
            <Toggle checked={p.inboundIds.length === 0} label={t("trAllProtocols")} hint={t("planAllProtocolsHint")}
              onChange={(v) => set("inboundIds", v ? [] : inbounds.map((ib) => ib.id))} />
            {p.inboundIds.length > 0 && (
              <div className="mt-3 grid sm:grid-cols-2 gap-2">
                {inbounds.map((ib) => {
                  const on = p.inboundIds.includes(ib.id);
                  const pick = (v: boolean) => {
                    const next = v ? [...p.inboundIds, ib.id] : p.inboundIds.filter((x) => x !== ib.id);
                    set("inboundIds", next.length === inbounds.length ? [] : next);
                  };
                  const title = ib.remark || shortName[ib.preset] || ib.name || ib.preset;
                  return (
                    <div key={ib.id} className={cx("flex items-center gap-2.5 rounded-xl border px-3 py-2", on ? "border-primary/40 bg-primary/8" : "border-hair", !ib.enabled && "opacity-60")}>
                      <Checkbox checked={on} onChange={pick} label={title} />
                      <button type="button" className="min-w-0 flex-1 text-start" onClick={() => pick(!on)}>
                        <bdi dir="ltr" className="block truncate text-[13px] font-medium">{title}</bdi>
                        <span dir="ltr" className="block truncate text-[11.5px] text-ink3">{ib.name}{ib.port ? " · :" + ib.port : ""}</span>
                      </button>
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        )}
        <label><Label>{t("note")}</Label><Textarea value={p.note} maxLength={200} rows={2} onChange={(e) => set("note", e.target.value)} /></label>
      </div>
    </Sheet>
  );
}

// ---------------------------------------------------------------- payments

function Payments({ initial, onSaved }: { initial: BillingSettings; onSaved: () => void }) {
  const { t, lang } = useI18n();
  const toast = useToast();
  const { reload } = useSession();
  const [s, setS] = useState<Typed<BillingSettings>>({ ...initial, cards: initial.cards?.length ? initial.cards : [], currencies: initial.currencies ?? [initial.currencyCode], customCurrencies: initial.customCurrencies ?? [] });
  const all: Currency[] = [...BUILTIN, ...s.customCurrencies.filter((c) => /^[A-Z]{3,5}$/.test(c.code) && !BUILTIN.some((b) => b.code === c.code)).map((c) => ({ ...c, custom: true }))];
  const curOf = (code: string) => all.find((c) => c.code === code) ?? { code, decimals: 0 };
  const [rate, setRate] = useState(() => inputText(initial.usdtRate, curOf(initial.currencyCode)));
  const [tonRate, setTonRate] = useState(() => inputText(initial.tonRate ?? 0, curOf(initial.currencyCode)));
  const [busy, setBusy] = useState(false);
  const set = <K extends keyof BillingSettings>(k: K, v: Typed<BillingSettings>[K]) => setS((x) => ({ ...x, [k]: v }));
  const usdtRate = parseAmount(rate, curOf(s.currencyCode)), ton = parseAmount(tonRate, curOf(s.currencyCode));
  const gap = firstGap({ usdtRateIn: usdtRate, tonRateIn: ton, orderHours: s.orderHours, discount: s.discount });
  const save = () => {
    if (gap) return;
    setBusy(true);
    api("billing/settings", { method: "PUT", body: { ...s, usdtRate, tonRate: ton } }).then(() => { toast(t("saved")); onSaved(); reload(); }).catch((e) => toast(e.message, "error")).finally(() => setBusy(false));
  };
  const card = (i: number, k: "number" | "holder" | "bank" | "currency", v: string) => set("cards", s.cards.map((c, j) => (j === i ? { ...c, [k]: v } : c)));
  const setBase = (code: string) => setS((x) => ({ ...x, currencyCode: code, currencies: [code, ...x.currencies.filter((c) => c !== code)] }));
  const turn = (code: string, on: boolean) => set("currencies", on ? [...s.currencies, code] : s.currencies.filter((c) => c !== code));
  const own = (i: number, k: keyof Currency, v: string | number) => set("customCurrencies", s.customCurrencies.map((c, j) => (j === i ? { ...c, [k]: v } : c)));
  return (
    <div className="grid gap-[var(--gap)] xl:grid-cols-2 items-start">
      <Panel title={t("sales")} icon={<ShoppingBag className="size-4" />}>
        <div className="flex flex-col gap-4">
          <Toggle checked={s.shop} onChange={(v) => set("shop", v)} label={t("shopWeb")} hint={t("shopWebHint")} />
          <Toggle checked={s.bot} onChange={(v) => set("bot", v)} label={t("shopBot")} hint={t("shopBotHint")} />
          <div className="grid grid-cols-2 gap-3">
            <label><Label>{t("shopTitle")}</Label><Input value={s.title} maxLength={60} onChange={(e) => set("title", e.target.value)} /></label>
            <label><Label hint={t("baseCurrencyHint")}>{t("baseCurrency")}</Label>
              <Select value={s.currencyCode} onChange={setBase} options={all.map((c) => ({ value: c.code, label: c.code + " · " + currencyLabel(c, lang) }))} /></label>
          </div>
          {s.currencyCode !== initial.currencyCode && <p role="status" className="text-[12.5px] leading-6 text-warn">{t("baseCurrencyWarn")}</p>}
          <label><Label>{t("supportLink")}</Label><Input dir="ltr" className="sensitive" value={s.support} onChange={(e) => set("support", e.target.value)} /></label>
          <label><Label hint={s.orderHours === null ? <Needed /> : undefined}>{t("orderHours")}</Label><Input type="number" min={1} inputMode="numeric" dir="ltr" className="num w-32" value={s.orderHours ?? ""} onChange={(e) => set("orderHours", given(e.target.value))} /></label>
        </div>
      </Panel>
      <Panel title={t("currencies")} sub={t("currenciesHint")} icon={<Wallet className="size-4" />}>
        <div className="flex flex-wrap gap-2">
          {all.map((c) => (
            <span key={c.code} className={cx("inline-flex items-center gap-2 rounded-xl border px-3 py-1.5", s.currencies.includes(c.code) ? "border-primary/40 bg-primary/8" : "border-hair")}>
              <Checkbox checked={s.currencies.includes(c.code)} onChange={(v) => c.code !== s.currencyCode && turn(c.code, v)} label={c.code} />
              <span className="text-[13px]"><bdi dir="ltr" className="font-medium">{c.code}</bdi> <span className="text-ink3">{currencyLabel(c, lang)}</span></span>
            </span>
          ))}
        </div>
        <div className="mt-5">
          <Label hint={t("customCurrenciesHint")}>{t("customCurrencies")}</Label>
          <div className="flex flex-col gap-2 mt-1.5">
            {s.customCurrencies.map((c, i) => (
              <div key={i} className="grid grid-cols-[1fr_1fr_88px_auto] gap-2 items-center">
                <Input dir="ltr" className="mono" aria-label={t("currencyCode")} placeholder={t("currencyCode")} maxLength={5} value={c.code} onChange={(e) => own(i, "code", e.target.value.toUpperCase().replace(/[^A-Z]/g, ""))} />
                <Input dir="auto" aria-label={t("currencySymbol")} placeholder={t("currencySymbol")} maxLength={12} value={c.symbol ?? ""} onChange={(e) => own(i, "symbol", e.target.value)} />
                <Input type="number" min={0} max={6} dir="ltr" className="num" inputMode="numeric" aria-label={t("currencyDecimals")} placeholder={t("currencyDecimals")} value={c.decimals} onChange={(e) => { const v = given(e.target.value); if (v !== null) own(i, "decimals", Math.min(6, v)); }} />
                <IconButton label={t("delete")} tone="danger" onClick={() => setS((x) => ({ ...x, customCurrencies: x.customCurrencies.filter((_, j) => j !== i), currencies: x.currencies.filter((code) => code !== c.code || code === x.currencyCode) }))}><Trash2 className="size-4" /></IconButton>
              </div>
            ))}
            <Button icon={<Plus className="size-4" />} onClick={() => set("customCurrencies", [...s.customCurrencies, { code: "", symbol: "", decimals: 2 }])}>{t("addCurrency")}</Button>
          </div>
        </div>
      </Panel>
      <Panel title={t("cardToCard")} icon={<CreditCard className="size-4" />}>
        <Toggle checked={s.card} onChange={(v) => set("card", v)} label={t("cardToCard")} hint={t("cardToCardHint")} />
        <div className="flex flex-col gap-3 mt-4">
          {s.cards.map((c, i) => (
            <div key={i} className="grid grid-cols-[1fr_auto] gap-2 rounded-2xl border border-hair p-3">
              <Input dir="ltr" className="num sensitive" placeholder={t("cardNumber")} value={c.number} onChange={(e) => card(i, "number", e.target.value)} />
              <IconButton label={t("delete")} tone="danger" onClick={() => set("cards", s.cards.filter((_, j) => j !== i))}><Trash2 className="size-4" /></IconButton>
              <div className="grid grid-cols-2 gap-2 col-span-2">
                <Input className="sensitive" placeholder={t("cardHolder")} value={c.holder} onChange={(e) => card(i, "holder", e.target.value)} />
                <Input placeholder={t("bank")} value={c.bank} onChange={(e) => card(i, "bank", e.target.value)} />
              </div>
              {s.currencies.length > 1 && (
                <label className="col-span-2"><Label>{t("cardCurrency")}</Label>
                  <Select value={c.currency || s.currencyCode} onChange={(v) => card(i, "currency", v === s.currencyCode ? "" : v)} options={s.currencies.map((x) => ({ value: x, label: x + " · " + currencyLabel(curOf(x), lang) }))} /></label>
              )}
            </div>
          ))}
          <Button icon={<Plus className="size-4" />} onClick={() => set("cards", [...s.cards, { number: "", holder: "", bank: "" }])}>{t("addCard")}</Button>
        </div>
      </Panel>
      <Panel title={t("zarinpal")} icon={<BadgeCheck className="size-4" />}>
        <div className="flex flex-col gap-4">
          <Toggle checked={s.zarinpal} onChange={(v) => set("zarinpal", v)} label={t("zarinpal")} hint={t("zarinpalTakes")} />
          <label><Label>{t("merchantId")}</Label><Input dir="ltr" className="mono sensitive" value={s.zarinpalMerchant} maxLength={36} onChange={(e) => set("zarinpalMerchant", e.target.value.trim())} /></label>
          <Toggle checked={s.zarinpalSandbox} onChange={(v) => set("zarinpalSandbox", v)} label={t("sandbox")} hint={t("sandboxHint")} />
        </div>
      </Panel>
      <Panel title={t("usdtPay")} icon={<Wallet className="size-4" />}>
        <div className="flex flex-col gap-4">
          <Toggle checked={s.usdt} onChange={(v) => set("usdt", v)} label={t("usdtPay")} hint={t("usdtHint")} />
          <label><Label>{t("usdtAddress")}</Label><Input dir="ltr" className="mono sensitive" value={s.usdtAddress} maxLength={34} onChange={(e) => set("usdtAddress", e.target.value.trim())} /></label>
          <div className="grid grid-cols-2 gap-3">
            <label><Label hint={t("usdtRateHint").replace("{c}", currencyLabel(curOf(s.currencyCode), lang))}>{t("usdtRateIn").replace("{c}", currencyLabel(curOf(s.currencyCode), lang))}</Label>
              <Input inputMode="decimal" dir="ltr" className="num" value={rate} aria-invalid={usdtRate === null || undefined} onChange={(e) => setRate(e.target.value)} /></label>
            <label><Label>{t("tronKey")}</Label><Input dir="ltr" className="mono sensitive" value={s.tronApiKey} onChange={(e) => set("tronApiKey", e.target.value.trim())} /></label>
          </div>
        </div>
      </Panel>
      <Panel title={t("tonPay")} icon={<Wallet className="size-4" />}>
        <div className="flex flex-col gap-4">
          <Toggle checked={!!s.tonUsdt} onChange={(v) => set("tonUsdt", v)} label={t("tonUsdtPay")} hint={t("tonUsdtHint")} />
          <Toggle checked={!!s.ton} onChange={(v) => set("ton", v)} label={t("tonCoinPay")} hint={t("tonCoinHint")} />
          <label><Label>{t("tonAddress")}</Label><Input dir="ltr" className="mono sensitive" value={s.tonAddress ?? ""} maxLength={67} onChange={(e) => set("tonAddress", e.target.value.trim())} /></label>
          <label><Label hint={t("tonRateHint").replace("{c}", currencyLabel(curOf(s.currencyCode), lang))}>{t("tonRateIn").replace("{c}", currencyLabel(curOf(s.currencyCode), lang))}</Label>
            <Input inputMode="decimal" dir="ltr" className="num" value={tonRate} aria-invalid={ton === null || undefined} onChange={(e) => setTonRate(e.target.value)} /></label>
        </div>
      </Panel>
      <Panel title={t("resellerWallet")} icon={<Wallet className="size-4" />}>
        <div className="flex flex-col gap-4">
          <Toggle checked={s.wallet} onChange={(v) => set("wallet", v)} label={t("resellerWallet")} hint={t("resellerWalletHint")} />
          <label><Label hint={s.discount === null ? <Needed /> : undefined}>{t("discount")}</Label><Input type="number" min={0} max={90} inputMode="numeric" dir="ltr" className="num w-32" value={s.discount ?? ""} onChange={(e) => { const v = given(e.target.value); set("discount", v === null ? null : Math.min(90, v)); }} /></label>
        </div>
      </Panel>
      <div className="xl:col-span-2 flex items-center justify-end gap-3">
        <span role="status" className="min-w-0 text-[12.5px] text-ink3">{gap && t("asFillFirst").replace("{field}", t(gap).replace("{c}", currencyLabel(curOf(s.currencyCode), lang)))}</span>
        <Button variant="primary" loading={busy} disabled={!!gap} onClick={save}>{t("save")}</Button></div>
    </div>
  );
}

// ---------------------------------------------------------------- reseller wallets (owner)

function Wallets() {
  const { t } = useI18n();
  const m = useMoney();
  const toast = useToast();
  const [list, setList] = useState<{ id: number; username: string; balance: number }[] | null>(null);
  const [adjust, setAdjust] = useState<{ id: number; username: string } | null>(null);
  const [history, setHistory] = useState<{ id: number; username: string } | null>(null);
  const [amount, setAmount] = useState("");
  const [note, setNote] = useState("");
  const [err, setErr] = useState("");
  const load = useCallback(() => api<{ id: number; username: string; balance: number }[]>("billing/wallets").then((l) => { setList(l); setErr(""); }).catch((e) => setErr(e.message)), []);
  useEffect(() => { load(); }, [load]);
  const change = parseAmount(amount, m.cur(), true);
  const save = () => {
    if (!adjust || !change) return;
    api(`billing/wallets/${adjust.id}`, { method: "POST", body: { amount: change, note } })
      .then(() => { toast(t("saved")); setAdjust(null); load(); })
      .catch((e) => toast(e.message, "error"));
  };
  if (!list) return err ? <ErrorState message={err} onRetry={load} /> : <Skeleton className="h-40" />;
  return (
    <Panel pad={false}>
      {list.length === 0 ? <Empty icon={<Wallet className="size-6" />} title={t("noTransactions")} /> : (
        <ul className="divide-y divide-hair">
          {list.map((w) => (
            <li key={w.id} className="flex items-center gap-3 px-[var(--pad)] py-3">
              <span className="flex-1 font-medium" dir="ltr">{w.username}</span>
              <span className="num font-semibold">{m.amount(w.balance)} <span className="text-ink3 font-normal text-[12px]">{m.label()}</span></span>
              <Button size="sm" onClick={() => setHistory(w)}>{t("walletHistory")}</Button>
              <Button size="sm" onClick={() => { setAmount(""); setNote(""); setAdjust(w); }}>{t("adjustBalance")}</Button>
            </li>
          ))}
        </ul>
      )}
      <Dialog open={!!adjust} onClose={() => setAdjust(null)} title={t("adjustBalance") + (adjust ? " · " + adjust.username : "")}
        footer={<><Button onClick={() => setAdjust(null)}>{t("cancel")}</Button><Button variant="primary" disabled={!change} onClick={save}>{t("save")}</Button></>}>
        <Label hint={change ? m.fmt(change) : t("adjustHint")}>{t("amountField")}</Label>
        <Input dir="ltr" className="num mt-1.5 aria-invalid:border-bad/60" value={amount} aria-invalid={change === null || undefined} onChange={(e) => setAmount(e.target.value)} autoFocus />
        <Label>{t("note")}</Label>
        <Input className="mt-1.5 sensitive" value={note} maxLength={120} onChange={(e) => setNote(e.target.value)} />
      </Dialog>
      <Sheet open={!!history} onClose={() => setHistory(null)} title={t("walletHistory")} sub={history?.username}>
        {history && <WalletHistory path={`billing/wallets/${history.id}`} />}
      </Sheet>
    </Panel>
  );
}

/** A wallet's lines a page at a time, with every line as a CSV file. */
export function WalletHistory({ path, refreshMs = 0 }: { path: string; refreshMs?: number }) {
  const { t, lang } = useI18n();
  const h = usePaged<WalletTx>(path, 50, refreshMs);
  return (
    <div>
      <div className="flex justify-end mb-2">
        <a href={BASE + path + "?format=csv"} download><Button size="sm" variant="soft" icon={<Download className="size-4" />} tabIndex={-1}>{t("shWalletCsv")}</Button></a>
      </div>
      {h.err ? <ErrorState message={h.err} onRetry={h.reload} /> : !h.list ? <Skeleton className="h-32" /> : <TxList txs={h.list} lang={lang} />}
      {h.stale && (
        <p role="status" className="flex flex-wrap items-center gap-2 mt-2 text-[12.5px] text-warn">
          {t("shStale").replace("{err}", h.stale)}
          <Button size="sm" variant="quiet" onClick={h.refresh}>{t("shRetry")}</Button>
        </p>
      )}
      {h.list && h.more && (
        <div className="mt-2 flex justify-center"><Button size="sm" variant="quiet" loading={h.loadingMore} onClick={h.loadMore}>{t("loadMore")}</Button></div>
      )}
    </div>
  );
}

export function TxList({ txs, lang }: { txs: WalletTx[]; lang: Lang }) {
  const { t } = useI18n();
  const m = useMoney();
  if (txs.length === 0) return <Empty icon={<Wallet className="size-6" />} title={t("noTransactions")} />;
  return (
    <ul className="divide-y divide-hair">
      {txs.map((x) => (
        <li key={x.id} className="flex items-center gap-3 py-2.5">
          <span className={cx("num font-semibold w-32", x.amount >= 0 ? "text-online" : "text-bad")} dir="ltr">{x.amount >= 0 ? "+" : ""}{m.amount(x.amount)}</span>
          <span className="flex-1 min-w-0 truncate text-[13px] sensitive" dir="auto">{x.note}</span>
          <span className="num text-[12px] text-ink3">{m.amount(x.balance)} {m.label()}</span>
          <span className="text-[12px] text-ink3 w-20 text-end">{ago(x.at, lang)}</span>
        </li>
      ))}
    </ul>
  );
}

// ---------------------------------------------------------------- a sale taken outside the panel

/** Saves the orders on screen as a CSV file. */
function exportOrders(list: Order[], cur: (code?: string) => Currency) {
  // text that came from buyers (a contact, a note) must not run as a formula in a spreadsheet
  const cell = (v: unknown) => { const t = String(v ?? ""); return /^[=+\-@\t\r]/.test(t) ? "'" + t : t; };
  const q = (v: unknown) => `"${cell(v).replace(/"/g, '""')}"`;
  const rows = [["code", "kind", "plan", "amount", "currency", "method", "status", "buyer", "created", "paid"].join(","),
    ...list.map((o) => [o.code, o.kind, o.planName, plainAmount(o.amount, cur(o.currency)), cur(o.currency).custom ? cur(o.currency).symbol : cur(o.currency).code, o.method, o.status, o.userName || o.adminName || o.contact,
      new Date(o.createdAt * 1000).toISOString(), o.paidAt ? new Date(o.paidAt * 1000).toISOString() : ""].map(q).join(","))];
  const a = document.createElement("a");
  a.href = URL.createObjectURL(new Blob(["﻿" + rows.join("\n")], { type: "text/csv" }));
  a.download = `dunvex-orders-${new Date().toISOString().slice(0, 10)}.csv`;
  a.click();
  URL.revokeObjectURL(a.href);
}

/** Records a sale paid outside the panel (cash, a transfer checked by hand) and applies it at once. */
function RecordSale({ open, onClose, onDone }: { open: boolean; onClose: () => void; onDone: () => void }) {
  const { t } = useI18n();
  const m = useMoney();
  const [cur, setCur] = useState(m.base);
  const priceIn = (p: Plan) => (cur === m.base ? p.price : p.prices?.[cur] ?? 0);
  const toast = useToast();
  const [plans, setPlans] = useState<Plan[]>([]);
  const [users, setUsers] = useState<User[]>([]);
  const [kind, setKind] = useState<"new" | "renew">("new");
  const [planId, setPlanId] = useState("");
  const [userId, setUserId] = useState("");
  const [amount, setAmount] = useState("");
  const [contact, setContact] = useState("");
  const [note, setNote] = useState("");
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    if (!open) return;
    api<Plan[]>("billing/plans").then((p) => { setPlans(p); if (p[0]) setPlanId((v) => v || String(p[0].id)); }).catch(() => {});
    api<User[]>("users").then(setUsers).catch(() => {});
  }, [open]);
  const plan = plans.find((p) => String(p.id) === planId);
  const paid = readPaid(amount, m.cur(cur).decimals); // an empty field is the plan's price
  const save = () => {
    setBusy(true);
    api<Order>("billing/orders", { method: "POST", body: { kind, planId: Number(planId), userId: Number(userId) || 0, amount: paid, currency: cur, contact, note } })
      .then((o) => { toast(t("slRecorded").replace("{code}", o.code)); setAmount(""); setContact(""); setNote(""); onDone(); })
      .catch((e) => toast(e.message, "error"))
      .finally(() => setBusy(false));
  };
  const ok = !!plan && (kind === "new" || !!userId) && paid !== null;
  return (
    <Dialog open={open} onClose={onClose} title={t("slRecord")}
      footer={<><Button onClick={onClose}>{t("cancel")}</Button><Button variant="primary" loading={busy} disabled={!ok} onClick={save}>{t("slSave")}</Button></>}>
      <p className="text-[13px] text-ink2 mb-4">{t("slHint")}</p>
      <div className="flex flex-col gap-4">
        <Segmented value={kind} onChange={setKind} options={[{ value: "new", label: t("anKindNew") }, { value: "renew", label: t("anKindRenew") }]} />
        {m.info.currencies.length > 1 && (
          <div>
            <Label>{t("currency")}</Label>
            <Segmented value={cur} onChange={setCur} options={m.info.currencies.map((c) => ({ value: c, label: m.label(c) }))} />
          </div>
        )}
        <div>
          <Label>{t("slPlan")}</Label>
          <Select value={planId} onChange={setPlanId} options={plans.map((p) => ({ value: String(p.id), label: p.name + (priceIn(p) ? " · " + m.fmt(priceIn(p), cur) : "") }))} />
        </div>
        {kind === "renew" && (
          <div>
            <Label>{t("slUser")}</Label>
            <Select value={userId} onChange={setUserId} options={[{ value: "", label: "—" }, ...users.map((u) => ({ value: String(u.id), label: u.name }))]} />
          </div>
        )}
        <div>
          <Label hint={paid ? m.fmt(paid, cur) : plan ? t("slAmountHint").replace("{v}", m.fmt(priceIn(plan), cur)) : undefined}>{t("slAmount")}</Label>
          <Input inputMode="decimal" value={amount} aria-invalid={paid === null || undefined} onChange={(e) => setAmount(e.target.value)} placeholder={plan ? inputText(priceIn(plan), m.cur(cur)) : ""} dir="ltr" />
        </div>
        <div>
          <Label>{t("slContact")}</Label>
          <Input className="sensitive" value={contact} onChange={(e) => setContact(e.target.value)} dir="auto" />
        </div>
        <div>
          <Label>{t("slNote")}</Label>
          <Input className="sensitive" value={note} onChange={(e) => setNote(e.target.value)} dir="auto" />
        </div>
      </div>
    </Dialog>
  );
}
