// The Routing page's one switch for looking site names up, over a choice with three values: npm test
import assert from "node:assert/strict";
import test from "node:test";
import { namesChoice, namesOn } from "../src/lib/names.ts";

const https = { secure: true };
const keeps = { secure: false, own: ["203.0.113.53"] };
const held = { secure: false, held: true };

test("left to the servers, it shows what they do", () => {
  assert.equal(namesOn("", [https, https]), true);
  assert.equal(namesOn("", [https, keeps]), false);
  assert.equal(namesOn("", [https, held]), false);
  assert.equal(namesOn("", [https, null, undefined]), true, "an older server tells nothing");
});

test("chosen, it shows the choice", () => {
  assert.equal(namesOn("https", [keeps]), true);
  assert.equal(namesOn("system", [https]), false);
});

test("it saves what it is put on, and touched by mistake it changes nothing", () => {
  assert.equal(namesChoice(true, "", [https, keeps]), "https");
  assert.equal(namesChoice(false, "", [https, keeps]), "", "back where it was found");
  assert.equal(namesChoice(false, "", [https]), "system");
  assert.equal(namesChoice(true, "", [https]), "", "back where it was found");
  assert.equal(namesChoice(false, "https", [https]), "system");
  assert.equal(namesChoice(true, "system", [https]), "https");
});
