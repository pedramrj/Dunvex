// Photographs the panel for the README: node photos.mjs <panel address> <sign-in.json> [lang…] [wide | phone | customer]
//
// README.md says how to run a panel with sample data. sign-in.json holds {"user": "…", "pass": "…"}. For every language
// it writes the pages as WebP to photos/<lang>/, and marks.json with the place of every button and card the film points
// at: they are measured on the page, so a longer word or a right-to-left layout needs no work here.
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, readFileSync, readdirSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { browser } from "./shot.mjs";
import { onCustomerPage, stage } from "./lib/stage.mjs";

const here = dirname(fileURLToPath(import.meta.url));
const [address, login, ...asked] = process.argv.slice(2);
if (!login) { console.error("usage: node photos.mjs <panel address> <sign-in.json> [lang…] [wide | phone | customer]"); process.exit(1); }
const base = address.replace(/\/?$/, "/");
const { user, pass } = JSON.parse(readFileSync(login, "utf8"));
const only = asked.find((a) => /^(wide|phone|customer)$/.test(a)), named = asked.filter((a) => a !== only);
const langs = named.length ? named : readdirSync(join(here, "strings")).map((f) => f.replace(".json", ""));
// the version the pages show: the newest release
const version = process.env.DUNVEX_VERSION ?? execFileSync("git", ["describe", "--tags", "--abbrev=0"], { cwd: here, encoding: "utf8" }).trim();

// The measuring helpers the pages get: the box of an element, or of several together.
const HELP = `
  const box = (...els) => { const r = els.flat().filter(Boolean).map((e) => e.getBoundingClientRect()).filter((b) => b.width); if (!r.length) return null;
    const x = Math.min(...r.map((b) => b.left)), y = Math.min(...r.map((b) => b.top)); return [x, y, Math.max(...r.map((b) => b.right)) - x, Math.max(...r.map((b) => b.bottom)) - y].map((v) => Math.round(v * 10) / 10); };
  const $ = (s) => document.querySelector(s), $$ = (s) => [...document.querySelectorAll(s)];
  const card = (el) => el.closest("section"), seen = (s) => $$(s).filter((e) => e.offsetWidth);`;
const NAV = `Object.fromEntries(["overview", "network", "protocols", "users", "analytics"].map((p) => ["nav-" + p, box($('aside a[href="#/' + p + '"]'))]))`;
const GLOBE = `$(".seg[role=tablist] button:nth-of-type(2)")`, THEME = `seen("header button").filter((b) => b.querySelector(".lucide-monitor, .lucide-moon, .lucide-sun"))[0]`;

// name: the page, how long it needs to settle, what to press first, what to measure
const WIDE = [
  ["map", { page: "overview", wait: 9, scale: 1.25, marks: `{ ...${NAV}, globe: box(${GLOBE}), focus: box(card($(".seg[role=tablist]"))) }` }],
  ["globe", { page: "overview", wait: 6, press: GLOBE, after: 5, marks: `{ ...${NAV}, focus: box(card($(".seg[role=tablist]"))) }` }],
  ["network", { page: "network", wait: 6, marks: `{ ...${NAV} }` }],
  ["protocols", { page: "protocols", wait: 4, marks: `{ ...${NAV} }` }],
  ["users", { page: "users", wait: 4, marks: `{ ...${NAV}, qr: box(seen('[aria-label="QR"]')[1]) }` }],
  ["analytics", { page: "analytics", wait: 5, marks: `{ ...${NAV}, theme: box(${THEME}) }` }],
  ["light", { page: "analytics", wait: 5, scale: 1.25, theme: "light" }],
];

// On a phone the film scrolls, so a page is photographed as long as the film needs it. stops are the elements it
// scrolls to: each comes to rest under the panel's bar, or, when it is written [element], at the foot of the screen.
const VIEW = 604, BAR = 92; // how much of a page the film shows at a time, and where the panel's bar ends
const PHONE = [
  ["overview", { page: "overview", wait: 8, press: GLOBE, after: 4, stops: `[card($(".seg[role=tablist]"))]` }],
  ["network", { page: "network", wait: 5, stops: `[[seen("div.p-4").find((e) => e.classList.contains("md:hidden"))]]` }],
  ["protocols", { page: "protocols", wait: 4, stops: `[$("main section"), $$("main section article")[1]]` }],
  ["users", { page: "users", wait: 4, stops: `[$("main input")]`, marks: `{ qr: box(seen('[aria-label="QR"]')[0]) }` }],
  ["analytics", { page: "analytics", wait: 5, stops: `[$(".lux-tabs")]`, marks: `{ theme: box(${THEME}) }` }],
  ["light", { page: "analytics", wait: 5, theme: "light", stops: `[$(".lux-tabs")]`, last: true }],
];

/** Where the film stops on a page, measured from its top, and the page's photograph as long as the last stop needs. */
async function long(p, device, s, bar) {
  await p.eval(`(() => { const e = document.createElement("style"); e.textContent = "nav.fixed{display:none!important}*{scroll-behavior:auto!important}"; document.head.append(e); scrollTo(0, 0); })()`);
  const stops = await p.eval(`(() => { ${HELP} return ${s.stops}.map((e) => Math.max(0, Math.round(Array.isArray(e) ? e[0].getBoundingClientRect().bottom - ${VIEW - 10} : e.getBoundingClientRect().top - ${bar}))); })()`);
  const end = stops.at(-1), size = (height) => p.cmd("Emulation.setDeviceMetricsOverride", { width: device.width, height, deviceScaleFactor: s.scale ?? device.scale, mobile: true });
  // the last picture of a page is one screen of it, with the panel's bar over it as it is there
  await size(s.last ? VIEW : end + VIEW);
  if (s.last) await p.eval(`scrollTo(0, ${end})`);
  await p.sleep(1600);
  return { stops, height: s.last ? VIEW : end + VIEW };
}

/** Signs in, sets the language, and returns the page of the customer who uses the most devices. */
async function signIn(p, lang) {
  await p.go(base);
  const call = (path, body, method = "POST") => p.eval(`fetch(${JSON.stringify(base + "api/" + path)}, { method: "${method}", headers: { "Content-Type": "application/json", "X-Dunvex": "1" }${body ? `, body: ${JSON.stringify(JSON.stringify(body))}` : ""} }).then(async (r) => { if (!r.ok) throw new Error(r.status + " " + (await r.text()).slice(0, 80)); return r.json().catch(() => null); })`);
  await call("login", { username: user, password: pass });
  await call("account/prefs", { lang, calendar: "", tz: "" }, "PUT");
  const people = await call("users", null, "GET");
  return (Array.isArray(people) ? people : people.users).filter((u) => u.status === "active" && u.dataLimit && u.used > 2 ** 30).sort((a, z) => z.devices - a.devices || a.id - z.id)[0].subUrl;
}

const b = await browser();
try {
  for (const lang of langs) {
    const out = join(here, "photos", lang), list = join(out, "marks.json");
    mkdirSync(out, { recursive: true });
    const marks = only && existsSync(list) ? JSON.parse(readFileSync(list, "utf8")) : {};
    const save = () => writeFileSync(list, JSON.stringify(marks, null, 1).replace(/\[\s+([^\]]*?)\s+\]/g, (_, v) => `[${v.replace(/\s+/g, " ")}]`) + "\n");
    for (const [size, shots, device] of [
      ["wide", WIDE, { width: 1440, height: 900, scale: 1.5 }],
      ["phone", PHONE, { width: 390, height: 844, scale: 2, mobile: true }],
    ]) {
      if (only && size !== only) continue;
      const p = await b.page(device);
      await signIn(p, lang);
      await p.cmd("Page.addScriptToEvaluateOnNewDocument", { source: stage(version, lang) });
      for (const [name, s] of shots) {
        await p.cmd("Emulation.setEmulatedMedia", { features: [{ name: "prefers-color-scheme", value: s.theme === "light" ? "light" : "dark" }] });
        await p.cmd("Emulation.setDeviceMetricsOverride", { width: device.width, height: device.height, deviceScaleFactor: s.scale ?? device.scale, mobile: !!device.mobile });
        await p.eval(`localStorage.setItem("dvx-lang", "${lang}"); sessionStorage.clear(); localStorage.setItem("dvx-prefs", JSON.stringify({ intro: "off", theme: "${s.theme ?? "navy"}", fontV: 2, lastRead: 1e9, favorites: ["analytics"] }))`);
        await p.cmd("Page.navigate", { url: "about:blank" });
        await p.sleep(80);
        await p.go(base + "#/" + s.page);
        await p.sleep(s.wait * 1000);
        if (s.press) await p.eval(`(() => { ${HELP} ${s.press}.click(); })()`);
        if (s.after) await p.sleep(s.after * 1000);
        const key = size === "wide" ? name : `phone-${name}`;
        if (s.stops) marks[key] = await long(p, device, s, BAR);
        if (s.marks) marks[key] = { ...marks[key], ...(await p.eval(`(() => { ${HELP} return ${s.marks}; })()`)) };
        const seen = await p.eval(`(document.body.innerText.match(/\\b(?!(?:0|10|127)\\.|192\\.168\\.|198\\.51\\.100\\.|203\\.0\\.113\\.|192\\.0\\.2\\.)\\d{1,3}(?:\\.\\d{1,3}){3}\\b/g) ?? []).length`);
        if (seen) throw new Error(`${lang}/${name}: a real address is on the page`);
        await p.shot(join(out, `${size}-${name}.webp`), { quality: 62 });
        process.stdout.write(`${lang} ${size}-${name}  `);
      }
      await p.close();
    }
    if (only && only !== "customer") {
      save();
      continue;
    }
    // the page a customer gets, on a phone
    const device = { width: 390, height: 844, scale: 2, mobile: true }, p = await b.page(device);
    const customer = await signIn(p, lang);
    await p.cmd("Emulation.setUserAgentOverride", { userAgent: "Mozilla/5.0 (iPhone; CPU iPhone OS 26_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.0 Mobile/15E148 Safari/604.1", acceptLanguage: lang, platform: "iPhone" });
    await onCustomerPage(p);
    await p.go(customer);
    await p.sleep(2500);
    await p.eval(`(() => { const d = document.querySelector("dialog[open]"); d?.close(); })()`);
    await p.sleep(1800);
    marks["phone-customer"] = await long(p, device, { stops: `[$("#routes")]` }, 14);
    await p.shot(join(out, "phone-customer.webp"), { quality: 62 });
    await p.close();
    save();
    console.log(`${lang} customer`);
  }
} finally {
  await b.close();
}
