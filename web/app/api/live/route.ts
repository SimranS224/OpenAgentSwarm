import { LIVE_CACHE, liveBody, SWARM_ID } from "@/lib/liveFeed";

/**
 * A swarm's newest events (?swarm=<id>), or every swarm's: what a live page polls every few seconds. The answer is the
 * same for every viewer, kept about two seconds by the CDN (LIVE_CACHE) and two by this process, so a swarm costs the
 * index one read every two seconds however many watch it. An index that isn't answering is said in the answer's
 * `error`, still a 200, which the CDN keeps as briefly, so a page's polls neither log errors nor reach a down index.
 */
export async function GET(req: Request) {
  const swarm = new URL(req.url).searchParams.get("swarm") ?? undefined;
  if (swarm !== undefined && !SWARM_ID.test(swarm)) return Response.json({ error: "not a swarm id" }, { status: 400 });
  const { body, etag } = await liveBody(swarm);
  return new Response(body, { headers: { "Content-Type": "application/json; charset=utf-8", ETag: etag, ...LIVE_CACHE } });
}
