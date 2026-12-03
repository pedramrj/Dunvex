// The live scene's shared state: what is selected (one thing, lit in every
// view at once: the map, the globe, the equipment rack, the quality table,
// the traffic split and the event strip) and the data every view reads,
// polled while the page is visible.
import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from "react";
import { api, type HealthReport, type IranView, type NodeView, type Operators, type Overview, type UserMap } from "../../lib/api";

/** What is selected: "s:<id>" a server (0 is this one), "u:<id>" a user,
 *  "op:<asn>" a network, or a place's key; null for nothing. */
export type Sel = string | null;

/** A server or relay as the scene shows it. */
export interface Machine {
  id: number;
  name: string;
  role: "server" | "relay";
  target?: number; // a relay's server
  online: boolean;
  city?: string;
  cc?: string;
  cpu?: number; // percent
  mem?: number;
  disk?: number;
  memUsed?: number;
  memTotal?: number;
  diskUsed?: number;
  diskTotal?: number;
  up: number; // bytes a second, now
  down: number;
  uptime?: number;
  seen?: number;
  inbounds?: number;
  tcp?: number;
  udp?: number;
}

/** The replay: the kept hours, the one shown (null: live) and whether it plays on. */
export interface Replay {
  points: { t: number; users: number; devices: number }[];
  days: number;
  at: number | null;
  playing: boolean;
  seek: (t: number | null) => void;
  play: (on: boolean) => void;
}

interface Scene {
  d: Overview;
  admin: boolean;
  /** the map every view draws: the live one, or the replayed hour's */
  map: UserMap | null;
  live: UserMap | null;
  replay: Replay;
  nodes: NodeView[] | null;
  iran: IranView | null;
  health: HealthReport | null;
  ops: Operators | null;
  machines: Machine[];
  sel: Sel;
  select: (s: Sel) => void;
}

const Ctx = createContext<Scene | null>(null);

export function useScene(): Scene {
  const c = useContext(Ctx);
  if (!c) throw new Error("useScene outside SceneProvider");
  return c;
}

/** A GET endpoint, polled every `every` ms while the page is visible (null path: not at all). */
export function usePoll<T>(path: string | null, every: number): T | null {
  const [v, setV] = useState<T | null>(null);
  useEffect(() => {
    if (!path) return;
    let alive = true;
    const load = () => { if (!document.hidden) api<T>(path).then((r) => alive && setV(r)).catch(() => {}); };
    load();
    const id = window.setInterval(load, every);
    const vis = () => { if (!document.hidden) load(); };
    document.addEventListener("visibilitychange", vis);
    return () => { alive = false; clearInterval(id); document.removeEventListener("visibilitychange", vis); };
  }, [path, every]);
  return v;
}

const SEL_KEY = "dvx-scene-sel";

/** The owner's name for this server; else the panel's own name, which reads
 * better than a provider's host name (vm-x7f3…). */
export function serverName(d: Overview): string {
  if (d.serverName) return d.serverName;
  const host = typeof location !== "undefined" ? location.hostname : "";
  return (host && host !== "localhost" && !/^[\d.:[\]]+$/.test(host) ? host : "") || d.system.hostname || d.system.publicIp || "Dunvex";
}

export function machinesOf(d: Overview, nodes: NodeView[] | null, map: UserMap | null): Machine[] {
  const where = new Map((map?.servers ?? []).map((s) => [s.id, s]));
  const pct = (a?: number, b?: number) => (a != null && b ? (a / b) * 100 : undefined);
  const sys = d.system, last = d.live[d.live.length - 1] ?? { up: 0, down: 0 }, me = where.get(0);
  const out: Machine[] = [{
    id: 0, name: me?.name || serverName(d), role: "server", online: true, city: me?.place?.city, cc: me?.place?.cc || d.serverCC,
    cpu: sys.cpu, mem: pct(sys.memUsed, sys.memTotal), disk: pct(sys.diskUsed, sys.diskTotal),
    memUsed: sys.memUsed, memTotal: sys.memTotal, diskUsed: sys.diskUsed, diskTotal: sys.diskTotal,
    up: last.up, down: last.down, uptime: sys.uptime, inbounds: d.inboundsOn, tcp: sys.tcp, udp: sys.udp,
  }];
  if (nodes) {
    for (const n of nodes) {
      if (!n.enabled) continue;
      const st = n.status, p = where.get(n.id);
      out.push({
        id: n.id, name: n.name, role: n.role, target: n.role === "relay" ? n.relayTarget : undefined, online: n.online,
        city: p?.place?.city, cc: p?.place?.cc || n.cc,
        cpu: st?.cpu, mem: pct(st?.memUsed, st?.memTotal), disk: pct(st?.diskUsed, st?.diskTotal),
        memUsed: st?.memUsed, memTotal: st?.memTotal, diskUsed: st?.diskUsed, diskTotal: st?.diskTotal,
        up: n.rateUp, down: n.rateDown, uptime: st?.uptime, seen: n.lastSeen, inbounds: n.inbounds,
      });
    }
  } else if (map) {
    // without the servers list (not an admin) the map still says where each one is
    for (const s of map.servers) {
      if (s.id === 0) continue;
      out.push({ id: s.id, name: s.name, role: s.role === "relay" ? "relay" : "server", target: s.target, online: s.online, city: s.place?.city, cc: s.place?.cc, up: 0, down: 0 });
    }
  }
  return out;
}

function useReplay(admin: boolean) {
  const list = usePoll<{ days: number; points: Replay["points"] }>(admin ? "network/replay" : null, 300000);
  const [at, setAt] = useState<number | null>(null);
  const [playing, setPlaying] = useState(false);
  const [pic, setPic] = useState<UserMap | null>(null);
  const cache = useMemo(() => new Map<number, UserMap>(), []);
  const points = useMemo(() => list?.points ?? [], [list]);
  useEffect(() => {
    if (at == null) { setPic(null); return; }
    const hit = cache.get(at);
    if (hit) { setPic(hit); return; }
    let alive = true;
    api<UserMap>("network/replay/" + at).then((m) => { cache.set(at, m); if (alive) setPic(m); }).catch(() => {});
    return () => { alive = false; };
  }, [at, cache]);
  // playing steps an hour every 1.2 s and stops at the last
  useEffect(() => {
    if (!playing) return;
    const id = window.setInterval(() => {
      setAt((cur) => {
        const i = points.findIndex((p) => p.t === cur);
        if (i < 0 || i >= points.length - 1) { setPlaying(false); return cur; }
        return points[i + 1].t;
      });
    }, 1200);
    return () => clearInterval(id);
  }, [playing, points]);
  const seek = useCallback((t: number | null) => { setAt(t); if (t == null) setPlaying(false); }, []);
  const play = useCallback((on: boolean) => {
    if (on) setAt((cur) => (cur == null || cur === points[points.length - 1]?.t ? points[0]?.t ?? null : cur));
    setPlaying(on && points.length > 1);
  }, [points]);
  return { replay: { points, days: list?.days ?? 0, at, playing, seek, play } as Replay, pic };
}

export function SceneProvider({ d, admin, children }: { d: Overview; admin: boolean; children: ReactNode }) {
  const live = usePoll<UserMap>("network/users", 15000);
  const { replay, pic } = useReplay(admin);
  const map = replay.at != null && pic ? pic : live;
  const nodes = usePoll<NodeView[]>(admin ? "nodes" : null, 10000);
  const iran = usePoll<IranView>(admin ? "iran" : null, 60000);
  const health = usePoll<HealthReport>(admin ? "health" : null, 60000);
  const ops = usePoll<Operators>("network/operators", 120000);
  // the selection outlives a view switch and a trip to mission control (this tab only)
  const [sel, setSel] = useState<Sel>(() => {
    try { return sessionStorage.getItem(SEL_KEY); } catch { return null; }
  });
  const select = useCallback((s: Sel) => {
    setSel(s);
    try { if (s) sessionStorage.setItem(SEL_KEY, s); else sessionStorage.removeItem(SEL_KEY); } catch { /* storage blocked */ }
  }, []);
  const machines = useMemo(() => {
    const list = machinesOf(d, nodes, map);
    // a replayed hour: each server's light as it was then
    if (replay.at != null && pic) {
      const was = new Map(pic.servers.map((s) => [s.id, s.online]));
      return list.filter((m) => was.has(m.id)).map((m) => ({ ...m, online: was.get(m.id) ?? m.online }));
    }
    return list;
  }, [d, nodes, map, replay.at, pic]);
  const value = useMemo(() => ({ d, admin, map, live, replay, nodes, iran, health, ops, machines, sel, select }), [d, admin, map, live, replay, nodes, iran, health, ops, machines, sel, select]);
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}

/** The selected server's id, when a server is selected. */
export const selServer = (sel: Sel) => (sel?.startsWith("s:") ? +sel.slice(2) : null);
