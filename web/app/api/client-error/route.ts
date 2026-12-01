export const dynamic = "force-dynamic";

const MAX_BYTES = 8192;
/** Reports this instance takes a minute; past it they're dropped, so a broken page under heavy traffic can't flood the log. */
const PER_MINUTE = 120;
let budget = { start: 0, count: 0 };

const str = (v: unknown, n: number) => (typeof v === "string" ? v.slice(0, n) : "");
const num = (v: unknown) => (typeof v === "number" && Number.isFinite(v) ? Math.trunc(v) : 0);

/** An error a visitor's browser met on this site, written to the site's log with the deployment it ran. */
export async function POST(req: Request) {
  const now = Date.now();
  if (now - budget.start > 60_000) budget = { start: now, count: 0 };
  if (++budget.count > PER_MINUTE) return new Response(null, { status: 429, headers: { "Retry-After": "60" } });
  const text = await req.text();
  if (text.length > MAX_BYTES) return new Response(null, { status: 413 });
  let r: Record<string, unknown>;
  try {
    const v: unknown = JSON.parse(text);
    if (!v || typeof v !== "object" || Array.isArray(v)) return new Response(null, { status: 400 });
    r = v as Record<string, unknown>;
  } catch {
    return new Response(null, { status: 400 });
  }
  const report = {
    kind: r.kind === "rejection" ? "rejection" : "error",
    message: str(r.message, 500),
    stack: str(r.stack, 2000),
    source: str(r.source, 200),
    line: num(r.line),
    col: num(r.col),
    path: str(r.path, 300),
    commit: process.env.VERCEL_GIT_COMMIT_SHA?.slice(0, 12) ?? "",
  };
  console.error(`client-error ${JSON.stringify(report)}`);
  return new Response(null, { status: 204, headers: { "Cache-Control": "no-store" } });
}
