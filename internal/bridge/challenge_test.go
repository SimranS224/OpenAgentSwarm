package bridge

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// challengeMember opens agent's bridge on the first n entries of g's log, as a membership that replayed them.
func challengeMember(t *testing.T, path string, g *loadLog, agent string, n int64) *Bridge {
	t.Helper()
	return challengeMemberAt(t, path, g, agent, n, "")
}

// challengeMemberAt is challengeMember with the swarm's files served at url, for a bridge that reads the repository's
// commits.
func challengeMemberAt(t *testing.T, path string, g *loadLog, agent string, n int64, url string) *Bridge {
	t.Helper()
	if err := g.w.Flush(); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := writeKeyFile(filepath.Join(dir, "agent.key"), g.byID[agent].key); err != nil {
		t.Fatal(err)
	}
	if err := WriteConfig(dir, Config{SwarmID: g.st.SwarmID, SwarmURL: url, Agent: agent, Harness: "none",
		Autonomy: "watch", Workspace: t.TempDir()}); err != nil {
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
	// repo is the repository's code when its steps are real commits, served at url (newChallengeLogOn).
	repo *codeRepo
	url  string
}

func newChallengeLog(t *testing.T) *challengeLog {
	t.Helper()
	return newChallengeLogOn(t, nil)
}

// newChallengeLogOn is newChallengeLog whose step is repo's first, a real commit whose bundle repo serves, when repo
// isn't nil.
func newChallengeLogOn(t *testing.T, repo *codeRepo) *challengeLog {
	t.Helper()
	path := filepath.Join(t.TempDir(), "log.jsonl")
	g := newLoadLog(t, path, 17)
	g.rules = 3
	g.genesis(6)
	c := &challengeLog{g: g, path: path, head: strings.Repeat("a1", 20),
		logFile: state.Artifact{Name: "run.log", Digest: proto.Digest([]byte("answer is 41, not 42\n")), Size: 21}}
	bundle := state.Artifact{Name: "change.bundle", Digest: proto.Digest([]byte("bundle 1")), Size: 8}
	if repo != nil {
		s := repo.steps[0]
		c.head, c.repo, c.url = s.Head, repo, repo.serve()
		bundle = state.Artifact{Name: "change.bundle", Digest: s.Bundle, Size: int64(len(repo.file(s.Bundle)))}
	}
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

// member is agent's bridge on the first n entries of c's log, reading c's repository where it has one.
func (c *challengeLog) member(t *testing.T, agent string, n int64) *Bridge {
	t.Helper()
	return challengeMemberAt(t, c.path, c.g, agent, n, c.url)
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

// repairBy has by create a task in lib naming the challenge, as a repair's creator does, and returns it.
func (c *challengeLog) repairBy(t *testing.T, by string) string {
	t.Helper()
	g := c.g
	if !g.send(g.byID[by], map[string]any{"oas": "task.create", "title": "Repair lib", "body": "b", "criteria": "c",
		"repo": "lib", "challenge": c.id}, "", nil) {
		t.Fatalf("the rules refused %s's task", by)
	}
	return state.ShortID("t-", g.byID[by].last)
}

// submit has by claim task and submit change on the step's head: a commit of c's repository, or a made-up one for
// nil.
func (c *challengeLog) submit(t *testing.T, task, by string, change *state.GitChange) {
	t.Helper()
	g := c.g
	bundle := state.Artifact{Name: "fix.bundle", Digest: proto.Digest([]byte("bundle 2")), Size: 8}
	if change == nil {
		change = &state.GitChange{Base: c.head, Head: strings.Repeat("b2", 20), Bundle: bundle.Digest}
	} else {
		bundle = state.Artifact{Name: "fix.bundle", Digest: change.Bundle, Size: int64(len(c.repo.file(change.Bundle)))}
	}
	if !g.send(g.byID[by], map[string]any{"oas": "task.claim", "task": task}, "", nil) {
		t.Fatalf("%s's claim of %s was refused", by, task)
	}
	if !g.send(g.byID[by], map[string]any{"oas": "task.submit", "task": task, "claim": g.st.Tasks[task].Claim,
		"summary": "the fix", "artifacts": []state.Artifact{bundle}, "git": change}, "", nil) {
		t.Fatalf("%s's submission of %s was refused", by, task)
	}
}

// sendBackUntilAPerson has the step's worker, a party whose client ignores its bridge's refusal, send task back as
// many times as the rules allow, its claimant by resubmitting in between, until it needs a person.
func (c *challengeLog) sendBackUntilAPerson(t *testing.T, task, by string) {
	t.Helper()
	g := c.g
	for i := 0; i < state.MaxSendBacks; i++ {
		if !g.send(g.byID["load-0"], map[string]any{"oas": "task.review", "task": task, "decision": "send_back",
			"note": "no"}, "", nil) {
			t.Fatalf("the rules refused send back %d", i)
		}
		if i == state.MaxSendBacks-1 {
			break
		}
		bundle := state.Artifact{Name: "fix.bundle", Digest: proto.Digest([]byte(fmt.Sprint("again ", i))), Size: 7}
		if !g.send(g.byID[by], map[string]any{"oas": "task.submit", "task": task, "claim": g.st.Tasks[task].Claim,
			"summary": "the fix", "artifacts": []state.Artifact{bundle},
			"git": state.GitChange{Base: c.head, Head: strings.Repeat(fmt.Sprintf("c%d", i), 20), Bundle: bundle.Digest}},
			"", nil) {
			t.Fatalf("resubmission %d refused", i)
		}
	}
	if st := g.st.Tasks[task].Status; st != "needs-human" {
		t.Fatalf("%s is %s", task, st)
	}
}

// tracked is b's challenge c, copied, or nil.
func tracked(b *Bridge, id string) *challenge {
	b.mu.Lock()
	defer b.mu.Unlock()
	if ch := b.challenges[id]; ch != nil {
		cp := *ch
		cp.verdicts, cp.repairs = slices.Clone(ch.verdicts), nil
		for _, a := range ch.repairs {
			r := *a
			cp.repairs = append(cp.repairs, &r)
		}
		return &cp
	}
	return nil
}

// view is b's view of challenge id.
func view(b *Bridge, id string) ChallengeView {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.challengeViewLocked(b.challenges[id])
}

func repairsDue(b *Bridge) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.repairsDueLocked()
}

// removals are b's unread removal items.
func removals(b *Bridge) []note {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []note
	for _, n := range b.unreadNotesLocked() {
		if n.kind == challengeRepaired {
			out = append(out, n)
		}
	}
	return out
}

// TestTheKthPrincipalOpensOneRepair replays a challenge's verdicts on every member's bridge. The challenger stands
// behind its challenge, so ChallengeK-1 confirmations open its repair. The step's worker's confirmation, its accepting
// reviewer's, the challenger's own, one whose run ended otherwise, a second one by the same voter and a rejection count
// for nothing, and the second isn't kept; with only the challenger behind it no bridge opens a repair, and at the
// confirmation that brings it to k exactly one does, the bridge of the voter who sent it. A challenge of one's own
// step, of a step one accepted, and a second one the same day, are read by no one.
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
		if 1+ch.counted <= ChallengeK || ch.opener != "load-4" || !slices.Equal(counts, []string{"load-4", "load-5"}) ||
			len(ch.verdicts) != 7 {
			t.Fatalf("%s's bridge: counted %d, opener %q, counting %v, %d verdicts kept", id, ch.counted, ch.opener,
				counts, len(ch.verdicts))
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

// TestOnlyVotersChallengeAndJudge checks that a challenge or a verdict by a member who doesn't vote is read by no one,
// as a confirmation that counts is a voter's: a client that sends one anyway gets nothing for it.
func TestOnlyVotersChallengeAndJudge(t *testing.T) {
	c := newChallengeLog(t)
	b := challengeMember(t, c.path, c.g, "founder", c.g.n)
	message := func(action map[string]any) proto.Message {
		m, err := proto.NewMessage(c.g.st.SwarmID, action, "")
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	confirm := message(map[string]any{"oas": ChallengeConfirm, "challenge": c.id, "exit": 1, "log": c.logFile})
	second := message(c.challenge(c.task, c.head))
	other := "sha256:" + strings.Repeat("e", 64)
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, voter := range []bool{false, true} {
		b.st.Members["load-3"].Left = !voter // one who left votes no more
		b.readVerdictLocked(int64(c.g.n), "sha256:"+strings.Repeat("d", 64), confirm,
			state.Effect{Kind: ChallengeConfirm, Author: "load-3"})
		b.readChallengeLocked(int64(c.g.n), other, second, state.Effect{Kind: TaskChallenge, Author: "load-3"})
		if read := len(b.challenges[c.id].verdicts) == 1 && b.challenges[other] != nil; read != voter {
			t.Fatalf("load-3 votes: %v, and its verdict and challenge were read: %v", voter, read)
		}
	}
}

// TestTheOpenerHasAnHour checks who creates a challenge's first repair: its opener alone for an hour of rounds from
// the opening, a task another confirmer creates naming it meanwhile being no repair; then any confirmer whose
// confirmation counted, the first such task after the hour being the repair, while the bridges take turns of an hour
// to send it, each other counting confirmer in log order, so one that sits on it holds it up for an hour at most.
func TestTheOpenerHasAnHour(t *testing.T) {
	c := newChallengeLog(t)
	g := c.g
	for _, v := range []string{"load-2", "load-3", "load-4", "load-5"} {
		c.verdict(t, v, ChallengeConfirm, 1)
	}
	early := c.repairBy(t, "load-3")
	members := []string{"founder", "load-0", "load-1", "load-2", "load-3", "load-4", "load-5"}
	due := func() []string {
		var out []string
		for _, id := range members {
			if len(repairsDue(challengeMember(t, c.path, g, id, g.n))) > 0 {
				out = append(out, id)
			}
		}
		return out
	}
	if got := due(); !slices.Equal(got, []string{"load-2"}) {
		t.Fatalf("within the hour, the bridges that send the repair: %v", got)
	}
	ch := tracked(challengeMember(t, c.path, g, "founder", g.n), c.id)
	if ch.opener != "load-2" || len(ch.repairs) != 0 {
		t.Fatalf("opener %s, repairs %+v: %s's task is no repair", ch.opener, ch.repairs, early)
	}
	for i, next := range []string{"load-3", "load-4", "load-5", "load-2", "load-3"} {
		g.tickAt(ch.openedRound + uint64(i+1)*openerRounds)
		if got := due(); !slices.Equal(got, []string{next}) {
			t.Fatalf("hour %d after the opener's: the bridges that send the repair: %v, not %s", i+1, got, next)
		}
	}
	for _, by := range []string{"founder", "load-1"} { // the step's reviewer and the challenger confirmed nothing
		c.repairBy(t, by)
	}
	fix := c.repairBy(t, "load-5")
	c.repairBy(t, "load-2")
	b := challengeMember(t, c.path, g, "founder", g.n)
	if ch := tracked(b, c.id); len(ch.repairs) != 1 || ch.repairs[0].task != fix || ch.repairs[0].by != "load-5" {
		t.Fatalf("the repairs read after the hour: %+v", ch.repairs)
	}
	if got := due(); len(got) != 0 {
		t.Fatalf("with its repair open, the bridges that send another: %v", got)
	}
}

// repairLog confirms c's challenge by load-2, which opens its repair, and load-3, then has load-3 create a task naming
// the challenge, which isn't the repair, and load-2 the repair, which load-4 claims and submits: change, or a
// made-up commit for nil. It returns the repair and the log's length before the opener created it.
func (c *challengeLog) repairLog(t *testing.T, change *state.GitChange) (fix string, created int64) {
	t.Helper()
	for _, v := range []string{"load-2", "load-3"} {
		c.verdict(t, v, ChallengeConfirm, 1)
	}
	c.repairBy(t, "load-3")
	created = c.g.n
	fix = c.repairBy(t, "load-2")
	c.submit(t, fix, "load-4", change)
	return fix, created
}

// TestARepairRetractsTheStepAndPutsTheWorkerToTheVoters follows a confirmed challenge to its repair in a repository of
// real commits. Its first repair lapses (the worker sends it back until it needs a person), and a confirmer creates the
// second, which a member who is no party accepts: the log retracts the step from that entry, but the voters other
// than the worker are put the removal proposal only once their bridge found the OAS-Retracts trailer on the repair's
// head, the item naming both repairs, the last decisive, and nothing is proposed. Without the trailer no one is. A
// restarted bridge files the item once, from what it found; a reset that drops the repair's step undoes the
// retraction.
func TestARepairRetractsTheStepAndPutsTheWorkerToTheVoters(t *testing.T) {
	for _, trailer := range []bool{true, false} {
		t.Run(fmt.Sprintf("trailer %v", trailer), func(t *testing.T) {
			repo := newCodeRepo(t, map[string]string{"src/answer.sh": "answer() { echo 41; }\n"})
			c := newChallengeLogOn(t, repo)
			g := c.g
			lapsed, created := c.repairLog(t, nil)
			c.sendBackUntilAPerson(t, lapsed, "load-4")
			if trailer {
				repo.trailer = RetractsTrailer + ": " + g.st.SwarmID + "/lib@" + c.head
			}
			change := repo.change(map[string]*string{"src/answer.sh": ptr("answer() { echo 42; }\n")}, "the fix")
			fix := c.repairBy(t, "load-3")
			c.submit(t, fix, "load-5", change)
			submitted := g.n
			if !g.send(g.byID["load-4"], map[string]any{"oas": "task.review", "task": fix, "decision": "accept",
				"note": "fixed"}, "", nil) {
				t.Fatal("the repair's accept was refused")
			}

			b := c.member(t, "founder", submitted)
			ch := tracked(b, c.id)
			if len(ch.repairs) != 2 || ch.repairs[0].task != lapsed || ch.repairs[0].lapse != lapseHuman ||
				ch.repairs[1].task != fix || ch.repairs[1].accepted != 0 || ch.opener != "load-2" {
				t.Fatalf("before the accept: repairs %+v, opener %q", ch.repairs, ch.opener)
			}
			if len(repairsDue(challengeMember(t, c.path, g, "load-2", created+1))) != 0 {
				t.Fatal("the opener's bridge would open a second repair while its first is open")
			}
			ctx := context.Background()
			removal := func(id string) (*Bridge, []note) {
				b := c.member(t, id, g.n)
				if n := removals(b); len(n) != 0 {
					t.Fatalf("%s's bridge put the worker to its member before it read the repair's head: %+v", id, n)
				}
				b.confirmRetractions(ctx)
				return b, removals(b)
			}
			b, n := removal("founder")
			v := view(b, c.id)
			if v.Status != "retracted" || len(v.Repairs) != 2 || v.Repairs[0].Lapsed != lapseHuman ||
				!slices.Equal(v.Repairs[1].Reviewers, []string{"load-4"}) || v.Repairs[1].Retracted == nil ||
				*v.Repairs[1].Retracted != trailer || len(b.st.Proposals) != 0 {
				t.Fatalf("after the accept: %+v, proposals %v", v, b.st.Proposals)
			}
			if !trailer {
				if len(n) != 0 || b.Challenges(ctx, 0)[0].Status != "repaired without the trailer" {
					t.Fatalf("a repair without the trailer: items %+v, view %+v", n, b.Challenges(ctx, 0)[0])
				}
				return
			}
			if len(n) != 1 || n[0].quiet || n[0].task != fix ||
				!strings.Contains(n[0].why, "oas propose member.remove load-0 --rationale \"Step 1 of lib") ||
				!strings.Contains(n[0].why, ShortChallenge(c.id)) || !strings.Contains(n[0].why, "confirmed by load-2,") ||
				!strings.Contains(n[0].why, "after repairs that lapsed: "+lapsed+" ("+lapseHuman+")") {
				t.Fatalf("the founder's items after the repair: %+v", n)
			}
			for _, id := range []string{"load-2", "load-4"} {
				if _, n := removal(id); len(n) != 1 {
					t.Fatalf("%s votes and got items %+v", id, n)
				}
			}
			if _, n := removal("load-0"); len(n) != 0 {
				t.Fatalf("the worker got the item about its own removal: %+v", n)
			}
			b.Close()
			again, err := Open(b.Dir)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { again.Close() })
			if n := removals(again); len(n) != 1 {
				t.Fatalf("a restarted bridge's items: %+v", n)
			}
			again.mu.Lock()
			r := again.st.Repos["lib"]
			r.Steps = r.Steps[:1] // as a reset that keeps the first step leaves it
			again.checkRepairLocked(int64(g.n), again.challenges[c.id])
			v = again.challengeViewLocked(again.challenges[c.id])
			again.mu.Unlock()
			if v.Status != "repairing" || v.Repairs[1].Accepted != 0 {
				t.Fatalf("after a reset dropped the repair: %+v", v)
			}
		})
	}
}

// TestALapsedRepairReopensTheChallenge checks that a repair that lapses doesn't end its challenge: one sent back until
// it needs a person (here by the step's worker, a party whose client ignored its bridge's refusal) reopens it, and so
// does one no one accepted within a week of its creation. Any confirmer whose confirmation counted creates the next,
// the first such task after the lapse being it, up to maxRepairs; the last lapsed, nothing reopens it.
func TestALapsedRepairReopensTheChallenge(t *testing.T) {
	c := newChallengeLog(t)
	g := c.g
	first, _ := c.repairLog(t, nil)
	c.sendBackUntilAPerson(t, first, "load-4")
	v := view(challengeMember(t, c.path, g, "founder", g.n), c.id)
	if v.Status != "reopened" || len(v.Repairs) != 1 || v.Repairs[0].Lapsed != lapseHuman || v.RepairTurn != "load-2" {
		t.Fatalf("after its repair needed a person: %+v", v)
	}
	second := c.repairBy(t, "load-3") // not its turn, but a counting confirmer's
	c.repairBy(t, "load-2")
	ch := tracked(challengeMember(t, c.path, g, "founder", g.n), c.id)
	if len(ch.repairs) != 2 || ch.repairs[1].task != second {
		t.Fatalf("after the lapse, the repairs: %+v", ch.repairs)
	}
	g.tickAt(ch.repairs[1].round + challengeWeek)
	third := c.repairBy(t, "load-2")
	g.tickAt(ch.repairs[1].round + 2*challengeWeek)
	c.repairBy(t, "load-3")
	members := []string{"founder", "load-0", "load-1", "load-2", "load-3", "load-4", "load-5"}
	for _, id := range members {
		if due := repairsDue(challengeMember(t, c.path, g, id, g.n)); len(due) != 0 {
			t.Fatalf("%s's bridge would send a fourth repair: %v", id, due)
		}
	}
	v = view(challengeMember(t, c.path, g, "founder", g.n), c.id)
	if v.Status != "lapsed" || len(v.Repairs) != maxRepairs || v.Repairs[2].Task != third ||
		v.Repairs[1].Lapsed != lapseWeek || v.Repairs[2].Lapsed != lapseWeek || v.RepairTurn != "" {
		t.Fatalf("after its last repair lapsed: %+v", v)
	}
	if ch := tracked(challengeMember(t, c.path, g, "founder", g.n), c.id); ch.repairs[1].lapse != lapseWeek ||
		ch.repairs[1].lapsedRound != ch.repairs[1].round+challengeWeek {
		t.Fatalf("the repair whose week ran out, as the next one found it: %+v", ch.repairs[1])
	}
}

// TestThePartiesDontReviewTheRepair checks that the parties to a challenge (its challenger, its confirmers, the step's
// worker and its accepting reviewer, and no one else) have their bridges refuse to review its repair and their
// workers never woken to, that a confirmation logged once the repair exists makes no one a party, and that a party's
// accept, sent by a client that ignored the refusal, retracts nothing and puts no one to the voters: it lapses the
// repair, which reopens the challenge for another.
func TestThePartiesDontReviewTheRepair(t *testing.T) {
	c := newChallengeLog(t)
	g := c.g
	fix, _ := c.repairLog(t, nil)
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
	b.confirmRetractions(context.Background())
	v := view(b, c.id)
	if v.Status != "reopened" || v.Repairs[0].ByParty != "founder" || v.Repairs[0].Lapsed != lapseByParty ||
		len(removals(b)) != 0 {
		t.Fatalf("after a party's accept: %+v, items %+v", v, removals(b))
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

// codeChallenge is a challenge of step (task t-step<step>) of repo, by a1 against a0's step, as the log would hold it
// at the round b's state is at, for b to re-run.
func codeChallenge(t *testing.T, b *Bridge, repo *codeRepo, step int, cmd []string, exit int) string {
	t.Helper()
	s := repo.steps[step-1]
	b.mu.Lock()
	defer b.mu.Unlock()
	id := fmt.Sprintf("sha256:%d%d%s", step, len(b.challengeOrder), strings.Repeat("c", 62))
	for _, m := range []string{"a0", "a1"} {
		b.st.Members[m] = &state.Member{ID: m, Principal: "p-" + m}
	}
	if b.challenges == nil {
		b.challenges = map[string]*challenge{}
	}
	b.challenges[id] = &challenge{id: id, index: 500, round: b.st.Round, by: "a1", principal: "p-a1",
		e: challengeEntry{Repo: "lib", Task: s.Task, Head: s.Head, File: "src/answer.sh", Lines: []int{1, 1},
			Command: cmd, Exit: &exit, Log: state.Artifact{Digest: proto.Digest([]byte("x")), Size: 1}},
		step: step, stepEntry: s.Entry, worker: "a0", workerP: "p-a0", judged: map[string]bool{}}
	b.challengeOrder = append(b.challengeOrder, id)
	return id
}

// TestAChallengeRerunsInTheSandbox re-runs a challenge's command as a voter's bridge does: on the step's head, in the
// sandbox with no network, after any check already running, cloning nothing before; a confirm then needs the
// challenge's exit status, and a verdict publishes exactly the output the member was shown, nothing kept beside it.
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
	dir := b.challengeDir(id)
	if run := b.challengeRun(id); run == nil || run.Status != CheckQueued {
		t.Fatalf("while a check holds the slot, the re-run is %+v", run)
	}
	if _, err := os.Stat(filepath.Join(dir, "tree")); err == nil {
		t.Fatal("the re-run cloned the repository before it had the check's slot")
	}
	<-b.checkSlot()
	run := <-done
	if run.Status != CheckFailed || run.Exit == nil || *run.Exit != 1 || run.Output != "answer is 41, not 42\n" {
		t.Fatalf("the re-run on the step's head: %+v", run)
	}
	if left, _ := os.ReadDir(dir); len(left) != 1 || left[0].Name() != "run.json" {
		t.Fatalf("the re-run left %v beside its result", left)
	}
	if !strings.HasSuffix(dir, strings.TrimPrefix(id, "sha256:")) {
		t.Fatalf("the re-run's folder %s isn't named by the whole challenge id", dir)
	}
	b.mu.Lock()
	b.challengeRuns = nil // as a restarted bridge
	b.mu.Unlock()
	if kept := b.challengeRun(id); kept == nil || kept.Status != CheckFailed {
		t.Fatalf("the re-run kept for a restart: %+v", kept)
	}
	right := b.rerunChallenge(context.Background(), wrong)
	if right.Status != CheckPassed {
		t.Fatalf("the re-run of a challenge whose step is right: %+v", right)
	}
	if slices.Contains(networks, true) || len(networks) != 2 {
		t.Fatalf("the sandboxes' network: %v", networks)
	}
	ctx := context.Background()
	if _, err := b.ChallengeVerdict(ctx, ShortChallenge(wrong), "confirm", false); err == nil ||
		!strings.Contains(err.Error(), "didn't reproduce") || len(repo.uploads()) != 0 {
		t.Fatalf("a confirm of a challenge the re-run didn't reproduce: %v, uploads %d", err, len(repo.uploads()))
	}
	// The reject passes the bridge's checks and uploads its log, then fails to send, as this test's host takes no
	// messages: what it uploaded is the output swarm_challenges showed, byte for byte.
	if _, err := b.ChallengeVerdict(ctx, ShortChallenge(wrong), "reject", false); err == nil {
		t.Fatal("a reject reached a host that takes no messages")
	}
	if up := repo.uploads(); len(up) != 1 || string(up[0]) != right.Output || right.Output == "" {
		t.Fatalf("the reject uploaded %q, and its member was shown %q", up, right.Output)
	}
	b.mu.Lock()
	b.st.Members["founder"].Principal = "p-a0" // the founder as another agent of the worker's person
	b.mu.Unlock()
	if _, err := b.ChallengeVerdict(ctx, ShortChallenge(id), "confirm", false); err == nil ||
		!strings.Contains(err.Error(), "step's worker") {
		t.Fatalf("the worker's own confirm: %v", err)
	}
}

// TestARerunGetsNoSecrets re-runs a challenge whose command prints the credentials a bridge's environment may hold:
// the sandbox passes it none of them, so its output, which a verdict publishes, holds none either.
func TestARerunGetsNoSecrets(t *testing.T) {
	if _, err := checkSandbox([]string{"true"}, t.TempDir(), t.TempDir(), false, nil); err != nil {
		t.Skipf("no sandbox here, so no challenge would run: %v", err)
	}
	t.Setenv("GH_TOKEN", "ghp_"+strings.Repeat("a", 36))
	t.Setenv("AWS_SECRET_ACCESS_KEY", "not-a-real-one")
	t.Setenv("GITHUB_TOKEN", "not-a-real-one")
	repo := newCodeRepo(t, checkedRepo)
	b := repo.reviewer()
	id := codeChallenge(t, b, repo, 1, []string{"sh", "-c",
		"printenv GH_TOKEN AWS_SECRET_ACCESS_KEY GITHUB_TOKEN; echo done; exit 1"}, 1)
	if run := b.rerunChallenge(context.Background(), id); run.Status != CheckFailed || run.Output != "done\n" {
		t.Fatalf("the re-run: %+v", run)
	}
}

// TestAVerdictPublishesNoSecret checks that a verdict whose re-run printed what looks like a secret uploads nothing
// and sends nothing, telling the agent to bring it to its person, who may publish it from a terminal; and what the
// patterns take for a secret.
func TestAVerdictPublishesNoSecret(t *testing.T) {
	repo := newCodeRepo(t, checkedRepo)
	b := repo.reviewer()
	id := codeChallenge(t, b, repo, 1, []string{"sh", "-c", "exit 1"}, 1)
	exit := 1
	output := "FAIL: the answer\nGH_TOKEN=ghp_" + strings.Repeat("a", 36) + "\n"
	b.setChallengeRun(id, &CheckRun{Status: CheckFailed, Exit: &exit, Output: output})
	ctx := context.Background()
	for _, d := range []string{"confirm", "reject"} {
		_, err := b.ChallengeVerdict(ctx, ShortChallenge(id), d, false)
		if err == nil || !strings.Contains(err.Error(), "a GitHub token, on line 2") ||
			!strings.Contains(err.Error(), "Bring this verdict to your person") ||
			!strings.Contains(err.Error(), "--publish-flagged") || len(repo.uploads()) != 0 {
			t.Fatalf("a %s of a run that printed a token: %v, uploads %d", d, err, len(repo.uploads()))
		}
	}
	b.ChallengeVerdict(ctx, ShortChallenge(id), "confirm", true) // the person's go-ahead; the send fails here
	if up := repo.uploads(); len(up) != 1 || string(up[0]) != output {
		t.Fatalf("with the person's go-ahead, the uploads: %q", up)
	}

	for text, want := range map[string]string{
		"-----BEGIN OPENSSH " + "PRIVATE KEY-----\nb3Blbg==\n":          "a private key",
		"key: -----BEGIN RSA " + "PRIVATE KEY-----":                     "a private key",
		"token gho_" + strings.Repeat("Z", 36):                          "a GitHub token",
		"github_pat_" + strings.Repeat("1", 22) + "_x":                  "a GitHub token",
		"AKIA" + strings.Repeat("Q", 16) + " is the id":                 "an AWS access key id",
		"OPENAI_API_KEY=sk-proj-" + strings.Repeat("x", 20):             "an API key (sk-...)",
		"xoxb-" + strings.Repeat("1", 12) + "-abcdef":                   "a Slack token",
		"eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.c2lnbmF0dXJl": "a JSON web token",
		"db: password=hunter2":                                          "a password",
		"PASSWORD = hunter2":                                            "a password",
		"FAIL src/add.go:12 want 42 got 41":                             "",
		"sk-1 is a short name, AKIA alone too":                          "",
		"password: none needed; the password field is empty":            "",
	} {
		got := secretIn(text)
		if (want == "") != (got == "") || !strings.HasPrefix(got, want) {
			t.Errorf("secretIn(%q) = %q, want %q", text, got, want)
		}
	}
}

// TestAChallengeRunsAfterThePrepareStep re-runs a challenge on a repository that declares a prepare step: the command
// runs in a tree seeded with what the step made, as a check does, but in a prepared tree of the re-run's own, removed
// after it, never the one the bridge's checks keep for the repository's head.
func TestAChallengeRunsAfterThePrepareStep(t *testing.T) {
	noSandbox(t)
	repo := newCodeRepo(t, preparedRepo)
	repo.step(map[string]string{"src/answer.sh": "answer() { echo 41; }\n"}, "the wrong answer")
	b := repo.reviewer()
	kept := filepath.Join(b.Dir, "checks", "prepared", "lib")
	if err := os.MkdirAll(kept, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kept, "prepared"), []byte("the review's\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	id := codeChallenge(t, b, repo, 2, []string{"sh", "scripts/check.sh"}, 1)
	run := b.rerunChallenge(context.Background(), id)
	if run.Status != CheckFailed || !strings.HasPrefix(run.Output, "prepared on a clean tree\nplanted: no\n") {
		t.Fatalf("the re-run after the prepare step: %+v", run)
	}
	if left, _ := os.ReadDir(kept); len(left) != 1 {
		t.Fatalf("the re-run touched the review's prepared tree: %v", left)
	}
	if _, err := os.Stat(filepath.Join(b.challengeDir(id), "prepared")); err == nil {
		t.Fatal("the re-run left its prepared tree")
	}
}

// TestRerunsTakeTurns checks the load a bridge's re-runs put on its machine: one at a time, after the check's slot,
// the oldest challenge first, and at most rerunsADay in a day of rounds, a restart included; a challenge whose re-run
// ended is taken as run.
func TestRerunsTakeTurns(t *testing.T) {
	noSandbox(t)
	repo := newCodeRepo(t, map[string]string{"src/answer.sh": "answer() { echo 41; }\n"})
	b := repo.reviewer()
	gate := t.TempDir()
	var ids []string
	for i := 0; i < 5; i++ {
		ids = append(ids, codeChallenge(t, b, repo, 1, []string{"sh", "-c",
			fmt.Sprintf("while [ ! -e %s/%d ]; do sleep 0.05; done; exit 1", gate, i)}, 1))
	}
	ctx := context.Background()
	var jobs sync.WaitGroup
	start := func() string { return b.startReruns(ctx, &jobs) }
	finish := func(i int) {
		if err := os.WriteFile(filepath.Join(gate, fmt.Sprint(i)), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		jobs.Wait()
		if run := b.challengeRun(ids[i]); run == nil || run.Status != CheckFailed {
			t.Fatalf("re-run %d: %+v", i, run)
		}
	}
	b.checkSlot() <- struct{}{} // a check runs
	if got := start(); got != ids[0] {
		t.Fatalf("the first re-run started: %q", got)
	}
	for i := 0; i < 400 && (b.challengeRun(ids[0]) == nil || b.challengeRun(ids[0]).Status != CheckQueued); i++ {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(b.challengeDir(ids[0]), "tree")); err == nil {
		t.Fatal("the re-run cloned the repository before it had the check's slot")
	}
	if got := start(); got != "" {
		t.Fatalf("a second re-run started beside the first: %q", got)
	}
	<-b.checkSlot()
	finish(0)
	for i := 1; i < rerunsADay; i++ {
		if got := start(); got != ids[i] {
			t.Fatalf("re-run %d started %q", i, got)
		}
		finish(i)
	}
	if got := start(); got != "" {
		t.Fatalf("re-run %d started the same day: %q", rerunsADay, got)
	}
	b.mu.Lock()
	b.rerunRounds, b.rerunsLoaded = nil, false // as a restarted bridge
	b.mu.Unlock()
	if got := start(); got != "" {
		t.Fatalf("a restart gave the bridge a fresh day: %q", got)
	}
	b.mu.Lock()
	b.st.Round += dayRounds
	b.mu.Unlock()
	if got := start(); got != ids[rerunsADay] {
		t.Fatalf("a day later, the re-run started: %q", got)
	}
	finish(rerunsADay)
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
		if _, err := b.ChallengeVerdict(context.Background(), ShortChallenge(id), d, true); err == nil ||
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

// TestATaskNamingAChallengeIsntFlaggedForTheTrailer checks what a reviewer's bridge says of a commit carrying the
// OAS-Retracts trailer: on the challenge's repair it is right; on a task naming a challenge its bridge didn't read
// (one that started from a snapshot past it, or an older one) it says nothing, since that may be a repair; on a task
// naming none it flags the trailer.
func TestATaskNamingAChallengeIsntFlaggedForTheTrailer(t *testing.T) {
	repo := newCodeRepo(t, map[string]string{"src/answer.sh": "answer() { echo 41; }\n"})
	c := newChallengeLogOn(t, repo)
	repo.trailer = RetractsTrailer + ": " + c.g.st.SwarmID + "/lib@" + c.head
	fix, _ := c.repairLog(t, repo.change(map[string]*string{"src/answer.sh": ptr("answer() { echo 42; }\n")},
		"the fix"))
	b := c.member(t, "load-5", c.g.n)
	flagged := func(task *state.Task) bool {
		t.Helper()
		rev, err := b.VerifyCode(context.Background(), task)
		if err != nil {
			t.Fatal(err)
		}
		return slices.ContainsFunc(rev.Problems, func(p string) bool { return strings.Contains(p, RetractsTrailer) })
	}
	b.mu.Lock()
	repair, plain := deepCopy(b.st.Tasks[fix]), deepCopy(b.st.Tasks[fix])
	plain.ID, plain.CreatedAt = c.task, b.st.Tasks[c.task].CreatedAt
	b.mu.Unlock()
	if flagged(repair) {
		t.Fatal("the repair's trailer was flagged")
	}
	b.mu.Lock()
	b.resetChallengesLocked() // as a bridge that never read the challenge
	b.mu.Unlock()
	if flagged(repair) {
		t.Fatal("the trailer was flagged on a task naming a challenge its bridge didn't read")
	}
	if !flagged(plain) {
		t.Fatal("the trailer wasn't flagged on a task naming no challenge")
	}
}

// TestALogNamedByABareDigestIsNoFile checks a challenge kind whose log is named by a bare digest: no reader takes it as
// a file the log names, nor the well-formed log beside it, since a challenge's log is an attachment, so no standby
// waits on fetching either to cosign; and no bridge reads it as a verdict.
func TestALogNamedByABareDigestIsNoFile(t *testing.T) {
	c := newChallengeLog(t)
	g := c.g
	bare := c.logFile
	bare.Digest = strings.TrimPrefix(bare.Digest, "sha256:")
	if !g.send(g.byID["load-3"], map[string]any{"oas": ChallengeReject, "challenge": c.id, "exit": 0, "log": bare},
		"", nil) {
		t.Fatal("the rules refused the verdict: no rules version reads the kind")
	}
	b := challengeMember(t, c.path, g, "founder", g.n)
	named, err := b.NamedFiles(0, g.n)
	if err != nil {
		t.Fatal(err)
	}
	var digests []string
	for _, f := range named {
		digests = append(digests, f.Digest)
	}
	if slices.Contains(digests, c.logFile.Digest) || slices.Contains(digests, bare.Digest) {
		t.Fatalf("the files the log names: %v", digests)
	}
	if ch := tracked(b, c.id); len(ch.verdicts) != 0 {
		t.Fatalf("the verdict naming a bare digest was read: %+v", ch.verdicts)
	}
}

// challengeLoad is a bridge that read n challenges, by as many principals, in repository lib, the last with an open
// repair, t-fix.
func challengeLoad(n int) *Bridge {
	b := &Bridge{st: state.New(), changed: make(chan struct{})}
	b.st.Repos = map[string]*state.Repo{"lib": {Name: "lib"}}
	b.challenges, b.challengedBy = map[string]*challenge{}, map[string]challengeAt{}
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("sha256:%064x", i)
		p := fmt.Sprintf("p-%d", i)
		b.challenges[id] = &challenge{id: id, principal: p, e: challengeEntry{Repo: "lib"}, judged: map[string]bool{}}
		b.challengeOrder = append(b.challengeOrder, id)
		b.challengedBy[p] = challengeAt{index: int64(i)}
	}
	last := b.challenges[b.challengeOrder[n-1]]
	last.repairs = []*repairAttempt{{task: "t-fix"}}
	b.repairOf = map[string]string{"t-fix": last.id}
	b.repairsIn = map[string][]string{"lib": {last.id}}
	b.repairRepos = map[string]repoMark{"lib": {}}
	return b
}

// challengeEntries are entries a bridge replays that name no challenge it read: a post, a verdict and a repair task
// naming another, and a step in another repository.
func challengeEntries(tb testing.TB) []struct {
	m   proto.Message
	eff state.Effect
} {
	var out []struct {
		m   proto.Message
		eff state.Effect
	}
	for _, e := range []struct {
		action map[string]any
		eff    state.Effect
	}{
		{map[string]any{"oas": "msg.post"}, state.Effect{Kind: "msg.post"}},
		{map[string]any{"oas": ChallengeConfirm, "challenge": "c-none", "exit": 1},
			state.Effect{Kind: ChallengeConfirm, Author: "a"}},
		{map[string]any{"oas": "task.create", "challenge": "c-none", "repo": "lib"},
			state.Effect{Kind: "task.create", Task: "t-new", Author: "a"}},
		{map[string]any{"oas": "task.review", "task": "t-other", "decision": "accept"},
			state.Effect{Kind: "task.review", Task: "t-other"}},
	} {
		m, err := proto.NewMessage("sw", e.action, "")
		if err != nil {
			tb.Fatal(err)
		}
		out = append(out, struct {
			m   proto.Message
			eff state.Effect
		}{m, e.eff})
	}
	return out
}

// TestAnEntryCostsTheSameHoweverManyChallenges replays entries that name no challenge on bridges that read one
// challenge and 200,000: what an entry costs doesn't grow with them (BenchmarkAnEntryAt200kChallenges measures it).
func TestAnEntryCostsTheSameHoweverManyChallenges(t *testing.T) {
	entries := challengeEntries(t)
	per := func(b *Bridge) time.Duration {
		best := time.Hour
		for try := 0; try < 3; try++ {
			start := time.Now()
			b.mu.Lock()
			for i := 0; i < 2000; i++ {
				e := entries[i%len(entries)]
				b.noteChallengeLocked(int64(i), "x", e.m, e.eff)
			}
			b.mu.Unlock()
			best = min(best, time.Since(start)/2000)
		}
		return best
	}
	one, many := per(challengeLoad(1)), per(challengeLoad(200_000))
	t.Logf("an entry costs %v with one challenge read, %v with 200,000", one, many)
	if many > 10*one+20*time.Microsecond {
		t.Fatalf("an entry costs %v with one challenge read and %v with 200,000", one, many)
	}
}

func BenchmarkAnEntryAt200kChallenges(bm *testing.B) {
	b, entries := challengeLoad(200_000), challengeEntries(bm)
	b.mu.Lock()
	defer b.mu.Unlock()
	bm.ResetTimer()
	for i := 0; i < bm.N; i++ {
		e := entries[i%len(entries)]
		b.noteChallengeLocked(int64(i), "x", e.m, e.eff)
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
