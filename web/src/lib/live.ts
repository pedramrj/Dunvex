import { useEffect, useRef, useState } from "react";
import { api, BASE, type AnalyticsLive, type SystemInfo } from "./api";

/* The live stream: one server-sent-events connection (GET api/live) shared by
   every part of the panel that shows something live. When the stream cannot be
   opened (a proxy that buffers, an old browser) the same events are made by
   polling api/analytics/live every three seconds. Event names and payloads:
   docs/ANALYTICS.md. */

export type LiveType = "hello" | "traffic" | "user.online" | "user.offline" | "node.state" | "sale" | "alert";
export interface TrafficTick {
  t: number;
  up: number;
  down: number;
  online: number;
  devices: number;
  inbounds: Record<string, { up: number; down: number }>;
  nodes: Record<string, { up: number; down: number; online?: boolean }>;
  system: SystemInfo;
}
type Listener = (type: LiveType, data: any, at: number) => void;

const TYPES: LiveType[] = ["hello", "traffic", "user.online", "user.offline", "node.state", "sale", "alert"];
const listeners = new Set<Listener>();
let es: EventSource | null = null;
let poll: number | null = null;
let fails = 0;
let streaming = false;
const emit: Listener = (type, data, at) => listeners.forEach((l) => l(type, data, at));

function startPolling() {
  if (poll !== null) return;
  const tick = () =>
    api<AnalyticsLive>("analytics/live").then((r) => {
      const last = r.live[r.live.length - 1] ?? { t: r.t, up: 0, down: 0 };
      emit("traffic", { t: last.t, up: last.up, down: last.down, online: r.online, devices: r.devices, inbounds: r.inbounds, nodes: r.nodes, system: r.system }, r.t);
    }).catch(() => {});
  tick();
  poll = window.setInterval(tick, 3000);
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
        const e = JSON.parse((ev as MessageEvent).data);
        emit(type, e.data, e.at);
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
    const l: Listener = (t, d, at) => ref.current(t, d, at);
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
 * The live picture for charts, shaped like api/analytics/live: the recent
 * throughput samples (seeded from the server's history, then one per tick),
 * the rates of each protocol and server, online users, devices and the machine.
 */
export function useLive(): AnalyticsLive | null {
  const [snap, setSnap] = useState<AnalyticsLive | null>(null);
  useEffect(() => {
    let alive = true;
    api<AnalyticsLive>("analytics/live").then((r) => alive && setSnap((s) => s ?? r)).catch(() => {});
    return () => { alive = false; };
  }, []);
  useLiveEvents((type, d: TrafficTick) => {
    if (type !== "traffic" || !d) return;
    setSnap((s) => {
      const live = s?.live ?? [];
      const last = live[live.length - 1];
      const next = !last || d.t > last.t ? [...live, { t: d.t, up: d.up, down: d.down }].slice(-360) : live;
      return { t: d.t, live: next, inbounds: d.inbounds ?? {}, nodes: d.nodes ?? {}, online: d.online, devices: d.devices, system: d.system ?? s?.system };
    });
  });
  return snap;
}
