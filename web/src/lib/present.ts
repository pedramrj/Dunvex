// Presentation mode covers whatever a page marks as sensitive, and this finds the rest: an address, a link, an ID or a key
// inside a sentence, a log line, an error, a field or a tooltip. The browser paints a bar over the words (CSS custom
// highlights), so the text on the page is never changed. A browser without highlights still hides everything that is marked.

const D = "[\\d۰-۹٠-٩]"; // a digit as people type it here: a customer's card number comes in Persian ones too
const patterns = [
  String.raw`\b[a-z][a-z0-9+.-]{0,30}:\/\/(?!(?:raw\.githubusercontent|github)\.com\/|t\.me\/\.|[.…،,])[^\s<>"'»]+`, // a link of any kind, a config too, but not Dunvex's own public address
  String.raw`(?<!\w|\d\.)(?:\d{1,3}\.){3}\d{1,3}(?:[:/]\d+)?(?!\w|\.\d)`, // IPv4, with its port or prefix, also in a range or a host name
  String.raw`(?<!\d)(?<!(?<![a-z])\d{1,3}-)(?:\d{1,3}-){3}\d{1,3}(?!\d|-\d)`, // and the way a data centre writes one into a server's name
  String.raw`(?<![\w:.])\[?(?:(?:[0-9a-f]{1,4}:){7}[0-9a-f]{1,4}|(?:[0-9a-f]{1,4}:){1,6}(?::[0-9a-f]{1,4}){1,6}|(?:[0-9a-f]{1,4}:){2,7}:)(?:\]:\d+|\]|\/\d+)?(?!\w|:[\w:])`, // IPv6, also before the colon of "address: reason"
  String.raw`\b[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}\b`, // a user's ID
  String.raw`(?<![\w+/-])(?=[\w+/-]*\d)(?=[\w+/-]*[a-z])[\w+/-]{32,}={0,2}(?![\w+/=-])`, // a key or a token
  String.raw`(?<![\w.+-])[\w.+-]+@(?:[a-z0-9-]+\.)+[a-z][a-z0-9-]*\b`, // an e-mail address
  String.raw`(?<![\w/])@(?!botfather\b)[a-z]\w{3,31}\b(?!\/)|\bt\.me\/[\w+/-]+|(?:\btelegram[ _]|\bchat |\bbot \()-?\d{5,}`, // someone on Telegram, by name or by number
  String.raw`\bwa\.me\/\d+|(?<![\w.+۰-۹٠-٩-])(?:(?:\+|[0۰٠]{2})${D}(?:[ ()_-]{0,2}${D}){8,14}|[0۰٠]${D}{2,3}[ _-]?${D}{3}[ _-]?${D}{2}[ _-]?${D}{2}|[0۰٠]${D}{2}[ _-]?${D}{4}[ _-]?${D}{4})(?![\w۰-۹٠-٩-]|\.\d)`, // a phone number
  // and what is left of a phone number or an e-mail address in a user's name: the shop and an import take one for it, without + and @
  String.raw`(?<![\w.+-])(?:(?:98_?9|7_?[79]|90_?5|86_?1_?\d|92_?3|20_?1)(?:[_-]?\d){9}|(?:9[67][16]_?5|84_?\d|375_?\d|998_?\d)(?:[_-]?\d){8}|993_?6(?:[_-]?\d){7}|95_?9(?:[_-]?\d){7,9}|9[0-39]\d{8})(?![\w-]|\.\d)`,
  String.raw`(?<![\w.-])[\w.-]*[a-z0-9_](?:(?:gmail|yahoo|hotmail|outlook|icloud|protonmail|ymail|qq|163)\.com|yandex\.(?:com|ru)|mail\.ru|proton\.me)(?![\w-]|\.\w)`,
  String.raw`(?<![\w.۰-۹٠-٩-])(?:${D}{4}(?:[ -]?${D}{4}){3}(?:[ -]?${D}{1,3})?|[a-z]{2}\d{2}(?:[ -]?\d{4}){3,6}(?:[ -]?\d{1,3})?|\d{4,6}\*{4,}\d{4})(?![\w۰-۹٠-٩-]|\.\d)`, // a bank card, masked or not, or an IBAN
  String.raw`(?<![\w.-])(?:[\w-]+\.)+(?:trycloudflare\.com|workers\.dev)\b`, // a tunnel's or a Worker's name, a new one at every start
];
// in a log every name of a site or a server: the panel's own from before, and where its users go. A file has a dot too,
// and can be named after a server: old.example.net.sql
const FILE = String.raw`(?:conf|crt|dat|db|exe|go|gz|json|key|log|mmdb|pem|service|sock|sql|tar|txt|ya?ml|zip)\b`;
const HOST = String.raw`(?<![\w.-])(?:[\w-]{1,63}\.){1,9}(?!${FILE})[a-z](?:[a-z-]{0,61}[a-z])(?![a-z0-9]|\.(?!${FILE})\w)`;
let PRIVATE: RegExp, LOG: RegExp, known = "";
let again: (() => void) | null = null; // reads the page once more, while the mode is on

/** keepPrivate adds the panel's own domains, with every name under them: whoever looks one up has the address. The server
 * lists them when the panel opens, and the one in the address bar counts for everybody. */
export function keepPrivate(names: string[] = []) {
  const here = (globalThis.location?.hostname ?? "").replace(/^[^.]+\.(?=.+\.)/, ""); // example.com for panel.example.com
  const own = [...names, /\.[^.\d][^.]*$/.test(here) ? here : ""].filter(Boolean).map((n) => n.replace(/[^\w-]/g, "\\$&"));
  // a backup and a certificate's folder are named after a domain, with more behind it: example.com-20261216, example.com_ecc
  const all = [...patterns, ...own.map((n) => String.raw`(?<![\w-])(?:[\w-]{1,63}\.){0,9}${n}(?![a-z0-9])`)].join("|");
  if (all === known) return;
  known = all;
  PRIVATE = new RegExp(all, "gi");
  LOG = new RegExp(all + "|" + HOST, "gi");
  again?.();
}
keepPrivate();

/** privateParts returns the [start, end] of everything in a text, or in a log, that a stranger must not read. */
export const privateParts = (text: string, log = false): [number, number][] => [...text.matchAll(log ? LOG : PRIVATE)].map((m) => [m.index, m.index + m[0].length]);

/** masked puts dots in their place, for what the browser or a canvas draws on its own. */
export const masked = (text: string, log = false): string => text.replace(log ? LOG : PRIVATE, "•••");

/** presenting tells whether the mode is on: data-present on the root, set by the setting and by mission control's showcase. */
export const presenting = () => document.documentElement.dataset.present === "on";

/** onPresenting calls f whenever the mode goes on or off, before the next frame, until the function it returns is called. */
export function onPresenting(f: () => void): () => void {
  const watch = new MutationObserver(f);
  watch.observe(document.documentElement, { attributeFilter: ["data-present"] });
  return () => watch.disconnect();
}

/** short cuts a text that has little room. In presentation mode it covers the text first: half a name is not found later.
 * A page that uses it draws itself again when the mode changes: useSyncExternalStore(onPresenting, presenting). */
export function short(text: string, most: number): string {
  if (presenting()) text = masked(text);
  return text.length > most ? text.slice(0, most - 1) + "…" : text;
}

type Field = HTMLInputElement | HTMLTextAreaElement;
const isField = (n: Node | null): n is Field => n instanceof HTMLInputElement || n instanceof HTMLTextAreaElement;

// a text on the page is often several pieces side by side: React makes one of every value, and a long address has a
// <wbr> where it may break
const isPiece = (n: Node | null): n is ChildNode => n instanceof CharacterData || (n instanceof Element && n.localName === "wbr");
function sentence(n: Node): Text[] {
  let p: Node = n;
  while (isPiece(p.previousSibling)) p = p.previousSibling;
  const all: Text[] = [];
  for (let q: Node | null = p; isPiece(q); q = q.nextSibling) if (q instanceof Text) all.push(q);
  return all;
}

/** hide covers them everywhere on the page, and in whatever appears later, until the function it returns is called. */
function hide(): () => void {
  const paint = typeof Highlight === "undefined" || !CSS.highlights ? null : new Highlight();
  const found = new Map<Node, StaticRange[]>();
  const drop = (n: Node) => {
    found.get(n)?.forEach((r) => paint?.delete(r));
    found.delete(n);
    if (!(n instanceof Element) || n.isConnected) return;
    titles.delete(n);
    if (n instanceof HTMLAnchorElement) back(n);
  };
  // a highlight can't reach into a field, so a field is marked and the style sheet covers its value. The hint in its place
  // is an example, but in a [data-log] it can be what the server uses now
  const field = (f: Field) => {
    const log = !!f.closest("[data-log]");
    f.toggleAttribute("data-private", privateParts(f.value || (log ? f.placeholder : ""), log).length > 0);
  };
  // nor into a list that is closed, or the words of a drawing: a server can be named after its address
  const label = (e: Element) => e.toggleAttribute("data-private", privateParts(e instanceof HTMLSelectElement ? Array.from(e.options, (o) => o.text).join("\n") : e.textContent ?? "").length > 0);
  // and a title is drawn by the browser itself, so this one is changed, until the mode ends
  const titles = new Map<Element, [own: string, shown: string]>();
  const title = (e: Element) => {
    const shown = e.getAttribute("title") ?? "", before = titles.get(e);
    const own = before?.[1] === shown ? before[0] : shown, m = own && e.closest(".sensitive") ? "•••" : masked(own, !!e.closest("[data-log]"));
    if (m === shown) return;
    titles.set(e, [own, m]);
    e.setAttribute("title", m);
  };
  // the browser also shows where a link leads while the pointer is on it, so the address waits here and a click opens it.
  // Not if the link itself is covered: a receipt or a customer's picture would be open in the next tab
  const links = new Map<HTMLAnchorElement, string>();
  const link = (a: HTMLAnchorElement) => {
    const to = a.getAttribute("href");
    if (!to || to.startsWith("#") || !privateParts(a.href).length) return;
    links.set(a, to);
    a.removeAttribute("href");
    a.setAttribute("role", "link");
    a.tabIndex = 0;
  };
  const back = (a: HTMLAnchorElement) => {
    const to = links.get(a);
    if (!to || !links.delete(a)) return;
    if (!a.hasAttribute("href")) a.setAttribute("href", to);
    a.removeAttribute("role");
    a.removeAttribute("tabindex");
  };
  const follow = (e: Event) => {
    const a = e.target instanceof Element ? e.target.closest("a") : null, to = a && links.get(a);
    if (!to || e.defaultPrevented || (e instanceof KeyboardEvent && (e.key !== "Enter" || e.target !== a))) return;
    if (a.matches(".sensitive") || a.querySelector(".sensitive")) return;
    const way = a.cloneNode() as HTMLAnchorElement;
    way.setAttribute("href", to);
    way.click();
  };
  document.addEventListener("click", follow);
  document.addEventListener("keydown", follow);
  const read = (n: Node) => {
    if (n instanceof HTMLAnchorElement) link(n);
    if (n instanceof Element && n.hasAttribute("title")) title(n);
    if (isField(n)) return void field(n);
    if (isField(n.parentNode)) return void field(n.parentNode);
    if (!isPiece(n)) return;
    const around = n.parentElement?.closest(".sensitive, [data-log], select, svg text"), marked = around?.matches(".sensitive"), log = around?.matches("[data-log]");
    if (around && !marked && !log) return void label(around);
    const pieces = sentence(n), text = pieces.map((p) => p.data).join("");
    const whole = marked ? [[0, text.length]] : privateParts(text, log);
    let at = 0;
    for (const p of pieces) {
      const from = at, to = (at += p.length);
      const parts = whole.filter(([a, b]) => a < to && b > from).map(([a, b]) => [Math.max(a - from, 0), Math.min(b, to) - from]);
      if (pieces.length > 1 && !marked) parts.push(...privateParts(p.data, log)); // private on its own, whatever stands beside it
      const ranges = parts.map(([a, b]) => new StaticRange({ startContainer: p, startOffset: a, endContainer: p, endOffset: b }));
      drop(p);
      if (ranges.length) found.set(p, ranges);
      ranges.forEach((r) => paint?.add(r));
    }
  };
  const each = (root: Node, f: (n: Node) => void) => {
    f(root);
    const walk = document.createTreeWalker(root, NodeFilter.SHOW_TEXT | NodeFilter.SHOW_ELEMENT);
    while (walk.nextNode()) f(walk.currentNode);
  };
  each(document.body, read);
  // an observer runs before the next frame is painted, so nothing new is ever shown first
  const watch = new MutationObserver((changes) => {
    for (const c of changes) {
      if (c.type !== "childList") read(c.target);
      c.removedNodes.forEach((n) => each(n, drop));
      c.addedNodes.forEach((n) => each(n, read));
      for (const n of [c.previousSibling, c.nextSibling]) if (n?.isConnected) read(n); // what is left of a text reads differently
    }
  });
  watch.observe(document.body, { subtree: true, childList: true, characterData: true, attributeFilter: ["value", "placeholder", "title", "href"] });
  if (paint) CSS.highlights.set("private", paint);
  again = () => each(document.body, read);
  return () => {
    again = null;
    watch.disconnect();
    CSS.highlights?.delete("private");
    document.removeEventListener("click", follow);
    document.removeEventListener("keydown", follow);
    [...links.keys()].forEach(back);
    titles.forEach(([own, m], e) => e.getAttribute("title") === m && e.setAttribute("title", own));
  };
}

/** followPresentation covers the page while the mode is on. */
export function followPresentation() {
  let stop: (() => void) | null = null;
  const keep = () => {
    if (presenting() === !!stop) return;
    stop?.();
    stop = presenting() ? hide() : null;
  };
  onPresenting(keep);
  keep();
}
