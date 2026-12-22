import { useCallback, useEffect, useState } from "react";
import { api } from "../lib/api";
import { digits } from "../lib/digits";
import { cx } from "../lib/format";
import { useI18n, type Key } from "../lib/i18n";
import { Button, Input, Label, SectionTitle, Select, Toggle, useToast } from "../components/ui";

// Entry networks: a third-party network in front of the server, set up in the
// user's app (internal/server/entries.go). The section on the Protocols page
// turns each network on and sets it up; under each protocol's card, its
// configs through the networks have a switch each.

export type EntryNet = { on: boolean; region?: string; kind?: string; port?: number; link?: string; label?: string; mode?: string; host?: string; inbound?: number };
export type EntryCopy = { id: string; name: string; on: boolean };
/** the Cloudflare Tunnel and Worker: the protocols they can carry and what runs (entrycf.go) */
export type EdgeView = {
  origins?: { id: number; name: string; port: number; quick: boolean; relay: boolean }[];
  origin: string;
  token: boolean;
  tunnel: { host?: string; error?: string; running?: boolean };
  worker: { host?: string };
};
export type Entries = { nets: Record<string, EntryNet>; order: string[]; copies: Record<string, EntryCopy[]>; devices: Record<string, number>; edge?: EdgeView };

export function useEntries() {
  const toast = useToast();
  const [data, setData] = useState<Entries | null>(null);
  const load = useCallback(() => api<Entries>("entries").then(setData).catch((e) => toast(e.message, "error")), [toast]);
  useEffect(() => { load(); }, [load]);
  const setOff = useCallback(async (inbound: number, off: string[]) => {
    const r = await api<{ copies: EntryCopy[] }>(`inbounds/${inbound}/entries`, { method: "PUT", body: { off } });
    setData((d) => d && { ...d, copies: { ...d.copies, [inbound]: r.copies ?? [] } });
  }, []);
  return { data, setData, load, setOff };
}

type EntriesState = ReturnType<typeof useEntries>;

const localPorts: { port: number; label: string }[] = [
  { port: 8086, label: "Oblivion Desktop" },
  { port: 9150, label: "Tor Browser" },
  { port: 9050, label: "Orbot" },
];

export function EntryNetworksSection({ entries }: { entries: EntriesState }) {
  const { t, n } = useI18n();
  const toast = useToast();
  const [nets, setNets] = useState<Record<string, EntryNet>>({});
  const [busy, setBusy] = useState(false);
  useEffect(() => { if (entries.data) setNets(entries.data.nets); }, [entries.data]);
  if (!entries.data) return null;
  const { order, copies, devices, edge } = entries.data;
  const origins = edge?.origins ?? [];
  const configs = (id: string) => Object.values(copies).reduce((sum, l) => sum + l.filter((c) => c.id === id && c.on).length, 0);
  const set = (id: string, patch: Partial<EntryNet>) => setNets((m) => ({ ...m, [id]: { ...(m[id] ?? { on: false }), ...patch } }));
  const dirty = JSON.stringify(nets) !== JSON.stringify(entries.data.nets);
  const save = async () => {
    setBusy(true);
    try {
      entries.setData(await api<Entries>("entries", { method: "PUT", body: { nets } }));
      toast(t("enSaved"));
    } catch (e) {
      toast((e as Error).message, "error");
    } finally {
      setBusy(false);
    }
  };
  const warpDevices = (devices?.wireguard ?? 0) + (devices?.masque ?? 0);
  return (
    <section>
      <SectionTitle color="var(--color-primary)">{t("enTitle")}</SectionTitle>
      <p className="text-[13px] text-ink3 leading-relaxed max-w-4xl -mt-1 mb-4">{t("enSub")}</p>
      <div className="stagger grid sm:grid-cols-2 xl:grid-cols-3 gap-4">
        {order.map((id) => {
          const net = nets[id] ?? { on: false };
          return (
            <article key={id} className={cx("rack-mod border border-hair2 rounded-[14px] p-4 flex flex-col gap-3", !net.on && "opacity-85")}>
              <div className="flex items-start justify-between gap-3">
                <div className="min-w-0">
                  <div className="flex items-center gap-2"><span className={cx("led", net.on && "on")} /><span className="font-semibold">{t(("enName_" + id) as Key)}</span></div>
                  {net.on && entries.data!.nets[id]?.on && <div className="text-[12px] text-ink3 mt-0.5"><span className="num">{n(configs(id))}</span> {t("enConfigs")}</div>}
                </div>
                <Toggle checked={!!net.on} onChange={(v) => set(id, { on: v })} />
              </div>
              <p className="text-[12.5px] text-ink2 leading-relaxed">{t(("enDesc_" + id) as Key)}</p>
              <div className="text-[12px] leading-relaxed"><span className="text-ink3">{t("enOpensIn")}: </span><bdi>{t(("enApps_" + id) as Key)}</bdi></div>
              {net.on && id === "psiphon" && (
                <div>
                  <Label hint={t("enRegionHint")}>{t("enRegion")}</Label>
                  <Input dir="ltr" className="w-24" maxLength={2} placeholder="DE" value={net.region ?? ""} onChange={(e) => set(id, { region: e.target.value.replace(/[^a-z]/gi, "").toUpperCase() })} />
                </div>
              )}
              {net.on && id === "local" && (
                <div className="flex flex-col gap-3">
                  <div className="grid grid-cols-2 gap-3">
                    <div>
                      <Label>{t("enKind")}</Label>
                      <Select value={net.kind || "socks"} onChange={(v) => set(id, { kind: v })} options={[{ value: "socks", label: "SOCKS5" }, { value: "http", label: "HTTP" }]} />
                    </div>
                    <div>
                      <Label>{t("enPort")}</Label>
                      <Input dir="ltr" inputMode="numeric" className="num" value={net.port ? String(net.port) : ""} placeholder="8086"
                        onChange={(e) => set(id, { port: Number(digits(e.target.value, 5)) || 0, kind: net.kind || "socks" })} />
                    </div>
                  </div>
                  <div className="flex flex-wrap gap-1.5">
                    {localPorts.map((p) => (
                      <button key={p.port} type="button" onClick={() => set(id, { port: p.port, kind: "socks" })}
                        className={cx("px-2 py-0.5 rounded-full border text-[11.5px]", net.port === p.port ? "border-primary/50 bg-primary/10" : "border-hair2 text-ink3 hover:text-ink")} dir="ltr">
                        {p.label} <span className="num">{p.port}</span>
                      </button>
                    ))}
                  </div>
                  <p className="text-[11.5px] text-ink3 -mt-1">{t("enPortHint")}</p>
                  <div>
                    <Label hint={t("enLabelHint")}>{t("enLabel")}</Label>
                    <Input value={net.label ?? ""} maxLength={40} onChange={(e) => set(id, { label: e.target.value })} />
                  </div>
                </div>
              )}
              {net.on && id === "tunnel" && (
                <div className="flex flex-col gap-3">
                  <div>
                    <Label>{t("enTunnelMode")}</Label>
                    <Select value={net.mode || "quick"} onChange={(v) => set(id, { mode: v })} options={[{ value: "quick", label: t("enTunnelQuick") }, { value: "named", label: t("enTunnelNamed") }]} />
                  </div>
                  {net.mode === "named" ? (
                    <div>
                      <Label hint={t("enTunnelHostHint")}>{t("enTunnelHost")}</Label>
                      <Input dir="ltr" className="font-mono text-[12px]" placeholder="tunnel.example.com" value={net.host ?? ""} onChange={(e) => set(id, { host: e.target.value.trim().toLowerCase() })} />
                    </div>
                  ) : (
                    <div>
                      <Label>{t("enTunnelProto")}</Label>
                      <Select value={String(net.inbound ?? 0)} onChange={(v) => set(id, { inbound: Number(v) || undefined })}
                        options={[{ value: "0", label: t("enTunnelFirst") }, ...origins.filter((o) => o.quick).map((o) => ({ value: String(o.id), label: o.name + " · " + o.port }))]} />
                    </div>
                  )}
                  <EdgeState saved={entries.data!.nets[id]?.on} host={edge?.tunnel.host} running={edge?.tunnel.running} error={edge?.tunnel.error}
                    notes={[net.mode === "named" && !edge?.token && t("enEdgeNoToken"), !origins.length && t("enEdgeNoProto")]} />
                </div>
              )}
              {net.on && id === "worker" && (
                <div className="flex flex-col gap-3">
                  <div>
                    <Label hint={t("enWorkerHostHint")}>{t("enWorkerHost")}</Label>
                    <Input dir="ltr" className="font-mono text-[12px]" placeholder="relay.example.com" value={net.host ?? ""} onChange={(e) => set(id, { host: e.target.value.trim().toLowerCase() })} />
                  </div>
                  <EdgeState saved={entries.data!.nets[id]?.on} host={edge?.worker.host}
                    notes={[!edge?.token && t("enEdgeNoToken"), !edge?.origin && t("enWorkerNoOrigin"), !!edge?.origin && !origins.some((o) => o.relay) && t("enWorkerNoProto")]} />
                </div>
              )}
              {net.on && id === "custom" && (
                <div className="flex flex-col gap-3">
                  <div>
                    <Label>{t("enLink")}</Label>
                    <Input dir="ltr" className="font-mono text-[12px]" placeholder="vless://… · socks://host:1080" value={net.link ?? ""} onChange={(e) => set(id, { link: e.target.value.trim() })} />
                  </div>
                  <div>
                    <Label hint={t("enLabelHint")}>{t("enLabel")}</Label>
                    <Input value={net.label ?? ""} maxLength={40} onChange={(e) => set(id, { label: e.target.value })} />
                  </div>
                </div>
              )}
            </article>
          );
        })}
      </div>
      <div className="mt-4 flex flex-wrap items-start justify-between gap-3">
        <div className="text-[12px] text-ink3 leading-relaxed max-w-3xl">
          <p>{t("enConfigsHint")}</p>
          <p>{t("enLimitNote")}{warpDevices > 0 && <> {t("enDevices")}: <span className="num">{n(warpDevices)}</span>.</>}</p>
        </div>
        <Button variant="primary" loading={busy} disabled={!dirty || busy} onClick={save}>{t("enSave")}</Button>
      </div>
    </section>
  );
}

/** where the tunnel's or the Worker's configs go, once saved, and what stops them */
function EdgeState({ saved, host, running, error, notes }: { saved?: boolean; host?: string; running?: boolean; error?: string; notes: (string | false)[] }) {
  const { t } = useI18n();
  const shown = notes.filter(Boolean) as string[];
  return (
    <div className="text-[12px] leading-relaxed flex flex-col gap-1">
      {saved && (host ? (
        <div className="flex items-center gap-2 min-w-0">
          {running !== undefined && <span className={cx("led", running && "on")} />}
          <span className="text-ink3 shrink-0">{t("enEdgeAddr")}:</span>
          <bdi dir="ltr" className="font-mono truncate sensitive">{host}</bdi>
        </div>
      ) : !error && !shown.length && <div className="text-ink3">{t("enEdgeWaiting")}</div>)}
      {saved && error && <div className="text-bad/90" dir="auto">{error}</div>}
      {shown.map((n) => <div key={n} className="text-warn">{n}</div>)}
    </div>
  );
}

/** a protocol's configs through the entry networks, each with its switch */
export function EntryCopies({ inbound, entries }: { inbound: number; entries: EntriesState }) {
  const { t } = useI18n();
  const toast = useToast();
  const list = entries.data?.copies[inbound];
  if (!list?.length) return null;
  const flip = (id: string) => {
    const off = list.filter((c) => (c.id === id ? c.on : !c.on)).map((c) => c.id);
    entries.setOff(inbound, off).catch((e) => toast(e.message, "error"));
  };
  return (
    <div className="flex flex-wrap items-center gap-1.5 text-[11.5px]">
      <span className="text-ink3">{t("enCopies")}:</span>
      {list.map((c) => (
        <button key={c.id} type="button" onClick={() => flip(c.id)} aria-pressed={c.on} title={c.on ? c.name : c.name + " · " + t("enCopyOff")} dir="ltr"
          className={cx("px-2 py-0.5 rounded-full border transition-colors", c.on ? "border-primary/40 bg-primary/10 text-ink" : "border-hair2 text-ink3 line-through")}>
          {c.name}
        </button>
      ))}
    </div>
  );
}
