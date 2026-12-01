package e2e

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/host"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// TestRulesSetStopsOlderReplicasCleanly votes a swarm onto rules newer than this build applies, as a swarm would once
// a later release ships them: the vote schedules them, the bridge says an update is required, and once the voters'
// bridges support them (here the founder's, sent by hand as a newer bridge would) they activate. A host and a bridge
// still on this build stop at the next entry: the bridge raises UPGRADE, not a fraud or a failure, and neither takes a
// message until upgraded.
func TestRulesSetStopsOlderReplicasCleanly(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := startHostConfig(t, host.Config{Dir: t.TempDir(), Name: "test-host", Key: proto.NewKey(), DrandURL: fakeDrand(t),
		AllowCreate: true, TickEvery: 200 * time.Millisecond})
	goWait(t, ctx, func(ctx context.Context) { r.h.Run(ctx) })
	founder := proto.NewKey()
	url, id := createSwarmRules(t, r, founder, state.Policy{Listed: true, MinOpen: 1, MaxOpen: 6000, Beacon: testBeacon(),
		Windows: map[string]state.Window{"rules.set": {Min: 1, Max: 6000}}}, state.RulesVersion)
	fb := member(t, url, id, "founder", founder, r.url, "")
	goWait(t, ctx, func(ctx context.Context) { fb.Follow(ctx) })
	next := strconv.Itoa(state.RulesVersion + 1)
	res, err := fb.Send(ctx, map[string]any{"oas": "proposal.create", "change": map[string]string{"type": "rules.set",
		"value": next}}, "the next rules", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	pid := state.ShortID("p-", res.ID)
	if _, err := fb.Send(ctx, map[string]any{"oas": "vote.cast", "proposal": pid, "choice": "yes"}, "", nil,
		""); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 600 && fb.Status()["update_required"] == nil; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if fb.Status()["update_required"] == nil {
		t.Fatalf("the scheduled rules should show an update is required: %v", fb.Status()["upgrade"])
	}
	if _, err := fb.Send(ctx, map[string]any{"oas": "rules.support", "version": state.RulesVersion + 1}, "", nil,
		""); err != nil {
		t.Fatal(err)
	}
	waitAlarm(t, fb, "UPGRADE")
	st := fb.State()
	if p := st.Proposals[pid]; p == nil || p.Status != "applied" || strconv.Itoa(st.RulesIn()) != next {
		t.Fatalf("the swarm should be on rules %s: %+v", next, p)
	}
	for _, a := range alarms(fb) {
		if strings.Contains(a, "breaks the rules") || strings.Contains(a, "bad entry") {
			t.Fatalf("newer rules read as a host fault: %v", alarms(fb))
		}
	}
	if f := fb.Status()["failure"]; f != nil && f != "" {
		t.Fatalf("the bridge found the host failed: %v", f)
	}
	_, err = fb.Send(ctx, map[string]any{"oas": "msg.post"}, "still here?", nil, "")
	if err == nil || !strings.Contains(err.Error(), "upgrade oas") {
		t.Fatalf("a send after the move: %v", err)
	}
	// A bridge that joins later replays up to the move and stops there too.
	late := member(t, url, id, "founder", founder, r.url, "")
	goWait(t, ctx, func(ctx context.Context) { late.Follow(ctx) })
	waitAlarm(t, late, "UPGRADE")
	if got, want := late.State().Entries, fb.State().Entries; got != want {
		t.Fatalf("the late replica stopped at %d entries, the first at %d", got, want)
	}
}
