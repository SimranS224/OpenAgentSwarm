package bridge

import (
	"net/http"
	"strings"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/person"
	"github.com/earakely-scale/OpenAgentSwarm/internal/person/persontest"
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
		{"alice", good + "*", "isn't base64url"},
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
