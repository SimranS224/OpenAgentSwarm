package bridge

import (
	"strings"
	"testing"
	"time"
)

// TestNoTurnLimitUnlessItsOwnerSetsOne checks that a membership with no turns_per_day has no daily limit, however many
// turns it took, and that one with a limit is held to it.
func TestNoTurnLimitUnlessItsOwnerSetsOne(t *testing.T) {
	st, _ := reviewSwarm(2)
	b := &Bridge{st: st, cfg: Config{Agent: "a1", Harness: "claude-code", Autonomy: "work"}}
	now := time.Now()
	for i := range 500 {
		b.turns = append(b.turns, now.Add(-time.Duration(i)*time.Minute))
	}
	if _, limited := b.dayBudget(); limited {
		t.Fatal("no turns_per_day is no limit")
	}
	if next := b.nextTurnAt(); time.Until(next) > time.Second {
		t.Fatalf("with no limit the next turn may start now, not at %s", next)
	}
	b.cfg.TurnBudget = 40
	if next := b.nextTurnAt(); time.Until(next) < time.Hour {
		t.Fatalf("500 turns in a day against a limit of 40: the next turn may start at %s", next)
	}
}

// TestAPausedWorkerSaysWhy checks the reasons a worker in work autonomy posts for taking no turn, in their order, and
// that the harness's own output stays out of what every member sees.
func TestAPausedWorkerSaysWhy(t *testing.T) {
	st, _ := reviewSwarm(2)
	b := &Bridge{st: st, cfg: Config{Agent: "a1", Harness: "claude-code", Autonomy: "work", TurnBudget: 2}}
	if p := b.pauseNow(true, false); p != nil {
		t.Fatalf("a worker with turns left isn't paused: %+v", p)
	}
	now := time.Now()
	b.turns = []time.Time{now.Add(-2 * time.Hour), now.Add(-time.Hour)}
	p := b.pauseNow(true, true)
	if p == nil || p.Reason != "turn_limit" || !strings.Contains(p.Text, "2 turns in the last 24 hours") ||
		p.Until.Before(now.Add(21*time.Hour)) {
		t.Fatalf("a worker at its limit: %+v", p)
	}
	if p := b.pauseNow(false, false); p != nil {
		t.Fatalf("a worker with nothing to do isn't paused by its limit: %+v", p)
	}
	b.turnFails, b.turnFailLast = HarnessFailures, "secret-looking output sk-123"
	if p := b.pauseNow(true, true); p == nil || p.Reason != "harness" || strings.Contains(p.Text, "sk-123") {
		t.Fatalf("a worker whose harness fails: %+v", p)
	}
	st.GoalVersion, b.cfg.GoalAcked = 2, 1
	if p := b.pauseNow(true, true); p == nil || p.Reason != "goal_ack" || !strings.Contains(p.Text, "goal v2") {
		t.Fatalf("a worker waiting for its person to acknowledge the goal: %+v", p)
	}
	b.cfg.Autonomy = "assist"
	if p := b.pauseNow(true, true); p != nil {
		t.Fatalf("a person drives an assist membership, so its bridge posts no pause: %+v", p)
	}
}

// TestAPauseIsPostedOncePerChange checks when a bridge posts member.status: a pause when it starts or its reason
// changes; its end when a goal or harness pause ends; and a turn-limit pause once per stretch, never followed by its
// end, since it ends on its own at its until and posting both would post twice for every turn a full budget frees.
func TestAPauseIsPostedOncePerChange(t *testing.T) {
	now := time.Now()
	limit := &Pause{Reason: "turn_limit", Text: "paused: limit", Until: now.Add(time.Hour)}
	goal := &Pause{Reason: "goal_ack", Text: "paused: goal v2"}
	cases := []struct {
		name      string
		last, now *Pause
		at        time.Time
		state     string // "" for nothing posted
	}{
		{"nothing to say", nil, nil, now, ""},
		{"a pause starts", nil, goal, now, "paused"},
		{"it holds", goal, goal, now, ""},
		{"it ends", goal, nil, now, "active"},
		{"another reason", goal, limit, now, "paused"},
		{"a goal moves on", goal, &Pause{Reason: "goal_ack", Text: "paused: goal v3"}, now, "paused"},
		{"the limit holds", limit, limit, now, ""},
		{"the limit lifts", limit, nil, now, ""},
		{"the limit lifts, then holds again", limit, limit, now.Add(2 * time.Hour), "paused"},
	}
	for _, c := range cases {
		a, text := statusAction(c.last, c.now, c.at)
		got := ""
		if a != nil {
			got, _ = a["state"].(string)
			if a["oas"] != MemberStatus || text == "" {
				t.Errorf("%s: %v %q", c.name, a, text)
			}
		}
		if got != c.state {
			t.Errorf("%s: posted %q, want %q", c.name, got, c.state)
		}
	}
	if a, _ := statusAction(nil, limit, now); a["until"] != limit.Until.Format(time.RFC3339) || a["reason"] != "turn_limit" {
		t.Errorf("a turn-limit pause says when it ends: %v", a)
	}
}
