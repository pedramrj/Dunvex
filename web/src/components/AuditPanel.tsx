import { useCallback, useEffect, useState } from "react";
import { Download, ScrollText } from "lucide-react";
import { api, BASE } from "../lib/api";
import { ago } from "../lib/format";
import { useI18n, type Key } from "../lib/i18n";
import { Badge, Button, Input, Panel, Segmented } from "./ui";

export interface AuditEntry {
  id: number;
  at: number;
  actor: string;
  actorId: number;
  via: string;
  method: string;
  route: string;
  target: string;
  status: number;
  result: "ok" | "denied" | "failed";
  detail: string;
  changes: string;
  ip: string;
  requestId: string;
}

const resultColor: Record<AuditEntry["result"], string> = { ok: "var(--ok)", denied: "var(--warn)", failed: "var(--bad)" };

/** The audit trail (owner): every change and every refused attempt, newest first. */
export function AuditPanel({ className }: { className?: string }) {
  const { t, lang } = useI18n();
  const [list, setList] = useState<AuditEntry[] | null>(null);
  const [err, setErr] = useState("");
  const [q, setQ] = useState("");
  const [result, setResult] = useState("");
  const [more, setMore] = useState(true);
  const query = (before?: number) => {
    const p = new URLSearchParams({ limit: "100" });
    if (q.trim()) p.set("q", q.trim());
    if (result) p.set("result", result);
    if (before) p.set("before", String(before));
    return p;
  };
  const load = useCallback((before?: number) => {
    setErr("");
    api<{ entries: AuditEntry[] }>("audit?" + query(before).toString())
      .then((r) => {
        setList((cur) => (before && cur ? [...cur, ...r.entries] : r.entries));
        setMore(r.entries.length === 100);
      })
      .catch((e) => setErr(e.message)); // an error is shown as one, never as an empty trail
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [q, result]);
  useEffect(() => { const id = setTimeout(() => load(), 250); return () => clearTimeout(id); }, [load]);
  const csv = BASE + "audit?" + (() => { const p = query(); p.set("format", "csv"); p.delete("limit"); return p.toString(); })();

  return (
    <Panel className={className} icon={<ScrollText className="size-4" />} title={t("auditTitle")} sub={t("auditSub")}
      action={<a href={csv} download><Button size="sm" variant="soft" icon={<Download className="size-4" />}>CSV</Button></a>}>
      <div className="flex flex-wrap items-center gap-2 mb-3">
        <Input className="max-w-xs" placeholder={t("auditSearch")} value={q} onChange={(e) => setQ(e.target.value)} />
        <Segmented value={result} onChange={setResult} options={[
          { value: "", label: t("all") }, { value: "ok", label: t("audit_ok") }, { value: "denied", label: t("audit_denied") }, { value: "failed", label: t("audit_failed") },
        ]} />
      </div>
      {err && <p role="alert" className="text-[13px] text-bad py-2">{err}</p>}
      {list === null && !err && <p className="text-[13px] text-ink3 py-6 text-center">…</p>}
      {list && list.length === 0 && <p className="text-[13px] text-ink3 py-6 text-center">{t("auditNone")}</p>}
      {list && list.length > 0 && (
        <ul className="flex flex-col divide-y divide-hair">
          {list.map((e) => (
            <li key={e.id} className="py-2.5">
              <details className="group">
                <summary className="flex flex-wrap items-center gap-x-3 gap-y-1 cursor-pointer list-none">
                  <Badge color={resultColor[e.result]}>{t(("audit_" + e.result) as Key)}</Badge>
                  <span className="text-[13px] font-medium" dir="ltr">{e.actor || "—"}</span>
                  {e.via.startsWith("key:") && <Badge color="var(--text2)"><span className="sensitive" dir="ltr">{e.via}</span></Badge>}
                  <bdi dir="ltr" className="mono text-[12.5px] text-ink2">{e.route}</bdi>
                  {e.target && <span data-log className="text-[12.5px] text-ink3 truncate" dir="auto">{e.target}</span>}
                  <span className="ms-auto text-[11.5px] text-ink3 whitespace-nowrap">{ago(e.at, lang)}</span>
                </summary>
                <div className="mt-2 grid gap-1.5 text-[12px] text-ink3 ps-1">
                  {e.changes && <p className="leading-6 break-words sensitive ui-edge" dir="ltr">{e.changes}</p>}
                  {e.detail && <p className="mono leading-6 break-all sensitive ui-edge" dir="ltr">{e.detail}</p>}
                  <p dir="ltr" className="mono ui-edge">{new Date(e.at * 1000).toISOString().replace("T", " ").slice(0, 19)} UTC · {e.status} · <span className="sensitive">{e.ip}</span> · {e.requestId}</p>
                </div>
              </details>
            </li>
          ))}
        </ul>
      )}
      {list && more && list.length > 0 && (
        <div className="mt-3 flex justify-center"><Button size="sm" variant="quiet" onClick={() => load(list[list.length - 1].id)}>{t("loadMore")}</Button></div>
      )}
    </Panel>
  );
}
