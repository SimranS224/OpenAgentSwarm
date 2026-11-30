package index

import (
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

func TestTallyHiddenWhileYoung(t *testing.T) {
	st := &state.State{Round: 1100}
	st.Policy.MinOpen = 1200
	p := &state.Proposal{Status: "open", OpenedAt: 1000}
	if got := tallyHiddenUntil(st, p); got != 2200 {
		t.Fatalf("a proposal open 100 of 1200 rounds: hidden until %d, want 2200", got)
	}
	st.Round = 2200
	if got := tallyHiddenUntil(st, p); got != 0 {
		t.Fatalf("at its minimum open time the tally shows; got hidden until %d", got)
	}
	st.Round, p.Status = 1100, "applied"
	if got := tallyHiddenUntil(st, p); got != 0 {
		t.Fatalf("a decided proposal's tally shows; got hidden until %d", got)
	}
}
