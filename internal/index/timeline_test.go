package index

import (
	"reflect"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// TestRepoLives lists a repository's accepted changes in the order they were submitted, a reset's dropped ones with
// when it applied, each with the time of the accept that followed its submission: a task accepted, dropped by a reset
// and accepted again has a time for each of its changes.
func TestRepoLives(t *testing.T) {
	var l threadLog
	l.init()
	l.tick(40, 1000)
	l.tick(100, 2000)
	post := func(thread string, index int64, kind, decision string) {
		l.threads[thread] = append(l.threads[thread], &Post{Index: index, Kind: kind, Decision: decision, Time: l.timeAt(index)})
	}
	post("th-a", 10, "task.submit", "")
	post("th-a", 12, "task.review", "accept")
	post("th-b", 20, "task.submit", "")
	post("th-b", 22, "task.review", "reject")
	post("th-b", 30, "task.submit", "")
	post("th-b", 33, "task.review", "accept")
	post("th-b", 50, "task.submit", "")
	post("th-b", 55, "task.review", "accept")
	l.accepted["th-b"] = 55

	st := &state.State{
		Tasks: map[string]*state.Task{
			"t-a": {ID: "t-a", Thread: "th-a", Submission: &state.Submitted{By: "alice", Entry: 10}},
			"t-b": {ID: "t-b", Thread: "th-b", Submission: &state.Submitted{By: "bob", Entry: 50}},
		},
		Repos: map[string]*state.Repo{
			"z": {Name: "z", Steps: []state.RepoStep{}},
			"lib": {Name: "lib", Head: "h3",
				Steps:  []state.RepoStep{{Head: "h1", Task: "t-a", Entry: 10}, {Head: "h3", Task: "t-b", Entry: 50}},
				Resets: []state.RepoReset{{Round: 7, Kept: 1, Dropped: []state.RepoStep{{Head: "h2", Task: "t-b", Entry: 30}}}}},
		},
	}
	got := repoLives(st, &l)
	at1, at2 := roundTime(1000), roundTime(2000)
	want := []RepoLife{
		{Name: "lib", Steps: []StepLife{
			{Head: "h1", Task: "t-a", Author: "alice", At: at1},
			{Head: "h2", Task: "t-b", Author: "bob", At: at1, Dropped: roundTime(7)},
			{Head: "h3", Task: "t-b", Author: "bob", At: at2},
		}},
		{Name: "z", Steps: []StepLife{}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("repoLives:\n got %+v\nwant %+v", got, want)
	}
}

func TestAcceptedAtFallsBackToTheLatestAccept(t *testing.T) {
	var l threadLog
	l.init()
	l.tick(100, 1000)
	l.accepted["th"] = 40
	if got := acceptedAt(&l, "th", 30); got != roundTime(1000) {
		t.Errorf("a thread trimmed of its review still has the accept the log recorded: %q", got)
	}
	if got := acceptedAt(&l, "th", 45); got != "" {
		t.Errorf("an accept before the submission isn't its accept: %q", got)
	}
}

// TestTimedEntries counts a post in the hours only once a tick has timed it, and says how far the timed entries reach.
func TestTimedEntries(t *testing.T) {
	var l threadLog
	l.init()
	if got := l.ticks.covered(); got != 0 {
		t.Fatalf("no tick yet times nothing: %d", got)
	}
	l.tick(40, 1000)
	l.pending = append(l.pending, &Post{Index: 41, Kind: "task.claim"})
	claimed := func() (n int) {
		for _, d := range l.hours {
			n += d.Claimed
		}
		return n
	}
	if got, n := l.ticks.covered(), claimed(); got != 41 || n != 0 {
		t.Fatalf("a claim after the latest tick: timed %d, %d counted; want 41 and 0", got, n)
	}
	l.tick(45, 1001)
	if got, n := l.ticks.covered(), claimed(); got != 46 || n != 1 {
		t.Fatalf("the tick after the claim: timed %d, %d counted; want 46 and 1", got, n)
	}
}
