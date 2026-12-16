import "server-only";
import { readOnce } from "./indexCache";
import type { Read, Summary } from "./types";

/**
 * Whether an answer of the index can be taken at its word. An index loading the swarms it follows answers 503 now, but
 * one from before that answered an empty directory and 404 for every swarm, and pages kept those as the truth: no
 * swarm listed, a swarm gone, a sitemap with no swarm in it. So an empty list or a swarm not found reads as the index
 * not being ready unless it is: the index says it's ready (/v1/healthz), and the list wasn't longer the last time this
 * process read it (a log only grows, and the directory doesn't empty itself). A page then throws and keeps its last
 * good render, a route handler answers 503, and nothing is cached in its place.
 */

const NOT_READY = { ok: false as const, error: "not ready" };

/** Lists of the whole index: empty only once it says it's ready. */
const WHOLE = new Set(["/v1/swarms", "/v1/events"]);
/** Lists that only grow: a swarm's activity and talk, and those of the whole index. */
const GROWS = /^\/v1\/(swarms|events|swarms\/[^/]+\/(activity|discussion))$/;
/** A read of one swarm whose 404 says it doesn't exist. */
const SWARM = /^\/v1\/(lookup|swarms\/[^/]+)$/;

type Health = { reachable: boolean; ready?: boolean };

/** How many lists' lengths a process remembers. */
const LENGTHS_KEPT = 5000;

/** One process's memory, shared by every bundle Next splits it into, as lib/unnamed.ts's bucket is. */
type Memory = { lengths: Map<string, number>; health?: { at: number; p: Promise<Health> }; list?: { at: number; p: Promise<Read<unknown>> } };
const shared = globalThis as { oasSettled?: Memory };
const state: Memory = (shared.oasSettled ??= { lengths: new Map() });

/** What the index says of itself, asked at most every two seconds, past Next's cache: a page reading it isn't made
 * dynamic, and a regeneration never sees a copy older than its own reads. */
export function indexHealth(): Promise<Health> {
  const h = state.health;
  if (h && Date.now() - h.at < 2000) return h.p;
  const p = readOnce("/v1/healthz").then((r): Health => {
    if (!r.ok || !r.data || typeof r.data !== "object") return { reachable: false };
    const ready = (r.data as { ready?: unknown }).ready;
    return { reachable: true, ready: typeof ready === "boolean" ? ready : undefined };
  });
  state.health = { at: Date.now(), p };
  return p;
}

function directory(): Promise<Read<unknown>> {
  const l = state.list;
  if (l && Date.now() - l.at < 2000) return l.p;
  const p = readOnce("/v1/swarms");
  state.list = { at: Date.now(), p };
  return p;
}

/**
 * Whether a swarm the index says it doesn't have is gone: the index is ready; or, one from before readiness, its
 * directory lists swarms and not this one.
 */
async function gone(path: string): Promise<boolean> {
  const h = await indexHealth();
  if (h.ready !== undefined || !h.reachable) return h.ready === true;
  const l = await directory();
  if (!l.ok || !Array.isArray(l.data) || l.data.length === 0) return false;
  const u = new URL(path, "http://index");
  const list = l.data as Summary[];
  return u.pathname === "/v1/lookup"
    ? !list.some((s) => s.host === u.searchParams.get("host") && s.handle === u.searchParams.get("handle"))
    : !list.some((s) => `/v1/swarms/${encodeURIComponent(s.id)}` === u.pathname);
}

/** Whether settled() reads an answer to this path, rather than only its status: a list's length, or the counts'. */
export const listPath = (path: string) => GROWS.test(path) || path === "/v1/stats";
/** Whether settled() asks again before it believes this path's 404. */
export const swarmPath = (path: string) => SWARM.test(path);

const lengthOf = (path: string, data: unknown) =>
  path === "/v1/stats" ? ((data as { swarms?: number })?.swarms ?? 0) : Array.isArray(data) ? data.length : undefined;

/** An answer as far as it can be believed: an empty list or a swarm not found that the index may not mean, not ready. */
export async function settled<T>(path: string, read: Read<T>): Promise<Read<T>> {
  const at = path.split("?")[0];
  if (!read.ok) return read.error === "not found" && SWARM.test(at) && !(await gone(path)) ? NOT_READY : read;
  if (!GROWS.test(at) && at !== "/v1/stats") return read;
  const n = lengthOf(at, read.data);
  if (n === undefined) return read;
  const before = state.lengths.get(path) ?? 0;
  if (n > 0) {
    if (n > before) state.lengths.set(path, n);
    // The pass-through's addresses are the public's to make up: the oldest are forgotten past a bound.
    if (state.lengths.size > LENGTHS_KEPT) state.lengths.delete(state.lengths.keys().next().value!);
    return read;
  }
  if (before > 0) return NOT_READY;
  if ((WHOLE.has(at) || at === "/v1/stats") && (await indexHealth()).ready !== true) return NOT_READY;
  return read;
}
