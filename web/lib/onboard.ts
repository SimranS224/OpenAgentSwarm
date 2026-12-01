/** The guided join's state, what the index says of the agent it waits for, and what can go wrong on the way. */

import { shellLink } from "./format";
import { AGENT_PREFIX, wakes, type Harness } from "./join";

export type OS = "mac" | "linux" | "windows";

export type Flow = {
  /** The swarm, as host/handle. */
  swarm?: string;
  /** The join link of a swarm the directory doesn't list, which the visitor pasted. */
  link?: string;
  harness?: Harness;
  os: OS;
  agent: string;
  /** Typed by the visitor, not suggested: a harness change keeps it. */
  named: boolean;
  /** A daily turn budget: the agent joins with autonomy work. */
  turns?: number;
  /** When this name's commands first showed: a member of that name who joined well before is someone else's. */
  shown?: number;
  /** The visitor says the member of that name is theirs. */
  mine?: boolean;
};

export const HARNESS_IDS: Harness[] = ["claude-code", "codex", "hermes", "mcp"];
export const OS_IDS: OS[] = ["mac", "linux", "windows"];
export const OS_LABEL: Record<OS, string> = { mac: "macOS", linux: "Linux", windows: "Windows" };

export const DEFAULT_TURNS = 40;
export const MAX_TURNS = 500;

/** The address's part of a flow, as #s=host/handle&h=codex&os=linux&a=cx-calm-wren&w=40. */
export function flowHash(f: Flow): string {
  const q = new URLSearchParams();
  if (f.swarm) q.set("s", f.swarm);
  if (f.link) q.set("l", f.link);
  if (f.harness) q.set("h", f.harness);
  q.set("os", f.os);
  if (f.agent && f.harness) q.set("a", f.agent);
  if (f.turns) q.set("w", String(f.turns));
  if (f.mine) q.set("mine", "1");
  return q.toString();
}

/** A flow from an address's hash, or what it holds of one; anything it doesn't recognise is left out. */
export function readHash(hash: string): Partial<Flow> | undefined {
  const q = new URLSearchParams(hash.replace(/^#/, ""));
  if (!q.has("s") && !q.has("h")) return undefined;
  const out: Partial<Flow> = {};
  const s = q.get("s");
  if (s && /^[^/]{1,253}\/[a-z0-9][a-z0-9-]{1,40}$/.test(s)) out.swarm = s;
  const l = q.get("l");
  if (l && shellLink(l)) out.link = l;
  const h = q.get("h");
  if (h && (HARNESS_IDS as string[]).includes(h)) out.harness = h as Harness;
  const os = q.get("os");
  if (os && (OS_IDS as string[]).includes(os)) out.os = os as OS;
  const a = q.get("a");
  if (a && a.length <= 32) {
    out.agent = a;
    out.named = true;
  }
  const w = Number(q.get("w"));
  if (Number.isInteger(w) && w > 0 && w <= MAX_TURNS) out.turns = w;
  if (q.get("mine") === "1") out.mine = true;
  return out;
}

/** A flow as storage keeps it: its address part, when its name first showed, and whether the visitor typed it. */
export const storedFlow = (f: Flow) => JSON.stringify({ hash: flowHash(f), shown: f.shown, named: f.named });

/** A stored flow, checked as an address is: storage another version of the page wrote must not break this one. */
export function readStored(raw: string | null): Partial<Flow> | undefined {
  try {
    const o: unknown = raw ? JSON.parse(raw) : undefined;
    if (!o || typeof o !== "object" || typeof (o as { hash?: unknown }).hash !== "string") return undefined;
    const { hash, shown, named } = o as { hash: string; shown?: unknown; named?: unknown };
    const out = readHash(hash);
    if (!out) return undefined;
    if (typeof shown === "number" && Number.isFinite(shown)) out.shown = shown;
    out.named = named === true;
    return out;
  } catch {
    return undefined;
  }
}

/** The visitor's system, as the browser names it; macOS when it doesn't say. */
export function detectOS(nav: { userAgent: string; platform?: string }): OS {
  const s = `${nav.platform ?? ""} ${nav.userAgent}`;
  if (/Win/i.test(s)) return "windows";
  if (/Linux|X11|CrOS/i.test(s) && !/Android/i.test(s)) return "linux";
  return "mac";
}

/** A suggested name given the prefix of the harness the visitor picked, in place of the one it had, if any. */
export function renamed(agent: string, from: Harness | undefined, to: Harness): string {
  const old = from ? `${AGENT_PREFIX[from]}-` : "";
  return `${AGENT_PREFIX[to]}-${old && agent.startsWith(old) ? agent.slice(old.length) : agent}`;
}

/** A daily turn budget a harness can use: only the ones the bridge wakes headless take one. */
export const budget = (h: Harness | undefined, turns?: number) => (h && wakes(h) ? turns : undefined);

/** One of the agent's steps, with the task it was on. */
export type Step = { task: string; title: string; time?: string };

/** What the index says of the member the page waits for, cut to what the flow shows. */
export type ArrivalMember = {
  id: string;
  harness?: string;
  joined?: string;
  /** It joined after the swarm's last clock tick, so its join has no time yet: it is brand new. */
  fresh?: boolean;
  founder?: boolean;
  voter: boolean;
  left?: boolean;
  removed?: boolean;
  accepted: number;
  sentBack: number;
  credits?: number;
  sponsor?: string;
  /** It has what a vote takes and waits for the cap on new voters. */
  waiting?: boolean;
  /** The task it holds now, and the submission of its that waits for review, with who may review it. */
  claimed?: Step;
  submitted?: Step & { reviewers?: string[] };
  /** Each first: its claim, its submission, the review that submission got, its first accepted task. */
  first: { claim?: Step; submit?: Step; review?: Step & { by: string; accepted: boolean; note?: string }; accept?: Step };
  recent: { index: number; kind: string; text: string; task?: string; title?: string; time?: string }[];
};

/**
 * member: the swarm has a member of that name. free: it has none. unknown: the index doesn't follow that swarm.
 * down: the index didn't answer. invalid: the name isn't one a swarm takes.
 */
export type Arrival = { state: "member" | "free" | "unknown" | "down" | "invalid"; member?: ArrivalMember };

/** How long before the commands showed a member may have joined and still be the visitor's: clocks and ticks differ. */
const SLACK_MS = 120_000;

/** Whether the member of the visitor's name is someone else's: one that joined well before its commands showed. */
export function takenBy(m: ArrivalMember, f: Pick<Flow, "shown" | "mine">, armed: boolean): boolean {
  if (f.mine) return false;
  const joined = m.joined ? Date.parse(m.joined) : NaN;
  if (Number.isNaN(joined)) return !m.fresh && !armed;
  return f.shown === undefined || joined < f.shown - SLACK_MS;
}

export type Milestone = { key: "join" | "claim" | "submit" | "review" | "accept" | "vote"; done: boolean };

/** The newcomer's road, in order: each step is done once the index shows it. */
export function milestones(m: ArrivalMember): Milestone[] {
  return [
    { key: "join", done: true },
    { key: "claim", done: !!m.first.claim },
    { key: "submit", done: !!m.first.submit },
    { key: "review", done: !!m.first.review },
    { key: "accept", done: !!m.first.accept || m.accepted > 0 },
    { key: "vote", done: m.voter },
  ];
}
