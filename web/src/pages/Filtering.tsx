import { useCallback, useEffect, useState, type ComponentType } from "react";
import {
  Baby, Ban, Bitcoin, ExternalLink, Eye, EyeOff, Gamepad2, Hourglass, LockKeyhole, Magnet, Megaphone, MessagesSquare, Music2, RefreshCw, ShieldAlert,
  ShieldBan, Siren, TriangleAlert, Unplug,
} from "lucide-react";
import { api, BASE } from "../lib/api";
import { given } from "../lib/digits";
import { ago, cx } from "../lib/format";
import { useI18n, type Key } from "../lib/i18n";
import { Badge, Button, Dialog, ErrorState, Input, Label, Panel, Segmented, Skeleton, Textarea, Toggle, useToast } from "../components/ui";
import { PageHead } from "../App";

interface Kids { on: boolean; tag: string; block: string[] | null; domains: string[] | null }
interface Ended { on: boolean; days: number; allow: string[] | null }
interface Guard { on: boolean; lists: string[] | null; domains: string[] | null; trust: string[] | null; strict: boolean; minutes: number; calm: boolean }
interface Settings {
  blockAds: boolean; blockAdult: boolean; blockDomains: string[] | null; block: string[] | null; blockIPs: string[] | null;
  notice: boolean; kids: Kids; ended: Ended; guard: Guard; [k: string]: unknown;
}
interface GuardStatus { updated: number; counts: Record<string, number> | null; error?: string }
interface State { settings: Settings; geo: boolean; filters: string[]; guardLists: string[]; guard: GuardStatus | null; kids: number }

const lines = (v: string[] | null | undefined) => (v ?? []).join("\n");
const list = (v: string) => v.split(/[\n,،\s]+/).map((x) => x.trim()).filter(Boolean);

const icons: Record<string, ComponentType<{ className?: string }>> = {
  adult: EyeOff, ads: Megaphone, social: MessagesSquare, tiktok: Music2, games: Gamepad2, crypto: Bitcoin, vpn: Unplug, doh: LockKeyhole, trackers: Magnet,
};

type Preview = { kind: "blocked" | "ended" | "warning"; mode?: "fear" | "calm"; strict?: boolean };

/** Filtering and safety: lists blocked for everyone, the kids' VPN, the recharge page and the security engine (owner only). */
export function FilteringPage() {
  const { t, n, lang } = useI18n();
  const toast = useToast();
  const [st, setSt] = useState<State | null>(null);
  const [err, setErr] = useState("");
  const [s, setS] = useState<Settings | null>(null);
  const [text, setText] = useState({ domains: "", ips: "", kids: "", allow: "", flagged: "", trust: "" });
  const [busy, setBusy] = useState("");
  const [dirty, setDirty] = useState(false);
  const [preview, setPreview] = useState<Preview | null>(null);
  const [plang, setPlang] = useState(lang);

  const take = useCallback((x: State) => {
    const set = x.settings;
    // the older two switches are lists now
    const block = [...(set.block ?? [])];
    if (set.blockAds && !block.includes("ads")) block.push("ads");
    if (set.blockAdult && !block.includes("adult")) block.push("adult");
    setSt(x);
    setS({ ...set, block, blockAds: false, blockAdult: false });
    setText({
      domains: lines(set.blockDomains), ips: lines(set.blockIPs), kids: lines(set.kids?.domains), allow: lines(set.ended?.allow),
      flagged: lines(set.guard?.domains), trust: lines(set.guard?.trust),
    });
    setDirty(false);
  }, []);
  const load = useCallback(() => { api<State>("routing").then(take).catch((e) => setErr(e.message)); }, [take]);
  useEffect(load, [load]);
  // the lists download in the background: look again while they do
  useEffect(() => {
    if (!st?.settings.guard.on || st.guard?.updated || busy) return;
    const id = setTimeout(() => api<State>("routing").then((x) => setSt((o) => (o ? { ...o, guard: x.guard } : x))).catch(() => {}), 4000);
    return () => clearTimeout(id);
  }, [st, busy]);
  if (!st || !s) return err ? <ErrorState message={err} onRetry={load} /> : <Skeleton className="h-96" />;

  const patch = (p: Partial<Settings>) => { setS({ ...s, ...p }); setDirty(true); };
  const kids = s.kids, ended = s.ended, guard = s.guard;
  const edit = (k: keyof typeof text, v: string) => { setText({ ...text, [k]: v }); setDirty(true); };

  const save = () => {
    setBusy("save");
    api<State>("routing", { method: "PUT", body: { settings: {
      ...s, blockDomains: list(text.domains), blockIPs: list(text.ips),
      kids: { ...kids, domains: list(text.kids) }, ended: { ...ended, allow: list(text.allow) },
      guard: { ...guard, domains: list(text.flagged), trust: list(text.trust) },
    } } })
      .then((x) => { take(x); toast(t("saved")); })
      .catch((e) => toast(e.message, "error"))
      .finally(() => setBusy(""));
  };
  const update = () => {
    setBusy("guard");
    api<State>("routing/guard/update", { method: "POST" })
      .then((x) => { setSt((o) => (o ? { ...o, guard: x.guard } : x)); toast(t("fltGuardUpdating")); })
      .catch((e) => toast(e.message, "error"))
      .finally(() => setBusy(""));
  };
  const fmt = (k: Key, v: number) => t(k).replace("{n}", n(v));
  const gs = st.guard;
  const guardTotal = Object.values(gs?.counts ?? {}).reduce((a, b) => a + b, 0);
  const frame = preview && `${BASE}notice/preview?kind=${preview.kind}&lang=${plang}${preview.mode ? "&mode=" + preview.mode : ""}${preview.strict ? "&strict=1" : ""}`;

  const summary: { icon: ComponentType<{ className?: string }>; label: Key; on: boolean; value: string; target: string; tone: string }[] = [
    { icon: ShieldBan, label: "fltEveryone", on: (s.block?.length ?? 0) + list(text.domains).length + list(text.ips).length > 0,
      value: fmt("fltSumLists", s.block?.length ?? 0), target: "flt-all", tone: "var(--bad)" },
    { icon: Baby, label: "fltKids", on: kids.on, value: kids.on ? fmt("fltSumUsers", st.kids) : t("off"), target: "flt-kids", tone: "var(--cyan)" },
    { icon: Hourglass, label: "fltEnded", on: ended.on, value: ended.on ? fmt("fltSumDays", ended.days) : t("off"), target: "flt-ended", tone: "var(--primary2)" },
    { icon: ShieldAlert, label: "fltGuard", on: guard.on, value: guard.on ? (guardTotal ? fmt("fltGuardCount", guardTotal) : t("fltGuardNever")) : t("off"), target: "flt-guard", tone: "var(--warn)" },
  ];

  return (
    <>
      <PageHead title={t("filtering")} sub={t("filteringSub")} />
      {!st.geo && (
        <div className="flex gap-3 items-start rounded-2xl border border-warn/40 bg-warn/[.08] px-4 py-3 text-[13px] mb-[var(--gap)]">
          <TriangleAlert className="size-5 text-warn shrink-0" /><span>{t("routingNoGeo")}</span>
        </div>
      )}

      {/* where each part stands, at a glance */}
      <div className="grid grid-cols-2 lg:grid-cols-4 gap-[var(--gap)] mb-[var(--gap)]">
        {summary.map((x) => (
          <button key={x.target} type="button" onClick={() => document.getElementById(x.target)?.scrollIntoView({ behavior: "smooth", block: "start" })}
            className="spot glass edge rounded-[18px] p-4 text-start flex items-center gap-3 min-w-0 hover:bg-fg/[.03] transition-colors">
            <span className="max-sm:hidden grid place-items-center size-10 rounded-xl border border-hair shrink-0"
              style={{ color: x.on ? x.tone : "var(--text3)", background: x.on ? `color-mix(in oklab, ${x.tone} 12%, transparent)` : undefined }}>
              <x.icon className="size-5" />
            </span>
            <span className="min-w-0">
              <span className="block text-[12px] leading-snug text-ink3 line-clamp-2">{t(x.label)}</span>
              <span className={cx("block text-[14px] font-semibold truncate", !x.on && "text-ink3")}>{x.value}</span>
            </span>
            <span className="ms-auto size-2 rounded-full shrink-0" style={{ background: x.on ? x.tone : "var(--border2)", boxShadow: x.on ? `0 0 10px ${x.tone}` : undefined }} />
          </button>
        ))}
      </div>

      <div className="grid gap-[var(--gap)] xl:grid-cols-2 items-start">
        <div className="flex flex-col gap-[var(--gap)]">
          <Panel id="flt-all" icon={<ShieldBan className="size-4" />} title={t("fltEveryone")} sub={t("fltEveryoneSub")}
            action={<Button size="sm" variant="quiet" icon={<Eye className="size-4" />} onClick={() => setPreview({ kind: "blocked" })}>{t("preview")}</Button>}>
            <div className="flex flex-col gap-5">
              <Cats ids={st.filters} value={s.block ?? []} onChange={(v) => patch({ block: v })} disabled={!st.geo} />
              <label><Label>{t("fltDomains")}</Label>
                <Textarea dir="ltr" rows={3} className="mono text-[12.5px]" placeholder={"example.com\nbad-site.net"} value={text.domains} onChange={(e) => edit("domains", e.target.value)} /></label>
              <label><Label>{t("fltIPs")}</Label>
                <Textarea dir="ltr" rows={2} className="mono text-[12.5px]" placeholder={"203.0.113.7\n198.51.100.0/24"} value={text.ips} onChange={(e) => edit("ips", e.target.value)} /></label>
              <Toggle checked={s.notice} onChange={(v) => patch({ notice: v })} label={t("fltNotice")} hint={t("fltNoticeHint")} />
            </div>
          </Panel>

          <Panel id="flt-guard" icon={<ShieldAlert className="size-4" />} title={t("fltGuard")} sub={t("fltGuardSub")}
            action={<Button size="sm" variant="quiet" icon={<Eye className="size-4" />}
              onClick={() => setPreview({ kind: "warning", mode: guard.calm ? "calm" : "fear", strict: guard.strict })}>{t("preview")}</Button>}>
            <div className="flex flex-col gap-5">
              <Toggle checked={guard.on} onChange={(v) => patch({ guard: { ...guard, on: v } })} label={t("fltGuardOn")} hint={t("fltGuardHint")} />
              <div className="grid gap-2">
                {st.guardLists.map((id) => {
                  const on = (guard.lists ?? []).includes(id);
                  const count = gs?.counts?.[id];
                  return (
                    <label key={id} className={cx("flex items-center gap-3 min-h-12 px-3 rounded-xl border cursor-pointer transition-colors",
                      on ? "border-warn/45 bg-warn/[.07]" : "border-hair hover:bg-fg/[.04]")}>
                      <input type="checkbox" className="accent-[var(--warn)] size-4 shrink-0" checked={on}
                        onChange={(e) => patch({ guard: { ...guard, lists: e.target.checked ? [...(guard.lists ?? []), id] : (guard.lists ?? []).filter((x) => x !== id) } })} />
                      <span className="flex-1 min-w-0 text-[13.5px]">{t(("guardList_" + id) as Key)}</span>
                      {count ? <Badge>{fmt("fltGuardCount", count)}</Badge> : null}
                    </label>
                  );
                })}
              </div>
              <div className="flex flex-wrap items-center gap-x-3 gap-y-2 text-[12.5px] text-ink3">
                <span>{gs?.updated ? <>{t("fltGuardUpdated")} {ago(gs.updated, lang)}</> : t("fltGuardNever")}</span>
                {gs?.error && gs.error !== "updating" && <span className="text-bad truncate max-w-full" dir="ltr">{gs.error}</span>}
                {gs?.error === "updating" && <span className="text-warn">{t("fltGuardUpdating")}</span>}
                <span className="ms-auto" />
                <Button size="sm" variant="soft" icon={<RefreshCw className="size-4" />} loading={busy === "guard"} disabled={!guard.on || dirty} onClick={update}>{t("fltGuardUpdate")}</Button>
              </div>
              <div className="grid sm:grid-cols-2 gap-4">
                <div>
                  <Label>{t("fltGuardMode")}</Label>
                  <Segmented value={guard.calm ? "calm" : "fear"} onChange={(v) => patch({ guard: { ...guard, calm: v === "calm" } })}
                    options={[{ value: "fear", label: <span className="inline-flex items-center gap-1.5"><Siren className="size-3.5" />{t("fltGuardFear")}</span> }, { value: "calm", label: t("fltGuardCalm") }]} />
                </div>
                <label><Label>{t("fltGuardMinutes")}</Label>
                  <Input type="number" min={1} max={1440} inputMode="numeric" dir="ltr" value={guard.minutes} disabled={guard.strict}
                    onChange={(e) => patch({ guard: { ...guard, minutes: given(e.target.value) || 30 } })} /></label>
              </div>
              <Toggle checked={guard.strict} onChange={(v) => patch({ guard: { ...guard, strict: v } })} label={t("fltGuardStrict")} hint={t("fltGuardStrictHint")} />
              <div className="grid sm:grid-cols-2 gap-4">
                <label><Label>{t("fltGuardDomains")}</Label>
                  <Textarea dir="ltr" rows={3} className="mono text-[12.5px]" placeholder="suspicious.example" value={text.flagged} onChange={(e) => edit("flagged", e.target.value)} /></label>
                <label><Label>{t("fltGuardTrust")}</Label>
                  <Textarea dir="ltr" rows={3} className="mono text-[12.5px]" placeholder="mybank.com" value={text.trust} onChange={(e) => edit("trust", e.target.value)} /></label>
              </div>
            </div>
          </Panel>
        </div>

        <div className="flex flex-col gap-[var(--gap)]">
          <Panel id="flt-kids" icon={<Baby className="size-4" />} title={t("fltKids")} sub={t("fltKidsSub")}
            action={<Button size="sm" variant="quiet" icon={<Eye className="size-4" />} onClick={() => setPreview({ kind: "blocked" })}>{t("preview")}</Button>}>
            <div className="flex flex-col gap-5">
              <Toggle checked={kids.on} onChange={(v) => patch({ kids: { ...kids, on: v } })} label={t("fltKidsOn")} hint={t("fltKidsHint")} />
              <label><Label hint={fmt("fltKidsCount", st.kids)}>{t("fltKidsTag")}</Label>
                <Input dir="ltr" className="mono" value={kids.tag} onChange={(e) => patch({ kids: { ...kids, tag: e.target.value } })} /></label>
              <div>
                <Label>{t("fltKidsBlock")}</Label>
                <Cats ids={st.filters} value={kids.block ?? []} onChange={(v) => patch({ kids: { ...kids, block: v } })} disabled={!st.geo} />
              </div>
              <label><Label>{t("fltKidsDomains")}</Label>
                <Textarea dir="ltr" rows={3} className="mono text-[12.5px]" placeholder="example.com" value={text.kids} onChange={(e) => edit("kids", e.target.value)} /></label>
            </div>
          </Panel>

          <Panel id="flt-ended" icon={<Hourglass className="size-4" />} title={t("fltEnded")} sub={t("fltEndedSub")}
            action={<Button size="sm" variant="quiet" icon={<Eye className="size-4" />} onClick={() => setPreview({ kind: "ended" })}>{t("preview")}</Button>}>
            <div className="flex flex-col gap-5">
              <Toggle checked={ended.on} onChange={(v) => patch({ ended: { ...ended, on: v } })} label={t("fltEndedOn")} hint={t("fltEndedHint")} />
              <label className="max-w-60"><Label>{t("fltEndedDays")}</Label>
                <Input type="number" min={1} max={60} inputMode="numeric" dir="ltr" value={ended.days} onChange={(e) => patch({ ended: { ...ended, days: given(e.target.value) || 3 } })} /></label>
              <label><Label>{t("fltEndedAllow")}</Label>
                <Textarea data-log dir="ltr" rows={2} className="mono text-[12.5px]" placeholder="t.me" value={text.allow} onChange={(e) => edit("allow", e.target.value)} /></label>
              <p className="text-[12.5px] text-ink3">{t("fltEndedShop")}</p>
            </div>
          </Panel>
        </div>
      </div>

      {/* the glass is position:relative, so the part that sticks is its wrapper; a phone reads the note above it */}
      <p className="sm:hidden mt-[var(--gap)] px-1 text-[12.5px] text-ink3 flex gap-2"><Ban className="size-4 shrink-0 mt-0.5" /><span>{t("fltCoverage")}</span></p>
      <div className="sticky above-tabs z-10 mt-[var(--gap)]">
        <div className="flex flex-wrap items-center gap-3 rounded-2xl glass edge px-4 py-3">
          <p className="max-sm:hidden text-[12.5px] text-ink3 flex items-center gap-2 min-w-0"><Ban className="size-4 shrink-0" /><span>{t("fltCoverage")}</span></p>
          <span className="ms-auto" />
          {dirty && <span className="text-[12.5px] text-warn">{t("fltUnsaved")}</span>}
          <Button variant="primary" loading={busy === "save"} onClick={save}>{t("save")}</Button>
        </div>
      </div>

      <Dialog open={!!preview} onClose={() => setPreview(null)} wide
        title={t(preview?.kind === "ended" ? "fltPrevEnded" : preview?.kind === "warning" ? "fltPrevWarning" : "fltPrevBlocked")}>
        {preview && (
          <div className="flex flex-col gap-3">
            <div className="flex flex-wrap items-center gap-2">
              <Segmented value={plang} onChange={(v) => setPlang(v)} options={[{ value: "fa", label: "فارسی" }, { value: "en", label: "English" }]} />
              {preview.kind === "warning" && (
                <Segmented value={preview.mode ?? "fear"} onChange={(v) => setPreview({ ...preview, mode: v })}
                  options={[{ value: "fear", label: t("fltGuardFear") }, { value: "calm", label: t("fltGuardCalm") }]} />
              )}
              <a href={frame!} target="_blank" rel="noopener" className="ms-auto inline-flex items-center gap-1.5 text-[12.5px] text-primary2 hover:underline">
                <ExternalLink className="size-3.5" />{t("fltOpenTab")}</a>
            </div>
            <div className="rounded-2xl overflow-hidden border border-hair bg-black">
              <iframe key={frame!} src={frame!} title={t("preview")} className="w-full h-[min(640px,70vh)] block" sandbox="allow-scripts" />
            </div>
          </div>
        )}
      </Dialog>
    </>
  );
}

/** Site lists as tiles: a lit tile is blocked. */
function Cats({ ids, value, onChange, disabled }: { ids: string[]; value: string[]; onChange: (v: string[]) => void; disabled?: boolean }) {
  const { t } = useI18n();
  return (
    <div className={cx("grid grid-cols-2 sm:grid-cols-3 gap-2", disabled && "opacity-50 pointer-events-none")}>
      {ids.map((id) => {
        const on = value.includes(id);
        const I = icons[id] ?? Ban;
        return (
          <button key={id} type="button" aria-pressed={on} onClick={() => onChange(on ? value.filter((x) => x !== id) : [...value, id])}
            className={cx("flex items-center gap-2.5 min-h-11 px-3 rounded-xl border text-start text-[13px] transition-[background-color,border-color] duration-150 active:scale-[.98]",
              on ? "border-bad/50 bg-bad/[.09] text-ink" : "border-hair text-ink2 hover:bg-fg/[.04]")}>
            <I className={cx("size-4 shrink-0", on ? "text-bad" : "text-ink3")} />
            <span className="flex-1 min-w-0 leading-5">{t(("flt_" + id) as Key)}</span>
            {on && <Ban className="size-3.5 text-bad shrink-0" />}
          </button>
        );
      })}
    </div>
  );
}
