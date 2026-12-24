// The flag a config's name starts with, and the picture drawn for it: npm test
import assert from "node:assert/strict";
import test from "node:test";
import { flagSrc, splitFlag } from "../src/lib/flags.ts";

test("a name's flag and the rest of it", () => {
  assert.deepEqual(splitFlag("🇩🇪 Dunvex · Reality"), ["DE", "Dunvex · Reality"]);
  // Iran: the lion and the sun, also without the U+FE0F that some apps drop, and the two letters that people typed
  for (const flag of ["\u{1F981}\u2600\uFE0F", "\u{1F981}\u2600", "🇮🇷"]) assert.deepEqual(splitFlag(`${flag} Dunvex · Reality`), ["IR", "Dunvex · Reality"], flag);
});

test("a name without a flag stays as it is", () => {
  for (const name of ["Dunvex · Reality", "", "\u{1F981} Dunvex", "\u2600\uFE0F Dunvex", "\u2600\uFE0F\u{1F981} Dunvex"]) assert.deepEqual(splitFlag(name), ["", name], name);
});

test("a country's picture: Iran's has a new address, for browsers keep a picture for a month", () => {
  assert.equal(flagSrc("de"), "flags/de.svg");
  assert.equal(flagSrc("ir"), "flags/ir.svg?v=2");
});
