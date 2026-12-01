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
    ];
  },
};

export default config;
