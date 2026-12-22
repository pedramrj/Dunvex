// The layers: Dunvex as a device that opens. On top the panel (its own screen), in the middle the board with the
// engines, below the servers and relays. Orders go down from the panel and figures come back up; on the way to the
// servers every line has the colour of its protocol family. Now and then the device closes and opens again.
import { existsSync, readFileSync } from "node:fs";
import { outline } from "../lib/text.mjs";
import { C, esc, ink, n, plate, svg } from "../lib/svg.mjs";
import { MOVE, OUT, frames } from "../lib/motion.mjs";
import { space } from "../lib/solid.mjs";

const here = (p) => new URL(`../photos/${p}`, import.meta.url);
const photo = (lang) => readFileSync(existsSync(here(`${lang}/wide-map.webp`)) ? here(`${lang}/wide-map.webp`) : here("en/wide-map.webp")).toString("base64");

const W = 580, D = 371.5, T = 22, R = 22; // a plate: the 16:10 screen and its rim
const CHIP = 12, BLADE = 38; // how far the parts stand out of their plate
const LOOP = 18, CLOSE = 12, REST = 13.3, OPEN = 14.6, DONE = 16.1;

const BIG = { w: 1280, h: 872, r: 28, scale: 1, x: 60, y: 279, gap: 194, words: { x: 820, title: 28, text: 20, lead: 29 } };
const POCKET = { w: 720, h: 1262, r: 28, scale: 0.94, x: 36, y: 240, gap: 178, words: { x: 92, y: 842, step: 142, title: 34, text: 26.5, lead: 36 } };

export function layers(t, lang, { phone = false } = {}) {
  const g = phone ? POCKET : BIG, rtl = t.dir === "rtl", p = plate(g.w, g.h, g.r);
  const run = (id, ease = "") => `animation:${id} ${LOOP}s ${ease ? `${ease} ` : ""}infinite`;
  let style = "", defs = p.defs;

  // the stack stands beside the words, on the other side in a language that reads from right to left
  const c = Math.cos((35 * Math.PI) / 180) * g.scale, s = Math.sin((35 * Math.PI) / 180) * g.scale, wide = W * c + D * s;
  const left = rtl ? g.w - g.x - wide : g.x;
  const o = space({ scale: g.scale, mirrored: rtl, x: rtl ? left : left + D * s, y: rtl ? g.y + (W * s) / 2 : g.y });
  const Z = g.gap / o.up; // between two plates
  const side = rtl ? o.at(0, 0) : o.at(W, 0); // the corner the words are tied to
  const mirror = (u, w = 0) => (rtl ? W - u - w : u); // the parts change sides with it, so the same ones stand in front

  // ---------------------------------------------------------------- materials
  const tone = (id, w, d, [dark, lit, edge, far, end]) => {
    const f = o.front(w, d), stop = (at, colour) => `<stop offset="${n(Math.min(Math.max(at, 0), 1), 3)}" stop-color="${colour}"/>`;
    // the long wall looks at the reader, the short one away from the light
    const list = rtl ? [[0, end], [f - 0.012, far], [f, edge], [f + 0.014, lit], [1, dark]] : [[0, dark], [f - 0.014, lit], [f, edge], [f + 0.012, far], [1, end]];
    defs += `<linearGradient id="${id}">${list.map((x) => stop(...x)).join("")}</linearGradient>`;
  };
  tone("wp", W, D, ["#101216", "#23262d", "#767d89", "#1a1c21", "#0b0c0f"]);
  tone("wc", 112, 150, ["#0c0d10", "#191b20", "#4d535d", "#121317", "#08090b"]);
  tone("wm", 144, 315.5, ["#4b5059", "#7d848f", "#e3e7ee", "#4a4f58", "#2c3037"]);
  tone("wb", 78, 236, ["#111317", "#24272e", "#6a717c", "#17191d", "#0a0b0d"]);
  const top = (id, list) => (defs += `<linearGradient id="${id}" x2="1" y2="1">${list.map(([a, col]) => `<stop offset="${a}" stop-color="${col}"/>`).join("")}</linearGradient>`);
  top("tp", [[0, "#2c3037"], [0.45, "#1c1f24"], [1, "#121418"]]);
  top("tc", [[0, "#26292f"], [0.5, "#17191d"], [1, "#0e0f12"]]);
  top("tm", [[0, "#aab0ba"], [0.3, "#7b818c"], [0.55, "#a3a9b4"], [1, "#5c626c"]]);
  top("tb", [[0, "#333740"], [0.5, "#1e2127"], [1, "#15171b"]]);
  defs += `<linearGradient id="rim" x2="1" y2="1"><stop stop-color="#fff" stop-opacity=".1"/><stop offset=".55" stop-color="#fff" stop-opacity=".16"/><stop offset="1" stop-color="#fff" stop-opacity=".62"/></linearGradient>`;

  /** A block with its walls, its top and the light on its edge. */
  const block = (b, wall, face, extra = "") =>
    `<path d="${o.walls(b)}" fill="url(#${wall})"/><g transform="${o.flat((b.z ?? 0) + b.h)}"><rect x="${b.u}" y="${b.v}" width="${b.w}" height="${b.d}" rx="${b.r}" fill="url(#${face})"/>` +
    `<rect x="${b.u + 0.6}" y="${b.v + 0.6}" width="${b.w - 1.2}" height="${b.d - 1.2}" rx="${b.r - 0.6}" stroke="url(#rim)" stroke-width="1.2"/>${extra}</g>`;
  const led = (x, y, colour, r = 3) => `<circle cx="${x}" cy="${y}" r="${r * 2.4}" fill="${colour}" opacity=".22"/><circle cx="${x}" cy="${y}" r="${r}" fill="${colour}"/>`;

  // ---------------------------------------------------------------- the panel: its real screen, with sample data
  const screen = `<clipPath id="sc"><rect x="12" y="12" width="${W - 24}" height="${D - 24}" rx="12"/></clipPath>`;
  defs += screen + `<linearGradient id="gl" x2="1" y2=".7"><stop stop-color="#fff" stop-opacity=".13"/><stop offset=".34" stop-color="#fff" stop-opacity=".03"/><stop offset=".345" stop-color="#fff" stop-opacity="0"/></linearGradient>`;
  const panel = block({ u: 0, v: 0, w: W, d: D, h: T, r: R, z: Z }, "wp", "tp",
    `<g clip-path="url(#sc)"><image x="12" y="12" width="${W - 24}" height="${D - 24}" preserveAspectRatio="xMidYMid slice" href="data:image/webp;base64,${photo(lang)}"/><rect x="12" y="12" width="${W - 24}" height="${D - 24}" fill="url(#gl)"/></g>` +
    `<rect x="12" y="12" width="${W - 24}" height="${D - 24}" rx="12" stroke="#000" stroke-opacity=".8" stroke-width="1.5"/>`);

  // ---------------------------------------------------------------- the board
  const chip = { w: 112, d: 150, h: CHIP, r: 9 };
  const engines = [["Xray", 28, 28], ["sing-box", 156, 28], ["AmneziaWG", 284, 28], ["Mieru", 28, 193.5], ["MTProto", 156, 193.5], ["TrustTunnel", 284, 193.5]].map(([name, u, v]) => [name, mirror(u, chip.w), v]);
  let wires = "";
  // traces between the parts, and pads around every chip
  for (const [, u, v] of engines) {
    for (let i = 0; i < 9; i++) wires += `M${u + 12 + i * 11} ${v - 6}v${chip.d + 12}`;
    for (let i = 0; i < 12; i++) wires += `M${u - 6} ${v + 14.5 + i * 11}h${chip.w + 12}`;
  }
  let board = block({ u: 0, v: 0, w: W, d: D, h: T, r: R, z: -T }, "wp", "tp",
    `<path d="${wires}" stroke="${C.platinum}" stroke-opacity=".3" stroke-width="2.6"/><path${rtl ? ` transform="translate(${W}) scale(-1 1)"` : ""} d="M14 185.75H418M76 178v15M204 178v15M332 178v15M396 60h22M396 268h22M14 120v131" stroke="${C.led}" stroke-opacity=".55" stroke-width="1.4"/>`);
  for (const [name, u, v] of engines) {
    const word = outline(name, { size: 16.2, weight: 580, x: u + 12, y: v + chip.d - 17 });
    board += block({ u, v, ...chip }, "wc", "tc", led(u + 17, v + 18, C.ok) + `<rect x="${u + 13}" y="${v + 40}" width="${chip.w - 26}" height="52" rx="5" fill="#0a0b0d" stroke="#fff" stroke-opacity=".07"/>` + ink(word, C.platinum));
  }
  // Dunvex Core: one module of machined metal with its three engines
  const core = { u: mirror(412, 144), v: 28, w: 144, d: 315.5, h: CHIP + 8, r: 12 };
  const cut = (text, size, y, weight) => `<g opacity=".55">${ink(outline(text, { size, weight, x: core.u + 18, y: y + 1.3 }), "#fff")}</g>${ink(outline(text, { size, weight, x: core.u + 18, y }), "#16181c")}`;
  board += block(core, "wm", "tm",
    cut("Dunvex Core", 17.5, core.v + 36, 600) +
    // how far each one is: Velox serves the Dunvex app in beta, the other two run in the lab
    [["Nox", "lab"], ["Velox", "beta"], ["Lynx", "lab"]].map(([name, state], i) => {
      const y = core.v + 62 + i * 80, word = outline(state, { size: 14.5, weight: 600, x: core.u + core.w - 34, y: y + 24, anchor: "end" });
      return `<path d="M${core.u + 18} ${y}h${core.w - 36}" stroke="#16181c" stroke-opacity=".55" stroke-width="1.2"/><path d="M${core.u + 18} ${y + 1.2}h${core.w - 36}" stroke="#fff" stroke-opacity=".4"/>` + cut(name, 31, y + 60, 560) + `${ink(word, "#16181c", 'opacity=".8"')}<circle cx="${core.u + core.w - 24}" cy="${y + 19}" r="5.4" fill="#16181c" opacity=".75"/><circle cx="${core.u + core.w - 24}" cy="${y + 19}" r="3.3" fill="${state === "beta" ? C.warn : C.pause}"/>`;
    }).join(""));

  // ---------------------------------------------------------------- servers, and relays beyond a border
  const blade = { v: 104, w: 70, d: 236, h: BLADE, r: 7 }, abroad = ["TR", "DE", "FI", "NL"];
  const blades = [["TR", 21], ["DE", 113], ["FI", 205], ["NL", 297], ["IR", 397], ["RU", 489]].map(([name, u]) => [name, mirror(u, blade.w)]);
  const floor = -Z - T;
  let base = block({ u: 0, v: 0, w: W, d: D, h: T, r: R, z: floor }, "wp", "tp", `<path d="M${mirror(382)} 18V${D - 18}" stroke="${C.warn}" stroke-opacity=".75" stroke-width="1.6" stroke-dasharray="7 6"/>`);
  // the one furthest from the reader comes first
  for (const [name, u] of blades) {
    const relay = !abroad.includes(name), slots = Array.from({ length: 4 }, (_, i) => `M${u + 10} ${10 + i * 6}h${blade.w - 34}`).join("");
    base += block({ ...blade, u, z: -Z }, "wb", "tb", ink(outline(name, { size: 25, weight: 600, x: u + 13, y: blade.v + blade.d - 16 }), C.platinum) +
      `<path d="M${u + 14} ${blade.v + 22}h${blade.w - 28}M${u + 14} ${blade.v + 34}h${blade.w - 28}M${u + 14} ${blade.v + 46}h${blade.w - 28}" stroke="#000" stroke-opacity=".5" stroke-width="3"/>`) +
      `<g transform="${o.wall(blade.v + blade.d, -Z + BLADE)}"><path d="${slots}" stroke="#000" stroke-opacity=".75" stroke-width="2.6"/>${led(u + blade.w - 13, 14, relay ? C.pause : C.ok, 2.8)}<circle cx="${u + blade.w - 13}" cy="25" r="2.4" fill="${C.led}"/></g>`;
  }

  // ---------------------------------------------------------------- the lines between the plates
  const up = Z - CHIP, down = Z - T - BLADE, pulse = [];
  let orders = "", traffic = "";
  const line = ([x, y], h, colour, i, back) => {
    const len = h * o.up, dash = 26, going = (i * 0.37) % 1, time = 2.6 + (i % 3) * 0.5;
    const name = `${back ? "b" : "f"}${n(len, 0)}`;
    if (!pulse.includes(name)) {
      pulse.push(name);
      style += `@keyframes ${name}{from{stroke-dashoffset:${n(back ? -len : dash)}}to{stroke-dashoffset:${n(back ? dash : -len)}}}`;
    }
    const d = `M${n(x)} ${n(y - len)}v${n(len)}`;
    return `<g style="transform-origin:0 ${n(y)}px;${run(h === up ? "su" : "sd")}"><path d="${d}" stroke="${colour}" stroke-opacity=".34" stroke-width="1.8"/><path d="${d}" stroke="${back ? C.tick : colour}" stroke-width="3" stroke-linecap="round" stroke-dasharray="${dash} ${n(len + dash)}" style="animation:${name} ${n(time)}s ${n(-going * time, 2)}s linear infinite"/></g>`;
  };
  engines.forEach(([, u, v], i) => (orders += line(o.at(u + 56, v + 66, CHIP), up, C.led, i, i % 2)));
  orders += line(o.at(core.u + 72, core.v + 24, CHIP + 8), up - 8, C.led, 7, false);
  const family = [C.reality, C.cdn, C.udp, C.classic, C.tunnel, C.cyan];
  blades.forEach(([, u], i) => (traffic += line(o.at(u + 35, blade.v + 92, -Z + BLADE), down, family[i], i + 2, false)));

  // ---------------------------------------------------------------- opening and closing
  const A = up * o.up, B = down * o.up, gap = (name, open, closed) => (style += frames(name, LOOP, [[0, open], [CLOSE, open, MOVE], [REST, closed], [OPEN, closed, MOVE], [DONE, open], [LOOP, open]]));
  const y = (v) => `transform:translateY(${n(v)}px)`;
  gap("ga", y(0), y(A));
  gap("gc", y(0), y(-B));
  gap("su", "transform:scaleY(1)", "transform:scaleY(0)");
  gap("sd", "transform:scaleY(1)", "transform:scaleY(0)");
  // on a wide picture the closed device has the stage for itself; on a phone the words stay below it
  const mid = left + wide / 2, zoom = phone ? 1 : 1.1;
  if (!phone) gap("st", "transform:none", `transform:translate(${n(g.w / 2 - mid * zoom)}px,${n(g.h / 2 - (g.y + (W * s + D * c) / 4) * zoom)}px) scale(${zoom})`);

  // ---------------------------------------------------------------- the words
  let words = "";
  t.layers.parts.forEach((part, i) => {
    const from = OPEN + 0.5 + i * 0.16, hide = CLOSE - 0.35 + (2 - i) * 0.06, dir = rtl ? -1 : 1;
    const x = rtl ? g.w - g.words.x : g.words.x, anchor = rtl ? "end" : "start", corner = side[1] + (i - 1) * g.gap;
    const base = phone ? g.words.y + i * g.words.step : corner + 2, opt = { x, anchor, rtl };
    if (!phone) style += frames(`w${i}`, LOOP, [[0, "opacity:1;transform:none"], [hide, "opacity:1;transform:none"], [hide + 0.25, "opacity:0;transform:none"], [from, `opacity:0;transform:translateX(${-14 * dir}px)`, OUT], [from + 0.6, "opacity:1;transform:none"], [LOOP, "opacity:1;transform:none"]]);
    const list = [outline(part.title, { ...opt, size: g.words.title, weight: 600, y: base }), ...part.lines.map((l, k) => outline(l, { ...opt, size: g.words.text, y: base + 6 + g.words.lead * (k + 1) }))];
    const long = Math.max(...list.map((l) => l.width)), room = g.w - g.words.x - 36;
    if (long > room) throw new Error(`${t.name}: a line of the layers is too long (${Math.round(long)} for ${Math.round(room)})`);
    const text = list.map((l, k) => ink(l, k ? C.text2 : C.text)).join("");
    const dot = phone ? [x - 34 * dir, base - 10] : [x - 26 * dir, corner - 7];
    const tie = phone ? "" : `<path d="M${n(side[0] + 10 * dir)} ${n(dot[1])}H${n(dot[0] - 12 * dir)}" stroke="${C.platinum}" stroke-opacity=".5" stroke-width="1.4"/>`;
    words += `<g${phone ? "" : ` style="${run(`w${i}`)}"`}>${tie}${led(n(dot[0]), n(dot[1]), [C.led, C.warn, C.ok][i], 4)}${text}</g>`;
  });

  style += "@media (prefers-reduced-motion:reduce){*{animation:none!important}}";
  const body =
    `<g clip-path="url(#cp)">${p.back}<g${phone ? "" : ` style="${run("st")}"`}><g style="${run("gc")}">${base}${traffic}</g>${board}${orders}<g style="${run("ga")}">${panel}</g></g>${words}</g>${p.front}`;
  return svg(g.w, g.h, esc(t.layers.alt), style, defs, body);
}
