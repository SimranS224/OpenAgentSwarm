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
