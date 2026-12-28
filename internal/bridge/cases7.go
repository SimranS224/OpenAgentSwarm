package bridge

import (
	"maps"
	"slices"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// tickLagChecks are the TICKS LAG checks of a tick at entry index for every draw it fixed: reviews', claim windows', case
// panels' and auditors'.
func tickLagChecks(st *state.State, index int64, eff state.Effect) []lagCheck {
	var out []lagCheck
	if c, ok := drawLagCheck(st, index, eff.Scheduled); ok {
		out = append(out, c)
	}
	if c, ok := windowLagCheck(st, index, eff.Windows); ok {
		out = append(out, c)
	}
	return append(out, caseLagChecks(st, index, eff)...)
}

// caseLagChecks are the TICKS LAG checks of a rules-7 tick at entry index for the draws it fixed: its cases' panels' and
// its accepts' auditors', each first drawn at a round drand must not have reached yet, or the host could see whom the
// draw picks while it could still choose the entry the draw reads, or tell a member when to file.
func caseLagChecks(st *state.State, index int64, eff state.Effect) []lagCheck {
	panels := lagCheck{index: index, round: st.Round, at: time.Now(), panels: true}
	for _, id := range eff.Panels {
		if p := st.Proposals[id]; p != nil && p.Panel != nil && p.Panel.Round > 0 {
			panels.tasks, panels.first = append(panels.tasks, id), append(panels.first, p.Panel.Round)
		}
	}
	audits := lagCheck{index: index, round: st.Round, at: time.Now(), audits: true}
	for _, id := range eff.Audits {
		if t := st.Tasks[id]; t != nil && t.Audit != nil && t.Audit.Round > 0 {
			audits.tasks, audits.first = append(audits.tasks, id), append(audits.first, t.Audit.Round)
		}
	}
	var out []lagCheck
	for _, c := range []lagCheck{panels, audits} {
		if len(c.tasks) > 0 {
			out = append(out, c)
		}
	}
	return out
}

// maxUnseatable bounds the principals the JURORS alarm names as those too few jurors may judge.
const maxUnseatable = 5

// firstAgent is principal's first current agent, by id.
func firstAgent(st *state.State, principal string) string {
	for _, id := range slices.Sorted(maps.Keys(st.Members)) {
		if m := st.Members[id]; m.Principal == principal && !m.Left && !m.Removed {
			return id
		}
	}
	return ""
}
