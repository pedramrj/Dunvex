import { useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { ArrowDownRight, ArrowUpRight, Minus } from "lucide-react";
import { cx } from "../lib/format";
import { useI18n, type Lang } from "../lib/i18n";
import { usePrefs } from "../lib/prefs";
import { Flag } from "./Flag";

/* =================================================================== the chart kit
   One quiet system for every chart in the panel: thin marks, hairline grid, the
   data the only loud thing. Sizes are measured (text is never scaled), values
   ease between updates, a first draw sweeps in once, and every mark answers the
   pointer and the keyboard with a tooltip. Colours: --viz-1…6 (categorical, in a
   fixed order, validated for colour-blind readers on both themes); state colours
   are never reused for a series. Reduced motion stops every animation. */

export const VIZ = ["var(--viz-1)", "var(--viz-2)", "var(--viz-3)", "var(--viz-4)", "var(--viz-5)", "var(--viz-6)"];
export const vizColor = (i: number) => VIZ[i % VIZ.length];

/** False when the system or the panel asks for less motion. */
export function useMotionOK() {
  const { prefs } = usePrefs();
  const [sys, setSys] = useState(() => typeof matchMedia !== "undefined" && matchMedia("(prefers-reduced-motion: reduce)").matches);
  useEffect(() => {
    if (typeof matchMedia === "undefined") return;
    const m = matchMedia("(prefers-reduced-motion: reduce)");
    const on = () => setSys(m.matches);
    m.addEventListener("change", on);
    return () => m.removeEventListener("change", on);
  }, []);
  return !sys && (prefs as { motion?: string }).motion !== "reduced";
}

/** The width of an element, kept up to date. */
export function useWidth<T extends HTMLElement>(): [React.RefObject<T>, number] {
  const ref = useRef<T>(null);
  const [w, setW] = useState(0);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    setW(el.getBoundingClientRect().width);
    const ro = new ResizeObserver(([e]) => setW(e.contentRect.width));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  return [ref, w];
}

const ease = (x: number) => 1 - Math.pow(1 - x, 4);

/** Eases an array of numbers to new values (same length), snapping otherwise. */
export function useTween(target: number[], ms = 650): number[] {
  const motion = useMotionOK();
  const [cur, setCur] = useState(target);
  const from = useRef(target);
  const raf = useRef(0);
  const key = target.join(",");
  useEffect(() => {
    cancelAnimationFrame(raf.current);
    const start = from.current;
    if (!motion || start.length !== target.length) {
      from.current = target;
      setCur(target);
      return;
    }
    const t0 = performance.now();
    const step = (now: number) => {
      const k = Math.min(1, (now - t0) / ms);
      const e = ease(k);
      const v = target.map((x, i) => start[i] + (x - start[i]) * e);
      from.current = v;
      setCur(v);
      if (k < 1) raf.current = requestAnimationFrame(step);
    };
    raf.current = requestAnimationFrame(step);
    return () => cancelAnimationFrame(raf.current);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key, motion, ms]);
  return cur;
}

/** True once, a frame after mount: lets CSS sweep a first draw in. */
function useDrawn() {
  const [d, setD] = useState(false);
  useEffect(() => {
    const id = requestAnimationFrame(() => requestAnimationFrame(() => setD(true)));
    return () => cancelAnimationFrame(id);
  }, []);
  return d;
}

/* ------------------------------------------------------------------ numbers & time */

/** Clean axis ticks from 0 to just above max. */
export function niceTicks(max: number, count = 4, steps = [1, 2, 2.5, 5, 10]): number[] {
  if (!(max > 0)) return [0];
  const raw = max / count;
  const mag = Math.pow(10, Math.floor(Math.log10(raw)));
  const step = steps.map((m) => m * mag).find((s) => s >= raw) ?? raw;
  const out: number[] = [];
  for (let v = 0; v <= max + step * 0.001; v += step) out.push(v);
  if (out[out.length - 1] < max) out.push(out[out.length - 1] + step);
  return out;
}

/** Byte ticks in powers of 1024, so the axis reads 0, 256 MB, 512 MB… */
export function byteTicks(max: number, count = 4): number[] {
  if (!(max > 0)) return [0];
  let unit = 1;
  while (max / unit >= 1024) unit *= 1024;
  return niceTicks(max / unit, count, [1, 2, 5, 10]).map((v) => v * unit);
}

/** A bucket's name: its hour, or its day; span (the whole chart, seconds) picks days
 *  for an hourly axis that covers more than a day and a half. */
export function timeLabel(t: number, step: number, lang: Lang, long = false, span = 0): string {
  const d = new Date(t * 1000);
  const loc = lang === "fa" ? "fa-IR-u-ca-persian" : "en-GB";
  if (step < 86400 && !long && span > 129600) return new Intl.DateTimeFormat(loc, { weekday: "short", day: "numeric" }).format(d);
  if (step < 86400 && !long) return new Intl.DateTimeFormat(loc, { hour: "2-digit", minute: "2-digit", hour12: false }).format(d);
  if (step < 86400) return new Intl.DateTimeFormat(loc, { weekday: "short", day: "numeric", hour: "2-digit", minute: "2-digit", hour12: false }).format(d);
  return new Intl.DateTimeFormat(loc, long ? { weekday: "short", day: "numeric", month: "long" } : { day: "numeric", month: "short" }).format(d);
}

/* ------------------------------------------------------------------ tooltip */

function Tip({ x, y, w, children }: { x: number; y: number; w: number; children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null);
  const [tw, setTw] = useState(180);
  useLayoutEffect(() => {
    if (ref.current) setTw(ref.current.offsetWidth);
  });
  const left = Math.max(4, Math.min(w - tw - 4, x + 14 + tw > w ? x - tw - 14 : x + 14));
  return (
    <div ref={ref} role="status" className="viz-tip pointer-events-none absolute z-20" style={{ left, top: Math.max(0, y - 8) }}>
      {children}
    </div>
  );
}

export function TipRow({ color, label, value, line }: { color: string; label: ReactNode; value: ReactNode; line?: boolean }) {
  return (
    <div className="flex items-center gap-2 text-[12px] leading-5">
      <i className={line ? "viz-key-line" : "viz-key"} style={{ background: color }} />
      <span className="font-semibold text-ink num">{value}</span>
      <span className="text-ink3 truncate">{label}</span>
    </div>
  );
}

/* ------------------------------------------------------------------ time series */

export interface SeriesDef {
  key: string;
  label: string;
  color: string;
}

/**
 * Time series: overlaid areas (or stacked), a crosshair that snaps to the
 * nearest bucket and one tooltip with every series, keyboard stepping with the
 * arrow keys, a first draw that sweeps in once and values that ease on update.
 */
export function TimeChart({
  data, series, height = 240, format, axisFormat, step, stacked = false, onPick, empty, className, bytesAxis = true,
}: {
  data: { t: number; v: number[] }[];
  series: SeriesDef[];
  height?: number;
  format: (v: number) => string;
  axisFormat?: (v: number) => string;
  step: number;
  stacked?: boolean;
  onPick?: (t: number) => void;
  empty?: ReactNode;
  className?: string;
  bytesAxis?: boolean;
}) {
  const { lang, t } = useI18n();
  const id = useId().replace(/:/g, "");
  const [box, W] = useWidth<HTMLDivElement>();
  const [hover, setHover] = useState<number | null>(null);
  const [off, setOff] = useState<Set<number>>(new Set());
  const drawn = useDrawn();
  const flat = useMemo(() => data.flatMap((d) => d.v.map((v, i) => (off.has(i) ? 0 : v))), [data, off]);
  const tv = useTween(flat);
  const n = series.length;
  const vals = (i: number) => tv.slice(i * n, i * n + n);
  const sums = data.map((_, i) => (stacked ? vals(i).reduce((a, b) => a + b, 0) : Math.max(0, ...vals(i))));
  const rawMax = Math.max(0, ...data.map((d) => (stacked ? d.v.reduce((a, b, k) => a + (off.has(k) ? 0 : b), 0) : Math.max(0, ...d.v.filter((_, k) => !off.has(k))))));
  const ticks = bytesAxis ? byteTicks(rawMax) : niceTicks(rawMax);
  const maxT = useTween([ticks[ticks.length - 1] || 1])[0] || 1;
  const left = 4, right = 4, top = 10, bottom = 24;
  const H = height;
  const iw = Math.max(1, W - left - right);
  const x = (i: number) => left + (data.length <= 1 ? iw / 2 : (i / (data.length - 1)) * iw);
  const y = (v: number) => top + (H - top - bottom) * (1 - Math.min(1, v / maxT));
  const base = H - bottom;
  const axisF = axisFormat ?? format;

  const paths = series.map((_, si) => {
    const pts = data.map((_, i) => {
      const v = vals(i);
      const below = stacked ? v.slice(0, si).reduce((a, b) => a + b, 0) : 0;
      return [x(i), y(below + v[si]), y(below)] as const;
    });
    if (pts.length === 0) return { line: "", area: "" };
    const line = pts.map((p, i) => (i ? "L" : "M") + p[0].toFixed(1) + "," + p[1].toFixed(1)).join("");
    const area = line + pts.slice().reverse().map((p) => "L" + p[0].toFixed(1) + "," + p[2].toFixed(1)).join("") + "Z";
    return { line, area };
  });

  const pick = (clientX: number) => {
    const r = box.current?.getBoundingClientRect();
    if (!r || data.length === 0) return null;
    const px = clientX - r.left - left;
    return Math.max(0, Math.min(data.length - 1, Math.round((px / iw) * (data.length - 1))));
  };
  const span = data.length > 1 ? data[data.length - 1].t - data[0].t : 0;
  const xTicks = useMemo(() => {
    if (data.length < 2) return [];
    const want = Math.max(2, Math.min(8, Math.floor(iw / 92)));
    // an hourly axis over several days marks the viewer's midnights
    if (step < 86400 && span > 129600) {
      const days = data.map((d, i) => [d, i] as const).filter(([d]) => new Date(d.t * 1000).getHours() === 0).map(([, i]) => i);
      const every = Math.max(1, Math.ceil(days.length / want));
      return days.filter((_, k) => k % every === 0);
    }
    const every = Math.max(1, Math.round((data.length - 1) / (want - 1)));
    const out: number[] = [];
    for (let i = 0; i < data.length; i += every) out.push(i);
    return out;
  }, [data, iw, step, span]);

  const h = hover !== null ? data[hover] : null;
  const total = data.reduce((s, d) => s + d.v.reduce((a, b) => a + b, 0), 0);
  return (
    <div className={cx("relative", className)} dir="ltr">
      {n > 1 && (
        <div className="flex flex-wrap items-center gap-x-4 gap-y-1.5 mb-3" dir={lang === "fa" ? "rtl" : "ltr"}>
          {series.map((s, i) => (
            <button key={s.key} type="button" onClick={() => setOff((o) => { const c = new Set(o); c.has(i) ? c.delete(i) : c.add(i); return c.size === n ? o : c; })}
              aria-pressed={!off.has(i)} className={cx("viz-legend", off.has(i) && "opacity-40")}>
              <i className="viz-key" style={{ background: s.color }} />{s.label}
            </button>
          ))}
        </div>
      )}
      <div ref={box} className="relative outline-none" style={{ height: H }} tabIndex={data.length ? 0 : -1}
        aria-label={series.map((s) => s.label).join(", ")}
        onPointerMove={(e) => setHover(pick(e.clientX))} onPointerLeave={() => setHover(null)}
        onClick={() => hover !== null && onPick?.(data[hover].t)}
        onKeyDown={(e) => {
          if (e.key === "ArrowRight" || e.key === "ArrowLeft") { e.preventDefault(); setHover((v) => Math.max(0, Math.min(data.length - 1, (v ?? data.length - 1) + (e.key === "ArrowRight" ? 1 : -1)))); }
          if (e.key === "Escape") setHover(null);
          if (e.key === "Enter" && hover !== null) onPick?.(data[hover].t);
        }}
        onBlur={() => setHover(null)}>
        {W > 0 && (
          <svg width={W} height={H} className="block overflow-visible">
            <defs>
              {series.map((s, i) => (
                <linearGradient key={i} id={`${id}-g${i}`} x1="0" y1="0" x2="0" y2="1">
                  <stop offset="0%" stopColor={s.color} stopOpacity={stacked ? 0.34 : 0.22} />
                  <stop offset="100%" stopColor={s.color} stopOpacity={stacked ? 0.12 : 0} />
                </linearGradient>
              ))}
              <clipPath id={`${id}-clip`}>
                <rect x="0" y="0" height={H} width={drawn ? W : 0} className="viz-sweep" />
              </clipPath>
            </defs>
            {ticks.map((v) => <line key={v} x1={left} x2={W - right} y1={y(v)} y2={y(v)} className="viz-grid" />)}
            <g clipPath={`url(#${id}-clip)`}>
              {paths.map((p, i) => !off.has(i) && <path key={"a" + i} d={p.area} fill={`url(#${id}-g${i})`} />)}
              {paths.map((p, i) => !off.has(i) && <path key={"l" + i} d={p.line} fill="none" stroke={series[i].color} strokeWidth={2} strokeLinejoin="round" strokeLinecap="round" />)}
            </g>
            {/* the values ride above the series, haloed in the card's colour, so a line never crosses their digits */}
            {ticks.map((v) => v > 0 && <text key={"y" + v} x={left + 2} y={y(v) - 5} className="viz-axis viz-axis-y">{axisF(v)}</text>)}
            {xTicks.map((i) => (
              <text key={i} x={x(i)} y={H - 6} textAnchor={x(i) < 30 ? "start" : x(i) > W - 30 ? "end" : "middle"} className="viz-axis">{timeLabel(data[i].t, step, lang, false, span)}</text>
            ))}
            {hover !== null && (
              <g>
                <line x1={x(hover)} x2={x(hover)} y1={top} y2={base} className="viz-cross" />
                {series.map((s, si) => {
                  if (off.has(si)) return null;
                  const v = vals(hover);
                  const below = stacked ? v.slice(0, si).reduce((a, b) => a + b, 0) : 0;
                  return <circle key={si} cx={x(hover)} cy={y(below + v[si])} r={4} fill={s.color} className="viz-dot" />;
                })}
              </g>
            )}
          </svg>
        )}
        {data.length === 0 || total === 0 ? (
          <div className="absolute inset-0 grid place-items-center text-[13px] text-ink3 text-center px-6" dir={lang === "fa" ? "rtl" : "ltr"}>{empty ?? t("vzNoData")}</div>
        ) : null}
        {h && hover !== null && (
          <Tip x={x(hover)} y={Math.min(...series.map((_, si) => y(sums[hover] ?? 0) + si * 0))} w={W}>
            <div className="text-[11px] text-ink3 mb-1" dir={lang === "fa" ? "rtl" : "ltr"}>{timeLabel(h.t, step, lang, true)}</div>
            <div dir={lang === "fa" ? "rtl" : "ltr"}>
              {series.map((s, si) => !off.has(si) && <TipRow key={s.key} color={s.color} line label={s.label} value={format(h.v[si])} />)}
              {n > 1 && <div className="mt-1 pt-1 border-t border-hair text-[12px] flex justify-between gap-4"><span className="text-ink3">{t("total")}</span><span className="font-semibold num">{format(h.v.reduce((a, b, k) => a + (off.has(k) ? 0 : b), 0))}</span></div>}
            </div>
          </Tip>
        )}
      </div>
    </div>
  );
}

/* ------------------------------------------------------------------ live */

/**
 * The live line: the last minutes of throughput scroll by continuously (each new
 * sample slides in over the polling interval), the newest value rides the end.
 */
export function LiveChart({ samples, height = 180, interval = 3000, series, format }: {
  samples: { t: number; v: number[] }[];
  height?: number;
  interval?: number;
  series: SeriesDef[];
  format: (v: number) => string;
}) {
  const { lang } = useI18n();
  const id = useId().replace(/:/g, "");
  const [box, W] = useWidth<HTMLDivElement>();
  const motion = useMotionOK();
  const [shift, setShift] = useState(0);
  const [anim, setAnim] = useState(false);
  const last = samples[samples.length - 1]?.t ?? 0;
  const n = samples.length;
  const stepPx = n > 2 ? W / (n - 2) : W;
  useLayoutEffect(() => {
    if (!motion || n < 3) return;
    setAnim(false);
    setShift(stepPx);
    const id = requestAnimationFrame(() => requestAnimationFrame(() => { setAnim(true); setShift(0); }));
    return () => cancelAnimationFrame(id);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [last]);
  const max = Math.max(1, ...samples.flatMap((s) => s.v));
  const maxT = useTween([byteTicks(max).slice(-1)[0] || 1], 900)[0] || 1;
  const top = 8, bottom = 4;
  const H = height;
  const x = (i: number) => (i - 1) * stepPx;
  const y = (v: number) => top + (H - top - bottom) * (1 - Math.min(1, v / maxT));
  const lines = series.map((_, si) => samples.map((s, i) => (i ? "L" : "M") + x(i).toFixed(1) + "," + y(s.v[si]).toFixed(1)).join(""));
  const now = samples[n - 1];
  return (
    <div ref={box} className="relative overflow-hidden" style={{ height: H }} dir="ltr" aria-hidden>
      {W > 0 && n > 1 && (
        <svg width={W} height={H} className="block">
          <defs>
            {series.map((s, i) => (
              <linearGradient key={i} id={`${id}-l${i}`} x1="0" y1="0" x2="0" y2="1">
                <stop offset="0%" stopColor={s.color} stopOpacity={0.24} />
                <stop offset="100%" stopColor={s.color} stopOpacity={0} />
              </linearGradient>
            ))}
          </defs>
          {[0.25, 0.5, 0.75].map((k) => <line key={k} x1={0} x2={W} y1={top + (H - top - bottom) * k} y2={top + (H - top - bottom) * k} className="viz-grid" />)}
          <g style={{ transform: `translateX(${shift}px)`, transition: anim ? `transform ${interval}ms linear` : "none" }}>
            {lines.map((d, i) => <path key={"a" + i} d={d + `L${x(n - 1)},${H}L${x(0)},${H}Z`} fill={`url(#${id}-l${i})`} />)}
            {lines.map((d, i) => <path key={"l" + i} d={d} fill="none" stroke={series[i].color} strokeWidth={2} strokeLinejoin="round" strokeLinecap="round" />)}
          </g>
          {now && series.map((s, i) => <circle key={i} cx={x(n - 1) + shift} cy={y(now.v[i])} r={4} fill={s.color} className="viz-dot viz-live-dot" />)}
        </svg>
      )}
      {now && (
        <div className="absolute top-1 end-1 flex flex-col items-end gap-0.5" dir={lang === "fa" ? "rtl" : "ltr"}>
          {series.map((s, i) => (
            <span key={s.key} className="viz-chip"><i className="viz-key-line" style={{ background: s.color }} /><b className="num">{format(now.v[i])}</b><span className="text-ink3">{s.label}</span></span>
          ))}
        </div>
      )}
    </div>
  );
}

/* ------------------------------------------------------------------ ranked bars */

export interface BarItem {
  key: string;
  /** plain text (or a span without dir): the bar's own <bdi> finds its direction, so a
   *  Latin name in the Persian interface is cut at its end, never at its start */
  label: ReactNode;
  /** force the label's direction; omitted, it follows the label's first letter */
  dir?: "ltr" | "rtl";
  sub?: ReactNode;
  value: number;
  color?: string;
  icon?: ReactNode;
  /** a country's two-letter code: its flag goes before the label */
  flag?: string;
  onClick?: () => void;
  extra?: ReactNode;
}

/** Ranked horizontal bars: the label above, the value at the bar's tip, the share beside it. */
export function BarList({ items, format, max, total, limit = 8, emptyText, showShare = true }: {
  items: BarItem[];
  format: (v: number) => string;
  max?: number;
  total?: number;
  limit?: number;
  emptyText?: string;
  showShare?: boolean;
}) {
  const { pc, t } = useI18n();
  const [all, setAll] = useState(false);
  const shown = all ? items : items.slice(0, limit);
  const top = max ?? Math.max(1, ...items.map((i) => i.value));
  const sum = total ?? items.reduce((s, i) => s + i.value, 0);
  const tv = useTween(shown.map((i) => i.value));
  if (items.length === 0) return <div className="py-8 text-center text-[13px] text-ink3">{emptyText ?? t("vzNoData")}</div>;
  return (
    <div>
      <ul className="flex flex-col gap-3">
        {shown.map((it, i) => {
          const Tag = it.onClick ? "button" : "div";
          const w = Math.max(0.6, ((tv[i] ?? 0) / top) * 100);
          return (
            <li key={it.key}>
              <Tag type={it.onClick ? "button" : undefined} onClick={it.onClick} className={cx("viz-bar-row w-full text-start", it.onClick && "is-link")}>
                <div className="flex items-center gap-2 text-[13px] mb-1.5 min-w-0">
                  {it.icon}
                  {it.flag && <Flag cc={it.flag} className="me-0" />}
                  <bdi className="name-cut min-w-0 text-ink" dir={it.dir}>{it.label}</bdi>
                  {it.sub && <span className="text-[11.5px] text-ink3 truncate shrink-0">{it.sub}</span>}
                  <span className="ms-auto shrink-0 font-semibold num text-ink">{format(it.value)}</span>
                  {showShare && sum > 0 && <span className="shrink-0 w-11 text-end text-[11.5px] text-ink3 num">{pc((it.value / sum) * 100, it.value / sum < 0.1 ? 1 : 0)}</span>}
                </div>
                <div className="viz-track"><i style={{ width: w + "%", background: it.color ?? "var(--viz-1)" }} /></div>
                {it.extra}
              </Tag>
            </li>
          );
        })}
      </ul>
      {items.length > limit && (
        <button type="button" onClick={() => setAll((a) => !a)} className="link-btn mt-3 text-[12.5px]">{all ? t("vzLess") : t("vzMore").replace("{n}", String(items.length - limit))}</button>
      )}
    </div>
  );
}

/* ------------------------------------------------------------------ columns */

/** Columns over time (counts, money): 4px rounded caps, a tooltip per column. */
export function Columns({ data, format, step, height = 180, color = "var(--viz-1)", onPick }: {
  data: { t: number; v: number; sub?: string }[];
  format: (v: number) => string;
  step: number;
  height?: number;
  color?: string;
  onPick?: (t: number) => void;
}) {
  const { lang, t } = useI18n();
  const [box, W] = useWidth<HTMLDivElement>();
  const [hover, setHover] = useState<number | null>(null);
  const drawn = useDrawn();
  const vals = useTween(data.map((d) => d.v));
  const ticks = niceTicks(Math.max(0, ...data.map((d) => d.v)));
  const maxT = ticks[ticks.length - 1] || 1;
  const top = 10, bottom = 22;
  const band = data.length ? W / data.length : W;
  const bw = Math.max(2, Math.min(24, band * 0.62));
  const y = (v: number) => top + (height - top - bottom) * (1 - v / maxT);
  const span = data.length > 1 ? data[data.length - 1].t - data[0].t : 0;
  const midnights = step < 86400 && span > 129600;
  const every = Math.max(1, Math.ceil((midnights ? data.filter((d) => new Date(d.t * 1000).getHours() === 0).length : data.length) / Math.max(2, Math.floor(W / 80))));
  const shown = (d: { t: number }, i: number) => (midnights ? new Date(d.t * 1000).getHours() === 0 && Math.floor(i / 24) % every === 0 : i % every === 0);
  const h = hover !== null ? data[hover] : null;
  return (
    <div ref={box} className="relative" style={{ height }} dir="ltr" onPointerLeave={() => setHover(null)}>
      {W > 0 && (
        <svg width={W} height={height} className="block overflow-visible">
          {ticks.map((v) => <line key={v} x1={0} x2={W} y1={y(v)} y2={y(v)} className="viz-grid" />)}
          {data.map((d, i) => {
            const v = drawn ? vals[i] ?? 0 : 0;
            const hh = Math.max(0, height - bottom - y(v));
            const cxp = i * band + band / 2;
            const r = Math.min(4, bw / 2, hh);
            const x0 = cxp - bw / 2;
            const yy = height - bottom - hh;
            const path = hh <= 0 ? "" : `M${x0},${height - bottom}V${yy + r}Q${x0},${yy} ${x0 + r},${yy}H${x0 + bw - r}Q${x0 + bw},${yy} ${x0 + bw},${yy + r}V${height - bottom}Z`;
            return (
              <g key={d.t} onPointerEnter={() => setHover(i)} onClick={() => onPick?.(d.t)} className={cx("viz-col", hover === i && "is-hover")}>
                <rect x={i * band} y={top} width={band} height={height - top - bottom} fill="transparent" />
                <path d={path} fill={color} className="viz-col-bar" />
              </g>
            );
          })}
          {data.map((d, i) => shown(d, i) && <text key={"x" + i} x={i * band + band / 2} y={height - 6} textAnchor="middle" className="viz-axis">{timeLabel(d.t, step, lang, false, span)}</text>)}
          {ticks.map((v) => v > 0 && <text key={"y" + v} x={2} y={y(v) - 5} className="viz-axis viz-axis-y">{format(v)}</text>)}
        </svg>
      )}
      {data.length === 0 && <div className="absolute inset-0 grid place-items-center text-[13px] text-ink3">{t("vzNoData")}</div>}
      {h && hover !== null && (
        <Tip x={hover * band + band / 2} y={y(h.v)} w={W}>
          <div className="text-[11px] text-ink3 mb-0.5" dir={lang === "fa" ? "rtl" : "ltr"}>{timeLabel(h.t, step, lang, true)}</div>
          <div className="text-[13px] font-semibold num" dir={lang === "fa" ? "rtl" : "ltr"}>{format(h.v)}</div>
          {h.sub && <div className="text-[11.5px] text-ink3" dir={lang === "fa" ? "rtl" : "ltr"}>{h.sub}</div>}
        </Tip>
      )}
    </div>
  );
}

/* ------------------------------------------------------------------ week heatmap */

/** Hour-of-day by weekday: when the network is busy, one blue ramp light to dark. */
export function HeatWeek({ cells, format }: { cells: { dow: number; hour: number; bytes: number }[]; format: (v: number) => string }) {
  const { lang } = useI18n();
  const [hover, setHover] = useState<{ d: number; h: number; v: number } | null>(null);
  const grid = useMemo(() => {
    const g = Array.from({ length: 7 }, () => new Array(24).fill(0));
    for (const c of cells) if (c.dow >= 0 && c.dow < 7 && c.hour >= 0 && c.hour < 24) g[c.dow][c.hour] += c.bytes;
    return g;
  }, [cells]);
  const max = Math.max(1, ...grid.flat());
  // the week starts on Saturday in Iran, Monday elsewhere
  const order = lang === "fa" ? [6, 0, 1, 2, 3, 4, 5] : [1, 2, 3, 4, 5, 6, 0];
  const dayName = (d: number) => new Intl.DateTimeFormat(lang === "fa" ? "fa-IR" : "en-GB", { weekday: "short" }).format(new Date(Date.UTC(2023, 0, 1 + d)));
  const hourName = (h: number) => new Intl.NumberFormat(lang === "fa" ? "fa-IR" : "en-US").format(h);
  return (
    <div className="relative">
      <div className="grid gap-[3px]" style={{ gridTemplateColumns: "auto repeat(24, minmax(0, 1fr))" }} dir="ltr" onPointerLeave={() => setHover(null)}>
        {order.map((d) => (
          <div key={d} className="contents">
            <div className="text-[11px] text-ink3 pe-2 leading-none self-center whitespace-nowrap" dir={lang === "fa" ? "rtl" : "ltr"}>{dayName(d)}</div>
            {grid[d].map((v, h) => {
              const k = v / max;
              return (
                <div key={h} className="viz-heat" onPointerEnter={() => setHover({ d, h, v })} tabIndex={-1}
                  style={{ background: k === 0 ? "var(--viz-heat-0)" : `color-mix(in oklab, var(--viz-1) ${Math.round(8 + Math.pow(k, 0.8) * 92)}%, var(--viz-heat-0))` }} />
              );
            })}
          </div>
        ))}
        <div />
        {Array.from({ length: 24 }, (_, h) => <div key={h} className="text-[10px] text-ink3 text-center mt-1 num">{h % 3 === 0 ? hourName(h) : ""}</div>)}
      </div>
      <div className="flex items-center gap-2 mt-3 text-[11px] text-ink3">
        <span>{lang === "fa" ? "کم" : "Less"}</span>
        {[0.12, 0.35, 0.6, 0.85, 1].map((k) => <i key={k} className="size-3 rounded-[3px]" style={{ background: `color-mix(in oklab, var(--viz-1) ${Math.round(8 + Math.pow(k, 0.8) * 92)}%, var(--viz-heat-0))` }} />)}
        <span>{lang === "fa" ? "زیاد" : "More"}</span>
        {hover && <span className="ms-auto text-ink2 num">{dayName(hover.d)} · {hourName(hover.h)}:{lang === "fa" ? "۰۰" : "00"} — <b className="text-ink">{format(hover.v)}</b></span>}
      </div>
    </div>
  );
}

/* ------------------------------------------------------------------ shares */

/** One whole split into parts: a tall segmented bar with its legend under it. */
export function SegBar({ parts, format, height = 28 }: { parts: { key: string; label: ReactNode; value: number; color: string; onClick?: () => void }[]; format: (v: number) => string; height?: number }) {
  const { pc } = useI18n();
  const total = parts.reduce((s, p) => s + p.value, 0);
  const tv = useTween(parts.map((p) => p.value));
  const [hover, setHover] = useState<number | null>(null);
  return (
    <div>
      <div className="flex gap-[2px] w-full" style={{ height }} dir="ltr" onPointerLeave={() => setHover(null)}>
        {total > 0 ? parts.map((p, i) => {
          const share = (tv[i] ?? 0) / Math.max(1, tv.reduce((a, b) => a + b, 0));
          if (share <= 0) return null;
          return (
            <button key={p.key} type="button" onClick={p.onClick} onPointerEnter={() => setHover(i)} onFocus={() => setHover(i)}
              aria-label={`${typeof p.label === "string" ? p.label : p.key}: ${format(p.value)}`}
              className={cx("viz-seg", hover === i && "is-hover")} style={{ flexGrow: share, flexBasis: 0, background: p.color }}>
              {share > 0.09 && <span className="viz-seg-label num">{pc(share * 100, 0)}</span>}
            </button>
          );
        }) : <div className="flex-1 rounded-[4px] bg-fg/[.05]" />}
      </div>
      <ul className="flex flex-wrap gap-x-4 gap-y-1.5 mt-3">
        {parts.map((p, i) => (
          <li key={p.key} className={cx("flex items-center gap-1.5 text-[12px]", hover === i ? "text-ink" : "text-ink2")}>
            <i className="viz-key" style={{ background: p.color }} />{p.label}
            <span className="text-ink3 num">{format(p.value)}</span>
          </li>
        ))}
      </ul>
    </div>
  );
}

/* ------------------------------------------------------------------ figures */

/** The change against the previous period: an arrow, the share and whether it is good. */
export function Delta({ now, prev, upGood = true, className }: { now: number; prev: number; upGood?: boolean; className?: string }) {
  const { pc, t } = useI18n();
  if (!(prev > 0) && !(now > 0)) return null;
  if (!(prev > 0)) return <span className={cx("viz-delta is-new", className)}>{t("vzNew")}</span>;
  const d = ((now - prev) / prev) * 100;
  const flat = Math.abs(d) < 0.5;
  const good = flat ? null : (d > 0) === upGood;
  const Icon = flat ? Minus : d > 0 ? ArrowUpRight : ArrowDownRight;
  return (
    <span className={cx("viz-delta", good === true && "is-good", good === false && "is-bad", className)} title={t("vzVsPrev")}>
      <Icon className="size-3.5" aria-hidden />
      <span className="num">{pc(Math.abs(d), Math.abs(d) < 10 ? 1 : 0)}</span>
    </span>
  );
}

/** A small line of the recent trend (no axes), in the de-emphasis ink, the end lit. */
export function Spark({ values, color = "var(--viz-1)", height = 36, className }: { values: number[]; color?: string; height?: number; className?: string }) {
  const [box, W] = useWidth<HTMLDivElement>();
  const id = useId().replace(/:/g, "");
  const v = useTween(values);
  const max = Math.max(1e-9, ...v);
  const min = Math.min(0, ...v);
  const x = (i: number) => (v.length <= 1 ? W : (i / (v.length - 1)) * (W - 4) + 2);
  const y = (n: number) => 3 + (height - 6) * (1 - (n - min) / (max - min || 1));
  const d = v.map((n, i) => (i ? "L" : "M") + x(i).toFixed(1) + "," + y(n).toFixed(1)).join("");
  return (
    <div ref={box} className={cx("w-full", className)} style={{ height }} aria-hidden dir="ltr">
      {W > 0 && v.length > 1 && (
        <svg width={W} height={height} className="block overflow-visible">
          <defs><linearGradient id={id} x1="0" y1="0" x2="0" y2="1"><stop offset="0%" stopColor={color} stopOpacity={0.2} /><stop offset="100%" stopColor={color} stopOpacity={0} /></linearGradient></defs>
          <path d={d + `L${x(v.length - 1)},${height}L${x(0)},${height}Z`} fill={`url(#${id})`} />
          <path d={d} fill="none" stroke={color} strokeWidth={1.75} strokeLinejoin="round" strokeLinecap="round" />
          <circle cx={x(v.length - 1)} cy={y(v[v.length - 1])} r={3} fill={color} className="viz-dot" />
        </svg>
      )}
    </div>
  );
}

/** A readout: label, the figure, what it compares to, and an optional trend. */
export function Kpi({ label, value, sub, delta, spark, sparkColor, icon, onClick, className, accent, foot }: {
  foot?: ReactNode;
  label: ReactNode;
  value: ReactNode;
  sub?: ReactNode;
  delta?: ReactNode;
  spark?: number[];
  sparkColor?: string;
  icon?: ReactNode;
  onClick?: () => void;
  className?: string;
  accent?: string;
}) {
  const Tag = onClick ? "button" : "div";
  return (
    <Tag type={onClick ? "button" : undefined} onClick={onClick} style={accent ? ({ ["--k" as string]: accent } as React.CSSProperties) : undefined}
      className={cx("lux-kpi text-start min-w-0", onClick && "is-link", className)}>
      <div className="flex items-center gap-2 min-w-0">
        {icon && <span className="lux-kpi-icon" aria-hidden>{icon}</span>}
        <span className="text-[12.5px] text-ink2 truncate">{label}</span>
      </div>
      <div className="flex flex-wrap items-end justify-between gap-x-2 gap-y-1 mt-2.5 min-w-0">
        <div className="lux-figure min-w-0">{value}</div>
        {delta && <span className="shrink-0 mb-0.5">{delta}</span>}
      </div>
      {sub && <div className="text-[12px] text-ink3 mt-1.5 truncate">{sub}</div>}
      {spark && spark.length > 1 && <Spark values={spark} color={sparkColor} className="mt-auto pt-3" height={38} />}
      {foot && <div className="mt-auto pt-3">{foot}</div>}
    </Tag>
  );
}

/** A figure with its unit set small, e.g. "۲٫۴ ترابایت". */
export function Figure({ text, className }: { text: string; className?: string }) {
  const m = text.match(/^([^\s]+)\s+(.+)$/);
  if (!m) return <span className={cx("num", className)}>{text}</span>;
  return (
    <span className={cx("lux-fig", className)}>
      <span className="num">{m[1]}</span>
      <span className="lux-unit">{m[2]}</span>
    </span>
  );
}

/** A radial meter for one share (CPU, memory, disk): the arc fills, the figure sits inside. */
export function Dial({ value, label, size = 104, color }: { value: number; label: ReactNode; size?: number; color?: string }) {
  const { pc } = useI18n();
  const v = useTween([Math.max(0, Math.min(100, value))], 900)[0];
  const r = size / 2 - 8;
  const c = 2 * Math.PI * r;
  const arc = 0.75;
  const tone = color ?? (v >= 90 ? "var(--bad)" : v >= 75 ? "var(--warn)" : "var(--viz-1)");
  return (
    <div className="flex flex-col items-center gap-1.5">
      <div className="relative" style={{ width: size, height: size }}>
        <svg width={size} height={size} className="block" style={{ transform: "rotate(135deg)" }} aria-hidden>
          <circle cx={size / 2} cy={size / 2} r={r} fill="none" stroke="var(--viz-track)" strokeWidth={7} strokeDasharray={`${c * arc} ${c}`} strokeLinecap="round" />
          <circle cx={size / 2} cy={size / 2} r={r} fill="none" stroke={tone} strokeWidth={7} strokeDasharray={`${(c * arc * v) / 100} ${c}`} strokeLinecap="round" />
        </svg>
        <div className="absolute inset-0 grid place-items-center">
          <span className="text-[19px] font-semibold num">{pc(v, 0)}</span>
        </div>
      </div>
      <div className="text-[12px] text-ink2">{label}</div>
    </div>
  );
}

/** A thin share meter with what it measures written under it. */
export function MiniMeter({ value, max, color = "var(--viz-1)", label }: { value: number; max: number; color?: string; label?: ReactNode }) {
  const v = useTween([max > 0 ? Math.min(100, (value / max) * 100) : 0])[0];
  return (
    <div>
      <div className="viz-track"><i style={{ width: v + "%", background: color }} /></div>
      {label && <div className="text-[11.5px] text-ink3 mt-1.5">{label}</div>}
    </div>
  );
}
