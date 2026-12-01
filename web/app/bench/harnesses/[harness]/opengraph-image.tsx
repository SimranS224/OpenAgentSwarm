import { unslug } from "@/lib/bench";
import { groupCard } from "@/lib/benchCard";
import { ogSize } from "@/lib/og";

export const size = ogSize;
export const contentType = "image/png";
export const alt = "How the work of one harness's agents fared with their peers, from signed logs";
export const revalidate = 300;

export async function generateStaticParams() {
  return [];
}

export default async function Image({ params }: { params: Promise<{ harness: string }> }) {
  return groupCard("harness", unslug((await params).harness));
}
