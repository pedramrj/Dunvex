import { useEffect, useState } from "react";
import { ShieldQuestion } from "lucide-react";
import { api } from "../lib/api";
import { cx } from "../lib/format";
import { useI18n, type Key } from "../lib/i18n";
import { listComma } from "../lib/langs";
import { Button, useToast } from "./ui";

type Ask = { key: string; names: string[] };

/** Facts under each other: what is meant at the start of the line, how it is at its end. */
export function Facts({ rows }: { rows: { label: string; value: string; ok: boolean }[] }) {
  return (
    <dl className="rounded-xl border border-hair bg-fg/[.03] divide-y divide-hair text-[12.5px] leading-6">
      {rows.map((r) => (
        <div key={r.label} className="flex items-baseline justify-between gap-5 px-3.5 py-2">
          <dt className="text-ink3">{r.label}</dt>
          <dd className={cx("text-end font-medium", r.ok ? "text-ok" : "text-warn")}>{r.value}</dd>
        </div>
      ))}
    </dl>
  );
}

/** The answer that keeps people safe. It stands first, and in colour. */
const safe = (key: string) => key !== "plain"; // for lines without encryption it is "only for me"

/** What an update could close for the people who use this panel today, asked
 *  once: a short question, what it is about and two buttons each, and gone when
 *  answered. */
export function PrivacyAsk({ onDone }: { onDone: () => void }) {
  const { t, lang } = useI18n();
  const toast = useToast();
  const [asks, setAsks] = useState<Ask[]>([]);
  const [busy, setBusy] = useState("");
  useEffect(() => { api<{ asks: Ask[] }>("privacy").then((r) => setAsks(r.asks)).catch(() => {}); }, []);
  if (asks.length === 0) return null;
  const answer = (key: string, yes: boolean) => {
    setBusy(key);
    api<{ asks: Ask[]; warning?: string }>("privacy", { body: { key, yes } })
      .then((r) => { setAsks(r.asks); toast(t("saved")); if (r.warning) toast(r.warning, "error"); onDone(); })
      .catch((e) => toast(e.message, "error"))
      .finally(() => setBusy(""));
  };
  const words = (part: string, a: Ask) => t((part + a.key) as Key).replace("{names}", a.names.join(listComma(lang)));
  return (
    <section aria-label={t("pvTitle")} className="glass rounded-[20px] border border-udp/40 px-5 py-4 mb-5 space-y-4">
      <h2 className="flex items-center gap-2 text-[14px] font-semibold"><ShieldQuestion className="size-4 text-udp" />{t("pvTitle")}</h2>
      {asks.map((a) => (
        <div key={a.key} className="space-y-2.5 border-t border-hair pt-4">
          <div>
            <p className="text-[13.5px] leading-6 font-medium">{words("pvAsk_", a)}</p>
            <p className="text-[12.5px] leading-6 text-ink3 max-w-[92ch]">{words("pvWhy_", a)}</p>
          </div>
          <div className="flex flex-wrap gap-2">
            {[safe(a.key), !safe(a.key)].map((yes, i) => (
              <Button key={i} variant={i === 0 ? "primary" : "ghost"} disabled={!!busy} onClick={() => answer(a.key, yes)}>{t(((yes ? "pvYes_" : "pvNo_") + a.key) as Key)}</Button>
            ))}
          </div>
        </div>
      ))}
    </section>
  );
}
