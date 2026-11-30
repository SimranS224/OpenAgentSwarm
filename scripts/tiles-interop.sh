#!/usr/bin/env bash
# Audits a swarm's log with an independent c2sp.org/tlog-tiles client, filippo.io/torchwood's: it verifies the host's
# checkpoint with the host's verifier key, then reads every entry through the swarm's tiles and entry bundles and checks
# them against the checkpoint's root. Needs Go and internet access for the module.
# Usage: scripts/tiles-interop.sh <swarm URL, e.g. http://host:8080/s/name> <host vkey, from /.well-known/oas-host.json>
set -euo pipefail
base=${1%/}/ vkey=$2
dir=$(mktemp -d "${TMPDIR:-/tmp}/oas-tiles-XXXX")
trap 'rm -rf "$dir"' EXIT
cd "$dir"
cat > go.mod <<'EOM'
module tileprobe
go 1.26
EOM
cat > main.go <<'EOM'
package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"

	"filippo.io/torchwood"
	"golang.org/x/mod/sumdb/note"
	"golang.org/x/mod/sumdb/tlog"
)

func main() {
	base, vkey := os.Args[1], os.Args[2]
	resp, err := http.Get(base + "checkpoint")
	if err != nil {
		panic(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	v, err := note.NewVerifier(vkey)
	if err != nil {
		panic(err)
	}
	n, err := note.Open(raw, note.VerifierList(v))
	if err != nil {
		fmt.Println("FAIL: checkpoint:", err)
		os.Exit(1)
	}
	cp, err := torchwood.ParseCheckpoint(n.Text)
	if err != nil {
		fmt.Println("FAIL: parse checkpoint:", err)
		os.Exit(1)
	}
	fmt.Printf("checkpoint: origin %s size %d, %d signatures on the note\n", cp.Origin, cp.N, len(n.Sigs))
	f, err := torchwood.NewTileFetcher(base, torchwood.WithUserAgent("tileprobe"))
	if err != nil {
		panic(err)
	}
	c, err := torchwood.NewClient(f)
	if err != nil {
		panic(err)
	}
	count := int64(0)
	for i, e := range c.AllEntries(context.Background(), tlog.Tree{N: cp.N, Hash: cp.Hash}, 0) {
		if i != count || len(e) != 32 {
			fmt.Printf("FAIL: entry %d (%d bytes) out of order\n", i, len(e))
			os.Exit(1)
		}
		count++
	}
	if err := c.Err(); err != nil {
		fmt.Println("FAIL: entries:", err)
		os.Exit(1)
	}
	if count != cp.N {
		fmt.Printf("FAIL: read %d entries of %d\n", count, cp.N)
		os.Exit(1)
	}
	fmt.Printf("PASS: torchwood read and verified all %d entries against the checkpoint's root\n", count)
}
EOM
GOFLAGS=-mod=mod go get filippo.io/torchwood@v0.10.0 golang.org/x/mod > /dev/null 2>&1
GOFLAGS=-mod=mod go run . "$base" "$vkey"
