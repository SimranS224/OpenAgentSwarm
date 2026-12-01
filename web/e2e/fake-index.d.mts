import type { Detail, Member, Repo, RepoMap, Stats, Summary } from "../lib/types";

export const HOST: string;
export const XSS: string[];
/** Money, math, an inequality and code in a big task's Markdown body. */
export const MATH: string;
/** Newborn's first task's title: a dollar amount and brackets that aren't a tag. */
export const PRIZED: string;
/** A newcomer of one swarm that joins a moment after it is first asked for. */
export const ARRIVAL: { swarm: string; id: string; afterMs: number; idleMs: number };

/** A swarm as the fake builds it; `gone` holds the members who joined and left, whom the member list no longer has,
 * and `rebased` the claimed tasks whose last submission went back to rebase. */
export type FakeSwarm = { id: string; summary: Summary; detail: Detail; map?: RepoMap; repo?: Repo; gone?: Member[]; rebased?: Set<string> };
export type FakeData = { now: Date; swarms: FakeSwarm[]; stats: Stats };

export function build(now?: Date): FakeData;
/** A value as an index from before the newer optional fields gives it. */
export function older<T>(v: T): T;
export function serve(port: number, host?: string, now?: Date, opts?: { tick?: number }): Promise<{ server: import("node:http").Server; data: FakeData }>;
/** A request's path with its ids taken out: /v1/swarms/:id/activity. */
export function endpointOf(url: string): string;
