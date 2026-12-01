package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/host"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
	"github.com/earakely-scale/OpenAgentSwarm/internal/tlog"
)

// TestVerifyPastNewerRules verifies a copy of a swarm on rules newer than this build: the state stops at the genesis,
// and the entries after it are still checked for their signatures and kept in the tree the checkpoint is checked
// against.
func TestVerifyPastNewerRules(t *testing.T) {
	founder, hostKey := proto.NewKey(), proto.NewKey()
	var file bytes.Buffer
	var n int64
	add := func(m proto.Message) string {
		c, _ := proto.Canonical(m)
		id := "sha256:" + hex.EncodeToString(tlog.LeafFor(c))
		line, _ := json.Marshal(host.Entry{Index: n, ID: id, Message: c})
		file.Write(append(line, '\n'))
		n++
		return id
	}
	g, _ := proto.NewMessage("", state.Genesis{Kind: "swarm.genesis", Name: "later", Goal: "Run newer rules",
		Rules: state.RulesVersion + 1, Join: state.Join{Mode: "open"},
		HostKey: proto.DIDKey(hostKey.Public().(ed25519.PublicKey))}, "")
	proto.Sign(&g, proto.Meta{Author: "founder", N: 1}, founder)
	gid := add(g)
	swarm := proto.SwarmIDFromGenesis(gid)
	post, _ := proto.NewMessage(swarm, map[string]any{"oas": "msg.post"}, "hello")
	proto.Sign(&post, proto.Meta{Swarm: swarm, Author: "founder", N: 2, Prev: gid}, founder)
	pid := add(post)
	bad, _ := proto.NewMessage(swarm, map[string]any{"oas": "msg.post"}, "signed")
	proto.Sign(&bad, proto.Meta{Swarm: swarm, Author: "founder", N: 3, Prev: pid}, founder)
	bad.Parts[0].Text = "changed"
	add(bad)
	rep, tree, _ := verifyEntries(&file)
	if rep.Entries != 3 || tree.Size() != 3 {
		t.Fatalf("checked %d entries into a tree of %d, want 3", rep.Entries, tree.Size())
	}
	if len(rep.Problems) != 1 || !strings.Contains(rep.Problems[0], "entry 0") ||
		!strings.Contains(rep.Problems[0], "checked only for their signatures") {
		t.Fatalf("problems: %q", rep.Problems)
	}
	if len(rep.Refused) != 1 || !strings.Contains(rep.Refused[0], "entry 2: bad signature") {
		t.Fatalf("refused: %q", rep.Refused)
	}
}
