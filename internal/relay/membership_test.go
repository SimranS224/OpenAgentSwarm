package relay

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/smt"
	"github.com/earakely-scale/OpenAgentSwarm/internal/tlog"
)

// world is a rules-4 swarm made by hand, as its log and state map would hold it: a host key, a witness, members by id
// and the policy, and a log the test appends ticks to. It has no state machine: the relay must check proofs with the
// log's signatures and the map's hashes alone.
type world struct {
	t       *testing.T
	swarm   string
	genesis proto.Message
	host    ed25519.PrivateKey
	hostN   uint64
	witness *tlog.Cosigner
	tree    tlog.Tree
	keys    map[string]ed25519.PrivateKey
	members map[string]map[string]any
	policy  map[string]any
}

func newWorld(t *testing.T, relayVKey string) *world {
	w := &world{t: t, host: proto.NewKey(), keys: map[string]ed25519.PrivateKey{}, members: map[string]map[string]any{}}
	var err error
	if w.witness, err = tlog.NewCosigner("witness.example/w1", proto.NewKey()); err != nil {
		t.Fatal(err)
	}
	w.policy = map[string]any{"listed": true, "voting": "earned",
		"relay":     map[string]string{"name": "relay", "url": "https://relay.example", "vkey": relayVKey},
		"witnesses": []map[string]string{{"name": "witness.example/w1", "url": "https://w.example", "vkey": w.witness.VKey}}}
	founder := proto.NewKey()
	g, _ := proto.NewMessage("", map[string]any{"oas": "swarm.genesis", "name": "proofs", "goal": "test", "rules": 4,
		"join": map[string]string{"mode": "open"}, "host_key": proto.DIDKey(w.host.Public().(ed25519.PublicKey)),
		"policy": w.policy}, "")
	if err := proto.Sign(&g, proto.Meta{Author: "founder", N: 1}, founder); err != nil {
		t.Fatal(err)
	}
	id, canonical, _ := proto.ID(g)
	w.swarm, w.genesis = proto.SwarmIDFromGenesis(id), g
	w.tree.Add(tlog.LeafFor(canonical))
	w.keys["founder"] = founder
	for _, id := range []string{"founder", "alice", "bob"} {
		w.join(id)
	}
	return w
}

func (w *world) join(id string) {
	if w.keys[id] == nil {
		w.keys[id] = proto.NewKey()
	}
	w.members[id] = map[string]any{"id": id, "key": proto.DIDKey(w.keys[id].Public().(ed25519.PublicKey)),
		"principal": "anon:" + id, "roles": []string{}}
}

// tick appends a clock.tick at round whose root is the map of the current members and policy, and returns a proof for
// author against it, under a checkpoint the host signs and the witness cosigns.
func (w *world) tick(round uint64, author string) *Proof {
	w.t.Helper()
	var m smt.Tree
	for id, v := range w.members {
		b, _ := proto.Canonical(v)
		m.Set("members/"+id, b)
	}
	pol, _ := proto.Canonical(w.policy)
	m.Set("policy", pol)
	w.hostN++
	tm, _ := proto.NewMessage(w.swarm, map[string]any{"oas": "clock.tick", "round": round, "signature": "00",
		"root": smt.FormatRoot(m.Root())}, "")
	if err := proto.Sign(&tm, proto.Meta{Swarm: w.swarm, Author: "host", N: w.hostN}, w.host); err != nil {
		w.t.Fatal(err)
	}
	_, canonical, _ := proto.ID(tm)
	index := w.tree.Size()
	w.tree.Add(tlog.LeafFor(canonical))
	size := w.tree.Size()
	root, _ := w.tree.Root(size)
	signer, _ := tlog.NewSigner("test-host", w.host)
	cp, _ := signer.Checkpoint(fmt.Sprintf("test-host/s/%s/0", w.swarm), size, root)
	cp, err := w.witness.Cosign(cp)
	if err != nil {
		w.t.Fatal(err)
	}
	incl, err := w.tree.InclusionProof(size, index)
	if err != nil {
		w.t.Fatal(err)
	}
	leaf := func(key string) Leaf {
		v, found, p := m.Prove(key)
		return Leaf{Key: key, Found: found, Value: v, Proof: p}
	}
	return &Proof{Checkpoint: string(cp), Tick: TickProof{Index: index, Message: canonical, Inclusion: incl},
		Member: leaf("members/" + author), Policy: leaf("policy")}
}

func (w *world) msg(author string, key ed25519.PrivateKey, text string) proto.Message {
	m, _ := proto.NewMessage(w.swarm, map[string]any{"oas": "msg.post"}, text)
	if err := proto.Sign(&m, proto.Meta{Swarm: w.swarm, Author: author, N: 2}, key); err != nil {
		w.t.Fatal(err)
	}
	return m
}

func (w *world) post(r *Relay, author string, p *Proof) error {
	_, err := r.Submit(context.Background(), w.swarm, Submission{Message: w.msg(author, w.keys[author], "hi"),
		Genesis: &w.genesis, Proof: p})
	return err
}

func clone(p *Proof) *Proof {
	raw, _ := json.Marshal(p)
	var out Proof
	json.Unmarshal(raw, &out)
	return &out
}

// A member's message is admitted with a proof, and then on the relay's cache of her key; the relay's verdict on each
// kind of bad proof names it.
func TestRelayAdmitsOnlyProvenMembers(t *testing.T) {
	g := newRig(t, func(*Relay) {})
	r := g.open()
	w := newWorld(t, r.VKey())
	good := w.tick(1000, "alice")

	if err := w.post(r, "alice", nil); !errors.Is(err, ErrNeedProof) {
		t.Fatalf("a rules-4 post without a proof: %v", err)
	}
	if _, err := r.Submit(context.Background(), w.swarm, Submission{Message: w.msg("alice", w.keys["alice"], "x"),
		Proof: good}); !errors.Is(err, ErrNeedGenesis) {
		t.Fatalf("a post for a swarm the relay doesn't know, without its genesis: %v", err)
	}
	other := newWorld(t, r.VKey())
	if _, err := r.Submit(context.Background(), w.swarm, Submission{Message: w.msg("alice", w.keys["alice"], "x"),
		Genesis: &other.genesis, Proof: good}); !errors.Is(err, ErrNeedGenesis) {
		t.Fatalf("another swarm's genesis: %v", err)
	}

	// Each field of the proof, changed, fails it.
	for name, tamper := range map[string]func(p *Proof){
		"checkpoint root": func(p *Proof) {
			lines := strings.SplitN(p.Checkpoint, "\n", 4)
			lines[2] = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
			p.Checkpoint = strings.Join(lines, "\n")
		},
		"checkpoint without the witness": func(p *Proof) {
			p.Checkpoint = p.Checkpoint[:strings.LastIndex(strings.TrimSuffix(p.Checkpoint, "\n"), "\n")+1]
		},
		"checkpoint origin": func(p *Proof) { p.Checkpoint = strings.Replace(p.Checkpoint, "/0\n", "/1\n", 1) },
		"tick index":        func(p *Proof) { p.Tick.Index-- },
		"tick message": func(p *Proof) {
			p.Tick.Message = json.RawMessage(strings.Replace(string(p.Tick.Message), `"round":1000`, `"round":9000`, 1))
		},
		"inclusion proof": func(p *Proof) { p.Tick.Inclusion[0][0] ^= 1 },
		"member value": func(p *Proof) {
			p.Member.Value = json.RawMessage(strings.Replace(string(p.Member.Value), `"id":"alice"`,
				`"id":"alice","removed":false`, 1))
			p.Member.Value = json.RawMessage(strings.Replace(string(p.Member.Value), `"principal":"anon:alice"`,
				`"principal":"anon:mallory"`, 1))
		},
		"member proof":  func(p *Proof) { p.Member.Proof.Siblings[0][0] ^= 1 },
		"member key":    func(p *Proof) { p.Member.Key = "members/bob" },
		"policy value":  func(p *Proof) { p.Policy.Value = json.RawMessage(`{"relay":{"vkey":"` + r.VKey() + `"}}`) },
		"policy proof":  func(p *Proof) { p.Policy.Proof.Siblings[0][0] ^= 1 },
		"policy absent": func(p *Proof) { p.Policy.Found, p.Policy.Value = false, nil },
	} {
		p := clone(good)
		tamper(p)
		if err := w.post(r, "alice", p); !errors.Is(err, ErrNeedProof) {
			t.Errorf("%s changed: %v", name, err)
		}
	}
	if err := w.post(r, "alice", other.tick(1000, "alice")); !errors.Is(err, ErrNeedProof) ||
		!strings.Contains(err.Error(), "origin doesn't name this swarm") {
		t.Errorf("another swarm's proof: %v", err)
	}

	if err := w.post(r, "alice", good); err != nil {
		t.Fatalf("a member's proven post: %v", err)
	}
	if _, err := r.Submit(context.Background(), w.swarm, Submission{Message: w.msg("alice", w.keys["alice"],
		"cached")}); err != nil {
		t.Fatalf("the relay's cache of a proven key, and the genesis it keeps: %v", err)
	}

	// A stranger, with no leaf, or posting as alice with her proof, is a non-member.
	w.keys["mallory"] = proto.NewKey()
	if err := w.post(r, "mallory", w.tick(1001, "mallory")); !errors.Is(err, ErrForbidden) ||
		!strings.Contains(err.Error(), "isn't a member") {
		t.Fatalf("a stranger: %v", err)
	}
	if _, err := r.Submit(context.Background(), w.swarm, Submission{Message: w.msg("alice", w.keys["mallory"], "x"),
		Proof: w.tick(1002, "alice")}); !errors.Is(err, ErrForbidden) || !strings.Contains(err.Error(), "signed with") {
		t.Fatalf("a stranger with a member's proof: %v", err)
	}
	if err := w.post(r, "mallory", nil); !errors.Is(err, ErrNeedProof) {
		t.Fatalf("a stranger without a proof: %v", err)
	}
}

// A removed member is refused once a tick shows it, and its older proof, and its cached key, stop counting once the
// relay has verified a tick more than MaxProofLag rounds newer. A member who left is refused the same way.
func TestRelayDropsARemovedMember(t *testing.T) {
	g := newRig(t, func(r *Relay) { r.MaxProofLag = 50 })
	r := g.open()
	w := newWorld(t, r.VKey())
	old := w.tick(1000, "alice")
	if err := w.post(r, "alice", old); err != nil {
		t.Fatal(err)
	}
	w.members["alice"]["removed"] = true
	w.members["bob"]["left"] = true
	if err := w.post(r, "alice", w.tick(1020, "alice")); !errors.Is(err, ErrForbidden) ||
		!strings.Contains(err.Error(), "removed") {
		t.Fatalf("a removed member's own proof: %v", err)
	}
	if err := w.post(r, "bob", w.tick(1021, "bob")); !errors.Is(err, ErrForbidden) || !strings.Contains(err.Error(), "left") {
		t.Fatalf("a member who left: %v", err)
	}
	if err := w.post(r, "alice", nil); err != nil {
		t.Fatalf("within the lag the relay still takes a cached key: %v", err)
	}
	if err := w.post(r, "founder", w.tick(1060, "founder")); err != nil {
		t.Fatal(err)
	}
	if err := w.post(r, "alice", nil); !errors.Is(err, ErrNeedProof) {
		t.Fatalf("a cached key past the lag: %v", err)
	}
	if err := w.post(r, "alice", old); !errors.Is(err, ErrNeedProof) || !strings.Contains(err.Error(), "round 1010") {
		t.Fatalf("an old proof past the lag: %v", err)
	}
	// What the relay verified survives a restart.
	r = g.open()
	if err := w.post(r, "alice", old); !errors.Is(err, ErrNeedProof) {
		t.Fatalf("an old proof after a restart: %v", err)
	}
	if err := w.post(r, "founder", nil); !errors.Is(err, ErrNeedProof) {
		t.Fatalf("the member cache is memory only: %v", err)
	}
}

// A swarm whose policy doesn't name this relay is refused; so is a checkpoint short of the witness rule of the newest
// policy the relay verified.
func TestRelayFollowsThePolicy(t *testing.T) {
	g := newRig(t, func(*Relay) {})
	r := g.open()
	w := newWorld(t, r.VKey())
	relay := w.policy["relay"]
	w.policy["relay"] = map[string]string{"name": "other", "url": "https://other.example", "vkey": "other+00000000+AQ"}
	if err := w.post(r, "alice", w.tick(1000, "alice")); !errors.Is(err, ErrForbidden) ||
		!strings.Contains(err.Error(), "doesn't name this relay") {
		t.Fatalf("a policy naming another relay: %v", err)
	}
	w.policy["relay"] = relay
	second, _ := tlog.NewCosigner("witness.example/w2", proto.NewKey())
	w.policy["witnesses"] = append(w.policy["witnesses"].([]map[string]string),
		map[string]string{"name": "witness.example/w2", "url": "https://w2.example", "vkey": second.VKey})
	if err := w.post(r, "alice", w.tick(1001, "alice")); err != nil {
		t.Fatal(err)
	}
	if err := w.post(r, "bob", w.tick(1002, "bob")); !errors.Is(err, ErrNeedProof) ||
		!strings.Contains(err.Error(), "1 of the 2 witness cosignatures") {
		t.Fatalf("a checkpoint the newest policy's second witness didn't cosign: %v", err)
	}
	p := w.tick(1003, "bob")
	cp, _ := second.Cosign([]byte(p.Checkpoint))
	p.Checkpoint = string(cp)
	if err := w.post(r, "bob", p); err != nil {
		t.Fatalf("both witnesses: %v", err)
	}
}

// Swarms on rules 1 to 3 post without proofs, unless the relay requires them, when it refuses them saying why.
func TestRelayRequiresProofsWhenAsked(t *testing.T) {
	g := newRig(t, func(*Relay) {})
	r := g.open()
	old := swarmID(7)
	g.post(r, old, g.msg(old, proto.NewKey(), "rules 1, no proof"))
	r.RequireProofs = true
	if _, err := submit(r, old, g.msg(old, proto.NewKey(), "now refused")); !errors.Is(err, ErrForbidden) ||
		!strings.Contains(err.Error(), "began on rules 1") {
		t.Fatalf("a rules-1 swarm on a relay requiring proofs: %v", err)
	}
	w := newWorld(t, r.VKey())
	if err := w.post(r, "alice", w.tick(1000, "alice")); err != nil {
		t.Fatalf("a rules-4 member on a relay requiring proofs: %v", err)
	}
}
