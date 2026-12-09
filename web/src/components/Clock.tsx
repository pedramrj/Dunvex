import { Clock as ClockIcon, TriangleAlert } from "lucide-react";
import type { ClockState } from "../lib/api";
import { ago, cx, nf } from "../lib/format";
import { useI18n, type Key } from "../lib/i18n";
import type { Lang } from "../lib/langs";
import { Badge } from "./ui";

// A server's clock (internal/clockkeeper): where its time comes from, how far
// off it is, and a warning when connections to it can fail. The server grades
// it (level); the panel only shows it.

const problemKey: Record<NonNullable<ClockState["problem"]>, Key> = {
  tls_clock: "clockPrTls",
  unreachable: "clockPrUnreach",
  too_few: "clockPrFew",
  disagree: "clockPrDisagree",
  permission: "clockPrPerm",
  kernel: "clockPrKernel",
};

/** A short span of time as the language writes it: "12 ms", "1.5 s", "3 min", "2 h". */
export function span(ms: number, lang: Lang): string {
  const a = Math.abs(ms);
  const u = (unit: string, v: number, digits = 0) => nf(lang, { style: "unit", unit, unitDisplay: "short", maximumFractionDigits: digits }).format(v);
  if (a < 1000) return u("millisecond", a);
  if (a < 120_000) return u("second", a / 1000, a < 10_000 ? 1 : 0);
  if (a < 7_200_000) return u("minute", a / 60_000);
  return u("hour", a / 3_600_000, 1);
}

type T = (k: Key) => string;

/** How far off the clock is ("" when no reading says). */
function offsetText(c: ClockState, t: T, lang: Lang): string {
  if (!c.known) return "";
  const off = c.offset_ms ?? 0;
  // within what the reading can tell, or what Dunvex leaves alone (50 ms)
  if (Math.abs(off) <= Math.max(c.margin_ms ?? 0, 50)) return t("clockOnTime");
  return t(off > 0 ? "clockBehind" : "clockAhead").replace("{t}", span(off, lang));
}

/** Where the clock's time comes from. */
function sourceText(c: ClockState, t: T): string {
  switch (c.source) {
    case "ntp":
      return t("clockNtp");
    case "dunvex-https":
      return t(c.domestic ? "clockHttpsHome" : "clockHttps");
    case "unsynced":
      return t(c.off ? "clockOffNote" : c.waiting ? "clockWaiting" : "clockUnkept");
  }
  return "—";
}

/** Dunvex's last correction ("" when it made none). */
function fixedText(c: ClockState, t: T, lang: Lang): string {
  if (!c.adjusted_at) return "";
  const d = c.adjust_ms ?? 0;
  return t("clockFixed").replace("{d}", (d < 0 ? "−" : "+") + span(d, lang)).replace("{ago}", ago(Math.floor(c.adjusted_at / 1000), lang));
}

/** The clock in one line, for a reading on a server's card. */
export function ClockLine({ c }: { c?: ClockState | null }) {
  const { t, lang } = useI18n();
  if (!c || c.source === "unknown") return <>—</>;
  const off = offsetText(c, t, lang);
  const fixed = fixedText(c, t, lang);
  return (
    <span className={cx(c.level === "bad" && "text-bad", c.level === "warn" && "text-warn")} title={fixed || undefined}>
      {off && <span className="num">{off} · </span>}
      {sourceText(c, t)}
    </span>
  );
}

/** A badge beside a server's status when its clock is off. */
export function ClockBadge({ c }: { c?: ClockState | null }) {
  const { t } = useI18n();
  if (!c?.level) return null;
  const color = c.level === "bad" ? "var(--bad)" : "var(--warn)";
  return <span title={t("clockWarnTitle")}><Badge color={color} icon={<ClockIcon className="size-3.5" />}>{t("clock")}</Badge></span>;
}

/** What is wrong with the clock and why it matters, when something is. */
export function ClockWarning({ c }: { c?: ClockState | null }) {
  const { t, lang } = useI18n();
  if (!c?.level) return null;
  const bad = c.level === "bad";
  const off = offsetText(c, t, lang);
  const what = [c.known && Math.abs(c.offset_ms ?? 0) >= 2000 ? off : "", c.problem ? t(problemKey[c.problem]) : sourceText(c, t)].filter(Boolean);
  return (
    <div className={cx("mb-4 flex gap-2 rounded-xl border px-3 py-2 text-[12.5px]", bad ? "border-bad/40 bg-bad/[.08]" : "border-warn/40 bg-warn/[.08]")}>
      <TriangleAlert className={cx("size-4 shrink-0 mt-0.5", bad ? "text-bad" : "text-warn")} />
      <div className="min-w-0">
        <div className="font-medium">{t("clockWarnTitle")}</div>
        {what.map((w) => <div key={w} className="text-ink2">{w}</div>)}
        {c.detail && <bdi dir="ltr" className="block break-words text-ink3">{c.detail}</bdi>}
        <div className="text-ink3 mt-1">{t("clockWarnHint")}</div>
      </div>
    </div>
  );
}
