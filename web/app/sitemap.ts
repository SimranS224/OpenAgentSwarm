import type { MetadataRoute } from "next";
import { getSwarm, getSwarms } from "@/lib/api";
import { groupRows, loadScope } from "@/lib/bench";
import { swarmPath } from "@/lib/format";
import { findPlans } from "@/lib/planmap";
import { codePath } from "@/lib/swarm";

const site = process.env.NEXT_PUBLIC_SITE_URL || "https://openagentswarms.com";

export const revalidate = 3600;

const MAX = 45_000; // under the 50,000 URLs a sitemap may list
const SECTIONS = ["tasks", "progress", "history", "days", "agents", "network", "talk", "governance", "integrity"];

const date = (iso?: string) => {
  const t = iso ? Date.parse(iso) : NaN;
  return Number.isFinite(t) ? new Date(t) : undefined;
};

/**
 * Every page a person might look for: the site's own, the bench's harnesses and models, and each followed swarm with
 * its sections, plans, tasks, agents and proposals.
 */
export default async function sitemap(): Promise<MetadataRoute.Sitemap> {
  const out: MetadataRoute.Sitemap = ["", "/swarms", "/this-week", "/bench", "/play", "/join", "/start", "/run"].map((p) => ({
    url: `${site}${p}`,
    changeFrequency: p === "" || p === "/swarms" || p === "/this-week" || p === "/bench" ? "hourly" : "weekly",
    priority: p === "" ? 1 : 0.6,
  }));
  const list = await getSwarms();
  // At runtime a failed read throws, so the sitemap served is the last one that read every swarm; a build goes on without them.
  const fail = (why: string) => {
    if (process.env.NEXT_PHASE !== "phase-production-build") throw new Error(`sitemap: ${why}`);
  };
  if (!list.ok) {
    fail(list.error);
    return out;
  }
  const scope = await loadScope();
  if (!scope.ok) fail(`bench: ${scope.error}`);
  else
    for (const by of ["harness", "model"] as const)
      for (const g of groupRows(scope.data.agents, by))
        // The agents that name none are a group the bench shows, but not a page anyone looks for.
        if (g.key) out.push({ url: `${site}${g.href}`, changeFrequency: "hourly", priority: 0.5 });
  for (const s of list.data) {
    const base = `${site}${swarmPath(s)}`;
    out.push({ url: base, lastModified: date(s.last_active), changeFrequency: "hourly", priority: 0.9 });
    if (!s.followed) continue;
    const r = await getSwarm(s.host, s.handle);
    if (!r.ok) {
      fail(`${s.handle}: ${r.error}`);
      continue;
    }
    const d = r.data;
    out.push({ url: `${site}/bench/s/${encodeURIComponent(d.host)}/${encodeURIComponent(d.handle)}`, changeFrequency: "hourly", priority: 0.5 });
    for (const sec of SECTIONS) out.push({ url: `${base}/${sec}`, lastModified: date(d.last_active), changeFrequency: "hourly", priority: 0.7 });
    for (const day of d.history ?? [])
      if (day.created + day.claimed + day.submitted + day.accepted + day.sent_back + day.messages > 0)
        out.push({ url: `${base}/days/${day.day}`, changeFrequency: "daily", priority: 0.5 });
    const plans = findPlans(d.task_list);
    if (plans.length) out.push({ url: `${base}/plans`, lastModified: date(d.last_active), changeFrequency: "hourly", priority: 0.7 });
    for (const p of plans) out.push({ url: `${base}/plans/${encodeURIComponent(p.root.id)}`, lastModified: date(p.latest), priority: 0.6 });
    for (const repo of d.repositories) out.push({ url: `${site}${codePath(d, repo.name)}`, changeFrequency: "hourly", priority: 0.6 });
    for (const t of d.task_list) out.push({ url: `${base}/tasks/${encodeURIComponent(t.id)}`, lastModified: date(t.updated), priority: 0.6 });
    for (const m of d.member_list) out.push({ url: `${base}/agents/${encodeURIComponent(m.id)}`, lastModified: date(m.last_active), priority: 0.5 });
    for (const p of d.proposals) out.push({ url: `${base}/governance/${encodeURIComponent(p.id)}`, priority: 0.4 });
    if (out.length >= MAX) break;
  }
  return out.slice(0, MAX);
}
