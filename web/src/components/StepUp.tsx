import { useEffect, useRef, useState } from "react";
import { ShieldCheck } from "lucide-react";
import { api, setStepUpHandler } from "../lib/api";
import { digits } from "../lib/digits";
import { said } from "../lib/errors";
import { useI18n } from "../lib/i18n";
import { Button, Dialog, Input, Label } from "./ui";

/** Asks for the password (and the two-step code) again before a sensitive
 * action; the action that asked is sent once more after a confirmation. */
export function StepUp({ totp }: { totp: boolean }) {
  const { t, lang } = useI18n();
  const [open, setOpen] = useState(false);
  const [password, setPassword] = useState("");
  const [code, setCode] = useState("");
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  const waiting = useRef<((ok: boolean) => void) | null>(null);

  useEffect(() => {
    setStepUpHandler(() => new Promise<boolean>((resolve) => {
      waiting.current?.(false); // one question at a time
      waiting.current = resolve;
      setPassword("");
      setCode("");
      setErr("");
      setOpen(true);
    }));
    return () => setStepUpHandler(null);
  }, []);

  const finish = (ok: boolean) => {
    waiting.current?.(ok);
    waiting.current = null;
    setOpen(false);
  };
  const confirm = () => {
    setBusy(true);
    setErr("");
    api("account/step-up", { body: { password, code } })
      .then(() => finish(true))
      .catch((e) => setErr(e.message))
      .finally(() => setBusy(false));
  };

  return (
    <Dialog open={open} onClose={() => finish(false)} title={t("suTitle")}
      footer={<><Button onClick={() => finish(false)}>{t("cancel")}</Button><Button variant="primary" loading={busy} disabled={!password || (totp && code.length < 6)} onClick={confirm}>{t("suConfirm")}</Button></>}>
      <form onSubmit={(e) => { e.preventDefault(); if (password) confirm(); }} className="flex flex-col gap-3">
        <p className="flex items-start gap-2 text-ink2 text-[13.5px] leading-relaxed"><ShieldCheck className="size-4 mt-1 shrink-0 text-primary2" />{t("suBody")}</p>
        <label><Label>{t("suPassword")}</Label>
          <Input type="password" autoComplete="current-password" className="mt-1.5" value={password} onChange={(e) => setPassword(e.target.value)} autoFocus /></label>
        {totp && <label><Label>{t("suCode")}</Label>
          <Input inputMode="numeric" autoComplete="one-time-code" dir="ltr" className="mt-1.5 num" value={code} onChange={(e) => setCode(digits(e.target.value, 6))} /></label>}
        {err && <p role="alert" className="text-[13px] text-bad">{said(err, lang)}</p>}
        <button type="submit" hidden />
      </form>
    </Dialog>
  );
}
