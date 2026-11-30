#!/usr/bin/env bash
# The process-level crash harness (internal/crash): real oas processes killed with SIGKILL at random moments, and,
# on Linux with passwordless sudo, a full disk. Usage: scripts/crash.sh [kills] [runs]
set -euo pipefail
KILLS=${1:-200} RUNS=${2:-1}
cd "$(dirname "$0")/.."
BIN=$(mktemp -d "${TMPDIR:-/tmp}/oas-crash-XXXX")
go build -o "$BIN/oas" ./cmd/oas
export OAS_BIN=$BIN/oas OAS_CRASH_KILLS=$KILLS
for i in $(seq "$RUNS"); do
  OAS_CRASH_SEED=${OAS_CRASH_SEED:-$RANDOM$i} go test -tags crash -count=1 -timeout 60m -run 'TestCrash$' -v ./internal/crash/ 2>&1 \
    | grep -v '^=== RUN' | tail -40
done
if [ "$(uname)" = Linux ] && sudo -n true 2>/dev/null; then
  FS=$(mktemp -d "${TMPDIR:-/tmp}/oas-full-XXXX")
  sudo mount -t tmpfs -o size=48m,uid="$(id -u)",gid="$(id -g)" tmpfs "$FS"
  trap 'sudo umount -l "$FS"' EXIT
  OAS_CRASH_TMPFS=$FS go test -tags crash -count=1 -timeout 30m -run 'TestDiskFull$' -v ./internal/crash/ 2>&1 | tail -40
else
  echo "skipping TestDiskFull: it needs Linux and passwordless sudo to mount a tmpfs"
fi
