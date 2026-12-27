package index

import (
	"reflect"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// TestContestedClaimRows gives a rules-5 claim's window on its task, with its bidders in log order and the times it
// closes and is drawn, and after a draw the runners-up in the draw's order; a window no tick has scheduled has no times,
// and a task no longer claimed shows neither.
func TestContestedClaimRows(t *testing.T) {
	st := &state.State{Rules: 5, Tasks: map[string]*state.Task{
		"t-open": {ID: "t-open", Status: "claimed", Claimant: "alice", Window: &state.ClaimWindow{
			Bids: []state.Bid{{Member: "alice", Entry: 10}, {Member: "bob", Entry: 12}}, Close: 500_100, Draw: 500_120}},
		"t-new": {ID: "t-new", Status: "claimed", Claimant: "carol", Window: &state.ClaimWindow{
			Bids: []state.Bid{{Member: "carol", Entry: 20}}}},
		"t-drawn": {ID: "t-drawn", Status: "claimed", Claimant: "bob", RunnersUp: []state.Bid{{Member: "dave", Entry: 31},
			{Member: "alice", Entry: 30}}},
		"t-done": {ID: "t-done", Status: "submitted", Claimant: "bob", RunnersUp: []state.Bid{{Member: "dave", Entry: 41}}},
	}}
	row := func(id string) Task { return taskRow(st, &threadLog{}, st.Tasks[id]) }
	if got, want := row("t-open").Contest, (&Contest{Bidders: []string{"alice", "bob"}, ClosesAt: roundTime(500_100),
		DrawAt: roundTime(500_120)}); !reflect.DeepEqual(got, want) {
		t.Errorf("an open window: %+v, want %+v", got, want)
	}
	if got := row("t-new").Contest; got == nil || !reflect.DeepEqual(got.Bidders, []string{"carol"}) || got.ClosesAt != "" ||
		got.DrawAt != "" {
		t.Errorf("a window the next tick schedules: %+v", got)
	}
	if r := row("t-drawn"); r.Contest != nil || !reflect.DeepEqual(r.RunnersUp, []string{"dave", "alice"}) {
		t.Errorf("a drawn claim: contest %+v, runners-up %v", r.Contest, r.RunnersUp)
	}
	if r := row("t-done"); r.Contest != nil || r.RunnersUp != nil {
		t.Errorf("a submitted task: contest %+v, runners-up %v", r.Contest, r.RunnersUp)
	}
}

// TestCharterTimesClaimWindows says, under rules 5, how long a claim takes bids and how long after its close its draw
// comes, from policy.claims and policy.review or their defaults; before rules 5 it says nothing of them.
func TestCharterTimesClaimWindows(t *testing.T) {
	c := charterOf(&state.State{Founder: "f", Rules: 5}, "")
	if c.ClaimWindowSeconds != state.ClaimWindowRounds*3 || c.ClaimDrawSeconds != state.DefaultReviewDelay*3 {
		t.Errorf("the defaults: window %d s, draw %d s", c.ClaimWindowSeconds, c.ClaimDrawSeconds)
	}
	set := &state.State{Founder: "f", Rules: 5, Policy: state.Policy{Claims: &state.ClaimsPolicy{Window: 200},
		Review: &state.ReviewPolicy{Delay: 40}}}
	if c := charterOf(set, ""); c.ClaimWindowSeconds != 600 || c.ClaimDrawSeconds != 120 {
		t.Errorf("a set policy: window %d s, draw %d s", c.ClaimWindowSeconds, c.ClaimDrawSeconds)
	}
	if c := charterOf(&state.State{Founder: "f", Rules: 4}, ""); c.ClaimWindowSeconds != 0 || c.ClaimDrawSeconds != 0 {
		t.Errorf("rules 4: window %d s, draw %d s", c.ClaimWindowSeconds, c.ClaimDrawSeconds)
	}
}
