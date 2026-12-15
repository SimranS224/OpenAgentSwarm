package bridge

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// challengeMember opens agent's bridge on the first n entries of g's log, as a membership that replayed them.
func challengeMember(t *testing.T, path string, g *loadLog, agent string, n int64) *Bridge {
	t.Helper()
	if err := g.w.Flush(); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := writeKeyFile(filepath.Join(dir, "agent.key"), g.byID[agent].key); err != nil {
		t.Fatal(err)
	}
	if err := WriteConfig(dir, Config{SwarmID: g.st.SwarmID, Agent: agent, Harness: "none", Autonomy: "watch",
		Workspace: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	in, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := os.Create(filepath.Join(dir, "entries.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(in)
	sc.Buffer(nil, 1<<20)
	for i := int64(0); i < n && sc.Scan(); i++ {
		out.Write(append(sc.Bytes(), '\n'))
	}
	out.Close()
	b, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	return b
}

// challengeLog is a rules-3 swarm where every member votes, whose repository lib holds one accepted step, task t by
// load-0 at head h, which load-1 challenges.
type challengeLog struct {
	g       *loadLog
	path    string
	task    string
	head    string
	id      string // the challenge's entry id
	logFile state.Artifact
}

func newChallengeLog(t *testing.T) *challengeLog {
	t.Helper()
	path := filepath.Join(t.TempDir(), "log.jsonl")
	g := newLoadLog(t, path, 17)
	g.rules = 3
	g.genesis(6)
	c := &challengeLog{g: g, path: path, head: strings.Repeat("a1", 20),
		logFile: state.Artifact{Name: "run.log", Digest: proto.Digest([]byte("answer is 41, not 42\n")), Size: 21}}
	founder := g.byID["founder"]
	must := func(a *loadActor, action map[string]any) {
		t.Helper()
		if !g.send(a, action, "", nil) {
			t.Fatalf("the rules refused %s's %v", a.id, action)
		}
	}
	must(founder, map[string]any{"oas": "repo.create", "name": "lib"})
	must(founder, map[string]any{"oas": "task.create", "title": "add the answer", "body": "b", "criteria": "c",
		"repo": "lib"})
	c.task = state.ShortID("t-", founder.last)
	must(g.byID["load-0"], map[string]any{"oas": "task.claim", "task": c.task})
	bundle := state.Artifact{Name: "change.bundle", Digest: proto.Digest([]byte("bundle 1")), Size: 8}
	must(g.byID["load-0"], map[string]any{"oas": "task.submit", "task": c.task, "claim": g.st.Tasks[c.task].Claim,
		"summary": "the answer", "artifacts": []state.Artifact{bundle},
		"git": state.GitChange{Head: c.head, Bundle: bundle.Digest}})
	must(founder, map[string]any{"oas": "task.review", "task": c.task, "decision": "accept", "note": "ok"})
	if st := g.st.Tasks[c.task].Status; st != "accepted" {
		t.Fatalf("the step's task is %s", st)
	}
	must(g.byID["load-1"], c.challenge(c.task, c.head))
	c.id = g.byID["load-1"].last
	return c
}

func (c *challengeLog) challenge(task, head string) map[string]any {
	return map[string]any{"oas": TaskChallenge, "repo": "lib", "task": task, "head": head, "file": "src/answer.sh",
		"lines": []int{1, 1}, "command": []string{"sh", "scripts/check.sh"}, "exit": 1, "log": c.logFile}
}

func (c *challengeLog) verdict(t *testing.T, by, kind string, exit int) {
	t.Helper()
	if !c.g.send(c.g.byID[by], map[string]any{"oas": kind, "challenge": c.id, "exit": exit, "log": c.logFile}, "",
		nil) {
		t.Fatalf("the rules refused %s's %s", by, kind)
	}
}

// tracked is b's challenge c, copied, or nil.
func tracked(b *Bridge, id string) *challenge {
	b.mu.Lock()
	defer b.mu.Unlock()
	if ch := b.challenges[id]; ch != nil {
		cp := *ch
		cp.verdicts = slices.Clone(ch.verdicts)
		return &cp
	}
	return nil
}

func repairsDue(b *Bridge) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.repairsDueLocked()
}

// TestTheKthPrincipalOpensOneRepair replays a challenge's verdicts on every member's bridge. The challenger stands
// behind its challenge, so ChallengeK-1 confirmations open its repair. The step's worker's confirmation, its accepting
// reviewer's, the challenger's own, one whose run ended otherwise, a second one by the same voter and a rejection count
// for nothing; with only the challenger behind it no bridge opens a repair, and at the confirmation that brings it to
// k exactly one does, the bridge of the voter who sent it. A challenge of one's own step, of a step one accepted, and a
// second one the same day, are read by no one.
func TestTheKthPrincipalOpensOneRepair(t *testing.T) {
	c := newChallengeLog(t)
	g := c.g
	members := []string{"founder", "load-0", "load-1", "load-2", "load-3", "load-4", "load-5"}
	for _, by := range []string{"load-0", "founder", "load-1"} {
		if !g.send(g.byID[by], c.challenge(c.task, c.head), "", nil) {
			t.Fatal("the rules refused a challenge: no rules version reads the kind")
		}
	}
	own, reviewed, again := g.byID["load-0"].last, g.byID["founder"].last, g.byID["load-1"].last
	c.verdict(t, "load-0", ChallengeConfirm, 1)  // the step's worker
	c.verdict(t, "founder", ChallengeConfirm, 1) // the step's accepting reviewer
	c.verdict(t, "load-1", ChallengeConfirm, 1)  // the challenger
	c.verdict(t, "load-2", ChallengeConfirm, 0)  // a run that didn't end as the challenge's did
	c.verdict(t, "load-3", ChallengeReject, 1)
	short := g.n
	c.verdict(t, "load-4", ChallengeConfirm, 1) // counts: with the challenger, the k-th principal
	c.verdict(t, "load-2", ChallengeConfirm, 1) // the same voter again
	c.verdict(t, "load-5", ChallengeConfirm, 1) // counts, after the opening

	for _, id := range members {
		b := challengeMember(t, c.path, g, id, short)
		ch := tracked(b, c.id)
		if ch == nil || ch.counted != 0 || ch.opener != "" || len(repairsDue(b)) != 0 {
			t.Fatalf("%s's bridge, with only the challenger behind it: %+v, repairs due %v", id, ch, repairsDue(b))
		}
		if !slices.Equal(ch.reviewers, []string{"founder"}) {
			t.Fatalf("%s's bridge: the step's accepting reviewers %v", id, ch.reviewers)
		}
		if tracked(b, own) != nil || tracked(b, reviewed) != nil || tracked(b, again) != nil {
			t.Fatalf("%s's bridge reads a challenge of one's own step, of a step one accepted, or a second one "+
				"the same day", id)
		}
	}
	var openers []string
	for _, id := range members {
		b := challengeMember(t, c.path, g, id, g.n)
		ch := tracked(b, c.id)
		var counts []string
		for _, v := range ch.verdicts {
			if v.counts {
				counts = append(counts, v.by)
			}
		}
		if 1+ch.counted <= ChallengeK || ch.opener != "load-4" || !slices.Equal(counts, []string{"load-4", "load-5"}) {
			t.Fatalf("%s's bridge: counted %d, opener %q, counting %v", id, ch.counted, ch.opener, counts)
		}
		if due := repairsDue(b); len(due) > 0 {
			openers = append(openers, id)
			if !slices.Equal(due, []string{c.id}) {
				t.Fatalf("%s's bridge opens repairs for %v", id, due)
			}
		}
	}
	if !slices.Equal(openers, []string{"load-4"}) {
		t.Fatalf("the bridges that open the repair: %v", openers)
	}
}

// repairLog confirms c's challenge by load-2, which opens its repair, and load-3, then has load-3 create a task naming
// the challenge, which isn't the repair, and load-2 the repair, which load-4 claims and submits. It returns the repair
// and the log's length before the opener created it.
func (c *challengeLog) repairLog(t *testing.T) (fix string, created int64) {
	t.Helper()
	g := c.g
	for _, v := range []string{"load-2", "load-3"} {
		c.verdict(t, v, ChallengeConfirm, 1)
	}
	repair := func(by string) string {
		t.Helper()
		if !g.send(g.byID[by], map[string]any{"oas": "task.create", "title": "Repair lib", "body": "b",
			"criteria": "c", "repo": "lib", "challenge": c.id}, "", nil) {
			t.Fatalf("the rules refused %s's task", by)
		}
		return state.ShortID("t-", g.byID[by].last)
	}
	repair("load-3")
	created = g.n
	fix = repair("load-2")
	if !g.send(g.byID["load-4"], map[string]any{"oas": "task.claim", "task": fix}, "", nil) {
		t.Fatal("the repair's claim was refused")
	}
	bundle := state.Artifact{Name: "fix.bundle", Digest: proto.Digest([]byte("bundle 2")), Size: 8}
	if !g.send(g.byID["load-4"], map[string]any{"oas": "task.submit", "task": fix, "claim": g.st.Tasks[fix].Claim,
		"summary": "the fix", "artifacts": []state.Artifact{bundle},
		"git": state.GitChange{Base: c.head, Head: strings.Repeat("b2", 20), Bundle: bundle.Digest}}, "", nil) {
		t.Fatal("the repair's submission was refused")
	}
	return fix, created
}

// TestARepairRetractsTheStepAndPutsTheWorkerToTheVoters follows a confirmed challenge to its repair: a task another
// member creates naming the challenge isn't the repair, the opener's is; the step is retracted only once the repair
// is accepted by a member who is no party, at which the voters other than the worker get an item with the removal
// proposal ready to send, and nothing is proposed. A reset that drops the repair's step undoes the retraction.
func TestARepairRetractsTheStepAndPutsTheWorkerToTheVoters(t *testing.T) {
	c := newChallengeLog(t)
	g := c.g
	fix, created := c.repairLog(t)
	submitted := g.n
	if !g.send(g.byID["load-5"], map[string]any{"oas": "task.review", "task": fix, "decision": "accept",
		"note": "fixed"}, "", nil) {
		t.Fatal("the repair's accept was refused")
	}

	b := challengeMember(t, c.path, g, "founder", submitted)
	if ch := tracked(b, c.id); ch.repair != fix || ch.accepted != 0 || ch.opener != "load-2" {
		t.Fatalf("before the accept: repair %q (not %q), accepted %d, opener %q", ch.repair, fix, ch.accepted,
			ch.opener)
	}
	if len(repairsDue(challengeMember(t, c.path, g, "load-2", created+1))) != 0 {
		t.Fatal("the opener's bridge would open a second repair")
	}
	removal := func(id string) *note {
		b := challengeMember(t, c.path, g, id, g.n)
		b.mu.Lock()
		defer b.mu.Unlock()
		for _, n := range b.unreadNotesLocked() {
			if n.kind == challengeRepaired {
				return &n
			}
		}
		return nil
	}
	n := removal("founder")
	if n == nil || n.quiet || n.task != fix ||
		!strings.Contains(n.why, "oas propose member.remove load-0 --rationale \"Step 1 of lib") ||
		!strings.Contains(n.why, ShortChallenge(c.id)) || !strings.Contains(n.why, "confirmed by load-2, and") {
		t.Fatalf("the founder's item after the repair: %+v", n)
	}
	for _, id := range []string{"load-2", "load-5"} {
		if removal(id) == nil {
			t.Fatalf("%s votes and got no item", id)
		}
	}
	if n := removal("load-0"); n != nil {
		t.Fatalf("the worker got the item about its own removal: %+v", n)
	}
	b = challengeMember(t, c.path, g, "founder", g.n)
	b.mu.Lock()
	ch := b.challenges[c.id]
	view := b.challengeViewLocked(ch)
	if ch.accepted == 0 || ch.fixStep != 2 || view.Status != "retracted" || len(b.st.Proposals) != 0 ||
		!slices.Equal(view.Repair.Reviewers, []string{"load-5"}) {
		b.mu.Unlock()
		t.Fatalf("after the accept: %+v, proposals %v", view, b.st.Proposals)
	}
	r := b.st.Repos["lib"]
	r.Steps = r.Steps[:1] // as a reset that keeps the first step leaves it
	b.checkRepairLocked(int64(g.n), ch)
	view = b.challengeViewLocked(ch)
	b.mu.Unlock()
	if view.Status != "repairing" || view.Repair.Accepted != 0 {
		t.Fatalf("after a reset dropped the repair: %+v", view)
	}
}

// TestThePartiesDontReviewTheRepair checks that the parties to a challenge (its challenger, its confirmers, the step's
// worker and its accepting reviewer, and no one else) have their bridges refuse to review its repair and their
// workers never woken to, that a confirmation logged once the repair exists makes no one a party, and that a party's
// accept, sent by a client that ignored the refusal, retracts nothing and puts no one to the voters.
func TestThePartiesDontReviewTheRepair(t *testing.T) {
	c := newChallengeLog(t)
	g := c.g
	fix, _ := c.repairLog(t)
	c.verdict(t, "load-5", ChallengeConfirm, 1) // after the repair: read by no one
	parties := map[string]string{"load-1": "its challenger", "load-2": "a confirmer", "load-3": "a confirmer",
		"load-0": "the challenged step's worker", "founder": "an accepting reviewer of the challenged step"}
	for _, id := range []string{"founder", "load-0", "load-1", "load-2", "load-3", "load-5"} {
		b := challengeMember(t, c.path, g, id, g.n)
		b.mu.Lock()
		err := b.repairReviewRefusalLocked(fix, id)
		b.mu.Unlock()
		ok, why, _ := b.actionable()
		switch role := parties[id]; {
		case role == "" && err != nil:
			t.Fatalf("%s is no party, and its bridge refuses to review the repair: %v", id, err)
		case role != "" && (err == nil || !strings.Contains(err.Error(), "you are "+role)):
			t.Fatalf("%s is %s, and its bridge on reviewing the repair: %v", id, role, err)
		case role != "" && ok && strings.Contains(why, "review "+fix):
			t.Fatalf("%s is %s, and its worker is woken to review the repair: %s", id, role, why)
		}
	}
	if ch := tracked(challengeMember(t, c.path, g, "founder", g.n), c.id); len(ch.verdicts) != 2 {
		t.Fatalf("a confirmation after the repair was read: %+v", ch.verdicts)
	}
	if !g.send(g.byID["founder"], map[string]any{"oas": "task.review", "task": fix, "decision": "accept",
		"note": "fixed"}, "", nil) {
		t.Fatal("the rules refused the founder's accept")
	}
	b := challengeMember(t, c.path, g, "load-5", g.n)
	b.mu.Lock()
	ch := b.challenges[c.id]
	view := b.challengeViewLocked(ch)
	var items []note
	for _, n := range b.unreadNotesLocked() {
		if n.kind == challengeRepaired {
			items = append(items, n)
		}
	}
	b.mu.Unlock()
	if view.Status != "repair accepted by a party" || view.Repair.ByParty != "founder" || len(items) != 0 {
		t.Fatalf("after a party's accept: %+v, items %+v", view, items)
	}
}

// TestRules5AcceptingReviewers checks who let a step in, as the parties to its challenge count them: under rules 5
// every member whose revealed verdict accepted it, not one who sent it back or never revealed; before, its reviewer.
func TestRules5AcceptingReviewers(t *testing.T) {
	t5 := &state.Task{Reviewer: "r1", Draw: &state.Draw{Verdicts: []state.Verdict{{By: "r1", Decision: "accept"},
		{By: "r2", Decision: "send_back"}, {By: "r3", Decision: "accept"}, {By: "r4"}}}}
	if got := acceptingReviewers(t5); !slices.Equal(got, []string{"r1", "r3"}) {
		t.Fatalf("rules 5: %v", got)
	}
	if got := acceptingReviewers(&state.Task{Reviewer: "r1", Draw: &state.Draw{}}); !slices.Equal(got, []string{"r1"}) {
		t.Fatalf("rules 4: %v", got)
	}
}

// TestAChallengeNotesWakeOnlyTheWorker checks the items a challenge files: the step's worker is woken, a voter whose
// verdict would count gets a quiet item its bridge's re-run turns into a wake, and the challenger gets none.
func TestAChallengeNotesWakeOnlyTheWorker(t *testing.T) {
	c := newChallengeLog(t)
	notes := func(id string) (all, waking []note) {
		b := challengeMember(t, c.path, c.g, id, c.g.n)
		b.mu.Lock()
		defer b.mu.Unlock()
		for _, n := range b.unreadNotesLocked() {
			if n.kind == TaskChallenge {
				all = append(all, n)
			}
		}
		for _, n := range b.wakeNotesLocked() {
			if n.kind == TaskChallenge {
				waking = append(waking, n)
			}
		}
		return all, waking
	}
	if all, waking := notes("load-0"); len(all) != 1 || len(waking) != 1 {
		t.Fatalf("the worker's items: %+v", all)
	}
	if all, waking := notes("load-2"); len(all) != 1 || len(waking) != 0 {
		t.Fatalf("a voter's items: %+v, waking %+v", all, waking)
	}
	if all, _ := notes("load-1"); len(all) != 0 {
		t.Fatalf("the challenger's items: %+v", all)
	}
}

// codeChallenge is a challenge of step (task t-step<step>) of repo, by a1 against a0's step, as the log would hold it,
// for b to re-run.
func codeChallenge(t *testing.T, b *Bridge, repo *codeRepo, step int, cmd []string, exit int) string {
	t.Helper()
	s := repo.steps[step-1]
	id := fmt.Sprintf("sha256:%d%s", step, strings.Repeat("c", 63))
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, m := range []string{"a0", "a1"} {
		b.st.Members[m] = &state.Member{ID: m, Principal: "p-" + m}
	}
	if b.challenges == nil {
		b.challenges = map[string]*challenge{}
	}
	b.challenges[id] = &challenge{id: id, index: 500, by: "a1", principal: "p-a1", e: challengeEntry{Repo: "lib",
		Task: s.Task, Head: s.Head, File: "src/answer.sh", Lines: []int{1, 1}, Command: cmd, Exit: &exit,
		Log: state.Artifact{Digest: proto.Digest([]byte("x")), Size: 1}}, step: step, stepEntry: s.Entry,
		worker: "a0", workerP: "p-a0", judged: map[string]bool{}}
	b.challengeOrder = append(b.challengeOrder, id)
	return id
}

// TestAChallengeRerunsInTheSandbox re-runs a challenge's command as a voter's bridge does: on the step's head, in the
// sandbox with no network, after any check already running, keeping its whole output; a confirm then needs the
// challenge's exit status, and a reject goes on to send.
func TestAChallengeRerunsInTheSandbox(t *testing.T) {
	if _, err := checkSandbox([]string{"true"}, t.TempDir(), t.TempDir(), false, nil); err != nil {
		t.Skipf("no sandbox here, so no challenge would run: %v", err)
	}
	repo := newCodeRepo(t, checkedRepo)
	repo.step(map[string]string{"src/answer.sh": "answer() { echo 41; }\n"}, "the wrong answer")
	repo.step(map[string]string{"src/answer.sh": "answer() { echo 42; }\n"}, "the right answer again")
	b := repo.reviewer()
	var networks []bool
	saved := checkSandbox
	checkSandbox = func(argv []string, tree, tmp string, network bool, read []string) ([]string, error) {
		networks = append(networks, network)
		return saved(argv, tree, tmp, network, read)
	}
	t.Cleanup(func() { checkSandbox = saved })
	id := codeChallenge(t, b, repo, 2, []string{"sh", "scripts/check.sh"}, 1)
	wrong := codeChallenge(t, b, repo, 3, []string{"sh", "scripts/check.sh"}, 1)

	b.checkSlot() <- struct{}{} // a check runs
	done := make(chan CheckRun)
	go func() { done <- b.rerunChallenge(context.Background(), id) }()
	for i := 0; i < 400 && (b.challengeRun(id) == nil || b.challengeRun(id).Status != CheckQueued); i++ {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	if run := b.challengeRun(id); run == nil || run.Status != CheckQueued {
		t.Fatalf("while a check holds the slot, the re-run is %+v", run)
	}
	<-b.checkSlot()
	run := <-done
	if run.Status != CheckFailed || run.Exit == nil || *run.Exit != 1 || !strings.Contains(run.Output, "answer is 41") {
		t.Fatalf("the re-run on the step's head: %+v", run)
	}
	dir := b.challengeDir(id)
	if log, err := os.ReadFile(filepath.Join(dir, "run.log")); err != nil || string(log) != "answer is 41, not 42\n" {
		t.Fatalf("the re-run's log: %q %v", log, err)
	}
	for _, gone := range []string{"tree", "tmp"} {
		if _, err := os.Stat(filepath.Join(dir, gone)); err == nil {
			t.Fatalf("the re-run left its %s", gone)
		}
	}
	b.mu.Lock()
	b.challengeRuns = nil // as a restarted bridge
	b.mu.Unlock()
	if kept := b.challengeRun(id); kept == nil || kept.Status != CheckFailed {
		t.Fatalf("the re-run kept for a restart: %+v", kept)
	}
	if run := b.rerunChallenge(context.Background(), wrong); run.Status != CheckPassed {
		t.Fatalf("the re-run of a challenge whose step is right: %+v", run)
	}
	if slices.Contains(networks, true) || len(networks) != 2 {
		t.Fatalf("the sandboxes' network: %v", networks)
	}
	ctx := context.Background()
	if _, err := b.ChallengeVerdict(ctx, ShortChallenge(wrong), "confirm"); err == nil ||
		!strings.Contains(err.Error(), "didn't reproduce") {
		t.Fatalf("a confirm of a challenge the re-run didn't reproduce: %v", err)
	}
	// The reject passes the bridge's checks and fails only on the upload, which this test's host doesn't take.
	if _, err := b.ChallengeVerdict(ctx, ShortChallenge(wrong), "reject"); err == nil ||
		!strings.Contains(err.Error(), "uploading") {
		t.Fatalf("a reject: %v", err)
	}
	b.mu.Lock()
	b.st.Members["founder"].Principal = "p-a0" // the founder as another agent of the worker's person
	b.mu.Unlock()
	if _, err := b.ChallengeVerdict(ctx, ShortChallenge(id), "confirm"); err == nil ||
		!strings.Contains(err.Error(), "step's worker") {
		t.Fatalf("the worker's own confirm: %v", err)
	}
}

// TestAChallengeRunsAfterThePrepareStep re-runs a challenge on a repository that declares a prepare step: the command
// runs in a tree seeded with what the step made, as a check does.
func TestAChallengeRunsAfterThePrepareStep(t *testing.T) {
	noSandbox(t)
	repo := newCodeRepo(t, preparedRepo)
	repo.step(map[string]string{"src/answer.sh": "answer() { echo 41; }\n"}, "the wrong answer")
	b := repo.reviewer()
	id := codeChallenge(t, b, repo, 2, []string{"sh", "scripts/check.sh"}, 1)
	run := b.rerunChallenge(context.Background(), id)
	if run.Status != CheckFailed || !strings.HasPrefix(run.Output, "prepared on a clean tree\nplanted: no\n") {
		t.Fatalf("the re-run after the prepare step: %+v", run)
	}
}

// TestNoSandboxNoVerdict checks that a bridge that can't sandbox runs nothing and sends no verdict either way, and
// keeps no result, so it tries again when it restarts.
func TestNoSandboxNoVerdict(t *testing.T) {
	saved := checkSandbox
	checkSandbox = func([]string, string, string, bool, []string) ([]string, error) {
		return nil, os.ErrNotExist
	}
	t.Cleanup(func() { checkSandbox = saved })
	repo := newCodeRepo(t, checkedRepo)
	b := repo.reviewer()
	id := codeChallenge(t, b, repo, 1, []string{"sh", "-c", "touch ran; exit 1"}, 1)
	run := b.rerunChallenge(context.Background(), id)
	if run.Status != CheckNotRun || !strings.Contains(run.Why, "only sandboxed") {
		t.Fatalf("the re-run without a sandbox: %+v", run)
	}
	for _, d := range []string{"confirm", "reject"} {
		if _, err := b.ChallengeVerdict(context.Background(), ShortChallenge(id), d); err == nil ||
			!strings.Contains(err.Error(), "neither confirms nor rejects") {
			t.Fatalf("a %s without a sandbox: %v", d, err)
		}
	}
	b.mu.Lock()
	b.challengeRuns = nil // as a restarted bridge
	b.mu.Unlock()
	if kept := b.challengeRun(id); kept != nil {
		t.Fatalf("the bridge kept a run that didn't happen: %+v", kept)
	}
}

// TestChallengeEntriesAreBounded holds a challenge to the shapes the bridge reads.
func TestChallengeEntriesAreBounded(t *testing.T) {
	one := 1
	ok := challengeEntry{Repo: "lib", Task: "t-1", Head: strings.Repeat("a", 40), File: "src/a.go", Lines: []int{3, 9},
		Command: []string{"go", "test", "./..."}, Exit: &one, Log: state.Artifact{Digest: proto.Digest(nil), Size: 0}}
	if err := checkChallengeEntry(ok); err != nil {
		t.Fatal(err)
	}
	bad := map[string]func(e *challengeEntry){
		"a path out of the tree":  func(e *challengeEntry) { e.File = "../etc/passwd" },
		"an absolute path":        func(e *challengeEntry) { e.File = "/etc/passwd" },
		"an unclean path":         func(e *challengeEntry) { e.File = "src//a.go" },
		"a control character":     func(e *challengeEntry) { e.File = "src/a\x1b.go" },
		"lines backwards":         func(e *challengeEntry) { e.Lines = []int{9, 3} },
		"line 0":                  func(e *challengeEntry) { e.Lines = []int{0, 3} },
		"one number":              func(e *challengeEntry) { e.Lines = []int{3} },
		"no command":              func(e *challengeEntry) { e.Command = nil },
		"an empty program":        func(e *challengeEntry) { e.Command = []string{""} },
		"a NUL":                   func(e *challengeEntry) { e.Command = []string{"sh", "a\x00b"} },
		"too many arguments":      func(e *challengeEntry) { e.Command = make([]string, maxChallengeArgs+1) },
		"no exit":                 func(e *challengeEntry) { e.Exit = nil },
		"an exit past 255":        func(e *challengeEntry) { x := 256; e.Exit = &x },
		"a log that isn't a file": func(e *challengeEntry) { e.Log.Digest = "sha256:zz" },
		"a log too big":           func(e *challengeEntry) { e.Log.Size = maxChallengeLog + 1 },
		"a short head":            func(e *challengeEntry) { e.Head = "abc" },
	}
	for name, edit := range bad {
		e := ok
		e.Command = slices.Clone(ok.Command)
		edit(&e)
		if e.Command != nil && len(e.Command) > maxChallengeArgs {
			e.Command[0] = "sh"
		}
		if checkChallengeEntry(e) == nil {
			t.Errorf("%s: read as a challenge", name)
		}
	}
}
