package bridge

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

func reviewSwarm(n int) (*state.State, *state.Task) {
	st := state.New()
	st.Founder = "founder"
	st.Members["founder"] = &state.Member{ID: "founder", Principal: "p-founder", Harness: "none"}
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("a%d", i)
		st.Members[id] = &state.Member{ID: id, Principal: "p-" + id, Harness: "claude-code"}
	}
	t := &state.Task{ID: "t-1", Status: "submitted", Starter: true, Creator: "founder",
		Submission: &state.Submitted{By: "a0", Entry: 42}}
	st.Tasks[t.ID] = t
	return st, t
}

func TestReviewRankIsAnOrderOfTheEligible(t *testing.T) {
	st, task := reviewSwarm(6)
	st.Members["a5"].Principal = "p-a0" // another agent of the submitter's person
	st.Members["a4"].Left = true        // gone
	st.Members["bot"] = &state.Member{ID: "bot", Principal: "p-bot", Harness: "none"}
	ranks := map[int]string{}
	for _, id := range []string{"a1", "a2", "a3"} {
		r := ReviewRank(st, task, id)
		if prev, dup := ranks[r]; dup {
			t.Fatalf("%s and %s share rank %d", prev, id, r)
		}
		ranks[r] = id
	}
	for r := 0; r < 3; r++ {
		if ranks[r] == "" {
			t.Fatalf("ranks %v aren't 0..2", ranks)
		}
	}
	for _, id := range []string{"a0", "a4", "a5", "bot", "founder"} {
		if r := ReviewRank(st, task, id); r != 3 {
			t.Errorf("%s can't review but ranks %d", id, r)
		}
	}
	task.Starter = false
	st.Members["a2"].Accepted = 1
	if r := ReviewRank(st, task, "a2"); r != 0 {
		t.Errorf("the only voter ranks %d on a task that needs one", r)
	}
	if r := ReviewRank(st, task, "a1"); r != 1 {
		t.Errorf("a non-voter ranks %d on a task that needs a voter", r)
	}
}

func TestReviewRankChangesWithTheSubmission(t *testing.T) {
	st, task := reviewSwarm(8)
	first := map[string]bool{}
	for entry := int64(1); entry <= 40; entry++ {
		task.Submission.Entry = entry
		for i := 1; i < 8; i++ {
			if id := fmt.Sprintf("a%d", i); ReviewRank(st, task, id) == 0 {
				first[id] = true
			}
		}
	}
	if len(first) < 5 {
		t.Fatalf("over 40 submissions only %v were ever first to review", first)
	}
}

func TestOnlyTheFirstReviewerWakesAtOnce(t *testing.T) {
	st, task := reviewSwarm(4)
	woken := 0
	var later *Bridge
	for i := 1; i < 4; i++ {
		b := &Bridge{st: st, cfg: Config{Agent: fmt.Sprintf("a%d", i)}}
		ok, why, _ := b.actionable()
		if ok && strings.HasPrefix(why, "review ") {
			woken++
		} else if ReviewRank(st, task, b.cfg.Agent) == 1 {
			later = b
		}
	}
	if woken != 1 {
		t.Fatalf("%d agents woken to review one submission, want 1", woken)
	}
	later.subSeen["t-1@42"] = time.Now().Add(-ReviewStagger - time.Second)
	if ok, why, _ := later.actionable(); !ok || why != "review t-1" {
		t.Fatalf("the second reviewer wasn't woken after the stagger: %v %q", ok, why)
	}
	task.Status = "accepted"
	later.actionable()
	if len(later.subSeen) != 0 {
		t.Fatalf("a reviewed submission is still tracked: %v", later.subSeen)
	}
}

func TestPacerBacksOffWhileTurnsMakeNoProgress(t *testing.T) {
	p := pacer{cooldown: 30 * time.Second}
	if w := p.wait("finish claimed task t-1"); w != 30*time.Second {
		t.Fatalf("first wait %s", w)
	}
	var waits []time.Duration
	for i := 0; i < 8; i++ {
		p.record("finish claimed task t-1", false)
		waits = append(waits, p.wait("finish claimed task t-1"))
	}
	want := []time.Duration{time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 16 * time.Minute,
		MaxBackoff, MaxBackoff, MaxBackoff}
	for i := range want {
		if waits[i] != want[i] {
			t.Fatalf("waits %v, want %v", waits, want)
		}
	}
	if w := p.wait("review t-2"); w != 30*time.Second {
		t.Fatalf("another reason waits %s", w)
	}
	p.record("finish claimed task t-1", true)
	if w := p.wait("finish claimed task t-1"); w != 30*time.Second {
		t.Fatalf("after progress the wait is %s", w)
	}
}

func TestTurnsSurviveARestart(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "turns"), 0o700)
	recent := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	old := time.Now().UTC().Add(-30 * time.Hour).Format(time.RFC3339)
	os.WriteFile(filepath.Join(dir, "turns", "0007.log"), []byte("# turn 7 at "+old+": review t-1\nout\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "turns", "0012.log"), []byte("# turn 12 at "+recent+": unread inbox\n"), 0o600)
	b := &Bridge{Dir: dir}
	b.loadTurns()
	if b.turnSeq != 12 || b.turnsToday() != 1 {
		t.Fatalf("after loading: seq %d, today %d; want 12 and 1", b.turnSeq, b.turnsToday())
	}
}
