import { useEffect, useRef, useState } from "react";
import { BellRing, CalendarClock, CheckCheck, Eye, Hourglass, Inbox, Undo2, Users as UsersIcon } from "lucide-react";
import { api, type AppNotice, type Inbound, type NoticeAction, type NoticeLang, type NoticePriority, type Texts } from "../lib/api";
import { ago, cx, dateTime } from "../lib/format";
import { useI18n, type Key } from "../lib/i18n";
import { Badge, Button, Input, Label, Panel, Segmented, Select, Textarea, useConfirm, useToast } from "./ui";
import { Logo } from "./Logo";

// The Dunvex app's side of a broadcast: the notification as written (in one
// or more languages, what tapping it does, priority, when it goes and ends),
// how the app shows it, and the ones already sent. The contract with the app
// is in docs/NOTIFICATIONS.md.

export const TITLE_MAX = 100;
export const BODY_MAX = 1000;

/** The languages a notification can be written in, by their own names, in
 * the order a missing one is filled from after English (noticeLangs in
 * internal/server/notify.go is the same list). */
export const NOTICE_LANGS: { code: NoticeLang; name: string; rtl?: boolean }[] = [
  { code: "fa", name: "فارسی", rtl: true },
  { code: "en", name: "English" },
  { code: "zh", name: "中文" },
  { code: "ru", name: "Русский" },
  { code: "ar", name: "العربية", rtl: true },
  { code: "tr", name: "Türkçe" },
  { code: "ur", name: "اردو", rtl: true },
  { code: "my", name: "မြန်မာ" },
  { code: "tk", name: "Türkmençe" },
];
const order = NOTICE_LANGS.map((x) => x.code);
export const langName = (l: NoticeLang) => NOTICE_LANGS.find((x) => x.code === l)?.name ?? l;
export const langDir = (l: NoticeLang) => (NOTICE_LANGS.find((x) => x.code === l)?.rtl ? "rtl" : "ltr");

/** A language's text as the app shows it: its own, else English's, else the
 * first language's that has one (textIn on the server). */
export function textIn(t: Texts | undefined, lang: NoticeLang): string {
  for (const l of [lang, "en" as const, ...order]) {
    const v = (t?.[l] ?? "").trim();
    if (v) return v;
  }
  return "";
}

/** The languages a notification is written in, in order. */
export const writtenLangs = (x: { title?: Texts; body?: Texts }) =>
  order.filter((l) => (x.title?.[l] ?? "").trim() !== "" || (x.body?.[l] ?? "").trim() !== "");

export type ActionType = "" | NoticeAction["type"];
/** The notification being written. */
export interface AppMsg {
  title: Texts;
  body: Texts;
  langs: NoticeLang[]; // the languages it is being written in (the tabs)
  act: ActionType;
  url: string;
  server: string; // the line's id, for "server"
  priority: NoticePriority;
  later: boolean;
  startAt: string; // datetime-local
  ends: boolean;
  endAt: string; // datetime-local
}

/** A moment as a datetime-local value (the browser's time zone). */
export const localInput = (unix: number) => {
  const d = new Date(unix * 1000);
  const p = (x: number) => String(x).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`;
};
const fromInput = (v: string) => (v ? Math.floor(new Date(v).getTime() / 1000) : 0);
const nowS = () => Math.floor(Date.now() / 1000);

export function emptyAppMsg(): AppMsg {
  const hour = Math.ceil(nowS() / 3600) * 3600;
  return {
    title: {}, body: {}, langs: ["fa", "en"], act: "", url: "", server: "", priority: "normal",
    later: false, startAt: localInput(hour + 3600), ends: false, endAt: localInput(hour + 7 * 86400),
  };
}

const webLink = (s: string) => /^https?:\/\/[^\s/]+\.[^\s]+$|^https?:\/\/[^\s/]+(:\d+)?(\/[^\s]*)?$/i.test(s.trim()) && s.trim().length <= 2000;
const runes = (s: string) => [...s].length;

/** Whether the notification can go: some text, within the limits, a whole
 * link, a picked server, a send time ahead and an end after it. */
export function appMsgOk(m: AppMsg, servers: Inbound[] | null): boolean {
  if (writtenLangs(m).length === 0) return false;
  if (order.some((l) => runes(m.title[l] ?? "") > TITLE_MAX || runes(m.body[l] ?? "") > BODY_MAX)) return false;
  if (m.act === "link" && !webLink(m.url)) return false;
  if (m.act === "server" && !(m.server && servers?.some((s) => String(s.id) === m.server))) return false;
  const now = nowS(), start = m.later ? fromInput(m.startAt) : 0;
  if (m.later && (start <= now + 30 || start > now + 60 * 86400)) return false;
  if (m.ends) {
    const end = fromInput(m.endAt);
    if (end <= Math.max(now, start) + 60 || end > now + 365 * 86400) return false;
  }
  return true;
}

const lineLabel = (i: Inbound) => i.remark || i.name;
/** The texts trimmed, without the empty ones. */
const tidy = (t: Texts): Texts => Object.fromEntries(order.map((l) => [l, (t[l] ?? "").trim()]).filter(([, v]) => v));

/** The notification as the server takes it (the "app" field of POST /broadcasts). */
export function appMsgBody(m: AppMsg, servers: Inbound[] | null) {
  let action: NoticeAction | null = null;
  switch (m.act) {
    case "link": action = { type: "link", url: m.url.trim() }; break;
    case "renew": action = { type: "renew" }; break;
    case "update": action = { type: "update" }; break;
    case "emergency": action = { type: "emergency" }; break;
    case "server": {
      const s = servers?.find((x) => String(x.id) === m.server);
      action = { type: "server", key: m.server, name: s ? lineLabel(s) : "" };
      break;
    }
  }
  return {
    title: tidy(m.title), body: tidy(m.body), action, priority: m.priority, startAt: m.later ? fromInput(m.startAt) : 0, expireAt: m.ends ? fromInput(m.endAt) : 0,
  };
}

export const startOf = (m: AppMsg) => (m.later ? fromInput(m.startAt) : 0);

const appFields = ["{name}", "{days}", "{data}"] as const;
const actions: { id: ActionType; key: Key }[] = [
  { id: "", key: "ntActNone" },
  { id: "renew", key: "ntActRenew" },
  { id: "link", key: "ntActLink" },
  { id: "update", key: "ntActUpdate" },
  { id: "emergency", key: "ntActEmergency" },
  { id: "server", key: "ntActServer" },
];

/** Writing the app's notification: its languages, the tap, priority, schedule. */
export function AppCompose({ m, set, lang, setLang, release, servers, canPickServer }: {
  m: AppMsg; set: (m: AppMsg) => void; lang: NoticeLang; setLang: (l: NoticeLang) => void; release: string; servers: Inbound[] | null; canPickServer: boolean;
}) {
  const { t, n } = useI18n();
  const body = useRef<HTMLTextAreaElement>(null);
  const dir = langDir(lang);
  const title = m.title[lang] ?? "", text = m.body[lang] ?? "";
  const setTitle = (v: string) => set({ ...m, title: { ...m.title, [lang]: v } });
  const setText = (v: string) => set({ ...m, body: { ...m.body, [lang]: v } });
  const written = writtenLangs(m);
  // what users of this language see while it is empty: English, else the first language written
  const instead = written.includes(lang) ? "" : written.includes("en") ? "en" : written[0] ?? "";
  const more = order.filter((l) => !m.langs.includes(l));
  const addLang = (v: string) => {
    if (!v) return;
    set({ ...m, langs: [...m.langs, v as NoticeLang] });
    setLang(v as NoticeLang);
  };
  const insert = (p: string) => {
    const el = body.current;
    if (!el) return setText(text + p);
    const s = el.selectionStart ?? text.length, e = el.selectionEnd ?? text.length;
    setText(text.slice(0, s) + p + text.slice(e));
    requestAnimationFrame(() => { el.focus(); el.setSelectionRange(s + p.length, s + p.length); });
  };
  const langLabel = (l: NoticeLang) => (
    <span className="inline-flex items-center gap-1.5">
      <span className={cx("size-1.5 rounded-full", written.includes(l) ? "bg-online" : "bg-fg/25")} aria-hidden />
      <span lang={l}>{langName(l)}</span>
    </span>
  );
  const actHint: Partial<Record<ActionType, string>> = {
    renew: t("ntActRenewHint"),
    update: release ? t("ntActUpdateHint").replace("{v}", release) : t("ntActUpdateNone"),
    emergency: t("ntActEmergencyHint"),
  };
  const shown = canPickServer ? actions : actions.filter((a) => a.id !== "server");

  return (
    <div className="flex flex-col gap-5">
      <div>
        <div className="flex flex-wrap items-center gap-1.5 mb-2">
          <Segmented value={lang} onChange={setLang} options={m.langs.map((l) => ({ value: l, label: langLabel(l) }))} />
          {more.length > 0 && (
            <Select className="!w-auto !h-9 text-[13px]" value="" onChange={addLang}
              options={[{ value: "", label: t("ntAddLang") }, ...more.map((l) => ({ value: l, label: langName(l) }))]} />
          )}
        </div>
        <p className="mb-3 text-[12px] text-ink3 leading-relaxed">{t("ntLangHint")}</p>
        <Label hint={<span className={cx("num", runes(title) > TITLE_MAX && "text-bad")}>{n(runes(title))} / {n(TITLE_MAX)}</span>}>{t("ntTitle")}</Label>
        <Input dir={dir} lang={lang} value={title} onChange={(e) => setTitle(e.target.value)}
          placeholder={instead ? "" : t("ntTitlePh")} aria-label={t("ntTitle")} />
        <div className="mt-3">
          <Label hint={<span className={cx("num", runes(text) > BODY_MAX && "text-bad")}>{n(runes(text))} / {n(BODY_MAX)}</span>}>{t("ntBody")}</Label>
          <Textarea ref={body} dir={dir} lang={lang} rows={5} value={text} onChange={(e) => setText(e.target.value)} className="leading-relaxed"
            placeholder={instead ? t("ntEmptyLang").replace("{other}", langName(instead)) : t("ntBodyPh")} />
          <div className="mt-2 flex flex-wrap items-center gap-1.5">
            <span className="text-[12px] text-ink3 me-1">{t("bcInsert")}</span>
            {appFields.map((p) => (
              <button key={p} type="button" onClick={() => insert(p)} title={t(("bcPh_" + p.slice(1, -1)) as Key)}
                className="mono text-[12px] h-7 px-2.5 rounded-lg border border-hair bg-fg/[.03] hover:bg-fg/[.07] text-ink2" dir="ltr">{p}</button>
            ))}
          </div>
        </div>
      </div>

      <div className="grid gap-4 sm:grid-cols-2">
        <div>
          <Label>{t("ntAction")}</Label>
          <Select value={m.act} onChange={(v) => set({ ...m, act: v as ActionType })} options={shown.map((a) => ({ value: a.id, label: t(a.key) }))} />
          {m.act === "link" && (
            <Input dir="ltr" className="mt-2" value={m.url} onChange={(e) => set({ ...m, url: e.target.value })} placeholder="https://"
              aria-label={t("ntActLink")} aria-invalid={m.url !== "" && !webLink(m.url)} />
          )}
          {m.act === "server" && (
            servers && servers.length === 0 ? <p className="mt-2 text-[12px] text-warn">{t("ntActServerNone")}</p> : (
              <Select className="mt-2" value={m.server} onChange={(v) => set({ ...m, server: v })}
                options={[{ value: "", label: t("ntActServerPick") + "…" }, ...(servers ?? []).map((s) => ({ value: String(s.id), label: `${lineLabel(s)}${s.port ? " · :" + s.port : ""}` }))]} />
            )
          )}
          <p className="mt-1.5 text-[12px] text-ink3 leading-relaxed">{m.act === "link" ? t("ntActLinkHint") : actHint[m.act] ?? ""}</p>
        </div>
        <div>
          <Label>{t("ntPriority")}</Label>
          <Segmented value={m.priority} onChange={(v) => set({ ...m, priority: v })}
            options={[{ value: "low", label: t("ntPrLow") }, { value: "normal", label: t("ntPrNormal") }, { value: "high", label: t("ntPrHigh") }]} />
          <p className="mt-1.5 text-[12px] text-ink3 leading-relaxed">{t("ntPrHint")}</p>
        </div>
      </div>

      <div className="grid gap-4 sm:grid-cols-2">
        <div>
          <Label>{t("ntWhen")}</Label>
          <Segmented value={m.later ? "later" : "now"} onChange={(v) => set({ ...m, later: v === "later" })}
            options={[{ value: "now", label: t("ntNow") }, { value: "later", label: t("ntLater") }]} />
          {m.later && (
            <Input type="datetime-local" dir="ltr" className="num mt-2" value={m.startAt} min={localInput(nowS() + 60)} max={localInput(nowS() + 60 * 86400)}
              onChange={(e) => set({ ...m, startAt: e.target.value })} aria-label={t("ntWhen")} />
          )}
        </div>
        <div>
          <Label>{t("ntUntil")}</Label>
          <Segmented value={m.ends ? "at" : "never"} onChange={(v) => set({ ...m, ends: v === "at" })}
            options={[{ value: "never", label: t("ntNoEnd") }, { value: "at", label: t("ntEndAt") }]} />
          {m.ends && (
            <Input type="datetime-local" dir="ltr" className="num mt-2" value={m.endAt} min={localInput(Math.max(nowS(), startOf(m)) + 120)} max={localInput(nowS() + 365 * 86400)}
              onChange={(e) => set({ ...m, endAt: e.target.value })} aria-label={t("ntUntil")} />
          )}
          <p className="mt-1.5 text-[12px] text-ink3 leading-relaxed">{t("ntUntilHint")}</p>
        </div>
      </div>
    </div>
  );
}

// ---------------------------------------------------------------- preview

// The preview speaks the app's language, not the panel's: these are the
// app's own words for the tap, roughly.
const tapWords: Record<NoticeAction["type"], Record<NoticeLang, string>> = {
  link: { fa: "باز کردن", en: "Open", zh: "打开", ru: "Открыть", ar: "فتح", tr: "Aç", ur: "کھولیں", my: "ဖွင့်ရန်", tk: "Aç" },
  renew: { fa: "تمدید", en: "Renew", zh: "续订", ru: "Продлить", ar: "تجديد", tr: "Yenile", ur: "تجدید", my: "သက်တမ်းတိုးရန်", tk: "Uzalt" },
  update: { fa: "به‌روزرسانی", en: "Update", zh: "更新", ru: "Обновить", ar: "تحديث", tr: "Güncelle", ur: "اپ ڈیٹ", my: "အပ်ဒိတ်", tk: "Täzele" },
  emergency: { fa: "کانفیگ‌های 🆘", en: "🆘 configs", zh: "🆘 配置", ru: "Конфигурации 🆘", ar: "إعدادات 🆘", tr: "🆘 yapılandırmaları", ur: "🆘 کنفیگز", my: "🆘 configs", tk: "🆘 konfigurasiýalar" },
  server: { fa: "دیدن سرور", en: "See the server", zh: "查看服务器", ru: "Открыть сервер", ar: "عرض الخادم", tr: "Sunucuyu gör", ur: "سرور دیکھیں", my: "ဆာဗာကြည့်ရန်", tk: "Serweri gör" },
};
const faDigits = (s: string) => s.replace(/\d/g, (d) => "۰۱۲۳۴۵۶۷۸۹"[+d]).replace(/\./g, "٫");
const sampleName: Partial<Record<NoticeLang, string>> = { fa: "علی", ur: "علی", ar: "علي" };
/** A text filled in for a sample user, as the panel fills it in the language the text is in (Persian digits only in Persian). */
const sample = (s: string, lang: NoticeLang) => s
  .replace(/\{name\}/g, sampleName[lang] ?? "Ali")
  .replace(/\{days\}/g, lang === "fa" ? faDigits("12") : "12")
  .replace(/\{data\}/g, lang === "fa" ? faDigits("23.40") + " GiB" : "23.40 GiB");

/** The language of the text the app shows for lang (textIn's choice). */
const shownLang = (t: Texts | undefined, lang: NoticeLang): NoticeLang =>
  [lang, "en" as const, ...order].find((l) => (t?.[l] ?? "").trim() !== "") ?? lang;

/** The texts the app shows in a language: its own, else English's, else the first written. */
export function noticeTexts(x: { title?: Texts; body?: Texts }, lang: NoticeLang) {
  return { title: textIn(x.title, lang), body: textIn(x.body, lang) };
}

/** How the app shows the notification: on the phone, then in its inbox. */
export function AppPreview({ m, lang }: { m: AppMsg; lang: NoticeLang }) {
  const { t } = useI18n();
  const tx = noticeTexts(m, lang);
  const title = sample(tx.title, shownLang(m.title, lang)), body = sample(tx.body, shownLang(m.body, lang));
  const tap = m.act ? tapWords[m.act][lang] : "";
  const empty = !title && !body;
  return (
    <div dir={langDir(lang)} lang={lang}
      className="rounded-2xl p-4 min-h-48 bg-[linear-gradient(160deg,color-mix(in_oklab,var(--primary)_12%,transparent),color-mix(in_oklab,var(--cyan)_8%,transparent))] border border-hair">
      {empty ? (
        <p className="text-[13px] text-ink3 text-center py-12">{t("ntPreviewEmpty")}</p>
      ) : (
        <>
          <div className="text-[11.5px] text-ink3 mb-1.5">{t("ntPreviewPhone")}</div>
          <div className={cx("rounded-[18px] bg-panel2 border px-3.5 py-3 shadow-[0_10px_28px_-18px_rgba(0,0,0,.7)]", m.priority === "high" ? "border-primary/45" : "border-hair", m.priority === "low" && "opacity-80")}>
            <div className="flex items-center gap-1.5 text-[11.5px] text-ink3">
              <Logo height={14} />
              <span dir="ltr">Dunvex</span>
              <span aria-hidden>·</span>
              <span>{t("ntJustNow")}</span>
              {m.priority === "high" && <BellRing className="size-3.5 ms-auto text-primary2" aria-label={t("ntPrHigh")} />}
            </div>
            {title && <div dir="auto" className="mt-1 text-[14px] font-semibold leading-snug [overflow-wrap:anywhere]">{title}</div>}
            {body && <div dir="auto" className="mt-0.5 text-[13px] text-ink2 leading-relaxed line-clamp-3 whitespace-pre-wrap [overflow-wrap:anywhere]">{body}</div>}
            {tap && <div className="mt-2 pt-2 border-t border-hair text-[12.5px] font-semibold text-primary2">{tap}</div>}
          </div>

          <div className="mt-4 text-[11.5px] text-ink3 mb-1.5 inline-flex items-center gap-1.5"><Inbox className="size-3.5" />{t("ntPreviewInbox")}</div>
          <div className="rounded-xl bg-panel/70 border border-hair px-3.5 py-3 flex gap-2.5">
            <span className="mt-1.5 size-2 rounded-full bg-primary2 shrink-0" aria-hidden />
            <div className="min-w-0 flex-1">
              {title && <div dir="auto" className="text-[13.5px] font-semibold leading-snug [overflow-wrap:anywhere]">{title}</div>}
              {body && <div dir="auto" className="mt-0.5 text-[13px] text-ink2 leading-relaxed whitespace-pre-wrap [overflow-wrap:anywhere]">{body}</div>}
              {tap && <span className="mt-2 inline-flex items-center h-7 px-3 rounded-lg bg-primary/15 border border-primary/40 text-[12.5px] font-medium">{tap}</span>}
            </div>
          </div>
        </>
      )}
    </div>
  );
}

// ---------------------------------------------------------------- the notifications sent

const audKey: Record<string, Key> = { all: "bcAll", active: "bcActive", ending: "bcEnding", ended: "bcEnded", selected: "bcSelected", tag: "bcByTag", plan: "ntByPlan" };
const actKey: Record<string, Key> = { link: "ntActLink", renew: "ntActRenew", update: "ntActUpdate", emergency: "ntActEmergency", server: "ntActServer" };
const prioColor: Record<string, string> = { high: "var(--primary2)", low: "var(--color-ink3)" };

export const noticeLive = (x: AppNotice, now = nowS()) => !x.canceledAt && (!x.expireAt || x.expireAt > now);

/** One sent (or scheduled) notification: what it said, who got it, delivered and read. */
export function NoticeRow({ x, onTakeBack, plans }: { x: AppNotice; onTakeBack?: (x: AppNotice) => void; plans?: { id: number; name: string }[] }) {
  const { t, lang } = useI18n();
  const tx = noticeTexts(x, lang);
  const langs = x.rule ? [] : writtenLangs(x);
  const now = nowS();
  const scheduled = !x.startedAt && !x.canceledAt;
  const ended = !x.canceledAt && x.expireAt > 0 && x.expireAt <= now;
  let tg: { id?: number; error?: string } | null = null;
  try { tg = x.telegram ? JSON.parse(x.telegram) : null; } catch { tg = null; }
  let act = "";
  try { act = x.action ? JSON.parse(x.action).type ?? "" : ""; } catch { act = ""; }
  const plan = x.audience === "plan" ? plans?.find((p) => p.id === x.planId)?.name : "";
  return (
    <li className="py-3.5 first:pt-1 last:pb-1">
      <div className="flex flex-wrap items-center gap-2 text-[12px] text-ink3">
        <span title={dateTime(x.createdAt, lang)}>{ago(x.createdAt, lang)}</span>
        {x.rule ? <Badge className="h-5 text-[10.5px] px-2" color="var(--color-cyan)">{t("ntAuto")}</Badge> : <>
          {x.by && <><span>·</span><bdi dir="ltr">{x.by}</bdi></>}
          <Badge className="h-5 text-[10.5px] px-2" color="var(--color-cyan)">
            {t(audKey[x.audience] ?? "bcSelected")}
            {x.audience === "tag" && x.tag && <> · <bdi className="chip-tag">#{x.tag}</bdi></>}
            {plan && <> · <bdi>{plan}</bdi></>}
          </Badge>
        </>}
        {x.channel === "both" && <Badge className="h-5 text-[10.5px] px-2" color="var(--color-ink2)">{t("ntTelegramToo")}</Badge>}
        {x.priority !== "normal" && <Badge className="h-5 text-[10.5px] px-2" color={prioColor[x.priority]}>{t(x.priority === "high" ? "ntPrHigh" : "ntPrLow")}</Badge>}
        {act && <Badge className="h-5 text-[10.5px] px-2" color="var(--color-ink2)">{t(actKey[act] ?? "ntAction")}</Badge>}
        {langs.length > 0 && <span className="mono text-[11px] uppercase tracking-wide" dir="ltr" title={langs.map(langName).join(" · ")} aria-label={t("ntLangs")}>{langs.join(" · ")}</span>}
        {scheduled && <Badge className="h-5 text-[10.5px] px-2" color="var(--warn)" icon={<CalendarClock className="size-3" />}>{t("ntScheduledFor").replace("{when}", dateTime(x.startAt, lang))}</Badge>}
        {x.canceledAt ? <Badge className="h-5 text-[10.5px] px-2" color="var(--warn)">{t("ntTakenBack")}</Badge> : null}
        {ended && <Badge className="h-5 text-[10.5px] px-2" color="var(--color-ink3)">{t("ntEnded")}</Badge>}
        {!ended && !x.canceledAt && x.expireAt > 0 && <span className="inline-flex items-center gap-1"><Hourglass className="size-3" />{t("ntEndsAt").replace("{when}", dateTime(x.expireAt, lang))}</span>}
        {onTakeBack && noticeLive(x, now) && (
          <Button size="sm" variant="quiet" className="ms-auto !h-7 hover:!text-bad hover:!bg-bad/10" icon={<Undo2 className="size-3.5" />} onClick={() => onTakeBack(x)}>{t("ntTakeBack")}</Button>
        )}
      </div>
      {tx.title && <p dir="auto" className="mt-1.5 text-[13.5px] font-semibold text-ink [overflow-wrap:anywhere]">{tx.title}</p>}
      {tx.body && <p dir="auto" className="mt-0.5 text-[13px] text-ink2 line-clamp-2 whitespace-pre-wrap [overflow-wrap:anywhere]">{tx.body}</p>}
      {!scheduled && <NoticeStats x={x} className="mt-2" />}
      {tg?.error && <p className="mt-1.5 text-[12px] text-bad">{t("ntTelegramErr").replace("{e}", tg.error)}</p>}
      {x.channel === "both" && x.startedAt > 0 && !x.canceledAt && tg && !tg.id && !tg.error && <p className="mt-1.5 text-[12px] text-warn">{t("ntTelegramWait")}</p>}
    </li>
  );
}

const pct = (v: number, of: number) => `${of > 0 ? Math.min(100, (v / of) * 100) : 0}%`;

/** Recipients, delivered and read, with a bar for how far it got. */
export function NoticeStats({ x, className }: { x: { total: number; delivered: number; read: number }; className?: string }) {
  const { t, n } = useI18n();
  return (
    <div className={className}>
      <div className="flex flex-wrap gap-x-4 gap-y-1 text-[12.5px]">
        <span className="inline-flex items-center gap-1.5 text-ink2"><UsersIcon className="size-3.5" />{t("ntTotal")} <b className="num">{n(x.total)}</b></span>
        <span className="inline-flex items-center gap-1.5 text-online"><CheckCheck className="size-3.5" />{t("bcDelivered")} <b className="num">{n(x.delivered)}</b></span>
        <span className="inline-flex items-center gap-1.5 text-primary2"><Eye className="size-3.5" />{t("ntRead")} <b className="num">{n(x.read)}</b></span>
      </div>
      {x.total > 0 && (
        <div className="mt-1.5 relative h-[5px] max-w-md rounded-full bg-fg/[.07] overflow-hidden" aria-hidden>
          <div className="absolute inset-y-0 start-0 rounded-full bg-online/55 transition-[width] duration-700" style={{ width: pct(x.delivered, x.total) }} />
          <div className="absolute inset-y-0 start-0 rounded-full bg-primary2 transition-[width] duration-700" style={{ width: pct(x.read, x.total) }} />
        </div>
      )}
    </div>
  );
}

/** The app notifications sent from this page, with taking one back. */
export function NoticeHistory({ list, onChange, plans }: { list: AppNotice[]; onChange: () => void; plans?: { id: number; name: string }[] }) {
  const { t, n } = useI18n();
  const toast = useToast();
  const confirm = useConfirm();
  const takeBack = async (x: AppNotice) => {
    if (!(await confirm({ title: t("ntTakeBackQ"), body: t("ntTakeBackBody"), confirmLabel: t("ntTakeBack"), danger: true }))) return;
    api(`broadcasts/app/${x.id}/cancel`, { method: "POST" }).then(onChange).catch((e) => toast(e.message, "error"));
  };
  return (
    <Panel icon={<BellRing className="size-4" />} title={t("ntNotices")} sub={list.length ? n(list.length) : undefined}>
      {list.length === 0 ? (
        <p className="text-[13px] text-ink3 py-6 text-center">{t("ntNoticesEmpty")}</p>
      ) : (
        <ul className="flex flex-col divide-y divide-hair">
          {list.map((x) => <NoticeRow key={x.id} x={x} onTakeBack={takeBack} plans={plans} />)}
        </ul>
      )}
    </Panel>
  );
}

/** The panel's enabled lines, for "show a server" (admins only: resellers cannot list them). */
export function useLines(on: boolean): Inbound[] | null {
  const [list, setList] = useState<Inbound[] | null>(null);
  useEffect(() => {
    if (!on || list) return;
    api<Inbound[]>("inbounds").then((l) => setList(l.filter((i) => i.enabled))).catch(() => setList([]));
  }, [on, list]);
  return list;
}
