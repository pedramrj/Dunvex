import { useCallback, useEffect, useRef, useState } from "react";
import { api, type IranResult, type IranView } from "./api";

/**
 * "Seen from" the served countries and IP wear (GET /signals), refreshed every
 * minute and every three seconds while a relay runs a round or OONI's data is
 * fetched. `check()` asks the relays (and OONI, when on) for a round now;
 * `save()` changes the schedule, the wear threshold or OONI's use.
 */
export function useIran(enabled = true) {
  const [view, setView] = useState<IranView | null>(null);
  const [asked, setAsked] = useState(0); // when a round was asked for (ms)
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  const alive = useRef(true);
  const askedRef = useRef(0);

  const load = useCallback(() => {
    clearTimeout(timer.current);
    return api<IranView>("signals")
      .then((v) => {
        if (!alive.current) return;
        setView(v);
        // a round asked for takes a few seconds to reach the relays, and up to two minutes to run
        const waiting = Date.now() - askedRef.current < 150_000 && v.relays.some((r) => r.online && r.at * 1000 < askedRef.current);
        timer.current = setTimeout(load, v.relays.some((r) => r.running) || v.ooni?.running || waiting ? 3000 : 60000);
      })
      .catch(() => { if (alive.current) timer.current = setTimeout(load, 60000); });
  }, []);

  useEffect(() => {
    alive.current = true;
    if (enabled) load();
    return () => { alive.current = false; clearTimeout(timer.current); };
  }, [enabled, load]);

  const check = useCallback(() => {
    askedRef.current = Date.now();
    setAsked(askedRef.current);
    return api<IranView>("signals/check", { method: "POST" }).then((v) => { setView(v); load(); });
  }, [load]);
  const save = useCallback((body: SignalsSave) =>
    api<IranView>("signals", { method: "PUT", body }).then((v) => { setView(v); if (v.ooni?.running) load(); }), [load]);
  const resetWear = useCallback((id: number) => api<IranView>(`signals/wear/${id}/reset`, { method: "POST" }).then(setView), []);

  // a round is under way, or asked for and not back yet
  const busy = !!view && (view.relays.some((r) => r.running) || !!view.ooni?.running || view.relays.some((r) => r.online && asked > 0 && r.at * 1000 < asked && Date.now() - asked < 150_000));
  return { view, busy, check, save, resetWear, reload: load };
}

/** What the signals settings take (PUT /signals). */
export interface SignalsSave { every?: number; wearGB?: number; wearDays?: number; ooni?: boolean }

export const isBlocked = (s: IranResult["status"]) => s === "reset" || s === "timeout";

/** What the relays found for one inbound, over every relay and copy. */
export interface IranSummary {
  state: "ok" | "blocked" | "down";
  since: number; // blocked: since when (the earliest); ok: since when it got through
  stage?: IranResult["stage"];
  relay: string;
  country?: string; // the relay's country
  ms?: number; // the TCP and TLS round trips when it got through
  blocked: number;
  total: number;
}

/** The results by inbound, leaving out relays whose own way out is cut. */
export function iranByInbound(v: IranView | null): Record<number, IranSummary> {
  const out: Record<number, IranSummary> = {};
  if (!v) return out;
  const cut = new Set(v.relays.filter((r) => r.cut).map((r) => r.id));
  for (const r of v.results) {
    if (cut.has(r.relayId) || r.status === "skip") continue;
    const state: IranSummary["state"] = r.status === "ok" ? "ok" : isBlocked(r.status) ? "blocked" : "down";
    const cur = out[r.inboundId];
    const mine: IranSummary = { state, since: r.since, stage: r.stage, relay: r.relay, country: r.country, ms: (r.connectMs ?? 0) + (r.tlsMs ?? 0) || undefined, blocked: state === "blocked" ? 1 : 0, total: 1 };
    if (!cur) { out[r.inboundId] = mine; continue; }
    const rank = { blocked: 2, down: 1, ok: 0 };
    const worse = rank[state] > rank[cur.state] || (state === cur.state && state === "blocked" && r.since < cur.since);
    out[r.inboundId] = { ...(worse ? mine : cur), blocked: cur.blocked + mine.blocked, total: cur.total + 1 };
  }
  return out;
}
