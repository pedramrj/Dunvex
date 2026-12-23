// Every field for a number reads it the same way (src/lib/digits.ts): npm test
import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";
import test from "node:test";

const src = new URL("../src/", import.meta.url);
const lines = readdirSync(src, { recursive: true }).filter((f) => f.endsWith(".tsx"))
  .flatMap((f) => readFileSync(new URL(f.replaceAll("\\", "/"), src), "utf8").split("\n").map((text, i) => ({ at: `${f.replaceAll("\\", "/")}:${i + 1}`, text })));
const where = (what) => lines.filter((l) => what.test(l.text)).map((l) => l.at);

test("no field drops characters out of a number: 50,5 would become 505, and ۵۰ nothing", () => {
  assert.ok(lines.length > 10000, "the pages were not read");
  assert.deepEqual(where(/replace\(\/\[\^\\d/), []);
  assert.deepEqual(where(/(parseInt|Number)\(digits\([^,]*\)/), []); // a code has a length, an amount has none
});

test("a number field is the panel's own: a browser takes the digits of its own language only", () => {
  assert.deepEqual(where(/<input\b[^>]*type="number"/), []);
  assert.deepEqual(where(/rest\.type === "number"\) return <NumberField/).map((at) => at.split(":")[0]), ["components/ui.tsx"]);
});
