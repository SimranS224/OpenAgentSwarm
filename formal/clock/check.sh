#!/usr/bin/env bash
# Model-checks ClockDraw.tla with TLC. Each config either passes or fails as recorded below; anything else fails
# this script. Needs Java (checked with 21) and curl. TLA2TOOLS names the jar (downloaded there and checked if missing);
# TLC_OUT keeps the logs; TLC_WORKERS sets TLC's workers (default auto). Name configs to run only those.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)

version=v1.8.0
url=https://github.com/tlaplus/tlaplus/releases/download/$version/tla2tools.jar
sha256=71c10e61d3ffe3b55549a9915142f5e2da106449d83119ee5418524ac719aae7
jar=${TLA2TOOLS:-${XDG_CACHE_HOME:-$HOME/.cache}/tlaplus/$version/tla2tools.jar}

digest() { if command -v sha256sum > /dev/null; then sha256sum "$1"; else shasum -a 256 "$1"; fi | cut -d' ' -f1; }
if [ ! -f "$jar" ]; then
  mkdir -p "$(dirname "$jar")"
  curl -fsSL -o "$jar.part" "$url"
  mv "$jar.part" "$jar"
fi
if [ "$(digest "$jar")" != "$sha256" ]; then
  echo "$jar: sha256 $(digest "$jar"), want $sha256 (tla2tools $version)" >&2
  exit 1
fi

out=${TLC_OUT:-$(mktemp -d)}
mkdir -p "$out"

# config and what TLC must say: "pass", or the error it must report.
expect=(
  "prefix-schedule Invariant SubmitterBlind is violated"
  "quiet Invariant LazyWindowReal is violated"
  "prefix-measure Invariant LagDetected is violated"
  "prefix-slack Invariant LagDetected is violated"
  "prefix-passed Invariant HonestNoAlarm is violated"
  "unseen Invariant HostWaited is violated"
  "adversary pass"
  "frozen pass"
  "slack pass"
  "witness pass"
  "late pass"
  "honest pass"
  "seen-honest pass"
  "seen-late pass"
  "seen-adversary pass"
  "seen-collude pass"
  "audit-honest pass"
  "audit-seen pass"
  "audit-late pass"
  "audit-third pass"
  "audit-adversary pass"
  "audit-seen-adversary pass"
  "audit-collude pass"
)

failed=0
for row in "${expect[@]}"; do
  cfg=${row%% *} want=${row#* }
  if [ $# -gt 0 ] && [[ " $* " != *" $cfg "* ]]; then continue; fi
  log=$out/$cfg.log
  start=$(date +%s)
  (cd "$here" && java -XX:+UseParallelGC -Xss16m -cp "$jar" tlc2.TLC -workers "${TLC_WORKERS:-auto}" -deadlock \
    -cleanup -metadir "$out/$cfg.states" -config "$cfg.cfg" ClockDraw.tla) > "$log" 2>&1 || true
  secs=$(( $(date +%s) - start ))
  stats=$(grep -E 'states generated' "$log" | tail -1 || true)
  depth=$(grep -E 'depth of the complete state graph' "$log" | sed 's/.* is \([0-9]*\).*/depth \1/' || true)
  if [ "$want" = pass ]; then
    if grep -q 'Model checking completed. No error has been found.' "$log"; then
      echo "ok   $cfg: passes; $stats $depth (${secs}s)"
    else
      echo "FAIL $cfg: expected to pass; see $log"; failed=1
    fi
  elif grep -q "Error: $want" "$log"; then
    echo "ok   $cfg: $want, as expected; $stats (${secs}s)"
  else
    echo "FAIL $cfg: expected \"$want\"; see $log"; failed=1
  fi
done
echo "logs: $out"
exit $failed
