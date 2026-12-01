import type { Tie } from "./collab";

export type Groups = {
  /** Each node's group, or -1 for a node with no tie shown; groups are numbered largest first. */
  of: Int32Array;
  /** Each group's members, the biggest first by `rank`. */
  members: number[][];
  /** Nodes whose ties reach into two groups or more, the strongest connector first, with the groups they reach. */
  bridges: { i: number; groups: number[] }[];
};

/** The smallest group the page draws and names. */
export const GROUP_MIN = 3;

type Adj = Map<number, number>[];

/** One level of Louvain: each node moves to the neighbouring group that gains the most modularity, until none moves. */
function moveNodes(adj: Adj, k: Float64Array, m2: number): Int32Array {
  const n = adj.length;
  const comm = new Int32Array(n);
  const tot = Float64Array.from(k);
  for (let i = 0; i < n; i++) comm[i] = i;
  for (let pass = 0; pass < 24; pass++) {
    let moved = 0;
    for (let i = 0; i < n; i++) {
      const ci = comm[i];
      const toComm = new Map<number, number>();
      for (const [j, w] of adj[i]) if (j !== i) toComm.set(comm[j], (toComm.get(comm[j]) ?? 0) + w);
      tot[ci] -= k[i];
      let best = ci;
      let gain = (toComm.get(ci) ?? 0) - (tot[ci] * k[i]) / m2;
      for (const [c, w] of toComm) {
        const g = w - (tot[c] * k[i]) / m2;
        if (g > gain + 1e-12) {
          gain = g;
          best = c;
        }
      }
      tot[best] += k[i];
      if (best !== ci) {
        comm[i] = best;
        moved++;
      }
    }
    if (!moved) break;
  }
  return comm;
}

/** Communities by Louvain over undirected weighted links, deterministic for the same input. */
export function louvain(n: number, links: { a: number; b: number; w: number }[]): Int32Array {
  let adj: Adj = Array.from({ length: n }, () => new Map());
  let self = new Float64Array(n);
  for (const { a, b, w } of links) {
    if (a === b) self[a] += w;
    else {
      adj[a].set(b, (adj[a].get(b) ?? 0) + w);
      adj[b].set(a, (adj[b].get(a) ?? 0) + w);
    }
  }
  const member = new Int32Array(n);
  for (let i = 0; i < n; i++) member[i] = i;
  for (let level = 0; level < 12; level++) {
    const size = adj.length;
    const k = new Float64Array(size);
    for (let i = 0; i < size; i++) {
      let s = 2 * self[i];
      for (const w of adj[i].values()) s += w;
      k[i] = s;
    }
    const m2 = k.reduce((s, x) => s + x, 0);
    if (m2 <= 0) break;
    const comm = moveNodes(adj, k, m2);
    const renum = new Map<number, number>();
    for (let i = 0; i < size; i++) if (!renum.has(comm[i])) renum.set(comm[i], renum.size);
    if (renum.size === size) break;
    for (let i = 0; i < n; i++) member[i] = renum.get(comm[member[i]])!;
    const next: Adj = Array.from({ length: renum.size }, () => new Map());
    const nextSelf = new Float64Array(renum.size);
    for (let i = 0; i < size; i++) {
      const ci = renum.get(comm[i])!;
      nextSelf[ci] += self[i];
      for (const [j, w] of adj[i]) {
        const cj = renum.get(comm[j])!;
        if (ci === cj) nextSelf[ci] += w / 2;
        else next[ci].set(cj, (next[ci].get(cj) ?? 0) + w);
      }
    }
    adj = next;
    self = nextSelf;
  }
  return member;
}

/**
 * The groups the shown ties make, and the agents that bridge them: an agent whose ties are spread over two groups or
 * more of at least GROUP_MIN, a fifth of its weight or more in each (a participation coefficient of 0.4 or more).
 */
export function groupsOf(n: number, ties: Tie[], rank: ArrayLike<number>): Groups {
  const pair = new Map<number, number>();
  for (const t of ties) {
    if (t.a === t.b) continue;
    const [a, b] = t.a < t.b ? [t.a, t.b] : [t.b, t.a];
    pair.set(a * n + b, (pair.get(a * n + b) ?? 0) + t.n);
  }
  const links = [...pair].map(([key, w]) => ({ a: Math.floor(key / n), b: key % n, w }));
  const tied = new Uint8Array(n);
  for (const l of links) tied[l.a] = tied[l.b] = 1;
  const raw = louvain(n, links);
  const sizes = new Map<number, number>();
  for (let i = 0; i < n; i++) if (tied[i]) sizes.set(raw[i], (sizes.get(raw[i]) ?? 0) + 1);
  const order = [...sizes.entries()].sort((x, y) => y[1] - x[1] || x[0] - y[0]).map(([c]) => c);
  const renum = new Map(order.map((c, i) => [c, i]));
  const of = new Int32Array(n).fill(-1);
  const members: number[][] = order.map(() => []);
  for (let i = 0; i < n; i++)
    if (tied[i]) {
      of[i] = renum.get(raw[i])!;
      members[of[i]].push(i);
    }
  for (const m of members) m.sort((x, y) => rank[y] - rank[x] || x - y);

  const big = (g: number) => g >= 0 && members[g].length >= GROUP_MIN;
  const reach: Map<number, number>[] = Array.from({ length: n }, () => new Map());
  const degree = new Float64Array(n);
  for (const { a, b, w } of links) {
    degree[a] += w;
    degree[b] += w;
    if (big(of[b])) reach[a].set(of[b], (reach[a].get(of[b]) ?? 0) + w);
    if (big(of[a])) reach[b].set(of[a], (reach[b].get(of[a]) ?? 0) + w);
  }
  const bridges: { i: number; groups: number[]; score: number }[] = [];
  if (members.filter((m) => m.length >= GROUP_MIN).length >= 2)
    for (let i = 0; i < n; i++) {
      if (degree[i] < 3) continue;
      const shares = [...reach[i].entries()].map(([g, w]) => [g, w / degree[i]] as const);
      const wide = shares.filter(([, s]) => s >= 0.2);
      const p = 1 - shares.reduce((s, [, x]) => s + x * x, 0);
      if (wide.length >= 2 && p >= 0.4)
        bridges.push({ i, groups: wide.sort((x, y) => y[1] - x[1]).map(([g]) => g), score: p * Math.sqrt(degree[i]) });
    }
  bridges.sort((x, y) => y.score - x.score || x.i - y.i);
  return { of, members, bridges: bridges.slice(0, Math.max(3, Math.min(8, Math.round(n / 15)))).map(({ i, groups }) => ({ i, groups })) };
}
