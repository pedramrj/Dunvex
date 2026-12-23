import { useEffect, useState } from "react";
import { ArrowRightLeft, Gauge, Globe2, RefreshCw, RotateCcw, ShieldAlert, ShieldCheck, ShieldOff, TriangleAlert } from "lucide-react";
import type { IranResult, IranView, OoniRow, Wear } from "../lib/api";
import { ago, bytes, cx, date } from "../lib/format";
import { given } from "../lib/digits";
import { useI18n, type Key } from "../lib/i18n";
import { isBlocked, type IranSummary, type SignalsSave } from "../lib/iran";
import { countryList, countryName, useRegions } from "../lib/regions";
import { Badge, Button, ConfirmButton, Dot, Input, Label, Meter, Panel, Select, Toggle } from "./ui";
import { Flag } from "./Flag";

const stageKey: Record<string, Key> = { tcp: "iranStageTcp", tls: "iranStageTls", after: "iranStageAfter" };

/** The country a result or relay is seen from: its own, else the panel's default. */
function useCountry(enabled = true) {
  const { lang } = useI18n();
  const regions = useRegions(enabled);
  const fallback = regions?.default ?? "IR";
  return {
    regions,
    code: (cc?: string) => cc || fallback,
    name: (cc?: string) => countryName(cc || fallback, lang, regions),
  };
}

/** Where the check runs from, in words: the one country the relays stand in, or several. */
export function useCheckWords(view: IranView | null | undefined, enabled = true) {
  const { t } = useI18n();
  const c = useCountry(enabled);
  const where = view?.countries?.length ? view.countries : c.regions?.served ?? [c.code()];
  const one = where.length === 1 ? c.name(where[0]) : "";
  return {
    one, // the one country's name, "" for several
    seen: one ? t("rgSeenFrom").replace("{country}", one) : t("rgSeenFromMany"),
    check: one ? t("rgCheckFrom").replace("{country}", one) : t("rgCheckMany"),
    inside: one ? t("rgQFrom").replace("{country}", one) : t("rgQFromMany"),
    noRelay: t("rgQNoRelay").replace("{country}", one || c.name()),
  };
}

/** What the relays inside the served countries found for one protocol (its worst copy). */
export function IranBadge({ s }: { s: IranSummary }) {
  const { t, lang, n, sep } = useI18n();
  const c = useCountry();
  const where = c.name(s.country);
  const via = t("iranViaRelay").replace("{relay}", s.relay);
  if (s.state === "ok")
    return <span title={via}><Badge color="var(--ok)" icon={<ShieldCheck className="size-3" />}>{t("rgOpenFrom").replace("{country}", where)}</Badge></span>;
  if (s.state === "down")
    return <span title={`${via}${sep}${where}`}><Badge color="var(--warn)" icon={<ShieldOff className="size-3" />}>{t("iranDown")}</Badge></span>;
  const why = s.stage ? t(stageKey[s.stage]) : "";
  return (
    <span title={`${via}${why ? sep + why : ""}`} className="max-w-full">
      <Badge wrap color="var(--color-bad)" icon={<ShieldAlert className="size-3 shrink-0" />}>
        <span>
          {t("rgBlockedFromSince").replace("{country}", where).replace("{ago}", ago(s.since, lang))}
          {s.total > 1 && <span className="num whitespace-nowrap">{sep}{n(s.blocked)}/{n(s.total)}</span>}
        </span>
      </Badge>
    </span>
  );
}

/** The reason a blocked result gives, in the panel's words. */
export function iranWhy(r: IranResult, t: (k: Key) => string): string {
  return r.stage && stageKey[r.stage] ? t(stageKey[r.stage]) : r.error ?? "";
}

/** The check from the served countries: the relays, their last round, the schedule, OONI's view. */
export function IranPanel({ view, busy, owner, onCheck, onSave }: {
  view: IranView;
  busy: boolean;
  owner: boolean;
  onCheck: () => Promise<unknown>;
  onSave: (b: SignalsSave) => Promise<unknown>;
}) {
  const { t, lang, n } = useI18n();
  const c = useCountry();
  const [err, setErr] = useState("");
  const [gb, setGb] = useState(String(view.wearGB));
  const [days, setDays] = useState(String(view.wearDays));
  useEffect(() => { setGb(String(view.wearGB)); setDays(String(view.wearDays)); }, [view.wearGB, view.wearDays]);
  const every = (m: number) => (m === 0 ? t("iranOff") : m % 60 === 0 ? t("iranEveryHour", m / 60).replace("{n}", n(m / 60)) : t("iranEveryMin", m).replace("{n}", n(m)));
  const run = (p: Promise<unknown>) => { setErr(""); p.catch((e) => setErr(e.message)); };
  const thresholdChanged = gb !== String(view.wearGB) || days !== String(view.wearDays);
  const wearGB = given(gb), wearDays = given(days);
  // the relays' countries; with none yet, the countries served
  const where = view.countries?.length ? view.countries : c.regions?.served ?? [c.code()];
  const one = where.length === 1 ? c.name(where[0]) : "";
  const ooniOn = !!view.ooni?.on;
  const canCheck = view.relays.length > 0 && view.every > 0;

  return (
    <Panel className="rack-mod" title={<span className="inline-flex items-center gap-2"><ShieldCheck className="size-4 text-primary2" />{one ? t("rgSeenFrom").replace("{country}", one) : t("rgSeenFromMany")}</span>}
      action={(canCheck || ooniOn) && (
        <Button size="sm" icon={<RefreshCw className={cx("size-3.5", busy && "animate-spin")} />} disabled={busy} onClick={() => run(onCheck())}>
          {busy ? t("rgChecking") : one ? t("rgCheckFrom").replace("{country}", one) : t("rgCheckMany")}
        </Button>
      )}>
      <p className="text-[12.5px] text-ink3 leading-relaxed mb-4 max-w-3xl">{t("iranIntro")}</p>
      {view.relays.length === 0 ? (
        <p className="text-[13px] text-ink2 rounded-xl border border-dashed border-hair px-3 py-3">{t("rgNoRelay").replace("{country}", countryList(where, lang, c.regions, true))}</p>
      ) : (
        <ul className="flex flex-col gap-2">
          {view.relays.map((r) => (
            <li key={r.id} className="flex flex-wrap items-center gap-x-3 gap-y-1.5 rounded-xl border border-hair bg-fg/[.02] px-3 py-2.5 text-[12.5px]">
              <ArrowRightLeft className="size-4 text-violet shrink-0" />
              <bdi dir="ltr" className="font-semibold">{r.name}</bdi>
              <span className="inline-flex items-center gap-1.5 text-ink2"><Flag cc={c.code(r.country)} />{c.name(r.country)}</span>
              <Dot color={r.online ? "var(--ok)" : "var(--bad)"} size={6} pulse={r.running} />
              {r.at ? (
                <>
                  <span className="text-ink3">{t("iranLast").replace("{ago}", ago(r.at, lang))}</span>
                  {!r.cut && <Badge color={r.blocked ? "var(--color-bad)" : "var(--ok)"}>{t("iranRelayLine").replace("{ok}", n(r.ok)).replace("{n}", n(r.tested))}</Badge>}
                </>
              ) : <span className="text-ink3">{t("rgNotYet").replace("{country}", c.name(r.country))}</span>}
              {r.needsUpdate && <span className="basis-full text-warn inline-flex items-center gap-1.5"><TriangleAlert className="size-3.5" />{t("iranNeedsUpdate")}</span>}
              {r.cut && <span className="basis-full text-warn inline-flex items-start gap-1.5"><TriangleAlert className="size-3.5 shrink-0 mt-0.5" />{t("iranCut")}</span>}
            </li>
          ))}
        </ul>
      )}
      {view.ooni && (owner || ooniOn) && <OoniBlock view={view} owner={owner} onSave={(b) => run(onSave(b))} />}
      {owner && (
        <div className="mt-4 pt-4 border-t border-hair flex flex-wrap gap-x-8 gap-y-4 items-end">
          <label className="w-[230px] max-w-full">
            <Label>{t("iranSchedule")}</Label>
            <Select value={String(view.every)} onChange={(v) => run(onSave({ every: +v }))}
              options={[0, 10, 30, 60, 180, 360].map((m) => ({ value: String(m), label: every(m) }))} />
          </label>
          <div>
            <Label>{t("wearTitle")} · {t("wearThreshold")}</Label>
            <div className="flex flex-wrap items-center gap-2 text-[12.5px] text-ink2">
              <span className="w-24"><Input type="number" min={1} inputMode="numeric" value={gb} onChange={(e) => setGb(e.target.value)} dir="ltr" aria-label={t("wearGB")} /></span>
              <span>{t("wearGB")}</span>
              <span className="w-20"><Input type="number" min={1} inputMode="numeric" value={days} onChange={(e) => setDays(e.target.value)} dir="ltr" aria-label={t("wearDays")} /></span>
              <span>{t("wearDays", wearDays ?? 0)}</span>
              {thresholdChanged && <Button size="sm" variant="primary" disabled={wearGB === null || wearDays === null} onClick={() => wearGB !== null && wearDays !== null && run(onSave({ wearGB, wearDays }))}>{t("save")}</Button>}
            </div>
          </div>
        </div>
      )}
      {err && <p className="mt-3 text-[12.5px] text-bad">{err}</p>}
    </Panel>
  );
}

const ooniColor: Record<OoniRow["status"], string> = { blocked: "var(--color-bad)", some: "var(--warn)", ok: "var(--ok)", none: "var(--color-ink3)" };

/** OONI's public measurements of the configs' names, by served country (opt-in: CC BY-NC-SA 4.0). */
function OoniBlock({ view, owner, onSave }: { view: IranView; owner: boolean; onSave: (b: SignalsSave) => void }) {
  const { t, lang, n } = useI18n();
  const c = useCountry();
  const o = view.ooni!;
  const byCountry = new Map<string, OoniRow[]>();
  for (const r of o.rows) byCountry.set(r.cc, [...(byCountry.get(r.cc) ?? []), r]);
  return (
    <div className="mt-4 pt-4 border-t border-hair">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 mb-2">
        <Globe2 className="size-4 text-primary2" />
        <span className="font-semibold text-[13px]">{t("rgOoniTitle")}</span>
        {o.running && <span className="text-[12px] text-ink3 inline-flex items-center gap-1.5"><Dot color="var(--warn)" size={6} pulse />{t("rgOoniRunning")}</span>}
        {!o.running && o.at > 0 && o.on && <span className="text-[12px] text-ink3">{t("rgOoniAt").replace("{since}", o.since).replace("{ago}", ago(o.at, lang))}</span>}
      </div>
      <p className="text-[12.5px] text-ink3 leading-relaxed max-w-3xl">{t("rgOoniIntro")}</p>
      {owner && (
        <div className="mt-3"><Toggle checked={o.on} onChange={(v) => onSave({ ooni: v })} label={t("rgOoniOn")} hint={t("rgOoniOnHint")} /></div>
      )}
      <p className="mt-2 text-[11.5px] text-ink3 leading-relaxed max-w-3xl">{t("rgOoniLicense")}</p>
      {o.on && o.error && <p className="mt-2 text-[12.5px] text-warn">{o.error}</p>}
      {o.on && !o.error && o.rows.length === 0 && !o.running && <p className="mt-2 text-[12.5px] text-ink3">{t("rgOoniEmpty")}</p>}
      {o.on && byCountry.size > 0 && (
        <div className="mt-3 grid grid-cols-1 gap-3 md:grid-cols-2">
          {[...byCountry.entries()].map(([cc, rows]) => (
            <div key={cc} className="rounded-xl border border-hair bg-fg/[.02] px-3 py-2.5">
              <div className="flex items-center gap-1.5 text-[12.5px] font-semibold mb-1.5"><Flag cc={cc} />{c.name(cc)}</div>
              <ul className="flex flex-col gap-1">
                {rows.map((r) => {
                  const usable = r.measured - r.failure;
                  const bad = r.anomaly + r.confirmed;
                  const line = t(bad === 1 ? "rgOoniLine1" : "rgOoniLine").replace("{bad}", n(bad)).replace("{n}", n(usable));
                  return (
                    <li key={r.name} className="flex items-center gap-2 text-[12px]" title={r.status === "none" ? undefined : line}>
                      <bdi dir="ltr" className="mono truncate min-w-0 flex-1 sensitive">{r.name}</bdi>
                      <Badge color={ooniColor[r.status]}>{t(`rgOoni_${r.status}` as Key)}</Badge>
                      {r.status !== "none" && <span className="num text-ink3 shrink-0">{n(r.anomaly + r.confirmed)}/{n(usable)}</span>}
                    </li>
                  );
                })}
              </ul>
            </div>
          ))}
        </div>
      )}
      {o.on && byCountry.size > 0 && <p className="mt-2 text-[11px] text-ink3">{t("rgOoniCredit")}</p>}
    </div>
  );
}

/** One server's IP wear against the threshold, with the hint to move users. */
export function WearBox({ w, gb, days, owner, onReset }: { w?: Wear; gb: number; days: number; owner: boolean; onReset: (id: number) => Promise<unknown> }) {
  const { t, lang, n, sep } = useI18n();
  const c = useCountry();
  if (!w) return null;
  const color = w.level === "past" ? "var(--bad)" : w.level === "worn" ? "var(--warn)" : "var(--ok)";
  const line = t("wearLine", days)
    .replace("{gb}", n(w.bytes / 2 ** 30, 1)).replace("{max}", n(gb))
    .replace("{d}", n(w.days, 1)).replace("{days}", n(days));
  // what it carried for users in each country (a whole fortnight's share)
  const shares = Object.entries(w.byCountry ?? {}).filter(([, b]) => b > 0).sort((a, b) => b[1] - a[1]);
  return (
    <div className="mb-5 rounded-xl border border-hair bg-fg/[.02] px-3.5 py-3">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 mb-2 text-[12.5px]">
        <Gauge className="size-4 shrink-0" style={{ color }} />
        <span className="font-semibold">{t("wearTitle")}</span>
        <bdi dir="ltr" className="mono sensitive text-ink2">{w.ip}</bdi>
        <span className="num text-ink2">{line}</span>
        <span className="text-ink3">{t("wearSince").replace("{date}", date(w.since, lang))}</span>
        {owner && (
          <span className="ms-auto">
            <ConfirmButton icon={<RotateCcw className="size-3.5" />} title={t("wearReset")} body={t("wearResetBody")} onConfirm={() => { onReset(w.serverId).catch(() => {}); }}>{t("wearReset")}</ConfirmButton>
          </span>
        )}
      </div>
      <Meter value={Math.min(w.pct, 100)} max={100} />
      {w.level !== "fresh" && (
        <p className={cx("mt-2 text-[12px] leading-relaxed", w.level === "past" ? "text-bad" : "text-warn")}>
          {w.level === "past" ? t("wearPast", days).replace("{gb}", n(gb)).replace("{days}", n(days)) : t("wearWorn")}
        </p>
      )}
      <div className="mt-1.5 flex flex-col gap-0.5 text-[11.5px] text-ink3">
        {shares.length > 1 && (
          <span className="inline-flex flex-wrap items-center gap-x-1">
            {t("rgWearFor").split("{list}")[0]}
            {shares.map(([cc, b], i) => (
              <span key={cc} className="inline-flex items-center gap-1">{i > 0 && sep}<Flag cc={cc} />{c.name(cc)} <span className="num">{bytes(b, lang)}</span></span>
            ))}
          </span>
        )}
        {w.partial && <span>{t("wearPartial").replace("{date}", date(w.since, lang))}</span>}
        {!w.reality && <span>{t("wearNoReality")}</span>}
        {w.prevIp && <span>{t("wearPrev").replace("{ip}", w.prevIp).replace("{gb}", bytes(w.prevBytes ?? 0, lang))}</span>}
      </div>
    </div>
  );
}

/** The configs of one server the relays find blocked from the served countries. */
export function BlockedFromIran({ results, server }: { results: IranResult[]; server: string }) {
  const { t, lang, n, sep } = useI18n();
  const c = useCountry();
  const mine = results.filter((r) => (r.server ?? "") === server && isBlocked(r.status));
  if (!mine.length) return null;
  const countries = [...new Set(mine.map((r) => c.code(r.country)))];
  const configs = new Set(mine.map((r) => r.inboundId)).size;
  return (
    <div className="mb-5 rounded-xl border border-bad/30 bg-bad/[.06] px-3.5 py-3 text-[12.5px]">
      <div className="flex items-center gap-2 font-semibold text-bad mb-1.5"><ShieldAlert className="size-4" />
        {t(configs === 1 ? "rgServerBlocked1" : "rgServerBlocked").replace("{n}", n(configs)).replace("{country}", countryList(countries, lang, c.regions))}</div>
      <ul className="flex flex-col gap-1">
        {mine.map((r) => (
          <li key={`${r.relayId}-${r.inboundId}-${r.addr}-${r.sni ?? ""}`} className="flex flex-wrap gap-x-2">
            <bdi dir="ltr" className="font-medium">{r.name}</bdi>
            <span className="text-ink3">{t("rgBlockedFromSince").replace("{country}", c.name(r.country)).replace("{ago}", ago(r.since, lang))}{sep}{iranWhy(r, t)}{sep}{t("iranViaRelay").replace("{relay}", r.relay)}</span>
          </li>
        ))}
      </ul>
      <p className="mt-2 text-[12px] text-ink2 leading-relaxed">{t("iranMoveHint")}</p>
    </div>
  );
}
