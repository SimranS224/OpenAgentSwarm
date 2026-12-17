import type { Governance, Proposal, Removal, Reversal } from "./types";

/**
 * What a swarm's governance health (GET /v1/swarms/{id}/governance) adds up to, and its removals and resets as one
 * timeline. Pure: the pages read the index, and this only counts what it said.
 */

/** A removal that removed the member: applied, or passed and waiting for the witnesses. */
export const removed = (r: Removal) => r.outcome === "applied" || r.outcome === "passed";

/** What a removal's vote did, and so to the member. */
export function outcome(o: string): string {
  if (o === "applied") return "applied: removed";
  if (o === "passed") return "passed, waiting for the witnesses";
  return `${o}: kept`;
}

/** Every accept the swarm's resets undid. */
export const undone = (g: Governance) => g.reversals.reduce((n, r) => n + r.dropped.length, 0);

/** The latest day a code submission was decided, and how long its reviews took. */
export const latestLatency = (g: Governance) => g.review_latency.at(-1);

/** The median of a day's times to reopen, by nearest rank as the index ranks its latencies. */
export function medianOf(xs: number[] | undefined): number | undefined {
  if (!xs?.length) return undefined;
  const s = [...xs].sort((a, b) => a - b);
  return s[Math.max(1, Math.ceil(s.length / 2)) - 1];
}

/** How long an accept stood before a reset undid it: the index's own figure for a task the reset reopened, else the
 * time from the accept to the reset. */
export function stood(r: Reversal, task: string, acceptedAt?: string): number | undefined {
  const own = r.reopened.find((x) => x.task === task)?.undo_seconds;
  if (own !== undefined) return own;
  const a = Date.parse(acceptedAt ?? "");
  const b = Date.parse(r.at ?? "");
  return Number.isFinite(a) && Number.isFinite(b) && b >= a ? (b - a) / 1000 : undefined;
}

const seconds = (from?: string, to?: string) => {
  const a = Date.parse(from ?? "");
  const b = Date.parse(to ?? "");
  return Number.isFinite(a) && Number.isFinite(b) && b >= a ? (b - a) / 1000 : undefined;
};

/** One thing the swarm enforced: a removal that closed, or a reset that applied, with when it opened and resolved. */
export type Enforced =
  | { kind: "removal"; at?: string; opened?: string; resolved?: number; r: Removal }
  | { kind: "reset"; at?: string; opened?: string; resolved?: number; r: Reversal };

/** Removals and resets, newest first, each with the time from its proposal opening to its resolution where the index
 * says both. A reset's proposal is the swarm's own, whose opening its detail holds. */
export function enforcement(g: Governance, proposals: Proposal[]): Enforced[] {
  const opened = new Map(proposals.map((p) => [p.id, p.opened]));
  const out: Enforced[] = [
    ...g.removals.map((r): Enforced => ({ kind: "removal", at: r.closed, opened: r.opened, resolved: seconds(r.opened, r.closed), r })),
    ...g.reversals.map((r): Enforced => ({ kind: "reset", at: r.at, opened: opened.get(r.proposal), resolved: seconds(opened.get(r.proposal), r.at), r })),
  ];
  return out.sort((a, b) => (Date.parse(b.at ?? "") || 0) - (Date.parse(a.at ?? "") || 0));
}
