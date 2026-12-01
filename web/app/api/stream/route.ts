import { SAMPLE } from "@/lib/api";

export const dynamic = "force-dynamic";
export const maxDuration = 300;

const INDEX = (process.env.OAS_INDEX_URL || "http://localhost:8094").replace(/\/$/, "");
/** Each response ends well before a serverless limit could cut it; the browser reconnects, naming the last event it saw. */
const LIFETIME_MS = 240_000;
const SWARM = /^oas1[a-z2-7]{52}$/;
const EVENT_ID = /^\d{1,15}$/;

/** A 204 tells the browser not to reconnect: the page polls instead. */
const none = (status = 204) => new Response(null, { status, headers: { "Cache-Control": "no-store" } });

/**
 * A swarm's events as the index streams them, through the site's own origin. An index without the stream (an older
 * release) or sample data answers 204, and the page falls back to polling.
 */
export async function GET(req: Request) {
  const url = new URL(req.url);
  const swarm = url.searchParams.get("swarm") ?? "";
  if (!SWARM.test(swarm)) return none(400);
  if (SAMPLE) return none();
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
    return none(502);
  }
  if (!up.ok || !up.body) {
    end();
    return none(up.status === 404 ? 204 : up.status === 503 ? 503 : 502);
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
  return new Response(body, {
    headers: {
      "Content-Type": "text/event-stream; charset=utf-8",
      "Cache-Control": "no-cache, no-transform",
      "X-Accel-Buffering": "no",
    },
  });
}
