import { useEffect, useState, type ReactNode } from "react";
import { BellRing, ChevronDown, Info as InfoIcon, Smartphone, Timer } from "lucide-react";
import { api, type AppNotice, type NoticeLang, type NoticePriority, type NoticeRule, type NoticeRuleName, type NotifySettings, type Texts } from "../lib/api";
import { given } from "../lib/digits";
import { cx } from "../lib/format";
import { useI18n, type Key } from "../lib/i18n";
import { Badge, Button, Input, Label, Panel, Segmented, Select, Skeleton, Textarea, Toggle, useConfirm, useToast } from "./ui";
import { BODY_MAX, NOTICE_LANGS, NoticeRow, NoticeStats, TITLE_MAX, langDir } from "./AppNotify";

// Settings › App notifications (owner): the automatic notifications the panel
// sends to the Dunvex app by itself, their wording, how often the app checks
// in the background, and who has the app.

const names: NoticeRuleName[] = ["expiry", "data80", "data100", "update", "shutdown", "server"];
const events: NoticeRuleName[] = ["update", "shutdown", "server"];
const platformName: Record<string, string> = { android: "Android", ios: "iOS", windows: "Windows", linux: "Linux", macos: "macOS", "": "?" };

/** The rules in one shape, to tell whether anything changed. */
const texts = (x?: Texts) => NOTICE_LANGS.map(({ code }) => (x?.[code] ?? "").trim());
const canon = (rules: Record<NoticeRuleName, NoticeRule>) => JSON.stringify(names.map((k) => {
  const r = rules[k] ?? { on: false };
  return [!!r.on, r.days || 0, r.priority || "", texts(r.title), texts(r.body)];
}));

export function NotifyTab() {
  const { t, n, lang } = useI18n();
  const toast = useToast();
  const confirm = useConfirm();
  const [info, setInfo] = useState<NotifySettings | null>(null);
  const [rules, setRules] = useState<Record<NoticeRuleName, NoticeRule> | null>(null);
  const [every, setEvery] = useState(30);
  const [busy, setBusy] = useState(false);
  const [open, setOpen] = useState<NoticeRuleName | "">("");
  const [wl, setWl] = useState<NoticeLang>(lang); // the language whose wording is being changed
  const take = (r: NotifySettings) => { setInfo(r); setRules(r.rules); setEvery(r.every || 30); };
  const load = () => api<NotifySettings>("notify/settings").then(take).catch((e) => toast(e.message, "error"));
  useEffect(() => { load(); }, []); // eslint-disable-line react-hooks/exhaustive-deps
  if (!info || !rules) return <Skeleton className="h-96" />;

  const dirty = canon(rules) !== canon(info.rules) || every !== (info.every || 30);
  const set = (name: NoticeRuleName, r: Partial<NoticeRule>) => setRules({ ...rules, [name]: { ...rules[name], ...r } });
  const save = () => {
    setBusy(true);
    api<NotifySettings>("notify/settings", { method: "PUT", body: { rules, every } })
      .then((r) => { take(r); toast(t("saved")); })
      .catch((e) => toast(e.message, "error")).finally(() => setBusy(false));
  };
  const takeBack = async (x: AppNotice) => {
    if (!(await confirm({ title: t("ntTakeBackQ"), body: t("ntTakeBackBody"), confirmLabel: t("ntTakeBack"), danger: true }))) return;
    api(`broadcasts/app/${x.id}/cancel`, { method: "POST" }).then(load).catch((e) => toast(e.message, "error"));
  };
  const counts = (m: Record<string, number>) => Object.entries(m).sort((a, b) => b[1] - a[1]);

  return (
    <>
      <Panel icon={<Smartphone className="size-4" />} title={t("ntHowTitle")}>
        <p className="text-[13px] text-ink2 leading-relaxed">{t("ntHow")}</p>
        <div className="mt-4 grid gap-3 sm:grid-cols-2">
          <Fact label={t("ntAppUsers")} hint={t("ntAppUsersHint")}><span className="num text-[20px] font-bold">{n(info.app.users)}</span></Fact>
          <Fact label={t("ntRelease")}>
            {info.app.release ? <bdi dir="ltr" className="num text-[15px] font-semibold">{info.app.release}</bdi> : <span className="text-[13px] text-ink3">{t("none")}</span>}
          </Fact>
          {info.app.users > 0 && (
            <>
              <Fact label={t("ntPlatforms")}>
                <div className="flex flex-wrap gap-1.5">{counts(info.app.platforms).map(([k, v]) => <Badge key={k} className="h-6" color="var(--color-ink2)"><bdi dir="ltr">{platformName[k] ?? k}</bdi> <span className="num">{n(v)}</span></Badge>)}</div>
              </Fact>
              <Fact label={t("ntVersions")}>
                <div className="flex flex-wrap gap-1.5">{counts(info.app.versions).map(([k, v]) => <Badge key={k} className="h-6" color={k === info.app.release ? "var(--ok)" : "var(--color-ink2)"}><bdi dir="ltr" className="num">{k || "?"}</bdi> <span className="num">{n(v)}</span></Badge>)}</div>
              </Fact>
            </>
          )}
        </div>
      </Panel>

      <Panel icon={<BellRing className="size-4" />} title={t("ntAutoTitle")} sub={t("ntAutoSub")}>
        <ul className="flex flex-col divide-y divide-hair">
          {names.map((name) => {
            const r = rules[name], d = info.defaults[name], st = info.stats[name];
            const recent = events.includes(name) ? info.recent[name] ?? [] : [];
            const prio = (r.priority || d.priority) as NoticePriority;
            return (
              <li key={name} className="py-4 first:pt-1 last:pb-1">
                <div className="flex flex-wrap items-start justify-between gap-3">
                  <div className="min-w-0 flex-1 basis-72">
                    <Toggle checked={r.on} onChange={(v) => set(name, { on: v })} label={t(("ntRule_" + name) as Key)} hint={t(("ntRuleHint_" + name) as Key)} />
                  </div>
                  {st && st.total > 0 && <NoticeStats x={st} className="basis-56" />}
                </div>
                {name === "update" && !info.app.release && <p className="mt-2 ms-[54px] text-[12px] text-warn">{t("ntNoRelease")}</p>}
                <div className={cx("mt-3 ms-[54px] flex flex-wrap items-center gap-x-5 gap-y-3", !r.on && "opacity-60")}>
                  {name === "expiry" && (
                    <span className="inline-flex items-center gap-2 text-[13px] text-ink2">
                      <Input type="number" min={1} max={30} inputMode="numeric" value={r.days || d.days || 3} aria-label={t("ntDaysBefore")}
                        onChange={(e) => set(name, { days: Math.max(1, Math.min(30, given(e.target.value) || 3)) })} className="num !h-8 !w-16 text-center" />
                      {t("ntDaysBefore")}
                    </span>
                  )}
                  <span className="inline-flex flex-wrap items-center gap-x-2 gap-y-1.5 text-[13px] text-ink2">
                    {t("ntPriority")}
                    <Segmented value={prio} onChange={(v) => set(name, { priority: v === d.priority ? "" : v })}
                      options={[{ value: "low", label: t("ntPrLow") }, { value: "normal", label: t("ntPrNormal") }, { value: "high", label: t("ntPrHigh") }]} />
                  </span>
                  <button type="button" onClick={() => setOpen(open === name ? "" : name)} aria-expanded={open === name}
                    className="inline-flex items-center gap-1 text-[13px] text-primary2 hover:underline">
                    {t("ntWording")}<ChevronDown className={cx("size-4 transition-transform", open === name && "rotate-180")} />
                  </button>
                </div>
                {open === name && (
                  <div className="mt-3 ms-[54px] flex flex-col gap-3">
                    <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
                      <span className="inline-flex items-center gap-2 text-[13px] text-ink2">
                        {t("ntWordingLang")}
                        <Select className="!w-auto !h-8 text-[13px]" value={wl} onChange={(v) => setWl(v as NoticeLang)}
                          options={NOTICE_LANGS.map(({ code, name: ln }) => ({ value: code, label: (r.title?.[code] ?? "").trim() || (r.body?.[code] ?? "").trim() ? `${ln} ✎` : ln }))} />
                      </span>
                      <span className="text-[12px] text-ink3">
                        {t("ntDefaultHint")} {t("ntFields")} {d.fields.map((f) => <bdi key={f} dir="ltr" className="mono text-[11.5px] px-1.5 py-0.5 rounded-md bg-fg/[.06] me-1">{f}</bdi>)}
                      </span>
                    </div>
                    <Wording label={t("ntTitle")} lang={wl} max={TITLE_MAX} value={r.title?.[wl] ?? ""} ph={d.title[wl] ?? ""} onChange={(v) => set(name, { title: { ...r.title, [wl]: v } })} />
                    <Wording label={t("ntBody")} lang={wl} max={BODY_MAX} value={r.body?.[wl] ?? ""} ph={d.body[wl] ?? ""} onChange={(v) => set(name, { body: { ...r.body, [wl]: v } })} long />
                  </div>
                )}
                {recent.length > 0 && (
                  <details className="mt-3 ms-[54px]">
                    <summary className="cursor-pointer text-[12.5px] text-ink3">{t("ntRecent")} <span className="num">({n(recent.length)})</span></summary>
                    <ul className="mt-1 flex flex-col divide-y divide-hair">{recent.map((x) => <NoticeRow key={x.id} x={x} onTakeBack={takeBack} />)}</ul>
                  </details>
                )}
              </li>
            );
          })}
        </ul>
      </Panel>

      <Panel icon={<Timer className="size-4" />} title={t("ntEvery")}>
        <div className="flex flex-wrap items-center gap-2 text-[13px] text-ink2">
          <Input type="number" min={15} max={360} step={5} inputMode="numeric" value={every} aria-label={t("ntEvery")}
            onChange={(e) => setEvery(given(e.target.value) || 30)} onBlur={() => setEvery(Math.max(15, Math.min(360, every)))} className="num !h-9 !w-20 text-center" />
          {t("ntMinutes")}
        </div>
        <p className="mt-2 text-[12px] text-ink3 leading-relaxed">{t("ntEveryHint")}</p>
      </Panel>

      {/* on a phone it follows the screen only when there is something to save, above the bottom menu and on a plate of its own */}
      <div className={cx("sticky bottom-4 z-10 flex items-center justify-end gap-3",
        dirty ? "max-md:bottom-[calc(4.75rem+env(safe-area-inset-bottom))] max-md:justify-between max-md:rounded-2xl max-md:border max-md:border-hair2 max-md:bg-panel2 max-md:px-4 max-md:py-2.5 max-md:shadow-[0_18px_40px_-16px_rgba(0,0,0,.8)]" : "max-md:static")}>
        {dirty && <span className="text-[12.5px] text-warn inline-flex items-center gap-1.5"><InfoIcon className="size-3.5" />{t("ntUnsaved")}</span>}
        <Button variant="primary" loading={busy} disabled={!dirty || every < 15 || every > 360} onClick={save}>{t("save")}</Button>
      </div>
    </>
  );
}

function Fact({ label, hint, children }: { label: string; hint?: string; children: ReactNode }) {
  return (
    <div className="rounded-xl border border-hair bg-fg/[.02] px-3.5 py-3" title={hint}>
      <div className="text-[12px] text-ink3 mb-1">{label}</div>
      {children}
    </div>
  );
}

function Wording({ label, lang, max, value, ph, onChange, long }: { label: string; lang: NoticeLang; max: number; value: string; ph: string; onChange: (v: string) => void; long?: boolean }) {
  const { n } = useI18n();
  const len = [...value].length;
  const dir = langDir(lang);
  return (
    <div>
      <Label hint={value ? <span className={cx("num", len > max && "text-bad")}>{n(len)} / {n(max)}</span> : undefined}>{label}</Label>
      {long ? (
        <Textarea data-log dir={dir} lang={lang} rows={3} value={value} placeholder={ph} onChange={(e) => onChange(e.target.value)} className="leading-relaxed !min-h-20" />
      ) : (
        <Input data-log dir={dir} lang={lang} value={value} placeholder={ph} onChange={(e) => onChange(e.target.value)} />
      )}
    </div>
  );
}
