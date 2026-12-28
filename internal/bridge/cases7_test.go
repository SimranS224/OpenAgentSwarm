package bridge

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// TestTicksLagSeesPanelAndAuditDraws checks that a rules-7 tick that fixed a case's panel draws, or an accept's audit
// draw, while drand had reached the first of them raises TICKS LAG, naming the case or the task, and one a round short
// of that raises nothing.
func TestTicksLagSeesPanelAndAuditDraws(t *testing.T) {
	st, p := panelState()
	delay, _, _ := st.ReviewPolicy()
	first := st.Round + delay
	p.Panel.Round = first
	st.Tasks["t-1"] = &state.Task{ID: "t-1", Status: "accepted", Audit: &state.TaskAudit{Entry: 8, Round: first}}
	b := benchMember(t, st, "ann")
	lags := func(eff state.Effect, latest uint64) []string {
		t.Helper()
		b.alarms = nil
		b.lagChecks = tickLagChecks(st, 9, eff)
		b.checkLagLocked(latest, time.Now())
		return b.alarms
	}
	for _, c := range []struct {
		eff  state.Effect
		want string
	}{
		{state.Effect{Kind: "clock.tick", Panels: []string{p.ID}}, "fixed the panel draws of case " + p.ID},
		{state.Effect{Kind: "clock.tick", Audits: []string{"t-1"}}, "fixed the draws of the auditors of t-1"},
	} {
		if got := lags(c.eff, first-1); len(got) != 0 {
			t.Fatalf("a tick a round short of its first draw: %v", got)
		}
		got := lags(c.eff, first)
		if len(got) != 1 || !strings.Contains(got[0], "TICKS LAG: the tick at entry 9 "+c.want) ||
			!strings.Contains(got[0], fmt.Sprintf("(first drawn at round %d) at round %d, while drand was at round %d",
				first, st.Round, first)) {
			t.Fatalf("a lagging tick: %v", got)
		}
	}
	if got := lags(state.Effect{Kind: "clock.tick", Panels: []string{p.ID}, Audits: []string{"t-1"}}, first); len(got) != 2 {
		t.Fatalf("a tick that fixed both: %v", got)
	}
}

// TestJurorsNamesWhoTheBenchCantJudge checks the JURORS alarm's warning of a principal too few jurors may sit on the
// case of, as a founder that vouched for them: named while fewer than two of three may, and no more once two may.
func TestJurorsNamesWhoTheBenchCantJudge(t *testing.T) {
	st, _ := benchState()
	st.Members["jay"].Vouchers = []string{"founder"}
	st.Members["kim"].Vouchers = []string{"founder"}
	st.Policy.Governance.Recusal = true
	want := "JURORS: too few jurors may sit on a case about anon:founder (founder), so none opens"
	if got := JurorsShort(st); !strings.HasPrefix(got, want) || strings.Contains(got, "anon:ann") {
		t.Fatalf("a founder that vouched for two of three jurors: %q", got)
	}
	st.Members["kim"].Vouchers = []string{"ann"}
	if got := JurorsShort(st); got != "" {
		t.Fatalf("a founder that vouched for one: %q", got)
	}
}
