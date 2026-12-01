package e2e

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
)

// TestAMemberStatusIsLoggedAndWakesNoOne posts the member.status a paused worker posts: the host logs it, the rules
// keep it as a kind they don't interpret, and no other member's inbox files it, so a pause costs no one a turn.
func TestAMemberStatusIsLoggedAndWakesNoOne(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := startHost(t, t.TempDir(), proto.NewKey(), fakeDrand(t), "", "")
	founder := proto.NewKey()
	url, id := createSwarm(t, r, founder)
	fb := member(t, url, id, "founder", founder, r.url, "")
	goWait(t, ctx, func(ctx context.Context) { fb.Follow(ctx) })
	alice := joined(t, ctx, url, id, "alice", r.url, t.TempDir())
	goWait(t, ctx, func(ctx context.Context) { alice.Follow(ctx) })
	res, err := fb.Send(ctx, map[string]any{"oas": bridge.MemberStatus, "state": "paused", "reason": "turn_limit",
		"until": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)},
		"paused: daily turn limit reached (40 turns in the last 24 hours, set by its person)", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 200 && alice.State().Entries <= res.Index; i++ {
		time.Sleep(25 * time.Millisecond)
	}
	if alice.State().Entries <= res.Index {
		t.Fatalf("alice's replica never reached the status at entry %d", res.Index)
	}
	var m proto.Message
	for entry, err := range alice.EntriesBetween(res.Index, res.Index+1) {
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(entry.Message, &m); err != nil {
			t.Fatal(err)
		}
	}
	if a, ok := m.Action(); !ok || a.Kind != bridge.MemberStatus {
		t.Fatalf("entry %d isn't the status", res.Index)
	}
	for _, it := range alice.Inbox(false) {
		if it.Index == res.Index {
			t.Fatalf("alice's inbox filed the founder's status: %+v", it)
		}
	}
}
