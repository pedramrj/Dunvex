import { useEffect, useState } from "react";
import { api } from "./api";
import { regionName } from "./format";
import type { Lang } from "./i18n";
import { joinList } from "./langs";

/** One country's profile (internal/regions, docs/COUNTRIES.md) as GET /regions gives it. */
export interface RegionProfile {
  code: string;
  name: string;
  nameFa: string;
  /** Its name in every language of the panel (lib/langs.ts), by code. */
  names?: Partial<Record<Lang, string>>;
  updated: string; // the newest finding behind it (YYYY-MM-DD)
  techniques: string[];
  shutdowns: string[];
  prefer: string[];
  avoid: string[];
  cdn: "good" | "mixed" | "poor";
  camouflage: string[];
  snis: string[] | null;
  sites: string[];
  suffixes: string[];
  ip: string;
  dns?: string[];
  foreign: string[];
  domestic: string[];
  tld: string;
  icp?: boolean;
  note: string;
  noteFa: string;
  legal: string;
  legalFa: string;
  flag: string;
  served: boolean;
  users: number;
  relays: number;
}

export interface RegionsView {
  served: string[];
  default: string;
  tags: Record<string, string>;
  countries: RegionProfile[];
  unserved: Record<string, number>; // users seen this week in countries with a profile the panel does not serve
}

/** Where a user's country came from. */
export type RegionFrom = "user" | "tag" | "detected" | "seen" | "default";

// one copy for the whole panel: the pages that name countries share it
let cache: RegionsView | null = null;
let pending: Promise<RegionsView> | null = null;
const subs = new Set<(v: RegionsView) => void>();
const publish = (v: RegionsView) => { cache = v; subs.forEach((f) => f(v)); };

/** GET /regions, once unless forced (admins and the owner only). */
export function loadRegions(force = false): Promise<RegionsView> {
  if (cache && !force) return Promise.resolve(cache);
  if (!pending || force) pending = api<RegionsView>("regions").then((v) => { publish(v); return v; }).finally(() => { pending = null; });
  return pending;
}

/** PUT /regions: the countries served, the default and the per-tag countries. */
export function saveRegions(body: { served?: string[]; default?: string; tags?: Record<string, string> }): Promise<RegionsView> {
  return api<RegionsView>("regions", { method: "PUT", body }).then((v) => { publish(v); return v; });
}

/** The panel's countries, or null while they load (or for a role that cannot read them). */
export function useRegions(enabled = true): RegionsView | null {
  const [v, setV] = useState<RegionsView | null>(cache);
  useEffect(() => {
    if (!enabled) return;
    subs.add(setV);
    loadRegions().catch(() => {});
    return () => { subs.delete(setV); };
  }, [enabled]);
  return enabled ? v : null;
}

/** A profile's name in the panel's language. */
export const profileName = (p: RegionProfile, lang: Lang): string => p.names?.[lang] || (lang === "fa" ? p.nameFa : p.name);

/** A country's name in the panel's language: its profile's when there is one. */
export function countryName(code: string | undefined, lang: Lang, v?: RegionsView | null): string {
  if (!code) return "";
  const p = v?.countries.find((c) => c.code === code.toUpperCase());
  if (p) return profileName(p, lang);
  return regionName(code, lang);
}

/** The names of several countries, joined for a sentence (with "or" when either will do). */
export function countryList(codes: string[], lang: Lang, v?: RegionsView | null, or = false): string {
  return joinList(lang, codes.map((c) => countryName(c, lang, v)), or);
}

/** The name emergency configs of a relay in country cc start with (internal/server/shutdown.go). */
export const sosPrefix = (cc?: string) => (cc === "IR" ? "🆘 قطعی · " : "🆘 SOS · ");
