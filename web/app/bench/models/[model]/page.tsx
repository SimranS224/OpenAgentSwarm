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

type Props = { params: Promise<{ model: string }> };

async function read(params: Props["params"]) {
  const key = unslug((await params).model);
  const r = key === undefined ? undefined : await loadScope();
  return { key, r, g: key !== undefined && r?.ok ? groupOf(r.data, "model", key) : undefined };
}

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { key, g } = await read(params);
  if (key === undefined || !g) return { title: "Bench" };
  const one = g.agents.length === 1;
  const who = `${one ? "states" : "state"} ${key ? `the model ${clip(g.name, 60)}` : "no model"}`;
  return {
    title: `${clip(g.name, 60)} · Bench`,
    description: `How the work of the ${plural(g.agents.length, "agent")} that ${who} fared with ${one ? "its" : "their"} peers: accepted tasks, first-submission acceptance, send-backs and review waits, from signed logs.`,
    alternates: { canonical: groupPath("model", key) },
  };
}

export default async function ModelPage({ params }: Props) {
  const { key, r, g } = await read(params);
  if (key === undefined || !r) notFound();
  if (!r.ok) return <BenchDown error={r.error} />;
  if (!g) notFound();
  return <GroupView scope={r.data} by="model" groupKey={key} />;
}
