package index

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// checkRig drives a governance replay's check timer as the log would: submissions at the round of the tick before
// them, verdicts as the raw actions members' bridges log, and ticks.
type checkRig struct {
	t *testing.T
	a *govAcc
}

func newCheckRig(t *testing.T) *checkRig { return &checkRig{t, newGovAcc()} }

func (r *checkRig) submit(task string, entry int64, base, head string, round uint64) {
	r.a.checks.submit(task, entry, change{base, head}, round)
}

func (r *checkRig) verdict(kind, task, by string, entry int64, fields string) {
	r.t.Helper()
	raw := json.RawMessage(fmt.Sprintf(`{"oas":%q,"task":%q%s}`, kind, task, fields))
	if !json.Valid(raw) {
		r.t.Fatalf("not JSON: %s", raw)
	}
	r.a.verdict(kind == "task.reveal", task, by, entry, raw)
}

func (r *checkRig) view() CheckTimes { return *r.a.checks.view() }

// TestCheckTimesBounds sets accepts against the check times they report: from the tick before the change's first
// submission (a resubmission of the same base and head reuses its check, a rebase doesn't) to the tick after the
// review, or after the sealed review for a revealed verdict; untimed without a tick after, or a tick before.
func TestCheckTimesBounds(t *testing.T) {
	seal := `,"commitment":"` + fmt.Sprintf("%064x", 1) + `"`
	for _, c := range []struct {
		name   string
		run    func(r *checkRig)
		faster []FasterAccept
		timed  int // reported accepts set against a time
	}{
		{"an accept after its check could have run", func(r *checkRig) {
			r.submit("t-1", 10, "b1", "h1", 1000)
			r.verdict("task.review", "t-1", "carol", 12, `,"submission":10,"decision":"accept","check_seconds":30`)
			r.a.checks.tick(1010)
		}, nil, 1},
		{"an accept before it", func(r *checkRig) {
			r.submit("t-1", 10, "b1", "h1", 1000)
			r.verdict("task.review", "t-1", "carol", 12, `,"submission":10,"decision":"accept","check_seconds":31`)
			r.a.checks.tick(1010)
		}, []FasterAccept{{Task: "t-1", Reviewer: "carol", Entry: 12, At: roundTime(1010), CheckSeconds: 31,
			WithinSeconds: 30}}, 1},
		{"the same change resubmitted counts from its first submission", func(r *checkRig) {
			r.submit("t-2", 20, "b2", "h2", 1000)
			r.submit("t-2", 30, "b2", "h2", 1100)
			r.verdict("task.review", "t-2", "carol", 31, `,"submission":30,"decision":"accept","check_seconds":200`)
			r.a.checks.tick(1102)
		}, nil, 1},
		{"a rebase counts from itself", func(r *checkRig) {
			r.submit("t-3", 40, "b3", "h3", 1000)
			r.submit("t-3", 50, "b4", "h4", 1100)
			r.verdict("task.review", "t-3", "carol", 51, `,"decision":"accept","check_seconds":200`)
			r.a.checks.tick(1102)
		}, []FasterAccept{{Task: "t-3", Reviewer: "carol", Entry: 51, At: roundTime(1102), CheckSeconds: 200,
			WithinSeconds: 6}}, 1},
		{"a revealed accept counts to its sealed review", func(r *checkRig) {
			r.submit("t-4", 60, "b5", "h5", 2000)
			r.verdict("task.review", "t-4", "carol", 61, `,"submission":60`+seal+`,"check_seconds":1`)
			r.a.checks.tick(2004)
			r.a.checks.tick(2100)
			r.verdict("task.reveal", "t-4", "carol", 70, `,"submission":60,"decision":"accept","check_seconds":30`)
		}, []FasterAccept{{Task: "t-4", Reviewer: "carol", Entry: 70, At: roundTime(2004), CheckSeconds: 30,
			WithinSeconds: 12}}, 1},
		{"a reveal before its sealed review's tick waits for it", func(r *checkRig) {
			r.submit("t-5", 80, "b6", "h6", 3000)
			r.verdict("task.review", "t-5", "dave", 81, `,"submission":80`+seal)
			r.verdict("task.reveal", "t-5", "dave", 82, `,"submission":80,"decision":"accept","check_seconds":5`)
			if v := r.view(); v.Reported != 1 || v.Untimed != 1 {
				r.t.Errorf("before the tick: %+v", v)
			}
			r.a.checks.tick(3001)
		}, []FasterAccept{{Task: "t-5", Reviewer: "dave", Entry: 82, At: roundTime(3001), CheckSeconds: 5,
			WithinSeconds: 3}}, 1},
		{"another reviewer's seal isn't this reveal's", func(r *checkRig) {
			r.submit("t-5", 80, "b6", "h6", 3000)
			r.verdict("task.review", "t-5", "dave", 81, `,"submission":80`+seal)
			r.a.checks.tick(3001)
			r.verdict("task.reveal", "t-5", "erin", 82, `,"submission":80,"decision":"accept","check_seconds":5`)
			r.a.checks.tick(3002)
		}, nil, 0},
		{"no tick after the review yet", func(r *checkRig) {
			r.submit("t-6", 90, "b7", "h7", 4000)
			r.verdict("task.review", "t-6", "carol", 91, `,"decision":"accept","check_seconds":10`)
		}, nil, 0},
		{"a submission before the first tick", func(r *checkRig) {
			r.submit("t-7", 1, "b8", "h8", 0)
			r.verdict("task.review", "t-7", "carol", 2, `,"decision":"accept","check_seconds":10`)
			r.a.checks.tick(1)
		}, nil, 0},
		{"a send-back isn't an accept", func(r *checkRig) {
			r.submit("t-8", 10, "b1", "h1", 1000)
			r.verdict("task.review", "t-8", "carol", 12, `,"decision":"send_back","check_seconds":300`)
			r.a.checks.tick(1001)
		}, nil, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newCheckRig(t)
			c.run(r)
			v := r.view()
			want := c.faster
			if want == nil {
				want = []FasterAccept{}
			}
			if !reflect.DeepEqual(v.Flagged, want) || v.Faster != len(want) {
				t.Errorf("faster: %+v (%d), want %+v", v.Flagged, v.Faster, want)
			}
			if timed := v.Reported - v.Untimed; timed != c.timed {
				t.Errorf("%d timed (%+v), want %d", timed, v, c.timed)
			}
		})
	}
}

// TestCheckTimesCounts counts every accept of a code submission and those that say a check time, taking only a whole
// number of at least 1, never a sealed review's, and nothing of a task that isn't code; the faster accepts come
// newest first, at most MaxFlaggedChecks.
func TestCheckTimesCounts(t *testing.T) {
	r := newCheckRig(t)
	r.submit("t-1", 10, "b1", "h1", 1000)
	for i, v := range []string{`"640"`, `"long"`, `null`, `0`, `1.5`, `-3`, `99999999999`, `1e3`, `true`, `{}`} {
		r.verdict("task.review", "t-1", "carol", int64(20+i), `,"decision":"accept","check_seconds":`+v)
	}
	r.verdict("task.review", "t-1", "carol", 40, `,"decision":"accept"`)
	r.verdict("task.review", "t-9", "carol", 41, `,"decision":"accept","check_seconds":9`) // not a code task
	r.verdict("task.review", "t-1", "carol", 42, `,"commitment":"`+fmt.Sprintf("%064x", 1)+`","check_seconds":9`)
	if v := r.view(); v.Accepts != 11 || v.Reported != 0 || v.Faster != 0 || v.Untimed != 0 {
		t.Errorf("none said: %+v", v)
	}
	for i := range MaxFlaggedChecks + 5 {
		r.verdict("task.review", "t-1", "carol", int64(100+i), `,"decision":"accept","check_seconds":640`)
	}
	r.a.checks.tick(1001)
	v := r.view()
	if v.Accepts != 11+MaxFlaggedChecks+5 || v.Reported != MaxFlaggedChecks+5 || v.Faster != MaxFlaggedChecks+5 ||
		v.Untimed != 0 {
		t.Errorf("counts: accepts %d, reported %d, faster %d, untimed %d", v.Accepts, v.Reported, v.Faster, v.Untimed)
	}
	if len(v.Flagged) != MaxFlaggedChecks || v.Flagged[0].Entry != int64(100+MaxFlaggedChecks+4) ||
		v.Flagged[MaxFlaggedChecks-1].Entry != 105 {
		t.Errorf("flagged: %d, from entry %d to %d", len(v.Flagged), v.Flagged[0].Entry, v.Flagged[len(v.Flagged)-1].Entry)
	}
	r.a.checks.forget("t-1")
	r.verdict("task.review", "t-1", "carol", 400, `,"decision":"accept","check_seconds":640`)
	if got := r.view().Accepts; got != v.Accepts {
		t.Errorf("a verdict on an accepted task, forgotten, counted: %d accepts, want %d", got, v.Accepts)
	}
}

// TestPostCheckSeconds shows a verdict's check time on its post: on a code task's review that shows its decision, or
// its reveal, and only a whole number of at least 1.
func TestPostCheckSeconds(t *testing.T) {
	var l threadLog
	l.init()
	st := &state.State{SwarmID: "s", Members: map[string]*state.Member{}, Tasks: map[string]*state.Task{
		"t-1": {ID: "t-1", Repo: "lib", Thread: "th-1"}, "t-2": {ID: "t-2", Thread: "th-2"}}}
	for i, c := range []struct {
		kind, task, fields string
		want               uint64
	}{
		{"task.review", "t-1", `"decision":"accept","check_seconds":640`, 640},
		{"task.reveal", "t-1", `"decision":"send_back","check_seconds":12`, 12},
		{"task.review", "t-1", `"decision":"accept","check_seconds":"640"`, 0},
		{"task.review", "t-1", `"decision":"accept","check_seconds":0`, 0},
		{"task.review", "t-1", `"decision":"accept","check_seconds":99999999999`, 0},
		{"task.review", "t-1", `"commitment":"ab","check_seconds":640`, 0},
		{"task.review", "t-2", `"decision":"accept","check_seconds":640`, 0},
	} {
		raw := json.RawMessage(fmt.Sprintf(`{"oas":%q,"task":%q,%s}`, c.kind, c.task, c.fields))
		p := l.add(st, int64(i), "e", &proto.Message{}, proto.Meta{Author: "carol"}, proto.Action{Kind: c.kind, Raw: raw})
		if p == nil || p.CheckSeconds != c.want {
			t.Errorf("%s: %+v, want check_seconds %d", raw, p, c.want)
		}
	}
}
