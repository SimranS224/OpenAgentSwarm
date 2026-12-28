#!/usr/bin/env bash
# Model-checks Governance.tla (rules 4) and Rules7.tla (rules 7's governance) with TLC. Each config either passes or
# fails as recorded below; anything else fails this script. Needs Java (checked with 21) and curl. TLA2TOOLS names the
# jar (downloaded there and checked if missing); TLC_OUT keeps the logs; TLC_WORKERS sets TLC's workers (default auto).
# Name configs to run only those; the configs in deep run only when named.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)

# v1.7.4, a release: v1.8.0 is a pre-release GitHub rebuilds, so its jar's digest moves.
version=v1.7.4
url=https://github.com/tlaplus/tlaplus/releases/download/$version/tla2tools.jar
sha256=936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88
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
  "prefix-strike Invariant ElectorateFixed is violated"
  "prefix-move Invariant NoConflict is violated"
  "prefix-release Invariant PassedReleasable is violated"
  "prefix-sponsor Invariant GrantHonored is violated"
  "reach-strike Invariant NoStrikeThenVote is violated"
  "reach-reconfirm Invariant NoReconfirm is violated"
  "reach-activate Invariant NoActivation is violated"
  "reach-lapse Invariant NoLapse is violated"
  "reach-restore Invariant NoRevertRestore is violated"
  "reach-sponsor Invariant NoDelegateSponsor is violated"
  "remove-lazy pass"
  "remove-lazy-final pass"
  "moves pass"
  "unwitness pass"
  "grant-revoke pass"
  "grant-revoke-final pass"
  "revoke-update pass"
  "upgrade pass"
  "reconfirm pass"
  "electorate pass"
  "custodial pass"
  "tenure pass"
  "r7-small pass"
  "r7-small-work pass"
  "r7-small-juror pass"
  "r7-open pass"
  "r7-open-work pass"
  "r7-open-away pass"
  "r7-open-hold pass"
  "r7-open-bench pass"
  "r7-research pass"
  "r7-research-work pass"
  "r7-live pass"
  "r7-live-work pass"
  "r7-live-leave pass"
  "r7-live-silent Temporal property OffenderRemovedT was violated"
  "r7-small-over Invariant NoPurge is violated"
  "r7-small-juror-shield Invariant NoShield is violated"
  "r7-small-direct Action property RetractOnlyByCase is violated"
  "r7-open-over Invariant NoPurge is violated"
  "r7-open-absent Invariant NoPurge is violated"
  "r7-research-hold Invariant HoldByJurorsOnly is violated"
  "r7-research-panel Invariant RefileCapped is violated"
  "r7-prefix-bench Invariant NoShield is violated"
  "r7-prefix-bench-purge Invariant NoPurge is violated"
  "r7-prefix-juror-hold Invariant NoPurge is violated"
  "r7-prefix-juror-hold-small Invariant OffenderRemoved is violated"
  "r7-reach-hold Invariant NoHold is violated"
  "r7-reach-hold-dismissed Invariant NoHoldDismissed is violated"
  "r7-reach-repair Invariant NoRepair is violated"
  "r7-reach-repair-research Invariant NoRepair is violated"
  "r7-reach-reset Invariant NoFairReset is violated"
  "r7-reach-refused Invariant NoRefused is violated"
  "r7-reach-refiler Invariant NoOtherRefiler is violated"
  "r7-reach-short Invariant NoFallback is violated"
)

# Configs that take 20 minutes or more on 16 cores, run only when named.
deep=" r7-open r7-open-hold "
# The r7 configs check Rules7.tla; the rest Governance.tla.
spec() {
  case $1 in
    r7-*) echo Rules7.tla ;;
    *) echo Governance.tla ;;
  esac
}

# TLC 1.7 reports a broken temporal property without naming it. A config that expects one checks it alone, so its
# generic report is that property's. (The liveness properties here are invariants of the states where the host is idle,
# which TLC names; this is for a config that checks a temporal property, as r7-live-silent does.)
liveness_violated() {
  local prop
  [[ $2 == "Temporal property "*" was violated" ]] || return 1
  prop=${2#Temporal property }; prop=${prop% was violated}
  grep -q 'Error: Temporal properties were violated.' "$3" || return 1
  [ "$(awk '/^PROPERT/{f=1; sub(/^PROPERT[A-Z]*/, "")} f && /^[A-Z_]+([ \t]|$)/ && !/^PROPERT/{f=0} f' "$here/$1.cfg" |
    tr -s ' \t\n' ' ' | sed 's/^ //; s/ $//')" = "$prop" ]
}

failed=0
for row in "${expect[@]}"; do
  cfg=${row%% *} want=${row#* }
  if [ $# -gt 0 ] && [[ " $* " != *" $cfg "* ]]; then continue; fi
  if [ $# -eq 0 ] && [[ $deep == *" $cfg "* ]]; then continue; fi
  log=$out/$cfg.log
  start=$(date +%s)
  (cd "$here" && java -XX:+UseParallelGC -Xss16m -cp "$jar" tlc2.TLC -workers "${TLC_WORKERS:-auto}" -deadlock \
    -cleanup -metadir "$out/$cfg.states" -config "$cfg.cfg" "$(spec "$cfg")") > "$log" 2>&1 || true
  secs=$(( $(date +%s) - start ))
  stats=$(grep -E 'states generated' "$log" | tail -1 || true)
  depth=$(grep -E 'depth of the complete state graph' "$log" | sed 's/.* is \([0-9]*\).*/depth \1/' || true)
  if [ "$want" = pass ]; then
    if grep -q 'Model checking completed. No error has been found.' "$log"; then
      echo "ok   $cfg: passes; $stats $depth (${secs}s)"
    else
      echo "FAIL $cfg: expected to pass; see $log"; failed=1
    fi
  elif grep -q "Error: $want" "$log" || liveness_violated "$cfg" "$want" "$log"; then
    echo "ok   $cfg: $want, as expected; $stats (${secs}s)"
  else
    echo "FAIL $cfg: expected \"$want\"; see $log"; failed=1
  fi
done
echo "logs: $out"
exit $failed
