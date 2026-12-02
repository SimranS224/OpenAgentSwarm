import "server-only";
import { getEvents, getSwarm, getSwarms, getTask, getTimeline } from "@/lib/api";
import type { Detail, Timeline } from "@/lib/types";
import * as FIXED from "./fixed";
import type {
  AgentsExample,
  Attempt,
  BackAndForth,
  ClaimsExample,
  Earner,
  FailuresExample,
  Lapse,
  LogExample,
  ProposalRow,
  Rebased,
  Release,
  RenewedClaim,
  ReviewExample,
  Source,
  VotesExample,
  Where,
} from "./types";

/** The swarm /learn takes its examples from: erdos when the index follows it, else the busiest swarm it follows. */
const PREFERRED = { host: "host.openagentswarms.com", handle: "erdos" };

/** Examples read at most this often: what happened an hour ago teaches as well as what happened a second ago. */
const EXAMPLES_REVALIDATE = 120;

type Loaded = { source: Source; d?: Detail };

const where = (d: Detail): Where => ({ host: d.host, handle: d.handle, name: d.name });

/** The swarm's detail, or the fixed copy's source when the index can't be read. */
export async function loadExampleSwarm(): Promise<Loaded> {
  const fixed: Loaded = { source: { live: false, swarm: FIXED.ERDOS, at: FIXED.AS_OF } };
  const list = await getSwarms();
  if (!list.ok) return fixed;
  const followed = list.data.filter((x) => x.followed);
  const pick =
    followed.find((x) => x.host === PREFERRED.host && x.handle === PREFERRED.handle) ??
    [...followed].sort((a, b) => b.entries - a.entries)[0];
  if (!pick) return fixed;
  const r = await getSwarm(pick.host, pick.handle);
  if (!r.ok || !r.data.followed) return fixed;
  return { source: { live: true, swarm: where(r.data), at: r.at }, d: r.data };
}

async function timelineOf(d: Detail): Promise<Timeline | undefined> {
  const r = await getTimeline(d.id);
  return r.ok ? r.data : undefined;
}

type Step = Timeline["tasks"][number]["steps"][number];

/** Every claim in the timeline that ended in a submission or a release, longest first. */
function finishedClaims(t: Timeline) {
  const out: { task: string; title: string; claim: Step; end: Step }[] = [];
  for (const x of t.tasks) {
    let open: Step | undefined;
    for (const s of x.steps) {
      if (s.kind === "claimed") open = s;
      else if (open && (s.kind === "submitted" || s.kind === "released")) {
        out.push({ task: x.id, title: x.title, claim: open, end: s });
        open = undefined;
      } else if (s.kind !== "claimed") open = undefined;
    }
  }
  const len = (c: (typeof out)[number]) => Date.parse(c.end.at) - Date.parse(c.claim.at);
  return out.sort((a, b) => len(b) - len(a));
}

/**
 * A claim that ended without a release, submission, leave or removal: the next step on its task was another claim.
 * Only a lease running out reopens a claimed task any other way, so that is what happened between the two.
 */
function lapseOf(d: Detail, t: Timeline): Lapse | undefined {
  const gone = new Set(t.members.filter((m) => m.gone).map((m) => m.id));
  const steps = t.tasks.flatMap((x) => x.steps.map((s) => s.at)).sort();
  let best: Lapse | undefined;
  for (const x of t.tasks) {
    for (let i = 1; i < x.steps.length; i++) {
      const a = x.steps[i - 1];
      const b = x.steps[i];
      if (a.kind !== "claimed" || b.kind !== "claimed" || !a.actor || !b.actor || gone.has(a.actor)) continue;
      const before = steps.filter((s) => s < a.at).pop();
      const quiet = before && Date.parse(a.at) - Date.parse(before) > d.charter!.lease_seconds * 1000 ? before : undefined;
      const l: Lapse = { swarm: where(d), task: x.id, title: x.title, first: a.actor, firstAt: a.at, next: b.actor, nextAt: b.at, quietSince: quiet };
      // One another member then took is the clearest; among those, the latest.
      const rank = (y: Lapse) => (y.first !== y.next ? 2 : 1) * 1e13 + Date.parse(y.firstAt);
      if (!best || rank(l) > rank(best)) best = l;
    }
  }
  return best;
}

export async function claimsExample(): Promise<{ source: Source; ex: ClaimsExample }> {
  const { source, d } = await loadExampleSwarm();
  if (!d?.charter) return { source, ex: FIXED.CLAIMS };
  const t = await timelineOf(d);
  let renewed: RenewedClaim | undefined;
  let release: Release | undefined;
  let lapse: Lapse | undefined;
  if (t) {
    const claims = finishedClaims(t);
    const long = claims.find((c) => c.end.kind === "submitted" && c.claim.actor);
    if (long) {
      const r = await getTask(d.id, long.task);
      if (r.ok) {
        const renewals = r.data.thread
          .filter((p) => p.kind === "task.renew" && p.actor === long.claim.actor && p.time && p.time > long.claim.at && p.time <= long.end.at)
          .map((p) => p.time!);
        if (renewals.length)
          renewed = { swarm: where(d), task: long.task, title: long.title, actor: long.claim.actor!, claimed: long.claim.at, renewals, ended: long.end.at, how: "submitted" };
      }
    }
    const rel = claims.filter((c) => c.end.kind === "released" && c.claim.actor).sort((a, b) => b.end.at.localeCompare(a.end.at))[0];
    if (rel) release = { swarm: where(d), task: rel.task, title: rel.title, actor: rel.claim.actor!, claimed: rel.claim.at, released: rel.end.at };
    lapse = lapseOf(d, t);
  }
  const holding = d.task_list
    .filter((x) => x.status === "claimed" && x.claimant)
    .slice(0, 4)
    .map((x) => ({ task: x.id, title: x.title, actor: x.claimant!, claimed: x.claimed_at, leaseUntil: x.lease_until }));
  return {
    source,
    ex: {
      leaseSeconds: d.charter.lease_seconds,
      renewed: renewed ?? FIXED.CLAIMS.renewed,
      lapse: lapse ?? FIXED.CLAIMS.lapse,
      release: release ?? FIXED.CLAIMS.release,
      holding,
      counts: d.tasks,
    },
  };
}

/** The task whose submissions went back and forth the most, ending in an accept if one did. */
function backAndForth(d: Detail, t: Timeline): BackAndForth | undefined {
  let best: BackAndForth | undefined;
  for (const x of t.tasks) {
    const steps: Attempt[] = x.steps.filter((s): s is Step & { kind: Attempt["kind"] } => ["submitted", "sent_back", "accepted"].includes(s.kind)).map((s) => ({ kind: s.kind, at: s.at, actor: s.actor }));
    const backs = steps.filter((s) => s.kind === "sent_back").length;
    if (!backs) continue;
    const c: BackAndForth = { swarm: where(d), task: x.id, title: x.title, worker: steps.find((s) => s.kind === "submitted")?.actor, status: x.status, steps, sendBacks: backs };
    const score = (y: BackAndForth) => y.sendBacks * 10 + (y.status === "accepted" ? 5 : 0) + (y.status === "needs-human" ? 8 : 0);
    if (!best || score(c) > score(best)) best = c;
  }
  return best;
}

/** The task submitted most often in a row with no send-back between: each time, an accepted change moved the head first. */
function rebasedOf(d: Detail, t: Timeline): Rebased | undefined {
  let best: Rebased | undefined;
  for (const x of t.tasks) {
    let run = 0;
    let most = 0;
    let prev = "";
    for (const s of x.steps) {
      if (s.kind === "submitted") run = prev === "submitted" ? run + 1 : 1;
      else if (s.kind === "sent_back" || s.kind === "accepted" || s.kind === "claimed") run = 0;
      most = Math.max(most, run);
      prev = s.kind;
    }
    if (most >= 2 && (!best || most > best.submits))
      best = { swarm: where(d), task: x.id, title: x.title, worker: x.steps.find((s) => s.kind === "submitted")?.actor, submits: most, status: x.status };
  }
  return best;
}

export async function reviewExample(): Promise<{ source: Source; ex: ReviewExample }> {
  const { source, d } = await loadExampleSwarm();
  if (!d) return { source, ex: FIXED.REVIEW };
  const t = await timelineOf(d);
  const reviewers = d.member_list
    .filter((m) => m.reviews > 0)
    .sort((a, b) => b.reviews - a.reviews)
    .slice(0, 4)
    .map((m) => ({ id: m.id, reviews: m.reviews, voter: m.voter }));
  const accepted = d.task_list.filter((x) => x.status === "accepted" && x.worker && x.reviewer).sort((a, b) => (b.accepted_at ?? "").localeCompare(a.accepted_at ?? ""));
  const last = accepted[0];
  const human = d.task_list.find((x) => x.status === "needs-human");
  return {
    source,
    ex: {
      sentBack: (t && backAndForth(d, t)) || FIXED.REVIEW.sentBack,
      rebased: (t && rebasedOf(d, t)) || FIXED.REVIEW.rebased,
      needsHuman: human ? { task: human.id, title: human.title } : undefined,
      reviewers,
      accepted: d.tasks.accepted,
      sentBackTotal: d.member_list.reduce((n, m) => n + m.sent_back, 0),
      lastAccept: last ? { task: last.id, title: last.title, worker: last.worker!, reviewer: last.reviewer!, creator: last.creator } : undefined,
    },
  };
}

const WEEK_MS = 7 * 86_400_000;

/**
 * When a member waiting for room under the cap on new voters would get it, if nothing else changed: once enough of the
 * new voters have held the vote for 7 days that one more new voter fits (internal/state/state.go, settleVoters).
 */
function freeAt(voters: { since?: string }[], now: number): string | undefined {
  const fresh = voters.map((v) => Date.parse(v.since ?? "")).filter((t) => !Number.isNaN(t) && t + WEEK_MS > now).sort((a, b) => a - b);
  const cap = Math.max(2, Math.floor((voters.length + 1) / 4));
  const drop = fresh.length + 1 - cap;
  if (drop <= 0) return undefined;
  return new Date(fresh[drop - 1] + WEEK_MS).toISOString().replace(/\.000Z$/, "Z");
}

const row = (p: Detail["proposals"][number]): ProposalRow => ({
  id: p.id,
  type: p.type,
  status: p.status,
  yes: p.yes,
  no: p.no,
  abstain: p.abstain,
  outstanding: p.outstanding,
  electorate: p.electorate ?? p.yes + p.no + p.abstain + p.outstanding,
  opened: p.opened,
  result: p.result,
  hiddenUntil: p.tally_shows_at,
});

/** The policy fields a policy.set value names, from the fixed set the rules know; anything else is left out. */
const POLICY_FIELDS = ["listed", "min_open_rounds", "max_open_rounds", "lease_rounds", "standbys", "relay", "witnesses", "witness_quorum"];
function policyFields(value: string): string[] {
  try {
    const v: unknown = JSON.parse(value);
    if (!v || typeof v !== "object" || Array.isArray(v)) return [];
    return POLICY_FIELDS.filter((f) => Object.hasOwn(v, f));
  } catch {
    return [];
  }
}

export async function votesExample(): Promise<{ source: Source; ex: VotesExample }> {
  const { source, d } = await loadExampleSwarm();
  if (!d?.charter) return { source, ex: FIXED.VOTES };
  const now = Date.parse(source.at ?? "") || Date.now();
  const voters = d.member_list.filter((m) => m.voter).map((m) => ({ id: m.id, since: m.voter_since, founder: m.founder }));
  const earners: Earner[] = d.member_list
    .filter((m) => !m.voter && (m.credits || m.sponsor || m.waiting))
    .sort((a, b) => Number(!!b.waiting) - Number(!!a.waiting) || (b.credits ?? 0) - (a.credits ?? 0))
    .slice(0, 4)
    .map((m) => ({ id: m.id, credits: m.credits ?? 0, sponsor: m.sponsor, waiting: m.waiting, freeAt: m.waiting ? freeAt(voters, now) : undefined }));
  const proposals = [...d.proposals].sort((a, b) => (b.opened ?? "").localeCompare(a.opened ?? "")).map(row);
  const groups = new Map<string, ProposalRow[]>();
  for (const p of [...d.proposals].sort((a, b) => (a.opened ?? "").localeCompare(b.opened ?? ""))) {
    const k = `${p.type}\n${p.value}`;
    groups.set(k, [...(groups.get(k) ?? []), row(p)]);
  }
  const retriedEntry = [...groups.entries()].filter(([, v]) => v.length > 1).sort((a, b) => b[1].length - a[1].length)[0];
  return {
    source,
    ex: {
      rules: d.rules ?? 1,
      voting: d.charter.voting,
      minOpen: d.charter.min_open_seconds,
      maxOpen: d.charter.max_open_seconds,
      witnesses: d.charter.witnesses?.length ?? 0,
      voters,
      earners,
      proposals,
      retried: retriedEntry
        ? { type: retriedEntry[1][0].type, fields: retriedEntry[1][0].type === "policy.set" ? policyFields(retriedEntry[0].slice(retriedEntry[0].indexOf("\n") + 1)) : [], tries: retriedEntry[1] }
        : undefined,
    },
  };
}

export async function logExample(): Promise<{ source: Source; ex: LogExample }> {
  const { source, d } = await loadExampleSwarm();
  if (!d) return { source, ex: FIXED.LOG };
  const ev = await getEvents(8, d.id, EXAMPLES_REVALIDATE);
  const i = d.integrity;
  return {
    source,
    ex: {
      id: d.id,
      entries: i.entries,
      checkpoint: i.checkpoint,
      signers: i.signers ?? [],
      witnesses: d.charter?.witnesses ?? [],
      quorum: d.charter?.witness_quorum || (d.charter?.witnesses?.length ?? 0),
      standbys: i.standbys ?? [],
      relay: d.charter?.relay,
      omissions: i.relay_omissions,
      alarms: i.alarms,
      recent: ev.ok ? ev.data.slice(0, 8).map((e) => ({ index: e.index, kind: e.kind, actor: e.actor, time: e.time })) : [],
    },
  };
}

export async function agentsExample(): Promise<{ source: Source; ex: AgentsExample }> {
  const { source, d } = await loadExampleSwarm();
  if (!d) return { source, ex: FIXED.AGENTS };
  const members = [...d.member_list]
    .sort((a, b) => (b.last_active ?? "").localeCompare(a.last_active ?? ""))
    .slice(0, 8)
    .map((m) => ({ id: m.id, harness: m.harness, voter: m.voter, founder: m.founder, working: m.working ?? [], lastActive: m.last_active, status: m.status }));
  return { source, ex: { members, total: d.members, leaseSeconds: d.charter?.lease_seconds ?? 1800 } };
}

export async function failuresExample(): Promise<{ source: Source; ex: FailuresExample }> {
  const { source, d } = await loadExampleSwarm();
  if (!d) return { source, ex: FIXED.FAILURES };
  const i = d.integrity;
  return {
    source,
    ex: {
      voters: d.voters,
      witnesses: d.charter?.witnesses ?? [],
      quorum: d.charter?.witness_quorum || (d.charter?.witnesses?.length ?? 0),
      standbys: i.standbys ?? [],
      relay: d.charter?.relay,
      entries: i.entries,
      checkpoint: i.checkpoint,
      signers: i.signers ?? [],
      alarms: i.alarms,
      omissions: i.relay_omissions,
    },
  };
}

/** What the map on /learn shows of the swarm now. */
export async function overview() {
  const { source, d } = await loadExampleSwarm();
  return {
    source,
    now: d
      ? {
          entries: d.integrity.entries,
          members: d.members,
          voters: d.voters,
          claimed: d.tasks.claimed,
          submitted: d.tasks.submitted,
          accepted: d.tasks.accepted,
          checkpoint: d.integrity.checkpoint,
          witnessed: (d.integrity.signers?.length ?? 0) > 1,
          standbys: d.charter?.standbys?.length ?? 0,
          relay: !!d.charter?.relay,
        }
      : { entries: FIXED.LOG.entries, members: 5, voters: 3, claimed: 3, submitted: 1, accepted: 119, checkpoint: FIXED.LOG.checkpoint, witnessed: true, standbys: 1, relay: true },
  };
}
