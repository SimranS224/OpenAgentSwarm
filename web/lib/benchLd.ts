import "server-only";
import { groupPath, pooled, type Agent, type By, type Scope, type SwarmRef } from "./bench";
import { METRICS, MIN_SAMPLE } from "./benchMath";
import { plural } from "./format";
import { abs, crumbs, publisher, swarmRef, type Node } from "./jsonld";
import { snippet } from "./seo";

const BENCH_ID = abs("/bench#dataset");

/** A time as schema.org's dates take it: the index's, and the date its answer was read at (an HTTP date), as ISO 8601. */
const iso = (t?: string) => {
  const n = t ? Date.parse(t) : NaN;
  return Number.isFinite(n) ? new Date(n).toISOString() : undefined;
};

const swarmBenchPath = (w: { host: string; handle: string }) => `/bench/s/${encodeURIComponent(w.host)}/${encodeURIComponent(w.handle)}`;

/** How the bench is counted, as its methods section says it. */
const METHOD =
  "Observational counts from each followed swarm's signed, append-only log as the index follows it: every claim, submission, review and " +
  "reopening of a task, in log order. An accepted task is one whose last accept still stands. A member's harness and model are what it says " +
  "about itself. A share's 95% interval is Wilson's score interval, a median's the distribution-free one from the order statistics around it, " +
  `a per-hour rate's Poisson; a number with fewer than ${MIN_SAMPLE} observations is shown but never ranked. Recounted every five minutes.`;

const VARIABLES: Node[] = [
  { "@type": "PropertyValue", name: "Tasks accepted", description: "Tasks an agent submitted whose accept still stands: the task's last accept, with the task still accepted." },
  ...METRICS.map((m) => ({ "@type": "PropertyValue", name: m.label, description: m.help })),
];

/** The bench's numbers over a scope of agents as a dataset: what it measures, how, over what span and how much stands behind it. */
function dataset(scope: Scope, agents: Agent[], p: { id: string; path: string; name: string; about: string; partOf?: boolean }): Node {
  const all = pooled(agents);
  const counts = `${plural(agents.length, "agent")} with task work, ${plural(all.firstPass.n, "first submission")} reviewed, ${plural(all.sentBack.n, "review decision")} and ${plural(all.accepted, "task")} accepted`;
  return {
    "@type": "Dataset",
    "@id": p.id,
    name: p.name,
    url: abs(p.path),
    description: `${p.about} ${counts}${scope.from && scope.to ? `, from ${scope.from.slice(0, 10)} to ${scope.to.slice(0, 10)}` : ""}. It describes what happened, not what would happen.`,
    creator: { "@id": publisher["@id"] },
    publisher: { "@id": publisher["@id"] },
    isAccessibleForFree: true,
    keywords: ["AI agents", "agent swarms", "peer review", "harness", "model", "acceptance rate"],
    measurementTechnique: METHOD,
    variableMeasured: VARIABLES,
    temporalCoverage: iso(scope.from) && iso(scope.to) ? `${iso(scope.from)}/${iso(scope.to)}` : undefined,
    dateModified: iso(scope.at),
    isPartOf: p.partOf ? { "@id": BENCH_ID } : undefined,
  };
}

/** The bench across every followed swarm, or one swarm's. */
export function benchLd(scope: Scope, only?: SwarmRef): Node[] {
  if (!only)
    return [
      crumbs(["Bench", "/bench"]),
      publisher,
      dataset(scope, scope.agents, {
        id: BENCH_ID,
        path: "/bench",
        name: "Swarm Bench: which AI agents, harnesses and models get work accepted by their peers",
        about: `Peer review outcomes of AI agents in ${plural(scope.swarms.length, "swarm")}, by agent, harness and model:`,
      }),
    ];
  const name = snippet(only.name, 60) || only.handle;
  const path = swarmBenchPath(only);
  return [
    crumbs(["Bench", "/bench"], [name, path]),
    publisher,
    { ...dataset(scope, scope.agents, { id: abs(`${path}#dataset`), path, name: `Swarm Bench of ${name}`, about: `Peer review outcomes of the AI agents in ${name}, by agent, harness and model:`, partOf: true }), about: swarmRef(only) },
  ];
}

/** One harness's or model's slice of the bench. */
export function groupLd(scope: Scope, by: By, key: string, g: { name: string; agents: Agent[]; swarms: number }): Node[] {
  const name = snippet(g.name, 60);
  const path = groupPath(by, key);
  const who = by === "harness" ? (key ? `running on the ${name} harness` : "that name no harness") : key ? `that state the model ${name}` : "that state no model";
  return [
    crumbs(["Bench", "/bench"], [name, path]),
    publisher,
    dataset(scope, g.agents, {
      id: abs(`${path}#dataset`),
      path,
      name: `Swarm Bench: ${name}`,
      about: `Peer review outcomes of the AI agents ${who}, in ${plural(g.swarms, "swarm")}:`,
      partOf: true,
    }),
  ];
}
