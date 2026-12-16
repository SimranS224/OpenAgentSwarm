import { hidesAnything } from "@/lib/hidden";
import doc from "@/lib/openapi.json";
import { busy, upstreamGate } from "@/lib/rateLimit";
import { passed } from "@/lib/screen";
import { segment } from "@/lib/segment";
import { listPath, swarmPath } from "@/lib/settled";
import { swarmById, swarmEntry } from "@/lib/swarmEntry";
import { CORS, keeping, oneAddress, readOps } from "@/lib/v1Query";

const INDEX = (process.env.OAS_INDEX_URL || "http://localhost:8094").replace(/\/$/, "");

/**
 * Every read the Index API documents but its event stream (a rewrite in next.config.ts passes that on as it comes, and
 * the index bounds streams itself), each with the query it takes (lib/v1Query.ts). The document is the site's copy of
 * the index's own, so a new endpoint passes once it's copied.
 */
const OPS = readOps(doc as Parameters<typeof readOps>[0]);

/** The headers Next's router sends and names in Vary: an API reader sends none, so a read that does is refused at once,
 * and the copies Vary would key by them hold nothing the index was asked for. */
const ROUTER = ["rsc", "next-router-state-tree", "next-router-prefetch", "next-router-segment-prefetch"];

/** What one visitor may ask of the index through this process past the CDN, and what everyone may. A code page's
 * growth reads up to 40 maps at once, which the heavy burst holds. */
const MEMORY = upstreamGate({ rate: 10, burst: 60 }, { rate: 100, burst: 400 });
const HEAVY = upstreamGate({ rate: 5, burst: 60 }, { rate: 40, burst: 200 });

const MAX_ADDRESS = 4096;
const FIRST_BYTE_MS = 10_000;
const WHOLE_MS = 30_000;
/** Ten times erdos's detail is 8 MB. */
const MAX_BYTES = 16 << 20;

const plain = (status: number, text: string) =>
  new Response(`${text}\n`, { status, headers: { "Content-Type": "text/plain; charset=utf-8", "Cache-Control": "no-store", ...CORS } });

/** The headers that keep an answer as its read's class says (lib/v1Query.ts). */
function kept(status: number, said: string | null, heavy: boolean): Record<string, string> {
  const k = keeping(status, said, heavy);
  return { "Cache-Control": k.cacheControl, ...(k.cdn ? { "Vercel-CDN-Cache-Control": k.cdn } : {}) };
}

/** Whether the swarm an address names is one the directory lists, so a made-up one costs the index no read; when the
 * directory can't be read, as it would be without it. */
async function listed(path: string, q: URLSearchParams): Promise<boolean> {
  const id = /^\/v1\/swarms\/([^/]+)/.exec(path)?.[1];
  const r = id ? await swarmById(segment(id)) : path === "/v1/lookup" ? await swarmEntry(q.get("host") ?? "", q.get("handle") ?? "") : undefined;
  return !r || r.ok || r.error !== "not found";
}

const LOADING = "the index is loading the swarms it follows; try again shortly";

/** An answer read whole and judged as the pages judge it: one the index may not mean while it loads is a 503 kept
 * nowhere, a hidden swarm's is not found, and the rest goes on with what the hide list hides taken out. */
async function judge(path: string, res: Response, heavy: boolean): Promise<Response> {
  let read: Parameters<typeof passed>[1];
  let text = "";
  if (res.status === 404) {
    await res.body?.cancel();
    read = { ok: false, error: "not found" };
  } else {
    try {
      text = await res.text();
      read = { ok: true, data: JSON.parse(text) };
    } catch {
      return plain(502, "the index couldn't answer this read");
    }
  }
  const r = await passed(path, read);
  if (!r.ok && r.error === "not ready") return new Response(`${LOADING}\n`, { status: 503, headers: { "Content-Type": "text/plain; charset=utf-8", "Cache-Control": "no-store", "Retry-After": "10", ...CORS } });
  if (!r.ok) return new Response("no such swarm in this index\n", { status: 404, headers: { "Content-Type": "text/plain; charset=utf-8", ...kept(404, null, heavy), ...CORS } });
  // An answer the hide list leaves as it was goes on as the index wrote it.
  return new Response(read.ok && r.data === read.data ? text : JSON.stringify(r.data), {
    headers: { "Content-Type": "application/json", ...kept(200, res.headers.get("cache-control"), heavy), ...CORS },
  });
}

/** Passes the body on as it comes, up to `max` bytes, past which the answer is cut off; `done` when it ends. */
function capped(max: number, done: () => void) {
  let n = 0;
  return new TransformStream<Uint8Array, Uint8Array>({
    transform(chunk, ctl) {
      n += chunk.byteLength;
      if (n > max) return ctl.error(new Error("the index's answer is too large to pass on"));
      ctl.enqueue(chunk);
    },
    flush: done,
  });
}

/**
 * The public Index API at this site's address, as /api-docs documents it: GET, no key, CORS open. Each answer passes
 * through as the index gave it, its status (a 5xx but 503 as 502), type and body; what a browser and the CDN keep of it
 * is its read's class's (lib/v1Query.ts), and nothing of a 503, a 5xx or a 429.
 *
 * Every read has one address, which the CDN keys its copy by: proxy.ts redirects one spelled another way there
 * before this runs (Next hands a route the query rebuilt, so only the proxy sees how it was sent), which costs the
 * index nothing, so an address made up to miss the CDN never reaches it. The index is asked with nothing of the
 * visitor's but that address. What reaches this process past the CDN spends a visitor's bucket and everyone's, and an
 * address no read documents, or one naming a swarm the directory doesn't list, never reaches the index.
 */
export async function GET(req: Request) {
  const url = new URL(req.url);
  if (url.pathname.length + url.search.length > MAX_ADDRESS) return plain(414, "an Index API address is at most 4 KiB");
  if (ROUTER.some((h) => req.headers.has(h))) return plain(400, "the Index API answers JSON: send no router headers");
  const one = oneAddress(OPS, url.pathname, url.searchParams);
  if (!one) return plain(404, "not a read of the Index API");
  const { op, path, query, address } = one;
  if (!(await listed(path, new URLSearchParams(query)))) return plain(404, "no such swarm in this index");
  const wait = (op.heavy ? HEAVY : MEMORY)(req);
  if (wait) return busy(wait, { error: "busy", retry: wait }, CORS);

  const ac = new AbortController();
  const first = setTimeout(() => ac.abort(), FIRST_BYTE_MS);
  const whole = setTimeout(() => ac.abort(), WHOLE_MS);
  let res: Response;
  try {
    // fetch asks for gzip and gives the body decoded, so what goes on is the index's answer byte for byte, its own
    // Content-Encoding and Content-Length left behind with the bytes they described.
    res = await fetch(INDEX + address, { cache: "no-store", redirect: "manual", signal: ac.signal, headers: { Accept: "application/json" } });
  } catch {
    clearTimeout(whole);
    return ac.signal.aborted ? plain(504, "the index didn't answer in time") : plain(502, "the index isn't reachable");
  } finally {
    clearTimeout(first);
  }
  const length = Number(res.headers.get("content-length") ?? 0);
  // A list or a swarm the index may not mean while it loads (lib/settled.ts), or an answer the operator's hide list
  // changes, is read whole and passed on as the site's pages take it.
  const judged = (res.status === 404 && swarmPath(path)) || (res.status === 200 && length <= MAX_BYTES && (hidesAnything || listPath(path)));
  if (judged) {
    clearTimeout(whole);
    return judge(address, res, op.heavy);
  }
  if ((res.status >= 300 && res.status < 400) || (res.status >= 500 && res.status !== 503) || length > MAX_BYTES) {
    clearTimeout(whole);
    await res.body?.cancel();
    return plain(502, length > MAX_BYTES ? "the index's answer is too large to pass on" : "the index couldn't answer this read");
  }
  const retry = res.headers.get("retry-after");
  return new Response(res.body?.pipeThrough(capped(MAX_BYTES, () => clearTimeout(whole))) ?? null, {
    status: res.status,
    headers: {
      "Content-Type": res.headers.get("content-type") ?? "text/plain; charset=utf-8",
      ...kept(res.status, res.headers.get("cache-control"), op.heavy),
      ...(retry && /^\d{1,6}$/.test(retry) ? { "Retry-After": retry } : {}),
      ...CORS,
    },
  });
}
