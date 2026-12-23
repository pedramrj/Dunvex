// Every field for a number reads it the same way (src/lib/digits.ts): npm test
import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";
import test from "node:test";

const src = new URL("../src/", import.meta.url);
const pages = readdirSync(src, { recursive: true }).filter((f) => f.endsWith(".tsx")).map((f) => f.replaceAll("\\", "/"))
  .map((file) => ({ file, text: readFileSync(new URL(file, src), "utf8") }));
const lines = pages.flatMap((p) => p.text.split("\n").map((text, i) => ({ at: `${p.file}:${i + 1}`, text })));
const where = (what) => lines.filter((l) => what.test(l.text)).map((l) => l.at);

test("no field drops characters out of a number: 50,5 would become 505, and ۵۰ nothing", () => {
  assert.ok(lines.length > 10000, "the pages were not read");
  assert.deepEqual(where(/replace\(\/\[\^\\d/), []);
  assert.deepEqual(where(/(parseInt|Number)\(digits\([^,]*\)/), []); // a code has a length, an amount has none
});

test("a page reads a number field with given(): + and Number() make 0 of an empty one, and 0 is no limit", () => {
  const fields = pages.flatMap((p) => (p.text.match(/<Input\b[^]*?\/>/g) ?? []).filter((f) => f.includes('"number"')).map((f) => ({ at: p.file, text: f })));
  assert.ok(fields.length > 35, "the fields were not found: " + fields.length);
  assert.deepEqual(fields.filter((f) => /(\+|\b(Number|parseInt|parseFloat)\()\s*e\.target\.value/.test(f.text)).map((f) => f.at + ": " + f.text), []);
});

test("a number field is the panel's own: a browser takes the digits of its own language only", () => {
  assert.deepEqual(where(/<input\b[^>]*type="number"/), []);
  assert.deepEqual(where(/rest\.type === "number"\) return <NumberField/).map((at) => at.split(":")[0]), ["components/ui.tsx"]);
});

test("a window takes the keyboard once, when it opens: the page behind it is drawn anew every few seconds", () => {
  const effects = pages.flatMap((p) => [...p.text.matchAll(/useEffect\(\(\) => [^]*?\}, \[([^\]]*)\]\)/g)].map((m) => ({ at: p.file, text: m[0], on: m[1] })));
  const taking = effects.filter((e) => e.text.includes(".focus()"));
  assert.ok(taking.length > 1, "the effects were not found: " + taking.length);
  // a function that the page hands in is another one each time: the effect would run again, and 45 typed over 30 became 4530
  assert.deepEqual(taking.filter((e) => /\bon[A-Z]/.test(e.on)).map((e) => `${e.at}: [${e.on}]`), []);
});
