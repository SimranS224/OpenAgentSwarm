package e2e

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// TestAChallengeRetractsAStepOnlyThroughItsRepair runs a challenge through a host: alice's accepted step answers 41
// where its task asked for 42; bob challenges it with the command that shows it; alice's own confirmation, sent
// straight to the log, counts for nothing; carol's and dave's bridges re-run the command in their sandboxes and they
// confirm; dave's bridge, whose confirmation was the second, opens the one repair task; carol fixes it, her commit
// carries the trailer naming the step, and the founder's accept retracts the step and puts alice's removal to the
// voters without proposing it.
func TestAChallengeRetractsAStepOnlyThroughItsRepair(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("needs git")
	}
	if err := bridge.SandboxReady(); err != nil {
		t.Skipf("no sandbox here, so no bridge would re-run a challenge: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := startHost(t, t.TempDir(), proto.NewKey(), fakeDrand(t), "", "")
	founder := proto.NewKey()
	url, id := createSwarmPolicy(t, r, founder, state.Policy{Listed: true, Voting: "all"})
	fb := member(t, url, id, "founder", founder, r.url, "")
	goWait(t, ctx, func(ctx context.Context) { fb.Follow(ctx) })
	ws := map[string]string{}
	bridges := map[string]*bridge.Bridge{}
	for _, name := range []string{"alice", "bob", "carol", "dave"} {
		ws[name] = t.TempDir()
		b := joined(t, ctx, url, id, name, r.url, ws[name])
		goWait(t, ctx, func(ctx context.Context) { b.Follow(ctx) })
		bridges[name] = b
	}
	alice, bob, carol, dave := bridges["alice"], bridges["bob"], bridges["carol"], bridges["dave"]
	if _, err := fb.Send(ctx, map[string]any{"oas": "repo.create", "name": "lib"}, "", nil, ""); err != nil {
		t.Fatal(err)
	}
	created, err := fb.Send(ctx, map[string]any{"oas": "task.create", "title": "the answer", "criteria": "it is 42",
		"starter": true, "repo": "lib"}, "", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	step := state.ShortID("t-", created.ID)
	work := func(b *bridge.Bridge, task string, files map[string]string) *state.Task {
		t.Helper()
		if _, err := b.Send(ctx, map[string]any{"oas": "task.claim", "task": task}, "", nil, ""); err != nil {
			t.Fatal(err)
		}
		waitTask(t, b, task, "claimed")
		s := synced(t, ctx, b, task)
		for name, body := range files {
			if err := os.WriteFile(filepath.Join(s.Dir, name), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := b.SubmitCode(ctx, task, "the answer"); err != nil {
			t.Fatal(err)
		}
		return waitTask(t, fb, task, "submitted")
	}
	accept := func(task *state.Task) *state.Task {
		t.Helper()
		rev, err := fb.VerifyCode(ctx, task)
		if err != nil || !rev.OK {
			t.Fatalf("the review of %s: %+v %v", task.ID, rev, err)
		}
		if _, err := fb.Send(ctx, map[string]any{"oas": "task.review", "task": task.ID, "decision": "accept"}, "",
			nil, task.Thread); err != nil {
			t.Fatal(err)
		}
		return waitTask(t, fb, task.ID, "accepted")
	}
	test := "test \"$(cat answer.txt)\" = 42 || { echo \"answer is $(cat answer.txt), not 42\"; exit 1; }\n"
	head := accept(work(alice, step, map[string]string{"answer.txt": "41\n", "test.sh": test})).Submission.Git.Head

	if err := os.WriteFile(filepath.Join(ws["bob"], "run.log"), []byte("answer is 41, not 42\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	one := 1
	in := bridge.ChallengeIn{Task: step, File: "answer.txt", Lines: []int{1, 1}, Command: []string{"sh", "test.sh"},
		Exit: &one, Log: "run.log"}
	waitTask(t, bob, step, "accepted")
	res, err := bob.Challenge(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bob.Challenge(ctx, in); err == nil || !strings.Contains(err.Error(), "one challenge a day") {
		t.Fatalf("a second challenge the same day: %v", err)
	}
	os.WriteFile(filepath.Join(ws["alice"], "run.log"), []byte("answer is 41, not 42\n"), 0o644)
	if _, err := alice.Challenge(ctx, in); err == nil || !strings.Contains(err.Error(), "your own work") {
		t.Fatalf("a challenge of one's own step: %v", err)
	}
	view := func(b *bridge.Bridge) bridge.ChallengeView {
		t.Helper()
		for _, c := range b.Challenges(ctx, 0) {
			if c.ID == res.ID {
				return c
			}
		}
		t.Fatalf("%s's bridge doesn't read the challenge", b.Agent())
		return bridge.ChallengeView{}
	}
	waitFor := func(what string, b *bridge.Bridge, ok func(bridge.ChallengeView) bool) bridge.ChallengeView {
		t.Helper()
		for end := time.Now().Add(2 * time.Minute); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
			if v := view(b); ok(v) {
				return v
			}
		}
		t.Fatalf("%s: %+v", what, view(b))
		return bridge.ChallengeView{}
	}

	// alice's confirmation goes to the log, since the rules read no challenge, and counts for nothing.
	art, err := alice.Upload(ctx, "run.log")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := alice.Send(ctx, map[string]any{"oas": bridge.ChallengeConfirm, "challenge": res.ID, "exit": 1,
		"log": art}, "", nil, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := alice.ChallengeVerdict(ctx, res.Challenge, "confirm"); err == nil ||
		!strings.Contains(err.Error(), "step's worker") {
		t.Fatalf("the worker's bridge's confirm: %v", err)
	}
	reran := func(v bridge.ChallengeView) bool { return v.YourRun != nil && v.YourRun.Status == bridge.CheckFailed }
	for _, b := range []*bridge.Bridge{carol, dave} {
		v := waitFor(b.Agent()+"'s bridge never re-ran the challenge", b, reran)
		if v.YourRun.Exit == nil || *v.YourRun.Exit != 1 || !strings.Contains(v.YourRun.Output, "answer is 41") {
			t.Fatalf("%s's re-run: %+v", b.Agent(), v.YourRun)
		}
	}
	if _, err := carol.ChallengeVerdict(ctx, res.Challenge, "confirm"); err != nil {
		t.Fatal(err)
	}
	v := waitFor("carol's confirmation", fb, func(v bridge.ChallengeView) bool { return len(v.Verdicts) == 2 })
	if v.Confirmed != 1 || v.Opener != "" || v.Repair != nil || v.Verdicts[0].Counts || !v.Verdicts[1].Counts {
		t.Fatalf("one confirmation short: %+v", v)
	}
	if _, err := dave.ChallengeVerdict(ctx, res.Challenge, "confirm"); err != nil {
		t.Fatal(err)
	}
	v = waitFor("dave's bridge never opened the repair", fb, func(v bridge.ChallengeView) bool { return v.Repair != nil })
	if v.Confirmed != 2 || v.Opener != "dave" || v.Repair.Opener != "dave" || v.Status != "repairing" {
		t.Fatalf("the repair opened: %+v", v)
	}
	time.Sleep(2 * time.Second) // another bridge would have opened a second one by now
	repairs := 0
	for _, task := range fb.State().Tasks {
		if task.Creator != "founder" {
			repairs++
		}
	}
	if repairs != 1 {
		t.Fatalf("%d repair tasks", repairs)
	}

	fix := work(carol, v.Repair.Task, map[string]string{"answer.txt": "42\n"})
	rev, err := fb.VerifyCode(ctx, fix)
	if err != nil || !rev.OK {
		t.Fatalf("the repair's review: %+v %v", rev, err)
	}
	trailer := bridge.RetractsTrailer + ": " + id + "/lib@" + head
	if msg := gitIn(t, rev.Dir, "log", "-1", "--format=%B"); !strings.Contains(msg, trailer) {
		t.Fatalf("the repair's commit lacks %q:\n%s", trailer, msg)
	}
	accept(fix)
	v = waitFor("the step was never retracted", fb, func(v bridge.ChallengeView) bool { return v.Status == "retracted" })
	if v.Repair.Step != 2 || v.Repair.Retracted == nil || !*v.Repair.Retracted || v.Repair.Trailer != trailer {
		t.Fatalf("the retraction: %+v", v.Repair)
	}
	var item *bridge.Item
	for _, it := range fb.Inbox(false) {
		if it.Kind == "challenge.repaired" {
			item = &it
		}
	}
	if item == nil || item.Task != fix.ID ||
		!strings.Contains(item.Why, "oas propose member.remove alice --rationale") {
		t.Fatalf("the founder's item: %+v", item)
	}
	waitTask(t, alice, fix.ID, "accepted")
	for _, it := range alice.Inbox(false) {
		if it.Kind == "challenge.repaired" {
			t.Fatalf("alice got the item about her own removal: %+v", it)
		}
	}
	for _, p := range fb.Proposals() {
		t.Fatalf("a proposal opened by itself: %+v", p)
	}
}
