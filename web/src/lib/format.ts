import type { Group, Status } from "./api";
import type { Key } from "./i18n";
import { dateTag, langInfo, numberTag, perSecondOf, unitsOf, type Lang } from "./langs";

// The calendar and time zone the admin chose (set by the I18nProvider), for
// the helpers below that run outside React.
let calendar = "";
let zone = "";
const dtfs = new Map<string, Intl.DateTimeFormat>();
const nfs = new Map<string, Intl.NumberFormat>();

export function setFormatPrefs(cal: string, tz: string) {
  if (cal === calendar && tz === zone) return;
  calendar = cal;
  zone = tz;
  dtfs.clear();
}

/** The admin's time zone, or undefined for this device's own. */
export const timeZone = () => zone || undefined;

/** The calendar dates show in (the provider keeps it to one the language has). */
export const currentCalendar = () => calendar;

/** A date formatter in the language, the admin's calendar and time zone. */
export function dtf(lang: Lang, opts: Intl.DateTimeFormatOptions, plainCalendar = false): Intl.DateTimeFormat {
  const tag = plainCalendar ? numberTag(lang) : dateTag(lang, calendar);
  const key = tag + "|" + zone + "|" + JSON.stringify(opts);
  let f = dtfs.get(key);
  if (!f) {
    f = new Intl.DateTimeFormat(tag, { timeZone: zone || undefined, ...opts });
    dtfs.set(key, f);
  }
  return f;
}

/** A number formatter in the language's digits. */
export function nf(lang: Lang, opts: Intl.NumberFormatOptions = {}): Intl.NumberFormat {
  const key = lang + "|" + JSON.stringify(opts);
  let f = nfs.get(key);
  if (!f) {
    f = new Intl.NumberFormat(numberTag(lang), opts);
    nfs.set(key, f);
  }
  return f;
}

export function bytes(b: number, lang: Lang, digits = 1): string {
  const units = unitsOf(lang);
  if (!b || b < 0) return nf(lang).format(0) + " " + units[0];
  let i = 0;
  let v = b;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  const d = i === 0 ? 0 : v >= 100 ? 0 : digits;
  return nf(lang, { maximumFractionDigits: d }).format(v) + " " + units[i];
}

export function speed(bps: number, lang: Lang): string {
  return bytes(bps, lang) + perSecondOf(lang);
}

export const GB = 1024 ** 3;

export function duration(sec: number, lang: Lang): string {
  const d = Math.floor(sec / 86400);
  const h = Math.floor((sec % 86400) / 3600);
  const m = Math.floor((sec % 3600) / 60);
  const n = nf(lang);
  if (lang === "fa") {
    if (d > 0) return `${n.format(d)} روز ${n.format(h)} ساعت`;
    if (h > 0) return `${n.format(h)} ساعت ${n.format(m)} دقیقه`;
    return `${n.format(m)} دقیقه`;
  }
  if (lang === "en") {
    if (d > 0) return `${d}d ${h}h`;
    if (h > 0) return `${h}h ${m}m`;
    return `${m}m`;
  }
  // the other languages write their own units (CLDR's short ones)
  const u = (unit: string, v: number) => nf(lang, { style: "unit", unit, unitDisplay: "short" }).format(v);
  if (d > 0) return `${u("day", d)} ${u("hour", h)}`;
  if (h > 0) return `${u("hour", h)} ${u("minute", m)}`;
  return u("minute", m);
}

/** "in 2 hours": a time still to come. */
export function until(unix: number, lang: Lang): string {
  const s = Math.max(0, unix - Math.floor(Date.now() / 1000));
  const rtf = new Intl.RelativeTimeFormat(numberTag(lang), { numeric: "auto" });
  if (s < 60) return rtf.format(1, "minute");
  if (s < 3600) return rtf.format(Math.ceil(s / 60), "minute");
  if (s < 86400) return rtf.format(Math.round(s / 3600), "hour");
  return rtf.format(Math.round(s / 86400), "day");
}

/** "never", for a time that has not come yet. */
const neverWord: Record<Lang, string> = {
  fa: "هرگز",
  en: "never",
  zh: "从未",
  ru: "никогда",
  ar: "أبدًا",
  tr: "hiçbir zaman",
  ur: "کبھی نہیں",
  my: "ဘယ်တော့မှ",
  tk: "hiç haçan",
};

export function ago(unix: number, lang: Lang): string {
  if (!unix) return neverWord[lang];
  const s = Math.max(0, Math.floor(Date.now() / 1000) - unix);
  const rtf = new Intl.RelativeTimeFormat(numberTag(lang), { numeric: "auto" });
  if (s < 60) return rtf.format(-s, "second");
  if (s < 3600) return rtf.format(-Math.floor(s / 60), "minute");
  if (s < 86400) return rtf.format(-Math.floor(s / 3600), "hour");
  return rtf.format(-Math.floor(s / 86400), "day");
}

export function dateTime(unix: number, lang: Lang): string {
  if (!unix) return "—";
  return dtf(lang, { year: "numeric", month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", second: "2-digit", hourCycle: "h23" }).format(new Date(unix * 1000));
}

export function date(unix: number, lang: Lang): string {
  if (!unix) return "—";
  return dtf(lang, { year: "numeric", month: "short", day: "numeric" }).format(new Date(unix * 1000));
}

/** "15:04" (or with seconds): a time of day on a 24-hour clock, in the admin's time zone. */
export function clock(at: Date | number, lang: Lang, seconds = false): string {
  const d = typeof at === "number" ? new Date(at * 1000) : at;
  return dtf(lang, seconds ? { hour: "2-digit", minute: "2-digit", second: "2-digit", hourCycle: "h23" } : { hour: "2-digit", minute: "2-digit", hourCycle: "h23" }, true).format(d);
}

/** The language's direction, for a box whose text runs in it. */
export const dirOf = (lang: Lang): "rtl" | "ltr" => (langInfo(lang).rtl ? "rtl" : "ltr");

export const groups: { id: Group; color: string; label: Key }[] = [
  { id: "reality", color: "var(--color-reality)", label: "lineReality" },
  { id: "cdn", color: "var(--color-cdn)", label: "lineCdn" },
  { id: "udp", color: "var(--color-udp)", label: "lineUdp" },
  { id: "classic", color: "var(--color-classic)", label: "lineClassic" },
];

export const groupColor = (g: Group) => groups.find((x) => x.id === g)?.color ?? "var(--color-ink2)";

export const statusMeta: Record<Status, { color: string; key: Key }> = {
  active: { color: "var(--color-online)", key: "active" },
  pending: { color: "var(--color-cdn)", key: "pending" },
  limited: { color: "var(--color-warn)", key: "limited" },
  expired: { color: "var(--color-bad)", key: "expired" },
  disabled: { color: "var(--color-ink3)", key: "disabled" },
  paused: { color: "var(--color-violet)", key: "paused" },
};

export function copyText(text: string): Promise<void> {
  if (navigator.clipboard && window.isSecureContext) return navigator.clipboard.writeText(text);
  const ta = document.createElement("textarea");
  ta.value = text;
  ta.style.position = "fixed";
  ta.style.opacity = "0";
  document.body.appendChild(ta);
  ta.select();
  document.execCommand("copy");
  ta.remove();
  return Promise.resolve();
}

/** A country's name from its ISO code, in the panel's language. */
export function regionName(cc: string, lang: Lang): string {
  try {
    return new Intl.DisplayNames([langInfo(lang).tag], { type: "region" }).of(cc.toUpperCase()) ?? cc;
  } catch {
    return cc;
  }
}

export const cx = (...c: (string | false | null | undefined)[]) => c.filter(Boolean).join(" ");
