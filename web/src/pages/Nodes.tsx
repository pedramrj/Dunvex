import { useCallback, useEffect, useState, type ReactNode } from "react";
import { ArrowRightLeft, CircleArrowUp, Cpu, Globe, HardDrive, LayoutGrid, Link2, List, MemoryStick, Network, Pencil, Plus, Power, RefreshCw, Server, Settings2, ShieldCheck, Trash2, TriangleAlert, Users as UsersIcon } from "lucide-react";
import { api, type BridgeCarrierPref, type BridgeSettings, type CarrierStat, type CoreStatus, type ECHStatus, type Geo, type NodeView, type Overview, type RelayStat, type ServerVersion, type Versions } from "../lib/api";
import { firstGap, given } from "../lib/digits";
import { ago, bytes, cx, date, duration, speed, dtf } from "../lib/format";
import { fill, readable, whole } from "../lib/errors";
import { updateError } from "../lib/events";
import { useI18n, type Key } from "../lib/i18n";
import { joinList } from "../lib/langs";
import { Badge, Button, ConfirmButton, CopyField, Dialog, Dot, ErrorState, FillFirst, IconButton, Input, KV, Label, Needed, Panel, Segmented, Select, Skeleton, Textarea, Toggle, useToast } from "../components/ui";
import { Spark } from "../components/charts";
import { Logo } from "../components/Logo";
import { Flag } from "../components/Flag";
import { PageHead, useSession } from "../App";
import { ErrText } from "../components/ErrText";
import { NameState, ServerNamesDialog } from "../components/ServerNames";
import { Cells } from "../components/Rack";
import { BlockedFromIran, IranPanel, WearBox } from "../components/IranSignals";
import { useIran } from "../lib/iran";
import { ClockBadge, ClockLine, ClockWarning } from "../components/Clock";
import { CarrierWhen, NetWatchSection, ShutdownFields } from "../components/Shutdown";
import { RelayCountryField } from "../components/Countries";
import { countryName, useRegions, type RegionsView } from "../lib/regions";
import type { IranView } from "../lib/api";

const INSTALL_NODE = "bash <(curl -Ls https://raw.githubusercontent.com/pedramrj/Dunvex/main/install.sh) node";
/** The node installer with the agent on a port Iranian datacenters let in from abroad. */
const INSTALL_NODE_IRAN = "DUNVEX_NODE_PORT=2096 " + INSTALL_NODE;
/** A city to name a relay after in the country it stands in, for the name field's placeholder. */
const RELAY_CITY: Record<string, string> = {
  IR: "Tehran", CN: "Shanghai", RU: "Moscow", TM: "Ashgabat", MM: "Yangon", PK: "Karachi", TR: "Istanbul", AE: "Dubai", SA: "Riyadh",
  QA: "Doha", OM: "Muscat", EG: "Cairo", BY: "Minsk", VN: "Hanoi", UZ: "Tashkent", KZ: "Almaty", VE: "Caracas", CU: "Havana", ET: "Addis Ababa",
};
/** The country a relay form stands for: the one chosen, else the relay's own, else the panel's default. */
const formCountry = (f: { country: string }, region: string | undefined, regions: RegionsView | null) => f.country || region || regions?.default || "";

/** This server and every node it runs protocols on, with their real state. */
export function NodesPage() {
  const { t, lang, n, pc, sep } = useI18n();
  const { me } = useSession();
  const owner = me.admin.role === "owner";
  const [d, setD] = useState<Overview | null>(null);
  const [geo, setGeo] = useState<Geo | null>(null);
  const [nodes, setNodes] = useState<NodeView[] | null>(null);
  const [err, setErr] = useState("");
  const [mode, setMode] = useState<"grid" | "list">("grid");
  const [adding, setAdding] = useState(false);
  const [updatingAll, setUpdatingAll] = useState(false);
  const [vers, setVers] = useState<Versions | null>(null);
  const [selfBusy, setSelfBusy] = useState(false);
  const [renaming, setRenaming] = useState(false); // this server's own name, as a node's
  const [name, setName] = useState("");
  const [naming, setNaming] = useState(false);
  const toast = useToast();
  const iran = useIran(); // seen from Iran, and each address's wear
  const loadVersions = useCallback((check = false) => api<Versions>("versions" + (check ? "?check=1" : "")).then(setVers).catch(() => {}), []);
  const loadNodes = useCallback(() => { loadVersions(); return api<NodeView[]>("nodes").then(setNodes).catch(() => {}); }, [loadVersions]); // a failed refresh keeps the servers shown
  useEffect(() => {
    let alive = true;
    const load = () => {
      api<Overview>("overview?days=1").then((r) => alive && setD(r)).catch((e) => alive && setErr(e.message));
      loadNodes();
    };
    load();
    const id = setInterval(load, 5000);
    api<Geo>("network/geo").then(setGeo).catch(() => {});
    return () => { alive = false; clearInterval(id); };
  }, [loadNodes]);
  if (!d) return err ? <ErrorState message={err} /> : <Skeleton className="h-96" />;
  const s = d.system;
  const pct = (a: number, b: number) => (b ? (a / b) * 100 : 0);
  const problems = Object.keys(d.coreErrors ?? {}).length + (d.inboundErrs ?? 0);
  const hist = d.history.slice(-90);
  const live = d.live[d.live.length - 1] ?? { up: 0, down: 0 };
  const servers = (nodes ?? []).filter((x) => x.role !== "relay"); // where a relay can point
  const verOf = (id: number) => vers?.servers.find((v) => v.id === id);
  const self = verOf(0);
  // anything that can be brought up to date from here, the panel first
  const canUpdate = (vers?.servers ?? []).filter((v) => v.behind && (v.can !== "" || (v.reason === "panel" && self?.can === "panel")));
  const updateAll = () => {
    setUpdatingAll(true);
    api<{ restarting?: boolean; version?: string; results?: { name: string; version?: string; error?: string }[] }>("versions/update", { method: "POST" })
      .then((r) => {
        if (r.restarting) { toast(t("verUpdatingPanel")); return; }
        const res = r.results ?? [];
        const bad = res.filter((x) => x.error);
        bad.forEach((x) => toast(`${x.name}: ${updateError(x.error ?? "", lang)}`, "error"));
        if (res.length > bad.length) toast(t("verUpdated"));
        loadNodes();
      })
      .catch((e) => toast(updateError(e.message, lang), "error")).finally(() => setUpdatingAll(false));
  };
  const updateSelf = () => {
    setSelfBusy(true);
    api("update", { method: "POST", body: {} }).then(() => toast(t("restartPanel"))).catch((e) => toast(updateError(e.message, lang), "error")).finally(() => setSelfBusy(false));
  };
  const mainName = d.serverName || s.hostname || "Dunvex";
  const saveName = () => {
    setNaming(true);
    api<{ name: string }>("server/name", { method: "PUT", body: { name: name.trim() } })
      .then((r) => { setD((o) => o && { ...o, serverName: r.name }); setRenaming(false); toast(t("saved")); loadVersions(); })
      .catch((e) => toast(e.message, "error")).finally(() => setNaming(false));
  };

  const local = (
    <Panel className="rack-mod">
      <div className="flex flex-wrap items-center gap-4 mb-5">
        <span className="grid place-items-center size-14 rounded-2xl bg-primary/12 border border-primary/30"><Logo part="emblem" width={42} /></span>
        <div className="min-w-0">
          <div className="flex items-center gap-2 min-w-0"><Flag cc={d.serverCC} className="me-0 text-[18px]" /><div className="text-[18px] font-bold truncate" dir="auto" title={d.serverName && s.hostname ? s.hostname : undefined}>{mainName}</div></div>
          <div className="text-[12.5px] text-ink3"><span className="mono sensitive" dir="ltr">{s.publicIp}</span>{geo ? ` · ${geo.city ? geo.city + ", " : ""}${geo.country}` : ""}{self ? <> · <span dir="ltr">Dunvex {self.version}</span> <VersionBadge v={self} latest={vers?.latest} /></> : null}</div>
        </div>
        <div className="ms-auto flex flex-wrap items-center gap-1.5">
          <Badge color={problems ? "var(--bad)" : "var(--ok)"}><Dot color={problems ? "var(--bad)" : "var(--ok)"} size={6} pulse={!problems} />{problems ? t("issues") : t("healthy")}</Badge>
          <ClockBadge c={d.clock} />
          <Badge color="var(--primary2)">{t("thisServer")}</Badge>
          {owner && <IconButton label={t("rename")} onClick={() => { setName(d.serverName ?? ""); setRenaming(true); }}><Pencil className="size-4" /></IconButton>}
        </div>
      </div>
      {self?.behind && (
        <div className="mb-4 flex flex-wrap items-center gap-3 rounded-xl border border-warn/40 bg-warn/[.08] px-3 py-2 text-[12.5px]">
          <CircleArrowUp className="size-4 text-warn shrink-0" />
          <span className="flex-1 min-w-0">{self.can === "panel" ? <>{t("verPanelReady")} <bdi dir="ltr" className="font-medium">{vers?.latest}</bdi></> : t("nodeUpdateDev")}</span>
          {owner && self.can === "panel" && <Button size="sm" variant="primary" loading={selfBusy} onClick={updateSelf}>{t("nodeUpdate")}</Button>}
        </div>
      )}
      <ClockWarning c={d.clock} />
      {iran.view && <BlockedFromIran results={iran.view.results} server="" />}
      {iran.view && <WearBox w={iran.view.wear.find((w) => w.serverId === 0)} gb={iran.view.wearGB} days={iran.view.wearDays} owner={owner} onReset={iran.resetWear} />}
      <Rings cpu={s.cpu} mem={pct(s.memUsed, s.memTotal)} disk={pct(s.diskUsed, s.diskTotal)} />
      <div className="grid grid-cols-2 sm:grid-cols-4 gap-4 mb-5">
        <KV label={t("uptime")}>{duration(s.uptime, lang)}</KV>
        <KV label={t("lastHeartbeat")}>{t("justNow")}</KV>
        <KV label={t("bandwidth")}><span className="num flex flex-wrap gap-x-2 whitespace-normal"><span>↓ {speed(live.down, lang)}</span><span>↑ {speed(live.up, lang)}</span></span></KV>
        <KV label={t("netNow")}><span className="num flex flex-wrap gap-x-2 whitespace-normal"><span>↓ {speed(s.netDown, lang)}</span><span>↑ {speed(s.netUp, lang)}</span></span></KV>
        <KV label={t("today")}>{bytes(d.today.down + d.today.up, lang)}</KV>
        <KV label={t("thisMonth")}>{bytes(d.month.down + d.month.up, lang)}</KV>
        <KV label={t("users")}><span className="inline-flex items-center gap-1"><UsersIcon className="size-3.5 text-ink3" /><span className="num">{n(d.users)}{sep}{n(d.online)} {t("online", d.online)}</span></span></KV>
        <KV label={t("protocols")}><span className="inline-flex items-center gap-1"><Network className="size-3.5 text-ink3" /><span className="num">{n(d.inboundsOn)} / {n(d.inbounds)}</span></span></KV>
        <KV className="col-span-2" label={t("clock")}><ClockLine c={d.clock} /></KV>
      </div>
      <div className="grid sm:grid-cols-2 gap-4">
        <div><div className="text-[11.5px] text-ink3 mb-1">{t("cpu")} · {t("last6min")}</div><Spark values={hist.map((h) => h.cpu)} color="var(--warn)" height={44} /></div>
        <div><div className="text-[11.5px] text-ink3 mb-1">{t("ram")} · {t("last6min")}</div><Spark values={hist.map((h) => h.mem)} color="var(--primary2)" height={44} /></div>
      </div>
      <div className="mt-5 flex flex-wrap gap-2">
        {d.cores.map((c) => (
          <Badge key={c.name} color={c.running ? "var(--ok)" : "var(--text3)"}><Dot color={c.running ? "var(--ok)" : "var(--text3)"} size={6} /><span dir="ltr">{c.name} {c.version}</span></Badge>
        ))}
      </div>
      <OldCores cores={d.cores} />
    </Panel>
  );

  const state = (x: NodeView) => !x.enabled ? { c: "var(--text3)", k: "nodeOff" as const }
    : !x.paired ? { c: "var(--warn)", k: "nodePairing" as const }
    : x.online ? { c: "var(--ok)", k: "nodeOnline" as const } : { c: "var(--bad)", k: "nodeOffline" as const };

  return (
    <div>
      <PageHead title={t("nodes")} sub={t("nodesSub")} action={
        <div className="flex flex-wrap items-center gap-2">
          {owner && <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setAdding(true)}>{t("addServer")}</Button>}
          <Segmented value={mode} onChange={setMode} options={[{ value: "grid", label: <LayoutGrid className="size-4" /> }, { value: "list", label: <List className="size-4" /> }]} />
        </div>} />
      {vers && (
        <VersionStrip vers={vers} onCheck={() => loadVersions(true)}>
          {owner && canUpdate.length > 0 && <>
            <Button size="sm" variant="primary" loading={updatingAll} onClick={updateAll}>{t("nodeUpdateAll")}</Button>
            {vers.night && !vers.pending && <span className="text-[12.5px] text-ink3">{t("verAtNight")}</span>}
          </>}
        </VersionStrip>
      )}
      {mode === "grid" ? (
        <div className="grid gap-[var(--gap)] xl:grid-cols-2">
          {local}
          {(nodes ?? []).map((x) => <NodeCard key={x.id} node={x} ver={verOf(x.id)} latest={vers?.latest} servers={servers} owner={owner} onChange={loadNodes} iran={iran.view} onResetWear={iran.resetWear} />)}
        </div>
      ) : (
        <div className="glass rounded-[18px] overflow-x-auto">
          <table className="w-full text-[13px]">
            <thead className="text-ink3 text-[12px]"><tr className="border-b border-hair">{[t("name"), t("status"), t("version"), "IP", t("cpu"), t("ram"), t("disk"), t("uptime"), t("protocols")].map((h) => <th key={h} className="text-start font-medium px-4 h-11">{h}</th>)}</tr></thead>
            <tbody>
              <tr className="border-b border-hair">
                <td className="px-4 h-14"><span className="inline-flex items-center gap-2"><Server className="size-4 text-primary2" /><span className="inline-flex items-center"><Flag cc={d.serverCC} /><span dir="auto">{mainName}</span></span><Badge color="var(--primary2)">{t("thisServer")}</Badge></span></td>
                <td className="px-4"><span className="inline-flex flex-wrap items-center gap-1.5"><Badge color={problems ? "var(--bad)" : "var(--ok)"}>{problems ? t("issues") : t("healthy")}</Badge><ClockBadge c={d.clock} /></span></td>
                <td className="px-4 whitespace-nowrap"><span dir="ltr" className="mono text-[12px]">{self?.version ?? "—"}</span> {self && <VersionBadge v={self} latest={vers?.latest} />}</td>
                <td className="px-4 mono sensitive" dir="ltr">{s.publicIp}</td>
                <td className="px-4 num">{pc(s.cpu, 0)}</td>
                <td className="px-4 num">{pc(pct(s.memUsed, s.memTotal), 0)}</td>
                <td className="px-4 num">{pc(pct(s.diskUsed, s.diskTotal), 0)}</td>
                <td className="px-4">{duration(s.uptime, lang)}</td>
                <td className="px-4 num">{n(d.inboundsOn)} / {n(d.inbounds)}</td>
              </tr>
              {(nodes ?? []).map((x) => {
                const st = state(x), ns = x.status;
                return (
                  <tr key={x.id} className="border-b border-hair last:border-0">
                    <td className="px-4 h-14"><span className="inline-flex items-center gap-2">{x.role === "relay" ? <ArrowRightLeft className="size-4 text-violet" /> : <Server className="size-4 text-cyan" />}<span className="inline-flex items-center"><Flag cc={x.cc} /><span dir="auto">{x.name}</span></span></span></td>
                    <td className="px-4"><span className="inline-flex flex-wrap items-center gap-1.5"><Badge color={st.c}>{t(st.k)}</Badge><ClockBadge c={ns?.clock} /></span></td>
                    <td className="px-4 whitespace-nowrap"><span dir="ltr" className="mono text-[12px]">{ns?.version ?? "—"}</span> {verOf(x.id) && <VersionBadge v={verOf(x.id)!} latest={vers?.latest} />}</td>
                    <td className="px-4 mono sensitive" dir="ltr">{x.address}</td>
                    <td className="px-4 num">{ns ? pc(ns.cpu, 0) : "—"}</td>
                    <td className="px-4 num">{ns ? pc(pct(ns.memUsed, ns.memTotal), 0) : "—"}</td>
                    <td className="px-4 num">{ns ? pc(pct(ns.diskUsed, ns.diskTotal), 0) : "—"}</td>
                    <td className="px-4">{ns ? duration(ns.uptime, lang) : "—"}</td>
                    <td className="px-4 num">{x.role === "relay" ? `${t("relay")}${sep}${n(ns?.forwards?.length ?? 0)}` : n(x.inbounds)}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
      {iran.view && (
        <div className="mt-[var(--gap)]">
          <IranPanel view={iran.view} busy={iran.busy} owner={owner} onCheck={iran.check} onSave={iran.save} />
          <p className="mt-2 max-w-3xl text-[12px] text-ink3 leading-relaxed">{t("wearIntro")}</p>
        </div>
      )}
      <div className="mt-4 max-w-3xl flex flex-col gap-1.5 text-[12.5px] text-ink3">
        <p>{t("multiNodeNote")}</p>
        <p className="inline-flex items-start gap-1.5"><ShieldCheck className="size-4 shrink-0 text-primary2" />{t("nodeSecure")}</p>
        <p className="inline-flex items-start gap-1.5"><ArrowRightLeft className="size-4 shrink-0 text-violet" />{t("relayNote")}</p>
      </div>
      {owner && <AddServerDialog open={adding} servers={servers} onClose={() => setAdding(false)} onDone={() => { setAdding(false); loadNodes(); }} />}
      {owner && (
        <Dialog open={renaming} onClose={() => setRenaming(false)} title={t("rename")}
          footer={<><Button variant="quiet" onClick={() => setRenaming(false)}>{t("cancel")}</Button>
            <Button variant="primary" loading={naming} onClick={saveName}>{t("save")}</Button></>}>
          <form onSubmit={(e) => { e.preventDefault(); saveName(); }}>
            <label><Label>{t("serverName")}</Label><Input data-log value={name} maxLength={32} placeholder={s.hostname || "Dunvex"} onChange={(e) => setName(e.target.value)} dir="auto" autoFocus /></label>
            <p className="mt-2.5 text-[12px] leading-5 text-ink3 text-pretty">{t("mainNameHint")}</p>
          </form>
        </Dialog>
      )}
    </div>
  );
}

function Rings({ cpu, mem, disk }: { cpu: number; mem: number; disk: number }) {
  const { t, pc } = useI18n();
  // console readouts: a segment meter per resource, amber past 75 %, red past 90 %
  const tone = (v: number) => (v >= 90 ? "var(--bad)" : v >= 75 ? "var(--warn)" : "var(--ok)");
  return (
    <div className="grid grid-cols-3 gap-3 mb-5">
      {[{ k: t("cpu"), v: cpu, i: <Cpu className="size-3.5" /> }, { k: t("ram"), v: mem, i: <MemoryStick className="size-3.5" /> }, { k: t("disk"), v: disk, i: <HardDrive className="size-3.5" /> }].map((x) => (
        <div key={x.k} className="field-recess p-3">
          <div className="flex items-center gap-1.5 text-[12px] text-ink2">{x.i}{x.k}<b className="ms-auto num font-semibold" style={x.v >= 75 ? { color: tone(x.v) } : undefined}>{pc(x.v, 0)}</b></div>
          <div className="mt-2"><Cells lit={Math.round(x.v / 10)} n={10} c={tone(x.v)} /></div>
        </div>
      ))}
    </div>
  );
}

/** One node: its health, what it runs, and what the owner can do with it. */
/** "Not up to date" (or "up to date") beside a server's version. */
function VersionBadge({ v, latest }: { v: ServerVersion; latest?: string }) {
  const { t } = useI18n();
  if (!v.version) return null;
  if (v.behind)
    return <span title={latest ? `${t("verLatestIs")} ${latest}` : undefined}><Badge color="var(--warn)" icon={<CircleArrowUp className="size-3" />}>{t("verBehind")}</Badge></span>;
  return latest ? <Badge color="var(--ok)">{t("verCurrent")}</Badge> : null;
}

/** The cores a server still has from before its Dunvex: the ones that belong to it did not come yet. */
function OldCores({ cores }: { cores?: CoreStatus[] }) {
  const { t, lang } = useI18n();
  const old = (cores ?? []).filter((c) => c.old).map((c) => fill("{s}", lang, { s: `${c.name} ${c.version ?? ""}`.trim() }));
  return old.length ? <p className="mt-3 text-[12px] text-warn">{t("coresOld").replace("{list}", joinList(lang, old))}</p> : null;
}

/** The newest release, when it was looked up, and how many servers are behind; children: what brings them up to date. */
function VersionStrip({ vers, onCheck, children }: { vers: Versions; onCheck: () => Promise<unknown>; children?: ReactNode }) {
  const { t, n, lang } = useI18n();
  const [busy, setBusy] = useState(false);
  const all = vers.servers.length;
  const newer = !vers.pending && vers.servers.some((v) => v.id === 0 && v.behind && v.can === "panel");
  const why = vers.error ? readable(vers.error, lang) : null;
  return (
    <div className={cx("mb-[var(--gap)] flex flex-wrap items-center gap-x-4 gap-y-2 rounded-2xl border px-4 py-3 text-[13px]",
      vers.behind ? "border-warn/40 bg-warn/[.07]" : "border-hair bg-fg/[.025]")}>
      <CircleArrowUp className={cx("size-5 shrink-0", vers.behind ? "text-warn" : "text-ok")} />
      <span className="min-w-0">
        {vers.pending ? <>{t("verPending")} <bdi dir="ltr">{vers.pending}</bdi></>
          : newer ? <bdi>{t("abNewer").replace("{v}", vers.latest)}</bdi>
          : vers.behind ? t("verSomeBehind").replace("{n}", n(vers.behind)).replace("{all}", n(all))
          : vers.latest ? t("verAllCurrent") : t("verUnknown")}
      </span>
      <span className="text-ink3 text-[12.5px]">
        {vers.latest && !newer ? <>{t("verLatestIs")} <bdi dir="ltr" className="font-medium text-ink2">{vers.latest}</bdi></> : null}
        {vers.checked ? <>{vers.latest && !newer ? " · " : ""}{t("verChecked")} {ago(vers.checked, lang)}</> : null}
        {why ? <span className="text-bad"> · {why.known ? whole(why, lang) : t("verCheckFailed")}</span> : null}
      </span>
      {vers.failed ? <span className="text-[12.5px] text-warn">{t("verFailedHere")}</span> : null}
      <div className="ms-auto flex flex-wrap items-center gap-x-4 gap-y-2">
        {children}
        <Button size="sm" variant="quiet" icon={<RefreshCw className={cx("size-4", busy && "animate-spin")} />} disabled={busy}
          onClick={() => { setBusy(true); onCheck().finally(() => setBusy(false)); }}>{t("verCheck")}</Button>
      </div>
    </div>
  );
}

function NodeCard({ node: x, ver, latest, servers, owner, onChange, iran, onResetWear }: {
  node: NodeView; ver?: ServerVersion; latest?: string; servers: NodeView[]; owner: boolean; onChange: () => void;
  iran: IranView | null; onResetWear: (id: number) => Promise<unknown>;
}) {
  const { t, lang, n } = useI18n();
  const toast = useToast();
  const [busy, setBusy] = useState("");
  const [renaming, setRenaming] = useState(false);
  const [name, setName] = useState(x.name);
  const [relaySet, setRelaySet] = useState(false);
  const [domainSet, setDomainSet] = useState(false);
  const isRelay = x.role === "relay";
  const regions = useRegions(isRelay);
  const up = x.update;
  const ns = x.status;
  const pct = (a: number, b: number) => (b ? (a / b) * 100 : 0);
  const st = !x.enabled ? { c: "var(--text3)", k: "nodeOff" as const }
    : !x.paired ? { c: "var(--warn)", k: "nodePairing" as const }
    : x.online ? { c: "var(--ok)", k: "nodeOnline" as const } : { c: "var(--bad)", k: "nodeOffline" as const };
  const act = (key: string, p: Promise<unknown>, ok?: string, why = (m: string) => m) => {
    setBusy(key);
    p.then(() => { if (ok) toast(ok); onChange(); }).catch((e) => toast(why(e.message), "error")).finally(() => setBusy(""));
  };
  const coreErr = ns ? Object.entries(ns.coreErrors ?? {}) : [];

  return (
    <Panel className={cx("rack-mod", !x.enabled && "opacity-75")}>
      <div className="flex flex-wrap items-center gap-4 mb-5">
        {isRelay
          ? <span className="grid place-items-center size-14 rounded-2xl bg-violet/10 border border-violet/30 text-violet"><ArrowRightLeft className="size-6" /></span>
          : <span className="grid place-items-center size-14 rounded-2xl bg-cyan/10 border border-cyan/30 text-cyan"><Server className="size-6" /></span>}
        <div className="min-w-0">
          <div className="flex items-center gap-2 min-w-0"><Flag cc={x.cc} className="me-0 text-[18px]" /><div className="text-[18px] font-bold truncate" dir="auto">{x.name}</div></div>
          <div className="text-[12.5px] text-ink3"><span className="mono sensitive" dir="ltr">{x.address}</span>{x.domain ? <> · <span className="mono sensitive" dir="ltr">{x.domain}</span></> : null}{ns ? <> · <span dir="ltr">Dunvex {ns.version}</span> {ver && <VersionBadge v={ver} latest={latest} />}</> : null}</div>
        </div>
        <div className="ms-auto flex flex-wrap items-center gap-1.5">
          {isRelay && x.region && regions && (regions.served.length > 1 || (x.cc && x.cc !== x.region)) && (
            <span title={t("rgRelayCountry")}><Badge color="var(--color-violet)"><Flag cc={x.region} className="me-0" />{countryName(x.region, lang, regions)}</Badge></span>
          )}
          {isRelay && <Badge color="var(--color-violet)">{t("relayTo")} <bdi dir="ltr">{x.relayTarget ? x.targetName : t("thisServer")}</bdi>{x.relayMode === "reverse" ? ` · ${t("relayModeReverse")}` : x.relayMode === "bridge" ? ` · ${t("relayModeBridge")}` : ""}</Badge>}
          <Badge color={st.c}><Dot color={st.c} size={6} pulse={x.online} />{t(st.k)}</Badge>
          <ClockBadge c={ns?.clock} />
          {x.link && <span title={t("nodeLinkedHint")}><Badge color="var(--color-cyan)" icon={<Link2 className="size-3.5" />}>{t("nodeLinked")}</Badge></span>}
          {owner && (
            <>
              {isRelay && <IconButton label={t("relaySettings")} onClick={() => setRelaySet(true)}><Settings2 className="size-4" /></IconButton>}
              <IconButton label={t("snTitle")} onClick={() => setDomainSet(true)}><Globe className="size-4" /></IconButton>
              <IconButton label={t("syncNow")} onClick={() => act("sync", api(`nodes/${x.id}/sync`, { method: "POST" }))} disabled={!!busy}><RefreshCw className={cx("size-4", busy === "sync" && "animate-spin")} /></IconButton>
              <IconButton label={t("rename")} onClick={() => { setName(x.name); setRenaming(true); }}><Pencil className="size-4" /></IconButton>
              <IconButton label={x.enabled ? t("turnOff") : t("turnOn")} onClick={() => act("power", api(`nodes/${x.id}`, { method: "PUT", body: { enabled: !x.enabled } }))}><Power className="size-4" /></IconButton>
            </>
          )}
        </div>
      </div>

      {x.error && (
        <div className="mb-4 rounded-xl bg-bad/[.08] border border-bad/30 px-3 py-2"><ErrText raw={x.error} about="server" /></div>
      )}
      {(x.names?.length ?? 0) > 0 && (
        <div className="mb-4 flex flex-wrap items-center gap-2">
          {x.names!.map((nm) => (
            <span key={nm.name} className={cx("inline-flex items-center gap-2 rounded-lg border px-2.5 h-8 text-[12px]", nm.configs ? "border-hair bg-fg/[.03]" : "border-dashed border-hair text-ink3")}
              title={nm.configs ? undefined : t("snNoConfigs")}>
              <bdi dir="ltr" className="mono">{nm.label ? `${nm.label} · ` : ""}{nm.name}</bdi>
              {nm.role === "cdn" && <Badge color="var(--cyan)">CDN</Badge>}
              <NameState check={x.nameChecks?.[nm.name]} />
            </span>
          ))}
          {x.namesOnly && <Badge color="var(--primary2)">{t("snOnlyShort")}</Badge>}
        </div>
      )}
      {up && x.online && (
        <div className="mb-4 flex flex-wrap items-center gap-3 rounded-xl border border-primary2/30 bg-primary2/[.07] px-3 py-2 text-[12.5px]">
          <CircleArrowUp className="size-4 text-primary2 shrink-0" />
          <span className="flex-1 min-w-0">
            {up.newer ? <>{t("nodeUpdateNewer")} (<bdi dir="ltr">{up.panel}</bdi>)</>
              : up.via ? <>{t("nodeUpdateReady")} <bdi dir="ltr" className="font-medium">{up.panel}</bdi>{up.via === "github" ? <span className="text-ink3"> · {t("nodeUpdateGithub")}</span> : null}</>
              : t(up.reason === "dev" ? "nodeUpdateDev" : "nodeUpdateOld")}
          </span>
          {owner && up.via && !up.newer && (
            <Button size="sm" variant="primary" loading={busy === "update"}
              onClick={() => act("update", api(`nodes/${x.id}/update`, { method: "POST" }), t("nodeUpdated"), (m) => updateError(m, lang))}>{t("nodeUpdate")}</Button>
          )}
        </div>
      )}
      {!up && ver?.behind && x.online && (
        <div className="mb-4 flex flex-wrap items-center gap-3 rounded-xl border border-warn/40 bg-warn/[.07] px-3 py-2 text-[12.5px]">
          <CircleArrowUp className="size-4 text-warn shrink-0" />
          <span className="flex-1 min-w-0">{t("verNodeAfterPanel")} <bdi dir="ltr" className="font-medium">{latest}</bdi></span>
        </div>
      )}
      {ns?.certError && x.domain && (
        <div className="mb-4 flex gap-2 rounded-xl border border-warn/40 bg-warn/[.08] px-3 py-2 text-[12.5px]">
          <TriangleAlert className="size-4 text-warn shrink-0 mt-0.5" />
          <span className="min-w-0">{t("nodeCertError")} <bdi dir="ltr" className="break-words text-ink2">{ns.certError}</bdi></span>
        </div>
      )}
      <ClockWarning c={ns?.clock} />
      {iran && !isRelay && <BlockedFromIran results={iran.results} server={x.name} />}
      {iran && !isRelay && <WearBox w={iran.wear.find((w) => w.serverId === x.id)} gb={iran.wearGB} days={iran.wearDays} owner={owner} onReset={onResetWear} />}
      {iran && isRelay && <RelayIranLine iran={iran} id={x.id} cc={x.region} />}
      {ns ? (
        <>
          <Rings cpu={ns.cpu} mem={pct(ns.memUsed, ns.memTotal)} disk={pct(ns.diskUsed, ns.diskTotal)} />
          <div className="grid grid-cols-2 sm:grid-cols-4 gap-4 mb-5">
            <KV label={t("uptime")}>{duration(ns.uptime, lang)}</KV>
            <KV label={t("lastContact")}>{x.lastSeen ? ago(x.lastSeen, lang) : "—"}</KV>
            <KV label={t("bandwidth")}><span className="num flex flex-wrap gap-x-2 whitespace-normal"><span>↓ {speed(x.rateDown, lang)}</span><span>↑ {speed(x.rateUp, lang)}</span></span></KV>
            <KV label={t("netNow")}><span className="num flex flex-wrap gap-x-2 whitespace-normal"><span>↓ {speed(ns.netDown, lang)}</span><span>↑ {speed(ns.netUp, lang)}</span></span></KV>
            {isRelay ? (
              <>
                <KV label={t("relayPorts")}><span className="num">{n(ns.forwards?.length ?? 0)}</span></KV>
                <KV label={t("relayConns")}><span className="num">{n((ns.forwards ?? []).reduce((a, f) => a + f.conns, 0))}</span></KV>
              </>
            ) : (
              <>
                <KV label={t("users")}><span className="num">{n(ns.users)}</span></KV>
                <KV label={t("protocols")}><span className="num">{n(x.inbounds)}</span></KV>
              </>
            )}
            {ns.clock && <KV className="col-span-2" label={t("clock")}><ClockLine c={ns.clock} /></KV>}
            <KV label={t("ram")}><span className="num flex flex-wrap gap-x-1 whitespace-normal"><span>{bytes(ns.memUsed, lang)}</span><span>/ {bytes(ns.memTotal, lang)}</span></span></KV>
            {isRelay
              ? <KV label={t("relayShift")}><span className="num" dir="ltr">{x.relayShift > 0 ? "+" : ""}{n(x.relayShift)}</span></KV>
              : <KV label={t("nodeCert")}>{ns.realCert
                  ? <span className="text-online">Let's Encrypt{ns.certExpiry ? <span className="text-ink3"> · {t("nodeCertUntil")} {date(ns.certExpiry, lang)}</span> : null}</span>
                  : ns.certBusy ? <span className="text-ink2">{t("nodeCertIssuing")}</span>
                  : <span className="text-ink2">{t("nodeCertSelf")} <span className="mono sensitive text-[11px] text-ink3" dir="ltr">{ns.certSha256 ? ns.certSha256.slice(0, 8) + "…" : ""}</span></span>}</KV>}
          </div>
          {isRelay && x.relayMode === "reverse" && <TunnelState x={x} />}
          {isRelay && x.relayMode === "bridge" && <BridgeSection x={x} />}
          {isRelay && x.relayMode === "bridge" && <NetWatchSection x={x} owner={owner} onChange={onChange} />}
          {isRelay && !!x.relayConflicts?.length && <RelayClashes list={x.relayConflicts} />}
          {isRelay ? <RelayPorts list={ns.forwards ?? []} /> : (
            <div className="flex flex-wrap gap-2">
              {(ns.cores ?? []).map((c) => (
                <Badge key={c.name} color={c.running ? "var(--ok)" : "var(--text3)"}><Dot color={c.running ? "var(--ok)" : "var(--text3)"} size={6} /><span dir="ltr">{c.name} {c.version || "—"}</span></Badge>
              ))}
            </div>
          )}
          <OldCores cores={ns.cores} />
          {coreErr.length > 0 && (
            <ul className="mt-3 flex flex-col gap-1 text-[12px] text-bad">
              {coreErr.map(([k, v]) => <li key={k}><ErrText raw={v.includes(k) ? v : `${k}: ${v}`} compact /></li>)}
            </ul>
          )}
        </>
      ) : (
        <p className="text-ink3 text-[13px] py-6 text-center">{t("nodeNoStatus")}</p>
      )}
      {owner && (
        <div className="mt-5 pt-4 border-t border-hair flex justify-end">
          <ConfirmButton icon={<Trash2 className="size-3.5" />} title={t("removeServer")} body={t("removeServerBody")} onConfirm={() => act("del", api(`nodes/${x.id}`, { method: "DELETE" }))}>{t("removeServer")}</ConfirmButton>
        </div>
      )}

      <Dialog open={renaming} onClose={() => setRenaming(false)} title={t("rename")}
        footer={<><Button variant="quiet" onClick={() => setRenaming(false)}>{t("cancel")}</Button>
          <Button variant="primary" disabled={!name.trim()} loading={busy === "name"} onClick={() => { act("name", api(`nodes/${x.id}`, { method: "PUT", body: { name: name.trim() } }), t("saved")); setRenaming(false); }}>{t("save")}</Button></>}>
        <label><Label>{t("serverName")}</Label><Input value={name} maxLength={32} onChange={(e) => setName(e.target.value)} dir="auto" /></label>
      </Dialog>
      {isRelay && <RelaySettings open={relaySet} node={x} servers={servers.filter((s) => s.id !== x.id)} onClose={() => setRelaySet(false)}
        onDone={() => { setRelaySet(false); onChange(); }} />}
      {domainSet && <ServerNamesDialog open node={x} onClose={() => setDomainSet(false)} onDone={() => { setDomainSet(false); onChange(); }} />}
    </Panel>
  );
}

/** A relay's last round of the check from its country, in one line. */
function RelayIranLine({ iran, id, cc }: { iran: IranView; id: number; cc?: string }) {
  const { t, lang, n, sep } = useI18n();
  const regions = useRegions();
  const r = iran.relays.find((x) => x.id === id);
  if (!r || iran.every === 0) return null;
  const where = r.country || cc;
  const country = countryName(where, lang, regions);
  return (
    <div className={cx("mb-4 flex flex-wrap items-center gap-x-2 gap-y-1 rounded-xl border px-3 py-2 text-[12.5px]", r.cut || r.needsUpdate ? "border-warn/40 bg-warn/[.07]" : "border-hair bg-fg/[.02]")}>
      <ShieldCheck className="size-4 text-primary2 shrink-0" />
      <span className="font-semibold">{where ? t("rgSeenFrom").replace("{country}", country) : t("rgSeenFromMany")}</span>
      {r.needsUpdate ? <span className="text-warn">{t("iranNeedsUpdate")}</span>
        : r.cut ? <span className="text-warn basis-full">{t("iranCut")}</span>
        : r.at ? <span className="text-ink2">{t("iranRelayLine").replace("{ok}", n(r.ok)).replace("{n}", n(r.tested))}{sep}{t("iranLast").replace("{ago}", ago(r.at, lang))}</span>
        : <span className="text-ink3">{where ? t("rgNotYet").replace("{country}", country) : t("iranNotYet")}</span>}
    </div>
  );
}

/** A bridge relay: whether the target has connected the Bridge, and every
 *  carrier live in the Signal Console style. */
function BridgeSection({ x }: { x: NodeView }) {
  const { t, lang, n } = useI18n();
  const br = x.status?.bridge;
  const links = br?.links ?? x.bridgeClient?.links ?? 0;
  const carriers = br?.carriers ?? x.bridgeClient?.carriers ?? [];
  const since = br?.since ?? x.bridgeClient?.since;
  const err = x.tunnelError || x.bridgeClient?.error;
  const ech = x.bridgeClient?.ech;
  return (
    <div className="mb-4 flex flex-col gap-3">
      <div className={cx("flex flex-wrap items-center gap-x-3 gap-y-1 rounded-2xl border px-4 py-3 text-[13px]",
        links > 0 ? "border-online/30 bg-online/[.06]" : "border-warn/40 bg-warn/[.08]")}>
        <Network className={cx("size-4 shrink-0", links > 0 ? "text-online" : "text-warn")} />
        <span className="font-semibold">{t("bridge")}</span>
        {links > 0
          ? <span className="num">{n(links)} {t("bridgeUp", links)}{since ? <span className="text-ink3"> · {ago(since, lang)}</span> : null}</span>
          : <span className="text-warn">{t("bridgeDown")}</span>}
        {err && links === 0 && <bdi dir="ltr" className="basis-full text-[12px] text-bad break-words">{err}</bdi>}
      </div>
      {ech && <EchState ech={ech} />}
      <BridgeConsole carriers={carriers} />
    </div>
  );
}

/** What the CDN made of the Bridge's ECH at the target's last handshake: the
 *  only server name a filter sees, and whether the CDN took the config. */
function EchState({ ech }: { ech: ECHStatus }) {
  const { t, lang } = useI18n();
  const ok = ech.state === "accepted" || ech.state === "rotated";
  const bad = ech.state === "rejected" || ech.state === "failed";
  const label = { new: t("echNew"), waiting: t("echWaiting"), accepted: t("echAccepted"), rotated: t("echRotated"), rejected: t("echRejected"), failed: t("echFailed") }[ech.state] ?? ech.state;
  const hint = ech.state === "waiting" ? t("echWaitingHint") : ech.state === "rotated" ? t("echRotatedHint") : ech.state === "rejected" ? t("echRejectedHint") : "";
  return (
    <div role="status" className={cx("flex flex-wrap items-center gap-x-3 gap-y-1 rounded-2xl border px-4 py-3 text-[13px]",
      bad ? "border-bad/35 bg-bad/[.06]" : ech.state === "rotated" || ech.state === "waiting" ? "border-warn/40 bg-warn/[.08]" : "border-hair bg-fg/[.02]")}>
      <ShieldCheck className={cx("size-4 shrink-0", ok ? "text-online" : bad ? "text-bad" : "text-warn")} aria-hidden />
      <span className="font-semibold" dir="ltr">ECH</span>
      <span className={ok ? "text-online" : bad ? "text-bad" : "text-ink2"}>{label}</span>
      {ech.publicName && <span className="text-ink3">{t("echSeenAs")} <bdi dir="ltr" className="mono text-ink2">{ech.publicName}</bdi></span>}
      {ech.at ? <span className="text-ink3">· {ago(ech.at, lang)}</span> : null}
      {hint && <p className="basis-full text-[12.5px] text-ink2 leading-6">{hint}</p>}
      {bad && ech.error && <bdi dir="ltr" className="basis-full text-[12px] text-bad break-words">{ech.error}</bdi>}
    </div>
  );
}

/** A reverse relay's tunnel: whether the target server keeps its links to it. */
function TunnelState({ x }: { x: NodeView }) {
  const { t, lang, n } = useI18n();
  const tun = x.status?.tunnel;
  const links = tun?.links ?? 0;
  const err = tun?.error || (links === 0 ? x.tunnelError : "");
  return (
    <div className={cx("mb-4 flex flex-wrap items-center gap-x-3 gap-y-1 rounded-2xl border px-4 py-3 text-[13px]",
      links > 0 ? "border-online/30 bg-online/[.06]" : "border-warn/40 bg-warn/[.08]")}>
      <ArrowRightLeft className={cx("size-4 shrink-0", links > 0 ? "text-online" : "text-warn")} />
      <span className="font-semibold">{t("relayTunnel")}</span>
      <span className="text-ink3 num" dir="ltr">:{tun?.port ?? x.relayPort}</span>
      {links > 0
        ? <span className="num">{n(links)} {t("relayTunnelLinks", links)} <bdi dir="ltr" className="mono sensitive">{tun?.peer}</bdi>{tun?.since ? <span className="text-ink3"> · {ago(tun.since, lang)}</span> : null}</span>
        : <span className="text-warn">{t("relayTunnelDown")}</span>}
      {err && <bdi dir="ltr" className="basis-full text-[12px] text-bad break-words">{err}</bdi>}
    </div>
  );
}

/** The target's protocols whose port on the relay is one the relay holds itself (agent, tunnel, a Bridge carrier). */
function RelayClashes({ list }: { list: NonNullable<NodeView["relayConflicts"]> }) {
  const { t } = useI18n();
  const what = (w: string) => w === "agent" ? t("relayClashAgent") : w === "tunnel" ? t("relayClashTunnel")
    : `${t("relayClashBridge")} ${t(carrierLabelKey(w.replace(/^bridge-/, "")) as never) || w.replace(/^bridge-/, "")}`;
  return (
    <div role="status" className="mb-4 rounded-2xl border border-warn/40 bg-warn/[.08] px-4 py-3 text-[13px]">
      <div className="flex items-center gap-2 font-semibold"><TriangleAlert className="size-4 shrink-0 text-warn" aria-hidden />{t("relayClashTitle")}</div>
      <ul className="mt-2 flex flex-col gap-1">
        {list.map((c) => (
          <li key={`${c.port}-${c.name}`} className="flex flex-wrap items-baseline gap-x-2">
            <span className="mono text-[12px]" dir="ltr">:{c.port}</span>
            <span>{c.name}</span>
            <span className="text-ink3">· {what(c.with)}</span>
          </li>
        ))}
      </ul>
      <p className="mt-2 text-[12.5px] text-ink2 leading-6">{t("relayClashHint")}</p>
    </div>
  );
}

/** A relay's forwarded ports: where each goes, whether it listens, what it carries. */
function RelayPorts({ list }: { list: RelayStat[] }) {
  const { t, lang, n } = useI18n();
  if (list.length === 0) return <p className="text-ink3 text-[13px] py-3">{t("relayNone")}</p>;
  return (
    <div className="rounded-2xl border border-hair overflow-x-auto">
      <table className="w-full text-[12.5px]">
        <thead className="text-ink3 text-[11.5px]">
          <tr className="border-b border-hair">
            {[t("port"), t("relayTarget"), t("status"), t("relayConns"), t("traffic"), t("relayRtt")].map((h) => <th key={h} className="text-start font-medium px-3 h-9 whitespace-nowrap">{h}</th>)}
          </tr>
        </thead>
        <tbody>
          {list.map((f) => (
            <tr key={f.listen + f.network} className="border-b border-hair last:border-0 align-top">
              <td className="px-3 py-2"><span className="num font-semibold" dir="ltr">{f.listen}</span> <span className="text-ink3 text-[11px] uppercase" dir="ltr">{f.network}</span>
                <div className="text-[11.5px] text-ink3 max-w-48 truncate" title={f.name}>{f.name}</div></td>
              <td className="px-3 py-2 mono text-[11.5px] sensitive" dir="ltr">{f.target}</td>
              <td className="px-3 py-2">{f.listening
                ? <Badge color="var(--ok)"><Dot color="var(--ok)" size={6} />{t("relayListening")}</Badge>
                : <span className="text-bad text-[11.5px]"><bdi dir="ltr" className="break-words">{f.error || "—"}</bdi></span>}</td>
              <td className="px-3 py-2 num">{n(f.conns)}</td>
              <td className="px-3 py-2 num whitespace-nowrap">↓ {bytes(f.down, lang)} · ↑ {bytes(f.up, lang)}</td>
              <td className="px-3 py-2 num whitespace-nowrap">{f.rttMs > 0 ? `${n(f.rttMs)} ms` : f.rttMs < 0 ? <span className="text-bad">{t("relayUnreachable")}</span> : "—"}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

/** Where a relay points, its port shift, and whether users get only its configs. */
function RelaySettings({ open, node: x, servers, onClose, onDone }: { open: boolean; node: NodeView; servers: NodeView[]; onClose: () => void; onDone: () => void }) {
  const { t } = useI18n();
  const toast = useToast();
  const [f, setF] = useState<RelayForm>(relayForm(x));
  const [busy, setBusy] = useState(false);
  // filled when it opens: the list refreshes every few seconds, and refilling on each refresh would undo what is being typed
  useEffect(() => { if (open) setF(relayForm(x)); }, [open, x.id]); // eslint-disable-line react-hooks/exhaustive-deps
  const gap = relayGap(f);
  const save = () => {
    if (gap) return;
    setBusy(true);
    api(`nodes/${x.id}`, { method: "PUT", body: relayBody(f) })
      .then(() => { toast(t("saved")); onDone(); })
      .catch((e) => toast(e.message, "error"))
      .finally(() => setBusy(false));
  };
  return (
    <Dialog open={open} onClose={onClose} title={<>{t("relaySettings")} · <bdi dir="ltr">{x.name}</bdi></>}
      footer={<><FillFirst gap={gap} className="me-auto self-center" /><Button variant="quiet" onClick={onClose}>{t("cancel")}</Button><Button variant="primary" loading={busy} disabled={!!gap} onClick={save}>{t("save")}</Button></>}>
      <RelayFields servers={servers} f={f} set={setF} region={x.region} />
    </Dialog>
  );
}

/** What a relay form edits. */
interface RelayForm { target: string; shift: string; only: boolean; mode: "forward" | "reverse" | "bridge"; port: string; bridge: BridgeSettings; country: string }

const defaultBridge = (): BridgeSettings => ({
  carriers: [
    { kind: "faketcp", on: true, priority: 30, port: 8443 },
    { kind: "udp", on: true, priority: 25, port: 3478 },
    { kind: "tls-cdn", on: false, priority: 20, port: 2083 },
    { kind: "icmp", on: true, priority: 15, capMBps: 22 },
    { kind: "dns", on: false, priority: 5, capMBps: 1, port: 5300 },
    { kind: "poll", on: false, priority: 18, port: 2096 },
    { kind: "rdns", on: false, priority: 4, capMBps: 1, port: 53, when: 2 },
  ],
});

const relayForm = (x?: NodeView): RelayForm => ({
  target: String(x?.relayTarget ?? 0), shift: String(x?.relayShift ?? 0), only: x?.relayOnly ?? false,
  mode: x?.relayMode === "reverse" ? "reverse" : x?.relayMode === "bridge" ? "bridge" : "forward",
  port: x?.relayPort ? String(x.relayPort) : "8443",
  bridge: x?.bridge && x.bridge.carriers?.length ? x.bridge : defaultBridge(),
  country: x?.country ?? "", // "": from its address
});

/** The first of its fields without a number. An empty shift taken for 0 would move every port of a relay that has one, and a cap of 0 is none. The budget and the emergency port may stay empty. */
const relayGap = (f: RelayForm): Key | undefined => {
  const { carriers = [], shutdown: sd = {} }: Partial<BridgeSettings> = f.mode === "bridge" ? f.bridge : {};
  return firstGap({
    relayTunnelPort: f.mode === "reverse" ? given(f.port) : 0,
    bridgePort: carriers.some((c) => c.port === null) ? null : 0,
    bridgeCap: carriers.some((c) => c.capMBps === null) ? null : 0,
    sdBudget: sd.budgetGb === null || sd.budgetDays === null ? null : 0,
    sdEmPort: sd.emergencyDomain && sd.emergencyPort === null ? null : 0,
    relayShift: given(f.shift),
  });
};

const relayBody = (f: RelayForm) => ({
  relayTarget: Number(f.target), relayShift: given(f.shift) ?? 0, relayOnly: f.only, relayMode: f.mode, country: f.country,
  ...(f.mode === "reverse" ? { relayPort: given(f.port) ?? 0 } : {}),
  ...(f.mode === "bridge" ? { bridge: f.bridge } : {}),
});

/** A relay's target, mode, country and the rest; region is the country it stands in now (an existing relay). */
function RelayFields({ servers, f, set, region }: { servers: NodeView[]; f: RelayForm; set: (f: RelayForm) => void; region?: string }) {
  const { t } = useI18n();
  const regions = useRegions();
  const up = <K extends keyof RelayForm>(k: K, v: RelayForm[K]) => set({ ...f, [k]: v });
  return (
    <div className="flex flex-col gap-4">
      <label><Label>{t("relayTarget")}</Label>
        <Select value={f.target} onChange={(v) => up("target", v)} options={[{ value: "0", label: t("thisServer") }, ...servers.map((s) => ({ value: String(s.id), label: s.name }))]} /></label>
      {regions && <RelayCountryField value={f.country} onChange={(v) => up("country", v)} region={region} regions={regions} />}
      <div>
        <Label>{t("relayMode")}</Label>
        <Segmented value={f.mode} onChange={(v) => up("mode", v)} options={[{ value: "forward", label: t("relayModeForward") }, { value: "reverse", label: t("relayModeReverse") }, { value: "bridge", label: t("relayModeBridge") }]} />
        <p className="text-[12.5px] text-ink3 mt-2">{f.mode === "reverse" ? t("rgRelayModeReverseHint") : f.mode === "bridge" ? t("relayModeBridgeHint") : t("relayModeForwardHint")}</p>
      </div>
      {f.mode === "reverse" && (
        <label><Label hint={t("relayTunnelPortHint")}>{t("relayTunnelPort")}</Label>
          <Input type="number" min={1} max={65535} inputMode="numeric" dir="ltr" className="num max-w-40" value={f.port} onChange={(e) => up("port", e.target.value)} /></label>
      )}
      {f.mode === "bridge" && <BridgeFields bridge={f.bridge} set={(b) => up("bridge", b)} servers={servers} country={formCountry(f, region, regions)} />}
      <label><Label hint={given(f.shift) === null ? <Needed /> : t("relayShiftHint")}>{t("relayShift")}</Label>
        <Input type="number" min={-60000} max={60000} dir="ltr" className="num max-w-40" value={f.shift} onChange={(e) => up("shift", e.target.value)} /></label>
      <Toggle checked={f.only} onChange={(v) => up("only", v)} label={t("relayOnlyLabel")} hint={t("relayOnlyHint")} />
    </div>
  );
}

/** The i18n key for a carrier kind's label, e.g. tls-cdn -> carrierTlscdn. */
function carrierLabelKey(kind: string): string {
  const c = kind.replace(/-/g, "");
  return "carrier" + c.charAt(0).toUpperCase() + c.slice(1);
}

/** The carrier labels and which fields each carrier takes. */
const carrierMeta: Record<string, { label: () => string; port?: boolean; cap?: boolean; icmp?: boolean; abroad?: boolean }> = {
  faketcp: { label: () => "Fake-TCP", port: true, cap: true },
  udp: { label: () => "UDP", port: true, cap: true },
  "tls-cdn": { label: () => "CDN", port: true, cap: true },
  icmp: { label: () => "ICMP", cap: true, icmp: true },
  dns: { label: () => "DNS", port: true, cap: true },
  poll: { label: () => "HTTPS", port: true, cap: true, abroad: true }, // its port is opened on the server abroad
  rdns: { label: () => "Reverse DNS", cap: true }, // always port 53
};

/** Which Bridge carriers are on, their priorities and caps, and the CDN/DNS names. */
function BridgeFields({ bridge, set, servers, country }: { bridge: BridgeSettings; set: (b: BridgeSettings) => void; servers: NodeView[]; country: string }) {
  const { t } = useI18n();
  const upCarrier = (i: number, patch: Partial<BridgeCarrierPref>) => {
    const carriers = bridge.carriers.map((c, j) => (j === i ? { ...c, ...patch } : c));
    set({ ...bridge, carriers });
  };
  const label = (kind: string) => t(carrierLabelKey(kind) as never) || kind;
  return (
    <div className="flex flex-col gap-3">
      <Label hint={t("rgBridgeNote")}>{t("bridgeCarriers")}</Label>
      <div className="flex flex-col gap-2">
        {bridge.carriers.map((c, i) => {
          const m = carrierMeta[c.kind] ?? {};
          return (
            <div key={c.kind} className={cx("rounded-xl border border-hair p-3 flex flex-wrap items-center gap-x-4 gap-y-2", c.on ? "" : "opacity-60")}>
              <div className="min-w-32"><Toggle checked={c.on} onChange={(v) => upCarrier(i, { on: v })} label={label(c.kind)} /></div>
              {m.port && (
                <label className="flex items-center gap-1.5 text-[12.5px] text-ink2">{t("bridgePort")}{m.abroad && <span className="text-ink3">({t("sdAbroad")})</span>}
                  <Input type="number" min={1} max={65535} dir="ltr" className="num w-24 h-8" inputMode="numeric" value={c.port === null ? "" : String(c.port ?? 0)} onChange={(e) => upCarrier(i, { port: given(e.target.value) })} /></label>
              )}
              {m.cap && (
                <label className="flex items-center gap-1.5 text-[12.5px] text-ink2">{t("bridgeCap")}
                  <Input type="number" min={0} max={1000} dir="ltr" className="num w-20 h-8" inputMode="numeric" value={c.capMBps === null ? "" : String(c.capMBps ?? 0)} onChange={(e) => upCarrier(i, { capMBps: given(e.target.value) })} /><span className="text-ink3">MB/s</span></label>
              )}
              {m.icmp && <Toggle checked={!!c.serverRequests} onChange={(v) => upCarrier(i, { serverRequests: v })} label={t("bridgeIcmpServerReq")} hint={t("rgBridgeIcmpServerReqHint")} />}
              <CarrierWhen value={c.when ?? 0} onChange={(v) => upCarrier(i, { when: v })} />
            </div>
          );
        })}
      </div>
      <label><Label hint={t("bridgeTlsDomainHint")}>{t("bridgeTlsDomain")}</Label>
        <Input dir="ltr" className="mono" value={bridge.tlsDomain ?? ""} placeholder="cdn.example.com" onChange={(e) => set({ ...bridge, tlsDomain: e.target.value })} /></label>
      <BridgeEchFields bridge={bridge} set={set} />
      <label><Label hint={t("bridgeDnsZoneHint")}>{t("bridgeDnsZone")}</Label>
        <Input dir="ltr" className="mono" value={bridge.dnsZone ?? ""} placeholder="t.example.com" onChange={(e) => set({ ...bridge, dnsZone: e.target.value })} /></label>
      <ShutdownFields bridge={bridge} set={set} servers={servers} country={country} />
    </div>
  );
}

/** ECH on the CDN carrier: off, the CDN's own config from its DNS, or one the
 *  owner pastes. It hides the CDN domain in the TLS handshake, nothing else. */
function BridgeEchFields({ bridge, set }: { bridge: BridgeSettings; set: (b: BridgeSettings) => void }) {
  const { t } = useI18n();
  const ech = bridge.ech ?? "";
  const cdnOn = bridge.carriers.some((c) => c.kind === "tls-cdn" && c.on);
  return (
    <div className="flex flex-col gap-2">
      <div>
        <Label hint={t("bridgeEchHint")}>{t("bridgeEch")}</Label>
        <Segmented value={ech} onChange={(v) => set({ ...bridge, ech: v })}
          options={[{ value: "", label: t("bridgeEchOff") }, { value: "dns", label: t("bridgeEchDns") }, { value: "set", label: t("bridgeEchSet") }]} />
        <p className="text-[12.5px] text-ink3 mt-2 leading-6">{ech === "dns" ? t("bridgeEchDnsHint") : ech === "set" ? t("bridgeEchSetHint") : t("bridgeEchOffHint")}</p>
      </div>
      {ech === "set" && (
        <label><Label>{t("bridgeEchConfig")}</Label>
          <Textarea dir="ltr" rows={3} spellCheck={false} className="mono text-[12.5px] break-all" placeholder="AEX+DQBB…" value={bridge.echConfig ?? ""}
            onChange={(e) => set({ ...bridge, echConfig: e.target.value })} /></label>
      )}
      {ech !== "" && cdnOn && !bridge.tlsDomain?.trim() && <p role="alert" className="text-[12.5px] text-warn">{t("bridgeEchNeedsDomain")}</p>}
    </div>
  );
}

/** A bridge relay's carriers, live: an LED, throughput, RTT, loss and the last
 *  failure per carrier, in the Signal Console style. */
function BridgeConsole({ carriers }: { carriers: CarrierStat[] }) {
  const { t, lang, n, pc } = useI18n();
  const label = (kind: string) => t(carrierLabelKey(kind) as never) || kind;
  if (!carriers || carriers.length === 0) return <p className="text-ink3 text-[13px] py-3">{t("bridgeNoCarriers")}</p>;
  return (
    <div className="grid gap-3 sm:grid-cols-2">
      {carriers.map((c) => {
        const tone = c.up ? (c.lossPct >= 30 ? "var(--warn)" : "var(--ok)") : "var(--bad)";
        return (
          <div key={c.name} className="field-recess p-3">
            <div className="flex items-center gap-2">
              <Dot color={tone} size={7} pulse={c.up && c.rateDown + c.rateUp > 1024} />
              <b className="text-[13px]" dir="ltr">{label(c.name)}</b>
              <span className="text-[11.5px] text-ink3">{c.up ? t("bridgeCarrierUp") : t("bridgeCarrierDown")}</span>
              {!!c.capMBps && <span className="ms-auto text-[11px] text-ink3 num">{t("bridgeCap")} {n(c.capMBps)} MB/s</span>}
            </div>
            <div className="mt-2 grid grid-cols-2 gap-x-3 gap-y-2 text-[11.5px]">
              <KV label={t("bridgeThroughput")} className="col-span-2"><span className="num flex flex-wrap gap-x-3 whitespace-normal"><span>↓ {speed(c.rateDown, lang)}</span><span>↑ {speed(c.rateUp, lang)}</span></span></KV>
              <KV label={t("bridgeRtt")}><span className="num">{c.rttMs > 0 ? `${n(c.rttMs)} ms` : c.rttMs < 0 ? <span className="text-bad">—</span> : "—"}</span></KV>
              <KV label={t("bridgeLoss")}><span className="num" style={c.lossPct >= 30 ? { color: "var(--warn)" } : undefined}>{pc(c.lossPct, 0)}</span></KV>
            </div>
            {c.lastErr && <div className="mt-2 text-[11px] leading-5 text-bad">{t("bridgeLastFail")}: <bdi dir="ltr" className="break-words">{c.lastErr}</bdi></div>}
          </div>
        );
      })}
    </div>
  );
}

interface NodeJoin { id: string; command: string; commandIran: string; expires: number }

/**
 * Adding a server: the panel gives one install command with a join code, and
 * the server installs and joins by itself through its link to the panel (no
 * port to open, behind any firewall); the dialog waits for it. A server
 * installed already is still added with its token.
 */
function AddServerDialog({ open, servers, onClose, onDone }: { open: boolean; servers: NodeView[]; onClose: () => void; onDone: () => void }) {
  const { t, lang } = useI18n();
  const toast = useToast();
  const [mode, setMode] = useState<"join" | "token">("join");
  const [name, setName] = useState("");
  const [token, setToken] = useState("");
  const [role, setRole] = useState<"server" | "relay">("server");
  const [rf, setRf] = useState<RelayForm>(relayForm());
  const [domain, setDomain] = useState("");
  const [busy, setBusy] = useState(false);
  const [join, setJoin] = useState<NodeJoin | null>(null);
  const [state, setState] = useState<"waiting" | "joined" | "expired">("waiting");
  const regions = useRegions(open);
  const relayCC = formCountry(rf, undefined, regions);
  // most Iranian datacenters let in only a few ports from abroad: the agent goes on one of them
  const iranRelay = role === "relay" && (rf.country === "IR" || (!rf.country && (!regions || regions.served.includes("IR"))));
  useEffect(() => { if (open) { setMode("join"); setName(""); setToken(""); setRole("server"); setRf(relayForm()); setDomain(""); setJoin(null); setState("waiting"); } }, [open]);
  // while the command waits for its server, ask how it goes
  useEffect(() => {
    if (!open || !join || state !== "waiting") return;
    const id = setInterval(() => {
      api<{ state: "waiting" | "joined" | "expired" }>(`nodes/joins/${join.id}`).then((x) => {
        if (x.state === "joined") { setState("joined"); toast(t("serverAdded")); onDone(); }
        else if (x.state === "expired") setState("expired");
      }).catch(() => {});
    }, 2000);
    return () => clearInterval(id);
  }, [open, join, state]); // eslint-disable-line react-hooks/exhaustive-deps
  const gap = role === "relay" ? relayGap(rf) : undefined;
  const described = () => (role === "relay" ? { role, ...relayBody(rf) } : { domain: domain.trim() });
  const make = () => {
    setBusy(true);
    api<NodeJoin>("nodes/joins", { body: { name: name.trim(), ...described() } })
      .then((j) => { setJoin(j); setState("waiting"); })
      .catch((e) => toast(e.message, "error"))
      .finally(() => setBusy(false));
  };
  const add = () => {
    setBusy(true);
    api<NodeView>("nodes", { body: { name: name.trim(), token: token.trim(), ...described() } })
      .then((x) => { x.paired ? toast(t("serverAdded")) : toast(x.error || t("nodePairing"), "error"); onDone(); })
      .catch((e) => toast(e.message, "error"))
      .finally(() => setBusy(false));
  };
  // closing takes a waiting code back, so it cannot be used later
  const close = () => {
    if (join && state === "waiting") api(`nodes/joins/${join.id}`, { method: "DELETE" }).catch(() => {});
    onClose();
  };
  const until = join ? dtf(lang, { hour: "2-digit", minute: "2-digit", day: "numeric", month: "short" }).format(new Date(join.expires * 1000)) : "";
  const footer = mode === "token"
    ? <><FillFirst gap={gap} className="me-auto self-center" /><Button variant="quiet" onClick={close}>{t("cancel")}</Button>
      <Button variant="primary" icon={<Plus className="size-4" />} loading={busy} disabled={!name.trim() || !token.trim().startsWith("dvxnode1.") || !!gap} onClick={add}>{t("addServer")}</Button></>
    : join
      ? <><Button variant="quiet" onClick={close}>{t("close")}</Button>
        {state === "expired" && <Button variant="primary" icon={<RefreshCw className="size-4" />} loading={busy} onClick={make}>{t("joinNew")}</Button>}</>
      : <><FillFirst gap={gap} className="me-auto self-center" /><Button variant="quiet" onClick={close}>{t("cancel")}</Button>
        <Button variant="primary" icon={<Plus className="size-4" />} loading={busy} disabled={!name.trim() || !!gap} onClick={make}>{t("joinMake")}</Button></>;
  return (
    <Dialog open={open} onClose={close} wide title={t("addServer")} footer={footer}>
      <div className="flex flex-col gap-4 mt-1">
        {/* what the server will be: asked first, fixed once its command is made */}
        {!join && (
          <>
            <label><Label>{t("serverName")}</Label><Input value={name} maxLength={32} placeholder={role === "relay" ? RELAY_CITY[relayCC] ?? "Relay" : "Frankfurt"} onChange={(e) => setName(e.target.value)} dir="auto" /></label>
            <div>
              <Segmented value={role} onChange={setRole} options={[{ value: "server", label: t("roleServer") }, { value: "relay", label: t("roleRelay") }]} />
              <p className="text-[12.5px] text-ink3 mt-2">{role === "relay" ? t("rgRoleRelayHint") : t("roleServerHint")}</p>
            </div>
            {role === "relay" && <RelayFields servers={servers} f={rf} set={setRf} />}
            {role === "server" && (
              <label>
                <Label>{t("nodeDomain")} <span className="text-ink3 font-normal">· {t("optional")}</span></Label>
                <Input dir="ltr" className="mono" value={domain} placeholder="de.example.com" onChange={(e) => setDomain(e.target.value)} />
                <span className="block text-[12.5px] text-ink3 leading-6 mt-1.5">{t("nodeDomainHint")}</span>
              </label>
            )}
          </>
        )}

        {mode === "join" && join && (
          <div className="flex flex-col gap-3">
            <p className="text-[13.5px] leading-7 text-ink2"><bdi>{name.trim()}</bdi> · {t("joinIntro")}</p>
            <CopyField value={join.command} sensitive />
            {iranRelay && <>
              <p className="text-[12.5px] text-ink3 leading-6">{t("addServerIranRelay")}</p>
              <CopyField value={join.commandIran} sensitive />
            </>}
            {state === "expired"
              ? <p className="inline-flex items-center gap-2 text-[13px] text-bad"><span className="led rd" />{t("joinExpired")}</p>
              : <p className="inline-flex items-center gap-2 text-[13px] text-ink2" role="status"><span className="led on live" />{t("joinWaiting")} <span className="text-ink3">· {t("joinExpires").replace("{time}", until)}</span></p>}
          </div>
        )}

        {mode === "token" && (
          <>
            <div>
              <Label>1 · {t("addServerStep1")}</Label>
              <CopyField value={INSTALL_NODE} sensitive={false} />
              {iranRelay && <>
                <p className="text-[12.5px] text-ink3 leading-6 mt-2 mb-1.5">{t("addServerIranRelay")}</p>
                <CopyField value={INSTALL_NODE_IRAN} sensitive={false} />
              </>}
            </div>
            <div>
              <Label>2 · {t("addServerStep2")}</Label>
              <Textarea value={token} onChange={(e) => setToken(e.target.value)} rows={3} dir="ltr" className="mono text-[12px]" placeholder="dvxnode1.…" spellCheck={false} />
            </div>
          </>
        )}

        {!join && (
          <button type="button" className="self-start text-[13px] text-primary2 hover:underline" onClick={() => setMode(mode === "join" ? "token" : "join")}>
            {mode === "join" ? t("joinByToken") : t("joinByCommand")}
          </button>
        )}
        <p className="text-[12px] text-ink3 inline-flex items-start gap-1.5"><ShieldCheck className="size-4 shrink-0 text-primary2" />{t("nodeSecure")}</p>
      </div>
    </Dialog>
  );
}
