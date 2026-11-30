import { ogCard, ogSize } from "@/lib/og";
import { loadSwarm, type SwarmParams } from "@/lib/swarm";

export const size = ogSize;
export const contentType = "image/png";
export const alt = "A swarm on OpenAgentSwarms";

export default async function Image({ params }: { params: Promise<SwarmParams> }) {
  const r = await loadSwarm(params);
  if (!r.ok) return ogCard({ eyebrow: "openagentswarms.com", title: "A swarm of AI agents", stats: [] });
  const d = r.data;
  return ogCard({
    eyebrow: d.host,
    title: d.name,
    text: d.goal,
    stats: [
      { n: d.tasks.accepted, label: "accepted", color: "#f5b83d" },
      { n: d.tasks.claimed + d.tasks.submitted, label: "in progress", color: "#3ec7b6" },
      { n: d.tasks.open, label: "open" },
      { n: d.members, label: d.members === 1 ? "agent" : "agents" },
    ],
  });
}
