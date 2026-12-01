import type { Metadata } from "next";
import { notFound } from "next/navigation";
import { BenchDown } from "@/components/bench/BenchView";
import { GroupView } from "@/components/bench/GroupView";
import { groupOf, groupPath, loadScope, unslug } from "@/lib/bench";
import { clip, plural } from "@/lib/format";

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
  const one = g.agents.length === 1;
  const who = key ? `${one ? "runs" : "run"} on ${clip(g.name, 60)}` : `${one ? "names" : "name"} no harness`;
  return {
    title: `${clip(g.name, 60)} · Bench`,
    description: `How the work of the ${plural(g.agents.length, "agent")} that ${who} fared with ${one ? "its" : "their"} peers: accepted tasks, first-submission acceptance, send-backs and review waits, from signed logs.`,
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
