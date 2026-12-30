// The one line about an update, taken apart for the panel's language: npm test
// The lines are those that internal/server/nightly_test.go and proof_test.go expect from the server.
import assert from "node:assert/strict";
import test from "node:test";
import { updateSaid } from "../src/lib/updates.ts";

const said = (line) => {
  const u = updateSaid(line);
  return u && [u.who, ...u.says.map((p) => [p.key, ...p.with])];
};

test("what went where, and who was away", () => {
  assert.deepEqual(said("nightly update: Dunvex v1.48.0 is on this server, Frankfurt, Helsinki; not in reach: Vienna"),
    ["nightly update", ["evUpOn", "v1.48.0", ["this server", "Frankfurt", "Helsinki"]], ["evUpAway", ["Vienna"]]]);
  assert.deepEqual(said("boss: Dunvex v1.48.0 is on Frankfurt"), ["boss", ["evUpOn", "v1.48.0", ["Frankfurt"]]]);
});

test("what failed, and why", () => {
  assert.deepEqual(said("nightly update: the update of Frankfurt failed: it did not come back on v1.48.0 within 9m0s; so it was not sent to Helsinki, Tehran; not in reach: Vienna"),
    ["nightly update", ["evUpFailed", ["Frankfurt"], "it did not come back on v1.48.0 within 9m0s"], ["evUpKept", ["Helsinki", "Tehran"]], ["evUpAway", ["Vienna"]]]);
  assert.deepEqual(said("Dunvex v1.48.0 did not work on this server, so v1.47.0 is back: xray does not run"),
    ["", ["evUpBack", "v1.48.0", ["this server"], "v1.47.0", "xray does not run"]]);
  assert.deepEqual(said("nightly update: Dunvex v1.48.0 was not installed: an import is under way; Dunvex v1.47.0 is on Frankfurt"),
    ["nightly update", ["evUpNot", "v1.48.0", "an import is under way"], ["evUpOn", "v1.47.0", ["Frankfurt"]]]);
});

test("what a night did not get to", () => {
  assert.deepEqual(said("nightly update: Dunvex v1.48.0 is on Frankfurt; left for the next night: Helsinki, Tehran; not in reach: Vienna"),
    ["nightly update", ["evUpOn", "v1.48.0", ["Frankfurt"]], ["evUpLeft", ["Helsinki", "Tehran"]], ["evUpAway", ["Vienna"]]]);
  assert.deepEqual(said("nightly update: left for the next night: this server"), ["nightly update", ["evUpLeft", ["this server"]]]);
});

test("GitHub out of reach, and the cores of a night", () => {
  assert.deepEqual(said("nightly update: GitHub could not be reached; the update of Berlin failed: the program did not arrive"),
    ["nightly update", ["evUpGitHub"], ["evUpFailed", ["Berlin"], "the program did not arrive"]]);
  assert.deepEqual(said("nightly update: this panel has not been able to get new versions from GitHub for a week; not in reach: Vienna"),
    ["nightly update", ["evUpBlind"], ["evUpAway", ["Vienna"]]]);
  assert.deepEqual(said("nightly update: Dunvex v1.48.0 is on this server; new cores here: sing-box 1.14.2, xray 26.11.9; not in reach: Vienna"),
    ["nightly update", ["evUpOn", "v1.48.0", ["this server"]], ["evUpCores", ["sing-box 1.14.2", "xray 26.11.9"]], ["evUpAway", ["Vienna"]]]);
  assert.deepEqual(said("new cores here: xray 26.11.9"), ["", ["evUpCores", ["xray 26.11.9"]]]);
});

test("a reason keeps its own semicolons", () => {
  assert.deepEqual(said("nightly update: Dunvex v1.48.0 did not work on Frankfurt, so v1.47.0 is back: no answer any more from Reality; Hysteria2; and 2 more; so it was not sent to Helsinki"),
    ["nightly update", ["evUpBack", "v1.48.0", ["Frankfurt"], "v1.47.0", "no answer any more from Reality; Hysteria2; and 2 more"], ["evUpKept", ["Helsinki"]]]);
});

test("a night without the release says why, in the words it has", () => {
  assert.deepEqual(said("nightly update: Get https://api.github.com/x: i/o timeout"), ["nightly update", ["", "Get https://api.github.com/x: i/o timeout"]]);
});

test("other events are left alone", () => {
  for (const line of ["boss: bulk extend on 5 user(s)", "xray updated to 25.12.8", "server Frankfurt: its clock is right again", "ali wrote to support: Dunvex v1.48.0 is on my phone"])
    assert.equal(said(line), null, line);
});
