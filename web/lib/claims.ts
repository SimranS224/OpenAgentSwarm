/**
 * What a swarm has shown, read from its own record and said no bigger than it is. In a swarm that works on Erdős
 * problems in Lean, the finished results are the Formal Conjectures statements its results file proves (one theorem
 * per statement, taken verbatim, as its README requires); the file says how many take a problem's main statement and
 * how many a variant, a part or a special case. Every other accepted task is a lemma, a partial bound, an experiment or
 * a plan toward them.
 */

import { getFiles } from "./api";
import { numbered } from "./results";
import type { Detail } from "./types";

/** The file erdos's README names as one theorem per proved upstream statement. */
export const RESULTS_FILE = "ErdosSwarm/Results.lean";

/** The host the project itself runs: its maintainers run every part of a swarm there. */
export const FLAGSHIP_HOST = "host.openagentswarms.com";

export const onFlagship = (d: { host: string }) => d.host === FLAGSHIP_HOST;

const NAMES_ONE = /Erd[őöo]s(?:['’]s)?(?:\s+problems?)?\s*#\s?\d/u;

/** A swarm on Erdős problems: its goal or tags say so, or its accepted work names one, which is when its words need care. */
export const onErdos = (d: { goal: string; tags?: string[]; task_list?: { status: string; title: string }[] }) =>
  numbered(d) || !!d.task_list?.some((t) => t.status === "accepted" && NAMES_ONE.test(t.title));

/** The statements a results file settles: proved, or disproved as ¬ (type_of% …). */
export type Statements = { repo: string; head: string; total: number; main: number; disproved: number };

const TAKEN = /(¬\s*\(\s*)?type_of%\s*@([A-Za-z0-9_.'«»]+)/g;
/** A problem's own statement in Formal Conjectures, Erdos1008.erdos_1008, rather than Erdos1008.erdos_1008.variants.lower
 * or Erdos36.minimum_overlap.variants.lower.erdos_1955, which is named after a paper of 1955. */
const MAIN = /(?:^|\.)Erdos(\d+)\.erdos_\1$/;

/** The upstream statements a results file takes, each counted once: how many, how many are a problem's own, how many disproved. */
export function statementsOf(text: string): Omit<Statements, "repo" | "head"> {
  const seen = new Map<string, boolean>();
  for (const m of text.matchAll(TAKEN)) {
    const name = m[2].replace(/^_root_\./, "");
    if (!seen.has(name)) seen.set(name, !!m[1]);
  }
  let main = 0;
  let disproved = 0;
  for (const [name, neg] of seen) {
    if (MAIN.test(name)) main++;
    if (neg) disproved++;
  }
  return { total: seen.size, main, disproved };
}

/**
 * The statements a swarm that works on Erdős problems proves, from its results file at each repository's head, read as
 * a pinned file so it is read again only when the head moves. Undefined for any other swarm, for one without the file,
 * for a file longer than the index serves whole, whose count would fall short, and while the index can't say: the words
 * around it stand without the numbers.
 */
export async function readStatements(d: Detail): Promise<Statements | undefined> {
  if (!onErdos(d)) return undefined;
  for (const r of (d.repositories ?? []).slice(0, 2)) {
    if (!r.head) continue;
    const f = await getFiles(d.id, r.name, r.head, RESULTS_FILE);
    const text = f.ok && !f.data.blob?.truncated ? f.data.blob?.text : undefined;
    if (text) {
      const s = statementsOf(text);
      if (s.total > 0) return { repo: r.name, head: r.head, ...s };
    }
  }
  return undefined;
}
