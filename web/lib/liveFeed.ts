import "server-only";
import { createHash } from "node:crypto";
import { getEvents } from "./api";
import { coalesce } from "./coalesce";
import { LIVE_WINDOW, type LiveSnapshot } from "./live";
import type { Event, Read } from "./types";

/** A swarm id as the index gives one; anything else never reaches the index, so made-up ids can't bypass the caches. */
export const SWARM_ID = /^oas1[a-z2-7]{52}$/;

/** How long one read of the index answers every viewer in this process. */
export const LIVE_TTL_MS = 2000;

/**
 * How browsers and CDNs keep a live answer. Browsers ask again every time. A CDN keeps one answer per address for a
 * second and serves it a second more while one request fetches the next, so a crowd in a CDN region shares one request
 * to the site a second, and the index sees one read per LIVE_TTL_MS. A viewer alone in a region polls less often than
 * every two seconds, so its copy has always expired: it waits for a fresh answer rather than being handed the one its
 * own previous poll fetched. Vercel reads CDN-Cache-Control and forwards Cache-Control to the browser as it is.
 */
export const LIVE_CACHE = {
  "Cache-Control": "public, max-age=0, must-revalidate",
  "CDN-Cache-Control": "public, max-age=1, stale-while-revalidate=1",
};

/** A read of a swarm's newest events (every swarm's without one), shared by every request in its time. */
export function liveEvents(limit: number, swarm?: string): Promise<Read<Event[]>> {
  return coalesce(`events ${swarm ?? "*"} ${limit}`, () => LIVE_TTL_MS, () => getEvents(limit, swarm, 0));
}

/**
 * /api/live's answer as it goes out, written once per read rather than per request, with its tag. The site itself
 * always answers in full: were it to answer a browser's If-None-Match with a 304 that a CDN passed on for a miss, the
 * CDN would have nothing to keep, and while the answer stayed the same every poll would reach the site.
 */
export function liveBody(swarm?: string): Promise<{ body: string; etag: string }> {
  return coalesce(`live ${swarm ?? "*"}`, () => LIVE_TTL_MS, async () => {
    const r = await getEvents(LIVE_WINDOW, swarm, 0);
    const snap: LiveSnapshot = r.ok ? { events: r.data, window: LIVE_WINDOW } : { events: [], window: LIVE_WINDOW, error: r.error };
    const body = JSON.stringify(snap);
    return { body, etag: `"${createHash("sha256").update(body).digest("base64url").slice(0, 22)}"` };
  });
}
