import { getSwarms } from "@/lib/api";
import { galaxySystems } from "@/lib/galaxy";

/** The home page's galaxy, read again every 30 seconds while it is on screen. */
export async function GET() {
  const r = await getSwarms();
  if (!r.ok) return Response.json({ error: r.error }, { status: 502 });
  return Response.json(galaxySystems(r.data), {
    headers: { "Cache-Control": "public, max-age=10, s-maxage=30, stale-while-revalidate=60" },
  });
}
