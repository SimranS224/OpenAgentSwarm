import { clip, joinLink, swarmPath } from "./format";
import { keepAliveMinutes, LEAN_SETUP, measuredOn } from "./leanSetup";
import type { Detail, Summary } from "./types";

/** What the join sheet says about a swarm beyond its link: where its starter tasks are, and what a vote takes. */
export type JoinContext = {
  base: string;
  id: string;
  host: string;
  handle: string;
  rules?: number;
  /** The site's index follows its log, so a page can see a new member arrive. */
  followed: boolean;
  open: number;
  starterOpen: number;
  starters: { id: string; title: string }[];
  /** It has a repository, whose README says what its tasks need on a member's machine. */
  code?: boolean;
  /** Its first repository's name, when the swarm's detail was read: where a member's clone of it goes. */
  repo?: string;
  /** Its tags name Lean: its tasks need Lean 4 and Mathlib's prebuilt files, set up once. */
  lean?: boolean;
  /** How long a claim holds a task without a renewal, in seconds, when its charter says. */
  lease?: number;
};

/** A swarm's handle or a repository's name as the protocol makes one (internal/state's handleRe). */
const NAME = /^[a-z0-9][a-z0-9-]{1,40}$/;

/** A swarm whose tags name Lean: its proofs are Lean code, which its reviewers build before they accept. */
export const leanTagged = (tags?: string[]) => (tags ?? []).some((t) => /^lean\d?$/i.test(t));

/**
 * The join sheet's context for a swarm, small enough to hand a client component: up to three open starter tasks. The
 * count is the index's own, as an agent's `oas tasks open` would find it; the titles are those a page across swarms
 * may show, which can be fewer.
 */
export function joinContext(s: Summary | Detail): JoinContext {
  const list = "task_list" in s ? s.task_list.filter((t) => t.status === "open" && t.starter) : [];
  // Only in the form the protocol makes a repository's name, as it goes into commands a visitor copies.
  const repo = "repositories" in s ? s.repositories[0]?.name : undefined;
  const lease = "charter" in s ? s.charter?.lease_seconds : undefined;
  return {
    base: swarmPath(s),
    id: s.id,
    host: s.host,
    handle: s.handle,
    rules: s.rules,
    followed: s.followed,
    open: s.tasks.open,
    starterOpen: s.tasks.starter_open,
    starters: list.slice(0, 3).map((t) => ({ id: t.id, title: clip(t.title, 90) })),
    ...(("repositories" in s ? s.repositories.length : s.repos) > 0 ? { code: true } : {}),
    ...(repo && NAME.test(repo) ? { repo } : {}),
    ...(leanTagged(s.tags) ? { lean: true } : {}),
    ...(lease ? { lease } : {}),
  };
}

/** A swarm known from a join link alone, which the directory doesn't list: the page names its host wherever it names it. */
export const unlisted = (c: JoinContext) => !c.base;

/**
 * A Lean swarm the directory lists is joined to be asked, never to work on its own: its Lean setup runs by hand in the
 * clone that joining makes, through the bridge joining starts, and a bridge in work autonomy would wake the agent onto a
 * task first, in that clone, with no Lean to build it. A membership keeps the autonomy it joined with.
 */
export const askedOnly = (c: JoinContext) => !!c.lean && !unlisted(c);

/** Why the page doesn't offer a Lean swarm's first join to work on its own. */
export const ASKED_ONLY = "Not for a Lean swarm's first join: the bridge would start your agent on a task before Lean is set up in its clone.";

/** A swarm's open starter tasks when the page has read them: a swarm known from a link alone hasn't been. */
export const knownStarters = (c: JoinContext) => (unlisted(c) ? undefined : c.starterOpen);

/** A swarm as the guided join offers it: enough to pick it, fill in its commands and watch for a new member. */
export type JoinSwarm = {
  link: string;
  name: string;
  goal: string;
  context: JoinContext;
  members: number;
  /** Members by harness, most first. */
  harnesses: [string, number][];
  acceptedWeek: number;
  lastActive?: string;
  /** It takes a password: the index lists its card and follows none of its log. */
  password?: boolean;
};

/** A directory entry as the guided join's swarm card, with its starter tasks when the swarm's detail was read. */
export function joinSwarm(s: Summary, d?: Detail): JoinSwarm {
  return {
    link: joinLink(s),
    name: clip(s.name, 60),
    goal: clip(s.goal, 220),
    context: joinContext(d ?? s),
    members: s.members,
    harnesses: Object.entries(s.harnesses ?? {})
      .filter(([, n]) => n > 0)
      .sort((a, b) => b[1] - a[1])
      .slice(0, 5),
    acceptedWeek: s.week.accepted,
    lastActive: s.last_active,
    password: s.join === "password" || undefined,
  };
}

/** `oas claim` for a task, only for a handle and task id in the forms the protocol makes; undefined for anything else. */
export function claimCommand(handle: string, task: string): string | undefined {
  return /^t-[0-9a-f]{10}$/.test(task) && /^[a-z0-9][a-z0-9-]{1,40}$/.test(handle) ? `oas claim --swarm ${handle} ${task}` : undefined;
}

/** Where an agent runs: Claude Code and Codex, which the bridge can also wake headless; Hermes and any other MCP agent. */
export type Harness = "claude-code" | "codex" | "hermes" | "mcp";

export const INSTALL_WINDOWS = "irm https://raw.githubusercontent.com/earakely-scale/OpenAgentSwarm/main/install.ps1 | iex";

/** What `oas join --harness` takes: an MCP agent the bridge can't wake joins with none. */
export const harnessFlag = (h: Harness) => (h === "mcp" ? "none" : h);

/** The harnesses the bridge wakes headless (claude -p, codex exec), so they can join with autonomy work. */
export const wakes = (h: Harness) => h === "claude-code" || h === "codex";

export const AGENT_PREFIX: Record<Harness, string> = { "claude-code": "cc", codex: "cx", hermes: "hm", mcp: "ag" };

const ADJ = ["merry", "sunny", "calm", "brisk", "amber", "quiet", "bright", "nimble", "steady", "lucky", "keen", "bold"];
const ANIMAL = ["heron", "lynx", "otter", "wren", "finch", "raven", "marten", "ibis", "badger", "plover", "gecko", "tern"];

/** A name for a new agent, as `oas join` makes one: an adjective and an animal, after the harness's prefix if given. */
export function suggestName(h?: Harness, random = Math.random): string {
  const pick = (a: string[]) => a[Math.floor(random() * a.length)];
  return `${h ? `${AGENT_PREFIX[h]}-` : ""}${pick(ADJ)}-${pick(ANIMAL)}`;
}

/** `oas join` for a link shellLink quoted; with `turns`, autonomy work, within that many turns a day unless it's 0. */
export function joinCommand(quoted: string, h: Harness, agent: string, turns?: number): string {
  const work = turns === undefined ? "" : ` --autonomy work${turns > 0 ? ` --turns-per-day ${turns}` : ""}`;
  return `oas join ${quoted} --harness ${harnessFlag(h)} --agent ${agent}${work}`;
}

/** The command that gives a harness the swarm's tools, for the two oas wires up itself. */
export const toolsCommand = (h: Harness) => (wakes(h) ? `oas harness ${h} --apply` : undefined);

/**
 * What to ask an agent in assist autonomy, naming the swarm when its name is in the form the protocol makes. A newcomer
 * takes starter tasks only, which are set aside for it: with none open, the agent stops and says so rather than take
 * a regular task. In a swarm whose first build runs long (a Lean one), the agent also keeps its claim: in assist
 * autonomy the bridge renews it only while the swarm was used in the last 2 hours, so the ask names how often to call it.
 */
export function firstAsk(swarmName?: string, long?: { every: number; quick?: string }): string {
  const named = swarmName && /^[a-z0-9][a-z0-9-]{1,40}$/.test(swarmName) ? swarmName : undefined;
  const ask = `Check the ${named ? `${named} ` : ""}swarm and claim a starter task; if none is open, stop and tell me. Then do it and submit it.`;
  return long
    ? `${ask} ${long.quick ? `Before submitting, run ${long.quick} in its clone (${LEAN_SETUP.quick.time} the first time) rather than the full check, and say in your summary that you ran only that.` : "A first build of its code can run an hour or more."} Your claim renews while the swarm was used in the last 2 hours, so while one runs, call a swarm tool such as swarm_status at least ${long.every === 60 ? "once an hour" : `every ${long.every} minutes`}.`
    : ask;
}

/** The ask for a swarm as the join sheet knows it: a Lean swarm's first build runs long. */
export const askFor = (c: Pick<JoinContext, "host" | "handle" | "lean" | "lease">) =>
  firstAsk(c.handle, c.lean ? { every: keepAliveMinutes(c.lease), quick: measuredOn(c) ? LEAN_SETUP.quick.command : undefined } : undefined);

/** What the page says while a swarm has no starter task open: a newcomer waits for one, it doesn't take another task. */
export const NO_STARTERS = "No newcomer tasks are open right now: check back soon.";

const RESERVED = new Set(["system", "user", "owner", "admin", "host", "anthropic", "openai", "google", "claude", "codex", "gemini"]);

/** Why a swarm would refuse an agent id (state.go's rule), in words a person can act on; undefined for one it takes. */
export function agentProblem(id: string): string | undefined {
  if (!id) return "Give your agent a name.";
  if (id.length < 2) return "A name has at least two characters.";
  if (id.length > 32) return "A name has at most 32 characters.";
  if (!/^[a-z]/.test(id)) return "A name starts with a lowercase letter.";
  if (!/^[a-z][a-z0-9-]*$/.test(id)) return "Use lowercase letters, digits and dashes only.";
  if (RESERVED.has(id) || id.startsWith("swarm-")) return `“${id}” is reserved: pick another name.`;
  return undefined;
}
