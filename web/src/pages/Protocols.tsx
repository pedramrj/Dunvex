import { useCallback, useEffect, useMemo, useState } from "react";
import { AlertTriangle, ChevronDown, CircleCheck, CircleSlash, CircleX, Globe2, Link2, Plus, Radar, RefreshCw, Server, Sparkles, Trash2 } from "lucide-react";
import { api, type Field, type Group, type HealthResult, type Inbound, type NodeView, type Preset } from "../lib/api";
import { ago, bytes, cx, groupColor, groups } from "../lib/format";
import { msColor, useHealth, worstByInbound } from "../lib/health";
import { iranByInbound, useIran } from "../lib/iran";
import { IranBadge } from "../components/IranSignals";
import { useI18n, type Key } from "../lib/i18n";
import { Flag } from "../components/Flag";
import { Badge, Button, ConfirmButton, Empty, Input, Label, SectionTitle, Select, Sheet, Skeleton, Toggle, useToast } from "../components/ui";
import { PageHead, navigate } from "../App";
import { shortName } from "../components/NetworkMap";
import { ErrText } from "../components/ErrText";
import { EntryCopies, EntryNetworksSection, useEntries } from "./EntryNetworks";

/** the program that serves each engine, as shown on the cards */
const engineName: Record<string, string> = { singbox: "sing-box", mtg: "mtg", awg: "AmneziaWG", mita: "mita", trusttunnel: "TrustTunnel", dnstt: "dnstt", slipstream: "Slipstream", vaydns: "VayDNS", ssh: "SSH (built in)", xray: "Xray" };

export function ProtocolsPage({ arg }: { arg?: string }) {
  const { t, lang, n } = useI18n();
  const toast = useToast();
  const entries = useEntries(); // the entry networks in front of the server (EntryNetworks.tsx)
  const [inbounds, setInbounds] = useState<Inbound[] | null>(null);
  const [presets, setPresets] = useState<Preset[]>([]);
  const [nodes, setNodes] = useState<NodeView[]>([]);
  const load = useCallback(() => api<Inbound[]>("inbounds").then(setInbounds).catch((e) => toast(e.message, "error")), [toast]);
  useEffect(() => {
    load();
    api<Preset[]>("presets").then(setPresets).catch(() => {});
    api<NodeView[]>("nodes").then((l) => setNodes(l.filter((x) => x.role !== "relay"))).catch(() => {}); // relays run no protocols
  }, [load]);
  const nodeName = (id: number) => nodes.find((x) => x.id === id)?.name ?? "?";
  const health = useHealth();
  const worst = useMemo(() => worstByInbound(health.report?.results ?? []), [health.report]);
  const [asked, setAsked] = useState(false);
  const checking = !!health.report?.running || asked;
  const checkNow = () => { setAsked(true); health.check().catch((e) => toast(e.message, "error")).finally(() => setAsked(false)); };
  const byId = useMemo(() => Object.fromEntries(presets.map((p) => [p.id, p])), [presets]);
  // what the relays inside Iran see of each config
  const iran = useIran();
  const fromIran = useMemo(() => iranByInbound(iran.view), [iran.view]);
  const canCheckIran = !!iran.view && iran.view.every > 0 && iran.view.relays.some((r) => r.online);

  const adding = arg?.startsWith("add");
  const addGroup = (arg?.split("-")[1] as Group | undefined) || undefined;
  const editing = arg && !adding ? inbounds?.find((i) => String(i.id) === arg) : undefined;
  const close = () => navigate("protocols");

  const toggle = (i: Inbound, enabled: boolean) =>
    api<{ warning?: string }>(`inbounds/${i.id}`, { method: "PUT", body: { enabled } })
      .then((r) => { if (r.warning) toast(r.warning, "error"); load(); entries.load(); })
      .catch((e) => toast(e.message, "error"));
  const errors = inbounds?.filter((i) => i.error).length ?? 0;

  return (
    <div>
      <PageHead
        title={t("protocols")}
        sub={inbounds && (
          <span className="inline-flex flex-wrap gap-x-4 gap-y-1">
            <span className="num">{n(inbounds.filter((i) => i.enabled).length)} / {n(inbounds.length)} {t("active")}</span>
            <span className="num text-ink3">{t("traffic")}: {bytes(inbounds.reduce((s, i) => s + i.up + i.down, 0), lang)}</span>
            {errors > 0 && <span className="text-bad num">{n(errors)} {t("error")}</span>}
          </span>
        )}
        action={<>
          {inbounds && inbounds.length > 0 && canCheckIran && (
            <Button icon={<Globe2 className={cx("size-4", iran.busy && "animate-pulse")} />} disabled={iran.busy} onClick={() => iran.check().catch((e) => toast(e.message, "error"))}
              title={t("iranIntro")}>
              {iran.busy ? t("iranChecking") : t("iranCheck")}
            </Button>
          )}
          {inbounds && inbounds.length > 0 && (
            <Button icon={<RefreshCw className={cx("size-4", checking && "animate-spin")} />} disabled={checking} onClick={checkNow}
              title={health.report?.at ? t("healthChecked").replace("{ago}", ago(health.report.at, lang)) : undefined}>
              {checking ? t("checking") : t("checkConfigs")}
            </Button>
          )}
          <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => navigate("protocols", "add")}>{t("addProtocol")}</Button>
        </>}
      />
      {!inbounds ? (
        <div className="grid sm:grid-cols-2 xl:grid-cols-3 gap-4">{[0, 1, 2].map((i) => <Skeleton key={i} className="h-40" />)}</div>
      ) : inbounds.length === 0 ? (
        <div className="glass rounded-[20px]">
          <Empty icon={<Radar className="size-7" />} title={t("noLines")} action={<Button variant="primary" icon={<Plus className="size-4" />} onClick={() => navigate("protocols", "add")}>{t("addProtocol")}</Button>} />
        </div>
      ) : (
        <div className="flex flex-col gap-7">
          {groups.map(({ id, color, label }) => {
            const list = inbounds.filter((i) => byId[i.preset]?.group === id);
            if (!list.length) return null;
            return (
              <section key={id}>
                <SectionTitle color={color} action={<button onClick={() => navigate("protocols", "add-" + id)} className="text-[12.5px] text-ink3 hover:text-ink inline-flex items-center gap-1"><Plus className="size-3.5" />{t("addProtocol")}</button>}>
                  {t(label)} <span className="text-ink3 font-normal num">{n(list.length)}</span>
                </SectionTitle>
                <div className="stagger grid sm:grid-cols-2 xl:grid-cols-3 gap-4">
                  {list.map((i) => {
                    const p = byId[i.preset];
                    const state = !i.enabled ? "var(--color-ink3)" : i.error ? "var(--color-bad)" : color;
                    return (
                      <article key={i.id} className={cx("rack-mod border border-hair2 rounded-[14px] overflow-hidden flex flex-col", !i.enabled && "opacity-70")}>
                        {/* a protocol is a module in the rack: its line's colour on top, its jack, its LED */}
                        <div className="h-[3px]" style={{ background: i.enabled ? color : "var(--color-hair2)" }} />
                        <div className="p-4 flex flex-col gap-3 flex-1">
                          <div className="flex items-start gap-3">
                            <span className="grid place-items-center size-11 rounded-2xl shrink-0" style={{ background: `color-mix(in oklab, ${color} 14%, transparent)` }}>
                              <span className="size-4 rounded-full border-[4px] bg-ground" style={{ borderColor: state }} />
                            </span>
                            <a href={`#/protocols/${i.id}`} className="min-w-0 flex-1 group">
                              <div className="flex items-center gap-2 min-w-0"><span className={cx("led", !i.enabled ? "" : i.error ? "rd" : "on")} /><span className="font-semibold truncate group-hover:text-primary2" dir="ltr">{i.remark || shortName[i.preset] || i.name}</span></div>
                              <div className="text-[12px] text-ink3 truncate" dir="ltr">{p?.name}</div>
                            </a>
                            <Toggle checked={i.enabled} onChange={(v) => toggle(i, v)} />
                          </div>
                          <div className="flex flex-wrap items-center gap-1.5">
                            <Badge color={color}><span className="mono" dir="ltr">:{i.port}</span></Badge>
                            {i.shared && <Badge color="var(--cyan)">{t("pnShared")}</Badge>}
                            {Array.isArray(i.params?.names) && i.params.names.length > 0 && <Badge color="var(--primary2)">{t("pnPicked").replace("{n}", String(i.params.names.length))}</Badge>}
                            <Badge color="var(--color-ink2)">{engineName[p?.engine ?? ""] ?? "Xray"}</Badge>
                            {p?.network === "udp" && <Badge color="var(--color-udp)">UDP</Badge>}
                            {p?.status === "beta" && <Badge color="var(--color-violet)">{t("beta")}</Badge>}
                            {nodes.length > 0 && (
                              <Badge color={i.nodeId ? "var(--color-cyan)" : "var(--color-ink3)"} icon={<Server className="size-3" />}>
                                <bdi dir="ltr">{i.nodeId ? nodeName(i.nodeId) : t("thisServer")}</bdi>
                              </Badge>
                            )}
                            {!!i.params?.copyOf && (
                              <span data-tip={t("pnCopyTip").replace("{name}", inbounds?.find((x) => x.id === i.params.copyOf)?.remark || p?.name || "")}>
                                <Badge color="var(--color-cyan)" icon={<Link2 className="size-3" />}>{t("pnCopyBadge")}</Badge>
                              </span>
                            )}
                            {i.enabled && worst[i.id] && <HealthBadge r={worst[i.id]} />}
                            {i.enabled && fromIran[i.id] && <IranBadge s={fromIran[i.id]} />}
                          </div>
                          {i.enabled && !i.error && worst[i.id]?.status === "fail" && worst[i.id].error && (
                            <ErrText raw={worst[i.id].error!} compact className="-mt-1 text-[12px] text-bad/90" />
                          )}
                          <EntryCopies inbound={i.id} entries={entries} />
                          {i.error ? (
                            <div className="flex gap-2 items-start rounded-xl bg-bad/[.08] border border-bad/30 px-3 py-2 text-[12px] text-bad">
                              <AlertTriangle className="size-4 shrink-0 mt-0.5 text-bad" />
                              <ErrText raw={i.error} compact className="min-w-0 text-[12.5px]" />
                            </div>
                          ) : (
                            <div className="mt-auto grid grid-cols-2 gap-3 pt-3 border-t border-hair text-[12px]">
                              <div><div className="text-ink3">{t("download")}</div><div className="num font-medium text-[13px]">{bytes(i.down, lang)}</div></div>
                              <div><div className="text-ink3">{t("upload")}</div><div className="num font-medium text-[13px]">{bytes(i.up, lang)}</div></div>
                            </div>
                          )}
                        </div>
                      </article>
                    );
                  })}
                </div>
              </section>
            );
          })}
        </div>
      )}

      {inbounds && inbounds.length > 0 && <EntryNetworksSection entries={entries} />}

      <AddSheet open={!!adding} group={addGroup} presets={presets} nodes={nodes} onClose={close} onDone={() => { load(); entries.load(); close(); }} />
      {editing && byId[editing.preset] && <EditSheet key={editing.id} inbound={editing} preset={byId[editing.preset]} nodes={nodes}
        original={editing.params?.copyOf ? inbounds?.find((x) => x.id === editing.params.copyOf) : undefined} onClose={close} onDone={() => { load(); entries.load(); }} />}
    </div>
  );
}

/** What the last config check found for an inbound (its worst copy). */
function HealthBadge({ r }: { r: HealthResult & { copies: number; failing: number } }) {
  const { t, n, sep } = useI18n();
  if (r.status === "ok")
    return <Badge color={msColor(r.ms)} icon={<CircleCheck className="size-3" />}><span className="num">{n(r.ms ?? 0)}</span> ms</Badge>;
  if (r.status === "fail")
    return <Badge color="var(--color-bad)" icon={<CircleX className="size-3" />}>{t("healthFail")}{r.copies > 1 && <span className="num">{sep}{n(r.failing)}/{n(r.copies)}</span>}</Badge>;
  return <span title={r.error}><Badge color="var(--color-ink3)" icon={<CircleSlash className="size-3" />}>{t("healthSkip")}</Badge></span>;
}

// ---------------------------------------------------------------- add

/** Setup steps some protocols need before they work. */
function PresetHelp({ id }: { id: string }) {
  const { t } = useI18n();
  const key = id === "vless-xdns" ? "xdnsHelp" : id === "vless-xicmp" ? "xicmpHelp" : id === "dnstt" || id === "slipstream" || id === "vaydns" ? "dnsTunnelHelp" : id === "mtproto" ? "mtprotoHelp" : id === "amneziawg" ? "amneziawgHelp" : id === "mieru" || id === "mieru-udp" ? "mieruHelp" : id === "trusttunnel" ? "trusttunnelHelp" : id === "ssh" ? "sshHelp" : null;
  if (!key) return null;
  return <p className="rounded-xl border border-hair bg-fg/[.03] px-3.5 py-3 text-[12.5px] text-ink2 leading-relaxed">{t(key)}</p>;
}

/** The server a protocol runs on, when there is more than one. */
function ServerPick({ nodes, value, onChange }: { nodes: NodeView[]; value: string; onChange: (v: string) => void }) {
  const { t } = useI18n();
  if (nodes.length === 0) return null;
  return (
    <label>
      <Label>{t("server")}</Label>
      <Select value={value} onChange={onChange} options={[{ value: "0", label: t("thisServer") }, ...nodes.map((x) => ({ value: String(x.id), label: x.name }))]} />
    </label>
  );
}

function AddSheet({ open, group, presets, nodes, onClose, onDone }: { open: boolean; group?: Group; presets: Preset[]; nodes: NodeView[]; onClose: () => void; onDone: () => void }) {
  const { t, lang } = useI18n();
  const toast = useToast();
  const [pick, setPick] = useState<Preset | null>(null);
  const [port, setPort] = useState("");
  const [remark, setRemark] = useState("");
  const [params, setParams] = useState<Record<string, any>>({});
  const [server, setServer] = useState("0");
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    if (open) { setPick(null); setPort(""); setRemark(""); setParams({}); setServer("0"); }
  }, [open]);

  const submit = () => {
    if (!pick) return;
    setBusy(true);
    api<{ warning?: string }>("inbounds", { body: { preset: pick.id, port: +port || 0, remark, params, nodeId: +server } })
      .then((r) => { r.warning ? toast(r.warning, "error") : toast(t("saved")); onDone(); })
      .catch((e) => toast(e.message, "error"))
      .finally(() => setBusy(false));
  };

  const shown = presets.filter((p) => !group || p.group === group);
  return (
    <Sheet open={open} onClose={onClose} wide title={pick ? pick.name : t("choosePreset")}
      footer={pick && (<><Button variant="quiet" onClick={() => setPick(null)}>{t("cancel")}</Button><Button variant="primary" loading={busy} onClick={submit}>{t("create")}</Button></>)}>
      {!pick ? (
        <div className="flex flex-col gap-6">
          {groups.filter((g) => !group || g.id === group).map((g) => {
            const list = shown.filter((p) => p.group === g.id);
            if (!list.length) return null;
            return (
              <div key={g.id}>
                <div className="flex items-center gap-2 mb-2 text-[13px] font-semibold" style={{ color: g.color }}>
                  <i className="h-1.5 w-5 rounded-full" style={{ background: g.color }} />{t(g.label)}
                </div>
                <div className="grid sm:grid-cols-2 gap-2">
                  {list.map((p) => (
                    <button key={p.id} onClick={() => setPick(p)}
                      style={{ borderInlineStartColor: g.color }}
                      className="text-start rounded-2xl border border-hair border-s-[3px] bg-fg/[.03] hover:bg-fg/[.06] hover:border-hair2 px-4 py-3.5 transition-[background-color,border-color] duration-200 hover:-translate-y-0.5">
                      <div className="flex items-center gap-2">
                        <span className="font-semibold text-[13.5px]" dir="ltr">{p.name}</span>
                        {p.recommended && <Badge color="var(--color-udp)" icon={<Sparkles className="size-3" />} className="h-5 text-[10.5px] px-2">{t("recommended")}</Badge>}
                        {p.status === "beta" && <Badge color="var(--color-violet)" className="h-5 text-[10.5px] px-2">{t("beta")}</Badge>}
                      </div>
                      <p className="text-[12.5px] text-ink2 mt-1 leading-relaxed">{lang === "fa" ? p.descFa : p.desc}</p>
                      {p.needsDomain && <div className="mt-1.5 inline-flex items-center gap-1 text-[11.5px] text-cdn"><Globe2 className="size-3.5" />{t("needsDomain")}</div>}
                    </button>
                  ))}
                </div>
              </div>
            );
          })}
        </div>
      ) : (
        <div className="flex flex-col gap-5">
          <p className="text-ink2 text-[13.5px] -mt-1">{lang === "fa" ? pick.descFa : pick.desc}</p>
          <PresetHelp id={pick.id} />
          {nodes.length > 0 && (
            <div className="grid sm:grid-cols-2 gap-3 items-end">
              <ServerPick nodes={nodes} value={server} onChange={setServer} />
              {server !== "0" && <p className="text-[12px] text-ink3 pb-1">{t("nodeDomainNote")}</p>}
            </div>
          )}
          <div className="grid grid-cols-2 gap-3">
            <label><Label hint={pick.defaultPort ? String(pick.defaultPort) : t("randomPort")}>{t("port")}</Label><Input type="number" value={port} placeholder={pick.defaultPort ? String(pick.defaultPort) : t("randomPort")} onChange={(e) => setPort(e.target.value)} className="num" /></label>
            <label><Label>{t("remark")}</Label><Input value={remark} onChange={(e) => setRemark(e.target.value)} dir="ltr" /></label>
          </div>
          <Params key={pick.id} fields={pick.fields} values={params} onChange={setParams} group={pick.group} />
        </div>
      )}
    </Sheet>
  );
}

// ---------------------------------------------------------------- edit

function EditSheet({ inbound, preset, nodes, original, onClose, onDone }: { inbound: Inbound; preset: Preset; nodes: NodeView[]; original?: Inbound; onClose: () => void; onDone: () => void }) {
  const { t, lang } = useI18n();
  const toast = useToast();
  const [server, setServer] = useState(String(inbound.nodeId ?? 0));
  const isCopy = !!inbound.params?.copyOf;
  // the other servers it runs on (copies), as loaded and as ticked; sent only when changed
  const [servers, setServers] = useState<number[] | null>(null);
  const [servers0, setServers0] = useState<number[] | null>(null);
  const onServers = (v: number[], initial?: boolean) => { if (initial) setServers0(v); setServers(v); };
  const serversChanged = !!servers && !!servers0 && [...servers].sort().join() !== [...servers0].sort().join();
  const [rev, setRev] = useState(0); // reloads the names after a save: which servers now run it
  const [port, setPort] = useState(String(inbound.port));
  const [remark, setRemark] = useState(inbound.remark);
  const [params, setParams] = useState<Record<string, any>>(inbound.params);
  const [busy, setBusy] = useState(false);
  const save = () => {
    setBusy(true);
    api<{ warning?: string }>(`inbounds/${inbound.id}`, { method: "PUT", body: { port: +port, remark, params, nodeId: +server, ...(serversChanged ? { servers } : {}) } })
      .then((r) => { r.warning ? toast(r.warning, "error") : toast(t("saved")); if (serversChanged) setRev((x) => x + 1); onDone(); })
      .catch((e) => toast(e.message, "error"))
      .finally(() => setBusy(false));
  };
  return (
    <Sheet open onClose={onClose} wide title={<span dir="ltr">{preset.name}</span>}
      footer={<>
        <ConfirmButton icon={<Trash2 className="size-4" />} onConfirm={() => api(`inbounds/${inbound.id}`, { method: "DELETE" }).then(() => { onDone(); onClose(); })}>{t("delete")}</ConfirmButton>
        <span className="me-auto" />
        <Button variant="quiet" onClick={onClose}>{t("cancel")}</Button>
        <Button variant="primary" loading={busy} onClick={save}>{t("save")}</Button>
      </>}>
      <div className="flex flex-col gap-5">
        <p className="text-ink2 text-[13.5px] -mt-1">{lang === "fa" ? preset.descFa : preset.desc}</p>
        <PresetHelp id={preset.id} />
        {inbound.error && <div className="rounded-xl border border-bad/40 bg-bad/[.07] px-3 py-2"><ErrText raw={inbound.error} /></div>}
        {isCopy && (
          <div className="flex items-start gap-3 rounded-xl border border-cyan/30 bg-cyan/[.06] px-3.5 py-3">
            <Link2 className="size-4 shrink-0 mt-0.5 text-cyan" />
            <p className="flex-1 text-[12.5px] text-ink2 leading-6">{t("pnCopyOf").replace("{name}", original?.remark || preset.name)}</p>
            {original && <Button size="sm" variant="soft" onClick={() => navigate("protocols", String(original.id))}>{t("pnOpenOriginal")}</Button>}
          </div>
        )}
        {nodes.length > 0 && !isCopy && (
          <div className="grid sm:grid-cols-2 gap-3 items-end">
            <ServerPick nodes={nodes} value={server} onChange={setServer} />
            <p className="text-[12px] text-ink3 pb-1 leading-5">{t("pnMoveHint")}</p>
          </div>
        )}
        <div className="grid grid-cols-2 gap-3">
          <label><Label>{t("port")}</Label><Input type="number" value={port} onChange={(e) => setPort(e.target.value)} className="num" /></label>
          <label><Label>{t("remark")}</Label><Input value={remark} onChange={(e) => setRemark(e.target.value)} dir="ltr" /></label>
        </div>
        <Params fields={preset.fields} values={params} onChange={setParams} group={preset.group} />
        {inbound.shared && <p className="text-[12.5px] text-ink3 leading-6">{t("pnSharedHint")}</p>}
        <NamesPick id={inbound.id} rev={rev} value={Array.isArray(params.names) ? params.names : []} onChange={(v) => setParams({ ...params, names: v })} servers={servers} onServers={onServers} />
        <div className="grid grid-cols-2 gap-3 text-[12.5px] text-ink2 pt-2">
          <div>↓ <span className="num text-ink">{bytes(inbound.down, lang)}</span></div>
          <div>↑ <span className="num text-ink">{bytes(inbound.up, lang)}</span></div>
        </div>
      </div>
    </Sheet>
  );
}

// ---------------------------------------------------------------- names in configs

interface NameOption {
  key: string;
  kind: "direct" | "cdn" | "mirror" | "name" | "relay" | "node" | "main";
  name: string;
  label?: string;
  server: string;
  /** that server's country */
  cc?: string;
  /** another server (node, or main: this panel's own): the protocol runs there as a copy when on */
  nodeId?: number;
  on?: boolean;
  copy?: number;
  note?: string;
}

const isServerOpt = (o: NameOption) => o.kind === "node" || o.kind === "main";

/** Why a server cannot take the protocol, in the reader's language (the server says it in English). */
function noteKey(note: string): Key | null {
  if (/DNS tunnel/i.test(note)) return "pnNoteDNS";
  if (/already has/i.test(note)) return "pnNoteOne";
  if (/domain/i.test(note)) return "pnNoteDomain";
  return null;
}

/**
 * Which of the ways to reach a protocol users get configs for: all (nothing
 * picked) or the ones ticked. Under them, every other server, ticked as a relay
 * is: a ticked server runs this same protocol too (a copy that follows it), so
 * users get configs from it as well. Servers change on save.
 */
function NamesPick({ id, rev, value, onChange, servers, onServers }: {
  id: number; rev: number; value: string[]; onChange: (v: string[]) => void;
  servers: number[] | null; onServers: (v: number[], initial?: boolean) => void;
}) {
  const { t } = useI18n();
  const [opts, setOpts] = useState<NameOption[] | null>(null);
  useEffect(() => {
    api<{ options: NameOption[] }>(`inbounds/${id}/names`)
      .then((r) => {
        setOpts(r.options);
        onServers(r.options.filter((o) => isServerOpt(o) && o.on).map((o) => o.nodeId ?? 0), true);
      })
      .catch(() => setOpts([]));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [id, rev]);
  if (!opts) return null;
  const names = opts.filter((o) => !isServerOpt(o));
  const others = opts.filter(isServerOpt);
  if (names.length < 2 && others.length === 0) return null;
  const pickable = names.length > 1;
  const all = value.length === 0;
  const on = (k: string) => all || value.includes(k.toLowerCase());
  const toggle = (k: string) => {
    const cur = all ? names.map((o) => o.key.toLowerCase()) : value;
    const next = cur.includes(k.toLowerCase()) ? cur.filter((x) => x !== k.toLowerCase()) : [...cur, k.toLowerCase()];
    onChange(next.length === names.length ? [] : next);
  };
  const chosen = servers ?? others.filter((o) => o.on).map((o) => o.nodeId ?? 0);
  const flip = (sid: number) => onServers(chosen.includes(sid) ? chosen.filter((x) => x !== sid) : [...chosen, sid]);
  const kindLabel = (o: NameOption) => t(("pnKind_" + o.kind) as Key);
  const tone = (o: NameOption) =>
    o.kind === "cdn" ? "var(--cyan)" : o.kind === "relay" ? "var(--color-violet)" : isServerOpt(o) ? "var(--color-cyan)" : "var(--primary2)";
  return (
    <div className="rounded-2xl border border-hair p-3">
      <div className="flex items-center gap-3 mb-2">
        <span className="text-[13.5px] font-medium flex-1">{t("pnTitle")}</span>
        {pickable && <Toggle checked={all} onChange={(v) => onChange(v ? [] : names.map((o) => o.key.toLowerCase()))} label={t("pnAll")} />}
      </div>
      <p className="text-[12px] text-ink3 mb-3 leading-6">{t("pnHint")}</p>
      <div className="grid gap-1">
        {names.map((o) => (
          <label key={o.key} className={cx("flex items-center gap-3 min-h-10 px-2.5 rounded-xl", pickable ? "cursor-pointer hover:bg-fg/[.04]" : "cursor-default", all && "opacity-70")}>
            <input type="checkbox" className="accent-[var(--primary)] size-4 shrink-0" checked={!pickable || on(o.key)} disabled={!pickable} onChange={() => toggle(o.key)} />
            <Badge color={tone(o)}>{kindLabel(o)}</Badge>
            <bdi dir="ltr" className="mono text-[12.5px] truncate">{o.name}</bdi>
            {o.label && <span className="text-[12px] text-ink3 truncate">{o.label}</span>}
            <span className="ms-auto flex items-center min-w-0 text-[12px] text-ink3"><Flag cc={o.cc} /><span className="truncate" dir="auto">{o.server}</span></span>
          </label>
        ))}
        {others.map((o) => {
          const sid = o.nodeId ?? 0;
          const ticked = chosen.includes(sid);
          const blocked = !o.on && !!o.note;
          const why = o.note ? noteKey(o.note) : null;
          return (
            <div key={o.key} className="rounded-xl">
              <label className={cx("flex items-center gap-3 min-h-10 px-2.5 rounded-xl", blocked ? "cursor-not-allowed opacity-60" : "cursor-pointer hover:bg-fg/[.04]")}>
                <input type="checkbox" className="accent-[var(--primary)] size-4 shrink-0" checked={ticked} disabled={blocked && !ticked} onChange={() => flip(sid)} />
                <Badge color={tone(o)} icon={<Server className="size-3" />}>{kindLabel(o)}</Badge>
                <bdi dir="ltr" className="mono text-[12.5px] truncate">{o.name}</bdi>
                <span className="ms-auto flex items-center min-w-0 text-[12px] text-ink3"><Flag cc={o.cc} /><span className="truncate" dir="auto">{o.server}</span></span>
              </label>
              {blocked && <p className="ps-[42px] pe-2.5 -mt-1 pb-1.5 text-[11.5px] text-ink3 leading-5" dir={why ? undefined : "ltr"}>{why ? t(why) : o.note}</p>}
              {!o.on && ticked && <p className="ps-[42px] pe-2.5 -mt-1 pb-1.5 text-[11.5px] text-ok leading-5">{t("pnWillAdd")}</p>}
              {o.on && !ticked && <p className="ps-[42px] pe-2.5 -mt-1 pb-1.5 text-[11.5px] text-warn leading-5">{t("pnWillRemove")}</p>}
            </div>
          );
        })}
      </div>
      {pickable && !all && value.length === 0 && <p className="text-[12px] text-bad mt-2">{t("pnNone")}</p>}
    </div>
  );
}

// ---------------------------------------------------------------- parameter fields

function Params({ fields, values, onChange, group }: { fields: Field[]; values: Record<string, any>; onChange: (v: Record<string, any>) => void; group: Group }) {
  const { t, lang } = useI18n();
  const [adv, setAdv] = useState(false);
  const basic = fields.filter((f) => !f.advanced);
  const advanced = fields.filter((f) => f.advanced);
  const set = (k: string, v: unknown) => onChange({ ...values, [k]: v });
  const render = (f: Field) => {
    if (f.when && !isOn(values[f.when])) return null;
    const label = lang === "fa" ? f.labelFa : f.label;
    const hint = lang === "fa" ? f.hintFa : f.hint;
    const v = values[f.key];
    if (f.type === "bool") return <Toggle key={f.key} checked={!!v} onChange={(x) => set(f.key, x)} label={label} />;
    if (f.type === "select" && f.custom) return <OwnSelect key={f.key} field={f} label={label} value={v == null ? "" : String(v)} onChange={(x) => set(f.key, x)} />;
    if (f.type === "select")
      return (
        <label key={f.key}>
          <Label>{label}</Label>
          <Select value={v ?? f.options?.[0] ?? ""} onChange={(x) => set(f.key, x)} options={(f.options ?? []).map((o, i) => ({ value: o, label: (lang === "fa" ? f.optionLabelsFa : f.optionLabels)?.[i] ?? o }))} />
          {hint && <span className="block mt-1.5 text-[12px] leading-5 text-ink3">{hint}</span>}
        </label>
      );
    return (
      <label key={f.key}>
        <Label>{label}</Label>
        <div className="flex gap-2">
          <Input value={v ?? ""} type={f.type === "number" ? "number" : "text"} onChange={(e) => set(f.key, f.type === "number" ? +e.target.value : e.target.value)} dir="ltr" placeholder={f.type === "secret" || f.key === "publicKey" ? "auto" : ""} className={f.type === "secret" ? "mono text-[12px]" : ""} />
          {f.key === "sni" && group === "reality" && <SniTest onPick={(d) => onChange({ ...values, sni: d, target: d + ":443" })} />}
        </div>
      </label>
    );
  };
  return (
    <div className="flex flex-col gap-4">
      {basic.map(render)}
      {advanced.length > 0 && (
        <div className="rounded-2xl border border-hair bg-fg/[.02]">
          <button type="button" onClick={() => setAdv(!adv)} className="w-full flex items-center justify-between h-11 px-3.5 text-[13.5px] text-ink2 hover:text-ink">
            {t("advanced")}
            <ChevronDown className={cx("size-4 transition-transform", adv && "rotate-180")} />
          </button>
          {adv && <div className="flex flex-col gap-4 px-3.5 pb-4">{advanced.map(render)}</div>}
        </div>
      )}
    </div>
  );
}

const OWN = "__own__"; // never a real value

/** an on/off parameter, however it was stored */
const isOn = (x: unknown) => x === true || x === "true" || x === 1;

/** A select whose options are suggestions: "Your own…" opens a box for any value. */
function OwnSelect({ field: f, label, value, onChange }: { field: Field; label: string; value: string; onChange: (v: string) => void }) {
  const { t, lang } = useI18n();
  const opts = f.options ?? [];
  const [own, setOwn] = useState(() => value !== "" && !opts.includes(value));
  const names = lang === "fa" ? f.optionLabelsFa : f.optionLabels;
  const hint = lang === "fa" ? f.hintFa : f.hint;
  const pick = (x: string) => {
    setOwn(x === OWN);
    onChange(x === OWN ? "" : x);
  };
  return (
    <div>
      <label>
        <Label>{label}</Label>
        <Select value={own ? OWN : value || opts[0] || ""} onChange={pick}
          options={[...opts.map((o, i) => ({ value: o, label: names?.[i] ?? o })), { value: OWN, label: t("optOwn") }]} />
      </label>
      {own && (
        <>
          <Input className="mt-2 mono text-[13px]" dir="ltr" value={value} onChange={(e) => onChange(e.target.value)} placeholder={f.placeholder} aria-label={label} autoFocus />
          {hint && <p className="mt-1.5 text-[12px] leading-5 text-ink3">{hint}</p>}
        </>
      )}
    </div>
  );
}

function SniTest({ onPick }: { onPick: (d: string) => void }) {
  const { t, n } = useI18n();
  const [res, setRes] = useState<{ domain: string; ok: boolean; latencyMs: number; error?: string }[] | null>(null);
  const [busy, setBusy] = useState(false);
  const run = () => {
    setBusy(true);
    api<typeof res>("tools/sni", { body: {} }).then(setRes).finally(() => setBusy(false));
  };
  return (
    <div className="relative">
      <Button type="button" loading={busy} onClick={run} icon={<Radar className="size-4" />}>{t("testSni")}</Button>
      {res && (
        <div className="rise absolute z-10 mt-2 [inset-inline-end:0] w-72 max-h-72 overflow-auto rounded-2xl glass-strong p-1.5 shadow-[0_18px_44px_-12px_rgba(0,0,0,.8)]">
          {res.map((r) => (
            <button key={r.domain} type="button" disabled={!r.ok} onClick={() => { onPick(r.domain); setRes(null); }}
              className="w-full flex items-center gap-2 h-10 px-2.5 rounded-xl text-[13px] hover:bg-fg/[.06] disabled:opacity-45">
              <span className={cx("size-2 rounded-full", r.ok ? "bg-online" : "bg-bad")} />
              <span dir="ltr" className="truncate">{r.domain}</span>
              <span className="ms-auto num text-ink3">{r.ok ? `${n(r.latencyMs)}ms` : "✕"}</span>
            </button>
          ))}
        </div>
      )}
    </div>
  );
}

export const _groupColor = groupColor;
