import { notFound, redirect } from "next/navigation";
import { codePath, loadSwarm, type SwarmParams } from "@/lib/swarm";

export const revalidate = 30;

export async function generateStaticParams() {
  return [];
}

export default async function RepoIndex({ params }: { params: Promise<SwarmParams & { repo: string }> }) {
  const p = await params;
  const r = await loadSwarm(params);
  if (!r.ok || !r.data.followed) return null;
  const repo = r.data.repositories.find((x) => x.name === decodeURIComponent(p.repo));
  if (!repo) notFound();
  redirect(codePath(r.data, repo.name));
}
