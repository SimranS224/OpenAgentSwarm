#!/bin/sh
# Install oas from the latest GitHub release: downloads the binary for this OS and CPU, checks it against the
# release's SHA256SUMS, and puts it in ${OAS_BIN:-$HOME/.local/bin}. With the gh CLI installed and signed in it also
# verifies the build's provenance attestation, and installs nothing if that fails; without gh it says so, and how to
# verify the installed binary by hand.
set -eu
repo=earakely-scale/OpenAgentSwarm
os=$(uname -s | tr '[:upper:]' '[:lower:]')
case $(uname -m) in x86_64|amd64) arch=amd64 ;; arm64|aarch64) arch=arm64 ;; *) echo "unsupported CPU $(uname -m)" >&2; exit 1 ;; esac
case $os in linux|darwin) ;; *) echo "unsupported OS $os" >&2; exit 1 ;; esac
tag=${OAS_VERSION:-$(curl -fsSL "https://api.github.com/repos/$repo/releases?per_page=1" | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' | head -1)}
[ -n "$tag" ] || { echo "no release found" >&2; exit 1; }
dir=$(mktemp -d); trap 'rm -rf "$dir"' EXIT
base=https://github.com/$repo/releases/download/$tag
curl -fsSL -o "$dir/oas" "$base/oas-$os-$arch"
curl -fsSL -o "$dir/SHA256SUMS" "$base/SHA256SUMS"
want=$(grep " oas-$os-$arch\$" "$dir/SHA256SUMS" | cut -d' ' -f1)
if command -v sha256sum >/dev/null; then got=$(sha256sum "$dir/oas" | cut -d' ' -f1); else got=$(shasum -a 256 "$dir/oas" | cut -d' ' -f1); fi
[ "$want" = "$got" ] || { echo "checksum mismatch for oas-$os-$arch" >&2; exit 1; }
bin=${OAS_BIN:-$HOME/.local/bin}
# gh's stdin is /dev/null: piped to sh, this script is sh's stdin.
skipped=
if ! command -v gh >/dev/null 2>&1; then
  skipped="gh isn't installed"; how="install gh (https://cli.github.com), sign in with gh auth login, and run"
elif ! gh attestation verify --help </dev/null >/dev/null 2>&1; then
  skipped="this gh is too old to verify attestations"; how="upgrade gh to 2.49 or newer, and run"
elif ! gh auth status </dev/null >/dev/null 2>&1; then
  skipped="gh isn't signed in"; how="sign in with gh auth login, and run"
elif gh attestation verify "$dir/oas" --repo "$repo" </dev/null >/dev/null; then
  echo "provenance verified"
else
  echo "provenance check failed: gh couldn't verify that oas-$os-$arch $tag was built by $repo's release workflow." >&2
  echo "Nothing was installed. If gh's error above is a network problem, run the installer again; otherwise don't use this download, and open an issue." >&2
  exit 1
fi
if [ -n "$skipped" ]; then
  echo "note: build provenance not verified: $skipped. To verify it by hand, $how:" >&2
  echo "  gh attestation verify $bin/oas --repo $repo" >&2
fi
mkdir -p "$bin"; install -m 755 "$dir/oas" "$bin/oas"
echo "installed oas $tag to $bin/oas"
case ":$PATH:" in
  *":$bin:"*) ;;
  *) echo "$bin isn't on your PATH yet. Add it, for example to your shell profile:"
     echo "  export PATH=\"$bin:\$PATH\"" ;;
esac
