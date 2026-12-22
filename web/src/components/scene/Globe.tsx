// The globe: the same network as the live map, on a sphere. Land is drawn
// as LED dots from the 2.5° land grid (Natural Earth 1:110m), every server a
// diamond in its own colour (relays dashed), every place users connect from
// an amber light, each route a great circle lifted off the surface with a
// packet riding it. It turns slowly, turns to whatever is selected, follows
// a drag, and rests when it is off screen, hidden, or motion is reduced.
// One canvas, no 3D library.
import { useEffect, useMemo, useRef, useState } from "react";
import type { MapPlace, MapServer } from "../../lib/api";
import { useI18n } from "../../lib/i18n";
import { usePrefs } from "../../lib/prefs";
import { landCells } from "../../lib/worldmap";
import { regionName } from "../../lib/format";
import { masked, onPresenting, presenting } from "../../lib/present";
import { placeKey, serverColor } from "../Earth";
import { useScene } from "./state";

type V3 = [number, number, number];
const D = Math.PI / 180;
const vec = (lon: number, lat: number): V3 => [Math.cos(lat * D) * Math.cos(lon * D), Math.cos(lat * D) * Math.sin(lon * D), Math.sin(lat * D)];
const lonOf = (v: V3) => Math.atan2(v[1], v[0]) / D;
const latOf = (v: V3) => Math.asin(Math.max(-1, Math.min(1, v[2] / Math.hypot(v[0], v[1], v[2])))) / D;

/** Points along the great circle from a to b, lifted off the sphere in the middle. */
function arcPoints(a: V3, b: V3, steps = 32): V3[] {
  const dot = Math.max(-1, Math.min(1, a[0] * b[0] + a[1] * b[1] + a[2] * b[2])), w = Math.acos(dot);
  if (w < 1e-4) return [a, b];
  const s = Math.sin(w), lift = 0.06 + 0.22 * (w / Math.PI), out: V3[] = [];
  for (let i = 0; i <= steps; i++) {
    const t = i / steps, k1 = Math.sin((1 - t) * w) / s, k2 = Math.sin(t * w) / s, h = 1 + lift * Math.sin(Math.PI * t);
    out.push([(k1 * a[0] + k2 * b[0]) * h, (k1 * a[1] + k2 * b[1]) * h, (k1 * a[2] + k2 * b[2]) * h]);
  }
  return out;
}

interface Route { pts: V3[]; color: string; place: string; server: number; uids: number[]; asns: number[]; trunk?: boolean }

/** What the globe is painted with: night glass, or porcelain in the light theme (the live map's --map-* inks). */
const INKS = {
  dark: {
    sea: ["#151a23", "#08090c"], rim: "rgba(140,165,215,.22)",
    land: ["rgba(170,182,204,.16)", "rgba(170,182,204,.26)", "rgba(178,190,212,.38)", "rgba(190,200,220,.52)"],
    packet: "#ffffff", place: "#ffb23f", glow: "rgba(255,178,63,.22)", placeInk: "#ffd28a",
    off: "#3a3d44", hollow: "#08090b", ring: "rgba(255,255,255,.55)",
    ink: "#ffffff", dim: "#8a867d", tag: "rgba(7,8,10,.8)", tagLine: "",
  },
  light: {
    sea: ["#ffffff", "#dce0e7"], rim: "rgba(58,68,88,.22)",
    land: ["rgba(52,62,82,.14)", "rgba(52,62,82,.22)", "rgba(46,56,76,.32)", "rgba(38,48,68,.44)"],
    packet: "#16171a", place: "#d98200", glow: "rgba(217,130,0,.2)", placeInk: "#8a5a0f",
    off: "#9ea3ab", hollow: "#ffffff", ring: "rgba(22,23,26,.3)",
    ink: "#23262b", dim: "#6b6f76", tag: "rgba(255,255,255,.92)", tagLine: "rgba(22,23,26,.14)",
  },
};

export default function Globe({ height }: { height: number | string }) {
  const { map, sel, select } = useScene();
  const { t, lang } = useI18n();
  const { prefs, resolvedTheme } = usePrefs();
  const light = resolvedTheme === "light";
  const box = useRef<HTMLDivElement>(null);
  const cv = useRef<HTMLCanvasElement>(null);
  const [failed, setFailed] = useState(false);
  const reduced = prefs.motion === "reduced" || (typeof window !== "undefined" && !!window.matchMedia?.("(prefers-reduced-motion: reduce)").matches);
  // the view: the centre's longitude and latitude; it starts over the Middle East and Europe
  const view = useRef({ lon: 38, lat: 30, to: null as null | { lon: number; lat: number }, drag: null as null | { x: number; y: number; lon: number; lat: number; moved: boolean } });
  const land = useMemo(() => landCells().map(([c, r]) => vec((c + 0.5) * 2.5 - 180, 77.5 - r * 2.5)), []);

  const servers: MapServer[] = map?.servers ?? [];
  const places: MapPlace[] = map?.places ?? [];
  const scene = useMemo(() => {
    const pin = new Map<number, V3>();
    for (const s of servers) if (s.place) pin.set(s.id, vec(s.place.lon, s.place.lat));
    const routes: Route[] = [];
    for (const p of places) {
      const at = vec(p.lon, p.lat), per = new Map<number, { uids: number[]; asns: number[] }>();
      for (const d of p.devices) {
        for (const sid of d.relay ? [d.relay] : d.via) {
          const e = per.get(sid) ?? { uids: [], asns: [] };
          e.uids.push(d.uid);
          if (d.asn) e.asns.push(d.asn);
          per.set(sid, e);
        }
      }
      for (const [sid, e] of per) {
        const b = pin.get(sid);
        if (b) routes.push({ pts: arcPoints(at, b), color: serverColor(servers, sid, light), place: placeKey(p), server: sid, uids: e.uids, asns: e.asns });
      }
    }
    for (const s of servers) {
      if (s.role !== "relay") continue;
      const a = pin.get(s.id), b = pin.get(s.target ?? 0);
      if (a && b) routes.push({ pts: arcPoints(a, b, 24), color: serverColor(servers, s.target ?? 0, light), place: "", server: s.target ?? 0, uids: [], asns: [], trunk: true });
    }
    return { pin, routes, maxDev: Math.max(1, ...places.map((p) => p.devices.length)) };
  }, [servers, places, light]);

  // a selection turns the globe to it
  useEffect(() => {
    if (!sel) { view.current.to = null; return; }
    let target: V3 | undefined;
    const pts: V3[] = [];
    if (sel.startsWith("s:")) target = scene.pin.get(+sel.slice(2));
    else {
      for (const p of places) {
        const hit = sel.startsWith("u:") ? p.devices.some((d) => d.uid === +sel.slice(2)) : sel.startsWith("op:") ? p.devices.some((d) => d.asn === +sel.slice(3)) : placeKey(p) === sel;
        if (hit) pts.push(vec(p.lon, p.lat));
      }
      if (pts.length) target = pts.reduce<V3>((s, v) => [s[0] + v[0], s[1] + v[1], s[2] + v[2]], [0, 0, 0]);
    }
    if (!target) return;
    const to = { lon: lonOf(target), lat: Math.max(-60, Math.min(60, latOf(target))) };
    if (reduced) { view.current.lon = to.lon; view.current.lat = to.lat; view.current.to = null; } else view.current.to = to;
  }, [sel, scene, places, reduced]);

  useEffect(() => {
    const c = cv.current, el = box.current;
    if (!c || !el) return;
    const ctx = c.getContext("2d");
    if (!ctx) { setFailed(true); return; }
    const P = light ? INKS.light : INKS.dark;
    let w = 0, h = 0, dpr = Math.min(2, window.devicePixelRatio || 1), raf = 0, visible = true, last = performance.now();
    const hits: { x: number; y: number; sel: string }[] = [];
    const fit = () => { w = el.clientWidth; h = el.clientHeight; c.width = w * dpr; c.height = h * dpr; c.style.width = w + "px"; c.style.height = h + "px"; };
    fit();

    const draw = (now: number) => {
      const v = view.current, dt = Math.min(0.1, (now - last) / 1000);
      last = now;
      if (v.to && !v.drag) {
        const dl = ((v.to.lon - v.lon + 540) % 360) - 180, dp = v.to.lat - v.lat;
        v.lon += dl * Math.min(1, dt * 3.2);
        v.lat += dp * Math.min(1, dt * 3.2);
        if (Math.abs(dl) < 0.05 && Math.abs(dp) < 0.05) v.to = null;
      } else if (!v.drag && !reduced && !sel) v.lon += dt * 3; // a slow turn while nothing is chosen
      const R = Math.min(w, h) * 0.43, cx = w / 2, cy = h / 2;
      const cl = Math.cos(v.lon * D), sl = Math.sin(v.lon * D), cp = Math.cos(v.lat * D), sp = Math.sin(v.lat * D);
      const proj = (p: V3) => {
        const x1 = p[0] * cl + p[1] * sl, y1 = -p[0] * sl + p[1] * cl, z1 = p[2];
        const X = y1, Y = cp * z1 - sp * x1, Z = sp * z1 + cp * x1;
        return { x: cx + R * X, y: cy - R * Y, z: Z, out: X * X + Y * Y > 1 };
      };
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      ctx.clearRect(0, 0, w, h);
      // the sphere: glass (porcelain by day) lit from the upper start, a thin rim of air
      const g = ctx.createRadialGradient(cx - R * 0.35, cy - R * 0.4, R * 0.1, cx, cy, R);
      g.addColorStop(0, P.sea[0]);
      g.addColorStop(1, P.sea[1]);
      ctx.fillStyle = g;
      ctx.beginPath(); ctx.arc(cx, cy, R, 0, Math.PI * 2); ctx.fill();
      ctx.strokeStyle = P.rim; ctx.lineWidth = 1.2;
      ctx.beginPath(); ctx.arc(cx, cy, R + 0.5, 0, Math.PI * 2); ctx.stroke();
      // land, in four shades by how squarely it faces us
      const shades = [new Path2D(), new Path2D(), new Path2D(), new Path2D()];
      for (const p of land) {
        const q = proj(p);
        if (q.z <= 0.02) continue;
        const b = Math.min(3, Math.floor(q.z * 4)), r = 0.7 + q.z * 1.15;
        shades[b].rect(q.x - r, q.y - r, r * 2, r * 2);
      }
      P.land.forEach((col, i) => { ctx.fillStyle = col; ctx.fill(shades[i]); });

      const lit = (r: Route) => !sel || (sel.startsWith("s:") ? r.server === +sel.slice(2) : sel.startsWith("u:") ? r.uids.includes(+sel.slice(2)) : sel.startsWith("op:") ? r.asns.includes(+sel.slice(3)) : r.place === sel);
      // routes and their packets
      scene.routes.forEach((r, i) => {
        const on = lit(r);
        ctx.strokeStyle = r.color;
        ctx.globalAlpha = on ? (sel ? 0.95 : 0.55) : 0.08;
        ctx.lineWidth = on && sel ? 2 : 1.3;
        if (r.trunk) ctx.setLineDash([4, 3]);
        ctx.beginPath();
        let pen = false;
        for (const p of r.pts) {
          const q = proj(p);
          if (q.z > 0 || q.out) { if (pen) ctx.lineTo(q.x, q.y); else ctx.moveTo(q.x, q.y); pen = true; } else pen = false;
        }
        ctx.stroke();
        ctx.setLineDash([]);
        ctx.globalAlpha = 1;
        if (!reduced && on && !r.trunk) {
          const tt = ((now / 2400) + i * 0.29) % 1, p = r.pts[Math.floor(tt * (r.pts.length - 1))], q = proj(p);
          if (q.z > 0 || q.out) { ctx.fillStyle = P.packet; ctx.beginPath(); ctx.arc(q.x, q.y, 2, 0, Math.PI * 2); ctx.fill(); }
        }
      });
      hits.length = 0;
      // places
      for (const p of places) {
        const q = proj(vec(p.lon, p.lat));
        if (q.z <= 0) continue;
        const key = placeKey(p);
        const on = !sel || sel === key || (sel.startsWith("u:") && p.devices.some((d) => d.uid === +sel.slice(2))) || (sel.startsWith("op:") && p.devices.some((d) => d.asn === +sel.slice(3)));
        const r = 2.2 + 3.4 * Math.sqrt(p.devices.length / scene.maxDev);
        ctx.globalAlpha = on ? 1 : 0.25;
        ctx.fillStyle = P.glow; ctx.beginPath(); ctx.arc(q.x, q.y, r * 2.2, 0, Math.PI * 2); ctx.fill();
        ctx.fillStyle = P.place; ctx.beginPath(); ctx.arc(q.x, q.y, r, 0, Math.PI * 2); ctx.fill();
        ctx.globalAlpha = 1;
        hits.push({ x: q.x, y: q.y, sel: key });
        if (sel && on && sel !== "" && !sel.startsWith("s:")) label(ctx, p.city || regionName(p.cc, lang), q.x, q.y, P.placeInk);
      }
      // servers
      for (const s of servers) {
        const pv = scene.pin.get(s.id);
        if (!pv) continue;
        const q = proj(pv);
        if (q.z <= 0) continue;
        const col = s.online ? serverColor(servers, s.id, light) : P.off, z = 5.5, on = !sel || !sel.startsWith("s:") || sel === "s:" + s.id;
        ctx.globalAlpha = on ? 1 : 0.3;
        ctx.save(); ctx.translate(q.x, q.y); ctx.rotate(Math.PI / 4);
        if (s.role === "relay") { ctx.fillStyle = P.hollow; ctx.fillRect(-z, -z, z * 2, z * 2); ctx.setLineDash([2, 2]); ctx.strokeStyle = col; ctx.lineWidth = 1.5; ctx.strokeRect(-z, -z, z * 2, z * 2); ctx.setLineDash([]); }
        else { ctx.fillStyle = col; ctx.fillRect(-z, -z, z * 2, z * 2); ctx.strokeStyle = P.ring; ctx.lineWidth = 1; ctx.strokeRect(-z - 1.5, -z - 1.5, z * 2 + 3, z * 2 + 3); }
        ctx.restore();
        ctx.globalAlpha = 1;
        hits.push({ x: q.x, y: q.y, sel: "s:" + s.id });
        // a chosen name in full ink, an unlit pin's name still readable; by day the names are ink
        // (the deeper server colours are too light for small type on white) and the diamond carries the colour
        label(ctx, s.name, q.x, q.y, sel === "s:" + s.id ? P.ink : !s.online ? P.dim : light ? P.ink : col);
      }
    };
    const label = (g: CanvasRenderingContext2D, text: string, x: number, y: number, color: string) => {
      const fa = /[؀-ۿ]/.test(text), tx = presenting() ? masked(text) : text; // names as they are (hosts stay lower case)
      g.font = fa ? '500 13px "DVX Text", system-ui, sans-serif' : '500 11px "DVX Mono", ui-monospace, monospace';
      g.textBaseline = "middle";
      const tw = g.measureText(tx).width + 12, th = fa ? 22 : 19, bx = Math.max(4, Math.min(w - tw - 4, x + 12)), by = Math.max(4, Math.min(h - th - 4, y - th / 2));
      g.fillStyle = P.tag; g.beginPath(); if (g.roundRect) g.roundRect(bx, by, tw, th, 6); else g.rect(bx, by, tw, th); g.fill();
      if (P.tagLine) { g.strokeStyle = P.tagLine; g.lineWidth = 1; g.stroke(); }
      g.fillStyle = color; g.textAlign = "left"; g.direction = fa ? "rtl" : "ltr"; g.fillText(tx, bx + 6, by + th / 2 + 0.5); g.direction = "ltr";
    };

    const loop = (now: number) => {
      raf = 0;
      if (!visible || document.hidden) return;
      draw(now);
      // with motion reduced nothing moves by itself: draw only while a drag or a turn is under way
      if (reduced && !view.current.drag && !view.current.to) return;
      raf = requestAnimationFrame(loop);
    };
    const wake = () => { if (!raf && visible && !document.hidden) { last = performance.now(); raf = requestAnimationFrame(loop); } };
    const io = new IntersectionObserver((es) => { visible = es[0]?.isIntersecting ?? true; if (visible) wake(); }, { threshold: 0 });
    io.observe(el);
    const ro = new ResizeObserver(() => { fit(); draw(performance.now()); });
    ro.observe(el);
    const vis = () => wake();
    document.addEventListener("visibilitychange", vis);
    const calm = onPresenting(() => draw(performance.now()));
    draw(performance.now());
    if (!reduced || view.current.to) wake();

    // drag turns it; a click picks what is under the pointer
    const down = (e: PointerEvent) => { c.setPointerCapture(e.pointerId); view.current.drag = { x: e.clientX, y: e.clientY, lon: view.current.lon, lat: view.current.lat, moved: false }; view.current.to = null; };
    const move = (e: PointerEvent) => {
      const d = view.current.drag;
      if (!d) { const r = c.getBoundingClientRect(); c.style.cursor = hits.some((x) => Math.hypot(x.x - (e.clientX - r.left), x.y - (e.clientY - r.top)) < 14) ? "pointer" : "grab"; return; }
      const R = Math.min(w, h) * 0.43, dx = e.clientX - d.x, dy = e.clientY - d.y;
      if (Math.abs(dx) + Math.abs(dy) > 3) d.moved = true;
      view.current.lon = d.lon - (dx / R) * 57;
      view.current.lat = Math.max(-70, Math.min(70, d.lat + (dy / R) * 57));
      if (reduced) draw(performance.now());
    };
    const up = (e: PointerEvent) => {
      const d = view.current.drag;
      view.current.drag = null;
      if (d && !d.moved) {
        const r = c.getBoundingClientRect(), x = e.clientX - r.left, y = e.clientY - r.top;
        let best: string | null = null, bd = 14;
        for (const hh of hits) { const dd = Math.hypot(hh.x - x, hh.y - y); if (dd < bd) { bd = dd; best = hh.sel; } }
        select(best && best === sel ? null : best);
      }
      wake();
    };
    c.addEventListener("pointerdown", down);
    c.addEventListener("pointermove", move);
    c.addEventListener("pointerup", up);
    return () => {
      cancelAnimationFrame(raf); io.disconnect(); ro.disconnect(); calm(); document.removeEventListener("visibilitychange", vis);
      c.removeEventListener("pointerdown", down); c.removeEventListener("pointermove", move); c.removeEventListener("pointerup", up);
    };
  }, [scene, land, servers, places, sel, select, reduced, lang, light]);

  if (failed) return <div className="grid place-items-center text-ink3 text-[13px]" style={{ height }}>{t("glNoWebgl")}</div>;
  return (
    <div ref={box} className="relative w-full select-none" style={{ height, touchAction: "none" }}>
      <canvas ref={cv} className="absolute inset-0 block" role="img" aria-label={t("scGlobe")} />
      <span className="absolute bottom-3 [inset-inline-end:12px] text-[12px] text-ink3 pointer-events-none">{t("glTurn")}</span>
    </div>
  );
}
