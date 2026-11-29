package state

import (
	"crypto/ed25519"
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
