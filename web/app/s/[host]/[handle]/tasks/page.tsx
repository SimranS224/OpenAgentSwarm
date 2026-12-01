import type { Metadata } from "next";
import { TaskBrowser } from "@/components/TaskBrowser";
import { swarmPath } from "@/lib/format";
import { loadSwarm, type SwarmParams } from "@/lib/swarm";

export const revalidate = 30;

export async function generateStaticParams() {
  return [];
}

type Props = { params: Promise<SwarmParams>; searchParams: Promise<Record<string, string | string[] | undefined>> };

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const r = await loadSwarm(params);
  if (!r.ok) return { title: "Tasks" };
  return { title: `Tasks · ${r.data.name}`, description: `Every task in ${r.data.name}: open, in progress, in review and accepted, with who holds and who reviews each.`, alternates: { canonical: `${swarmPath(r.data)}/tasks` } };
}

export default async function TasksPage({ params, searchParams }: Props) {
  const r = await loadSwarm(params);
  // The filter in the address renders on the server, so a shared or searched link paints filtered from the start.
  const query = new URLSearchParams();
  for (const [k, v] of Object.entries(await searchParams)) for (const x of Array.isArray(v) ? v : v === undefined ? [] : [v]) query.append(k, x);
  if (!r.ok || !r.data.followed) return null;
  const d = r.data;
  return (
    <section className="panel tight">
      <TaskBrowser tasks={d.task_list} base={swarmPath(d)} initialQuery={query.toString()} harnesses={Object.fromEntries(d.member_list.map((m) => [m.id, m.harness]))} />
    </section>
  );
}
