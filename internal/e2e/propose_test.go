package e2e

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
	"github.com/earakely-scale/OpenAgentSwarm/internal/host"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// TestProposeNeedsARationale proposes through a bridge's socket API, as the CLI and the MCP server do. Until a
// proposal's minimum open time voters see only its rationale, so one without a rationale, or with only spaces, is
// refused with that reason and never sent; one with a rationale is proposed.
func TestProposeNeedsARationale(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := startHostConfig(t, host.Config{Dir: t.TempDir(), Name: "test-host", Key: proto.NewKey(), DrandURL: fakeDrand(t),
		AllowCreate: true, TickEvery: 200 * time.Millisecond})
	goWait(t, ctx, func(ctx context.Context) { r.h.Run(ctx) })
	founder := proto.NewKey()
	url, id := createSwarmPolicy(t, r, founder, state.Policy{Listed: true, MinOpen: 1, MaxOpen: 6000})
	fb := member(t, url, id, "founder", founder, r.url, "")
	goWait(t, ctx, func(ctx context.Context) { fb.Serve(ctx) })
	client := bridge.NewClient(fb.Dir)
	for i := 0; i < 100 && !client.Alive(ctx); i++ {
		time.Sleep(50 * time.Millisecond)
	}
	const why = "voters see only the rationale until the proposal's minimum open time"
	for _, rationale := range []string{"", " \n\t"} {
		err := client.Call(ctx, "/propose", map[string]any{"type": "goal.set", "value": "A new goal",
			"rationale": rationale}, nil)
		if err == nil || !strings.Contains(err.Error(), why) {
			t.Fatalf("/propose with rationale %q: %v", rationale, err)
		}
		err = client.Call(ctx, "/propose-standby", map[string]any{"remove": "standby-a", "rationale": rationale}, nil)
		if err == nil || !strings.Contains(err.Error(), why) {
			t.Fatalf("/propose-standby with rationale %q: %v", rationale, err)
		}
	}
	if n := len(fb.State().Proposals); n != 0 {
		t.Fatalf("a refused proposal reached the log: %d proposals", n)
	}
	var out struct {
		Proposal string `json:"proposal"`
	}
	if err := client.Call(ctx, "/propose", map[string]any{"type": "goal.set", "value": "A new goal",
		"rationale": "the members moved on"}, &out); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100 && fb.State().Proposals[out.Proposal] == nil; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	if p := fb.State().Proposals[out.Proposal]; p == nil || p.Rationale != "the members moved on" {
		t.Fatalf("the proposal with a rationale: %+v", p)
	}
}
