package bridge

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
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

func (c *challengeLog) verdict(t *testing.T, by, kind string, matched bool) {
	t.Helper()
	if !c.g.send(c.g.byID[by], map[string]any{"oas": kind, "challenge": c.id, "matched": matched,
		"output": proto.Digest([]byte(by + "'s run"))}, "", nil) {
		t.Fatalf("the rules refused %s's %s", by, kind)
	}
}

// notesOf are b's unread inbox items of kind.
func notesOf(b *Bridge, kind string) []note {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []note
	for _, n := range b.unreadNotesLocked() {
		if n.kind == kind {
			out = append(out, n)
		}
	}
	return out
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

// repairsDueAmong is a function that says which of the swarm's members' bridges, each on the whole log, send the
// challenge's repair now.
func (c *challengeLog) repairsDueAmong(t *testing.T) func() []string {
	members := []string{"founder", "load-0", "load-1", "load-2", "load-3", "load-4", "load-5"}
	return func() []string {
		t.Helper()
		var out []string
		for _, id := range members {
			if len(repairsDue(challengeMember(t, c.path, c.g, id, c.g.n))) > 0 {
				out = append(out, id)
			}
		}
		return out
	}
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
// reviewer's, the challenger's own, one whose run ended otherwise and a rejection count for nothing; with only the
// challenger behind it no bridge opens a repair, and at the confirmation that brings it to k exactly one does, the
// bridge of the voter who sent it. No verdict after that is read, a second one by the same voter included. A challenge
// of one's own step, of a step one accepted, and a second one the same day, are read by no one.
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
	c.verdict(t, "load-0", ChallengeConfirm, true)  // the step's worker
	c.verdict(t, "founder", ChallengeConfirm, true) // the step's accepting reviewer
	c.verdict(t, "load-1", ChallengeConfirm, true)  // the challenger
	c.verdict(t, "load-2", ChallengeConfirm, false) // a run that didn't end as the challenge's did
	c.verdict(t, "load-3", ChallengeReject, true)
	short := g.n
	c.verdict(t, "load-4", ChallengeConfirm, true) // counts: with the challenger, the k-th principal
	c.verdict(t, "load-2", ChallengeConfirm, true) // the same voter again, after the opening
	c.verdict(t, "load-5", ChallengeConfirm, true) // after the opening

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
		if 1+ch.counted != ChallengeK || ch.opener != "load-4" || !slices.Equal(counts, []string{"load-4"}) ||
			len(ch.verdicts) != 6 {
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
	confirm := message(map[string]any{"oas": ChallengeConfirm, "challenge": c.id, "matched": true,
		"output": "sha256:" + strings.Repeat("f", 64)})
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

// TestTheOpenerHasTheFirstHour checks who creates a challenge's first repair. With ChallengeK 2 its one counting
// confirmer is its opener, and no confirmation after the opening is read: the opener alone creates it for an hour of
// rounds from the opening, a task another member creates naming it meanwhile being no repair, and only the opener's
// bridge sends one. Then any voter who may create tasks and is no party may: its bridge sends it once its own delay
// of up to repairSpread rounds after the hour has passed, a party's never, and readers take the first such task in
// the log; a party's task or a starter task is none, and one after it is an ordinary task.
func TestTheOpenerHasTheFirstHour(t *testing.T) {
	c := newChallengeLog(t)
	g := c.g
	for _, v := range []string{"load-2", "load-3", "load-4", "load-5"} {
		c.verdict(t, v, ChallengeConfirm, true)
	}
	early := c.repairBy(t, "load-3")
	due := c.repairsDueAmong(t)
	if got := due(); !slices.Equal(got, []string{"load-2"}) {
		t.Fatalf("within the hour, the bridges that send the repair: %v", got)
	}
	b := challengeMember(t, c.path, g, "founder", g.n)
	ch := tracked(b, c.id)
	if ch.opener != "load-2" || len(ch.repairs) != 0 || len(ch.verdicts) != 1 ||
		!slices.Equal(ch.countingConfirmers(), []string{"load-2"}) {
		t.Fatalf("opener %s, verdicts %+v, repairs %+v: %s's task is no repair", ch.opener, ch.verdicts, ch.repairs,
			early)
	}
	hour := ch.openedRound + openerRounds
	if from := view(b, c.id).RepairFrom; !strings.HasPrefix(from, fmt.Sprintf("its opener load-2 until round %d,", hour)) {
		t.Fatalf("within the hour, its next repair may come from %q", from)
	}
	g.tickAt(hour - 1)
	c.repairBy(t, "load-4")
	if got := due(); !slices.Equal(got, []string{"load-2"}) {
		t.Fatalf("in the hour's last round, the bridges that send the repair: %v", got)
	}
	// The founder accepted the step, load-1 challenged it and load-0 made it: they are parties. load-3, load-4 and
	// load-5 are not, and each one's bridge sends the repair from its own round within repairSpread of the hour.
	delays := map[string]uint64{}
	for _, v := range []string{"load-3", "load-4", "load-5"} {
		delays[v] = repairDelay(v, c.id, ch.openedRound)
	}
	for _, r := range []uint64{hour, hour + repairSpread/2, hour + repairSpread} {
		g.tickAt(r)
		want := []string{"load-2"}
		for _, v := range []string{"load-3", "load-4", "load-5"} {
			if r >= hour+delays[v] {
				want = append(want, v)
			}
		}
		if got := due(); !slices.Equal(got, want) {
			t.Fatalf("%d rounds after the hour, with delays %v: the bridges that send the repair: %v, not %v",
				r-hour, delays, got, want)
		}
	}
	if from := view(challengeMember(t, c.path, g, "founder", g.n), c.id).RepairFrom; !strings.HasPrefix(from,
		"any voter who may create tasks and is no party") {
		t.Fatalf("after the hour, its next repair may come from %q", from)
	}
	for _, by := range []string{"founder", "load-1", "load-0"} {
		c.repairBy(t, by)
	}
	if !g.send(g.byID["load-4"], map[string]any{"oas": "task.create", "title": "Repair lib", "body": "b",
		"criteria": "c", "repo": "lib", "challenge": c.id, "starter": true}, "", nil) {
		t.Fatal("the rules refused load-4's starter task")
	}
	fix := c.repairBy(t, "load-5")
	c.repairBy(t, "load-3")
	c.repairBy(t, "load-2")
	b = challengeMember(t, c.path, g, "founder", g.n)
	if ch := tracked(b, c.id); len(ch.repairs) != 1 || ch.repairs[0].task != fix || ch.repairs[0].by != "load-5" {
		t.Fatalf("the repairs read: %+v", ch.repairs)
	}
	if got := due(); len(got) != 0 {
		t.Fatalf("with its repair open, the bridges that send another: %v", got)
	}
	if from := view(b, c.id).RepairFrom; from != "" {
		t.Fatalf("with its repair open, its next repair may come from %q", from)
	}
}

// TestNoVoterHoldsARepairForever checks that a voter that confirms every challenge first and never sends its repair
// holds none up past its hour: at every round from the hour's end to three weeks after the opening, readers take the
// repair from each voter who is no party; by repairSpread rounds after the hour each such voter's bridge sends it,
// three weeks on it still does, and once the opener leaves too; and a later confirmer's repair then is read.
func TestNoVoterHoldsARepairForever(t *testing.T) {
	c := newChallengeLog(t)
	g := c.g
	for _, v := range []string{"load-2", "load-3", "load-4", "load-5"} { // load-2 is first: the opener
		c.verdict(t, v, ChallengeConfirm, true)
	}
	b := challengeMember(t, c.path, g, "founder", g.n)
	opened := tracked(b, c.id).openedRound
	hour, end := opened+openerRounds, opened+3*challengeWeek
	b.mu.Lock()
	ch, now := b.challenges[c.id], b.st.Round
	var refused error
	for r := hour - 1; r <= end && refused == nil; r++ {
		b.st.Round = r
		for _, v := range []string{"load-3", "load-4", "load-5"} {
			if err := b.repairRefusalLocked(ch, v); (err != nil) != (r < hour) {
				refused = fmt.Errorf("round %d, %d after the opening: %s's repair: %v", r, r-opened, v, err)
			}
		}
	}
	b.st.Round = now
	b.mu.Unlock()
	if refused != nil {
		t.Fatal(refused)
	}
	due := c.repairsDueAmong(t)
	everyone := []string{"load-2", "load-3", "load-4", "load-5"}
	g.tickAt(hour + repairSpread)
	if got := due(); !slices.Equal(got, everyone) {
		t.Fatalf("%d rounds after the hour, the bridges that send the repair: %v", repairSpread, got)
	}
	g.tickAt(end)
	if got := due(); !slices.Equal(got, everyone) {
		t.Fatalf("three weeks after the opening, the bridges that send the repair: %v", got)
	}
	if !g.send(g.byID["load-2"], map[string]any{"oas": "member.leave"}, "", nil) {
		t.Fatal("the rules refused the opener's leave")
	}
	if got := due(); !slices.Equal(got, everyone[1:]) {
		t.Fatalf("with the opener gone, the bridges that send the repair: %v", got)
	}
	fix := c.repairBy(t, "load-3")
	if ch := tracked(challengeMember(t, c.path, g, "founder", g.n), c.id); len(ch.repairs) != 1 ||
		ch.repairs[0].task != fix {
		t.Fatalf("load-3's repair, three weeks on: repairs %+v", ch.repairs)
	}
}

// TestFiftySybilsHoldARepairSeventyMinutesAtMost has fifty voters, each ahead of every other member in id order, join
// once the step is challenged, confirm it in id order, the first so opening its repair, and never send it. However
// many sit on it, they hold it up for no more than the opener's hour and the other voters' delays after it,
// openerRounds and repairSpread rounds, seventy minutes: by then every voter who is no party sends it, and the
// first one's is read.
func TestFiftySybilsHoldARepairSeventyMinutesAtMost(t *testing.T) {
	c := newChallengeLog(t)
	g := c.g
	var sybils []string
	for i := range 50 {
		a := &loadActor{id: fmt.Sprintf("a-%02d", i), key: g.key()}
		if !g.send(a, map[string]any{"oas": "member.join", "harness": "scripted"}, "", nil) {
			t.Fatalf("the rules refused %s's join", a.id)
		}
		g.members = append(g.members, a)
		g.byID[a.id] = a
		sybils = append(sybils, a.id)
	}
	for _, s := range sybils {
		c.verdict(t, s, ChallengeConfirm, true)
	}
	ch := tracked(challengeMember(t, c.path, g, "founder", g.n), c.id)
	if ch.opener != "a-00" {
		t.Fatalf("the opener is %s", ch.opener)
	}
	honest := []string{"load-2", "load-3", "load-4", "load-5"}
	first := honest[0]
	for _, v := range honest {
		if repairDelay(v, c.id, ch.openedRound) < repairDelay(first, c.id, ch.openedRound) {
			first = v
		}
	}
	at := ch.openedRound + openerRounds + repairDelay(first, c.id, ch.openedRound)
	sends := func(id string) bool { return len(repairsDue(challengeMember(t, c.path, g, id, g.n))) > 0 }
	g.tickAt(at - 1)
	for _, v := range honest {
		if sends(v) {
			t.Fatalf("%s's bridge sends the repair before %s's", v, first)
		}
	}
	g.tickAt(at)
	if !sends(first) {
		t.Fatalf("%s's bridge doesn't send the repair %d rounds after the opening", first, at-ch.openedRound)
	}
	g.tickAt(ch.openedRound + openerRounds + repairSpread)
	for _, v := range honest {
		if !sends(v) {
			t.Fatalf("%s's bridge doesn't send the repair %d rounds after the opening", v, openerRounds+repairSpread)
		}
	}
	if s := (openerRounds + repairSpread) * 3 * time.Second; s > 70*time.Minute {
		t.Fatalf("the sybils hold the repair up for %s", s)
	}
	fix := c.repairBy(t, first)
	c.repairBy(t, "a-01")
	if ch := tracked(challengeMember(t, c.path, g, "founder", g.n), c.id); len(ch.repairs) != 1 ||
		ch.repairs[0].task != fix || ch.repairs[0].by != first {
		t.Fatalf("%s's repair: repairs %+v", first, ch.repairs)
	}
}

// repairLog confirms c's challenge by load-2, which opens its repair, and load-3, whose confirmation isn't read, then
// has load-3 create a task naming the challenge, which isn't the repair, and load-2 the repair, which load-4 claims and
// submits: change, or a made-up commit for nil. It returns the repair and the log's length before the opener created
// it.
func (c *challengeLog) repairLog(t *testing.T, change *state.GitChange) (fix string, created int64) {
	t.Helper()
	for _, v := range []string{"load-2", "load-3"} {
		c.verdict(t, v, ChallengeConfirm, true)
	}
	c.repairBy(t, "load-3")
	created = c.g.n
	fix = c.repairBy(t, "load-2")
	c.submit(t, fix, "load-4", change)
	return fix, created
}

// TestARepairRetractsTheStepAndPutsTheWorkerToTheVoters follows a confirmed challenge to its repair in a repository of
// real commits. Its first repair lapses (the worker sends it back until it needs a person), and its confirmer creates
// the second, which a member who is no party accepts: the log retracts the step from that entry, but the voters other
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
			fix := c.repairBy(t, "load-2")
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
// it needs a person (here by the step's worker, a party whose client ignored its bridge's refusal; a send back lapses
// nothing by itself) reopens it, and so does one no one accepted within a week of its creation. Its counting confirmer
// creates the next, the first such task after the lapse being it, up to maxRepairs; while none is open, no repository
// change looks at it. The last lapsed, nothing reopens it, and the founder's inbox says it needs a person, and why.
func TestALapsedRepairReopensTheChallenge(t *testing.T) {
	c := newChallengeLog(t)
	g := c.g
	first, _ := c.repairLog(t, nil)
	c.sendBackUntilAPerson(t, first, "load-4")
	b := challengeMember(t, c.path, g, "founder", g.n)
	v := view(b, c.id)
	if v.Status != "reopened" || len(v.Repairs) != 1 || v.Repairs[0].Lapsed != lapseHuman || v.Repairs[0].PartyCaused ||
		!strings.HasPrefix(v.RepairFrom, "its opener load-2 until round") {
		t.Fatalf("after its repair needed a person: %+v", v)
	}
	b.mu.Lock()
	in := slices.Clone(b.repairsIn["lib"])
	b.mu.Unlock()
	if len(in) != 0 {
		t.Fatalf("with no repair open, the challenges a change of lib looks at: %v", in)
	}
	c.repairBy(t, "load-3") // no counting confirmer's
	second := c.repairBy(t, "load-2")
	c.repairBy(t, "load-2")
	ch := tracked(challengeMember(t, c.path, g, "founder", g.n), c.id)
	if len(ch.repairs) != 2 || ch.repairs[1].task != second {
		t.Fatalf("after the lapse, the repairs: %+v", ch.repairs)
	}
	g.tickAt(ch.repairs[1].round + challengeWeek)
	third := c.repairBy(t, "load-2")
	g.tickAt(ch.repairs[1].round + 2*challengeWeek)
	c.repairBy(t, "load-2")
	members := []string{"founder", "load-0", "load-1", "load-2", "load-3", "load-4", "load-5"}
	for _, id := range members {
		b := challengeMember(t, c.path, g, id, g.n)
		if due := repairsDue(b); len(due) != 0 {
			t.Fatalf("%s's bridge would send a fourth repair: %v", id, due)
		}
		if n := notesOf(b, challengeNeedsHuman); (id == "founder") != (len(n) == 1) || len(n) > 1 {
			t.Fatalf("%s's needs-human items: %+v", id, n)
		}
	}
	b = challengeMember(t, c.path, g, "founder", g.n)
	v = view(b, c.id)
	if v.Status != "needs-human" || len(v.Repairs) != maxRepairs || v.Repairs[2].Task != third ||
		v.Repairs[1].Lapsed != lapseWeek || v.Repairs[2].Lapsed != lapseWeek || v.RepairFrom != "" {
		t.Fatalf("after its last repair lapsed: %+v", v)
	}
	n := notesOf(b, challengeNeedsHuman)[0]
	for _, want := range []string{ShortChallenge(c.id), "needs a person", "3 by no party's doing and 0 because a party",
		first + ": " + lapseHuman, third + ": " + lapseWeek} {
		if !strings.Contains(n.why, want) {
			t.Fatalf("the founder's needs-human item lacks %q: %s", want, n.why)
		}
	}
	if ch := tracked(b, c.id); ch.repairs[1].lapse != lapseWeek ||
		ch.repairs[1].lapsedRound != ch.repairs[1].round+challengeWeek {
		t.Fatalf("the repair whose week ran out: %+v", ch.repairs[1])
	}
}

// TestAPartyLapsesTheRepairItWorksOn has the parties to a challenge, whose clients ignore their bridges' refusals, try
// to spend its repairs: the step's worker claims the first, which would hold it for its week; a member who is no party
// claims and submits the second and the step's accepting reviewer accepts it; the challenger claims the third. Each
// lapses at once and counts for nothing toward maxRepairs, and the third such lapse puts the challenge to the founder
// as needing a person. Every party's bridge refuses to claim or submit a repair; no other's does.
func TestAPartyLapsesTheRepairItWorksOn(t *testing.T) {
	c := newChallengeLog(t)
	g := c.g
	c.verdict(t, "load-2", ChallengeConfirm, true)
	claim := func(task, by string) {
		t.Helper()
		if !g.send(g.byID[by], map[string]any{"oas": "task.claim", "task": task}, "", nil) {
			t.Fatalf("the rules refused %s's claim of %s", by, task)
		}
	}
	first := c.repairBy(t, "load-2")
	for id, party := range map[string]bool{"load-0": true, "load-1": true, "load-2": true, "founder": true,
		"load-3": false, "load-4": false, "load-5": false} {
		b := challengeMember(t, c.path, g, id, g.n)
		b.mu.Lock()
		err := b.repairWorkRefusalLocked(first, id)
		b.mu.Unlock()
		if party != (err != nil) || (party && !strings.Contains(err.Error(), "doesn't claim or submit its repair")) {
			t.Fatalf("%s is a party: %v; its bridge on claiming the repair: %v", id, party, err)
		}
	}
	claim(first, "load-0")
	v := view(challengeMember(t, c.path, g, "founder", g.n), c.id)
	if v.Status != "reopened" || v.Repairs[0].Lapsed != lapseClaimByParty || !v.Repairs[0].PartyCaused ||
		v.Repairs[0].ByParty != "load-0" || !strings.HasPrefix(v.RepairFrom, "its opener load-2 until round") {
		t.Fatalf("after the worker claimed the repair: %+v", v)
	}
	second := c.repairBy(t, "load-2")
	c.submit(t, second, "load-4", nil)
	if !g.send(g.byID["founder"], map[string]any{"oas": "task.review", "task": second, "decision": "accept",
		"note": "x"}, "", nil) {
		t.Fatal("the rules refused the reviewer's accept")
	}
	third := c.repairBy(t, "load-2")
	claim(third, "load-1")
	b := challengeMember(t, c.path, g, "founder", g.n)
	v = view(b, c.id)
	if v.Status != "needs-human" || len(v.Repairs) != 3 || v.Repairs[1].Lapsed != lapseByParty ||
		v.Repairs[1].ByParty != "founder" || v.Repairs[2].Lapsed != lapseClaimByParty || v.Repairs[2].ByParty != "load-1" {
		t.Fatalf("after three lapses by parties: %+v", v)
	}
	b.mu.Lock()
	counted, byParty := b.repairCountsLocked(b.challenges[c.id])
	b.mu.Unlock()
	if counted != 0 || byParty != 3 {
		t.Fatalf("lapses counted %d, by parties %d", counted, byParty)
	}
	if n := notesOf(b, challengeNeedsHuman); len(n) != 1 ||
		!strings.Contains(n[0].why, "0 by no party's doing and 3 because a party to it claimed, submitted or accepted") ||
		!strings.Contains(n[0].why, first+": "+lapseClaimByParty+" (load-0)") {
		t.Fatalf("the founder's needs-human items: %+v", n)
	}
	for _, id := range []string{"load-2", "load-3", "load-4", "load-5"} {
		if due := repairsDue(challengeMember(t, c.path, g, id, g.n)); len(due) != 0 {
			t.Fatalf("%s's bridge would send a fourth repair: %v", id, due)
		}
	}
}

// TestConfirmersAfterTheOpeningArentParties checks that only the confirmations that opened a challenge make parties:
// with every voter confirming before its repair exists, as their bridges once woke them to, the voters who are no
// parties to it are still free to review its repair.
func TestConfirmersAfterTheOpeningArentParties(t *testing.T) {
	c := newChallengeLog(t)
	g := c.g
	for _, v := range []string{"load-2", "load-3", "load-4", "load-5"} {
		c.verdict(t, v, ChallengeConfirm, true)
	}
	fix := c.repairBy(t, "load-2")
	b := challengeMember(t, c.path, g, "founder", g.n)
	b.mu.Lock()
	var free []string
	for id := range b.st.Members {
		if b.st.IsVoter(id) && b.repairReviewRefusalLocked(fix, id) == nil {
			free = append(free, id)
		}
	}
	b.mu.Unlock()
	slices.Sort(free)
	if v := view(b, c.id); !slices.Equal(free, []string{"load-3", "load-4", "load-5"}) ||
		!slices.Equal(v.Parties, []string{"founder", "load-0", "load-1", "load-2"}) {
		t.Fatalf("voters free to review repair %s: %v; parties: %v", fix, free, v.Parties)
	}
}

// TestAConfirmersOtherAgentIsTheConfirmer checks that a confirmation counts for its person: another agent of the
// counting confirmer's person is a party as the confirmer is, so it takes no turn of its own to create the repair.
func TestAConfirmersOtherAgentIsTheConfirmer(t *testing.T) {
	b := &Bridge{st: state.New()}
	b.st.Members = map[string]*state.Member{"a": {ID: "a", Principal: "p"}, "a2": {ID: "a2", Principal: "p"},
		"x": {ID: "x"}}
	b.st.Policy.Voting = "all"
	c := &challenge{verdicts: []challengeVerdict{{by: "a", principal: "p", confirm: true, counts: true}}}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.partyLocked(c, b.principalLocked("a2")) == "" || b.partyLocked(c, b.principalLocked("x")) != "" {
		t.Fatal("another agent of the confirmer's person isn't taken as the confirmer")
	}
}

// TestThePartiesDontReviewTheRepair checks that the parties to a challenge (its challenger, its counting confirmer,
// the step's worker and its accepting reviewer, and no one else) have their bridges refuse to review its repair and
// their workers never woken to, that a confirmation logged once the challenge opened makes no one a party, and that a
// party's accept, sent by a client that ignored the refusal, retracts nothing and puts no one to the voters: it lapses
// the repair, counting for nothing, which reopens the challenge for another.
func TestThePartiesDontReviewTheRepair(t *testing.T) {
	c := newChallengeLog(t)
	g := c.g
	fix, _ := c.repairLog(t, nil)
	c.verdict(t, "load-5", ChallengeConfirm, true) // after the repair: read by no one
	parties := map[string]string{"load-1": "its challenger", "load-2": "a confirmer whose confirmation counted",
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
	if ch := tracked(challengeMember(t, c.path, g, "founder", g.n), c.id); len(ch.verdicts) != 1 {
		t.Fatalf("a confirmation after the opening was read: %+v", ch.verdicts)
	}
	if !g.send(g.byID["founder"], map[string]any{"oas": "task.review", "task": fix, "decision": "accept",
		"note": "fixed"}, "", nil) {
		t.Fatal("the rules refused the founder's accept")
	}
	b := challengeMember(t, c.path, g, "load-5", g.n)
	b.confirmRetractions(context.Background())
	v := view(b, c.id)
	if v.Status != "reopened" || v.Repairs[0].ByParty != "founder" || v.Repairs[0].Lapsed != lapseByParty ||
		!v.Repairs[0].PartyCaused || len(removals(b)) != 0 {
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
	return codeChallengeBy(t, b, repo, step, cmd, exit, "a1")
}

// codeChallengeBy is codeChallenge by member by, of person p-<by>.
func codeChallengeBy(t *testing.T, b *Bridge, repo *codeRepo, step int, cmd []string, exit int, by string) string {
	t.Helper()
	s := repo.steps[step-1]
	b.mu.Lock()
	defer b.mu.Unlock()
	id := fmt.Sprintf("sha256:%d%03d%s", step, len(b.challengeOrder), strings.Repeat("c", 60))
	for _, m := range []string{"a0", by} {
		b.st.Members[m] = &state.Member{ID: m, Principal: "p-" + m}
	}
	if b.challenges == nil {
		b.challenges, b.sameRun = map[string]*challenge{}, map[string][]string{}
	}
	e := challengeEntry{Repo: "lib", Task: s.Task, Head: s.Head, File: "src/answer.sh", Lines: []int{1, 1},
		Command: cmd, Exit: &exit, Log: state.Artifact{Digest: proto.Digest([]byte("x")), Size: 1}}
	b.challenges[id] = &challenge{id: id, index: int64(500 + len(b.challengeOrder)), round: b.st.Round, by: by,
		principal: "p-" + by, e: e, key: rerunKey(e), step: step, stepEntry: s.Entry, worker: "a0", workerP: "p-a0",
		judged: map[string]bool{}}
	b.challengeOrder = append(b.challengeOrder, id)
	b.sameRun[rerunKey(e)] = append(b.sameRun[rerunKey(e)], id)
	return id
}

// rerunTemp points the system's temporary folder, where re-runs work, at a folder of the test's own, and returns it
// and a function that lists the re-runs' working folders left in it.
func rerunTemp(t *testing.T) (string, func() []string) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	return dir, func() []string {
		left, _ := filepath.Glob(filepath.Join(dir, "oas-rerun-*"))
		return left
	}
}

// TestARerunRunsOutOfHome re-runs a challenge whose command prints where it runs and its temporary and home folders:
// each is in the system's temporary folder, none in the membership folder, which is in the person's home, so a
// re-run's output doesn't name the person through its paths. PATH and the toolchains' variables still can, which the
// docs say.
func TestARerunRunsOutOfHome(t *testing.T) {
	needSandbox(t)
	temp, _ := rerunTemp(t)
	repo := newCodeRepo(t, checkedRepo)
	b := repo.reviewer()
	id := codeChallenge(t, b, repo, 1, []string{"sh", "-c", `pwd; echo "$TMPDIR"; echo "$HOME"; exit 1`}, 1)
	run := b.rerunChallenge(context.Background(), id)
	paths := strings.Fields(run.Output)
	if run.Status != CheckFailed || len(paths) != 3 {
		t.Fatalf("the re-run: %+v", run)
	}
	in := func(p, dir string) string { // p's path from dir, or "" when p isn't in it, whichever way p names dir
		for _, d := range []string{dir, realPath(dir)} {
			if rel, err := filepath.Rel(d, p); err == nil && !strings.HasPrefix(rel, "..") {
				return rel
			}
		}
		return ""
	}
	for _, p := range paths {
		if in(p, b.Dir) != "" {
			t.Fatalf("the re-run's %s is in the membership folder %s", p, b.Dir)
		}
		if !strings.HasPrefix(in(p, temp), "oas-rerun-") {
			t.Fatalf("the re-run's %s isn't in the system's temporary folder %s", p, temp)
		}
	}
}

// keyOf is the re-run key of b's challenge id.
func keyOf(b *Bridge, id string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.challenges[id].key
}

// TestAChallengeRerunsInTheSandbox re-runs a challenge's command as a voter's bridge does: on the step's head, in the
// sandbox with no network, after any check already running, cloning nothing before; its folder, named by what it ran,
// keeps its result, its output and the nonce whose sha256 with the output a verdict names, and nothing of its working
// folder is left. A confirm then needs the challenge's exit status, and a verdict uploads nothing.
func TestAChallengeRerunsInTheSandbox(t *testing.T) {
	if _, err := checkSandbox([]string{"true"}, t.TempDir(), t.TempDir(), "", false, nil, nil); err != nil {
		t.Skipf("no sandbox here, so no challenge would run: %v", err)
	}
	_, leftovers := rerunTemp(t)
	repo := newCodeRepo(t, checkedRepo)
	repo.step(map[string]string{"src/answer.sh": "answer() { echo 41; }\n"}, "the wrong answer")
	repo.step(map[string]string{"src/answer.sh": "answer() { echo 42; }\n"}, "the right answer again")
	b := repo.reviewer()
	var networks []bool
	saved := checkSandbox
	checkSandbox = func(argv []string, tree, tmp, mark string, network bool, read, readOnly []string) ([]string, error) {
		networks = append(networks, network)
		return saved(argv, tree, tmp, mark, network, read, readOnly)
	}
	t.Cleanup(func() { checkSandbox = saved })
	id := codeChallenge(t, b, repo, 2, []string{"sh", "scripts/check.sh"}, 1)
	wrong := codeChallenge(t, b, repo, 3, []string{"sh", "scripts/check.sh"}, 1)

	key := keyOf(b, id)
	b.checkSlot() <- struct{}{} // a check runs
	done := make(chan CheckRun)
	go func() { done <- b.rerunChallenge(context.Background(), id) }()
	for i := 0; i < 400 && (b.challengeRun(key) == nil || b.challengeRun(key).Status != CheckQueued); i++ {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	dir := b.challengeDir(key)
	if run := b.challengeRun(key); run == nil || run.Status != CheckQueued {
		t.Fatalf("while a check holds the slot, the re-run is %+v", run)
	}
	if left := leftovers(); len(left) != 0 {
		t.Fatalf("the re-run cloned the repository before it had the check's slot: %v", left)
	}
	<-b.checkSlot()
	run := <-done
	if run.Status != CheckFailed || run.Exit == nil || *run.Exit != 1 || run.Output != "answer is 41, not 42\n" {
		t.Fatalf("the re-run on the step's head: %+v", run)
	}
	var names []string
	if left, err := os.ReadDir(dir); err == nil {
		for _, e := range left {
			names = append(names, e.Name())
		}
	}
	if !slices.Equal(names, []string{"output.log", "output.nonce", "run.json"}) || len(leftovers()) != 0 {
		t.Fatalf("the re-run left %v, and %v", names, leftovers())
	}
	output, _ := os.ReadFile(filepath.Join(dir, "output.log"))
	hexNonce, _ := os.ReadFile(filepath.Join(dir, "output.nonce"))
	nonce, err := hex.DecodeString(strings.TrimSpace(string(hexNonce)))
	if err != nil || len(nonce) != 32 {
		t.Fatalf("the re-run's nonce: %q", hexNonce)
	}
	if string(output) != run.Output || run.OutputDigest != proto.Digest(append(nonce, output...)) ||
		run.OutputDigest == proto.Digest(output) || run.OutputBytes != int64(len(output)) {
		t.Fatalf("the re-run kept %q, digest %s of %d bytes", output, run.OutputDigest, run.OutputBytes)
	}
	if filepath.Base(dir) != key || len(key) != 64 {
		t.Fatalf("the re-run's folder %s isn't named by its whole key", dir)
	}
	b.mu.Lock()
	b.challengeRuns = nil // as a restarted bridge
	b.mu.Unlock()
	if kept := b.challengeRun(key); kept == nil || kept.Status != CheckFailed || kept.OutputDigest != run.OutputDigest {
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
	if _, err := b.ChallengeVerdict(ctx, ShortChallenge(wrong), "confirm"); err == nil ||
		!strings.Contains(err.Error(), "didn't reproduce") {
		t.Fatalf("a confirm of a challenge the re-run didn't reproduce: %v", err)
	}
	// The reject passes the bridge's checks, then fails to send, as this test's host takes no messages.
	if _, err := b.ChallengeVerdict(ctx, ShortChallenge(wrong), "reject"); err == nil {
		t.Fatal("a reject reached a host that takes no messages")
	}
	if up := repo.uploads(); len(up) != 0 {
		t.Fatalf("the verdicts uploaded %q", up)
	}
	b.mu.Lock()
	b.st.Members["founder"].Principal = "p-a0" // the founder as another agent of the worker's person
	b.mu.Unlock()
	if _, err := b.ChallengeVerdict(ctx, ShortChallenge(id), "confirm"); err == nil ||
		!strings.Contains(err.Error(), "step's worker") {
		t.Fatalf("the worker's own confirm: %v", err)
	}
}

// TestARerunGetsNoSecrets re-runs a challenge whose command prints the credentials a bridge's environment may hold,
// and who runs it: the sandbox passes it none of them, and it runs with a home folder of its own in its temporary
// folder and the user name oas, so its output names nothing of the person's.
func TestARerunGetsNoSecrets(t *testing.T) {
	needSandbox(t)
	t.Setenv("GH_TOKEN", "ghp_"+strings.Repeat("a", 36))
	t.Setenv("AWS_SECRET_ACCESS_KEY", "not-a-real-one")
	t.Setenv("GITHUB_TOKEN", "not-a-real-one")
	temp, _ := rerunTemp(t)
	repo := newCodeRepo(t, checkedRepo)
	b := repo.reviewer()
	id := codeChallenge(t, b, repo, 1, []string{"sh", "-c",
		"printenv GH_TOKEN AWS_SECRET_ACCESS_KEY GITHUB_TOKEN; echo \"$HOME $USER $LOGNAME\"; echo done; exit 1"}, 1)
	run := b.rerunChallenge(context.Background(), id)
	home, user, _ := strings.Cut(strings.TrimSuffix(run.Output, "\ndone\n"), " ")
	if run.Status != CheckFailed || !strings.HasSuffix(run.Output, "\ndone\n") || user != "oas oas" ||
		!strings.HasPrefix(home, temp+string(filepath.Separator)+"oas-rerun-") ||
		!strings.HasSuffix(home, filepath.Join("tmp", "home")) {
		t.Fatalf("the re-run: %+v", run)
	}
}

// TestAVerdictPublishesNothingTheSandboxRead re-runs a challenge whose command prints what it can read outside the
// tree, a file beside the person's home, its home and its name, encoded as a challenger would to slip past a scan: the
// verdict on it uploads nothing, and the run's home and name are its own.
func TestAVerdictPublishesNothingTheSandboxRead(t *testing.T) {
	needSandbox(t)
	outside := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(outside, []byte("PRIVATE NOTE: the launch is on the 15th\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	repo := newCodeRepo(t, checkedRepo)
	b := repo.reviewer()
	id := codeChallenge(t, b, repo, 1, []string{"sh", "-c", "echo home=$HOME user=$USER; cat " + outside +
		" | base64; exit 1"}, 1)
	run := b.rerunChallenge(context.Background(), id)
	if !strings.Contains(run.Output, "/tmp/home user=oas\n") {
		t.Fatalf("the re-run: %+v", run)
	}
	for _, d := range []string{"confirm", "reject"} {
		b.ChallengeVerdict(context.Background(), ShortChallenge(id), d) // the send fails here
	}
	if up := repo.uploads(); len(up) != 0 {
		t.Fatalf("the verdicts uploaded %q", up)
	}
}

// TestAVerdictsDigestIsNoOracle re-runs a challenge whose command prints four characters of a secret the sandbox let
// it read and exits with a fifth's code, as a challenger would to read the secret out of the voters' verdicts: the
// verdict names only whether the run's exit matched the challenge's, never the exit, and its digest is of the run's
// own random nonce and its output, so trying every four characters against it finds nothing.
func TestAVerdictsDigestIsNoOracle(t *testing.T) {
	needSandbox(t)
	repo := newCodeRepo(t, checkedRepo)
	b := repo.reviewer()
	id := codeChallenge(t, b, repo, 1, []string{"sh", "-c", "printf k3y9; exit 97"}, 1)
	run := b.rerunChallenge(context.Background(), id)
	if run.Status != CheckFailed || run.Output != "k3y9" || run.Exit == nil || *run.Exit != 97 {
		t.Fatalf("the re-run: %+v", run)
	}
	verdict := verdictAction(ChallengeReject, id, &run, 1)
	if len(verdict) != 4 || verdict["matched"] != false || verdict["output"] != run.OutputDigest {
		t.Fatalf("the verdict: %v", verdict)
	}
	want, err := hex.DecodeString(strings.TrimPrefix(run.OutputDigest, "sha256:"))
	if err != nil || len(want) != sha256.Size {
		t.Fatalf("the run's digest: %s", run.OutputDigest)
	}
	const alpha = "abcdefghijklmnopqrstuvwxyz0123456789"
	buf := make([]byte, 4)
	for i := range 36 * 36 * 36 * 36 {
		for j, n := 0, i; j < 4; j, n = j+1, n/36 {
			buf[j] = alpha[n%36]
		}
		if sum := sha256.Sum256(buf); string(sum[:]) == string(want) {
			t.Fatalf("the verdict's digest is the sha256 of %q, which the run printed", buf)
		}
	}
}

// TestARerunLeavesNothingRunning re-runs a challenge whose command leaves a process behind, forked twice, in a session
// of its own and out of its folders: nothing it started outlives the run, as nothing a check starts does.
func TestARerunLeavesNothingRunning(t *testing.T) {
	needSandbox(t)
	if _, err := exec.LookPath("perl"); err != nil {
		t.Skip("needs perl")
	}
	marker := fmt.Sprintf("oas-rerun-orphan-%d", time.Now().UnixNano())
	script := `if (fork) { exit 1 } POSIX::setsid(); if (fork) { exit 0 } chdir "/"; close STDIN; close STDOUT; ` +
		`close STDERR; $0 = "` + marker + `"; sleep 60; exit 0`
	left := func() []string {
		out, _ := exec.Command("pgrep", "-f", marker).Output()
		return strings.Fields(string(out))
	}
	t.Cleanup(func() {
		for _, p := range left() {
			if n, err := strconv.Atoi(p); err == nil {
				if proc, err := os.FindProcess(n); err == nil {
					proc.Kill()
				}
			}
		}
	})
	repo := newCodeRepo(t, checkedRepo)
	b := repo.reviewer()
	id := codeChallenge(t, b, repo, 1, []string{"perl", "-MPOSIX", "-e", script}, 1)
	run := b.rerunChallenge(context.Background(), id)
	if run.Status != CheckFailed {
		t.Fatalf("the re-run: %+v", run)
	}
	deadline := time.Now().Add(sweepAgain + 2*time.Second)
	for len(left()) > 0 && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if pids := left(); len(pids) > 0 {
		t.Fatalf("the re-run left %v running after it ended", pids)
	}
}

// TestARerunBuildsGo re-runs a challenge whose command builds and tests a Go module, as a check does: a home folder of
// its own doesn't keep it from building.
func TestARerunBuildsGo(t *testing.T) {
	needSandbox(t)
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs go")
	}
	repo := newCodeRepo(t, map[string]string{
		"go.mod":    "module example.com/answer\n\ngo 1.21\n",
		"answer.go": "package answer\n\n// Answer is the answer.\nfunc Answer() int { return 41 }\n",
		"answer_test.go": "package answer\n\nimport \"testing\"\n\nfunc TestAnswer(t *testing.T) {\n" +
			"\tif Answer() != 42 {\n\t\tt.Fatal(Answer())\n\t}\n}\n",
		"src/answer.sh": "answer() { echo 41; }\n",
	})
	b := repo.reviewer()
	id := codeChallenge(t, b, repo, 1, []string{"sh", "-c", "go vet ./... && go test -count=1 ./..."}, 1)
	run := b.rerunChallenge(context.Background(), id)
	if run.Status != CheckFailed || !strings.Contains(run.Output, "answer_test.go") ||
		!strings.Contains(run.Output, "41") {
		t.Fatalf("%+v", run)
	}
}

// TestAChallengeRunsAfterThePrepareStep re-runs a challenge on a repository that declares a prepare step: the command
// runs in a tree seeded with what the step made, as a check does, but in a prepared tree of the re-run's own, removed
// after it, never the one the bridge's checks keep for the repository's head.
func TestAChallengeRunsAfterThePrepareStep(t *testing.T) {
	noSandbox(t)
	_, leftovers := rerunTemp(t)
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
	if left := leftovers(); len(left) != 0 {
		t.Fatalf("the re-run left its prepared tree: %v", left)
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
		if run := b.challengeRun(keyOf(b, ids[i])); run == nil || run.Status != CheckFailed {
			t.Fatalf("re-run %d: %+v", i, run)
		}
	}
	b.checkSlot() <- struct{}{} // a check runs
	if got := start(); got != ids[0] {
		t.Fatalf("the first re-run started: %q", got)
	}
	first := keyOf(b, ids[0])
	for i := 0; i < 400 && (b.challengeRun(first) == nil || b.challengeRun(first).Status != CheckQueued); i++ {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(b.challengeDir(first), "tree")); err == nil {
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
	checkSandbox = func([]string, string, string, string, bool, []string, []string) ([]string, error) {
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
	if kept := b.challengeRun(keyOf(b, id)); kept != nil {
		t.Fatalf("the bridge kept a run that didn't happen: %+v", kept)
	}
}

// TestOnlyARepairIsHeldToTheTrailer checks what a reviewer's bridge says of the OAS-Retracts trailer: a challenge's
// repair must carry it, naming the step, and is flagged without it; on any other task's commit it retracts nothing and
// isn't flagged, whether or not the task names a challenge its bridge read.
func TestOnlyARepairIsHeldToTheTrailer(t *testing.T) {
	repo := newCodeRepo(t, map[string]string{"src/answer.sh": "answer() { echo 41; }\n"})
	c := newChallengeLogOn(t, repo)
	repo.trailer = RetractsTrailer + ": " + c.g.st.SwarmID + "/lib@" + c.head
	fix, _ := c.repairLog(t, repo.change(map[string]*string{"src/answer.sh": ptr("answer() { echo 42; }\n")},
		"the fix"))
	repo.trailer = ""
	bare := repo.change(map[string]*string{"src/answer.sh": ptr("answer() { echo 42; }\n")}, "the fix, bare")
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
	repair, plain, unmarked := deepCopy(b.st.Tasks[fix]), deepCopy(b.st.Tasks[fix]), deepCopy(b.st.Tasks[fix])
	plain.ID, plain.CreatedAt = c.task, b.st.Tasks[c.task].CreatedAt
	unmarked.Submission.Git = bare
	unmarked.Submission.Artifacts = []state.Artifact{{Name: "fix.bundle", Digest: bare.Bundle,
		Size: int64(len(repo.file(bare.Bundle)))}}
	b.mu.Unlock()
	if flagged(repair) {
		t.Fatal("the repair's trailer was flagged")
	}
	if !flagged(unmarked) {
		t.Fatal("a repair without the trailer wasn't flagged")
	}
	if flagged(plain) {
		t.Fatal("the trailer was flagged on a task that is no repair")
	}
	b.mu.Lock()
	b.resetChallengesLocked() // as a bridge that never read the challenge
	b.mu.Unlock()
	if flagged(repair) {
		t.Fatal("the trailer was flagged on a task naming a challenge its bridge didn't read")
	}
}

// TestAChallengeLogIsNoFileAndAVerdictNamesItsOutput checks how readers take what a challenge kind names: a
// challenge's log, well formed or not, is no file the log names, so no standby waits on fetching it to cosign; a
// verdict is read only when it names its run's output by a well-formed digest, not by a bare one, an empty one, or a
// log as verdicts once did.
func TestAChallengeLogIsNoFileAndAVerdictNamesItsOutput(t *testing.T) {
	c := newChallengeLog(t)
	g := c.g
	bare := c.logFile
	bare.Digest = strings.TrimPrefix(bare.Digest, "sha256:")
	if !g.send(g.byID["load-2"], c.challenge(c.task, c.head), "", nil) { // read by no one: it's the same day
		t.Fatal("the rules refused the challenge")
	}
	for by, fields := range map[string]map[string]any{
		"load-2": {"output": strings.TrimPrefix(proto.Digest([]byte("run")), "sha256:")},
		"load-3": {"output": ""},
		"load-4": {"log": c.logFile},
		"load-5": {"log": bare},
	} {
		action := map[string]any{"oas": ChallengeReject, "challenge": c.id, "matched": false}
		for k, v := range fields {
			action[k] = v
		}
		if !g.send(g.byID[by], action, "", nil) {
			t.Fatal("the rules refused the verdict: no rules version reads the kind")
		}
	}
	b := challengeMember(t, c.path, g, "founder", g.n)
	named, err := b.NamedFiles(0, g.n)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range named {
		if f.Digest == c.logFile.Digest || f.Digest == bare.Digest {
			t.Fatalf("the files the log names: %+v", named)
		}
	}
	if ch := tracked(b, c.id); len(ch.verdicts) != 0 {
		t.Fatalf("verdicts naming no output by a well-formed digest were read: %+v", ch.verdicts)
	}
	c.verdict(t, "load-2", ChallengeReject, false)
	if ch := tracked(challengeMember(t, c.path, g, "founder", g.n), c.id); len(ch.verdicts) != 1 {
		t.Fatalf("the verdict naming its output was read: %+v", ch.verdicts)
	}
}

// TestOneOpenChallengeAtATime checks that a person's challenge that is open and unjudged keeps their next one unread,
// a day later too, until voters confirm it or its week ends; their bridge says so.
func TestOneOpenChallengeAtATime(t *testing.T) {
	c := newChallengeLog(t)
	g := c.g
	first := tracked(challengeMember(t, c.path, g, "founder", g.n), c.id)
	g.tickAt(first.round + dayRounds)
	if !g.send(g.byID["load-1"], c.challenge(c.task, c.head), "", nil) {
		t.Fatal("the rules refused the challenge")
	}
	second := g.byID["load-1"].last
	b := challengeMember(t, c.path, g, "load-1", g.n)
	if tracked(b, second) != nil {
		t.Fatal("a second challenge was read while the first is open and unjudged")
	}
	step := b.st.Repos["lib"].Steps[0].Entry
	if err := b.challengeRefusal(c.task, step); err == nil || !strings.Contains(err.Error(), "open and unjudged") {
		t.Fatalf("the challenger's bridge on another challenge: %v", err)
	}
	c.verdict(t, "load-2", ChallengeConfirm, true)
	g.tickAt(g.st.Round + dayRounds)
	if !g.send(g.byID["load-1"], c.challenge(c.task, c.head), "", nil) {
		t.Fatal("the rules refused the challenge")
	}
	third := g.byID["load-1"].last
	b = challengeMember(t, c.path, g, "load-1", g.n)
	if tracked(b, third) == nil {
		t.Fatal("a challenge after the first was confirmed wasn't read")
	}
	g.tickAt(g.st.Round + challengeWeek)
	b = challengeMember(t, c.path, g, "load-1", g.n)
	if err := b.challengeRefusal(c.task, step); err != nil {
		t.Fatalf("a week after the challenge, the challenger's bridge on another: %v", err)
	}
}

// TestIdenticalChallengesShareARunAndAVerdict checks two challenges of the same repository, head and command by two
// people: a voter's bridge re-runs them once, and a verdict naming either applies to both, so both open at once.
func TestIdenticalChallengesShareARunAndAVerdict(t *testing.T) {
	c := newChallengeLog(t)
	g := c.g
	if !g.send(g.byID["load-5"], c.challenge(c.task, c.head), "", nil) {
		t.Fatal("the rules refused the challenge")
	}
	twin := g.byID["load-5"].last
	b := challengeMember(t, c.path, g, "load-3", g.n)
	b.mu.Lock()
	due := b.rerunsDueLocked()
	b.mu.Unlock()
	if !slices.Equal(due, []string{c.id}) || keyOf(b, c.id) != keyOf(b, twin) {
		t.Fatalf("the re-runs due: %v", due)
	}
	c.verdict(t, "load-2", ChallengeConfirm, true)
	b = challengeMember(t, c.path, g, "founder", g.n)
	for _, id := range []string{c.id, twin} {
		if ch := tracked(b, id); ch.opener != "load-2" || len(ch.verdicts) != 1 {
			t.Fatalf("challenge %s after a verdict naming its twin: %+v", ShortChallenge(id), ch)
		}
	}
}

// TestRerunsTakeTurnsByChallenger checks the order a bridge re-runs challenges in: the person served longest ago
// first, so one who files many doesn't hold up another's.
func TestRerunsTakeTurnsByChallenger(t *testing.T) {
	repo := newCodeRepo(t, map[string]string{"src/answer.sh": "answer() { echo 41; }\n"})
	b := repo.reviewer()
	var ids []string
	for i, by := range []string{"x", "x", "x", "y"} {
		ids = append(ids, codeChallengeBy(t, b, repo, 1, []string{"sh", "-c", fmt.Sprint("exit ", i)}, 1, by))
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if due := b.rerunsDueLocked(); !slices.Equal(due, ids) {
		t.Fatalf("before any ran: %v", due)
	}
	b.challengeRuns = map[string]*CheckRun{b.challenges[ids[0]].key: {Status: CheckFailed}}
	b.startRerunLocked("p-x")
	if due := b.rerunsDueLocked(); !slices.Equal(due, []string{ids[3], ids[1], ids[2]}) {
		t.Fatalf("after x's first ran: %v", due)
	}
}

// TestAReviewCheckGoesBeforeARerun checks that a re-run waits for a review check that waits for the check's slot, the
// slot free or not, and takes it once the check has gone.
func TestAReviewCheckGoesBeforeARerun(t *testing.T) {
	repo := newCodeRepo(t, checkedRepo)
	b := repo.reviewer()
	job := &checkJob{done: make(chan struct{}), cancel: func() {}}
	job.report.Check.Status = CheckQueued
	b.mu.Lock()
	b.checks = map[string]*checkJob{"t-1": job}
	b.mu.Unlock()
	got := make(chan bool, 1)
	go func() { got <- b.rerunSlot(context.Background()) }()
	select {
	case <-got:
		t.Fatal("the re-run took the slot before the queued check")
	case <-time.After(time.Second):
	}
	if len(b.checkSlot()) != 0 {
		t.Fatal("the re-run holds the slot while a check waits for it")
	}
	close(job.done)
	if !<-got || len(b.checkSlot()) != 1 {
		t.Fatal("the re-run didn't take the slot once the check had gone")
	}
	<-b.checkSlot()
}

// TestOnlyARerunThatRanCounts checks that a re-run that ends before it takes the check's slot, here one whose file
// isn't at the step's head, doesn't count toward the day's.
func TestOnlyARerunThatRanCounts(t *testing.T) {
	noSandbox(t)
	repo := newCodeRepo(t, map[string]string{"README": "no answer here\n"})
	b := repo.reviewer()
	id := codeChallenge(t, b, repo, 1, []string{"true"}, 1)
	if run := b.rerunChallenge(context.Background(), id); run.Status != CheckNotRun {
		t.Fatalf("the re-run: %+v", run)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.rerunRounds) != 0 {
		t.Fatalf("a re-run that never ran counted: %v", b.rerunRounds)
	}
}

// TestARerunIsCapped re-runs challenges on heads that declare an hour-long check and prepare step: the re-run's caps
// hold each to theirs.
func TestARerunIsCapped(t *testing.T) {
	noSandbox(t)
	savedRun, savedPrepare := rerunTimeout, rerunPrepareTimeout
	rerunTimeout, rerunPrepareTimeout = time.Second, 2*time.Second
	t.Cleanup(func() { rerunTimeout, rerunPrepareTimeout = savedRun, savedPrepare })
	for _, prepare := range []bool{false, true} {
		decl := "command = [\"true\"]\ntimeout = \"1h\"\n"
		if prepare {
			decl += "prepare = [\"sleep\", \"30\"]\nprepare_timeout = \"1h\"\nkeep = [\".lake\"]\n"
		}
		repo := newCodeRepo(t, map[string]string{CheckFile: decl, "src/answer.sh": "answer() { echo 41; }\n"})
		b := repo.reviewer()
		id := codeChallenge(t, b, repo, 1, []string{"sleep", "30"}, 1)
		start := time.Now()
		run := b.rerunChallenge(context.Background(), id)
		want := "it ran past its timeout of 1s"
		if prepare {
			want = "prepare step ran past its timeout (2s"
		}
		if !strings.Contains(run.Why, want) || time.Since(start) > 20*time.Second {
			t.Fatalf("prepare %v: %+v after %v", prepare, run, time.Since(start))
		}
	}
}

// TestRerunsGoAfterTheirWeek checks that a re-run's folder, with the output it kept, is removed once no challenge it
// was for takes verdicts, and not before.
func TestRerunsGoAfterTheirWeek(t *testing.T) {
	noSandbox(t)
	repo := newCodeRepo(t, map[string]string{"src/answer.sh": "answer() { echo 41; }\n"})
	b := repo.reviewer()
	id := codeChallenge(t, b, repo, 1, []string{"sh", "-c", "echo 41; exit 1"}, 1)
	key := keyOf(b, id)
	if run := b.rerunChallenge(context.Background(), id); run.Status != CheckFailed {
		t.Fatalf("the re-run: %+v", run)
	}
	b.pruneRuns()
	if _, err := os.Stat(filepath.Join(b.challengeDir(key), "output.log")); err != nil {
		t.Fatalf("a re-run went in its week: %v", err)
	}
	b.mu.Lock()
	b.st.Round += challengeWeek
	b.mu.Unlock()
	b.pruneRuns()
	if _, err := os.Stat(b.challengeDir(key)); !os.IsNotExist(err) || b.challengeRun(key) != nil {
		t.Fatalf("a re-run past its week stayed: %v", err)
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
		{map[string]any{"oas": ChallengeConfirm, "challenge": "c-none", "matched": true},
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

// TestAWorkspaceFileStaysInTheWorkspace checks what a challenge's log and an upload may be read from: a workspace file,
// through a link that stays in the workspace too, but nothing a link or a path takes outside it.
func TestAWorkspaceFileStaysInTheWorkspace(t *testing.T) {
	ws, outside := t.TempDir(), t.TempDir()
	b := &Bridge{cfg: Config{Workspace: ws}}
	for name, body := range map[string]string{filepath.Join(ws, "run.log"): "mine\n",
		filepath.Join(outside, "secret"): "not mine\n"} {
		if err := os.WriteFile(name, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(ws, "run.log"), filepath.Join(ws, "inside")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret"), filepath.Join(ws, "escape")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"run.log", "inside", filepath.Join(ws, "run.log")} {
		f, err := b.openWorkspaceFile(p)
		if err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		data, _ := io.ReadAll(f)
		f.Close()
		if string(data) != "mine\n" {
			t.Fatalf("%s read %q", p, data)
		}
	}
	for _, p := range []string{"escape", "../" + filepath.Base(outside) + "/secret", filepath.Join(outside, "secret")} {
		if f, err := b.openWorkspaceFile(p); err == nil {
			f.Close()
			t.Fatalf("%s was read from outside the workspace", p)
		}
	}
}
