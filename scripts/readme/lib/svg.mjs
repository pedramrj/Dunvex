// Small helpers the scenes share: colours of the Signal Console design, numbers, timing and the machined plate.
export const C = {
  bg: "#08090b", bg2: "#0d0f12", surface: "#121317", surface2: "#17191d", border: "#22252b", border2: "#2d3138",
  text: "#ece9e2", text2: "#aaa69c", text3: "#8a867d", action: "#2f6af0", led: "#3d8bff", ok: "#3ad48a",
  warn: "#ffb23f", bad: "#ff4f5e", pause: "#a48bff", cyan: "#24cfd2", platinum: "#cdd2da", tick: "#e6e8ec",
  reality: "#ff5a66", cdn: "#3d8bff", udp: "#ffb23f", classic: "#3ad48a", tunnel: "#a48bff",
};

export const n = (v, p = 1) => {
  const k = 10 ** p, s = String(Math.round(v * k) / k);
  return s.replace(/^(-?)0\./, "$1.");
};
export const pct = (v) => `${n(v * 100, 2)}%`;

/** path draws outlined text (the result of outline()). */
export const ink = (t, fill, extra = "") => `<path${extra ? ` ${extra}` : ""} fill="${fill}" d="${t.d}"/>`;

/** track writes the keyframes of a property that holds one value per state and changes over a short moment.
 *  steps: [{at, value}] with at in 0…1; fade: how long a change takes, in the same unit. */
export function track(name, prop, steps, fade) {
  const out = [];
  steps.forEach((s, i) => {
    const next = steps[(i + 1) % steps.length];
    const end = i + 1 < steps.length ? next.at : 1;
    out.push([s.at + (i ? fade : 0), s.value], [end, s.value]);
  });
  const seen = new Map(out.map(([a, v]) => [pct(Math.min(a, 1)), v]));
  return `@keyframes ${name}{${[...seen].map(([a, v]) => `${a}{${prop}:${v}}`).join("")}}`;
}

/** plate is the ground of every scene: an anodised panel with a lit top edge. It stays a hair inside the picture: at some
 *  widths a browser lets an edge at 0 spill into the pixels beside the picture, and every frame darkens them more. */
export function plate(w, h, r = 28) {
  const hair = 0.1, card = `x="${hair}" y="${hair}" width="${n(w - 2 * hair)}" height="${n(h - 2 * hair)}" rx="${r}"`;
  return {
    defs:
      `<linearGradient id="pl" x2="0" y2="1"><stop stop-color="#121419"/><stop offset=".5" stop-color="#0a0b0e"/><stop offset="1" stop-color="#08090b"/></linearGradient>` +
      `<linearGradient id="ed"><stop stop-color="${C.platinum}" stop-opacity="0"/><stop offset=".3" stop-color="${C.platinum}" stop-opacity=".55"/><stop offset=".7" stop-color="${C.platinum}" stop-opacity=".55"/><stop offset="1" stop-color="${C.platinum}" stop-opacity="0"/></linearGradient>` +
      `<clipPath id="cp"><rect ${card}/></clipPath>`,
    back: `<rect ${card} fill="url(#pl)"/>`,
    front:
      `<rect x="${n(hair + 0.75)}" y="${n(hair + 0.75)}" width="${n(w - 2 * hair - 1.5)}" height="${n(h - 2 * hair - 1.5)}" rx="${r - 0.75}" fill="none" stroke="${C.border}" stroke-width="1.5"/>` +
      `<path d="M${r} .9H${w - r}" stroke="url(#ed)" stroke-width="1.6"/>`,
  };
}

export const esc = (s) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/"/g, "&quot;");

/** svg puts a picture together, and refuses what a browser would get wrong without a word: of two animations or two parts
 *  with one name it takes the last, and Safari does not always paint again what moves inside <defs>, a clip for example. */
export function svg(w, h, title, style, defs, body) {
  if (defs.includes("animation:")) throw new Error(`${title}: something moves inside <defs>`);
  for (const [what, all] of [["animation", style.matchAll(/@keyframes ([\w-]+)/g)], ["id", (defs + body).matchAll(/ id="([^"]+)"/g)]]) {
    const names = Array.from(all, (m) => m[1]), twice = names.filter((x, i) => names.indexOf(x) !== i);
    if (twice.length) throw new Error(`${title}: the same ${what} twice: ${twice.join(", ")}`);
  }
  return (
    `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${w} ${h}" width="${w}" height="${h}" fill="none" role="img" aria-label="${title}">` +
    `<title>${title}</title><style>${style}</style><defs>${defs}</defs>${body}</svg>\n`
  );
}
