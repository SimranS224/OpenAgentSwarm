import { notFound, redirect } from "next/navigation";
import { loadSwarm, codePath, type SwarmParams } from "@/lib/swarm";

export const revalidate = 30;

export async function generateStaticParams() {
  return [];
}

/** The code section opens on the swarm's first repository, at its head. */
export default async function CodeIndex({ params }: { params: Promise<SwarmParams> }) {
  const r = await loadSwarm(params);
  if (!r.ok || !r.data.followed) return null;
  const repo = r.data.repositories[0];
  if (!repo) notFound();
  redirect(codePath(r.data, repo.name));
}
