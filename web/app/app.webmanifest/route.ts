import type { NextRequest } from "next/server";
import { getSwarms } from "@/lib/api";
import { manifest, SHORTCUT_SWARMS } from "@/lib/pwa/manifest";
import type { Summary } from "@/lib/types";

/**
 * The web app manifest every page links. A page whose browser watched swarms points its link here with ?s=<host>/<handle>
 * for each, most recent first, and gets shortcuts to Watch them; only followed swarms the index lists count, named as
 * the index names them, so what the address says is never repeated back. The CDN keeps each answer five minutes.
 */
export async function GET(req: NextRequest) {
  const asked = [...new Set(req.nextUrl.searchParams.getAll("s"))].slice(0, SHORTCUT_SWARMS * 2);
  let watched: Summary[] = [];
  if (asked.length) {
    const r = await getSwarms();
    if (r.ok) {
      const byPath = new Map(r.data.filter((s) => s.followed).map((s) => [`${s.host}/${s.handle}`, s]));
      watched = asked.flatMap((a) => byPath.get(a) ?? []);
    }
  }
  return new Response(JSON.stringify(manifest(watched)), {
    headers: {
      "Content-Type": "application/manifest+json; charset=utf-8",
      "Cache-Control": "public, max-age=3600, s-maxage=300, stale-while-revalidate=3600",
    },
  });
}
