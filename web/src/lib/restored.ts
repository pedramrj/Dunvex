// A restore replaces the accounts and the sessions too. If the restored panel does
// not know this browser, its sign-in page has to say why it is there, and whose
// password it wants: this note tells it, for this tab and only for a while.
const KEY = "dvx-restored";
const FRESH = 15 * 60_000;

export const noteRestore = () => {
  try { sessionStorage.setItem(KEY, String(Date.now())); } catch { /* storage blocked */ }
};
export const forgetRestore = () => {
  try { sessionStorage.removeItem(KEY); } catch { /* storage blocked */ }
};
export const justRestored = () => {
  try { return Date.now() - Number(sessionStorage.getItem(KEY)) < FRESH; } catch { return false; }
};
