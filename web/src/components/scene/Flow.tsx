// The traffic split: the period's traffic by server, protocol, network or
// country, as one bar of shares and a list. Choosing a branch selects it on
// the scene (a server or a network; protocols and countries light here only).
// Each split is that category's own total: no multi-step path (network →
// relay → server) is drawn, because none is recorded as one.
import { useMemo, useState } from "react";
import type { ARange, AnalyticsData } from "../../lib/api";
import { bytes, cx, regionName } from "../../lib/format";
import { useI18n, type Key } from "../../lib/i18n";
import { operatorName } from "../../lib/operators";
import { shortName } from "../NetworkMap";
import { usePoll, useScene } from "./state";
import { Flag } from "../Flag";

type Dim = "server" | "proto" | "op" | "cc";
interface Part { key: string; label: string; bytes: number; users: number; sel: string | null; cc?: string }

const dims: [Dim, Key][] = [["server", "flServer"], ["proto", "flProto"], ["op", "flOp"], ["cc", "flCountry"]];
const ranges: [ARange, Key][] = [["24h", "r24h"], ["7d", "r7d"], ["30d", "r30d"]];
const color = (i: number) => (i < 6 ? `var(--viz-${i + 1})` : "color-mix(in oklab, var(--text3) 45%, transparent)");

export function FlowPanel({ className }: { className?: string }) {
  const { sel, select, admin, machines } = useScene();
  const { t, lang, n, pc } = useI18n();
  const [dim, setDim] = useState<Dim>("server");
  const [range, setRange] = useState<ARange>("24h");
  const [mark, setMark] = useState<string | null>(null);
  const a = usePoll<AnalyticsData>(admin ? `analytics?range=${range}&tz=${-new Date().getTimezoneOffset()}` : null, 60000);

  const parts = useMemo<Part[]>(() => {
    if (!a) return [];
    let list: Part[] = [];
    if (dim === "server") list = a.servers.map((s) => ({ key: "s" + s.id, label: s.name || machines.find((m) => m.id === s.id)?.name || (s.id === 0 ? t("rsMain") : "#" + s.id), bytes: s.bytes, users: s.users, sel: "s:" + s.id, cc: s.cc || machines.find((m) => m.id === s.id)?.cc }));
    if (dim === "proto") list = a.protocols.map((p) => ({ key: "p" + p.id, label: p.remark || shortName[p.preset] || p.name, bytes: p.bytes, users: p.users, sel: null }));
    if (dim === "op") list = a.operators.map((o) => ({ key: "o" + o.asn, label: operatorName(o.asn, o.org, lang) || "AS" + o.asn, bytes: o.bytes, users: o.users, sel: "op:" + o.asn }));
    if (dim === "cc") list = a.countries.map((c) => ({ key: "c" + c.key, label: regionName(c.cc ?? c.key, lang), bytes: c.bytes, users: c.users, sel: null, cc: c.cc ?? c.key }));
    list = list.filter((p) => p.bytes > 0).sort((x, y) => y.bytes - x.bytes);
    if (list.length > 7) {
      const rest = list.slice(6);
      list = [...list.slice(0, 6), { key: "rest", label: t("flOther"), bytes: rest.reduce((s, p) => s + p.bytes, 0), users: rest.reduce((s, p) => s + p.users, 0), sel: null }];
    }
    return list;
  }, [a, dim, lang, t, machines]);
  const total = parts.reduce((s, p) => s + p.bytes, 0);
  const isOn = (p: Part) => (p.sel ? sel === p.sel : mark === p.key);
  const pick = (p: Part) => {
    if (p.key === "rest") return;
    if (p.sel) select(sel === p.sel ? null : p.sel);
    else setMark(mark === p.key ? null : p.key);
  };
  if (!admin) return null;
  const anyOn = parts.some(isOn);

  return (
    <section className={cx("mach rounded-[16px] p-4 min-w-0", className)} aria-label={t("flTitle")}>
      <header className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <h3 className="text-[15px] font-semibold">{t("flTitle")}</h3>
        <div className="seg ms-auto" role="tablist" aria-label={t("flBy")}>
          {dims.map(([id, key]) => <button key={id} role="tab" aria-selected={dim === id} className={cx(dim === id && "on")} onClick={() => { setDim(id); setMark(null); }}>{t(key)}</button>)}
        </div>
        <div className="seg" role="tablist" aria-label={t("flRange")}>
          {ranges.map(([id, key]) => <button key={id} role="tab" aria-selected={range === id} className={cx(range === id && "on")} onClick={() => setRange(id)}>{t(key)}</button>)}
        </div>
      </header>
      <p className="text-[13px] text-ink3 mt-1.5 leading-6">{t("flSub")}</p>
      {!a ? (
        <div className="shimmer rounded-xl h-[120px] mt-3" />
      ) : total === 0 ? (
        <p className="text-[13.5px] text-ink2 py-6 text-center">{t("flEmpty")}</p>
      ) : (
        <>
          <div className="flow-bar mt-3" role="list">
            {parts.map((p, i) => (
              <button key={p.key} role="listitem" className={cx("flow-seg", anyOn && !isOn(p) && "is-dim", isOn(p) && "on")} style={{ flex: p.bytes, background: color(i) }}
                onClick={() => pick(p)} aria-label={`${p.label} ${pc((p.bytes / total) * 100, 0)}`} title={`${p.label} · ${bytes(p.bytes, lang)}`} />
            ))}
          </div>
          <ul className="flow-list mt-3">
            {parts.map((p, i) => (
              <li key={p.key}>
                <button className={cx("row-btn w-full !py-2 gap-3", isOn(p) && "on")} onClick={() => pick(p)} disabled={p.key === "rest"} aria-pressed={isOn(p)}>
                  <i className="size-2.5 rounded-[3px] shrink-0" style={{ background: color(i) }} aria-hidden />
                  <span className="flex items-center min-w-0 flex-1 font-medium text-[13.5px]"><Flag cc={p.cc} /><bdi className="name-cut min-w-0">{p.label}</bdi></span>
                  <span className="num text-[13px] text-ink3 shrink-0">{n(p.users)} {t("mapStatUsers", p.users)}</span>
                  <span className="num text-[13px] text-ink2 shrink-0 w-[5.5em] text-end">{bytes(p.bytes, lang)}</span>
                  <span className="lux-figure !text-[17px] shrink-0 w-[3.6em] text-end">{pc((p.bytes / total) * 100, 0)}</span>
                </button>
              </li>
            ))}
          </ul>
          <p className="text-[13px] text-ink3 mt-3 leading-6">{t("flNote")}</p>
        </>
      )}
    </section>
  );
}
