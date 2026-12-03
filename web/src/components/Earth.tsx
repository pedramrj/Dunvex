// The live world map: real coastlines (Natural Earth), every server and node as
// a pin, every place users connect from as a light, and an arc from each place
// to each server its devices reach. Places come from the server's own offline
// data; the map never receives an address. Zoom with the wheel, drag to move.
import { useEffect, useMemo, useRef, useState } from "react";
import { Minus, Plus, RotateCcw, Search, Server as ServerIcon, Signal, Globe2 } from "lucide-react";
import { api, type MapPlace, type MapServer, type Operators, type OperatorView, type UserMap } from "../lib/api";
import { useI18n } from "../lib/i18n";
import { cx, regionName } from "../lib/format";
import { operatorName } from "../lib/operators";
import { BORDERS, LAND, WORLD, toXY } from "../lib/world";
import { navigate } from "../App";
import { usePrefs } from "../lib/prefs";

const W = WORLD.w, H = WORLD.h;
export const SERVER_COLORS = ["#3d8bff", "#24cfd2", "#a48bff", "#3ad48a", "#ff8fb1", "#f2c94c", "#7fd1ff"];
/** The same seven a step deeper, for the light theme's pale map, globe and rack. */
export const SERVER_COLORS_LIGHT = ["#1f63d6", "#0a8a8d", "#6e4fe0", "#12965a", "#d1436f", "#a87d00", "#1782c0"];
/** A server's colour, the same everywhere (its place in the list); light: the light theme's set. */
export const serverColor = (servers: MapServer[], id: number, light = false) => {
  const i = servers.findIndex((s) => s.id === id), set = light ? SERVER_COLORS_LIGHT : SERVER_COLORS;
  return set[(i < 0 ? 0 : i) % set.length];
};

type View = { k: number; x: number; y: number };
const FULL: View = { k: 1, x: 0, y: 0 };

/** The view's height in map units at zoom k, for a box of shape a (height / width; the world's own is H / W). */
const vh = (k: number, a = H / W) => (W / k) * a;
/** The least zoom at which a box of shape a stays inside the world. */
const kMin = (a = H / W) => Math.max(1, (W * a) / H);

/** Fits a view around points (in map units), with some air. */
function fit(pts: [number, number][], maxK = 6, a = H / W): View {
  if (!pts.length) return clamp(FULL, a);
  let x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity;
  for (const [x, y] of pts) { x0 = Math.min(x0, x); y0 = Math.min(y0, y); x1 = Math.max(x1, x); y1 = Math.max(y1, y); }
  const pad = 40;
  const k = Math.max(kMin(a), Math.min(maxK, W / (x1 - x0 + 2 * pad), (W * a) / (y1 - y0 + 2 * pad)));
  const cx_ = (x0 + x1) / 2, cy = (y0 + y1) / 2;
  return clamp({ k, x: cx_ - W / k / 2, y: cy - vh(k, a) / 2 }, a);
}
function clamp(v: View, a = H / W): View {
  const k = Math.max(kMin(a), Math.min(8, v.k));
  return { k, x: Math.max(0, Math.min(W - W / k, v.x)), y: Math.max(0, Math.min(H - vh(k, a), v.y)) };
}

/** An arc from a place to a server, bowed up in proportion to its length. */
function arc(a: [number, number], b: [number, number]) {
  const mx = (a[0] + b[0]) / 2, my = (a[1] + b[1]) / 2, d = Math.hypot(b[0] - a[0], b[1] - a[1]);
  return `M${a[0].toFixed(1)},${a[1].toFixed(1)} Q${mx.toFixed(1)},${(my - d * 0.32).toFixed(1)} ${b[0].toFixed(1)},${b[1].toFixed(1)}`;
}

export function placeKey(p: MapPlace) { return p.cc + "|" + (p.region ?? "") + "|" + (p.city ?? ""); }

interface Props {
  data: UserMap | null;
  /** only this user's places (the user drawer) */
  focusUser?: number;
  /** highlight: a place key, a server id ("s:3"), a user ("u:12") or a network ("op:44244") */
  hl?: string | null;
  setHl?: (h: string | null) => void;
  height?: number | string;
  compact?: boolean;
  /** move the view to whatever is highlighted (the live scene, where other views select too) */
  follow?: boolean;
  /** fill the box at its own shape (framing the network's region) instead of the whole world letterboxed */
  fill?: boolean;
}

export function Earth({ data, focusUser, hl, setHl, height = 520, compact, follow, fill }: Props) {
  const { t, lang, n, sep } = useI18n();
  const { prefs, resolvedTheme } = usePrefs();
  const light = resolvedTheme === "light";
  const [view, setViewState] = useState<View>(FULL);
  const viewRef = useRef<View>(FULL);
  const tween = useRef(0);
  const setView = (v: View | ((v: View) => View)) => {
    cancelAnimationFrame(tween.current);
    setViewState((old) => { const nv = typeof v === "function" ? v(old) : v; viewRef.current = nv; return nv; });
  };
  const [tip, setTip] = useState<{ x: number; y: number; p: MapPlace } | null>(null);
  const box = useRef<HTMLDivElement>(null);
  const drag = useRef<{ px: number; py: number; v: View } | null>(null);
  // the box's shape, in fill mode (no taller than square, so a narrow box still shows a region)
  const [aspect, setAspect] = useState(H / W);
  const [boxW, setBoxW] = useState(W);
  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const on = () => {
      const r = el.getBoundingClientRect();
      if (r.width <= 0 || r.height <= 0) return;
      setBoxW(r.width);
      if (fill) setAspect(Math.min(1, Math.max(H / W, r.height / r.width)));
    };
    on();
    const ro = new ResizeObserver(on);
    ro.observe(el);
    return () => ro.disconnect();
  }, [fill]);

  const servers = data?.servers ?? [];
  const pinOf = useMemo(() => {
    const m = new Map<number, [number, number]>();
    for (const s of servers) if (s.place) m.set(s.id, toXY(s.place.lon, s.place.lat));
    return m;
  }, [servers]);
  const places = useMemo(() => {
    const list = data?.places ?? [];
    if (focusUser == null) return list;
    return list.map((p) => ({ ...p, devices: p.devices.filter((d) => d.uid === focusUser) })).filter((p) => p.devices.length);
  }, [data, focusUser]);

  // arcs: one per place and the server (or relay) its devices reach, counted
  // by devices; then each relay's trunk to its server, which every device
  // behind it rides (drawn faint and still when nobody is on it)
  const arcs = useMemo(() => {
    const out: { key: string; d: string; color: string; place: string; server: number; w: number; trunk?: boolean; idle?: boolean }[] = [];
    const trunks = new Map<string, { from: number; to: number; count: number }>();
    const ride = (from: number, to: number, count: number) => {
      const k = from + ">" + to, tr = trunks.get(k);
      trunks.set(k, { from, to, count: (tr?.count ?? 0) + count });
    };
    for (const p of places) {
      const at = toXY(p.lon, p.lat), per = new Map<number, number>();
      for (const d of p.devices) {
        if (d.relay) {
          per.set(d.relay, (per.get(d.relay) ?? 0) + 1);
          for (const s of d.via) ride(d.relay, s, 1);
        } else for (const s of d.via) per.set(s, (per.get(s) ?? 0) + 1);
      }
      for (const [sid, count] of per) {
        const pin = pinOf.get(sid);
        if (!pin || Math.hypot(pin[0] - at[0], pin[1] - at[1]) < 2) continue;
        out.push({ key: placeKey(p) + ">" + sid, d: arc(at, pin), color: serverColor(servers, sid, light), place: placeKey(p), server: sid, w: Math.min(3, 0.8 + Math.log2(1 + count) * 0.6) });
      }
    }
    for (const sv of servers) if (sv.role === "relay") ride(sv.id, sv.target ?? 0, 0);
    for (const [k, tr] of trunks) {
      const a = pinOf.get(tr.from), b = pinOf.get(tr.to);
      if (!a || !b || Math.hypot(a[0] - b[0], a[1] - b[1]) < 2) continue;
      out.push({ key: "t:" + k, d: arc(a, b), color: serverColor(servers, tr.to, light), place: "", server: tr.to, trunk: true, idle: tr.count === 0,
        w: tr.count ? Math.min(3.6, 1.1 + Math.log2(1 + tr.count) * 0.7) : 1 });
    }
    return out;
  }, [places, pinOf, servers, light]);

  // the drawer's map opens on its user
  useEffect(() => {
    if (focusUser == null || !data) return;
    const pts: [number, number][] = places.map((p) => toXY(p.lon, p.lat));
    for (const p of places) for (const d of p.devices) for (const s of d.via) { const pin = pinOf.get(s); if (pin) pts.push(pin); }
    setView(fit(pts, 5, aspect));
  }, [focusUser, data]); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    if (!follow || !data) return;
    const pts: [number, number][] = [];
    const addPlace = (p: MapPlace) => { pts.push(toXY(p.lon, p.lat)); for (const d of p.devices) for (const s of [...d.via, ...(d.relay ? [d.relay] : [])]) { const pin = pinOf.get(s); if (pin) pts.push(pin); } };
    if (hl?.startsWith("s:")) {
      const id = +hl.slice(2), pin = pinOf.get(id);
      if (pin) pts.push(pin);
      for (const p of places) if (p.devices.some((d) => d.via.includes(id) || d.relay === id)) pts.push(toXY(p.lon, p.lat));
    } else if (hl?.startsWith("u:")) {
      for (const p of places) if (p.devices.some((d) => d.uid === +hl.slice(2))) addPlace(p);
    } else if (hl?.startsWith("op:")) {
      for (const p of places) if (p.devices.some((d) => d.asn === +hl.slice(3))) addPlace(p);
    } else if (hl) {
      const p = places.find((x) => placeKey(x) === hl);
      if (p) addPlace(p);
    }
    // nothing chosen: in fill mode the whole network (every server and place), else the world
    if (!pts.length && fill) {
      for (const p of places) pts.push(toXY(p.lon, p.lat));
      for (const pin of pinOf.values()) pts.push(pin);
    }
    const to = pts.length ? fit(pts, hl ? 4 : 3, aspect) : clamp(FULL, aspect);
    const reduced = prefs.motion === "reduced" || window.matchMedia?.("(prefers-reduced-motion: reduce)").matches;
    if (reduced) { setView(to); return; }
    const from = viewRef.current, t0 = performance.now(), dur = 700;
    const step = (now: number) => {
      const k = Math.min(1, (now - t0) / dur), e = 1 - Math.pow(1 - k, 3);
      const v = { k: from.k + (to.k - from.k) * e, x: from.x + (to.x - from.x) * e, y: from.y + (to.y - from.y) * e };
      viewRef.current = v;
      setViewState(v);
      if (k < 1) tween.current = requestAnimationFrame(step);
    };
    cancelAnimationFrame(tween.current);
    tween.current = requestAnimationFrame(step);
    return () => cancelAnimationFrame(tween.current);
  }, [hl, follow, data === null, aspect]); // eslint-disable-line react-hooks/exhaustive-deps

  const zoomAt = (factor: number, fx = 0.5, fy = 0.5) => setView((v) => {
    const k = Math.max(1, Math.min(8, v.k * factor));
    const wx = v.x + (W / v.k) * fx, wy = v.y + vh(v.k, aspect) * fy;
    return clamp({ k, x: wx - (W / k) * fx, y: wy - vh(k, aspect) * fy }, aspect);
  });
  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const wheel = (e: WheelEvent) => {
      e.preventDefault();
      const r = el.getBoundingClientRect();
      zoomAt(e.deltaY < 0 ? 1.25 : 0.8, (e.clientX - r.left) / r.width, (e.clientY - r.top) / r.height);
    };
    el.addEventListener("wheel", wheel, { passive: false });
    return () => el.removeEventListener("wheel", wheel);
  }, []);

  // labels and lights keep their screen size: s is map units per screen pixel
  const k = view.k, s = W / k / Math.max(240, boxW);
  const isHl = (place: string, uids: number[], sids: number[], asns: number[] = []) => !hl || hl === place || (hl.startsWith("u:") && uids.includes(+hl.slice(2))) || (hl.startsWith("s:") && sids.includes(+hl.slice(2))) || (hl.startsWith("op:") && asns.includes(+hl.slice(3)));
  const maxDev = Math.max(1, ...places.map((p) => p.devices.length));
  const litPlace = (p: MapPlace) => isHl(placeKey(p), p.devices.map((d) => d.uid), p.devices.flatMap((d) => (d.relay ? [...d.via, d.relay] : d.via)), p.devices.map((d) => d.asn ?? 0));

  // place names, placed on every draw: the lit and busier places first, each right of its dot (else
  // left of it), inside the view and clear of every name already placed, of every place's light and
  // of the servers' pins and names; a name that fits nowhere is left off (its light, the lists and
  // the tooltip still name it)
  const names = new Map<string, { x: number; right: boolean }>();
  if (!compact) {
    const taken: [number, number, number, number][] = [];
    for (const sv of servers) {
      const pin = pinOf.get(sv.id);
      if (!pin) continue;
      const z = 6 * s, w = sv.name.length * 6.6 * s, ny = pin[1] - z * 2.6;
      taken.push([pin[0] - z, pin[1] - z, pin[0] + z, pin[1] + z], [pin[0] - w / 2, ny - 9 * s, pin[0] + w / 2, ny + 3 * s]);
    }
    for (const p of places) {
      const [x, y] = toXY(p.lon, p.lat), r = (2.2 + 4.5 * Math.sqrt(p.devices.length / maxDev)) * s;
      taken.push([x - r, y - r, x + r, y + r]);
    }
    const ranked = places.map((p) => ({ p, on: litPlace(p) })).sort((a, b) => Number(b.on) - Number(a.on) || b.p.devices.length - a.p.devices.length);
    for (const { p } of ranked) {
      if (!(k > 2.2 || p.devices.length >= Math.max(2, maxDev * 0.4))) continue;
      const [x, y] = toXY(p.lon, p.lat), r = (2.2 + 4.5 * Math.sqrt(p.devices.length / maxDev)) * s;
      const w = (p.city || regionName(p.cc, lang)).length * 6.2 * s;
      for (const right of [true, false]) {
        const a = right ? x + r + 2 * s : x - r - 2 * s - w, b: [number, number, number, number] = [a, y - 6.5 * s, a + w, y + 6.5 * s];
        if (b[0] < view.x + 2 * s || b[2] > view.x + W / k - 2 * s) continue;
        if (taken.some((o) => b[0] < o[2] && b[2] > o[0] && b[1] < o[3] && b[3] > o[1])) continue;
        taken.push(b);
        names.set(placeKey(p), { x: right ? x + r + 2 * s : x - r - 2 * s, right });
        break;
      }
    }
  }

  const placeEvents = (p: MapPlace, key: string) => ({
    onPointerEnter: (e: React.PointerEvent) => { const b = box.current!.getBoundingClientRect(); setTip({ x: e.clientX - b.left, y: e.clientY - b.top, p }); },
    onPointerLeave: () => setTip(null),
    onClick: (e: React.MouseEvent) => { e.stopPropagation(); setHl?.(hl === key ? null : key); },
  });

  return (
    <div ref={box} className="relative overflow-hidden select-none earth" style={height === "auto" ? { aspectRatio: "2 / 1", touchAction: "none" } : { height, touchAction: "none" }}
      onPointerDown={(e) => { (e.target as Element).setPointerCapture?.(e.pointerId); drag.current = { px: e.clientX, py: e.clientY, v: view }; }}
      onPointerMove={(e) => {
        const d = drag.current, el = box.current;
        if (!d || !el) return;
        const r = el.getBoundingClientRect();
        setView(clamp({ k: d.v.k, x: d.v.x - ((e.clientX - d.px) / r.width) * (W / d.v.k), y: d.v.y - ((e.clientY - d.py) / r.height) * vh(d.v.k, aspect) }, aspect));
      }}
      onPointerUp={() => { drag.current = null; }}
      onDoubleClick={(e) => { const r = box.current!.getBoundingClientRect(); zoomAt(1.8, (e.clientX - r.left) / r.width, (e.clientY - r.top) / r.height); }}>
      <svg viewBox={`${view.x} ${view.y} ${W / k} ${vh(k, aspect)}`} preserveAspectRatio="xMidYMid meet" className="w-full h-full block" role="img" aria-label={t("liveMap")}>
        <defs>
          <radialGradient id="earthGlow" cx="50%" cy="45%" r="60%"><stop offset="0" stopColor="var(--map-sea-a)" /><stop offset="1" stopColor="var(--map-sea-b)" /></radialGradient>
          <filter id="earthSoft" x="-50%" y="-50%" width="200%" height="200%"><feGaussianBlur stdDeviation="2.2" /></filter>
        </defs>
        <rect x={0} y={0} width={W} height={H} fill="url(#earthGlow)" />
        <g opacity={0.5} stroke="var(--map-grid)" strokeWidth={0.5} vectorEffect="non-scaling-stroke" fill="none">
          {[-60, -30, 0, 30, 60].map((lat) => { const a = toXY(-180, lat), b = toXY(180, lat); return <line key={lat} x1={a[0]} y1={a[1]} x2={b[0]} y2={b[1]} vectorEffect="non-scaling-stroke" />; })}
        </g>
        <path d={LAND} fill="var(--map-land)" stroke="var(--map-coast)" strokeWidth={0.6} vectorEffect="non-scaling-stroke" />
        <path d={BORDERS} fill="none" stroke="var(--map-border)" strokeWidth={0.5} vectorEffect="non-scaling-stroke" />

        {/* arcs, then the packets riding them */}
        <g fill="none">
          {arcs.map((a) => {
            const pl = hl && !a.trunk ? places.find((p) => placeKey(p) === a.place) : undefined;
            const on = isHl(a.place, [], [a.server]) || (hl?.startsWith("u:") && pl?.devices.some((d) => d.uid === +hl.slice(2) && (d.via.includes(a.server) || d.relay === a.server)))
              || (hl?.startsWith("op:") && pl?.devices.some((d) => d.asn === +hl.slice(3) && (d.via.includes(a.server) || d.relay === a.server)));
            return (
              <g key={a.key} opacity={on ? 1 : 0.12} style={{ transition: "opacity .3s" }}>
                <path d={a.d} stroke={a.color} strokeWidth={a.w} strokeOpacity={a.idle ? 0.3 : 0.45} vectorEffect="non-scaling-stroke" className="earth-arc"
                  strokeDasharray={a.trunk ? "4 3" : undefined} />
                {!a.idle && <path d={a.d} stroke="var(--map-packet)" strokeWidth={a.w * 0.9} strokeOpacity={0.85} vectorEffect="non-scaling-stroke" strokeLinecap="round" className={a.trunk ? "earth-packet earth-trunk" : "earth-packet"} pathLength={100} />}
              </g>
            );
          })}
        </g>

        {/* places: their lights here; their names last, over every light and pin */}
        {places.map((p) => {
          const [x, y] = toXY(p.lon, p.lat), key = placeKey(p);
          const r = (2.2 + 4.5 * Math.sqrt(p.devices.length / maxDev)) * s;
          return (
            <g key={key} opacity={litPlace(p) ? 1 : 0.25} style={{ transition: "opacity .3s", cursor: "pointer" }} {...placeEvents(p, key)}>
              <circle cx={x} cy={y} r={r * 2.4} fill="var(--map-place)" opacity={0.18} filter="url(#earthSoft)" />
              <circle cx={x} cy={y} r={r} fill="var(--map-place)" stroke="var(--map-halo)" strokeWidth={0.8} vectorEffect="non-scaling-stroke" className="earth-place" />
            </g>
          );
        })}

        {/* servers: a diamond with a ring; relays dashed */}
        {servers.map((sv) => {
          const pin = pinOf.get(sv.id);
          if (!pin) return null;
          const c = serverColor(servers, sv.id, light), [x, y] = pin, z = 6 * s;
          const on = !hl || hl === "s:" + sv.id || !hl.startsWith("s:");
          return (
            <g key={sv.id} opacity={on ? 1 : 0.3} style={{ cursor: "pointer" }} onClick={(e) => { e.stopPropagation(); setHl?.(hl === "s:" + sv.id ? null : "s:" + sv.id); }}>
              <circle cx={x} cy={y} r={z * 2.2} fill="none" stroke={c} strokeOpacity={0.5} strokeWidth={1} vectorEffect="non-scaling-stroke" strokeDasharray={sv.role === "relay" ? "3 3" : undefined} className={sv.online ? "earth-ring" : undefined} />
              <path d={`M${x},${y - z} L${x + z},${y} L${x},${y + z} L${x - z},${y} Z`} fill={sv.online ? c : "var(--map-off)"} stroke="var(--map-halo)" strokeWidth={1} vectorEffect="non-scaling-stroke" />
              {!compact && <text x={x} y={y - z * 2.6} textAnchor="middle" fontSize={10.5 * s} fontWeight={600} fill={light ? "var(--map-ink)" : c} stroke="var(--map-halo)" strokeWidth={2.8 * s} paintOrder="stroke" style={{ direction: "ltr" }}>{sv.name}</text>}
            </g>
          );
        })}

        {places.map((p) => {
          const key = placeKey(p), lab = names.get(key);
          if (!lab) return null;
          const y = toXY(p.lon, p.lat)[1];
          return (
            <g key={"n:" + key} opacity={litPlace(p) ? 1 : 0.25} style={{ transition: "opacity .3s", cursor: "pointer" }} {...placeEvents(p, key)}>
              <text x={lab.x} y={y + 3.5 * s} textAnchor={lab.right ? "start" : "end"} fontSize={10.5 * s} fill="var(--map-ink)" stroke="var(--map-halo)" strokeWidth={2.6 * s} paintOrder="stroke" style={{ direction: "ltr" }}>{p.city || regionName(p.cc, lang)}</text>
            </g>
          );
        })}
      </svg>

      {tip && (
        <div className="absolute z-10 pointer-events-none rounded-xl border border-hair2 bg-panel/95 px-3 py-2 text-[13px] shadow-xl max-w-[260px]"
          style={{ left: Math.min(tip.x + 14, (box.current?.clientWidth ?? 300) - 260), top: Math.max(8, tip.y - 10) }}>
          <div className="font-semibold"><bdi>{tip.p.city || t("mapUnknownCity")}</bdi> <span className="text-ink3 font-normal">· {regionName(tip.p.cc, lang)}</span></div>
          <div className="text-ink2">{n(tip.p.devices.length)} {t("mapStatDevices")}{sep}{n(new Set(tip.p.devices.map((d) => d.uid)).size)} {t("mapStatUsers")}</div>
          <div className="mt-1 flex flex-wrap gap-1">{[...new Set(tip.p.devices.map((d) => d.user))].slice(0, 8).map((u) => <span key={u} className="mono text-[11.5px] px-1.5 rounded bg-fg/[.06]" dir="ltr">{u}</span>)}</div>
          {tip.p.devices.some((d) => d.org) && <div className="mt-1 text-[12px] text-ink3">{[...new Set(tip.p.devices.map((d) => operatorName(d.asn, d.org, lang)).filter(Boolean))].slice(0, 3).join(" · ")}</div>}
        </div>
      )}

      <div className="absolute bottom-3 [inset-inline-start:12px] flex flex-col gap-1.5">
        <button className="btn-ico" aria-label={t("mapZoomIn")} onClick={() => zoomAt(1.5)}><Plus className="size-4" /></button>
        <button className="btn-ico" aria-label={t("mapZoomOut")} onClick={() => zoomAt(1 / 1.5)}><Minus className="size-4" /></button>
        <button className="btn-ico" aria-label={t("mapReset")} onClick={() => setView(clamp(FULL, aspect))}><RotateCcw className="size-4" /></button>
      </div>
      {!data && <div className="absolute inset-0 grid place-items-center text-ink3 text-[13px]"><span className="earth-scan">{t("mapLoading")}</span></div>}
    </div>
  );
}

/** The whole page: the map with its categorised side lists. */
export function EarthView({ height = "auto" }: { height?: number | string }) {
  const { t, lang, n, sep } = useI18n();
  const light = usePrefs().resolvedTheme === "light";
  const [data, setData] = useState<UserMap | null>(null);
  const [err, setErr] = useState("");
  const [hl, setHl] = useState<string | null>(null);
  const [tab, setTab] = useState<"country" | "server" | "network">("country");
  const [q, setQ] = useState("");

  useEffect(() => {
    let alive = true;
    const load = () => api<UserMap>("network/users").then((r) => { if (alive) { setData(r); setErr(""); } }).catch((e) => alive && setErr(e.message));
    load();
    const id = setInterval(load, 15000);
    return () => { alive = false; clearInterval(id); };
  }, []);

  const stats = useMemo(() => {
    const cc = new Set<string>(), cities = new Set<string>();
    for (const p of data?.places ?? []) { cc.add(p.cc); if (p.city) cities.add(placeKey(p)); }
    return { countries: cc.size, cities: cities.size };
  }, [data]);

  const byCountry = useMemo(() => {
    const m = new Map<string, { cc: string; devices: number; places: MapPlace[] }>();
    for (const p of data?.places ?? []) {
      const e = m.get(p.cc) ?? { cc: p.cc, devices: 0, places: [] };
      e.devices += p.devices.length; e.places.push(p); m.set(p.cc, e);
    }
    return [...m.values()].sort((a, b) => b.devices - a.devices);
  }, [data]);
  const byServer = useMemo(() => (data?.servers ?? []).map((s) => {
    const users = new Set<number>(); let devices = 0;
    for (const p of data!.places) for (const d of p.devices) if (d.via.includes(s.id)) { devices++; users.add(d.uid); }
    return { s, devices, users: users.size };
  }), [data]);
  const byNet = useMemo(() => {
    const m = new Map<string, { name: string; asn?: number; devices: number; users: Set<number> }>();
    for (const p of data?.places ?? []) for (const d of p.devices) {
      const name = operatorName(d.asn, d.org, lang) || t("mapUnknownNet");
      const e = m.get(name) ?? { name, asn: d.asn, devices: 0, users: new Set<number>() };
      e.devices++; e.users.add(d.uid); m.set(name, e);
    }
    return [...m.values()].sort((a, b) => b.devices - a.devices);
  }, [data, lang, t]);
  // what worked for each operator this week (the subscriptions' order)
  const [ops, setOps] = useState<Operators | null>(null);
  useEffect(() => {
    let alive = true;
    const load = () => api<Operators>("network/operators").then((r) => alive && setOps(r)).catch(() => {});
    load();
    const id = setInterval(load, 60000);
    return () => { alive = false; clearInterval(id); };
  }, []);
  const opOf = useMemo(() => new Map((ops?.operators ?? []).map((o) => [o.asn, o])), [ops]);
  const idleOps = useMemo(() => (ops?.operators ?? []).filter((o) => !byNet.some((x) => x.asn === o.asn)), [ops, byNet]);
  const found = useMemo(() => {
    const s = q.trim().toLowerCase();
    if (!s || !data) return [];
    const m = new Map<number, string>();
    for (const p of data.places) for (const d of p.devices) if (d.user.toLowerCase().includes(s)) m.set(d.uid, d.user);
    return [...m.entries()].slice(0, 8);
  }, [q, data]);
  const max = (xs: number[]) => Math.max(1, ...xs);

  return (
    <div className="mach rounded-[16px] overflow-hidden grid lg:grid-cols-[minmax(0,1fr)_340px]">
      <div className="relative min-w-0 border-b border-hair lg:border-b-0 lg:border-e">
        <Earth data={data} hl={hl} setHl={setHl} height={height} />
        <div className="absolute top-3 [inset-inline-start:12px] flex flex-wrap gap-1.5 max-w-[80%]">
          <span className="stat-chip"><span className="led on live" />{n(data?.users ?? 0)} {t("mapStatUsers")}</span>
          <span className="stat-chip">{n(data?.devices ?? 0)} {t("mapStatDevices")}</span>
          <span className="stat-chip">{n(stats.countries)} {t("mapStatCountries")}</span>
          {data?.city && <span className="stat-chip">{n(stats.cities)} {t("mapStatCities")}</span>}
        </div>
      </div>
      <aside className="flex flex-col min-h-0 max-h-[640px] lg:max-h-none lg:h-0 lg:min-h-full">
        <div className="p-3 border-b border-hair">
          <label className="field-recess flex items-center gap-2 h-10 px-3"><Search className="size-4 text-ink3" /><input value={q} onChange={(e) => setQ(e.target.value)} placeholder={t("mapSearch")} className="bg-transparent outline-none flex-1 min-w-0 text-[14px]" /></label>
          {found.length > 0 && <div className="mt-2 flex flex-wrap gap-1.5">{found.map(([uid, name]) => (
            <button key={uid} onClick={() => setHl(hl === "u:" + uid ? null : "u:" + uid)} className={cx("chip-sm mono", hl === "u:" + uid && "on")} dir="ltr">{name}</button>
          ))}</div>}
          <div className="seg mt-3" role="tablist">
            {([["country", t("mapByCountry"), Globe2], ["server", t("mapByServer"), ServerIcon], ["network", t("mapByNetwork"), Signal]] as const).map(([id, label, Icon]) => (
              <button key={id} role="tab" aria-selected={tab === id} className={cx(tab === id && "on")} onClick={() => setTab(id)}><Icon className="size-3.5" />{label}</button>
            ))}
          </div>
        </div>
        <div className="overflow-y-auto overscroll-contain p-3 flex-1">
          {err && <div className="text-bad text-[13px]">{err}</div>}
          {data && data.devices === 0 && <p className="text-ink3 text-[13.5px] leading-7">{t("mapEmpty")}</p>}
          {tab === "country" && byCountry.map((c) => (
            <div key={c.cc} className="py-2 border-b border-hair last:border-0">
              <div className="flex items-center gap-2"><b className="font-semibold">{regionName(c.cc, lang)}</b><span className="ss ms-auto">{c.cc}</span><span className="text-[12.5px] text-ink2 num">{n(c.devices)}</span></div>
              <div className="segbar mt-1.5"><i style={{ width: (c.devices * 100) / max(byCountry.map((x) => x.devices)) + "%" }} /></div>
              <div className="mt-1.5 flex flex-col">
                {c.places.slice(0, 6).map((p) => (
                  <button key={placeKey(p)} onClick={() => setHl(hl === placeKey(p) ? null : placeKey(p))} className={cx("row-btn", hl === placeKey(p) && "on")}>
                    <span className="led am" /><bdi className="truncate">{p.city || t("mapUnknownCity")}</bdi>
                    <span className="ms-auto text-ink3 text-[12px] truncate max-w-[45%]" dir="ltr">{[...new Set(p.devices.map((d) => d.user))].join(", ")}</span>
                  </button>
                ))}
              </div>
            </div>
          ))}
          {tab === "server" && byServer.map(({ s, devices, users }) => (
            <button key={s.id} onClick={() => setHl(hl === "s:" + s.id ? null : "s:" + s.id)} className={cx("row-btn py-2.5", hl === "s:" + s.id && "on")}>
              <span className="size-3 rotate-45 rounded-[2px] shrink-0" style={{ background: s.online ? serverColor(data!.servers, s.id, light) : "var(--map-off)" }} />
              <span className="min-w-0 text-start"><b className="block font-semibold truncate" dir="ltr">{s.name}</b><span className="block text-[12px] text-ink3 truncate">{s.place ? (s.place.city ? s.place.city + " · " : "") + regionName(s.place.cc, lang) : t("mapUnknownCity")}{s.role === "relay" ? " · " + t("mapRelay") : ""}</span></span>
              <span className="ms-auto text-end text-[12.5px] text-ink2 num whitespace-nowrap">{n(users)} {t("mapStatUsers")}<span className="block text-ink3">{n(devices)} {t("mapStatDevices")}</span></span>
            </button>
          ))}
          {tab === "network" && byNet.map((x) => (
            <div key={x.name} className="py-2 border-b border-hair last:border-0">
              <div className="flex items-center gap-2"><span className="led on live" /><bdi className="font-semibold truncate">{x.name}</bdi><span className="ms-auto text-[12.5px] text-ink2 num whitespace-nowrap">{n(x.users.size)} {t("mapStatUsers")} · {n(x.devices)}</span></div>
              <div className="segbar mt-1.5"><i style={{ width: (x.devices * 100) / max(byNet.map((y) => y.devices)) + "%" }} /></div>
              {x.asn != null && opOf.get(x.asn) && <OpPaths o={opOf.get(x.asn)!} />}
            </div>
          ))}
          {tab === "network" && idleOps.length > 0 && (
            <div className="mt-3">
              <div className="text-[12px] text-ink3 mb-1">{t("mapOpWeek").replace("{n}", n(ops?.days ?? 7))}</div>
              {idleOps.map((o) => (
                <div key={o.asn} className="py-2 border-b border-hair last:border-0">
                  <div className="flex items-center gap-2"><span className="led" /><bdi className="font-semibold truncate">{operatorName(o.asn, o.org, lang) || "AS" + o.asn}</bdi><span className="ms-auto text-[12.5px] text-ink3 num whitespace-nowrap">{n(o.users)} {t("mapStatUsers")}</span></div>
                  <OpPaths o={o} />
                </div>
              ))}
            </div>
          )}
          {tab === "network" && ops && ops.operators.length > 0 && <p className="mt-3 text-[11.5px] text-ink3 leading-6">{ops.ordering ? t("mapOpOrderOn") : t("mapOpOrderOff")}</p>}
        </div>
        <div className="px-3 py-2.5 border-t border-hair text-[11.5px] text-ink3 leading-6">
          {data && (data.relayed > 0 || data.unplaced > 0) && <div>{data.relayed > 0 && t("mapRelayed").replace("{n}", n(data.relayed))}{data.relayed > 0 && data.unplaced > 0 && sep}{data.unplaced > 0 && t("mapUnplaced").replace("{n}", n(data.unplaced))}</div>}
          {data && !data.city && <div>{t("mapNoCity")}</div>}
          {/* the source's own (Latin) name in its own direction, the map's credit on a line of its own */}
          <div>{t("mapSource").split("{src}")[0]}<bdi>{data?.source || "DB-IP"}</bdi>{t("mapSource").split("{src}")[1]}</div>
          <div>{t("mapCoasts")}</div>
        </div>
      </aside>
    </div>
  );
}

/** A small map on the overview: click through to the full page. */
export function EarthCard() {
  const { t, n, sep } = useI18n();
  const [data, setData] = useState<UserMap | null>(null);
  useEffect(() => {
    let alive = true;
    const load = () => api<UserMap>("network/users").then((r) => alive && setData(r)).catch(() => {});
    load();
    const id = setInterval(load, 20000);
    return () => { alive = false; clearInterval(id); };
  }, []);
  return (
    <div className="mach rounded-[16px] overflow-hidden">
      <div className="flex items-center gap-2 px-4 pt-3 pb-2">
        <h3 className="text-[15px] font-semibold">{t("liveMap")}</h3>
        <span className="ss">LIVE</span><span className="led on live" />
        <span className="ms-auto text-[12.5px] text-ink2">{n(data?.users ?? 0)} {t("mapStatUsers")}{sep}{n(data?.places.length ?? 0)} {t("mapPlaces")}</span>
        <button className="link-btn" onClick={() => navigate("map")}>{t("mapOpen")}</button>
      </div>
      <Earth data={data} height={300} compact />
    </div>
  );
}

/** One operator's protocols and paths this week: the ones that carried traffic first. */
function OpPaths({ o }: { o: OperatorView }) {
  const { t, lang } = useI18n();
  const shown = o.paths.filter((p) => p.class !== "").slice(0, 5);
  if (shown.length === 0) return <div className="mt-1 text-[11.5px] text-ink3">{t("mapOpLittle")}</div>;
  return (
    <div className="mt-1.5 flex flex-wrap gap-1">
      {shown.map((p) => (
        <span key={p.inbound + ":" + p.via} title={`${speedPerDay(p.perDay, lang)} · ${t("mapOpPerUser")}`}
          className={cx("text-[11px] px-1.5 py-px rounded-md", p.class === "good" ? "bg-online/[.14] text-online" : "bg-bad/[.12] text-bad")} dir="ltr">
          {p.class === "good" ? "▲ " : "▼ "}{p.name}
        </span>
      ))}
    </div>
  );
}

/** Bytes per day, short. */
function speedPerDay(b: number, lang: string) {
  const u = ["B", "KB", "MB", "GB"]; let i = 0, v = b;
  while (v >= 1024 && i < u.length - 1) { v /= 1024; i++; }
  return new Intl.NumberFormat(lang === "fa" ? "fa-IR" : "en", { maximumFractionDigits: v < 10 ? 1 : 0 }).format(v) + " " + u[i] + (lang === "fa" ? " در روز" : "/day");
}
