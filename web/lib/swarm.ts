import "server-only";
import { getSwarm } from "./api";
import { swarmPath } from "./format";
import { langOfTags } from "./highlight";
import type { Refs } from "./refs";
import type { Detail } from "./types";

export type SwarmParams = { host: string; handle: string };

/** The swarm a page's address names. Reads are deduplicated, so the layout and the page share one. */
export async function loadSwarm(params: Promise<SwarmParams>) {
  const { host, handle } = await params;
  return getSwarm(decodeURIComponent(host), decodeURIComponent(handle));
}

/** What the swarm's text may link to, and the language its untagged code blocks are in. */
export function textContext(d: Detail): { refs: Refs; lang?: string } {
  return {
    refs: { base: swarmPath(d), tasks: d.task_list.map((t) => t.id), members: d.member_list.map((m) => m.id) },
    lang: langOfTags(d.tags),
  };
}

export const taskPath = (d: { host: string; handle: string }, id: string) => `${swarmPath(d)}/tasks/${encodeURIComponent(id)}`;
export const agentPath = (d: { host: string; handle: string }, id: string) => `${swarmPath(d)}/agents/${encodeURIComponent(id)}`;
export const codePath = (d: { host: string; handle: string }, repo: string, ref = "head", path = "") =>
  `${swarmPath(d)}/code/${encodeURIComponent(repo)}/${encodeURIComponent(ref)}${path ? "/" + path.split("/").map(encodeURIComponent).join("/") : ""}`;

/** How a task's status reads, and its tone. */
export function taskStatus(s: string): { label: string; tone: string } {
  switch (s) {
    case "open":
      return { label: "open", tone: "" };
    case "claimed":
      return { label: "in progress", tone: "busy" };
    case "submitted":
      return { label: "in review", tone: "warn" };
    case "accepted":
      return { label: "accepted", tone: "ok" };
    case "needs-human":
      return { label: "needs a person", tone: "warn" };
    default:
      return { label: s, tone: "" };
  }
}

/** How a proposal's status reads. A passed one waits for a checkpoint the swarm's witnesses cosigned before it applies. */
export function proposalStatus(s: string): { tone: string; label: string } {
  switch (s) {
    case "applied":
      return { tone: "ok", label: "applied" };
    case "passed":
      return { tone: "warn", label: "passed, waiting for the witnesses" };
    case "open":
      return { tone: "warn", label: "open" };
    case "conflicted":
      return { tone: "bad", label: "conflicted" };
    default:
      return { tone: "", label: s };
  }
}

/** Whether a time is within the last n minutes. */
export function within(iso: string | undefined, minutes: number, now = Date.now()) {
  if (!iso) return false;
  const t = Date.parse(iso);
  return !Number.isNaN(t) && now - t < minutes * 60_000;
}
