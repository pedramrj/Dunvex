import { useEffect } from "react";

const DELAY = 400; // a pointer only passing over a button opens nothing
const WARM = 300; // after one tooltip, the next opens at once and without the fade
const EDGE = 8; // kept this far inside the window

/**
 * The tooltips of the whole interface. Any element with data-tip shows its
 * text on hover (a mouse: touch has no hover) and on keyboard focus.
 *
 * One bubble, in a layer above everything, so no overflow-hidden parent, sticky
 * header or window edge cuts it. It opens above its element, or below when
 * there is no room above; beside it for .tip-side (the collapsed sidebar),
 * toward the page, or the other way when that side has no room. A click, a
 * scroll or Escape closes it, and it stays closed until the pointer leaves.
 */
export function Tooltips() {
  useEffect(() => {
    const tip = document.createElement("div");
    tip.className = "tooltip";
    tip.hidden = true;
    tip.dir = "auto";
    tip.setAttribute("aria-hidden", "true"); // the element's own label already says it
    document.body.appendChild(tip);

    let target: HTMLElement | null = null; // the element the tooltip is for (open or about to open)
    let muted: HTMLElement | null = null; // clicked or dismissed: silent until the pointer leaves it
    let timer = 0;
    let closedAt = -Infinity;

    const clamp = (v: number, lo: number, hi: number) => Math.max(lo, Math.min(v, hi));
    const tipOf = (n: EventTarget | null) => (n instanceof Element ? n.closest<HTMLElement>("[data-tip]") : null);

    const place = (el: HTMLElement) => {
      const r = el.getBoundingClientRect();
      const w = tip.offsetWidth;
      const h = tip.offsetHeight;
      const vw = document.documentElement.clientWidth;
      const vh = document.documentElement.clientHeight;
      let x: number;
      let y: number;
      let side: "top" | "bottom" | "left" | "right";
      if (el.classList.contains("tip-side")) {
        const right = r.right + 10;
        const left = r.left - 10 - w;
        const rtl = getComputedStyle(el).direction === "rtl";
        const roomRight = right + w <= vw - EDGE;
        const roomLeft = left >= EDGE;
        side = rtl ? (roomLeft || !roomRight ? "left" : "right") : roomRight || !roomLeft ? "right" : "left";
        x = side === "right" ? right : left;
        y = r.top + r.height / 2 - h / 2;
      } else {
        x = r.left + r.width / 2 - w / 2;
        y = r.top - 7 - h;
        side = "top";
        if (y < EDGE) {
          y = r.bottom + 7;
          side = "bottom";
        }
      }
      tip.style.left = `${Math.round(clamp(x, EDGE, vw - w - EDGE))}px`;
      tip.style.top = `${Math.round(clamp(y, EDGE, vh - h - EDGE))}px`;
      tip.dataset.side = side;
    };

    const hide = (warm = true) => {
      window.clearTimeout(timer);
      if (!tip.hidden && warm) closedAt = performance.now();
      tip.hidden = true;
      target = null;
    };

    const open = (el: HTMLElement, fade: boolean) => {
      const text = el.dataset.tip;
      if (target !== el || !text || !el.isConnected) return hide();
      tip.textContent = text;
      tip.classList.remove("in");
      tip.style.visibility = "hidden"; // laid out to be measured, not yet seen
      tip.hidden = false;
      place(el);
      tip.style.visibility = "";
      if (fade) {
        void tip.offsetWidth; // restart the fade on the reused bubble
        tip.classList.add("in");
      }
    };

    const show = (el: HTMLElement) => {
      if (el === target || el === muted || !el.dataset.tip) return;
      const warm = !tip.hidden || performance.now() - closedAt < WARM;
      hide(false);
      target = el;
      if (warm) open(el, false);
      else timer = window.setTimeout(() => open(el, true), DELAY);
    };

    const over = (e: PointerEvent) => {
      if (e.pointerType !== "mouse") return;
      const el = tipOf(e.target);
      if (el) show(el);
    };
    const out = (e: PointerEvent) => {
      if (e.pointerType !== "mouse") return;
      const to = e.relatedTarget instanceof Node ? e.relatedTarget : null;
      if (muted && !(to && muted.contains(to))) muted = null;
      if (target && !(to && target.contains(to))) hide();
    };
    const down = (e: PointerEvent) => {
      muted = tipOf(e.target);
      hide(false);
    };
    const focus = (e: FocusEvent) => {
      const el = tipOf(e.target);
      if (el && el === e.target && el.matches(":focus-visible")) show(el);
    };
    const blur = (e: FocusEvent) => {
      if (target && e.target === target) hide();
      if (muted && e.target === muted) muted = null;
    };
    const key = (e: KeyboardEvent) => {
      if (e.key === "Escape" && target) {
        muted = target;
        hide(false);
      }
    };
    const away = () => hide(false);

    document.addEventListener("pointerover", over);
    document.addEventListener("pointerout", out);
    document.addEventListener("pointerdown", down, true);
    document.addEventListener("focusin", focus);
    document.addEventListener("focusout", blur);
    document.addEventListener("keydown", key);
    window.addEventListener("scroll", away, { capture: true, passive: true });
    window.addEventListener("resize", away);
    window.addEventListener("hashchange", away);
    window.addEventListener("blur", away);
    return () => {
      window.clearTimeout(timer);
      document.removeEventListener("pointerover", over);
      document.removeEventListener("pointerout", out);
      document.removeEventListener("pointerdown", down, true);
      document.removeEventListener("focusin", focus);
      document.removeEventListener("focusout", blur);
      document.removeEventListener("keydown", key);
      window.removeEventListener("scroll", away, true);
      window.removeEventListener("resize", away);
      window.removeEventListener("hashchange", away);
      window.removeEventListener("blur", away);
      tip.remove();
    };
  }, []);
  return null;
}
