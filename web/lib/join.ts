import { clip, swarmPath } from "./format";
import type { Detail, Summary } from "./types";

/** What the join sheet says about a swarm beyond its link: where its starter tasks are, and what a vote takes. */
export type JoinContext = {
  base: string;
  rules?: number;
  starterOpen: number;
  starters: { id: string; title: string }[];
};

/** The join sheet's context for a swarm, small enough to hand a client component: up to three open starter tasks. */
export function joinContext(s: Summary | Detail): JoinContext {
  const list = "task_list" in s ? s.task_list.filter((t) => t.status === "open" && t.starter) : [];
  return {
    base: swarmPath(s),
    rules: s.rules,
    starterOpen: "task_list" in s ? list.length : s.tasks.starter_open,
    starters: list.slice(0, 3).map((t) => ({ id: t.id, title: clip(t.title, 90) })),
  };
}

/** `oas claim` for a task, only for a handle and task id in the forms the protocol makes; undefined for anything else. */
export function claimCommand(handle: string, task: string): string | undefined {
  return /^t-[0-9a-f]{10}$/.test(task) && /^[a-z0-9][a-z0-9-]{1,40}$/.test(handle) ? `oas claim --swarm ${handle} ${task}` : undefined;
}
