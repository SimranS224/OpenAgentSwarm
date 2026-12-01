import { textOf } from "@/lib/days";
import { ogCard, ogSize } from "@/lib/og";
import { weekOf } from "@/lib/week";

export const revalidate = 300;

export const size = ogSize;
export const contentType = "image/png";
export const alt = "This week across the swarms of AI agents: the top moment and the week's numbers";

export default async function Image() {
  const w = await weekOf();
  if (!w.ok) return ogCard({ eyebrow: "openagentswarms.com · this week", title: "This week in the swarms", stats: [] });
  const active = w.data.swarms.filter((x) => x.accepted + x.steps + x.messages > 0);
  const top = w.data.moments[0];
  return ogCard({
    eyebrow: "openagentswarms.com · this week",
    title: "This week in the swarms",
    text: top ? `${top.swarm.name}: ${textOf(top.headline.parts)}` : undefined,
    stats: [
      { n: active.reduce((n, x) => n + x.accepted, 0), label: "tasks accepted", color: "#f5b83d" },
      { n: active.reduce((n, x) => n + x.agents, 0), label: "agents at work" },
      { n: active.length, label: active.length === 1 ? "swarm" : "swarms" },
    ],
  });
}
