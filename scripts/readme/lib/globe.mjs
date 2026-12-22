// The panel's LED globe, turning in plain SVG. Every circle of latitude is one row of lights, seen at an angle: a
// circle squeezed to an ellipse. So a row only has to turn around its own centre, under a squeeze that never
// changes, and a fixed cut hides the part that is behind the sphere. Lights keep their size because their stroke
// does not scale. The land is the panel's own map.
import { readFileSync } from "node:fs";
import { n } from "./svg.mjs";

const src = readFileSync(new URL("../../../web/src/lib/worldmap.ts", import.meta.url), "utf8");
const W = +src.match(/W: (\d+)/)[1], H = +src.match(/H: (\d+)/)[1];
const hex = src.match(/hex: "([0-9a-f]+)"/)[1];
const rad = Math.PI / 180;
const land = (c, r) => !!(parseInt(hex[(r * W + c) >> 2], 16) & (8 >> ((r * W + c) & 3)));

// places where servers usually stand, as lit lights: [longitude, latitude]
const PLACES = [
  [8.7, 50.1], [24.9, 60.2], [-0.1, 51.5], [29, 41], [51.4, 35.7], [55.3, 25.2], [37.6, 55.8], [72.9, 19.1],
  [103.8, 1.4], [139.7, 35.7], [114.2, 22.3], [-74, 40.7], [-118.2, 34], [-46.6, -23.5], [28, -26.2], [151.2, -33.9],
];

/** globe draws the sphere at 0,0. r: radius; tilt: how far the north leans to the viewer; turn: seconds per turn;
 *  start: the longitude in front when still; dot: the size of a light on the screen. */
export function globe({ r, tilt = 20, turn = 90, start = 60, dot = 2.2, id = "g", light = "#c3c8d1", lit = "#5b9bff" }) {
  const sb = Math.sin(tilt * rad), cb = Math.cos(tilt * rad);
  let body = "", defs = "";
  const at = (a, lon) => [a * Math.sin((lon - start) * rad), a * Math.cos((lon - start) * rad)];
  const dots = (list) => {
    let d = "", px = 0, py = 0;
    for (const [x0, y0] of list) {
      const x = Math.round(x0 * 10) / 10, y = Math.round(y0 * 10) / 10;
      const dx = n(x - px), dy = n(y - py);
      d += `${d ? "m" : "M"}${dx}${dy.startsWith("-") ? "" : " "}${dy}h0`;
      [px, py] = [x, y];
    }
    return d;
  };
  for (let k = 0; k < H; k++) {
    const lat = 77.5 - k * 2.5, a = r * Math.cos(lat * rad), cut = -Math.tan(lat * rad) * Math.tan(tilt * rad);
    if (cut >= 0.995) continue; // always behind
    const count = Math.max(8, Math.round(W * Math.cos(lat * rad)));
    const list = [], bright = [];
    for (let i = 0; i < count; i++) {
      const lon = ((i + 0.5) / count) * 360 - 180;
      if (land(Math.min(W - 1, Math.floor((lon + 180) / 2.5)), k)) list.push(at(a, lon));
    }
    for (const [lon, la] of PLACES) if (Math.round((77.5 - la) / 2.5) === k) bright.push(at(a, lon));
    if (!list.length && !bright.length) continue;
    const clip = cut > -0.995;
    if (clip) defs += `<clipPath id="${id}${k}"><path d="M${n(-a - 3)} ${n(a * cut)}H${n(a + 3)}V${n(a + 9)}H${n(-a - 3)}z"/></clipPath>`;
    body +=
      `<g transform="matrix(1 0 0 ${n(sb, 4)} 0 ${n(-r * Math.sin(lat * rad) * cb)})"${clip ? ` clip-path="url(#${id}${k})"` : ""}><g class="${id}">` +
      (list.length ? `<path d="${dots(list)}"/>` : "") +
      (bright.length ? `<path stroke="${lit}" stroke-width="${dot * 4.2}" stroke-opacity=".26" d="${dots(bright)}"/><path stroke="#cfe0ff" stroke-width="${n(dot * 1.5)}" d="${dots(bright)}"/>` : "") +
      `</g></g>`;
  }
  return {
    style: `.${id}{animation:${id} ${turn}s linear infinite}.${id} path{vector-effect:non-scaling-stroke}@keyframes ${id}{to{transform:rotate(-360deg)}}`,
    defs,
    body: `<g stroke="${light}" stroke-width="${dot}" stroke-linecap="round">${body}</g>`,
  };
}
