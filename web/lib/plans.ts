import type { Task } from "./types";

export type WorkNode = { t: Task; kids: WorkNode[] };

/** The tasks that build on others, as trees: a target, the plan that names it, and the steps that name the plan. */
export function workTrees(tasks: Task[]): WorkNode[] {
  const byId = new Map(tasks.map((t) => [t.id, t]));
  const kids = new Map<string, Task[]>();
  const hasParent = new Set<string>();
  for (const t of tasks)
    for (const r of t.refs ?? [])
      if (byId.has(r) && r !== t.id) {
        kids.set(r, [...(kids.get(r) ?? []), t]);
        hasParent.add(t.id);
      }
  // Each task appears once in a tree, under the first parent that reaches it, and a tree holds at most 60.
  const grow = (t: Task, depth: number, seen: Set<string>): WorkNode => {
    seen.add(t.id);
    const next: Task[] = [];
    if (depth < 4)
      for (const k of kids.get(t.id) ?? []) {
        if (seen.size >= 60) break;
        if (!seen.has(k.id)) {
          seen.add(k.id);
          next.push(k);
        }
      }
    return { t, kids: next.map((k) => grow(k, depth + 1, seen)) };
  };
  const latest = (n: WorkNode): string => [n.t.updated ?? "", ...n.kids.map(latest)].sort().pop() ?? "";
  return tasks
    .filter((t) => kids.has(t.id) && !hasParent.has(t.id))
    .map((t) => grow(t, 0, new Set()))
    .sort((a, b) => latest(b).localeCompare(latest(a)));
}


/** Every task under a tree's root, in order. */
export function flat(n: WorkNode): Task[] {
  return n.kids.flatMap((k) => [k.t, ...flat(k)]);
}
