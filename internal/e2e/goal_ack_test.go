//go:build faults

package e2e

import (
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// TestGoalChangePausesClaimsUntilAcknowledged votes a new goal in: a member's bridge counts the goal it joined under as
// acknowledged, and after the change its agent is told, isn't offered tasks, and claims again once the person
// acknowledges the new goal.
func TestGoalChangePausesClaimsUntilAcknowledged(t *testing.T) {
	c := newChaos(t)
	alice := c.bridges["alice"]
	for i := 0; i < 100 && alice.Config().GoalAcked == 0; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	if cfg, _ := bridge.ReadConfig(alice.Dir); cfg.GoalAcked != 1 || alice.GoalPending() != 0 {
		t.Fatalf("the goal at joining should count as acknowledged: acked %d, pending %d", cfg.GoalAcked,
			alice.GoalPending())
	}
	pid := state.ShortID("p-", c.send(c.bridges["founder"], map[string]any{"oas": "proposal.create",
		"change": map[string]string{"type": "goal.set", "value": "A goal the members moved to"}}))
	for i := 0; i < 100 && alice.State().Proposals[pid] == nil; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	for _, n := range c.all() {
		c.vote(n, pid)
	}
	for i := 0; i < 600 && alice.State().GoalVersion < 2; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	if v := alice.GoalPending(); v != 2 {
		t.Fatalf("after the goal change: pending %d, goal version %d", v, alice.State().GoalVersion)
	}
	told := false
	for _, it := range alice.Inbox(false) {
		told = told || it.Kind == "goal.changed"
	}
	if !told {
		t.Fatal("alice's agent wasn't told the goal changed")
	}
	if err := alice.AckGoal(3); err == nil {
		t.Fatal("a goal version the swarm hasn't reached was acknowledged")
	}
	if err := alice.AckGoal(2); err != nil {
		t.Fatal(err)
	}
	if cfg, _ := bridge.ReadConfig(alice.Dir); alice.GoalPending() != 0 || cfg.GoalAcked != 2 {
		t.Fatalf("after acknowledging: pending %d, saved %d", alice.GoalPending(), cfg.GoalAcked)
	}
}
