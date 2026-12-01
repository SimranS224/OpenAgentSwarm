/** Layouts for a repository's map: a squarified treemap of its folders and files, and a layered import graph. */

export type MapFile = { path: string; size: number; task?: string; author?: string; imports?: string[] };
export type Rect = { x: number; y: number; w: number; h: number };

type Item<T> = { value: number; data: T };

/** Squarified treemap (Bruls, Huizing, van Wijk): tiles of a rectangle in proportion to their values, near square. */
export function squarify<T>(items: Item<T>[], r: Rect): (Rect & { data: T })[] {
  const out: (Rect & { data: T })[] = [];
  const list = items.filter((i) => i.value > 0).sort((a, b) => b.value - a.value);
  const total = list.reduce((s, i) => s + i.value, 0);
  if (!total || r.w <= 0 || r.h <= 0) return out;
  const scale = (r.w * r.h) / total;
  const rest = list.map((i) => ({ data: i.data, area: i.value * scale }));
  let { x, y, w, h } = r;
  let row: typeof rest = [];
  const worst = (rw: typeof rest, side: number) => {
    const s = rw.reduce((a, b) => a + b.area, 0);
    const max = Math.max(...rw.map((i) => i.area));
    const min = Math.min(...rw.map((i) => i.area));
    return Math.max((side * side * max) / (s * s), (s * s) / (side * side * min));
  };
  const place = () => {
    const s = row.reduce((a, b) => a + b.area, 0);
    if (w >= h) {
      const cw = s / h;
      let cy = y;
      for (const t of row) {
        const th = t.area / cw;
        out.push({ data: t.data, x, y: cy, w: cw, h: th });
        cy += th;
      }
      x += cw;
      w -= cw;
    } else {
      const ch = s / w;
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
  };
  while (rest.length) {
    const side = Math.min(w, h);
    if (!row.length || worst([...row, rest[0]], side) <= worst(row, side)) row.push(rest.shift()!);
    else place();
  }
  if (row.length) place();
  return out;
}

/** `weight` is what the treemap gives a folder: its bytes, with each empty file counted as one, as files are drawn. */
export type Dir = { name: string; path: string; size: number; weight: number; dirs: Dir[]; files: MapFile[] };

/** The files as a folder tree, each folder's size the sum of what it holds. */
export function tree(files: MapFile[]): Dir {
  const root: Dir = { name: "", path: "", size: 0, weight: 0, dirs: [], files: [] };
  for (const f of files) {
    const parts = f.path.split("/");
    let d = root;
    d.size += f.size;
    d.weight += Math.max(f.size, 1);
    for (const p of parts.slice(0, -1)) {
      let next = d.dirs.find((x) => x.name === p);
      if (!next) {
        next = { name: p, path: d.path ? `${d.path}/${p}` : p, size: 0, weight: 0, dirs: [], files: [] };
        d.dirs.push(next);
      }
      next.size += f.size;
      next.weight += Math.max(f.size, 1);
      d = next;
    }
    d.files.push(f);
  }
  return root;
}

export type Tile = Rect & { file?: MapFile; dir?: Dir; depth: number };

function allFiles(d: Dir): MapFile[] {
  return [...d.files, ...d.dirs.flatMap(allFiles)];
}

/** The treemap's tiles: each folder a framed tile with room for its name, its files and folders inside; below the
 * deepest frame drawn, a folder's files fill its tile without frames of their own. */
export function treemap(root: Dir, r: Rect, maxDepth = 4): Tile[] {
  const out: Tile[] = [];
  const walk = (d: Dir, box: Rect, depth: number) => {
    const flat = depth >= maxDepth;
    const items: Item<{ file?: MapFile; dir?: Dir }>[] = flat
      ? allFiles(d).map((f) => ({ value: Math.max(f.size, 1), data: { file: f } }))
      : [
          ...d.dirs.map((x) => ({ value: x.weight, data: { dir: x } })),
          ...d.files.map((f) => ({ value: Math.max(f.size, 1), data: { file: f } })),
        ];
    for (const t of squarify(items, box)) {
      if (t.data.file) out.push({ ...t, file: t.data.file, depth });
      else if (t.data.dir) {
        out.push({ ...t, dir: t.data.dir, depth });
        const head = t.h > 34 && t.w > 50 ? 18 : 0;
        const inner = { x: t.x + 2, y: t.y + head + 2, w: t.w - 4, h: t.h - head - 4 };
        if (inner.w > 8 && inner.h > 8) walk(t.data.dir, inner, depth + 1);
      }
    }
  };
  walk(root, r, 0);
  return out;
}

export type GraphNode = { id: string; label: string; file?: MapFile; library?: boolean; layer: number; row: number; uses: number };
export type GraphEdge = { from: string; to: string; weight: number };

/**
 * The Lean files and the libraries they import, in layers by how much each builds on: a library at the left, a file
 * after everything it imports. A module names a file of the repository by its path with dots; any other import counts
 * toward its library, named by its first part.
 */
export function importGraph(files: MapFile[], maxNodes = 120): { nodes: GraphNode[]; edges: GraphEdge[]; layers: number; total: number } {
  const all = files.filter((f) => f.path.endsWith(".lean"));
  const byModule = new Map(all.map((f) => [f.path.replace(/\.lean$/, "").replaceAll("/", "."), f]));
  // Past the cap, keep the files with the most imports to and from the repository's own files.
  let lean = all;
  if (all.length > maxNodes) {
    const degree = new Map<string, number>();
    for (const f of all)
      for (const m of f.imports ?? []) {
        const own = byModule.get(m.replace(/[«»]/g, ""));
        if (!own) continue;
        degree.set(f.path, (degree.get(f.path) ?? 0) + 1);
        degree.set(own.path, (degree.get(own.path) ?? 0) + 1);
      }
    lean = [...all].sort((a, b) => (degree.get(b.path) ?? 0) - (degree.get(a.path) ?? 0) || a.path.localeCompare(b.path)).slice(0, maxNodes);
  }
  const shown = new Set(lean.map((f) => f.path));
  const deps = new Map<string, Set<string>>();
  const libs = new Map<string, number>();
  for (const f of lean) {
    const set = new Set<string>();
    for (const m of f.imports ?? []) {
      const own = byModule.get(m.replace(/[«»]/g, ""));
      if (own) {
        if (shown.has(own.path)) set.add(own.path);
      } else {
        const lib = `lib:${m.split(".")[0]}`;
        set.add(lib);
        libs.set(lib, (libs.get(lib) ?? 0) + 1);
      }
    }
    deps.set(f.path, set);
  }
  if (!lean.some((f) => (deps.get(f.path)?.size ?? 0) > 0)) return { nodes: [], edges: [], layers: 0, total: all.length };
  const layer = new Map<string, number>();
  for (const l of libs.keys()) layer.set(l, 0);
  const visiting = new Set<string>();
  const depth = (p: string): number => {
    if (layer.has(p)) return layer.get(p)!;
    if (visiting.has(p)) return 1;
    visiting.add(p);
    let d = 1;
    for (const q of deps.get(p) ?? []) d = Math.max(d, depth(q) + 1);
    visiting.delete(p);
    layer.set(p, d);
    return d;
  };
  for (const f of lean) depth(f.path);
  const edges: GraphEdge[] = [];
  for (const [p, set] of deps) for (const q of set) edges.push({ from: q, to: p, weight: 1 });
  const uses = new Map<string, number>();
  for (const e of edges) uses.set(e.from, (uses.get(e.from) ?? 0) + 1);
  const nodes: GraphNode[] = [
    ...[...libs.keys()].map((id) => ({ id, label: id.slice(4), library: true, layer: 0, row: 0, uses: uses.get(id) ?? 0 })),
    ...lean.map((f) => ({ id: f.path, label: f.path.split("/").pop()!.replace(/\.lean$/, ""), file: f, layer: layer.get(f.path) ?? 1, row: 0, uses: uses.get(f.path) ?? 0 })),
  ];
  const layers = Math.max(...nodes.map((n) => n.layer)) + 1;
  // Rows: libraries by use; then each layer ordered by the mean row of what it imports, which keeps edges short.
  const rowOf = new Map<string, number>();
  for (let L = 0; L < layers; L++) {
    const here = nodes.filter((n) => n.layer === L);
    const key = (n: GraphNode) => {
      if (L === 0) return -n.uses;
      const ups = [...(deps.get(n.id) ?? [])].map((q) => rowOf.get(q)).filter((v): v is number => v !== undefined);
      return ups.length ? ups.reduce((a, b) => a + b, 0) / ups.length : 1e9;
    };
    here.sort((a, b) => key(a) - key(b) || a.label.localeCompare(b.label));
    here.forEach((n, i) => {
      n.row = i;
      rowOf.set(n.id, i);
    });
  }
  return { nodes, edges, layers, total: all.length };
}
