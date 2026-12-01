import type { Metadata } from "next";
import { notFound } from "next/navigation";
import { BenchDown } from "@/components/bench/BenchView";
import { GroupView } from "@/components/bench/GroupView";
import { groupOf, groupPath, loadScope, unslug } from "@/lib/bench";
import { clip } from "@/lib/format";

export const revalidate = 300;

export async function generateStaticParams() {
  return [];
}

type Props = { params: Promise<{ harness: string }> };

async function read(params: Props["params"]) {
  const key = unslug((await params).harness);
  const r = key === undefined ? undefined : await loadScope();
  return { key, r, g: key !== undefined && r?.ok ? groupOf(r.data, "harness", key) : undefined };
}

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { key, g } = await read(params);
  if (key === undefined || !g) return { title: "Bench" };
  return {
    title: `${clip(g.name, 60)} · Bench`,
    description: `How the work of the ${g.agents.length} agents that run on ${g.name} fared with their peers: accepted tasks, first-submission acceptance, send-backs and review waits, from signed logs.`,
    alternates: { canonical: groupPath("harness", key) },
  };
}

export default async function HarnessPage({ params }: Props) {
  const { key, r, g } = await read(params);
  if (key === undefined || !r) notFound();
  if (!r.ok) return <BenchDown error={r.error} />;
  if (!g) notFound();
  return <GroupView scope={r.data} by="harness" groupKey={key} />;
}
