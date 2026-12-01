package relay

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/tlog"
)

var said atomic.Int64

// say posts a message from author, signed with key, with a proof, and returns the relay's verdict.
func (w *world) say(r *Relay, author string, key ed25519.PrivateKey, p *Proof) error {
	_, err := r.Submit(context.Background(), w.swarm, Submission{Message: w.msg(author, key,
		fmt.Sprintf("message %d", said.Add(1))), Genesis: &w.genesis, Proof: p})
	return err
}

// addStandby names a new standby in the policy and returns it with its key.
func (w *world) addStandby(name string) (standby, ed25519.PrivateKey) {
	key := proto.NewKey()
	sb := standby{Name: name, URL: "https://" + name + ".example", Key: proto.DIDKey(key.Public().(ed25519.PublicKey)),
		VKey: name + "+00000000+AQ=="}
	list, _ := w.policy["standbys"].([]standby)
	w.policy["standbys"] = append(append([]standby(nil), list...), sb)
	return sb, key
}

// forkAt is a copy of the world with the log's first n entries: the same swarm, members and host, its own log and
// policy.
func (w *world) forkAt(n int64) *world {
	f := *w
	f.tree, f.leaves = tlog.Tree{}, nil
	f.policy, f.members = map[string]any{}, map[string]map[string]any{}
	for k, v := range w.policy {
		f.policy[k] = v
	}
	for k, v := range w.members {
		f.members[k] = v
	}
	for _, l := range w.leaves[:n] {
		f.add(l)
	}
	return &f
}

func (w *world) fork() *world { return w.forkAt(w.tree.Size()) }

// notice is a host.failure from a member, or a host.move from a standby, proposing the next tenure on target with the
// whole log as its base and the host's checkpoint of it as the base note.
func (w *world) notice(kind, author string, key ed25519.PrivateKey, target standby) proto.Message {
	w.t.Helper()
	size := w.tree.Size()
	root, _ := w.tree.Root(size)
	act := map[string]any{"oas": kind, "statement": map[string]any{"swarm": w.swarm, "tenure": w.tenure + 1,
		"base_size": size, "base_root": base64.StdEncoding.EncodeToString(root[:]), "target": target},
		"base_note": w.checkpoint()}
	if kind == "host.failure" {
		act["kind"] = "stall"
	}
	m, _ := proto.NewMessage(w.swarm, act, "")
	if err := proto.Sign(&m, proto.Meta{Swarm: w.swarm, Author: author}, key); err != nil {
		w.t.Fatal(err)
	}
	return m
}

// propose posts a notice with a proof against a new tick, which the notice's base covers, and returns the base's size.
func (w *world) propose(r *Relay, kind, author string, key ed25519.PrivateKey, round uint64, target standby) int64 {
	w.t.Helper()
	p := w.tick(round, author)
	n := w.notice(kind, author, key, target)
	if _, err := r.Submit(context.Background(), w.swarm, Submission{Message: n, Genesis: &w.genesis,
		Proof: p}); err != nil {
		w.t.Fatalf("%s's %s naming %s: %v", author, kind, target.Name, err)
	}
	return w.tree.Size()
}

// exitTo carries the whole log over to a standby, which logs a host.exit as the entry after the base, leaves the
// policy's standbys and hosts the next tenure.
func (w *world) exitTo(sb standby, key ed25519.PrivateKey) {
	m, _ := proto.NewMessage(w.swarm, map[string]any{"oas": "host.exit", "swarm": w.swarm, "tenure": w.tenure + 1,
		"base_size": w.tree.Size(), "target": sb}, "")
	if err := proto.Sign(&m, proto.Meta{Swarm: w.swarm, Author: sb.Key, N: 1}, key); err != nil {
		w.t.Fatal(err)
	}
	_, canonical, _ := proto.ID(m)
	w.base = w.tree.Size()
	w.add(canonical)
	w.host, w.hostN, w.name, w.tenure = key, 1, sb.Name, w.tenure+1
	var rest []standby
	for _, s := range w.policy["standbys"].([]standby) {
		if s != sb {
			rest = append(rest, s)
		}
	}
	w.policy["standbys"] = rest
}

// following checks that the relay moves to the world's log on alice's proof, then refuses bob's against stale's, a
// log the swarm left (bob isn't in the relay's cache: the move emptied it), and takes the founder's.
func following(t *testing.T, r *Relay, w, stale *world, round uint64) {
	t.Helper()
	if err := w.say(r, "alice", w.keys["alice"], w.tick(round, "alice")); err != nil {
		t.Fatalf("alice's proof under tenure %d's host: %v", w.tenure, err)
	}
	if err := stale.say(r, "bob", w.keys["bob"], stale.tick(round+1, "bob")); !errors.Is(err, ErrNeedProof) ||
		!strings.Contains(err.Error(), "the relay follows") {
		t.Fatalf("bob's proof against the log of tenure %d, which the swarm left: %v", stale.tenure, err)
	}
	if err := w.say(r, "founder", w.keys["founder"], w.tick(round+2, "founder")); err != nil {
		t.Fatalf("the founder's proof under tenure %d's host: %v", w.tenure, err)
	}
}

// A member's notice that the relay can check decides the next tenure: the relay takes the old host's proofs until a
// member's proof shows a checkpoint of the target's that extends the base, and then only the target's, with the keys
// it verified on the old log forgotten. The next tenure repeats the cycle: two exits through one relay.
func TestRelayFollowsTheSwarmToItsNewHost(t *testing.T) {
	r := newRig(t, func(*Relay) {}).open()
	w := newWorld(t, r.VKey())
	sbA, keyA := w.addStandby("standby-a")
	if err := w.say(r, "alice", w.keys["alice"], w.tick(1000, "alice")); err != nil {
		t.Fatal(err)
	}
	w.propose(r, "host.failure", "alice", w.keys["alice"], 1001, sbA)
	old := w.fork()
	if err := old.say(r, "bob", w.keys["bob"], old.tick(1002, "bob")); err != nil {
		t.Fatalf("the old host's proofs count until the new host's log proves itself: %v", err)
	}
	w.exitTo(sbA, keyA)
	following(t, r, w, old, 1010)
	if err := w.say(r, "bob", w.keys["bob"], nil); !errors.Is(err, ErrNeedProof) {
		t.Fatalf("a key verified on the old host's log, after the move: %v", err)
	}

	sbB, keyB := w.addStandby("standby-b")
	w.propose(r, "host.failure", "bob", w.keys["bob"], 1030, sbB)
	second := w.fork()
	w.exitTo(sbB, keyB)
	following(t, r, w, second, 1040)
}

// The first notice of a passed move is the move's standby's host.move, which decides as an exit's notice does, and the
// standby's log takes over the relay.
func TestRelayFollowsAMove(t *testing.T) {
	r := newRig(t, func(*Relay) {}).open()
	w := newWorld(t, r.VKey())
	sb, key := w.addStandby("standby-a")
	if err := w.say(r, "alice", w.keys["alice"], w.tick(1000, "alice")); err != nil {
		t.Fatal(err)
	}
	w.proposals = map[string]map[string]any{"p-move": moveProposal("p-move", "standby-a", "passed")}
	w.announce = "p-move"
	w.propose(r, "host.move", sb.Key, key, 1001, sb)
	w.announce = ""
	old := w.fork()
	w.exitTo(sb, key)
	following(t, r, w, old, 1010)
}

func moveProposal(id, standby, status string) map[string]any {
	return map[string]any{"id": id, "type": "host.move", "value": standby, "status": status, "rule": "margin"}
}

// A host.move decides only on a proof, at the newest tick the relay verified inside its base, of a move to its target
// that is open or has passed there: not a named standby's host.move with no move proposed, one whose proof shows a move
// to another standby or one that was rejected, an older tick's, or one past its base. None of those holds up the real
// exit notice after them.
func TestRelayChecksAMoveAgainstTheTick(t *testing.T) {
	r := newRig(t, func(*Relay) {}).open()
	w := newWorld(t, r.VKey())
	sbA, keyA := w.addStandby("standby-a")
	sbB, keyB := w.addStandby("standby-b")
	if err := w.say(r, "alice", w.keys["alice"], w.tick(1000, "alice")); err != nil {
		t.Fatal(err)
	}
	w.propose(r, "host.move", sbA.Key, keyA, 1001, sbA)
	w.proposals = map[string]map[string]any{"p-b": moveProposal("p-b", "standby-b", "open"),
		"p-a": moveProposal("p-a", "standby-a", "rejected")}
	for _, id := range []string{"p-b", "p-a"} {
		w.announce = id
		w.propose(r, "host.move", sbA.Key, keyA, 1002, sbA)
	}
	w.proposals["p-a"]["status"] = "open"
	stale := w.tick(1003, sbA.Key)
	w.announce = ""
	if err := w.say(r, "bob", w.keys["bob"], w.tick(1004, "bob")); err != nil {
		t.Fatal(err)
	}
	for name, sub := range map[string]func() Submission{
		"an older tick": func() Submission {
			return Submission{Message: w.notice("host.move", sbA.Key, keyA, sbA), Proof: stale}
		},
		"a tick past the base": func() Submission {
			n := w.notice("host.move", sbA.Key, keyA, sbA)
			w.announce = "p-a"
			defer func() { w.announce = "" }()
			return Submission{Message: n, Proof: w.tick(1005, sbA.Key)}
		},
	} {
		if _, err := r.Submit(context.Background(), w.swarm, sub()); err != nil {
			t.Fatalf("%s: the relay keeps the notice: %v", name, err)
		}
	}
	w.propose(r, "host.failure", "alice", w.keys["alice"], 1006, sbB)
	moved := w.fork()
	moved.exitTo(sbA, keyA)
	if err := moved.say(r, "founder", w.keys["founder"], moved.tick(1007, "founder")); !errors.Is(err, ErrNeedProof) {
		t.Fatalf("the log of the standby whose host.move didn't check: %v", err)
	}
	old := w.fork()
	w.exitTo(sbB, keyB)
	following(t, r, w, old, 1010)
}

// What the relay won't follow: a non-member's notice, which it doesn't take; notices that don't check (naming a
// standby the policy doesn't, a host.move from a standby for another, a base note the witness didn't cosign), and the
// second of two that do; the old host's made-up successor, under the target's name or its own; and, of the decided
// target's log, a checkpoint that doesn't show it extends the base, a consistency proof that fails, another history at
// the base, a tick from before the tenure began, and a state that names another host.
func TestRelayRefusesWhatIsntTheNextTenure(t *testing.T) {
	r := newRig(t, func(*Relay) {}).open()
	w := newWorld(t, r.VKey())
	sbA, keyA := w.addStandby("standby-a")
	sbB, keyB := w.addStandby("standby-b")
	if err := w.say(r, "alice", w.keys["alice"], w.tick(1000, "alice")); err != nil {
		t.Fatal(err)
	}
	mallory := proto.NewKey()
	if _, err := r.Submit(context.Background(), w.swarm, Submission{Message: w.notice("host.failure", "mallory",
		mallory, sbB), Proof: w.tick(1001, "mallory")}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("a non-member's notice: %v", err)
	}
	stranger := standby{Name: "stranger", URL: "https://stranger.example",
		Key: proto.DIDKey(mallory.Public().(ed25519.PublicKey)), VKey: "stranger+00000000+AQ=="}
	w.propose(r, "host.failure", "alice", w.keys["alice"], 1002, stranger)
	w.propose(r, "host.move", sbA.Key, keyA, 1003, sbB)
	p := w.tick(1004, "bob")
	unfinal := w.notice("host.failure", "bob", w.keys["bob"], sbB)
	a, _ := unfinal.Action()
	var raw map[string]any
	a.Decode(&raw)
	note := raw["base_note"].(string)
	raw["base_note"] = note[:strings.LastIndex(strings.TrimSuffix(note, "\n"), "\n")+1]
	unfinal, _ = proto.NewMessage(w.swarm, raw, "")
	proto.Sign(&unfinal, proto.Meta{Swarm: w.swarm, Author: "bob"}, w.keys["bob"])
	if _, err := r.Submit(context.Background(), w.swarm, Submission{Message: unfinal, Proof: p}); err != nil {
		t.Fatal(err)
	}
	none := w.fork()
	none.exitTo(sbB, keyB)
	if err := none.say(r, "founder", w.keys["founder"], none.tick(1005, "founder")); !errors.Is(err, ErrNeedProof) {
		t.Fatalf("a successor no checked notice named: %v", err)
	}

	base := w.propose(r, "host.failure", "alice", w.keys["alice"], 1006, sbA)
	w.propose(r, "host.failure", "bob", w.keys["bob"], 1007, sbB)
	other := w.forkAt(base)
	other.exitTo(sbB, keyB)
	if err := other.say(r, "founder", w.keys["founder"], other.tick(1010, "founder")); !errors.Is(err, ErrNeedProof) {
		t.Fatalf("the second notice's target: %v", err)
	}

	madeUp := w.forkAt(base)
	madeUp.exitTo(sbA, keyA)
	madeUp.host = w.host
	if err := madeUp.say(r, "founder", w.keys["founder"], madeUp.tick(1011, "founder")); !errors.Is(err,
		ErrNeedProof) || !strings.Contains(err.Error(), "standby-a") {
		t.Fatalf("a successor the old host signs as standby-a: %v", err)
	}
	madeUp.name = ""
	if err := madeUp.say(r, "founder", w.keys["founder"], madeUp.tick(1012, "founder")); !errors.Is(err,
		ErrNeedProof) {
		t.Fatalf("a successor the old host signs under its own name: %v", err)
	}

	branch := w.forkAt(base - 1)
	branch.tick(1013, "founder")
	branch.exitTo(sbA, keyA)
	succ := w.forkAt(base)
	succ.exitTo(sbA, keyA)
	early := succ.tick(1014, "bob")
	early.Tick.Index = succ.base - 1
	claims := succ.fork()
	claims.claims = sbB.Key
	for name, c := range map[string]struct {
		w *world
		p *Proof
		f func(*Proof)
	}{
		"no consistency proof":          {succ, succ.tick(1015, "bob"), func(p *Proof) { p.Base = nil }},
		"a base of another size":        {succ, succ.tick(1016, "bob"), func(p *Proof) { p.Base.Size-- }},
		"a consistency proof changed":   {succ, succ.tick(1017, "bob"), func(p *Proof) { p.Base.Consistency[0][0] ^= 1 }},
		"no host_key leaf":              {succ, succ.tick(1018, "bob"), func(p *Proof) { p.Host = nil }},
		"another history at the base":   {branch, branch.tick(1019, "bob"), func(*Proof) {}},
		"a tick from before the tenure": {succ, early, func(*Proof) {}},
		"a state naming another host":   {claims, claims.tick(1020, "bob"), func(*Proof) {}},
	} {
		c.f(c.p)
		if err := c.w.say(r, "bob", w.keys["bob"], c.p); !errors.Is(err, ErrNeedProof) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := succ.say(r, "bob", w.keys["bob"], succ.tick(1021, "bob")); err != nil {
		t.Fatalf("the decided standby's log: %v", err)
	}
}

// A decided tenure and a move survive a restart; a decision whose notice a crash kept out of the mailbox doesn't, and
// the notice posted again decides.
func TestRelayFollowsAcrossRestarts(t *testing.T) {
	g := newRig(t, func(*Relay) {})
	r := g.open()
	w := newWorld(t, r.VKey())
	sbA, keyA := w.addStandby("standby-a")
	if err := w.say(r, "alice", w.keys["alice"], w.tick(1000, "alice")); err != nil {
		t.Fatal(err)
	}
	p := w.tick(1001, "alice")
	n := w.notice("host.failure", "alice", w.keys["alice"], sbA)
	if _, err := r.Submit(context.Background(), w.swarm, Submission{Message: n, Proof: p}); err != nil {
		t.Fatal(err)
	}
	// A crash between writing the decision and the notice's entry: the mailbox loses its last line.
	box := filepath.Join(g.dir, "swarms", w.swarm+".jsonl")
	raw, err := os.ReadFile(box)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.SplitAfter(string(raw), "\n")
	if err := os.WriteFile(box, []byte(strings.Join(lines[:len(lines)-2], "")), 0o600); err != nil {
		t.Fatal(err)
	}
	r = g.open()
	old := w.fork()
	w.exitTo(sbA, keyA)
	if err := w.say(r, "bob", w.keys["bob"], w.tick(1010, "bob")); !errors.Is(err, ErrNeedProof) {
		t.Fatalf("a decision whose notice isn't in the mailbox: %v", err)
	}
	if _, err := r.Submit(context.Background(), w.swarm, Submission{Message: n, Proof: old.tick(1002, "alice")}); err != nil {
		t.Fatal(err)
	}
	r = g.open()
	if err := w.say(r, "bob", w.keys["bob"], w.tick(1011, "bob")); err != nil {
		t.Fatalf("the decided tenure, after a restart: %v", err)
	}
	r = g.open()
	following(t, r, w, old, 1020)
}
