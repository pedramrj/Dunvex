// The opening scene: nine protocol lines, a filter that closes their gates as the network gets worse, and Dunvex
// behind it. The states are the panel's own (Servers › network state), and which lines survive each one follows
// docs/CORE.md: plain WireGuard and QUIC go first, a whitelist leaves the CDN, DNS and ping, and then only ping.
import { readFileSync } from "node:fs";
import { outline } from "../lib/text.mjs";
import { C, n, pct, ink, track, plate, svg, esc } from "../lib/svg.mjs";
import { globe } from "../lib/globe.mjs";

const LOGO = readFileSync(new URL("../art/logo.webp", import.meta.url)).toString("base64");
const LOGO_RATIO = 656 / 880;

const LOOP = 26; // seconds
const STATES = [
  { id: "normal", at: 0 },
  { id: "filtered", at: 6.4 / LOOP },
  { id: "whitelist", at: 12 / LOOP },
  { id: "ping", at: 17.4 / LOOP },
  { id: "normal", at: 24 / LOOP },
];
const ORDER = ["normal", "filtered", "whitelist", "ping"];
const LED = { normal: C.ok, filtered: C.warn, whitelist: C.warn, ping: C.bad };
const LINES = [
  { name: "VLESS Reality", color: C.reality, open: ["normal", "filtered"], speed: 3.1 },
  { name: "XHTTP · CDN", color: C.cdn, open: ["normal", "filtered", "whitelist"], speed: 3.5 },
  { name: "TrustTunnel", color: C.classic, open: ["normal", "filtered"], speed: 2.9 },
  { name: "SSH", color: C.classic, open: ["normal", "filtered"], speed: 3.8 },
  { name: "AmneziaWG", color: C.udp, open: ["normal", "filtered"], speed: 2.7 },
  { name: "Hysteria2", color: C.udp, open: ["normal"], speed: 2.4 },
  { name: "WireGuard", color: C.udp, open: ["normal"], speed: 3.3 },
  { key: "dns", color: C.tunnel, open: ["normal", "filtered", "whitelist"], speed: 4.1 },
  { key: "ping", color: C.tunnel, open: ["normal", "filtered", "whitelist", "ping"], speed: 3.6 },
];

// gates close one after another, the gaps getting shorter; they open together
const delay = (i, closing) => (closing ? (0.09 * i * (1 - i * 0.045)) / LOOP : 0);

const WIDE = {
  w: 1280, h: 640, r: 28, edge: 48, text: 66, size: 19.5, rail: 214, wall: 348, y0: 168, pitch: 35, slot: 7.5, slab: 11,
  state: 74, stateSize: 27, countSize: 18.5, bar: 98, logo: 468, logoX: 486, logoY: 96, rails: 2.1,
  globe: { r: 328, x: 1268, dy: 60, tilt: 22, dot: 2.4 }, tag: { size: 50, y: 578, weight: 350 },
};
const PHONE = {
  w: 720, h: 1200, r: 36, edge: 48, text: 76, size: 28, rail: 270, wall: 420, y0: 222, pitch: 48, slot: 10.5, slab: 15,
  state: 92, stateSize: 40, countSize: 27, bar: 126, logo: 500, logoX: 100, logoY: 664, rails: 2.8,
  globe: { r: 600, x: 360, y: 1672, tilt: -14, dot: 3.1 }, tag: { size: 46, y: 0, weight: 400 },
};

export function hero(t, { phone = false } = {}) {
  const s = t.hero, rtl = t.dir === "rtl", g = phone ? PHONE : WIDE;
  const X = (x) => (rtl ? g.w - x : x); // a right-to-left page is mirrored: its lines start at the right
  const start = rtl ? "end" : "start", sx = rtl ? -1 : 1;
  const logoH = g.logo * LOGO_RATIO, port = g.logoY + logoH * 0.385, wallX = X(g.wall);
  const p = plate(g.w, g.h, g.r);
  let defs = p.defs, style = "", rails = "", packets = "", wall = "", words = "";

  // ---------------------------------------------------------------- the lines
  defs +=
    `<clipPath id="before"><rect x="${rtl ? wallX : 0}" width="${rtl ? g.w - wallX : wallX}" height="${g.h}"/></clipPath>` +
    `<clipPath id="after"><rect x="${rtl ? 0 : wallX}" width="${rtl ? wallX : g.w - wallX}" height="${g.h}"/></clipPath>`;
  const gateY = LINES.map((_, i) => g.y0 + i * g.pitch);
  LINES.forEach((l, i) => {
    const y = gateY[i];
    let d;
    if (phone) {
      // out to the far margin, down beside the logo, and into it from the side
      const x = 676 - i * 10, r = 36 - i * 2.4, yp = port + (4 - i) * -10;
      d = `M${X(g.rail)} ${y}H${n(X(x - r))}q${n(sx * r)} 0 ${n(sx * r)} ${n(r)}V${n(yp - r)}q0 ${n(r)} ${n(-sx * r)} ${n(r)}H${rtl ? 246 : 430}`;
    } else {
      const yp = port + (i - 4) * 8, x0 = g.wall + 14, x1 = g.logoX - 6, m = (x1 - x0) * 0.54;
      d = `M${X(g.rail)} ${y}H${X(x0)}C${n(X(x0 + m))} ${y} ${n(X(x1 - m))} ${n(yp)} ${X(x1)} ${n(yp)}H${X(g.logoX + 120)}`;
    }
    const on = STATES.map((x) => l.open.includes(x.id)), closes = on.some((v) => !v);
    const steps = (yes, no) => STATES.map((st, k) => ({ at: st.at + (k ? delay(i, on[k - 1] && !on[k]) : 0), value: on[k] ? yes : no }));
    const fade = 0.16 / LOOP;
    if (closes)
      style += track(`l${i}`, "opacity", steps(1, 0), fade) + track(`w${i}`, "opacity", steps(1, 0.36), fade) + track(`c${i}`, "transform", steps("scaleY(0)", "scaleY(1)"), 0.12 / LOOP);
    const lit = closes ? ` style="animation:l${i} ${LOOP}s infinite"` : "";
    rails +=
      `<path clip-path="url(#before)" stroke="${l.color}" stroke-opacity=".32" d="${d}"/><path clip-path="url(#after)" stroke="${C.border2}" d="${d}"/>` +
      `<path clip-path="url(#after)"${lit} stroke="${l.color}" stroke-opacity=".86" d="${d}"/>`;
    // a packet is a white head on a coloured tail; both run the whole line, and a closed gate hides the rest
    const run = `${l.speed}s linear -${n(((i * 0.618) % 1) * l.speed, 2)}s infinite`;
    const pair =
      `<path pathLength="1000" stroke="${l.color}" stroke-width="${phone ? 5.4 : 4}" stroke-dasharray="90 2000" style="animation:tail ${run}" d="${d}"/>` +
      `<path pathLength="1000" stroke="#fff" stroke-width="${phone ? 4.2 : 3}" stroke-dasharray="16 2000" style="animation:head ${run}" d="${d}"/>`;
    packets += closes ? `<g clip-path="url(#before)">${pair}</g><g clip-path="url(#after)"${lit}>${pair}</g>` : pair;
    if (closes)
      wall +=
        `<g class="bar" style="transform-origin:${wallX}px ${y}px;animation:c${i} ${LOOP}s infinite"><circle cx="${wallX}" cy="${y}" r="${g.slab * 2.3}" fill="url(#hot)"/>` +
        `<rect x="${wallX - g.slab / 2}" y="${y - g.slot}" width="${g.slab}" height="${2 * g.slot}" fill="${C.bad}"/></g>`;
    const name = outline(l.name ?? s.lines[l.key], { size: g.size, weight: 500, x: X(g.text), y: y + g.size * 0.35, anchor: start, rtl });
    if (name.width > g.rail - g.text - 8) throw new Error(`${t.name}: "${l.name ?? s.lines[l.key]}" runs into its line`);
    words += `<g${closes ? ` style="animation:w${i} ${LOOP}s infinite"` : ""}><circle cx="${X(g.edge + (phone ? 7 : 5))}" cy="${y}" r="${phone ? 7 : 5}" fill="${l.color}"/>${ink(name, C.text)}</g>`;
  });

  // the filter: one machined slab with a slot for every line
  const top = g.y0 - g.pitch * 0.5 - 12, foot = gateY[8] + g.pitch * 0.5 + 12, half = g.slab / 2;
  const cuts = [top, ...gateY.flatMap((y) => [y - g.slot, y + g.slot]), foot];
  let slab = "";
  for (let i = 0; i < cuts.length; i += 2) slab += `M${wallX - half} ${n(cuts[i])}h${g.slab}V${n(cuts[i + 1])}h${-g.slab}z`;
  defs += `<linearGradient id="sl" x1="${wallX - half}" x2="${wallX + half}" gradientUnits="userSpaceOnUse"><stop stop-color="#9aa1ad"/><stop offset=".16" stop-color="#565d69"/><stop offset=".6" stop-color="#3a404a"/><stop offset="1" stop-color="#23272e"/></linearGradient>` +
    `<radialGradient id="hot"><stop offset=".2" stop-color="${C.bad}" stop-opacity=".5"/><stop offset="1" stop-color="${C.bad}" stop-opacity="0"/></radialGradient>`;
  wall = `<path fill="url(#sl)" d="${slab}"/>${wall}`;

  // ---------------------------------------------------------------- the state, in the panel's words, and its clock
  // one size for all four states of a language, small enough for its longest
  const gapW = phone ? 20 : 14, room = g.w - 44 - g.text;
  const widest = Math.max(...ORDER.map((id) => outline(s.states[id], { size: g.stateSize, weight: 600, rtl }).width + gapW + outline(s.open[id], { size: g.countSize, rtl }).width));
  const fit = Math.min(1, room / widest);
  for (const id of ORDER) {
    style += track(`s-${id}`, "opacity", STATES.map((x) => ({ at: x.at, value: x.id === id ? 1 : 0 })), 0.22 / LOOP);
    const word = outline(s.states[id], { size: g.stateSize * fit, weight: 600, x: X(g.text), y: g.state, anchor: start, rtl });
    const count = outline(s.open[id], { size: g.countSize * fit, weight: 400, x: rtl ? word.left - gapW : word.right + gapW, y: g.state, anchor: start, rtl });
    words +=
      `<g${id === "normal" ? "" : ' opacity="0"'} style="animation:s-${id} ${LOOP}s infinite"><circle cx="${X(g.edge + (phone ? 8 : 6))}" cy="${n(g.state - g.stateSize * 0.33)}" r="${phone ? 8 : 6}" fill="${LED[id]}"/>${ink(word, C.text)}${ink(count, C.text2)}</g>`;
  }
  const span = g.wall + half - g.edge, gap = phone ? 10 : 7, seg = (span - 3 * gap) / 4, barH = phone ? 5 : 3.5;
  ORDER.forEach((id, i) => {
    const x = g.edge + i * (seg + gap), from = i ? STATES[i].at : 24 / LOOP, to = STATES[i + 1].at;
    const total = i ? to - from : to + 1 - from;
    const keys = i
      ? `0%,${pct(from)}{transform:scaleX(0)}${pct(to)},${pct(24 / LOOP)}{transform:scaleX(1)}${pct(24 / LOOP + 0.0001)},to{transform:scaleX(0)}`
      : `0%{transform:scaleX(${n((1 - from) / total, 3)})}${pct(to)},${pct(from)}{transform:scaleX(1)}${pct(from + 0.0001)}{transform:scaleX(0)}to{transform:scaleX(${n((1 - from) / total, 3)})}`;
    style += `@keyframes b${i}{${keys}}`;
    const rx = rtl ? g.w - x - seg : x;
    words +=
      `<rect x="${n(rx)}" y="${g.bar}" width="${n(seg)}" height="${barH}" rx="${barH / 2}" fill="${C.border2}"/>` +
      `<rect x="${n(rx)}" y="${g.bar}" width="${n(seg)}" height="${barH}" rx="${barH / 2}" fill="${LED[id]}"${i ? ' transform="scale(0 1)"' : ""} style="transform-origin:${n(rtl ? rx + seg : rx)}px 0;animation:b${i} ${LOOP}s linear infinite"/>`;
  });

  // ---------------------------------------------------------------- out to the world
  const R = g.globe.r, cx = X(g.globe.x), cy = g.globe.y ?? port + g.globe.dy;
  const side = (v) => n(rtl ? 1 - v : v, 2); // the light comes from where the lines come from
  const ball = globe({ r: R, turn: 110, tilt: g.globe.tilt, start: phone ? 46 : rtl ? 38 : 74, dot: g.globe.dot });
  style += ball.style;
  defs +=
    ball.defs +
    `<radialGradient id="sea" cx="${side(0.36)}" cy=".3" r=".8"><stop stop-color="#141b29"/><stop offset=".55" stop-color="#0b0e15"/><stop offset="1" stop-color="#07080a"/></radialGradient>` +
    `<radialGradient id="night" cx="${side(0.4)}" cy=".36" r=".66"><stop offset=".4" stop-color="#08090b" stop-opacity="0"/><stop offset=".93" stop-color="#08090b" stop-opacity=".88"/><stop offset="1" stop-color="#08090b" stop-opacity=".94"/></radialGradient>` +
    `<radialGradient id="air"><stop offset=".86" stop-color="${C.action}" stop-opacity="0"/><stop offset=".908" stop-color="#5b92ff" stop-opacity=".34"/><stop offset="1" stop-color="${C.action}" stop-opacity="0"/></radialGradient>` +
    `<linearGradient id="rim" x1="${phone ? 0.5 : side(0)}" x2="${phone ? 0.5 : side(0.9)}" y2="1"><stop stop-color="${C.platinum}" stop-opacity=".85"/><stop offset=".45" stop-color="${C.platinum}" stop-opacity=".12"/><stop offset="1" stop-color="${C.platinum}" stop-opacity="0"/></linearGradient>`;
  const back =
    `<g transform="translate(${cx} ${n(cy)})"><circle r="${n(R * 1.1)}" fill="url(#air)"/><circle r="${R}" fill="url(#sea)"/>${ball.body}<circle r="${R}" fill="url(#night)"/><circle r="${R}" stroke="url(#rim)" stroke-width="1.4"/></g>`;
  // the one line that leaves: it never goes dark
  const limb = Math.sqrt(R * R - (port - cy) ** 2);
  const out = phone
    ? `M${rtl ? 452 : 200} ${n(port)}H${X(84)}q${sx * -38} 0 ${sx * -38} 38V${n(cy - Math.sqrt(R * R - (g.globe.x - 46) ** 2) + 2)}`
    : `M${X(g.logoX + 330)} ${n(port)}H${n(X(g.globe.x - limb + 2))}`;
  const outRun = phone ? 2.4 : 1.3;
  rails += `<path stroke="${C.platinum}" stroke-opacity=".78" stroke-width="${phone ? 3.6 : 3}" d="${out}"/>`;
  for (const k of [0, 0.5])
    packets += `<path pathLength="1000" stroke="#fff" stroke-width="${phone ? 6 : 5}" stroke-dasharray="${phone ? 34 : 80} 3000" style="animation:${phone ? "head" : "out"} ${outRun}s linear -${n(k * outRun, 2)}s infinite" d="${out}"/>`;

  // ---------------------------------------------------------------- the mark, unchanged, with a passing light
  const lx = rtl ? g.w - g.logoX - g.logo : g.logoX;
  defs +=
    `<radialGradient id="halo"><stop stop-color="${C.action}" stop-opacity=".36"/><stop offset=".55" stop-color="${C.action}" stop-opacity=".1"/><stop offset="1" stop-color="${C.action}" stop-opacity="0"/></radialGradient>` +
    `<radialGradient id="seat"><stop offset=".3" stop-color="#08090b" stop-opacity=".96"/><stop offset="1" stop-color="#08090b" stop-opacity="0"/></radialGradient>` +
    `<linearGradient id="glint"><stop stop-color="#fff" stop-opacity="0"/><stop offset=".5" stop-color="#fff" stop-opacity=".5"/><stop offset="1" stop-color="#fff" stop-opacity="0"/></linearGradient>` +
    `<image id="dv" width="${g.logo}" height="${n(logoH)}" href="data:image/webp;base64,${LOGO}"/><mask id="dvm" style="mask-type:alpha"><use href="#dv"/></mask>`;
  const mark =
    `<g transform="translate(${lx} ${g.logoY})"><ellipse cx="${g.logo / 2}" cy="${n(logoH * 0.45)}" rx="${n(g.logo * 0.72)}" ry="${n(logoH * 0.8)}" fill="url(#halo)" class="halo"/>` +
    `<ellipse cx="${g.logo / 2}" cy="${n(logoH * 0.88)}" rx="${n(g.logo * 0.6)}" ry="${n(logoH * 0.3)}" fill="url(#seat)"/>` +
    `<use href="#dv"/><g mask="url(#dvm)"><rect class="glint" x="${n(-g.logo * 0.4)}" y="-40" width="${n(g.logo * 0.28)}" height="${n(logoH + 80)}" fill="url(#glint)"/></g></g>`;

  let tag = "";
  if (!phone) {
    const o = outline(s.tagline, { size: g.tag.size * (s.taglineScale ?? 1), weight: g.tag.weight, x: X(g.edge - 2), y: g.tag.y, anchor: start, rtl, track: -0.018 });
    if (o.width > 780) throw new Error(`${t.name}: the tagline is too wide (${Math.round(o.width)})`);
    tag = ink(o, C.text);
  }

  style +=
    `@keyframes tail{from{stroke-dashoffset:90}to{stroke-dashoffset:-1000}}@keyframes head{from{stroke-dashoffset:16}to{stroke-dashoffset:-1074}}` +
    `@keyframes out{from{stroke-dashoffset:80}to{stroke-dashoffset:-1000}}` +
    `.glint{animation:glint 13s cubic-bezier(.45,0,.3,1) -11.6s infinite;transform:skewX(-18deg)}@keyframes glint{0%{transform:translateX(0) skewX(-18deg)}16%,to{transform:translateX(${n(g.logo * 1.75)}px) skewX(-18deg)}}` +
    `.halo{animation:halo 6.5s ease-in-out infinite}@keyframes halo{50%{opacity:.62}}.bar{transform:scaleY(0)}` +
    `@media (prefers-reduced-motion:reduce){*{animation:none!important}}`;

  const body = `<g clip-path="url(#cp)">${p.back}${back}<g stroke-width="${g.rails}">${rails}</g><g stroke-linecap="round">${packets}</g>${mark}${wall}${words}${tag}</g>${p.front}`;
  return svg(g.w, g.h, esc(s.alt), style, defs, body);
}
