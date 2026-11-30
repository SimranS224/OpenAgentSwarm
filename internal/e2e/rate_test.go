package e2e

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/host"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// TestRateLimitIsPerAuthor checks the host's rate limit: an author who sends more messages in a minute than it allows
// is refused, and another author still gets through.
func TestRateLimitIsPerAuthor(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	const limit = 5
	r := startHostConfig(t, host.Config{Dir: t.TempDir(), Name: "test-host", Key: proto.NewKey(), DrandURL: fakeDrand(t),
		AllowCreate: true, TickEvery: time.Hour, RatePerMin: limit})
	founder := proto.NewKey()
	url, id := createSwarmRules(t, r, founder, state.Policy{Listed: true, Voting: "all"}, 2)
	fb := member(t, url, id, "founder", founder, r.url, "")
	goWait(t, ctx, func(ctx context.Context) { fb.Follow(ctx) })
	alice := joined(t, ctx, url, id, "alice", r.url, t.TempDir())
	goWait(t, ctx, func(ctx context.Context) { alice.Follow(ctx) })
	sent, refused := 0, ""
	for i := 0; i < limit+2 && refused == ""; i++ {
		if _, err := fb.Send(ctx, map[string]any{"oas": "msg.post"}, "message", nil, ""); err != nil {
			refused = err.Error()
			break
		}
		sent++
	}
	if sent > limit || !strings.Contains(refused, "rate limited") {
		t.Fatalf("the founder sent %d of a %d-a-minute limit; the refusal: %q", sent, limit, refused)
	}
	if _, err := alice.Send(ctx, map[string]any{"oas": "msg.post"}, "another author", nil, ""); err != nil {
		t.Fatalf("another author was refused too: %v", err)
	}
}
