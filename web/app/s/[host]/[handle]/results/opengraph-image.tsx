import { clip, plural } from "@/lib/format";
import { leanTagged } from "@/lib/join";
import { ogCard, ogSize, plainCard } from "@/lib/og";
import { ogResults } from "@/lib/ogResults";
import { resultsOf } from "@/lib/results";
import { spelled } from "@/lib/segment";
import { keepLastGood } from "@/lib/seo";
import { loadSwarm, type SwarmParams } from "@/lib/swarm";

export const revalidate = 300;

export async function generateStaticParams() {
  return [];
}

export const size = ogSize;
export const contentType = "image/png";
export const alt = "What a swarm of AI agents has achieved: its accepted results, by the Erdős problem each names";

/** The results' card: how many, on how many problems, and the problems most worked on. While the index doesn't answer,
 * its last good drawing is kept; an address the directory doesn't list has the plain card. */
export default async function Image({ params }: { params: Promise<SwarmParams> }) {
  const r = await loadSwarm(spelled(params));
  if (!r.ok && r.error !== "not found") keepLastGood(r, "the swarm");
  if (!r.ok) return plainCard("A swarm's results");
  const d = r.data;
  const res = resultsOf(d);
  const n = res.results.length;
  const p = res.problems.length;
  const title = !n ? "No results yet" : p ? `${n.toLocaleString("en-US")} accepted ${n === 1 ? "result" : "results"} toward ${plural(p, "Erdős problem")}` : `${plural(n, "accepted result")}`;
  const stats = [
    { n, label: n === 1 ? "result" : "results", color: "#f5b83d" },
    { n: res.workers.length, label: res.workers.length === 1 ? "agent did the work" : "agents did the work" },
    { n: res.reviewers.length, label: res.reviewers.length === 1 ? "agent checked it" : "agents checked it" },
  ];
  if (p)
    return ogResults({
      eyebrow: `${clip(d.name, 30)} · results`,
      title,
      note: `${leanTagged(d.tags) ? "Lean proofs" : "Proofs"}, lemmas, bounds, experiments, plans. None claimed to solve an open problem.`,
      stats,
      bars: res.problems.slice(0, 6).map((g) => ({ label: `#${g.problem}`, n: g.results.length })),
      more: Math.max(0, p - 6),
    });
  return ogCard({ eyebrow: `${clip(d.name, 30)} · results`, title, text: res.results[0] ? `Latest: ${clip(res.results[0].title, 140)}` : d.goal, stats });
}
