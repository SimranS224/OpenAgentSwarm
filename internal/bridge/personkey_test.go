package bridge

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/host"
	"github.com/earakely-scale/OpenAgentSwarm/internal/person"
	"github.com/earakely-scale/OpenAgentSwarm/internal/person/persontest"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// TestPersonKeyRefusals checks what the bridge refuses before it sends a principal.person_key: a line that isn't one,
// one for another swarm or principal, from an agent that left or is custodial, a root binding by another principal
// than the founder's, or missing a signature or carrying one that doesn't check.
func TestPersonKeyRefusals(t *testing.T) {
	st := state.New()
	st.SwarmID = "oas1personbridge"
	st.Founder = "alice"
	st.Members["alice"] = &state.Member{ID: "alice", Principal: "anon:aa", JoinedAt: 1}
	st.Members["alice-2"] = &state.Member{ID: "alice-2", Principal: "anon:aa", JoinedAt: 2, Custodial: true}
	st.Members["alice-3"] = &state.Member{ID: "alice-3", Principal: "anon:aa", JoinedAt: 3, Left: true}
	st.Members["bob"] = &state.Member{ID: "bob", Principal: "anon:bb", JoinedAt: 1}
	key := persontest.Ed25519(persontest.Seed("bridge alice"))
	admitter := persontest.Ed25519(persontest.Seed("bridge admitter"))
	line := func(swarm, principal string, admittedBy string, signers ...persontest.Signer) string {
		l := person.Line{Swarm: swarm, Principal: principal, Action: person.Action{Key: key.Key.String(),
			AdmittedBy: admittedBy}}
		if admittedBy != "" {
			l.Admitter = admitter.Key.String()
		}
		for _, s := range signers {
			l.Action.Sigs = append(l.Action.Sigs, s.BindingSig(l.Statement()))
		}
		return l.String()
	}
	good := line(st.SwarmID, "anon:aa", "", key)
	for _, c := range []struct {
		agent, line, want string
	}{
		{"alice", "a binding, I promise", "a binding line starts with " + person.LinePrefix},
		{"alice", line("oas1another", "anon:aa", "", key), "this binding is for swarm oas1another"},
		{"bob", good, "this binding is for principal anon:aa, and this agent's is anon:bb"},
		{"alice-2", good, "a custodial agent"},
		{"alice-3", good, "isn't a current member"},
		{"carol", good, "isn't a current member"},
		{"alice", line(st.SwarmID, "anon:aa", ""), "still needs a signature by " + key.Key.Fingerprint()},
		{"alice", line(st.SwarmID, "anon:aa", "anon:bb", key), "still needs a signature by " +
			admitter.Key.Fingerprint()},
		{"alice", line(st.SwarmID, "anon:aa", "", admitter), "which this binding doesn't ask for"},
		{"alice", good + "*", "unpadded base64url and nothing else"},
		{"bob", line(st.SwarmID, "anon:bb", "", key), "a root binding, which no one admits, is the founder's " +
			"principal's (anon:aa)"},
	} {
		b := &Bridge{st: st, cfg: Config{Agent: c.agent}}
		if code, msg := apiCall(t, b, "POST", "/person-key", map[string]any{"line": c.line}); code !=
			http.StatusBadRequest || !strings.Contains(msg, c.want) {
			t.Errorf("%s attaching %.40s…: %d %q, want %q", c.agent, c.line, code, msg, c.want)
		}
	}
	l, err := person.ParseLine(good)
	if err != nil {
		t.Fatal(err)
	}
	b := &Bridge{st: st, cfg: Config{Agent: "alice"}}
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.personKeyRefusalLocked(l); err != nil {
		t.Fatalf("alice's own root binding: %v", err)
	}
	if got := personKeyAction(l.Action); got["oas"] != person.KindBinding || got["key"] != key.Key.String() ||
		len(got["sigs"].([]any)) != 1 || got["recovery"] != nil {
		t.Fatalf("the action sent: %v", got)
	}
}

// TestPersonKeyFollowsTheLog checks a line against the log's bindings as PersonBindings reads them: a line goes when
// the binding it replaces is its principal's in the log, so removing a key a second time, after binding it again,
// goes, though its line is the first removal's byte for byte; a line the log holds already, a root for a principal
// the log binds, and an admission whose admitting key isn't the admitting principal's in the log don't.
func TestPersonKeyFollowsTheLog(t *testing.T) {
	st := state.New()
	st.SwarmID = "oas1personlog"
	st.Founder = "alice"
	st.Members["alice"] = &state.Member{ID: "alice", Principal: "anon:aa", JoinedAt: 1}
	st.Members["bob"] = &state.Member{ID: "bob", Principal: "anon:bb", JoinedAt: 2}
	k, r := persontest.Ed25519(persontest.Seed("log k")), persontest.Ed25519(persontest.Seed("log r"))
	other, bobKey := persontest.Ed25519(persontest.Seed("log other")), persontest.Ed25519(persontest.Seed("log bob"))
	K, R := k.Key.String(), r.Key.String()
	full, removed := person.Binding{Key: K, Recovery: R}, person.Binding{Recovery: R}
	line := func(principal string, prev person.Binding, a person.Action, admitter string,
		signers ...persontest.Signer) person.Line {
		l := person.Line{Swarm: st.SwarmID, Principal: principal, Previous: prev, Action: a, Admitter: admitter}
		for _, s := range signers {
			l.Action.Sigs = append(l.Action.Sigs, s.BindingSig(l.Statement()))
		}
		return l
	}
	root := line("anon:aa", person.Binding{}, person.Action{Key: K, Recovery: R}, "", k, r)
	remove := line("anon:aa", full, person.Action{Recovery: R, Strike: true}, "", r)
	rebind := line("anon:aa", removed, person.Action{Key: K, Recovery: R}, "", k, r)
	entry := func(i int64, l person.Line) host.Entry {
		data, _ := json.Marshal(personKeyAction(l.Action))
		meta, _ := json.Marshal(proto.Meta{Swarm: st.SwarmID, Author: "alice"})
		raw, err := json.Marshal(proto.Message{MessageID: "m", Role: "user", Parts: []proto.Part{{Data: data}},
			Metadata: map[string]json.RawMessage{proto.ExtURI: meta}})
		if err != nil {
			t.Fatal(err)
		}
		return host.Entry{Index: i, ID: "sha256:entry-" + string(rune('a'+i)), Message: raw}
	}
	b := &Bridge{st: st, cfg: Config{Agent: "alice"}}
	b.entries.unsaved = []host.Entry{entry(0, root), entry(1, remove), entry(2, rebind)}
	bound, err := b.PersonBindings()
	if err != nil {
		t.Fatal(err)
	}
	if got := bound["anon:aa"]; got.Key != K || got.Recovery != R || got.Entry != "sha256:entry-c" {
		t.Fatalf("the log's binding of anon:aa: %+v", got)
	}
	again := line("anon:aa", full, person.Action{Recovery: R, Strike: true}, "", r)
	if again.String() != remove.String() {
		t.Fatal("the second removal's line isn't the first's")
	}
	if err := b.personKeyStale(again); err != nil {
		t.Errorf("removing the key the log binds again: %v", err)
	}
	for _, c := range []struct {
		name string
		l    person.Line
		want string
	}{
		{"the binding again, which the log holds", rebind, "it is logged already, or another binding came first"},
		{"a root for a principal the log binds", line("anon:aa", person.Binding{}, person.Action{Key: other.Key.String()},
			"", other), "replaces no binding as anon:aa's binding, and the log's is key " + k.Key.Fingerprint()},
		{"an admission by a key the log doesn't bind", line("anon:bb", person.Binding{},
			person.Action{Key: bobKey.Key.String(), AdmittedBy: "anon:aa"}, other.Key.String(), bobKey, other),
			"the admitting key on this binding isn't anon:aa's person key in the log"},
		{"an admission by a principal the log doesn't bind", line("anon:bb", person.Binding{},
			person.Action{Key: bobKey.Key.String(), AdmittedBy: "anon:cc"}, other.Key.String(), bobKey, other),
			"the admitting key on this binding isn't anon:cc's person key in the log"},
	} {
		if err := b.personKeyStale(c.l); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
	if err := b.personKeyStale(line("anon:bb", person.Binding{}, person.Action{Key: bobKey.Key.String(),
		AdmittedBy: "anon:aa"}, K, bobKey, k)); err != nil {
		t.Errorf("an admission by the key the log binds: %v", err)
	}
	b.entries.unsaved = b.entries.unsaved[:2]
	if err := b.personKeyStale(rebind); err != nil {
		t.Errorf("binding the key again after the removal: %v", err)
	}
}
