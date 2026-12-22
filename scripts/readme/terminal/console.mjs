// Cuts the film's installation out of a recording of a real one: node scripts/readme/terminal/console.mjs <wide | phone> <recording>
//
// An installation takes minutes, most of them for PostgreSQL. The film shows its beginning, some moments on the way and
// its end, and the clock on the screen says how much lies between them. The recording comes from a new server
// (record.py) and stays out of the repository, because it holds the server's address and its setup link. What is kept is
// wide/console.json and phone/console.json: the rows that change, picture by picture.
import { readFileSync, writeFileSync } from "node:fs";
import { Screen } from "../lib/screen.mjs";

const RATE = 14; // pictures a second
// where each part begins, how long it lasts on the server, and how much faster it runs in the film. A part begins at a
// line on the screen, some seconds after it, at the next moment the name is disturbed.
const PARTS = [
  { long: 2.35 },
  { after: 2.35, long: 2.95, speed: 1.3, now: true },
  { at: "Installing PostgreSQL", wait: 16, long: 1.15 },
  { at: "Installing PostgreSQL", wait: 50, long: 1.1 },
  { at: "TimescaleDB for the analytics", wait: 14, long: 1 },
  { at: "Downloading Xray-core", wait: 1.2, long: 5, speed: 1.75, now: true },
  { at: "✔ TUNE", wait: 0, long: 9, speed: 1.6, now: true },
];
const SIGNAL = new Set(["#00ffff", "#ff00af"]); // what a disturbed name has at its edges
const MIERU = "26915"; // the port of the film's server

const [size, file] = process.argv.slice(2);
const { cols, rows, rec } = JSON.parse(readFileSync(file, "utf8"));

/** The recording once through: when does each line come, when is the name disturbed, when does the screen close? */
const first = new Map(), shaken = [];
let end = 0, port = "";
{
  const s = new Screen(cols, rows);
  for (const [t, d] of rec) {
    const was = s.other;
    s.feed(d);
    if (was && !s.other) end = t;
    if (!s.other) continue;
    const all = s.cells.map((_, r) => s.text(r)).join("\n");
    for (const { at } of PARTS) if (at && !first.has(at) && all.includes(at)) first.set(at, t);
    if (s.cells.slice(0, 8).some((row) => row.some((x) => SIGNAL.has(x.fg)))) shaken.push(t);
    port ||= all.match(/SHIELD\s+443 51821 (\d{5})/)?.[1] ?? "";
  }
}

const RELEASE = "https://github.com/pedramrj/Dunvex/releases/download/v1.46.0/dunvex-linux-amd64.tar.gz";
/** What a line says on a server that reaches GitHub by itself: the recorded one had a mirror beside it. */
function own(row) {
  const text = row.map((x) => x.c).join(""), found = text.match(/(?:http:\/\/)?(?:\d+\.){3}\d+:8099\/(\S*)/);
  if (found) {
    const name = found[1].replace(/^…\//, "").replace(/^sing-box-/, "sing-box-1.14.4-"), whole = name.startsWith("https") ? RELEASE : `github.com/…/${name}`;
    const from = found.index, pen = row[from], room = cols - 2 - from; // a line ends with its field
    [...whole.padEnd(found[0].length)].slice(0, room).forEach((c, k) => (row[from + k] = { ...pen, c }));
  }
  if (port) for (let i = text.indexOf(port); i >= 0; i = text.indexOf(port, i + 1)) [...MIERU].forEach((c, k) => (row[i + k] = { ...row[i + k], c }));
  return row;
}

// ---------------------------------------------------------------- the pictures
const styles = [], style = (x) => {
  const key = [x.fg, x.bg, x.bold ? 1 : 0].join(" ");
  if (!styles.includes(key)) styles.push(key);
  return styles.indexOf(key);
};
/** A row as [style, text, style, text…]. */
const pack = (row) => {
  const out = [];
  for (const x of row) {
    const k = x.c === " " && !x.bg ? out.at(-2) ?? style({ ...x, fg: "", bold: false }) : style(x);
    if (out.length && out.at(-2) === k) out[out.length - 1] += x.c;
    else out.push(k, x.c);
  }
  if (!styles[out.at(-2)].split(" ")[1]) out[out.length - 1] = out.at(-1).trimEnd();
  return out;
};
const pictures = [], cuts = [];
let shown = Array(rows).fill("");
let film = 0;
for (const part of PARTS) {
  const from = part.at ? first.get(part.at) + part.wait : rec.find(([, d]) => d.includes("\x1b[?1049h"))[0] + (part.after ?? 0);
  if (Number.isNaN(from)) throw new Error(`"${part.at}" is not in the recording`);
  const start = part.now || !part.at ? from : shaken.find((t) => t >= from) ?? from, stop = Math.min(start + part.long, end - 0.02), speed = part.speed ?? 1;
  if (!part.after) cuts.push([film, start].map((x) => Number(x.toFixed(2))));
  const s = new Screen(cols, rows);
  let i = 0;
  for (let k = 0; ; k++) {
    const t = start + (k * speed) / RATE;
    if (t >= stop) {
      film += k / RATE;
      break;
    }
    for (; i < rec.length && rec[i][0] <= t; i++) s.feed(rec[i][1]);
    const change = {};
    s.cells.forEach((row, r) => {
      const now = pack(own(row.map((x) => ({ ...x }))));
      if (JSON.stringify(now) !== shown[r]) change[r] = now;
      shown[r] = JSON.stringify(now);
    });
    if (Object.keys(change).length) pictures.push([Number((film + k / RATE).toFixed(3)), change]);
  }
}
const text = `{"cols":${cols},"rows":${rows},"long":${film.toFixed(3)},"cuts":${JSON.stringify(cuts)},\n"styles":${JSON.stringify(styles)},\n"pictures":[\n${pictures.map((p) => JSON.stringify(p)).join(",\n")}\n]}\n`;
for (const [ip] of text.matchAll(/(?:\d{1,3}\.){3}\d{1,3}/g)) if (!/^(127\.0\.0\.1|203\.0\.113\.\d+)$/.test(ip)) throw new Error("an address of the server is left in the pictures");
writeFileSync(new URL(`${size}/console.json`, import.meta.url), text);
console.log(`${size}: ${film.toFixed(1)} seconds, ${pictures.length} pictures, ${(text.length / 1024).toFixed(0)} KB; cuts at ${cuts.map(([a, b]) => `${a}s (${b}s)`).join(", ")}; the screen closes at ${end}s`);
