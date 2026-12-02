import type { Detail, Member, Repo, RepoMap, Stats, Summary } from "../lib/types";

export const HOST: string;
export const XSS: string[];
/** Money, math, an inequality and code in a big task's Markdown body. */
export const MATH: string;
/** Newborn's first task's title: a dollar amount and brackets that aren't a tag. */
export const PRIZED: string;
/** A newcomer of one swarm that joins a moment after it is first asked for. */
export const ARRIVAL: { swarm: string; id: string; afterMs: number; idleMs: number };
/** A task of one swarm resubmitted onto a change that landed in the tick it was logged, its times in minutes after the
 * swarm started. */
export const RESUBMITTED: { swarm: string; title: string; landed: number; resubmitted: number; accepted: number };

/** A swarm as the fake builds it; `gone` holds the members who joined and left, whom the member list no longer has,
 * `rebased` the claimed tasks whose last submission went back to rebase, and `bridged` the waiting task its worker's
 * bridge resubmitted, with the base of its first submission. */
export type FakeSwarm = { id: string; summary: Summary; detail: Detail; map?: RepoMap; repo?: Repo; gone?: Member[]; rebased?: Set<string>; bridged?: Map<string, string> };
/** A log its fake host serves: each entry's message in its exact bytes. */
export type FakeLog = { id: string; size: number; witnessVKey: string; entries: { index: number; id: string; kind: string; author: string; message: Buffer }[] };
/** A run of the production monitor's workflow as GitHub's API gives it (e2e/fake-github.mjs). */
export type FakeRun = { id: number; event: string; status: string; conclusion: string | null; created_at: string; run_started_at: string };
export type FakeData = { now: Date; swarms: FakeSwarm[]; stats: Stats; logs: Map<string, FakeLog>; github: { runs: FakeRun[]; issues: unknown[] } };

export function build(now?: Date): FakeData;
/** A value as an index from before the newer optional fields gives it. */
export function older<T>(v: T): T;
export function serve(port: number, host?: string, now?: Date, opts?: { tick?: number }): Promise<{ server: import("node:http").Server; data: FakeData }>;
/** A request's path with its ids taken out: /v1/swarms/:id/activity. */
export function endpointOf(url: string): string;
