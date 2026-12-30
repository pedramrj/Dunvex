import { Fragment, useCallback, useEffect, useState, type ReactNode } from "react";
import { Activity, Ban, Cloud, Globe, KeyRound, Layers, ShieldBan, Trash2, TriangleAlert, Waypoints } from "lucide-react";
import { api } from "../lib/api";
import { cx, date } from "../lib/format";
import { useI18n, type Key } from "../lib/i18n";
import { listComma } from "../lib/langs";
import { namesChoice, namesOn, type NamesState } from "../lib/names";
import { Badge, Button, ConfirmButton, Dialog, Dot, ErrorState, Input, KV, Label, Panel, Segmented, Skeleton, Textarea, Toggle, useToast } from "../components/ui";
import { Flag } from "../components/Flag";
import { PageHead } from "../App";
import { useRegions } from "../lib/regions";

type Mode = "off" | "sites" | "all";
/** What one server sends through WARP. */
interface Choice { warp: Mode; warpGroups: string[] | null; warpDomains: string[] | null; directDomains: string[] | null }
interface RoutingSettings extends Choice {
  blockAds: boolean;
  blockAdult: boolean;
  domestic: "direct" | "block" | "warp"; // the served countries' own sites on the server
  clientDomestic: boolean; // each user's own country's sites straight from the device
  names: string; // how the servers look site names up: "" by themselves, "https", "system"
  blockDomains: string[] | null;
}
interface WarpInfo { transport: "masque" | "wireguard"; type: string; addressV4: string; addressV6: string; endpoint: string; created: number; license: boolean }
/** One server's WARP: its own choice (null: the shared one) and its device. */
interface WarpServer { id: number; name: string; cc?: string; own: Choice | null; device: WarpInfo | null; error?: string; reported: boolean; online: boolean; names?: NamesState | null }
interface RoutingState { settings: RoutingSettings; blockTorrent: boolean; warp: WarpInfo | null; servers?: WarpServer[]; groups: string[]; geo: boolean; nodes: number }
interface Trace { ip: string; loc: string; colo: string; warp: string }

/** A choice being edited, its domain lists as typed. */
interface Draft { warp: Mode; groups: string[]; warpText: string; directText: string }

const lines = (v: string[] | null) => (v ?? []).join("\n");
const list = (v: string) => v.split(/[\n,،]+/).map((x) => x.trim()).filter(Boolean);
const draftOf = (c: Choice): Draft => ({ warp: c.warp, groups: c.warpGroups ?? [], warpText: lines(c.warpDomains), directText: lines(c.directDomains) });
const choiceOf = (d: Draft): Choice => ({ warp: d.warp, warpGroups: d.groups, warpDomains: list(d.warpText), directDomains: list(d.directText) });
const emptySites = (d: Draft) => d.warp === "sites" && d.groups.length === 0 && list(d.warpText).length === 0;
const MODE: Record<Mode, Key> = { off: "warpModeOff", sites: "warpModeSites", all: "warpModeAll" };
/** The settings to save: the names these choices had before the countries ("iran", "clientIran") are left out, so the new ones count. */
const toSave = (s: RoutingSettings) => { const o: Record<string, unknown> = { ...s }; delete o.iran; delete o.clientIran; return o; };

/** The server's routing: blocking, the served countries' own sites and Cloudflare WARP, per server or shared (owner only). */
export function RoutingPage() {
  const { t, lang, n } = useI18n();
  const toast = useToast();
  const [st, setSt] = useState<RoutingState | null>(null);
  const [err, setErr] = useState("");
  const [s, setS] = useState<RoutingSettings | null>(null);
  const [torrent, setTorrent] = useState(true);
  const [shared, setShared] = useState<Draft | null>(null);
  const [own, setOwn] = useState<Record<number, Draft>>({}); // each server's own choice, kept while it is switched off
  const [ownOn, setOwnOn] = useState<Record<number, boolean>>({});
  const [scope, setScope] = useState<"all" | number>("all");
  const [busy, setBusy] = useState("");
  const [trace, setTrace] = useState<{ warp: Trace; direct: Trace | null } | null>(null);
  const [license, setLicense] = useState<string | null>(null);
  const regions = useRegions();

  const take = useCallback((x: RoutingState) => {
    setSt(x);
    setS(x.settings);
    setTorrent(x.blockTorrent);
    const servers = x.servers ?? [];
    const mine: Record<number, Draft> = {};
    const on: Record<number, boolean> = {};
    for (const v of servers) if (v.own) { mine[v.id] = draftOf(v.own); on[v.id] = true; }
    // one server alone: its own choice, if one was left from before, is the shared one
    setShared(servers.length <= 1 && servers[0]?.own ? draftOf(servers[0].own) : draftOf(x.settings));
    setOwn(mine);
    setOwnOn(on);
  }, []);
  const load = useCallback(() => { api<RoutingState>("routing").then(take).catch((e) => setErr(e.message)); }, [take]);
  useEffect(load, [load]);
  if (!st || !s || !shared) return err ? <ErrorState message={err} onRetry={load} /> : <Skeleton className="h-96" />;

  const servers = st.servers ?? [];
  const multi = servers.length > 1;
  const w = st.warp;
  const here = servers.find((v) => v.id === 0);
  const set = <K extends keyof RoutingSettings>(k: K, v: RoutingSettings[K]) => setS({ ...s, [k]: v });
  // device actions keep what is being edited; a save or a removal brings the saved state back
  const run = (what: string, p: Promise<RoutingState>, done?: string, keep = false) => {
    setBusy(what);
    return p.then((x) => { if (keep) setSt(x); else take(x); if (done) toast(done); }).catch((e) => toast(e.message, "error")).finally(() => setBusy(""));
  };
  const turnOn = () => run("warp", api<RoutingState>("routing/warp", { method: "POST" }), t("warpReady"), true);
  const remove = () => run("remove", api<RoutingState>("routing/warp", { method: "DELETE" }));
  const check = () => {
    setBusy("check");
    setTrace(null);
    api<{ warp: Trace; direct: Trace | null }>("routing/warp/check", { method: "POST" })
      .then(setTrace).catch((e) => toast(e.message, "error")).finally(() => setBusy(""));
  };

  // who looks site names up: a server whose DNS may have been chosen keeps it until the switch is on
  const told = servers.map((v) => v.names);
  const held = servers.filter((v) => v.names?.held);
  const allHeld = held.length > 0 && held.length === servers.length;
  const keeps = s.names === "" ? servers.filter((v) => v.names?.own?.length) : [];

  const isOwn = (id: number) => multi && !!ownOn[id] && !!own[id];
  const modeOf = (id: number): Mode => (isOwn(id) ? own[id].warp : shared.warp);
  // this server sends something through WARP (the countries' own sites too, unless WARP is off of its own here)
  const hereUses = isOwn(0) ? own[0].warp !== "off" : shared.warp !== "off" || s.domestic === "warp";
  const setOwnDraft = (id: number, d: Draft) => setOwn({ ...own, [id]: d });
  const switchOwn = (id: number, on: boolean) => {
    if (on && !own[id]) setOwn({ ...own, [id]: { ...shared } }); // starts from the shared choice
    setOwnOn({ ...ownOn, [id]: on });
  };

  const save = () => {
    const drafts: ["all" | number, Draft][] = [["all", shared], ...servers.filter((v) => isOwn(v.id)).map((v): [number, Draft] => [v.id, own[v.id]])];
    const empty = drafts.find(([, d]) => emptySites(d));
    if (empty) {
      if (multi) setScope(empty[0]);
      return toast(t("warpSitesEmpty"), "error");
    }
    if (hereUses && !w) {
      if (multi) setScope(0);
      return toast(t(multi ? "warpHereNeedsOn" : "warpNeedsOn"), "error");
    }
    const choices: Record<number, Choice | null> = {};
    if (multi) for (const v of servers) choices[v.id] = isOwn(v.id) ? choiceOf(own[v.id]) : null;
    return run("save", api<RoutingState>("routing", { method: "PUT", body: {
      blockTorrent: torrent,
      settings: { ...toSave(s), ...choiceOf(shared) },
      servers: choices, // one server alone: no choice of its own, the shared one is its
    } }), t("saved"));
  };

  const dotOf = (v: WarpServer) => {
    if (modeOf(v.id) === "off") return undefined;
    if (v.device) return "var(--ok)";
    return v.error ? "var(--bad)" : "var(--warn)";
  };
  const onCount = servers.filter((v) => modeOf(v.id) !== "off").length;
  const followers = servers.filter((v) => !isOwn(v.id));
  const device = w && (
    <HereDevice w={w} busy={busy} trace={trace} onTurnOn={turnOn} onCheck={check} onLicense={() => setLicense("")} onRemove={remove} />
  );
  const sel = typeof scope === "number" ? servers.find((v) => v.id === scope) : undefined;

  return (
    <>
      <PageHead title={t("routing")} sub={t("rgRoutingSub")} />
      {!st.geo && (
        <div className="flex gap-3 items-start rounded-2xl border border-warn/40 bg-warn/[.08] px-4 py-3 text-[13px] mb-[var(--gap)]">
          <TriangleAlert className="size-5 text-warn shrink-0" /><span>{t("routingNoGeo")}</span>
        </div>
      )}
      <div className="grid gap-[var(--gap)] xl:grid-cols-2 items-start">
        <Panel icon={<Cloud className="size-4" />} title={t("warpTitle")}
          action={multi
            ? <Badge color={onCount ? "var(--ok)" : "var(--text3)"}>{t("warpOnCount").replace("{n}", n(onCount)).replace("{all}", n(servers.length))}</Badge>
            : w && <Badge color="var(--ok)">{w.type === "free" ? t("warpFree") : t("warpPlus")}</Badge>}>
          {!multi ? (
            !w ? (
              <div className="flex flex-col gap-4">
                <p className="text-[13.5px] text-ink2 leading-7">{t("warpOffHint")}</p>
                <p className="text-[12.5px] text-ink3">{t("warpOnHint")}</p>
                <div><Button variant="primary" icon={<Cloud className="size-4" />} loading={busy === "warp"} onClick={turnOn}>{t("warpTurnOn")}</Button></div>
              </div>
            ) : (
              <div className="flex flex-col gap-5">
                {device}
                <WarpEditor d={shared} onChange={setShared} groups={st.groups} />
              </div>
            )
          ) : (
            <div className="flex flex-col gap-5">
              <div role="group" aria-label={t("warpTitle")} className="flex flex-col rounded-2xl border border-hair overflow-hidden divide-y divide-hair">
                <ScopeRow active={scope === "all"} onClick={() => setScope("all")}
                  lead={<Layers className="size-4 text-ink3 shrink-0" />} name={t("warpScopeAll")} state={t(MODE[shared.warp])} />
                {servers.map((v) => (
                  <ScopeRow key={v.id} active={scope === v.id} onClick={() => setScope(v.id)}
                    lead={<Flag cc={v.cc} className="me-0" />} name={v.name} tag={v.id === 0 ? t("thisServer") : undefined}
                    dot={dotOf(v)} faint={!isOwn(v.id)}
                    state={isOwn(v.id) ? t(MODE[modeOf(v.id)]) : <>{t("warpFollows")}<span className="text-ink3"> · {t(MODE[modeOf(v.id)])}</span></>} />
                ))}
              </div>

              {scope === "all" || !sel ? (
                <div className="flex flex-col gap-4">
                  <div>
                    <h3 className="text-[14px] font-semibold text-ink">{t("warpShared")}</h3>
                    <p className="text-[12.5px] text-ink3 mt-1 leading-6">
                      {t("warpSharedHint")}{" "}
                      {followers.length
                        ? <>{t("warpFollowedBy")} {followers.map((v, i) => (
                          <Fragment key={v.id}>{i > 0 && listComma(lang)}<span className="inline-flex items-center text-ink2"><Flag cc={v.cc} /><bdi>{v.name}</bdi></span></Fragment>
                        ))}</>
                        : t("warpFollowedByNone")}
                    </p>
                  </div>
                  {hereUses && !w && !isOwn(0) && (
                    <div className="flex flex-wrap items-center gap-3 rounded-2xl border border-warn/40 bg-warn/[.08] px-4 py-3 text-[13px]">
                      <TriangleAlert className="size-5 text-warn shrink-0" /><span className="flex-1 min-w-0">{t("warpHereNeedsOn")}</span>
                      <Button size="sm" variant="primary" icon={<Cloud className="size-4" />} loading={busy === "warp"} onClick={turnOn}>{t("warpTurnOn")}</Button>
                    </div>
                  )}
                  <WarpEditor d={shared} onChange={setShared} groups={st.groups} />
                  <p className="text-[12px] text-ink3">{t("routingNodes")}</p>
                </div>
              ) : (
                <div className="flex flex-col gap-5">
                  <div className="flex items-center gap-2 min-w-0">
                    <Flag cc={sel.cc} className="me-0 text-[15px]" />
                    <h3 className="text-[14px] font-semibold text-ink truncate" dir="auto">{sel.name}</h3>
                    {sel.id === 0 && <Badge color="var(--primary2)">{t("thisServer")}</Badge>}
                  </div>
                  {sel.id === 0 ? (
                    device || (
                      <div className="flex flex-wrap items-center gap-3 rounded-2xl border border-hair bg-fg/[.025] px-4 py-3">
                        <span className="flex-1 min-w-[12rem] text-[13px] text-ink2 leading-6">{t("warpNoDeviceHere")} <span className="text-ink3">{t("warpOnHint")}</span></span>
                        <Button size="sm" variant="primary" icon={<Cloud className="size-4" />} loading={busy === "warp"} onClick={turnOn}>{t("warpTurnOn")}</Button>
                      </div>
                    )
                  ) : (
                    <NodeDevice v={sel} mode={modeOf(sel.id)} />
                  )}
                  {here && sel.id === 0 && here.error && <Failure text={here.error} />}
                  <Toggle checked={isOwn(sel.id)} onChange={(v) => switchOwn(sel.id, v)} label={t("warpOwn")} hint={t("warpOwnHint")} />
                  {isOwn(sel.id) ? (
                    <WarpEditor d={own[sel.id]} onChange={(d) => setOwnDraft(sel.id, d)} groups={st.groups} />
                  ) : (
                    <div className="flex flex-wrap items-center gap-3 rounded-2xl border border-hair bg-fg/[.025] px-4 py-3 text-[13px]">
                      <span className="flex-1 min-w-0 text-ink2">{t("warpFollowsNow")} <b className="font-semibold text-ink">{t(MODE[shared.warp])}</b></span>
                      <Button size="sm" variant="soft" icon={<Layers className="size-4" />} onClick={() => setScope("all")}>{t("warpEditShared")}</Button>
                    </div>
                  )}
                </div>
              )}
            </div>
          )}
        </Panel>

        <div className="flex flex-col gap-[var(--gap)]">
          <Panel icon={<Globe className="size-4" />} title={t("rgDomesticSites")}
            sub={regions && regions.served.length > 0 ? <span className="inline-flex flex-wrap items-center gap-1.5">{regions.served.map((cc) => <Flag key={cc} cc={cc} />)}</span> : undefined}>
            <Label>{t("iranOnServer")}</Label>
            <Segmented value={s.domestic}
              onChange={(v) => (v === "warp" && !w && !multi ? toast(t("warpNeedsOn"), "error") : set("domestic", v))}
              options={[{ value: "direct", label: t("iranDirect") }, { value: "block", label: t("iranBlock") }, { value: "warp", label: t("iranWarp") }]} />
            <p className="text-[12.5px] text-ink3 mt-2">{t(({ direct: "iranDirectHint", block: "rgDomesticBlockHint", warp: "iranWarpHint" } as const)[s.domestic])}</p>
            {multi && s.domestic === "warp" && <p className="text-[12.5px] text-ink3 mt-1.5">{t("rgDomesticWarpServers")}</p>}
            <div className="mt-5"><Toggle checked={s.clientDomestic} onChange={(v) => set("clientDomestic", v)} label={t("rgClientDomestic")} hint={t("rgClientDomesticHint")} /></div>
          </Panel>
          <Panel icon={<Ban className="size-4" />} title={t("blocking")}>
            <div className="flex flex-col gap-4">
              <Toggle checked={torrent} onChange={setTorrent} label={t("blockTorrent")} />
              <div className="flex flex-wrap items-center gap-3 rounded-2xl border border-hair bg-fg/[.025] px-4 py-3 text-[13px]">
                <ShieldBan className="size-5 text-ink3 shrink-0" /><span className="flex-1 min-w-0 text-ink2">{t("routingMoved")}</span>
                <Button size="sm" variant="soft" onClick={() => { location.hash = "/filtering"; }}>{t("filtering")}</Button>
              </div>
            </div>
          </Panel>
          <Panel>
            <div className="pt-[calc(var(--pad)*.3)]">
              <Toggle checked={!allHeld && namesOn(s.names, told)} disabled={allHeld} onChange={(v) => set("names", namesChoice(v, st.settings.names, told))} label={t("pvNames")} hint={t("pvNamesHint")} />
              {keeps.length > 0 && <NamesNote text={t("pvNamesOwn")} rows={keeps.map((v) => ({ id: v.id, name: multi ? v.name : "", dns: v.names?.own ?? [] }))} />}
              {held.length > 0 && <NamesNote text={t("pvNamesHeld")} rows={multi ? held.map((v) => ({ id: v.id, name: v.name, dns: [] })) : []} />}
            </div>
          </Panel>
        </div>
      </div>
      <div className="flex flex-wrap items-center gap-3 mt-[var(--gap)]">
        <p className="text-[12.5px] text-ink3 flex items-center gap-2"><Waypoints className="size-4 shrink-0" />{t("routingCoverage")}</p>
        <span className="ms-auto" />
        <Button variant="primary" loading={busy === "save"} onClick={save}>{t("save")}</Button>
      </div>

      <Dialog open={license !== null} onClose={() => setLicense(null)} title={t("warpLicense")}
        footer={<><Button variant="quiet" onClick={() => setLicense(null)}>{t("cancel")}</Button>
          <Button variant="primary" loading={busy === "license"} disabled={!license?.trim()}
            onClick={() => run("license", api<RoutingState>("routing/warp/license", { method: "POST", body: { license } }), t("saved"), true).then(() => setLicense(null))}>{t("save")}</Button></>}>
        <p className="text-[13px] text-ink2 mb-3">{t("warpLicenseHint")}</p>
        <Input dir="ltr" className="mono sensitive" value={license ?? ""} placeholder="xxxxxxxx-xxxxxxxx-xxxxxxxx" onChange={(e) => setLicense(e.target.value)} />
      </Dialog>
    </>
  );

}

/** Why some servers go on asking their own DNS for names, and which ones. */
function NamesNote({ text, rows }: { text: string; rows: { id: number; name: string; dns: string[] }[] }) {
  return (
    <div className="mt-3 rounded-2xl border border-hair bg-fg/[.025] px-4 py-3 text-[12.5px] leading-6 text-ink2">
      {text}
      {rows.map((r) => (
        <div key={r.id} className="flex flex-wrap items-baseline gap-x-2.5 mt-1">
          {r.name && <bdi className="font-medium text-ink">{r.name}</bdi>}
          {r.dns.map((d) => <bdi key={d} dir="ltr" className="mono text-[12px] sensitive">{d}</bdi>)}
        </div>
      ))}
    </div>
  );
}

/** This server's WARP device: what it is, a live check, its WARP+ key and removal. */
function HereDevice({ w, busy, trace, onTurnOn, onCheck, onLicense, onRemove }: {
  w: WarpInfo; busy: string; trace: { warp: Trace; direct: Trace | null } | null;
  onTurnOn: () => void; onCheck: () => void; onLicense: () => void; onRemove: () => void;
}) {
  const { t, lang } = useI18n();
  return (
    <div className="flex flex-col gap-5">
      <div className="grid sm:grid-cols-2 gap-x-5 gap-y-3">
        <KV label={t("warpAddress")}><bdi dir="ltr" className="mono text-[12.5px]">{w.addressV4}</bdi></KV>
        <KV label={t("warpTransport")}>{w.transport === "masque" ? t("warpMasque") : "WireGuard"}</KV>
        <KV label={t("created")}>{date(w.created, lang)}</KV>
        <KV label={t("warpLicense")}>{w.license ? "✓" : "—"}</KV>
      </div>
      {w.transport !== "masque" && (
        <div className="flex flex-wrap items-center gap-3 rounded-2xl border border-warn/40 bg-warn/[.08] px-4 py-3 text-[13px]">
          <TriangleAlert className="size-5 text-warn shrink-0" /><span className="flex-1 min-w-0">{t("warpWireGuardHint")}</span>
          <Button size="sm" variant="primary" loading={busy === "warp"} onClick={onTurnOn}>{t("warpMoveMasque")}</Button>
        </div>
      )}
      <div className="flex flex-wrap gap-2">
        <Button size="sm" variant="soft" icon={<Activity className="size-4" />} loading={busy === "check"} onClick={onCheck}>{t("warpCheck")}</Button>
        <Button size="sm" icon={<KeyRound className="size-4" />} onClick={onLicense}>{t("warpLicense")}</Button>
        <span className="ms-auto" />
        <ConfirmButton icon={<Trash2 className="size-4" />} title={t("warpRemove")} body={t("warpRemoveHint")} onConfirm={onRemove}>{t("warpRemove")}</ConfirmButton>
      </div>
      {trace && (
        <div className="rounded-2xl border border-hair bg-fg/[.025] p-4">
          <div className="text-[12px] text-ink3 mb-3">{t("warpChecked")}</div>
          <div className="grid sm:grid-cols-2 gap-x-5 gap-y-3">
            <KV label={t("warpSeenAs")}><bdi dir="ltr" className="mono text-[12.5px]">{trace.warp.ip}</bdi> <Badge color="var(--ok)">warp={trace.warp.warp}</Badge></KV>
            <KV label={t("directSeenAs")}><bdi dir="ltr" className="mono text-[12.5px]">{trace.direct?.ip ?? "—"}</bdi></KV>
            <KV label="Cloudflare"><bdi dir="ltr" className="mono text-[12.5px]">{trace.warp.colo} · {trace.warp.loc}</bdi></KV>
          </div>
        </div>
      )}
    </div>
  );
}

/** Another server's own WARP device, as it last told the panel. */
function NodeDevice({ v, mode }: { v: WarpServer; mode: Mode }) {
  const { t, lang } = useI18n();
  const quiet = (text: string, tone?: "warn") => (
    <div className={cx("flex items-start gap-3 rounded-2xl border px-4 py-3 text-[13px] leading-6", tone ? "border-warn/40 bg-warn/[.08] text-ink" : "border-hair bg-fg/[.025] text-ink2")}>
      {tone && <TriangleAlert className="size-5 text-warn shrink-0 mt-0.5" />}<span>{text}</span>
    </div>
  );
  return (
    <div className="flex flex-col gap-3">
      {!v.online && quiet(t("warpNodeOffline"), "warn")}
      {!v.reported ? (v.online && quiet(t("warpNodeOld"))) : v.device ? (
        <div className="grid sm:grid-cols-2 gap-x-5 gap-y-3">
          <KV label={t("warpAddress")}><bdi dir="ltr" className="mono text-[12.5px]">{v.device.addressV4}</bdi></KV>
          <KV label={t("warpTransport")}>{v.device.transport === "masque" ? t("warpMasque") : "WireGuard"}</KV>
          <KV label={t("created")}>{date(v.device.created, lang)}</KV>
          <KV label={t("warpLicense")}>{v.device.license ? "✓" : "—"}</KV>
        </div>
      ) : v.error && mode !== "off" ? (
        <Failure text={v.error} />
      ) : (
        quiet(t(mode === "off" ? "warpNodeNone" : "warpNodeWaits"))
      )}
    </div>
  );
}

/** Why WARP could not be set up on a server. */
function Failure({ text }: { text: string }) {
  const { t } = useI18n();
  return (
    <div className="flex items-start gap-3 rounded-2xl border border-bad/40 bg-bad/[.07] px-4 py-3 text-[13px] leading-6">
      <TriangleAlert className="size-5 text-bad shrink-0 mt-0.5" />
      <span className="min-w-0">{t("warpFailed")} <bdi dir="ltr" className="mono text-[12px] break-all">{text}</bdi></span>
    </div>
  );
}

/** One line of the servers' list: the scope the editor below sets. */
function ScopeRow({ active, onClick, lead, name, tag, state, dot, faint }: {
  active: boolean; onClick: () => void; lead: ReactNode; name: string; tag?: string; state: ReactNode; dot?: string; faint?: boolean;
}) {
  return (
    <button type="button" aria-pressed={active} onClick={onClick}
      className={cx("flex items-center gap-3 min-h-12 px-3.5 py-2 text-start transition-colors duration-150", active ? "bg-primary/[.09]" : "hover:bg-fg/[.035]")}>
      <span aria-hidden className={cx("grid place-items-center size-4 rounded-full border-[1.5px] shrink-0 transition-colors", active ? "border-primary" : "border-hair2")}>
        {active && <span className="size-2 rounded-full bg-primary" />}
      </span>
      <span className="flex items-center gap-2 min-w-0 flex-1">
        {lead}
        <span className="truncate text-[13.5px] font-medium text-ink" dir="auto">{name}</span>
        {tag && <span className="hidden sm:inline-flex"><Badge color="var(--primary2)">{tag}</Badge></span>}
      </span>
      <span className={cx("flex items-center gap-2 shrink-0 text-[12.5px]", faint ? "text-ink2" : "text-ink")}>
        {dot && <Dot color={dot} />}{state}
      </span>
    </button>
  );
}

/** What one choice sends through WARP: nothing, chosen sites, or everything. */
function WarpEditor({ d, onChange, groups }: { d: Draft; onChange: (d: Draft) => void; groups: string[] }) {
  const { t } = useI18n();
  return (
    <div className="flex flex-col gap-4">
      <div>
        <Label>{t("warpSends")}</Label>
        <Segmented value={d.warp} onChange={(v) => onChange({ ...d, warp: v })}
          options={[{ value: "off", label: t("warpSendOff") }, { value: "sites", label: t("warpSendSites") }, { value: "all", label: t("warpSendAll") }]} />
      </div>
      {d.warp === "sites" && (
        <>
          <div className="grid sm:grid-cols-2 gap-1 rounded-2xl border border-hair p-2">
            {groups.map((g) => (
              <label key={g} className="flex items-center gap-3 min-h-10 px-2.5 py-1.5 rounded-xl hover:bg-fg/[.04] cursor-pointer">
                <input type="checkbox" className="accent-[var(--primary)] size-4 shrink-0" checked={d.groups.includes(g)}
                  onChange={(e) => onChange({ ...d, groups: e.target.checked ? [...d.groups, g] : d.groups.filter((x) => x !== g) })} />
                <span className="text-[13.5px]">{t(("group_" + g) as Key)}</span>
              </label>
            ))}
          </div>
          <label><Label>{t("warpDomainsField")}</Label>
            <Textarea dir="ltr" rows={3} className="mono text-[12.5px]" placeholder={"example.com\napi.example.org"} value={d.warpText} onChange={(e) => onChange({ ...d, warpText: e.target.value })} /></label>
        </>
      )}
      {d.warp === "all" && (
        <>
          <p className="text-[12.5px] text-ink3">{t("rgWarpAllHint")}</p>
          <label><Label>{t("directDomainsField")}</Label>
            <Textarea dir="ltr" rows={3} className="mono text-[12.5px]" placeholder="mybank.com" value={d.directText} onChange={(e) => onChange({ ...d, directText: e.target.value })} /></label>
        </>
      )}
    </div>
  );
}
