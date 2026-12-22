import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import {
  Activity, ArrowLeft, ArrowRight, BadgeDollarSign, CalendarClock, ChartArea, Cpu, Download, ExternalLink, Gauge, Globe2, HeartPulse, LayoutDashboard,
  MonitorSmartphone, Network, RadioTower, Route as RouteIcon, Server, ShieldAlert, ShieldBan, ShieldCheck, ShoppingBag, Smartphone, UserPlus, Users as UsersIcon, Waypoints,
} from "lucide-react";
import { api, type AnalyticsData, type AnalyticsDrill, type AnalyticsLive, type APart, type ARange, type AServer, type Group } from "../lib/api";
import { ago, bytes, cx, date, groupColor, groups, regionName, speed, statusMeta } from "../lib/format";
import { useI18n, type Key } from "../lib/i18n";
import { useMoney } from "../lib/money";
import { isRTL, factSep } from "../lib/langs";
import { operatorName } from "../lib/operators";
import { Badge, Button, ErrorState, Panel, Segmented, Sheet, Skeleton } from "../components/ui";
import { BarList, Columns, Delta, Dial, Figure, HeatWeek, Kpi, LiveChart, MiniMeter, SegBar, TimeChart, VIZ, type BarItem } from "../components/viz";
import { navigate, PageHead } from "../App";
import { liveStreaming, useLive, useLiveEvents } from "../lib/live";
import { aboutSupport, eventText } from "../lib/events";
import { Flag } from "../components/Flag";

type Tab = "overview" | "traffic" | "users" | "protocols" | "servers" | "operators" | "sales" | "security" | "health";
const TABS: { id: Tab; icon: typeof Activity }[] = [
  { id: "overview", icon: LayoutDashboard }, { id: "traffic", icon: ChartArea }, { id: "users", icon: UsersIcon }, { id: "protocols", icon: RouteIcon },
  { id: "servers", icon: Server }, { id: "operators", icon: Globe2 }, { id: "sales", icon: ShoppingBag }, { id: "security", icon: ShieldCheck }, { id: "health", icon: HeartPulse },
];
type Dim = "protocol" | "server" | "operator" | "country" | "user" | "plan";
type Drill = { dim: Dim; key: string; label?: string };

const tz = () => -new Date().getTimezoneOffset();
const KIND_COLOR: Record<AServer["kind"], string> = { local: VIZ[0], server: VIZ[2], relay: VIZ[5], bridge: VIZ[3] };

/** Formatters shared by every section. */
function useFmt() {
  const { lang, n, pc, t } = useI18n();
  const m = useMoney();
  return useMemo(() => ({
    b: (v: number) => bytes(v, lang),
    b0: (v: number) => bytes(v, lang, 0),
    rate: (v: number) => speed(v, lang),
    n: (v: number) => n(v),
    pc: (v: number) => pc(v, v < 10 ? 1 : 0),
    money: (v: number) => m.fmt(v),
    users: (v: number) => t("anUsersN").replace("{n}", n(v)),
    op: (asn: number | string, org?: string) => operatorName(Number(asn) || undefined, org, lang) || "AS" + asn,
    cc: (cc?: string) => (cc ? regionName(cc, lang) : t("wUnknown")),
  }), [lang, n, pc, t, m]);
}

export function AnalyticsPage({ arg }: { arg?: string }) {
  const { t } = useI18n();
  const tab: Tab = TABS.some((x) => x.id === arg) ? (arg as Tab) : "overview";
  const [range, setRange] = useState<ARange>(() => {
    try { return (localStorage.getItem("dvx-an-range") as ARange) || "7d"; } catch { return "7d"; }
  });
  const [d, setD] = useState<AnalyticsData | null>(null);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const live = useLive();
  const [drills, setDrills] = useState<Drill[]>([]);
  const seq = useRef(0);

  const load = useCallback((quiet = false) => {
    const my = ++seq.current;
    if (!quiet) setBusy(true);
    api<AnalyticsData>(`analytics?range=${range}&tz=${tz()}`)
      .then((r) => { if (my === seq.current) { setD(r); setErr(""); } })
      .catch((e) => my === seq.current && setErr(e.message))
      .finally(() => my === seq.current && setBusy(false));
  }, [range]);
  useEffect(() => {
    try { localStorage.setItem("dvx-an-range", range); } catch {}
    load();
    const id = setInterval(() => load(true), 30000);
    return () => clearInterval(id);
  }, [load, range]);

  const open = useCallback((x: Drill) => setDrills((s) => [...s, x]), []);
  const fmt = useFmt();

  const exportCSV = () => {
    if (!d) return;
    const rows = [["time", "download", "upload"].join(","), ...d.traffic.series.map((p) => [new Date(p.t * 1000).toISOString(), p.down, p.up].join(","))];
    const a = document.createElement("a");
    a.href = URL.createObjectURL(new Blob([rows.join("\n")], { type: "text/csv" }));
    a.download = `dunvex-analytics-${range}.csv`;
    a.click();
    URL.revokeObjectURL(a.href);
  };

  if (!d) return err ? <ErrorState message={err} onRetry={() => load()} /> : <Skeleton className="h-[70vh]" />;
  return (
    <div>
      <PageHead title={t("anTitle")} sub={t("anSub")}
        action={<>
          <span className="stat-chip">
            <span className={cx("led", live && "on live")} />{t("anLive")}
          </span>
          <Segmented value={range} onChange={setRange} options={(["24h", "7d", "30d", "90d"] as ARange[]).map((r) => ({ value: r, label: t(("anRange_" + r) as Key) }))} />
          <Button size="sm" icon={<Download className="size-4" />} onClick={exportCSV}>{t("anExport")}</Button>
        </>} />
      <div className="lux-tabs mb-5" role="tablist" aria-label={t("anTitle")}>
        {TABS.map((x) => (
          <button key={x.id} type="button" role="tab" aria-selected={tab === x.id} onClick={() => navigate("analytics", x.id === "overview" ? undefined : x.id)}>
            <x.icon />{t(("anTab_" + x.id) as Key)}
          </button>
        ))}
      </div>
      <div className="viz-fade" data-busy={busy}>
        {tab === "overview" && <OverviewTab d={d} live={live} fmt={fmt} open={open} />}
        {tab === "traffic" && <TrafficTab d={d} live={live} fmt={fmt} open={open} />}
        {tab === "users" && <UsersTab d={d} live={live} fmt={fmt} open={open} />}
        {tab === "protocols" && <ProtocolsTab d={d} live={live} fmt={fmt} open={open} />}
        {tab === "servers" && <ServersTab d={d} live={live} fmt={fmt} open={open} />}
        {tab === "operators" && <OperatorsTab d={d} fmt={fmt} open={open} />}
        {tab === "sales" && <SalesTab d={d} fmt={fmt} open={open} />}
        {tab === "security" && <SecurityTab d={d} fmt={fmt} />}
        {tab === "health" && <HealthTab d={d} live={live} fmt={fmt} reload={() => load(true)} />}
      </div>
      <DrillSheet stack={drills} range={range} onClose={() => setDrills([])} onBack={() => setDrills((s) => s.slice(0, -1))} open={open} />
      <p className="text-[11.5px] text-ink3 mt-6">{t("anOpsCoverage").replace("{n}", fmt.n(d.ispKeepDays))}</p>
    </div>
  );
}

type Fmt = ReturnType<typeof useFmt>;
type SecProps = { d: AnalyticsData; live?: AnalyticsLive | null; fmt: Fmt; open: (x: Drill) => void };

/* ------------------------------------------------------------------ shared pieces */

const grid = "grid gap-[var(--gap)]";

function trafficData(d: AnalyticsData) {
  return d.traffic.series.map((p) => ({ t: p.t, v: [p.down, p.up] }));
}

function liveSamples(d: AnalyticsData, live?: AnalyticsLive | null) {
  const src = live?.live?.length ? live.live : d.traffic.live;
  return src.slice(-40).map((s) => ({ t: s.t, v: [s.down, s.up] }));
}

function KpiStrip({ children }: { children: ReactNode }) {
  return <div className={cx(grid, "grid-cols-2 lg:grid-cols-3 2xl:grid-cols-6 mb-[var(--gap)]")}>{children}</div>;
}

function protoLabel(p: { remark?: string; name: string }) {
  return (p.remark ? p.remark + " · " : "") + p.name;
}

function TrafficKpi({ d, fmt }: { d: AnalyticsData; fmt: Fmt }) {
  const { t } = useI18n();
  const total = d.traffic.total.up + d.traffic.total.down;
  const prev = d.traffic.prev.up + d.traffic.prev.down;
  return (
    <Kpi icon={<Activity />} accent="var(--viz-1)" label={t("anTotalTraffic")} value={<Figure text={fmt.b(total)} />} delta={<Delta now={total} prev={prev} />}
      sub={t("anPrevPeriod").replace("{v}", fmt.b(prev))} spark={d.traffic.series.map((p) => p.up + p.down)} />
  );
}

function Link({ to }: { to: Tab }) {
  const { t, lang } = useI18n();
  const Arrow = isRTL(lang) ? ArrowLeft : ArrowRight;
  return (
    <button type="button" onClick={() => navigate("analytics", to)} className="link-btn inline-flex items-center gap-1 text-[12.5px]">
      {t("anDrillOpen")}<Arrow className="size-3.5" />
    </button>
  );
}

function FamilyBar({ d, fmt }: { d: AnalyticsData; fmt: Fmt }) {
  const { t } = useI18n();
  const parts = groups.map((g) => ({ key: g.id, label: t(g.label), color: g.color, value: d.protocols.filter((p) => p.group === g.id).reduce((s, p) => s + p.bytes, 0) }));
  return <SegBar parts={parts} format={fmt.b} />;
}

function protocolItems(d: AnalyticsData, open: (x: Drill) => void): BarItem[] {
  return d.protocols.filter((p) => p.bytes > 0 || p.enabled).map((p) => ({
    key: String(p.id), value: p.bytes, color: groupColor(p.group), label: protoLabel(p),
    sub: <span className="mono" dir="ltr">{p.nodeName ? p.nodeName + " " : ""}:{p.port}</span>,
    onClick: () => open({ dim: "protocol", key: String(p.id), label: protoLabel(p) }),
  }));
}

function operatorItems(d: AnalyticsData, fmt: Fmt, open: (x: Drill) => void): BarItem[] {
  return d.operators.map((o, i) => ({
    key: String(o.asn), value: o.bytes, color: VIZ[i % VIZ.length], label: fmt.op(o.asn, o.org), sub: fmt.users(o.users),
    onClick: () => open({ dim: "operator", key: String(o.asn), label: fmt.op(o.asn, o.org) }),
  }));
}

function serverItems(d: AnalyticsData, open: (x: Drill) => void, t: (k: Key) => string): BarItem[] {
  return d.servers.map((s) => ({
    key: String(s.id), value: s.bytes, color: KIND_COLOR[s.kind], label: s.name || t("anNoServerName"), flag: s.cc,
    icon: <span className={cx("led", s.online ? "on" : "rd")} aria-label={s.online ? t("anOnline") : t("anOffline")} />,
    sub: t(("anKind_" + s.kind) as Key),
    onClick: () => open({ dim: "server", key: String(s.id), label: s.name || t("anNoServerName") }),
  }));
}

function userItems(d: AnalyticsData, open: (x: Drill) => void): BarItem[] {
  return d.users.top.map((u) => ({
    key: String(u.id), value: u.up + u.down, color: "var(--viz-1)", label: <span className="mono text-[12.5px]">{u.name}</span>, dir: "ltr",
    onClick: () => open({ dim: "user", key: String(u.id), label: u.name }),
  }));
}

const TRAFFIC_SERIES = (t: (k: Key) => string) => [{ key: "down", label: t("anDownload"), color: "var(--viz-1)" }, { key: "up", label: t("anUpload"), color: "var(--viz-3)" }];

/* ------------------------------------------------------------------ overview */

function OverviewTab({ d, live, fmt, open }: SecProps) {
  const { t } = useI18n();
  const hits = d.security.hitTotals;
  const filtered = (hits.blocked ?? 0) + (hits.warning ?? 0);
  return (
    <>
      <KpiStrip>
        <TrafficKpi d={d} fmt={fmt} />
        <Kpi icon={<UsersIcon />} accent="var(--viz-3)" label={t("anActiveUsers")} value={fmt.n(d.users.activeCount)} delta={<Delta now={d.users.activeCount} prev={d.users.prevActive} />}
          sub={t("anPrevPeriod").replace("{v}", fmt.n(d.users.prevActive))} spark={d.users.active.map((c) => c.n)} sparkColor="var(--viz-3)" onClick={() => navigate("analytics", "users")} />
        <Kpi icon={<MonitorSmartphone />} accent="var(--ok)" label={t("anOnlineNow")} value={fmt.n(live?.online ?? d.users.online)} sub={`${fmt.n(live?.devices ?? d.users.devices)} ${t("anDevicesNow")}`} foot={<MiniMeter value={live?.online ?? d.users.online} max={d.users.total} color="var(--ok)" label={fmt.pc(d.users.total ? ((live?.online ?? d.users.online) / d.users.total) * 100 : 0)} />} onClick={() => navigate("map")} />
        <Kpi icon={<BadgeDollarSign />} accent="var(--viz-4)" label={t("anRevenue")} value={<Figure text={fmt.money(d.sales.total)} />} delta={<Delta now={d.sales.total} prev={d.sales.prevTotal} />}
          sub={`${fmt.n(d.sales.count)} ${t("anOrders")}`} spark={d.sales.series.map((m) => m.amount)} sparkColor="var(--viz-4)" onClick={() => navigate("analytics", "sales")} />
        <Kpi icon={<UserPlus />} accent="var(--viz-6)" label={t("anNewUsers")} value={fmt.n(d.users.createdCount)} delta={<Delta now={d.users.createdCount} prev={d.users.prevCreated} />}
          sub={t("anPrevPeriod").replace("{v}", fmt.n(d.users.prevCreated))} />
        <Kpi icon={<ShieldBan />} accent="var(--viz-2)" label={t("anFiltered")} value={fmt.n(filtered)} sub={`${fmt.n(d.security.failedCount)} ${t("anFailedLogins")}`} onClick={() => navigate("analytics", "security")} />
      </KpiStrip>
      <div className={cx(grid, "xl:grid-cols-12")}>
        <Panel className="xl:col-span-8" icon={<ChartArea className="size-4" />} title={t("anTrafficOverTime")} sub={t("anTrafficOverTimeSub")}>
          <TimeChart data={trafficData(d)} step={d.step} height={280} format={fmt.b} axisFormat={fmt.b0} series={TRAFFIC_SERIES(t)} />
        </Panel>
        <Panel className="xl:col-span-4" icon={<Activity className="size-4" />} title={t("anLiveNow")} sub={t("anLiveNowSub")}>
          <LiveChart interval={5000} samples={liveSamples(d, live)} height={262} format={fmt.rate} series={TRAFFIC_SERIES(t)} />
        </Panel>
        <Panel className="xl:col-span-4" icon={<RouteIcon className="size-4" />} title={t("anTopProtocols")} action={<Link to="protocols" />}>
          <FamilyBar d={d} fmt={fmt} />
          <div className="h-6" />
          <BarList items={protocolItems(d, open)} format={fmt.b} limit={5} />
        </Panel>
        <Panel className="xl:col-span-4" icon={<Globe2 className="size-4" />} title={t("anTopOperators")} action={<Link to="operators" />}>
          <BarList items={operatorItems(d, fmt, open)} format={fmt.b} limit={7} />
        </Panel>
        <Panel className="xl:col-span-4" icon={<Server className="size-4" />} title={t("anTopServers")} action={<Link to="servers" />}>
          <BarList items={serverItems(d, open, t)} format={fmt.b} limit={7} />
        </Panel>
        <Panel className="xl:col-span-7" icon={<CalendarClock className="size-4" />} title={t("anWeekRhythm")} sub={t("anWeekRhythmSub")}>
          <HeatWeek cells={d.traffic.week} format={fmt.b} />
        </Panel>
        <Panel className="xl:col-span-5" icon={<UsersIcon className="size-4" />} title={t("anTopUsers")} action={<Link to="users" />}>
          <BarList items={userItems(d, open)} format={fmt.b} limit={6} />
        </Panel>
        <LiveFeed fmt={fmt} />
      </div>
    </>
  );
}

/* ------------------------------------------------------------------ traffic */

function TrafficTab({ d, live, fmt, open }: SecProps) {
  const { t, lang } = useI18n();
  const total = d.traffic.total.up + d.traffic.total.down;
  const days = Math.max(1, (d.to - d.from) / 86400);
  const upShare = total ? (d.traffic.total.up / total) * 100 : 0;
  return (
    <>
      <KpiStrip>
        <TrafficKpi d={d} fmt={fmt} />
        <Kpi label={t("anDownload")} accent="var(--viz-1)" value={<Figure text={fmt.b(d.traffic.total.down)} />} delta={<Delta now={d.traffic.total.down} prev={d.traffic.prev.down} />} />
        <Kpi label={t("anUpload")} accent="var(--viz-3)" value={<Figure text={fmt.b(d.traffic.total.up)} />} delta={<Delta now={d.traffic.total.up} prev={d.traffic.prev.up} />} />
        <Kpi label={t("anPerDay")} value={<Figure text={fmt.b(total / days)} />} />
        <Kpi label={t("anPeak")} value={<Figure text={fmt.b(d.traffic.peak.up + d.traffic.peak.down)} />} sub={d.traffic.peak.t ? date(d.traffic.peak.t, lang) : "—"} />
        <Kpi label={t("anUpShare")} value={fmt.pc(upShare)} />
      </KpiStrip>
      <div className={cx(grid, "xl:grid-cols-12")}>
        <Panel className="xl:col-span-12" icon={<ChartArea className="size-4" />} title={t("anTrafficOverTime")} sub={t("anTrafficOverTimeSub")}>
          <TimeChart data={trafficData(d)} step={d.step} height={340} format={fmt.b} axisFormat={fmt.b0} stacked series={TRAFFIC_SERIES(t)} />
        </Panel>
        <Panel className="xl:col-span-5" icon={<Activity className="size-4" />} title={t("anLiveNow")} sub={t("anLiveNowSub")}>
          <LiveChart interval={5000} samples={liveSamples(d, live)} height={230} format={fmt.rate} series={TRAFFIC_SERIES(t)} />
        </Panel>
        <Panel className="xl:col-span-7" icon={<CalendarClock className="size-4" />} title={t("anWeekRhythm")} sub={t("anWeekRhythmSub")}>
          <HeatWeek cells={d.traffic.week} format={fmt.b} />
        </Panel>
        <Panel className="xl:col-span-6" icon={<UsersIcon className="size-4" />} title={t("anTopUsers")}>
          <BarList items={userItems(d, open)} format={fmt.b} limit={12} />
        </Panel>
        <Panel className="xl:col-span-6" icon={<Globe2 className="size-4" />} title={t("anDrillDays")} sub={t("anOpsCoverage").replace("{n}", fmt.n(d.ispKeepDays))}>
          <Columns data={d.ispDays.map((p) => ({ t: Number(p.key) * 86400, v: p.bytes, sub: fmt.users(p.users) }))} step={86400} format={fmt.b0} height={220} />
        </Panel>
      </div>
    </>
  );
}

/* ------------------------------------------------------------------ users */

function UsersTab({ d, live, fmt, open }: SecProps) {
  const { t } = useI18n();
  const st = d.users.statuses;
  const statusParts = (["active", "pending", "paused", "limited", "expired", "disabled"] as const)
    .map((s) => ({ key: s, label: t(statusMeta[s].key), color: statusMeta[s].color, value: st[s] ?? 0 }));
  const exp = d.users.expiring;
  const devs = d.devicesNow;
  const protoName = (id: string) => { const p = d.protocols.find((x) => String(x.id) === id); return p ? protoLabel(p) : "#" + id; };
  const serverName = (k: string) => {
    const relay = k.startsWith("relay:");
    const id = Number(relay ? k.slice(6) : k);
    const s = d.servers.find((x) => x.id === id);
    return (s?.name || t("anNoServerName")) + (relay ? " · " + t("anKind_relay") : "");
  };
  return (
    <>
      <KpiStrip>
        <Kpi icon={<UsersIcon />} label={t("users")} value={fmt.n(d.users.total)} onClick={() => navigate("users")} />
        <Kpi icon={<Activity />} accent="var(--viz-3)" label={t("anActiveUsers")} value={fmt.n(d.users.activeCount)} delta={<Delta now={d.users.activeCount} prev={d.users.prevActive} />} spark={d.users.active.map((c) => c.n)} sparkColor="var(--viz-3)" />
        <Kpi icon={<MonitorSmartphone />} accent="var(--ok)" label={t("anOnlineNow")} value={fmt.n(live?.online ?? d.users.online)} sub={`${fmt.n(live?.devices ?? d.users.devices)} ${t("anDevicesNow")}`} foot={<MiniMeter value={live?.online ?? d.users.online} max={d.users.total} color="var(--ok)" label={fmt.pc(d.users.total ? ((live?.online ?? d.users.online) / d.users.total) * 100 : 0)} />} />
        <Kpi icon={<Smartphone />} label={t("anMultiDevice")} value={fmt.n(d.users.multiDevice)} />
        <Kpi icon={<Gauge />} accent="var(--warn)" label={t("anNearLimit")} value={fmt.n(d.users.nearLimit)} onClick={() => navigate("users")} />
        <Kpi icon={<UserPlus />} accent="var(--viz-6)" label={t("anNewUsers")} value={fmt.n(d.users.createdCount)} delta={<Delta now={d.users.createdCount} prev={d.users.prevCreated} />} />
      </KpiStrip>
      <div className={cx(grid, "md:grid-cols-2 xl:grid-cols-12")}>
        <Panel className="md:col-span-2 xl:col-span-7" icon={<Activity className="size-4" />} title={t("anActiveOverTime")}>
          <Columns data={d.users.active.map((c) => ({ t: c.t, v: c.n }))} step={d.step} format={fmt.n} height={230} color="var(--viz-3)" />
        </Panel>
        <Panel className="md:col-span-2 xl:col-span-5" icon={<UsersIcon className="size-4" />} title={t("anStatusMix")}>
          <SegBar parts={statusParts} format={fmt.n} />
          <div className="mt-6">
            <div className="lux-sub mb-3">{t("anExpiring")}</div>
            <BarList showShare={false} format={fmt.n} items={(["d1", "d3", "d7", "d30"] as const).map((k, i) => ({ key: k, label: t(("anExpiring_" + k) as Key), value: exp[k], color: ["var(--bad)", "var(--warn)", "var(--viz-4)", "var(--viz-1)"][i], onClick: () => navigate("users") }))} />
          </div>
        </Panel>
        <Panel className="md:col-span-1 xl:col-span-6" icon={<UserPlus className="size-4" />} title={t("anNewOverTime")}>
          <Columns data={d.users.created.map((c) => ({ t: c.t, v: c.n }))} step={Math.max(d.step, 86400)} format={fmt.n} height={200} color="var(--viz-6)" />
        </Panel>
        <Panel className="md:col-span-1 xl:col-span-6" icon={<UsersIcon className="size-4" />} title={t("anTopUsers")}>
          <BarList items={userItems(d, open)} format={fmt.b} limit={7} />
        </Panel>
        <DevicePanel title={`${t("anDevicesBy")} ${t("anByCountry")}`} icon={<Globe2 className="size-4" />} fmt={fmt}
          items={devs.countries.map((c, i) => ({ key: c.key, label: fmt.cc(c.key), flag: c.key, value: c.n, color: VIZ[i % 6], onClick: () => open({ dim: "country", key: c.key, label: fmt.cc(c.key) }) }))} />
        <DevicePanel title={`${t("anDevicesBy")} ${t("anByOperator")}`} icon={<RadioTower className="size-4" />} fmt={fmt}
          items={devs.operators.map((c, i) => ({ key: c.key, label: fmt.op(c.key, c.label), value: c.n, color: VIZ[i % 6], onClick: () => open({ dim: "operator", key: c.key, label: fmt.op(c.key, c.label) }) }))} />
        <DevicePanel title={`${t("anDevicesBy")} ${t("anByProtocol")}`} icon={<RouteIcon className="size-4" />} fmt={fmt}
          items={devs.protocols.map((c) => { const p = d.protocols.find((x) => String(x.id) === c.key); return { key: c.key, label: protoName(c.key), value: c.n, color: p ? groupColor(p.group) : VIZ[0], onClick: () => open({ dim: "protocol", key: c.key, label: protoName(c.key) }) }; })} />
        <DevicePanel title={`${t("anDevicesBy")} ${t("anByServer")}`} icon={<Server className="size-4" />} fmt={fmt}
          items={devs.servers.map((c, i) => ({ key: c.key, label: serverName(c.key), value: c.n, color: VIZ[i % 6] }))} />
      </div>
    </>
  );
}

function DevicePanel({ title, icon, items, fmt }: { title: string; icon: ReactNode; items: BarItem[]; fmt: Fmt }) {
  return (
    <Panel className="xl:col-span-3" icon={icon} title={title}>
      <BarList items={items} format={fmt.n} limit={6} />
    </Panel>
  );
}

/* ------------------------------------------------------------------ protocols */

function ProtocolsTab({ d, live, fmt, open }: SecProps) {
  const { t } = useI18n();
  const total = d.protocols.reduce((s, p) => s + p.bytes, 0);
  return (
    <div className={cx(grid, "xl:grid-cols-12")}>
      <Panel className="xl:col-span-5" icon={<RouteIcon className="size-4" />} title={t("anFamilies")} sub={t("anFamiliesSub")}>
        <FamilyBar d={d} fmt={fmt} />
        <div className={cx(grid, "grid-cols-2 mt-6")}>
          {groups.map((g) => {
            const ps = d.protocols.filter((p) => p.group === g.id);
            const b = ps.reduce((s, p) => s + p.bytes, 0);
            return (
              <div key={g.id} className="rounded-xl border border-hair p-3.5 bg-fg/[.015]">
                <div className="flex items-center gap-2 text-[12.5px] text-ink2"><i className="viz-key" style={{ background: g.color }} />{t(g.label)}</div>
                <div className="text-[20px] font-semibold mt-1.5"><Figure text={fmt.b(b)} /></div>
                <div className="text-[11.5px] text-ink3 mt-0.5">{t("anGroupCount").replace("{n}", fmt.n(ps.length))}{total ? " · " + fmt.pc((b / total) * 100) : ""}</div>
              </div>
            );
          })}
        </div>
      </Panel>
      <Panel className="xl:col-span-7" icon={<ChartArea className="size-4" />} title={t("anTopProtocols")}>
        <BarList items={protocolItems(d, open)} format={fmt.b} limit={8} />
      </Panel>
      <Panel className="xl:col-span-12" icon={<Network className="size-4" />} title={t("anProtocolsTable")} sub={t("anProtocolsTableSub")} pad={false}>
        <div className="overflow-x-auto">
          <table className="w-full text-[13px] min-w-[640px]">
            <thead>
              <tr className="text-ink3 text-[11.5px] border-b border-hair">
                <th className="text-start font-medium px-[var(--pad)] py-2.5">{t("anByProtocol")}</th>
                <th className="text-start font-medium px-3 py-2.5">{t("anByServer")}</th>
                <th className="text-end font-medium px-3 py-2.5">{t("anTraffic")}</th>
                <th className="text-end font-medium px-3 py-2.5">{t("users")}</th>
                <th className="text-end font-medium px-3 py-2.5">{t("anLiveRate")}</th>
                <th className="text-end font-medium px-[var(--pad)] py-2.5">{t("anLifetime")}</th>
              </tr>
            </thead>
            <tbody>
              {d.protocols.map((p) => {
                const r = live?.inbounds[String(p.id)] ?? { up: p.rateUp, down: p.rateDown };
                const go = () => open({ dim: "protocol", key: String(p.id), label: protoLabel(p) });
                return (
                  <tr key={p.id} tabIndex={0} onClick={go} onKeyDown={(e) => e.key === "Enter" && go()} className="border-b border-hair last:border-0 hover:bg-fg/[.03] cursor-pointer">
                    <td className="px-[var(--pad)] py-2.5">
                      <div className="flex items-center gap-2 min-w-0">
                        <i className="viz-key" style={{ background: groupColor(p.group) }} />
                        <bdi className="truncate">{protoLabel(p)}</bdi>
                        {!p.enabled && <Badge>{t("anOff")}</Badge>}
                      </div>
                    </td>
                    <td className="px-3 py-2.5 text-ink2"><span className="mono text-[12px]" dir="ltr">{p.nodeName || t("anThisServer")}:{p.port}</span></td>
                    <td className="px-3 py-2.5 text-end tabular-nums">{fmt.b(p.bytes)}</td>
                    <td className="px-3 py-2.5 text-end tabular-nums text-ink2">{fmt.n(p.users)}</td>
                    <td className="px-3 py-2.5 text-end tabular-nums text-ink2">{r.up + r.down > 0 ? fmt.rate(r.up + r.down) : "—"}</td>
                    <td className="px-[var(--pad)] py-2.5 text-end tabular-nums text-ink3">{fmt.b(p.lifetime)}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      </Panel>
    </div>
  );
}

/* ------------------------------------------------------------------ servers */

function ServersTab({ d, live, fmt, open }: SecProps) {
  const { t } = useI18n();
  const total = d.servers.reduce((s, x) => s + x.bytes, 0);
  const nameOf = (s: AServer) => s.name || t("anNoServerName");
  return (
    <>
      <Panel className="mb-[var(--gap)]" icon={<Server className="size-4" />} title={t("anTopServers")}>
        <SegBar format={fmt.b} parts={d.servers.map((s) => ({ key: String(s.id), label: nameOf(s), value: s.bytes, color: KIND_COLOR[s.kind], onClick: () => open({ dim: "server", key: String(s.id), label: nameOf(s) }) }))} />
      </Panel>
      <div className={cx(grid, "md:grid-cols-2 2xl:grid-cols-3")}>
        {d.servers.map((s) => {
          const last = live?.live?.[live.live.length - 1];
          const r = s.id === 0 ? { up: last?.up ?? s.rateUp, down: last?.down ?? s.rateDown } : live?.nodes[String(s.id)] ?? { up: s.rateUp, down: s.rateDown };
          return (
            <Panel key={s.id} icon={<span className={cx("led", s.online ? "on live" : "rd")} />} title={<span className="inline-flex items-center min-w-0"><Flag cc={s.cc} /><bdi>{nameOf(s)}</bdi></span>}
              sub={(s.kind === "local" ? t("anThisServer") : t(("anKind_" + s.kind) as Key)) + (s.targetName ? " → " + s.targetName : "")}
              action={<Button size="sm" onClick={() => open({ dim: "server", key: String(s.id), label: nameOf(s) })}>{t("anDrillOpen")}</Button>}>
              <div className="grid grid-cols-3 gap-3">
                <Stat label={t("anTraffic")} value={<Figure text={fmt.b(s.bytes)} />} sub={total ? fmt.pc((s.bytes / total) * 100) : ""} />
                <Stat label={t("users")} value={fmt.n(s.users)} />
                <Stat label={t("anLiveRate")} value={<Figure text={fmt.rate(r.up + r.down)} />} />
              </div>
              {(s.cpu !== undefined || s.mem !== undefined) && (
                <div className="flex justify-around mt-5">
                  {s.cpu !== undefined && <Dial value={s.cpu} label={t("anCpu")} size={92} />}
                  {s.mem !== undefined && <Dial value={s.mem} label={t("anMem")} size={92} />}
                </div>
              )}
              {s.carriers && s.carriers.length > 0 && (
                <div className="mt-5">
                  <div className="lux-sub mb-2">{t("anCarriers")}</div>
                  <ul className="flex flex-col gap-1.5">
                    {s.carriers.map((c) => (
                      <li key={c.name} className="flex items-center gap-2 text-[12.5px]">
                        <span className={cx("led", c.up ? "on" : "rd")} />
                        <span className="mono" dir="ltr">{c.name}</span>
                        <span className="ms-auto text-ink3 tabular-nums" dir="ltr">{c.up ? `${c.rttMs} ms · ${c.lossPct}%` : "—"}</span>
                        <span className="w-24 text-end text-ink2">{c.up && c.rateDown ? fmt.rate(c.rateDown) : ""}</span>
                      </li>
                    ))}
                  </ul>
                </div>
              )}
            </Panel>
          );
        })}
      </div>
    </>
  );
}

function Stat({ label, value, sub }: { label: ReactNode; value: ReactNode; sub?: ReactNode }) {
  return (
    <div className="min-w-0">
      <div className="text-[11.5px] text-ink3 truncate">{label}</div>
      <div className="text-[17px] font-semibold mt-1 truncate">{value}</div>
      {sub && <div className="text-[11px] text-ink3">{sub}</div>}
    </div>
  );
}

/* ------------------------------------------------------------------ operators */

function OperatorsTab({ d, fmt, open }: { d: AnalyticsData; fmt: Fmt; open: (x: Drill) => void }) {
  const { t } = useI18n();
  const top = d.operators.slice(0, 5);
  const restBytes = d.operators.slice(5).reduce((s, o) => s + o.bytes, 0);
  return (
    <div className={cx(grid, "xl:grid-cols-12")}>
      <Panel className="xl:col-span-12" icon={<RadioTower className="size-4" />} title={t("anTopOperators")} sub={t("anOperatorsSub")}>
        <SegBar format={fmt.b} parts={[
          ...top.map((o, i) => ({ key: String(o.asn), label: fmt.op(o.asn, o.org), value: o.bytes, color: VIZ[i], onClick: () => open({ dim: "operator", key: String(o.asn), label: fmt.op(o.asn, o.org) }) })),
          ...(restBytes > 0 ? [{ key: "rest", label: t("wOthers"), value: restBytes, color: "var(--viz-6)" }] : []),
        ]} />
      </Panel>
      <Panel className="xl:col-span-7" icon={<RadioTower className="size-4" />} title={t("anTopOperators")}>
        <BarList items={operatorItems(d, fmt, open)} format={fmt.b} limit={12} />
      </Panel>
      <Panel className="xl:col-span-5" icon={<Globe2 className="size-4" />} title={t("anCountries")}>
        <BarList format={fmt.b} limit={12} items={d.countries.map((c, i) => ({ key: c.key, label: fmt.cc(c.key), flag: c.key, sub: <span className="mono text-[11px]">{c.key}</span>, value: c.bytes, color: VIZ[i % 6], onClick: () => open({ dim: "country", key: c.key, label: fmt.cc(c.key) }) }))} />
      </Panel>
    </div>
  );
}

/* ------------------------------------------------------------------ sales */

function SalesTab({ d, fmt, open }: { d: AnalyticsData; fmt: Fmt; open: (x: Drill) => void }) {
  const { t } = useI18n();
  const fmtOther = useMoney().fmt;
  const s = d.sales;
  const avg = s.count ? s.total / s.count : 0;
  const prevAvg = s.prevCount ? s.prevTotal / s.prevCount : 0;
  const methodName = (k: string) => { const key = ("anMethod_" + k) as Key; const v = t(key); return v === key ? k : v; };
  const kindName = (k: string) => t(k === "new" ? "anKindNew" : k === "topup" ? "anKindTopup" : "anKindRenew");
  return (
    <>
      <KpiStrip>
        <Kpi icon={<BadgeDollarSign />} accent="var(--viz-4)" label={t("anRevenue")} value={<Figure text={fmt.money(s.total)} />} delta={<Delta now={s.total} prev={s.prevTotal} />} sub={t("anPrevPeriod").replace("{v}", fmt.money(s.prevTotal))} spark={s.series.map((m) => m.amount)} sparkColor="var(--viz-4)" />
        <Kpi icon={<ShoppingBag />} label={t("anOrders")} value={fmt.n(s.count)} delta={<Delta now={s.count} prev={s.prevCount} />} />
        <Kpi label={t("anAvgOrder")} value={<Figure text={fmt.money(Math.round(avg))} />} delta={<Delta now={avg} prev={prevAvg} />} />
        <Kpi label={t("anBuyers")} value={fmt.n(s.buyers)} />
        <Kpi accent="var(--warn)" label={t("anOpenOrders")} value={fmt.n(s.open)} onClick={() => navigate("sales")} />
        <Kpi icon={<UserPlus />} label={t("anKindNew")} value={fmt.n(s.byKind.find((k) => k.key === "new")?.count ?? 0)} />
      </KpiStrip>
      {!!s.others?.length && <p className="text-[12.5px] text-ink3 -mt-1 mb-[var(--gap)] num">{t("anOtherCurrencies").replace("{v}", s.others.map((o) => fmtOther(o.amount, o.key)).join(" · "))}</p>}
      <div className={cx(grid, "xl:grid-cols-12")}>
        <Panel className="xl:col-span-8" icon={<ChartArea className="size-4" />} title={t("anRevenueOverTime")}>
          <Columns data={s.series.map((m) => ({ t: m.t, v: m.amount, sub: `${fmt.n(m.count)} ${t("anOrders")}` }))} step={86400} format={fmt.money} height={260} color="var(--viz-4)" />
        </Panel>
        <Panel className="xl:col-span-4" icon={<ShoppingBag className="size-4" />} title={t("anByPlan")}>
          <BarList format={fmt.money} items={s.byPlan.map((p, i) => ({ key: p.key, label: p.label || "#" + p.key, sub: `${fmt.n(p.count)} ${t("anOrders")}`, value: p.amount, color: VIZ[i % 6], onClick: () => open({ dim: "plan", key: p.key, label: p.label }) }))} />
        </Panel>
        <Panel className="xl:col-span-6" title={t("anByMethod")}>
          <SegBar format={fmt.money} parts={s.byMethod.map((m, i) => ({ key: m.key, label: methodName(m.key), value: m.amount, color: VIZ[i % 6] }))} />
        </Panel>
        <Panel className="xl:col-span-6" title={t("anByKind")}>
          <SegBar format={fmt.money} parts={s.byKind.map((m, i) => ({ key: m.key, label: kindName(m.key), value: m.amount, color: VIZ[(i + 2) % 6] }))} />
        </Panel>
      </div>
    </>
  );
}

/* ------------------------------------------------------------------ security */

function SecurityTab({ d, fmt }: { d: AnalyticsData; fmt: Fmt }) {
  const { t, lang } = useI18n();
  const sec = d.security;
  const h = sec.hitTotals;
  const days = useMemo(() => {
    const m = new Map<number, number[]>();
    for (const x of sec.hits) {
      const k = x.kind.startsWith("warning") ? 1 : x.kind === "blocked" ? 0 : x.kind === "ended" ? 2 : -1;
      if (k < 0) continue;
      const row = m.get(x.day) ?? [0, 0, 0];
      row[k] += x.n;
      m.set(x.day, row);
    }
    return [...m.entries()].sort((a, b) => a[0] - b[0]).map(([day, v]) => ({ t: day * 86400, v }));
  }, [sec.hits]);
  const failedDays = useMemo(() => {
    const m = new Map<number, number>();
    for (const e of sec.failed) m.set(e.t, (m.get(e.t) ?? 0) + e.n);
    return [...m.entries()].sort((a, b) => a[0] - b[0]).map(([tt, v]) => ({ t: tt, v }));
  }, [sec.failed]);
  const f = sec.filter;
  const rows: [string, boolean][] = [[t("anFilterGuard"), f.guard], [t("anFilterKids"), f.kids], [t("anFilterNotice"), f.notice], [t("anFilterEnded"), f.ended]];
  const ipOf = (m: string) => m.match(/from ([0-9a-fA-F:.]+)/)?.[1] ?? "";
  return (
    <>
      <KpiStrip>
        <Kpi icon={<ShieldAlert />} accent="var(--bad)" label={t("anFailedLogins")} value={fmt.n(sec.failedCount)} delta={<Delta now={sec.failedCount} prev={sec.prevFailed} upGood={false} />} spark={failedDays.map((x) => x.v)} sparkColor="var(--viz-2)" />
        <Kpi icon={<ShieldBan />} accent="var(--viz-2)" label={t("anBlockedViews")} value={fmt.n(h.blocked ?? 0)} />
        <Kpi icon={<ShieldAlert />} accent="var(--warn)" label={t("anWarnings")} value={fmt.n(h.warning ?? 0)} />
        <Kpi label={t("anProceeded")} value={fmt.n(h.proceed ?? 0)} sub={h.warning ? fmt.pc(((h.proceed ?? 0) / h.warning) * 100) : undefined} />
        <Kpi label={t("anEndedViews")} value={fmt.n(h.ended ?? 0)} />
        <Kpi icon={<ShieldCheck />} accent="var(--ok)" label={t("anFilterState")} value={`${fmt.n(rows.filter((r) => r[1]).length)} / ${fmt.n(rows.length)}`} onClick={() => navigate("filtering")} />
      </KpiStrip>
      <div className={cx(grid, "xl:grid-cols-12")}>
        <Panel className="xl:col-span-8" icon={<ChartArea className="size-4" />} title={t("anHitsOverTime")} sub={t("anHitsOverTimeSub")}>
          <TimeChart data={days} step={86400} height={260} format={fmt.n} bytesAxis={false} stacked
            series={[{ key: "blocked", label: t("anBlockedViews"), color: "var(--viz-2)" }, { key: "warning", label: t("anWarnings"), color: "var(--viz-4)" }, { key: "ended", label: t("anEndedViews"), color: "var(--viz-1)" }]} />
        </Panel>
        <Panel className="xl:col-span-4" icon={<ShieldCheck className="size-4" />} title={t("anFilterState")} action={<Button size="sm" onClick={() => navigate("filtering")}>{t("anManage")}</Button>}>
          <ul className="flex flex-col divide-y divide-hair">
            {rows.map(([label, on]) => (
              <li key={label} className="flex items-center gap-2.5 py-2.5 text-[13px]">
                <span className={cx("led", on && "on")} />
                <span className="flex-1">{label}</span>
                <span className={on ? "text-online text-[12px]" : "text-ink3 text-[12px]"}>{on ? t("anOn") : t("anOff")}</span>
              </li>
            ))}
            <li className="py-2.5 text-[12.5px] text-ink2">{t("anFilterLists").replace("{n}", fmt.n(f.blockLists))}{factSep(lang)}{t("anFilterDomains").replace("{n}", fmt.n(f.blockDomains))}</li>
          </ul>
        </Panel>
        <Panel className="xl:col-span-6" icon={<ShieldBan className="size-4" />} title={t("anTopHosts")}>
          <BarList format={fmt.n} limit={10} items={sec.hosts.map((x) => ({ key: x.host + x.kind, label: <span className="mono text-[12.5px]">{x.host}</span>, dir: "ltr", sub: x.kind.startsWith("warning") ? t("anWarnings") : t("anBlockedViews"), value: x.n, color: x.kind.startsWith("warning") ? "var(--viz-4)" : "var(--viz-2)" }))} />
        </Panel>
        <Panel className="xl:col-span-6" icon={<ShieldAlert className="size-4" />} title={t("anFailedOverTime")}>
          <Columns data={failedDays} step={86400} format={fmt.n} height={170} color="var(--viz-2)" />
          <div className="lux-sub mt-5 mb-2">{t("anRecentFails")}</div>
          <ul className="flex flex-col gap-1 max-h-56 overflow-y-auto">
            {sec.recentFails.slice(0, 12).map((e) => (
              <li key={e.id} className="flex items-center gap-2 text-[12.5px]">
                <span className="led rd" />
                <span className="mono" dir="ltr">{ipOf(e.message)}</span>
                <span className="ms-auto text-ink3">{ago(e.at, lang)}</span>
              </li>
            ))}
            {sec.recentFails.length === 0 && <li className="text-ink3 text-[12.5px]">—</li>}
          </ul>
        </Panel>
      </div>
    </>
  );
}

/* ------------------------------------------------------------------ health */

function HealthTab({ d, live, fmt, reload }: { d: AnalyticsData; live?: AnalyticsLive | null; fmt: Fmt; reload: () => void }) {
  const { t, lang } = useI18n();
  const h = d.health;
  const sys = live?.system ?? d.system.now;
  const [running, setRunning] = useState(false);
  const run = () => { setRunning(true); api("health/check", { method: "POST" }).catch(() => {}).finally(() => { setRunning(false); reload(); }); };
  const hist = d.system.history.map((p) => ({ t: p.t, v: [p.cpu, p.mem] }));
  const byName = new Map<string, { ok: number; fail: number; ms: number[] }>();
  for (const r of h.results) {
    const row = byName.get(r.name) ?? { ok: 0, fail: 0, ms: [] };
    if (r.status === "ok") row.ok++;
    else if (r.status === "fail") row.fail++;
    if (r.ms) row.ms.push(r.ms);
    byName.set(r.name, row);
  }
  const pct = (u: number, tot: number) => (tot ? (u / tot) * 100 : 0);
  const histStep = hist.length > 1 ? hist[1].t - hist[0].t : 60;
  return (
    <>
      <KpiStrip>
        <Kpi icon={<HeartPulse />} accent="var(--ok)" label={t("anHealthOK")} value={fmt.n(h.summary.ok)} sub={h.at ? t("anHealthLast").replace("{t}", ago(h.at, lang)) : t("anHealthNever")} />
        <Kpi icon={<ShieldAlert />} accent="var(--bad)" label={t("anHealthFail")} value={fmt.n(h.summary.fail)} />
        <Kpi label={t("anHealthSkip")} value={fmt.n(h.summary.skip)} />
        <Kpi icon={<Cpu />} label={t("anCpu")} value={fmt.pc(sys.cpu)} spark={d.system.history.map((p) => p.cpu)} />
        <Kpi label={t("anMem")} value={fmt.pc(pct(sys.memUsed, sys.memTotal))} spark={d.system.history.map((p) => p.mem)} sparkColor="var(--viz-6)" />
        <Kpi label={t("anDisk")} value={fmt.pc(pct(sys.diskUsed, sys.diskTotal))} sub={`${fmt.b(sys.diskUsed)} / ${fmt.b(sys.diskTotal)}`} />
      </KpiStrip>
      <div className={cx(grid, "xl:grid-cols-12")}>
        <Panel className="xl:col-span-7" icon={<HeartPulse className="size-4" />} title={t("anHealthConfigs")}
          action={<Button size="sm" loading={running || h.running} onClick={run}>{t("anHealthRun")}</Button>}>
          <SegBar format={fmt.n} parts={[
            { key: "ok", label: t("anHealthOK"), value: h.summary.ok, color: "var(--ok)" },
            { key: "fail", label: t("anHealthFail"), value: h.summary.fail, color: "var(--bad)" },
            { key: "skip", label: t("anHealthSkip"), value: h.summary.skip, color: "var(--text3)" },
          ]} />
          <div className="h-6" />
          <BarList showShare={false} format={(v) => (v ? fmt.n(Math.round(v)) + t("wMs") : "—")} limit={10}
            items={[...byName.entries()].map(([name, r]) => ({
              key: name, label: name, value: r.ms.length ? r.ms.reduce((a, b) => a + b, 0) / r.ms.length : 0,
              color: r.fail ? "var(--bad)" : "var(--ok)", sub: r.fail ? t("anHealthFail") : t("anHealthOK"),
            }))} />
        </Panel>
        <Panel className="xl:col-span-5" icon={<Cpu className="size-4" />} title={t("anMachine")} sub={t("anMachineSub")}>
          <div className="flex justify-around mb-5">
            <Dial value={sys.cpu} label={t("anCpu")} />
            <Dial value={pct(sys.memUsed, sys.memTotal)} label={t("anMem")} />
            <Dial value={pct(sys.diskUsed, sys.diskTotal)} label={t("anDisk")} />
          </div>
          <TimeChart data={hist} step={histStep} height={170} bytesAxis={false} format={(v) => fmt.pc(v)}
            series={[{ key: "cpu", label: t("anCpu"), color: "var(--viz-1)" }, { key: "mem", label: t("anMem"), color: "var(--viz-6)" }]} />
        </Panel>
        <Panel className="xl:col-span-12" icon={<Waypoints className="size-4" />} title={t("anCores")}>
          <div className="flex flex-wrap gap-2">
            {d.system.cores.map((c) => (
              <span key={c.name} className="stat-chip"><span className={cx("led", c.running ? "on" : c.installed ? "am" : "")} /><span className="mono" dir="ltr">{c.name}</span>{c.version && <span className="text-ink3 mono text-[11px]" dir="ltr">{c.version}</span>}</span>
            ))}
          </div>
        </Panel>
      </div>
    </>
  );
}

/* ------------------------------------------------------------------ drill-down */

function DrillSheet({ stack, range, onClose, onBack, open }: { stack: Drill[]; range: ARange; onClose: () => void; onBack: () => void; open: (x: Drill) => void }) {
  const { t, lang } = useI18n();
  const top = stack[stack.length - 1];
  const [d, setD] = useState<AnalyticsDrill | null>(null);
  const [err, setErr] = useState("");
  useEffect(() => {
    if (!top) return;
    setD(null);
    setErr("");
    api<AnalyticsDrill>(`analytics/drill?dim=${top.dim}&key=${encodeURIComponent(top.key)}&range=${range}&tz=${tz()}`).then(setD).catch((e) => setErr(e.message));
  }, [top?.dim, top?.key, range]);
  const fmt = useFmt();
  if (!top) return null;
  const Back = isRTL(lang) ? ArrowRight : ArrowLeft;
  const title = d?.title || top.label || top.key;
  const dimName: Record<Dim, Key> = { protocol: "anByProtocol", server: "anByServer", operator: "anByOperator", country: "anByCountry", user: "users", plan: "anByPlan" };
  const partList = (key: "protocols" | "operators" | "countries" | "users" | "relays", label: Key, dim: Dim | null) => {
    const list: APart[] = d?.parts?.[key] ?? [];
    if (!list.length) return null;
    const name = (p: APart) => key === "operators" ? fmt.op(p.key, p.label) : key === "countries" ? fmt.cc(p.key)
      : key === "relays" ? (p.key === "0" ? t("anDirect") : p.label || "#" + p.key)
      : key === "protocols" ? (p.remark ? p.remark + " · " : "") + (p.label || p.key) : p.label || p.key;
    return (
      <section className="mt-7">
        <h3 className="lux-sub mb-3">{t(label)}</h3>
        <BarList format={fmt.b} limit={6} items={list.map((p, i) => ({
          key: p.key, value: p.bytes, label: key === "users" ? <bdi className="mono text-[12.5px]" dir="ltr">{name(p)}</bdi> : <bdi>{name(p)}</bdi>,
          sub: key === "users" ? undefined : fmt.users(p.users),
          color: key === "protocols" && p.group ? groupColor(p.group as Group) : VIZ[i % 6],
          onClick: dim && (key !== "users" || p.id) ? () => open({ dim, key: key === "users" ? String(p.id) : p.key, label: name(p) }) : undefined,
        }))} />
      </section>
    );
  };
  return (
    <Sheet open onClose={onClose} wide
      title={<span className="flex items-center gap-2 min-w-0">{stack.length > 1 && <button type="button" onClick={onBack} className="btn-ico" aria-label={t("anDrillBack")}><Back className="size-4" /></button>}<bdi className="truncate">{title}</bdi></span>}
      sub={`${t(dimName[top.dim])} · ${t(("anRange_" + range) as Key)}`}
      footer={top.dim === "user" ? <Button variant="primary" icon={<ExternalLink className="size-4" />} onClick={() => { onClose(); navigate("users", top.key); }}>{t("anDrillOpenUser")}</Button>
        : top.dim === "plan" ? <Button icon={<ExternalLink className="size-4" />} onClick={() => { onClose(); navigate("sales"); }}>{t("anDrillOpenPlan")}</Button> : undefined}>
      {err && <ErrorState message={err} />}
      {!d && !err && <Skeleton className="h-64" />}
      {d && d.dim === "plan" && (
        <>
          <div className="grid grid-cols-2 gap-4">
            <Stat label={t("anRevenue")} value={<Figure text={fmt.money(d.total ?? 0)} />} />
            <Stat label={t("anOrders")} value={fmt.n(d.count ?? 0)} />
          </div>
          <div className="mt-6"><Columns data={(d.money ?? []).map((m) => ({ t: m.t, v: m.amount, sub: `${fmt.n(m.count)} ${t("anOrders")}` }))} step={86400} format={fmt.money} height={200} color="var(--viz-4)" /></div>
          <section className="mt-7">
            <h3 className="lux-sub mb-3">{t("anByMethod")}</h3>
            <SegBar format={fmt.money} parts={(d.methods ?? []).map((m, i) => { const k = ("anMethod_" + m.key) as Key; return { key: m.key, label: t(k) === k ? m.key : t(k), value: m.amount, color: VIZ[i % 6] }; })} />
          </section>
          <section className="mt-7">
            <h3 className="lux-sub mb-3">{t("anDrillOrders")}</h3>
            <ul className="flex flex-col divide-y divide-hair">
              {(d.orders ?? []).map((o) => (
                <li key={o.id} className="flex items-center gap-3 py-2 text-[12.5px]">
                  <span className="mono text-ink3" dir="ltr">#{o.code}</span>
                  <span className="text-ink2">{date(o.createdAt, lang)}</span>
                  <span className="ms-auto">{fmt.money(o.amount)}</span>
                  <Badge>{o.status}</Badge>
                </li>
              ))}
            </ul>
          </section>
        </>
      )}
      {d && d.dim !== "plan" && (
        <>
          {d.user && (
            <div className="grid grid-cols-3 gap-4 mb-6">
              <Stat label={t("anTraffic")} value={<Figure text={fmt.b(d.user.used)} />} sub={d.user.dataLimit ? "/ " + fmt.b(d.user.dataLimit) : undefined} />
              <Stat label={t("anDevicesNow")} value={fmt.n(d.user.devices)} />
              <Stat label={t("anLifetime")} value={<Figure text={fmt.b(d.user.lifetimeUsed)} />} />
            </div>
          )}
          {d.traffic ? (
            <TimeChart data={d.traffic.map((p) => ({ t: p.t, v: [p.down, p.up] }))} step={d.step} height={220} format={fmt.b} axisFormat={fmt.b0} series={TRAFFIC_SERIES(t)} />
          ) : (
            <>
              <div className="grid grid-cols-2 gap-4 mb-5">
                <Stat label={t("anTraffic")} value={<Figure text={fmt.b((d.days ?? []).reduce((s, p) => s + p.bytes, 0))} />} />
                <Stat label={t("users")} value={fmt.n(Math.max(0, ...(d.days ?? []).map((p) => p.users)))} />
              </div>
              <h3 className="lux-sub mb-3">{t("anDrillDays")}</h3>
              <Columns data={(d.days ?? []).map((p) => ({ t: Number(p.key) * 86400, v: p.bytes, sub: fmt.users(p.users) }))} step={86400} format={fmt.b0} height={190} />
            </>
          )}
          {partList("protocols", "anTopProtocols", "protocol")}
          {partList("operators", "anTopOperators", "operator")}
          {partList("countries", "anCountries", "country")}
          {partList("relays", "anRelays", null)}
          {partList("users", "anTopUsers", "user")}
        </>
      )}
    </Sheet>
  );
}

/* ------------------------------------------------------------------ live activity */

type FeedItem = { id: number; at: number; tone: string; text: ReactNode };

/** What happens right now, from the live stream: users coming and going, servers, sales, alerts. */
function LiveFeed({ fmt }: { fmt: Fmt }) {
  const { t, lang } = useI18n();
  const [items, setItems] = useState<FeedItem[]>([]);
  const seq = useRef(0);
  useLiveEvents((type, d) => {
    if (!d) return;
    let tone = "var(--text3)";
    let text: ReactNode = null;
    switch (type) {
      case "user.online": tone = "var(--ok)"; text = t("anFeedOnline").replace("{name}", d.name); break;
      case "user.offline": text = t("anFeedOffline").replace("{name}", d.name); break;
      case "node.state": tone = d.online ? "var(--ok)" : "var(--bad)"; text = t(d.online ? "anFeedNodeUp" : "anFeedNodeDown").replace("{name}", d.name); break;
      case "sale": tone = d.status === "paid" ? "var(--viz-4)" : "var(--text3)"; text = t("anFeedSale").replace("{plan}", d.plan || "—").replace("{amount}", fmt.money(d.amount)).replace("{status}", t(("orderStatus_" + d.status) as Key)); break;
      case "alert": tone = d.level === "error" ? "var(--bad)" : d.level === "warn" ? "var(--warn)" : "var(--primary2)"; text = aboutSupport(d.message) ? <span className="sensitive">{eventText(d.message, lang).text}</span> : eventText(d.message, lang).text; break;
      case "health": if (d.ok) return; tone = "var(--bad)"; text = t("anFeedHealthFail").replace("{name}", d.name); break;
      case "filter.hit": tone = String(d.category).startsWith("warning") ? "var(--warn)" : "var(--viz-2)"; text = t(String(d.category).startsWith("warning") ? "anFeedWarned" : d.category === "ended" ? "anFeedEnded" : "anFeedBlocked").replace("{site}", d.site || "—"); break;
      default: return;
    }
    const item = { id: ++seq.current, at: Math.floor(Date.now() / 1000), tone, text };
    setItems((l) => [item, ...l].slice(0, 14));
  });
  return (
    <Panel className="xl:col-span-12" icon={<RadioTower className="size-4" />} title={t("anFeed")} sub={t("anFeedSub")}
      action={<span className="stat-chip"><span className={cx("led", liveStreaming() ? "on live" : "am")} />{liveStreaming() ? t("anLive") : t("anFeedPolling")}</span>}>
      {items.length === 0 ? <div className="py-6 text-center text-[13px] text-ink3">{t("anFeedEmpty")}</div> : (
        <ul className="grid gap-x-8 gap-y-2 md:grid-cols-2">
          {items.map((it) => (
            <li key={it.id} className="rise flex items-center gap-2.5 text-[13px] min-w-0">
              <span className="led" style={{ background: it.tone, boxShadow: `0 0 8px ${it.tone}` }} />
              <span data-log className="truncate flex-1 min-w-0" dir="auto">{it.text}</span>
              <span className="text-[11.5px] text-ink3 shrink-0">{ago(it.at, lang)}</span>
            </li>
          ))}
        </ul>
      )}
    </Panel>
  );
}
