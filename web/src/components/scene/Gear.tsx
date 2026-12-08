// The equipment rack: every server and relay as a unit, the main server at
// the top, each relay hung under the server it carries traffic to on a trunk
// in that server's colour (moving while traffic flows). A unit shows its
// light, processor, memory and disk as segment meters, and its traffic now.
// Selecting a unit selects that server everywhere on the scene.
import { useMemo, type CSSProperties } from "react";
import { ArrowDown, ArrowUp } from "lucide-react";
import { cx, regionName, speed } from "../../lib/format";
import { useI18n } from "../../lib/i18n";
import { isRTL } from "../../lib/langs";
import { usePrefs } from "../../lib/prefs";
import { Cells } from "../Rack";
import { serverColor } from "../Earth";
import { useScene, type Machine } from "./state";
import { Flag } from "../Flag";

function Meter({ label, pct }: { label: string; pct?: number }) {
  const { pc } = useI18n();
  const v = pct ?? 0, c = v >= 90 ? "var(--bad)" : v >= 75 ? "var(--warn)" : "var(--ok)";
  return (
    <span className="gear-meter">
      <span className="ss">{label}</span>
      <Cells lit={pct == null ? 0 : Math.round(v / 10)} n={10} c={c} />
      <span className="num text-[12.5px] text-ink2" style={v >= 75 ? { color: c } : undefined}>{pct == null ? "—" : pc(v, 0)}</span>
    </span>
  );
}

export default function Gear() {
  const { machines, map, sel, select } = useScene();
  const { t, lang, n } = useI18n();
  const light = usePrefs().resolvedTheme === "light";
  const servers = map?.servers ?? [];
  // servers first (the main one on top), each followed by the relays in front of it
  const order = useMemo(() => {
    const out: { m: Machine; relay: boolean }[] = [];
    const relays = machines.filter((m) => m.role === "relay");
    for (const s of machines.filter((m) => m.role !== "relay")) {
      out.push({ m: s, relay: false });
      for (const r of relays) if ((r.target ?? 0) === s.id) out.push({ m: r, relay: true });
    }
    for (const r of relays) if (!out.some((o) => o.m.id === r.id)) out.push({ m: r, relay: true });
    return out;
  }, [machines]);
  const nameOf = (id: number) => machines.find((m) => m.id === id)?.name ?? "";
  return (
    <div className="gear" style={{ "--metal": "url(brand/plate-brushed.jpg)" } as CSSProperties}>
      <p className="gear-sub">{t("gearSub")}</p>
      <ul className="gear-rack">
        {order.map(({ m, relay }) => {
          const on = sel === "s:" + m.id, live = m.online && m.up + m.down > 2048;
          const color = serverColor(servers, relay ? m.target ?? 0 : m.id, light);
          // the place as a reader writes it: Persian from the country in, English from the city out
          const region = m.cc ? regionName(m.cc, lang) : "";
          const where = (isRTL(lang) ? [region, m.city] : [m.city, region]).filter(Boolean).join(" · ");
          const role = m.id === 0 ? t("gearDirect") : relay ? t("gearTrunk").replace("{name}", nameOf(m.target ?? 0)) : t("rsServer");
          return (
            <li key={m.id} className={cx("gear-slot", relay && "is-relay", relay && live && "is-flow")} style={{ "--c": color } as CSSProperties}>
              <button className={cx("gear-unit", on && "on", !m.online && "off")} onClick={() => select(on ? null : "s:" + m.id)} aria-pressed={on}>
                <span className="gear-id">
                  <span className="flex items-center gap-2 min-w-0"><span className={cx("led shrink-0", !m.online ? "rd" : live ? "on live" : "on")} /><Flag cc={m.cc} className="me-0" /><b className="truncate" dir="auto">{m.name}</b>{relay && <span className="ss shrink-0">RELAY</span>}</span>
                  <span className="gear-meta"><bdi>{role}</bdi></span>
                  {where && <span className="gear-meta"><bdi>{where}</bdi></span>}
                </span>
                <span className="gear-meters">
                  <Meter label="CPU" pct={m.online ? m.cpu : undefined} />
                  <Meter label="MEM" pct={m.online ? m.mem : undefined} />
                  <Meter label="DISK" pct={m.online ? m.disk : undefined} />
                </span>
                <span className="gear-io">
                  <span className="inline-flex items-center gap-1.5"><ArrowDown className="size-3.5 text-primary2" /><b className="num font-semibold">{speed(m.down, lang)}</b></span>
                  <span className="inline-flex items-center gap-1.5"><ArrowUp className="size-3.5 text-cyan" /><b className="num font-semibold">{speed(m.up, lang)}</b></span>
                  {m.inbounds != null && <span className="text-[12.5px] text-ink3">{t("rsProtos").replace("{n}", n(m.inbounds))}</span>}
                </span>
              </button>
            </li>
          );
        })}
      </ul>
    </div>
  );
}
