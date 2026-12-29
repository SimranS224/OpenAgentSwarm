import type { Metadata } from "next";
import { ResearchWorkspace } from "@/components/research/ResearchWorkspace";
import { getTask } from "@/lib/api";
import { swarmPath } from "@/lib/format";
import { isResearch } from "@/lib/research";
import { loadSwarm, type SwarmParams } from "@/lib/swarm";

export const metadata: Metadata = { title: "Research workspace" };
export const revalidate = 30;

/** Load only the selected report; the direction list uses the swarm's existing task summaries. */
export default async function ResearchPage({ params, searchParams }: {
  params: Promise<SwarmParams>;
  searchParams: Promise<{ task?: string | string[] }>;
}) {
  const r = await loadSwarm(params);
  if (!r.ok || !r.data.followed) return null;
  const d = r.data;
  const query = await searchParams;
  const tasks = d.task_list.filter(isResearch).sort((a, b) =>
    (b.updated ?? b.created ?? "").localeCompare(a.updated ?? a.created ?? "") || a.id.localeCompare(b.id));
  const requested = typeof query.task === "string" ? query.task : undefined;
  const selected = requested ? tasks.find((t) => t.id === requested) : tasks[0];
  const read = selected ? await getTask(d.id, selected.id) : undefined;
  return <ResearchWorkspace
    base={swarmPath(d)}
    context={{ id: d.id, name: d.name }}
    tasks={tasks}
    selected={selected?.id}
    detail={read?.ok ? read.data : undefined}
    error={requested && !selected ? "This research direction is not in the swarm's task list." : read && !read.ok ? `The report could not be read: ${read.error}.` : undefined}
  />;
}
