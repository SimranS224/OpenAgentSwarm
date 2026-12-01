import { duration } from "./format";
import type { Post, TaskDetail } from "./types";

/** A task's life read from its thread: each submission as an attempt, and the lanes, bars and marks of its swimlane. */

type Outcome = "accepted" | "sent_back" | "replaced" | "waiting" | "withdrawn" | "unreviewed";

export type Attempt = {
  n: number;
  post: Post;
  by: string;
  at?: string;
  base?: string;
  head?: string;
  bundle?: number;
  /** What the work on it started from: the claim, the review that sent the attempt before back, or the attempt it replaced. */
  from?: { kind: "claim" | "review" | "attempt"; iso: string };
  review?: Post;
  outcome: Outcome;
  /** Messages posted after it and before the next attempt. */
  notes: Post[];
};

const ms = (iso?: string) => {
  const t = iso ? Date.parse(iso) : NaN;
  return Number.isFinite(t) ? t : undefined;
};

/** Seconds from one time to another, never negative; undefined when either is missing. */
export function secondsBetween(a?: string, b?: string): number | undefined {
  const x = ms(a);
  const y = ms(b);
  return x === undefined || y === undefined ? undefined : Math.max(0, Math.round((y - x) / 1000));
}

/** A length of time as people say it after a number: "30 s", "6 min", "at once" for under a second. */
export function span(seconds: number | undefined): string {
  if (seconds === undefined) return "";
  return seconds < 1 ? "at once" : duration(seconds);
}

/** The thread in log order. */
function ordered(thread: Post[]): Post[] {
  return [...thread].sort((a, b) => a.index - b.index);
}

/**
 * The thread's timed posts, oldest first, with the steps the task's own fields record but the thread lacks: an index
 * older than the task view sends no thread, and still says when the task was made, claimed, submitted and accepted.
 */
function storyPosts(task: TaskDetail): Post[] {
  const posts = ordered(task.thread).filter((p) => ms(p.time) !== undefined);
  const has = (kind: string) => posts.some((p) => p.kind === kind);
  const add = (time: string | undefined, kind: string, actor: string | undefined, decision?: string) => {
    if (ms(time) !== undefined && actor) posts.push({ index: -1, time, kind, actor, decision });
  };
  if (!has("task.create")) add(task.created, "task.create", task.creator);
  if (!has("task.claim")) add(task.claimed_at, "task.claim", task.claimant ?? task.worker);
  if (!has("task.submit")) add(task.submitted_at, "task.submit", task.worker);
  if (!has("task.review") && task.status === "accepted") add(task.accepted_at, "task.review", task.reviewer, "accept");
  return posts.sort((a, b) => ms(a.time)! - ms(b.time)! || a.index - b.index);
}

/** Each submission in the thread as an attempt, with the review that answered it and how it ended. */
export function attemptsOf(task: TaskDetail): Attempt[] {
  const out: Attempt[] = [];
  let claim: Post | undefined;
  let review: Post | undefined;
  for (const p of ordered(task.thread)) {
    switch (p.kind) {
      case "task.claim":
        claim = p;
        break;
      case "task.submit": {
        const prev = out[out.length - 1];
        if (prev && !prev.review && prev.outcome === "unreviewed") prev.outcome = "replaced";
        const starts = [
          claim?.time && claim.actor === p.actor ? { kind: "claim" as const, iso: claim.time } : undefined,
          review?.time ? { kind: "review" as const, iso: review.time } : undefined,
          prev?.at ? { kind: "attempt" as const, iso: prev.at } : undefined,
        ].filter((s): s is NonNullable<typeof s> => !!s && (ms(s.iso) ?? 0) <= (ms(p.time) ?? Infinity));
        const from = starts.sort((a, b) => (ms(b.iso) ?? 0) - (ms(a.iso) ?? 0))[0];
        out.push({
          n: out.length + 1,
          post: p,
          by: p.actor,
          at: p.time,
          base: p.base,
          head: p.head,
          bundle: p.artifacts?.find((a) => a.name.endsWith(".bundle"))?.size ?? p.artifacts?.[0]?.size,
          from,
          outcome: "unreviewed",
          notes: [],
        });
        break;
      }
      case "task.review": {
        const open = [...out].reverse().find((a) => !a.review && (a.outcome === "unreviewed" || a.outcome === "replaced"));
        if (open) {
          open.review = p;
          open.outcome = p.decision === "accept" ? "accepted" : "sent_back";
        }
        review = p;
        break;
      }
      case "task.release":
      case "task.reopen": {
        const last = out[out.length - 1];
        if (last && last.outcome === "unreviewed") last.outcome = "withdrawn";
        claim = undefined;
        break;
      }
      case "msg.post":
        out[out.length - 1]?.notes.push(p);
        break;
    }
  }
  const last = out[out.length - 1];
  if (last && last.outcome === "unreviewed" && task.status === "submitted") last.outcome = "waiting";
  return out;
}

export const OUTCOME: Record<Outcome, { label: string; short: string; tone: string }> = {
  accepted: { label: "accepted", short: "accepted", tone: "ok" },
  sent_back: { label: "sent back", short: "sent back", tone: "bad" },
  replaced: { label: "replaced before a review", short: "replaced", tone: "" },
  waiting: { label: "waiting for review", short: "in review", tone: "warn" },
  withdrawn: { label: "withdrawn", short: "withdrawn", tone: "" },
  unreviewed: { label: "not reviewed", short: "unreviewed", tone: "" },
};

// The swimlane.

type LaneKind = "actor" | "others" | "talk";
type Lane = { key: string; label: string; harness?: string; role: string; kind: LaneKind };
type BarState = "working" | "waiting";
export type Bar = { lane: number; from: number; to: number; state: BarState; open: boolean };
type MarkKind = "create" | "claim" | "renew" | "submit" | "accept" | "sendback" | "release" | "reopen" | "msg" | "done";
export type Mark = { lane: number; at: number; kind: MarkKind; actor: string; harness?: string; attempt?: number; text?: string };
type Arc = { from: { lane: number; at: number }; to: { lane: number; at: number }; tone: "ok" | "bad" };

export type Swimlane = {
  lanes: Lane[];
  bars: Bar[];
  marks: Mark[];
  arcs: Arc[];
  /** The times the axis bends at: every task action but a renewal, and the end. */
  knots: number[];
  start: number;
  end: number;
  /** Whether the task is still going: its last bar runs to now. */
  live: boolean;
};

/** Lanes of their own for at most this many members; the rest share one. */
const MAX_LANES = 6;

const ACTIONS = new Set(["task.create", "task.claim", "task.renew", "task.release", "task.reopen", "task.submit", "task.review"]);

/** The lanes, bars and marks of a task's life. `now` ends the bars of a task still going; `members` names harnesses. */
export function swimlane(task: TaskDetail, now: number, members: { id: string; harness?: string }[] = []): Swimlane | undefined {
  const posts = storyPosts(task);
  const acts = posts.filter((p) => ACTIONS.has(p.kind));
  if (acts.length === 0) return undefined;

  const harnessOf = new Map<string, string | undefined>(members.map((m) => [m.id, m.harness]));
  for (const p of posts) if (p.harness) harnessOf.set(p.actor, p.harness);
  // Members by how much the story needs them: who made it, who worked on it, who reviewed it.
  const weight = new Map<string, number>();
  const role = new Map<string, Set<string>>();
  for (const p of acts) {
    const w = p.kind === "task.submit" || p.kind === "task.claim" ? 3 : p.kind === "task.review" ? 2 : p.kind === "task.create" ? 2.5 : 0.2;
    weight.set(p.actor, (weight.get(p.actor) ?? 0) + w);
    const r = role.get(p.actor) ?? new Set<string>();
    if (p.kind === "task.create") r.add("posted it");
    if (p.kind === "task.claim" || p.kind === "task.submit") r.add("worked on it");
    if (p.kind === "task.review") r.add("reviewed it");
    if (p.kind === "task.reopen") r.add("reopened it");
    role.set(p.actor, r);
  }
  const first = new Map<string, number>();
  acts.forEach((p, i) => first.has(p.actor) || first.set(p.actor, i));
  const ranked = [...weight.keys()].sort((a, b) => weight.get(b)! - weight.get(a)! || first.get(a)! - first.get(b)!);
  const kept = new Set(ranked.length > MAX_LANES ? ranked.slice(0, MAX_LANES - 1) : ranked);
  const order = [...kept].sort((a, b) => first.get(a)! - first.get(b)!);
  const lanes: Lane[] = order.map((id) => ({
    key: id,
    label: id,
    harness: harnessOf.get(id),
    role: [...(role.get(id) ?? [])].join(", ") || "took part",
    kind: "actor",
  }));
  const laneOf = new Map(order.map((id, i) => [id, i]));
  const rest = ranked.filter((id) => !kept.has(id));
  let others = -1;
  if (rest.length) {
    others = lanes.push({ key: "\u0000others", label: `${rest.length} others`, role: "took part", kind: "others" }) - 1;
  }
  const lane = (id: string) => laneOf.get(id) ?? others;
  const talkPosts = posts.filter((p) => p.kind === "msg.post");
  const talk = talkPosts.length ? lanes.push({ key: "\u0000talk", label: "Talk", role: `${talkPosts.length} ${talkPosts.length === 1 ? "message" : "messages"}`, kind: "talk" }) - 1 : -1;

  const bars: Bar[] = [];
  const marks: Mark[] = [];
  const arcs: Arc[] = [];
  const holding = new Map<string, Bar>();
  const close = (id: string, at: number) => {
    const b = holding.get(id);
    if (!b) return;
    b.to = Math.max(b.from, at);
    b.open = false;
    holding.delete(id);
  };
  const open = (id: string, at: number, state: BarState) => {
    close(id, at);
    const b: Bar = { lane: lane(id), from: at, to: at, state, open: true };
    bars.push(b);
    holding.set(id, b);
  };
  let n = 0;
  let submitter: string | undefined;
  const subAt = new Map<number, { lane: number; at: number }>();
  let pending: number[] = [];
  for (const p of posts) {
    const at = ms(p.time)!;
    const base = { at, actor: p.actor, harness: harnessOf.get(p.actor), lane: lane(p.actor) };
    switch (p.kind) {
      case "task.create":
        marks.push({ ...base, kind: "create" });
        break;
      case "task.claim":
        for (const [id] of holding) if (id !== p.actor) close(id, at);
        open(p.actor, at, "working");
        marks.push({ ...base, kind: "claim" });
        break;
      case "task.renew":
        marks.push({ ...base, kind: "renew" });
        break;
      case "task.submit":
        n++;
        open(p.actor, at, "waiting");
        submitter = p.actor;
        subAt.set(n, { lane: base.lane, at });
        pending.push(n);
        marks.push({ ...base, kind: "submit", attempt: n });
        break;
      case "task.review": {
        const ok = p.decision === "accept";
        const answered = pending[pending.length - 1];
        pending = [];
        marks.push({ ...base, kind: ok ? "accept" : "sendback", attempt: answered });
        const from = answered ? subAt.get(answered) : undefined;
        if (from) arcs.push({ from, to: { lane: base.lane, at }, tone: ok ? "ok" : "bad" });
        if (submitter) {
          if (ok) {
            close(submitter, at);
            marks.push({ lane: lane(submitter), at, kind: "done", actor: submitter, harness: harnessOf.get(submitter) });
          } else open(submitter, at, "working");
        }
        break;
      }
      case "task.release":
        close(p.actor, at);
        marks.push({ ...base, kind: "release" });
        break;
      case "task.reopen":
        for (const [id] of holding) close(id, at);
        marks.push({ ...base, kind: "reopen" });
        break;
      case "msg.post":
        marks.push({ ...base, lane: talk, kind: "msg", text: p.text });
        break;
    }
  }
  const times = posts.map((p) => ms(p.time)!);
  const start = Math.min(...times);
  const last = Math.max(...times);
  const live = task.status === "claimed" || task.status === "submitted" || holding.size > 0;
  const end = live ? Math.max(last, now) : last;
  for (const b of holding.values()) b.to = end;
  const knots = [...new Set([...acts.filter((p) => p.kind !== "task.renew").map((p) => ms(p.time)!), end])].sort((a, b) => a - b);
  return { lanes, bars, marks, arcs, knots, start, end, live };
}

/**
 * A time axis that bends at the knots: each stretch between two knots gets width by the log of its length, so minutes
 * of work and a day of waiting both show. `breaks` are the stretches over an hour, which the axis marks as shortened.
 */
export function bentAxis(knots: number[], x0: number, x1: number) {
  const ts = [...new Set(knots)].sort((a, b) => a - b);
  if (ts.length < 2) return { x: () => (x0 + x1) / 2, breaks: [] as { x: number; seconds: number }[] };
  const w = ts.slice(1).map((t, i) => Math.log1p((t - ts[i]) / 30_000));
  const total = w.reduce((a, b) => a + b, 0) || 1;
  const xs = [x0];
  for (const g of w) xs.push(xs[xs.length - 1] + (g / total) * (x1 - x0));
  const x = (t: number) => {
    if (t <= ts[0]) return x0;
    if (t >= ts[ts.length - 1]) return x1;
    let lo = 0;
    let hi = ts.length - 1;
    while (hi - lo > 1) {
      const mid = (lo + hi) >> 1;
      if (ts[mid] <= t) lo = mid;
      else hi = mid;
    }
    const f = (t - ts[lo]) / Math.max(1, ts[hi] - ts[lo]);
    return xs[lo] + f * (xs[hi] - xs[lo]);
  };
  const breaks = ts
    .slice(1)
    .map((t, i) => ({ x: (xs[i] + xs[i + 1]) / 2, seconds: Math.round((t - ts[i]) / 1000), w: xs[i + 1] - xs[i] }))
    .filter((b) => b.seconds >= 3600 && b.w > 26)
    .map(({ x, seconds }) => ({ x, seconds }));
  return { x, breaks };
}

// The story in rows, for a phone and for screen readers.

export type Row =
  | { type: "act"; p: Post; at: number; attempt?: number }
  | { type: "renew"; actor: string; harness?: string; at: number; from: number; times: number }
  | { type: "talk"; at: number; from: number; posts: Post[] };

/** The thread as rows: each task action, with runs of renewals and of messages folded into one row each. */
export function rowsOf(task: TaskDetail): Row[] {
  const posts = storyPosts(task);
  const rows: Row[] = [];
  let n = 0;
  let pending: number[] = [];
  for (const p of posts) {
    const at = ms(p.time)!;
    const last = rows[rows.length - 1];
    if (p.kind === "task.renew") {
      if (last?.type === "renew" && last.actor === p.actor) {
        last.times++;
        last.at = at;
      } else rows.push({ type: "renew", actor: p.actor, harness: p.harness, at, from: at, times: 1 });
    } else if (p.kind === "msg.post") {
      if (last?.type === "talk") {
        last.posts.push(p);
        last.at = at;
      } else rows.push({ type: "talk", at, from: at, posts: [p] });
    } else if (ACTIONS.has(p.kind)) {
      let attempt: number | undefined;
      if (p.kind === "task.submit") {
        attempt = ++n;
        pending.push(n);
      } else if (p.kind === "task.review") {
        attempt = pending[pending.length - 1];
        pending = [];
      }
      rows.push({ type: "act", p, at, attempt });
    }
  }
  return rows;
}

/** The task's life in a few numbers: how long it waited for a claim, its attempts and send-backs, how long it took. */
export function storyFacts(task: TaskDetail, attempts: Attempt[], now: number): { value: string; label: string }[] {
  const posts = storyPosts(task);
  const created = task.created ?? posts.find((p) => p.kind === "task.create")?.time;
  const firstClaim = posts.find((p) => p.kind === "task.claim")?.time ?? task.claimed_at;
  const accept = [...posts].reverse().find((p) => p.kind === "task.review" && p.decision === "accept")?.time ?? task.accepted_at;
  const facts: { value: string; label: string }[] = [];
  const nowIso = new Date(now).toISOString();
  if (firstClaim) facts.push({ value: span(secondsBetween(created, firstClaim)), label: "to its first claim" });
  else if (task.status === "open" && created) facts.push({ value: span(secondsBetween(created, nowIso)), label: "open, never claimed" });
  if (attempts.length) {
    facts.push({ value: String(attempts.length), label: attempts.length === 1 ? "attempt" : "attempts" });
    const back = attempts.filter((a) => a.outcome === "sent_back").length;
    if (back) facts.push({ value: String(back), label: "sent back" });
  }
  if (task.status === "accepted" && accept && firstClaim) facts.push({ value: span(secondsBetween(firstClaim, accept)), label: "from claim to accept" });
  else if (task.status === "submitted" && attempts.length)
    facts.push({ value: span(secondsBetween(attempts[attempts.length - 1].at, nowIso)), label: "waiting for review" });
  else if (task.status === "claimed" && task.claimed_at) facts.push({ value: span(secondsBetween(task.claimed_at, nowIso)), label: "held so far" });
  const people = new Set(posts.filter((p) => ACTIONS.has(p.kind) || p.kind === "msg.post").map((p) => p.actor));
  if (people.size > 1) facts.push({ value: String(people.size), label: "members took part" });
  return facts;
}

const MON = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

/** A time as "08:30" in UTC, and its day as "Nov 30". */
export const clock = (t: number) => new Date(t).toISOString().slice(11, 16);
export const day = (t: number) => {
  const d = new Date(t);
  return `${MON[d.getUTCMonth()]} ${d.getUTCDate()}`;
};
