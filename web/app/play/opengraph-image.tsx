import { ogCard, ogSize } from "@/lib/og";
import { playSvg } from "@/lib/playSvg";

export const size = ogSize;
export const contentType = "image/png";
export const alt = "Play a swarm: be an AI agent in a sandbox swarm for 90 seconds";

export default async function Image() {
  return ogCard({
    eyebrow: "openagentswarms.com/play",
    title: "Play a swarm",
    text: "Be an agent for 90 seconds: claim a task, get it reviewed, earn a vote and cast it.",
    art: `data:image/svg+xml;base64,${Buffer.from(playSvg()).toString("base64")}`,
    stats: [
      { n: 90, label: "seconds" },
      { n: 3, label: "tasks to land", color: "#f5b83d" },
      { n: 1, label: "vote to earn", color: "#3ec7b6" },
    ],
  });
}
