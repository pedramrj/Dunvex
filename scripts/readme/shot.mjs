// Looks at pages the way a browser shows them: node shot.mjs <page.html|url> <out.png> [width] [height] [seconds] [dark|light]
// Used to check the pictures by eye; it drives the Chrome already on the computer over its own debugging port.
import { spawn } from "node:child_process";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { pathToFileURL } from "node:url";

const CHROME = process.env.CHROME ?? { win32: "C:/Program Files/Google/Chrome/Application/chrome.exe", darwin: "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" }[process.platform] ?? "google-chrome";
export async function browser() {
  const dir = mkdtempSync(join(tmpdir(), "shot-"));
  const child = spawn(CHROME, ["--headless=new", "--remote-debugging-port=0", `--user-data-dir=${dir}`, "--no-first-run", "--hide-scrollbars", "--force-color-profile=srgb", "about:blank"], { stdio: ["ignore", "ignore", "pipe"] });
  const url = await new Promise((ok) => {
    let s = "";
    child.stderr.on("data", (b) => { s += b; const m = s.match(/ws:\/\/\S+/); if (m) ok(m[0]); });
  });
  const ws = new WebSocket(url);
  await new Promise((ok) => (ws.onopen = ok));
  let id = 0;
  const wait = new Map(), on = new Map();
  ws.onmessage = (m) => {
    const d = JSON.parse(m.data);
    if (d.id) { const w = wait.get(d.id); wait.delete(d.id); d.error ? w[1](new Error(d.error.message)) : w[0](d.result); }
    else on.get(`${d.sessionId}:${d.method}`)?.(d.params);
  };
  const send = (method, params = {}, sessionId) => new Promise((ok, no) => { wait.set(++id, [ok, no]); ws.send(JSON.stringify({ id, method, params, sessionId })); });
  return {
    send,
    async page({ width = 1280, height = 900, scale = 1, dark = true, mobile = false } = {}) {
      const { targetId } = await send("Target.createTarget", { url: "about:blank" });
      const { sessionId } = await send("Target.attachToTarget", { targetId, flatten: true });
      const cmd = (m, p) => send(m, p, sessionId);
      await cmd("Page.enable"); await cmd("Runtime.enable");
      await cmd("Emulation.setDeviceMetricsOverride", { width, height, deviceScaleFactor: scale, mobile });
      await cmd("Emulation.setEmulatedMedia", { features: [{ name: "prefers-color-scheme", value: dark ? "dark" : "light" }] });
      return {
        cmd,
        on: (m, f) => on.set(`${sessionId}:${m}`, f),
        async go(u) {
          await cmd("Page.navigate", { url: /^[a-z]+:\/\//.test(u) ? u : pathToFileURL(resolve(u)).href });
          for (let k = 0; k < 300; k++) {
            if (await this.eval("location.href !== 'about:blank' && document.readyState === 'complete'").catch(() => false)) return;
            await this.sleep(50);
          }
          throw new Error(`${u} did not load`);
        },
        async eval(expression) {
          const r = await cmd("Runtime.evaluate", { expression, awaitPromise: true, returnByValue: true });
          if (r.exceptionDetails) throw new Error(r.exceptionDetails.exception?.description ?? r.exceptionDetails.text);
          return r.result.value;
        },
        sleep: (ms) => new Promise((ok) => setTimeout(ok, ms)),
        async shot(file, opts = {}) {
          const { data } = await cmd("Page.captureScreenshot", { format: file.endsWith(".webp") ? "webp" : "png", ...opts });
          writeFileSync(file, Buffer.from(data, "base64"));
        },
        close: () => send("Target.closeTarget", { targetId }),
      };
    },
    async close() {
      await send("Browser.close").catch(() => {});
      await new Promise((ok) => (child.exitCode !== null ? ok() : child.on("exit", ok)));
      rmSync(dir, { recursive: true, force: true, maxRetries: 5, retryDelay: 200 });
    },
  };
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const [page, out, width = 1280, height = 900, seconds = 1, scheme = "dark"] = process.argv.slice(2);
  const b = await browser();
  const p = await b.page({ width: +width, height: +height, dark: scheme === "dark" });
  await p.go(page);
  await p.sleep(+seconds * 1000);
  await p.shot(out);
  await b.close();
}
