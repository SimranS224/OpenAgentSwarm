import { inlineDiff, type Ranges } from "@/lib/inline";
import type { FileLines, Hunk } from "@/lib/reviewTypes";

/** A line as drawn: its mark, its numbers before and after, its text, colours and changed words. */
export type Line = {
  k: " " | "+" | "-";
  o?: number;
  n?: number;
  text: string;
  tok?: number[] | 0;
  /** Its colours index the file's own lines (`blob`) rather than the change's palette. */
  blob?: boolean;
  hl?: Ranges;
  /** The file doesn't end with a newline after this line. */
  eof?: boolean;
};

export type Row =
  | { t: "hunk"; k: number; h: Hunk }
  | { t: "line"; l: Line }
  | { t: "pair"; a?: Line; b?: Line }
  | { t: "gap"; g: number; count?: number; up: boolean; down: boolean }
  | { t: "more"; hidden: number };

/** How many unchanged lines of a gap the reader opened, from its top (below the hunk before) and from its bottom. */
export type Opened = Map<number, { top: number; bottom: number }>;

/** A row's key by what it shows rather than where, so lines opened above a row leave it, and the button in it, in place. */
export function rowKey(r: Row): string {
  switch (r.t) {
    case "hunk":
      return `h${r.k}`;
    case "line":
      return `l${r.l.o ?? ""}-${r.l.n ?? ""}`;
    case "pair":
      return `p${r.a?.o ?? ""}-${r.b?.n ?? ""}`;
    case "gap":
      return `g${r.g}`;
    case "more":
      return "more";
  }
}

/** The key of an unchanged line's row, by its numbers before and after. */
export const lineKey = (split: boolean, o: number, n: number) => `${split ? "p" : "l"}${o}-${n}`;

const oFirst = (h: Hunk) => (h.oc ? h.o : h.o + 1);
const nFirst = (h: Hunk) => (h.nc ? h.n : h.n + 1);
const oLast = (h: Hunk) => oFirst(h) + h.oc - 1;
const nLast = (h: Hunk) => nFirst(h) + h.nc - 1;

/** The unchanged lines between hunks: gap g is before hunk g, and the last one after the last hunk, to the end. */
export function gaps(hunks: Hunk[], total?: number, side: "old" | "new" = "old"): { o: number; n: number; count?: number }[] {
  const out: { o: number; n: number; count?: number }[] = [];
  hunks.forEach((h, g) => {
    const prev = hunks[g - 1];
    const o = prev ? oLast(prev) + 1 : 1;
    const n = prev ? nLast(prev) + 1 : 1;
    out.push({ o, n, count: oFirst(h) - o });
  });
  const last = hunks[hunks.length - 1];
  if (last) {
    const count = total === undefined ? (endsFile(last) ? 0 : undefined) : Math.max(0, total - (side === "old" ? oLast(last) : nLast(last)));
    out.push({ o: oLast(last) + 1, n: nLast(last) + 1, count });
  }
  return out;
}

/** Whether a hunk reaches the end of its file: git gives three unchanged lines after the last change while it has them. */
function endsFile(h: Hunk): boolean {
  let after = 0;
  for (let i = h.lines.length - 1; i >= 0; i--) {
    const k = h.lines[i][0];
    if (k === "\\") return true;
    if (k !== " ") break;
    after++;
  }
  return after < 3;
}

/** The lines of one hunk with their numbers, the words changed in each removed line and the line replacing it marked. */
function hunkLines(h: Hunk): Line[] {
  const out: Line[] = [];
  let o = oFirst(h);
  let n = nFirst(h);
  h.lines.forEach((raw, i) => {
    const k = raw[0];
    if (k === "\\") {
      const last = out[out.length - 1];
      if (last) last.eof = true;
      return;
    }
    const tok = h.tok?.[i];
    const l: Line = { k: k as Line["k"], text: raw.slice(1), tok };
    if (k !== "+") l.o = o++;
    if (k !== "-") l.n = n++;
    out.push(l);
  });
  for (let i = 0; i < out.length; ) {
    if (out[i].k !== "-") {
      i++;
      continue;
    }
    let j = i;
    while (j < out.length && out[j].k === "-") j++;
    let e = j;
    while (e < out.length && out[e].k === "+") e++;
    for (let p = 0; p < Math.min(j - i, e - j); p++) {
      const d = inlineDiff(out[i + p].text, out[j + p].text);
      if (d) [out[i + p].hl, out[j + p].hl] = d;
    }
    i = e;
  }
  return out;
}

/** Removed lines beside the lines that replaced them, unchanged lines beside themselves. */
function paired(lines: Line[]): Row[] {
  const rows: Row[] = [];
  for (let i = 0; i < lines.length; ) {
    const l = lines[i];
    if (l.k === " ") {
      rows.push({ t: "pair", a: l, b: l });
      i++;
      continue;
    }
    let j = i;
    while (j < lines.length && lines[j].k === "-") j++;
    let e = j;
    while (e < lines.length && lines[e].k === "+") e++;
    for (let p = 0; p < Math.max(j - i, e - j); p++) rows.push({ t: "pair", a: i + p < j ? lines[i + p] : undefined, b: j + p < e ? lines[j + p] : undefined });
    i = e;
  }
  return rows;
}

/** Unchanged lines from the file's text at one side; `side` says which numbers index it. */
function plainLines(file: FileLines, side: "old" | "new", o: number, n: number, count: number): Line[] {
  const out: Line[] = [];
  for (let k = 0; k < count; k++) {
    const at = (side === "old" ? o : n) + k - 1;
    const text = file.lines[at];
    if (text === undefined) break;
    out.push({ k: " ", o: o + k, n: n + k, text, tok: file.tok?.[at], blob: true });
  }
  return out;
}

/**
 * A file's rows: each hunk's header and lines, between them the unchanged lines the reader opened and a row for those
 * still hidden, and past `cap` lines a row that says how many more there are.
 */
export function rowsOf({
  hunks,
  split,
  cap,
  opened,
  file,
  expandable,
}: {
  hunks: Hunk[];
  split: boolean;
  cap: number;
  opened: Opened;
  file?: FileLines & { side: "old" | "new" };
  expandable: boolean;
}): { rows: Row[]; lines: number } {
  const rows: Row[] = [];
  const gs = gaps(hunks, file?.lines.length, file?.side);
  let shown = 0;
  let hidden = 0;
  const put = (ls: Line[]) => {
    if (split) {
      for (const r of paired(ls)) {
        if (shown < cap) {
          rows.push(r);
          shown++;
        } else hidden++;
      }
      return;
    }
    for (const l of ls) {
      if (shown < cap) {
        rows.push({ t: "line", l });
        shown++;
      } else hidden++;
    }
  };
  const gap = (g: number) => {
    const at = gs[g];
    if (!expandable || !at) return;
    if (at.count === 0) return;
    const first = g === 0;
    const end = g === hunks.length;
    const open = opened.get(g) ?? { top: 0, bottom: 0 };
    const count = at.count;
    const all = count !== undefined && open.top + open.bottom >= count;
    if (file && (open.top || open.bottom)) {
      const top = count === undefined ? open.top : Math.min(open.top, count);
      put(plainLines(file, file.side, at.o, at.n, top));
      if (all) {
        put(plainLines(file, file.side, at.o + top, at.n + top, count! - top));
        return;
      }
    }
    if (shown < cap) rows.push({ t: "gap", g, count: count === undefined ? undefined : count - open.top - open.bottom, up: !end, down: !first });
    if (file && open.bottom && count !== undefined) {
      const from = count - open.bottom;
      put(plainLines(file, file.side, at.o + from, at.n + from, open.bottom));
    }
  };
  hunks.forEach((h, k) => {
    gap(k);
    const g = gs[k];
    const o = opened.get(k);
    const joined = !!file && !!g?.count && !!o && o.top + o.bottom >= g.count;
    if (shown < cap && !joined) rows.push({ t: "hunk", k, h });
    put(hunkLines(h));
  });
  gap(hunks.length);
  if (hidden) rows.push({ t: "more", hidden });
  return { rows, lines: shown + hidden };
}
