import { getEvents } from "@/lib/api";

/**
 * The latest events. `live=1` is a live page's own poll: it skips the server's cache of index reads, so an index that
 * stops answering shows as down rather than as the last list it gave.
 */
export async function GET(req: Request) {
  const url = new URL(req.url);
  const limit = Math.min(Math.max(Number(url.searchParams.get("limit")) || 20, 1), 100);
  const swarm = url.searchParams.get("swarm") || undefined;
  const live = url.searchParams.get("live") === "1";
  const r = await getEvents(limit, swarm, live ? 0 : 4);
  // A 200 that names the error: the live pages poll this every few seconds, and a 5xx would log each poll as an error.
  if (!r.ok) return Response.json({ error: r.error }, { headers: { "Cache-Control": "no-store" } });
  return Response.json(r.data, {
    headers: {
      "Cache-Control": live ? "public, max-age=0, s-maxage=4, stale-while-revalidate=10" : "public, max-age=2, s-maxage=4, stale-while-revalidate=30",
    },
  });
}
