// What the demo panel answers while it is photographed. The panel in the
// pictures is the real one; only its data is made up. It runs on a developer's
// computer without any core, so the parts that describe that computer are
// replaced with a small healthy fleet, at addresses kept for documentation.

const CITIES = {
  Istanbul: { city: "Istanbul", region: "Istanbul", cc: "TR", lat: 41.01, lon: 28.98 },
  Paris: { city: "Paris", region: "Île-de-France", cc: "FR", lat: 48.86, lon: 2.35 },
  Helsinki: { city: "Helsinki", region: "Uusimaa", cc: "FI", lat: 60.17, lon: 24.94 },
  Tehran: { city: "Tehran", region: "Tehran", cc: "IR", lat: 35.69, lon: 51.39 },
  Moscow: { city: "Moscow", region: "Moscow", cc: "RU", lat: 55.75, lon: 37.62 },
};

// the shop sells in the reader's own money: its code, and one Toman of the sample in its smallest unit
const MONEY = { fa: ["IRT", 1], ru: ["RUB", 0.09], zh: ["CNY", 0.0072], tr: ["TRY", 0.042], ar: ["AED", 0.0037], ur: ["PKR", 0.28] };

// seconds ago, kind, message: messages the panel really writes, so each language has its own words for them
const EVENTS = [
  [40, "user", "sahar connected for the first time; plan of 30 days started"],
  [900, "user", "pedram created 5 user(s) (family)"],
  [2100, "cert", "certificate issued for panel.example.com"],
  [4300, "node", "Helsinki updated to @VERSION"],
  [7600, "user", "parisa linked Telegram"],
  [11200, "node", "server Paris is reachable again"],
];

// Runs inside the page, before the panel: it wraps fetch and the live stream,
// and edits the answers on their way in.
function install({ version, cities, events, money: [code, rate] }) {
  const G = 2 ** 30, home = "203.0.113.24", now = () => Math.floor(Date.now() / 1000);
  const spread = (n) => { const x = Math.sin(n * 12.9898) * 43758.5453; return x - Math.floor(x); }; // the same number for the same user, every time
  const onlineOf = (u) => u.status === "active" && spread(u.id) < 0.74;
  const devicesOf = (u) => (onlineOf(u) ? 1 + (spread(u.id + 7) > 0.55 ? 1 : 0) : 0);
  const price = (v) => Math.round(v * rate);
  let online = null, devices = null;

  // any address that is not kept for documentation or private use becomes the demo server's
  const clean = (t) => t
    .replace(/\b(?!(?:0|10|127)\.|192\.168\.|172\.(?:1[6-9]|2\d|3[01])\.|198\.51\.100\.|203\.0\.113\.|192\.0\.2\.)\d{1,3}(?:\.\d{1,3}){3}\b/g, home)
    .replace(/Frankfurt/g, "Paris");
  const count = (d) => { if (d && online != null) { if (typeof d.online === "number") d.online = online; if (typeof d.devices === "number") d.devices = devices; } };

  const cores = ["dunvex-core", "xray", "sing-box"].map((name, i) => ({ name, installed: true, running: true, version: [version, "26.11.9", "1.14.4"][i], uptime: 1987200, restarts: 0, error: "", ...(i ? {} : { builtIn: true }) }));

  const user = (u) => {
    u.online = onlineOf(u);
    u.devices = devicesOf(u);
    if (!u.ipLimit) u.ipLimit = 3;
    const used = Math.round(u.dataLimit ? u.dataLimit * (0.08 + spread(u.id + 3) * 0.78) : (12 + spread(u.id + 5) * 90) * G);
    u.used = used; u.usedDown = Math.round(used * 0.91); u.usedUp = used - u.usedDown; u.lifetimeUsed = Math.round(used * 3.4);
    if (u.online) { u.speedDown = Math.round((0.1 + spread(u.id + 11) * 1.6) * 2 ** 20); u.speedUp = Math.round(u.speedDown * 0.13); u.lastOnlineAt = now() - 4; }
    else if (u.status !== "disabled") u.lastOnlineAt = now() - Math.round(1800 + spread(u.id + 13) * 80000);
  };
  const line = (x) => {
    if (!x.down) { x.down = Math.round((4 + spread(x.id + 21) * 60) * G); x.up = Math.round(x.down * 0.12); }
    if ("rateDown" in x && !x.rateDown) { x.rateDown = Math.round((0.4 + spread(x.id + 23) * 2) * 2 ** 20); x.rateUp = Math.round(x.rateDown * 0.14); }
  };
  const sales = (s) => {
    if (!s) return;
    Object.assign(s, { currencyCode: code, currency: "", total: price(s.total ?? 0), prevTotal: price(s.prevTotal ?? 0) });
    for (const k of ["byKind", "byMethod", "byPlan", "series"]) (s[k] ?? []).forEach((x) => { x.amount = price(x.amount); });
  };

  // the sample engine rests now and then; a busy panel never shows a rate of zero
  const flow = (d) => (d.live ?? []).forEach((p, i) => { if (!(p.down > 4e6)) { p.down = Math.round(19e6 + 5e6 * Math.sin(i / 5) + 3e6 * spread(i)); p.up = Math.round(p.down * 0.14); } });
  const edits = [
    [/^me(\?|$)/, (d) => { if (d.money && code !== "IRT") d.money = { base: code, currencies: [code], custom: [] }; }],
    [/^status/, (d) => { if (d.cores) Object.assign(d, { cores, problems: 0, outdated: 0 }); count(d); }],
    [/^overview/, (d) => {
      if (!d.system) return;
      Object.assign(d, { coreErrors: {}, cores, inboundErrs: 0, serverName: "Istanbul", serverCC: "TR" });
      count(d);
      Object.assign(d.system, {
        hostname: "istanbul", os: "Ubuntu 26.04 LTS", cores: 4, cpu: 22.6, load: [0.42, 0.38, 0.35],
        memTotal: 8 * G, memUsed: 2.9 * G, swapTotal: 2 * G, swapUsed: 0, diskTotal: 160 * G, diskUsed: 38 * G, uptime: 2003400, tcp: 418, udp: 96,
      });
      (d.history ?? []).forEach((x, i) => { x.cpu = 20 + 6 * Math.sin(i / 2.1) + 3 * Math.sin(i * 1.7); x.mem = 36 + Math.sin(i / 3); });
      for (const k of ["today", "month"]) if (d[k]) d[k] = { down: d[k].down * 14, up: d[k].up * 14 };
      (d.lines ?? []).forEach(line);
      flow(d);
    }],
    [/^inbounds(\?|$)/, (d) => Array.isArray(d) && d.forEach(line)],
    [/^nodes(\?|$)/, (d) => Array.isArray(d) && d.forEach((n) => { Object.assign(n, { tunnelError: "", cc: cities[n.name]?.cc, lastSeen: now() - 3 }); if (n.status) n.status.version = version; })],
    [/^versions/, (d) => { Object.assign(d, { latest: version, behind: 0 }); (d.servers ?? []).forEach((s) => { if (s.id === 0) s.name = "Istanbul"; s.version = version; s.behind = false; }); }],
    [/^network\/(users|replay\/)/, (d) => {
      (d.servers ?? []).forEach((s) => { if (s.id === 0) s.name = "Istanbul"; s.online = true; s.network = ""; s.place = cities[s.name] ?? s.place; });
      // most people come in at the main server, some at the two others
      (d.places ?? []).forEach((p, i) => p.devices?.forEach((x) => { x.via = [i % 4 === 1 ? 2 : i % 5 === 3 ? 3 : 0]; }));
    }],
    [/^network\/geo/, (d) => Object.assign(d, { ip: home, country: "Türkiye", countryCode: "TR", city: "Istanbul", lat: 41.01, lon: 28.98, isp: "Example Networks" })],
    [/^events/, (d) => Array.isArray(d) && d.splice(0, d.length, ...events.map(([ago, kind, message], i) => ({ id: 900 - i, at: now() - ago, kind, message: message.replace("@VERSION", version) })))],
    [/^health(\?|$)/, (d) => d.results?.forEach((r, i) => { r.status = "ok"; delete r.error; r.ms = 60 + Math.round(spread(i) * 120); r.name = r.name.replace(/^\p{RI}\p{RI} /u, "🇹🇷 "); })],
    [/^users(\?|$)/, (d) => { const l = Array.isArray(d) ? d : d.users; l?.forEach(user); }],
    [/^analytics\/live/, (d) => { count(d); flow(d); }],
    [/^analytics(\?|$)/, (d) => {
      const u = d.users, t = d.traffic;
      if (u) {
        (u.active ?? []).forEach((p, i) => { p.n = Math.round(24 + 9 * Math.sin((i - 7) / 24 * 2 * Math.PI) + 4 * spread(i) + i / 40); });
        Object.assign(u, { activeCount: 41, prevActive: 37, createdCount: 9, prevCreated: 6 });
        count(u);
        (u.top ?? []).forEach((x) => { x.up *= 5; x.down *= 5; });
      }
      if (t) {
        for (const p of [...(t.series ?? []), t.peak, t.total].filter(Boolean)) { p.up *= 14; p.down *= 14; }
        if (t.total) t.prev = { up: Math.round(t.total.up * 0.89), down: Math.round(t.total.down * 0.89) };
      }
      sales(d.sales);
      if (d.system) Object.assign(d.system, { cores, errors: {} });
      (d.servers ?? []).forEach((x) => { if (x.kind === "local") Object.assign(x, { name: "Istanbul", cc: "TR", mem: 36 }); });
      d.health?.results?.forEach((r) => { r.status = "ok"; delete r.error; });
    }],
  ];
  const edit = (path, text) => {
    text = clean(text);
    try {
      const d = JSON.parse(text);
      for (const [re, fn] of edits) if (re.test(path)) fn(d);
      return JSON.stringify(d);
    } catch { return text; }
  };

  const real = window.fetch;
  const first = async () => { // how many are online, once, before any page asks
    const r = await real((window.__DVX__?.base ?? "/panel/") + "api/users", { headers: { "X-Dunvex": "1" } });
    if (!r.ok) return;
    const l = await r.json(), all = Array.isArray(l) ? l : l.users ?? [];
    devices = all.reduce((n, u) => n + devicesOf(u), 0);
    online = all.filter(onlineOf).length;
  };
  window.fetch = async (url, opts) => {
    const s = String(url?.url ?? url), at = s.indexOf("/api/"), path = s.slice(at + 5);
    if (at < 0 || /^live/.test(path)) return real(url, opts);
    if (online == null && !/^(login|me)/.test(path)) await first().catch(() => {});
    const r = await real(url, opts);
    return new Response(r.status === 204 ? null : edit(path, await r.text()), { status: r.status, headers: { "Content-Type": r.headers.get("Content-Type") || "application/json" } });
  };
  const Stream = window.EventSource;
  window.EventSource = class extends Stream {
    addEventListener(type, fn, o) {
      super.addEventListener(type, (e) => {
        let data = e.data;
        if (typeof data === "string") { data = clean(data); try { const d = JSON.parse(data); count(d); count(d.live); if (type === "traffic.tick" && !d.down) { d.down = 21e6 * (d.secs || 1); d.up = 2.9e6 * (d.secs || 1); } data = JSON.stringify(d); } catch { /* as it is */ } }
        fn(typeof data === "string" ? new MessageEvent(type, { data }) : e);
      }, o);
    }
  };
}

/** The script to add to every new document of the demo panel. */
export const stage = (version, lang) => `(${install})(${JSON.stringify({ version, cities: CITIES, events: EVENTS, money: MONEY[lang] ?? ["USD", 0.001] })})`;

/**
 * The customer's page is written by the server, so its answer is edited on the
 * way: the server gets its city's name, flag and place on the map.
 */
export async function onCustomerPage(page) {
  // the page's own flat map: 2.829 units for a degree of longitude, 3.224 for one of latitude
  const at = (c) => ({ lat: c.lat, lon: c.lon, x: +(495.1 + c.lon * 2.829).toFixed(1), y: +(286.7 - c.lat * 3.224).toFixed(1), cc: c.cc });
  await page.cmd("Fetch.enable", { patterns: [{ urlPattern: "*", requestStage: "Response" }] });
  page.on("Fetch.requestPaused", async ({ requestId, responseStatusCode = 200, responseHeaders = [], resourceType, request }) => {
    try {
      if (responseStatusCode >= 300 || !(resourceType === "Document" || /\/live(\?|$)/.test(request.url))) return await page.cmd("Fetch.continueRequest", { requestId });
      const { body, base64Encoded } = await page.cmd("Fetch.getResponseBody", { requestId });
      let t = (base64Encoded ? Buffer.from(body, "base64").toString("utf8") : body).replace(/Frankfurt/g, "Paris");
      const host = t.match(/"servers":\[\{"lat":[^{}]*?"name":"([^"]+)"/)?.[1];
      t = t.replace(/"servers":\[(\{"lat":[^\]]*)\]/g, (_, l) => `"servers":${JSON.stringify(JSON.parse(`[${l}]`).map((s) => { const name = s.name === host ? "Istanbul" : s.name; return { ...s, ...(CITIES[name] ? at(CITIES[name]) : {}), name }; }))}`);
      if (host) t = t.replaceAll(`"${host}"`, '"Istanbul"').replaceAll(`>${host}<`, ">Istanbul<").replace(/_flag\/[a-z]{2}\.svg(?:\?v=\d+)?(?="[^>]*><bdi>Istanbul)/g, "_flag/tr.svg");
      await page.cmd("Fetch.fulfillRequest", { requestId, responseCode: responseStatusCode, body: Buffer.from(t).toString("base64"), responseHeaders: responseHeaders.filter((h) => !/^content-(length|encoding)$/i.test(h.name)) });
    } catch { await page.cmd("Fetch.continueRequest", { requestId }).catch(() => {}); }
  });
}
