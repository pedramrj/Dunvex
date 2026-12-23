// The shop's money in the panel: amounts are whole numbers in a currency's
// smallest unit (a Toman, a Rial, a cent), written here for the reader's
// language. It mirrors internal/billing/money.go.

import { useMemo } from "react";
import { useSession } from "../App";
import { readAmount } from "./digits";
import { useI18n } from "./i18n";
import { numberTag, type Lang } from "./langs";

export interface Currency {
  code: string;
  symbol?: string;
  decimals: number;
  custom?: boolean;
}

/** What GET /me says about the shop's money. */
export interface MoneyInfo {
  /** the shop's own currency: plan prices, wallets, totals */
  base: string;
  /** the ones buyers can pay in, its own first */
  currencies: string[];
  /** the ones the owner added */
  custom: Currency[];
  /** an older panel's own name for its money («تومان») */
  label?: string;
}

/** The currencies every panel knows (more can be added in the shop settings). */
export const BUILTIN: Currency[] = [
  { code: "IRT", decimals: 0 },
  { code: "IRR", decimals: 0 },
  { code: "USD", symbol: "$", decimals: 2 },
  { code: "USDT", symbol: "USDT", decimals: 2 },
  { code: "RUB", symbol: "₽", decimals: 2 },
  { code: "CNY", symbol: "¥", decimals: 2 },
  { code: "TRY", symbol: "₺", decimals: 2 },
  { code: "AED", symbol: "AED", decimals: 2 },
  { code: "PKR", symbol: "Rs", decimals: 2 },
];

// currencies written as a word after the amount (English for a language not listed)
const WORDS: Record<string, Partial<Record<Lang, string>>> = {
  IRT: { fa: "تومان", en: "Toman", zh: "托曼", ru: "томан", ar: "تومان", tr: "Tümen", ur: "تومان", my: "တိုမန်", tk: "tümen" },
  IRR: { fa: "ریال", en: "Rial", zh: "里亚尔", ru: "риал", ar: "ريال", tr: "Riyal", ur: "ریال", my: "ရီယာလ်", tk: "riýal" },
  USDT: { en: "USDT" },
  AED: { ar: "د.إ.‏", en: "AED" },
  PKR: { ur: "روپے", en: "Rs" },
};

export const FALLBACK_MONEY: MoneyInfo = { base: "IRT", currencies: ["IRT"], custom: [] };

/** A currency of the shop by its code (the shop's own when code is empty). */
export function currencyOf(code: string | undefined, info: MoneyInfo): Currency {
  const c = (code || info.base).toUpperCase();
  const own = info.custom.find((x) => x.code === c);
  if (own) return { ...own, custom: true };
  return BUILTIN.find((x) => x.code === c) ?? { code: c, symbol: c, decimals: 0 };
}

/** The currency's name after an amount: «تومان», "USD", or the owner's own label. */
export function currencyLabel(c: Currency, lang: Lang, info?: MoneyInfo): string {
  if (c.code === "IRT" && lang === "fa" && info?.label) return info.label;
  const w = WORDS[c.code];
  if (w) return w[lang] || w.en || c.code;
  if (c.custom && c.symbol) return c.symbol;
  return c.code;
}

/** An amount's number in the currency's decimals and the reader's digits: «۱۵۰٬۰۰۰», "5.50". */
export function amountText(v: number, c: Currency, lang: Lang): string {
  const div = 10 ** c.decimals;
  const whole = v % div === 0;
  return new Intl.NumberFormat(numberTag(lang), {
    minimumFractionDigits: whole ? 0 : c.decimals,
    maximumFractionDigits: c.decimals,
  }).format(v / div);
}

/** An amount for a file: no grouping, a dot before the decimals ("150000", "5.50"). */
export const plainAmount = (v: number, c: Currency) => (c.decimals ? (v / 10 ** c.decimals).toFixed(c.decimals) : String(v));

/** An amount for an input field, in Latin digits: 150000 → "150000", 550 → "5.50". Without grouping: who deletes a zero of "150,000" would leave "150,00". */
export function inputText(v: number, c: Currency): string {
  if (!v) return "";
  const div = 10 ** c.decimals;
  return (v / div).toLocaleString("en-US", { useGrouping: false, minimumFractionDigits: v % div ? c.decimals : 0, maximumFractionDigits: c.decimals });
}

/**
 * What someone typed, in the currency's smallest unit: "5.5" → 550 (any digits, either decimal mark), 0 for an
 * empty field. null for what is no amount, which must not be sent: the server would read it as 0. A negative one
 * is none either, unless the field takes them (signed).
 */
export function parseAmount(text: string, c: Currency, signed = false): number | null {
  const v = readAmount(text, c.decimals);
  return v !== null && v < 0 && !signed ? null : v;
}

/** The shop's money in the reader's language, for components. */
export function useMoney() {
  const { me } = useSession();
  const { lang } = useI18n();
  const info = (me as { money?: MoneyInfo }).money ?? FALLBACK_MONEY;
  return useMemo(() => {
    const cur = (code?: string) => currencyOf(code, info);
    return {
      info,
      base: info.base,
      cur,
      /** the number alone: «۱۵۰٬۰۰۰», "5.50" */
      amount: (v: number, code?: string) => amountText(v, cur(code), lang),
      /** the currency's name: «تومان», "USD" */
      label: (code?: string) => currencyLabel(cur(code), lang, info),
      /** both: «۱۵۰٬۰۰۰ تومان», "5.50 USD" */
      fmt: (v: number, code?: string) => amountText(v, cur(code), lang) + " " + currencyLabel(cur(code), lang, info),
    };
  }, [info, lang]);
}
