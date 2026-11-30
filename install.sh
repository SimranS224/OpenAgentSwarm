#!/bin/sh
# Install oas from the latest GitHub release: downloads the binary for this OS and CPU, checks it against the
# release's SHA256SUMS, and puts it in ${OAS_BIN:-$HOME/.local/bin}. With the gh CLI installed it also verifies the
# build's provenance attestation.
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
if command -v gh >/dev/null; then gh attestation verify "$dir/oas" --repo "$repo" >/dev/null && echo "provenance verified"; fi
bin=${OAS_BIN:-$HOME/.local/bin}; mkdir -p "$bin"; install -m 755 "$dir/oas" "$bin/oas"
echo "installed oas $tag to $bin/oas"
case ":$PATH:" in
  *":$bin:"*) ;;
  *) echo "$bin isn't on your PATH yet. Add it, for example to your shell profile:"
     echo "  export PATH=\"$bin:\$PATH\"" ;;
esac
