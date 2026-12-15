// Settings › Countries: the countries the panel serves, its default, a country
// per user tag, and each country's profile (internal/regions, docs/COUNTRIES.md).
import { useEffect, useState, type ReactNode } from "react";
import { ChevronDown, Globe2, Plus, Scale, Tags as TagsIcon, Trash2, TriangleAlert } from "lucide-react";
import { api, type TagCount, type User } from "../lib/api";
import { cx } from "../lib/format";
import { useI18n, type Key, type Lang } from "../lib/i18n";
import { profileName, saveRegions, useRegions, type RegionProfile, type RegionsView } from "../lib/regions";
import { Badge, Button, IconButton, Input, Label, Panel, Select, Skeleton, useToast } from "./ui";
import { Flag } from "./Flag";

// A profile's note and legal line are in English and Persian only (docs/COUNTRIES.md):
// another language shows the English, marked as English so it reads left to right.
const inEnglish = (lang: Lang) => (lang === "fa" || lang === "en" ? {} : { lang: "en", dir: "ltr" as const });

export function CountriesTab() {
  const { t, lang, n } = useI18n();
  const toast = useToast();
  const regions = useRegions();
  const [open, setOpen] = useState("");
  const [busy, setBusy] = useState("");
  if (!regions) return <Skeleton className="h-64" />;
  const served = regions.served;
  const nameOf = (p: RegionProfile) => profileName(p, lang);
  const run = (what: string, body: Parameters<typeof saveRegions>[0]) => {
    setBusy(what);
    return saveRegions(body).then(() => toast(t("saved"))).catch((e) => toast(e.message, "error")).finally(() => setBusy(""));
  };
  // served ones first, in the panel's order, then the rest
  const list = [...regions.countries.filter((p) => p.served), ...regions.countries.filter((p) => !p.served)];
  const unserved = Object.entries(regions.unserved ?? {}).sort((a, b) => b[1] - a[1]);

  return (
    <>
      {unserved.map(([cc, count]) => {
        const p = regions.countries.find((x) => x.code === cc);
        if (!p) return null;
        return (
          <div key={cc} className="flex flex-wrap items-center gap-3 rounded-2xl border border-warn/40 bg-warn/[.08] px-4 py-3 text-[13px]">
            <TriangleAlert className="size-5 text-warn shrink-0" />
            <span className="flex-1 min-w-0 leading-6"><Flag cc={cc} className="me-1.5" />{t(count === 1 ? "rgUnserved1" : "rgUnserved").replace("{n}", n(count)).replace("{country}", nameOf(p))}</span>
            <Button size="sm" variant="primary" loading={busy === "serve" + cc} onClick={() => run("serve" + cc, { served: [...served, cc] })}>{t("rgServe")}</Button>
          </div>
        );
      })}
      <Panel icon={<Globe2 className="size-4" />} title={t("rgTitle")}
        sub={<span className="inline-flex flex-wrap items-center gap-1.5">{served.map((cc) => <Flag key={cc} cc={cc} />)}</span>}>
        <p className="text-[12.5px] text-ink3 leading-relaxed mb-4 max-w-3xl">{t("rgIntro")}</p>
        <ul className="flex flex-col gap-2">
          {list.map((p) => {
            const isDefault = p.code === regions.default;
            const expanded = open === p.code;
            return (
              <li key={p.code} className={cx("rounded-xl border px-3 py-2.5 flex flex-wrap items-center gap-x-3", p.served ? "border-hair2 bg-fg/[.03]" : "border-hair")}>
                <div className="flex flex-wrap items-center gap-x-3 gap-y-1 min-w-0 flex-1 text-[13px]">
                  <Flag cc={p.code} className="me-0" />
                  <span className="font-semibold">{nameOf(p)}</span>
                  {p.served && <Badge color="var(--ok)">{t("rgServed")}</Badge>}
                  {isDefault && <Badge color="var(--color-primary2)">{t("rgDefault")}</Badge>}
                  {p.users > 0 && <span className="text-ink3 num">{t(p.users === 1 ? "rgUsers1" : "rgUsers").replace("{n}", n(p.users))}</span>}
                  {p.relays > 0 && <span className="text-ink3 num">{t(p.relays === 1 ? "rgRelays1" : "rgRelays").replace("{n}", n(p.relays))}</span>}
                </div>
                {/* on a phone the arrow stays beside the name and the buttons go under the note, in the same place on every card */}
                {!isDefault && (
                  <span className="flex gap-1.5 max-sm:order-2 max-sm:basis-full max-sm:mt-2.5">
                    {p.served ? (
                      <>
                        <Button size="sm" className="max-sm:grow max-sm:h-10" loading={busy === "def" + p.code} onClick={() => run("def" + p.code, { default: p.code })}>{t("rgMakeDefault")}</Button>
                        {served.length > 1 && <Button size="sm" className="max-sm:grow max-sm:h-10" loading={busy === "stop" + p.code} onClick={() => run("stop" + p.code, { served: served.filter((c) => c !== p.code) })}>{t("rgStop")}</Button>}
                      </>
                    ) : (
                      <Button size="sm" variant="soft" className="max-sm:grow max-sm:h-10" loading={busy === "serve" + p.code} onClick={() => run("serve" + p.code, { served: [...served, p.code] })}>{t("rgServe")}</Button>
                    )}
                  </span>
                )}
                <Button size="sm" className="max-sm:self-start" icon={<ChevronDown className={cx("size-3.5 transition-transform", expanded && "rotate-180")} />}
                  aria-expanded={expanded} onClick={() => setOpen(expanded ? "" : p.code)}><span className="max-sm:sr-only">{t("rgDetails")}</span></Button>
                <p className="basis-full mt-1.5 max-sm:order-1 text-[12.5px] text-ink2 leading-relaxed" {...inEnglish(lang)}>{lang === "fa" ? p.noteFa : p.note}</p>
                {expanded && <div className="basis-full min-w-0 max-sm:order-3"><ProfileDetails p={p} /></div>}
              </li>
            );
          })}
        </ul>
        <p className="mt-3 text-[12px] text-ink3">{t("rgDefaultHint")}</p>
      </Panel>
      <TagCountries />
    </>
  );
}

/** One country's profile: what the censor does and what the panel does for users there. */
function ProfileDetails({ p }: { p: RegionProfile }) {
  const { t, lang } = useI18n();
  const chips = (items: string[], prefix?: string) =>
    items.length ? (
      <span className="flex flex-wrap gap-1.5">
        {items.map((x) => (
          <span key={x} className="rounded-lg border border-hair bg-fg/[.03] px-2 py-0.5 text-[12px]">
            {prefix ? t(`${prefix}${x}` as Key) : <bdi dir="ltr" className="mono">{x.replace(/^group:/, "")}</bdi>}
          </span>
        ))}
      </span>
    ) : <span className="text-ink3">{t("rgNone")}</span>;
  const row = (label: Key, body: ReactNode) => (
    <div className="grid sm:grid-cols-[170px_1fr] gap-x-4 gap-y-1 py-2 border-t border-hair first:border-t-0">
      <span className="text-[12px] text-ink3">{t(label)}</span>
      <div className="text-[12.5px] min-w-0">{body}</div>
    </div>
  );
  const direct = [...p.suffixes.map((s) => "." + s), ...p.sites.map((s) => "geosite:" + s), ...(p.ip ? ["geoip:" + p.ip] : [])];
  return (
    <div className="mt-3 rounded-xl border border-hair bg-fg/[.02] px-3 py-1">
      {row("rgTechniques", chips(p.techniques, "rgTech_"))}
      {row("rgShutdowns", chips(p.shutdowns, "rgTech_"))}
      {row("rgPrefer", chips(p.prefer))}
      {row("rgAvoid", chips(p.avoid))}
      {row("rgCdn", <span>{t(`rgCdn_${p.cdn}` as Key)}</span>)}
      {row("rgCamo", chips(p.camouflage, "rgCamo_"))}
      {!!p.snis?.length && row("rgSnis", chips(p.snis))}
      {row("rgDirect", chips(direct))}
      {!!p.dns?.length && row("rgDns", chips(p.dns))}
      {row("rgLegal", (
        <span className="inline-flex items-start gap-1.5 leading-relaxed text-ink2"><Scale className="size-3.5 shrink-0 mt-1 text-ink3" /><span {...inEnglish(lang)}>{lang === "fa" ? p.legalFa : p.legal}</span></span>
      ))}
      {p.icp && <div className="py-2 border-t border-hair text-[12.5px] text-warn">{t("rgIcp")}</div>}
      <div className="py-2 border-t border-hair text-[11.5px] text-ink3">{t("rgUpdated").replace("{date}", p.updated)} · {t("rgSources")}</div>
    </div>
  );
}

/** A country per user tag: users with the tag are counted there unless one is set for them. */
function TagCountries() {
  const { t, lang } = useI18n();
  const toast = useToast();
  const regions = useRegions();
  const [rows, setRows] = useState<[string, string][] | null>(null);
  const [known, setKnown] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  useEffect(() => { if (regions && rows === null) setRows(Object.entries(regions.tags)); }, [regions, rows]);
  useEffect(() => { api<TagCount[]>("users/tags").then((l) => setKnown(l.map((x) => x.tag))).catch(() => {}); }, []);
  if (!regions || !rows) return null;
  const options = countryOptions(regions, lang, t("rgNotServed"));
  const set = (i: number, k: 0 | 1, v: string) => setRows(rows.map((r, j) => (j === i ? (k === 0 ? [v, r[1]] : [r[0], v]) : r)));
  const save = () => {
    setBusy(true);
    const tags: Record<string, string> = {};
    for (const [tag, cc] of rows) if (tag.trim() && cc) tags[tag.trim()] = cc;
    saveRegions({ tags }).then((v) => { setRows(Object.entries(v.tags)); toast(t("saved")); }).catch((e) => toast(e.message, "error")).finally(() => setBusy(false));
  };
  return (
    <Panel icon={<TagsIcon className="size-4" />} title={t("rgTags")} sub={t("rgTagsHint")}>
      <datalist id="rg-known-tags">{known.map((x) => <option key={x} value={x} />)}</datalist>
      {rows.length === 0 && <p className="text-[13px] text-ink3 mb-3">{t("rgNoTags")}</p>}
      <div className="flex flex-col gap-2">
        {rows.map(([tag, cc], i) => (
          <div key={i} className="grid grid-cols-[1fr_1fr_auto] gap-2 items-end">
            <label><Label>{t("rgTag")}</Label><Input value={tag} list="rg-known-tags" onChange={(e) => set(i, 0, e.target.value)} /></label>
            <label><Label>{t("rgCountry")}</Label><Select value={cc || regions.default} onChange={(v) => set(i, 1, v)} options={options} /></label>
            <IconButton label={t("delete")} tone="danger" onClick={() => setRows(rows.filter((_, j) => j !== i))}><Trash2 className="size-4" /></IconButton>
          </div>
        ))}
      </div>
      <div className="flex flex-wrap justify-between gap-2 pt-4">
        <Button size="sm" icon={<Plus className="size-4" />} onClick={() => setRows([...rows, ["", regions.default]])}>{t("rgTagAdd")}</Button>
        <Button variant="primary" loading={busy} onClick={save}>{t("save")}</Button>
      </div>
    </Panel>
  );
}

/** The countries for a select: the served ones first, then the rest marked as not served (no emoji flags: Windows draws them as letters). */
function countryOptions(v: RegionsView, lang: Lang, notServed: string) {
  const name = (p: RegionProfile) => profileName(p, lang);
  return [
    ...v.countries.filter((p) => p.served).map((p) => ({ value: p.code, label: name(p) })),
    ...v.countries.filter((p) => !p.served).map((p) => ({ value: p.code, label: notServed ? `${name(p)} (${notServed})` : name(p) })),
  ];
}

/** A user's country in the user form: automatic, or one the owner sets. */
export function UserCountryField({ value, onChange, user, regions }: { value: string; onChange: (v: string) => void; user?: User; regions: RegionsView }) {
  const { t, lang } = useI18n();
  const now = user?.country;
  return (
    <div className="mt-3">
      <Label hint={now?.code ? <span className="inline-flex items-center gap-1.5"><Flag cc={now.code} />{t(("rgFrom_" + now.from) as Key)}</span> : undefined}>{t("rgUserCountry")}</Label>
      <Select value={value} onChange={onChange} options={[{ value: "", label: t("rgAuto") }, ...countryOptions(regions, lang, t("rgNotServed"))]} />
      <p className="text-[12px] text-ink3 mt-1.5 leading-relaxed">{t("rgAutoHint")}</p>
    </div>
  );
}

/** A relay's country in the relay form: from its address, or one the owner sets. */
export function RelayCountryField({ value, onChange, region, regions }: { value: string; onChange: (v: string) => void; region?: string; regions: RegionsView }) {
  const { t, lang } = useI18n();
  return (
    <label className="block">
      <Label hint={region ? <span className="inline-flex items-center gap-1.5"><Flag cc={region} />{countryOptions(regions, lang, "").find((o) => o.value === region)?.label ?? region}</span> : undefined}>{t("rgRelayCountry")}</Label>
      <Select value={value} onChange={onChange} options={[{ value: "", label: t("rgRelayAuto") }, ...countryOptions(regions, lang, t("rgNotServed"))]} />
      <span className="block text-[12px] text-ink3 mt-1.5 leading-relaxed">{t("rgRelayCountryHint")}</span>
    </label>
  );
}
