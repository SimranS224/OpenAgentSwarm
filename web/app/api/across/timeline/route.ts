import { getSwarm, getTimeline } from "@/lib/api";
import { SWARM_ID } from "@/lib/liveFeed";
import { busy, upstreamGate } from "@/lib/rateLimit";
import { standingOf, timelineAcross } from "@/lib/standing";
import { swarmById } from "@/lib/swarmEntry";

/** What a visitor may ask of this process past the CDN, and everyone may: each read is one this process keeps. */
const gate = upstreamGate({ rate: 5, burst: 30 }, { rate: 50, burst: 200 });

const said = (status: number, error: string) => Response.json({ error }, { status, headers: { "Cache-Control": "no-store" } });

/**
 * A swarm's timeline as the home page's orbit replays it (?swarm=<id>): its established members, the tasks they
 * created, and a newer member's steps unnamed (lib/standing.ts), since that page looks across swarms. The CDN keeps an
 * answer half a minute, as the swarm's own pages keep theirs.
 */
export async function GET(req: Request) {
  const id = new URL(req.url).searchParams.get("swarm") ?? "";
  if (!SWARM_ID.test(id)) return said(400, "not a swarm id");
  const wait = gate(req);
  if (wait) return busy(wait);
  const s = await swarmById(id);
  if (!s.ok) return said(s.error === "not found" ? 404 : 503, s.error);
  const [d, tl] = await Promise.all([getSwarm(s.data.host, s.data.handle), getTimeline(id)]);
  if (!d.ok) return said(d.error === "not found" ? 404 : 503, d.error);
  if (!tl.ok) return said(tl.error === "not found" ? 404 : 503, tl.error);
  return Response.json(timelineAcross(tl.data, standingOf(d.data)), { headers: { "Cache-Control": "public, max-age=0, s-maxage=30, stale-while-revalidate=60" } });
}
