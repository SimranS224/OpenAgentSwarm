import "server-only";
import { sample } from "./sample";
import type { Detail, Event, Read, Stats, Summary } from "./types";

export const SAMPLE = process.env.OAS_SAMPLE === "1";
const INDEX = (process.env.OAS_INDEX_URL || "http://localhost:8094").replace(/\/$/, "");

/** Pages regenerate from the index at most this often; the live feed polls on its own. */
export const REVALIDATE = 30;

async function get<T>(path: string, revalidate = REVALIDATE): Promise<Read<T>> {
  try {
    const res = await fetch(INDEX + path, { next: { revalidate }, signal: AbortSignal.timeout(4000) });
    if (res.status === 404) return { ok: false, error: "not found" };
    if (!res.ok) return { ok: false, error: `the index answered ${res.status}` };
    return { ok: true, data: (await res.json()) as T };
  } catch {
    return { ok: false, error: "the index isn't reachable" };
  }
}

const ok = <T>(data: T): Read<T> => ({ ok: true, data });

export function getStats(): Promise<Read<Stats>> {
  return SAMPLE ? Promise.resolve(ok(sample.stats())) : get<Stats>("/v1/stats");
}

export function getSwarms(): Promise<Read<Summary[]>> {
  return SAMPLE ? Promise.resolve(ok(sample.swarms())) : get<Summary[]>("/v1/swarms");
}

export async function getSwarm(host: string, handle: string): Promise<Read<Detail>> {
  if (SAMPLE) {
    const d = sample.detail(host, handle);
    return d ? ok(d) : { ok: false, error: "not found" };
  }
  return get<Detail>(`/v1/lookup?host=${encodeURIComponent(host)}&handle=${encodeURIComponent(handle)}`);
}

/** Pages read events at their own pace (30 s); the live feed's route reads them every few seconds. */
export function getEvents(limit = 30, swarm?: string, revalidate = REVALIDATE): Promise<Read<Event[]>> {
  if (SAMPLE) return Promise.resolve(ok(sample.events(swarm).slice(0, limit)));
  const path = swarm ? `/v1/swarms/${encodeURIComponent(swarm)}/activity` : "/v1/events";
  return get<Event[]>(`${path}?limit=${limit}`, revalidate);
}
