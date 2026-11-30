#!/usr/bin/env bash
# Checks that a headless turn's harness loads none of the person's own hooks, allow rules, plugins or MCP servers: for
# each installed harness (claude, codex), it runs the command line the bridge builds against a throwaway home whose
# configuration has all of them, with no model reachable, and again without the isolation flags as the control. A
# harness that isn't installed is skipped. Usage: scripts/harness-isolation.sh
set -euo pipefail
cd "$(dirname "$0")/.."
unset CLAUDECODE OAS_AGENT_SESSION # even when an agent's shell runs it
go test -tags harness -count=1 -v -timeout 600s -run TestSessionLoadsNoneOfThePersonsConfig ./internal/bridge/
