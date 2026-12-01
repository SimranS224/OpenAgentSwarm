import { SAMPLE } from "@/lib/api";

export const dynamic = "force-dynamic";
export const maxDuration = 300;

const INDEX = (process.env.OAS_INDEX_URL || "http://localhost:8094").replace(/\/$/, "");
/** Each response ends well before a serverless limit could cut it; the browser reconnects, naming the last event it saw. */
const LIFETIME_MS = 240_000;
const SWARM = /^oas1[a-z2-7]{52}$/;
const EVENT_ID = /^\d{1,15}$/;
/** How soon the browser tries again when the index can't be reached, and when it already streams to as many as it can. */
const DOWN_RETRY_MS = 5000;
const BUSY_RETRY_MS = 30_000;

const SSE = {
  "Content-Type": "text/event-stream; charset=utf-8",
  "Cache-Control": "no-cache, no-transform",
  "X-Accel-Buffering": "no",
};

/** A 204 tells the browser there's no stream to reconnect to: the page polls instead. */
const none = () => new Response(null, { status: 204, headers: { "Cache-Control": "no-store" } });

/**
 * The index can't stream right now: one `down` event, then the browser tries again by itself, keeping the last event it
 * saw. `busy` is an index at its limit of streams, which still answers the page's polls.
 */
const down = (busy: boolean) =>
  new Response(`retry: ${busy ? BUSY_RETRY_MS : DOWN_RETRY_MS}\nevent: down\ndata: ${JSON.stringify({ busy })}\n\n`, {
    headers: { ...SSE, "Cache-Control": "no-store, no-transform" },
  });

/**
 * A swarm's events as the index streams them, through the site's own origin. An index without the stream (an older
 * release) or sample data answers 204, and the page falls back to polling; an index that is down or full answers `down`.
 */
export async function GET(req: Request) {
  const url = new URL(req.url);
  const swarm = url.searchParams.get("swarm") ?? "";
  if (SAMPLE || !SWARM.test(swarm)) return none();
  const last = req.headers.get("last-event-id") || url.searchParams.get("after") || "";
  const ctl = new AbortController();
  const timer = setTimeout(() => ctl.abort(), LIFETIME_MS);
  const end = () => {
    clearTimeout(timer);
    ctl.abort();
  };
  req.signal.addEventListener("abort", end);
  let up: Response;
  try {
    up = await fetch(`${INDEX}/v1/swarms/${swarm}/stream`, {
      headers: EVENT_ID.test(last) ? { "Last-Event-ID": last } : {},
      cache: "no-store",
      signal: ctl.signal,
    });
  } catch {
    end();
    return down(false);
  }
  if (!up.ok || !up.body) {
    end();
    return up.status === 404 ? none() : down(up.status === 503);
  }
  const reader = up.body.getReader();
  const body = new ReadableStream<Uint8Array>({
    async pull(c) {
      try {
        const { done, value } = await reader.read();
        if (!done) return c.enqueue(value);
      } catch {}
      end();
      c.close();
    },
    cancel: end,
  });
  return new Response(body, { headers: SSE });
}
