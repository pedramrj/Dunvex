import { Fragment, useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { CircleAlert, CircleCheck, Cloud, Download, HardDriveDownload, History, KeyRound, Loader2, Lock, RotateCcw, Send, ShieldCheck, Timer, Trash2, Upload } from "lucide-react";
import { answerLost, api, BASE, type BackupFile, type BackupInfo, type BackupRun, type PITRInfo, type RestoreOutcome } from "../lib/api";
import { useConnection } from "../lib/conn";
import { fill, readable, whole } from "../lib/errors";
import { ago, bytes, cx, dateTime, until } from "../lib/format";
import { given } from "../lib/digits";
import { useI18n, type Key } from "../lib/i18n";
import { forgetRestore, noteRestore } from "../lib/restored";
import { Badge, Button, buttonClass, ConfirmButton, CopyField, Dialog, FillFirst, Input, Label, Panel, Select, Skeleton, Toggle, useConfirm, useToast } from "./ui";
import { ErrText } from "./ErrText";
import { MigratePanel } from "./Migrate";

const reasonKey: Record<string, Key> = { schedule: "bkReasonSchedule", manual: "bkReasonManual", update: "bkReasonUpdate" };

// on a phone a button is tall enough for a finger and takes the row; two share one,
// unless the words of one (in some language) need more than its half
const touch = "max-sm:w-full max-sm:h-11";
const half = "max-sm:h-11 max-sm:px-2 max-sm:grow max-sm:basis-[calc(50%-.25rem)]";
const framed = "max-sm:bg-fg/[.035] max-sm:border max-sm:border-hair";

interface Outcome { at: number; error?: string; broken?: boolean }

/** When a restore changed the panel (0: it did not, it was undone). */
const changedAt = (x: Outcome | null) => (x && (!x.error || x.broken) ? x.at : 0);

/** While on, asks the panel about its backups every few seconds, also while it is away: until seen
 *  says that it has what it waits for. */
function useAsking(on: boolean, seen: (r: BackupInfo) => boolean) {
  const look = useRef(seen);
  look.current = seen;
  useEffect(() => {
    if (!on) return;
    let timer = 0, gone = false;
    const again = () => { if (!gone) timer = window.setTimeout(ask, 2500); };
    const ask = () => { api<BackupInfo>("backups").then((r) => { if (!gone && !look.current(r)) again(); }).catch(again); };
    again();
    return () => { gone = true; window.clearTimeout(timer); };
  }, [on]);
}

/** Settings › Backup: the schedule, where copies go, the backups kept here, restore. */
export function BackupsTab() {
  const { t, lang } = useI18n();
  const toast = useToast();
  const { down } = useConnection();
  const [info, setInfo] = useState<BackupInfo | null>(null);
  const [err, setErr] = useState("");
  // the last restore that changed the panel: it brought its own settings
  const [restored, setRestored] = useState(0);
  const take = useCallback((r: BackupInfo) => {
    setInfo(r);
    setErr("");
    setRestored((x) => Math.max(x, changedAt(r.lastRestore), changedAt(r.lastMoment)));
  }, []);
  // another panel's backup given to Restore: the import reads it
  const [theirs, setTheirs] = useState<File | null>(null);
  const load = useCallback(() => api<BackupInfo>("backups").then(take).catch((e) => setErr(e.message)), [take]);
  // also when the panel answers again, and when the page comes back into view: a restore may have run
  useEffect(() => {
    if (down) return;
    load();
    const seen = () => { if (!document.hidden) load(); };
    document.addEventListener("visibilitychange", seen);
    return () => document.removeEventListener("visibilitychange", seen);
  }, [down, load]);
  const says = (to: number) => (to ? t("pitrRestored").replace("{when}", dateTime(to, lang)) : t("bkRestored"));
  const backup = useRestore<string>({ take, last: (r) => r.lastRestore, note: () => noteRestore(), done: () => says(0) });
  const moment = useRestore<number>({ take, last: (r) => r.lastMoment, note: noteRestore, done: says });
  const busy = backup.busy || moment.busy;
  // one that another page asked for, or this one before it was loaded again
  const other = !!info?.restoring && !busy;
  useAsking(other, (r) => { take(r); return !r.restoring; });
  const locked = busy || other; // nothing is saved and no second one begins: it would be lost, or undo the restore
  const since = useRef(-1); // while it runs: the restore before it
  useEffect(() => {
    const before = since.current;
    since.current = other ? restored : -1;
    if (other || before < 0 || restored === before) return;
    const m = info?.lastMoment, to = m && changedAt(m) === restored ? m.target : 0;
    if (!(to ? m : info?.lastRestore)?.error) toast(says(to));
  }, [other]); // eslint-disable-line react-hooks/exhaustive-deps
  const loaded = !!info;
  useEffect(() => { if (info && !info.restoring) forgetRestore(); }, [loaded]); // eslint-disable-line react-hooks/exhaustive-deps
  if (!info) return err ? <ErrText raw={err} className="text-bad" /> : <div className="grid gap-4"><Skeleton className="h-64" /><Skeleton className="h-48" /></div>;
  return (
    <div className="flex flex-col gap-[var(--gap)]">
      {other && (
        <Notice show className="" tone="info" icon={<Loader2 className="size-4 animate-spin" />}>
          <span className="block font-medium text-ink">{t("bkRestoring")}</span>
          <span className="block text-[12.5px] text-ink2">{t("bkRestoringOther")}</span>
        </Notice>
      )}
      {/* the forms start over with what a restore brought, or Save would write the old settings back;
          after one that changed nothing they keep what was typed */}
      <Fragment key={restored}>
        <Schedule info={info} locked={locked} onSaved={take} />
        <BucketPanel info={info} locked={locked} onSaved={take} />
      </Fragment>
      <Stored info={info} restore={backup} locked={locked} reload={load} onTheirs={setTheirs} />
      <MigratePanel given={theirs} locked={locked} />
      <PointInTime info={info} restore={moment} locked={locked} />
      {info.runs.length > 0 && <Runs runs={info.runs} />}
      <p className="text-[12px] text-ink3 leading-relaxed px-1">{t("bkWhat")}</p>
    </div>
  );
}

/** One kind of restore: of a backup (W: its file), or to a moment (W: which). It runs while the panel
 *  restarts, so the page waits for the panel, then for its word on how it went. (A panel that does not
 *  know this browser any more says so on its sign-in page.) */
function useRestore<W>({ take, last, note, done }: {
  take: (r: BackupInfo) => void;
  last: (r: BackupInfo) => Outcome | null; // how the last one of its kind went
  note: (what: W) => void; // for the sign-in page
  done: (what: W) => string; // what to say when it went through
}) {
  const toast = useToast();
  const [sending, setSending] = useState(false);
  // since: when the one before it ran; lost: why its answer did not come
  const [running, setRunning] = useState<{ what: W; since: number; lost: string } | null>(null);
  const [err, setErr] = useState("");
  const none = useRef(0); // answers in a row that know of no restore
  useAsking(!!running, (r) => {
    const l = last(r), ran = (l?.at ?? 0) !== running!.since;
    none.current = r.restoring ? 0 : none.current + 1;
    if (r.restoring || (!ran && none.current < 2)) return false;
    forgetRestore();
    setRunning(null);
    take(r);
    if (!ran) setErr(running!.lost); // the panel knows of none: the request never got there
    else if (!l?.error) toast(done(running!.what));
    return true;
  });

  /** Asks the panel for it (send), after what has to go well before anything is sent (first). When the
   *  answer gets lost the panel may be doing it all the same: only the panel can tell. */
  const begin = async (what: W, send: () => Promise<unknown>, first?: () => Promise<unknown>) => {
    setErr("");
    setSending(true);
    try {
      await first?.();
      // the panel's own word on the last one: another may have run since this page was opened
      const now = await api<BackupInfo>("backups");
      if (now.restoring) return take(now); // one is under way already: the page says so and waits for it
      note(what); // before it is sent: a page that is loaded again in the middle needs it too
      let lost = "";
      await send().catch((e) => {
        if (!answerLost(e)) {
          forgetRestore();
          throw e;
        }
        lost = e.message;
      });
      none.current = 0;
      setRunning({ what, since: last(now)?.at ?? 0, lost });
    } finally {
      setSending(false);
    }
  };
  return { begin, sending, running: running?.what, busy: sending || !!running, err, setErr };
}
type Restore<W> = ReturnType<typeof useRestore<W>>;

function Schedule({ info, locked, onSaved }: { info: BackupInfo; locked: boolean; onSaved: (i: BackupInfo) => void }) {
  const { t, lang, n } = useI18n();
  const toast = useToast();
  const confirm = useConfirm();
  const s = info.settings;
  const [hours, setHours] = useState(String(s.hours));
  const [keep, setKeep] = useState(String(s.keep));
  const [tg, setTg] = useState(s.telegram);
  const [pass, setPass] = useState("");
  const [busy, setBusy] = useState(false);
  const kept = given(keep);
  const gap: Key | undefined = kept === null ? "bkKeep" : undefined;
  const save = (extra: Record<string, unknown> = {}) => {
    if (gap) return;
    setBusy(true);
    return api<BackupInfo>("backups/settings", { method: "PUT", body: { hours: +hours, keep: kept, telegram: tg, ...(pass ? { passphrase: pass } : {}), ...extra } })
      .then((r) => { onSaved(r); setPass(""); toast(t("saved")); })
      .catch((e) => toast(e.message, "error")).finally(() => setBusy(false));
  };
  const last = info.runs[0];
  return (
    <Panel icon={<Timer className="size-4" />} title={t("bkAuto")}
      sub={s.hours > 0 && info.next ? t("bkNext").replace("{in}", until(info.next, lang)) : t("bkOff")}
      action={last && (last.error || !runOK(last)
        ? <Badge color="var(--bad)" icon={<CircleAlert className="size-3.5" />}>{t("bkLastFailed")}</Badge>
        : <Badge color="var(--ok)" icon={<CircleCheck className="size-3.5" />}>{t("bkLastOK").replace("{ago}", ago(last.at, lang))}</Badge>)}>
      <div className="grid sm:grid-cols-2 gap-4">
        <label>
          <Label>{t("bkEvery")}</Label>
          <Select value={hours} onChange={setHours} options={[{ value: "0", label: t("bkByHand") }, ...[1, 2, 3, 6, 12, 24].map((h) => ({ value: String(h), label: t("everyHours").replace("{h}", n(h)) }))]} />
        </label>
        <label><Label hint={t("bkKeepHint")}>{t("bkKeep")}</Label><Input type="number" min={1} max={500} inputMode="numeric" className="num" value={keep} onChange={(e) => setKeep(e.target.value)} /></label>
      </div>
      <div className="mt-5">
        <Toggle checked={tg} onChange={setTg} label={t("bkTelegram")}
          hint={info.telegram.configured ? t("bkTelegramHint").replace("{n}", n(info.telegram.admins)) : t("bkTelegramNoBot")} />
      </div>

      <div className="mt-6 pt-5 border-t border-hair">
        <div className="flex flex-wrap items-center gap-2 mb-2">
          <Lock className="size-4 text-ink2" />
          <span className="text-[14px] font-medium">{t("bkEncrypt")}</span>
          <Badge color={s.encrypted ? "var(--ok)" : "var(--color-ink3)"}>{s.encrypted ? t("bkEncryptedOn") : t("bkEncryptedOff")}</Badge>
        </div>
        <p className="text-[12.5px] text-ink2 leading-relaxed max-w-[72ch]">{t("bkEncryptHelp")}</p>
        <div className="mt-3 flex flex-wrap items-end gap-3">
          <label className="flex-1 min-w-[220px] sm:max-w-sm">
            <Label>{s.encrypted ? t("bkNewPass") : t("bkPass")}</Label>
            <Input type="password" autoComplete="new-password" dir="ltr" value={pass} onChange={(e) => setPass(e.target.value)} placeholder={t("bkPassMin")} />
          </label>
          {s.encrypted && (
            <Button variant="quiet" className={cx(touch, framed)} disabled={busy || locked || !!gap} onClick={async () => {
              if (await confirm({ title: t("bkRemovePass"), body: t("bkRemovePassBody"), confirmLabel: t("bkRemovePass") })) save({ clearPassphrase: true });
            }}>{t("bkRemovePass")}</Button>
          )}
        </div>
        {pass && <p className="mt-2 text-[12px] text-warn leading-relaxed max-w-[72ch]">{t("bkPassWarn")}</p>}
      </div>

      <div className="mt-6 flex items-center justify-end gap-3"><FillFirst gap={gap} /><Button variant="primary" className={touch} loading={busy} disabled={locked || !!gap} onClick={() => save()}>{t("save")}</Button></div>
    </Panel>
  );
}

function BucketPanel({ info, locked, onSaved }: { info: BackupInfo; locked: boolean; onSaved: (i: BackupInfo) => void }) {
  const { t } = useI18n();
  const toast = useToast();
  const b = info.settings.s3;
  const [f, setF] = useState({ endpoint: b.endpoint, region: b.region, bucket: b.bucket, prefix: b.prefix, access: b.access, secret: "" });
  const [busy, setBusy] = useState("");
  const on = !!b.endpoint && !!b.bucket;
  const field = (k: keyof typeof f, label: string, placeholder = "", type = "text") => (
    <label><Label>{label}</Label><Input dir="ltr" type={type} autoComplete="off" className="mono sensitive text-[13px]" value={f[k]} placeholder={placeholder} onChange={(e) => setF({ ...f, [k]: e.target.value })} /></label>
  );
  return (
    <Panel icon={<Cloud className="size-4" />} title={t("bkBucket")} sub={t("bkBucketSub")}
      action={<Badge color={on ? "var(--ok)" : "var(--color-ink3)"}>{on ? t("on") : t("off")}</Badge>}>
      <p className="text-[12.5px] text-ink2 leading-relaxed max-w-[72ch] mb-4">{t("bkBucketHelp")}</p>
      <div className="grid sm:grid-cols-2 gap-4">
        <div className="sm:col-span-2">{field("endpoint", t("bkEndpoint"), "https://<account>.r2.cloudflarestorage.com")}</div>
        {field("bucket", t("bkBucketName"), "dunvex-backups")}
        {field("region", t("bkRegion"), "auto / us-east-1")}
        {field("access", t("bkAccess"))}
        {field("secret", t("bkSecret"), b.secretSet ? t("bkSecretSaved") : "", "password")}
        <div className="sm:col-span-2">{field("prefix", t("bkPrefix"), "panel-1")}</div>
      </div>
      <div className="mt-6 flex flex-wrap sm:items-center sm:justify-end gap-2">
        {on && <ConfirmButton size="md" className={cx(touch, framed, "max-sm:order-last")} icon={<Trash2 className="size-4" />} title={t("bkBucketRemove")} body={t("bkBucketRemoveBody")} disabled={locked}
          onConfirm={() => api<BackupInfo>("backups/settings", { method: "PUT", body: { clearS3: true } }).then((r) => { onSaved(r); setF({ endpoint: "", region: "", bucket: "", prefix: "", access: "", secret: "" }); toast(t("saved")); }).catch((e) => toast(e.message, "error"))}>{t("bkBucketRemove")}</ConfirmButton>}
        <Button className={half} icon={<ShieldCheck className="size-4" />} loading={busy === "check"} disabled={!!busy || !f.endpoint || !f.bucket}
          onClick={() => { setBusy("check"); api("backups/check-bucket", { body: f }).then(() => toast(t("bkBucketOK"))).catch((e) => toast(e.message, "error")).finally(() => setBusy("")); }}>{t("bkCheck")}</Button>
        <Button variant="primary" className={half} loading={busy === "save"} disabled={!!busy || locked || !f.endpoint || !f.bucket}
          onClick={() => { setBusy("save"); api<BackupInfo>("backups/settings", { method: "PUT", body: { s3: f } }).then((r) => { onSaved(r); setF({ ...f, secret: "" }); toast(t("saved")); }).catch((e) => toast(e.message, "error")).finally(() => setBusy("")); }}>{t("save")}</Button>
      </div>
    </Panel>
  );
}

/** Whether a file cannot be a Dunvex backup by its first letters: JSON and zip are another panel's. */
const notOurs = async (f: File) => {
  const b = new Uint8Array(await f.slice(0, 64).arrayBuffer());
  const s = new TextDecoder().decode(b).replace(/^\uFEFF/, "").trimStart();
  return s.startsWith("{") || s.startsWith("[") || s.startsWith("PK");
};

/** A line that stays on the page: a restore that runs, or how the last one went. An answer to a
 *  button (show) comes into view: on a phone the button can be screens further down the list. */
function Notice({ tone, icon, show, className = "mb-4", children }: { tone: "bad" | "info"; icon: ReactNode; show?: boolean; className?: string; children: ReactNode }) {
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => { if (show) box.current?.scrollIntoView({ block: "nearest" }); }, [show]);
  return (
    <div ref={box} role={tone === "bad" ? "alert" : "status"}
      className={cx("scroll-my-24 flex items-start gap-3 rounded-xl border px-3.5 py-3 text-[13px] leading-6", className, tone === "bad" ? "border-bad/35 bg-bad/[.06]" : "border-primary/30 bg-primary/[.07]")}>
      <span className={cx("shrink-0 mt-1", tone === "bad" ? "text-bad" : "text-primary2")}>{icon}</span>
      <div className="min-w-0 flex-1 [overflow-wrap:anywhere]">{children}</div>
    </div>
  );
}

const WEEK = 7 * 86400;
const LARGEST = 512 * 2 ** 20; // what the panel takes; of a larger one the answer would come after all of it

function Stored({ info, restore, locked, reload, onTheirs }: { info: BackupInfo; restore: Restore<string>; locked: boolean; reload: () => void; onTheirs: (f: File) => void }) {
  const { t, lang, n } = useI18n();
  const toast = useToast();
  const confirm = useConfirm();
  const file = useRef<HTMLInputElement>(null);
  const [busy, setBusy] = useState("");
  const [ask, setAsk] = useState<{ run: (pass: string) => Promise<unknown> } | null>(null);
  const offsiteOn = info.settings.telegram && info.telegram.configured || !!info.settings.s3.endpoint;
  const last = info.lastRestore;

  const make = (offsite: boolean) => {
    setBusy(offsite ? "off" : "here");
    api<BackupRun>("backups", { body: { offsite } })
      .then((r) => { toast(runOK(r) ? t("bkMade") : t("bkMadeNotSent"), runOK(r) ? undefined : "error"); reload(); })
      .catch((e) => toast(e.message, "error")).finally(() => setBusy(""));
  };
  // a restore that needs the passphrase asks for it, then tries again
  const restoreWith = (name: string, send: (pass: string) => Promise<unknown>, fl?: File) => {
    // whether a restore may begin is asked before a file is sent: over plain HTTP the answer that
    // wants the password first would get lost in the middle of a large one
    const run = (pass: string) => restore.begin(name, () => send(pass), fl && (() => api("restore")));
    run("").catch((e: any) => {
      if (e?.data?.needPassphrase) setAsk({ run });
      else if (e?.data?.panel && fl) onTheirs(fl); // 3X-UI, Marzban or Hiddify: its users come in below
      else restore.setErr(e.message);
    });
  };
  const sure = (f: { name: string; size: number }) => confirm({
    title: t("bkRestoreTitle"), body: t("bkRestoreBody"), danger: true, confirmLabel: t("restore"),
    content: <div className="mt-3 rounded-xl border border-hair px-3 py-2"><FileName name={f.name} /><span className="num text-[12px] text-ink3">{bytes(f.size, lang)}</span></div>,
  });
  const restoreStored = async (f: BackupFile) => {
    if (await sure(f)) restoreWith(f.name, (pass) => api(`backups/${encodeURIComponent(f.name)}/restore`, { body: { passphrase: pass } }));
  };
  // choosing a file changes nothing by itself: the restore waits for an explicit yes
  const upload = async (fl: File) => {
    restore.setErr("");
    if (await notOurs(fl).catch(() => false)) return onTheirs(fl);
    if (fl.size > LARGEST) return restore.setErr("the file is larger than 512 MB");
    if (!(await sure(fl))) return;
    restoreWith(fl.name, (pass) => {
      const form = new FormData();
      form.append("file", fl);
      if (pass) form.append("passphrase", pass);
      return api("restore", { form });
    }, fl);
  };

  return (
    <Panel icon={<HardDriveDownload className="size-4" />} title={t("bkStored")} sub={info.files.length ? t("bkFiles").replace("{n}", n(info.files.length)) : undefined}>
      {restore.running ? (
        <Notice show tone="info" icon={<Loader2 className="size-4 animate-spin" />}>
          <span className="block font-medium text-ink">{t("bkRestoring")}</span>
          <FileName name={restore.running} />
          <span className="block text-[12.5px] text-ink2">{t("bkRestoringHint")}</span>
        </Notice>
      ) : restore.err ? (
        <Notice show tone="bad" icon={<CircleAlert className="size-4" />}><ErrText raw={restore.err} /></Notice>
      ) : last?.error && (last.broken || Date.now() / 1000 - last.at < WEEK) ? (
        <Notice tone="bad" icon={<CircleAlert className="size-4" />}><LastFailed last={last} /></Notice>
      ) : null}
      <div className="flex flex-wrap gap-2 mb-3">
        <Button size="sm" variant="primary" className={offsiteOn ? touch : half} icon={<HardDriveDownload className="size-4" />} loading={busy === "here"} disabled={!!busy || locked} onClick={() => make(false)}>{t("bkNow")}</Button>
        {offsiteOn && <Button size="sm" className={half} icon={<Send className="size-4" />} loading={busy === "off"} disabled={!!busy || locked} onClick={() => make(true)}>{t("bkNowOffsite")}</Button>}
        <Button size="sm" className={half} icon={<Upload className="size-4" />} loading={restore.sending} disabled={!!busy || locked} onClick={() => file.current?.click()}>{t("bkUpload")}</Button>
      </div>
      {/* no list of endings: phones grey out the ones they do not know, and the content is checked anyway */}
      <input ref={file} type="file" className="hidden" onChange={(e) => { const f = e.target.files?.[0]; e.target.value = ""; if (f) upload(f); }} />
      {info.files.length === 0 ? (
        <p className="text-[13px] text-ink3 py-6 text-center">{t("bkNone")}</p>
      ) : (
        <ul className="flex flex-col divide-y divide-hair">
          {info.files.map((f) => (
            <li key={f.name} className="relative flex flex-col gap-3 py-3.5 sm:flex-row sm:items-center sm:py-2.5">
              <div className="flex items-start gap-3 min-w-0 sm:flex-1 sm:items-center">
                <span className={cx("grid place-items-center size-9 rounded-xl shrink-0", f.safety ? "bg-warn/12 text-warn" : "bg-primary/10 text-primary2")}>
                  {f.encrypted ? <Lock className="size-4" /> : f.safety ? <RotateCcw className="size-4" /> : <HardDriveDownload className="size-4" />}
                </span>
                <div className="min-w-0 flex-1">
                  <div className="text-[13.5px] font-medium text-ink max-sm:pe-11">{dateTime(f.at, lang)}</div>
                  <div className="mt-0.5 flex flex-wrap items-center gap-x-2 gap-y-1 text-[12px] text-ink3 max-sm:pe-11">
                    <span>{ago(f.at, lang)}</span>
                    <span aria-hidden className="w-px h-3 bg-[var(--border2)]" />
                    <span className="num">{bytes(f.size, lang)}</span>
                    {f.encrypted && <Badge className="h-5 text-[11px] px-2" color="var(--ok)">{t("bkEncryptedOn")}</Badge>}
                    {f.safety && <Badge className="h-5 text-[11px] px-2" color="var(--warn)">{t("bkSafety")}</Badge>}
                  </div>
                  <div className="mt-1"><FileName name={f.name} /></div>
                </div>
              </div>
              <div className="flex flex-wrap gap-2 sm:items-center sm:gap-1">
                <a href={BASE + "backups/" + encodeURIComponent(f.name)} download className={buttonClass("quiet", "sm", cx(half, framed))}><Download className="size-4" />{t("download")}</a>
                <Button size="sm" variant="quiet" className={cx(half, framed)} icon={<RotateCcw className="size-4" />} disabled={!!busy || locked} onClick={() => restoreStored(f)}>{t("restore")}</Button>
                {/* on a phone a bin in the corner: the row has room for two words */}
                <ConfirmButton className="max-sm:absolute max-sm:top-2.5 max-sm:end-0 max-sm:size-11 max-sm:px-0 max-sm:gap-0 max-sm:text-ink3" icon={<Trash2 className="size-4" />} title={t("delete")} body={t("bkDeleteBody")}
                  onConfirm={() => api(`backups/${encodeURIComponent(f.name)}`, { method: "DELETE" }).then(reload).catch((e) => toast(e.message, "error"))}><span className="max-sm:sr-only">{t("delete")}</span></ConfirmButton>
              </div>
            </li>
          ))}
        </ul>
      )}
      {last && !last.error && !restore.running && (
        <div className="mt-3 pt-3 border-t border-hair text-[12px] leading-6 text-ink3">{t("bkRestoreOK").replace("{ago}", ago(last.at, lang))}<FileName name={last.from} /></div>
      )}
      <PassDialog open={!!ask} onClose={() => setAsk(null)} onSubmit={(pass) => ask!.run(pass).then(() => setAsk(null))} />
    </Panel>
  );
}

/** A file's name on a line of its own: inside a right-to-left sentence a long one breaks in two. */
const FileName = ({ name }: { name: string }) => <bdi data-log dir="ltr" title={name} className="name-cut block mono text-[11.5px] text-ink3">{name}</bdi>;

/** The last restore did not happen: which file, when, and why. */
function LastFailed({ last }: { last: RestoreOutcome }) {
  const { t, lang } = useI18n();
  return (
    <>
      {!last.broken && <span className="block font-medium text-ink">{t("bkRestoreFailed")}</span>}
      <ErrText raw={last.error ?? ""} className="text-ink2" />
      <span className="block text-[12px] text-ink3">{ago(last.at, lang)}</span>
      <FileName name={last.from} />
    </>
  );
}

function PassDialog({ open, onClose, onSubmit }: { open: boolean; onClose: () => void; onSubmit: (pass: string) => Promise<unknown> }) {
  const { t } = useI18n();
  const [pass, setPass] = useState("");
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  useEffect(() => { if (open) { setPass(""); setErr(""); } }, [open]);
  const go = () => {
    if (busy) return;
    setBusy(true);
    onSubmit(pass).catch((e) => setErr(e.message)).finally(() => setBusy(false));
  };
  // what was sent cannot be called off: the dialog stays until the panel has answered
  const close = () => { if (!busy) onClose(); };
  return (
    <Dialog open={open} onClose={close} title={t("bkNeedPass")}
      footer={<><Button variant="quiet" disabled={busy} onClick={close}>{t("cancel")}</Button><Button variant="primary" loading={busy} disabled={!pass} onClick={go}>{t("restore")}</Button></>}>
      <p className="text-[13.5px] text-ink2 mb-3">{t("bkNeedPassBody")}</p>
      <div className="relative"><KeyRound className="size-4 text-ink3 absolute top-3 [inset-inline-start:12px]" />
        <Input type="password" dir="ltr" autoFocus className="ps-9" value={pass} onChange={(e) => setPass(e.target.value)} onKeyDown={(e) => e.key === "Enter" && pass && go()} /></div>
      {err && <ErrText raw={err} className="mt-2 text-bad" />}
    </Dialog>
  );
}

const pitrKind: Record<string, Key> = { full: "pitrFull", diff: "pitrDiff", incr: "pitrIncr" };

/** a moment as the value of a datetime-local input (the browser's time zone) */
const localInput = (unix: number) => {
  const d = new Date(unix * 1000);
  const p = (x: number) => String(x).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`;
};

/** What becomes of the changes while the archive does not take them, and why it does not. */
function ArchiveStopped({ p }: { p: PITRInfo }) {
  const { t } = useI18n();
  return (
    <Notice show tone="bad" icon={<CircleAlert className="size-4" />}>
      <span className="block max-w-[72ch] text-[12.5px] leading-relaxed text-ink2">{t(p.state === "paused" ? "pitrPausedHelp" : "pitrFailsHelp")}</span>
      {p.why && <ErrText raw={p.why} />}
    </Notice>
  );
}

/** Point-in-time recovery (pgBackRest): the window, WAL archiving, the backups, and a restore to a moment. */
function PointInTime({ info, restore, locked }: { info: BackupInfo; restore: Restore<number>; locked: boolean }) {
  const { t, lang, n } = useI18n();
  const toast = useToast();
  const confirm = useConfirm();
  const [p, setP] = useState<PITRInfo | null>(null);
  const [at, setAt] = useState("");
  const [busy, setBusy] = useState("");
  const load = useCallback(() => api<PITRInfo>("backups/pitr").then((r) => { setP(r); setAt((v) => v || localInput(Math.max(r.from, r.to - 3600))); }).catch(() => {}), []);
  const l = info.lastMoment;
  useEffect(() => { load(); }, [load, l?.at]); // again when one has run
  if (!p) return null;
  const last = l?.target ? (l.error
    ? <p data-log className="mt-3 text-[12.5px] text-bad [overflow-wrap:anywhere]">{fill(t("pitrLastFailed"), lang, { err: whole(readable(l.error, lang), lang) }, { when: dateTime(l.target, lang) })}</p>
    : <><p className="mt-3 text-[12.5px] text-ink2">{t("pitrLastOK").replace("{when}", dateTime(l.target, lang)).replace("{ago}", ago(l.at, lang))}</p>
      {l.note && <ErrText raw={l.note} className="mt-1 text-[12.5px] text-warn" />}</>) : null;
  const stopped = p.state === "fails" || p.state === "paused";
  const bad = <Badge color="var(--bad)" icon={<CircleAlert className="size-3.5" />}>{t(p.state === "paused" ? "pitrArchivePaused" : "pitrArchiveFailing")}</Badge>;
  if (!p.enabled) {
    return (
      <Panel icon={<History className="size-4" />} title={t("pitrTitle")} action={stopped ? bad : <Badge color="var(--color-ink3)">{t("off")}</Badge>}>
        {stopped && <ArchiveStopped p={p} />}
        {!p.reason || p.reason.startsWith("off:") ? (
          <>
            <p className="text-[12.5px] text-ink2 leading-relaxed max-w-[72ch]">{t("pitrOffHelp")}</p>
            <CopyField className="mt-3 sm:max-w-sm" sensitive={false} value="dunvex db pitr enable" />
          </>
        ) : !(stopped && p.why) && <ErrText raw={p.reason} className="text-ink2" />}
        {last}
      </Panel>
    );
  }
  const failing = stopped || (p.failed > 0 && p.failed >= p.archived);
  const target = at ? Math.floor(new Date(at).getTime() / 1000) : 0;
  const goBack = async () => {
    if (!target || target < p.from || target > Date.now() / 1000) { toast(t("pitrOutOfRange").replace("{from}", dateTime(p.from, lang)), "error"); return; }
    if (!(await confirm({ title: t("pitrRestoreTitle"), body: t("pitrRestoreBody").replace("{when}", dateTime(target, lang)), danger: true, confirmLabel: t("pitrRestore") }))) return;
    restore.begin(target, () => api("backups/pitr/restore", { body: { to: target } })).catch((e) => restore.setErr(e.message));
  };
  const backupNow = () => {
    setBusy("backup");
    api("backups/pitr/backup", { body: { type: "incr" } }).then(() => { toast(t("pitrBackupStarted")); setTimeout(load, 60_000); }).catch((e) => toast(e.message, "error")).finally(() => setBusy(""));
  };
  return (
    <Panel icon={<History className="size-4" />} title={t("pitrTitle")} sub={p.from > 0 ? t(p.state === "paused" ? "pitrSubTo" : "pitrSub").replace("{from}", dateTime(p.from, lang)).replace("{to}", dateTime(p.to, lang)) : undefined}
      action={failing
        ? bad
        : <Badge color="var(--ok)" icon={<CircleCheck className="size-3.5" />}>{p.archived ? t("pitrArchived").replace("{ago}", ago(p.archived, lang)) : t("on")}</Badge>}>
      {restore.running ? (
        <Notice show tone="info" icon={<Loader2 className="size-4 animate-spin" />}>
          <span className="block font-medium text-ink">{t("bkRestoring")}</span>
          <span className="block text-[12px] text-ink3">{dateTime(restore.running, lang)}</span>
          <span className="block text-[12.5px] text-ink2">{t("pitrRestoringHint")}</span>
        </Notice>
      ) : restore.err ? (
        <Notice show tone="bad" icon={<CircleAlert className="size-4" />}><ErrText raw={restore.err} /></Notice>
      ) : null}
      {stopped ? <ArchiveStopped p={p} />
        : <p className="text-[12.5px] text-ink2 leading-relaxed max-w-[72ch]">{t("pitrHelp").replace("{min}", n(Math.round(p.every / 60)))}</p>}
      {p.pending > 0 && <p className="mt-3 text-[12.5px] text-warn">{t("pitrPending").replace("{when}", dateTime(p.pending, lang))}</p>}
      {last}
      <div className="mt-4 flex flex-wrap items-end gap-3">
        <label className="flex-1 min-w-[240px] sm:max-w-sm">
          <Label>{t("pitrMoment")}</Label>
          <Input type="datetime-local" step={1} dir="ltr" className="num" value={at} min={localInput(p.from)} max={localInput(p.to)} onChange={(e) => setAt(e.target.value)} />
        </label>
        <Button variant="danger" className={half} icon={<RotateCcw className="size-4" />} loading={restore.sending} disabled={!!busy || locked || !at || stopped || p.pending > 0} onClick={goBack}>{t("pitrRestore")}</Button>
        <Button className={half} icon={<HardDriveDownload className="size-4" />} loading={busy === "backup"} disabled={!!busy || locked || stopped} onClick={backupNow}>{t("pitrBackupNow")}</Button>
      </div>
      {p.backups.length > 0 && (
        <ul className="mt-5 flex flex-col divide-y divide-hair border-t border-hair">
          {[...p.backups].reverse().map((b) => (
            <li key={b.label} className="grid grid-cols-[1fr_auto] items-center gap-x-3 gap-y-1 py-2.5 text-[12.5px] sm:flex sm:flex-wrap">
              <span className="flex items-center gap-2.5 min-w-0">
                <span className="text-ink">{dateTime(b.stop, lang)}</span>
                <Badge className="h-5 text-[11px] px-2" color={b.type === "full" ? "var(--primary2)" : b.type === "diff" ? "var(--color-violet)" : "var(--color-ink2)"}>{t(pitrKind[b.type] ?? "pitrIncr")}</Badge>
              </span>
              <span className="num text-ink3 sm:order-last sm:ms-auto">{bytes(b.repo, lang)}</span>
              <bdi dir="ltr" className="name-cut max-sm:col-span-2 mono text-[11.5px] text-ink3">{b.label}</bdi>
              {b.error && <span className="text-bad">{t("pitrDamaged")}</span>}
            </li>
          ))}
        </ul>
      )}
    </Panel>
  );
}

const runOK = (r: BackupRun) => !r.error && (!r.telegram || r.telegram === "ok") && (!r.s3 || r.s3 === "ok");

function Dest({ label, v }: { label: string; v?: string }) {
  if (!v) return null;
  const ok = v === "ok";
  return (
    <span className={cx("inline-flex items-center gap-1", ok ? "text-online" : "text-bad")} title={ok ? undefined : v}>
      {ok ? <CircleCheck className="size-3.5" /> : <CircleAlert className="size-3.5" />}{label}
    </span>
  );
}

function Runs({ runs }: { runs: BackupRun[] }) {
  const { t, lang } = useI18n();
  return (
    <Panel title={t("bkRuns")}>
      <ul data-log className="flex flex-col divide-y divide-hair">
        {runs.slice(0, 12).map((r, i) => (
          <li key={i} className="py-3 sm:py-2.5 text-[12.5px]">
            {/* a phone gets two lines: when and how big, then where it went */}
            <div className="grid grid-cols-[1fr_auto] items-center gap-x-3 gap-y-1.5 sm:flex sm:flex-wrap sm:gap-y-1">
              <span className="flex items-center gap-2.5 min-w-0">
                <span className="text-ink sm:w-28 shrink-0">{ago(r.at, lang)}</span>
                <Badge className="h-5 text-[11px] px-2" color={r.reason === "schedule" ? "var(--primary2)" : r.reason === "update" ? "var(--color-violet)" : "var(--color-ink2)"}>{t(reasonKey[r.reason] ?? "bkReasonManual")}</Badge>
              </span>
              <span className="num text-ink3 inline-flex items-center gap-1.5 sm:order-last sm:ms-auto">
                {r.encrypted && <span title={t("bkEncryptedOn")}><Lock className="size-3.5" aria-hidden /><span className="sr-only">{t("bkEncryptedOn")}</span></span>}
                {r.size ? bytes(r.size, lang) : ""}
              </span>
              <span className="max-sm:col-span-2 flex flex-wrap items-center gap-x-3 gap-y-1">
                {r.error ? <span className="inline-flex items-center gap-1 text-bad"><CircleAlert className="size-3.5" />{t("bkFailed")}</span> : <>
                  <Dest label={t("bkHere")} v="ok" />
                  <Dest label={t("telegram")} v={r.telegram} />
                  <Dest label={t("bkBucketShort")} v={r.s3} />
                </>}
              </span>
            </div>
            {(r.error ? [r.error] : [r.telegram, r.s3]).filter((e): e is string => !!e && e !== "ok").map((e) => <ErrText key={e} raw={e} className="mt-1.5 text-[12px] text-ink2" />)}
          </li>
        ))}
      </ul>
    </Panel>
  );
}
