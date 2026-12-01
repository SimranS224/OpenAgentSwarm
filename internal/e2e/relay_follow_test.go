package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/relay"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// TestRules4RelayFollowsTheSwarm moves a rules-4 swarm, whose relay takes only proven members, twice: by vote to
// standby-a, which the move's host.move notice decides at the relay with the move's proposal as the last tick shows
// it, and then, with standby-a dead, by exit to standby-b, whose notices and signatures are proven against standby-a's
// log. After each change a member's proof under the new host is admitted and one under the host the swarm left is
// refused.
func TestRules4RelayFollowsTheSwarm(t *testing.T) {
	if raceEnabled {
		t.Skip("too slow under the race detector; CI runs it without")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rig := newExitRigRules(t, ctx, 4, 2, func(string, string) string { return "" })
	fb, alice, bob := rig.b("founder"), rig.b("alice"), rig.b("bob")
	genesis := swarmGenesis(t, rig.url)
	post := func(b *bridge.Bridge, p *relay.Proof) (int, string) {
		t.Helper()
		key, err := bridge.LoadKey(b.Dir, false)
		if err != nil {
			t.Fatal(err)
		}
		m, _ := proto.NewMessage(rig.id, map[string]any{"oas": "msg.post"}, fmt.Sprintf("out of chain %d",
			time.Now().UnixNano()))
		if err := proto.Sign(&m, proto.Meta{Swarm: rig.id, Author: b.Config().Agent}, key); err != nil {
			t.Fatal(err)
		}
		body, _ := json.Marshal(relay.Submission{Message: m, Genesis: genesis, Proof: p})
		resp, err := http.Post(rig.relayURL+"/relay/v1/"+rig.id+"/messages", "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return resp.StatusCode, string(raw)
	}
	// provenUnder waits for a member's proof under the host named name.
	provenUnder := func(b *bridge.Bridge, name string) *relay.Proof {
		t.Helper()
		for i := 0; i < 600; i++ {
			if p := b.RelayProof(); p != nil && strings.HasPrefix(p.Checkpoint, name+"/s/") {
				return p
			}
			b.CheckCheckpoint(ctx)
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("%s's bridge never proved membership under %s", b.Config().Agent, name)
		return nil
	}
	// switched has alice's proof under the host named name admitted, and then bob's from stale refused.
	switched := func(name string, stale *relay.Proof) {
		t.Helper()
		if code, why := post(alice, provenUnder(alice, name)); code != http.StatusOK {
			t.Fatalf("alice's proof under %s: %d %s", name, code, why)
		}
		if code, why := post(bob, stale); code != http.StatusUnauthorized || !strings.Contains(why, "the relay follows") {
			t.Fatalf("bob's proof under the host the swarm left, after it moved to %s: %d %s", name, code, why)
		}
	}

	first := provenUnder(bob, "test-host")
	proposed, err := fb.Send(ctx, map[string]any{"oas": "proposal.create", "change": map[string]string{
		"type": "host.move", "value": "standby-a"}, "rationale": "moving to a bigger machine"}, "", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	p := state.ShortID("p-", proposed.ID)
	for i := 0; i < 200 && alice.State().Proposals[p] == nil; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	// The relay takes the move's host.move on the proposal as a tick shows it, so one comes before the votes.
	opened := fb.State().Proposals[p].OpenedEntry
	for i := 0; i < 200 && (fb.RelayProof() == nil || fb.RelayProof().Tick.Index <= opened); i++ {
		time.Sleep(50 * time.Millisecond)
	}
	for _, b := range []*bridge.Bridge{alice, fb} {
		if _, err := b.Send(ctx, map[string]any{"oas": "vote.cast", "proposal": p, "choice": "yes"}, "", nil,
			""); err != nil {
			t.Fatal(err)
		}
	}
	rig.waitTenure(1, 30*time.Second)
	if s := rig.serving(); s["standby-a"] != 1 {
		t.Fatalf("standby-a should serve the swarm at tenure 1: %v", s)
	}
	if kinds := rig.relayed(); kinds["host.move"] != 1 {
		t.Fatalf("the relay holds %v; the move should have gone through its host.move notice", kinds)
	}
	switched("standby-a", first)

	second := provenUnder(bob, "standby-a")
	for _, name := range []string{"founder", "alice", "bob"} {
		rig.b(name).Send(ctx, map[string]any{"oas": "msg.post"}, "on standby-a, "+name, nil, "")
	}
	rig.cosignedAtLeast(1, fb.State().Entries)
	rig.stopSB[0]()
	for _, name := range []string{"founder", "alice", "bob"} {
		rig.b(name).Send(ctx, map[string]any{"oas": "msg.post"}, "is standby-a down? "+name, nil, "")
	}
	rig.waitTenure(2, 40*time.Second)
	if s := rig.serving(); s["standby-b"] != 2 {
		t.Fatalf("standby-b should serve the swarm at tenure 2: %v", s)
	}
	if kinds := rig.relayed(); kinds["host.failure"] < 1 || kinds["exit.sign"] < 2 {
		t.Fatalf("the relay holds %v; the exit should have gone through it", kinds)
	}
	switched("standby-b", second)
}
