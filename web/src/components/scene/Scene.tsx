// The overview's first screen: the network as one live scene. A rail of
// readouts on top; in the middle the stage (the live map, the globe or the
// equipment rack); the selected server's resources at the start side and
// the quality from inside Iran at the end; live traffic and the event strip
// under it. Selecting a server, user, network or place anywhere lights it
// everywhere (state.tsx).
import { lazy, Suspense, useMemo, useState, type ReactNode } from "react";
import { ArrowDown, ArrowUp, Bell, Globe2, Map as MapIcon, Maximize2, Pause, Play, Server, TableProperties, X } from "lucide-react";
import type { Event as PanelEvent, IranResult } from "../../lib/api";
import { ago, bytes, cx, duration, regionName, speed } from "../../lib/format";
import { useI18n, type Key } from "../../lib/i18n";
import { isBlocked } from "../../lib/iran";
import { operatorName } from "../../lib/operators";
import { Figure } from "../viz";
import { EventMsg, Num, Skeleton } from "../ui";
import { LiveChart } from "../charts";
import { Cells } from "../Rack";
import { Earth, placeKey } from "../Earth";
import { eventMeta, navigate, useSession } from "../../App";
import { SceneProvider, selServer, useScene, type Machine, type Sel } from "./state";
import { FlowPanel } from "./Flow";
import type { Overview } from "../../lib/api";
import { Flag } from "../Flag";
import { useCheckWords } from "../IranSignals";

const Globe = lazy(() => import("./Globe"));
const Gear = lazy(() => import("./Gear"));
const QualityTable = lazy(() => import("./QualityTable"));

export type StageView = "map" | "globe" | "gear";
const VIEW_KEY = "dvx-scene-view";
const readView = (): StageView => {
  try { const v = sessionStorage.getItem(VIEW_KEY); return v === "globe" || v === "gear" ? v : "map"; } catch { return "map"; }
};

/** The whole scene for the overview. */
export default function Scene({ d, admin }: { d: Overview; admin: boolean }) {
  return (
    <SceneProvider d={d} admin={admin}>
      <div className="flex flex-col gap-[var(--gap)]">
        <KpiRail />
        <div className="scene-grid">
          <Stage className="scene-stage" height={520} />
          <Resources className="scene-res" />
          <Quality className="scene-q" />
        </div>
        <div className="grid gap-[var(--gap)] xl:grid-cols-12">
          <LivePanel className="xl:col-span-8" />
          <EventStrip className="xl:col-span-4" />
        </div>
        <FlowPanel />
      </div>
    </SceneProvider>
  );
}

/** Six readouts in one machined rail: who is online, the rates now, today, the month, devices. */
export function KpiRail({ big }: { big?: boolean }) {
  const { d } = useScene();
  const { t, n, lang } = useI18n();
  const last = d.live[d.live.length - 1] ?? { up: 0, down: 0 };
  const cells: { k: string; label: ReactNode; value: ReactNode; sub?: ReactNode }[] = [
    { k: "online", label: <><span className="led on live" />{t("onlineNow")}</>, value: <span className="text-online"><Num value={d.online} /></span>, sub: t("kOf").replace("{n}", n(d.users)) },
    { k: "down", label: <><ArrowDown className="size-3.5 text-primary2" />{t("kDown")}</>, value: <Figure text={speed(last.down, lang)} /> },
    { k: "up", label: <><ArrowUp className="size-3.5 text-cyan" />{t("kUp")}</>, value: <Figure text={speed(last.up, lang)} /> },
    { k: "today", label: t("today"), value: <Figure text={bytes(d.today.up + d.today.down, lang)} /> },
    { k: "month", label: t("thisMonth"), value: <Figure text={bytes(d.month.up + d.month.down, lang)} /> },
    { k: "dev", label: t("kDevices"), value: <Num value={d.devices ?? 0} /> },
  ];
  return (
    <dl className={cx("mach rounded-[16px] scene-rail", big && "is-big")}>
      {cells.map((c) => (
        <div key={c.k} className="min-w-0">
          <dt className="flex items-center gap-1.5 text-[13px] text-ink2 truncate">{c.label}</dt>
          <dd className="lux-figure scene-fig mt-1.5">{c.value}</dd>
          {c.sub && <dd className="text-[13px] text-ink3 mt-0.5 truncate">{c.sub}</dd>}
        </div>
      ))}
    </dl>
  );
}

/** What is selected, said in words, with a way to clear it. */
function SelChip() {
  const { sel, select, machines, map, ops } = useScene();
  const { t, lang } = useI18n();
  const label = useMemo(() => {
    if (!sel) return "";
    if (sel.startsWith("s:")) { const m = machines.find((x) => x.id === +sel.slice(2)); return m ? t("scSelServer").replace("{name}", m.name) : ""; }
    if (sel.startsWith("u:")) {
      const uid = +sel.slice(2);
      for (const p of map?.places ?? []) for (const dv of p.devices) if (dv.uid === uid) return t("scSelUser").replace("{name}", dv.user);
      return "";
    }
    if (sel.startsWith("op:")) {
      const asn = +sel.slice(3), o = ops?.operators.find((x) => x.asn === asn);
      return t("scSelOp").replace("{name}", operatorName(asn, o?.org ?? "", lang) || "AS" + asn);
    }
    const p = map?.places.find((x) => placeKey(x) === sel);
    return p ? p.city || regionName(p.cc, lang) : "";
  }, [sel, machines, map, ops, t, lang]);
  if (!sel || !label) return null;
  return (
    <span className="stat-chip !pe-1 max-w-[50%]">
      <span className="led bl" /><bdi className="truncate">{label}</bdi>
      <button className="grid place-items-center size-6 rounded-md hover:bg-fg/[.08]" onClick={() => select(null)} aria-label={t("scClear")} title={t("scClear")}><X className="size-3.5" /></button>
    </span>
  );
}

/** The stage: the live map, the globe or the equipment rack, one selection across them. */
export function Stage({ className, height = 520, mission = true, initial }: { className?: string; height?: number; mission?: boolean; initial?: StageView }) {
  const { map, sel, select, replay, admin } = useScene();
  const { t, n, lang } = useI18n();
  const [view, setView] = useState<StageView>(() => initial ?? readView());
  const pick = (v: StageView) => { setView(v); try { sessionStorage.setItem(VIEW_KEY, v); } catch { /* storage blocked */ } };
  const countries = useMemo(() => new Set((map?.places ?? []).map((p) => p.cc)).size, [map]);
  const views: [StageView, Key, typeof MapIcon][] = [["map", "scMap", MapIcon], ["globe", "scGlobe", Globe2], ["gear", "scGear", Server]];
  return (
    <section className={cx("mach rounded-[16px] overflow-hidden flex flex-col min-w-0", className)} aria-label={t("scLive")}>
      <header className="flex flex-wrap items-center gap-2 px-4 pt-3 pb-2.5 border-b border-hair">
        <h2 className="text-[15px] font-semibold">{t("scLive")}</h2>
        <span className="led on live" /><span className="ss">LIVE</span>
        <SelChip />
        <div className="seg ms-auto" role="tablist" aria-label={t("scView")}>
          {views.map(([id, key, Icon]) => (
            <button key={id} role="tab" aria-selected={view === id} className={cx(view === id && "on")} onClick={() => pick(id)}><Icon className="size-3.5" />{t(key)}</button>
          ))}
        </div>
        {mission && (
          <button className="btn-ico" onClick={() => navigate("mission")} aria-label={t("missionControl")} data-tip={t("missionControl")}><Maximize2 className="size-4" /></button>
        )}
      </header>
      {/* the view fills the stage whatever height the layout gives it; height is only its floor */}
      <div className="relative flex-1 min-h-0" style={{ minHeight: height }}>
        {view === "map" && <div className="absolute inset-0"><Earth data={map} hl={sel} setHl={select} height="100%" follow fill /></div>}
        {view === "globe" && <div className="absolute inset-0"><Suspense fallback={<Skeleton className="absolute inset-0 rounded-none" />}><Globe height="100%" /></Suspense></div>}
        {view === "gear" && <div className="absolute inset-0 overflow-y-auto"><Suspense fallback={<Skeleton className="absolute inset-0 rounded-none" />}><Gear /></Suspense></div>}
        {view !== "gear" && (
          <div className="absolute top-3 [inset-inline-start:12px] flex flex-wrap gap-1.5 max-w-[80%] pointer-events-none">
            {replay.at != null && <span className="stat-chip !border-[color-mix(in_oklab,var(--warn)_55%,transparent)]"><span className="led am" />{t("rpAt").replace("{time}", hourLabel(replay.at, lang))}</span>}
            <span className="stat-chip"><span className="led on live" />{n(map?.users ?? 0)} {t("mapStatUsers")}</span>
            <span className="stat-chip">{n(map?.devices ?? 0)} {t("mapStatDevices")}</span>
            <span className="stat-chip">{n(countries)} {t("mapStatCountries")}</span>
          </div>
        )}
      </div>
      {admin && <ReplayStrip />}
    </section>
  );
}

const hourLabel = (t: number, lang: string) =>
  new Intl.DateTimeFormat(lang === "fa" ? "fa-IR-u-ca-persian" : "en-GB", { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" }).format(new Date(t * 1000));

/** The replay: the kept hours as marks of their users, a cursor on the shown one, play and pause, and back to live. */
function ReplayStrip() {
  const { replay } = useScene();
  const { t, lang } = useI18n();
  const { points, at, playing } = replay;
  const max = Math.max(1, ...points.map((p) => p.users));
  if (points.length === 0) return <div className="replay-strip is-empty"><span className="text-[13px] text-ink3">{t("rpNone")}</span></div>;
  const i = at == null ? -1 : points.findIndex((p) => p.t === at);
  const pick = (e: React.PointerEvent<HTMLDivElement>) => {
    const r = e.currentTarget.getBoundingClientRect(), rtl = getComputedStyle(e.currentTarget).direction === "rtl";
    let f = (e.clientX - r.left) / r.width;
    if (rtl) f = 1 - f;
    const k = Math.max(0, Math.min(points.length - 1, Math.round(f * (points.length - 1))));
    replay.seek(points[k].t);
  };
  return (
    <div className="replay-strip" aria-label={t("rpTitle")}>
      <button className="btn-ico shrink-0" onClick={() => replay.play(!playing)} aria-label={playing ? t("rpPause") : t("rpPlay")} title={playing ? t("rpPause") : t("rpPlay")}>
        {playing ? <Pause className="size-4" /> : <Play className="size-4" />}
      </button>
      <div className="replay-track" role="slider" tabIndex={0} aria-valuemin={0} aria-valuemax={points.length - 1} aria-valuenow={Math.max(0, i)}
        aria-valuetext={at != null ? hourLabel(at, lang) : t("rpLive")}
        onPointerDown={(e) => { (e.target as Element).setPointerCapture?.(e.pointerId); pick(e); }}
        onPointerMove={(e) => { if (e.buttons) pick(e); }}
        onKeyDown={(e) => {
          const step = e.key === "ArrowRight" ? 1 : e.key === "ArrowLeft" ? -1 : 0;
          if (!step) return;
          e.preventDefault();
          const rtl = getComputedStyle(e.currentTarget).direction === "rtl", k = Math.max(0, Math.min(points.length - 1, (i < 0 ? points.length - 1 : i) + (rtl ? -step : step)));
          replay.seek(points[k].t);
        }}>
        {points.map((p, k) => <i key={p.t} className={cx(k === i && "on")} style={{ height: `${18 + (p.users / max) * 82}%` }} />)}
      </div>
      <span className="text-[13px] text-ink2 num whitespace-nowrap min-w-[7.5em] text-center">{at != null ? hourLabel(at, lang) : t("rpLive")}</span>
      <button className={cx("stat-chip shrink-0", at == null && "opacity-60")} onClick={() => replay.seek(null)} disabled={at == null}>
        <span className={cx("led", at == null ? "on live" : "")} />{at == null ? t("rpLive") : t("rpBack")}
      </button>
    </div>
  );
}

/** A labelled 10-cell meter for a share (CPU, memory, disk). */
function Gauge({ label, pct, sub }: { label: string; pct?: number; sub?: string }) {
  const { pc } = useI18n();
  const v = pct ?? 0, hot = v >= 90 ? "var(--bad)" : v >= 75 ? "var(--warn)" : "var(--ok)";
  return (
    <div className="min-w-0">
      <div className="flex items-baseline justify-between gap-2 mb-1"><span className="ss">{label}</span><span className="num text-[13px]" style={v >= 75 ? { color: hot } : undefined}>{pct == null ? "—" : pc(v, 0)}</span></div>
      <Cells lit={pct == null ? 0 : Math.round(v / 10)} n={10} c={hot} />
      {sub && <div className="text-[12px] text-ink3 num mt-1 truncate">{sub}</div>}
    </div>
  );
}

const ledOf = (m: Machine) => (!m.online ? "rd" : m.up + m.down > 2048 ? "on live" : "on");

/** The selected server's resources (this one when none is), and every server to pick from. */
export function Resources({ className }: { className?: string }) {
  const { machines, sel, select, admin } = useScene();
  const { t, lang } = useI18n();
  const sid = selServer(sel);
  const m = machines.find((x) => x.id === (sid ?? 0)) ?? machines[0];
  const where = [m.city, m.cc ? regionName(m.cc, lang) : ""].filter(Boolean).join(" · ");
  const role = m.id === 0 ? t("rsMain") : m.role === "relay" ? t("rsRelay") : t("rsServer");
  return (
    <section className={cx("mach rounded-[16px] p-4 flex flex-col gap-3.5 min-w-0", className)} aria-label={t("rsTitle")}>
      <header className="flex items-center gap-2">
        <h3 className="text-[15px] font-semibold">{t("rsTitle")}</h3>
        <span className="text-[13px] text-ink3 ms-auto">{role}</span>
      </header>
      <div className="min-w-0">
        <div className="flex items-center gap-2 min-w-0"><span className={cx("led shrink-0", ledOf(m))} /><Flag cc={m.cc} className="me-0" /><b className="font-semibold truncate" dir="auto">{m.name}</b></div>
        {where && <div className="text-[13px] text-ink3 mt-0.5 truncate"><bdi>{where}</bdi></div>}
      </div>
      {m.online && m.cpu != null ? (
        <div className="flex flex-col gap-3">
          <Gauge label="CPU" pct={m.cpu} />
          <Gauge label="MEM" pct={m.mem} sub={m.memTotal ? `${bytes(m.memUsed ?? 0, lang, 1)} / ${bytes(m.memTotal, lang, 0)}` : undefined} />
          <Gauge label="DISK" pct={m.disk} sub={m.diskTotal ? `${bytes(m.diskUsed ?? 0, lang, 0)} / ${bytes(m.diskTotal, lang, 0)}` : undefined} />
        </div>
      ) : (
        <p className="text-[13px] text-ink2 leading-6">{m.online ? t("rsNoData") : <>{t("rsOffline")}{m.seen ? " · " + t("rsSeen").replace("{ago}", ago(m.seen, lang)) : ""}</>}</p>
      )}
      <dl className="grid grid-cols-2 gap-x-3 gap-y-2 text-[13px] border-t border-hair pt-3">
        <div className="col-span-2 min-w-0"><dt className="text-ink3">{t("rsNet")}</dt><dd className="num truncate" dir="ltr" style={{ textAlign: lang === "fa" ? "right" : "left" }}>↓ {speed(m.down, lang)}  ↑ {speed(m.up, lang)}</dd></div>
        {m.tcp != null && <div className="min-w-0"><dt className="text-ink3">{t("rsConns")}</dt><dd className="num truncate">TCP {Intl.NumberFormat(lang === "fa" ? "fa-IR" : "en-US").format(m.tcp)}</dd></div>}
        {m.uptime != null && m.online && <div className="min-w-0"><dt className="text-ink3">{t("rsUp")}</dt><dd className="truncate">{duration(m.uptime, lang)}</dd></div>}
      </dl>
      {machines.length > 1 ? (
        <div className="border-t border-hair pt-3 min-w-0">
          <div className="text-[13px] text-ink3 mb-1.5">{t("rsAll")}</div>
          <ul className="flex flex-col">
            {machines.map((x) => {
              const on = (sid ?? 0) === x.id;
              return (
                <li key={x.id}>
                  <button onClick={() => select(sel === "s:" + x.id ? null : "s:" + x.id)} aria-pressed={sel === "s:" + x.id}
                    className={cx("row-btn w-full !py-2 gap-2.5", on && "on")}>
                    <span className={cx("led shrink-0", ledOf(x))} />
                    <Flag cc={x.cc} className="me-0" /><span className="min-w-0 flex-1 text-start"><b className="block font-medium truncate text-[13.5px]" dir="auto" style={{ textAlign: lang === "fa" ? "right" : "left" }}>{x.name}</b></span>
                    {x.role === "relay" && <span className="ss shrink-0">RELAY</span>}
                    <span className="w-[56px] shrink-0"><Cells lit={x.cpu == null ? 0 : Math.round(x.cpu / 10)} n={10} c={(x.cpu ?? 0) >= 90 ? "var(--bad)" : "var(--ok)"} /></span>
                  </button>
                </li>
              );
            })}
          </ul>
        </div>
      ) : admin ? <p className="text-[13px] text-ink3 border-t border-hair pt-3">{t("rsNoNodes")}</p> : null}
    </section>
  );
}

/** Counts as segment cells: open (green), blocked (red), the rest (dark). */
function Split({ parts }: { parts: { n: number; color: string }[] }) {
  const total = parts.reduce((s, p) => s + p.n, 0);
  if (!total) return <div className="h-[7px] rounded-[2px] bg-fg/[.06]" />;
  return (
    <div className="flex gap-[2px] h-[7px]" dir="ltr" aria-hidden>
      {parts.filter((p) => p.n > 0).map((p, i) => <i key={i} className="rounded-[2px]" style={{ flex: p.n, background: p.color }} />)}
    </div>
  );
}

/** The quality from inside the served countries and of the config check, for the selected server or all. */
export function Quality({ className }: { className?: string }) {
  const { iran, health, sel, machines, admin } = useScene();
  const { t, lang, n } = useI18n();
  const words = useCheckWords(iran, !!admin);
  const [table, setTable] = useState(false);
  const sid = selServer(sel);
  const m = sid != null ? machines.find((x) => x.id === sid) : undefined;
  // results name their server ("" is this one)
  const mine = (server?: string) => sid == null || (sid === 0 ? !server : server === m?.name);
  const cut = new Set((iran?.relays ?? []).filter((r) => r.cut).map((r) => r.id));
  const ir: IranResult[] = (iran?.results ?? []).filter((r) => !cut.has(r.relayId) && mine(r.server));
  const open = ir.filter((r) => r.status === "ok").length;
  const blocked = ir.filter((r) => isBlocked(r.status)).length;
  const other = ir.length - open - blocked;
  const relays = (iran?.relays ?? []).filter((r) => r.online);
  const lastRound = Math.max(0, ...(iran?.relays ?? []).map((r) => r.at));
  const hr = (health?.results ?? []).filter((r) => mine(r.server));
  const ok = hr.filter((r) => r.status === "ok").length, fail = hr.filter((r) => r.status === "fail").length, skip = hr.length - ok - fail;
  if (!admin) return null;
  return (
    <section className={cx("mach rounded-[16px] p-4 flex flex-col gap-4 min-w-0", className)} aria-label={t("qTitle")}>
      <header className="flex items-center gap-2">
        <h3 className="text-[15px] font-semibold">{t("qTitle")}</h3>
        <span className="text-[13px] text-ink3 ms-auto truncate"><bdi>{m ? t("qOnly").replace("{name}", m.name) : t("qAll")}</bdi></span>
      </header>
      <div className="min-w-0">
        <div className="flex items-center gap-2 mb-1.5"><span className={cx("led", blocked ? "rd" : open ? "on" : "")} /><b className="font-semibold text-[14px]">{words.inside}</b></div>
        {!iran || iran.relays.length === 0 ? (
          <p className="text-[13px] text-ink3 leading-6">{words.noRelay}</p>
        ) : ir.length === 0 ? (
          <p className="text-[13px] text-ink3 leading-6">{t("qNoneHere")}</p>
        ) : (
          <>
            <Split parts={[{ n: open, color: "var(--ok)" }, { n: blocked, color: "var(--bad)" }, { n: other, color: "color-mix(in oklab, var(--text3) 35%, transparent)" }]} />
            <dl className="grid grid-cols-3 gap-2 mt-2 text-[13px]">
              <div><dt className="text-ink3">{t("qOpen")}</dt><dd className="lux-figure !text-[20px]">{n(open)}</dd></div>
              <div><dt className="text-ink3">{t("qBlocked")}</dt><dd className={cx("lux-figure !text-[20px]", blocked > 0 && "text-bad")}>{n(blocked)}</dd></div>
              <div><dt className="text-ink3">{t("qUntested")}</dt><dd className="lux-figure !text-[20px] text-ink2">{n(other)}</dd></div>
            </dl>
          </>
        )}
        {iran && iran.relays.length > 0 && lastRound > 0 && <div className="text-[13px] text-ink3 mt-1.5">{t("qIranSub").replace("{n}", n(relays.length)).replace("{ago}", ago(lastRound, lang))}</div>}
      </div>
      <div className="min-w-0 border-t border-hair pt-3.5">
        <div className="flex items-center gap-2 mb-1.5"><span className={cx("led", fail ? "rd" : ok ? "on" : "")} /><b className="font-semibold text-[14px]">{t("qPanel")}</b></div>
        {!health || !health.at ? (
          <p className="text-[13px] text-ink3">{t("qNever")}</p>
        ) : (
          <>
            <Split parts={[{ n: ok, color: "var(--ok)" }, { n: fail, color: "var(--bad)" }, { n: skip, color: "color-mix(in oklab, var(--text3) 35%, transparent)" }]} />
            <dl className="grid grid-cols-3 gap-2 mt-2 text-[13px]">
              <div><dt className="text-ink3">{t("qOk")}</dt><dd className="lux-figure !text-[20px]">{n(ok)}</dd></div>
              <div><dt className="text-ink3">{t("qFail")}</dt><dd className={cx("lux-figure !text-[20px]", fail > 0 && "text-bad")}>{n(fail)}</dd></div>
              <div><dt className="text-ink3">{t("qSkip")}</dt><dd className="lux-figure !text-[20px] text-ink2">{n(skip)}</dd></div>
            </dl>
            <div className="text-[13px] text-ink3 mt-1.5">{t("qPanelSub").replace("{ago}", ago(health.at, lang))}</div>
          </>
        )}
      </div>
      <button className="btn-quiet mt-auto self-start inline-flex items-center gap-2 h-9 px-3 rounded-xl border border-hair2 text-[13.5px] hover:bg-fg/[.05]" onClick={() => setTable(true)}>
        <TableProperties className="size-4" />{t("qTable")}
      </button>
      {table && <Suspense fallback={null}><QualityTable onClose={() => setTable(false)} /></Suspense>}
    </section>
  );
}

/** Live traffic with the two rates now. */
export function LivePanel({ className, height = 180 }: { className?: string; height?: number }) {
  const { d } = useScene();
  const { t, lang } = useI18n();
  const live = d.live.slice(-60);
  const last = live[live.length - 1] ?? { up: 0, down: 0 };
  return (
    <section className={cx("mach rounded-[16px] p-4 min-w-0", className)} aria-label={t("liveTraffic")}>
      <header className="flex flex-wrap items-center gap-x-5 gap-y-2 mb-3">
        <h3 className="text-[15px] font-semibold">{t("liveTraffic")}</h3>
        <span className="inline-flex items-center gap-1.5 text-[13px] text-ink2"><ArrowDown className="size-3.5 text-primary2" /><b className="num font-semibold text-ink">{speed(last.down, lang)}</b></span>
        <span className="inline-flex items-center gap-1.5 text-[13px] text-ink2"><ArrowUp className="size-3.5 text-cyan" /><b className="num font-semibold text-ink">{speed(last.up, lang)}</b></span>
        <span className="ms-auto inline-flex items-center gap-1.5"><span className="led on live" /><span className="ss">LIVE</span></span>
      </header>
      <LiveChart live={live} height={height} />
    </section>
  );
}

/** What an event is about, when the scene can show it: a server or a user it names. */
function focusOf(e: PanelEvent, machines: Machine[], users: Map<string, number>): Sel {
  const m = /^server (.+?) (?:is|was) /.exec(e.message);
  if (m) { const x = machines.find((s) => s.name === m[1]); if (x) return "s:" + x.id; }
  const u = /^(?:user )?([\w.@-]+) /.exec(e.message);
  if (u && users.has(u[1])) return "u:" + users.get(u[1]);
  return null;
}

/** The newest events; one about a server or a user moves the scene to it. */
export function EventStrip({ className, count = 8 }: { className?: string; count?: number }) {
  const { events } = useSession();
  const { machines, map, sel, select, admin } = useScene();
  const { t, lang } = useI18n();
  const users = useMemo(() => {
    const m = new Map<string, number>();
    for (const p of map?.places ?? []) for (const dv of p.devices) m.set(dv.user, dv.uid);
    return m;
  }, [map]);
  if (!admin) return null;
  const list = events.slice(0, count);
  return (
    <section className={cx("mach rounded-[16px] p-4 min-w-0 flex flex-col", className)} aria-label={t("evTitle")}>
      <header className="flex items-center gap-2 mb-2">
        <h3 className="text-[15px] font-semibold">{t("evTitle")}</h3>
        <span className="led on live" />
        <a href="#/alerts" className="link-btn ms-auto text-[13px]">{t("viewAll")}</a>
      </header>
      {list.length === 0 ? (
        <div className="flex-1 grid place-items-center text-ink3 text-[13px] py-6"><span className="inline-flex items-center gap-2"><Bell className="size-4" />{t("evNone")}</span></div>
      ) : (
        <ul className="flex flex-col -mx-2">
          {list.map((e) => {
            const meta = eventMeta(e.kind), f = focusOf(e, machines, users), on = !!f && f === sel;
            const body = (
              <>
                <meta.icon className="size-4 shrink-0 mt-[3px]" style={{ color: meta.color }} />
                <EventMsg message={e.message} truncate className="flex-1 min-w-0 text-[13px]" />
                <span className="text-ink3 text-[12px] whitespace-nowrap num">{ago(e.at, lang)}</span>
              </>
            );
            return (
              <li key={e.id}>
                {f ? (
                  <button className={cx("row-btn w-full !items-start gap-2.5 !py-2", on && "on")} onClick={() => select(on ? null : f)} title={t("evShow")} aria-pressed={on}>{body}</button>
                ) : (
                  <div className="flex items-start gap-2.5 px-2 py-2">{body}</div>
                )}
              </li>
            );
          })}
        </ul>
      )}
    </section>
  );
}
