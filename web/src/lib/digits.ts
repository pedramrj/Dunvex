// Numbers as they come from any keyboard: Persian and Arabic ones type digits of
// their own, and so do Burmese ones and the full width of a Chinese one.
const ZEROS = [0x06f0, 0x0660, 0x1040, 0xff10];

/** A text with the digits of any keyboard as 0-9. */
export const latinDigits = (s: string) => s.replace(/[۰-۹٠-٩၀-၉０-９]/g, (d) => {
  const c = d.charCodeAt(0);
  return String(c - ZEROS.find((zero) => c >= zero && c <= zero + 9)!);
});

/** The digits of what was typed or pasted (0-9), at most max of them: for a code or a port. An amount would lose its decimal sign here. */
export const digits = (s: string, max?: number) => latinDigits(s).replace(/\D/g, "").slice(0, max);

/**
 * The number someone typed, or null when it is none. Nothing is dropped from it: a text that is not
 * a number as a whole is none, and an empty one is none either, because 0 is "no limit" in many places.
 * "٫" and "/" (Windows in Persian) are decimal signs, and so is one "," that does not group thousands.
 */
export function readNumber(text: string, decimals = 15): number | null {
  const m = /^([-+]?)([\d., ٬]*)(?:٫(\d*))?$/.exec(latinDigits(text)
    .replace(/[\u200b-\u200f\u061c\u202a-\u202e\u2066-\u2069\ufeff]/g, "") // marks of direction that were copied along
    .trim().replace(/\s/g, " ").replace(/^−/, "-").replace(/،/g, ",").replace("/", "٫"));
  if (!m) return null;
  let whole = m[2], part = m[3];
  const at = Math.max(whole.lastIndexOf("."), whole.lastIndexOf(","));
  if (part === undefined && at >= 0 && whole.indexOf(whole[at]) === at) { // one sign: 50,5 or 1,500
    const head = whole.slice(0, at), tail = whole.slice(at + 1);
    const groups = tail.length === 3 && /^[1-9]\d{0,2}$/.test(head) && (whole[at] === "," || decimals === 0);
    if (!groups) [whole, part] = [head, tail];
  }
  part ??= "";
  if (!/^\d*$/.test(whole) && !/^\d{1,3}([., ٬])\d{3}(\1\d{3})*$/.test(whole)) return null;
  if (!/^\d*$/.test(part) || part.length > decimals || whole + part === "") return null;
  const v = Number(`${m[1]}${whole.replace(/\D/g, "")}.${part || "0"}`);
  return Number.isFinite(v) ? v || 0 : null; // no "-0"
}

/** What a number field hands on: the number in plain digits, "" when there is none. */
export const plainNumber = (text: string) => String(readNumber(text) ?? "");

/** A count as typed (days, devices): a whole number, zero or more, or null. */
export function wholeNumber(text: string): number | null {
  const v = readNumber(text);
  return v !== null && v >= 0 && Number.isInteger(v) ? v : null;
}

/** Gigabytes as typed, in bytes; null when no number is there, which is not "no limit". */
export function gigabytes(text: string): number | null {
  const v = readNumber(text);
  return v === null || v < 0 ? null : Math.round(v * 2 ** 30);
}

/** A limit in bytes as a field for gigabytes shows it. It is rounded: who did not touch it keeps the bytes. */
export const gigabytesText = (bytes: number) => String(+(bytes / 2 ** 30).toFixed(4));

/** An amount of money as typed, in the currency's smallest unit: 0 for an empty field, null for what is no amount. */
export function readAmount(text: string, decimals: number): number | null {
  if (!text.trim()) return 0;
  const v = readNumber(text, decimals);
  return v === null ? null : Math.round(v * 10 ** decimals);
}
