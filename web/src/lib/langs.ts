// The languages Dunvex speaks and what each needs to be written well. The same
// list is internal/i18n/i18n.go on the server; a Go test (web_langs_test.go)
// checks that the two agree, so keep one entry per line in this shape.

export type Lang = "fa" | "en" | "zh" | "ru" | "ar" | "tr" | "ur" | "my" | "tk";
export type Calendar = "persian" | "gregory" | "islamic-civil";

export interface LangInfo {
  code: Lang;
  /** The language's name in itself, as the picker shows it. */
  name: string;
  english: string;
  rtl: boolean;
  /** ISO 15924 code of its letters. */
  script: string;
  /** BCP 47 tag for Intl. */
  tag: string;
  /** Numbering system its numbers are written in. */
  numerals: string;
  /** Calendars it can show dates in, the default first. */
  calendars: Calendar[];
  /** 0 for Persian and English, then 1, 2… */
  wave: number;
  /** Every text of the panel is in this language; otherwise the missing ones show in English. */
  complete: boolean;
  /** A native speaker has checked it (docs/LANGUAGES.md). */
  reviewed: boolean;
}

export const LANGS: LangInfo[] = [
  { code: "fa", name: "فارسی", english: "Persian", rtl: true, script: "Arab", tag: "fa-IR", numerals: "arabext", calendars: ["persian", "gregory"], wave: 0, complete: true, reviewed: true },
  { code: "en", name: "English", english: "English", rtl: false, script: "Latn", tag: "en-GB", numerals: "latn", calendars: ["gregory"], wave: 0, complete: true, reviewed: true },
  { code: "zh", name: "简体中文", english: "Chinese (Simplified)", rtl: false, script: "Hans", tag: "zh-CN", numerals: "latn", calendars: ["gregory"], wave: 1, complete: true, reviewed: false },
  { code: "ru", name: "Русский", english: "Russian", rtl: false, script: "Cyrl", tag: "ru-RU", numerals: "latn", calendars: ["gregory"], wave: 1, complete: true, reviewed: false },
  { code: "ar", name: "العربية", english: "Arabic", rtl: true, script: "Arab", tag: "ar", numerals: "arab", calendars: ["gregory", "islamic-civil"], wave: 1, complete: true, reviewed: false },
  { code: "tr", name: "Türkçe", english: "Turkish", rtl: false, script: "Latn", tag: "tr-TR", numerals: "latn", calendars: ["gregory"], wave: 1, complete: true, reviewed: false },
  { code: "ur", name: "اردو", english: "Urdu", rtl: true, script: "Arab", tag: "ur-PK", numerals: "latn", calendars: ["gregory"], wave: 2, complete: false, reviewed: false },
  { code: "my", name: "မြန်မာ", english: "Burmese", rtl: false, script: "Mymr", tag: "my-MM", numerals: "mymr", calendars: ["gregory"], wave: 2, complete: false, reviewed: false },
  { code: "tk", name: "Türkmen dili", english: "Turkmen", rtl: false, script: "Latn", tag: "tk-TM", numerals: "latn", calendars: ["gregory"], wave: 2, complete: false, reviewed: false },
];

/** The language a panel that has not chosen one opens in when the browser asks for none of these. */
export const FALLBACK: Lang = "en";

const byCode = new Map(LANGS.map((l) => [l.code, l]));

export const isLang = (v: unknown): v is Lang => typeof v === "string" && byCode.has(v as Lang);

export const langInfo = (l: Lang): LangInfo => byCode.get(l) ?? byCode.get(FALLBACK)!;

export const isRTL = (l: Lang) => langInfo(l).rtl;

/**
 * One of the codes for a BCP 47 tag ("ar-EG" → "ar"), or "" when Dunvex does
 * not speak it. Chinese in the traditional script is left out rather than
 * shown in a script its reader did not ask for. Same as Normalize in Go.
 */
export function normalizeLang(tag: string | null | undefined): Lang | "" {
  const t = (tag ?? "").trim().toLowerCase().replace(/_/g, "-");
  if (!t) return "";
  const [base, ...rest] = t.split("-");
  if (base === "zh") return rest.some((p) => p === "hant" || p === "tw" || p === "hk" || p === "mo") ? "" : "zh";
  if (base === "prs") return "fa";
  return isLang(base) ? base : "";
}

/** The first language the browser asks for that Dunvex speaks, or "". */
export function browserLang(): Lang | "" {
  try {
    for (const t of navigator.languages?.length ? navigator.languages : [navigator.language]) {
      const c = normalizeLang(t);
      if (c) return c;
    }
  } catch {}
  return "";
}

const countryLang: Record<string, Lang> = {
  IR: "fa", AF: "fa",
  CN: "zh", SG: "zh",
  RU: "ru", BY: "ru", KZ: "ru", KG: "ru", TJ: "ru", UZ: "ru", AM: "ru", AZ: "ru",
  TM: "tk",
  TR: "tr",
  PK: "ur",
  MM: "my",
  SA: "ar", AE: "ar", EG: "ar", IQ: "ar", SY: "ar", JO: "ar", LB: "ar", KW: "ar", QA: "ar",
  BH: "ar", OM: "ar", YE: "ar", LY: "ar", DZ: "ar", MA: "ar", TN: "ar", SD: "ar", PS: "ar",
};

/** The language for people in a country (ISO 3166 alpha-2): English when none of these is theirs. */
export const languageForCountry = (cc: string): Lang => countryLang[(cc || "").trim().toUpperCase()] ?? FALLBACK;

/** The calendar dates show in: cal when the language has it, else its default. */
export function calendarFor(l: Lang, cal?: string | null): Calendar {
  const c = langInfo(l).calendars;
  return cal && c.includes(cal as Calendar) ? (cal as Calendar) : c[0];
}

/** Intl tag for numbers: the language with its numbering system spelled out, so every browser writes the same digits. */
export const numberTag = (l: Lang) => `${langInfo(l).tag}-u-nu-${langInfo(l).numerals}`;

/** Intl tag for dates in the language and calendar. */
export const dateTag = (l: Lang, cal?: string | null) => `${langInfo(l).tag}-u-ca-${calendarFor(l, cal)}-nu-${langInfo(l).numerals}`;

/** Byte units, smallest first. Languages not listed write them in Latin letters, as their software does. */
const byteUnits: Partial<Record<Lang, string[]>> = {
  fa: ["بایت", "کیلوبایت", "مگابایت", "گیگ", "ترابایت", "پتابایت"],
  ar: ["بايت", "كيلوبايت", "ميغابايت", "غيغابايت", "تيرابايت", "بيتابايت"],
  ru: ["Б", "КБ", "МБ", "ГБ", "ТБ", "ПБ"],
};
const latinBytes = ["B", "KB", "MB", "GB", "TB", "PB"];
export const unitsOf = (l: Lang) => byteUnits[l] ?? latinBytes;

/** "per second" after a speed. */
const perSecond: Partial<Record<Lang, string>> = { fa: "/ث", ar: "/ث", ru: "/с", zh: "/秒", tr: "/sn", tk: "/sek" };
export const perSecondOf = (l: Lang) => perSecond[l] ?? "/s";

/** The separator between facts on one line: the language's comma where a middle dot beside a digit reads as a zero.
 *  In a right-to-left language it ends with a right-to-left mark, see inOrder. */
export const factSep = (l: Lang) => (l === "fa" || l === "ar" || l === "ur" ? "،\u200f " : " · ");

/** The comma between items of a list. */
export const listComma = (l: Lang) => (l === "fa" || l === "ar" || l === "ur" ? "،\u200f " : l === "zh" ? "、" : ", ");

/** A right-to-left text whose Latin names follow each other as the sentence does.
 *  A comma or a colon between two Latin words takes their direction, so the list
 *  «3X-UI، Marzban» showed Marzban first; a right-to-left mark after it gives it
 *  back to the sentence. A dot or a slash belongs to the name (Zone · DNS) and stays.
 *  A sign that belongs to a Latin word (/start, @BotFather, .pem, WARP+) stays on its own side.
 *  And 3X-UI and sing-box do not break at their hyphen: the halves would read in the wrong order. */
export const inOrder = (text: string) => text
  .replace(/([A-Za-z0-9}\])»"'%+*.])([،؛:])(?=\s+[A-Za-z{[(«"'])/g, "$1$2\u200f")
  .replace(/(^|[\s«("'])([/@?.#~]+)(?=[A-Za-z])/g, "$1\u200e$2")
  .replace(/([A-Za-z0-9])([/+=][/+=.…]*)(?=[\s»)"'،؛]|$)/g, "$1$2\u200e")
  .replace(/\b(3X|sing)-(?=UI\b|box\b)/g, "$1-\u2060");

/** A list's comma, and its "and" and "or" before the last item: joins in
 * internal/i18n/text.go, which a Go test (TestWebListJoins) keeps this equal to. */
const listJoins: Record<Lang, [string, string, string]> = {
  en: [", ", " and ", " or "],
  fa: ["، ", " و ", " یا "],
  zh: ["、", "和", "或"],
  ru: [", ", " и ", " или "],
  ar: ["، ", " و", " أو "],
  tr: [", ", " ve ", " veya "],
  ur: ["، ", " اور ", " یا "],
  my: ["၊ ", " နှင့် ", " သို့မဟုတ် "],
  tk: [", ", " we ", " ýa-da "],
};

/** Names joined as a sentence does: "A, B and C", «الف، ب یا ج» (List in internal/i18n/text.go). */
export function joinList(l: Lang, names: string[], or = false): string {
  if (names.length < 2) return names.join("");
  const [comma, and, either] = listJoins[l] ?? listJoins.en;
  return names.slice(0, -1).join(comma) + (or ? either : and) + names[names.length - 1];
}

/** The language's semicolon with the space after it (Semicolon in internal/i18n/text.go). */
export const semicolon = (l: Lang) => (l === "zh" ? "；" : l === "fa" || l === "ar" || l === "ur" ? "؛ " : "; ");

/** The weekday a week starts on (0 = Sunday): Saturday in Persian and Arabic, Sunday in Burmese, Monday elsewhere. */
export const weekStart = (l: Lang) => (l === "fa" || l === "ar" ? 6 : l === "my" ? 0 : 1);

/** The percent sign's place: before the number in Turkish, after it (with a space in Russian and Turkmen) elsewhere. */
export function percentParts(l: Lang): { pre: string; post: string } {
  switch (l) {
    case "fa":
      return { pre: "", post: "٪" };
    case "ar":
      return { pre: "", post: "٪\u061c" };
    case "tr":
      return { pre: "%", post: "" };
    case "ru":
    case "tk":
      return { pre: "", post: "\u00a0%" };
  }
  return { pre: "", post: "%" };
}

/** Every IANA time zone this browser knows ("Asia/Tehran"…), or a short list on an old one. */
export function timeZones(): string[] {
  try {
    const all = (Intl as any).supportedValuesOf?.("timeZone") as string[] | undefined;
    if (all?.length) return all;
  } catch {}
  return ["UTC", "Asia/Tehran", "Asia/Shanghai", "Europe/Moscow", "Europe/Istanbul", "Asia/Riyadh", "Asia/Dubai", "Africa/Cairo", "Asia/Baghdad", "Asia/Karachi", "Asia/Yangon", "Asia/Ashgabat", "Europe/London", "America/New_York"];
}
