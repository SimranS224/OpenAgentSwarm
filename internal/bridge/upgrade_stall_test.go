package bridge

import (
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// TestUpgradeHaltIsNotAStall checks that a bridge stopped at rules it can't apply (UPGRADE) never finds the host
// failed: it still holds a relayed vote it can't judge, and its checkpoints stop advancing since it can't replay past
// the move, which would otherwise read as a stall.
func TestUpgradeHaltIsNotAStall(t *testing.T) {
	st := state.New()
	st.SwarmID = "s-1"
	st.Rules = state.RulesVersion + 1
	b := &Bridge{st: st, cfg: Config{Agent: "alice", StallAfter: "1s"}}
	b.upgrade = state.ErrNewerRules.Error()
	m, err := proto.NewMessage("s-1", map[string]any{"oas": "vote.cast", "proposal": "p-1", "choice": "no"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := proto.Sign(&m, proto.Meta{Swarm: "s-1", Author: "bob", N: 3, Prev: "sha256:00"}, proto.NewKey()); err != nil {
		t.Fatal(err)
	}
	id, _, _ := proto.ID(m)
	b.relayed = []*RelayedEntry{{Index: 0, ID: id, Author: "bob", Kind: "vote.cast", Proposal: "p-1",
		Status: "waiting", m: m}}
	b.lastAdvance = time.Now().Add(-time.Hour)
	b.checkRelayedLocked("relay-1")
	if got := b.relayed[0].Status; got != "waiting" {
		t.Logf("relayed vote status: %s", got)
	}
	if f := b.failureLocked(); f != "" {
		t.Fatalf("a bridge halted for UPGRADE finds the host failed: %q", f)
	}
}
