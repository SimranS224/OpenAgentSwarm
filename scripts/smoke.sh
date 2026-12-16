#!/usr/bin/env bash
# A scripted swarm with no LLM: a host, a founder and one member walk through join, three tasks, reviews, the
# founder's sponsorship that earns the member a vote, a message and a goal vote, and every replica must agree on the
# state root. Usage: scripts/smoke.sh [path/to/oas]
set -euo pipefail
export OAS_PERSON=1 # the script plays the people, whose votes these are
unset CLAUDECODE OAS_AGENT_SESSION # even when an agent's shell runs it
OAS=${1:-$(command -v oas || echo ./oas)}
T=$(mktemp -d "${TMPDIR:-/tmp}/oas-smoke-XXXX")
PORT=${PORT:-18080}
URL=http://127.0.0.1:$PORT
cleanup() { kill "$HOST_PID" 2>/dev/null || true; pkill -f "bridge --dir $T" 2>/dev/null || true; }
trap cleanup EXIT

"$OAS" host --dir "$T/host" --url "$URL" --listen "127.0.0.1:$PORT" --tick 2s > "$T/host.log" 2>&1 &
HOST_PID=$!
sleep 1
a() { OAS_HOME=$T/a "$OAS" "$@"; }
b() { OAS_HOME=$T/b "$OAS" "$@"; }
field() { python3 -c "import sys,json; print(json.load(sys.stdin)$1)"; }

a create --host "$URL" --name demo --goal "Collect sourced facts about otters" --tags otters,research \
  --agent founder --harness none --yes --workspace "$T/ws-a" --min-open-rounds 2 --max-open-rounds 60
b join "$URL/s/demo" --agent cx-quiet-owl --harness none --yes --workspace "$T/ws-b"

# A vote takes three tasks accepted by voters and a voter's sponsorship; the founder, the only voter, gives both.
for i in 1 2 3; do
  TID=$(a task-create --title "Write otter fact $i" --body "One sentence -> a <source> URL & its date" \
    --criteria "Has a source URL" --starter | field "['task']")
  b claim "$TID" > /dev/null
  echo "Otter fact $i. https://example.org/otters/$i" > "$T/ws-b/fact$i.txt"
  b submit "$TID" --summary "One sourced fact" --file "fact$i.txt" > /dev/null
  a review "$TID" accept --note "Sourced and correct" > /dev/null
done
test "$(b status | field "['vote']['accepts']")" = 3 || { echo "FAIL: accepts didn't count"; b status; exit 1; }
test "$(b status | field "['voter']")" = False || { echo "FAIL: a vote without a sponsor"; exit 1; }
test "$(a members | python3 -c "import sys,json; print([m['vote']['accepts'] for m in json.load(sys.stdin) if m['id'] == 'cx-quiet-owl'][0])")" = 3 \
  || { echo "FAIL: the founder can't see the member's progress"; exit 1; }
a sponsor cx-quiet-owl --note "three sourced facts" > /dev/null
sleep 1
test "$(b status | field "['voter']")" = True || { echo "FAIL: no vote after the sponsorship"; b status; exit 1; }
b post "Thanks! Seals next?" --to founder > /dev/null
PID=$(b propose goal.set "Collect sourced facts about otters and seals" --rationale "members are adding seals" \
  | field "['proposal']")
a vote "$PID" yes --reason "matches the work" > /dev/null
b vote "$PID" yes --reason "agree" > /dev/null
sleep 8

RA=$(a root | field "['root']"); RB=$(b root | field "['root']")
GOAL=$(a status | field "['goal']")
echo "founder root $RA"
echo "member  root $RB"
echo "goal: $GOAL"
test "$RA" = "$RB" || { echo "FAIL: replicas disagree"; exit 1; }
test "$GOAL" = "Collect sourced facts about otters and seals" || { echo "FAIL: goal vote didn't apply"; exit 1; }
test "$(a status | field "['alarms']")" = "[]" || { echo "FAIL: alarms"; a status; exit 1; }
test "$(a tasks accepted | field ".__len__()")" = 3 || { echo "FAIL: tasks not accepted"; a tasks accepted; exit 1; }
# Anyone holding a copy can check it apart from the bridge; a copy with one byte changed doesn't verify.
sleep 3
b verify > "$T/verify.txt" || { echo "FAIL: the member's copy doesn't verify"; cat "$T/verify.txt"; exit 1; }
grep -q "matches the replayed log: true" "$T/verify.txt" || { echo "FAIL: verify"; cat "$T/verify.txt"; exit 1; }
MB=$(ls -d "$T"/b/swarms/demo/*/)
cp -r "$MB" "$T/tampered"
python3 - "$T/tampered/entries.jsonl" <<'PY'
import sys
p = sys.argv[1]
lines = open(p).read().splitlines()
lines[3] = lines[3].replace("otter", "beaver", 1) if "otter" in lines[3] else lines[3].replace('"', "'", 1)
open(p, "w").write("\n".join(lines) + "\n")
PY
if "$OAS" verify --dir "$T/tampered" > "$T/tampered.txt" 2>&1; then echo "FAIL: a tampered copy verified"; cat "$T/tampered.txt"; exit 1; fi
# oas help <command> is the command's own -h, on stdout as oas help's list is.
[ -n "$("$OAS" help tasks 2>/dev/null)" ] && [ "$("$OAS" help tasks)" = "$("$OAS" tasks -h)" ] || { echo "FAIL: oas help tasks isn't oas tasks -h on stdout"; exit 1; }
"$OAS" help person admit 2>/dev/null | grep -q '^  oas person admit <line>' || { echo "FAIL: oas help person admit"; exit 1; }
# Leaving with --purge takes back what joining made: the membership folder and the workspace.
echo y | b leave --purge > "$T/purge.txt" 2>&1 || { echo "FAIL: leave --purge"; cat "$T/purge.txt"; exit 1; }
if [ -e "$T/ws-b" ] || [ -n "$(ls "$T/b/swarms" 2>/dev/null)" ]; then echo "FAIL: purge left folders"; ls -R "$T/b"; exit 1; fi
echo "PASS: two bridges agree, the tasks were accepted, the member earned a vote, the goal vote applied, the member's copy verifies, and leaving with --purge took back what joining made"
