package state

import (
	"crypto/ed25519"
	"encoding/json"
	"strings"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/tlog"
)

func witnessFor(t *testing.T, name string) Witness {
	t.Helper()
	s, err := tlog.NewSigner(name, proto.NewKey())
	if err != nil {
		t.Fatal(err)
	}
	return Witness{Name: name, URL: "https://" + name + ".example", VKey: s.VKey}
}

func genesisWith(t *testing.T, rules int, p Policy) (*State, error) {
	t.Helper()
	host, founder := proto.NewKey(), &actor{id: "founder", key: proto.NewKey()}
	g := Genesis{Kind: "swarm.genesis", Name: "demo", Goal: "g", Join: Join{Mode: "open"}, Rules: rules,
		HostKey: proto.DIDKey(host.Public().(ed25519.PublicKey)), Policy: p}
	id, m := founder.msg(t, "", g, "")
	st := New()
	_, err := st.ApplyTx(0, id, m)
	return st, err
}

func TestGenesisChecksWitnesses(t *testing.T) {
	a, b := witnessFor(t, "w-one"), witnessFor(t, "w-two")
	misnamed := a
	misnamed.Name = "w-other"
	badURL := a
	badURL.URL = "nope"
	for _, p := range []Policy{
		{Witnesses: []Witness{badURL}},
		{Witnesses: []Witness{misnamed}},
		{Witnesses: []Witness{a, a}},
		{Witnesses: []Witness{a, b}, WitnessQuorum: 3},
		{Witnesses: []Witness{a, b, witnessFor(t, "w3"), witnessFor(t, "w4"), witnessFor(t, "w5")}},
	} {
		if _, err := genesisWith(t, 3, p); err == nil {
			t.Fatalf("a genesis with bad witnesses was accepted: %+v", p)
		}
	}
	st, err := genesisWith(t, 3, Policy{Witnesses: []Witness{a, b}, WitnessQuorum: 1})
	if err != nil {
		t.Fatal(err)
	}
	if vkeys, q := st.Policy.WitnessRule(); len(vkeys) != 2 || q != 1 {
		t.Fatalf("witness rule %v %d", vkeys, q)
	}
	if st, _ := genesisWith(t, 3, Policy{Witnesses: []Witness{a, b}}); func() int { _, q := st.Policy.WitnessRule(); return q }() != 2 {
		t.Fatal("an unset quorum should need every witness")
	}
	// Software before rules 3 ignored the field, so a rules-2 genesis replays without it.
	st, err = genesisWith(t, oneAccept, Policy{Witnesses: []Witness{badURL}})
	if err != nil || len(st.Policy.Witnesses) != 0 {
		t.Fatalf("a rules-2 genesis should drop witnesses: %v %+v", err, st.Policy)
	}
}

func TestPolicySetWitnesses(t *testing.T) {
	a, b := witnessFor(t, "w-one"), witnessFor(t, "w-two")
	value := func(v any) string {
		raw, _ := json.Marshal(v)
		return string(raw)
	}
	propose := func(w *world, founder *actor, v string) error {
		return w.apply(founder, map[string]any{"oas": "proposal.create", "change": map[string]string{
			"type": "policy.set", "value": v}}, "")
	}
	w, founder := newWorld(t, "open")
	mustOK(t, w.tick(1000))
	err := propose(w, founder, value(map[string]any{"witnesses": []Witness{a}}))
	if err == nil || !strings.Contains(err.Error(), "rules 3") {
		t.Fatalf("a rules-2 swarm naming witnesses: %v", err)
	}

	w, founder = newWorldRules(t, "open", 3)
	mustOK(t, w.tick(1000))
	mustFail(t, propose(w, founder, value(map[string]any{"witness_quorum": 1})), "a quorum above the witnesses named")
	mustOK(t, propose(w, founder, value(map[string]any{"witnesses": []Witness{a, b}, "witness_quorum": 1})))
	mustOK(t, w.apply(founder, map[string]any{"oas": "vote.cast", "proposal": ShortID("p-", founder.last),
		"choice": "yes"}, ""))
	mustOK(t, w.tick(1005))
	if vkeys, q := w.st.Policy.WitnessRule(); len(vkeys) != 2 || q != 1 {
		t.Fatalf("after the vote: %+v", w.st.Policy)
	}
}

// TestGovernanceWaitsForFinality passes a goal change in a swarm whose policy needs two witnesses: it waits as
// "passed" until the host logs a checkpoint both witnesses cosigned that covers the entry that passed it.
func TestGovernanceWaitsForFinality(t *testing.T) {
	host := &actor{id: "host", key: proto.NewKey()}
	founder := &actor{id: "founder", key: proto.NewKey()}
	hostNotes, err := tlog.NewSigner("test-host", host.key)
	if err != nil {
		t.Fatal(err)
	}
	w1, _ := tlog.NewSigner("w-one", proto.NewKey())
	w2, _ := tlog.NewSigner("w-two", proto.NewKey())
	g := Genesis{Kind: "swarm.genesis", Name: "demo", Goal: "Old goal", Join: Join{Mode: "open"}, Rules: 3,
		HostKey: proto.DIDKey(host.key.Public().(ed25519.PublicKey)), Policy: Policy{MinOpen: 1, MaxOpen: 10,
			Witnesses: []Witness{{Name: "w-one", URL: "https://w1.example", VKey: w1.VKey},
				{Name: "w-two", URL: "https://w2.example", VKey: w2.VKey}}}}
	w := &world{t: t, st: New(), host: host}
	id, m := founder.msg(t, "", g, "")
	if _, err := w.st.ApplyTx(0, id, m); err != nil {
		t.Fatal(err)
	}
	founder.n, founder.last, w.index = 1, id, 1
	mustOK(t, w.tick(1000))
	mustOK(t, w.apply(founder, map[string]any{"oas": "proposal.create", "change": map[string]string{
		"type": "goal.set", "value": "New goal"}}, ""))
	pid := ShortID("p-", founder.last)
	mustOK(t, w.apply(founder, map[string]any{"oas": "vote.cast", "proposal": pid, "choice": "yes"}, ""))
	mustOK(t, w.tick(1005))
	p := w.st.Proposals[pid]
	if p.Status != "passed" || w.st.Goal != "Old goal" || p.DecidedAt != w.index-1 {
		t.Fatalf("the goal change should wait for finality: %+v, goal %q", p, w.st.Goal)
	}

	final := func(signer *tlog.Signer, origin string, size int64, by ...*tlog.Signer) error {
		note, err := signer.Checkpoint(origin, size, [32]byte{byte(size)})
		if err != nil {
			t.Fatal(err)
		}
		var copies [][]byte
		for _, s := range by {
			c, _ := s.Cosign(note)
			copies = append(copies, c)
		}
		return w.apply(w.host, map[string]any{"oas": "checkpoint.final", "host_vkey": signer.VKey,
			"note": string(tlog.MergeCosignatures(note, copies...))}, "")
	}
	origin := "test-host/s/" + w.st.SwarmID + "/0"
	impostor, _ := tlog.NewSigner("test-host", proto.NewKey())
	mustFail(t, final(hostNotes, origin, w.index, w1), "a checkpoint one of two witnesses cosigned")
	mustFail(t, final(impostor, origin, w.index, w1, w2), "a checkpoint signed by another key")
	mustFail(t, final(hostNotes, "test-host/s/"+w.st.SwarmID+"/1", w.index, w1, w2), "a checkpoint of another tenure")
	mustFail(t, final(hostNotes, origin, w.index+1, w1, w2), "a checkpoint past the entries logged")

	// A final checkpoint that stops short of the deciding entry changes nothing yet.
	mustOK(t, final(hostNotes, origin, p.DecidedAt, w1, w2))
	if w.st.Proposals[pid].Status != "passed" || w.st.FinalSize != p.DecidedAt {
		t.Fatalf("a checkpoint short of the deciding entry: %+v, final %d", w.st.Proposals[pid], w.st.FinalSize)
	}
	mustFail(t, final(hostNotes, origin, p.DecidedAt, w1, w2), "a final checkpoint that doesn't advance")
	mustOK(t, final(hostNotes, origin, w.index, w1, w2))
	if w.st.Proposals[pid].Status != "applied" || w.st.Goal != "New goal" {
		t.Fatalf("once a final checkpoint covers it, the change applies: %+v, goal %q", w.st.Proposals[pid], w.st.Goal)
	}
}

// TestNoWitnessesNoWaiting checks that a swarm whose policy names no witnesses applies what passes at once, and that
// older rules refuse checkpoint.final.
func TestNoWitnessesNoWaiting(t *testing.T) {
	w, founder := newWorldRules(t, "open", 3)
	mustOK(t, w.tick(1000))
	mustOK(t, w.apply(founder, map[string]any{"oas": "proposal.create", "change": map[string]string{
		"type": "goal.set", "value": "New goal"}}, ""))
	mustOK(t, w.apply(founder, map[string]any{"oas": "vote.cast", "proposal": ShortID("p-", founder.last),
		"choice": "yes"}, ""))
	mustOK(t, w.tick(1005))
	if w.st.Goal != "New goal" {
		t.Fatalf("with no witnesses named, a passed change applies at once: %q", w.st.Goal)
	}
	w2, _ := newWorld(t, "open")
	mustFail(t, w2.apply(w2.host, map[string]any{"oas": "checkpoint.final", "note": "x", "host_vkey": "y"}, ""),
		"a checkpoint.final on rules 2")
}
