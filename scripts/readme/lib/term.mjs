// A terminal in SVG. Real terminal output (text with ANSI colours) becomes rows of cells, and rows become shapes:
// letters are text in an embedded subset of the panel's own JetBrains Mono, while blocks, frames and symbols are
// drawn, so they meet without a seam on every device.
import subsetFont from "subset-font";
import { readFileSync } from "node:fs";
import { n } from "./svg.mjs";

const FONT = new URL("../../../web/src/fonts/JetBrainsMono-Variable.woff2", import.meta.url);
const hex = (r, g, b) => "#" + [r, g, b].map((v) => v.toString(16).padStart(2, "0")).join("");
/** The colour of number i in the terminal's palette of 256. */
export function palette(i) {
  if (i < 16) return ["#000000", "#cd3131", "#0dbc79", "#e5e510", "#2472c8", "#bc3fbc", "#11a8cd", "#e5e5e5", "#666666", "#f14c4c", "#23d18b", "#f5f543", "#3b8eea", "#d670d6", "#29b8db", "#ffffff"][i];
  if (i > 231) return hex(...Array(3).fill(8 + (i - 232) * 10));
  const v = i - 16, c = (x) => (x ? 55 + x * 40 : 0);
  return hex(c(Math.floor(v / 36)), c(Math.floor(v / 6) % 6), c(v % 6));
}

/** parse turns text with ANSI colours into rows of cells {c, fg, bg, bold}. */
export function parse(text) {
  const rows = [[]];
  let fg = "", bg = "", bold = false;
  for (const [, code, ch] of text.replace(/\r/g, "").matchAll(/\x1b\[([0-9;]*)m|([\s\S])/gu)) {
    if (ch === undefined) {
      const p = (code || "0").split(";").map(Number);
      for (let i = 0; i < p.length; i++) {
        if (p[i] === 0) [fg, bg, bold] = ["", "", false];
        else if (p[i] === 1) bold = true;
        else if (p[i] === 22) bold = false;
        else if (p[i] === 39) fg = "";
        else if (p[i] === 49) bg = "";
        else if (p[i] === 38 || p[i] === 48) {
          const rgb = p[i + 1] === 2, value = rgb ? hex(p[i + 2], p[i + 3], p[i + 4]) : palette(p[i + 2]);
          if (p[i] === 38) fg = value;
          else bg = value;
          i += rgb ? 4 : 2;
        }
      }
    } else if (ch === "\n") rows.push([]);
    else rows.at(-1).push({ c: ch, fg, bg, bold });
  }
  return rows;
}

const FILL = { "█": [0, 0, 1, 1], "▀": [0, 0, 1, 0.5], "▄": [0, 0.5, 1, 1], "▌": [0, 0, 0.5, 1], "▐": [0.5, 0, 1, 1], "▁": [0, 7 / 8, 1, 1], "▂": [0, 6 / 8, 1, 1], "▃": [0, 5 / 8, 1, 1], "▅": [0, 3 / 8, 1, 1], "▆": [0, 2 / 8, 1, 1], "▇": [0, 1 / 8, 1, 1] };
const SHADE = { "░": 0.25, "▒": 0.5, "▓": 0.75 };
// frames, as strokes from the middle of a cell: which sides they reach
const LINE = { "─": "lr", "│": "tb", "╭": "rb", "╮": "lb", "╰": "rt", "╯": "lt", "├": "tbr", "┤": "tbl", "┬": "lrb", "┴": "lrt", "┼": "lrtb", "┌": "rb", "└": "rt" };
const DOUBLE = { "═": "lr", "║": "tb", "╔": "rb", "╗": "lb", "╚": "rt", "╝": "lt", "╠": "tbr", "╣": "tbl" };

// a QR code: half blocks in black and white only
const code = (z) => z.c === "▀" && /^#(000000|ffffff)$/.test(z.fg) && /^#(000000|ffffff)$/.test(z.bg);

/** term draws rows on a grid of cells: w and h are a cell's size, size the letters'. Colours become classes. */
export function term({ w, h, size = w / 0.6 }) {
  const colours = new Map(), used = new Set();
  const name = (c) => {
    if (!colours.has(c)) colours.set(c, `k${colours.size.toString(36)}`);
    return colours.get(c);
  };
  const base = h / 2 + size * 0.36; // where letters stand in a row

  /** The shapes of some rows; plain is the colour of text that has none. */
  function draw(rows, { x = 0, y = 0, plain = "#cdd2da" } = {}) {
    const grounds = new Map(), fills = new Map(), round = new Map(), shades = new Map(), strokes = new Map(), heavy = new Map();
    const add = (map, key, d) => map.set(key, (map.get(key) ?? "") + d);
    let words = "", paper = "", squares = "";
    const r = (v) => n(v);
    rows.forEach((cells, j) => {
      const top = y + j * h;
      // a hair over its edge, so neighbours of different colours meet without a seam at any zoom; every edge by its own
      // number, so that what is painted later ends exactly where the older one did
      const box = (map, key, a, b, [x0, y0, x1, y1]) => add(map, key, `M${r(x + (a + x0) * w)} ${r(top + y0 * h)}H${r(x + (b - 1 + x1) * w + 0.4)}V${r(top + y1 * h + 0.4)}H${r(x + (a + x0) * w)}z`);
      const ground = (z) => (code(z) ? "" : z.bg);
      for (let i = 0, e; i < cells.length; i = e) {
        for (e = i + 1; e < cells.length && ground(cells[e]) === ground(cells[i]); e++);
        if (ground(cells[i])) box(grounds, cells[i].bg, i, e, [0, 0, 1, 1]);
      }
      // a code is one white sheet with black squares on it, so no seam crosses it
      for (const [half, y0, y1] of [["", 0, 1], ["fg", 0, 0.5], ["bg", 0.5, 1]])
        for (let i = 0, e; i < cells.length; i = e) {
          const on = (z) => code(z) && (!half || z[half] === "#000000");
          for (e = i + 1; e < cells.length && on(cells[e]) === on(cells[i]); e++);
          if (!on(cells[i])) continue;
          const d = `M${r(x + i * w)} ${r(top + y0 * h)}h${r((e - i) * w + (half ? 0 : 0.4))}v${r((y1 - y0) * h + 0.4)}H${r(x + i * w)}z`;
          if (half) squares += d;
          else paper += d;
        }
      for (let i = 0; i < cells.length; ) {
        const { c, fg, bg, bold } = cells[i], colour = fg || plain;
        // one run of equal cells is one shape
        let e = i + 1;
        while (e < cells.length && cells[e].c === c && cells[e].fg === fg && cells[e].bg === bg) e++;
        if (code(cells[i])) {
          i = e;
          continue;
        }
        if (FILL[c]) {
          const wide = FILL[c][0] === 0 && FILL[c][2] === 1;
          if (wide) box(fills, colour, i, e, FILL[c]);
          else for (let k = i; k < e; k++) box(fills, colour, k, k + 1, FILL[c]);
        } else if (SHADE[c]) box(shades, `${colour} ${SHADE[c]}`, i, e, [0, 0, 1, 1]);
        else if (c === "━") add(heavy, colour, `M${r(x + i * w)} ${r(top + h / 2)}h${r((e - i) * w)}`);
        else if (c === "┃") for (let k = i; k < e; k++) add(heavy, colour, `M${r(x + (k + 0.5) * w)} ${r(top)}v${r(h)}`);
        else if (LINE[c] || DOUBLE[c]) {
          const sides = LINE[c] ?? DOUBLE[c], mid = top + h / 2;
          if (sides === "lr") for (const o of LINE[c] ? [0] : [-0.09, 0.09]) add(strokes, colour, `M${r(x + i * w)} ${r(mid + o * h)}h${r((e - i) * w)}`);
          else
            for (let k = i; k < e; k++) {
              const cx = x + (k + 0.5) * w;
              for (const o of LINE[c] ? [0] : [-1, 1]) {
                // the two strokes of a double line: the outer one goes around, the inner one stays inside
                const left = sides.includes("l"), up = sides.includes("t");
                const dx = o * w * 0.15 * (sides.length === 2 && sides !== "tb" ? (left ? -1 : 1) : 1), dy = o * h * 0.09 * (sides.length === 2 && sides !== "tb" ? (up ? -1 : 1) : 1);
                if (sides === "tb") add(strokes, colour, `M${r(cx + dx)} ${r(top)}v${r(h)}`);
                else if (sides.length === 2) {
                  const bend = /[╭╮╰╯]/.test(c) ? w * 0.5 : 0, sx = left ? -1 : 1, sy = up ? -1 : 1, px = cx + dx, py = mid + dy;
                  add(strokes, colour, `M${r(cx + (sx * w) / 2)} ${r(py)}H${r(px + sx * bend)}${bend ? `Q${r(px)} ${r(py)} ${r(px)} ${r(py + sy * bend)}` : ""}V${r(mid + (sy * h) / 2)}`);
                } else {
                  if (sides.includes("t") && sides.includes("b")) add(strokes, colour, `M${r(cx + dx)} ${r(top)}v${r(h)}`);
                  if (sides.includes("l") && sides.includes("r")) add(strokes, colour, `M${r(cx - w / 2)} ${r(mid + dy)}h${r(w)}`);
                  if (sides === "tbr") add(strokes, colour, `M${r(cx + (o ? w * 0.15 : 0))} ${r(mid + dy)}H${r(cx + w / 2)}`);
                  if (sides === "tbl") add(strokes, colour, `M${r(cx - (o ? w * 0.15 : 0))} ${r(mid + dy)}H${r(cx - w / 2)}`);
                }
              }
            }
        } else if (c === "●") for (let k = i; k < e; k++) add(round, colour, dot(x + (k + 0.5) * w, top + h / 2, w * 0.36));
        else if (c === "✔") add(strokes, `${colour} 2`, `M${r(x + (i + 0.13) * w)} ${r(top + h * 0.53)}l${r(w * 0.28)} ${r(h * 0.15)} ${r(w * 0.5)} ${r(-h * 0.36)}`); // inside its cell: what comes after it covers it
        else if (c === "⟩" || c === "›") add(strokes, `${colour} 2`, `M${r(x + (i + 0.3) * w)} ${r(top + h * 0.28)}l${r(w * 0.42)} ${r(h * 0.22)} ${r(-w * 0.42)} ${r(h * 0.22)}`);
        else if (c === "▸") add(round, colour, `M${r(x + (i + 0.16) * w)} ${r(top + h * 0.3)}l${r(w * 0.74)} ${r(h * 0.2)} ${r(-w * 0.74)} ${r(h * 0.2)}z`);
        else if (c === "▲") add(round, colour, `M${r(x + (i + 0.5) * w)} ${r(top + h * 0.3)}l${r(w * 0.42)} ${r(h * 0.36)}h${r(-w * 0.84)}z`);
        else if (c === "▰" || c === "▱") for (let k = i; k < e; k++) add(c === "▰" ? round : strokes, colour, `M${r(x + (k + 0.28) * w)} ${r(top + h * 0.36)}h${r(w * 0.66)}l${r(-w * 0.24)} ${r(h * 0.28)}h${r(-w * 0.66)}z`);
        else if (c >= "⠀" && c <= "⣿") {
          const bits = c.codePointAt(0) - 0x2800;
          [[0, 0], [0, 1], [0, 2], [1, 0], [1, 1], [1, 2], [0, 3], [1, 3]].forEach(([a, b], k) => bits & (1 << k) && add(round, colour, dot(x + (i + 0.28 + a * 0.44) * w, top + h * (0.2 + b * 0.2), w * 0.13)));
        } else if (c.trim()) {
          // a word, with the single spaces inside it
          let s = "", k = i;
          while (k < cells.length) {
            const z = cells[k], next = cells[k + 1];
            const letter = z.c.trim() && !FILL[z.c] && !LINE[z.c] && !DOUBLE[z.c] && !SHADE[z.c] && !/[━┃●✔⟩›▸▲▰▱⠀-⣿]/u.test(z.c);
            if ((z.fg || plain) !== colour || z.bold !== bold || z.bg !== bg) break;
            if (!letter && !(z.c === " " && next?.c.trim() && s)) break;
            if (z.c === " " && ((next.fg || plain) !== colour || next.bold !== bold || next.bg !== bg || FILL[next.c] || LINE[next.c] || DOUBLE[next.c] || SHADE[next.c] || /[━┃●✔⟩›▸▲▰▱⠀-⣿]/u.test(next.c))) break;
            s += z.c;
            used.add(z.c);
            k++;
          }
          words += `<text x="${r(x + i * w)}" y="${r(top + base)}" class="${name(colour)}${bold ? " b" : ""}">${s.replace(/&/g, "&amp;").replace(/</g, "&lt;")}</text>`;
          i = k;
          continue;
        }
        i = e;
      }
    });
    let out = paper && `<path fill="#fff" d="${paper}"/><path fill="#000" d="${squares}"/>`;
    // whole cells end at whole pixels: neighbours meet, and what is painted over them hides them to the edge
    for (const [c, d] of [...grounds, ...fills]) out += `<path class="${name(c)} x" d="${d}"/>`;
    for (const [c, d] of shades) out += `<path class="${name(c.split(" ")[0])} x" opacity="${c.split(" ")[1]}" d="${d}"/>`;
    for (const [c, d] of round) out += `<path class="${name(c)}" d="${d}"/>`;
    for (const [c, d] of strokes) out += `<path fill="none" stroke="${c.split(" ")[0]}" stroke-width="${c.split(" ")[1] ?? 1.3}" d="${d}"/>`;
    for (const [c, d] of heavy) out += `<path fill="none" stroke="${c}" stroke-width="${n(h * 0.13)}" d="${d}"/>`;
    return out + words;
  }
  const dot = (cx, cy, q) => `M${n(cx - q, 2)} ${n(cy, 2)}a${n(q, 2)} ${n(q, 2)} 0 1 0 ${n(2 * q, 2)} 0a${n(q, 2)} ${n(q, 2)} 0 1 0 ${n(-2 * q, 2)} 0z`;

  /** The style every drawn row needs: the colours and the letters that were used, and only those. */
  async function style() {
    const font = await subsetFont(readFileSync(FONT), [...used].join("") + " ", { targetFormat: "woff2", variationAxes: { wght: { min: 400, max: 700 } }, noLayoutClosure: true });
    return (
      `@font-face{font-family:T;font-weight:400 700;src:url(data:font/woff2;base64,${font.toString("base64")}) format("woff2")}` +
      `text{font:${n(size, 2)}px T,"JetBrains Mono",Menlo,Consolas,monospace;font-variant-ligatures:none;white-space:pre}.b{font-weight:700}.x{shape-rendering:crispEdges}` +
      [...colours].map(([c, k]) => `.${k}{fill:${c}}`).join("")
    );
  }
  return { draw, style, base, name };
}
