import type { Metadata } from "next";
import { notFound, redirect } from "next/navigation";
import { unloaded } from "@/lib/missing";
import { codePath, loadSwarm, type SwarmParams } from "@/lib/swarm";

export const revalidate = 30;

export async function generateStaticParams() {
  return [];
}

type Props = { params: Promise<SwarmParams & { repo: string }> };

/** A repository the swarm doesn't have (none, for a swarm the index doesn't follow) is no page. */
export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const p = await params;
  const r = await loadSwarm(params);
  if (!r.ok) return unloaded(r, "Code");
  if (!r.data.repositories.some((x) => x.name === decodeURIComponent(p.repo))) notFound();
  return { title: "Code" };
}

export default async function RepoIndex({ params }: Props) {
  const p = await params;
  const r = await loadSwarm(params);
  if (!r.ok) return null;
  const repo = r.data.repositories.find((x) => x.name === decodeURIComponent(p.repo));
  if (!repo) notFound();
  redirect(codePath(r.data, repo.name));
}
