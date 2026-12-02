// Mission control's three layouts of the live scene for a big screen, each
// filling one screen: the network (the stage as large as the screen allows,
// resources and quality beside it), the day's work (traffic and events,
// servers, quality and the heaviest users in one row), and a showcase (the
// globe across the screen with the readouts, every secret blurred while it
// is on).
import { useEffect } from "react";
import type { Overview } from "../../lib/api";
import type { MissionPreset } from "../../lib/prefs";
import { bytes } from "../../lib/format";
import { useI18n } from "../../lib/i18n";
import { Avatar, Meter } from "../ui";
import { SceneProvider } from "./state";
import { EventStrip, KpiRail, LivePanel, Quality, Resources, Stage } from "./Scene";

function TopToday({ d, count = 6 }: { d: Overview; count?: number }) {
  const { t, lang, n } = useI18n();
  const top = d.top.slice(0, count);
  return (
    <section className="mach rounded-[16px] p-4 min-w-0" aria-label={t("topUsers")}>
      <h3 className="text-[15px] font-semibold mb-3">{t("topUsers")} <span className="text-ink3 font-normal text-[13px]">· {t("r30d")}</span></h3>
      <ol className="flex flex-col gap-3">
        {top.map((u, i) => (
          <li key={u.id}>
            <div className="flex items-center gap-3 text-[13.5px]">
              <span className="w-4 text-ink3 num text-[13px]">{n(i + 1)}</span>
              <Avatar name={u.name} size={28} />
              <span className="truncate font-medium" dir="ltr">{u.name}</span>
              <span className="ms-auto num text-ink2 text-[13px]">{bytes(u.bytes, lang)}</span>
            </div>
            <Meter value={u.bytes} max={top[0].bytes} className="ms-[52px] mt-1.5" plain height={4} />
          </li>
        ))}
      </ol>
    </section>
  );
}

export default function MissionScene({ d, preset }: { d: Overview; preset: MissionPreset }) {
  // the showcase blurs every secret (links, addresses, codes) while it is on screen
  useEffect(() => {
    if (preset !== "show") return;
    const el = document.documentElement, was = el.dataset.present;
    el.dataset.present = "on";
    return () => { el.dataset.present = was ?? "off"; };
  }, [preset]);
  return (
    <SceneProvider d={d} admin>
      {/* the stage takes the height the rest leaves; traffic and events are the daily layout's */}
      {preset === "network" && (
        <div className="flex-1 min-h-0 flex flex-col gap-4">
          <KpiRail big />
          <div className="scene-grid flex-1">
            <Stage className="scene-stage" height={380} mission={false} />
            <Resources className="scene-res" />
            <Quality className="scene-q" />
          </div>
        </div>
      )}
      {preset === "daily" && (
        <div className="flex-1 min-h-0 flex flex-col gap-4">
          <KpiRail big />
          <div className="flex-1 grid gap-4 lg:grid-cols-2 xl:grid-cols-12">
            <div className="flex flex-col gap-4 min-w-0 lg:col-span-2 xl:col-span-6">
              <LivePanel height={190} />
              <EventStrip className="flex-1" count={8} />
            </div>
            <Resources className="xl:col-span-3" />
            <div className="flex flex-col gap-4 min-w-0 xl:col-span-3">
              <Quality />
              <TopToday d={d} count={4} />
            </div>
          </div>
        </div>
      )}
      {preset === "show" && (
        <div className="flex-1 min-h-0 flex flex-col gap-4">
          <Stage className="flex-1" height={420} mission={false} initial="globe" />
          <KpiRail big />
        </div>
      )}
    </SceneProvider>
  );
}
