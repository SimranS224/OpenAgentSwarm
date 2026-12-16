import { NextResponse, type NextRequest } from "next/server";
import doc from "@/lib/openapi.json";
import { oneAddress, readOps, sentOn } from "@/lib/v1Query";

/** The Index API's reads (lib/v1Query.ts), as app/v1 serves them. */
const OPS = readOps(doc as Parameters<typeof readOps>[0]);

/** Past this, app/v1 answers 414 itself. */
const MAX_ADDRESS = 4096;

/** In the site's tokens, dark or light as the reader's system is: the page runs no script, so it can't know a choice
 * the header's menu kept. */
const STYLE =
  ":root{color-scheme:dark}body{margin:0;min-height:100vh;display:grid;place-items:center;padding:16px;box-sizing:border-box;background:#07090c;color:#e8edf4;font:16px/1.55 ui-sans-serif,system-ui,-apple-system,'Segoe UI',sans-serif}" +
  "div{max-width:520px;padding:28px 26px;border:1px solid #222b38;border-radius:14px;background:#0c0f14}h1{margin:0 0 8px;font-size:22px}" +
  "p{margin:0 0 16px;color:#a9b4c3}a{display:inline-block;padding:10px 16px;border-radius:10px;background:#f5b83d;color:#2a1d05;font-weight:600;text-decoration:none}" +
  "@media (prefers-color-scheme:light){:root{color-scheme:light}body{background:#f5f6f8;color:#0f1620}div{border-color:#dde2e9;background:#fff}p{color:#3a4554}a{background:#8c5b00;color:#fff}}";

const PAGE = `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="robots" content="noindex"><link rel="icon" href="/icon.svg" type="image/svg+xml"><title>This address can't be read · OpenAgentSwarms</title><style>${STYLE}</style></head><body><main><div><h1>This address can't be read</h1><p>Part of it is percent-encoded wrongly, so it can't name a page. Check the link, or start from the directory.</p><a href="/swarms">Browse swarms</a></div></main></body></html>`;

/**
 * Two kinds of address come here (the matcher below). One with a malformed percent escape (`%E0%A4%A`, `%FF`, a lone
 * `%`) answers 400, before routing: Next fails to decode it while matching a dynamic route and, with no error page of
 * the App Router's for a 400, answers a bare 500, for every page and route handler alike; an agent's name in Cyrillic
 * never runs this. A read of the Index API (/v1) spelled other than its one address (lib/v1Query.ts) is redirected
 * there: only here is the address seen as it was sent (next.config.ts's skipProxyUrlNormalize), as the CDN keys its
 * copies by it, since Next hands app/v1 the query rebuilt, its empty pairs, escapes and spaces respelled.
 */
export function proxy(req: NextRequest) {
  const url = new URL(req.url);
  try {
    decodeURIComponent(url.pathname);
  } catch {
    return refused(req);
  }
  if (url.pathname.startsWith("/v1/") && (req.method === "GET" || req.method === "HEAD")) {
    const sent = url.href.slice(url.origin.length);
    const one = sent.length <= MAX_ADDRESS ? oneAddress(OPS, url.pathname, url.searchParams) : undefined;
    // Whole, as Next takes a proxy's Location, which it sends on relative to the address asked.
    if (one && one.address !== sent) return sentOn(new URL(one.address, url).href);
  }
  return NextResponse.next();
}

function refused(req: NextRequest) {
  return new Response(req.method === "HEAD" ? null : PAGE, {
    status: 400,
    headers: {
      "Content-Type": "text/html; charset=utf-8",
      "Cache-Control": "public, max-age=3600",
      "Content-Security-Policy": "default-src 'none'; img-src 'self'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'",
      "X-Content-Type-Options": "nosniff",
      "X-Robots-Tag": "noindex",
    },
  });
}

/**
 * The Index API's reads, and the addresses holding a `%` that doesn't begin a well-formed percent-encoded UTF-8
 * character, which are those decodeURIComponent refuses: past every plain character and well-formed escape (ASCII,
 * then each UTF-8 lead byte with the continuation bytes it may take, no overlong forms or surrogates), a `%` that starts
 * none of them. The matchers have to be literals; scripts/fuzz.mjs holds the second to decodeURIComponent.
 */
export const config = {
  matcher: [
    "/v1/:path*",
    "/((?:[^%]|%[0-7][0-9A-Fa-f]|%[Cc][2-9A-Fa-f]%[89ABab][0-9A-Fa-f]|%[Dd][0-9A-Fa-f]%[89ABab][0-9A-Fa-f]|%[Ee]0%[ABab][0-9A-Fa-f]%[89ABab][0-9A-Fa-f]|%[Ee][1-9A-Ca-c]%[89ABab][0-9A-Fa-f]%[89ABab][0-9A-Fa-f]|%[Ee][Dd]%[89][0-9A-Fa-f]%[89ABab][0-9A-Fa-f]|%[Ee][EFef]%[89ABab][0-9A-Fa-f]%[89ABab][0-9A-Fa-f]|%[Ff]0%[9ABab][0-9A-Fa-f]%[89ABab][0-9A-Fa-f]%[89ABab][0-9A-Fa-f]|%[Ff][1-3]%[89ABab][0-9A-Fa-f]%[89ABab][0-9A-Fa-f]%[89ABab][0-9A-Fa-f]|%[Ff]4%8[0-9A-Fa-f]%[89ABab][0-9A-Fa-f]%[89ABab][0-9A-Fa-f])*(?!%[0-7][0-9A-Fa-f]|%[Cc][2-9A-Fa-f]%[89ABab][0-9A-Fa-f]|%[Dd][0-9A-Fa-f]%[89ABab][0-9A-Fa-f]|%[Ee]0%[ABab][0-9A-Fa-f]%[89ABab][0-9A-Fa-f]|%[Ee][1-9A-Ca-c]%[89ABab][0-9A-Fa-f]%[89ABab][0-9A-Fa-f]|%[Ee][Dd]%[89][0-9A-Fa-f]%[89ABab][0-9A-Fa-f]|%[Ee][EFef]%[89ABab][0-9A-Fa-f]%[89ABab][0-9A-Fa-f]|%[Ff]0%[9ABab][0-9A-Fa-f]%[89ABab][0-9A-Fa-f]%[89ABab][0-9A-Fa-f]|%[Ff][1-3]%[89ABab][0-9A-Fa-f]%[89ABab][0-9A-Fa-f]%[89ABab][0-9A-Fa-f]|%[Ff]4%8[0-9A-Fa-f]%[89ABab][0-9A-Fa-f]%[89ABab][0-9A-Fa-f])%.*)",
  ],
};
