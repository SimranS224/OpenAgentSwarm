import { getSwarms } from "@/lib/api";
import { coalesce } from "@/lib/coalesce";
import { galaxySystems } from "@/lib/galaxy";

/**
 * The home page's galaxy, read again every 30 seconds while it is on screen. The CDN keeps it 30 seconds; this process
 * shares one read for 10, and a failed one for 5, so while the index is down the home page's visitors don't each wait
 * on it.
 */
export async function GET() {
  const r = await coalesce("galaxy", (x) => (x.ok ? 10_000 : 5000), getSwarms);
  if (!r.ok) return Response.json({ error: r.error }, { status: 502 });
  return Response.json(galaxySystems(r.data), {
    headers: { "Cache-Control": "public, max-age=10, s-maxage=30, stale-while-revalidate=60" },
  });
}
