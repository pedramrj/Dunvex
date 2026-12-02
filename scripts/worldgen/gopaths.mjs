// Copies the world map's land and borders from web/src/lib/world.ts into
// internal/server/world/, where the Go server embeds them to draw the
// subscription page's map (clipped to the visitor's region). Run after gen.mjs:
//   node scripts/worldgen/gopaths.mjs
import { readFileSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
const root = join(dirname(fileURLToPath(import.meta.url)), "..", "..");
const src = readFileSync(join(root, "web/src/lib/world.ts"), "utf8");
const pick = (name) => {
  const m = new RegExp(`export const ${name} = "([^"]+)"`).exec(src);
  if (!m) throw new Error(name + " not found in world.ts");
  return m[1];
};
for (const [name, file] of [["LAND", "land.path"], ["BORDERS", "borders.path"]]) {
  writeFileSync(join(root, "internal/server/world", file), pick(name) + "\n");
}
