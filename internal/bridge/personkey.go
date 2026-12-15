package bridge

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/earakely-scale/OpenAgentSwarm/internal/person"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
)

// A person binds their person key on their own device (oas person bind and admit), which prints the binding as one
// line; an agent of their principal carries it to the log (oas person attach). The rules before 7 keep a
// principal.person_key unread, so the bridge checks what it can from the line alone: the line is for this swarm and
// this member's principal, a root binding is the founder's principal's, the log doesn't hold the same binding already,
// and every signature the change needs is on it and checks. The binding it replaces and the admitting person's key
// come from the line, since nothing in this state holds bindings until rules 7. These checks are a sanity check, to
// spare a person an entry rules 7 will refuse; rules 7's state machine is the gate.

// personKeyRefusalLocked says why this member doesn't send l's principal.person_key, or nil. Call with b.mu held.
func (b *Bridge) personKeyRefusalLocked(l person.Line) error {
	me := b.st.Members[b.cfg.Agent]
	switch {
	case l.Swarm != b.st.SwarmID:
		return fmt.Errorf("this binding is for swarm %s, and this membership is in %s", l.Swarm, b.st.SwarmID)
	case me == nil || me.Left || me.Removed:
		return errors.New("this agent isn't a current member of the swarm, so it can't carry a binding")
	case me.Custodial:
		return errors.New("a custodial agent's key is the host's, so it doesn't carry its principal's binding: " +
			"attach it from another agent of the principal")
	case l.Principal != me.Principal:
		return fmt.Errorf("this binding is for principal %s, and this agent's is %s: attach it from an agent of %s",
			l.Principal, me.Principal, l.Principal)
	case l.Previous.Empty() && l.Action.AdmittedBy == "" && l.Principal != b.founderPrincipalLocked():
		return fmt.Errorf("a root binding, which no one admits, is the founder's principal's (%s): a first binding "+
			"of %s is admitted by a principal whose person key is bound (oas person bind --admitted-by)",
			b.founderPrincipalLocked(), l.Principal)
	}
	missing, err := l.Missing()
	if err != nil {
		return fmt.Errorf("the binding's signatures: %w", err)
	}
	if len(missing) > 0 {
		return fmt.Errorf("the binding still needs a signature by %s: the person signs it first (oas person bind, "+
			"or oas person admit for an admission)", person.Describe(missing[0]))
	}
	return l.Check()
}

func (b *Bridge) founderPrincipalLocked() string {
	if m := b.st.Members[b.st.Founder]; m != nil {
		return m.Principal
	}
	return ""
}

// LoggedBinding is a principal's person key binding as the log holds it, read by PersonBindings, and the entry that
// made it.
type LoggedBinding struct {
	Key      string `json:"key,omitempty"`
	Recovery string `json:"recovery,omitempty"`
	Entry    string `json:"entry"`
}

// PersonBindings reads the log's principal.person_key entries as far as the log alone checks them, in log order: an
// entry counts when its action reads, its author is a member of the principal it binds for, a first binding is the
// founder's principal's root or admitted by a principal with a key bound, and its signatures check against the
// binding before it. It returns each principal's binding, and the actions counted, each a principal and its action's
// canonical JSON, to refuse sending one again. Rules 7 will decide; until then this is what a person's device is shown.
func (b *Bridge) PersonBindings() (map[string]LoggedBinding, map[string]bool, error) {
	b.mu.Lock()
	swarm, founder, n := b.st.SwarmID, b.founderPrincipalLocked(), b.entries.len()
	principals := map[string]string{}
	for id, m := range b.st.Members {
		principals[id] = m.Principal
	}
	b.mu.Unlock()
	bound, seen := map[string]LoggedBinding{}, map[string]bool{}
	marker := []byte(person.KindBinding)
	for e, err := range b.EntriesBetween(0, n) {
		if err != nil {
			return nil, nil, err
		}
		if !bytes.Contains(e.Message, marker) {
			continue
		}
		var m proto.Message
		if json.Unmarshal(e.Message, &m) != nil {
			continue
		}
		act, ok := m.Action()
		meta, err := m.SwarmMeta()
		if !ok || act.Kind != person.KindBinding || err != nil {
			continue
		}
		a, err := person.DecodeAction(act.Raw)
		p := principals[meta.Author]
		if err != nil || p == "" {
			continue
		}
		prev := bound[p]
		before := person.Binding{Key: prev.Key, Recovery: prev.Recovery}
		admitter := ""
		if before.Empty() && a.AdmittedBy != "" {
			if admitter = bound[a.AdmittedBy].Key; admitter == "" {
				continue
			}
		} else if before.Empty() && p != founder {
			continue
		}
		if person.Check(swarm, p, before, a, admitter) != nil {
			continue
		}
		bound[p] = LoggedBinding{Key: a.Key, Recovery: a.Recovery, Entry: e.ID}
		seen[p+"\n"+canonicalAction(a)] = true
	}
	return bound, seen, nil
}

func canonicalAction(a person.Action) string {
	c, err := proto.Canonical(personKeyAction(a))
	if err != nil {
		panic(err)
	}
	return string(c)
}

// personKeyAction is the principal.person_key entry's action for a.
func personKeyAction(a person.Action) map[string]any {
	a.Kind = person.KindBinding
	raw, err := json.Marshal(a)
	if err != nil {
		panic(err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		panic(err)
	}
	return out
}
