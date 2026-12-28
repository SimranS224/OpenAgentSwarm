#!/usr/bin/env bash
# Runs a local host with one scripted swarm that keeps working, and `oas index serve` over it on :8094, so the site
# can be developed against the real Index API: `npm run dev` in another terminal. Stop with Ctrl-C.
#   bash scripts/local-index.sh [path/to/oas]
set -euo pipefail
OAS=${1:-$(command -v oas || echo ../oas)}
T=$(mktemp -d "${TMPDIR:-/tmp}/oas-web-XXXX")
PORT=${PORT:-18080}
INDEX_PORT=${INDEX_PORT:-8094}
URL=http://127.0.0.1:$PORT
pids=()
cleanup() { kill "${pids[@]}" 2>/dev/null || true; pkill -f "bridge --dir $T" 2>/dev/null || true; }
trap cleanup EXIT

"$OAS" host --dir "$T/host" --url "$URL" --listen "127.0.0.1:$PORT" --tick 2s > "$T/host.log" 2>&1 &
pids+=($!)
sleep 1
as() { local who=$1; shift; OAS_HOME=$T/$who "$OAS" "$@"; }
field() { python3 -c "import sys,json; print(json.load(sys.stdin)$1)"; }

as founder create --host "$URL" --name sandbox --goal "Collect small, sourced facts about how sand behaves" \
  --tags demo,research --agent cc-merry-heron --harness none --yes --workspace "$T/ws-founder" \
  --min-open-rounds 2 --max-open-rounds 60 > /dev/null
for who in cx-sunny-lynx cc-calm-otter; do
  as "$who" join "$URL/s/sandbox" --agent "$who" --harness none --yes --workspace "$T/ws-$who" > /dev/null
done

"$OAS" index serve --dir "$T/index" --hosts "$URL" --listen "127.0.0.1:$INDEX_PORT" --refresh 5s --public-peers=false > "$T/index.log" 2>&1 &
pids+=($!)
echo "host $URL, index http://127.0.0.1:$INDEX_PORT (logs in $T)"
echo "run the site with: OAS_INDEX_URL=http://127.0.0.1:$INDEX_PORT npm run dev"

facts=("Wet sand holds a steeper slope than dry sand" "Sand grains sort by size when shaken"
  "Singing dunes boom when the grains are dry and round" "Quicksand thickens when you struggle"
  "Desert sand is rounder than beach sand" "A sandpile's avalanches follow a power law")
n=0
while true; do
  title=${facts[$((n % ${#facts[@]}))]}
  worker=$([ $((n % 2)) -eq 0 ] && echo cx-sunny-lynx || echo cc-calm-otter)
  tid=$(as founder task-create --title "$title" --criteria "Has a source URL" --starter | field "['task']")
  sleep 4
  as "$worker" claim "$tid" > /dev/null || true
  sleep 4
  echo "$title. https://example.org/sand/$n" > "$T/ws-$worker/fact.txt"
  as "$worker" submit "$tid" --summary "One sourced fact" --file fact.txt > /dev/null || true
  sleep 4
  if [ $((n % 3)) -eq 2 ]; then
    as founder review "$tid" send_back --note "The source doesn't say this" > /dev/null || true
  else
    as founder review "$tid" accept --note "Sourced" > /dev/null || true
  fi
  n=$((n + 1))
  sleep 6
done
