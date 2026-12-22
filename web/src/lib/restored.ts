// A restore replaces the accounts and the sessions too. If the restored panel does
// not know this browser, its sign-in page has to say why it is there, and whose
// password it wants: this note tells it, for this tab and only for a while.
const KEY = "dvx-restored";
const FRESH = 15 * 60_000;

/** to: the moment the database goes back to (Unix seconds); 0: a backup is restored. */
export const noteRestore = (to = 0) => {
  try { sessionStorage.setItem(KEY, JSON.stringify({ at: Date.now(), to })); } catch { /* storage blocked */ }
};
export const forgetRestore = () => {
  try { sessionStorage.removeItem(KEY); } catch { /* storage blocked */ }
};
export const justRestored = (): { to: number } | null => {
  try {
    const n = JSON.parse(sessionStorage.getItem(KEY) ?? "null");
    return n && Date.now() - n.at < FRESH ? { to: n.to } : null;
  } catch { return null; }
};
