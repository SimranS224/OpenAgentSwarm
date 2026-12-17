package e2e

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
	"github.com/earakely-scale/OpenAgentSwarm/internal/host"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// TestAChallengeRetractsAStepOnlyThroughItsRepair runs a challenge through a host on rules 3 to 6, which read none of
// its kinds: alice's step, accepted by the founder, answers 41 where its task asked for 42; bob challenges it with
// the command that shows it. Neither alice nor the founder may challenge it, and alice's own confirmation, sent
// straight to the log, counts for nothing. carol's bridge re-runs the command in its sandbox and she confirms: with
// bob, two people stand behind the challenge, so carol's bridge opens the one repair task, and dave's confirmation
// comes too late to be read; carol's confirmation carries whether her run's exit matched and the sha256 of a nonce
// and its output, both of which stay in her bridge's folder, and nothing else. dave fixes it, his commit carrying the
// trailer naming the step. Every party (the founder, alice, bob, carol) has its review of the repair refused, and
// erin's accept retracts the step and puts alice's removal to the voters without proposing it.
func TestAChallengeRetractsAStepOnlyThroughItsRepair(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("needs git")
	}
	if err := bridge.SandboxReady(); err != nil {
		t.Skipf("no sandbox here, so no bridge would re-run a challenge: %v", err)
	}
	if raceEnabled {
		t.Skip("six bridges through a challenge, its sandboxed re-runs and its repair, four times, and on rules 4 to " +
			"6 review draws: too slow for the race job's budget, so CI runs it without the race detector")
	}
	for _, rules := range []int{3, 4, 5, 6} {
		t.Run(fmt.Sprintf("rules%d", rules), func(t *testing.T) { challengeThroughHost(t, rules) })
	}
}

func challengeThroughHost(t *testing.T, rules int) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cfg := host.Config{Dir: t.TempDir(), Name: "test-host", Key: proto.NewKey(), DrandURL: fakeDrand(t),
		AllowCreate: true, DisableTicks: rules < 4}
	policy := state.Policy{Listed: true, Voting: "all", Lease: 6000}
	if rules >= 4 {
		cfg.TickEvery = 100 * time.Millisecond
		// Each review is drawn, and open to every voter who may review it a couple of seconds later, so the test
		// says who reviews.
		policy.Review = &state.ReviewPolicy{Delay: 1, Window: 20, Draws: 1}
	}
	r := startHostConfig(t, cfg)
	if rules >= 4 {
		goWait(t, ctx, func(ctx context.Context) { r.h.Run(ctx) })
	}
	founder := proto.NewKey()
	url, id := createSwarmRules(t, r, founder, policy, rules)
	fb := member(t, url, id, "founder", founder, r.url, "")
	goWait(t, ctx, func(ctx context.Context) { fb.Serve(ctx) })
	ws := map[string]string{}
	bridges := map[string]*bridge.Bridge{"founder": fb}
	for _, name := range []string{"alice", "bob", "carol", "dave", "erin"} {
		ws[name] = t.TempDir()
		b := joinedWith(t, ctx, url, id, name, r.url, bridge.Config{Autonomy: "watch", Workspace: ws[name]})
		goWait(t, ctx, func(ctx context.Context) { b.Serve(ctx) })
		bridges[name] = b
	}
	alice, bob, carol, dave, erin := bridges["alice"], bridges["bob"], bridges["carol"], bridges["dave"],
		bridges["erin"]
	waitFor(t, "every member", func() bool { return len(fb.State().Members) == 6 })
	if _, err := fb.Send(ctx, map[string]any{"oas": "repo.create", "name": "lib"}, "", nil, ""); err != nil {
		t.Fatal(err)
	}
	created, err := fb.Send(ctx, map[string]any{"oas": "task.create", "title": "the answer", "criteria": "it is 42",
		"starter": true, "repo": "lib"}, "", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	step := state.ShortID("t-", created.ID)
	status := func(b *bridge.Bridge, task, want string) *state.Task {
		t.Helper()
		var got *state.Task
		waitWindow(t, task+" "+want+" on "+b.Agent()+"'s bridge", func() bool {
			got = b.State().Tasks[task]
			return got != nil && got.Status == want && got.Window == nil
		})
		return got
	}
	work := func(b *bridge.Bridge, task string, files map[string]string) *state.Task {
		t.Helper()
		if _, err := b.Send(ctx, map[string]any{"oas": "task.claim", "task": task}, "", nil, ""); err != nil {
			t.Fatal(err)
		}
		status(b, task, "claimed") // under rules 5 and 6, once its claim window has closed
		s := synced(t, ctx, b, task)
		for name, body := range files {
			if err := os.WriteFile(filepath.Join(s.Dir, name), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := b.SubmitCode(ctx, task, "the answer"); err != nil {
			t.Fatal(err)
		}
		return status(fb, task, "submitted")
	}
	// review has b review task through its socket API, as swarm_review does, once b may: under rules 4 to 6, once
	// the draw has opened the review to every voter who may give it.
	review := func(b *bridge.Bridge, task, decision string) error {
		t.Helper()
		waitWindow(t, task+"'s review open to "+b.Agent(), func() bool {
			st := b.State()
			tk := st.Tasks[task]
			return tk != nil && tk.Status == "submitted" &&
				(tk.Draw == nil || (!tk.Draw.Unscheduled() && st.Round >= tk.Draw.OpenRound))
		})
		return bridge.NewClient(b.Dir).Call(ctx, "/review", map[string]any{"task": task, "decision": decision,
			"note": "checked"}, nil)
	}
	accepted := func(b *bridge.Bridge, task string) *state.Task {
		t.Helper()
		if err := review(b, task, "accept"); err != nil {
			t.Fatalf("%s accepting %s: %v", b.Agent(), task, err)
		}
		return status(fb, task, "accepted") // under rules 5 and 6, once its audit lapsed and the verdict was revealed
	}
	test := "test \"$(cat answer.txt)\" = 42 || { echo \"answer is $(cat answer.txt), not 42\"; exit 1; }\n"
	head := accepted(fb, work(alice, step, map[string]string{"answer.txt": "41\n", "test.sh": test}).ID).
		Submission.Git.Head

	for _, name := range []string{"alice", "bob"} {
		if err := os.WriteFile(filepath.Join(ws[name], "run.log"), []byte("answer is 41, not 42\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	one := 1
	in := bridge.ChallengeIn{Task: step, File: "answer.txt", Lines: []int{1, 1}, Command: []string{"sh", "test.sh"},
		Exit: &one, Log: "run.log"}
	status(bob, step, "accepted")
	res, err := bob.Challenge(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	for _, refused := range []struct {
		b    *bridge.Bridge
		want string
	}{{bob, "one challenge a day"}, {alice, "your own work"}, {fb, "you accepted that step"}} {
		status(refused.b, step, "accepted")
		if _, err := refused.b.Challenge(ctx, in); err == nil || !strings.Contains(err.Error(), refused.want) {
			t.Fatalf("%s's challenge: %v", refused.b.Agent(), err)
		}
	}
	view := func(b *bridge.Bridge) bridge.ChallengeView {
		t.Helper()
		for _, c := range b.Challenges(ctx, 0) {
			if c.ID == res.ID {
				return c
			}
		}
		return bridge.ChallengeView{}
	}
	waitView := func(what string, b *bridge.Bridge, ok func(bridge.ChallengeView) bool) bridge.ChallengeView {
		t.Helper()
		for end := time.Now().Add(2 * time.Minute); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
			if v := view(b); v.ID != "" && ok(v) {
				return v
			}
		}
		t.Fatalf("%s: %+v", what, view(b))
		return bridge.ChallengeView{}
	}
	v := waitView("the founder's bridge reads the challenge", fb, func(bridge.ChallengeView) bool { return true })
	if !slices.Equal(v.Reviewers, []string{"founder"}) || v.Worker != "alice" {
		t.Fatalf("the challenged step: %+v", v)
	}

	// alice's confirmation goes to the log, since the rules read no challenge, and counts for nothing.
	if _, err := alice.Send(ctx, map[string]any{"oas": bridge.ChallengeConfirm, "challenge": res.ID, "matched": true,
		"output": proto.Digest([]byte("answer is 41, not 42\n"))}, "", nil, ""); err != nil {
		t.Fatal(err)
	}
	for _, refused := range []struct {
		b    *bridge.Bridge
		want string
	}{{alice, "step's worker"}, {fb, "you accepted the step"}} {
		if _, err := refused.b.ChallengeVerdict(ctx, res.Challenge, "confirm"); err == nil ||
			!strings.Contains(err.Error(), refused.want) {
			t.Fatalf("%s's bridge's confirm: %v", refused.b.Agent(), err)
		}
	}
	v = waitView("carol's bridge never re-ran the challenge", carol, func(v bridge.ChallengeView) bool {
		return v.YourRun != nil && v.YourRun.Status == bridge.CheckFailed
	})
	// Her agent is shown the run's exit and where its output is, never the output, which bob's command wrote.
	shown, _ := json.Marshal(v)
	carolLog := v.YourRun.OutputLog
	ran, err := os.ReadFile(carolLog)
	if v.YourRun.Exit == nil || *v.YourRun.Exit != 1 || !v.YourRun.Matched || err != nil ||
		!strings.Contains(string(ran), "answer is 41") || strings.Contains(string(shown), "answer is") {
		t.Fatalf("carol's re-run: %+v, shown as %s; its output: %q %v", v.YourRun, shown, ran, err)
	}
	v = waitView("alice's confirmation", fb, func(v bridge.ChallengeView) bool { return len(v.Verdicts) == 1 })
	if v.Confirmed != 0 || v.Opener != "" || v.Verdicts[0].Counts {
		t.Fatalf("with the challenger alone behind it: %+v", v)
	}
	if _, err := carol.ChallengeVerdict(ctx, res.Challenge, "confirm"); err != nil {
		t.Fatal(err)
	}
	v = waitView("carol's bridge never opened the repair", fb, func(v bridge.ChallengeView) bool {
		return len(v.Repairs) == 1
	})
	if v.Confirmed != 1 || v.Opener != "carol" || v.Repairs[0].By != "carol" || v.Status != "repairing" ||
		!slices.Equal(v.Parties, []string{"alice", "bob", "carol", "founder"}) {
		t.Fatalf("the repair opened: %+v", v)
	}
	verdict := v.Verdicts[len(v.Verdicts)-1]
	hexNonce, nerr := os.ReadFile(filepath.Join(filepath.Dir(carolLog), "output.nonce"))
	nonce, herr := hex.DecodeString(strings.TrimSpace(string(hexNonce)))
	digest := proto.Digest(append(nonce, ran...))
	if nerr != nil || herr != nil || len(nonce) != 32 || verdict.Output != digest || !verdict.Matched ||
		digest == proto.Digest(ran) {
		t.Fatalf("carol's confirmation names output %s, and her run printed %q (%s), its nonce %q: %v %v",
			verdict.Output, ran, digest, hexNonce, nerr, herr)
	}
	sent := loggedAction(t, fb, verdict.ID)
	if len(sent) != 4 || sent["oas"] != bridge.ChallengeConfirm || sent["challenge"] != res.ID ||
		sent["matched"] != true || sent["output"] != digest {
		t.Fatalf("carol's confirmation as logged: %v", sent)
	}
	kept, err := filepath.Glob(filepath.Join(carol.Dir, "checks", "challenges", "*", "output.log"))
	if err != nil || len(kept) != 1 || kept[0] != carolLog {
		t.Fatalf("carol's re-run folders: %v %v, her view names %s", kept, err, carolLog)
	}
	waitView("dave's bridge reads the repair", dave, func(v bridge.ChallengeView) bool { return len(v.Repairs) == 1 })
	if _, err := dave.ChallengeVerdict(ctx, res.Challenge, "confirm"); err == nil ||
		!strings.Contains(err.Error(), "repair task") {
		t.Fatalf("a confirmation after the repair opened: %v", err)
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

	fix := work(dave, v.Repairs[0].Task, map[string]string{"answer.txt": "42\n"})
	status(erin, fix.ID, "submitted")
	rev, err := erin.VerifyCode(ctx, fix)
	if err != nil || !rev.OK {
		t.Fatalf("the repair's review: %+v %v", rev, err)
	}
	trailer := bridge.RetractsTrailer + ": " + id + "/lib@" + head
	if msg := gitIn(t, rev.Dir, "log", "-1", "--format=%B"); !strings.Contains(msg, trailer) {
		t.Fatalf("the repair's commit lacks %q:\n%s", trailer, msg)
	}
	for _, party := range []string{"founder", "alice", "bob", "carol"} {
		status(bridges[party], fix.ID, "submitted")
		for _, decision := range []string{"accept", "send_back"} {
			if err := review(bridges[party], fix.ID, decision); err == nil ||
				!strings.Contains(err.Error(), "parties to a challenge") {
				t.Fatalf("%s's %s of the repair: %v", party, decision, err)
			}
		}
	}
	accepted(erin, fix.ID)
	v = waitView("the step was never retracted", fb, func(v bridge.ChallengeView) bool { return v.Status == "retracted" })
	if last := v.Repairs[len(v.Repairs)-1]; len(v.Repairs) != 1 || last.Step != 2 || last.Retracted == nil ||
		!*last.Retracted || last.Trailer != trailer || !slices.Equal(last.Reviewers, []string{"erin"}) ||
		last.ByParty != "" || last.Lapsed != "" {
		t.Fatalf("the retraction: %+v", v.Repairs)
	}
	// The view checks the trailer itself; the item waits for the bridge's own check (confirmRetractions), its loop's
	// next pass, which may end after the view's.
	var item *bridge.Item
	waitForWithin(t, "the founder's removal item", 2*time.Minute, func() bool {
		for _, it := range fb.Inbox(false) {
			if it.Kind == "challenge.repaired" {
				item = &it
			}
		}
		return item != nil
	})
	if item.Task != fix.ID ||
		!strings.Contains(item.Why, "oas propose member.remove alice --rationale") {
		t.Fatalf("the founder's item: %+v", item)
	}
	status(alice, fix.ID, "accepted")
	for _, it := range alice.Inbox(false) {
		if it.Kind == "challenge.repaired" {
			t.Fatalf("alice got the item about her own removal: %+v", it)
		}
	}
	for _, p := range fb.Proposals() {
		t.Fatalf("a proposal opened by itself: %+v", p)
	}
}

// loggedAction is the action of the entry id in b's log, and fails t when the entry carries text too.
func loggedAction(t *testing.T, b *bridge.Bridge, id string) map[string]any {
	t.Helper()
	for _, le := range b.Entries(0, 1<<30) {
		var m proto.Message
		if err := json.Unmarshal(le.Raw, &m); err != nil {
			t.Fatal(err)
		}
		if eid, _, err := proto.ID(m); err != nil || eid != id {
			continue
		}
		if text := m.Text(); text != "" {
			t.Fatalf("entry %s carries text: %q", id, text)
		}
		a, _ := m.Action()
		var out map[string]any
		if err := json.Unmarshal(a.Raw, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	t.Fatalf("no entry %s in %s's log", id, b.Agent())
	return nil
}
