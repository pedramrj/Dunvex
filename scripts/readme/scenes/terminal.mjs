// The terminal film: one command is typed, the installer fills the screen with its own code, gives its name and works
// through ten steps, and `dunvex menu` opens the live console. On a desk the keys drive it and a camera moves in on what
// matters; on a phone the command is pasted and a finger drives the pages. Every screen was recorded from the real
// programs (terminal/console.mjs and terminal/capture.mjs); this file only decides when each picture appears. The words on
// the screens are English in every language, so one film serves all of them.
import { readFileSync } from "node:fs";
import { C, esc, n, pct, plate, svg } from "../lib/svg.mjs";
import { HOLD, MOVE, cut, frames, shift } from "../lib/motion.mjs";
import { parse, term } from "../lib/term.mjs";

const BG = "#000000";
const COMMAND = "bash <(curl -Ls https://raw.githubusercontent.com/pedramrj/Dunvex/main/install.sh)";
const PROMPT = "\x1b[1;38;5;48mroot@istanbul\x1b[0m:\x1b[1;38;5;75m~\x1b[0m# ";
const TITLE = "Dunvex in a terminal: one command installs the panel in ten steps, with its code, its output and the state of every part on the screen, then dunvex menu opens a live console with the server's load, traffic, users, analytics and protocols.";

const WIDE = {
  cols: 120, rows: 36, cw: 9.6, ch: 20.6, pad: 12, w: 1280, h: 890, r: 28, win: { x: 52, y: 44, r: 16 }, bar: 36, loop: 38,
  // the camera: [when it leaves, when it arrives, [column, row, columns in view], easing]. It rests in between,
  // so the text stands still while it is read, and the picture costs next to nothing.
  camera: (t) => [
    [0, 0, [0, 0, 72]], [t.type + 1, t.enter - 0.25, [36, 0, 72], "cubic-bezier(.45,0,.35,1)"], [t.enter, t.enter + 0.3, [0, 0, 120]],
    [t.name, t.name + 0.7, [15, 7.2, 90], "cubic-bezier(.3,0,.2,1)"], [t.steps, t.steps, [0, 0, 120]], [t.cores - 0.4, t.cores + 0.5, [0, 36, 92]], [t.last, t.last + 0.9, [0, 0, 120]], [t.done + 0.5, t.done + 1.5, [18, 4.8, 84]], [t.again - 0.7, t.again + 0.2, [0, 12, 82]], [t.menu, t.menu + 0.01, [0, 0, 120]],
    [t.menu + 1.9, t.menu + 2.8, [23, 4, 70]], [t.menu + 3.4, t.menu + 4.6, [50, 4, 70], "cubic-bezier(.5,0,.3,1)"], [t.menu + 4.9, t.menu + 5.7, [0, 0, 120]],
    [t.users + 1.35, t.users + 2.2, [23, 3.6, 76]], [t.analytics - 0.4, t.analytics + 0.45, [23, 4, 97]], [t.protocols - 0.1, t.protocols + 0.8, [0, 0, 120]], [t.quit, t.quit + 0.85, [0, 0, 72]],
  ],
};

const PHONE = { cols: 46, rows: 34, cw: 13.65, ch: 29.3, pad: 14, w: 720, h: 1150, r: 28, win: { x: 32, y: 34, r: 40 }, bar: 58, loop: 42 };

const blank = { c: " ", fg: "", bg: "", bold: false };
const empty = (z) => z.c === " " && !z.bg;
const at = (rows, r, c) => rows[r]?.[c] ?? blank;
const same = (a, b) => a.c === b.c && a.bg === b.bg && (a.c === " " || (a.fg === b.fg && a.bold === b.bold));

/** What some screens have in common, and what each has of its own: a film of a screen only redraws what moves. */
function split(screens) {
  const common = [], own = screens.map(() => []);
  for (let r = 0; r < Math.max(...screens.map((s) => s.length)); r++) {
    const width = Math.max(...screens.map((s) => s[r]?.length ?? 0));
    const moves = Array.from({ length: width }, (_, c) => screens.some((s) => !same(at(s, r, c), at(screens[0], r, c))));
    // a word changes as a whole
    for (let pass = 0; pass < 2; pass++)
      for (const s of screens)
        for (let c = 0, e; c < width; c = e) {
          const ink = at(s, r, c).c !== " ";
          for (e = c + 1; e < width && (at(s, r, e).c !== " ") === ink; e++);
          if (ink && moves.slice(c, e).includes(true)) moves.fill(true, c, e);
        }
    common.push(moves.map((m, c) => (m ? blank : at(screens[0], r, c))));
    screens.forEach((s, i) => own[i].push(moves.map((m, c) => (m ? at(s, r, c) : blank))));
  }
  return { common, own };
}

/** Shapes that are drawn more than once are written once: [the definitions, the drawing that uses them]. */
function once(drawing) {
  const count = new Map(), SHAPE = /<path [^>]{100,}\/>/g;
  for (const [s] of drawing.matchAll(SHAPE)) count.set(s, (count.get(s) ?? 0) + 1);
  const ids = new Map([...count].filter(([, c]) => c > 1).map(([s], i) => [s, `u${i.toString(36)}`]));
  return [[...ids].map(([s, id]) => s.replace("<path ", `<path id="${id}" `)).join(""), drawing.replace(SHAPE, (s) => (ids.has(s) ? `<use href="#${ids.get(s)}"/>` : s))];
}

/** A line longer than the screen goes on in the next row, as a terminal shows it. */
const wrap = (list, cols) => list.flatMap((line) => (line.length > cols ? Array.from({ length: Math.ceil(line.length / cols) }, (_, i) => line.slice(i * cols, (i + 1) * cols)) : [line]));
const trim = (list) => {
  while (list.length && list.at(-1).every((c) => c.c === " " && !c.bg)) list.pop();
  return list;
};

export async function terminal({ phone = false } = {}) {
  const g = phone ? PHONE : WIDE, { cols, rows, cw, ch, pad, loop: LOOP } = g;
  const file = (name) => readFileSync(new URL(`../terminal/${phone ? "phone" : "wide"}/${name}`, import.meta.url), "utf8");
  const read = (name) => trim(wrap(parse(file(`${name}.ans`)).map((line) => line.map((z) => (z.bg === BG && z.c !== "▀" ? { ...z, bg: "" } : z))), cols));
  const tty = term({ w: cw, h: ch });
  const run = (id) => `animation:${id} ${LOOP}s infinite`;
  const p = plate(g.w, g.h, g.r), W = { ...g.win, w: cols * cw + 2 * pad, h: g.bar + rows * ch + 2 * pad };
  let style = "", defs = p.defs;

  // ---------------------------------------------------------------- when things happen
  const film = JSON.parse(file("console.json")), t = { type: 0.5, enter: phone ? 1.75 : 2.75 };
  t.main = t.enter + 0.3; // the installer has the screen
  [t.name, t.steps, t.cores, t.last] = [1.15, 2.1, film.cuts[4][0], film.cuts[5][0] + 0.3].map((s) => t.main + s); // its name, its steps, the cores and the end
  t.done = t.main + film.long; // and gives it back
  t.again = t.done + (phone ? 3.1 : 3.9); // the second command
  t.menu = t.again + 1.15;
  const then = (...list) => list.reduce((at, [name, long]) => ((t[name] = at), at + long), t.menu);
  t.quit = phone
    ? then(["home", 1.9], ["dash", 5.6], ["home2", 0.9], ["analytics", 4], ["home3", 0.9], ["users", 2.7], ["user", 1], ["link", 3])
    : then(["dash", 6], ["users", 3.7], ["analytics", 2.3], ["protocols", 1.9]);
  if (t.quit + 1 > LOOP) throw new Error(`the film needs ${(t.quit + 1).toFixed(1)} seconds`);

  // ---------------------------------------------------------------- the main screen: lines that stay once printed
  const STAY = t.menu - t.done + 0.5; // from the first of them to the moment they are out of sight
  style += `.o{opacity:0;animation:o ${LOOP}s infinite}@keyframes o{0%,${pct(STAY / LOOP)}{opacity:1}${pct(STAY / LOOP + 1e-4)},to{opacity:0}}`;
  const lines = []; // [row, second] of every line, for the scrolling
  const print = (row, cells, when, from = 0) => {
    lines.push([row + cells.length - 1, when]);
    return `<g class="o" style="animation-delay:${n(when - LOOP, 2)}s">${tty.draw(cells.map((c) => c.map((x, i) => (i < from ? blank : x))), { y: row * ch })}</g>`;
  };
  /** Letters that appear one after the other: a cover in the colour of the screen moves off them. beats: [from, to, letters]. */
  const typed = (id, row, col, beats, cursor = "") => {
    const home = shift(col * cw, row * ch), list = [[0, home, HOLD]];
    for (const [a, b, count] of beats) list.push([a, shift(col * cw, row * ch), `steps(${count},end)`], [b, shift((col += count) * cw, row * ch), HOLD]);
    style += frames(id, LOOP, [...list, [t.menu + 0.4, home, HOLD], [LOOP, home]]); // back for the next round, behind the menu
    return `<g style="${run(id)}"><rect width="${n(cols * cw)}" height="${ch}" fill="${BG}"/>${cursor}</g>`;
  };
  const caret = (id) => `<rect y="1.5" width="${cw}" height="${ch - 3}" fill="${C.platinum}" style="${run(id)}"/>`;

  // the first command stays on the first line
  const prompt = parse(PROMPT)[0], plain = (text, fg = "#ece9e2", bold = false) => [...text].map((c) => ({ c, fg, bg: "", bold }));
  let first = "", log = "", row = 1, now = t.done;
  if (phone) {
    // nobody types this with a thumb: it is pasted, whole
    const whole = wrap([[...prompt, ...plain(COMMAND)]], cols), end = [whole.length - 1, whole.at(-1).length];
    style += cut("c1", LOOP, [0, t.enter], [t.quit, LOOP]) + cut("pa", LOOP, [t.type + 0.35, t.enter], [t.done, t.menu]);
    style += frames("pc", LOOP, [[0, shift(prompt.length * cw, 0), HOLD], [t.type + 0.35, shift(end[1] * cw, end[0] * ch), HOLD], [t.enter, shift(prompt.length * cw, 0), HOLD], [LOOP, shift(prompt.length * cw, 0)]]);
    first = tty.draw([prompt]) + `<g visibility="hidden" style="${run("pa")}">${tty.draw(whole.map((line, i) => (i ? line : line.map((c, k) => (k < prompt.length ? blank : c)))))}</g><g style="${run("pc")}">${caret("c1")}</g>`;
    row = whole.length;
  } else {
    const address = COMMAND.indexOf("https"); // typed by hand up to here, then the address comes in faster
    // the address is not there before that: a letter under its cover would show as a line at the window's edge
    style += cut("c1", LOOP, [0, t.enter], [t.quit, t.quit + 0.45], [LOOP - 0.1, LOOP]) + cut("ad", LOOP, [t.type + 0.9, t.main]);
    first = tty.draw([[...prompt, ...plain(COMMAND.slice(0, address))]]) + `<g visibility="hidden" style="${run("ad")}">${tty.draw([plain(COMMAND.slice(address))], { x: (prompt.length + address) * cw })}</g>` + typed("t1", 0, prompt.length, [[t.type, t.type + 0.22, 5], [t.type + 0.34, t.type + 0.8, address - 5], [t.type + 0.95, t.type + 1.95, COMMAND.length - address]], caret("c1"));
  }

  // what the installer leaves on the screen: its steps, the code for the phone, the card and what to do next
  for (const name of ["log", "qr", "box", "tips"]) {
    const part = read(name);
    if (!part.length) continue;
    if (name !== "box") log += print(row, part, (now += 0.05)); // a code in one piece has no seams
    else part.forEach((line, i) => (log += print(row + i, [line], (now += 0.011))));
    row += part.length + 1;
  }
  // the second command
  log += print(row, [prompt], now + 0.05);
  const NEXT = "dunvex menu";
  style += cut("c2", LOOP, [now + 0.05, t.menu]);
  log += `<g class="o" style="animation-delay:${n(now + 0.05 - LOOP, 2)}s">${tty.draw([plain(NEXT)], { x: prompt.length * cw, y: row * ch })}${typed("t9", row, prompt.length, [[t.again, t.again + 0.32, 6], [t.again + 0.45, t.again + 0.8, 5]], caret("c2"))}</g>`;

  // the screen scrolls when a line would fall below it
  let top = 0;
  const scroll = [[0, shift(0, 0), HOLD]];
  for (const [r, when] of lines.sort((a, b) => a[1] - b[1])) {
    if (r - rows + 1 <= top) continue;
    top = r - rows + 1;
    scroll.push([when, shift(0, -top * ch), HOLD]);
  }
  style += frames("sc", LOOP, [...scroll.filter(([when], i) => !(when === scroll[i + 1]?.[0])), [t.menu + 0.3, shift(0, 0), HOLD], [LOOP, shift(0, 0)]]);
  style += cut("ma", LOOP, [0, t.main], [t.done, t.menu], [t.quit, LOOP]);
  const screen = `<g visibility="hidden" style="${run("ma")}"><g style="${run("sc")}">${first}${log}</g></g>`;

  // ---------------------------------------------------------------- the installer at work
  const [shapes, work] = once(play(film, t.main));
  defs += shapes;

  /** A recording, picture by picture: each one is painted over those before it, and only where something changed. Now and
   *  then a whole one begins anew, so that little lies on top of each other and playing it stays cheap. */
  function play({ rows, styles, pictures, cuts, long }, from) {
    const looks = styles.map((s) => s.split(" ")).map(([fg, bg, bold]) => ({ fg, bg: bg === BG ? "" : bg, bold: bold === "1" }));
    const cells = (runs) => {
      const out = runs.flatMap((_, i) => (i % 2 ? [] : [...runs[i + 1]].map((c) => ({ c, ...looks[runs[i]] }))));
      return [...out, ...Array(cols - out.length).fill(blank)];
    };
    const solid = (row) => row.some((z) => "█▀▄".includes(z.c));
    const REEL = 16, reels = pictures.flatMap(([when], i) => (i === 0 || cuts.some(([at]) => pictures[i - 1][0] < at && at <= when) ? [i] : []));
    const starts = reels.flatMap((a, k) => { const b = reels[k + 1] ?? pictures.length, parts = Math.ceil((b - a) / REEL); return Array.from({ length: parts }, (_, i) => a + Math.round((i * (b - a)) / parts)); });
    const begin = (k) => from + (k < starts.length ? pictures[starts[k]][0] : long), stay = Math.max(...starts.map((_, k) => begin(k + 1) - begin(k))) + 0.2;
    style += `.q{visibility:hidden;animation:q ${LOOP}s infinite}@keyframes q{0%,${pct(stay / LOOP)}{visibility:visible}${pct(stay / LOOP + 1e-4)},to{visibility:hidden}}`;
    let now = Array.from({ length: rows }, () => Array(cols).fill(blank)), out = "";
    for (const [i, [when, change]] of pictures.entries()) {
      const next = now.map((row, r) => (change[r] ? cells(change[r]) : row)), all = new Set(), reel = starts.indexOf(i);
      if (reel >= 0) {
        style += frames(`w${reel}`, LOOP, [[0, "opacity:0", HOLD], [begin(reel), "opacity:1", HOLD], [begin(reel + 1), "opacity:0", HOLD], [LOOP, "opacity:0"]]);
        out += `${reel ? "</g>" : ""}<g opacity="0" style="${run(`w${reel}`)}"><g class="q" style="animation-delay:${n(begin(reel) - 0.05 - LOOP, 2)}s">${tty.draw(trim(next.map((row) => [...row])))}</g>`;
        now = next;
        continue;
      }
      // the large name is painted as a whole, so that no edge of the old one shows
      for (let r = 0, e; r < rows; r = e) {
        const big = (i) => i < rows && (solid(now[i]) || solid(next[i]));
        for (e = r + 1; big(r) && big(e); e++);
        if (e - r > 2 && next.slice(r, e).some((row, i) => row.some((z, c) => !same(z, now[r + i][c])))) for (let i = r; i < e; i++) all.add(i);
      }
      const patch = next.map((row, r) => {
        const moves = row.map((z, c) => all.has(r) || !same(z, now[r][c])), line = Array(cols).fill(blank);
        for (let a = moves.indexOf(true), b; a >= 0; a = moves.indexOf(true, b)) {
          for (b = a + 1; moves.slice(b, b + 6).includes(true); b++); // a short piece in between costs less than a new start
          const covers = all.has(r) || now[r].slice(a, b).some((z) => !empty(z));
          for (let c = a; c < b; c++) line[c] = { ...row[c], bg: row[c].bg || (covers ? BG : "") };
        }
        return line;
      });
      out += `<g class="q" style="animation-delay:${n(from + when - LOOP, 2)}s">${tty.draw(trim(patch))}</g>`;
      now = next;
    }
    return `${out}</g>`;
  }

  // ---------------------------------------------------------------- the menu
  const show = (id, cells, from, to, still, inside = (x) => x) => {
    style += cut(id, LOOP, ...(Array.isArray(from) ? from : [[from, to]]));
    return `<g${still ? "" : ' visibility="hidden"'} style="${run(id)}">${inside(tty.draw(cells))}</g>`;
  };
  /** The menu's picture comes apart for a moment, as it does when it opens: what is torn is painted over the picture below. */
  const torn = (name, whole, from, beat, clock = (list) => list) =>
    Array.from({ length: name === "opening" ? 7 : 4 }, (_, i) => {
      const rows = read(`${name}-${i}`), clean = clock(rows);
      const parts = clean.map((line, r) => {
        const off = Array.from({ length: cols }, (_, c) => !same(at(rows, r, c), at(whole, r, c))), a = off.indexOf(true), b = off.lastIndexOf(true);
        return Array.from({ length: b + 1 }, (_, c) => (c < a ? blank : { ...at(clean, r, c), bg: at(clean, r, c).bg || BG }));
      });
      return show(`${name[0]}${i}`, parts, from + i * beat, from + (i + 1) * beat);
    }).join("");
  style += cut("me", LOOP, [t.menu, t.quit]);
  const { tui, over, caps } = phone ? pages() : console_();

  /** The console on a desk: its sections, the keys that open them, and the picture of them. */
  function console_() {
    const DASH = 6, shots = [...Array.from({ length: DASH }, (_, i) => `dash-${i}`), "users-0", "users-1", "users-2", "user-menu", "analytics", "protocols"];
    const U = t.users, starts = [...Array.from({ length: DASH }, (_, i) => t.menu + i), U, U + 0.65, U + 0.95, U + 1.45, t.analytics, t.protocols];
    // its clock runs with the film
    const clock = (list, when) =>
      list.map((line, r) => {
        const s = r < 4 ? line.map((z) => z.c).join("").search(/\d\d:\d\d:\d\d/) : -1, now = `20:16:${String(Math.floor(4 + when - t.menu)).padStart(2, "0")}`;
        return s < 0 ? line : line.map((z, c) => (c >= s && c < s + 8 ? { ...z, c: now[c - s] } : z));
      });
    const menu = shots.map((name, i) => clock(read(name), starts[i]));
    const all = split(menu), dash = split(all.own.slice(0, DASH)), users = split(all.own.slice(DASH, DASH + 3));
    const STILL = DASH - 1; // the picture for readers who switch motion off
    let tui = tty.draw(all.common);
    tui += show("m-d", dash.common, t.menu, U, true) + show("m-u", users.common, U, starts[DASH + 3]);
    menu.forEach((_, i) => {
      const cells = i < DASH ? dash.own[i] : i < DASH + 3 ? users.own[i - DASH] : all.own[i];
      tui += show(`m${i}`, cells, starts[i], starts[i + 1] ?? t.quit, i === STILL);
    });
    tui += torn("opening", read("dash-0"), t.menu + 0.2, 0.06, (list) => clock(list, t.menu)) + torn("shaking", read("dash-0"), t.menu + 4.3, 0.06);
    // the keys that were pressed, in the title strip
    const keys = [[t.enter, "enter"], [t.menu, "enter"], [U, "2"], [starts[DASH + 1], "↓"], [starts[DASH + 2], "↓"], [starts[DASH + 3], "enter"], [t.analytics, "3"], [t.protocols, "4"], [t.quit, "q"]];
    let caps = "";
    keys.forEach(([s, label], i) => {
      const off = Math.min(s + 1, (keys[i + 1]?.[0] ?? LOOP) - 0.03), wide = Math.max(28, label.length * cw + 16), x = W.w - 14 - wide;
      style += frames(`k${i}`, LOOP, [[0, "opacity:0"], [s - 0.02, "opacity:0;transform:translateY(2px)"], [s, "opacity:1;transform:translateY(2px)"], [s + 0.14, "opacity:1;transform:none"], [off - 0.02, "opacity:1;transform:none"], [off, "opacity:0"], [LOOP, "opacity:0"]]);
      caps += `<g opacity="0" style="${run(`k${i}`)}"><rect x="${n(x)}" y="6" width="${n(wide)}" height="24" rx="6" fill="#22262d" stroke="#3a404a"/><path d="M${n(x + 6)} 7h${n(wide - 12)}" stroke="#fff" stroke-opacity=".22"/>${tty.draw([plain(label, "#ece9e2")], { x: x + (wide - label.length * cw) / 2, y: 7.4 })}</g>`;
    });
    return { tui, over: "", caps };
  }

  /** The pages on a phone, and the finger: it taps what the recorder tapped and swipes what the recorder swiped. */
  function pages() {
    const taps = JSON.parse(file("taps.json")), LIVE = 4;
    // the list of sections: what moves in it is the server's readings
    const home = split([0, 1, 2, 3].map((i) => read(`home-${i}`))), visits = [[t.home, t.dash], [t.home2, t.analytics], [t.home3, t.users]];
    let tui = show("h", home.common, visits);
    [[t.home, t.home + 1], [t.home + 1, t.dash], visits[1], visits[2]].forEach((span, i) => (tui += show(`h${i}`, home.own[i], [span])));
    tui += torn("opening", read("home-0"), t.menu + 0.2, 0.06);
    /** A page that is swiped: its lines move under a top and a bottom that stay, as far as the recorder moved them. */
    const long = (id, name, first, [from, a, b, to], still) => {
      const top = read(first), low = read(`${name}-low`), all = read(`${name}-all`).slice(1);
      const foot = top.findIndex((_, i) => i && top.slice(i).every((l) => l[0]?.bg)), room = foot - 1, text = (l) => (l ?? []).map((c) => c.c).join("").trimEnd();
      const lines = all.findIndex((_, i) => low.slice(1, foot).every((l, k) => text(l).slice(1) === text(all[i + k]).slice(1))); // a chosen line has a mark in front
      if (foot < 0 || lines < 1) throw new Error(`${name}: the recorded page did not move`);
      defs += `<clipPath id="q${id}"><rect y="${ch}" width="${n(cols * cw)}" height="${n(room * ch)}"/></clipPath>`;
      style += frames(`s${id}`, LOOP, [[0, shift(0, 0)], [a, shift(0, 0), `steps(${lines},end)`], [b, shift(0, -lines * ch), HOLD], [LOOP, shift(0, -lines * ch)]]);
      rolls.push([a, b, lines]);
      return show(id, [top[0], ...Array(room).fill([]), ...top.slice(foot)], from, to, still) +
        show(`${id}b`, trim(all.slice(0, room + lines)), from, b, still, (x) => `<g clip-path="url(#q${id})"><g style="${run(`s${id}`)}"><g transform="translate(0 ${ch})">${x}</g></g></g>`) +
        show(`${id}c`, [[], ...low.slice(1, foot)], b, to);
    };
    const rolls = [];
    const live = split(Array.from({ length: LIVE }, (_, i) => read(`dash-${i}`))), sweep = t.dash + LIVE - 0.35;
    tui += show("d", live.common, t.dash, sweep);
    live.own.forEach((cells, i) => (tui += show(`d${i}`, cells, t.dash + i, i < LIVE - 1 ? t.dash + i + 1 : sweep)));
    tui += long("dl", "dash", "dash-3", [sweep, sweep + 0.02, sweep + 0.62, t.home2], true);
    tui += long("an", "analytics", "analytics", [t.analytics, t.analytics + 1.7, t.analytics + 2, t.home3]);
    tui += long("us", "users", "users", [t.users, t.users + 0.7, t.users + 1.1, t.user]);
    tui += show("ua", read("user"), t.user, t.user + 0.55) + show("ub", read("user-chosen"), t.user + 0.55, t.link) + show("uc", read("link"), t.link, t.quit);

    // the finger
    const when = [t.dash, t.home2, t.analytics, t.home3, t.users, t.user, t.user + 0.55, t.link];
    let over = "";
    const touch = `<circle r="30" fill="#cdd2da" fill-opacity=".22"/><circle r="30" stroke="#cdd2da" stroke-opacity=".7" stroke-width="2"/>`;
    taps.forEach(({ x, y }, i) => {
      const s = when[i];
      style += frames(`f${i}`, LOOP, [[0, "opacity:0"], [s - 0.28, "opacity:0;transform:scale(1.5)", "cubic-bezier(.2,.8,.3,1)"], [s - 0.06, "opacity:1;transform:scale(1)"], [s + 0.03, "opacity:1;transform:scale(.86)", "ease-out"], [s + 0.3, "opacity:0;transform:scale(1.35)"], [LOOP, "opacity:0"]]);
      over += `<g transform="translate(${n(Math.max(x + 0.5, 1.6) * cw)} ${n((y + 0.5) * ch)})"><g opacity="0" style="${run(`f${i}`)}">${touch}</g></g>`;
    });
    rolls.forEach(([a, b, lines], i) => {
      const far = Math.min(lines, 15) * ch, up = 25 * ch;
      style += frames(`g${i}`, LOOP, [[0, "opacity:0"], [a - 0.22, `opacity:0;${shift(0, up)}`], [a - 0.05, `opacity:1;${shift(0, up)}`, "cubic-bezier(.3,0,.5,1)"], [b - 0.08, `opacity:1;${shift(0, up - far)}`], [b + 0.12, `opacity:0;${shift(0, up - far - 14)}`], [LOOP, "opacity:0"]]);
      over += `<g transform="translate(${n(W.w * 0.66)} 0)"><g opacity="0" style="${run(`g${i}`)}">${touch}</g></g>`;
    });
    return { tui, over, caps: "" };
  }

  // ---------------------------------------------------------------- the camera
  const place = ([c, r, span]) => {
    const k = cols / span, tall = W.h - g.bar, left = Math.min(Math.max(c * cw, 0), W.w - W.w / k), up = Math.min(Math.max(r * ch, 0), tall - tall / k);
    return `transform:translate(${n(-left * k, 2)}px,${n(-up * k, 2)}px) scale(${n(k, 4)})`;
  };
  const moves = g.camera?.(t) ?? [[0, 0, [0, 0, cols]]], path = [];
  moves.forEach(([leave, arrive, to, ease], i) => {
    if (i) path.push([leave, place(moves[i - 1][2]), arrive > leave ? ease ?? MOVE : HOLD]);
    path.push([arrive + (arrive === leave && i ? 1e-3 : 0), place(to), HOLD]);
  });
  style += frames("cam", LOOP, [...path, [LOOP, place(moves[0][2])]]);

  // ---------------------------------------------------------------- the title strip
  const mid = (g.bar - ch) / 2 - 0.3;
  const strip =
    `<rect width="${W.w}" height="${g.bar}" fill="url(#st)"/><path d="M0 ${g.bar - 0.5}H${W.w}" stroke="#000" stroke-opacity=".7"/>` +
    tty.draw([[...plain("● ", C.ok), ...plain("ssh ", C.text3), ...plain("root@istanbul", C.text2)]], { x: phone ? 26 : 16, y: mid }) + caps;

  // ---------------------------------------------------------------- put together
  style += "@media (prefers-reduced-motion:reduce){*{animation:none!important}}";
  style = (await tty.style()) + style;
  defs +=
    `<clipPath id="win"><rect width="${W.w}" height="${W.h}" rx="${W.r}"/></clipPath><clipPath id="scr"><rect y="${g.bar}" width="${W.w}" height="${n(W.h - g.bar)}"/></clipPath>` +
    `<linearGradient id="st" x2="0" y2="1"><stop stop-color="#1b1e24"/><stop offset="1" stop-color="#14161a"/></linearGradient>` +
    `<linearGradient id="gl" x2=".8" y2="1"><stop stop-color="#fff" stop-opacity=".06"/><stop offset=".3" stop-color="#fff" stop-opacity=".01"/><stop offset=".31" stop-color="#fff" stop-opacity="0"/></linearGradient>` +
    `<linearGradient id="bz" y2="1" x2="0"><stop stop-color="#3b4049"/><stop offset=".06" stop-color="#16181c"/><stop offset=".94" stop-color="#0c0d10"/><stop offset="1" stop-color="#23262c"/></linearGradient>`;
  const b = 10;
  const body =
    `<g clip-path="url(#cp)">${p.back}<rect x="${W.x - b}" y="${W.y - b}" width="${W.w + 2 * b}" height="${W.h + 2 * b}" rx="${W.r + b}" fill="url(#bz)"/><rect x="${W.x - 1}" y="${W.y - 1}" width="${W.w + 2}" height="${W.h + 2}" rx="${W.r + 1}" fill="${BG}"/>` +
    `<g transform="translate(${W.x} ${W.y})" clip-path="url(#win)"><g clip-path="url(#scr)"><g transform="translate(0 ${g.bar})"><g style="${run("cam")}"><g transform="translate(${pad} ${pad})">${screen}${work}<g style="${run("me")}">${tui}</g>${over}</g></g></g></g>${strip}<rect width="${W.w}" height="${W.h}" fill="url(#gl)"/></g></g>${p.front}`;
  return svg(g.w, g.h, esc(TITLE), style, defs, body);
}
