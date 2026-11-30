import { getEvents } from "@/lib/api";

export async function GET(req: Request) {
  const url = new URL(req.url);
  const limit = Math.min(Math.max(Number(url.searchParams.get("limit")) || 20, 1), 100);
  const swarm = url.searchParams.get("swarm") || undefined;
  const r = await getEvents(limit, swarm, 4);
  if (!r.ok) return Response.json({ error: r.error }, { status: 502 });
  return Response.json(r.data, {
    headers: { "Cache-Control": "public, max-age=2, s-maxage=4, stale-while-revalidate=30" },
  });
}
