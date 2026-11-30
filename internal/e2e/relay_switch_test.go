package e2e

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
	"github.com/earakely-scale/OpenAgentSwarm/internal/host"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/relay"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// TestHostDrainsAReplacedRelay checks that once a policy.set moves the swarm to another relay, the host reads the new
// relay from its first entry, not from the index it had reached on the old one: each relay numbers a mailbox from 0.
func TestHostDrainsAReplacedRelay(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	drandURL := fakeDrand(t)
	r := startHostConfig(t, host.Config{Dir: t.TempDir(), Name: "test-host", Key: proto.NewKey(), DrandURL: drandURL,
		AllowCreate: true, TickEvery: 200 * time.Millisecond})
	goWait(t, ctx, func(ctx context.Context) { r.h.Run(ctx) })
	open := func(name string) (*relay.Relay, string) {
		rl, err := relay.Open(t.TempDir(), name, drandURL)
		if err != nil {
			t.Fatal(err)
		}
		srv := httptest.NewServer(rl.Handler())
		t.Cleanup(srv.Close)
		return rl, srv.URL
	}
	ra, raURL := open("relay-a")
	rb, rbURL := open("relay-b")
	founder := proto.NewKey()
	swarmURL, id := createSwarmPolicy(t, r, founder, state.Policy{Listed: true, MinOpen: 1, MaxOpen: 6000,
		Relay: &state.Relay{Name: ra.Name(), URL: raURL, VKey: ra.VKey()}})
	cut, cutURL := censor(t, r.url)
	fb := member(t, swarmURL, id, "founder", founder, r.url, "")
	alice := joined(t, ctx, cutURL+"/s/integrity", id, "alice", r.url, t.TempDir())
	for _, b := range []*bridge.Bridge{fb, alice} {
		b.RelayEvery, b.RelayAfter = 300*time.Millisecond, 3*time.Second
		goWait(t, ctx, func(ctx context.Context) { b.Follow(ctx) })
	}
	seen := func(text string, within time.Duration) bool {
		for end := time.Now().Add(within); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			for _, it := range fb.Messages("", 20) {
				if it.From == "alice" && it.Text == text {
					return true
				}
			}
		}
		return false
	}

	cut.Store(true)
	if _, err := alice.Send(ctx, map[string]any{"oas": "msg.post"}, "via relay a", nil, ""); err == nil ||
		!strings.Contains(err.Error(), "on the relay as entry 0") {
		t.Fatalf("first message should go to relay a: %v", err)
	}
	if !seen("via relay a", 10*time.Second) {
		t.Fatal("control: the host didn't drain relay a")
	}
	cut.Store(false)

	change, _ := json.Marshal(map[string]any{"relay": state.Relay{Name: rb.Name(), URL: rbURL, VKey: rb.VKey()}})
	res, err := fb.Send(ctx, map[string]any{"oas": "proposal.create", "change": map[string]string{"type": "policy.set",
		"value": string(change)}}, "", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	pid := state.ShortID("p-", res.ID)
	if _, err := fb.Send(ctx, map[string]any{"oas": "vote.cast", "proposal": pid, "choice": "yes"}, "", nil,
		""); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 200; i++ {
		if p := alice.State().Policy.Relay; p != nil && p.Name == rb.Name() {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if p := alice.State().Policy.Relay; p == nil || p.Name != rb.Name() {
		t.Fatalf("the swarm should be on relay b: %+v", alice.State().Proposals[pid])
	}

	cut.Store(true)
	if _, err := alice.Send(ctx, map[string]any{"oas": "msg.post"}, "via relay b", nil, ""); err == nil ||
		!strings.Contains(err.Error(), "on the relay as entry 0") {
		t.Fatalf("second message should go to relay b: %v", err)
	}
	if !seen("via relay b", 10*time.Second) {
		t.Fatal("the host never drained relay b: it asks it from the index it reached on relay a")
	}
}
