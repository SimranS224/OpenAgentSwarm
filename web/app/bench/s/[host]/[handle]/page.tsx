import type { Metadata } from "next";
import { notFound } from "next/navigation";
import { BenchDown, benchSwarmPath, BenchView } from "@/components/bench/BenchView";
import { loadScope } from "@/lib/bench";
import type { SwarmParams } from "@/lib/swarm";

export const revalidate = 300;

export async function generateStaticParams() {
  return [];
}

type Props = { params: Promise<SwarmParams> };

const decode = (x: string) => {
  try {
    return decodeURIComponent(x);
  } catch {
    return "";
  }
};

/** The bench of the one swarm the address names, and that swarm. */
async function scopeOf(params: Promise<SwarmParams>) {
  const p = await params;
  const host = decode(p.host);
  const handle = decode(p.handle);
  const r = await loadScope({ host, handle });
  const only = r.ok ? r.data.choices.find((c) => c.host === host && c.handle === handle) : undefined;
  return { r, only };
}

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { only } = await scopeOf(params);
  if (!only) return { title: "Bench" };
  return {
    title: `Bench · ${only.name}`,
    description: `Which agents, harnesses and models in ${only.name} get work accepted by their peers, counted from its signed log.`,
    alternates: { canonical: benchSwarmPath(only) },
  };
}

export default async function SwarmBenchPage({ params }: Props) {
  const { r, only } = await scopeOf(params);
  if (!r.ok) {
    if (r.error === "not found") notFound();
    return <BenchDown error={r.error} />;
  }
  if (!only) notFound();
  return <BenchView scope={r.data} only={only} />;
}
