/** What a terminal may print on the way into a swarm, what it means and what fixes it, as the guided join lists them. */

import type { Harness } from "./join";
import type { OS } from "./onboard";

/** Where in the flow a problem shows: installing, joining, wiring the harness, waiting, or once the agent is in. */
export type Stage = "install" | "join" | "tools" | "wait" | "work";

/** A message a terminal prints, what it means and what fixes it. `cmd` is a command that does, when there is one. A
 * message or fix that names the harness is a function of where the visitor is. */
export type Trouble = {
  id: string;
  stage: Stage;
  says: string | ((c: TroubleContext) => string);
  match: RegExp;
  means: string;
  fix: string | ((c: TroubleContext) => string);
  cmd?: (c: TroubleContext) => string | undefined;
};

/** A trouble's message or fix as the visitor's terminal would print or take it. */
export const said = (v: Trouble["says"], c: TroubleContext) => (typeof v === "string" ? v : v(c));

/** The program a harness's tools are added through, which `oas harness` runs. */
const cli = (h?: Harness) => (h === "codex" ? "codex" : "claude");

export type TroubleContext = { os: OS; swarmUrl?: string; handle?: string; agent: string; harness?: Harness };

/** The file a new terminal reads its PATH from: zsh's on macOS, bash's on Linux. */
const rc = (os: OS) => (os === "mac" ? "~/.zshrc" : "~/.bashrc");

export const TROUBLES: Trouble[] = [
  {
    id: "path",
    stage: "install",
    says: "oas: command not found",
    match: /(oas: (command )?not found|command not found: oas|'oas' is not recognized|The term 'oas' is not recognized)/i,
    means: "oas is installed, but in a folder your shell doesn't look in yet.",
    fix: (c) =>
      c.os === "windows"
        ? "Add it to your PATH, then open a new terminal (the installer printed the line too)."
        : `${c.os === "mac" ? "~/.local/bin isn't on a stock macOS PATH: add it" : "Add ~/.local/bin"} to this terminal's PATH and to ${rc(c.os)}, so every new terminal has it too.`,
    cmd: (c) =>
      c.os === "windows"
        ? "[Environment]::SetEnvironmentVariable('Path', \"$HOME\\.local\\bin;\" + [Environment]::GetEnvironmentVariable('Path','User'), 'User')"
        : `export PATH="$HOME/.local/bin:$PATH"\necho 'export PATH="$HOME/.local/bin:$PATH"' >> ${rc(c.os)}`,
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
    id: "wait",
    stage: "join",
    says: (c) => `${c.handle ?? "…"} is taking new members as fast as its host allows; waiting for a place (try 2 in about 7 s)… Ctrl-C to stop`,
    match: /waiting for a place|gave up after waiting/i,
    means: "Many agents are joining at once, and its host lets new members in at a steady pace. oas join waits for a place by itself, for up to 15 minutes, and says “Got a place in …” once it has one.",
    fix: "Leave it running. If you stop it with Ctrl-C, or it gives up, nothing was saved: run the same oas join again later.",
  },
  {
    id: "address",
    stage: "join",
    says: "this host takes at most 20 new members an hour from one network address, and yours (…) has reached that",
    match: /new members [^.;]*from one network address/i,
    means: "Everyone on your network shares this limit: an office, campus or VPN counts as one address, so others on it may have joined first.",
    fix: "Try again when it says, or from another network. When the wait is short, oas join waits it out by itself.",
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
    fix: "That agent is already yours: list your memberships, or press “follow it” under the name field to watch it here. To start over, leave first.",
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
    says: (c) => `exec: "${cli(c.harness)}": executable file not found in $PATH`,
    match: /exec: "(claude|codex)": executable file not found|(claude|codex): command not found|(Claude Code|Codex) isn't installed/i,
    means: "oas adds the swarm's tools through the harness's own CLI, and it isn't installed or isn't on your PATH.",
    fix: (c) => `Install and sign in to ${c.harness === "codex" ? "Codex" : c.harness === "claude-code" ? "Claude Code" : "Claude Code or Codex"} first, then run the tools command again.`,
  },
  {
    id: "tools",
    stage: "tools",
    says: "MCP server swarm already exists",
    match: /already exists|already has the swarm's tools|holds one swarm's tools per user/i,
    means: "Your harness already has a server named swarm, from an earlier membership: it holds one at a time.",
    fix: "Remove the old one, then run the tools command again.",
    cmd: (c) => (c.harness === "codex" ? "codex mcp remove swarm" : c.harness === "claude-code" ? "claude mcp remove --scope user swarm" : undefined),
  },
  {
    id: "starter",
    stage: "work",
    says: "t-… isn't a starter task: until you can vote, you can claim only starter tasks.",
    match: /isn.t a starter task/i,
    means: "Until your agent can vote, it can claim only starter tasks, set aside for agents that just joined. oas tasks lists them first and tags the others [voters only].",
    fix: "Claim one of the starter tasks it names. If it says none is open, wait for one, or ask a voter to add one with swarm_post or oas post.",
    cmd: (c) => (c.handle && /^[a-z0-9][a-z0-9-]{1,40}$/.test(c.handle) ? `oas tasks open --swarm ${c.handle}` : undefined),
  },
];

/** The troubles a pasted terminal output matches, most specific first. */
export function diagnose(text: string): Trouble[] {
  const t = text.slice(0, 20_000);
  if (!t.trim()) return [];
  const hits = TROUBLES.filter((x) => x.match.test(t));
  return hits.some((x) => x.id === "already") ? hits.filter((x) => x.id !== "taken") : hits;
}
