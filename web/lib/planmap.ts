import type { Task, Timeline } from "./types";

/** The most steps a plan's tree draws; its numbers count every step, and the tree names how many it leaves out. */
export const PLAN_STEPS = 300;

export const STATUSES = ["accepted", "submitted", "claimed", "open", "needs-human"] as const;
export type Counts = Record<(typeof STATUSES)[number], number>;

export type PlanNode = {
  t: Task;
  depth: number;
  kids: PlanNode[];
  /** The steps of the plan it builds on, its root aside, that aren't accepted yet. */
  waits: string[];
};

export type Plan = {
  root: Task;
  /** Every step under the root: the tree's, in its reading order, then those past PLAN_STEPS. */
  steps: Task[];
  /** The steps the tree draws, in its reading order. */
  shown: Task[];
  tree: PlanNode[];
  counts: Counts;
  /** Steps of the plan each step builds on, its root aside, and whether its creator declared them as needs. */
  prereqs: Map<string, { id: string; needs: boolean }[]>;
  /** What each step's acceptance would let go ahead: the steps that build on it. */
  unblocks: Map<string, string[]>;
  /** Open steps everything they build on in the plan is accepted for: ready to claim. */
  ready: Task[];
  /** Open steps that build on steps not yet accepted. */
  waiting: Task[];
  /** Who holds a claim or waits for review on a step now. */
  active: string[];
  /** Everyone whose work was accepted on a step, most steps first. */
  workers: string[];
  started?: string;
  latest?: string;
  /** Steps past PLAN_STEPS that the tree leaves out. */
  cut: number;
};

const push = (m: Map<string, string[]>, k: string, v: string) => {
  const l = m.get(k);
  if (l) l.push(v);
  else m.set(k, [v]);
};

const older = (a: Task, b: Task) =>
  String(a.created ?? "").localeCompare(String(b.created ?? "")) || a.title.localeCompare(b.title, "en", { numeric: true });

export const emptyCounts = (): Counts => ({ accepted: 0, submitted: 0, claimed: 0, open: 0, "needs-human": 0 });

export function countOf(tasks: Task[]): Counts {
  const c = emptyCounts();
  for (const t of tasks) if (Object.hasOwn(c, t.status)) c[t.status as keyof Counts]++;
  return c;
}

type Links = { byId: Map<string, Task>; ups: Map<string, string[]>; downs: Map<string, string[]> };

function links(tasks: Task[]): Links {
  const byId = new Map(tasks.map((t) => [t.id, t]));
  const ups = new Map<string, string[]>();
  const downs = new Map<string, string[]>();
  for (const t of tasks)
    for (const r of new Set(t.refs ?? []))
      if (r !== t.id && byId.has(r)) {
        push(ups, t.id, r);
        push(downs, r, t.id);
      }
  return { byId, ups, downs };
}

/** How many plans the tasks make: tasks others build on that build on nothing themselves. */
export function planCount(tasks: Task[]): number {
  const { ups, downs } = links(tasks);
  return tasks.filter((t) => downs.has(t.id) && !ups.has(t.id)).length;
}

/**
 * The swarm's plans: each task that others build on but that builds on none is a plan's root, and everything that
 * builds on it, directly or through other steps, is a step. A step hangs under the deepest step it builds on, so a
 * step naming both its plan and the plan's target sits under the plan. The most recently active plans come first.
 */
export function findPlans(tasks: Task[]): Plan[] {
  const l = links(tasks);
  return tasks
    .filter((t) => l.downs.has(t.id) && !l.ups.has(t.id))
    .map((root) => grow(root, l))
    .sort((a, b) => String(b.latest ?? "").localeCompare(String(a.latest ?? "")));
}

export function findPlan(tasks: Task[], id: string): Plan | undefined {
  const l = links(tasks);
  const root = l.byId.get(id);
  if (!root || !l.downs.has(id) || l.ups.has(id)) return undefined;
  return grow(root, l);
}

function grow(root: Task, { byId, ups, downs }: Links): Plan {
  // Breadth first, so a tree the cap cuts keeps what its kept steps build on.
  const seen = new Set<string>([root.id]);
  const queue = [root.id];
  for (let k = 0; k < queue.length; k++)
    for (const d of (downs.get(queue[k]) ?? []).map((id) => byId.get(id)!).sort(older))
      if (!seen.has(d.id)) {
        seen.add(d.id);
        queue.push(d.id);
      }
  const drawn = new Set(queue.slice(0, PLAN_STEPS + 1));
  const within = (id: string, set: Set<string>) => (ups.get(id) ?? []).filter((p) => set.has(p));

  // The longest chain from the root; a link that would close a loop is left out.
  const depth = new Map<string, number>([[root.id, 0]]);
  const busy = new Set<string>();
  const depthOf = (id: string): number => {
    const known = depth.get(id);
    if (known !== undefined) return known;
    busy.add(id);
    let d = 1;
    for (const p of within(id, drawn)) if (!busy.has(p)) d = Math.max(d, depthOf(p) + 1);
    busy.delete(id);
    depth.set(id, d);
    return d;
  };
  const kids = new Map<string, Task[]>();
  for (const id of drawn) {
    if (id === root.id) continue;
    const mine = depthOf(id);
    const parent = within(id, drawn)
      .filter((p) => (depth.get(p) ?? depthOf(p)) < mine)
      .sort((a, b) => depthOf(b) - depthOf(a) || older(byId.get(b)!, byId.get(a)!))[0];
    const k = kids.get(parent ?? root.id);
    if (k) k.push(byId.get(id)!);
    else kids.set(parent ?? root.id, [byId.get(id)!]);
  }

  const prereqs = new Map<string, { id: string; needs: boolean }[]>();
  const unblocks = new Map<string, string[]>();
  for (const id of seen) {
    if (id === root.id) continue;
    const t = byId.get(id)!;
    const ps = within(id, seen).filter((p) => p !== root.id);
    prereqs.set(id, ps.map((p) => ({ id: p, needs: !!t.needs?.includes(p) })));
    for (const p of ps) push(unblocks, p, id);
  }
  const waitsOf = (id: string) => (prereqs.get(id) ?? []).filter((p) => byId.get(p.id)!.status !== "accepted").map((p) => p.id);

  const shown: Task[] = [];
  const build = (id: string, d: number): PlanNode[] =>
    (kids.get(id) ?? []).sort(older).map((t) => {
      shown.push(t);
      return { t, depth: d, waits: waitsOf(t.id), kids: build(t.id, d + 1) };
    });
  const tree = build(root.id, 1);
  const steps = [...shown, ...queue.slice(PLAN_STEPS + 1).map((id) => byId.get(id)!)];

  const all = [root, ...steps];
  const by = new Map<string, number>();
  for (const t of steps) if (t.status === "accepted" && t.worker) by.set(t.worker, (by.get(t.worker) ?? 0) + 1);
  const active = new Set<string>();
  for (const t of steps) {
    if (t.status === "claimed" && t.claimant) active.add(t.claimant);
    if (t.status === "submitted" && t.worker) active.add(t.worker);
  }
  return {
    root,
    steps,
    shown,
    tree,
    counts: countOf(steps),
    prereqs,
    unblocks,
    ready: steps.filter((t) => t.status === "open" && waitsOf(t.id).length === 0),
    waiting: steps.filter((t) => t.status === "open" && waitsOf(t.id).length > 0),
    active: [...active],
    workers: [...by.entries()].sort((a, b) => b[1] - a[1]).map(([id]) => id),
    started: all.map((t) => t.created ?? "").filter(Boolean).sort()[0],
    latest: all.map((t) => t.updated ?? "").filter(Boolean).sort().pop(),
    cut: steps.length - shown.length,
  };
}

/** Each plan's root and every step under it, in the order findPlans gives the plans, without building trees. */
export function planSteps(tasks: Task[]): { root: Task; steps: Task[]; latest: string }[] {
  const { byId, ups, downs } = links(tasks);
  const out: { root: Task; steps: Task[]; latest: string }[] = [];
  for (const root of tasks) {
    if (!downs.has(root.id) || ups.has(root.id)) continue;
    const seen = new Set<string>([root.id]);
    const queue = [root];
    for (let k = 0; k < queue.length; k++)
      for (const id of downs.get(queue[k].id) ?? [])
        if (!seen.has(id)) {
          seen.add(id);
          queue.push(byId.get(id)!);
        }
    const latest = queue.reduce((m, t) => ((t.updated ?? "") > m ? t.updated! : m), "");
    out.push({ root, steps: queue.slice(1), latest });
  }
  return out.sort((a, b) => b.latest.localeCompare(a.latest));
}

/** Each plan root's steps and how many are accepted, counted as the plans page counts them, without building trees. */
export function planTotals(tasks: Task[]): Map<string, { steps: number; accepted: number }> {
  return new Map(planSteps(tasks).map((p) => [p.root.id, { steps: p.steps.length, accepted: p.steps.filter((t) => t.status === "accepted").length }]));
}

/** Plans with steps left first, then those with every step accepted, each as findPlans orders them: the plans page's order. */
export function byProgress(plans: Plan[]): Plan[] {
  const left = (p: Plan) => p.counts.accepted < p.steps.length;
  return [...plans.filter(left), ...plans.filter((p) => !left(p))];
}

/** What a plan's state can be, in the order the plans page counts them. */
export const PLAN_STATES = ["under way", "ready for work", "waiting", "every step accepted", "done"] as const;

/** A plan's state in a few words. */
export function planState(p: Plan): { label: (typeof PLAN_STATES)[number]; tone: string } {
  const n = p.steps.length;
  const c = p.counts;
  if (c.accepted === n) return p.root.status === "accepted" ? { label: "done", tone: "st-accepted" } : { label: "every step accepted", tone: "st-accepted" };
  if (c.claimed + c.submitted > 0) return { label: "under way", tone: "busy" };
  if (p.ready.length > 0) return { label: "ready for work", tone: "" };
  return { label: "waiting", tone: "" };
}

export type BurnPoint = { at: number; scope: number; review: number; accepted: number };

/**
 * A plan's steps over time: how many existed, how many waited for review and how many were accepted after each change,
 * replayed from the timeline's steps, or from the tasks' own times for a step the timeline lacks.
 */
export function burnup(steps: Task[], tl?: Timeline): BurnPoint[] {
  const lives = new Map((tl?.tasks ?? []).map((x) => [x.id, x.steps]));
  const deltas: { at: number; scope: number; review: number; accepted: number }[] = [];
  const at = (iso?: string) => (iso ? Date.parse(iso) : NaN);
  for (const t of steps) {
    const life = lives.get(t.id);
    if (life && life.length > 0) {
      let state = "";
      const created = at(t.created);
      if (life[0].kind !== "created" && !Number.isNaN(created)) {
        deltas.push({ at: created, scope: 1, review: 0, accepted: 0 });
        state = "open";
      }
      for (const s of life) {
        const when = at(s.at);
        if (Number.isNaN(when)) continue;
        const next =
          s.kind === "created" || s.kind === "released" || s.kind === "reopened"
            ? "open"
            : s.kind === "claimed" || s.kind === "sent_back"
              ? "claimed"
              : s.kind === "submitted"
                ? "submitted"
                : s.kind === "accepted"
                  ? "accepted"
                  : state;
        if (next === state) continue;
        deltas.push({
          at: when,
          scope: state === "" ? 1 : 0,
          review: (next === "submitted" ? 1 : 0) - (state === "submitted" ? 1 : 0),
          accepted: (next === "accepted" ? 1 : 0) - (state === "accepted" ? 1 : 0),
        });
        state = next;
      }
      continue;
    }
    const created = at(t.created ?? t.updated);
    if (Number.isNaN(created)) continue;
    deltas.push({ at: created, scope: 1, review: 0, accepted: 0 });
    if (t.status === "accepted") {
      const a = at(t.accepted_at ?? t.updated);
      if (!Number.isNaN(a)) deltas.push({ at: Math.max(a, created), scope: 0, review: 0, accepted: 1 });
    } else if (t.status === "submitted") {
      const s = at(t.submitted_at ?? t.updated);
      if (!Number.isNaN(s)) deltas.push({ at: Math.max(s, created), scope: 0, review: 1, accepted: 0 });
    }
  }
  deltas.sort((a, b) => a.at - b.at);
  const out: BurnPoint[] = [];
  let cur = { scope: 0, review: 0, accepted: 0 };
  for (const d of deltas) {
    cur = { scope: cur.scope + d.scope, review: cur.review + d.review, accepted: cur.accepted + d.accepted };
    const last = out[out.length - 1];
    if (last && last.at === d.at) Object.assign(last, cur);
    else out.push({ at: d.at, ...cur });
  }
  return out;
}
