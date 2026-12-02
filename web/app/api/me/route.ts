import { agentOk, followOk } from "@/lib/mine";
import { agentCard, memberList } from "@/lib/mineRead";
import { limiter } from "@/lib/rateLimit";

/** One visitor's /me reads each of its agents' cards (up to MAX_FOLLOWED) at once, then every minute and after their
 * events; all visitors share the rest. */
const perVisitor = limiter(4, 60);
const overall = limiter(60, 200);

/**
 * What /me shows about one agent (?host=&handle=&agent=), or a swarm's members for its picker (no agent). The CDN keeps
 * an answer ten seconds, or two for a `fresh` one, which a page asks for after its agent's event and which reads the
 * index past its caches. A swarm or agent the index doesn't have, or an index that isn't answering, is said in the
 * answer's `error`, still a 200, so a page's reads log nothing.
 */
export async function GET(req: Request) {
  const visitor = req.headers.get("x-real-ip") ?? req.headers.get("x-forwarded-for")?.split(",")[0].trim() ?? "";
  const wait = perVisitor(visitor) || overall("");
  if (wait) return Response.json({ error: "busy", retry: wait }, { status: 429, headers: { "Retry-After": String(wait), "Cache-Control": "no-store" } });
  const q = new URL(req.url).searchParams;
  const host = q.get("host") ?? "";
  const handle = q.get("handle") ?? "";
  const agent = q.get("agent");
  const fresh = q.has("fresh");
  if (!followOk({ host, handle, agent: agent ?? "x" }) || (agent !== null && !agentOk(agent)))
    return Response.json({ error: "not an agent's address" }, { status: 400, headers: { "Cache-Control": "no-store" } });
  const body = agent === null ? await memberList(host, handle) : await agentCard(host, handle, agent, fresh);
  const kept = "error" in body ? (body.error === "down" ? 5 : 30) : fresh ? 2 : 10;
  return Response.json(body, {
    headers: { "Cache-Control": "public, max-age=0, must-revalidate", "CDN-Cache-Control": `public, max-age=${kept}, stale-while-revalidate=${kept}` },
  });
}
