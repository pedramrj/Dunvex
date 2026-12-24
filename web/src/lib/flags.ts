// The flag in front of a config's name, as internal/server/flags.go writes and
// reads it: a country's two letters, and for Iran a lion and a sun, because no
// emoji has the Lion and Sun flag. Some apps drop the U+FE0F after the sun.
const LEAD = /^(?:\u{1F981}\u2600\uFE0F?|([\u{1F1E6}-\u{1F1FF}])([\u{1F1E6}-\u{1F1FF}]))\s*/u;

/** The leading flag of a config's name: its country code ("" when there is none) and the rest of the name. */
export function splitFlag(name: string): [cc: string, rest: string] {
  const m = LEAD.exec(name);
  if (!m) return ["", name];
  const cc = m[1] ? String.fromCharCode(65 + m[1].codePointAt(0)! - 0x1f1e6, 65 + m[2].codePointAt(0)! - 0x1f1e6) : "IR";
  return [cc, name.slice(m[0].length)];
}

/** The picture of a country's flag (code in small letters). Browsers keep one for a month: Iran's changed, so its address did too. */
export const flagSrc = (code: string) => `flags/${code}.svg${code === "ir" ? "?v=2" : ""}`;
