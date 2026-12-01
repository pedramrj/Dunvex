import { useEffect, useRef, useState } from "react";
import { api, BASE, type AnalyticsLive, type SystemInfo } from "./api";

/* The live stream: one server-sent-events connection (GET api/live) shared by
   every part of the panel that shows something live. When the stream cannot be
   opened (a proxy that buffers, an old browser) traffic ticks are made by
   polling api/analytics/live every five seconds. Event names and payloads are
   the contract in docs/ANALYTICS.md. */

export type LiveType = "hello" | "traffic.tick" | "user.online" | "user.offline" | "node.state" | "sale" | "alert" | "health" | "filter.hit";

/** A "traffic.tick": bytes moved in the tick (about 5 s); the extra fields are there for owners and admins. */
export interface TrafficTick {
  t: number;
  up: number;
  down: number;
  online: number;
  nodes?: { id: number; up: number; down: number; online?: boolean }[];
  secs?: number;
  devices?: number;
  inbounds?: { id: number; up: number; down: number }[];
  system?: SystemInfo;
}
type Listener = (type: LiveType, data: any) => void;

const TYPES: LiveType[] = ["hello", "traffic.tick", "user.online", "user.offline", "node.state", "sale", "alert", "health", "filter.hit"];
const listeners = new Set<Listener>();
let es: EventSource | null = null;
let poll: number | null = null;
let fails = 0;
let streaming = false;
const emit: Listener = (type, data) => listeners.forEach((l) => l(type, data));

function startPolling() {
  if (poll !== null) return;
  const tick = () =>
    api<AnalyticsLive>("analytics/live").then((r) => {
      const last = r.live[r.live.length - 1] ?? { t: r.t, up: 0, down: 0 };
      const secs = 5;
      const tick: TrafficTick = {
        t: last.t, up: last.up * secs, down: last.down * secs, online: r.online, secs, devices: r.devices, system: r.system,
        nodes: [{ id: 0, up: last.up * secs, down: last.down * secs, online: true }, ...Object.entries(r.nodes).map(([id, n]) => ({ id: Number(id), up: n.up * secs, down: n.down * secs }))],
        inbounds: Object.entries(r.inbounds).map(([id, n]) => ({ id: Number(id), up: n.up * secs, down: n.down * secs })),
      };
      emit("traffic.tick", tick);
    }).catch(() => {});
  tick();
  poll = window.setInterval(tick, 5000);
}

function stopPolling() {
  if (poll !== null) window.clearInterval(poll);
  poll = null;
}

function connect() {
  if (es || typeof EventSource === "undefined") {
    if (!es) startPolling();
    return;
  }
  es = new EventSource(BASE + "live", { withCredentials: true });
  for (const type of TYPES) {
    es.addEventListener(type, (ev) => {
      try {
        emit(type, JSON.parse((ev as MessageEvent).data));
      } catch {}
    });
  }
  es.onopen = () => { fails = 0; streaming = true; stopPolling(); };
  es.onerror = () => {
    streaming = false;
    // the browser retries by itself; after a few failures in a row, poll instead
    if (++fails >= 3) {
      es?.close();
      es = null;
      startPolling();
      window.setTimeout(() => { if (listeners.size) { fails = 0; connect(); } }, 60000);
    }
  };
}

function disconnect() {
  es?.close();
  es = null;
  streaming = false;
  stopPolling();
}

/** Listens to the live stream while the component is on screen. */
export function useLiveEvents(fn: Listener) {
  const ref = useRef(fn);
  ref.current = fn;
  useEffect(() => {
    const l: Listener = (t, d) => ref.current(t, d);
    listeners.add(l);
    connect();
    return () => {
      listeners.delete(l);
      if (listeners.size === 0) disconnect();
    };
  }, []);
}

/** Whether the live stream (not the polling fallback) is open. */
export const liveStreaming = () => streaming;

/**
 * The live picture for charts, shaped like api/analytics/live (rates in bytes
 * a second): the recent throughput samples (seeded from the server's history,
 * then one per tick), each protocol's and server's rate, online users, devices
 * and the machine.
 */
export function useLive(): AnalyticsLive | null {
  const [snap, setSnap] = useState<AnalyticsLive | null>(null);
  useEffect(() => {
    let alive = true;
    api<AnalyticsLive>("analytics/live").then((r) => alive && setSnap((s) => s ?? r)).catch(() => {});
    return () => { alive = false; };
  }, []);
  useLiveEvents((type, d: TrafficTick) => {
    if (type !== "traffic.tick" || !d) return;
    const secs = d.secs && d.secs > 0 ? d.secs : 5;
    const rate = (b: number) => Math.round(b / secs);
    setSnap((s) => {
      const live = s?.live ?? [];
      const last = live[live.length - 1];
      const next = !last || d.t > last.t ? [...live, { t: d.t, up: rate(d.up), down: rate(d.down) }].slice(-360) : live;
      const inbounds = d.inbounds ? Object.fromEntries(d.inbounds.map((x) => [String(x.id), { up: rate(x.up), down: rate(x.down) }])) : s?.inbounds ?? {};
      const nodes = d.nodes ? Object.fromEntries(d.nodes.filter((x) => x.id !== 0).map((x) => [String(x.id), { up: rate(x.up), down: rate(x.down) }])) : s?.nodes ?? {};
      return { t: d.t, live: next, inbounds, nodes, online: d.online, devices: d.devices ?? s?.devices ?? 0, system: d.system ?? s?.system! };
    });
  });
  return snap;
}
