import { search } from "@/lib/search";

/**
 * The palette's search: ?q= the words, &in= the host/handle of the swarm the reader is in, which ranks first. An index
 * that can't be read is said in the answer's `error`, still a 200, so the browser logs no failed request for it.
 */
export async function GET(req: Request) {
  const url = new URL(req.url);
  const r = await search(url.searchParams.get("q") ?? "", url.searchParams.get("in")?.slice(0, 200));
  return Response.json(r, {
    headers: {
      "Cache-Control": r.error ? "no-store" : r.partial ? "public, max-age=2, s-maxage=2" : "public, max-age=15, s-maxage=30, stale-while-revalidate=60",
    },
  });
}
