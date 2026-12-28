package e2e

import (
	"cmp"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
	"github.com/earakely-scale/OpenAgentSwarm/internal/host"
	"github.com/earakely-scale/OpenAgentSwarm/internal/person"
	"github.com/earakely-scale/OpenAgentSwarm/internal/person/persontest"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// TestPersonKeyThroughTheBridge carries two bindings to the log through bridges' socket API, as oas person attach
// does, in a rules-5 swarm: the founder's person binds the root key with a recovery key, and bob's person is admitted
// by it, the founder's agent logging the admission and bob's the binding. Each binding lands as a principal.person_key that rules 5 keeps without reading, on both replicas, and
// changes nothing else. A line for another swarm, one an agent of another principal carries, and bob's admission
// before the root's key signs it are refused before anything is sent. The root line attached twice at once is logged
// once, and attached again later is refused; bob adds a recovery key and removes his key, and binding the removed key
// again is refused before anything is sent, while a new key in its place goes.
func TestPersonKeyThroughTheBridge(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := startHostConfig(t, host.Config{Dir: t.TempDir(), Name: "test-host", Key: proto.NewKey(), DrandURL: fakeDrand(t),
		AllowCreate: true, TickEvery: 200 * time.Millisecond})
	goWait(t, ctx, func(ctx context.Context) { r.h.Run(ctx) })
	founder := proto.NewKey()
	url, id := createSwarmRules(t, r, founder, state.Policy{Listed: true}, 5)
	fb := member(t, url, id, "founder", founder, r.url, "")
	goWait(t, ctx, func(ctx context.Context) { fb.Serve(ctx) })
	bob := joined(t, ctx, url, id, "bob", r.url, t.TempDir())
	goWait(t, ctx, func(ctx context.Context) { bob.Serve(ctx) })
	fc, bc := bridge.NewClient(fb.Dir), bridge.NewClient(bob.Dir)
	for i := 0; i < 100 && !(fc.Alive(ctx) && bc.Alive(ctx)); i++ {
		time.Sleep(50 * time.Millisecond)
	}
	for i := 0; i < 200 && (fb.State().Members["bob"] == nil || bob.State().Members["bob"] == nil); i++ {
		time.Sleep(25 * time.Millisecond)
	}
	founderPrincipal, bobPrincipal := fb.State().Members["founder"].Principal, fb.State().Members["bob"].Principal

	root := persontest.Ed25519(persontest.Seed("e2e root"))
	recovery := persontest.Ed25519(persontest.Seed("e2e root recovery"))
	bobKey := persontest.Ed25519(persontest.Seed("e2e bob"))
	sign := func(l person.Line, by ...persontest.Signer) string {
		for _, s := range by {
			l.Action.Sigs = append(l.Action.Sigs, s.BindingSig(l.Statement()))
		}
		return l.String()
	}
	rootLine := sign(person.Line{Swarm: id, Principal: founderPrincipal,
		Action: person.Action{Key: root.Key.String(), Recovery: recovery.Key.String()}}, root, recovery)
	admission := person.Line{Swarm: id, Principal: bobPrincipal,
		Action: person.Action{Key: bobKey.Key.String(), AdmittedBy: founderPrincipal}, Admitter: root.Key.String()}
	otherSwarm := sign(person.Line{Swarm: "oas1another", Principal: founderPrincipal,
		Action: person.Action{Key: root.Key.String(), Recovery: recovery.Key.String()}}, root, recovery)

	before := bob.EntryCount()
	for _, c := range []struct {
		client *bridge.Client
		line   string
		want   string
	}{
		{fc, otherSwarm, "this binding is for swarm oas1another"},
		{fc, sign(admission, bobKey, root), founderPrincipal + " has no person key bound in the log"},
		{fc, sign(person.Line{Swarm: id, Principal: bobPrincipal, Action: person.Action{Key: bobKey.Key.String()}},
			bobKey), "this binding is for principal " + bobPrincipal},
		{bc, sign(admission, bobKey), "still needs a signature by " + root.Key.Fingerprint()},
		{bc, sign(person.Line{Swarm: id, Principal: bobPrincipal, Action: person.Action{Key: bobKey.Key.String()}},
			bobKey), "a root binding, which no one admits, is the founder's principal's"},
	} {
		if err := c.client.Call(ctx, "/person-key", map[string]any{"line": c.line}, nil); err == nil ||
			!strings.Contains(err.Error(), c.want) {
			t.Fatalf("attaching %.60s…: %v, want %q", c.line, err, c.want)
		}
	}
	twice := make(chan error, 2)
	for range 2 {
		go func() { twice <- fc.Call(ctx, "/person-key", map[string]any{"line": rootLine}, nil) }()
	}
	if e1, e2 := <-twice, <-twice; (e1 == nil) == (e2 == nil) {
		t.Fatalf("the root line attached twice at once: %v and %v, want one logged and one refused", e1, e2)
	} else if err := cmp.Or(e1, e2); !strings.Contains(err.Error(), "it is logged already") {
		t.Fatalf("the root line attached twice at once: %v", err)
	}
	// bob's admission, attached by the founder's agent, is a person.admit, logged once, which rules 5 keeps unread too
	var admitted bridge.Attached
	if err := fc.Call(ctx, "/person-key", map[string]any{"line": sign(admission, bobKey, root)}, &admitted); err != nil ||
		!admitted.Admission || admitted.ID == "" {
		t.Fatalf("the founder's agent attaching bob's admission: %v, %+v", err, admitted)
	}
	if err := fc.Call(ctx, "/person-key", map[string]any{"line": sign(admission, bobKey, root)}, nil); err == nil ||
		!strings.Contains(err.Error(), "is logged already") {
		t.Fatalf("the founder's agent attaching bob's admission again: %v", err)
	}
	if err := bc.Call(ctx, "/person-key", map[string]any{"line": sign(admission, bobKey, root)}, nil); err != nil {
		t.Fatalf("attaching bob's admission: %v", err)
	}

	for _, b := range []*bridge.Bridge{fb, bob} {
		var bound []string
		for i := 0; i < 400 && len(bound) < 2; i++ {
			bound = bound[:0]
			for _, e := range b.Entries(before, 1000) {
				if strings.Contains(string(e.Raw), `"oas":"principal.person_key"`) {
					if e.Refused {
						t.Fatalf("%s's replica refused %s", b.Dir, e.Raw)
					}
					bound = append(bound, string(e.Raw))
				}
			}
			time.Sleep(25 * time.Millisecond)
		}
		if len(bound) != 2 || !strings.Contains(bound[0], recovery.Key.String()) ||
			!strings.Contains(bound[1], `"admitted_by":"`+founderPrincipal+`"`) {
			t.Fatalf("the bindings on a replica: %q", bound)
		}
		raw, err := json.Marshal(b.State())
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "person") {
			t.Fatalf("rules 5 read a binding into its state: %s", raw)
		}
	}
	var logged map[string]bridge.LoggedBinding
	if err := bc.Call(ctx, "/person-keys", nil, &logged); err != nil {
		t.Fatal(err)
	}
	if f, b := logged[founderPrincipal], logged[bobPrincipal]; len(logged) != 2 || f.Key != root.Key.String() ||
		f.Recovery != recovery.Key.String() || b.Key != bobKey.Key.String() || b.Entry == "" {
		t.Fatalf("the bindings the log holds, as bob's bridge reads them: %+v", logged)
	}
	logged = nil
	if err := fc.Call(ctx, "/person-keys?principal="+bobPrincipal, nil, &logged); err != nil || len(logged) != 1 {
		t.Fatalf("bob's binding alone: %v, %+v", err, logged)
	}
	if err := fc.Call(ctx, "/person-key", map[string]any{"line": rootLine}, nil); err == nil ||
		!strings.Contains(err.Error(), "it is logged already") {
		t.Fatalf("attaching the root line again: %v", err)
	}

	bobRec := persontest.Ed25519(persontest.Seed("e2e bob recovery"))
	bobNow := person.Binding{Key: bobKey.Key.String()}
	withRec := person.Binding{Key: bobKey.Key.String(), Recovery: bobRec.Key.String()}
	bobNew := persontest.Ed25519(persontest.Seed("e2e bob new"))
	removed := person.Binding{Recovery: bobRec.Key.String()}
	for i, l := range []string{
		sign(person.Line{Swarm: id, Principal: bobPrincipal, Previous: bobNow,
			Action: person.Action{Key: bobKey.Key.String(), Recovery: bobRec.Key.String()}}, bobRec, bobKey),
		sign(person.Line{Swarm: id, Principal: bobPrincipal, Previous: withRec,
			Action: person.Action{Recovery: bobRec.Key.String(), Strike: true}}, bobRec),
	} {
		if err := bc.Call(ctx, "/person-key", map[string]any{"line": l}, nil); err != nil {
			t.Fatalf("bob's change %d: %v", i, err)
		}
	}
	back := sign(person.Line{Swarm: id, Principal: bobPrincipal, Previous: removed,
		Action: person.Action{Key: bobKey.Key.String(), Recovery: bobRec.Key.String()}}, bobKey, bobRec)
	if err := bc.Call(ctx, "/person-key", map[string]any{"line": back}, nil); err == nil ||
		!strings.Contains(err.Error(), "a replaced key is never bound again") {
		t.Fatalf("bob binding his removed key again: %v", err)
	}
	if err := bc.Call(ctx, "/person-key", map[string]any{"line": sign(person.Line{Swarm: id, Principal: bobPrincipal,
		Previous: removed, Action: person.Action{Key: bobNew.Key.String(), Recovery: bobRec.Key.String()}}, bobNew,
		bobRec)}, nil); err != nil {
		t.Fatalf("bob binding a new key: %v", err)
	}
	logged = nil
	if err := bc.Call(ctx, "/person-keys?principal="+bobPrincipal, nil, &logged); err != nil {
		t.Fatal(err)
	}
	if b := logged[bobPrincipal]; b.Key != bobNew.Key.String() || b.Recovery != bobRec.Key.String() {
		t.Fatalf("bob's binding after his new key: %+v", b)
	}
}
