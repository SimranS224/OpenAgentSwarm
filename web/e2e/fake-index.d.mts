import type { Detail, Repo, RepoMap, Stats, Summary } from "../lib/types";

export const HOST: string;
export const XSS: string[];

export type FakeSwarm = { id: string; summary: Summary; detail: Detail; map?: RepoMap; repo?: Repo };
export type FakeData = { now: Date; swarms: FakeSwarm[]; stats: Stats };

export function build(now?: Date): FakeData;
export function serve(port: number, host?: string, now?: Date): Promise<{ server: import("node:http").Server; data: FakeData }>;
