import { currentCalendar } from "./format";
import { calendarFor, dateTag, type Lang } from "./langs";

/** A stretch of time to look at: all of it, today, the last 7 or 30 days, or
 * one calendar month (0 = this month, -1 = the one before …). */
export interface Period {
  mode: "all" | "today" | "7d" | "30d" | "month";
  month: number;
}

const dayFormats = new Map<string, Intl.DateTimeFormat>();

/** The day of the month in the calendar the reader uses (Persian months in Persian, Hijri ones in Arabic if chosen). */
function dayOfMonth(d: Date, lang: Lang): number {
  const cal = calendarFor(lang, currentCalendar());
  if (cal === "gregory") return d.getDate();
  let f = dayFormats.get(cal);
  if (!f) dayFormats.set(cal, (f = new Intl.DateTimeFormat("en-u-ca-" + cal + "-nu-latn", { day: "numeric" })));
  return Number(f.format(d));
}

/** Local midnight of the first day of d's month. */
function monthStart(d: Date, lang: Lang): Date {
  const x = new Date(d.getFullYear(), d.getMonth(), d.getDate());
  for (let i = 0; i < 32 && dayOfMonth(x, lang) !== 1; i++) x.setDate(x.getDate() - 1);
  return x;
}

/** [from, to) of a calendar month counted from this one. */
export function monthRange(offset: number, lang: Lang): { from: Date; to: Date } {
  let start = monthStart(new Date(), lang);
  for (let i = 0; i > offset; i--) {
    const p = new Date(start);
    p.setDate(p.getDate() - 1);
    start = monthStart(p, lang);
  }
  for (let i = 0; i < offset; i++) {
    const n = new Date(start);
    n.setDate(n.getDate() + 32);
    start = monthStart(n, lang);
  }
  const next = new Date(start);
  next.setDate(next.getDate() + 32);
  return { from: start, to: monthStart(next, lang) };
}

/** "آبان ۱۴۰۵" / "November 2026" */
export function monthLabel(d: Date, lang: Lang): string {
  // the periods run on this device's clock, so their names do too
  return new Intl.DateTimeFormat(dateTag(lang, currentCalendar()), { year: "numeric", month: "long" }).format(d);
}

/** The Unix-second bounds of a period (none for all of time). */
export function periodBounds(p: Period, lang: Lang): { from?: number; to?: number } {
  const s = (d: Date) => Math.floor(d.getTime() / 1000);
  const now = new Date();
  const midnight = new Date(now.getFullYear(), now.getMonth(), now.getDate());
  const daysBack = (n: number) => { const d = new Date(midnight); d.setDate(d.getDate() - n); return s(d); };
  switch (p.mode) {
    case "today": return { from: s(midnight) };
    case "7d": return { from: daysBack(6) };
    case "30d": return { from: daysBack(29) };
    case "month": { const r = monthRange(p.month, lang); return { from: s(r.from), to: s(r.to) }; }
    default: return {};
  }
}
