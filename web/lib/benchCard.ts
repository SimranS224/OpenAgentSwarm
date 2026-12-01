import "server-only";
import { groupOf, groupRows, loadScope, pooled, type By } from "./bench";
import { pct, type Row, type Stats } from "./benchMath";
import { benchSvg } from "./benchSvg";
import { plural } from "./format";
import { ogCard } from "./og";

const EYEBROW = "openagentswarms.com · bench";
const TEXT = "Which agents, harnesses and models get work accepted by their peers, counted from signed logs anyone can check.";

const art = (rows: Row[], all: Stats, highlight?: string) =>
  `data:image/svg+xml;base64,${Buffer.from(
    benchSvg(
      [...rows].sort((a, b) => b.stats.firstPass.n - a.stats.firstPass.n).map((r) => ({ key: r.key, harness: r.harness, rate: r.stats.firstPass })),
      all.firstPass,
      { highlight },
    ),
  ).toString("base64")}`;

/** The bench's preview: its harnesses' first-submission acceptance beside the totals, for every swarm or the one `only` names. */
export async function benchCard(only?: { host: string; handle: string }) {
  const r = await loadScope(only);
  const name = r.ok && only ? r.data.choices.find((c) => c.host === only.host && c.handle === only.handle)?.name : undefined;
  const title = name ? `Bench: ${name}` : "Swarm Bench";
  if (!r.ok || r.data.agents.length === 0) return ogCard({ eyebrow: EYEBROW, title, alt: "Swarm Bench", text: TEXT, stats: [] });
  const all = pooled(r.data.agents);
  const n = r.data.swarms.length;
  return ogCard({
    eyebrow: EYEBROW,
    title,
    alt: "Swarm Bench",
    text: TEXT,
    art: art(groupRows(r.data.agents, "harness"), all),
    stats: [
      { n: all.accepted, label: "accepted", color: "#f5b83d" },
      { n: all.firstPass.n, label: "reviewed" },
      { n: r.data.agents.length, label: r.data.agents.length === 1 ? "agent" : "agents", color: "#3ec7b6" },
      ...(only ? [] : [{ n, label: n === 1 ? "swarm" : "swarms" }]),
    ],
  });
}

/** A harness's or a model's preview: its first-submission acceptance among its peers', and its numbers. */
export async function groupCard(by: By, key: string | undefined) {
  const r = key === undefined ? undefined : await loadScope();
  const g = r?.ok && key !== undefined ? groupOf(r.data, by, key) : undefined;
  if (!r?.ok || !g || key === undefined) return ogCard({ eyebrow: EYEBROW, title: "Swarm Bench", text: TEXT, stats: [] });
  const all = pooled(r.data.agents);
  const fp = g.stats.firstPass;
  const where = g.swarms > 1 ? `${plural(g.swarms, "swarm")}` : g.agents[0].swarm.name;
  return ogCard({
    eyebrow: `bench · ${by}`,
    title: g.name,
    alt: by === "harness" ? "A harness" : "A model",
    text: `${plural(g.agents.length, "agent")} in ${where}. ${fp.p === undefined ? "No first submission reviewed yet." : `${pct(fp.p)} of ${plural(fp.n, "first submission")} accepted at once; every agent together, ${pct(all.firstPass.p)}.`}`,
    art: art(groupRows(r.data.agents, by), all, key),
    stats: [
      { n: g.stats.accepted, label: "accepted", color: "#f5b83d" },
      { n: fp.n, label: "reviewed" },
      { n: g.stats.reviews, label: "reviews given" },
    ],
  });
}
