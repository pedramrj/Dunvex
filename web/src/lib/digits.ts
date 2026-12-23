// Numbers as they come from any keyboard: Persian and Arabic ones type digits of
// their own, and so do Burmese ones and the full width of a Chinese one.
const ZEROS = [0x06f0, 0x0660, 0x1040, 0xff10];

/** A text with the digits of any keyboard as 0-9. */
export const latinDigits = (s: string) => s.replace(/[۰-۹٠-٩၀-၉０-９]/g, (d) => {
  const c = d.charCodeAt(0);
  return String(c - ZEROS.find((zero) => c >= zero && c <= zero + 9)!);
});

/** A typed text without what cannot be seen in it: marks of direction that were copied along, and spaces around it. */
const plain = (text: string) => latinDigits(text).replace(/[\u200b-\u200f\u061c\u202a-\u202e\u2066-\u2069\ufeff]/g, "").trim();

/** The digits of what was typed or pasted (0-9), at most max of them: for a code or a port. An amount would lose its decimal sign here. */
export const digits = (s: string, max?: number) => latinDigits(s).replace(/\D/g, "").slice(0, max);

/**
 * The number someone typed, or null when it is none. Nothing is dropped from it: a text that is not
 * a number as a whole is none, and an empty one is none either, because 0 is "no limit" in many places.
 * "٫" and "/" (Windows in Persian) are decimal signs, and so is one "," that does not group thousands.
 * "1,500" is 1500 to some and one and a half to others: it is an amount of money (with the currency's decimals),
 * and none anywhere else. The server reads the same (internal/util/number.go); test/numbers.json holds both to it.
 */
export function readNumber(text: string, decimals?: number): number | null {
  const m = /^([-+]?)([\d., ٬]*)(?:٫(\d*))?$/.exec(plain(text).replace(/\s/g, " ").replace(/^−/, "-").replace(/،/g, ",").replace("/", "٫"));
  if (!m) return null;
  let whole = m[2], part = m[3];
  const at = Math.max(whole.lastIndexOf("."), whole.lastIndexOf(","));
  if (part === undefined && at >= 0 && whole.indexOf(whole[at]) === at) { // one sign: 50,5 or 1,500
    const head = whole.slice(0, at), tail = whole.slice(at + 1);
    const thousands = tail.length === 3 && /^[1-9]\d{0,2}$/.test(head);
    if (thousands && whole[at] === "," && decimals === undefined) return null;
    if (!thousands || (whole[at] === "." && decimals !== 0)) [whole, part] = [head, tail];
  }
  part ??= "";
  if (!/^\d*$/.test(whole) && !/^\d{1,3}([., ٬])\d{3}(\1\d{3})*$/.test(whole)) return null;
  if (!/^\d*$/.test(part) || part.length > (decimals ?? Infinity) || whole + part === "") return null;
  const v = Number(`${m[1]}${whole.replace(/\D/g, "")}.${part || "0"}`);
  return Number.isFinite(v) ? v || 0 : null; // no "-0"
}

/** What a number field hands on for a text that is no number. "" is an empty field, which stands for the default in some places: this one does nowhere. */
export const NO_NUMBER = "NaN";

/** What a number field hands on: the number in plain digits, "" while it is empty, else NO_NUMBER. Below 0 is none where least is not, and so is a part of 1 where it counts whole things. */
export function fieldNumber(text: string, least = -Infinity, whole = false): string {
  if (!plain(text)) return "";
  const v = readNumber(text);
  return v === null || (v < 0 && least >= 0) || (whole && !Number.isInteger(v)) ? NO_NUMBER : String(v);
}

/** What a number field handed on, for a form: null while there is no number, which is not 0 ("no limit"). */
export const given = (value: string): number | null => (value === "" || value === NO_NUMBER ? null : Number(value));

/** The same for a field that may stay empty, where 0 is the default: null only for a text that is no number. */
export const optional = (value: string): number | null => (value === "" ? 0 : given(value));

/** The first field without a number, by its name in the texts: it keeps the form from being saved. */
export const firstGap = <K extends string>(fields: Record<K, number | null>): K | undefined =>
  (Object.keys(fields) as K[]).find((k) => fields[k] === null);

/** The settings of a form while they are typed: any of its numbers can be missing. */
export type Typed<T> = { [K in keyof T]: T[K] extends number ? number | null : T[K] };

/** A count as typed (days, devices): a whole number, zero or more, or null. */
export function wholeNumber(text: string): number | null {
  const v = readNumber(text);
  return v !== null && v >= 0 && Number.isInteger(v) ? v : null;
}

/** Gigabytes as a limit in bytes; null without a number, which is not "no limit", or above ten million, which nobody means. */
export const limitBytes = (gb: number | null): number | null => (gb === null || !(gb >= 0 && gb <= 1e7) ? null : gb && Math.max(1, Math.round(gb * 2 ** 30)));

/** Gigabytes as typed, in bytes, or null. */
export const gigabytes = (text: string): number | null => limitBytes(readNumber(text));

/** A limit in bytes as a field for gigabytes shows it. It is rounded: who did not touch it keeps the bytes (keptLimit). */
export const gigabytesText = (bytes: number) => String(+(bytes / 2 ** 30).toFixed(4));

/** The limit of a form that was opened with one: the stored bytes while its field says the same, whatever they are. */
export const keptLimit = (gb: number | null, opened: number | null, stored: number): number | null => (gb === opened ? stored : limitBytes(gb));

/** What was changed in a form: the fields that are not as it was opened. The others can be different by now (the user was renewed meanwhile), and have to stay so. */
export const changed = <T extends object>(form: T, opened: T): Partial<T> =>
  Object.fromEntries(Object.entries(form).filter(([k, v]) => JSON.stringify(v) !== JSON.stringify(opened[k as keyof T]))) as Partial<T>;

/** The limits of a plan as typed, for the server; each is null while its field has no number. */
export const planLimits = (typed: { gb: string; days: string; devices: string }, was: { dataLimit: number }) => ({
  dataLimit: keptLimit(readNumber(typed.gb), +gigabytesText(was.dataLimit), was.dataLimit),
  days: wholeNumber(typed.days),
  ipLimit: wholeNumber(typed.devices),
});

/** An amount of money as typed, in the currency's smallest unit: 0 for an empty field, null for what is no amount. */
export function readAmount(text: string, decimals: number): number | null {
  if (!text.trim()) return 0;
  const v = readNumber(text, decimals);
  return v === null ? null : Math.round(v * 10 ** decimals);
}

/** What was paid for a plan: 0 for an empty field, which the server takes for the plan's price. So a typed 0 is none. */
export function readPaid(text: string, decimals: number): number | null {
  const v = readAmount(text, decimals);
  return v !== null && v <= 0 && text.trim() ? null : v;
}
