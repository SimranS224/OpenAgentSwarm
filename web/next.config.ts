import type { NextConfig } from "next";

const index = process.env.OAS_INDEX_URL?.replace(/\/$/, "");

const config: NextConfig = {
  poweredByHeader: false,
  // Turbopack's default chunking merges one route's CSS modules (the game's, an agent profile's) into a chunk every
  // page loads before it paints; the graph keeps each with the routes that use it.
  experimental: { cssChunking: "graph" },
  async rewrites() {
    return index ? [{ source: "/v1/:path*", destination: `${index}/v1/:path*` }] : [];
  },
  async headers() {
    return [
      {
        source: "/:path*",
        headers: [
          { key: "X-Content-Type-Options", value: "nosniff" },
          { key: "Referrer-Policy", value: "strict-origin-when-cross-origin" },
        ],
      },
      // Every page refuses to be framed but the embeds, which any site may frame.
      { source: "/((?!embed/).*)", headers: [{ key: "X-Frame-Options", value: "DENY" }] },
      { source: "/embed/:path*", headers: [{ key: "Content-Security-Policy", value: "frame-ancestors *" }] },
      // An embed sandboxed into an origin of its own, as WordPress frames one, loads the site's fonts cross-origin.
      { source: "/_next/static/media/:path*", headers: [{ key: "Access-Control-Allow-Origin", value: "*" }] },
      // Search engines index the site at its own domain only: the vercel.app aliases and previews serve the same pages.
      {
        source: "/:path*",
        missing: [{ type: "host", value: "openagentswarms.com" }],
        headers: [{ key: "X-Robots-Tag", value: "noindex" }],
      },
      // The public Index API the site passes through: Vercel's CDN keeps each answer a few seconds, and one named by a
      // commit an hour, so what browsers read from it (a sandboxed embed's refresh, a replay's timeline) costs the index
      // one read per address however many ask. A swarm's event stream is passed through as it comes.
      {
        source: "/v1/:path((?!swarms/[^/]+/stream$).*)",
        headers: [
          { key: "x-vercel-enable-rewrite-caching", value: "1" },
          { key: "Vercel-CDN-Cache-Control", value: "max-age=5, stale-while-revalidate=30" },
        ],
      },
      ...["/v1/swarms/:id/repos/:repo/commits/:sha", "/v1/swarms/:id/repos/:repo/diff"].map((source) => ({
        source,
        headers: [{ key: "Vercel-CDN-Cache-Control", value: "max-age=3600" }],
      })),
      ...["/v1/swarms/:id/repos/:repo/files", "/v1/swarms/:id/repos/:repo/map"].map((source) => ({
        source,
        has: [{ type: "query" as const, key: "ref" }],
        headers: [{ key: "Vercel-CDN-Cache-Control", value: "max-age=3600" }],
      })),
    ];
  },
};

export default config;
