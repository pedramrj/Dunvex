// The picture people see when a link to the project is shared: the opening scene as a still, without its rounded frame,
// because every site cuts the corners its own way.
//
//   node social.mjs     writes assets/branding/social-preview.png, 1280 x 640
//
// GitHub takes it under Settings › General › Social preview, by hand.
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { browser } from "./shot.mjs";

const root = join(dirname(fileURLToPath(import.meta.url)), "../.."), tmp = mkdtempSync(join(tmpdir(), "social-"));
const scene = readFileSync(join(root, "docs/readme/hero-en.svg"), "utf8").replace(/ rx="28"/g, "");
const page = join(tmp, "social.html");
writeFileSync(page, `<!doctype html><meta charset="utf-8"><body style="margin:0;background:#0a0b0e">${scene.slice(0, scene.lastIndexOf("</g>") + 4)}</svg>`);
const b = await browser();
try {
  const p = await b.page({ width: 1280, height: 640 });
  await p.go(page);
  await p.sleep(2600);
  await p.shot(join(root, "assets/branding/social-preview.png"));
} finally {
  await b.close();
  rmSync(tmp, { recursive: true, force: true });
}
