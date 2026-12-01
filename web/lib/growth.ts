/**
 * The code growing: a repository's map at a sample of its accepted changes, laid out as the code map's treemap, with
 * every file keeping its place in the order it has at the end, so tiles appear and grow where they will stay rather
 * than jumping around as sizes change.
 */

import type { Rect } from "./codemap";
import type { Step } from "./history";

export type GFile = { path: string; size: number; task?: string; author?: string };
export type Frame = { step: Step; files: GFile[] };

/** At most this many maps are read for one repository, fewer for a large one. */
export const MAX_FRAMES = 40;
const FILE_BUDGET = 60_000;

/** How many changes to read a map at, for a repository whose head has `files` files. */
export function frameBudget(files: number, steps: number): number {
  return Math.max(1, Math.min(steps, MAX_FRAMES, Math.max(8, Math.floor(FILE_BUDGET / Math.max(1, files)))));
}

/** Changes evenly spread over a repository's history, its first and its latest always among them. */
export function sampleSteps(steps: Step[], n: number): Step[] {
  if (steps.length <= n) return steps.slice();
  const out: Step[] = [];
  for (let k = 0; k < n; k++) out.push(steps[Math.round((k * (steps.length - 1)) / Math.max(1, n - 1))]);
  return [...new Set(out)];
}

/** An order to read samples in so a partial set already spans the history: the ends, then halves, quarters, … */
export function bisectOrder<T>(list: T[]): T[] {
  if (list.length <= 2) return list.slice().reverse();
  const out: number[] = [list.length - 1, 0];
  const seen = new Set(out);
  for (let parts = 2; out.length < list.length; parts *= 2)
    for (let k = 1; k < parts; k += 2) {
      const i = Math.round((k * (list.length - 1)) / parts);
      if (!seen.has(i)) {
        seen.add(i);
        out.push(i);
      }
    }
  return out.map((i) => list[i]);
}

/** The loaded frame to show at a moment: the latest one whose change was accepted by then and not dropped by then. */
export function frameAt(frames: Frame[], at: number): Frame | undefined {
  let best: Frame | undefined;
  for (const f of frames) if (f.step.at <= at && !(f.step.dropped !== undefined && f.step.dropped <= at) && (!best || f.step.at > best.step.at)) best = f;
  return best;
}

export type Box = Rect & { path: string; name: string; depth: number };
export type Layout = { files: Map<string, Box & { f: GFile }>; dirs: Map<string, Box> };

/** Each path's weight in the order layouts keep: its largest size across the frames, a folder's the sum of its files'. */
export function weights(frames: Frame[]): Map<string, number> {
  const w = new Map<string, number>();
  for (const fr of frames)
    for (const f of fr.files) {
      const v = Math.max(1, f.size);
      if ((w.get(f.path) ?? 0) < v) w.set(f.path, v);
    }
  const dirs = new Map<string, number>();
  for (const [p, v] of w) {
    const parts = p.split("/");
    for (let i = 1; i < parts.length; i++) {
      const d = "\u0000" + parts.slice(0, i).join("/");
      dirs.set(d, (dirs.get(d) ?? 0) + v);
    }
  }
  for (const [d, v] of dirs) w.set(d, v);
  return w;
}

type Node = { name: string; path: string; weight: number; dirs: Map<string, Node>; files: GFile[] };

function treeOf(files: GFile[]): Node {
  const root: Node = { name: "", path: "", weight: 0, dirs: new Map(), files: [] };
  for (const f of files) {
    const parts = f.path.split("/");
    let d = root;
    d.weight += Math.max(f.size, 1);
    for (const p of parts.slice(0, -1)) {
      let next = d.dirs.get(p);
      if (!next) {
        next = { name: p, path: d.path ? `${d.path}/${p}` : p, weight: 0, dirs: new Map(), files: [] };
        d.dirs.set(p, next);
      }
      next.weight += Math.max(f.size, 1);
      d = next;
    }
    d.files.push(f);
  }
  return root;
}

/** Squarified tiles (Bruls, Huizing, van Wijk) of items in the order given, which the caller keeps fixed. */
function squarify<T>(items: { value: number; data: T }[], r: Rect): (Rect & { data: T })[] {
  const out: (Rect & { data: T })[] = [];
  const total = items.reduce((s, i) => s + i.value, 0);
  if (!total || r.w <= 0 || r.h <= 0) return out;
  const scale = (r.w * r.h) / total;
  const rest = items.map((i) => ({ data: i.data, area: i.value * scale }));
  let { x, y, w, h } = r;
  let row: typeof rest = [];
  let rowSum = 0;
  let rowMin = Infinity;
  let rowMax = 0;
  const worst = (sum: number, min: number, max: number, side: number) => Math.max((side * side * max) / (sum * sum), (sum * sum) / (side * side * min));
  const place = () => {
    if (w >= h) {
      const cw = rowSum / h;
      let cy = y;
      for (const t of row) {
        const th = t.area / cw;
        out.push({ data: t.data, x, y: cy, w: cw, h: th });
        cy += th;
      }
      x += cw;
      w -= cw;
    } else {
      const ch = rowSum / w;
      let cx = x;
      for (const t of row) {
        const tw = t.area / ch;
        out.push({ data: t.data, x: cx, y, w: tw, h: ch });
        cx += tw;
      }
      y += ch;
      h -= ch;
    }
    row = [];
    rowSum = 0;
    rowMin = Infinity;
    rowMax = 0;
  };
  let i = 0;
  while (i < rest.length) {
    const it = rest[i];
    const side = Math.min(w, h);
    if (!row.length || worst(rowSum + it.area, Math.min(rowMin, it.area), Math.max(rowMax, it.area), side) <= worst(rowSum, rowMin, rowMax, side)) {
      row.push(it);
      rowSum += it.area;
      rowMin = Math.min(rowMin, it.area);
      rowMax = Math.max(rowMax, it.area);
      i++;
    } else place();
  }
  if (row.length) place();
  return out;
}

/** A frame's treemap: folders framed with room for their names down to `maxDepth`, files inside, each in the fixed order. */
export function layoutOf(files: GFile[], r: Rect, order: Map<string, number>, maxDepth = 4): Layout {
  const out: Layout = { files: new Map(), dirs: new Map() };
  const rank = (key: string) => order.get(key) ?? 0;
  const walk = (d: Node, box: Rect, depth: number) => {
    const flat = depth >= maxDepth;
    type It = { value: number; data: { file?: GFile; dir?: Node }; key: number };
    let items: It[];
    if (flat) {
      const all: GFile[] = [];
      const gather = (n: Node) => {
        all.push(...n.files);
        for (const x of n.dirs.values()) gather(x);
      };
      gather(d);
      items = all.map((f) => ({ value: Math.max(f.size, 1), data: { file: f }, key: rank(f.path) }));
    } else
      items = [
        ...[...d.dirs.values()].map((x) => ({ value: x.weight, data: { dir: x }, key: rank("\u0000" + x.path) })),
        ...d.files.map((f) => ({ value: Math.max(f.size, 1), data: { file: f }, key: rank(f.path) })),
      ];
    items.sort((a, b) => b.key - a.key || (a.data.file?.path ?? a.data.dir!.path).localeCompare(b.data.file?.path ?? b.data.dir!.path));
    for (const t of squarify(items, box)) {
      if (t.data.file) {
        const f = t.data.file;
        out.files.set(f.path, { x: t.x, y: t.y, w: t.w, h: t.h, path: f.path, name: f.path.split("/").pop() ?? f.path, depth, f });
      } else if (t.data.dir) {
        const x = t.data.dir;
        out.dirs.set(x.path, { x: t.x, y: t.y, w: t.w, h: t.h, path: x.path, name: x.name, depth });
        const head = t.h > 34 && t.w > 50 ? 18 : 0;
        const inner = { x: t.x + 2, y: t.y + head + 2, w: t.w - 4, h: t.h - head - 4 };
        if (inner.w > 8 && inner.h > 8) walk(x, inner, depth + 1);
      }
    }
  };
  walk(treeOf(files), r, 0);
  return out;
}

/** Agents the legend names; the rest share a quieter shade of their harness's colour. */
export const TOP = 8;

type RGB = [number, number, number];

function hex(c: string): RGB | undefined {
  const m = /^#?([0-9a-f]{6})$/i.exec(c.trim());
  if (!m) return undefined;
  const n = parseInt(m[1], 16);
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
}

const mix = (a: RGB, b: RGB, p: number): RGB => [0, 1, 2].map((i) => Math.round(a[i] * p + b[i] * (1 - p))) as RGB;
const css = (c: RGB) => `rgb(${c[0]}, ${c[1]}, ${c[2]})`;

/**
 * Each author a colour as the code map gives it: their harness's, lighter or darker for each further member of it
 * among the first TOP, and past those a quieter shade. `color` reads a harness's colour as hex.
 */
export function palette(authors: { id: string; harness?: string }[], color: (harness?: string) => string): Map<string, string> {
  const seen = new Map<string, number>();
  const out = new Map<string, string>();
  const shade = [0, 30, -28, 52, -46, 66];
  const quiet = hex("#3a4350")!;
  for (const a of authors) {
    const h = a.harness ?? "";
    const i = seen.get(h) ?? 0;
    seen.set(h, i + 1);
    const c = hex(color(a.harness)) ?? hex("#6aa8ff")!;
    if (out.size >= TOP) {
      out.set(a.id, css(mix(c, quiet, 0.38)));
      continue;
    }
    const s = shade[i % shade.length];
    out.set(a.id, s === 0 ? css(c) : css(mix(c, s > 0 ? [255, 255, 255] : [0, 0, 0], (100 - Math.abs(s)) / 100)));
  }
  return out;
}

/** Authors by the bytes they last changed in a frame, most first. */
export function authorsOf(files: GFile[]): { id: string; size: number }[] {
  const by = new Map<string, number>();
  for (const f of files) if (f.author) by.set(f.author, (by.get(f.author) ?? 0) + f.size);
  return [...by.entries()].sort((a, b) => b[1] - a[1] || (a[0] < b[0] ? -1 : 1)).map(([id, size]) => ({ id, size }));
}

export function bytes(n: number) {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(n < 10240 ? 1 : 0)} KB`;
  return `${(n / 1024 / 1024).toFixed(1)} MB`;
}
