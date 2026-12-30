import { useState, type ReactNode } from "react";
import { Radar, Siren } from "lucide-react";
import { api, type BridgeSettings, type NetRound, type NodeView, type ShutdownSettings } from "../lib/api";
import { ago, cx, date } from "../lib/format";
import { optional } from "../lib/digits";
import { useI18n, type Key } from "../lib/i18n";
import { isRTL } from "../lib/langs";
import { countryName, sosPrefix, useRegions } from "../lib/regions";
import { Facts } from "./PrivacyAsk";
import { Badge, Dot, Input, Label, Select, Textarea, Toggle, useToast } from "./ui";

// A bridge relay ready for a shutdown (docs/BRIDGE.md): it watches its own
// network, wakes the carriers and emergency configs that wait for a worse one,
// and the admin can hold a state or wake the configs by hand.

/** The network states a relay tells apart, best first (relay.NetState). */
export const NET_STATES = ["normal", "filtered", "whitelist", "ping", "shutdown"] as const;

const netColor = (s: string) => (s === "normal" ? "var(--ok)" : s === "filtered" || s === "whitelist" ? "var(--warn)" : "var(--bad)");

/** A state's name, and a level as "this state or worse". */
function useNetWords() {
  const { t } = useI18n();
  const name = (s: string) => ((NET_STATES as readonly string[]).includes(s) ? t(`netState_${s}` as Key) : s);
  const level = (i: number) => (i <= 0 ? t("netAlways") : i >= NET_STATES.length - 1 ? name("shutdown") : t("netOrWorse").replace("{s}", name(NET_STATES[i])));
  return { name, level };
}

/** The watch modes: automatic, off, or a state held by hand. */
function useWatchOptions() {
  const { t } = useI18n();
  const { name } = useNetWords();
  return [
    { value: "auto", label: t("netModeAuto") },
    { value: "off", label: t("netModeOff") },
    ...NET_STATES.map((s) => ({ value: s, label: t("netModeHold").replace("{s}", name(s)) })),
  ];
}

/** Which network states a Bridge carrier runs in: always, or from a worse one on. */
export function CarrierWhen({ value, onChange }: { value: number; onChange: (v: number) => void }) {
  const { t } = useI18n();
  const { level } = useNetWords();
  return (
    <label className="flex items-center gap-1.5 text-[12.5px] text-ink2">{t("sdWhen")}
      <Select className="h-8 w-auto py-0 text-[12.5px]" value={String(value)} onChange={(v) => onChange(Number(v))}
        options={NET_STATES.map((_, i) => ({ value: String(i), label: level(i) }))} /></label>
  );
}

const whyKey: Record<string, Key> = { detected: "netWhy_detected", "held by the admin": "netWhy_held", released: "netWhy_released", "watch turned off": "netWhy_off" };

/** A bridge relay's network as it sees it: the state in force, the last check,
 *  recent changes, its emergency configs, and the admin's override. */
export function NetWatchSection({ x, owner, onChange }: { x: NodeView; owner: boolean; onChange: () => void }) {
  const { t, lang, sep } = useI18n();
  const { name } = useNetWords();
  const toast = useToast();
  const watchOptions = useWatchOptions();
  const [busy, setBusy] = useState(false);
  const net = x.status?.net;
  const sd = x.bridge?.shutdown ?? {};
  const put = (body: { watch?: string; emergencyForce?: boolean }) => {
    setBusy(true);
    api(`nodes/${x.id}/network`, { method: "PUT", body })
      .then(() => { toast(t("saved")); onChange(); })
      .catch((e) => toast(e.message, "error"))
      .finally(() => setBusy(false));
  };
  const c = net ? netColor(net.state) : "var(--text3)";
  const held = !!net && net.mode !== "auto" && net.mode !== "off";
  const arrow = isRTL(lang) ? "←" : "→";
  const history = (net?.history ?? []).slice(-5).reverse();
  return (
    <div className={cx("mb-4 rounded-2xl border px-4 py-3 flex flex-col gap-2.5 text-[13px]", net && net.state !== "normal" ? "border-warn/40 bg-warn/[.06]" : "border-hair bg-fg/[.02]")}>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
        <Radar className="size-4 shrink-0" style={{ color: c }} />
        <span className="font-semibold">{t("netTitle")}</span>
        {net && <Badge color={c}><Dot color={c} size={6} pulse={net.state !== "normal"} />{name(net.state)}</Badge>}
        {net?.since ? <span className="text-ink3">{t("netSince").replace("{ago}", ago(net.since, lang))}</span> : null}
        {net?.mode === "off" && <span className="text-ink3">{t("netOff")}</span>}
        {held && <span className="text-warn">{t("netHeld")}</span>}
        {net?.pending && <span className="text-ink2">{t("netPending").replace("{s}", name(net.pending))}</span>}
        {held && net?.detected && net.detected !== net.state && <span className="text-ink3">{t("netDetected").replace("{s}", name(net.detected))}</span>}
        {owner && (
          <span className="ms-auto" title={t("netModeHint")}>
            <Select className="h-8 w-auto py-0 text-[12.5px]" value={sd.watch || "auto"} onChange={(v) => put({ watch: v })} options={watchOptions} />
          </span>
        )}
      </div>
      {!net && <p className="text-ink3 text-[12.5px]">{t("netNoReport")}</p>}
      {net?.last && <RoundLine r={net.last} />}
      {history.length > 0 && (
        <div className="flex flex-col gap-1 text-[12px]">
          <span className="text-ink3">{t("netHistory")}</span>
          {history.map((h) => (
            <div key={`${h.at}-${h.to}`} className="flex flex-wrap items-center gap-x-2">
              <Dot color={netColor(h.to)} size={6} />
              <span>{name(h.from)} {arrow} <b className="font-semibold">{name(h.to)}</b></span>
              <span className="text-ink3">{ago(h.at, lang)}{sep}{whyKey[h.why] ? t(whyKey[h.why]) : h.why}</span>
            </div>
          ))}
        </div>
      )}
      {sd.emergencyDomain && <EmergencyLine x={x} owner={owner} busy={busy} put={put} />}
    </div>
  );
}

/** What the relay's last check of its network saw, in one line. */
function RoundLine({ r }: { r: NetRound }) {
  const { t, lang, n } = useI18n();
  const of = (a: number, b: number) => <bdi dir="ltr" className="num">{n(a)}/{n(b)}</bdi>;
  const parts: ReactNode[] = [];
  if (r.foreign > 0) parts.push(<span key="f">{t("netAbroad")}: TCP {of(r.foreignTcp, r.foreign)} · TLS {of(r.foreignTls, r.foreign)}</span>);
  if (r.domesticN > 0) parts.push(<span key="d">{t("netInside")}: {of(r.domestic, r.domesticN)}</span>);
  if (r.pingN > 0) parts.push(<span key="p">{t("netPing")}: {of(r.ping, r.pingN)}</span>);
  if (r.lookupN > 0) parts.push(<span key="l">{t("netLookup")}: {of(r.lookup, r.lookupN)}</span>);
  parts.push(<span key="b" className={r.bridgeUp ? "text-online" : "text-warn"}>{r.bridgeUp ? t("netBridgeUp") : t("netBridgeDown")}{r.bridgeVia ? <> (<bdi dir="ltr">{r.bridgeVia}</bdi>)</> : null}</span>);
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-[12px] text-ink2">
      {parts}
      <span className="text-ink3">{t("netLast").replace("{ago}", ago(r.at, lang))}</span>
    </div>
  );
}

/** The relay's emergency configs: asleep or awake, their errors and certificate,
 *  and the switch that wakes them whatever the network. */
function EmergencyLine({ x, owner, busy, put }: { x: NodeView; owner: boolean; busy: boolean; put: (b: { emergencyForce: boolean }) => void }) {
  const { t, lang, n, sep } = useI18n();
  const { level } = useNetWords();
  const sd = x.bridge?.shutdown ?? {};
  const em = x.status?.net?.emergency;
  return (
    <div className="flex flex-col gap-1.5 pt-2.5 border-t border-hair">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
        <Siren className={cx("size-4 shrink-0", em?.awake ? "text-bad" : "text-ink3")} />
        <span className="font-semibold">{t("emTitle")}</span>
        <bdi dir="ltr" className="mono sensitive text-[12px] text-ink2">{sd.emergencyDomain}</bdi>
        {em && (em.awake
          ? <span className="text-online">{t("emAwake").replace("{ago}", ago(em.since ?? 0, lang))}{sep}{t("emStreams").replace("{n}", n(em.streams))}</span>
          : <span className="text-ink3">{t("emAsleep").replace("{s}", level(sd.emergencyFrom || 2))}</span>)}
        {owner && (
          <span className="ms-auto">
            <Toggle checked={!!sd.emergencyForce} disabled={busy} onChange={(v) => put({ emergencyForce: v })} label={t("emWake")} hint={t("emWakeHint")} />
          </span>
        )}
      </div>
      {em?.https && <div data-log className="text-[12px] text-bad">HTTPS: <bdi dir="ltr" className="break-words">{em.https}</bdi></div>}
      {em?.dns && <div data-log className="text-[12px] text-bad">DNS: <bdi dir="ltr" className="break-words">{em.dns}</bdi></div>}
      {em && (
        <div className="text-[12px]">
          {em.certExpiry
            ? <span className="text-ink2">{t("emCertUntil").replace("{date}", date(em.certExpiry, lang))}</span>
            : em.certError
              ? <span className="text-warn">{t("emCertError")} <bdi dir="ltr" className="break-words">{em.certError}</bdi></span>
              : <span className="text-ink3">{t("emCertNone")}</span>}
        </div>
      )}
    </div>
  );
}

/** A domestic resolver to show as an example, by country (a private address in Iran, the big public ones in China and Russia). */
const RESOLVER_EXAMPLE: Record<string, string> = { IR: "10.202.10.10:53", CN: "223.5.5.5:53", RU: "77.88.8.8:53" };

/** A bridge relay's shutdown settings, in its settings dialog: the watch, the
 *  carriers that wait for a worse network, more addresses abroad with their
 *  volume budget, a hop through another relay, and the emergency configs.
 *  country is the one the relay stands in (internal/regions). */
export function ShutdownFields({ bridge, set, servers, country }: { bridge: BridgeSettings; set: (b: BridgeSettings) => void; servers: NodeView[]; country?: string }) {
  const { t, lang } = useI18n();
  const regions = useRegions();
  const cc = (country || regions?.default || "IR").toUpperCase();
  const profile = regions?.countries.find((p) => p.code === cc);
  // its country's words; the Iranian ones until the countries load
  const say = (k: Key, iran: Key) => {
    if (!profile) return t(iran);
    const words: Record<string, string> = { "{country}": countryName(cc, lang, regions), "{tld}": "." + profile.tld, "{prefix}": sosPrefix(cc) };
    return Object.entries(words).reduce((s, [from, to]) => s.split(from).join(to), t(k));
  };
  const resolver = RESOLVER_EXAMPLE[cc] ?? "203.0.113.53:53";
  const { level } = useNetWords();
  const watchOptions = useWatchOptions();
  const sd: ShutdownSettings = bridge.shutdown ?? {};
  const up = (patch: Partial<ShutdownSettings>) => set({ ...bridge, shutdown: { ...sd, ...patch } });
  const on = (kind: string) => bridge.carriers.some((c) => c.kind === kind && c.on);
  // typed one per line; the server drops blank lines
  const lines = (v?: string[]) => (v ?? []).join("\n");
  const list = (s: string) => s.split("\n");
  const relays = servers.filter((s) => s.role === "relay");
  const domain = (sd.emergencyDomain ?? "").trim().replace(/\.$/, "").toLowerCase();
  return (
    <div className="flex flex-col gap-4 pt-4 mt-1 border-t border-hair">
      <div>
        <div className="font-semibold text-[14px]">{t("sdTitle")}</div>
        <p className="text-[12.5px] text-ink3 mt-1">{t("sdNote")}</p>
      </div>
      <label><Label>{t("netMode")}</Label>
        <Select value={sd.watch || "auto"} onChange={(v) => up({ watch: v })} options={watchOptions} />
        <p className="text-[12px] text-ink3 mt-1.5">{t("netModeHint")}</p></label>
      {on("poll") && (
        <label><Label hint={t("sdPollCdnHint")}>{t("sdPollCdn")}</Label>
          <Input dir="ltr" className="mono" value={sd.pollCdn ?? ""} placeholder="cdn.example.com" onChange={(e) => up({ pollCdn: e.target.value.trim() })} /></label>
      )}
      {on("rdns") && (
        <>
          <label><Label hint={say("rgSdRdnsZoneHint", "sdRdnsZoneHint")}>{t("sdRdnsZone")}</Label>
            <Input dir="ltr" className="mono" value={sd.rdnsZone ?? ""} placeholder="r.example.com" onChange={(e) => up({ rdnsZone: e.target.value.trim() })} /></label>
          <label><Label hint={t("sdRdnsResolversHint")}>{say("rgSdRdnsResolvers", "sdRdnsResolvers")}</Label>
            <Textarea dir="ltr" className="mono sensitive min-h-16" rows={2} value={lines(sd.rdnsResolvers)} placeholder={resolver} onChange={(e) => up({ rdnsResolvers: list(e.target.value) })} /></label>
        </>
      )}
      <label><Label hint={t("sdTargetsHint")}>{t("sdTargets")}</Label>
        <Textarea dir="ltr" className="mono sensitive min-h-16" rows={2} value={lines(sd.targetIps)} placeholder="203.0.113.20" onChange={(e) => up({ targetIps: list(e.target.value) })} /></label>
      <div>
        <Label hint={t("sdBudgetHint")}>{t("sdBudget")}</Label>
        <div className="flex flex-wrap items-center gap-2 text-[12.5px] text-ink2">
          <Input type="number" min={0} max={100000} inputMode="numeric" dir="ltr" className="num w-24 h-9" value={sd.budgetGb ? String(sd.budgetGb) : ""} placeholder="50" onChange={(e) => up({ budgetGb: optional(e.target.value) })} />
          <span>{t("wearGB")}</span>
          <Input type="number" min={0} max={30} inputMode="numeric" dir="ltr" className="num w-20 h-9" value={sd.budgetDays ? String(sd.budgetDays) : ""} placeholder="4" onChange={(e) => up({ budgetDays: optional(e.target.value) })} />
          <span>{t("wearDays", sd.budgetDays || 4)}</span>
        </div>
      </div>
      {relays.length > 0 && (
        <label><Label hint={t("sdHopHint")}>{t("sdHop")}</Label>
          <Select value={String(sd.hop ?? 0)} onChange={(v) => up({ hop: Number(v) })}
            options={[{ value: "0", label: t("sdHopNone") }, ...relays.map((r) => ({ value: String(r.id), label: r.name }))]} /></label>
      )}
      <div className="flex flex-col gap-3 rounded-xl border border-hair p-3">
        <div className="flex items-center gap-2 font-semibold text-[13.5px]"><Siren className="size-4 text-bad" />{t("emTitle")}</div>
        <p className="text-[12.5px] text-ink3">{say("rgSdEmNote", "sdEmNote")}</p>
        <Facts rows={[{ label: t("pvSosSeal"), value: t("pvSosSealV"), ok: true }, { label: t("pvSosOpen"), value: t("pvSosOpenV"), ok: false }]} />
        <p className="text-[12.5px] text-ink3">{t("pvSosWhen")}</p>
        <p className="text-[12.5px] text-ink3">{t("pvSosPack")}</p>
        <label><Label hint={say("rgSdEmDomainHint", "sdEmDomainHint")}>{t("sdEmDomain")}</Label>
          <Input dir="ltr" className="mono" value={sd.emergencyDomain ?? ""} placeholder={"relay.example." + (profile?.tld ?? "ir")} onChange={(e) => up({ emergencyDomain: e.target.value.trim() })} /></label>
        {domain && (
          <>
            <div className="flex flex-wrap gap-4">
              <label><Label>{t("sdEmPort")}</Label>
                <Input type="number" min={1} max={65535} inputMode="numeric" dir="ltr" className="num w-28" value={sd.emergencyPort ? String(sd.emergencyPort) : ""} placeholder={t("sdAuto")} onChange={(e) => up({ emergencyPort: optional(e.target.value) })} /></label>
              <label className="min-w-44"><Label>{t("sdEmFrom")}</Label>
                <Select value={String(sd.emergencyFrom || 2)} onChange={(v) => up({ emergencyFrom: Number(v) })}
                  options={[1, 2, 3, 4].map((i) => ({ value: String(i), label: level(i) }))} /></label>
            </div>
            <p className="text-[12px] text-ink3 -mt-1.5">{t("sdEmPortHint")}</p>
            <Toggle checked={!!sd.emergencyDns} onChange={(v) => up({ emergencyDns: v })} label={t("sdEmDns")} hint={say("rgSdEmDnsHint", "sdEmDnsHint")} />
            {sd.emergencyDns && (
              <label><Label hint={say("rgSdEmResolverHint", "sdEmResolverHint")}>{t("sdEmResolver")}</Label>
                <Input dir="ltr" className="mono sensitive" value={sd.emergencyResolver ?? ""} placeholder={resolver} onChange={(e) => up({ emergencyResolver: e.target.value.trim() })} /></label>
            )}
            <div className="field-recess p-3 text-[12.5px] flex flex-col gap-1.5">
              <div className="font-medium text-ink2">{t("sdDnsRecords")}</div>
              <DnsRecord type="A" name={domain} value={t("sdDnsRelayIp")} word />
              {sd.emergencyDns && <DnsRecord type="A" name={`ns.${domain}`} value={t("sdDnsRelayIp")} word />}
              {sd.emergencyDns && <DnsRecord type="NS" name={`t.${domain}`} value={`ns.${domain}`} />}
              <p className="text-ink3 text-[12px] mt-1">{cc === "IR" || !profile ? t("rgSdDnsInsideIR") : say("rgSdDnsInside", "sdDnsInIran")}</p>
              {profile?.icp && <p className="text-warn text-[12px]">{t("rgIcp")}</p>}
            </div>
          </>
        )}
      </div>
    </div>
  );
}

// DnsRecord is one record to create; word marks a value said in words (not a name).
function DnsRecord({ type, name, value, word }: { type: string; name: string; value: string; word?: boolean }) {
  return (
    <div className="grid grid-cols-[1.75rem_minmax(0,1fr)] gap-x-2 items-baseline" dir="ltr">
      <span className="mono text-[11.5px] text-ink3">{type}</span>
      {/* a long name wraps its value under it, not under the type */}
      <span className="flex flex-wrap items-baseline gap-x-2 min-w-0 [overflow-wrap:anywhere]">
        <bdi className="mono sensitive">{name}</bdi>
        <span className="text-ink3">→</span>
        {word ? <bdi className="text-ink2">{value}</bdi> : <bdi className="mono sensitive">{value}</bdi>}
      </span>
    </div>
  );
}
