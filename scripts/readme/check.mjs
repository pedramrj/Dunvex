// Checks the README in every language: node check.mjs
//
// A language is strings/<code>.json, README.<code>.md and, when there are any, photos/<code>/. English is the source:
// every other language must have the same sections, tables, lists, commands, numbers and links, its own pictures, and
// links that lead somewhere. A language that reads from right to left must also start its blocks with its own letters,
// because GitHub picks the direction of a block from the first one. Needs only Node; after `npm ci` in this folder it
// also draws the pictures again and compares them with the ones in docs/readme.
import { existsSync, readFileSync, readdirSync, statSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url)), root = join(here, "../..");
const read = (p) => readFileSync(p, "utf8").replace(/\r\n/g, "\n");
const problems = [];
const bad = (where, what) => problems.push(`${where}: ${what}`);

const MARKS = /[\u200e\u200f]/g; // the invisible marks that hold left-to-right words in place
const RTL = /\p{Script=Arabic}|\p{Script=Hebrew}/u;
const MAX = 1024 * 1024; // one picture; a reader loads four of them
const SCENES = ["hero", "tour", "layers"];

const codes = readdirSync(join(here, "strings")).map((f) => f.replace(".json", "")).sort((a, b) => (b === "en") - (a === "en") || a.localeCompare(b));
const page = (code) => (code === "en" ? "README.md" : `README.${code}.md`);
const strings = Object.fromEntries(codes.map((c) => [c, JSON.parse(read(join(here, "strings", `${c}.json`)))]));

// ---- the words of the pictures ---------------------------------------------------------------------------------

/** The places of a text that must exist in every language: hero.states.normal, tour.chapters.0.title… */
const places = (o, at = "") => Object.entries(o).flatMap(([k, v]) => (v && typeof v === "object" ? places(v, `${at}${k}.`) : [`${at}${k}`]));
const value = (o, path) => path.split(".").reduce((x, k) => x?.[k], o);
for (const code of codes) {
  const where = `strings/${code}.json`, t = strings[code];
  if (!["ltr", "rtl"].includes(t.dir)) bad(where, `"dir" must be "ltr" or "rtl"`);
  for (const p of places(strings.en)) if (typeof value(t, p) !== "string" || !value(t, p).trim()) bad(where, `"${p}" is missing`);
  const known = new Set([...places(strings.en), "hero.taglineScale"]);
  for (const p of places(t)) if (!known.has(p)) bad(where, `"${p}" is not in en.json`);
}

// ---- the pages -------------------------------------------------------------------------------------------------

/** The blocks of a page, one entry each: { kind, text, line }. Enough Markdown for the pages of this repository. */
function blocks(text) {
  const out = [], lines = text.split("\n");
  for (let i = 0; i < lines.length; i++) {
    const l = lines[i], line = i + 1;
    if (!l.trim()) continue;
    if (l.startsWith("```")) {
      const from = i;
      while (!lines[++i].startsWith("```"));
      out.push({ kind: "code", text: lines.slice(from, i + 1).join("\n"), line });
    } else if (/^<(picture|p|h\d)\b/.test(l)) {
      const tag = l.match(/^<(\w+)/)[1], from = i;
      while (!lines[i].includes(`</${tag}>`)) i++;
      out.push({ kind: tag, text: lines.slice(from, i + 1).join("\n"), line });
    } else if (/^<summary\b/.test(l)) out.push({ kind: "fold", text: l, line });
    else if (/^<\/?(details|div|br)\b/.test(l)) out.push({ kind: l.match(/^<\/?\w+/)[0], text: l, line, wrap: true });
    else if (l.startsWith("|")) {
      const from = i;
      while (lines[i + 1]?.startsWith("|")) i++;
      const rows = lines.slice(from, i + 1), cols = rows[0].split("|").length - 2;
      out.push({ kind: `table of ${rows.length - 2} rows and ${cols} columns`, text: rows.join("\n"), line, table: true });
    } else {
      const from = i, kind = /^#+ /.test(l) ? `heading ${l.match(/^#+/)[0]}` : /^- /.test(l) ? "list item" : /^\d+\. /.test(l) ? "numbered step" : "paragraph";
      while (lines[i + 1]?.trim() && !/^(- |\d+\. |#+ |\||```|<(?!kbd|b>|a ))/.test(lines[i + 1])) i++;
      out.push({ kind, text: lines.slice(from, i + 1).join("\n"), line });
    }
  }
  return out;
}

/** The name GitHub gives a heading in links: lower case, no punctuation, hyphens for spaces. */
const slug = (h) => h.replace(/^#+ /, "").replace(/\[([^\]]*)\]\([^)]*\)/g, "$1").replace(/<[^>]*>|[*`]/g, "").trim().toLowerCase()
  .replace(/[^\p{L}\p{M}\p{N}\p{Pc}\p{Join_Control}\- ]/gu, "").replace(/ /g, "-");
const anchors = new Map();
const anchorsOf = (file) => {
  if (!anchors.has(file)) {
    const seen = new Map();
    anchors.set(file, new Set(read(file).replace(/^```[\s\S]*?^```/gm, "").split("\n").filter((l) => /^#{1,6} /.test(l)).map((l) => {
      const s = slug(l), n = seen.get(s) ?? 0;
      seen.set(s, n + 1);
      return n ? `${s}-${n}` : s;
    })));
  }
  return anchors.get(file);
};

/** Every link and picture of a text, as written. */
const targets = (s) => [...s.matchAll(/\]\(([^)\s]+)\)|(?:href|src|srcset)="([^"]+)"/g)].map((m) => m[1] ?? m[2]);
const count = (list) => list.reduce((m, x) => m.set(x, (m.get(x) ?? 0) + 1), new Map());
const lacks = (a, b) => [...count(a)].filter(([k, n]) => (count(b).get(k) ?? 0) < n).map(([k]) => k);

// what a translation must carry over as it is: commands, keys and link targets (a link may point at another part of
// the same guide), and every number, in the language's own digits. A year may be in another calendar.
const digits = (s) => s.replace(/\p{Nd}/gu, (d) => { let z = d.codePointAt(0); while (/\p{Nd}/u.test(String.fromCodePoint(z - 1)) && d.codePointAt(0) - z < 9) z--; return d.codePointAt(0) - z; });
const kept = {
  command: (s) => [...s.matchAll(/`([^`]+)`/g)].map((m) => m[1]),
  key: (s) => [...s.matchAll(/<kbd>(.*?)<\/kbd>/g)].map((m) => m[1]),
  link: (s) => targets(s).filter((x) => !/README|docs\/readme\//.test(x)).map((x) => (x.startsWith("#") ? "#" : x.split("#")[0])),
  number: (s) => (digits(s.replace(/\]\([^)]*\)|<[^>]*>/g, " ")).replace(/(\d)[,\u066b](\d)/g, "$1.$2").match(/\d+(?:\.\d+)*/g) ?? []).filter((x) => !/^20\d\d$/.test(x)),
};

/** Every link of a page leads somewhere: to a file that exists, at a heading it has. */
function follow(name) {
  const file = join(root, name), text = read(file).replace(/^```[\s\S]*?^```|`[^`\n]*`/gm, "");
  for (const link of new Set(targets(text))) {
    if (/^(https?|mailto):/.test(link)) continue;
    const [path, anchor] = link.split("#"), to = path ? join(dirname(file), path) : file;
    if (!existsSync(to)) bad(name, `${link} does not exist`);
    else if (anchor && !anchorsOf(to).has(decodeURIComponent(anchor))) bad(name, `${link}: there is no such heading`);
  }
}

const english = existsSync(join(root, "README.md")) ? blocks(read(join(root, "README.md"))) : [];
for (const code of codes) {
  const name = page(code), file = join(root, name), t = strings[code];
  if (!existsSync(file)) { bad(name, "the page does not exist"); continue; }
  const text = read(file), list = blocks(text), solid = list.filter((b) => !b.wrap);

  // the same blocks in the same order, and in each of them the same commands, keys, links and numbers
  const want = english.filter((b) => !b.wrap);
  for (let i = 0; i < Math.max(want.length, solid.length); i++) {
    const a = want[i], b = solid[i], first = (x) => x.text.replace(MARKS, "").split("\n")[0].slice(0, 60);
    if (a?.kind !== b?.kind) {
      bad(name, b ? `line ${b.line} is a ${b.kind} ("${first(b)}…"), README.md has ${a ? `a ${a.kind} there (line ${a.line}, "${first(a)}…")` : "nothing more"}` : `ends early: README.md goes on with a ${a.kind} (line ${a.line})`);
      break;
    }
    if (a.kind === "code") { if (a.text !== b.text) bad(name, `line ${b.line}: the code differs from README.md, line ${a.line}`); continue; }
    for (const [what, of] of Object.entries(kept)) {
      const [x, y] = [of(a.text.replace(MARKS, "")), of(b.text.replace(MARKS, ""))];
      for (const k of lacks(x, y)) bad(name, `line ${b.line}: the ${what} ${k} of README.md (line ${a.line}) is missing`);
      if (what !== "number") for (const k of lacks(y, x)) bad(name, `line ${b.line}: the ${what} ${k} is not in README.md (line ${a.line})`);
    }
  }

  // its own pictures, with their own words for those who cannot see them
  const pictures = [...text.matchAll(/srcset="docs\/readme\/([^"]+)"[^>]*>\s*<img src="docs\/readme\/([^"]+)"[^>]*alt="([^"]*)"/g)];
  const expected = ["hero", "tour", "terminal", "layers"].map((s) => (s === "terminal" ? s : `${s}-${code}`));
  if (pictures.map((p) => p[1]).join() !== expected.map((s) => `${s}.svg`).join()) bad(name, `the pictures must be ${expected.join(", ")}, in this order`);
  for (const [, wide, phone, alt] of pictures) {
    if (phone !== wide.replace(".svg", "-phone.svg")) bad(name, `${wide} goes with ${wide.replace(".svg", "-phone.svg")} on a phone, not with ${phone}`);
    if (alt.length < 40) bad(name, `${wide} has no description`);
    else if (code !== "en" && english.some((b) => b.text.includes(`alt="${alt}"`))) bad(name, `the description of ${wide} is still in English`);
  }

  // the row of languages: this one in bold, every other one linked by its own name
  const row = list.find((b) => b.kind === "p" && b.text.includes("&nbsp;|&nbsp;"))?.text ?? "";
  for (const other of codes) {
    const entry = other === code ? `<b>${strings[other].name}</b>` : `<a href="${page(other)}">${strings[other].name}</a>`;
    if (!row.includes(entry)) bad(name, `the row of languages needs ${entry}`);
  }

  follow(name);

  if (t.dir !== "rtl") continue;
  let inside = 0;
  for (const [i, b] of list.entries()) {
    if (b.kind === "<div") inside += /dir="rtl"/.test(b.text) ? 1 : 0;
    if (b.kind === "</div") inside--;
    if (b.wrap || b.kind === "code" || b.kind === "picture") continue;
    const words = b.text.replace(/!?\[([^\]]*)\]\([^)]*\)/g, "$1").replace(/<[^>]*>|&\w+;/g, "");
    const first = words.match(/\p{L}/u)?.[0];
    // tables and folds take their direction from the page, so they need a wrapper that says it; a list follows its
    // first item
    if (b.table || b.kind === "fold") { if (!inside) bad(name, `line ${b.line}: put <div dir="rtl"> around the ${b.kind.split(" ")[0]}`); }
    else if (first && !RTL.test(first) && b.text !== row && list[i - 1]?.kind !== b.kind) bad(name, `line ${b.line} starts with "${first}", so GitHub would set it from left to right`);
    // a comma between two Latin words joins them into one left-to-right stretch, in the wrong order
    for (const m of b.text.matchAll(/[A-Za-z0-9](?:[*`\])]|\([^)]*\)|<[^>]*>)*\u060c\s*(?:[*`[]|<[^>]*>)*([A-Za-z][\w.-]*)/g)) bad(name, `line ${b.line}: put U+200F between the comma and "${m[1]}"`);
    // so does a space between a Latin word and a Persian number: the number would be read first
    for (const m of b.text.matchAll(/([A-Za-z][\w.-]*)(?:[*`\])]|\([^)]*\)|<[^>]*>)*\s+(?:[*`[]|<[^>]*>)*[\u06f0-\u06f9]/g)) bad(name, `line ${b.line}: put a word or U+200F between "${m[1]}" and the number after it`);
  }
}

// the guides the pages send their readers to
for (const name of ["CONTRIBUTING.md", "TRADEMARKS.md", ".github/SECURITY.md", ...readdirSync(join(root, "docs")).filter((f) => f.endsWith(".md")).map((f) => `docs/${f}`)]) follow(name);

// ---- the pictures ----------------------------------------------------------------------------------------------

const art = join(root, "docs/readme"), files = [...codes.flatMap((c) => SCENES.map((s) => `${s}-${c}`)), "terminal"].flatMap((s) => [`${s}.svg`, `${s}-phone.svg`]);
for (const f of files) {
  const size = existsSync(join(art, f)) ? statSync(join(art, f)).size : 0;
  if (!size) bad(`docs/readme/${f}`, "not drawn yet: node build.mjs");
  else if (size > MAX) bad(`docs/readme/${f}`, `${(size / 1024).toFixed(0)} KB is too large, keep it under ${MAX / 1024} KB`);
}
for (const f of readdirSync(art)) if (!files.includes(f)) bad(`docs/readme/${f}`, "belongs to no language");
for (const code of codes) {
  const shown = (c) => (existsSync(join(here, "photos", c)) ? readdirSync(join(here, "photos", c)) : []), gone = lacks(shown("en"), shown(code));
  if (!shown(code).length) console.log(`note: ${strings[code].name} has no photographs of its own, its film shows the English panel`);
  else if (gone.length) bad(`photos/${code}`, `missing ${gone.join(", ")}`);
}
try {
  const { pictures } = await import("./build.mjs");
  if (problems.some((p) => p.startsWith("strings/"))) throw Object.assign(new Error(), { code: "WORDS" });
  for await (const [f, svg] of pictures(codes)) if (existsSync(join(art, f)) && read(join(art, f)) !== svg) bad(`docs/readme/${f}`, "not the picture its sources draw: node build.mjs");
} catch (e) {
  if (e.code === "ERR_MODULE_NOT_FOUND") console.log("note: the pictures were not drawn again; run npm ci in scripts/readme for that");
  else if (e.code !== "WORDS") bad("build.mjs", e.message);
}

if (problems.length) {
  console.error(problems.join("\n") + `\n\n${problems.length} to fix`);
  process.exit(1);
}
console.log(`${codes.length} languages (${codes.join(", ")}), ${files.length} pictures: all in step`);
