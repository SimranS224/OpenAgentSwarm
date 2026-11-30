#!/usr/bin/env bash
# The plugin's launcher runs only a build whose SHA-256 matches the digest the plugin pins: it downloads the pinned
# build, runs it, and refuses a tampered cache, a wrong download and a platform it pins nothing for.
# Usage: scripts/plugin-launcher-test.sh [path/to/oas]
set -euo pipefail
OAS=$(cd "$(dirname "${1:-./oas}")" && pwd)/$(basename "${1:-./oas}")
T=$(mktemp -d "${TMPDIR:-/tmp}/oas-launcher-XXXX")
trap 'rm -rf "$T"' EXIT
fail() { echo "FAIL: $*"; exit 1; }
os=$(uname -s | tr '[:upper:]' '[:lower:]')
case $(uname -m) in x86_64|amd64) arch=amd64 ;; arm64|aarch64) arch=arm64 ;; *) arch=$(uname -m) ;; esac
sum() { if command -v sha256sum >/dev/null 2>&1; then sha256sum "$1" | cut -d' ' -f1; else shasum -a 256 "$1" | cut -d' ' -f1; fi; }

# A plugin copy pinned to a "release" served from a local folder.
mkdir -p "$T/plugin/bin" "$T/release/v9.9.9"
cp "$(dirname "$0")/../plugins/swarm/bin/oas" "$T/plugin/bin/oas"
cp "$OAS" "$T/release/v9.9.9/oas-$os-$arch"
printf 'version v9.9.9\n%s  oas-%s-%s\n' "$(sum "$OAS")" "$os" "$arch" > "$T/plugin/digests.txt"
export OAS_RELEASE_BASE="file://$T/release" OAS_PLUGIN_CACHE="$T/cache"
run() { "$T/plugin/bin/oas" "$@"; }

out=$(run version) || fail "the pinned build didn't run"
case $out in "oas "*) ;; *) fail "unexpected output: $out" ;; esac
test -f "$T/cache/v9.9.9/oas-$os-$arch" || fail "the build wasn't cached"

# A cached binary changed after download is refused on the next run.
# (Written as a copy and renamed into place: appending to a binary that just ran can fail with "Text file busy".)
c=$T/cache/v9.9.9/oas-$os-$arch
cp "$c" "$c.new" && printf 'x' >> "$c.new" && mv "$c.new" "$c"
if err=$(run version 2>&1); then fail "a tampered build ran"; fi
case $err in *"refusing"*"SHA-256"*) ;; *) fail "no refusal for a tampered build: $err" ;; esac

# A download that isn't the pinned build is refused and not kept.
rm -rf "$T/cache"
printf 'not oas' > "$T/release/v9.9.9/oas-$os-$arch"
if err=$(run version 2>&1); then fail "a wrong download ran"; fi
case $err in *"refusing the download"*) ;; *) fail "no refusal for a wrong download: $err" ;; esac
test ! -e "$T/cache/v9.9.9/oas-$os-$arch" || fail "a refused download was kept"

# A platform the plugin pins nothing for is refused.
printf 'version v9.9.9\n%s  oas-plan9-386\n' "$(sum "$OAS")" > "$T/plugin/digests.txt"
if run version > /dev/null 2>&1; then fail "ran with no digest for this platform"; fi

# With no release pinned, it runs the oas on PATH, skipping itself, as Claude Code puts the plugin's bin on PATH.
printf '# nothing pinned\n' > "$T/plugin/digests.txt"
mkdir -p "$T/path"; cp "$OAS" "$T/path/oas"
out=$(PATH="$T/plugin/bin:$T/path:$PATH" run version) || fail "the unpinned plugin didn't fall back to PATH"
case $out in "oas "*) ;; *) fail "unexpected output from PATH's oas: $out" ;; esac
if PATH="$T/plugin/bin:/usr/bin:/bin" "$T/plugin/bin/oas" version > /dev/null 2>&1; then
  fail "ran with nothing pinned and no oas installed"
fi
echo "PASS: the launcher runs only the pinned build and refuses tampered, wrong and missing ones"
