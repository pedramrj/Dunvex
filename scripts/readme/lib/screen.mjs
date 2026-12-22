// A terminal's screen, as far as the installer uses one: it takes what a program writes and has the cells that a
// terminal would show at that moment, in the form lib/term.mjs draws.
import { palette } from "./term.mjs";

const hex = (r, g, b) => "#" + [r, g, b].map((v) => v.toString(16).padStart(2, "0")).join("");

export class Screen {
  constructor(cols, rows) {
    Object.assign(this, { cols, rows, r: 0, c: 0, full: false, rest: "", other: false });
    this.pen = { fg: "", bg: "", bold: false };
    this.main = this.empty();
    this.cells = this.main;
  }
  row() {
    return Array.from({ length: this.cols }, () => ({ c: " ", fg: "", bg: this.pen.bg, bold: false }));
  }
  empty() {
    return Array.from({ length: this.rows }, () => this.row());
  }
  text(r) {
    return this.cells[r].map((x) => x.c).join("");
  }
  down() {
    if (this.r < this.rows - 1) return void this.r++;
    this.cells.shift();
    this.cells.push(this.row());
  }
  put(ch) {
    if (this.full) {
      this.c = 0;
      this.down();
    }
    this.cells[this.r][this.c] = { c: ch, ...this.pen };
    this.full = this.c === this.cols - 1;
    if (!this.full) this.c++;
  }
  /** Takes the next piece of what the program writes; a sequence that is cut in two waits for its other half. */
  feed(text) {
    text = this.rest + text;
    this.rest = "";
    for (const m of text.matchAll(/\x1b\[([?>=]?)([0-9;]*)([@-~])|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[^[\]]|(\x1b(?:\[[?>=]?[0-9;]*)?$)|([\s\S])/gu)) {
      const [, mark, numbers, what, half, ch] = m;
      if (half) this.rest = half;
      else if (ch) this.letter(ch);
      else if (what) this.order(mark, numbers.split(";").map((v) => (v ? Number(v) : undefined)), what);
    }
  }
  letter(ch) {
    if (ch >= " ") return this.put(ch);
    this.full = false;
    if (ch === "\n") this.down();
    else if (ch === "\r") this.c = 0;
    else if (ch === "\b") this.c = Math.max(0, this.c - 1);
  }
  order(mark, p, what) {
    const [a, b] = p, by = a ?? 1, keep = (v, most) => Math.min(Math.max(v, 0), most - 1);
    this.full = false;
    if (what === "m") this.colour(p.map((v) => v ?? 0));
    else if (what === "H") [this.r, this.c] = [keep(by - 1, this.rows), keep((b ?? 1) - 1, this.cols)];
    else if (what === "A") this.r = keep(this.r - by, this.rows);
    else if (what === "B") this.r = keep(this.r + by, this.rows);
    else if (what === "C") this.c = keep(this.c + by, this.cols);
    else if (what === "D") this.c = keep(this.c - by, this.cols);
    else if (what === "G") this.c = keep(by - 1, this.cols);
    else if (what === "K") this.cells[this.r].splice(this.c, this.cols, ...this.row().slice(this.c));
    else if (what === "J") for (let r = a === 2 ? 0 : this.r + 1; r < this.rows; r++) this.cells[r] = this.row();
    else if ((what === "h" || what === "l") && mark === "?" && a === 1049) {
      this.other = what === "h"; // the screen a full-screen program has for itself
      this.cells = this.other ? this.empty() : this.main;
    }
  }
  colour(p) {
    for (let i = 0; i < p.length; i++) {
      const v = p[i];
      if (v === 0) this.pen = { fg: "", bg: "", bold: false };
      else if (v === 1 || v === 22) this.pen.bold = v === 1;
      else if (v === 39) this.pen.fg = "";
      else if (v === 49) this.pen.bg = "";
      else if (v === 38 || v === 48) {
        const rgb = p[i + 1] === 2;
        this.pen[v === 38 ? "fg" : "bg"] = rgb ? hex(p[i + 2], p[i + 3], p[i + 4]) : palette(p[i + 2]);
        i += rgb ? 4 : 2;
      }
    }
    this.pen = { ...this.pen };
  }
}
