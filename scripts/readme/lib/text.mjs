// Text drawn as outlines. The pictures of the README are SVG files shown as images, where no web font can be
// counted on, so every word is shaped here (Persian joins, Chinese, Cyrillic) and written as a path: it looks the
// same on every device. The fonts are the panel's own, plus Noto Sans SC for Chinese.
import * as fontkit from "fontkit";
import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { dirname, join } from "node:path";

const OWN = new URL("../../../web/src/fonts/", import.meta.url);
const FILES = {
  geist: "Geist-Variable.woff2",
  mono: "JetBrainsMono-Variable.woff2",
  estedad: "Estedad-Variable.woff2",
  vazir: "Vazirmatn-Variable.woff2",
};

const cache = new Map();
function keep(key, make) {
  if (!cache.has(key)) cache.set(key, make());
  return cache.get(key);
}

const base = (name) => keep(name, () => fontkit.create(readFileSync(new URL(FILES[name], OWN))));
const at = (name, wght) => keep(`${name}@${wght}`, () => base(name).getVariation({ wght }));

// Noto Sans SC comes split into about a hundred files, each for its own characters (unicode-range in its css).
const han = () =>
  keep("han", () => {
    const css = createRequire(import.meta.url).resolve("@fontsource-variable/noto-sans-sc/index.css");
    return [...readFileSync(css, "utf8").matchAll(/url\(\.\/(files\/[^)]+)\)[\s\S]*?unicode-range:\s*([^;}]+)/g)].map(
      ([, file, range]) => ({
        file: join(dirname(css), file),
        ranges: range.split(",").map((r) => {
          const [a, b] = r.trim().replace(/^U\+/i, "").split("-");
          return [parseInt(a, 16), parseInt(b ?? a, 16)];
        }),
      }),
    );
  });
function hanFont(cp, wght) {
  const f = han().find((x) => x.ranges.some(([a, b]) => cp >= a && cp <= b));
  if (!f) throw new Error(`no Chinese font has U+${cp.toString(16)}`);
  return keep(`${f.file}@${wght}`, () => fontkit.create(readFileSync(f.file)).getVariation({ wght }));
}

const isArab = (c) => /[\u0600-\u065F\u066A-\u06EF\u06FA-\u06FF\u0750-\u077F\u200C\u200D\uFB50-\uFDFF\uFE70-\uFEFE]/.test(c);
const isFaDigit = (c) => /[\u0660-\u0669\u06F0-\u06F9]/.test(c); // Arabic ones too; a number reads from left to right
const isHan = (c) => /[\u2E80-\u9FFF\uF900-\uFAFF\uFF00-\uFFEF\u3000-\u303F]/.test(c);
const isWord = (c) => /[\p{L}\p{N}]/u.test(c);

// Splits a line into runs of one font and one direction, in the order they are drawn from left to right.
function runs(text, rtl) {
  const cells = [...text].map((c) => ({
    c,
    kind: isArab(c) ? "arab" : isFaDigit(c) ? "fadigit" : isHan(c) ? "han" : "latin",
    dir: isArab(c) ? "R" : isWord(c) || isHan(c) ? "L" : "",
  }));
  // spaces and punctuation take the direction of both neighbours when they agree, else the line's own
  for (let i = 0; i < cells.length; i++) {
    if (cells[i].dir) continue;
    const before = cells.slice(0, i).findLast((x) => x.dir)?.dir;
    const after = cells.slice(i).find((x) => x.dir && x.c !== " ")?.dir;
    cells[i].dir = before && before === after ? before : rtl ? "R" : "L";
    // a space or a comma inside Persian belongs to the Persian run; marks its font lacks come from the Latin one,
    // and paired marks turn around
    if (cells[i].dir === "R" && /[ :،؛!؟]/.test(cells[i].c)) cells[i].kind = "arab";
    else if (cells[i].dir === "R") cells[i].c = { "«": "»", "»": "«", "(": ")", ")": "(", "[": "]", "]": "[" }[cells[i].c] ?? cells[i].c;
  }
  const out = [];
  for (const x of cells) {
    const last = out.at(-1);
    if (last && last.kind === x.kind && last.dir === x.dir && x.kind !== "han") last.text += x.c;
    else out.push({ text: x.c, kind: x.kind, dir: x.dir });
  }
  if (!rtl) return out;
  // right to left: the runs are drawn from the last to the first, but a left-to-right stretch keeps its own order
  const groups = [];
  for (const r of out) {
    const g = groups.at(-1);
    if (g && r.dir === "L" && g[0].dir === "L") g.push(r);
    else groups.push([r]);
  }
  return groups.reverse().flat();
}

const round = (v, p) => Math.round(v * p) / p;
const num = (v) => {
  const s = String(v);
  return s.startsWith("0.") ? s.slice(1) : s.startsWith("-0.") ? `-${s.slice(2)}` : s;
};
export const join2 = (list) => list.map(num).reduce((s, x, i) => (i && !x.startsWith("-") ? `${s} ${x}` : s + x), "");

/** outline shapes one line of text and returns its path (d), its width and its box.
 *  o: font (geist | mono | estedad | vazir), fa (the font for Persian), weight, size, x, y (the baseline),
 *  anchor (start | middle | end, always meant left to right), rtl, track (em, Latin only). */
export function outline(text, o) {
  const { font = "geist", fa = "estedad", weight = 400, size = 16, x = 0, y = 0, anchor = "start", rtl = false, track = 0 } = o;
  const faScale = o.faScale ?? 1.08; // Persian reads smaller than Latin at the same size
  const placed = [];
  let pen = 0;
  for (const r of runs(text, rtl)) {
    const arab = r.kind === "arab" || r.kind === "fadigit";
    const f = arab ? at(fa, weight) : r.kind === "han" ? hanFont(r.text.codePointAt(0), weight) : at(font, weight);
    const s = ((arab ? faScale : 1) * size) / f.unitsPerEm;
    const run = r.kind === "arab" ? f.layout(r.text, undefined, "arab", undefined, r.dir === "R" ? "rtl" : "ltr") : f.layout(r.text);
    run.glyphs.forEach((g, i) => {
      const p = run.positions[i];
      if (g.id === 0 && r.text.trim()) throw new Error(`"${r.text}" has a character the ${r.kind} font lacks`);
      placed.push({ g, s, x: pen + p.xOffset * s, y: -p.yOffset * s });
      pen += p.xAdvance * s + (r.kind === "latin" ? track * size : 0);
    });
  }
  const left = x - (anchor === "middle" ? pen / 2 : anchor === "end" ? pen : 0);
  const p = size < 30 ? 100 : 10;
  let d = "", cx = 0, cy = 0, cmd = "";
  const put = (c, pts) => {
    const abs = pts.map((v) => round(v, p));
    const rel = abs.map((v, i) => round(v - (i % 2 ? cy : cx), p));
    d += (c === cmd && c !== "m" ? (num(rel[0]).startsWith("-") ? "" : " ") : c) + join2(rel);
    cmd = c;
    [cx, cy] = abs.slice(-2);
  };
  for (const { g, s, x: gx, y: gy } of placed) {
    let sx = 0, sy = 0;
    for (const { command, args } of g.path.commands) {
      const pts = args.map((v, i) => (i % 2 ? y + gy - v * s : left + gx + v * s));
      if (command === "moveTo") { put("m", pts); [sx, sy] = [cx, cy]; }
      else if (command === "lineTo") put("l", pts);
      else if (command === "quadraticCurveTo") put("q", pts);
      else if (command === "bezierCurveTo") put("c", pts);
      else { d += "z"; cmd = "z"; [cx, cy] = [sx, sy]; }
    }
  }
  return { d: d.replace(/^m/, "M"), width: pen, left, right: left + pen };
}
