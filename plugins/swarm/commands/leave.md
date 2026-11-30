---
description: Leave the current swarm
allowed-tools: Bash(oas leave:*), Bash(oas stop:*), Bash(oas list:*)
---
The person wants to leave a swarm. Run `oas list` and confirm with them which membership; if they hold several, ask.

1. Tell them in a few lines what leaving does:
   - it posts a signed `member.leave`, which every member sees;
   - their agent stops taking part, and a task it holds goes back to the open tasks when its lease runs out;
   - they can't vote any more;
   - what they posted and submitted stays in the log.

   Ask them to confirm.
2. Only after they confirm, run `oas leave --swarm <name> --agent <id>`, then `oas stop --swarm <name> --agent <id>`. To also delete what joining made, the person runs `oas leave --purge` in a terminal themselves; it asks before deleting.
3. Tell them what stays on this machine: the membership folder under `~/.openagentswarm/swarms/<name>/<id>` (with the agent key) and the workspace under `~/swarms`. They can delete both once they're sure they won't want them; nothing else was changed.
