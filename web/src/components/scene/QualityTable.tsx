// The quality table: every network users connect from (a row) against every
// server or relay their routes end at (a column). A cell says what is known
// and nothing more: the test from inside Iran (only where a relay sits on
// that very network) and how the routes carried that network's users this
// week; with neither it says "not tested". Choosing a cell lights that
// network on the scene and shows the route's details beside the table.
import { useMemo, useState } from "react";
import type { Inbound, IranResult, OperatorPath } from "../../lib/api";
import { ago, bytes, cx } from "../../lib/format";
import { useI18n, type Key } from "../../lib/i18n";
import { isBlocked } from "../../lib/iran";
import { operatorName } from "../../lib/operators";
import { Sheet } from "../ui";
import { usePoll, useScene, type Machine } from "./state";
import { Flag } from "../Flag";

type Test = { state: "open" | "blocked" | "mixed" | "down"; results: IranResult[] };
type Week = { cls: "good" | "weak" | ""; users: number; paths: OperatorPath[] };
type Cell = { test?: Test; week?: Week };

const stageKey: Record<string, Key> = { tcp: "iranStageTcp", tls: "iranStageTls", after: "iranStageAfter" };

export default function QualityTable({ onClose }: { onClose: () => void }) {
  const { ops, iran, machines, map, select, sel } = useScene();
  const { t, lang, n } = useI18n();
  const inbounds = usePoll<Inbound[]>("inbounds", 300000);
  const [pick, setPick] = useState<{ asn: number; col: number } | null>(null);

  const { rows, cols, cells } = useMemo(() => {
    const nodeOf = new Map((inbounds ?? []).map((i) => [i.id, i.nodeId ?? 0]));
    const byName = new Map(machines.map((m) => [m.name, m.id]));
    const asnOfRelay = new Map((map?.servers ?? []).filter((s) => s.asn).map((s) => [s.id, s.asn!]));
    const cells = new Map<string, Cell>();
    const at = (asn: number, col: number) => { const k = asn + ":" + col; let c = cells.get(k); if (!c) { c = {}; cells.set(k, c); } return c; };
    const rowsSet = new Map<number, { asn: number; org: string; users: number }>();
    // this week, from the operators' own traffic
    for (const o of ops?.operators ?? []) {
      rowsSet.set(o.asn, { asn: o.asn, org: o.org, users: o.users });
      for (const p of o.paths) {
        const col = p.via || nodeOf.get(p.inbound);
        if (col == null) continue;
        const c = at(o.asn, col), w = c.week ?? { cls: "", users: 0, paths: [] };
        w.paths.push(p);
        w.users = Math.max(w.users, p.users);
        if (p.class === "good") w.cls = "good";
        else if (p.class === "weak" && w.cls !== "good") w.cls = "weak";
        c.week = w;
      }
    }
    // the tests from inside Iran, on each relay's own network
    const cut = new Set((iran?.relays ?? []).filter((r) => r.cut).map((r) => r.id));
    for (const r of iran?.results ?? []) {
      if (cut.has(r.relayId) || r.status === "skip") continue;
      const asn = asnOfRelay.get(r.relayId);
      const col = r.server ? byName.get(r.server) : 0;
      if (!asn || col == null) continue;
      if (!rowsSet.has(asn)) {
        const rs = map?.servers.find((s) => s.id === r.relayId);
        rowsSet.set(asn, { asn, org: rs?.network ?? "", users: 0 });
      }
      const c = at(asn, col), tt = c.test ?? { state: "open", results: [] };
      tt.results.push(r);
      const blocked = tt.results.filter((x) => isBlocked(x.status)).length, ok = tt.results.filter((x) => x.status === "ok").length;
      tt.state = blocked === tt.results.length ? "blocked" : blocked > 0 ? "mixed" : ok > 0 ? "open" : "down";
      c.test = tt;
    }
    const rows = [...rowsSet.values()].sort((a, b) => b.users - a.users);
    const used = new Set<number>();
    for (const k of cells.keys()) used.add(+k.split(":")[1]);
    const cols: Machine[] = machines.filter((m) => used.has(m.id));
    return { rows, cols, cells };
  }, [ops, iran, machines, map, inbounds]);

  const choose = (asn: number, col: number) => {
    const same = pick && pick.asn === asn && pick.col === col;
    setPick(same ? null : { asn, col });
    select(same ? null : "op:" + asn);
  };
  const netName = (asn: number, org: string) => operatorName(asn, org, lang) || "AS" + asn;
  const picked = pick ? cells.get(pick.asn + ":" + pick.col) : undefined;
  const pickedRow = pick ? rows.find((r) => r.asn === pick.asn) : undefined;
  const pickedCol = pick ? cols.find((c) => c.id === pick.col) : undefined;

  const cellView = (c?: Cell) => {
    if (!c || (!c.test && !c.week)) return <span className="qm-none">{t("qmNotTested")}</span>;
    const test = c.test, week = c.week;
    const led = test ? (test.state === "open" ? "on" : test.state === "down" ? "" : "rd") : week?.cls === "good" ? "on" : week?.cls === "weak" ? "am" : "";
    const word = test ? t(test.state === "open" ? "qmOpen" : test.state === "blocked" ? "qmBlocked" : test.state === "mixed" ? "qmMixed" : "iranDown") : week?.cls === "good" ? t("qmGood") : week?.cls === "weak" ? t("qmWeak") : "";
    return (
      <span className="qm-cell">
        <span className="flex items-center gap-1.5"><span className={cx("led", led)} />{word && <b className="font-semibold">{word}</b>}</span>
        {week && week.users > 0 && <span className={cx("qm-week", week.cls === "good" && "text-online", week.cls === "weak" && "text-warn")}>{t("qmWeek").replace("{n}", n(week.users))}</span>}
      </span>
    );
  };

  return (
    <Sheet open onClose={onClose} wide title={t("qmTitle")} sub={t("rgQmSub")}>
      {rows.length === 0 || cols.length === 0 ? (
        <p className="text-[13.5px] text-ink2 leading-7">{t("rgQmEmpty")}</p>
      ) : (
        <>
          <div className="qm-wrap">
            <table className="qm">
              <thead>
                <tr>
                  <th scope="col" className="qm-corner">{t("qmNet")}</th>
                  {cols.map((c) => <th key={c.id} scope="col"><span className="flex items-center gap-1.5 justify-center"><span className={cx("led", c.online ? "on" : "rd")} /><Flag cc={c.cc} className="me-0" /><bdi dir="auto">{c.name}</bdi></span></th>)}
                </tr>
              </thead>
              <tbody>
                {rows.map((r) => (
                  <tr key={r.asn} className={cx(sel === "op:" + r.asn && "is-sel")}>
                    <th scope="row"><bdi>{netName(r.asn, r.org)}</bdi>{r.users > 0 && <span className="qm-sub">{n(r.users)} {t("mapStatUsers")}</span>}</th>
                    {cols.map((c) => {
                      const on = pick?.asn === r.asn && pick.col === c.id;
                      return (
                        <td key={c.id}>
                          <button className={cx("qm-btn", on && "on")} onClick={() => choose(r.asn, c.id)} aria-pressed={on} aria-label={`${netName(r.asn, r.org)} · ${c.name}`}>{cellView(cells.get(r.asn + ":" + c.id))}</button>
                        </td>
                      );
                    })}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          {pick && pickedRow && pickedCol && (
            <div className="qm-detail">
              <div className="flex items-center gap-2 flex-wrap"><b className="text-[15px] font-semibold"><bdi>{netName(pickedRow.asn, pickedRow.org)}</bdi></b><span className="text-ink3">·</span><bdi dir="ltr" className="font-medium">{pickedCol.name}</bdi></div>
              {picked?.test ? (
                <ul className="mt-2.5 flex flex-col gap-1.5 text-[13px]">
                  {picked.test.results.map((r) => (
                    <li key={r.relayId + ":" + r.inboundId} className="flex flex-wrap items-center gap-x-2 gap-y-0.5">
                      <span className={cx("led", r.status === "ok" ? "on" : isBlocked(r.status) ? "rd" : "")} />
                      <bdi dir="ltr" className="font-medium">{r.name}</bdi>
                      <span className="text-ink3">{t("qmTestedFrom").replace("{relay}", r.relay).replace("{net}", netName(pickedRow.asn, pickedRow.org))}</span>
                      <span className="text-ink3">· {t("qmSince").replace("{ago}", ago(r.since, lang))}</span>
                      {r.stage && stageKey[r.stage] && <span className="text-bad">· {t("qmStage").replace("{stage}", t(stageKey[r.stage]))}</span>}
                      {r.lastOk && r.status !== "ok" ? <span className="text-ink3">· {t("qmLastOk").replace("{ago}", ago(r.lastOk, lang))}</span> : null}
                    </li>
                  ))}
                </ul>
              ) : null}
              {picked?.week ? (
                <ul className="mt-2.5 flex flex-col gap-1.5 text-[13px]">
                  {picked.week.paths.map((p) => (
                    <li key={p.inbound + ":" + p.via} className="flex flex-wrap items-center gap-x-2">
                      <span className={cx("led", p.class === "good" ? "on" : p.class === "weak" ? "am" : "")} />
                      <bdi dir="ltr" className="font-medium">{p.name}</bdi>
                      <span className="text-ink3">· {t("qmWeek").replace("{n}", n(p.users))} · {bytes(p.perDay, lang)}{lang === "fa" ? " در روز برای هر کاربر" : " a day per user"}</span>
                    </li>
                  ))}
                </ul>
              ) : null}
              {!picked?.test && !picked?.week && <p className="mt-2 text-[13px] text-ink3">{t("qmNotTested")}</p>}
            </div>
          )}
          <p className="mt-4 text-[13px] text-ink3 leading-6">{t("rgQmCoverage")}</p>
        </>
      )}
    </Sheet>
  );
}
