import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { Bot, CalendarClock, CircleAlert, CircleCheck, CircleSlash, Megaphone, Package, Send, Smartphone, Square, Tags, TestTube2, UserRound, UserX, Users as UsersIcon } from "lucide-react";
import { api, type AppNotice, type AudienceCount, type BroadcastAudience, type BroadcastChannel, type BroadcastInfo, type BroadcastRun, type NoticeLang } from "../lib/api";
import { given } from "../lib/digits";
import { ago, cx, dateTime } from "../lib/format";
import { useI18n, type Key } from "../lib/i18n";
import { Badge, Button, Chip, Empty, Input, Label, Meter, Panel, Segmented, Skeleton, Textarea, Toggle, useConfirm, useToast } from "../components/ui";
import { PageHead, can, navigate, useSession } from "../App";
import { TagChip, sameTag } from "../components/Tags";
import { AppCompose, AppPreview, NOTICE_LANGS, NoticeHistory, appMsgBody, appMsgOk, emptyAppMsg, startOf, useLines, type AppMsg } from "../components/AppNotify";

const MAX = 3500;
const audiences: { id: Exclude<BroadcastAudience, "selected" | "tag" | "plan">; key: Key; hint: Key; icon: typeof UsersIcon; color: string }[] = [
  { id: "all", key: "bcAll", hint: "bcAllHint", icon: UsersIcon, color: "var(--primary2)" },
  { id: "active", key: "bcActive", hint: "bcActiveHint", icon: CircleCheck, color: "var(--ok)" },
  { id: "ending", key: "bcEnding", hint: "bcEndingHint", icon: CircleAlert, color: "var(--warn)" },
  { id: "ended", key: "bcEnded", hint: "bcEndedHint", icon: UserX, color: "var(--bad)" },
];
const placeholders = ["{name}", "{days}", "{data}", "{link}"] as const;

/** How many of an audience a channel reaches now. */
const reachOf = (c: AudienceCount | null | undefined, ch: BroadcastChannel) =>
  !c ? null : { users: c.users, reach: ch === "telegram" ? c.linked : ch === "app" ? c.app : c.either ?? c.linked };

/** Broadcast: one message to many users, through the Telegram bot, the Dunvex app or both. */
export function BroadcastPage({ arg }: { arg?: string }) {
  const { t, n, lang } = useI18n();
  const { me } = useSession();
  const toast = useToast();
  const confirm = useConfirm();
  const isAdmin = can(me.admin.role, "admin");
  const picked = useMemo(() => (arg?.startsWith("u") ? arg.slice(1).split("-").map(Number).filter((x) => x > 0) : []), [arg]);
  const [info, setInfo] = useState<BroadcastInfo | null>(null);
  const [err, setErr] = useState("");
  const [aud, setAud] = useState<BroadcastAudience>(picked.length ? "selected" : "all");
  const [days, setDays] = useState(7);
  const [text, setText] = useState("");
  const [html, setHtml] = useState(false);
  const [button, setButton] = useState(true);
  const [busy, setBusy] = useState("");
  const [sel, setSel] = useState<AudienceCount | null>(null);
  const [tag, setTag] = useState("");
  const [plan, setPlan] = useState(0);
  const [ch, setCh] = useState<BroadcastChannel | "">("");
  const [msg, setMsg] = useState<AppMsg>(emptyAppMsg);
  const [edLang, setEdLang] = useState<NoticeLang>(lang);
  const area = useRef<HTMLTextAreaElement>(null);

  const load = useCallback(() => api<BroadcastInfo>(`broadcasts?days=${days}`).then((r) => { setInfo(r); setErr(""); }).catch((e) => setErr(e.message)), [days]);
  useEffect(() => { load(); }, [load]);
  const running = info?.history.find((x) => !x.done);
  useEffect(() => {
    if (!running) return;
    const id = setInterval(load, 1500);
    return () => clearInterval(id);
  }, [running, load]);
  useEffect(() => {
    if (!picked.length) return;
    api<AudienceCount>("broadcasts/count", { body: { userIds: picked } }).then(setSel).catch(() => {});
  }, [picked]);

  // the tag audience starts on the most used tag
  useEffect(() => {
    const tags = info?.tags ?? [];
    if (tags.length && !tags.some((x) => sameTag(x.tag, tag))) setTag(tags[0].tag);
  }, [info, tag]);
  // the plan audience starts on the plan with the most users
  useEffect(() => {
    const plans = info?.plans ?? [];
    if (plans.length && !plans.some((x) => x.id === plan)) setPlan([...plans].sort((a, b) => b.users - a.users)[0].id);
  }, [info, plan]);
  const configured = !!info?.bot?.configured;
  // the channel: Telegram as before when the bot is set up, otherwise the app
  useEffect(() => { if (info && !ch) setCh(configured ? "telegram" : "app"); }, [info, ch, configured]);
  const channel: BroadcastChannel = configured ? ch || "telegram" : "app";
  const app = channel !== "telegram";
  const lines = useLines(app && msg.act === "server" && isAdmin);
  const tagCount = info?.tags?.find((x) => sameTag(x.tag, tag));
  const planCount = info?.plans?.find((x) => x.id === plan);
  const count = aud === "selected" ? sel : aud === "tag" ? tagCount : aud === "plan" ? planCount : info?.counts[aud];
  const req = () => ({ text, html, audience: aud, userIds: aud === "selected" ? picked : [], tag: aud === "tag" ? tag : "", plan: aud === "plan" ? plan : 0, days, button });
  const appReq = () => ({ ...req(), text: "", html: false, channel, app: appMsgBody(msg, lines) });
  const insert = (p: string) => {
    const el = area.current;
    if (!el) return setText(text + p);
    const s = el.selectionStart ?? text.length, e = el.selectionEnd ?? text.length;
    setText(text.slice(0, s) + p + text.slice(e));
    requestAnimationFrame(() => { el.focus(); el.setSelectionRange(s + p.length, s + p.length); });
  };
  const test = () => {
    setBusy("test");
    api<{ sent: number }>("broadcasts", { body: { ...(app ? appReq() : req()), test: true } })
      .then((r) => toast(t("bcTestSent").replace("{n}", n(r.sent))))
      .catch((e) => toast(e.message, "error")).finally(() => setBusy(""));
  };
  const send = async () => {
    const who = count?.linked ?? 0;
    if (!(await confirm({ title: t("bcConfirm").replace("{n}", n(who)), body: t("bcConfirmBody"), confirmLabel: t("bcSendNow") }))) return;
    setBusy("send");
    api<BroadcastRun>("broadcasts", { body: req() })
      .then(() => { toast(t("bcStarted")); setText(""); load(); })
      .catch((e) => toast(e.message, "error")).finally(() => setBusy(""));
  };
  const sendApp = async () => {
    const start = startOf(msg);
    const ok = start
      ? await confirm({ title: t("ntConfirmLater").replace("{when}", dateTime(start, lang)), body: t("ntConfirmLaterBody"), confirmLabel: t("ntScheduleFor").replace("{n}", n(count?.users ?? 0)) })
      : await confirm({ title: t("ntConfirmApp").replace("{n}", n(count?.users ?? 0)),
          body: t("ntConfirmAppBody").replace("{app}", n(count?.app ?? 0)) + (channel === "both" ? " " + t("bcConfirmBody") : ""), confirmLabel: t("bcSendNow") });
    if (!ok) return;
    setBusy("send");
    api<AppNotice>("broadcasts", { body: appReq() })
      .then(() => { toast(t(start ? "ntScheduled" : "ntSent")); setMsg(emptyAppMsg()); load(); })
      .catch((e) => toast(e.message, "error")).finally(() => setBusy(""));
  };
  const stop = (id: number) => api(`broadcasts/${id}/cancel`, { method: "POST" }).then(load).catch((e) => toast(e.message, "error"));

  if (!info) return err ? <Empty icon={<Megaphone className="size-7" />} title={err} /> : <div className="grid gap-4"><Skeleton className="h-16" /><Skeleton className="h-96" /></div>;
  const linkedAll = info.counts.all.linked, usersAll = info.counts.all.users;
  const appOk = appMsgOk(msg, lines);
  const owner = can(me.admin.role, "owner");

  return (
    <div>
      <PageHead title={t("broadcast")}
        sub={
          <span className="inline-flex flex-wrap items-center gap-x-3 gap-y-1">
            {configured && info.bot?.username && <span className="inline-flex items-center gap-1.5"><Bot className="size-3.5 text-ink3" /><bdi dir="ltr">@{info.bot.username}</bdi></span>}
            {configured && <span>{t("bcReach").replace("{linked}", n(linkedAll)).replace("{users}", n(usersAll))}</span>}
            <span className="inline-flex items-center gap-1.5"><Smartphone className="size-3.5 text-ink3" />{t("ntReachApp").replace("{app}", n(info.counts.all.app ?? 0)).replace("{users}", n(usersAll))}</span>
          </span>
        } />

        <div className="flex flex-col gap-[var(--gap)]">
          {running && <Progress run={running} onStop={() => stop(running.id)} />}

          <div className="grid gap-[var(--gap)] xl:grid-cols-12 items-start">
            <Panel className="xl:col-span-7" icon={<Megaphone className="size-4" />} title={t("bcCompose")}>
              <Label>{t("ntChannel")}</Label>
              <Segmented value={channel} onChange={(v) => setCh(v)}
                options={(configured ? (["telegram", "app", "both"] as const) : (["app"] as const)).map((c) => ({
                  value: c, label: <span className="inline-flex items-center gap-1.5">{c === "telegram" ? <Send className="size-3.5" /> : c === "app" ? <Smartphone className="size-3.5" /> : <Megaphone className="size-3.5" />}{t(c === "telegram" ? "ntChTelegram" : c === "app" ? "ntChApp" : "ntChBoth")}</span>,
                }))} />
              <p className="mt-2 mb-5 text-[12px] text-ink3 leading-relaxed">
                {t(channel === "telegram" ? "ntChTelegramHint" : channel === "app" ? "ntChAppHint" : "ntChBothHint")}
                {!configured && <> {t("ntNoBotChannel")}{owner && <> <button type="button" className="text-primary2 hover:underline" onClick={() => navigate("settings", "telegram")}>{t("bcSetUpBot")}</button></>}</>}
              </p>

              <Label>{t("bcWho")}</Label>
              <div className="grid grid-cols-2 sm:grid-cols-4 gap-2.5">
                {picked.length > 0 && (
                  <AudienceCard on={aud === "selected"} onClick={() => setAud("selected")} icon={<UserRound className="size-4" />} color="var(--color-cyan)"
                    label={t("bcSelected")} count={reachOf(sel, channel)} className="col-span-2 sm:col-span-4" />
                )}
                {audiences.map((a) => (
                  <AudienceCard key={a.id} on={aud === a.id} onClick={() => setAud(a.id)} icon={<a.icon className="size-4" />} color={a.color}
                    label={t(a.key)} count={reachOf(info.counts[a.id], channel)} title={t(a.hint)} />
                ))}
                {(info.tags?.length ?? 0) > 0 && (
                  <AudienceCard on={aud === "tag"} onClick={() => setAud("tag")} icon={<Tags className="size-4" />} color="var(--cyan)"
                    label={aud === "tag" && tag ? <>{t("bcByTag")} · <bdi className="chip-tag">#{tag}</bdi></> : t("bcByTag")} count={reachOf(tagCount, channel)} title={t("bcTagHint")} className="col-span-2 sm:col-span-4" />
                )}
                {(info.plans?.length ?? 0) > 0 && (
                  <AudienceCard on={aud === "plan"} onClick={() => setAud("plan")} icon={<Package className="size-4" />} color="var(--primary2)"
                    label={aud === "plan" && planCount ? <>{t("ntByPlan")} · <bdi>{planCount.name}</bdi></> : t("ntByPlan")} count={reachOf(planCount, channel)} title={t("ntPlanHint")} className="col-span-2 sm:col-span-4" />
                )}
              </div>
              {aud === "tag" && (info.tags?.length ?? 0) > 0 && (
                <div className="mt-2.5 flex flex-wrap gap-1.5" role="group" aria-label={t("bcByTag")}>
                  {info.tags!.map((x) => (
                    <TagChip key={x.tag} tag={x.tag} count={reachOf(x, channel)?.reach} active={sameTag(x.tag, tag)} onClick={() => setTag(x.tag)}
                      title={channel === "telegram" ? t("bcTagReach").replace("{linked}", n(x.linked)).replace("{users}", n(x.users)) : t("ntReachApp").replace("{app}", n(x.app ?? 0)).replace("{users}", n(x.users))} />
                  ))}
                </div>
              )}
              {aud === "plan" && (info.plans?.length ?? 0) > 0 && (
                <div className="mt-2.5 flex flex-wrap gap-1.5" role="group" aria-label={t("ntByPlan")}>
                  {info.plans!.map((x) => (
                    <Chip key={x.id} active={x.id === plan} onClick={() => setPlan(x.id)} count={reachOf(x, channel)?.reach}><bdi className="truncate">{x.name}</bdi></Chip>
                  ))}
                </div>
              )}
              <p className="mt-2 text-[12px] text-ink3 leading-relaxed">
                {aud === "ending" ? (
                  <span className="inline-flex flex-wrap items-center gap-2">
                    {t("bcEndingHint")}
                    <span className="inline-flex items-center gap-1.5">{t("bcWithin")}
                      <Input type="number" min={1} max={60} inputMode="numeric" value={days} onChange={(e) => setDays(Math.max(1, Math.min(60, given(e.target.value) || 7)))} className="num !h-8 !w-16 text-center" />
                      {t("days")}</span>
                  </span>
                ) : aud === "selected" ? t("bcSelectedHint") : aud === "tag" ? t("bcTagHint") : aud === "plan" ? t("ntPlanHint") : t(audiences.find((a) => a.id === aud)!.hint)}
                {" "}{t(channel === "telegram" ? "bcOnlyLinked" : channel === "app" ? "ntOnlyApp" : "ntOnlyEither")}
              </p>

              {app ? (
                <div className="mt-5">
                  <AppCompose m={msg} set={setMsg} lang={edLang} setLang={setEdLang} release={info.app?.release ?? ""} servers={lines} canPickServer={isAdmin} />
                  {channel === "both" && (
                    <div className="mt-5 flex flex-col gap-3">
                      <Toggle checked={button} onChange={setButton} label={t("bcButton")} hint={t("bcButtonHint")} />
                      <p className="text-[12px] text-ink3">{t("ntBothTelegram")}</p>
                    </div>
                  )}
                </div>
              ) : (<>
              <div className="mt-5">
                <Label hint={<span className={cx("num", text.length > MAX && "text-bad")}>{n(text.length)} / {n(MAX)}</span>}>{t("bcMessage")}</Label>
                <Textarea ref={area} data-log dir="auto" rows={8} value={text} onChange={(e) => setText(e.target.value)} placeholder={t("bcPlaceholder")} className="leading-relaxed" />
                <div className="mt-2 flex flex-wrap items-center gap-1.5">
                  <span className="text-[12px] text-ink3 me-1">{t("bcInsert")}</span>
                  {placeholders.map((p) => (
                    <button key={p} type="button" onClick={() => insert(p)} title={t(("bcPh_" + p.slice(1, -1)) as Key)}
                      className="mono text-[12px] h-7 px-2.5 rounded-lg border border-hair bg-fg/[.03] hover:bg-fg/[.07] text-ink2" dir="ltr">{p}</button>
                  ))}
                </div>
              </div>

              <div className="mt-5 flex flex-col gap-3">
                <Toggle checked={html} onChange={setHtml} label={t("bcHtml")} hint={t("bcHtmlHint")} />
                <Toggle checked={button} onChange={setButton} label={t("bcButton")} hint={t("bcButtonHint")} />
              </div>
              </>)}

              <div className="mt-6 pt-4 border-t border-hair flex flex-wrap items-center justify-end gap-2">
                {isAdmin && channel !== "app" && (
                  <Button icon={<TestTube2 className="size-4" />} loading={busy === "test"} title={channel === "both" ? t("ntTestBoth") : undefined}
                    disabled={(channel === "both" ? !appOk : !text.trim()) || !!busy} onClick={test}>{t("bcTest")}</Button>
                )}
                {app ? (
                  <Button variant="primary" icon={msg.later ? <CalendarClock className="size-4" /> : <Send className="size-4" />} loading={busy === "send"}
                    disabled={!appOk || !count?.users || !!busy} onClick={sendApp}>
                    {t(msg.later ? "ntScheduleFor" : "bcSendTo").replace("{n}", n(count?.users ?? 0))}
                  </Button>
                ) : (
                  <Button variant="primary" icon={<Send className="size-4" />} loading={busy === "send"}
                    disabled={!text.trim() || text.length > MAX || !count?.linked || !!running || !!busy} onClick={send}>
                    {t("bcSendTo").replace("{n}", n(count?.linked ?? 0))}
                  </Button>
                )}
              </div>
              {channel !== "app" && !info.userBot && <p className="mt-3 text-[12px] text-warn">{t("bcUserBotOff")}</p>}
            </Panel>

            {/* the panel itself is position:relative, so the sticky part is its wrapper */}
            <div className="xl:col-span-5 xl:sticky xl:top-24">
              <Panel title={t("bcPreview")} sub={t("bcPreviewSub")}>
                {app ? <AppPreview m={msg} lang={edLang} /> : <TelegramPreview text={text} html={html} button={button} />}
                {channel === "both" && (
                  <div className="mt-4">
                    <div className="text-[11.5px] text-ink3 mb-1.5 inline-flex items-center gap-1.5"><Send className="size-3.5" />{t("ntChTelegram")}</div>
                    <TelegramPreview text={bothText(msg, info.bot?.lang === "en" ? "en" : "fa")} html button={button} />
                  </div>
                )}
              </Panel>
            </div>
          </div>

          {(app || info.notices.length > 0) && <NoticeHistory list={info.notices} onChange={load} plans={info.plans} />}
          {configured && <History list={info.history} />}
        </div>
    </div>
  );
}

function AudienceCard({ on, onClick, icon, color, label, count, title, className }: {
  on: boolean; onClick: () => void; icon: ReactNode; color: string; label: ReactNode; count?: { users: number; reach: number } | null; title?: string; className?: string;
}) {
  const { n } = useI18n();
  return (
    <button type="button" onClick={onClick} title={title} aria-pressed={on}
      className={cx("text-start rounded-2xl border px-3 py-2.5 transition-[background-color,border-color] duration-150", className,
        on ? "border-primary/50 bg-primary/12" : "border-hair bg-fg/[.02] hover:bg-fg/[.05]")}>
      <div className="flex items-center gap-2 text-[13px] font-medium">
        <span className="grid place-items-center size-7 rounded-lg shrink-0" style={{ color, background: `color-mix(in oklab, ${color} 14%, transparent)` }}>{icon}</span>
        <span className="leading-snug line-clamp-2">{label}</span>
      </div>
      <div className="mt-2 num text-[20px] font-bold leading-none">{count ? n(count.reach) : "—"}
        <span className="text-[12px] font-normal text-ink3"> / {count ? n(count.users) : "—"}</span>
      </div>
    </button>
  );
}

// ---------------------------------------------------------------- preview

const esc = (s: string) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
/** A "both" as Telegram gets it: the title in bold, then the text, in the bot's language, else English, else the
 * first language written (pairIn and telegramText on the server). */
const bothText = (m: AppMsg, lang: NoticeLang) => {
  const l = [lang, "en" as const, ...NOTICE_LANGS.map((x) => x.code)].find((c) => (m.title[c] ?? "").trim() || (m.body[c] ?? "").trim());
  const title = l ? (m.title[l] ?? "").trim() : "", body = l ? (m.body[l] ?? "").trim() : "";
  return ((title ? "<b>" + esc(title) + "</b>\n\n" : "") + esc(body)).trim();
};

const SAMPLE: Record<string, string> = { "{name}": "ali", "{days}": "12", "{data}": "23.40 GiB", "{link}": "https://example.com/sub/a1b2c3" };

/** The message as a user's Telegram shows it: Telegram's HTML tags drawn, the rest as text. */
function TelegramPreview({ text, html, button }: { text: string; html: boolean; button: boolean }) {
  const { t } = useI18n();
  const filled = text.replace(/\{(name|days|data|link)\}/g, (m) => SAMPLE[m]);
  return (
    <div className="rounded-2xl p-4 min-h-48 bg-[linear-gradient(160deg,color-mix(in_oklab,var(--cyan)_10%,transparent),color-mix(in_oklab,var(--primary)_8%,transparent))] border border-hair">
      {!text.trim() ? (
        <p className="text-[13px] text-ink3 text-center py-12">{t("bcPreviewEmpty")}</p>
      ) : (
        <div className="max-w-[92%]">
          <div data-log dir="auto" className="rounded-2xl rounded-ss-md bg-panel2 border border-hair px-3.5 py-2.5 text-[14px] leading-[1.75] whitespace-pre-wrap [overflow-wrap:anywhere] shadow-[0_8px_24px_-16px_rgba(0,0,0,.6)]">
            {html ? renderHTML(filled) : filled}
          </div>
          {button && (
            <div className="mt-1.5 rounded-xl bg-fg/[.07] border border-hair text-center text-[13px] py-2 text-ink2">{t("bcAccountButton")}</div>
          )}
        </div>
      )}
    </div>
  );
}

const entity = (s: string) => s.replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&quot;/g, '"').replace(/&amp;/g, "&");
const tagRe = /<(\/?)([a-zA-Z][a-zA-Z0-9-]*)((?:\s[^<>]*)?)>/g;

/** Draws Telegram's tags; anything else shows as written. */
function renderHTML(s: string): ReactNode {
  type Node = { tag: string; attrs: string; kids: ReactNode[] };
  const root: Node = { tag: "", attrs: "", kids: [] };
  const stack: Node[] = [root];
  let last = 0, key = 0;
  const top = () => stack[stack.length - 1];
  const close = (n: Node): ReactNode => {
    const k = key++;
    const href = /href\s*=\s*"([^"]*)"/.exec(n.attrs)?.[1] ?? "";
    switch (n.tag) {
      case "b": case "strong": return <strong key={k}>{n.kids}</strong>;
      case "i": case "em": return <em key={k}>{n.kids}</em>;
      case "u": case "ins": return <u key={k}>{n.kids}</u>;
      case "s": case "strike": case "del": return <s key={k}>{n.kids}</s>;
      case "code": return <code key={k} className="mono text-[12.5px] px-1 rounded bg-fg/[.08]">{n.kids}</code>;
      case "pre": return <pre key={k} className="mono text-[12.5px] p-2 rounded-lg bg-fg/[.08] whitespace-pre-wrap">{n.kids}</pre>;
      case "a": return /^(https?:|tg:)/i.test(href) ? <a key={k} href={href} target="_blank" rel="noreferrer" className="text-primary2 underline">{n.kids}</a> : <span key={k}>{n.kids}</span>;
      case "blockquote": return <blockquote key={k} className="border-s-[3px] border-primary2/60 ps-2.5 my-1 text-ink2">{n.kids}</blockquote>;
      case "tg-spoiler": case "span": return <span key={k} className="rounded bg-fg/20 text-transparent hover:text-inherit transition-colors">{n.kids}</span>;
    }
    return <span key={k}>{n.kids}</span>;
  };
  for (const m of s.matchAll(tagRe)) {
    if (m.index! > last) top().kids.push(entity(s.slice(last, m.index)));
    const [, slash, name] = m;
    if (!slash) stack.push({ tag: name.toLowerCase(), attrs: m[3] ?? "", kids: [] });
    else if (stack.length > 1 && top().tag === name.toLowerCase()) { const n = stack.pop()!; top().kids.push(close(n)); }
    else top().kids.push(m[0]);
    last = m.index! + m[0].length;
  }
  if (last < s.length) top().kids.push(entity(s.slice(last)));
  while (stack.length > 1) { const n = stack.pop()!; top().kids.push(close(n)); }
  return root.kids;
}

// ---------------------------------------------------------------- progress and history

function Progress({ run, onStop }: { run: BroadcastRun; onStop: () => void }) {
  const { t, n } = useI18n();
  const doneN = run.sent + run.failed + run.blocked;
  return (
    <Panel icon={<Send className="size-4" />} title={t("bcSending")} sub={t("bcSendingSub").replace("{done}", n(doneN)).replace("{total}", n(run.total))}
      action={<Button size="sm" icon={<Square className="size-3.5" />} onClick={onStop}>{t("bcStop")}</Button>}>
      <Meter value={doneN} max={run.total} color="var(--primary2)" height={8} />
      <Stats run={run} className="mt-3" />
    </Panel>
  );
}

function Stats({ run, className }: { run: BroadcastRun; className?: string }) {
  const { t, n } = useI18n();
  return (
    <div className={cx("flex flex-wrap gap-x-4 gap-y-1 text-[12.5px]", className)}>
      <span className="inline-flex items-center gap-1.5 text-online"><CircleCheck className="size-3.5" />{t("bcDelivered")} <b className="num">{n(run.sent)}</b></span>
      {run.failed > 0 && <span className="inline-flex items-center gap-1.5 text-bad"><CircleAlert className="size-3.5" />{t("bcFailed")} <b className="num">{n(run.failed)}</b></span>}
      {run.blocked > 0 && <span className="inline-flex items-center gap-1.5 text-ink2" title={t("bcBlockedHint")}><CircleSlash className="size-3.5" />{t("bcBlocked")} <b className="num">{n(run.blocked)}</b></span>}
    </div>
  );
}

function History({ list }: { list: BroadcastRun[] }) {
  const { t, lang, n } = useI18n();
  const done = list.filter((x) => x.done);
  return (
    <Panel title={t("bcHistory")} sub={done.length ? n(done.length) : undefined}>
      {done.length === 0 ? (
        <p className="text-[13px] text-ink3 py-6 text-center">{t("bcHistoryEmpty")}</p>
      ) : (
        <ul className="flex flex-col divide-y divide-hair">
          {done.map((x) => {
            const aud = audiences.find((a) => a.id === x.audience);
            return (
              <li key={x.id} className="py-3.5 first:pt-1 last:pb-1">
                <div className="flex flex-wrap items-center gap-2 text-[12px] text-ink3">
                  <span>{ago(x.at, lang)}</span>
                  {x.by && <><span>·</span><bdi dir="ltr">{x.by}</bdi></>}
                  {x.audience === "tag" && x.tag ? (
                    <Badge className="h-5 text-[10.5px] px-2" color="var(--cyan)">{t("bcByTag")} · <bdi className="chip-tag">#{x.tag}</bdi></Badge>
                  ) : (
                    <Badge className="h-5 text-[10.5px] px-2" color={aud?.color ?? "var(--color-cyan)"}>{aud ? t(aud.key) : t("bcSelected")}</Badge>
                  )}
                  {x.html && <Badge className="h-5 text-[10.5px] px-2" color="var(--color-ink2)">HTML</Badge>}
                  {x.canceled && <Badge className="h-5 text-[10.5px] px-2" color="var(--warn)">{t("bcStoppedBadge")}</Badge>}
                  {x.interrupted && <Badge className="h-5 text-[10.5px] px-2" color="var(--warn)">{t("bcInterrupted")}</Badge>}
                  <span className="ms-auto num text-ink2">{n(x.sent)} / {n(x.total)}</span>
                </div>
                <p dir="auto" className="mt-1.5 text-[13.5px] text-ink line-clamp-2 whitespace-pre-wrap [overflow-wrap:anywhere]">{x.html ? entity(x.text.replace(tagRe, "")) : x.text}</p>
                <Stats run={x} className="mt-1.5" />
                {x.errors && x.errors.length > 0 && (
                  <details className="mt-1.5 text-[12px] text-ink3">
                    <summary className="cursor-pointer">{t("bcErrors")}</summary>
                    <ul dir="ltr" className="mt-1 mono text-[11.5px] list-disc ps-5">{x.errors.map((e, i) => <li key={i}>{e}</li>)}</ul>
                  </details>
                )}
              </li>
            );
          })}
        </ul>
      )}
    </Panel>
  );
}
