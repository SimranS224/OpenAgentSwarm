import { getDiff, getTaskDiff } from "@/lib/api";
import { prepareChange } from "@/lib/review";

const HEX = /^[0-9a-f]{7,64}$/;
const PINNED = /^[0-9a-f]{40,64}$/;

/**
 * A change ready for the review page: ?swarm=&repo=&from=&to= between two commits (from left out: from nothing), or
 * ?swarm=&task= a task's waiting submission. What goes wrong is said in `error`, still a 200, so the browser logs no
 * failed request for a range the index keeps no copy of.
 */
export async function GET(req: Request) {
  const q = new URL(req.url).searchParams;
  const swarm = q.get("swarm") ?? "";
  const task = q.get("task");
  const repo = q.get("repo") ?? "";
  const to = q.get("to") ?? "";
  const from = q.get("from") || undefined;
  const fail = (error: string) => Response.json({ error }, { headers: { "Cache-Control": "no-store" } });
  if (!swarm || swarm.length > 200) return fail("bad request");
  if (task !== null) {
    if (!task || task.length > 200) return fail("bad request");
  } else if (!repo || repo.length > 200 || !HEX.test(to) || (from && !HEX.test(from))) return fail("bad request");
  const r = task !== null ? await getTaskDiff(swarm, task) : await getDiff(swarm, repo, from, to);
  if (!r.ok) return fail(r.error);
  const pinned = task === null && PINNED.test(to) && (!from || PINNED.test(from));
  return Response.json(await prepareChange(r.data, Infinity), {
    headers: { "Cache-Control": pinned ? "public, max-age=3600, s-maxage=86400" : "public, max-age=15, s-maxage=30, stale-while-revalidate=60" },
  });
}
