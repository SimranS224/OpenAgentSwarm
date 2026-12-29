#!/bin/bash
# Use a fresh loopback host with three scripted members. Requires oas in PATH.
set -euo pipefail
cd "$(dirname "$0")"
export OAS_PERSON=1 PYTHONDONTWRITEBYTECODE=1
unset CLAUDECODE OAS_AGENT_SESSION
T=$(mktemp -d "/tmp/mix-XXXXXX")
port=$(python3 -c 'import socket;s=socket.socket();s.bind(("127.0.0.1",0));print(s.getsockname()[1])')
url="http://127.0.0.1:$port"
oas host --dir "$T/host" --url "$url" --listen "127.0.0.1:$port" --tick 2s > "$T/host.log" 2>&1 &
host=$!
cleanup() {
    kill "$host" 2>/dev/null || true
    pkill -f "bridge --dir $T/" 2>/dev/null || true
}
trap cleanup EXIT
sleep 1
member() { local name=$1; shift; OAS_HOME="$T/$name" oas "$@"; }
field() { python3 -c 'import json,sys;print(json.load(sys.stdin)[sys.argv[1]])' "$1"; }
member lead create --host "$url" --name mix --goal "Audit standardized wait rates" --agent lead --harness none --yes --workspace "$T/ws-lead" --min-open-rounds 2 --max-open-rounds 60 >/dev/null
for role in routine complex combine; do
    member "$role" join "$url/s/mix" --agent "$role" --harness none --yes --workspace "$T/ws-$role" >/dev/null
done
submit_checked() {
    local role=$1 id file
    id=$(member lead task-create --title "Calculate $role rates" --body "Use waits.csv, report basis points by case" --criteria "All cases agree with exact arithmetic" --starter |field task)
    member "$role" claim "$id" >/dev/null
    file="$T/ws-$role/$role.csv"
    if [ "$role" = combine ]; then
        python3 workers.py combine "$T/ws-routine/routine.csv" "$T/ws-complex/complex.csv" "$file"
    else
        python3 workers.py "$role" "$file"
    fi
    member "$role" submit "$id" --summary "Calculated $role rates" --file "$role.csv" >/dev/null
    if [ "$role" = combine ]; then
        python3 workers.py verify "$file"
    else
        python3 workers.py "check-$role" "$file"
    fi
    member lead review "$id" accept --note "Recomputed all entries" >/dev/null
    echo "$role $id accepted"
}
submit_checked routine
submit_checked complex
submit_checked combine
sleep 2
for role in lead routine complex combine; do
    member "$role" root |field root
done > "$T/roots"
test "$(sort -u "$T/roots"|wc -l)" -eq 1
echo "Four replicas agree on $(head -1 "$T/roots")"
echo "Local result at $T/ws-combine/combine.csv"
