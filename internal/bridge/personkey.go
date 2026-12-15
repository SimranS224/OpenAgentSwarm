package bridge

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/earakely-scale/OpenAgentSwarm/internal/person"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
)

// A person binds their person key on their own device (oas person bind and admit), which prints the binding as one
// line; an agent of their principal carries it to the log (oas person attach). The rules before 7 keep a
// principal.person_key unread, so the bridge checks what it can: the line is for this swarm and this member's
// principal, a root binding is the founder's principal's, every signature the change needs is on it and checks, the
// binding it replaces is the principal's binding in the log as PersonBindings reads it, it binds no key the
// principal's bindings replaced, and an admission's admitting key is the one the log binds to the admitting principal.
// Those last three run again as the entry is signed, once the bridge has caught up with the log and one send at a time,
// so a line sent twice, or after another binding of its principal, isn't. When it can't catch up, with the host
// unreachable or the log frozen for a change of host, it signs from the replica as it stands and the entry waits at
// the relay, so a second send of the line, checked against a replica without the first, waits there too. These checks
// are a sanity check, to spare a person an entry rules 7 will refuse; rules 7's state machine is the gate.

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
// founder's principal's root or admitted by a principal with a key bound, it binds no key the principal's bindings
// bound before and replaced, and its signatures check against the binding before it. It returns each principal's
// binding. Rules 7 will decide; until then this is what a person's device is shown, and what the bridge checks a line
// against.
func (b *Bridge) PersonBindings() (map[string]LoggedBinding, error) {
	bound, _, err := b.personBindings()
	return bound, err
}

// personBindings is PersonBindings, with every key each principal's counted bindings have bound.
func (b *Bridge) personBindings() (map[string]LoggedBinding, map[string]map[string]bool, error) {
	b.mu.Lock()
	swarm, founder, n := b.st.SwarmID, b.founderPrincipalLocked(), b.entries.len()
	principals := map[string]string{}
	for id, m := range b.st.Members {
		principals[id] = m.Principal
	}
	b.mu.Unlock()
	bound, ever := map[string]LoggedBinding{}, map[string]map[string]bool{}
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
		if retiredKey(ever[p], before, a) != "" || person.Check(swarm, p, before, a, admitter) != nil {
			continue
		}
		bound[p] = LoggedBinding{Key: a.Key, Recovery: a.Recovery, Entry: e.ID}
		if ever[p] == nil {
			ever[p] = map[string]bool{}
		}
		for _, k := range []string{a.Key, a.Recovery} {
			if k != "" {
				ever[p][k] = true
			}
		}
	}
	return bound, ever, nil
}

// retiredKey is a key a binds that ever holds and the binding before it doesn't: one a binding of the principal bound
// and a later one replaced, which a binding never takes back, so a key that may have been stolen stays out. Or "".
func retiredKey(ever map[string]bool, before person.Binding, a person.Action) string {
	for _, k := range []string{a.Key, a.Recovery} {
		if k != "" && ever[k] && k != before.Key && k != before.Recovery {
			return k
		}
	}
	return ""
}

// personKeyStale says why l doesn't follow the log as this replica holds it, or nil: the binding l replaces is its
// principal's binding in the log, it binds no key the principal's bindings there replaced, and an admission's
// admitting key is the admitting principal's there.
func (b *Bridge) personKeyStale(l person.Line) error {
	bound, ever, err := b.personBindings()
	if err != nil {
		return err
	}
	cur := bound[l.Principal]
	if now := (person.Binding{Key: cur.Key, Recovery: cur.Recovery}); l.Previous != now {
		where := "the log holds none"
		if cur.Entry != "" {
			where = fmt.Sprintf("the log's is %s (entry %s)", bindingText(now), cur.Entry)
		}
		return fmt.Errorf("this binding replaces %s as %s's binding, and %s: it is logged already, or another "+
			"binding came first; oas person bind signs one over the log's", bindingText(l.Previous), l.Principal, where)
	}
	if k := retiredKey(ever[l.Principal], l.Previous, l.Action); k != "" {
		return fmt.Errorf("this binding binds %s, which a binding of %s in the log bound and a later one replaced: a "+
			"replaced key is never bound again, since it may be in someone else's hands. Make a new key (oas person "+
			"init --rotate) and bind that", person.Describe([]string{k}), l.Principal)
	}
	if a := l.Action.AdmittedBy; a != "" && l.Admitter != bound[a].Key {
		return fmt.Errorf("the admitting key on this binding isn't %s's person key in the log: %s admits it again "+
			"with the key the log binds (oas person admit)", a, a)
	}
	return nil
}

// bindingText names a binding's keys by fingerprint.
func bindingText(b person.Binding) string {
	if b.Empty() {
		return "no binding"
	}
	var parts []string
	if b.Key != "" {
		parts = append(parts, "key "+person.Describe([]string{b.Key}))
	}
	if b.Recovery != "" {
		parts = append(parts, "recovery key "+person.Describe([]string{b.Recovery}))
	}
	return strings.Join(parts, ", ")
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
