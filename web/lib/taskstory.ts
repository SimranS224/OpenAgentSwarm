import { duration } from "./format";
import { settled, type Settled } from "./settle";
import type { Detail, Post, TaskDetail } from "./types";

/** A task's life read from its thread: each submission as an attempt, and the lanes, bars and marks of its swimlane. */

type Outcome = "accepted" | "sent_back" | "requeued" | "replaced" | "waiting" | "withdrawn" | "unreviewed";

/**
 * A post of the task's story. Besides the thread's own, the swarm's rules imply two the thread never records: a waiting
 * submission goes back to its worker to rebase when another change lands in the repository first (`task.requeue`, with
 * the change that `landed`), and a claim no one renews runs out (`task.lapse`). Under rules 5 its verdicts are read as
 * the outcomes they came to (lib/settle.ts).
 */
export type StoryPost = Settled & {
  landed?: { id: string; title: string };
  /** Under rules 5, for a bid or a withdrawn one: whose claim it contested. */
  contests?: string;
  /** For a draw: how many bids it settled. */
  bidders?: number;
  /** For a lapse or a release under rules 5: the claim passed on rather than reopening the task, to `passedTo` once known. */
  passed?: boolean;
  passedTo?: string;
};

export type Attempt = {
  n: number;
  post: Post;
  by: string;
  at?: string;
  base?: string;
  head?: string;
  bundle?: number;
  /** What the work on it started from: the claim, the review that sent the attempt before back, the requeue of the one
   * before, or the attempt it replaced. */
  from?: { kind: "claim" | "review" | "requeue" | "attempt"; iso: string };
  review?: Settled;
  /** Under rules 5, how many sealed verdicts it has had while it waits for them to be revealed. */
  sealed?: number;
  requeue?: StoryPost;
  /** When its worker's claim ran out after it went back to rebase, with no new attempt. */
  lapsed?: string;
  outcome: Outcome;
  /** Messages posted after it and before the next attempt. */
  notes: Post[];
};

export type Story = { posts: StoryPost[]; attempts: Attempt[]; thread: (Post & Partial<StoryPost>)[] };

/** What a member's bridge ends a summary with when it sends a change the head moved past again on its own. */
const RESUBMIT_NOTE = "(Resubmitted onto the new head by the bridge, unchanged.)";

/** An attempt's summary without the bridge's note, and whether it ends with one. */
export function ownSummary(summary?: string): { text?: string; bridged: boolean } {
  const t = summary?.trim();
  return t?.endsWith(RESUBMIT_NOTE) ? { text: t.slice(0, -RESUBMIT_NOTE.length).trim(), bridged: true } : { text: t, bridged: false };
}

const ms = (iso?: string) => {
  const t = iso ? Date.parse(iso) : NaN;
  return Number.isFinite(t) ? t : undefined;
};

const iso = (t: number) => new Date(t).toISOString().replace(".000Z", "Z");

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

const byIndex = (a: Post, b: Post) => a.index - b.index;
const byTime = (a: Post, b: Post) => ms(a.time)! - ms(b.time)! || a.index - b.index;

/**
 * The thread's timed posts, oldest first, with the steps the task's own fields record but the thread lacks: an index
 * older than the task view sends no thread, and still says when the task was made, claimed, submitted and accepted.
 */
function storyPosts(task: TaskDetail, thread: Settled[]): Settled[] {
  const posts = thread.filter((p) => ms(p.time) !== undefined);
  const has = (kind: string) => posts.some((p) => p.kind === kind);
  const add = (time: string | undefined, kind: string, actor: string | undefined, decision?: string) => {
    if (ms(time) !== undefined && actor) posts.push({ index: -1, time, kind, actor, decision });
  };
  if (!has("task.create")) add(task.created, "task.create", task.creator);
  if (!has("task.claim")) add(task.claimed_at, "task.claim", task.claimant ?? task.worker);
  if (!has("task.submit")) add(task.submitted_at, "task.submit", task.worker);
  if (!has("task.review") && task.status === "accepted") add(task.accepted_at, "task.review", task.reviewer, "accept");
  return posts.sort(byTime);
}

const ACTIONS = new Set(["task.create", "task.claim", "task.renew", "task.release", "task.reopen", "task.submit", "task.review"]);
const INFERRED = new Set(["task.requeue", "task.lapse"]);
/** Rules 5's bids for a claim, withdrawn bids and draws, read from the thread: the first two are thread posts read anew. */
const CONTEST = new Set(["task.bid", "task.withdraw", "task.drawn"]);
/** Rules 5's sealed verdicts and reveals: rows of the story that leave the task as it was. */
const VERDICTS = new Set(["task.seal", "task.reveal"]);

/** A rules-5 claim's window, while bids may still come or its draw hasn't been made: its bidders in log order, the
 * first the holder until the draw, and when it closes and is drawn. */
type Window = { bidders: string[]; closeAt: number; drawAt: number };

/** How late after its window's close a bid's post may be timed: the tick that closes a window times what came before it. */
const BID_SLACK = 3_000;

/**
 * The requeues and lapses the thread implies, walking it as the host does. A submission waiting for review goes back
 * to its worker when another task's change is accepted into the same repository first; its base is then out of date.
 * A claim lasts the swarm's lease from its claim, renewal, send-back or requeue; one that runs out reopens the task.
 * Ties within a round are read from what came next: a resubmission on the landed change came after it. A submission
 * a review answered was never sent back to rebase.
 *
 * Under rules 5 (the charter's claim timings say so) a claim opens a window: a claim of the task in it is a bid beside
 * the holder's, a bidder's release withdraws its bid, and the holder's passes the claim to the earliest bid left. A draw
 * at the window's draw time gives the claim to one bidder, which the thread never records: the first bidder after it to
 * renew, submit or release, or the task's claimant now, is who won it, and a holder that won a draw and gives the claim
 * up, or lets it lapse, hands it to a runner-up. `relabel` gives the thread posts these read differently.
 */
function inferred(task: TaskDetail, d: Detail, posts: Settled[], now: number): { implied: StoryPost[]; relabel: Map<number, Partial<StoryPost>> } {
  const out: StoryPost[] = [];
  const relabel = new Map<number, Partial<StoryPost>>();
  const repo = task.repo ?? task.change?.repo;
  const taskOf = new Map<string, string>();
  for (const r of d.repositories) if (r.name === repo) for (const c of r.commits) if (c.task) taskOf.set(c.sha, c.task);
  const landed = repo
    ? d.task_list
        .filter((t) => t.id !== task.id && t.repo === repo && t.status === "accepted" && ms(t.accepted_at) !== undefined)
        .map((t) => ({ at: ms(t.accepted_at)!, id: t.id, title: t.title }))
        .sort((a, b) => a.at - b.at)
    : [];
  const lease = d.charter?.lease_seconds ? d.charter.lease_seconds * 1000 : undefined;
  const windowMs = d.charter?.claim_window_seconds ? d.charter.claim_window_seconds * 1000 : undefined;
  const drawMs = (d.charter?.claim_draw_seconds ?? 0) * 1000;
  const live = task.status === "claimed" || task.status === "submitted";
  // A rules-5 accept that landed nothing is the thread's own requeue, timed by the reveal that settled it.
  const acts = posts.filter((p) => ACTIONS.has(p.kind) || (p.kind === "task.requeue" && p.settled));

  let state: "open" | "claimed" | "submitted" | "done" = "open";
  let holder: string | undefined;
  let leased: Post | undefined;
  let pending: Post | undefined;
  let win: Window | undefined;
  // After a draw or a hand-on whose taker the thread doesn't name yet: who may hold the claim.
  let rivals: string[] | undefined;
  let drawn: { at: number; bidders: number } | undefined;
  let handOn: { passed?: boolean; passedTo?: string } | undefined;
  // After a draw whose winner is known: the other bidders, one of whom takes the claim if the winner gives it up.
  let runners: string[] = [];
  const reset = () => {
    win = rivals = drawn = handOn = undefined;
    runners = [];
  };
  const identify = (who: string, p: Post) => {
    if (drawn) out.push({ index: p.index - 0.5, time: iso(drawn.at), kind: "task.drawn", actor: who, harness: p.harness, bidders: drawn.bidders });
    else if (handOn) handOn.passedTo = who;
    runners = (rivals ?? []).filter((r) => r !== who);
    rivals = drawn = handOn = undefined;
    holder = who;
  };
  for (let i = 0; i <= acts.length; i++) {
    const p: Post | undefined = acts[i];
    const t = p ? ms(p.time)! : now;
    const settledBack = p?.kind === "task.requeue";
    if (state === "submitted" && pending?.head && (p ? p.kind !== "task.review" : task.status !== "submitted")) {
      const ts = ms(pending.time)!;
      const own = pending.base ? taskOf.get(pending.base) : undefined;
      const next = p?.kind === "task.submit" && p.base ? taskOf.get(p.base) : undefined;
      const hit = landed.find(
        (l) => l.at >= ts && l.at <= t && l.id !== own && !(p && l.at === t && (p.kind !== "task.submit" || (next !== undefined && next !== l.id))),
      );
      if (settledBack) {
        if (hit) relabel.set(p.index, { landed: { id: hit.id, title: hit.title } });
        state = "claimed";
        holder = pending.actor;
        leased = p;
        pending = undefined;
      } else if (hit) {
        const r: StoryPost = { index: pending.index + 0.5, time: iso(hit.at), kind: "task.requeue", actor: pending.actor, harness: pending.harness, landed: { id: hit.id, title: hit.title } };
        out.push(r);
        state = "claimed";
        holder = pending.actor;
        leased = r;
        pending = undefined;
      }
    }
    // A draw made before this step, unless the index says the window still stands.
    if (win && t > win.drawAt && (p || !task.contest)) {
      if (win.bidders.length > 1) {
        rivals = [...win.bidders];
        holder = undefined;
        drawn = { at: win.drawAt, bidders: win.bidders.length };
        leased = { index: (leased?.index ?? 0) + 0.5, time: iso(win.drawAt), kind: "task.drawn", actor: "" };
      }
      win = undefined;
    }
    if (!p && rivals && task.status === "claimed" && task.claimant && rivals.includes(task.claimant)) {
      identify(task.claimant, { ...acts[acts.length - 1], index: acts[acts.length - 1].index + 1, harness: undefined });
    }
    if (state === "claimed" && (holder || rivals) && leased && !(live && !p)) {
      const from = ms(leased.time)!;
      const deadline = lease !== undefined ? from + lease : undefined;
      const keeps = !!p && (holder ? p.actor === holder : rivals!.includes(p.actor)) && (p.kind === "task.renew" || p.kind === "task.submit" || p.kind === "task.release");
      const over = p ? deadline !== undefined && deadline < t && !keeps : task.status === "open";
      if (over) {
        const at = deadline !== undefined ? Math.min(deadline, t) : from;
        if (holder) {
          const index = leased.index + (Number.isInteger(leased.index) ? 0.5 : 0.25);
          const row: StoryPost = { index, time: iso(at), kind: "task.lapse", actor: holder };
          out.push(row);
          if (p && runners.length) {
            row.passed = true;
            rivals = runners;
            runners = [];
            handOn = row;
            holder = undefined;
            leased = { index, time: iso(at), kind: "task.lapse", actor: "" };
          } else {
            state = "open";
            holder = undefined;
            reset();
          }
        } else {
          // No one the thread names held it, so no row: the claim lapsed unrenewed after its draw or hand-on.
          state = "open";
          reset();
        }
      }
    }
    if (!p) break;
    switch (p.kind) {
      case "task.claim":
        if (state === "claimed" && win && windowMs !== undefined && !win.bidders.includes(p.actor) && t <= win.closeAt + BID_SLACK) {
          relabel.set(p.index, { kind: "task.bid", contests: holder });
          win.bidders.push(p.actor);
          break;
        }
        if (handOn) handOn.passed = false;
        reset();
        state = "claimed";
        holder = p.actor;
        leased = p;
        if (windowMs !== undefined) win = { bidders: [p.actor], closeAt: t + windowMs, drawAt: t + windowMs + drawMs };
        break;
      case "task.renew":
        if (rivals?.includes(p.actor)) identify(p.actor, p);
        if (p.actor === holder) leased = p;
        break;
      case "task.submit":
        if (rivals?.includes(p.actor)) identify(p.actor, p);
        reset();
        state = "submitted";
        holder = p.actor;
        pending = p;
        break;
      case "task.review":
        reset();
        state = p.decision === "accept" ? "done" : "claimed";
        leased = p;
        pending = undefined;
        break;
      case "task.release":
        if (win?.bidders.includes(p.actor)) {
          win.bidders = win.bidders.filter((b) => b !== p.actor);
          if (p.actor !== holder) {
            relabel.set(p.index, { kind: "task.withdraw", contests: holder });
            break;
          }
          if (win.bidders.length) {
            holder = win.bidders[0];
            relabel.set(p.index, { passed: true, passedTo: holder });
            break;
          }
        } else {
          if (rivals?.includes(p.actor)) identify(p.actor, p);
          if (p.actor === holder && runners.length) {
            const row: Partial<StoryPost> = { passed: true };
            relabel.set(p.index, row);
            rivals = runners;
            runners = [];
            handOn = row;
            holder = undefined;
            leased = p;
            break;
          }
        }
        state = "open";
        holder = undefined;
        pending = undefined;
        reset();
        break;
      case "task.reopen":
        state = "open";
        holder = undefined;
        pending = undefined;
        reset();
        break;
    }
  }
  return { implied: out, relabel };
}

/** The task's story: its timed posts with the steps they imply, its attempts, and its thread with rules 5's bids read as
 * bids. */
export function storyOf(task: TaskDetail, d: Detail, now: number): Story {
  const base = settled(task);
  const { implied, relabel } = inferred(task, d, storyPosts(task, base), now);
  const re = <P extends Post>(p: P): P => {
    const r = relabel.get(p.index);
    return r ? { ...p, ...r } : p;
  };
  const thread: StoryPost[] = base.map(re);
  return { posts: [...storyPosts(task, thread), ...implied].sort(byTime), attempts: attemptsOf(task, thread, implied), thread: task.thread.map(re) };
}

/** Each submission in the thread as an attempt, with the review or requeue that answered it and how it ended. */
function attemptsOf(task: TaskDetail, thread: Settled[], implied: StoryPost[]): Attempt[] {
  const out: Attempt[] = [];
  let claim: Post | undefined;
  let answer: { kind: "review" | "requeue"; iso: string } | undefined;
  for (const p of [...thread, ...implied].sort(byIndex) as StoryPost[]) {
    switch (p.kind) {
      case "task.claim":
      case "task.drawn":
        claim = p;
        break;
      case "task.submit": {
        const prev = out[out.length - 1];
        if (prev && prev.outcome === "unreviewed") prev.outcome = "replaced";
        const starts = [
          claim?.time && claim.actor === p.actor ? { kind: "claim" as const, iso: claim.time } : undefined,
          answer,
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
        if (p.time) answer = { kind: "review", iso: p.time };
        break;
      }
      case "task.seal": {
        const last = out[out.length - 1];
        if (last && last.outcome === "unreviewed") last.sealed = (last.sealed ?? 0) + 1;
        break;
      }
      case "task.requeue": {
        const last = out[out.length - 1];
        if (last && last.outcome === "unreviewed") {
          last.outcome = "requeued";
          last.requeue = p;
        }
        if (p.time) answer = { kind: "requeue", iso: p.time };
        break;
      }
      case "task.lapse": {
        const last = out[out.length - 1];
        if (last?.outcome === "requeued" && !last.lapsed) last.lapsed = p.time;
        claim = undefined;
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
  accepted: { label: "accepted", short: "accepted", tone: "st-accepted" },
  sent_back: { label: "sent back", short: "sent back", tone: "bad" },
  requeued: { label: "back to rebase", short: "rebase", tone: "rq" },
  replaced: { label: "replaced before a review", short: "replaced", tone: "" },
  waiting: { label: "waiting for review", short: "in review", tone: "st-submitted" },
  withdrawn: { label: "withdrawn", short: "withdrawn", tone: "" },
  unreviewed: { label: "not reviewed", short: "unreviewed", tone: "" },
};

// The swimlane.

type LaneKind = "actor" | "others" | "talk";
type Lane = { key: string; label: string; harness?: string; role: string; kind: LaneKind };
/** Working on it, waiting for a review, or holding a claim with no sign of work until it runs out. */
type BarState = "working" | "waiting" | "lapsing";
export type Bar = { lane: number; from: number; to: number; state: BarState; open: boolean };
type MarkKind = "create" | "claim" | "bid" | "withdraw" | "drawn" | "renew" | "submit" | "accept" | "sendback" | "requeue" | "lapse" | "release" | "reopen" | "msg" | "done";
export type Mark = {
  lane: number;
  at: number;
  kind: MarkKind;
  actor: string;
  harness?: string;
  attempt?: number;
  text?: string;
  landed?: { id: string; title: string };
  /** For a lapse: how long the claim went without a renewal before it ran out. */
  quiet?: number;
  /** For a bid: whose claim it contested; for a draw, how many bids it settled. */
  contests?: string;
  bidders?: number;
  /** For a lapse or release that handed the claim on: to whom, once known. */
  passed?: boolean;
  passedTo?: string;
};
type Arc = { attempt: number; from: { lane: number; at: number }; to: { lane: number; at: number }; tone: "ok" | "bad" };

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

/** The lanes, bars and marks of a task's life. `now` ends the bars of a task still going; `members` names harnesses. */
export function swimlane(task: TaskDetail, story: Story, now: number, members: { id: string; harness?: string }[] = []): Swimlane | undefined {
  const posts = story.posts;
  const acts = posts.filter((p) => ACTIONS.has(p.kind) || CONTEST.has(p.kind));
  if (acts.length === 0) return undefined;

  const harnessOf = new Map<string, string | undefined>(members.map((m) => [m.id, m.harness]));
  for (const p of posts) if (p.harness) harnessOf.set(p.actor, p.harness);
  // Members by how much the story needs them: who made it, who worked on it, who reviewed it.
  const weight = new Map<string, number>();
  const role = new Map<string, Set<string>>();
  for (const p of acts) {
    const w = p.kind === "task.submit" || p.kind === "task.claim" || p.kind === "task.bid" ? 3 : p.kind === "task.review" ? 2 : p.kind === "task.create" ? 2.5 : 0.2;
    weight.set(p.actor, (weight.get(p.actor) ?? 0) + w);
    const r = role.get(p.actor) ?? new Set<string>();
    if (p.kind === "task.create") r.add("posted it");
    if (p.kind === "task.claim" || p.kind === "task.submit") r.add("worked on it");
    if (p.kind === "task.bid") r.add("bid for it");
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
  // When each member last showed it was at work on the task: its claim, renewal or submission.
  const sign = new Map<string, number>();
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
        sign.set(p.actor, at);
        marks.push({ ...base, kind: "claim" });
        break;
      case "task.bid":
        marks.push({ ...base, kind: "bid", contests: (p as StoryPost).contests });
        break;
      case "task.withdraw":
        marks.push({ ...base, kind: "withdraw", contests: (p as StoryPost).contests });
        break;
      case "task.drawn":
        for (const [id] of holding) if (id !== p.actor) close(id, at);
        open(p.actor, at, "working");
        sign.set(p.actor, at);
        marks.push({ ...base, kind: "drawn", bidders: (p as StoryPost).bidders });
        break;
      case "task.renew":
        sign.set(p.actor, at);
        marks.push({ ...base, kind: "renew" });
        break;
      case "task.submit":
        n++;
        open(p.actor, at, "waiting");
        sign.set(p.actor, at);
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
        if (from) arcs.push({ attempt: answered, from, to: { lane: base.lane, at }, tone: ok ? "ok" : "bad" });
        if (submitter) {
          if (ok) {
            close(submitter, at);
            marks.push({ lane: lane(submitter), at, kind: "done", actor: submitter, harness: harnessOf.get(submitter) });
          } else open(submitter, at, "working");
        }
        break;
      }
      case "task.requeue":
        marks.push({ ...base, kind: "requeue", attempt: pending[pending.length - 1], landed: (p as StoryPost).landed });
        pending = [];
        open(p.actor, at, "working");
        break;
      case "task.lapse": {
        const b = holding.get(p.actor);
        const last = b ? Math.max(b.from, sign.get(p.actor) ?? b.from) : at;
        if (b) {
          close(p.actor, last);
          if (at > last) bars.push({ lane: b.lane, from: last, to: at, state: "lapsing", open: false });
        }
        const { passed, passedTo } = p as StoryPost;
        if (passedTo) open(passedTo, at, "working");
        marks.push({ ...base, kind: "lapse", quiet: Math.round((at - last) / 1000), passed, passedTo });
        break;
      }
      case "task.release": {
        close(p.actor, at);
        const { passed, passedTo } = p as StoryPost;
        if (passedTo) open(passedTo, at, "working");
        marks.push({ ...base, kind: "release", passed, passedTo });
        break;
      }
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
  const live = task.status === "claimed" || task.status === "submitted";
  const end = live ? Math.max(last, now) : last;
  for (const [id, b] of holding) {
    if (live) b.to = end;
    else close(id, sign.get(id) ?? b.from);
  }
  const knots = [...new Set([...posts.filter((p) => (ACTIONS.has(p.kind) && p.kind !== "task.renew") || INFERRED.has(p.kind) || CONTEST.has(p.kind)).map((p) => ms(p.time)!), end])].sort((a, b) => a - b);
  return { lanes, bars: bars.filter((b) => b.open || b.to > b.from), marks, arcs, knots, start, end, live };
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
  | { type: "act"; p: StoryPost; at: number; attempt?: number }
  | { type: "renew"; actor: string; harness?: string; at: number; from: number; times: number }
  | { type: "talk"; at: number; from: number; posts: Post[] };

/** The story as rows: each task action, with runs of renewals and of messages folded into one row each. */
export function rowsOf(story: Story): Row[] {
  const rows: Row[] = [];
  let n = 0;
  let pending: number[] = [];
  for (const p of story.posts) {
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
    } else if (ACTIONS.has(p.kind) || INFERRED.has(p.kind) || VERDICTS.has(p.kind) || CONTEST.has(p.kind)) {
      let attempt: number | undefined;
      if (p.kind === "task.submit") {
        attempt = ++n;
        pending.push(n);
      } else if (VERDICTS.has(p.kind)) {
        attempt = pending[pending.length - 1];
      } else if (p.kind === "task.review" || p.kind === "task.requeue") {
        attempt = pending[pending.length - 1];
        pending = [];
      }
      rows.push({ type: "act", p, at, attempt });
    }
  }
  return rows;
}

/** The task's life in a few numbers: how long it waited for a claim, its attempts, send-backs and rebases, how long it took. */
export function storyFacts(task: TaskDetail, story: Story, now: number): { value: string; label: string }[] {
  const { posts, attempts } = story;
  const created = task.created ?? posts.find((p) => p.kind === "task.create")?.time;
  const firstClaim = posts.find((p) => p.kind === "task.claim")?.time ?? task.claimed_at;
  const accept = [...posts].reverse().find((p) => p.kind === "task.review" && p.decision === "accept")?.time ?? task.accepted_at;
  // The claim the accepted work was done under: its worker's latest before the accept.
  const worker = attempts.find((a) => a.outcome === "accepted")?.by ?? task.worker;
  const before = (p: Post) => (ms(p.time) ?? Infinity) <= (ms(accept) ?? -Infinity);
  const claimed = [...posts].reverse().find((p) => (p.kind === "task.claim" || p.kind === "task.drawn") && p.actor === worker && before(p))?.time ?? task.claimed_at;
  const facts: { value: string; label: string }[] = [];
  const nowIso = new Date(now).toISOString();
  if (firstClaim) facts.push({ value: span(secondsBetween(created, firstClaim)), label: "to its first claim" });
  else if (task.status === "open" && created) facts.push({ value: span(secondsBetween(created, nowIso)), label: "open, never claimed" });
  if (attempts.length) {
    facts.push({ value: String(attempts.length), label: attempts.length === 1 ? "attempt" : "attempts" });
    const back = attempts.filter((a) => a.outcome === "sent_back").length;
    if (back) facts.push({ value: String(back), label: "sent back" });
    const rebased = attempts.filter((a) => a.outcome === "requeued").length;
    if (rebased) facts.push({ value: String(rebased), label: "sent to rebase" });
  }
  if (task.status === "accepted" && accept && claimed) facts.push({ value: span(secondsBetween(claimed, accept)), label: "from claim to accept" });
  else if (task.status === "submitted" && attempts.length)
    facts.push({ value: span(secondsBetween(attempts[attempts.length - 1].at, nowIso)), label: "waiting for review" });
  else if (task.status === "claimed" && task.claimed_at) facts.push({ value: span(secondsBetween(task.claimed_at, nowIso)), label: "held so far" });
  const bids = posts.filter((p) => p.kind === "task.bid").length;
  if (bids) facts.push({ value: String(bids), label: bids === 1 ? "bid against a claim" : "bids against claims" });
  const people = new Set(posts.filter((p) => ACTIONS.has(p.kind) || p.kind === "task.bid" || p.kind === "msg.post").map((p) => p.actor));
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
