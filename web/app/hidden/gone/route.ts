import { HIDDEN_TEXT } from "@/lib/hidden";

/** A hidden swarm's sitemaps and other files (next.config.ts sends them here): gone, and kept out of search. */
export function GET() {
  return new Response(`${HIDDEN_TEXT}\n`, { status: 410, headers: { "Content-Type": "text/plain; charset=utf-8", "Cache-Control": "public, max-age=300", "X-Robots-Tag": "noindex" } });
}
