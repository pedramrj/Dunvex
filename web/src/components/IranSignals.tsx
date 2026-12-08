import { useEffect, useState } from "react";
import { ArrowRightLeft, Gauge, RefreshCw, RotateCcw, ShieldAlert, ShieldCheck, ShieldOff, TriangleAlert } from "lucide-react";
import type { IranResult, IranView, Wear } from "../lib/api";
import { ago, bytes, cx, date } from "../lib/format";
import { useI18n, type Key } from "../lib/i18n";
import { isBlocked, type IranSummary } from "../lib/iran";
import { Badge, Button, ConfirmButton, Dot, Input, Label, Meter, Panel, Select } from "./ui";

const stageKey: Record<string, Key> = { tcp: "iranStageTcp", tls: "iranStageTls", after: "iranStageAfter" };

/** What the relays inside Iran found for one protocol (its worst copy). */
export function IranBadge({ s }: { s: IranSummary }) {
  const { t, lang, n, sep } = useI18n();
  if (s.state === "ok")
    return <span title={t("iranViaRelay").replace("{relay}", s.relay)}><Badge color="var(--ok)" icon={<ShieldCheck className="size-3" />}>{t("iranOpen")}</Badge></span>;
  if (s.state === "down")
    return <span title={t("iranViaRelay").replace("{relay}", s.relay)}><Badge color="var(--warn)" icon={<ShieldOff className="size-3" />}>{t("iranDown")}</Badge></span>;
  const why = s.stage ? t(stageKey[s.stage]) : "";
  return (
    <span title={`${t("iranViaRelay").replace("{relay}", s.relay)}${why ? sep + why : ""}`}>
      <Badge color="var(--color-bad)" icon={<ShieldAlert className="size-3" />}>
        {t("iranBlockedSince").replace("{ago}", ago(s.since, lang))}
        {s.total > 1 && <span className="num">{sep}{n(s.blocked)}/{n(s.total)}</span>}
      </Badge>
    </span>
  );
}

/** The reason a blocked result gives, in the panel's words. */
export function iranWhy(r: IranResult, t: (k: Key) => string): string {
  return r.stage && stageKey[r.stage] ? t(stageKey[r.stage]) : r.error ?? "";
}

/** The check from Iran: the relays, their last round, the schedule. */
export function IranPanel({ view, busy, owner, onCheck, onSave }: {
  view: IranView;
  busy: boolean;
  owner: boolean;
  onCheck: () => Promise<unknown>;
  onSave: (b: { every?: number; wearGB?: number; wearDays?: number }) => Promise<unknown>;
}) {
  const { t, lang, n } = useI18n();
  const [err, setErr] = useState("");
  const [gb, setGb] = useState(String(view.wearGB));
  const [days, setDays] = useState(String(view.wearDays));
  useEffect(() => { setGb(String(view.wearGB)); setDays(String(view.wearDays)); }, [view.wearGB, view.wearDays]);
  const every = (m: number) => (m === 0 ? t("iranOff") : m % 60 === 0 ? t("iranEveryHour", m / 60).replace("{n}", n(m / 60)) : t("iranEveryMin", m).replace("{n}", n(m)));
  const run = (p: Promise<unknown>) => { setErr(""); p.catch((e) => setErr(e.message)); };
  const thresholdChanged = gb !== String(view.wearGB) || days !== String(view.wearDays);

  return (
    <Panel className="rack-mod" title={<span className="inline-flex items-center gap-2"><ShieldCheck className="size-4 text-primary2" />{t("iranTitle")}</span>}
      action={view.relays.length > 0 && view.every > 0 && (
        <Button size="sm" icon={<RefreshCw className={cx("size-3.5", busy && "animate-spin")} />} disabled={busy} onClick={() => run(onCheck())}>
          {busy ? t("iranChecking") : t("iranCheck")}
        </Button>
      )}>
      <p className="text-[12.5px] text-ink3 leading-relaxed mb-4 max-w-3xl">{t("iranIntro")}</p>
      {view.relays.length === 0 ? (
        <p className="text-[13px] text-ink2 rounded-xl border border-dashed border-hair px-3 py-3">{t("iranNoRelay")}</p>
      ) : (
        <ul className="flex flex-col gap-2">
          {view.relays.map((r) => (
            <li key={r.id} className="flex flex-wrap items-center gap-x-3 gap-y-1.5 rounded-xl border border-hair bg-fg/[.02] px-3 py-2.5 text-[12.5px]">
              <ArrowRightLeft className="size-4 text-violet shrink-0" />
              <bdi dir="ltr" className="font-semibold">{r.name}</bdi>
              <Dot color={r.online ? "var(--ok)" : "var(--bad)"} size={6} pulse={r.running} />
              {r.at ? (
                <>
                  <span className="text-ink3">{t("iranLast").replace("{ago}", ago(r.at, lang))}</span>
                  {!r.cut && <Badge color={r.blocked ? "var(--color-bad)" : "var(--ok)"}>{t("iranRelayLine").replace("{ok}", n(r.ok)).replace("{n}", n(r.tested))}</Badge>}
                </>
              ) : <span className="text-ink3">{t("iranNotYet")}</span>}
              {r.needsUpdate && <span className="basis-full text-warn inline-flex items-center gap-1.5"><TriangleAlert className="size-3.5" />{t("iranNeedsUpdate")}</span>}
              {r.cut && <span className="basis-full text-warn inline-flex items-start gap-1.5"><TriangleAlert className="size-3.5 shrink-0 mt-0.5" />{t("iranCut")}</span>}
            </li>
          ))}
        </ul>
      )}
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
              <span className="w-24"><Input type="number" min={1} value={gb} onChange={(e) => setGb(e.target.value)} dir="ltr" aria-label={t("wearGB")} /></span>
              <span>{t("wearGB")}</span>
              <span className="w-20"><Input type="number" min={1} value={days} onChange={(e) => setDays(e.target.value)} dir="ltr" aria-label={t("wearDays")} /></span>
              <span>{t("wearDays", Number(days) || 0)}</span>
              {thresholdChanged && <Button size="sm" variant="primary" onClick={() => run(onSave({ wearGB: +gb, wearDays: +days }))}>{t("save")}</Button>}
            </div>
          </div>
        </div>
      )}
      {err && <p className="mt-3 text-[12.5px] text-bad">{err}</p>}
    </Panel>
  );
}

/** One server's IP wear against the threshold, with the hint to move users. */
export function WearBox({ w, gb, days, owner, onReset }: { w?: Wear; gb: number; days: number; owner: boolean; onReset: (id: number) => Promise<unknown> }) {
  const { t, lang, n } = useI18n();
  if (!w) return null;
  const color = w.level === "past" ? "var(--bad)" : w.level === "worn" ? "var(--warn)" : "var(--ok)";
  const line = t("wearLine", days)
    .replace("{gb}", n(w.bytes / 2 ** 30, 1)).replace("{max}", n(gb))
    .replace("{d}", n(w.days, 1)).replace("{days}", n(days));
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
        {w.partial && <span>{t("wearPartial").replace("{date}", date(w.since, lang))}</span>}
        {!w.reality && <span>{t("wearNoReality")}</span>}
        {w.prevIp && <span>{t("wearPrev").replace("{ip}", w.prevIp).replace("{gb}", bytes(w.prevBytes ?? 0, lang))}</span>}
      </div>
    </div>
  );
}

/** The configs of one server the relays find blocked from Iran. */
export function BlockedFromIran({ results, server }: { results: IranResult[]; server: string }) {
  const { t, lang, n, sep } = useI18n();
  const mine = results.filter((r) => (r.server ?? "") === server && isBlocked(r.status));
  if (!mine.length) return null;
  return (
    <div className="mb-5 rounded-xl border border-bad/30 bg-bad/[.06] px-3.5 py-3 text-[12.5px]">
      <div className="flex items-center gap-2 font-semibold text-bad mb-1.5"><ShieldAlert className="size-4" />{t("iranServerBlocked").replace("{n}", n(new Set(mine.map((r) => r.inboundId)).size))}</div>
      <ul className="flex flex-col gap-1">
        {mine.map((r) => (
          <li key={`${r.relayId}-${r.inboundId}-${r.addr}-${r.sni ?? ""}`} className="flex flex-wrap gap-x-2">
            <bdi dir="ltr" className="font-medium">{r.name}</bdi>
            <span className="text-ink3">{t("iranBlockedSince").replace("{ago}", ago(r.since, lang))}{sep}{iranWhy(r, t)}{sep}{t("iranViaRelay").replace("{relay}", r.relay)}</span>
          </li>
        ))}
      </ul>
      <p className="mt-2 text-[12px] text-ink2 leading-relaxed">{t("iranMoveHint")}</p>
    </div>
  );
}
