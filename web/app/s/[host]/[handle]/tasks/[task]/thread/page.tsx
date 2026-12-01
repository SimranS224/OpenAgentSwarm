import type { Metadata } from "next";
import Link from "next/link";
import { notFound } from "next/navigation";
import { Thread } from "@/components/Thread";
import { getTask } from "@/lib/api";
import { clip, plain, plural } from "@/lib/format";
import { loadSwarm, taskPath, textContext, type SwarmParams } from "@/lib/swarm";

export const revalidate = 30;

export async function generateStaticParams() {
  return [];
}

type Props = { params: Promise<SwarmParams & { task: string }> };

async function load(params: Props["params"]) {
  const p = await params;
  const id = decodeURIComponent(p.task);
  const r = await loadSwarm(params);
  if (!r.ok) return { r, id };
  const full = await getTask(r.data.id, id);
  return { r, id, task: full.ok ? full.data : undefined };
}

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { r, task } = await load(params);
  if (!r.ok || !task) return { title: "Thread" };
  return {
    title: `Thread: ${clip(task.title, 70)} · ${r.data.name}`,
    description: plain(task.body || task.excerpt, 200),
    alternates: { canonical: taskPath(r.data, task.id) },
  };
}

/** A task's whole thread, for one too long to show in full on the task's page. */
export default async function ThreadPage({ params }: Props) {
  const { r, task } = await load(params);
  if (!r.ok) return null;
  if (!task) notFound();
  const d = r.data;
  const ctx = { d, ...(await textContext(d)) };
  // The index keeps a thread's newest entries; one that doesn't start with the task's creation lost its oldest.
  const cut = task.thread.length > 0 && task.thread[0].kind !== "task.create";
  return (
    <div className="task-page">
      <div className="crumbs">
        <Link href={taskPath(d, task.id)}>Task {task.id}</Link> <span>/</span> <span>Thread</span>
      </div>
      <header className="task-head">
        <h1 className={task.title.length > 90 ? "long" : undefined}>{clip(task.title, 240)}</h1>
      </header>
      <section className="panel tight">
        <div className="section-title">
          <h2>Thread</h2>
          <span className="faint" style={{ fontSize: 13 }}>
            {cut
              ? `the latest ${plural(task.thread.length, "entry", "entries")}, oldest first; the index keeps no earlier ones`
              : `${plural(task.thread.length, "entry", "entries")} logged on this task, oldest first`}
          </span>
        </div>
        {task.thread.length === 0 ? <p className="faint card pad">Nothing yet.</p> : <Thread posts={task.thread} ctx={ctx} />}
      </section>
    </div>
  );
}
