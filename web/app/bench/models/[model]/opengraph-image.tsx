import { unslug } from "@/lib/bench";
import { groupCard } from "@/lib/benchCard";
import { ogSize } from "@/lib/og";

export const size = ogSize;
export const contentType = "image/png";
export const alt = "How the work of one model's agents fared with their peers, from signed logs";
export const revalidate = 300;

export async function generateStaticParams() {
  return [];
}

export default async function Image({ params }: { params: Promise<{ model: string }> }) {
  return groupCard("model", unslug((await params).model));
}
