// Reporting a problem with Dunvex itself to its maker: the project's issues on
// GitHub, not this server's admin. The Overview carries the card (look first,
// describe it, follow it), the Users page a single line. The report form opens
// with the version and the diagnostics filled in. The diagnostics hold versions
// and which cores and protocols run, never an address, domain, port, name or
// password: the server leaves those out (internal/server/report.go), and the
// card shows the exact text before anything leaves the panel.
import { useEffect, useState, type CSSProperties, type ReactNode } from "react";
import { ArrowUpRight, Check, ChevronDown, CircleArrowUp, Copy, Lightbulb, Lock, Search, ShieldAlert } from "lucide-react";
import { api, VERSION_LABEL } from "../lib/api";
import { copyText, cx } from "../lib/format";
import { useI18n, type Key } from "../lib/i18n";
import { usePrefs } from "../lib/prefs";
import { can, navigate, useSession } from "../App";
import { GitHubMark, REPO_URL } from "./Signature";
import { buttonClass, Dot, Panel, useToast } from "./ui";

/** What the server lets into a public report (GET /diagnostics). */
type Diagnostics = {
  version: string;
  latest?: string;
  behind?: boolean;
  os?: string;
  arch?: string;
  go?: string;
  database?: string;
  cores?: string[];
  protocols?: string[];
  servers: number;
  relays: number;
  problems: number;
  full: boolean; // false: the version alone (resellers and team roles)
};

const ISSUES = REPO_URL + "/issues";
const query = (params: Record<string, string>) => Object.entries(params).map(([k, v]) => `${k}=${encodeURIComponent(v)}`).join("&");
// GitHub's issue forms fill a field from the query by its id (.github/ISSUE_TEMPLATE)
const reportUrl = (version: string, diagnostics: string) => `${ISSUES}/new?${query({ template: "bug.yml", version, diagnostics })}`;
const ideaUrl = (version: string) => `${ISSUES}/new?${query({ template: "idea.yml", version })}`;
const SEARCH_URL = `${ISSUES}?${query({ q: "is:issue" })}`;
const MINE_URL = `${ISSUES}?${query({ q: "is:issue author:@me" })}`;
const SECURITY_URL = REPO_URL + "/security";
const RELEASES_URL = REPO_URL + "/releases";

function useDiagnostics() {
  const [d, setD] = useState<Diagnostics | null>(null);
  useEffect(() => {
    let alive = true;
    api<Diagnostics>("diagnostics").then((r) => alive && setD(r)).catch(() => {});
    return () => { alive = false; };
  }, []);
  return d;
}

/** The diagnostics as they go into a report: plain English lines for the maker, the same in every language. */
function diagnosticsText(d: Diagnostics | null, lang: string, theme: string) {
  const out = [`Dunvex ${d?.version || VERSION_LABEL}` + (d?.behind && d.latest ? ` (newest: ${d.latest})` : "")];
  if (d?.full) {
    const sys = [d.os, d.arch, d.go, d.database].filter(Boolean).join(", ");
    if (sys) out.push("System: " + sys);
    if (d.cores?.length) out.push("Cores: " + d.cores.join("; "));
    out.push("Protocols: " + (d.protocols?.length ? d.protocols.join("; ") : "none"));
    out.push(`Other servers: ${d.servers}, relays: ${d.relays}, problems now: ${d.problems}`);
  }
  out.push("Browser: " + navigator.userAgent);
  out.push(`Panel: ${lang}, ${theme} theme, ${window.innerWidth}×${window.innerHeight}`);
  return out.join("\n");
}

/** A link to GitHub in a new tab, with a button's look. */
function Out({ href, variant = "ghost", icon, children }: { href: string; variant?: "primary" | "ghost" | "soft" | "quiet"; icon?: ReactNode; children: ReactNode }) {
  const { t } = useI18n();
  return (
    <a href={href} target="_blank" rel="noopener noreferrer" className={buttonClass(variant, "sm", "max-w-full min-h-8 py-1 !h-auto !whitespace-normal text-start [&>svg]:shrink-0")}>
      {icon}
      {children}
      <span className="sr-only">{t("rpNewTab")}</span>
      <ArrowUpRight aria-hidden className="size-3.5 -ms-0.5 opacity-60" />
    </a>
  );
}

function CopyDiagnostics({ text }: { text: string }) {
  const { t } = useI18n();
  const toast = useToast();
  const [done, setDone] = useState(false);
  useEffect(() => {
    if (!done) return;
    const id = setTimeout(() => setDone(false), 1800);
    return () => clearTimeout(id);
  }, [done]);
  const copy = () => copyText(text).then(() => { setDone(true); toast(t("rpCopied")); }).catch(() => {});
  return (
    <button type="button" onClick={copy} className={buttonClass("ghost", "sm")}>
      {done ? <Check className="size-4 text-ok" /> : <Copy className="size-4" />}
      {t("rpCopy")}
    </button>
  );
}

/** The version that runs, its LED green when it is the newest release and amber when a newer one is out. */
function VersionChip({ d, version }: { d: Diagnostics | null; version: string }) {
  const { t } = useI18n();
  const state = !d?.latest ? "" : d.behind ? t("abNewer").replace("{v}", d.latest) : t("abUpToDate");
  return (
    <span data-tip={state || undefined} className="inline-flex items-center gap-2 h-8 px-3 rounded-full border border-hair bg-fg/[.03] text-[12px] text-ink2">
      {d?.latest && <Dot color={d.behind ? "var(--warn)" : "var(--ok)"} />}
      <bdi dir="ltr" className="mono">{version}</bdi>
      {state && <span className="sr-only">{state}</span>}
    </span>
  );
}

/** One step of the three, on a dashed line to the next; the step with the main action has a filled mark. */
function Step({ at, title, text, main, children }: { at: 1 | 2 | 3; title: Key; text: Key; main?: boolean; children: ReactNode }) {
  const { t, n } = useI18n();
  return (
    <li className="relative min-w-0">
      {at < 3 && <span aria-hidden className="hidden sm:block absolute top-[13px] start-9 -end-4 border-t border-dashed border-hair2" />}
      <span className={cx("grid place-items-center size-7 rounded-full border text-[12px] font-semibold num",
        main ? "bg-primary/15 border-primary/45 text-primary2" : "bg-fg/[.03] border-hair2 text-ink2")}>{n(at)}</span>
      <h3 className="mt-3 text-[13.5px] font-semibold">{t(title)}</h3>
      <p className="mt-1 text-[12.5px] leading-6 text-ink3 max-w-[42ch] text-pretty">{t(text)}</p>
      <div className="mt-3 flex flex-wrap items-center gap-2">{children}</div>
    </li>
  );
}

/** The card on the Overview: three steps to a report, then the rest of what reaches the maker. */
export function ReportPanel({ style, className }: { style?: CSSProperties; className?: string }) {
  const { t, lang } = useI18n();
  const { resolvedTheme } = usePrefs();
  const { me } = useSession();
  const d = useDiagnostics();
  const version = d?.version || VERSION_LABEL;
  const text = diagnosticsText(d, lang, resolvedTheme);
  const owner = me.admin.role === "owner";
  return (
    <div style={style} className={className}>
      <Panel icon={<GitHubMark className="size-4" />} title={t("rpTitle")} action={<VersionChip d={d} version={version} />}
        sub={owner ? t("rpSub") : <>{t("rpSub")} {t("rpNotOwner")}</>}>
        <ol className="grid gap-x-6 gap-y-6 sm:grid-cols-3">
          <Step at={1} title="rpStep1" text="rpStep1Text">
            <Out href={SEARCH_URL} icon={<Search className="size-4" />}>{t("rpSearch")}</Out>
          </Step>
          <Step at={2} title="rpStep2" text="rpStep2Text" main>
            <Out href={reportUrl(version, text)} variant="primary" icon={<GitHubMark className="size-4" />}>{t("rpReport")}</Out>
          </Step>
          <Step at={3} title="rpStep3" text="rpStep3Text">
            <Out href={MINE_URL} variant="quiet">{t("rpMine")}</Out>
          </Step>
        </ol>

        {d?.behind && d.latest && (
          <div className="mt-5 flex flex-wrap items-center gap-3 rounded-xl border border-warn/30 bg-warn/[.06] px-3.5 py-2.5">
            <CircleArrowUp className="size-4 shrink-0 text-warn" />
            <p className="flex-1 min-w-[12rem] text-[12.5px] leading-6 text-ink2">{t("rpBehind").replace("{v}", d.latest)}</p>
            {can(me.admin.role, "admin") && (
              <button type="button" onClick={() => navigate("nodes")} className={buttonClass("soft", "sm")}>{t("abUpdate")}</button>
            )}
          </div>
        )}

        <div className="mt-5 pt-4 border-t border-hair flex flex-col gap-3">
          <p className="flex items-start gap-2 text-[12px] leading-5 text-ink3 max-w-[80ch]">
            <Lock className="size-3.5 mt-[3px] shrink-0" />
            <span>{t("rpPrivacy")}</span>
          </p>
          <div className="flex flex-wrap items-center gap-2">
            <CopyDiagnostics text={text} />
            <Out href={ideaUrl(version)} variant="quiet" icon={<Lightbulb className="size-4" />}>{t("rpIdea")}</Out>
            <Out href={SECURITY_URL} variant="quiet" icon={<ShieldAlert className="size-4" />}>{t("rpSecurity")}</Out>
            <Out href={RELEASES_URL} variant="quiet">{t("rpNews")}</Out>
          </div>
          <details className="group">
            <summary className="inline-flex items-center gap-1.5 cursor-pointer select-none rounded-md text-[12.5px] text-ink2 hover:text-ink list-none [&::-webkit-details-marker]:hidden">
              {t("rpWhat")}
              <ChevronDown aria-hidden className="size-3.5 transition-transform duration-200 group-open:rotate-180" />
            </summary>
            <pre dir="ltr" translate="no" className="mt-2 max-h-56 overflow-auto rounded-xl border border-hair bg-fg/[.03] p-3 mono text-[11.5px] leading-5 text-ink2 whitespace-pre-wrap break-words">{text}</pre>
          </details>
        </div>
      </Panel>
    </div>
  );
}

/** The single line on the Users page: what it is for, and the two ways to write to the maker. */
export function ReportLine({ className }: { className?: string }) {
  const { t, lang } = useI18n();
  const { resolvedTheme } = usePrefs();
  const { me } = useSession();
  const d = useDiagnostics();
  const version = d?.version || VERSION_LABEL;
  return (
    <section aria-label={t("rpTitle")} className={cx("spot glass edge rounded-[18px] flex flex-wrap items-center gap-x-4 gap-y-3 px-[var(--pad)] py-3.5", className)}>
      <div className="flex items-start gap-3 min-w-0 flex-1 basis-72">
        <span className="grid place-items-center size-8 rounded-lg bg-fg/[.05] border border-hair text-ink2 shrink-0"><GitHubMark className="size-4" /></span>
        <div className="min-w-0">
          <p className="text-[13.5px] font-semibold text-pretty">{t("rpLine")}</p>
          <p className="mt-0.5 text-[12px] leading-5 text-ink3 text-pretty">{t(me.admin.role === "owner" ? "rpLineOwner" : "rpNotOwner")}</p>
        </div>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <Out href={ideaUrl(version)} variant="quiet" icon={<Lightbulb className="size-4" />}>{t("rpIdea")}</Out>
        <Out href={reportUrl(version, diagnosticsText(d, lang, resolvedTheme))} variant="soft" icon={<GitHubMark className="size-4" />}>{t("rpReport")}</Out>
      </div>
    </section>
  );
}
