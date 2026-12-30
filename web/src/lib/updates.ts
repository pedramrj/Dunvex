// The one line that the server writes about an update (report in
// internal/server/rollout.go), taken apart, so that each part can be said in
// the panel's language. internal/bot/updates.go knows the same parts.
import type { Key } from "./i18n";

export interface UpdatePart {
  key: Key | ""; // "": none of the known parts, it stays as it is
  with: (string | string[])[]; // what fills {1}, {2}…: the servers are a list
}

// Each part, and which of its groups is a server, or servers ("s").
const forms: [RegExp, Key, number, "s"?][] = [
  [/^Dunvex (\S+) is on (.+)$/s, "evUpOn", 2, "s"],
  [/^Dunvex (\S+) was not installed: (.+)$/s, "evUpNot", 0],
  [/^Dunvex (\S+) did not work on (.+?), so (\S+) is back: (.+)$/s, "evUpBack", 2],
  [/^the update of (.+?) failed: (.+)$/s, "evUpFailed", 1],
  [/^so it was not sent to (.+)$/s, "evUpKept", 1, "s"],
  [/^left for the next night: (.+)$/s, "evUpLeft", 1, "s"],
  [/^not in reach: (.+)$/s, "evUpAway", 1, "s"],
  [/^new cores here: (.+)$/s, "evUpCores", 1, "s"],
  [/^GitHub could not be reached$/, "evUpGitHub", 0],
  [/^this panel has not been able to get new versions from GitHub for a week$/, "evUpBlind", 0],
];
// "; " between two parts. One inside a reason has no part after it.
const between = /; (?=Dunvex \S+ (?:is on|was not installed:|did not work on) |the update of .+? failed: |so it was not sent to |left for the next night: |not in reach: |new cores here: )/s;

function part(s: string): UpdatePart {
  for (const [re, key, servers, many] of forms) {
    const m = re.exec(s);
    if (m) return { key, with: m.slice(1).map((x, i) => (i + 1 !== servers ? x : many ? x.split(", ") : [x])) };
  }
  return { key: "", with: [s] };
}

/** Who updated ("" when a version went back by itself), and what is to be said; null for any other event. */
export function updateSaid(line: string): { who: string; says: UpdatePart[] } | null {
  const says = (s: string) => s.split(between).map(part);
  if (part(line).key) return { who: "", says: says(line) };
  const m = /^(nightly update|\S+): (.+)$/s.exec(line);
  if (!m) return null;
  const all = says(m[2]);
  return m[1] === "nightly update" || all[0].key ? { who: m[1], says: all } : null;
}
