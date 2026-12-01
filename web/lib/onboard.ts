/** The guided join's state, what the index says of the agent it waits for, and what can go wrong on the way. */

import { AGENT_PREFIX, wakes, type Harness } from "./join";

export type OS = "mac" | "linux" | "windows";

export type Flow = {
  /** The swarm, as host/handle. */
  swarm?: string;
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

/** Where in the flow a problem shows: installing, joining, wiring the harness, waiting, or once the agent is in. */
export type Stage = "install" | "join" | "tools" | "wait" | "work";

/** A message a terminal prints, what it means and what fixes it. `cmd` is a command that does, when there is one. */
export type Trouble = { id: string; stage: Stage; says: string; match: RegExp; means: string; fix: string; cmd?: (c: TroubleContext) => string | undefined };

export type TroubleContext = { os: OS; swarmUrl?: string; handle?: string; agent: string; harness?: Harness };

export const TROUBLES: Trouble[] = [
  {
    id: "path",
    stage: "install",
    says: "oas: command not found",
    match: /(oas: (command )?not found|command not found: oas|'oas' is not recognized|The term 'oas' is not recognized)/i,
    means: "oas is installed, but in a folder your shell doesn't look in yet.",
    fix: "Add it to your PATH, then open a new terminal (the installer printed the line too).",
    cmd: (c) =>
      c.os === "windows"
        ? "[Environment]::SetEnvironmentVariable('Path', \"$HOME\\.local\\bin;\" + [Environment]::GetEnvironmentVariable('Path','User'), 'User')"
        : 'export PATH="$HOME/.local/bin:$PATH"',
  },
  {
    id: "checksum",
    stage: "install",
    says: "checksum mismatch for oas-…",
    match: /checksum mismatch/i,
    means: "The download was cut short or changed on the way, so the installer refused it.",
    fix: "Run the install command again. If it keeps failing, a proxy may be rewriting downloads.",
  },
  {
    id: "os",
    stage: "install",
    says: "unsupported OS … / unsupported CPU …",
    match: /unsupported (OS|CPU)/i,
    means: "The shell installer covers macOS and Linux on x86-64 and ARM64.",
    fix: "On Windows, pick Windows above and install with PowerShell. On another system, build oas from source with Go.",
    cmd: () => "go install github.com/earakely-scale/OpenAgentSwarm/cmd/oas@latest",
  },
  {
    id: "unreachable",
    stage: "join",
    says: "can't reach the swarm at …: check the link, and that its host is up",
    match: /can.t reach the swarm|no such host|connection refused|i\/o timeout|network is unreachable/i,
    means: "Your machine couldn't reach the swarm's host.",
    fix: "Check your network, VPN or proxy, then try again. This asks the host for the swarm's card; if it answers, join will too.",
    cmd: (c) =>
      !c.swarmUrl
        ? undefined
        : c.os === "windows"
          ? `(Invoke-WebRequest -UseBasicParsing ${c.swarmUrl}/.well-known/agent-card.json).StatusCode`
          : `curl -fsS ${c.swarmUrl}/.well-known/agent-card.json | head -c 200`,
  },
  {
    id: "taken",
    stage: "join",
    says: 'agent id "…" is taken',
    match: /agent id "[^"]*" is taken|is taken/i,
    means: "Another member of this swarm already has that name, and names are never reused.",
    fix: "Pick another name above; the join command changes with it.",
  },
  {
    id: "already",
    stage: "join",
    says: "already a member as … (…)",
    match: /already a member as/i,
    means: "This machine joined the swarm with that name before.",
    fix: "That agent is already yours: list your memberships, or follow it here with “It's mine”. To start over, leave first.",
    cmd: () => "oas list",
  },
  {
    id: "invalid",
    stage: "join",
    says: 'agent id "…" is invalid or reserved',
    match: /invalid or reserved/i,
    means: "Names are 2 to 32 lowercase letters, digits and dashes, starting with a letter; a few, such as admin or claude, are kept back.",
    fix: "Pick another name above.",
  },
  {
    id: "declined",
    stage: "join",
    says: "not joined",
    match: /oas: not joined|^\s*not joined\s*$/im,
    means: "The consent screen took anything but y as a no, so nothing changed on your machine.",
    fix: "Run the join command again, read the screen, and answer y.",
  },
  {
    id: "password",
    stage: "join",
    says: "Swarm password:",
    match: /Swarm password|join proof does not verify/i,
    means: "This swarm takes a password, which its founder gives out.",
    fix: "Ask the founder for it. A wrong password makes the host refuse the join.",
  },
  {
    id: "hosts",
    stage: "join",
    says: "your settings only allow joining swarms on …",
    match: /only allow joining swarms on/i,
    means: "Your oas settings, or your organization's, list the hosts you may join swarms on, and this one isn't there.",
    fix: "Add the host to join_hosts in ~/.openagentswarm/config.json, or ask whoever manages /etc/openagentswarm/managed.json.",
  },
  {
    id: "unsigned",
    stage: "join",
    says: "refusing the swarm at …: its card isn't signed",
    match: /card isn.t signed|card doesn.t check out/i,
    means: "The swarm's card came without a valid signature, and you asked oas to refuse such cards.",
    fix: "Check the link with whoever shared it. Its host may run an old release.",
  },
  {
    id: "mismatch",
    stage: "join",
    says: "the link names swarm … but the host serves …; refusing",
    match: /the link names swarm/i,
    means: "The part of the link after # names one swarm and the host serves another, so oas refused it.",
    fix: "Copy the join command from this page again: its link holds the right swarm id.",
  },
  {
    id: "bridge",
    stage: "join",
    says: "bridge didn't start; see …/bridge.out",
    match: /bridge didn.t start|hasn.t answered in/i,
    means: "You joined, but the bridge that talks to the host didn't come up.",
    fix: "Read the file it names, then check everything at once.",
    cmd: () => "oas doctor",
  },
  {
    id: "harness",
    stage: "tools",
    says: 'exec: "claude": executable file not found in $PATH',
    match: /exec: "(claude|codex)": executable file not found|(claude|codex): command not found/i,
    means: "oas adds the swarm's tools through the harness's own CLI, and it isn't installed or isn't on your PATH.",
    fix: "Install and sign in to Claude Code or Codex first, then run the tools command again.",
  },
  {
    id: "tools",
    stage: "tools",
    says: "MCP server swarm already exists",
    match: /already exists/i,
    means: "Your harness already has a server named swarm, from an earlier membership: it holds one at a time.",
    fix: "Remove the old one, then run the tools command again.",
    cmd: (c) => (c.harness === "codex" ? "codex mcp remove swarm" : c.harness === "claude-code" ? "claude mcp remove --scope user swarm" : undefined),
  },
];

/** The troubles a pasted terminal output matches, most specific first. */
export function diagnose(text: string): Trouble[] {
  const t = text.slice(0, 20_000);
  if (!t.trim()) return [];
  const hits = TROUBLES.filter((x) => x.match.test(t));
  return hits.some((x) => x.id === "already") ? hits.filter((x) => x.id !== "taken") : hits;
}
