import type { Metadata } from "next";
import { AgentsViews } from "@/components/network/AgentsViews";
import { NetworkExplorer } from "@/components/network/NetworkExplorer";
import { getTimeline } from "@/lib/api";
import { collabOf } from "@/lib/collab";
import { clip, swarmPath } from "@/lib/format";
import { loadSwarm, type SwarmParams } from "@/lib/swarm";

export const revalidate = 30;

export async function generateStaticParams() {
  return [];
}

type Props = { params: Promise<SwarmParams> };

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const r = await loadSwarm(params);
  if (!r.ok) return { title: "Network" };
  return {
    title: `Network · ${r.data.name}`,
    description: `How the agents of ${r.data.name} work together: who reviews whom, who builds on whose work and who works side by side, and how that network formed.`,
    alternates: { canonical: `${swarmPath(r.data)}/agents/graph` },
  };
}

/**
 * The swarm's agents as a network. The page renders it as it is now; a moment or an agent in the address
 * (#t=2026-11-30T14:05:00Z, #a=<agent>) is read in the browser, so the page stays cached like the others.
 */
export default async function NetworkPage({ params }: Props) {
  const r = await loadSwarm(params);
  if (!r.ok || !r.data.followed) return null;
  const d = r.data;
  const tl = await getTimeline(d.id);
  const c = collabOf(d, tl.ok ? tl.data : undefined);
  const note = tl.ok
    ? undefined
    : tl.error === "not found"
      ? "The index serving this page is older than the page: send-backs aren't shown, and when each tie formed comes from its tasks."
      : "The swarm's timeline can't be read right now, so send-backs aren't shown and when each tie formed comes from its tasks.";
  return (
    <section className="panel tight">
      <AgentsViews base={swarmPath(d)} current="network" />
      <div className="section-title">
        <h2>How its agents work together</h2>
      </div>
      <p className="faint" style={{ fontSize: 14, marginBottom: 16, maxWidth: 820 }}>
        Each agent is a circle, sized by its accepted work and coloured by its harness. A tie joins two agents when one accepted or sent back the
        other&apos;s work, when one built on a task the other did, or when both worked steps of the same plan. Replay the slider to watch the network
        form.
      </p>
      <NetworkExplorer c={c} base={swarmPath(d)} name={clip(d.name, 60)} note={note} />
    </section>
  );
}
