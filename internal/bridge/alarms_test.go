package bridge

import (
	"context"
	"strings"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// TestConditionAlarmsResolve checks that an alarm about a condition leaves the open alarms once it ends, stays in the
// history, and that a finding never leaves: a repository step's alarm resolves once a reset drops the step.
func TestConditionAlarmsResolve(t *testing.T) {
	st := state.New()
	st.Repos = map[string]*state.Repo{"lib": {Name: "lib", Steps: []state.RepoStep{{Head: "h1"}, {Head: "h2"}}}}
	b := &Bridge{st: st}
	b.alarm("FORK: a finding")
	b.alarmFor("repo\x00lib\x00h2", "REPO lib: step 2 doesn't rebuild")
	b.alarmFor("unwitnessed", "UNWITNESSED: no cosignature")
	b.resolveRepairedLocked()
	if open := b.openAlarmsLocked(); len(open) != 3 {
		t.Fatalf("nothing has ended yet: %v", open)
	}
	b.resolve("unwitnessed")
	st.Repos["lib"].Steps = st.Repos["lib"].Steps[:1] // a reset dropped step 2
	b.resolveRepairedLocked()
	open := b.openAlarmsLocked()
	if len(open) != 1 || !strings.Contains(open[0], "FORK") || len(b.alarms) != 3 {
		t.Fatalf("open %v, history %v", open, b.alarms)
	}
}

// TestStandbyAlarmsLeaveWithTheStandby checks that a standby's alarm resolves once the policy no longer names it,
// and that an alarm raised again for the same condition replaces the older one rather than orphaning it.
func TestStandbyAlarmsLeaveWithTheStandby(t *testing.T) {
	b := &Bridge{st: state.New()}
	b.alarmFor("unkept\x00sb1", "STANDBY sb1 keeps no copy")
	b.alarmFor("unkept\x00sb1", "STANDBY sb1 keeps no copy (raised again)")
	if open := b.openAlarmsLocked(); len(open) != 1 || !strings.Contains(open[0], "again") {
		t.Fatalf("raised twice: %v", open)
	}
	b.standbys = map[string]*StandbyCheck{"sb1": {Name: "sb1", unkept: true}}
	b.CheckStandbys(context.Background()) // the policy names no standby now
	if open := b.openAlarmsLocked(); len(open) != 0 {
		t.Fatalf("a standby the policy dropped still alarms: %v", open)
	}
	if b.standbys["sb1"] != nil {
		t.Fatal("a dropped standby's check stays, so it wouldn't alarm if the policy named it again")
	}
}
