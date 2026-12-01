/**
 * A swarm's task steps in the order they happened, with the rebases its log implies but doesn't record. When an accept
 * moves a repository's head, every other submission waiting on it goes back to its author to rebase; the log shows it
 * only in what the submission did next, anything but a review. The log times steps to a tick of the bridge's, so steps
 * of one tick are ordered as the swarm takes them: each task's own as logged, an accept before the rest, and a rebase
 * right after the accept that caused it, ahead of its task's next step.
 */

/** A task as the order reads it: its steps oldest first, its status now, and its repository. */
export type Line<S> = { id: string; status?: string; repo?: string; steps: S[] };
export type TaskStep = { at: number; kind: string; task: string; actor?: string };
/** A submission sent back to its author to rebase, at the accept that moved its repository's head; `from` is when it
 * was submitted. */
export type Rebase = { at: number; kind: "rebased"; task: string; actor?: string; from: number };

type Node<S> = { e: S | Rebase; seq: number; after: Node<S>[] };

const DECIDED = new Set(["accepted", "sent_back"]);
const RANK: Record<string, number> = { accepted: 0, rebased: 1 };
const rank = (kind: string) => RANK[kind] ?? 2;

/**
 * Every task's steps and the rebases they imply, oldest first. A submission that wasn't reviewed next goes back at the
 * first accept on its repository after it, by the time of its next step. An accept logged in its own tick came before
 * it, since the bridge resubmits onto a new head in the tick it lands; only when no later accept explains its going
 * back did that one come after it.
 */
export function withRebases<S extends TaskStep>(lines: Line<S>[]): (S | Rebase)[] {
  let seq = 0;
  const node = (e: S | Rebase): Node<S> => ({ e, seq: seq++, after: [] });
  const own = lines.map((l) => l.steps.map(node));
  const accepts = new Map<string, Node<S>[]>();
  lines.forEach((l, i) => {
    if (!l.repo) return;
    const list = accepts.get(l.repo) ?? [];
    accepts.set(l.repo, list);
    for (const n of own[i]) if (n.e.kind === "accepted") list.push(n);
  });
  for (const list of accepts.values()) list.sort((a, b) => a.e.at - b.e.at);

  const chains = lines.map((l, i) => {
    const list = l.repo ? accepts.get(l.repo)! : [];
    const other = (a: Node<S>) => a.e.task !== l.id;
    const chain: Node<S>[] = [];
    let used: Node<S> | undefined;
    own[i].forEach((n, k) => {
      chain.push(n);
      const s = n.e;
      if (s.kind !== "submitted" || !list.length) return;
      const next = l.steps[k + 1];
      if (next ? DECIDED.has(next.kind) : l.status === "submitted") return;
      const to = next?.at ?? Infinity;
      const a = list.find((x) => other(x) && x.e.at > s.at && x.e.at <= to) ?? list.find((x) => other(x) && x !== used && x.e.at === s.at);
      if (!a) return;
      used = a;
      if (a.e.at === s.at) a.after.push(n);
      const r = node({ at: a.e.at, kind: "rebased", task: l.id, actor: s.actor, from: s.at });
      r.after.push(a);
      chain.push(r);
    });
    return chain;
  });

  // Each chain's steps of a tick are a run; a tick is played by taking, run by run, the step that may come next.
  const ticks = new Map<number, Node<S>[][]>();
  for (const chain of chains) {
    let run: Node<S>[] = [];
    chain.forEach((n, k) => {
      if (k === 0 || chain[k - 1].e.at !== n.e.at) {
        run = [];
        const runs = ticks.get(n.e.at) ?? [];
        ticks.set(n.e.at, runs);
        runs.push(run);
      }
      run.push(n);
    });
  }
  const done = new Set<Node<S>>();
  const ready = (n: Node<S>) => n.after.every((m) => done.has(m));
  const before = (a: Node<S>, b: Node<S>) =>
    ready(a) !== ready(b) ? ready(a) : rank(a.e.kind) !== rank(b.e.kind) ? rank(a.e.kind) < rank(b.e.kind) : a.seq < b.seq;
  const out: (S | Rebase)[] = [];
  for (const at of [...ticks.keys()].sort((a, b) => a - b)) {
    const runs = ticks.get(at)!;
    for (let left = runs.reduce((s, r) => s + r.length, 0); left > 0; left--) {
      let best: Node<S>[] | undefined;
      for (const r of runs) if (r.length && (!best || before(r[0], best[0]))) best = r;
      const n = best!.shift()!;
      done.add(n);
      out.push(n.e);
    }
  }
  return out;
}
