// Raw errors from the server (Go, the cores, the network) as a sentence an
// owner can act on, in the panel's language. The raw text is kept for the
// details view; anything not recognised is shown as it is.
import { textIn, textOf, type Key } from "./i18n";
import { isRTL, numberTag, type Lang } from "./langs";

export interface Readable {
  text: string; // the sentence
  fix?: string; // what to do, when there is a clear step
  raw: string; // the original, for the details view
  known: boolean;
  /** "ltr" when a right-to-left language still lacks the sentence and it shows in
   *  English: the sentence and its fix then read left to right as one. */
  dir?: "ltr";
}

/** What the failed request was reaching, when it changes the advice. */
export type ErrAbout = "server" | "webhook";

interface Found {
  k: Key;
  fix?: Key;
  v?: Record<string, string>; // {host}, {core}…: names as they are
  n?: Record<string, string>; // {n}, {max}: numbers, written in the language's digits
}
type Rule = [RegExp, (m: RegExpExecArray, about?: ErrAbout) => Found];

// "Put "https://1.2.3.4:62051/state": dial tcp …" → the host the request went to
function target(raw: string): string {
  const m = /"https?:\/\/([^/":]+)(?::\d+)?[^"]*"/.exec(raw) ?? /dial (?:tcp|udp) ([^\s:]+):\d+/.exec(raw);
  return m ? m[1] : "";
}

// What any action can end in: no answer, or not the panel's; the password prompt, closed or not
// passed; a sign-in. Whole sentences only: they are also looked for in texts that may be the page's (see said).
const anywhere: Rule[] = [
  [/^no answer from the panel's server( \(status \d+\))?$/, () => ({ k: "connNoAnswer" })],
  [/^something in front of the panel refused the request as too large \(status 413\)$/, () => ({ k: "errProxyTooLarge", fix: "errProxyTooLargeFix" })],
  [/^the server answered with status (\d+) and no reason$/, (m) => ({ k: "errNoReason", fix: "errNoReasonFix", n: { n: m[1] } })],
  [/^confirm your password to do this$/, () => ({ k: "errNotConfirmed" })],
  [/^the password is not right$/, () => ({ k: "suWrongPassword" })],
  [/^the code is not right$/, () => ({ k: "suWrongCode" })],
  [/^enter the 6-digit code from your authenticator app$/, () => ({ k: "enterCode" })],
  [/^too many attempts, try again in a few minutes$/, () => ({ k: "suTooMany" })],
  // the first setup
  [/^this setup link is not valid; run `dunvex info` on the server for the right one$/, () => ({ k: "errSetupLink", fix: "errSetupLinkFix" })],
  [/^setup is already done; sign in instead$/, () => ({ k: "errSetupDone" })],
  [/^the password must not be the username$/, () => ({ k: "errPassIsName" })],
  // the settings
  [/^the hours between two updates of a subscription are a whole number up to (\d+)$/, (m) => ({ k: "errUpdateHours", n: { max: m[1] } })],
];

const rules: Rule[] = [
  ...anywhere,
  // putting a backup back, or going back to a moment (these three first: the reason follows in them)
  [/the copy from before it is in place now/i, () => ({ k: "errMomentCopy", fix: "errMomentCopyFix" })],
  [/back to what it was before, but not with all of it/i, () => ({ k: "errMomentPartly", fix: "errMomentPartlyFix" })],
  [/the restore before this one went through, and the database stays at its moment/i, () => ({ k: "errMomentFirst", fix: "errMomentFirstFix" })],
  [/^the panel could not look at the database as it was at that moment/i, () => ({ k: "errMomentSilent", fix: "errMomentSilentFix" })],
  [/^the panel cannot use the database as it was at that moment/i, () => ({ k: "errMomentUnusable", fix: "errMomentUnusableFix" })],
  [/^PostgreSQL did not stop at that moment/i, () => ({ k: "errMomentPast", fix: "errPitrReplayFix" })],
  [/the database from before could not be put back(.*there is no copy of it)?/i, (m) => ({ k: "errNotPutBack", fix: m[1] ? "errNotPutBackNoCopy" : "errNotPutBackFix" })],
  [/files of the backup could not be taken out again/i, () => ({ k: "errFilesStay", fix: "errRestoreCutOffFix" })],
  [/^no restore: the database is damaged/i, () => ({ k: "errDamaged", fix: "errDamagedFix" })],
  [/^choose an earlier moment: at this one too, the database is damaged/i, () => ({ k: "errStillDamaged", fix: "errStillDamagedFix" })],
  [/^there is no copy of the database from before this restore/i, () => ({ k: "errNoCopy" })],
  [/^no restore: the replay of the WAL up to that moment needs about (.+?) more on the disk of .+, and (.+?) is free/i, (m) => ({ k: "errPitrRoom", fix: "errPitrRoomFix", v: { need: m[1], free: m[2] } })],
  [/^no restore: going back to what the database is now, if the restore fails, needs about (.+?) more on the disk of .+, and (.+?) is free/i, (m) => ({ k: "errPitrRoom", fix: "errPitrRoomBackFix", v: { need: m[1], free: m[2] } })],
  [/^no restore: the archive has no WAL from (.+?) on until the backup after it/i, (m) => ({ k: "errPitrHole", fix: "errPitrHoleFix", v: { from: m[1] } })],
  [/^no restore: the archive has no WAL from .+? on until it began again/i, () => ({ k: "errPitrNoWayBack", fix: "errPitrNoWayBackFix" })],
  [/this is a backup of (.+?), not of Dunvex: bring its (\d+) users/i, (m) => ({ k: "errOtherPanel", fix: "errOtherPanelFix", v: { panel: m[1] }, n: { n: m[2] } })],
  [/this is not a Dunvex backup/i, () => ({ k: "errNotDunvex", fix: "errNotDunvexFix" })],
  [/this backup has no owner account in it/i, () => ({ k: "errNoOwner", fix: "errNoOwnerFix" })],
  [/this backup was made by a newer Dunvex/i, () => ({ k: "errNewerBackup", fix: "errNewerBackupFix" })],
  [/the passphrase is missing or wrong/i, () => ({ k: "errPassphrase", fix: "errPassphraseFix" })],
  [/the panel does not run as root on Linux here/i, () => ({ k: "errPitrRoot" })],
  [/the database is not on this server: its own server keeps its backups/i, () => ({ k: "errPitrElsewhere" })],
  [/^PostgreSQL archives its WAL in a way of its own/i, () => ({ k: "errPitrOthers", fix: "errPitrOthersFix" })],
  [/(pg_\w+) is not installed on this server/i, (m) => ({ k: "errPgTool", fix: "errPgToolFix", v: { core: m[1] } })],
  [/WAL archiving (?:fails now|does not work)|the archive does not say which backup leads/i, () => ({ k: "errPitrArchive", fix: "errPitrArchiveTry" })],
  [/PostgreSQL \S+ (?:stopped while it replayed the WAL|does not answer after the restore)/i, () => ({ k: "errPitrReplay", fix: "errPitrReplayFix" })],
  [/^no restore: /i, () => ({ k: "errRestoreNotBegun", fix: "errRestoreNotBegunFix" })],
  [/the restore was (?:interrupted|cut off) (\d+) times/i, (m) => ({ k: "errRestoreCutOff", fix: "errRestoreCutOffFix", n: { n: m[1] } })],
  [/the backup is damaged|the (?:backup|database|JSON file|\.\w+ file) cannot be (?:read|opened)|the backup's manifest is damaged|the backup has a file outside its folders/i, () => ({ k: "errBackupDamaged", fix: "errBackupDamagedFix" })],
  // an update: why the new version is not there, or not there any more
  [/^it did not come back on \S+ within \S+$/, () => ({ k: "errUpGone" })],
  [/^no answer any more from (.+)$/, (m) => ({ k: "errUpConfigs", v: { names: m[1] } })],
  [/^(.+) does not run$/, (m) => ({ k: "errUpCore", v: { core: m[1] } })],
  [/^it did not come up in (\d+) starts$/, (m) => ({ k: "errUpStarts", n: { n: m[1] } })],
  [/^(?:a restore|a backup|a point-in-time backup|an import) is (?:under way|being made)$/, () => ({ k: "errUpBusy" })],
  [/the signature is not Dunvex's/, () => ({ k: "errUpForged" })],
  [/^GitHub could not be reached$/, () => ({ k: "errUpGitHub", fix: "errUpGitHubFix" })],
  [/there is not enough room on the disk$/, () => ({ k: "errUpFull", fix: "errUpFullFix" })],
  [/no space left on device/i, () => ({ k: "errUpFull" })],
  [/^the program did not arrive$/, () => ({ k: "errUpNotSent" })],
  [/^the answer did not arrive$/, () => ({ k: "errUpLost" })],
  [/^there was no time left for the change$/, () => ({ k: "errUpLate" })],
  [/^this panel stopped before it knew$/, () => ({ k: "errUpOpen" })],
  [/^Dunvex (\S+) is on trial here: /, (m) => ({ k: "errUpTrial", v: { v: m[1] } })],
  [/^an update is under way already$/, () => ({ k: "errUpRunning" })],
  // bringing users from another panel
  [/this is a Dunvex backup/i, () => ({ k: "errDunvexBackup", fix: "errDunvexBackupFix" })],
  [/not a backup of a panel Dunvex can read/i, () => ({ k: "errNotBackup", fix: "errNotBackupFix" })],
  [/this is a PostgreSQL dump/i, () => ({ k: "errPgDump", fix: "errPgDumpFix" })],
  [/not a Hiddify Manager backup/i, () => ({ k: "errNotHiddify" })],
  [/the archive holds no database or JSON backup|the archive is packed inside too many others/i, () => ({ k: "errNoDbInArchive" })],
  [/the backup holds (\d+) users; at most (\d+)/i, (m) => ({ k: "errTooManyUsers", n: { n: m[1], max: m[2] } })],
  [/upload the old panel's backup file/i, () => ({ k: "errChooseBackup" })],
  [/the upload did not finish/i, () => ({ k: "errUploadCut", fix: "errUploadExpiredFix" })],
  [/the upload expired/i, () => ({ k: "errUploadExpired", fix: "errUploadExpiredFix" })],
  [/larger than (?:1 GB|512 MB)|request body too large/i, () => ({ k: "errTooLarge" })],
  [/([\w.-]+?)(?:-go)? is not installed/i, (m) => ({ k: "errNoCore", fix: "errNoCoreFix", v: { core: m[1] } })],
  [/telegram is not reachable/i, () => ({ k: "errTelegram", fix: "errTelegramFix" })],
  [/actively refused|connection refused|ECONNREFUSED/i, (m, about) => {
    const h = target(m.input);
    const fix: Key = about === "server" ? "errRefusedFixServer" : about === "webhook" ? "errRefusedFixHook" : "errRefusedFix";
    return h ? { k: "errRefusedHost", fix, v: { host: h } } : { k: "errRefused", fix };
  }],
  [/i\/o timeout|deadline exceeded|Client\.Timeout|timed out/i, (m) => {
    const h = target(m.input);
    return h ? { k: "errTimeoutHost", fix: "errTimeoutFix", v: { host: h } } : { k: "errTimeout", fix: "errTimeoutFix" };
  }],
  [/no such host|server misbehaving|NXDOMAIN/i, () => ({ k: "errDns", fix: "errDnsFix" })],
  [/network is unreachable|no route to host/i, () => ({ k: "errNoRoute" })],
  [/x509|certificate|tls: /i, () => ({ k: "errTls", fix: "errTlsFix" })],
  [/address already in use|bind: /i, () => ({ k: "errPortBusy", fix: "errPortBusyFix" })],
  [/permission denied|operation not permitted/i, () => ({ k: "errDenied" })],
  [/connection reset|broken pipe|unexpected EOF|\bEOF\b/i, () => ({ k: "errReset" })],
  [/\b401\b|unauthori[sz]ed|forbidden|\b403\b/i, () => ({ k: "errAuth" })],
];

/** Fills {name} slots: names isolated in their own direction, numbers in the language's digits. */
export function fill(text: string, lang: Lang, v?: Record<string, string>, n?: Record<string, string>): string {
  const nf = new Intl.NumberFormat(numberTag(lang), { useGrouping: false });
  return text.replace(/\{(\w+)\}/g, (all, k: string) => {
    if (n && k in n) return /^\d+$/.test(n[k]) ? nf.format(Number(n[k])) : n[k];
    if (v && k in v) return isRTL(lang) ? "⁨" + v[k] + "⁩" : v[k];
    return all;
  });
}

/** A raw error as a readable sentence for lang. */
export function readable(raw: string, lang: Lang, about?: ErrAbout): Readable {
  return find(rules, raw, lang, about);
}

/** The sentence and what to do about it, as one text. */
export function whole(r: Readable, lang: Lang): string {
  return r.text + (r.fix ? (lang === "zh" ? "。" : ". ") + r.fix : "");
}

/** What a message or a prompt says: the errors any action can end in, in lang. Another text
 *  stays as it is: it may be one of the page's. */
export function said(text: string, lang: Lang): string {
  const r = find(anywhere, text, lang);
  return r.known ? whole(r, lang) : text;
}

function find(list: Rule[], raw: string, lang: Lang, about?: ErrAbout): Readable {
  const s = (raw ?? "").trim();
  for (const [re, f] of list) {
    const m = re.exec(s);
    if (m) {
      const r = f(m, about);
      const dir = isRTL(lang) && !textIn(lang, r.k) ? "ltr" : undefined;
      return { text: fill(textOf(lang, r.k), lang, r.v, r.n), fix: r.fix && textOf(lang, r.fix), raw: s, known: true, dir };
    }
  }
  return { text: s, raw: s, known: false };
}

/** Replaces a raw error after a colon in an event line ("server X is not reachable: …"). */
export function readableTail(message: string, lang: Lang): string {
  const i = message.indexOf(": ");
  if (i < 0) return message;
  const r = readable(message.slice(i + 2), lang);
  return r.known ? message.slice(0, i + 2) + r.text : message;
}
