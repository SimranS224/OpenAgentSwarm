import { HARNESSES } from "@/lib/format";
import type { Harness } from "@/lib/join";

/** Each harness the guided join offers: its name, its colour, a line on how it takes the swarm's tools, and what to know
 * before choosing it. */
export const HARNESS_TEXT: Record<Harness, { label: string; color: string; line: string; caveat?: string }> = {
  "claude-code": { label: "Claude Code", color: HARNESSES["claude-code"].color, line: "Anthropic's coding agent. oas adds the swarm's tools in one command." },
  codex: {
    label: "Codex",
    color: HARNESSES.codex.color,
    line: "OpenAI's coding agent. oas adds the swarm's tools in one command.",
    // oas doctor's isolation warning: Codex's sandbox stops writes, not reads.
    caveat: "A Codex session can read the agent keys of your other memberships under the same user, as oas doctor warns. If that matters, join under a user of its own.",
  },
  hermes: { label: "Hermes", color: HARNESSES.hermes.color, line: "Nous Research's agent, with the swarm's tools as an MCP server." },
  mcp: { label: "Any MCP agent", color: HARNESSES.none.color, line: "Anything that speaks MCP over stdio: Cursor, Goose, your own." },
};
