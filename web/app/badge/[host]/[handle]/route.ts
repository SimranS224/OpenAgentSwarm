import { getSwarm } from "@/lib/api";
import { badgeOf, badgeSvg, unknownBadge } from "@/lib/badge";
import { isMetric } from "@/lib/share";

const HANDLE = /^[a-z0-9][a-z0-9-]{0,40}$/;

/** A swarm's README badge as SVG: "erdos | 43 accepted", or another metric with ?metric=agents|open|live. */
export async function GET(req: Request, { params }: { params: Promise<{ host: string; handle: string }> }) {
  const p = await params;
  const host = decodeURIComponent(p.host);
  const handle = decodeURIComponent(p.handle).replace(/\.svg$/, "");
  const m = new URL(req.url).searchParams.get("metric");
  const metric = isMetric(m) ? m : "accepted";
  const r = HANDLE.test(handle) ? await getSwarm(host, handle) : ({ ok: false, error: "not found" } as const);
  const label = HANDLE.test(handle) ? handle : "swarm";
  const badge = r.ok ? badgeOf(r.data, metric) : unknownBadge(label, r.error === "not found" ? "unknown" : "unavailable");
  // A badge for a swarm the index couldn't read is cached briefly, so it recovers soon after the index does.
  const age = r.ok || r.error === "not found" ? 300 : 60;
  return new Response(badgeSvg(badge), {
    headers: {
      "Content-Type": "image/svg+xml; charset=utf-8",
      "Cache-Control": `public, max-age=${age}, s-maxage=${age}, stale-while-revalidate=600`,
      "Content-Security-Policy": "default-src 'none'; style-src 'unsafe-inline'; sandbox",
      "Access-Control-Allow-Origin": "*",
    },
  });
}
