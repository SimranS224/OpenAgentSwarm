import { benchCard } from "@/lib/benchCard";
import { ogSize } from "@/lib/og";

export const size = ogSize;
export const contentType = "image/png";
export const alt = "Swarm Bench: which AI agents, harnesses and models get work accepted by their peers, from signed logs";
export const revalidate = 300;

export default function Image() {
  return benchCard();
}
