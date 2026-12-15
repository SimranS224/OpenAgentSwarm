package bridge

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/earakely-scale/OpenAgentSwarm/internal/person"
)

// A person binds their person key on their own device (oas person bind and admit), which prints the binding as one
// line; an agent of their principal carries it to the log (oas person attach). The rules before 7 keep a
// principal.person_key unread, so the bridge checks what it can from the line alone: the line is for this swarm and
// this member's principal, and every signature the change needs is on it and checks. The binding it replaces and the
// admitting person's key come from the line, since nothing in this state holds bindings until rules 7.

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
