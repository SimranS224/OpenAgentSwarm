//go:build fastclock

package bridge

import (
	"strings"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
)

// In a fast-clock build a child's bridge reads its parent, and raises PARENT, as many rounds in as a release build
// does: with 300 ms rounds, a settle window of 100 rounds is 30 s, so a poll every minute would miss it.
func TestParentWaitsArePaced(t *testing.T) {
	was := proto.RoundDuration
	proto.RoundDuration = 300 * time.Millisecond
	t.Cleanup(func() { proto.RoundDuration = was })
	if got := proto.Paced(ParentPollEvery); got != 6*time.Second {
		t.Fatalf("the parent poll is every %s, not 6s", got)
	}
	b := &Bridge{cfg: Config{ParentURL: "http://parent.example/s/p"}}
	t0 := time.Unix(1700000000, 0)
	b.parentUnreadLocked(t0, nil)
	b.parentUnreadLocked(t0.Add(31*time.Second), nil)
	if len(b.alarms) != 1 || !strings.Contains(b.alarms[0], "PARENT: no host of the parent has served this swarm's "+
		"record for over 30s") {
		t.Fatalf("alarms %q", b.alarms)
	}
	b = &Bridge{}
	b.checkParentFreshLocked(10, 20, t0)
	b.checkParentFreshLocked(10, 20, t0.Add(31*time.Second))
	if len(b.alarms) != 1 || !strings.Contains(b.alarms[0], "over 30s ago") {
		t.Fatalf("alarms %q", b.alarms)
	}
}
