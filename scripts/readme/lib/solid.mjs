// Solid objects on tilted plates. The projection is parallel, so a whole face is one matrix: whatever is drawn on a
// face (a photograph, engraved words, slots) is drawn flat and laid down with it.
import { n } from "./svg.mjs";

const rad = (d) => (d * Math.PI) / 180;

/** The smallest outline around some points. */
function hull(points) {
  const p = [...points].sort((a, b) => a[0] - b[0] || a[1] - b[1]);
  const half = (list) => {
    const out = [];
    for (const c of list) {
      while (out.length > 1) {
        const [a, b] = out.slice(-2);
        if ((b[0] - a[0]) * (c[1] - a[1]) - (b[1] - a[1]) * (c[0] - a[0]) > 0) break;
        out.pop();
      }
      out.push(c);
    }
    return out.slice(0, -1);
  };
  return [...half(p), ...half(p.reverse())];
}

/** space: turn and tilt in degrees; x, y: where the plates' corner lies on the picture; mirrored: turned the other way,
 *  for a page that reads from right to left. u runs along a plate, v towards the reader, z up. */
export function space({ turn = 35, tilt = 30, scale = 1, x = 0, y = 0, mirrored = false }) {
  const c = Math.cos(rad(turn)) * scale, s = Math.sin(rad(turn)) * scale, t = Math.sin(rad(tilt)), up = Math.cos(rad(tilt)) * scale;
  const U = mirrored ? [c, -s * t] : [c, s * t], V = mirrored ? [s, c * t] : [-s, c * t];
  const at = (u, v, z = 0) => [x + u * U[0] + v * V[0], y + u * U[1] + v * V[1] - z * up];
  const m = (a, b, p) => `matrix(${[...a, ...b].map((k) => n(k, 4)).join(" ")} ${n(p[0], 2)} ${n(p[1], 2)})`;

  const ring = (u, v, w, d, r, z) => {
    const list = [];
    for (const [cu, cv, from] of [[u + w - r, v + r, -90], [u + w - r, v + d - r, 0], [u + r, v + d - r, 90], [u + r, v + r, 180]])
      for (let i = 0; i <= 6; i++) list.push(at(cu + r * Math.cos(rad(from + i * 15)), cv + r * Math.sin(rad(from + i * 15)), z));
    return list;
  };
  return {
    at, up,
    /** lays a drawing on the level z */
    flat: (z = 0) => m(U, V, at(0, 0, z)),
    /** stands a drawing on the wall that faces the reader, at v; its own y runs down from the level z */
    wall: (v, z = 0) => m(U, [0, up], at(0, v, z)),
    /** how far along the outline of a block its front edge stands, for the light on its walls */
    front: (w, d) => (mirrored ? (d * s) / (w * c + d * s) : (w * c) / (w * c + d * s)),
    /** the walls of a block as one shape; its top is drawn over it */
    walls: ({ u, v, w, d, h, r = 0, z = 0 }) =>
      `M${hull([...ring(u, v, w, d, r, z), ...ring(u, v, w, d, r, z + h)]).map((p) => `${n(p[0])} ${n(p[1])}`).join("L")}z`,
  };
}
