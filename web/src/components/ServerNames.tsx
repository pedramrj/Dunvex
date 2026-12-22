import { useState } from "react";
import { Cloud, Globe, Plus, RefreshCw, Trash2 } from "lucide-react";
import { api, type NodeName, type NodeView, type NameCheck } from "../lib/api";
import { ago, cx } from "../lib/format";
import { useI18n, type Key } from "../lib/i18n";
import { Badge, Button, Dialog, Input, Label, Segmented, Toggle, useConfirm, useToast } from "./ui";

/** The DNS state of one name, as a small coloured word. */
export function NameState({ check }: { check?: NameCheck }) {
  const { t, lang } = useI18n();
  if (!check) return <span className="text-[12px] text-ink3">{t("dmDnsNot")}</span>;
  const tone = check.status === "ok" ? "var(--ok)" : check.status === "warn" ? "var(--warn)" : "var(--bad)";
  const key = (check.problems[0] === "lookup" ? "dmPoints_noanswer" : "dmPoints_" + check.points) as Key;
  return (
    <span className="inline-flex items-center gap-1.5 text-[12px]" title={`${t("dmCheckedAgo")} ${ago(check.at, lang)}`}>
      <span className="size-1.5 rounded-full shrink-0" style={{ background: tone }} />
      <span style={{ color: tone }}>{t(key)}</span>
    </span>
  );
}

/** Every name of a server or relay: its own domain (servers), more names on the
 *  same address, each giving users the configs once more, DNS checks and a
 *  one-click Cloudflare record. */
export function ServerNamesDialog({ open, node: x, onClose, onDone }: { open: boolean; node: NodeView; onClose: () => void; onDone: () => void }) {
  const { t } = useI18n();
  const toast = useToast();
  const confirm = useConfirm();
  const isRelay = x.role === "relay";
  const [domain, setDomain] = useState(x.domain);
  const [names, setNames] = useState<NodeName[]>(() => (x.names ?? []).map((n) => ({ ...n })));
  const [only, setOnly] = useState(x.namesOnly);
  const [busy, setBusy] = useState("");
  const [checks, setChecks] = useState<Record<string, NameCheck>>(x.nameChecks ?? {});
  const [fresh, setFresh] = useState("");

  const edit = (i: number, p: Partial<NodeName>) => setNames(names.map((n, j) => (j === i ? { ...n, ...p } : n)));
  const add = () => {
    const v = fresh.trim().toLowerCase().replace(/^https?:\/\//, "").replace(/[/:].*$/, "").replace(/\.$/, "");
    if (!v) return;
    if (names.some((n) => n.name === v) || v === domain.trim()) { toast(t("snTwice"), "error"); return; }
    setNames([...names, { name: v, role: "direct", configs: true }]);
    setFresh("");
  };
  const save = async () => {
    setBusy("save");
    try {
      if (!isRelay && domain.trim() !== x.domain) await api(`nodes/${x.id}`, { method: "PUT", body: { domain: domain.trim() } });
      await api(`nodes/${x.id}/names`, { method: "PUT", body: { names, namesOnly: only } });
      toast(t("saved"));
      onDone();
    } catch (e: any) {
      toast(e.message, "error");
    } finally {
      setBusy("");
    }
  };
  const check = async () => {
    const all = [...(isRelay || !domain.trim() ? [] : [domain.trim()]), ...names.map((n) => n.name)];
    if (!all.length) return;
    setBusy("check");
    try {
      const r = await api<{ checks: Record<string, NameCheck> }>("domains/check", { method: "POST", body: { names: all } });
      const next: Record<string, NameCheck> = {};
      for (const [k, v] of Object.entries(r.checks)) next[k.replace(/^node:/, "")] = v;
      setChecks({ ...checks, ...next });
    } catch (e: any) {
      toast(e.message, "error");
    } finally {
      setBusy("");
    }
  };
  const point = async (name: string, replace = false): Promise<void> => {
    setBusy("point:" + name);
    try {
      const r = await api<{ result: { done: boolean; conflicts?: { type: string; name: string; content: string; proxied: boolean }[] } }>(
        `nodes/${x.id}/point`, { method: "POST", body: { name, replace } });
      if (r.result.conflicts?.length && !replace) {
        const list = r.result.conflicts.map((c) => `${c.type} ${c.name} → ${c.content}${c.proxied ? " (proxied)" : ""}`).join("\n");
        if (await confirm({ title: t("dmFixConflict"), content: <p dir="ltr" className="mono sensitive text-[12.5px] leading-6 whitespace-pre-line">{list}</p>, danger: true })) return point(name, true);
        return;
      }
      if (r.result.done) {
        toast(t("dmFixDone"));
        setTimeout(check, 6000);
      }
    } catch (e: any) {
      toast(e.message, "error");
    } finally {
      setBusy("");
    }
  };
  const saved = (name: string) => name === x.domain || (x.names ?? []).some((n) => n.name === name);
  const withConfigs = names.filter((n) => n.configs).length;

  return (
    <Dialog open={open} onClose={onClose} wide title={<>{t("snTitle")} · <bdi dir="ltr">{x.name}</bdi></>}
      footer={<>
        <Button variant="quiet" icon={<RefreshCw className={cx("size-4", busy === "check" && "animate-spin")} />} disabled={!!busy} onClick={check}>{t("dmCheckAll")}</Button>
        <span className="ms-auto" />
        <Button variant="quiet" onClick={onClose}>{t("cancel")}</Button>
        <Button variant="primary" loading={busy === "save"} onClick={save}>{t("save")}</Button>
      </>}>
      <div className="flex flex-col gap-5">
        <p className="text-[13px] text-ink2 leading-7">{t(isRelay ? "snRelayHint" : "snServerHint")}</p>

        {!isRelay && (
          <div>
            <Label hint={t("nodeDomainHint")}>{t("nodeDomain")}</Label>
            <div className="flex items-center gap-3">
              <Input dir="ltr" className="mono flex-1" value={domain} placeholder="de.example.com" onChange={(e) => setDomain(e.target.value)} />
              {domain.trim() && <NameState check={checks[domain.trim()]} />}
            </div>
          </div>
        )}

        <div>
          <Label>{t("snNames")}</Label>
          {names.length === 0 && <p className="text-[12.5px] text-ink3 mb-2">{t("snNone")}</p>}
          <ul className="flex flex-col gap-2">
            {names.map((n, i) => (
              <li key={n.name} className="rounded-xl border border-hair p-3 flex flex-col gap-3">
                <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
                  <Globe className="size-4 text-ink3 shrink-0" />
                  <bdi dir="ltr" className="mono sensitive text-[13px] font-medium">{n.name}</bdi>
                  <NameState check={checks[n.name]} />
                  <span className="ms-auto" />
                  {saved(n.name) && (
                    <Button size="sm" variant="soft" icon={<Cloud className="size-3.5" />} loading={busy === "point:" + n.name} disabled={!!busy}
                      onClick={() => point(n.name)}>{t("snPoint")}</Button>
                  )}
                  <button type="button" className="grid place-items-center size-8 rounded-lg text-ink3 hover:text-bad hover:bg-bad/10"
                    aria-label={t("delete")} onClick={() => setNames(names.filter((_, j) => j !== i))}><Trash2 className="size-4" /></button>
                </div>
                <div className="grid sm:grid-cols-[auto_1fr_auto] items-center gap-3">
                  {isRelay ? <Badge>{t("snDirect")}</Badge> : (
                    <Segmented value={n.role} onChange={(v) => edit(i, { role: v })}
                      options={[{ value: "direct", label: t("snDirect") }, { value: "cdn", label: t("snCDN") }]} />
                  )}
                  <Input value={n.label ?? ""} maxLength={32} placeholder={t("snLabel")} dir="auto" onChange={(e) => edit(i, { label: e.target.value })} />
                  <Toggle checked={n.configs} onChange={(v) => edit(i, { configs: v })} label={t("snConfigs")} />
                </div>
                {n.role === "cdn" && <p className="text-[12px] text-ink3">{t("snCDNHint")}</p>}
              </li>
            ))}
          </ul>
          <div className="flex gap-2 mt-3">
            <Input dir="ltr" className="mono flex-1" value={fresh} placeholder={isRelay ? "ir1.example.com" : "de2.example.com"}
              onChange={(e) => setFresh(e.target.value)} onKeyDown={(e) => { if (e.key === "Enter") { e.preventDefault(); add(); } }} />
            <Button icon={<Plus className="size-4" />} disabled={!fresh.trim()} onClick={add}>{t("snAdd")}</Button>
          </div>
        </div>

        <Toggle checked={only} onChange={setOnly} disabled={withConfigs === 0} label={t("snOnly")} hint={t(isRelay ? "snOnlyRelayHint" : "snOnlyHint")} />
        <p className="text-[12px] text-ink3">{t("snPointHint")}</p>
      </div>
    </Dialog>
  );
}
