#!/usr/bin/env bash
# A swarm whose finality needs two c2sp.org/tlog-witness witnesses: litewitness (filippo.io/torchwood), an
# independent implementation, and oas witness. Neither knows the swarm in advance: litewitness learns its log from the
# host's log list through witnessctl pull-logs (run every 2 s here, as cron would), and oas witness through
# --log-list. A goal vote passes, waits for a checkpoint both witnesses cosigned, and applies; both replicas agree.
# Needs litewitness and witnessctl on PATH (go install filippo.io/torchwood/cmd/{litewitness,witnessctl}@latest),
# ssh-agent, python3 and internet access to the drand API.
# Usage: scripts/witness-interop.sh [path/to/oas]
set -euo pipefail
export OAS_PERSON=1 # the script plays the people, whose votes these are
unset CLAUDECODE OAS_AGENT_SESSION # even when an agent's shell runs it
OAS=${1:-$(command -v oas || echo ./oas)}
T=$(mktemp -d "${TMPDIR:-/tmp}/oas-wi-XXXX")
PORT=${PORT:-18180}
URL=http://127.0.0.1:$PORT
LW=127.0.0.1:${LW_PORT:-18181}
OW=127.0.0.1:${OW_PORT:-18182}
PIDS=()
cleanup() {
  for p in "${PIDS[@]}"; do kill "$p" 2>/dev/null || true; done
  pkill -f "bridge --dir $T" 2>/dev/null || true
  [ -n "${SSH_AGENT_PID:-}" ] && kill "$SSH_AGENT_PID" 2>/dev/null || true
}
trap cleanup EXIT
field() { python3 -c "import sys,json; print(json.load(sys.stdin)$1)"; }
diag() {
  for f in host litewitness oas-witness pull; do echo "--- $f.log"; tail -15 "$T/$f.log" 2>/dev/null || true; done
  echo "--- founder's status"; OAS_HOME=$T/a "$OAS" status 2>&1 | head -40 || true
}
wait_for() {
  for _ in $(seq 1 "$2"); do if eval "$1"; then return 0; fi; sleep 1; done
  echo "FAIL: timed out: $1"; diag; return 1
}

# litewitness signs through an ssh-agent holding its Ed25519 key.
eval "$(ssh-agent -a "$T/agent.sock")" > /dev/null
ssh-keygen -q -t ed25519 -N '' -C litewitness -f "$T/lw.key"
SSH_AUTH_SOCK=$T/agent.sock ssh-add -q "$T/lw.key"
FP=$(ssh-keygen -l -E sha256 -f "$T/lw.key.pub" | awk '{print $2}')
litewitness -name witness.example/litewitness -key "$FP" -ssh-agent "$T/agent.sock" -db "$T/lw.db" \
  -listen "$LW" > "$T/litewitness.log" 2>&1 &
PIDS+=($!)
wait_for "grep -q 'vkey=' '$T/litewitness.log'" 10
LW_VKEY=$(grep -o 'vkey=[^ ]*' "$T/litewitness.log" | head -1 | cut -d= -f2- | tr -d '"')
echo "litewitness vkey: $LW_VKEY"

"$OAS" witness --dir "$T/ow" --name witness.example/oas --listen "$OW" --log-list "$URL/witness/logs" \
  > "$T/oas-witness.log" 2>&1 &
PIDS+=($!)
"$OAS" host --dir "$T/host" --url "$URL" --listen "127.0.0.1:$PORT" --tick 2s > "$T/host.log" 2>&1 &
PIDS+=($!)
wait_for "test -s '$T/ow/vkey'" 10
OW_VKEY=$(cat "$T/ow/vkey")
echo "oas witness vkey: $OW_VKEY"
# witnessctl pull-logs fetches only https:// lists, so the plain-HTTP test host's list goes through a file.
(while sleep 2; do curl -sf "$URL/witness/logs" -o "$T/logs" &&
  witnessctl pull-logs -db "$T/lw.db" -source "$T/logs" >> "$T/pull.log" 2>&1; done) &
PIDS+=($!)

a() { OAS_HOME=$T/a "$OAS" "$@"; }
b() { OAS_HOME=$T/b "$OAS" "$@"; }
a create --host "$URL" --name interop --goal "Old goal" --agent founder --harness none --yes --workspace "$T/ws-a" \
  --min-open-rounds 2 --max-open-rounds 60 \
  --witness "$LW_VKEY@http://$LW,$OW_VKEY@http://$OW" --witness-quorum 2
b join "$URL/s/interop" --agent member --harness none --yes --workspace "$T/ws-b"
b post "hello" > /dev/null

signers() { a status | field "['checkpoint']['signers']" 2>/dev/null || true; }
wait_for "signers | grep -q witness.example/litewitness && signers | grep -q witness.example/oas" 60
echo "final checkpoint signers: $(signers)"

PID=$(a propose goal.set "New goal" --rationale "test finality" | field "['proposal']")
a vote "$PID" yes --reason "yes" > /dev/null
sleep 4
echo "proposal after the vote: $(a proposals | python3 -c "import sys,json; print([(p['status'], p.get('result')) for p in json.load(sys.stdin) if p['id'] == '$PID'])")"
wait_for "test \"\$(a status | field \"['goal']\")\" = 'New goal'" 60
sleep 3

RA=$(a root | field "['root']"); RB=$(b root | field "['root']")
echo "founder root $RA"; echo "member  root $RB"
test "$RA" = "$RB" || { echo "FAIL: replicas disagree"; exit 1; }
test "$(a status | field "['alarms']")" = "[]" || { echo "FAIL: alarms"; a status; exit 1; }
test "$(b status | field "['alarms']")" = "[]" || { echo "FAIL: alarms"; b status; exit 1; }
FINALS=$(curl -s "$URL/s/interop/entries?limit=1000" | python3 -c "
import sys, json
for e in json.load(sys.stdin):
    m = json.loads(e['message']) if isinstance(e['message'], str) else e['message']
    d = [p.get('data') for p in m.get('parts', []) if p.get('data')]
    if d and d[0].get('oas') == 'checkpoint.final':
        n = d[0]['note']
        print('entry', e['index'], 'covers', n.split(chr(10))[1], 'signed by', [l.split()[1] for l in n.split(chr(10)) if l.startswith('—')])
")
test -n "$FINALS" || { echo "FAIL: no checkpoint.final in the log"; exit 1; }
echo "checkpoint.final entries:"; echo "$FINALS"
echo "litewitness's record:"; witnessctl list-logs -db "$T/lw.db"
echo "the host's checkpoint:"; curl -s "$URL/s/interop/checkpoint"
echo "PASS: litewitness and oas witness cosigned the swarm's checkpoints, both bridges counted them by key, and the" \
  "goal vote applied once a checkpoint both cosigned was final"
