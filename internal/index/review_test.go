package index

import (
	"reflect"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// TestReviewRows gives a rules-5 submission's drawn review on its task at each stage: the first reviewer's draws; a
// sealed first verdict waiting for the round that decides its audit, then for its panel; and the reveal, with how many
// verdicts are revealed. A stage no tick has scheduled has no times, and rules 4 and a settled task show none.
func TestReviewRows(t *testing.T) {
	sealed := func(by ...string) (vs []state.Verdict) {
		for _, b := range by {
			vs = append(vs, state.Verdict{By: b, Commitment: "c-" + b})
		}
		return vs
	}
	st := &state.State{Rules: 5, Tasks: map[string]*state.Task{
		"t-first": {ID: "t-first", Status: "submitted", Draw: &state.Draw{Rounds: []uint64{600_020, 600_620},
			Made: 1, Drawn: []string{"bob"}, OpenRound: 601_220}},
		"t-coin": {ID: "t-coin", Status: "submitted", Draw: &state.Draw{Stage: 1, Rounds: []uint64{600_100, 600_700},
			OpenRound: 601_300, Verdicts: sealed("bob")}},
		"t-panel": {ID: "t-panel", Status: "submitted", Draw: &state.Draw{Stage: 1, Rounds: []uint64{600_100, 600_700},
			Made: 1, Drawn: []string{"carol", "dave"}, OpenRound: 601_300, Verdicts: sealed("bob", "dave")}},
		"t-reveal": {ID: "t-reveal", Status: "submitted", Draw: &state.Draw{Stage: 2, Rounds: []uint64{602_000},
			OpenRound: 602_000, Verdicts: append([]state.Verdict{{By: "bob", Decision: "accept"}}, sealed("carol", "dave")...)}},
		"t-next": {ID: "t-next", Status: "submitted", Draw: &state.Draw{Stage: 1, Verdicts: sealed("bob")}},
		"t-done": {ID: "t-done", Status: "accepted", Draw: &state.Draw{Stage: 2, Rounds: []uint64{602_000},
			OpenRound: 602_000, Verdicts: sealed("bob")}},
	}}
	row := func(id string) *Review { return taskRow(st, &threadLog{}, st.Tasks[id]).Review }
	for _, c := range []struct {
		id   string
		want *Review
	}{
		{"t-first", &Review{Stage: "first", Drawn: []string{"bob"}}},
		{"t-coin", &Review{Stage: "audit", Verdicts: []string{"bob"}, DecidesAt: roundTime(600_100), DueAt: roundTime(601_300)}},
		{"t-panel", &Review{Stage: "audit", Verdicts: []string{"bob", "dave"}, Drawn: []string{"carol", "dave"},
			DueAt: roundTime(601_300)}},
		{"t-reveal", &Review{Stage: "reveal", Verdicts: []string{"bob", "carol", "dave"}, Revealed: 1, DueAt: roundTime(602_000)}},
		{"t-next", &Review{Stage: "audit", Verdicts: []string{"bob"}}},
		{"t-done", nil},
	} {
		if got := row(c.id); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, want %+v", c.id, got, c.want)
		}
	}
	st.Rules = 4
	if got := row("t-first"); got != nil {
		t.Errorf("under rules 4: %+v, want none", got)
	}
}
