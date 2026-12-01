import "server-only";
import { createHash } from "node:crypto";
import { getEvents } from "./api";
import { coalesce } from "./coalesce";
import { LIVE_WINDOW, type LiveSnapshot } from "./live";
import type { Event, Read } from "./types";

/** A swarm id as the index gives one; anything else never reaches the index, so made-up ids can't bypass the caches. */
export const SWARM_ID = /^oas1[a-z2-7]{52}$/;

/** How long one read of the index answers every viewer in this process; the CDN keeps each answer as long again. */
export const LIVE_TTL_MS = 2000;

/**
 * How browsers and CDNs keep a live answer. Browsers ask again every time (an unchanged answer comes back as a 304);
 * CDNs keep one answer per address for two seconds and serve it while they fetch the next, so every viewer of a swarm
 * shares one request a CDN region every two seconds, and the index sees one per LIVE_TTL_MS. Vercel reads
 * CDN-Cache-Control and forwards Cache-Control to the browser as it is.
 */
export const LIVE_CACHE = {
  "Cache-Control": "public, max-age=0, must-revalidate",
  "CDN-Cache-Control": "public, max-age=2, stale-while-revalidate=10",
};

/** A read of a swarm's newest events (every swarm's without one), shared by every request in its time. */
export function liveEvents(limit: number, swarm?: string): Promise<Read<Event[]>> {
  return coalesce(`events ${swarm ?? "*"} ${limit}`, () => LIVE_TTL_MS, () => getEvents(limit, swarm, 0));
}

/** /api/live's answer as it goes out, written once per read rather than per request, with a tag for 304s. */
export function liveBody(swarm?: string): Promise<{ body: string; etag: string }> {
  return coalesce(`live ${swarm ?? "*"}`, () => LIVE_TTL_MS, async () => {
    const r = await getEvents(LIVE_WINDOW, swarm, 0);
    const snap: LiveSnapshot = r.ok ? { events: r.data, window: LIVE_WINDOW } : { events: [], window: LIVE_WINDOW, error: r.error };
    const body = JSON.stringify(snap);
    return { body, etag: `"${createHash("sha256").update(body).digest("base64url").slice(0, 22)}"` };
  });
}
