// Records the terminal film's screens from the real thing: node scripts/readme/terminal/capture.mjs [wide | phone]
// The installation itself is cut out of a recording from a real server (console.mjs). Here come the lines it leaves
// behind, out of install.sh's own functions (installer.sh), and the menu's screens, out of the real `dunvex menu` with
// sample data, driven by key presses (menu_test.go.txt, laid over cmd/dunvex while it runs).
// Needs bash, Go and PostgreSQL's test binaries, as `go test ./cmd/dunvex` does.
import { execFileSync } from "node:child_process";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

export const SIZES = { wide: [120, 36], phone: [46, 34] }; // columns and rows
const here = fileURLToPath(new URL(".", import.meta.url)), root = fileURLToPath(new URL("../../..", import.meta.url));
const posix = (p) => p.replaceAll("\\", "/");
const asked = process.argv.slice(2), tmp = mkdtempSync(join(tmpdir(), "dunvex-film-"));
const run = (cmd, args, env) => execFileSync(cmd, args, { cwd: root, env: { ...process.env, ...env }, stdio: ["ignore", "inherit", "inherit"] });
try {
  const bin = join(tmp, process.platform === "win32" ? "dunvex.exe" : "dunvex"), overlay = join(tmp, "overlay.json");
  run("go", ["build", "-o", bin, "./cmd/dunvex"]);
  writeFileSync(overlay, JSON.stringify({ Replace: { [posix(join(root, "cmd/dunvex/readme_film_test.go"))]: posix(join(here, "menu_test.go.txt")) } }));
  for (const [size, [cols, rows]] of Object.entries(SIZES)) {
    if (asked.length && !asked.includes(size)) continue;
    const out = join(here, size);
    mkdirSync(out, { recursive: true });
    run("bash", [posix(join(here, "installer.sh")), "install.sh", posix(out), String(cols), String(rows), posix(bin)]);
    run("go", ["test", "-overlay", overlay, "./cmd/dunvex", "-run", "TestFilmShots", "-count=1"], { FILM_DIR: out, FILM_W: String(cols), FILM_H: String(rows) });
  }
} finally {
  rmSync(tmp, { recursive: true, force: true });
}
