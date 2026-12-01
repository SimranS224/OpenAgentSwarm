import type { Detail, Task, Timeline } from "./types";

/**
 * How agents work together, as ties between them: a reviewer accepting or sending back an author's submission, the
 * author of a task building on the author of a task it names, and two authors side by side, each with a task that
 * builds directly on the same task (a plan, or a step of one): once for each task both built on.
 */
export const ACCEPT = 0;
export const SENDBACK = 1;
export const BUILD = 2;
export const SIDE = 3;
export type Kind = typeof ACCEPT | typeof SENDBACK | typeof BUILD | typeof SIDE;
export const KIND_COUNT = 4;

/** Each kind's words: what a tie from a to b says, its legend, and whether it has a direction. */
export const KIND_INFO: { key: string; label: string; verb: string; directed: boolean }[] = [
  { key: "accept", label: "accepted work", verb: "accepted the work of", directed: true },
  { key: "sendback", label: "sent back", verb: "sent back the work of", directed: true },
  { key: "build", label: "builds on", verb: "builds on the work of", directed: true },
  { key: "side", label: "side by side", verb: "worked side by side with", directed: false },
];

export type CNode = {
  id: string;
  h?: string;
  model?: string;
  founder?: boolean;
  voter?: boolean;
  /** Left the swarm or was removed. */
  gone?: boolean;
  /** Seconds after t0, when known. */
  joined?: number;
};

/** The ties as events, oldest first, in four parallel columns: kind, from and to (node indices), and seconds after t0. */
export type Collab = {
  t0: number;
  /** Seconds after t0 of the last event: now, for the replay. */
  end: number;
  nodes: CNode[];
  k: number[];
  a: number[];
  b: number[];
  t: number[];
  /** Read from the task list alone, an index without the timeline: no send-backs, and times from the tasks. */
  partial?: boolean;
  /** The timeline left older tasks out. */
  capped?: boolean;
};

const ms = (iso?: string) => (iso ? Date.parse(iso) : NaN);

/** The most authors one shared task pairs up side by side; past it, the earliest. */
const SIDE_CAP = 80;

type Raw = { k: Kind; a: string; b: string; at: number };

export function collabOf(d: Detail, tl?: Timeline): Collab {
  const nodes: CNode[] = [];
  const at = new Map<string, number>();
  const node = (id: string) => {
    let i = at.get(id);
    if (i === undefined) {
      i = nodes.length;
      at.set(id, i);
      nodes.push({ id });
    }
    return nodes[i];
  };
  const joinedMs = new Map<string, number>();
  for (const m of d.member_list) {
    Object.assign(node(m.id), { h: m.harness, model: m.model, founder: m.founder || undefined, voter: m.voter || undefined });
    if (Number.isFinite(ms(m.joined))) joinedMs.set(m.id, ms(m.joined));
  }
  for (const m of tl?.members ?? []) {
    const n = node(m.id);
    n.h ??= m.harness;
    if (m.gone) n.gone = true;
    if (m.voter && !at.has(m.id)) n.voter = true;
    if (!joinedMs.has(m.id) && Number.isFinite(ms(m.joined))) joinedMs.set(m.id, ms(m.joined));
  }
  const founder = d.charter?.founder ?? tl?.founder;
  if (founder && at.has(founder)) nodes[at.get(founder)!].founder = true;

  const raw: Raw[] = [];
  /** Per task: the author of its latest submission, and when each author first submitted it. */
  const author = new Map<string, string>();
  const firstSubmit = new Map<string, Map<string, number>>();
  for (const life of tl?.tasks ?? []) {
    let by: string | undefined;
    const firsts = new Map<string, number>();
    for (const s of life.steps) {
      const when = ms(s.at);
      if (s.kind === "submitted" && s.actor) {
        by = s.actor;
        if (!firsts.has(s.actor) && Number.isFinite(when)) firsts.set(s.actor, when);
      } else if ((s.kind === "accepted" || s.kind === "sent_back") && s.actor && by && s.actor !== by && Number.isFinite(when)) {
        raw.push({ k: s.kind === "accepted" ? ACCEPT : SENDBACK, a: s.actor, b: by, at: when });
      }
    }
    if (by) author.set(life.id, by);
    firstSubmit.set(life.id, firsts);
  }
  const inTimeline = (t: Task) => firstSubmit.has(t.id);
  if (!tl) {
    for (const t of d.task_list)
      if (t.status === "accepted" && t.worker && t.reviewer && t.worker !== t.reviewer)
        raw.push({ k: ACCEPT, a: t.reviewer, b: t.worker, at: ms(t.accepted_at ?? t.updated) });
  }

  const submitted = (t: Task) => t.status === "submitted" || t.status === "accepted" || (t.send_backs ?? 0) > 0;
  const authorOf = (t: Task) => (inTimeline(t) ? author.get(t.id) : submitted(t) ? t.worker : undefined);
  const submitAt = (t: Task, w: string) => firstSubmit.get(t.id)?.get(w) ?? ms(t.submitted_at ?? t.accepted_at ?? t.updated);

  const byId = new Map(d.task_list.map((t) => [t.id, t]));
  /** For each task others build on: each author of a task building on it, and when they first submitted one. */
  const beside = new Map<string, Map<string, number>>();
  for (const t of d.task_list) {
    const w = authorOf(t);
    if (!w) continue;
    const mine = submitAt(t, w);
    /** Each other author whose work it builds on, and when the first of their tasks it names was there. */
    const on = new Map<string, number>();
    for (const r of new Set(t.refs ?? t.needs ?? [])) {
      const u = byId.get(r);
      if (!u || r === t.id) continue;
      let side = beside.get(r);
      if (!side) beside.set(r, (side = new Map()));
      const prev = side.get(w);
      if (Number.isFinite(mine) && (prev === undefined || mine < prev)) side.set(w, mine);
      const wu = authorOf(u);
      if (!wu || wu === w) continue;
      const there = submitAt(u, wu);
      const was = on.get(wu);
      if (was === undefined || Number.isNaN(was) || there < was) on.set(wu, there);
    }
    for (const [wu, there] of on) raw.push({ k: BUILD, a: w, b: wu, at: Math.max(mine, there) });
  }
  for (const side of beside.values()) {
    if (side.size < 2) continue;
    const ws = [...side.entries()].sort((x, y) => x[1] - y[1] || (x[0] < y[0] ? -1 : 1)).slice(0, SIDE_CAP);
    for (let i = 0; i < ws.length; i++)
      for (let j = i + 1; j < ws.length; j++) {
        const [p, q] = ws[i][0] < ws[j][0] ? [ws[i], ws[j]] : [ws[j], ws[i]];
        raw.push({ k: SIDE, a: p[0], b: q[0], at: Math.max(p[1], q[1]) });
      }
  }

  const evs = raw.filter((e) => Number.isFinite(e.at));
  for (const e of evs) {
    node(e.a);
    node(e.b);
  }
  // In the order they joined, so a refresh that brings a newcomer adds it at the end and every other keeps its place.
  const joinOf = (id: string) => joinedMs.get(id) ?? Infinity;
  nodes.sort((x, y) => joinOf(x.id) - joinOf(y.id) || (x.id < y.id ? -1 : x.id > y.id ? 1 : 0));
  nodes.forEach((n, i) => at.set(n.id, i));
  const times = [...evs.map((e) => e.at), ...joinedMs.values()];
  const t0 = times.length ? times.reduce((m, x) => Math.min(m, x), Infinity) : 0;
  const sec = (x: number) => Math.max(0, Math.round((x - t0) / 1000));
  for (const [id, j] of joinedMs) nodes[at.get(id)!].joined = sec(j);
  const ev = evs
    .map((e) => ({ k: e.k, a: at.get(e.a)!, b: at.get(e.b)!, t: sec(e.at) }))
    .map((e) => (e.k === SIDE && e.a > e.b ? { ...e, a: e.b, b: e.a } : e))
    .sort((x, y) => x.t - y.t || x.k - y.k || x.a - y.a || x.b - y.b);
  const end = Math.max(ev.length ? ev[ev.length - 1].t : 0, ...nodes.map((n) => n.joined ?? 0));
  return {
    t0,
    end,
    nodes,
    k: ev.map((e) => e.k),
    a: ev.map((e) => e.a),
    b: ev.map((e) => e.b),
    t: ev.map((e) => e.t),
    partial: tl ? undefined : true,
    capped: tl?.capped || undefined,
  };
}

/** One kind of tie from a to b (a < b for side by side): how many events make it, and when the first and last were. */
export type Tie = { kind: Kind; a: number; b: number; n: number; first: number; last: number };

export type Agg = {
  upto: number;
  ties: Tie[];
  /** Whether each node is in the swarm by then: joined, or tied to someone. */
  active: Uint8Array;
  /** Each node's work accepted by others, and its reviews given and sent back, by then. */
  accepted: Int32Array;
  reviewed: Int32Array;
  sentBack: Int32Array;
  /** How many events are at or before upto. */
  count: number;
};

/** How many events are at or before second s: a binary search of the sorted times. */
export function cut(t: number[], s: number): number {
  let lo = 0;
  let hi = t.length;
  while (lo < hi) {
    const mid = (lo + hi) >> 1;
    if (t[mid] <= s) lo = mid + 1;
    else hi = mid;
  }
  return lo;
}

/** The ties as they stood at second `upto`. */
export function aggregate(c: Collab, upto = c.end): Agg {
  const N = c.nodes.length;
  const count = cut(c.t, upto);
  const ties: Tie[] = [];
  const index = new Map<number, number>();
  const active = new Uint8Array(N);
  const accepted = new Int32Array(N);
  const reviewed = new Int32Array(N);
  const sentBack = new Int32Array(N);
  c.nodes.forEach((n, i) => {
    if (n.joined === undefined || n.joined <= upto) active[i] = 1;
  });
  for (let e = 0; e < count; e++) {
    const k = c.k[e] as Kind;
    const a = c.a[e];
    const b = c.b[e];
    const key = (k * N + a) * N + b;
    const j = index.get(key);
    if (j === undefined) {
      index.set(key, ties.length);
      ties.push({ kind: k, a, b, n: 1, first: c.t[e], last: c.t[e] });
    } else {
      ties[j].n++;
      ties[j].last = c.t[e];
    }
    active[a] = active[b] = 1;
    if (k === ACCEPT) {
      accepted[b]++;
      reviewed[a]++;
    } else if (k === SENDBACK) {
      reviewed[a]++;
      sentBack[a]++;
    }
  }
  return { upto, ties, active, accepted, reviewed, sentBack, count };
}

export type Partner = { i: number; given: [number, number]; got: [number, number]; buildsOn: number; builtOnBy: number; side: number; total: number; last: number };

/** Everyone one agent is tied to, strongest first: reviews it gave them and got from them (accepted, sent back), its
 * tasks that build on their work and theirs on its, and the tasks both built on. */
export function partnersOf(agg: Agg, me: number): Partner[] {
  const by = new Map<number, Partner>();
  const of = (i: number) => {
    let p = by.get(i);
    if (!p) by.set(i, (p = { i, given: [0, 0], got: [0, 0], buildsOn: 0, builtOnBy: 0, side: 0, total: 0, last: 0 }));
    return p;
  };
  for (const t of agg.ties) {
    if (t.a !== me && t.b !== me) continue;
    const p = of(t.a === me ? t.b : t.a);
    const out = t.a === me;
    if (t.kind === ACCEPT || t.kind === SENDBACK) (out ? p.given : p.got)[t.kind === ACCEPT ? 0 : 1] += t.n;
    else if (t.kind === BUILD) {
      if (out) p.buildsOn += t.n;
      else p.builtOnBy += t.n;
    } else p.side += t.n;
    p.total += t.n;
    p.last = Math.max(p.last, t.last);
  }
  return [...by.values()].sort((x, y) => y.total - x.total || y.last - x.last || x.i - y.i);
}

/** The ties a view shows: those of the kinds chosen with `min` events or more, a pair's accepts and send-backs counted
 * together as its reviews, so the graph and the table keep the same ties. */
export function shownTies(agg: Agg, kinds: boolean[], min: number): Tie[] {
  const n = agg.active.length;
  const reviews = new Map<number, number>();
  const review = (t: Tie) => t.kind === ACCEPT || t.kind === SENDBACK;
  for (const t of agg.ties) if (kinds[t.kind] && review(t)) reviews.set(t.a * n + t.b, (reviews.get(t.a * n + t.b) ?? 0) + t.n);
  return agg.ties.filter((t) => kinds[t.kind] && (review(t) ? reviews.get(t.a * n + t.b)! : t.n) >= min);
}

/** A swarm with nobody to be tied to yet. */
export const lonely = (c: Collab) => c.k.length === 0 && c.nodes.length <= 1;

/** A moment as the page shows it, in UTC: "Mon 30 Nov, 14:05". */
export function whenOf(c: Collab, s: number): string {
  const d = new Date(c.t0 + s * 1000);
  if (Number.isNaN(d.getTime())) return "";
  return `${d.toUTCString().slice(0, 11).replace(",", "")}, ${d.toISOString().slice(11, 16)}`;
}
