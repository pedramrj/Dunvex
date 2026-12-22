// Draws every picture of the README in every language: node build.mjs [language…]
// A language is one file in strings/ (README.md beside this one says how to add one); the pictures land in docs/readme.
import { existsSync, mkdirSync, readFileSync, readdirSync, writeFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { hero } from "./scenes/hero.mjs";
import { layers } from "./scenes/layers.mjs";
import { terminal } from "./scenes/terminal.mjs";
import { tour } from "./scenes/tour.mjs";

const here = (p) => new URL(p, import.meta.url);
const sizes = [[false, ""], [true, "-phone"]];

/** Every picture of the given languages, as [file name, svg]: the same words always give the same bytes. */
export async function* pictures(langs) {
  for (const lang of langs) {
    const t = JSON.parse(readFileSync(here(`strings/${lang}.json`), "utf8"));
    for (const [phone, end] of sizes) {
      yield [`hero-${lang}${end}.svg`, hero(t, { phone })];
      yield [`tour-${lang}${end}.svg`, tour(t, lang, { phone })];
      yield [`layers-${lang}${end}.svg`, layers(t, lang, { phone })];
    }
  }
  // the terminal speaks English everywhere, so one film serves every language
  for (const [phone, end] of sizes) if (existsSync(here(`terminal/${phone ? "phone" : "wide"}/`))) yield [`terminal${end}.svg`, await terminal({ phone })];
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const out = here("../../docs/readme/"), asked = process.argv.slice(2);
  mkdirSync(out, { recursive: true });
  for await (const [name, text] of pictures(asked.length ? asked : readdirSync(here("strings/")).map((f) => f.replace(".json", "")))) {
    writeFileSync(new URL(name, out), text);
    console.log(name.padEnd(24), `${(text.length / 1024).toFixed(0)} KB`);
  }
}
