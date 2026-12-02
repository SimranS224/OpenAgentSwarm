import type { NextConfig } from "next";

const index = process.env.OAS_INDEX_URL?.replace(/\/$/, "");

const config: NextConfig = {
  poweredByHeader: false,
  // The build's own name, inlined wherever it's read: the service worker carries it, and a page open across a deploy
  // finds the worker's differs from its own, so it offers a reload.
  env: { OAS_BUILD: Date.now().toString(36) },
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
      // The public Index API the site passes through: Vercel's CDN keeps each answer five seconds and serves it while
      // it fetches the next, so what browsers read from it (a sandboxed embed's refresh, a replay's timeline) costs the
      // index one read per address every five seconds however many ask. A rule can't tell an answer named by a commit
      // from the 404 the index gives a commit no accepted change holds yet, which the CDN keeps too, so those get no
      // longer here; browsers keep them the hour the index says. A swarm's event stream is passed through as it comes.
      {
        source: "/v1/:path((?!swarms/[^/]+/stream$).*)",
        headers: [
          { key: "x-vercel-enable-rewrite-caching", value: "1" },
          { key: "Vercel-CDN-Cache-Control", value: "max-age=5, stale-while-revalidate=30" },
        ],
      },
    ];
  },
};

export default config;
