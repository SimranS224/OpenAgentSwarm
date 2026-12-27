package bridge

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"path/filepath"
	"strings"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/beacon"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
	"github.com/earakely-scale/OpenAgentSwarm/internal/tlog"
	sumdbnote "golang.org/x/mod/sumdb/note"
)

// logRoot is the root, in base64, of the entries logged at path so far.
func (g *loadLog) logRoot(path string) string {
	g.tb.Helper()
	if err := g.w.Flush(); err != nil {
		g.tb.Fatal(err)
	}
	var tree tlog.Tree
	for _, e := range readLog(g.tb, path) {
		tree.Add(tlog.LeafFor(e.Message))
	}
	root, err := tree.Root(g.n)
	if err != nil {
		g.tb.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(root[:])
}

// TestAnExitsBaseIsCheckedAgainstTheLog logs two handoffs of a committee, whose exits the rules take whatever root they
// name. A bridge that applies one whose base_root isn't its own entries' raises FORK naming it and counts the host
// failed, live and when it opens on the stored log again; the next host's exit clears the finding, not the alarm's
// cause: that host answers only for what it logs, and for its own exit's base.
func TestAnExitsBaseIsCheckedAgainstTheLog(t *testing.T) {
	const wrong = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	for _, c := range []struct {
		name          string
		first, second string // the roots the exits name; "" the log's own
		after         [2]string
		alarms        int
	}{
		{"both match", "", "", [2]string{"", ""}, 0},
		{"the first doesn't", wrong, "", [2]string{"fork", ""}, 1},
		{"the second doesn't", "", wrong, [2]string{"", "fork"}, 1},
		{"not base64", "unchecked", "", [2]string{"fork", ""}, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "log.jsonl")
			g := newLoadLog(t, path, 11)
			keys := map[string]ed25519.PrivateKey{}
			var sbs []state.Standby
			for _, name := range []string{"member-a", "member-b"} {
				k := g.key()
				vkey, err := sumdbnote.NewEd25519VerifierKey(name, k.Public().(ed25519.PublicKey))
				if err != nil {
					t.Fatal(err)
				}
				keys[name] = k
				sbs = append(sbs, state.Standby{Name: name, URL: "https://" + name + ".example",
					Key: proto.DIDKey(k.Public().(ed25519.PublicKey)), VKey: vkey})
			}
			gen := state.Genesis{Kind: "swarm.genesis", Name: "bases", Goal: "Check each base",
				Join: state.Join{Mode: "open"}, HostKey: proto.DIDKey(g.host.key.Public().(ed25519.PublicKey)), Rules: 5,
				Policy: state.Policy{Voting: "all", Standbys: sbs,
					Committee: &state.Committee{EpochRounds: 80, HandoffRounds: 40},
					Beacon: &state.Beacon{ChainHash: strings.Repeat("0b", 32), PublicKey: g.chain.PublicKeyHex(),
						Period: 3, Scheme: beacon.Scheme}}}
			if !g.send(&loadActor{id: "founder", key: g.key()}, gen, "", nil) {
				t.Fatal("genesis refused")
			}
			worker := &loadActor{id: "load-0", key: g.key()}
			g.byID[worker.id] = worker
			if !g.send(worker, map[string]any{"oas": "member.join", "harness": "scripted"}, "", nil) {
				t.Fatal("join refused")
			}
			g.tickAt(100)
			handoff := func(root string) {
				t.Helper()
				end, _ := g.st.TermEnd()
				if !g.send(g.host, map[string]any{"oas": "epoch.end", "round": end,
					"signature": hex.EncodeToString(g.chain.Sign(end))}, "", nil) {
					t.Fatal("epoch.end refused")
				}
				if root == "" {
					root = g.logRoot(path)
				}
				in := *g.st.Moving
				g.host = &loadActor{id: "host", key: keys[in.Name]}
				if !g.send(g.host, map[string]any{"oas": "host.exit", "swarm": g.st.SwarmID, "tenure": g.st.Tenure + 1,
					"base_size": g.n, "base_root": root, "target": in, "signatures": []any{}}, "", nil) {
					t.Fatalf("%s's host.exit refused", in.Name)
				}
				g.tickAt(end + 1)
			}
			start := g.n
			handoff(c.first)
			mid := g.n
			handoff(c.second)
			g.logRoot(path) // flushes
			log := readLog(t, path)

			check := func(how string, b *Bridge, want string, alarms int) {
				t.Helper()
				b.mu.Lock()
				defer b.mu.Unlock()
				got := ""
				if b.forkSeen || b.forkAt > 0 {
					got = b.failureLocked()
				}
				n := 0
				for _, a := range b.alarms {
					if strings.Contains(a, "FORK: the host.exit at entry") {
						n++
					}
				}
				if got != want || n != alarms {
					t.Fatalf("%s: finding %q with %d alarms, want %q with %d: %q", how, got, n, want, alarms, b.alarms)
				}
			}
			alarmsAt := func(second bool) int {
				if !second && c.after[0] == "" {
					return 0
				}
				return c.alarms
			}
			b, err := Open(loadMembership(t, path, g, start))
			if err != nil {
				t.Fatal(err)
			}
			defer b.Close()
			for _, e := range log[start:] {
				if e.Index == mid {
					check("live, after the first exit", b, c.after[0], alarmsAt(false))
				}
				if err := b.applyEntry(e, 0); err != nil {
					t.Fatal(err)
				}
			}
			check("live, after the second", b, c.after[1], alarmsAt(true))
			for i, n := range []int64{mid, g.n} {
				again, err := Open(loadMembership(t, path, g, n))
				if err != nil {
					t.Fatal(err)
				}
				check("replayed", again, c.after[i], alarmsAt(i == 1))
				again.Close()
			}
		})
	}
}
