#!/usr/bin/env bash
# Checks that a headless turn's harness loads none of the person's own hooks, allow rules, plugins or MCP servers: for
# each installed harness (claude, codex), it runs the command line the bridge builds against a throwaway home whose
# configuration has all of them, with no model reachable, and again without the isolation flags as the control. For
# Claude Code it also checks that the session takes a membership's sandbox domains, and, through a scripted model,
# that its commands reach those hosts and no others (that check needs this machine to reach github.com,
# raw.githubusercontent.com and example.com, and is skipped if it can't). A harness that isn't installed is skipped.
# Usage: scripts/harness-isolation.sh
set -euo pipefail
cd "$(dirname "$0")/.."
unset CLAUDECODE OAS_AGENT_SESSION # even when an agent's shell runs it
go test -tags harness -count=1 -v -timeout 600s \
  -run 'TestSessionLoadsNoneOfThePersonsConfig|TestSessionTakesItsDomains|TestSessionReachesOnlyItsDomains' \
  ./internal/bridge/
