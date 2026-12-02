import { lazy, Suspense, useEffect, useState } from "react";
import { Monitor, Network, Sparkles, X } from "lucide-react";
import { api, type Overview } from "../lib/api";
import { duration } from "../lib/format";
import { useI18n, type Key } from "../lib/i18n";
import { usePrefs, type MissionPreset } from "../lib/prefs";
import { cx } from "../lib/format";
import { Logo } from "../components/Logo";
import { navigate } from "../App";

// the scene, its map and globe load with mission control, not with the panel
const MissionScene = lazy(() => import("../components/scene/MissionScene"));

const presets: [MissionPreset, Key, typeof Network][] = [["network", "mpNetwork", Network], ["daily", "mpDaily", Monitor], ["show", "mpShow", Sparkles]];

/** Full-screen monitoring for a large display, in three layouts. Esc returns to the panel. */
export function MissionControl() {
  const { t, lang } = useI18n();
  const { prefs, set } = usePrefs();
  const [d, setD] = useState<Overview | null>(null);
  const [now, setNow] = useState(new Date());
  const preset = prefs.mission ?? "network";
  useEffect(() => {
    let alive = true;
    const load = () => { if (!document.hidden) api<Overview>("overview?days=1").then((r) => alive && setD(r)).catch(() => {}); };
    load();
    const id = setInterval(load, 3000);
    const c = setInterval(() => setNow(new Date()), 1000);
    const esc = (e: KeyboardEvent) => e.key === "Escape" && navigate("overview");
    window.addEventListener("keydown", esc);
    return () => { alive = false; clearInterval(id); clearInterval(c); window.removeEventListener("keydown", esc); };
  }, []);
  const clock = new Intl.DateTimeFormat(lang === "fa" ? "fa-IR" : "en-GB", { hour: "2-digit", minute: "2-digit", second: "2-digit" }).format(now);
  const day = new Intl.DateTimeFormat(lang === "fa" ? "fa-IR-u-ca-persian" : "en-GB", { weekday: "long", day: "numeric", month: "long" }).format(now);
  return (
    <div className="relative min-h-dvh bg-ground">
      <div className="relative z-[1] p-5 lg:p-7 flex flex-col gap-5 min-h-dvh">
        <header className="flex flex-wrap items-center gap-x-5 gap-y-3">
          <Logo part="emblem" height={38} />
          <div className="min-w-0">
            <h1 className="lux-title !text-[22px] leading-tight">{t("missionControl")}</h1>
            <div className="text-[13px] text-ink3 mt-0.5">{d ? `${t("uptime")} ${duration(d.system.uptime, lang)}` : "…"}</div>
          </div>
          <div className="seg" role="tablist" aria-label={t("mpLayout")}>
            {presets.map(([id, key, Icon]) => (
              <button key={id} role="tab" aria-selected={preset === id} className={cx(preset === id && "on")} onClick={() => set("mission", id)}><Icon className="size-3.5" />{t(key)}</button>
            ))}
          </div>
          <div className="ms-auto text-end">
            <div className="lux-figure !text-[34px] leading-none num">{clock}</div>
            <div className="text-[13px] text-ink3 mt-1">{day}</div>
          </div>
          <button onClick={() => navigate("overview")} className="grid place-items-center size-11 rounded-xl glass-strong" aria-label={t("mpExit")} title={t("mpExitHint")}><X className="size-5" /></button>
        </header>
        {!d ? <div className="shimmer rounded-3xl flex-1" /> : (
          <Suspense fallback={<div className="shimmer rounded-3xl flex-1" />}>
            <MissionScene d={d} preset={preset} />
          </Suspense>
        )}
      </div>
    </div>
  );
}
