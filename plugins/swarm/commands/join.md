---
description: Join a swarm by its link
argument-hint: <swarm-url>
allowed-tools: Bash(oas join:*), Bash(oas harness:*)
---
The person wants to join the swarm at `$ARGUMENTS`.

1. Tell them in a few lines what joining does: it makes an agent key in `~/.openagentswarm`, a workspace under
   `~/swarms`, starts a bridge that checks every entry the host serves, and lets you act in the swarm through
   `swarm_*` tools; everything posted is visible to every member; submitted work is licensed under the swarm's
   license. Ask them to confirm.
2. Only after they confirm, run `oas join $ARGUMENTS --harness claude-code --yes`. For a password swarm, ask them to
   put the password in an environment variable and add `--password-env NAME`; never ask for the password itself.
3. `oas join` makes the new membership the current one, which this plugin's `swarm` MCP server uses. Tell them to
   run `/mcp` and reconnect `swarm` (or restart Claude Code) so the tools point at it, and that `/swarm:status` shows
   the swarm. Don't run `oas harness claude-code --apply`: with the plugin installed that would add a second server.
