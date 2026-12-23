import { Fragment, useCallback, useEffect, useRef, useState, type DragEvent, type Dispatch, type ReactNode, type SetStateAction } from "react";
import { ArrowLeftRight, ArrowRight, CircleCheck, CircleMinus, CircleX, FileUp, Info, Link2, Lock, RotateCcw, ShieldCheck, TriangleAlert, Unlink } from "lucide-react";
import { navigate } from "../App";
import { api } from "../lib/api";
import { fill } from "../lib/errors";
import { ago, bytes, cx, date } from "../lib/format";
import { useI18n, type Key } from "../lib/i18n";
import { ErrText } from "./ErrText";
import { Badge, Button, Chip, ConfirmButton, Dot, Panel, Segmented, Textarea, Toggle, useConfirm, useToast } from "./ui";

// What the server says about a backup from another panel (see internal/server/migrateapi.go).
interface HostCheck { name: string; dns: "here" | "cdn" | "elsewhere" | "none" | "unknown"; addrs?: string[]; cert: boolean; known: boolean }
interface RouteView {
  scheme: string; hosts: string[] | null; port: number; path: string; format?: string; guess?: boolean;
  checks: HostCheck[]; state: string; problem?: string; why?: string; by?: string;
}
interface Sample {
  name: string; as: string; // in the old panel, and in Dunvex
  enabled: boolean; dataLimit: number; used: number; expireAt: number; days: number; link: boolean;
  clash: boolean; here: boolean;
}
/** Something in the backup that does not come over, and how much of it (see Left in internal/migrate). */
interface Left { code: string; n: number }
interface Example { link: string; user?: string; error?: string }
/** Somebody of the backup who may be the user `as` here (before: the owner joined them once). */
interface Asked { user: number; name: string; as: string; before: boolean; answer: OnClash }
interface Preview {
  id: string; panel: string; title: string; file: string; users: number; enabled: number; withLink: number; limited: number;
  expiring: number; waiting: number; used: number; skipped: number; clashes: number; here: number; renamed: number; left: Left[];
  asked: Asked[]; sample: Sample[]; routes: RouteView[];
  examples: Example[]; warnings: string[]; certMode: string; serverIp: string;
}
interface Result { created: number; linked: number; skipped: number; renamed: number; left: Left[]; certificate: string }
interface Source { id: string; panel: string; title: string; file: string; added: number; users: number; links: number; routes: RouteView[] }
type OnClash = "link" | "rename" | "skip";
/** What the owner says about each of those asked about, by their place in the backup. */
type Answers = Record<number, OnClash>;
/** How many of the backup come in: all but those left out. */
const comingOf = (p: Preview, answers: Answers) => p.users - p.asked.filter((a) => answers[a.user] === "skip").length;

const OPEN_FLAG = "dvx-open-migrate";

/** Opens Settings › Backup at this panel (from the Users page). */
export function openMigrate() {
  sessionStorage.setItem(OPEN_FLAG, "1");
  navigate("settings", "backup");
}

// The three panels, in the order an owner meets them; marks are letters, not their logos.
const panels: { id: string; name: string; mark: string; hue: string; files: string[] }[] = [
  { id: "3x-ui", name: "3X-UI", mark: "3X", hue: "var(--primary2)", files: ["x-ui.db", "/etc/x-ui/x-ui.db"] },
  { id: "marzban", name: "Marzban", mark: "Mz", hue: "var(--cyan)", files: ["db.sqlite3", ".env", ".zip", ".sql"] },
  { id: "hiddify", name: "Hiddify Manager", mark: "Hd", hue: "var(--color-violet)", files: [".json"] },
];
const panelOf = (id: string) => panels.find((p) => p.id === id) ?? { id, name: id, mark: id.slice(0, 2), hue: "var(--text2)", files: [] };

const routeURL = (r: RouteView, host?: string) =>
  `${r.scheme}://${host || "*"}${r.port === (r.scheme === "https" ? 443 : 80) ? "" : ":" + r.port}${r.path}`;
const hostsOf = (r: RouteView) => r.hosts ?? [];
/** An https route has a name the panel's certificate does not cover yet. */
const needsCert = (r: RouteView) => r.scheme === "https" && r.checks.some((c) => !c.cert && !/^[\d.:]+$/.test(c.name));

// on a phone a button takes the row's width and is tall enough for a finger
const touch = "max-sm:w-full max-sm:h-11";

const toPanel = () => document.getElementById("migrate")?.scrollIntoView({ behavior: "smooth", block: "start" });

/** Settings › Backup › Bring users from another panel. given: a file that went to
 *  Restore and is another panel's; it is read at once. locked: a restore is under way, and what
 *  changes now would be lost. */
export function MigratePanel({ given, locked = false }: { given?: File | null; locked?: boolean }) {
  const { t, n, lang } = useI18n();
  const toast = useToast();
  const confirm = useConfirm();
  const [sources, setSources] = useState<Source[] | null>(null);
  const [ip, setIp] = useState("");
  const [file, setFile] = useState<File | null>(null);
  const [links, setLinks] = useState("");
  const [withLinks, setWithLinks] = useState(false);
  const [preview, setPreview] = useState<Preview | null>(null);
  const [answers, setAnswers] = useState<Answers>({});
  const [certs, setCerts] = useState(true);
  const [done, setDone] = useState<{ r: Result; p: Preview } | null>(null);
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState("");
  const [fromRestore, setFromRestore] = useState(false);

  const loadSources = useCallback(() => api<{ sources: Source[]; serverIp: string }>("migrate")
    .then((r) => { setSources(r.sources ?? []); setIp(r.serverIp ?? ""); }).catch(() => setSources([])), []);
  useEffect(() => { loadSources(); }, [loadSources]);
  // the Users page sends the owner here
  useEffect(() => {
    if (sessionStorage.getItem(OPEN_FLAG)) {
      sessionStorage.removeItem(OPEN_FLAG);
      requestAnimationFrame(toPanel);
    }
  }, []);
  // each step starts at its top: on a phone the button that leads to it is screens further down
  const step = done ? "done" : preview ? "preview" : "file";
  const shown = useRef(step);
  useEffect(() => {
    if (shown.current !== step) toPanel();
    shown.current = step;
  }, [step]);

  const reset = () => { setPreview(null); setDone(null); setFile(null); setLinks(""); setWithLinks(false); setErr(""); setFromRestore(false); };
  const read = (f: File | null, oldLinks: string) => {
    if (!f) return;
    setBusy("read");
    setErr("");
    const form = new FormData();
    form.append("file", f);
    if (oldLinks.trim()) form.append("links", oldLinks.trim());
    api<Preview>("migrate/read", { form })
      .then((p) => {
        setPreview(p);
        setAnswers(Object.fromEntries(p.asked.map((a) => [a.user, a.answer])));
        // a certificate by default, unless the panel's own one is set by hand
        setCerts(p.certMode !== "custom" && p.routes.some(needsCert));
      })
      .catch((e) => setErr(e.message)).finally(() => setBusy(""));
  };
  useEffect(() => {
    if (!given) return;
    reset();
    setFile(given);
    setFromRestore(true);
    read(given, "");
    requestAnimationFrame(toPanel);
  }, [given]); // eslint-disable-line react-hooks/exhaustive-deps
  const bring = async () => {
    if (!preview) return;
    const coming = comingOf(preview, answers);
    const ok = await confirm({
      title: t("mgImportTitle").replace("{panel}", panelOf(preview.panel).name),
      body: t("mgImportBody").replace("{n}", n(coming)),
      confirmLabel: t("mgImport").replace("{n}", n(coming)),
      content: certs && preview.certMode === "self" && preview.routes.some(needsCert)
        ? <p className="text-[12.5px] text-warn leading-6">{t("mgCertSelf")}</p> : undefined,
    });
    if (!ok) return;
    setBusy("import");
    setErr("");
    api<Result>("migrate/import", { body: { id: preview.id, answers, domains: certs } })
      .then((r) => { setDone({ r, p: preview }); setPreview(null); setFile(null); setLinks(""); loadSources(); })
      .catch((e) => setErr(e.message)).finally(() => setBusy(""));
  };
  const remove = (s: Source) => api(`migrate/${encodeURIComponent(s.id)}`, { method: "DELETE" })
    .then(() => { toast(t("mgRemoved")); loadSources(); }).catch((e) => toast(e.message, "error"));

  const live = sources?.reduce((a, s) => a + s.links, 0) ?? 0;
  return (
    <Panel id="migrate" className="scroll-mt-24" icon={<ArrowLeftRight className="size-4" />} title={t("mgTitle")} sub={t("mgSub")}
      action={live > 0 ? <Badge color="var(--ok)" icon={<Link2 className="size-3.5" />}>{t("mgSourceLinks").replace("{n}", n(live))}</Badge> : undefined}>
      {fromRestore && preview && (
        <p role="status" className="mb-5 flex items-start gap-3 rounded-xl border border-primary/30 bg-primary/[.07] px-3.5 py-3 text-[13px] leading-6 text-ink">
          <Info className="size-4 text-primary2 shrink-0 mt-1" aria-hidden />
          <span>{fill(t("mgGiven"), lang, { panel: panelOf(preview.panel).name })}</span>
        </p>
      )}
      {done ? <Done done={done} onAgain={reset} />
        : preview ? (
          <PreviewView p={preview} answers={answers} setAnswers={setAnswers} certs={certs} setCerts={setCerts}
            busy={busy} locked={locked} onBack={reset} onBring={bring} />
        ) : (
          <Pick file={file} setFile={(f) => { setFile(f); setErr(""); }} links={links} setLinks={setLinks}
            withLinks={withLinks} setWithLinks={setWithLinks} busy={busy === "read"} onRead={() => read(file, links)} />
        )}
      {err && <div className="mt-4 rounded-xl border border-bad/35 bg-bad/[.06] px-4 py-3" role="alert"><ErrText raw={err} /></div>}
      {sources && sources.length > 0 && <Sources list={sources} ip={ip} locked={locked} onRemove={remove} />}
    </Panel>
  );
}

// ---------------------------------------------------------------- 1. the file

function Pick({ file, setFile, links, setLinks, withLinks, setWithLinks, busy, onRead }: {
  file: File | null; setFile: (f: File | null) => void; links: string; setLinks: (v: string) => void;
  withLinks: boolean; setWithLinks: (v: boolean) => void; busy: boolean; onRead: () => void;
}) {
  const { t, lang } = useI18n();
  const input = useRef<HTMLInputElement>(null);
  const [over, setOver] = useState(false);
  const drop = (e: DragEvent) => {
    e.preventDefault();
    setOver(false);
    const f = e.dataTransfer.files?.[0];
    if (f) setFile(f);
  };
  return (
    <div className="flex flex-col gap-5">
      <p className="text-[13px] text-ink2 leading-6 rtl:leading-7 max-w-[75ch]">{t("mgIntro")}</p>

      <div>
        <h3 className="text-[12.5px] font-semibold text-ink2 mb-2.5">{t("mgHowTitle")}</h3>
        <div className="grid sm:grid-cols-3 gap-3">
          {panels.map((p) => (
            <div key={p.id} className="mach rounded-2xl p-4 flex flex-col gap-3 min-w-0">
              <div className="flex items-center gap-3">
                <Mark id={p.id} />
                <bdi dir="ltr" className="text-[14px] font-semibold text-ink">{p.name}</bdi>
              </div>
              <p className="text-[12.5px] text-ink2 leading-6 flex-1">{t(("mgHow_" + p.id) as Key)}</p>
              <div className="flex flex-wrap gap-1.5" dir="ltr">
                {p.files.map((f) => <code key={f} className="mono text-[11px] px-2 py-0.5 rounded-md bg-fg/[.06] text-ink2 border border-hair">{f}</code>)}
              </div>
            </div>
          ))}
        </div>
      </div>

      <button type="button" onClick={() => input.current?.click()}
        onDragOver={(e) => { e.preventDefault(); setOver(true); }} onDragLeave={() => setOver(false)} onDrop={drop}
        className={cx("group w-full rounded-2xl border border-dashed px-5 py-7 flex flex-col sm:flex-row items-center gap-4 text-center sm:text-start transition-[border-color,background-color]",
          over ? "border-primary2 bg-primary/[.07]" : file ? "border-primary2/60 bg-primary/[.04]" : "border-[var(--border2)] hover:border-primary2/60 hover:bg-fg/[.025]")}>
        <span className={cx("grid place-items-center size-12 rounded-2xl shrink-0 border transition-colors",
          file ? "bg-primary/12 border-primary/30 text-primary2" : "bg-fg/[.04] border-hair text-ink3 group-hover:text-primary2")}>
          <FileUp className="size-5" />
        </span>
        {file ? (
          <span className="min-w-0 flex-1">
            <bdi dir="ltr" className="block mono sensitive text-[13px] text-ink sm:rtl:text-right [overflow-wrap:anywhere]">{file.name}</bdi>
            <span className="block text-[12px] text-ink3 num mt-0.5">{bytes(file.size, lang)}</span>
          </span>
        ) : (
          <span className="min-w-0 flex-1">
            <span className="block text-[13.5px] font-medium text-ink text-balance">{t("mgDrop")}</span>
            <span className="block text-[12px] text-ink3 mt-1 text-balance">{t("mgDropHint")}</span>
          </span>
        )}
        {file && <span className="text-[12.5px] text-primary2 shrink-0">{t("mgChange")}</span>}
      </button>
      {/* no list of endings: phones grey out the ones they do not know, and the server reads the content */}
      <input ref={input} type="file" className="hidden"
        onChange={(e) => { const f = e.target.files?.[0]; e.target.value = ""; if (f) setFile(f); }} />

      {withLinks ? (
        <label className="block">
          <span className="block text-[12.5px] font-medium text-ink2 mb-1.5">{t("mgLinksLabel")}</span>
          <Textarea dir="ltr" rows={3} className="mono text-[12px]" value={links} onChange={(e) => setLinks(e.target.value)}
            placeholder="https://sub.example.com:2096/sub/…" />
          <span className="block text-[12px] text-ink3 leading-6 mt-1.5 max-w-[75ch]">{t("mgLinksHint")}</span>
        </label>
      ) : (
        <button type="button" className="link-btn self-start inline-flex items-center gap-1.5" onClick={() => setWithLinks(true)}>
          <Link2 className="size-3.5" />{t("mgLinksAdd")}
        </button>
      )}

      <div className="flex flex-col sm:flex-row sm:items-center gap-3 pt-4 border-t border-hair">
        <Safe />
        <Button className={cx("sm:ms-auto", touch)} variant="primary" icon={<FileUp className="size-4" />} loading={busy} disabled={!file || busy} onClick={onRead}>{t("mgRead")}</Button>
      </div>
    </div>
  );
}

/** Nothing changes until the users are brought in. */
function Safe() {
  const { t } = useI18n();
  return <span className="inline-flex items-start gap-2 text-[12px] leading-5 text-ink3"><Lock className="size-3.5 shrink-0 mt-[3px]" aria-hidden />{t("mgSafe")}</span>;
}

function Mark({ id, size = "md" }: { id: string; size?: "md" | "sm" }) {
  const p = panelOf(id);
  return (
    <span dir="ltr" className={cx("grid place-items-center rounded-xl shrink-0 font-semibold border",
      size === "md" ? "size-9 text-[12.5px]" : "size-8 text-[11.5px]")}
      style={{ color: p.hue, background: `color-mix(in oklab, ${p.hue} 12%, transparent)`, borderColor: `color-mix(in oklab, ${p.hue} 30%, transparent)` }}>
      {p.mark}
    </span>
  );
}

// ---------------------------------------------------------------- 2. what is in it

function PreviewView({ p, answers, setAnswers, certs, setCerts, busy, locked, onBack, onBring }: {
  p: Preview; answers: Answers; setAnswers: Dispatch<SetStateAction<Answers>>; certs: boolean; setCerts: (v: boolean) => void;
  busy: string; locked: boolean; onBack: () => void; onBring: () => void;
}) {
  const { t, n, lang } = useI18n();
  // a code this panel has no words for is shown as the server sent it
  const word = (k: string, raw: string) => { const s = t(k as Key); return s === k ? raw : s; };
  const name = panelOf(p.panel).name;
  const coming = comingOf(p, answers);
  const anyCert = p.routes.some(needsCert);
  const stats: [string, number | string, boolean?][] = [
    [t("mgStatActive"), n(p.enabled)],
    [t("mgStatLink"), n(p.withLink)],
    [t("mgStatLimited"), n(p.limited)],
    [t("mgStatExpiring"), n(p.expiring)],
    [t("mgStatWaiting"), n(p.waiting)],
    [t("mgStatUsed"), bytes(p.used, lang), true],
  ];
  return (
    <div className="flex flex-col gap-6">
      {/* the manifest: which panel, which file, how many people */}
      <div className="mach rounded-2xl p-4 sm:p-5">
        <div className="flex flex-wrap items-center gap-x-4 gap-y-3">
          <Mark id={p.panel} />
          <div className="min-w-0 flex-1">
            <div className="text-[15px] font-semibold text-ink">{t("mgFrom").replace("{panel}", name)}</div>
            <bdi dir="ltr" className="block mono sensitive text-[11.5px] text-ink3 truncate">{p.file}</bdi>
          </div>
          <div className="text-end">
            <div className="num text-[26px] leading-none font-semibold text-ink">{n(p.users)}</div>
            <div className="text-[11.5px] text-ink3 mt-1">{t("mgStatUsers")}</div>
          </div>
        </div>
        <dl className="mt-4 pt-4 border-t border-hair grid sm:grid-cols-3 gap-x-6 gap-y-2 sm:gap-y-3">
          {stats.map(([label, v]) => (
            <div key={label} className="min-w-0 flex items-baseline justify-between gap-3">
              <dt className="text-[12.5px] sm:text-[12px] text-ink3 sm:truncate">{label}</dt>
              <dd className="num text-[13.5px] font-medium text-ink whitespace-nowrap">{v}</dd>
            </div>
          ))}
        </dl>
        <ul className="mt-4 pt-4 border-t border-hair flex flex-col gap-2 text-[12.5px] leading-6 text-ink2 empty:hidden">
          <li className="flex items-start gap-2.5"><CircleCheck className="size-4 text-online shrink-0 mt-1" aria-hidden /><span>{t("mgWhatComes")}</span></li>
          {p.renamed > 0 && <li className="flex items-start gap-2.5"><Info className="size-4 text-primary2 shrink-0 mt-1" aria-hidden /><span>{t("mgNames").replace("{n}", n(p.renamed))}</span></li>}
          {p.here > 0 && <li className="flex items-start gap-2.5"><Info className="size-4 text-primary2 shrink-0 mt-1" aria-hidden /><span>{t("mgHereNote").replace("{n}", n(p.here))}</span></li>}
          {p.skipped > 0 && <li className="flex items-start gap-2.5"><CircleMinus className="size-4 text-ink3 shrink-0 mt-1" aria-hidden /><span>{t("mgSkippedNote").replace("{n}", n(p.skipped))}</span></li>}
        </ul>
      </div>

      {p.warnings.length > 0 && (
        <section>
          <h3 className="text-[13px] font-semibold text-ink mb-2">{t("mgWarnTitle")}</h3>
          <ul className="flex flex-col gap-2">
            {p.warnings.map((w) => (
              <li key={w} className="flex items-start gap-3 rounded-xl border border-warn/30 bg-warn/[.06] px-3.5 py-2.5">
                <TriangleAlert className="size-4 text-warn shrink-0 mt-1" aria-hidden />
                <span className="text-[12.5px] text-ink leading-6">{word("mgW_" + w, w)}</span>
              </li>
            ))}
          </ul>
        </section>
      )}

      <section>
        <h3 className="text-[13px] font-semibold text-ink mb-2">{t("mgSample")}</h3>
        <ul className="flex flex-col divide-y divide-hair rounded-xl border border-hair overflow-hidden">
          {p.sample.map((u, i) => <SampleRow key={i} u={u} />)}
        </ul>
        {p.users > p.sample.length && <p className="mt-2 text-[12px] text-ink3">{t("mgSampleMore").replace("{n}", n(p.users - p.sample.length))}</p>}
      </section>

      <StaysBehind left={p.left} />

      <section>
        <h3 className="text-[13px] font-semibold text-ink">{t("mgRoutes")}</h3>
        <p className="text-[12px] text-ink3 leading-6 mt-1 mb-3 max-w-[75ch]">{t("mgRoutesHelp")}</p>
        {p.routes.length === 0
          ? <p className="text-[12.5px] text-warn leading-6">{t("mgNoRoutes")}</p>
          : <Routes list={p.routes} ip={p.serverIp} />}
      </section>

      {p.examples.length > 0 && (
        <section>
          <h3 className="text-[13px] font-semibold text-ink mb-2">{t("mgExamples")}</h3>
          <ul className="flex flex-col gap-1.5">
            {p.examples.map((e, i) => (
              <li key={i} className="flex flex-wrap items-center gap-x-3 gap-y-1 text-[12.5px]">
                {e.error ? <CircleX className="size-4 text-bad shrink-0" /> : <CircleCheck className="size-4 text-online shrink-0" />}
                <bdi dir="ltr" className="mono sensitive text-[11.5px] text-ink3 truncate max-w-full sm:max-w-[46ch]">{e.link}</bdi>
                <span className={e.error ? "text-bad" : "text-ink"}>
                  {e.error ? word("mgEx_" + e.error, e.error).replace("{panel}", name) : t("mgLinkOf").replace("{user}", e.user ?? "")}
                </span>
              </li>
            ))}
          </ul>
        </section>
      )}

      {(p.asked.length > 0 || anyCert) && (
        <section className="flex flex-col gap-5 rounded-2xl border border-hair p-4 sm:p-5 bg-fg/[.02]">
          <h3 className="text-[13px] font-semibold text-ink -mb-1">{t("mgOptions")}</h3>
          {[false, true].map((before) => (
            <WhoIsWho key={String(before)} before={before} list={p.asked.filter((a) => a.before === before)} answers={answers} setAnswers={setAnswers} />
          ))}
          {anyCert && (
            <div>
              <Toggle checked={certs} onChange={setCerts} label={t("mgCert")} hint={t("mgCertHint")} />
              {certs && p.certMode === "self" && <p className="mt-2 ms-[54px] text-[12px] text-warn leading-6">{t("mgCertSelf")}</p>}
              {p.certMode === "custom" && <p className="mt-2 ms-[54px] text-[12px] text-ink3 leading-6">{t("mgCertCustom")}</p>}
            </div>
          )}
        </section>
      )}

      <div className="flex flex-col sm:flex-row sm:items-center gap-3 pt-4 border-t border-hair">
        <Button className={cx("max-sm:order-last", touch)} variant="quiet" icon={<RotateCcw className="size-4" />} disabled={!!busy} onClick={onBack}>{t("mgChange")}</Button>
        <Safe />
        <Button className={cx("sm:ms-auto", touch)} variant="primary" icon={<ArrowLeftRight className="size-4" />} loading={busy === "import"}
          disabled={!!busy || locked || coming <= 0} onClick={onBring}>{t("mgImport").replace("{n}", n(coming))}</Button>
      </div>
    </div>
  );
}

const choices: OnClash[] = ["link", "rename", "skip"];
const few = 5; // rows of the list below before "show more"

/** Those of the backup who may be a user here: one answer for all of them, or one for each.
 *  before: the owner joined them in an earlier import. */
function WhoIsWho({ list, before, answers, setAnswers }: { list: Asked[]; before: boolean; answers: Answers; setAnswers: Dispatch<SetStateAction<Answers>> }) {
  const { t, n, lang } = useI18n();
  const [open, setOpen] = useState(false);
  if (!list.length) return null;
  const said = new Set(list.map((a) => answers[a.user]));
  const all = said.size === 1 ? answers[list[0].user] : undefined; // undefined: not the same for all
  const label = t(before ? "mgBeforeLabel" : "mgClashLabel").replace("{n}", n(list.length));
  const options = choices.map((v) => ({ value: v, label: t(("mgClash_" + v) as Key) }));
  const say = (who: Asked[], v: OnClash) => setAnswers((old) => ({ ...old, ...Object.fromEntries(who.map((a) => [a.user, v])) }));
  return (
    <div>
      <div className="text-[12.5px] text-ink2 mb-2">{label}</div>
      {list.length > 1 && <Segmented label={label} value={all} onChange={(v) => say(list, v)} options={options} />}
      <p className="text-[12px] text-ink3 mt-2 leading-6">{t(!all ? "mgClashEach" : before && all === "link" ? "mgBeforeHint" : ("mgClash_" + all + "Hint") as Key)}</p>
      <ul className="mt-2.5 flex flex-col divide-y divide-hair rounded-xl border border-hair overflow-hidden">
        {(open ? list : list.slice(0, few)).map((a) => (
          <li key={a.user} className="flex flex-col gap-2.5 px-3.5 py-3 sm:flex-row sm:items-center sm:gap-4 sm:py-2">
            <span className="min-w-0 sm:flex-1 flex flex-col">
              <bdi dir="auto" className="name-cut text-[12.5px] leading-6 font-medium text-ink">{a.name}</bdi>
              <span className="text-[12px] leading-5 text-ink3 truncate">{fill(t(before ? "mgBeforeAs" : "mgClashAs"), lang, { user: a.as })}</span>
            </span>
            <Segmented small label={a.name} className="sm:shrink-0" value={answers[a.user]} onChange={(v) => say([a], v)} options={options} />
          </li>
        ))}
      </ul>
      {list.length > few && !open && (
        <Button size="sm" variant="quiet" className="mt-2 max-sm:w-full max-sm:h-11" onClick={() => setOpen(true)}>{t("mgClashMore").replace("{n}", n(list.length - few))}</Button>
      )}
    </div>
  );
}

function SampleRow({ u }: { u: Sample }) {
  const { t, n, lang } = useI18n();
  return (
    // a phone gets two lines: who, then how much and until when
    <li className="flex flex-col gap-1.5 px-3.5 py-3 text-[12.5px] sm:flex-row sm:items-center sm:gap-x-4 sm:py-2.5">
      <span className="flex flex-wrap items-center gap-x-2 gap-y-1.5 min-w-0 sm:flex-nowrap sm:flex-1">
        <span className="flex items-center gap-2 min-w-0">
          <Dot color={u.enabled ? "var(--ok)" : "var(--text3)"} size={7} />
          <bdi dir="auto" className="name-cut font-medium text-ink">{u.name}</bdi>
          {u.as !== u.name && <>
            <ArrowRight className="size-3.5 text-ink3 shrink-0 rtl:rotate-180" aria-hidden />
            <bdi dir="ltr" className="name-cut text-ink2">{u.as}</bdi>
          </>}
        </span>
        <span className="flex gap-1.5 ms-auto shrink-0 empty:hidden">
          {!u.enabled && <Badge className="h-5 text-[11px] px-2" color="var(--text3)">{t("mgOff")}</Badge>}
          {!u.link && <Badge className="h-5 text-[11px] px-2" color="var(--text3)">{t("mgNoLink")}</Badge>}
          {u.clash && <Badge className="h-5 text-[11px] px-2" color="var(--warn)">{t("mgClashBadge")}</Badge>}
          {u.here && <Badge className="h-5 text-[11px] px-2" color="var(--primary2)">{t("mgHere")}</Badge>}
        </span>
      </span>
      <span className="flex items-baseline justify-between gap-3 sm:contents">
        <span className="num text-ink2 sm:w-36 shrink-0">
          {bytes(u.used, lang)}<span className="text-ink3"> / {u.dataLimit > 0 ? bytes(u.dataLimit, lang) : t("mgUnlimited")}</span>
        </span>
        <span className="text-ink2 min-w-0 truncate sm:w-44 sm:shrink-0">
          {u.expireAt > 0 ? date(u.expireAt, lang) : u.days > 0 ? t("mgDaysFirst").replace("{n}", n(u.days)) : t("mgNever")}
        </span>
      </span>
    </li>
  );
}

// what belongs to the old server: this panel has its own, so a name and a count say it
const serversOwn = new Set(["keys", "protocols", "outbounds", "servers", "certificates", "tags", "settings"]);

/** What the backup holds and does not come over, each with its reason. */
function StaysBehind({ left }: { left: Left[] }) {
  const { t, n } = useI18n();
  if (!left?.length) return null;
  const own = left.filter((l) => serversOwn.has(l.code));
  return (
    <section>
      <h3 className="text-[13px] font-semibold text-ink mb-2">{t("mgLeftTitle")}</h3>
      <ul className="flex flex-col gap-2.5 rounded-xl border border-hair px-3.5 py-3 text-[12.5px] leading-6 text-ink2">
        {left.filter((l) => !serversOwn.has(l.code)).map((l) => (
          <li key={l.code} className="flex items-start gap-2.5">
            <CircleMinus className="size-4 text-ink3 shrink-0 mt-1" aria-hidden />
            <span>{t(("mgLeft_" + l.code) as Key).replace("{n}", n(l.n))}</span>
          </li>
        ))}
        {own.length > 0 && (
          <li className="flex items-start gap-2.5">
            <CircleMinus className="size-4 text-ink3 shrink-0 mt-1" aria-hidden />
            <div className="min-w-0">
              <span>{t("mgLeftOwn")}</span>
              <div className="mt-2 flex flex-wrap gap-1.5">{own.map((l) => <Chip key={l.code} size="sm" count={l.n}>{t(("mgLeft_" + l.code) as Key)}</Chip>)}</div>
            </div>
          </li>
        )}
      </ul>
    </section>
  );
}

// ---------------------------------------------------------------- the old links' addresses

const fixKey: Record<string, Key | undefined> = { inbound: "mgFix_inbound", busy: "mgFix_busy", panelPlain: "mgFix_panelPlain" };

/** The old links' addresses; each domain's state is said once, under the first address that has it. */
function Routes({ list, ip }: { list: RouteView[]; ip: string }) {
  const said = (r: RouteView, i: number, name: string) => list.slice(0, i).some((x) => x.scheme === r.scheme && x.checks.some((c) => c.name === name));
  return (
    <ul className="flex flex-col gap-2.5">
      {list.map((r, i) => <RouteLine key={i} r={r} checks={r.checks.filter((c) => !said(r, i, c.name))} ip={ip} />)}
    </ul>
  );
}

function RouteLine({ r, checks, ip }: { r: RouteView; checks: HostCheck[]; ip: string }) {
  const { t, n, lang } = useI18n();
  const hosts = hostsOf(r);
  const tone = r.state === "ready" ? "var(--primary2)" : r.state ? "var(--ok)" : r.why === "closed" ? "var(--warn)" : "var(--bad)";
  const word = r.state ? t(("mgState_" + r.state) as Key)
    : fill(t(("mgWhy_" + (r.why || "busy")) as Key), lang, { port: String(r.port), by: r.by ?? "" });
  const fix = !r.state && r.why ? fixKey[r.why] : undefined;
  return (
    <li className="rounded-xl border border-hair px-3.5 py-3">
      {/* a phone gets the address on its own line, what it is and whether it opens under it */}
      <div className="flex flex-col gap-1.5 sm:flex-row sm:flex-wrap sm:items-center sm:gap-x-3">
        <span className="flex items-baseline gap-2.5 min-w-0">
          <Dot color={tone} size={8} pulse={r.state === "own" || r.state === "panel" || r.state === "front"} />
          <bdi dir="ltr" className="ui-edge mono sensitive text-[12.5px] text-ink [overflow-wrap:anywhere] min-w-0 max-sm:flex-1">
            {/* a long one breaks after a slash, not inside a name */}
            {routeURL(r, hosts[0]).split(/([^:/]\/)/).map((s, i) => <Fragment key={i}>{s}{i % 2 === 1 && <wbr />}</Fragment>)}
          </bdi>
          {hosts.length > 1 && <span dir="ltr" className="text-[11.5px] text-ink3 num shrink-0">+{n(hosts.length - 1)}</span>}
        </span>
        <span className="flex flex-wrap items-center gap-x-2.5 gap-y-1 sm:flex-1">
          {r.guess && <Badge className="h-5 text-[11px] px-2" color="var(--warn)">{t("mgGuess")}</Badge>}
          <span className="text-[12px] text-ink3">{t(("mgFmt_" + (r.format ?? "")) as Key)}</span>
          <span className="ms-auto text-[12px] font-medium" style={{ color: tone }}>{word}</span>
        </span>
      </div>
      {fix && <p className="mt-1.5 text-[12px] text-ink3 leading-6">{t(fix)}</p>}
      {r.guess && <p className="mt-1.5 text-[12px] text-ink3 leading-6">{t("mgGuessHint")}</p>}
      {hosts.length === 0 && <p className="mt-1.5 text-[12px] text-ink3">{t("mgAnyHost")}</p>}
      {checks.length > 0 && (
        <ul className="mt-2.5 pt-2.5 border-t border-hair flex flex-col gap-2.5 sm:gap-1.5">
          {checks.map((c) => <HostLine key={c.name} c={c} https={r.scheme === "https"} ip={ip} />)}
        </ul>
      )}
    </li>
  );
}

function HostLine({ c, https, ip }: { c: HostCheck; https: boolean; ip: string }) {
  const { t, lang } = useI18n();
  const dnsTone = c.dns === "here" || c.dns === "cdn" ? "var(--ok)" : c.dns === "unknown" ? "var(--text3)" : c.dns === "elsewhere" ? "var(--warn)" : "var(--bad)";
  return (
    <li className="flex flex-wrap items-center gap-x-4 gap-y-1 text-[12px]">
      <bdi dir="ltr" className="ui-edge mono sensitive text-[11.5px] text-ink2 min-w-0 [overflow-wrap:anywhere] basis-full sm:basis-48 sm:flex-1">{c.name}</bdi>
      <Fact color={dnsTone}>{t(("mgDns_" + c.dns) as Key)}</Fact>
      {https && <Fact color={c.cert ? "var(--ok)" : "var(--warn)"} icon={<ShieldCheck className="size-3.5" />}>{c.cert ? t("mgCertHas") : t("mgCertNeeds")}</Fact>}
      {(c.dns === "elsewhere" || c.dns === "none") && ip && (
        <span className="basis-full text-ink3">{fill(t("mgDnsFix"), lang, { ip })}</span>
      )}
    </li>
  );
}

function Fact({ color, icon, children }: { color: string; icon?: ReactNode; children: ReactNode }) {
  return (
    <span className="inline-flex items-center gap-1.5 text-ink2">
      {icon ? <span style={{ color }}>{icon}</span> : <Dot color={color} size={6} />}
      {children}
    </span>
  );
}

// ---------------------------------------------------------------- 3. done

function Done({ done, onAgain }: { done: { r: Result; p: Preview }; onAgain: () => void }) {
  const { t, n } = useI18n();
  const { r, p } = done;
  const counts: [string, number][] = [[t("mgDoneCreated"), r.created], [t("mgDoneLinked"), r.linked], [t("mgDoneSkipped"), r.skipped]];
  const anyLinks = p.routes.length > 0;
  return (
    <div className="flex flex-col gap-5 rise">
      <div className="rounded-2xl border border-online/30 bg-online/[.06] p-5 flex flex-wrap items-center gap-x-6 gap-y-4">
        <span className="grid place-items-center size-12 rounded-2xl bg-online/15 text-online shrink-0"><CircleCheck className="size-6" /></span>
        <div className="min-w-0 flex-1">
          <div className="text-[15px] font-semibold text-ink">{t("mgDone")}</div>
          <div className="text-[12.5px] text-ink2 mt-0.5">{t("mgFrom").replace("{panel}", panelOf(p.panel).name)}</div>
        </div>
        <div className="grid grid-cols-3 gap-3 max-sm:w-full sm:flex sm:gap-6">
          {counts.map(([label, v]) => (
            <div key={label} className="text-center min-w-0">
              <div className="num text-[22px] leading-none font-semibold text-ink">{n(v)}</div>
              <div className="text-[11.5px] text-ink3 mt-1.5">{label}</div>
            </div>
          ))}
        </div>
      </div>
      {r.renamed > 0 && <p className="text-[12.5px] text-ink2">{t("mgDoneRenamed").replace("{n}", n(r.renamed))}</p>}
      {r.certificate === "custom" && <p className="text-[12.5px] text-warn">{t("mgCertCustom")}</p>}
      {r.certificate && r.certificate !== "custom" && <div className="text-warn"><ErrText raw={r.certificate} /></div>}
      {anyLinks && (
        <section>
          <h3 className="text-[13px] font-semibold text-ink mb-2.5">{t("mgAfterTitle")}</h3>
          <ol className="flex flex-col gap-2">
            {(["mgAfter1", "mgAfter2", "mgAfter3"] as Key[]).map((k, i) => (
              <li key={k} className="flex items-start gap-3 text-[12.5px] text-ink2 leading-6">
                <span className="grid place-items-center size-6 rounded-full bg-primary/12 text-primary2 text-[11.5px] num shrink-0">{n(i + 1)}</span>
                <span className="pt-px">{t(k)}{i === 0 && p.serverIp && <> <bdi dir="ltr" className="mono text-ink">{p.serverIp}</bdi></>}</span>
              </li>
            ))}
          </ol>
        </section>
      )}
      <StaysBehind left={r.left} />
      <div className="flex justify-end pt-4 border-t border-hair">
        <Button className={touch} icon={<FileUp className="size-4" />} onClick={onAgain}>{t("mgAnother")}</Button>
      </div>
    </div>
  );
}

// ---------------------------------------------------------------- the panels whose links are kept

function Sources({ list, ip, locked, onRemove }: { list: Source[]; ip: string; locked: boolean; onRemove: (s: Source) => Promise<unknown> }) {
  const { t, n, lang } = useI18n();
  return (
    <section className="mt-7 pt-6 border-t border-hair">
      <h3 className="text-[13px] font-semibold text-ink mb-3">{t("mgSources")}</h3>
      <ul className="flex flex-col gap-3">
        {list.map((s) => {
          const name = panelOf(s.panel).name;
          return (
            <li key={s.id} className="mach rounded-2xl p-4">
              <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
                <Mark id={s.panel} size="sm" />
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-x-2.5 gap-y-1">
                    <bdi dir="ltr" className="text-[14px] font-semibold text-ink">{name}</bdi>
                    <span className="text-[12px] text-ink3">{ago(s.added, lang)}</span>
                  </div>
                  {s.file && <bdi dir="ltr" className="block mono sensitive text-[11px] text-ink3 truncate">{s.file}</bdi>}
                </div>
                <span className="flex flex-wrap gap-1.5 max-sm:basis-full">
                  <Badge color="var(--text2)">{t("mgSourceUsers").replace("{n}", n(s.users))}</Badge>
                  <Badge color="var(--ok)" icon={<Link2 className="size-3.5" />}>{t("mgSourceLinks").replace("{n}", n(s.links))}</Badge>
                </span>
                <ConfirmButton className={cx(touch, "max-sm:bg-fg/[.035] max-sm:border max-sm:border-hair")} icon={<Unlink className="size-4" />} title={t("mgRemove")} body={t("mgRemoveBody").replace("{panel}", name)}
                  disabled={locked} onConfirm={() => { onRemove(s); }}>{t("mgRemove")}</ConfirmButton>
              </div>
              {s.routes.length > 0 && <div className="mt-3"><Routes list={s.routes} ip={ip} /></div>}
            </li>
          );
        })}
      </ul>
    </section>
  );
}
