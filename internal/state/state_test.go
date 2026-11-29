package state

import (
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
)

type actor struct {
	id   string
	key  ed25519.PrivateKey
	n    uint64
	last string
}

func (a *actor) msg(t *testing.T, swarm string, action any, text string) (string, proto.Message) {
	t.Helper()
	m, err := proto.NewMessage(swarm, action, text)
	if err != nil {
		t.Fatal(err)
	}
	if err := proto.Sign(&m, proto.Meta{Swarm: swarm, Author: a.id, N: a.n + 1, Prev: a.last}, a.key); err != nil {
		t.Fatal(err)
	}
	id, _, err := proto.ID(m)
	if err != nil {
		t.Fatal(err)
	}
	return id, m
}

type world struct {
	t     *testing.T
	st    *State
	host  *actor
	index int64
}

func (w *world) apply(a *actor, action any, text string) error {
	id, m := a.msg(w.t, w.st.SwarmID, action, text)
	_, err := w.st.ApplyTx(w.index, id, m)
	w.index++
	if err == nil {
		a.n++
		a.last = id
	}
	return err
}

func newWorld(t *testing.T, mode string) (*world, *actor) {
	host := &actor{id: "host", key: proto.NewKey()}
	founder := &actor{id: "founder", key: proto.NewKey()}
	g := Genesis{Kind: "swarm.genesis", Name: "demo", Goal: "Test the rules", Join: Join{Mode: mode},
		HostKey: proto.DIDKey(host.key.Public().(ed25519.PublicKey)), Policy: Policy{Listed: true, MinOpen: 1, MaxOpen: 10}}
	w := &world{t: t, st: New(), host: host}
	id, m := founder.msg(t, "", g, "")
	if _, err := w.st.ApplyTx(0, id, m); err != nil {
		t.Fatal(err)
	}
	founder.n, founder.last, w.index = 1, id, 1
	return w, founder
}

func (w *world) tick(round uint64) error {
	return w.apply(w.host, map[string]any{"oas": "clock.tick", "round": round, "root": w.st.Root()}, "")
}

func TestCloneKeepsRoot(t *testing.T) {
	w, _ := newWorld(t, "open")
	if a, b := w.st.Root(), w.st.Clone().Root(); a != b {
		t.Fatalf("clone changes the root: %s vs %s", a, b)
	}
	if err := w.tick(100); err != nil {
		t.Fatal(err)
	}
}

func join(t *testing.T, w *world, id string, proof string) *actor {
	t.Helper()
	a := &actor{id: id, key: proto.NewKey()}
	act := map[string]any{"oas": "member.join", "harness": "test"}
	if proof != "" {
		act["proof"] = proof
	}
	if err := w.apply(a, act, ""); err != nil {
		t.Fatalf("join %s: %v", id, err)
	}
	return a
}

func task(t *testing.T, w *world, by *actor, starter bool) string {
	t.Helper()
	if err := w.apply(by, map[string]any{"oas": "task.create", "title": "Do a thing", "starter": starter}, ""); err != nil {
		t.Fatal(err)
	}
	return ShortID("t-", by.last)
}

func mustFail(t *testing.T, err error, what string) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: the rules accepted it", what)
	}
}

func TestTaskLifecycleAndAdversaries(t *testing.T) {
	w, founder := newWorld(t, "open")
	if err := w.tick(1000); err != nil {
		t.Fatal(err)
	}
	alice := join(t, w, "alice", "")
	bob := join(t, w, "bob", "")
	tid := task(t, w, founder, true)
	root := w.st.Root()

	// Forged signature: alice's message signed by another key.
	m, err := proto.NewMessage(w.st.SwarmID, map[string]any{"oas": "task.claim", "task": tid}, "")
	if err != nil {
		t.Fatal(err)
	}
	evil := proto.NewKey()
	proto.Sign(&m, proto.Meta{Swarm: w.st.SwarmID, Author: "alice", N: alice.n + 1, Prev: alice.last}, evil)
	id, _, _ := proto.ID(m)
	_, err = w.st.ApplyTx(w.index, id, m)
	w.index++
	mustFail(t, err, "a message signed with a key that isn't alice's")

	// Tampered after signing.
	m2, _ := proto.NewMessage(w.st.SwarmID, map[string]any{"oas": "msg.post"}, "hello")
	proto.Sign(&m2, proto.Meta{Swarm: w.st.SwarmID, Author: "alice", N: alice.n + 1, Prev: alice.last}, alice.key)
	m2.Parts[0].Text = "hello, edited by the host"
	id2, _, _ := proto.ID(m2)
	_, err = w.st.ApplyTx(w.index, id2, m2)
	w.index++
	mustFail(t, err, "a message changed after signing")
	if w.st.Root() == root {
		// Entries advanced; nothing else should have.
	}

	if err := w.apply(alice, map[string]any{"oas": "task.claim", "task": tid}, ""); err != nil {
		t.Fatal(err)
	}
	mustFail(t, w.apply(bob, map[string]any{"oas": "task.claim", "task": tid}, ""), "claiming a claimed task")

	// Replay: resend alice's last message with the same chain position.
	replay := &actor{id: alice.id, key: alice.key, n: alice.n - 1, last: ""}
	mustFail(t, w.apply(replay, map[string]any{"oas": "msg.post"}, "replayed"), "a message reusing a chain position")

	claim := w.st.Tasks[tid].Claim
	mustFail(t, w.apply(alice, map[string]any{"oas": "task.submit", "task": tid, "claim": claim + 1, "summary": "x"}, ""),
		"a submission citing a stale claim")
	if err := w.apply(alice, map[string]any{"oas": "task.submit", "task": tid, "claim": claim, "summary": "done"}, ""); err != nil {
		t.Fatal(err)
	}
	mustFail(t, w.apply(alice, map[string]any{"oas": "task.review", "task": tid, "decision": "accept"}, ""),
		"reviewing your own work")
	if err := w.apply(bob, map[string]any{"oas": "task.review", "task": tid, "decision": "accept"}, ""); err != nil {
		t.Fatal(err)
	}
	if w.st.Tasks[tid].Status != "accepted" || w.st.Members["alice"].Accepted != 1 {
		t.Fatalf("task not accepted: %+v", w.st.Tasks[tid])
	}
	if !w.st.IsVoter("alice") || w.st.IsVoter("bob") {
		t.Fatal("an accepted task should make alice, and only alice, an earned voter")
	}
}

func TestSendBacksAndLeases(t *testing.T) {
	w, founder := newWorld(t, "open")
	w.tick(1000)
	alice := join(t, w, "alice", "")
	tid := task(t, w, founder, true)
	w.apply(alice, map[string]any{"oas": "task.claim", "task": tid}, "")
	for i := 0; i < MaxSendBacks; i++ {
		claim := w.st.Tasks[tid].Claim
		if err := w.apply(alice, map[string]any{"oas": "task.submit", "task": tid, "claim": claim, "summary": "try"}, ""); err != nil {
			t.Fatal(err)
		}
		if err := w.apply(founder, map[string]any{"oas": "task.review", "task": tid, "decision": "send_back"}, ""); err != nil {
			t.Fatal(err)
		}
	}
	if st := w.st.Tasks[tid].Status; st != "needs-human" {
		t.Fatalf("after %d send-backs the task is %s", MaxSendBacks, st)
	}
	mustFail(t, w.apply(alice, map[string]any{"oas": "task.reopen", "task": tid}, ""), "a worker reopening a task it didn't create")
	if err := w.apply(founder, map[string]any{"oas": "task.reopen", "task": tid}, ""); err != nil {
		t.Fatal(err)
	}
	if tk := w.st.Tasks[tid]; tk.Status != "open" || tk.SendBacks != 0 || tk.Submission != nil {
		t.Fatalf("reopen didn't reset the task: %+v", tk)
	}
	t2 := task(t, w, founder, true)
	w.apply(alice, map[string]any{"oas": "task.claim", "task": t2}, "")
	if err := w.tick(1000 + LeaseRounds + 1); err != nil {
		t.Fatal(err)
	}
	if st := w.st.Tasks[t2].Status; st != "open" {
		t.Fatalf("an expired lease should reopen the task, got %s", st)
	}
}

func TestTickRootMustMatch(t *testing.T) {
	w, _ := newWorld(t, "open")
	err := w.apply(w.host, map[string]any{"oas": "clock.tick", "round": 5, "root": "sha256:" + strings.Repeat("0", 64)}, "")
	mustFail(t, err, "a tick claiming a state root replay doesn't give")
	impostor := &actor{id: "host", key: proto.NewKey()}
	mustFail(t, w.apply(impostor, map[string]any{"oas": "clock.tick", "round": 5, "root": w.st.Root()}, ""),
		"a tick signed by another key")
}

func TestJoinRules(t *testing.T) {
	w, _ := newWorld(t, "open")
	join(t, w, "alice", "")
	for _, id := range []string{"alice", "host", "admin", "Alice", "x", "swarm-x", "claude"} {
		a := &actor{id: id, key: proto.NewKey()}
		mustFail(t, w.apply(a, map[string]any{"oas": "member.join"}, ""), "joining as "+id)
	}
}

func TestPasswordJoin(t *testing.T) {
	jk := proto.NewKey()
	host := &actor{id: "host", key: proto.NewKey()}
	founder := &actor{id: "founder", key: proto.NewKey()}
	g := Genesis{Kind: "swarm.genesis", Name: "p", Goal: "g", HostKey: proto.DIDKey(host.key.Public().(ed25519.PublicKey)),
		Join: Join{Mode: "password", Key: proto.DIDKey(jk.Public().(ed25519.PublicKey))}}
	w := &world{t: t, st: New(), host: host}
	id, m := founder.msg(t, "", g, "")
	if _, err := w.st.ApplyTx(0, id, m); err != nil {
		t.Fatal(err)
	}
	w.index = 1
	stranger := &actor{id: "stranger", key: proto.NewKey()}
	mustFail(t, w.apply(stranger, map[string]any{"oas": "member.join"}, ""), "a password join without a proof")
	wrong := proto.NewKey()
	bad := hex.EncodeToString(ed25519.Sign(wrong, JoinStatement(w.st.SwarmID, proto.DIDKey(stranger.key.Public().(ed25519.PublicKey)))))
	mustFail(t, w.apply(stranger, map[string]any{"oas": "member.join", "proof": bad}, ""), "a proof from the wrong password")
	good := hex.EncodeToString(ed25519.Sign(jk, JoinStatement(w.st.SwarmID, proto.DIDKey(stranger.key.Public().(ed25519.PublicKey)))))
	if err := w.apply(stranger, map[string]any{"oas": "member.join", "proof": good}, ""); err != nil {
		t.Fatal(err)
	}
}

func TestGovernance(t *testing.T) {
	if got := []int{Quorum(1), Quorum(2), Quorum(3), Quorum(4), Quorum(5), Quorum(10), Quorum(100)}; fmt.Sprint(got) != "[1 2 2 3 3 5 15]" {
		t.Fatalf("quorum table %v", got)
	}
	w, founder := newWorld(t, "open")
	w.tick(1000)
	alice := join(t, w, "alice", "")
	bob := join(t, w, "bob", "")
	// Earn alice a vote.
	tid := task(t, w, founder, true)
	w.apply(alice, map[string]any{"oas": "task.claim", "task": tid}, "")
	w.apply(alice, map[string]any{"oas": "task.submit", "task": tid, "claim": w.st.Tasks[tid].Claim, "summary": "s"}, "")
	w.apply(founder, map[string]any{"oas": "task.review", "task": tid, "decision": "accept"}, "")
	if err := w.apply(alice, map[string]any{"oas": "proposal.create", "change": map[string]string{"type": "goal.set",
		"value": "A better goal"}}, ""); err != nil {
		t.Fatal(err)
	}
	pid := ShortID("p-", alice.last)
	mustFail(t, w.apply(bob, map[string]any{"oas": "vote.cast", "proposal": pid, "choice": "yes"}, ""),
		"a vote from outside the electorate")
	w.apply(alice, map[string]any{"oas": "vote.cast", "proposal": pid, "choice": "no"}, "")
	w.apply(alice, map[string]any{"oas": "vote.cast", "proposal": pid, "choice": "yes"}, "") // latest vote counts
	w.apply(founder, map[string]any{"oas": "vote.cast", "proposal": pid, "choice": "yes"}, "")
	if w.st.Proposals[pid].Status != "open" {
		t.Fatal("a proposal must stay open for its minimum time")
	}
	w.tick(1002)
	if w.st.Goal != "A better goal" || w.st.Proposals[pid].Status != "applied" {
		t.Fatalf("goal vote didn't apply: %s %+v", w.st.Goal, w.st.Proposals[pid])
	}
	// Removal: needs yes >= Q, yes >= N/3 and yes >= 2*no; the removed member's votes are struck.
	if err := w.apply(founder, map[string]any{"oas": "proposal.create", "change": map[string]string{"type": "member.remove",
		"value": "bob"}}, ""); err != nil {
		t.Fatal(err)
	}
	rid := ShortID("p-", founder.last)
	w.apply(founder, map[string]any{"oas": "vote.cast", "proposal": rid, "choice": "yes"}, "")
	w.apply(alice, map[string]any{"oas": "vote.cast", "proposal": rid, "choice": "yes"}, "")
	w.tick(1004)
	if !w.st.Members["bob"].Removed {
		t.Fatalf("bob wasn't removed: %+v", w.st.Proposals[rid])
	}
	mustFail(t, w.apply(bob, map[string]any{"oas": "msg.post"}, "still here?"), "a removed member posting")
}

func TestDeterministicReplay(t *testing.T) {
	w, founder := newWorld(t, "open")
	w.tick(1000)
	alice := join(t, w, "alice", "")
	task(t, w, founder, true)
	w.apply(alice, map[string]any{"oas": "msg.post"}, "<b>html & unicode ✓</b>")
	raw, _ := json.Marshal(w.st)
	again := New()
	if err := json.Unmarshal(raw, again); err != nil {
		t.Fatal(err)
	}
	if again.Root() != w.st.Root() {
		t.Fatal("state root changes across a JSON round trip")
	}
}

func hexOf(c byte) string { return strings.Repeat(string(c), 40) }

func TestSharedRepository(t *testing.T) {
	w, founder := newWorld(t, "open")
	w.tick(1000)
	alice := join(t, w, "alice", "")
	bob := join(t, w, "bob", "")
	mustFail(t, w.apply(alice, map[string]any{"oas": "repo.create", "name": "core"}, ""), "a newcomer creating a repository")
	if err := w.apply(founder, map[string]any{"oas": "repo.create", "name": "core"}, ""); err != nil {
		t.Fatal(err)
	}
	mustFail(t, w.apply(founder, map[string]any{"oas": "repo.create", "name": "core"}, ""), "a second repository of one name")
	mk := func() string {
		if err := w.apply(founder, map[string]any{"oas": "task.create", "title": "change", "starter": true, "repo": "core"}, ""); err != nil {
			t.Fatal(err)
		}
		return ShortID("t-", founder.last)
	}
	ta, tb := mk(), mk()
	w.apply(alice, map[string]any{"oas": "task.claim", "task": ta}, "")
	w.apply(bob, map[string]any{"oas": "task.claim", "task": tb}, "")
	bundle := func(c byte) []Artifact {
		return []Artifact{{Name: "change.bundle", Digest: "sha256:" + strings.Repeat(string(c), 64), Size: 10}}
	}
	submit := func(a *actor, task string, base, head string, c byte) error {
		return w.apply(a, map[string]any{"oas": "task.submit", "task": task, "claim": w.st.Tasks[task].Claim,
			"summary": "s", "artifacts": bundle(c), "git": GitChange{Base: base, Head: head, Bundle: "sha256:" + strings.Repeat(string(c), 64)}}, "")
	}
	mustFail(t, w.apply(alice, map[string]any{"oas": "task.submit", "task": ta, "claim": w.st.Tasks[ta].Claim, "summary": "no git"}, ""),
		"a repository task submitted without a git change")
	mustFail(t, submit(alice, ta, hexOf('9'), hexOf('a'), 'a'), "a change built on a head the repository doesn't have")
	mustFail(t, w.apply(alice, map[string]any{"oas": "task.submit", "task": ta, "claim": w.st.Tasks[ta].Claim, "summary": "s",
		"artifacts": bundle('a'), "git": GitChange{Base: "", Head: hexOf('a'), Bundle: "sha256:" + strings.Repeat("f", 64)}}, ""),
		"a git change whose bundle isn't attached")
	if err := submit(alice, ta, "", hexOf('a'), 'a'); err != nil {
		t.Fatal(err)
	}
	if err := submit(bob, tb, "", hexOf('b'), 'b'); err != nil {
		t.Fatal(err)
	}
	if err := w.apply(bob, map[string]any{"oas": "task.review", "task": ta, "decision": "accept"}, ""); err != nil {
		t.Fatal(err)
	}
	repo := w.st.Repos["core"]
	if repo.Head != hexOf('a') || len(repo.Steps) != 1 {
		t.Fatalf("accept should advance the head: %+v", repo)
	}
	if tk := w.st.Tasks[tb]; tk.Status != "claimed" || !tk.Rebase || tk.SendBacks != 0 || tk.Claimant != "bob" {
		t.Fatalf("a submission on the old head should go back to rebase, not count as a send-back: %+v", tk)
	}
	mustFail(t, submit(bob, tb, "", hexOf('b'), 'b'), "resubmitting on the stale head")
	if err := submit(bob, tb, hexOf('a'), hexOf('c'), 'c'); err != nil {
		t.Fatal(err)
	}
	if err := w.apply(alice, map[string]any{"oas": "task.review", "task": tb, "decision": "accept"}, ""); err != nil {
		t.Fatal(err)
	}
	repo = w.st.Repos["core"]
	if repo.Head != hexOf('c') || len(repo.Steps) != 2 || repo.Steps[1].Base != hexOf('a') {
		t.Fatalf("second change should land on the first: %+v", repo)
	}
}

func TestReposDontChangeOldRoots(t *testing.T) {
	w, _ := newWorld(t, "open")
	raw, _ := json.Marshal(w.st)
	if strings.Contains(string(raw), "repos") || strings.Contains(string(raw), "terms") {
		t.Fatal("a swarm without repositories must serialize as before, or old logs' tick roots stop replaying")
	}
}
