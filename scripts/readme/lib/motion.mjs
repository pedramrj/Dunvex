// Keyframes the scenes share. Every animation of a scene runs for its whole loop, so nothing drifts apart.
import { n, pct } from "./svg.mjs";

export const MOVE = "cubic-bezier(.62,0,.18,1)", OUT = "cubic-bezier(.2,.9,.25,1)", HOLD = "step-end";

/** Keyframes from a list of [second, css, easing towards the next]. */
export const frames = (name, loop, list) =>
  `@keyframes ${name}{${list.map(([t, css, ease]) => `${pct(t / loop)}{${css}${ease ? `;animation-timing-function:${ease}` : ""}}`).join("")}}`;

/** A layer that is there between two moments: it comes in over fade seconds and is gone at once when the next one covers it. */
export const layer = (name, loop, from, to, fade = 0.22) =>
  frames(name, loop, [[0, "opacity:0;visibility:hidden"], [from, "opacity:0;visibility:hidden"], [from + 0.01, "opacity:0;visibility:visible"], [from + fade, "opacity:1;visibility:visible"], [to, "opacity:1;visibility:visible"], [to + 0.01, "opacity:0;visibility:hidden"], [loop, "opacity:0;visibility:hidden"]]);

/** Switches a layer on and off without a fade, at the moments given as [from, to] pairs. */
export const cut = (name, loop, ...spans) => {
  const list = spans[0][0] > 0 ? [[0, "visibility:hidden", HOLD]] : [];
  for (const [from, to] of spans) list.push([from, "visibility:visible", HOLD], [to, `visibility:${to >= loop ? "visible" : "hidden"}`, HOLD]);
  if (list.at(-1)[0] < loop) list.push([loop, list.at(-1)[1]]);
  return frames(name, loop, list);
};

/** The progress of a cubic-bezier(a, b, c, d) at a moment p of its way. */
const eased = (a, b, c, d) => (p) => {
  const at = (u, v, t) => 3 * u * t * (1 - t) ** 2 + 3 * v * t * t * (1 - t) + t ** 3;
  let lo = 0, hi = 1;
  for (let i = 0; i < 30; i++) at(a, c, (lo + hi) / 2) < p ? (lo = (lo + hi) / 2) : (hi = (lo + hi) / 2);
  return at(b, d, lo);
};

/** A round window that opens from a point, the way the panel changes its theme. The circle that cuts stands still inside a
 *  group that grows, and what it shows shrinks by as much. A clip that moves by itself would be shorter, but not every
 *  Safari paints it again. */
export function iris(name, loop, [x, y], reach, [from, to, gone], picture) {
  const ease = eased(0.5, 0, 0.3, 1), count = Math.round((to - from) * 36), grow = [[0, "visibility:hidden"]], keep = [[0, "transform:none"]];
  for (let i = 1; i <= count; i++) {
    const s = Math.max(Number(ease(i / count).toFixed(4)), 0.001), t = from + ((i - 1) * (to - from)) / count;
    grow.push([t, `visibility:visible;transform:scale(${n(s, 4)})`]);
    keep.push([t, `transform:scale(${n(1 / s, 4)})`]);
  }
  grow.push([gone, "visibility:hidden"], [loop, "visibility:hidden"]);
  const run = (id) => `transform-origin:${n(x)}px ${n(y)}px;animation:${id} ${loop}s step-end infinite`;
  return {
    defs: `<clipPath id="${name}"><circle cx="${n(x)}" cy="${n(y)}" r="${reach}"/></clipPath>`,
    style: frames(name, loop, grow) + frames(`${name}i`, loop, keep),
    body: `<g visibility="hidden" style="${run(name)}"><g clip-path="url(#${name})"><g style="${run(`${name}i`)}">${picture}</g></g></g>`,
  };
}

export const shift = (x, y) => (x || y ? `transform:translate(${n(x, 2)}px,${n(y, 2)}px)` : "transform:none");
