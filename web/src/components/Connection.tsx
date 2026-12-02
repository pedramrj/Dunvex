import { useEffect, useState } from "react";
import { RefreshCw, WifiOff } from "lucide-react";
import { api } from "../lib/api";
import { useConnection } from "../lib/conn";
import { ago } from "../lib/format";
import { useI18n } from "../lib/i18n";
import { Button } from "./ui";
import { Logo } from "./Logo";

/** The panel could not be reached when it opened: not a sign-out. It tries
 * again on its own, waiting longer each time (up to half a minute). */
export function Unreachable({ onRetry }: { onRetry: () => void }) {
  const { t, n } = useI18n();
  const [tries, setTries] = useState(0);
  const [left, setLeft] = useState(0);
  useEffect(() => {
    const wait = Math.min(30, 2 ** Math.min(tries + 1, 5));
    setLeft(wait);
    const tick = setInterval(() => setLeft((s) => Math.max(0, s - 1)), 1000);
    const go = setTimeout(() => { onRetry(); setTries((x) => x + 1); }, wait * 1000);
    return () => { clearInterval(tick); clearTimeout(go); };
  }, [tries, onRetry]);
  return (
    <main className="min-h-dvh grid place-items-center px-4">
      <div role="alert" className="glass-strong edge rounded-[22px] max-w-md w-full p-7 flex flex-col items-center text-center gap-4">
        <Logo height={40} />
        <span className="grid place-items-center size-11 rounded-xl bg-warn/[.12] border border-warn/30 text-warn"><WifiOff className="size-5" /></span>
        <h1 className="text-[18px] font-semibold">{t("connDownTitle")}</h1>
        <p className="text-ink2 text-[14px] leading-7">{t("connDownBody")}</p>
        <p className="text-ink3 text-[12.5px]" aria-live="polite">{t("connRetryIn").replace("{n}", n(left))}</p>
        <Button variant="primary" icon={<RefreshCw className="size-4" />} onClick={() => { onRetry(); setTries((x) => x + 1); }}>{t("connRetryNow")}</Button>
      </div>
    </main>
  );
}

/** A bar while the server does not answer: what is on screen is stale, and
 * the panel is reconnecting (its own polls bring it back). */
export function ConnectionBar() {
  const { t, lang } = useI18n();
  const c = useConnection();
  const [, tick] = useState(0);
  useEffect(() => {
    if (!c.down) return;
    const id = setInterval(() => tick((x) => x + 1), 15000); // keeps "… ago" true
    return () => clearInterval(id);
  }, [c.down]);
  if (!c.down) return null;
  return (
    <div role="status" className="sticky top-0 z-30 flex flex-wrap items-center gap-2 px-4 py-2 text-[12.5px] bg-warn/[.14] border-b border-warn/30 text-ink backdrop-blur">
      <WifiOff className="size-4 text-warn shrink-0" aria-hidden />
      <span className="flex-1 min-w-0">{t("connBanner").replace("{ago}", ago(Math.floor(c.lastOk / 1000), lang))}</span>
      <Button size="sm" variant="quiet" icon={<RefreshCw className="size-3.5" />} onClick={() => api("status").catch(() => {})}>{t("connRetry")}</Button>
    </div>
  );
}
