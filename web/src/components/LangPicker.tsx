// The language picker: every language by its own name, with a note on the ones
// a native speaker has not checked yet or that are still partly in English.
import { Languages } from "lucide-react";
import { useI18n, type Key } from "../lib/i18n";
import { LANGS, timeZones, type Lang, type LangInfo } from "../lib/langs";
import { Menu, Select, type MenuItem } from "./ui";

/** What the picker says after a language's name: nothing for a checked one. */
export function langNote(l: LangInfo, t: (k: Key) => string): string {
  if (!l.complete) return t("langPartial");
  if (!l.reviewed) return t("langUnreviewed");
  return "";
}

/** The header's language button: the current language's code, the list on a click. */
export function LangButton({ className }: { className?: string }) {
  const { t, lang, setLang } = useI18n();
  const items: MenuItem[] = LANGS.map((l) => ({
    label: l.name + (l.code === lang ? "  ✓" : ""),
    hint: langNote(l, t) || undefined,
    onClick: () => setLang(l.code),
  }));
  return (
    <Menu align="end" trigger={(open) => (
      <button onClick={open} data-tip={t("language")} aria-label={t("language")} className={className ?? "tip hidden sm:flex items-center gap-1.5 h-9 px-2.5 rounded-xl text-ink2 hover:text-ink hover:bg-fg/[.06] text-[12px] font-semibold uppercase"}>
        <Languages className="size-4" />
        <span dir="ltr">{lang}</span>
      </button>
    )} items={items} />
  );
}

/** The language list as a select box (sign-in page, settings). */
export function LangSelect({ value, onChange, className, empty }: { value?: Lang | ""; onChange?: (l: Lang) => void; className?: string; empty?: string }) {
  const { t, lang, setLang } = useI18n();
  const options = LANGS.map((l) => {
    const note = langNote(l, t);
    return { value: l.code as string, label: l.name + (l.code !== "en" ? " — " + l.english : "") + (note ? " (" + note + ")" : "") };
  });
  if (empty !== undefined) options.unshift({ value: "", label: empty });
  return <Select value={value ?? lang} onChange={(v) => (onChange ?? setLang)(v as Lang)} options={options} className={className} />;
}

/** One command-palette action per language. */
export function langCommands(t: (k: Key) => string, current: Lang, setLang: (l: Lang) => void, group: string) {
  return LANGS.filter((l) => l.code !== current).map((l) => ({
    id: "a-lang-" + l.code,
    label: l.name + " · " + t("language"),
    group,
    run: () => setLang(l.code),
  }));
}

/** Every IANA time zone the browser knows, with an "empty" choice first. */
export function ZoneSelect({ value, onChange, empty }: { value: string; onChange: (z: string) => void; empty: string }) {
  const zones = timeZones();
  return <Select value={value} onChange={onChange} options={[{ value: "", label: empty }, ...zones.map((z) => ({ value: z, label: z.replace(/_/g, " ") }))]} />;
}
