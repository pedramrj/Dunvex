import { fill, readable, readableTail, whole } from "./errors";
import { textIn, textOf, type Key } from "./i18n";
import { isRTL, joinList, semicolon, type Lang } from "./langs";
import { updateSaid } from "./updates";

// Panel events are stored in English by the server. This turns the known
// messages into the panel's language; anything unknown is shown as it is,
// left to right.

// How each part the server filled in is shown: a name as it is (i), a number
// in the language's digits (n), a word from one of the lists below, or a
// raw error made readable (err).
type Part = "i" | "n" | "err" | "role" | "state" | "pay" | "reason" | "bulk" | "onoff";

const words: Record<Exclude<Part, "i" | "n" | "err">, Record<string, Key>> = {
  role: { owner: "evRole_owner", admin: "evRole_admin", reseller: "evRole_reseller" },
  state: { active: "evState_active", disabled: "evState_disabled", expired: "evState_expired", limited: "evState_limited", paused: "evState_paused" },
  pay: { card: "evPay_card", zarinpal: "evPay_zarinpal", usdt: "evPay_usdt", usdt_ton: "evPay_usdt_ton", ton: "evPay_ton", wallet: "evPay_wallet", manual: "evPay_manual" },
  reason: { "wrong password": "evReason_password", "wrong two-step code": "evReason_code" },
  bulk: { enable: "evBulk_enable", disable: "evBulk_disable", delete: "evBulk_delete", reset: "evBulk_reset", extend: "evBulk_extend", "add-data": "evBulk_addData" },
  onoff: { on: "evOn", off: "evOff" },
};

type Rule = [RegExp, Key, Part[]];

const rules: Rule[] = [
  [/^order (\S+) paid \((\w+), (\d+)\) and applied$/, "evOrderPaid", ["i", "pay", "n"]],
  [/^order (\S+) \((.*), (\d+)\) sent a receipt; it waits for approval$/, "evOrderReceipt", ["i", "i", "n"]],
  [/^order (\S+) rejected by (.+)$/, "evOrderRejected", ["i", "i"]],
  [/^(.+) recorded a sale: (.*) \((\d+)\)$/, "evSale", ["i", "i", "n"]],
  [/^user (.+) added from the SSH menu$/, "evSshAdd", ["i"]],
  [/^user (.+) deleted from the SSH menu$/, "evSshDel", ["i"]],
  [/^user (.+) changed from the SSH menu \((.+)\)$/, "evSshChange", ["i", "i"]],
  [/^admin (.+) signed in from (.+)$/, "evSignIn", ["i", "i"]],
  [/^owner account (.+) created from (.+)$/, "evOwnerCreated", ["i", "i"]],
  [/^(.+) signed out a session of (.+) \((.+), (.+)\)$/, "evSignOutOther", ["i", "i", "i", "i"]],
  [/^(.+) signed out a session \((.+), (.+)\)$/, "evSignOutOne", ["i", "i", "i"]],
  [/^(.+) signed out (\d+) other session\(s\)$/, "evSignOutMany", ["i", "n"]],
  [/^(.+) created the API key "(.*)"$/, "evApiKeyNew", ["i", "i"]],
  [/^(.+) deleted the API key "(.*)"$/, "evApiKeyDel", ["i", "i"]],
  [/^(.+) added the server (.+) \((.+)\)$/, "evServerAdd", ["i", "i", "i"]],
  [/^server (.+) was added and paired$/, "evServerPaired", ["i"]],
  [/^server (.+) is not reachable: (.+)$/, "evServerDown", ["i", "err"]],
  [/^server (.+) is reachable again$/, "evServerUp", ["i"]],
  [/^server (.+): Dunvex corrected its clock by (\S+)$/, "evClockFixed", ["i", "i"]],
  [/^server (.+): its clock is right again$/, "evClockOK", ["i"]],
  [/^server (.+): its clock is too far off for TLS$/, "evClockTLS", ["i"]],
  [/^server (.+): its clock is (\S+) off$/, "evClockOff", ["i", "i"]],
  [/^server (.+): nothing keeps its clock right$/, "evClockUnkept", ["i"]],
  [/^(.+) removed the server (.+) and its protocols$/, "evServerRemoved", ["i", "i"]],
  [/^failed sign-in for "(.*)" from (.+) \((.+)\)$/, "evSignInFailed", ["i", "i", "reason"]],
  [/^(.+) added admin (.+) \((.+)\)$/, "evAdminAdd", ["i", "i", "role"]],
  [/^(.+) removed admin (.+)$/, "evAdminDel", ["i", "i"]],
  [/^(.+) turned on two-step login$/, "ev2faOn", ["i"]],
  [/^(.+) turned off two-step login$/, "ev2faOff", ["i"]],
  [/^(.+) was still connected after losing access; Xray restarted to disconnect it$/, "evKicked", ["i"]],
  [/^(.+): port (\d+) is busy, that protocol was paused$/, "evPortBusy", ["i", "i"]],
  [/^the public address of this server is not known: /, "evNoAddress", []],
  [/^(.+) updated to (.+)$/, "evUpdated", ["i", "i"]],
  [/^(?:the new )?(.+?) did not run here, so the previous one came back: (.+)$/s, "evCoreBack", ["i", "err"]],
  [/^(.+) added on port (\d+)$/, "evInboundAdd", ["i", "i"]],
  [/^inbound on port (\d+) removed$/, "evInboundDel", ["i"]],
  [/^(.+) used (\d+) devices at once \(limit (\d+)\) and is paused for (\d+) minutes$/, "evDevices", ["i", "n", "n", "n"]],
  [/^settings updated$/, "evSettings", []],
  [/^(.+) restores the panel from (.+); it restarts for that$/, "evRestoreAsked", ["i", "i"]],
  [/^the restore of (.+) did not go through, and nothing was changed: (.+)$/s, "evRestoreFailed", ["i", "err"]],
  [/^the restore of (.+?) broke off, and the database from before is not back: .+$/s, "evRestoreBroken", ["i"]],
  [/^the restore of (.+?) broke off, and files of the backup are still here: .+$/s, "evRestoreFilesStay", ["i"]],
  [/^the panel was restored from (.+)$/, "evRestored", ["i"]],
  [/^WAL archiving does not work: (.+)\. PostgreSQL keeps the WAL for it \((.+) now, (.+) free\), and the panel tries again every hour$/s, "evArchiveFails", ["i", "i", "i"]],
  [/^WAL archiving is paused, so that the WAL does not fill the disk: (.+)\. A restore to a moment does not reach the changes from now on; the panel tries again every hour$/s, "evArchivePaused", ["i"]],
  [/^WAL archiving works again$/, "evArchiveBack", []],
  [/^WAL archiving works now, from a new backup on: .+$/, "evArchiveBegun", []],
  [/^the \S+ point-in-time backup failed: (.+)$/s, "evPitrBackupFailed", ["err"]],
  [/^(.+?) brought (\d+) users from (.+?) \((.*)\): (\d+) new, (\d+) joined to users already here, (\d+) left out$/, "evMigrated", ["i", "n", "i", "i", "n", "n", "n"]],
  [/^certificate issued for (.+)$/, "evCertIssued", ["i"]],
  [/^no certificate for (.+) yet: (.+)$/, "evCertNone", ["i", "i"]],
  [/^the certificate could not be renewed: (.+)$/, "evCertRenewFail", ["i"]],
  [/^the certificate for (.+) expires in (\d+) days$/, "evCertExpiring", ["i", "n"]],
  [/^the certificate for (.+) has expired$/, "evCertExpired", ["i"]],
  [/^domain (.+): it has no DNS record \(or the domain has ended\)$/, "evDomNoDns", ["i"]],
  [/^domain (.+): it points elsewhere \((.+)\)$/, "evDomElsewhere", ["i", "i"]],
  [/^domain (.+): it is proxied by Cloudflare; turn the orange cloud off for a direct name$/, "evDomProxied", ["i"]],
  [/^domain (.+): it points straight at this server; turn Cloudflare's proxy on for a CDN name$/, "evDomDirect", ["i"]],
  [/^domain (.+): it does not point at Cloudflare \((.+)\)$/, "evDomNotCf", ["i", "i"]],
  [/^domain (.+) points where it should again$/, "evDomOk", ["i"]],
  [/^the domain (.+) expires at its registrar in (\d+) days; renew it there$/, "evRegExpiring", ["i", "n"]],
  [/^the domain (.+) has expired at its registrar$/, "evRegExpired", ["i"]],
  [/^(\d+) domain\(s\) moved to the Domains page$/, "evDomMoved", ["n"]],
  [/^the domains follow settings changed outside the panel$/, "evDomFollow", []],
  [/^(.+) changed the domains \((\d+)\)$/, "evDomChanged", ["i", "n"]],
  [/^(.+) kept a Cloudflare token for the domains$/, "evCfKept", ["i"]],
  [/^(.+) removed the kept Cloudflare token$/, "evCfRemoved", ["i"]],
  [/^(.+) pointed (.+) at this server through Cloudflare$/, "evCfPointed", ["i", "i"]],
  [/^(.+) asked for a certificate$/, "evCertAsked", ["i"]],
  [/^(\d+) TLS protocol\(s\) now use (.+) as their name$/, "evTlsName", ["n", "i"]],
  [/^(.+) put (.+) behind Cloudflare$/, "evCfBehind", ["i", "i"]],
  [/^(.+) changed from Telegram \((.+)\)$/, "evTgChanged", ["i", "i"]],
  [/^(.+) connected for the first time; plan of (\d+) days started$/, "evFirstConn", ["i", "n"]],
  [/^(.+) created (\d+) user\(s\) \((.+)\)$/, "evBulkCreatedBy", ["i", "n", "i"]],
  [/^(\d+) user\(s\) created \((.+)\)$/, "evBulkCreated", ["n", "i"]],
  [/^(.+) is now (\w+) and was disconnected$/, "evStateKicked", ["i", "state"]],
  [/^(.+) is now (\w+)$/, "evState", ["i", "state"]],
  [/^(.+) linked Telegram$/, "evTgLinked", ["i"]],
  [/^(.+) wrote to support: \[photo\]$/s, "evSupportPhoto", ["i"]],
  [/^(.+) wrote to support: \[photo\] (.+)$/s, "evSupportPhotoText", ["i", "i"]],
  [/^(.+) wrote to support: (.*)$/s, "evSupport", ["i", "i"]],
  [/^(.+) changed the support inbox \((on|off)\)$/, "evSupportInbox", ["i", "onoff"]],
  [/^(.+) usage reset \((.+)\)$/, "evUsageReset", ["i", "i"]],
  [/^(.+): bulk (\S+) on (\d+) user\(s\)$/, "evBulk", ["i", "bulk", "n"]],
  [/^credentials of (.+) regenerated$/, "evCreds", ["i"]],
  [/^user (.+) created from Telegram$/, "evTgUserNew", ["i"]],
  [/^user (.+) deleted from Telegram$/, "evTgUserDel", ["i"]],
  [/^user (.+) deleted$/, "evUserDel", ["i"]],
];

// The line about an update: what went where, or what failed and why, part by part.
function updateText(message: string, lang: Lang): { text: string; dir: "rtl" | "ltr" } | null {
  const u = updateSaid(message);
  if (!u) return null;
  const l = textIn(lang, "evUpOn") ? lang : "en"; // where the texts are missing, all of it is English
  const name = (s: string) => (s === "this server" ? textOf(l, "evUpHere") : fill("{s}", l, { s }));
  const says = u.says.map(({ key, with: list }) => {
    const v = list.map((x) => {
      if (Array.isArray(x)) return joinList(l, x.map(name));
      const why = readable(x, l);
      return why.known ? why.text : name(x);
    });
    return key ? textOf(l, key).replace(/\{(\d)\}/g, (_, i: string) => v[Number(i) - 1]) : v[0];
  });
  const who = u.who === "nightly update" ? textOf(l, "evUpNight") : name(u.who);
  return { text: (u.who && who + (l === "zh" ? "：" : ": ")) + says.join(semicolon(l)), dir: isRTL(l) ? "rtl" : "ltr" };
}

/** Why an update's button did nothing: a reason with what to do about it, or a line as the events have it. */
export function updateError(raw: string, lang: Lang): string {
  const r = readable(raw, lang);
  if (!r.known) return updateText(raw, lang)?.text ?? raw;
  const text = whole(r, lang);
  return text.charAt(0).toLocaleUpperCase(lang) + text.slice(1); // in an event it stands behind a colon
}

/** The event text for the current language, and the direction to show it in. */
/** aboutSupport tells an event that says who wrote to support, and what: presentation mode covers it whole. */
export const aboutSupport = (message: string) => / wrote to support(?: on the subscription page)?: /.test(message);

export function eventText(message: string, lang: Lang): { text: string; dir: "rtl" | "ltr" } {
  const update = updateText(message, lang);
  if (update) return update;
  if (lang !== "en") {
    for (const [re, key, parts] of rules) {
      const m = re.exec(message);
      const tmpl = m && textIn(lang, key);
      if (!m || !tmpl) continue;
      const v: Record<string, string> = {};
      const n: Record<string, string> = {};
      parts.forEach((p, i) => {
        const s = m[i + 1] ?? "";
        if (p === "n") n[i + 1] = s;
        else if (p === "i") v[i + 1] = s;
        else if (p === "err") {
          const r = readable(s, lang);
          if (r.known) n[i + 1] = r.text; // already in the language: not isolated
          else v[i + 1] = s;
        } else {
          const k = words[p][s];
          if (k) n[i + 1] = textOf(lang, k);
          else v[i + 1] = s;
        }
      });
      return { text: fill(tmpl, lang, v, n), dir: isRTL(lang) ? "rtl" : "ltr" };
    }
  }
  return { text: readableTail(message, lang), dir: "ltr" };
}
