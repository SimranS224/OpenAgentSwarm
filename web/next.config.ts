import type { NextConfig } from "next";

const index = process.env.OAS_INDEX_URL?.replace(/\/$/, "");

const config: NextConfig = {
  poweredByHeader: false,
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
          { key: "X-Frame-Options", value: "DENY" },
        ],
      },
    ];
  },
};

export default config;
