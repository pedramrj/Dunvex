// The overview's signal rack: this server as the main module, and every protocol
// as a card in a grid: its light, name and port, a segment meter of its live
// traffic against the busiest one, and its speed now and traffic so far.
import type { Line, Overview } from "../lib/api";
import { bytes, cx, groups, speed } from "../lib/format";
import { useI18n } from "../lib/i18n";
import { isRTL } from "../lib/langs";
import { Logo } from "./Logo";
import { navigate } from "../App";

const color = (l: Line) => groups.find((g) => g.id === l.group)?.color ?? "var(--primary2)";
const noCore = (l: Line) => /not installed/i.test(l.error);
const rate = (l: Line) => l.rateUp + l.rateDown;

function state(l: Line): "off" | "nocore" | "err" | "live" | "idle" {
  if (!l.enabled) return "off";
  if (noCore(l)) return "nocore";
  if (l.error) return "err";
  return rate(l) > 512 ? "live" : "idle";
}
const led = { off: "", nocore: "rd", err: "rd", live: "on live", idle: "bl" } as const;

/** Lit cells of a 12-cell meter, on a log scale against the busiest protocol. */
function level(r: number, max: number) {
  if (r <= 0 || max <= 0) return 0;
  return Math.max(1, Math.round((12 * Math.log1p(r)) / Math.log1p(max)));
}

export function Cells({ lit, n = 12, c, vertical }: { lit: number; n?: number; c: string; vertical?: boolean }) {
  return (
    <span className={cx("flex gap-[2px]", vertical ? "flex-col-reverse" : "")} dir="ltr" aria-hidden>
      {Array.from({ length: n }, (_, i) => (
        <i key={i} className={vertical ? "w-3 h-[6px] rounded-[1.5px]" : "flex-1 h-[7px] rounded-[1.5px]"}
          style={i < lit ? { background: c, boxShadow: `0 0 6px color-mix(in oklab, ${c} 55%, transparent)` } : { background: "color-mix(in oklab, var(--text3) 20%, transparent)" }} />
      ))}
    </span>
  );
}

export function Rack({ d, server }: { d: Overview; server: string }) {
  const { t, lang, n, pc } = useI18n();
  const lines = d.lines;
  const max = Math.max(1, ...lines.map(rate));
  const sys = d.system;
  const cpu = sys.cpu ?? 0, mem = sys.memTotal ? (sys.memUsed / sys.memTotal) * 100 : 0;
  const live = d.live[d.live.length - 1] ?? { up: 0, down: 0 };
  const running = lines.filter((l) => state(l) === "live").length;
  const on = lines.filter((l) => l.enabled).length;

  const chip = (label: string, value: string, tone?: string) => (
    <span className="stat-chip"><span className="ss">{label}</span><b className="font-semibold num" style={tone ? { color: tone } : undefined}>{value}</b></span>
  );

  return (
    <div className="mach rounded-[16px] overflow-hidden">
      <div className="flex flex-wrap items-center gap-2 px-4 pt-3.5 pb-3 border-b border-hair">
        <h3 className="text-[15px] font-semibold me-1">{t("rackTitle")}</h3>
        <span className="ss me-auto">SIGNAL RACK</span>
        <button className="stat-chip" onClick={() => navigate("users")}><span className="led on live" /><b className="font-semibold num">{n(d.online)}</b>{t("rackOnline")}<span className="text-ink3">/ {n(d.users)}</span></button>
        {chip(t("rackToday"), bytes(d.today.up + d.today.down, lang))}
        {chip(t("rackMonth"), bytes(d.month.up + d.month.down, lang))}
        {chip("CPU", pc(cpu, 0), cpu > 90 ? "var(--warn)" : undefined)}
        {chip("MEM", pc(mem, 0), mem > 90 ? "var(--warn)" : undefined)}
      </div>

      {/* wide screens: the server as a strip, then every protocol as a card in a grid */}
      <div className="hidden md:flex flex-col gap-3 p-4">
        <div className="rounded-[12px] border border-hair2 px-4 py-3 bg-gradient-to-b from-panel3 to-panel2 shadow-[inset_0_1px_0_var(--edge)] grid grid-cols-[minmax(0,1.3fr)_auto_minmax(0,1fr)_minmax(0,1fr)] items-center gap-5">
          <div className="min-w-0">
            <div className="flex items-center gap-2 min-w-0"><Logo part="emblem" height={20} /><span className="text-[13.5px] font-semibold truncate" dir="auto">{server}</span><span className="led on shrink-0" /></div>
            <div className="mt-1 text-[12px] text-ink3 truncate">{t("rackActive").replace("{n}", n(running)).replace("{m}", n(on))}</div>
          </div>
          <div className="flex items-baseline gap-1.5" dir="ltr"><b className="mono text-[22px] font-semibold">{speed(live.up + live.down, "en").split(" ")[0]}</b><span className="ss">{speed(live.up + live.down, "en").split(" ")[1] ?? ""}</span></div>
          <div className="min-w-0"><div className="flex justify-between text-[12px] mb-1"><span className="ss">CPU</span><span className="num">{pc(cpu, 0)}</span></div><Cells lit={Math.round(cpu / 10)} n={10} c={cpu > 90 ? "var(--warn)" : "var(--ok)"} /></div>
          <div className="min-w-0"><div className="flex justify-between text-[12px] mb-1"><span className="ss">MEM</span><span className="num" style={mem > 90 ? { color: "var(--warn)" } : undefined}>{pc(mem, 0)}</span></div><Cells lit={Math.round(mem / 10)} n={10} c={mem > 90 ? "var(--warn)" : "var(--ok)"} /></div>
        </div>
        <div className="grid gap-2 grid-cols-[repeat(auto-fill,minmax(180px,1fr))]">
          {lines.map((l) => {
            const st = state(l), c = color(l);
            const status = st === "nocore" ? <span className="text-bad">{t("rackNoCore")}</span> : st === "off" ? t("rackOff")
              : st === "err" ? <span className="text-bad">{t("error")}</span> : st === "live" ? <span className="text-ink num">{speed(rate(l), lang)}</span> : t("rackIdle");
            return (
              <button key={l.id} onClick={() => navigate("protocols", String(l.id))} title={l.error || l.remark || l.name}
                className={cx("rack-mod relative min-w-0 rounded-[11px] border ps-3.5 pe-3 py-2.5 text-start flex flex-col gap-2", st === "off" ? "border-hair opacity-55" : "border-hair2")}>
                <span aria-hidden className="absolute inset-y-2.5 start-0 w-[3px] rounded-full" style={{ background: st === "off" ? "var(--border2)" : st === "nocore" || st === "err" ? "var(--bad)" : c }} />
                <span className="flex items-center gap-2 min-w-0">
                  <span className={cx("led shrink-0", led[st])} />
                  <span className="flex-1 min-w-0 truncate text-[13px] font-semibold" dir="ltr" style={{ textAlign: isRTL(lang) ? "right" : "left" }}>{l.remark || l.name}</span>
                  <span className="shrink-0 mono text-[11px] text-ink3" dir="ltr">:{l.port}</span>
                </span>
                <Cells lit={st === "off" || st === "nocore" ? 0 : Math.round((level(rate(l), max) * 16) / 12)} n={16} c={c} />
                <span className="flex items-center justify-between gap-2 text-[11.5px] text-ink3">
                  <span className="truncate">{status}</span>
                  {st !== "off" && st !== "nocore" && <span className="num shrink-0">{bytes(l.up + l.down, lang)}</span>}
                </span>
              </button>
            );
          })}
        </div>
      </div>

      {/* phones: one row per protocol */}
      <ul className="md:hidden divide-y divide-[var(--border)]">
        {lines.map((l) => {
          const st = state(l), c = color(l);
          return (
            <li key={l.id}>
              <button onClick={() => navigate("protocols", String(l.id))} className="w-full grid grid-cols-[10px_minmax(0,1fr)_92px] items-center gap-3 px-4 py-3 text-start">
                <span className={cx("led", led[st])} />
                <span className="min-w-0"><span className="block font-semibold truncate" dir="ltr" style={{ textAlign: isRTL(lang) ? "right" : "left" }}>{l.remark || l.name}</span>
                  <span className="block text-[12px] text-ink3 truncate">{st === "nocore" ? <span className="text-bad">{t("rackNoCore")}</span> : st === "off" ? t("rackOff") : st === "live" ? speed(rate(l), lang) : bytes(l.up + l.down, lang)} · <span className="mono" dir="ltr">:{l.port}</span></span></span>
                <Cells lit={st === "off" || st === "nocore" ? 0 : Math.round(level(rate(l), max) * 10 / 12)} n={10} c={c} />
              </button>
            </li>
          );
        })}
      </ul>
    </div>
  );
}
