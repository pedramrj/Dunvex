import { useSyncExternalStore } from "react";

/* Whether the panel's server answers. Every API call reports here: a request
   that never got an answer (no network, the server restarting) or a gateway
   error marks the connection down; any real answer marks it up again. A lost
   connection is not a lost session: only a 401 signs the panel out. */

/** The message of a request that got no answer at all (the UI shows it in the reader's language). */
export const NO_ANSWER = "no answer from the panel's server";

export interface Conn {
  down: boolean;
  /** when it went down (ms), 0 while up */
  since: number;
  /** the last moment an answer arrived (ms) */
  lastOk: number;
  error: string;
}

let lastOk = Date.now();
let snap: Conn = { down: false, since: 0, lastOk, error: "" };
const subs = new Set<() => void>();
const notify = () => subs.forEach((f) => f());

export function markOk() {
  lastOk = Date.now();
  if (snap.down) {
    snap = { down: false, since: 0, lastOk, error: "" };
    notify();
  }
}

export function markDown(error: string) {
  if (!snap.down) snap = { down: true, since: Date.now(), lastOk, error };
  else if (snap.error !== error) snap = { ...snap, error };
  else return;
  notify();
}

/** Gateway answers: the panel's server is behind them and did not reply. */
export const unavailable = (status: number) => status === 502 || status === 503 || status === 504;

export function useConnection(): Conn {
  return useSyncExternalStore(
    (f) => { subs.add(f); return () => { subs.delete(f); }; },
    () => snap,
  );
}
