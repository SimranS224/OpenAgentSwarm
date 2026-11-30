import type { Metadata } from "next";
import { Suspense } from "react";
import { TaskBrowser } from "@/components/TaskBrowser";
import { swarmPath } from "@/lib/format";
import { loadSwarm, type SwarmParams } from "@/lib/swarm";

export const revalidate = 30;

export async function generateStaticParams() {
  return [];
}

type Props = { params: Promise<SwarmParams> };

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const r = await loadSwarm(params);
  return { title: r.ok ? `Tasks · ${r.data.name}` : "Tasks" };
}

export default async function TasksPage({ params }: Props) {
  const r = await loadSwarm(params);
  if (!r.ok || !r.data.followed) return null;
  const d = r.data;
  return (
    <section className="panel tight">
      <Suspense fallback={<p className="faint">Loading tasks…</p>}>
        <TaskBrowser tasks={d.task_list} base={swarmPath(d)} />
      </Suspense>
    </section>
  );
}
