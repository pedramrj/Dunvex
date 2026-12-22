// The tour: one sitting in the real panel. A pointer works through five pages, the camera moves in on what
// matters, a customer's own page comes up on a phone, and the light theme opens from its button. The pages are
// photographs (photos.mjs); where the buttons are was measured on them, so every language plays correctly.
import { existsSync, readFileSync } from "node:fs";
import { outline } from "../lib/text.mjs";
import { C, n, ink, plate, svg, esc } from "../lib/svg.mjs";
import { MOVE, OUT, frames, iris, layer } from "../lib/motion.mjs";

const here = (p) => new URL(`../photos/${p}`, import.meta.url);
// a language that has not been photographed yet shows the English pages
const photo = (lang, name) => readFileSync(existsSync(here(`${lang}/${name}.webp`)) ? here(`${lang}/${name}.webp`) : here(`en/${name}.webp`)).toString("base64");

const SW = 1440, SH = 900; // the photographed screen

/** The five-part clock and the words under the picture, the same for both sizes. */
function captions(t, g, loop, starts) {
  const rtl = t.dir === "rtl", X = (x) => (rtl ? g.w - x : x), anchor = rtl ? "end" : "start";
  const room = g.w - 2 * g.side, seg = (room - 4 * g.clock.gap) / 5;
  let style = "", body = "";
  const size = (text, o) => outline(text, { ...o, rtl }).width;
  const gap = g.words.gap;
  // one size for all five, small enough for the longest
  const widest = Math.max(...t.tour.chapters.map((c) => (g.words.stack
    ? Math.max(size(c.title, { size: g.words.title, weight: 600 }), ...c.lines.map((l) => size(l, { size: g.words.text })))
    : size(c.title, { size: g.words.title, weight: 600 }) + gap + size(c.text, { size: g.words.text }))));
  const fit = Math.min(1, room / widest);
  if (fit < 0.8) throw new Error(`${t.name}: a caption of the tour is too long (${Math.round(widest)} for ${room})`);
  t.tour.chapters.forEach((c, i) => {
    const from = starts[i], to = starts[i + 1] ?? loop, x = g.side + i * (seg + g.clock.gap), rx = n(rtl ? g.w - x - seg : x);
    const bar = `y="${g.clock.y}" width="${n(seg)}" height="${g.clock.h}" rx="${g.clock.h / 2}"`;
    style += frames(`k${i}`, loop, [[0, "transform:scaleX(0)"], ...(from ? [[from, "transform:scaleX(0)"]] : []), [to - 0.01, "transform:scaleX(1)"], ...(to < loop ? [[loop - 0.02, "transform:scaleX(1)"], [loop, "transform:scaleX(0)"]] : [[loop, "transform:scaleX(1)"]])]);
    body += `<rect x="${rx}" ${bar} fill="${C.border2}"/><rect x="${rx}" ${bar} fill="${C.led}"${i ? ' transform="scale(0 1)"' : ""} style="transform-origin:${n(rtl ? +rx + seg : +rx)}px 0;animation:k${i} ${loop}s linear infinite"/>`;
    // the words lie on top of each other, so one leaves before the next arrives
    style += frames(`q${i}`, loop, i
      ? [[0, "opacity:0"], [from + 0.16, "opacity:0"], [from + 0.42, "opacity:1"], [to - 0.12, "opacity:1"], [Math.min(to + 0.1, loop), "opacity:0"], [loop, "opacity:0"]]
      : [[0, "opacity:0"], [0.3, "opacity:1"], [to - 0.12, "opacity:1"], [to + 0.1, "opacity:0"], [loop, "opacity:0"]]);
    const title = outline(c.title, { size: g.words.title * fit, weight: 600, x: X(g.side), y: g.words.y, anchor, rtl });
    const text = g.words.stack
      ? c.lines.map((l, k) => ink(outline(l, { size: g.words.text * fit, x: X(g.side), y: g.words.y + g.words.lead * (k + 1) + 4, anchor, rtl }), C.text2)).join("")
      : ink(outline(c.text, { size: g.words.text * fit, x: rtl ? title.left - gap * fit : title.right + gap * fit, y: g.words.y, anchor, rtl }), C.text2);
    body += `<g${i ? ' opacity="0"' : ""} style="animation:q${i} ${loop}s infinite">${ink(title, C.text)}${text}</g>`;
  });
  return { style, body };
}

const WIDE = {
  w: 1280, h: 896, r: 28, side: 52, win: { x: 52, y: 48, w: 1176, h: 735, r: 16 },
  clock: { y: 816, h: 3.5, gap: 10 }, words: { y: 862, title: 23, text: 20, gap: 18 },
};

export function tour(t, lang, { phone = false } = {}) {
  if (phone) return pocket(t, lang);
  const rtl = t.dir === "rtl", g = WIDE, W = g.win, LOOP = 34;
  const marks = JSON.parse(readFileSync(existsSync(here(`${lang}/marks.json`)) ? here(`${lang}/marks.json`) : here("en/marks.json"), "utf8"));
  const mirrored = rtl && existsSync(here(`${lang}/marks.json`)); // the photographs of a right-to-left language are right to left
  const p = plate(g.w, g.h, g.r);
  let style = "", defs = p.defs;

  // ---------------------------------------------------------------- the camera
  // a view is the part of the screen it shows: left, top, width (its height follows), written for a left-to-right page
  const view = ([x, y, w]) => {
    const h = (w * SH) / SW, left = Math.min(Math.max(mirrored ? SW - x - w : x, 0), SW - w), top = Math.min(Math.max(y, 0), SH - h), s = W.w / w;
    return `transform:translate(${n(W.x - left * s, 2)}px,${n(W.y - top * s, 2)}px) scale(${n(s, 4)})`;
  };
  const near = ([x, y, w], k = 0.965) => [x + (w * (1 - k)) / 2, y + (w * (1 - k) * SH) / SW / 2, w * k]; // the slow push while the camera rests
  const FULL = [0, 0, SW], f = marks.map.focus;
  const GLOBE = [(mirrored ? SW - f[0] - f[2] : f[0]) + f[2] / 2 - 450, 338, 900];
  const LINES = [286, 188, 1010], TESTED = [284, 190, 930], PEOPLE = [300, 196, 1126], FIGURES = [290, 210, 1104];
  const T = [0, 7.2, 13.6, 19.4, 27]; // a chapter starts with its click
  style += frames("cam", LOOP, [
    [0, view(FULL)], [0.9, view(FULL), MOVE], [2.5, view(GLOBE), "linear"], [5.6, view(near(GLOBE)), MOVE], [6.7, view(FULL)],
    [7.6, view(FULL), MOVE], [8.9, view(LINES), "linear"], [12.1, view(near(LINES)), MOVE], [13.1, view(FULL)],
    [14, view(FULL), MOVE], [15.2, view(TESTED), "linear"], [17.9, view(near(TESTED)), MOVE], [18.9, view(FULL)],
    [19.8, view(FULL), MOVE], [21, view(PEOPLE)], [22.2, view(PEOPLE), MOVE], [23.2, view(FULL)],
    [27.4, view(FULL), MOVE], [28.6, view(FIGURES), "linear"], [30.1, view(near(FIGURES, 0.98)), MOVE], [31.1, view(FULL)], [LOOP, view(FULL)],
  ]);

  // ---------------------------------------------------------------- the pages
  const img = (name) => `<image width="${SW}" height="${SH}" href="data:image/webp;base64,${photo(lang, `wide-${name}`)}"/>`;
  const pages = [["globe", 2.05, T[1] + 0.2], ["network", T[1] + 0.06, T[2] + 0.2], ["protocols", T[2] + 0.06, T[3] + 0.2], ["users", T[3] + 0.06, T[4] + 0.2]];
  let screen = img("map");
  for (const [name, from, to] of pages) {
    style += layer(`p-${name}`, LOOP, from, to, name === "globe" ? 0.35 : 0.1);
    screen += `<g opacity="0" style="animation:p-${name} ${LOOP}s infinite">${img(name)}</g>`;
  }
  // the last page leaves by itself: the first one is under it, ready for the next round
  style += frames("p-last", LOOP, [[0, "opacity:0;visibility:hidden"], [T[4] + 0.06, "opacity:0;visibility:hidden"], [T[4] + 0.07, "opacity:0;visibility:visible"], [T[4] + 0.16, "opacity:1;visibility:visible"], [LOOP - 0.7, "opacity:1;visibility:visible"], [LOOP - 0.05, "opacity:0;visibility:visible"], [LOOP, "opacity:0;visibility:hidden"]]);
  const th = marks.analytics.theme, tx = th[0] + th[2] / 2, ty = th[1] + th[3] / 2;
  const reach = Math.ceil(Math.hypot(Math.max(tx, SW - tx), SH - ty)) + 8;
  const day = iris("day", LOOP, [tx, ty], reach, [31.75, 32.75, LOOP - 0.05], img("light"));
  defs += day.defs;
  style += day.style;
  screen += `<g opacity="0" style="animation:p-last ${LOOP}s infinite">${img("analytics")}${day.body}</g>`;

  // ---------------------------------------------------------------- the pointer
  const mid = (b, dx = 0.5) => [b[0] + b[2] * dx, b[1] + b[3] * 0.56];
  const nav = (page, where) => mid(marks[where][`nav-${page}`], mirrored ? 0.62 : 0.38);
  const M = (x, y) => [mirrored ? SW - x : x, y];
  const rest = M(1010, 700), tab = mid(marks.map.globe), qr = mid(marks.users.qr);
  const spots = [
    [0, rest], [0.8, rest, MOVE], [1.75, tab], [2.5, tab, MOVE], [3.5, M(1000, 640)], [5.5, M(1000, 640), MOVE],
    [6.95, nav("network", "globe")], [7.9, nav("network", "globe"), MOVE], [9, M(700, 600)], [10, M(700, 600), MOVE], [11, M(806, 420)], [12, M(806, 420), MOVE],
    [13.35, nav("protocols", "network")], [14.2, nav("protocols", "network"), MOVE], [15.4, M(800, 420)], [17.8, M(800, 420), MOVE],
    [19.15, nav("users", "protocols")], [20, nav("users", "protocols"), MOVE], [21.5, qr], [23.2, qr, MOVE], [24.4, M(560, 640)], [25.4, M(560, 640), MOVE],
    [26.75, nav("analytics", "users")], [27.6, nav("analytics", "users"), MOVE], [28.9, M(640, 560)], [30, M(640, 560), MOVE], [31.4, [tx, ty + 3]], [32.4, [tx, ty + 3], MOVE], [33.6, rest], [LOOP, rest],
  ];
  style += frames("ptr", LOOP, spots.map(([s, [x, y], e]) => [s, `transform:translate(${n(x)}px,${n(y)}px)`, e]));
  const clicks = [[1.95, tab], [T[1], nav("network", "globe")], [T[2], nav("protocols", "network")], [T[3], nav("users", "protocols")], [21.8, qr], [T[4], nav("analytics", "users")], [31.65, [tx, ty + 3]]];
  style += frames("press", LOOP, [[0, "transform:scale(1)"], ...clicks.flatMap(([s]) => [[s - 0.14, "transform:scale(1)"], [s - 0.02, "transform:scale(.82)"], [s + 0.14, "transform:scale(1)"]]), [LOOP, "transform:scale(1)"]]);
  let rings = "";
  clicks.forEach(([s, [x, y]], i) => {
    style += frames(`r${i}`, LOOP, [[0, "transform:scale(0);opacity:0"], [s - 0.02, "transform:scale(.15);opacity:0"], [s, "transform:scale(.15);opacity:.9", OUT], [s + 0.6, "transform:scale(1);opacity:0"], [LOOP, "transform:scale(1);opacity:0"]]);
    rings += `<circle cx="${n(x)}" cy="${n(y)}" r="46" stroke="#9cc0ff" stroke-width="3" fill="${C.led}" fill-opacity=".22" opacity="0" style="transform-origin:${n(x)}px ${n(y)}px;animation:r${i} ${LOOP}s infinite"/>`;
  });
  const pointer = `<g style="animation:ptr ${LOOP}s infinite;transform:translate(${rest[0]}px,${rest[1]}px)"><g style="animation:press ${LOOP}s infinite"><path transform="scale(1.45)" fill="#0b0c0f" stroke="#fff" stroke-width="1.7" stroke-linejoin="round" d="M0 0l0 17.2 4.3-3.9 2.9 6.6 3.1-1.35-2.85-6.45 5.85-.35z"/></g></g>`;

  // ---------------------------------------------------------------- the customer's phone
  const ph = { w: 318, x: rtl ? 88 : g.w - 88 - 318, y: 62, b: 9 }, ih = ((ph.w - 2 * ph.b) * 844) / 390, phH = ih + 2 * ph.b;
  defs +=
    `<clipPath id="win"><rect x="${W.x}" y="${W.y}" width="${W.w}" height="${W.h}" rx="${W.r}"/></clipPath>` +
    `<clipPath id="ph"><rect x="${ph.x + ph.b}" y="${ph.y + ph.b}" width="${ph.w - 2 * ph.b}" height="${n(ih)}" rx="36"/></clipPath>` +
    `<linearGradient id="ti" x2="1" y2="1"><stop stop-color="#e8ebf0"/><stop offset=".18" stop-color="#6b717c"/><stop offset=".5" stop-color="#2b2f36"/><stop offset=".82" stop-color="#7d8490"/><stop offset="1" stop-color="#c9ced6"/></linearGradient>` +
    `<radialGradient id="sh"><stop offset=".45" stop-color="#000" stop-opacity=".75"/><stop offset="1" stop-color="#000" stop-opacity="0"/></radialGradient>` +
    `<linearGradient id="gl" x1="${rtl ? 1 : 0}" x2="${rtl ? 0.2 : 0.8}" y2="1"><stop stop-color="#fff" stop-opacity=".07"/><stop offset=".32" stop-color="#fff" stop-opacity=".012"/><stop offset=".33" stop-color="#fff" stop-opacity="0"/></linearGradient>` +
    `<linearGradient id="bz" y2="1" x2="0"><stop stop-color="#3b4049"/><stop offset=".06" stop-color="#16181c"/><stop offset=".94" stop-color="#0c0d10"/><stop offset="1" stop-color="#23262c"/></linearGradient>`;
  style += frames("phone", LOOP, [[0, "transform:translateY(860px);visibility:hidden"], [22, "transform:translateY(860px);visibility:visible", OUT], [23.1, "transform:translateY(0);visibility:visible"], [26.1, "transform:translateY(0);visibility:visible", "cubic-bezier(.6,0,.8,.3)"], [26.7, "transform:translateY(860px);visibility:visible"], [26.71, "transform:translateY(860px);visibility:hidden"], [LOOP, "transform:translateY(860px);visibility:hidden"]]);
  const tall = marks["phone-customer"], zoom = (ph.w - 2 * ph.b) / 390, down = n((Math.min(tall.height, 1177) - 844) * zoom);
  style += frames("read", LOOP, [[0, "transform:none"], [24.1, "transform:none", "cubic-bezier(.2,.75,.15,1)"], [25.1, `transform:translateY(${-down}px)`], [LOOP - 1, `transform:translateY(${-down}px)`], [LOOP, "transform:none"]]);
  style += frames("dim", LOOP, [[0, "opacity:0"], [21.95, "opacity:0"], [22.8, "opacity:.58"], [26, "opacity:.58"], [26.7, "opacity:0"], [LOOP, "opacity:0"]]);
  const handset =
    `<rect x="${W.x}" y="${W.y}" width="${W.w}" height="${W.h}" rx="${W.r}" fill="#050608" opacity="0" style="animation:dim ${LOOP}s infinite"/>` +
    `<g style="animation:phone ${LOOP}s infinite;transform:translateY(860px)"><ellipse cx="${ph.x + ph.w / 2}" cy="${n(ph.y + phH * 0.56)}" rx="${ph.w * 0.86}" ry="${n(phH * 0.6)}" fill="url(#sh)"/>` +
    `<rect x="${ph.x}" y="${ph.y}" width="${ph.w}" height="${n(phH)}" rx="45" fill="#050506" stroke="url(#ti)" stroke-width="3"/>` +
    `<g clip-path="url(#ph)"><image x="${ph.x + ph.b}" y="${ph.y + ph.b}" width="${ph.w - 2 * ph.b}" height="${n(tall.height * zoom)}" style="animation:read ${LOOP}s infinite" href="data:image/webp;base64,${photo(lang, "phone-customer")}"/></g></g>`;

  // ---------------------------------------------------------------- put together
  const cap = captions(t, g, LOOP, T);
  style += cap.style + `@media (prefers-reduced-motion:reduce){*{animation:none!important}}`;
  const b = 10;
  const body =
    `<g clip-path="url(#cp)">${p.back}<rect x="${W.x - b}" y="${W.y - b}" width="${W.w + 2 * b}" height="${W.h + 2 * b}" rx="${W.r + b}" fill="url(#bz)"/><rect x="${W.x - 1}" y="${W.y - 1}" width="${W.w + 2}" height="${W.h + 2}" rx="${W.r + 1}" fill="#000"/>` +
    `<g clip-path="url(#win)"><g style="animation:cam ${LOOP}s infinite;${view(FULL)}">${screen}${rings}${pointer}</g><rect x="${W.x}" y="${W.y}" width="${W.w}" height="${W.h}" fill="url(#gl)"/></g>` +
    `${handset}${cap.body}</g>${p.front}`;
  return svg(g.w, g.h, esc(t.tour.alt), style, defs, body);
}

// ================================================================== the same sitting on a phone
// The panel's phone pages fill the picture, so on a phone their words are nearly life-size. They are photographed in
// full length and really scroll under the panel's bar; a fingertip shows every flick and tap.
const PHONE = {
  w: 720, h: 1264, r: 36, side: 40, win: { x: 24, y: 24, w: 672, r: 26 }, view: 604, bar: 74,
  clock: { y: 1100, h: 5, gap: 10 }, words: { y: 1154, title: 38, text: 27, gap: 0, lead: 39, stack: true },
};

function pocket(t, lang) {
  const rtl = t.dir === "rtl", g = PHONE, W = g.win, LOOP = 33;
  const marks = JSON.parse(readFileSync(existsSync(here(`${lang}/marks.json`)) ? here(`${lang}/marks.json`) : here("en/marks.json"), "utf8"));
  const mirrored = rtl && existsSync(here(`${lang}/marks.json`));
  const k = W.w / 390, H = n(g.view * k), p = plate(g.w, g.h, g.r), at = (name) => marks[`phone-${name}`];
  const T = [0, 5.8, 11, 17.6, 26]; // a chapter starts as its page comes in
  const FLICK = "cubic-bezier(.2,.75,.15,1)", SWIPE = "cubic-bezier(.22,.9,.25,1)";
  let style = "", screen = "", touches = "";
  let defs = p.defs +
    `<clipPath id="win"><rect x="${W.x}" y="${W.y}" width="${W.w}" height="${H}" rx="${W.r}"/></clipPath><clipPath id="bar"><rect width="390" height="${g.bar}"/></clipPath>` +
    `<linearGradient id="under" x2="0" y2="1"><stop stop-color="#07080a" stop-opacity=".9"/><stop offset="1" stop-color="#07080a" stop-opacity="0"/></linearGradient>` +
    `<linearGradient id="lift" x2="0" y2="1"><stop stop-color="#000" stop-opacity="0"/><stop offset="1" stop-color="#000" stop-opacity=".7"/></linearGradient>` +
    `<linearGradient id="bz" y2="1" x2="0"><stop stop-color="#3b4049"/><stop offset=".06" stop-color="#16181c"/><stop offset=".94" stop-color="#0c0d10"/><stop offset="1" stop-color="#23262c"/></linearGradient>`;

  // ---------------------------------------------------------------- the pages
  const image = (name) => `<image id="i-${name}" width="390" height="${at(name).height}" href="data:image/webp;base64,${photo(lang, `phone-${name}`)}"/>`;
  const side = (v) => `transform:translateX(${mirrored ? -v : v}px)`;
  /** A page: when it comes in and how, when it leaves, and its flicks [second, stop]. */
  const page = (name, { from, to, rises, flicks, over = "", bar = true }) => {
    defs += image(name);
    const hide = "visibility:hidden", show = "visibility:visible", away = rises ? "transform:translateY(660px)" : side(390);
    const list = from ? [[0, `${away};${hide}`], [from, `${away};${show}`, SWIPE], [from + (rises ? 0.75 : 0.55), `transform:none;${show}`]] : [[0, `transform:none;${show}`]];
    list.push([to, `transform:none;${show}`, SWIPE], [to + 0.55, `${side(-110)};${show}`], [to + 0.56, `${side(-110)};${hide}`], [LOOP, `${from ? away : side(-110)};${hide}`]);
    if (!from) list.splice(-1, 1, [LOOP - 0.71, `transform:none;${hide}`], [LOOP - 0.7, `transform:none;${show}`], [LOOP, `transform:none;${show}`]); // ready under the last page for the next round
    style += frames(`g-${name}`, LOOP, list);
    const stops = at(name).stops, y = (v) => `transform:translateY(${-v}px)`;
    let now = 0;
    const scroll = [[0, y(0)]];
    for (const [s, stop] of flicks) {
      scroll.push([s, y(now), FLICK], [s + 0.95, y(stops[stop])]);
      touches += finger(s, stops[stop] - now);
      now = stops[stop];
    }
    style += frames(`s-${name}`, LOOP, [...scroll, [to + 0.6, y(now)], [to + 0.61, y(0)], [LOOP, y(0)]]);
    screen +=
      `<g${from ? ' visibility="hidden"' : ""} style="animation:g-${name} ${LOOP}s infinite">${rises ? `<rect y="-44" width="390" height="45" fill="url(#lift)"/>` : ""}<rect width="390" height="${g.view}" fill="#07080a"/><g style="animation:s-${name} ${LOOP}s infinite"><use href="#i-${name}"/></g>` +
      (bar ? `<rect y="${g.bar}" width="390" height="10" fill="url(#under)"/><use href="#i-${name}" clip-path="url(#bar)"/>` : "") + `${over}</g>`;
  };

  // ---------------------------------------------------------------- the fingertip
  let hands = 0;
  const dot = (id, x, y) => `<circle cx="${n(x)}" cy="${n(y)}" r="21" fill="#dfe7f5" fill-opacity=".26" stroke="#fff" stroke-opacity=".7" stroke-width="1.6" opacity="0" style="transform-origin:${n(x)}px ${n(y)}px;animation:${id} ${LOOP}s infinite"/>`;
  /** a flick: the finger lands, goes up with the page and lets go */
  function finger(s, by) {
    const id = `t${hands++}`, go = Math.min(by, 250);
    style += frames(id, LOOP, [[0, "opacity:0;transform:none"], [s - 0.22, "opacity:0;transform:scale(1.35)"], [s - 0.04, "opacity:1;transform:none", FLICK], [s + 0.3, `opacity:1;transform:translateY(${-n(go * 0.86)}px)`], [s + 0.46, `opacity:0;transform:translateY(${-go}px) scale(1.2)`], [LOOP, `opacity:0;transform:translateY(${-go}px)`]]);
    return dot(id, mirrored ? 110 : 280, 450);
  }
  function tap(s, [x, y]) {
    const id = `t${hands++}`;
    style += frames(id, LOOP, [[0, "opacity:0;transform:scale(1.5)"], [s - 0.3, "opacity:0;transform:scale(1.5)"], [s - 0.08, "opacity:1;transform:scale(1)"], [s, "opacity:1;transform:scale(.86)", OUT], [s + 0.34, "opacity:0;transform:scale(1.6)"], [LOOP, "opacity:0;transform:scale(1.6)"]]);
    return dot(id, x, y);
  }
  const mid = (b, up = 0) => [b[0] + b[2] / 2, b[1] + b[3] / 2 - up];

  page("overview", { from: 0, to: T[1], flicks: [[1.7, 0]] });
  page("network", { from: T[1], to: T[2], flicks: [[7.7, 0]] });
  page("protocols", { from: T[2], to: T[3], flicks: [[12.2, 0], [14.3, 1]] });
  page("users", { from: T[3], to: 21, flicks: [[18.8, 0]] });
  const qr = mid(at("users").qr, at("users").stops[0]);
  touches += tap(20.5, qr);
  page("customer", { from: 20.65, to: T[4], rises: true, flicks: [[23, 0]], bar: false });
  // the light theme opens from its button, over the same part of the page
  const th = mid(at("analytics").theme), reach = Math.ceil(Math.hypot(Math.max(th[0], 390 - th[0]), g.view - th[1])) + 6;
  const day = iris("day", LOOP, th, reach, [29.75, 30.65, LOOP - 0.05], '<use href="#i-light"/>');
  defs += image("light") + day.defs;
  style += day.style;
  page("analytics", { from: T[4], to: LOOP - 0.62, flicks: [[27.3, 0]], over: day.body });
  touches += tap(29.65, th);

  // ---------------------------------------------------------------- put together
  const cap = captions(t, g, LOOP, T);
  style += cap.style + "@media (prefers-reduced-motion:reduce){*{animation:none!important}}";
  const b = 9;
  const body =
    `<g clip-path="url(#cp)">${p.back}<rect x="${W.x - b}" y="${W.y - b}" width="${W.w + 2 * b}" height="${+H + 2 * b}" rx="${W.r + b}" fill="url(#bz)"/><rect x="${W.x - 1}" y="${W.y - 1}" width="${W.w + 2}" height="${+H + 2}" rx="${W.r + 1}" fill="#000"/>` +
    `<g clip-path="url(#win)"><g transform="translate(${W.x} ${W.y}) scale(${n(k, 4)})">${screen}${touches}</g></g>` +
    `${cap.body}</g>${p.front}`;
  return svg(g.w, g.h, esc(t.tour.alt), style, defs, body);
}
