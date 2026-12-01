import { LIVE_CACHE, liveEvents, SWARM_ID } from "@/lib/liveFeed";

/**
 * The latest events, as an array: ?swarm=<id> for one swarm's, ?limit= how many (20, at most 100). Live pages poll
 * /api/live now; this stays for pages still open from before, whose polls send live=1, and for anyone reading it. It is
 * cached as /api/live is, so its polls cost the index one read per swarm and limit every two seconds.
 */
export async function GET(req: Request) {
  const url = new URL(req.url);
  const limit = Math.min(Math.max(Math.trunc(Number(url.searchParams.get("limit"))) || 20, 1), 100);
  const swarm = url.searchParams.get("swarm") || undefined;
  if (swarm !== undefined && !SWARM_ID.test(swarm)) return Response.json({ error: "not a swarm id" }, { status: 400 });
  const r = await liveEvents(limit, swarm);
  // A 200 that names the error: a 5xx would log each poll as an error, and the CDN keeps no 5xx.
  return Response.json(r.ok ? r.data : { error: r.error }, { headers: LIVE_CACHE });
}
