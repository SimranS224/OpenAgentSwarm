package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/person"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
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
//
// An admission's line is attached twice: first by an agent of the admitting person, whose bridge logs a person.admit
// naming the principal and the key, and then by an agent of the person admitted, whose bridge logs the binding. Rules 7
// asks for both, so a stolen person key admits no one alone. A bridge logs a person.admit only for a line its person
// signed and attached to it, never by itself, and logs one again after rules 7 activates.

// Attached is what attaching a binding line logged: the entry, and whether it is this agent's principal's admission of
// the line's principal rather than the line's binding.
type Attached struct {
	Result
	Admission bool `json:"admission,omitempty"`
}

// AttachPersonKey logs what line asks of this member: its principal's binding, or its principal's admission of another.
func (b *Bridge) AttachPersonKey(ctx context.Context, line string) (Attached, error) {
	l, err := person.ParseLine(line)
	if err != nil {
		return Attached{}, err
	}
	b.mu.Lock()
	me := b.st.Members[b.cfg.Agent]
	admits := me != nil && l.Action.AdmittedBy != "" && l.Action.AdmittedBy == me.Principal &&
		l.Principal != me.Principal
	err = b.personKeyRefusalLocked(l, admits)
	b.mu.Unlock()
	if err != nil {
		return Attached{}, err
	}
	// Against the log once send has caught up with it, one send at a time, so two sends of one line log it once.
	act, stale := personKeyAction(l.Action), func(string, uint64) error { return b.personKeyStale(l) }
	if admits {
		act = admitAction(l.Principal, l.Action.Key)
		stale = func(string, uint64) error { return b.admissionStale(l) }
	}
	res, err := b.send(ctx, act, "", nil, "", stale, nil)
	return Attached{Result: res, Admission: admits}, err
}

// admitAction is the person.admit entry's action for principal with key.
func admitAction(principal, key string) map[string]any {
	return map[string]any{"oas": person.KindAdmit, "principal": principal, "key": key}
}

// personKeyRefusalLocked says why this member doesn't send l's principal.person_key, or, when admits says l is its own
// principal's admission of another, its person.admit, or nil. Call with b.mu held.
func (b *Bridge) personKeyRefusalLocked(l person.Line, admits bool) error {
	me := b.st.Members[b.cfg.Agent]
	switch {
	case l.Swarm != b.st.SwarmID:
		return fmt.Errorf("this binding is for swarm %s, and this membership is in %s", l.Swarm, b.st.SwarmID)
	case me == nil || me.Left || me.Removed:
		return errors.New("this agent isn't a current member of the swarm, so it can't carry a binding")
	case me.Custodial:
		return errors.New("a custodial agent's key is the host's, so it doesn't carry its principal's binding: " +
			"attach it from another agent of the principal")
	case l.Principal != me.Principal && !admits:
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
	r, err := b.readBindings("")
	return r.bound, r.ever, err
}

// loggedAction is a principal.person_key action PersonBindings counted, and its entry.
type loggedAction struct {
	action person.Action
	entry  string
}

// loggedAdmit is a person.admit in the log, the principal and key it admits, and its entry.
type loggedAdmit struct {
	principal, key, entry string
}

// loggedBindings is what readBindings reads: each principal's binding, every key its counted bindings bound, and, of
// the principal it is asked about, the bindings counted and the person.admits its members sent, in log order.
type loggedBindings struct {
	bound  map[string]LoggedBinding
	ever   map[string]map[string]bool
	chain  []loggedAction
	admits []loggedAdmit
}

// readBindings reads the log's bindings as PersonBindings says, and those and the admissions of chainOf.
func (b *Bridge) readBindings(chainOf string) (loggedBindings, error) {
	b.mu.Lock()
	swarm, founder, n := b.st.SwarmID, b.founderPrincipalLocked(), b.entries.len()
	principals := map[string]string{}
	for id, m := range b.st.Members {
		principals[id] = m.Principal
	}
	b.mu.Unlock()
	bound, ever := map[string]LoggedBinding{}, map[string]map[string]bool{}
	var chain []loggedAction
	var admits []loggedAdmit
	marker, admitMarker := []byte(person.KindBinding), []byte(person.KindAdmit)
	for e, err := range b.EntriesBetween(0, n) {
		if err != nil {
			return loggedBindings{}, err
		}
		if !bytes.Contains(e.Message, marker) && !bytes.Contains(e.Message, admitMarker) {
			continue
		}
		var m proto.Message
		if json.Unmarshal(e.Message, &m) != nil {
			continue
		}
		act, ok := m.Action()
		meta, err := m.SwarmMeta()
		if !ok || err != nil {
			continue
		}
		p := principals[meta.Author]
		if act.Kind == person.KindAdmit && p == chainOf && p != "" {
			var a struct {
				Principal string `json:"principal"`
				Key       string `json:"key"`
			}
			if json.Unmarshal(act.Raw, &a) == nil && a.Principal != "" && a.Key != "" {
				admits = append(admits, loggedAdmit{a.Principal, a.Key, e.ID})
			}
		}
		if act.Kind != person.KindBinding {
			continue
		}
		a, err := person.DecodeAction(act.Raw)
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
		if p == chainOf {
			chain = append(chain, loggedAction{a, e.ID})
		}
		if ever[p] == nil {
			ever[p] = map[string]bool{}
		}
		for _, k := range []string{a.Key, a.Recovery} {
			if k != "" {
				ever[p][k] = true
			}
		}
	}
	return loggedBindings{bound, ever, chain, admits}, nil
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

// admissionStale says why this member's person.admit for l wouldn't count as this replica holds the log, or nil: l is
// signed by the key its principal has bound now, and, under rules 7, the state would apply the admission; before them,
// its principal's agents haven't logged it already.
func (b *Bridge) admissionStale(l person.Line) error {
	key, logged := "", false
	b.mu.Lock()
	seven := b.st.RulesIn() >= 7
	if p := b.st.People[l.Action.AdmittedBy]; p != nil {
		key = p.Key
	}
	b.mu.Unlock()
	if !seven {
		r, err := b.readBindings(l.Action.AdmittedBy)
		if err != nil {
			return err
		}
		key = r.bound[l.Action.AdmittedBy].Key
		for _, a := range r.admits {
			if a.principal == l.Principal {
				logged = a.key == l.Action.Key
			}
		}
	}
	switch {
	case key == "":
		return fmt.Errorf("%s has no person key bound in the log, so it admits no one", l.Action.AdmittedBy)
	case l.Admitter != key:
		return fmt.Errorf("the admitting key on this line isn't %s's person key in the log: its person admits it "+
			"again with the key the log binds (oas person admit)", l.Action.AdmittedBy)
	case logged:
		return fmt.Errorf("this admission of %s is logged already: its person attaches the line next, from their own "+
			"agent", l.Principal)
	case !seven:
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.st.CanAdmit(b.cfg.Agent, l.Principal, l.Action.Key)
}

// personKeyStale says why l doesn't follow the log as this replica holds it, or nil: the binding l replaces is its
// principal's binding in the log, it binds no key the principal's bindings there replaced, and an admission's
// admitting key is the admitting principal's there. Under rules 7 the state holds the bindings, and l is what the
// state would apply.
func (b *Bridge) personKeyStale(l person.Line) error {
	b.mu.Lock()
	if b.st.RulesIn() >= 7 {
		defer b.mu.Unlock()
		var now person.Binding
		if p := b.st.People[l.Principal]; p != nil {
			now = person.Binding{Key: p.Key, Recovery: p.Recovery}
		}
		if l.Previous != now {
			return fmt.Errorf("this binding replaces %s as %s's binding, and rules 7's state holds %s: it is logged "+
				"already, another binding came first, or the bindings logged before rules 7 aren't all logged again yet",
				bindingText(l.Previous), l.Principal, bindingText(now))
		}
		err := b.st.CanBind(b.cfg.Agent, l.Action)
		if q := b.st.People[l.Action.AdmittedBy]; err != nil && q != nil && q.Admits[l.Principal] != l.Action.Key {
			err = fmt.Errorf("%w. An agent of %s attaches this same line first (oas person attach), then this one does",
				err, l.Action.AdmittedBy)
		}
		return err
	}
	b.mu.Unlock()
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

// Rules 7's state starts with no people, since the rules before it keep principal.person_key unread. Once rules 7
// activates, a principal's bindings count as they are logged again (docs/governance/constitutional.md, "Bootstrapping
// and erdos's upgrade"): the bridge of the principal's first current agent that isn't custodial sends the actions its
// log holds, as PersonBindings counts them, with the same signatures and in the same order, one at a time, each once its
// replica's state would apply it. Then it logs again the person.admits its principal's agents logged, each only for a
// key its principal's person signed an admission of and its agent attached. An admitted binding whose admitter isn't
// bound again yet, or whose person.admit isn't logged again yet, waits for them.

// relogChain is what this bridge logs again: its principal's bindings and admissions, as the log held them when it
// first looked under rules 7, and whether the state holds them all, or a binding of the principal's since.
type relogChain struct {
	steps      []loggedAction
	admits     []loggedAdmit
	read, done bool
	said       string // the last wait or failure logged, so each is logged once
}

// relogLoop logs this member's principal's bindings again once rules 7 activates, looking at each change of the replica.
func (b *Bridge) relogLoop(ctx context.Context) {
	for ctx.Err() == nil {
		ch := b.changes()
		b.relogBindings(ctx)
		b.waitOn(ctx, ch, 30*time.Second)
	}
}

// relogBindings sends the next of this principal's bindings the state doesn't hold yet, if the state would apply it.
func (b *Bridge) relogBindings(ctx context.Context) {
	b.mu.Lock()
	due := b.upgrade == "" && b.st.RulesIn() >= 7 && (b.relog == nil || !b.relog.done) && b.bindingCarrierLocked()
	if due && b.relog == nil {
		b.relog = &relogChain{}
	}
	c, principal := b.relog, ""
	if me := b.st.Members[b.cfg.Agent]; me != nil {
		principal = me.Principal
	}
	b.mu.Unlock()
	if !due {
		return
	}
	if !c.read {
		r, err := b.readBindings(principal)
		b.mu.Lock()
		if err == nil {
			c.steps, c.admits, c.read = r.chain, admitsToRelog(r), true
		} else if err.Error() != c.said {
			c.said = err.Error()
			b.log.Printf("reading the bindings to log again under rules 7: %v", err)
		}
		b.mu.Unlock()
		if err != nil {
			return
		}
	}
	b.mu.Lock()
	next, err := b.relogNextLocked()
	switch {
	case err != nil && err.Error() != c.said:
		c.said = err.Error()
		b.log.Printf("the %s of entry %s waits to be logged again under rules 7: %v", next.what, next.entry, err)
	case err == nil && next.entry == "":
		c.done = true
		if len(c.steps) > 0 {
			b.log.Printf("rules 7's state holds what %s logged before it: %d bindings, %d admissions", principal,
				len(c.steps), len(c.admits))
		}
	}
	b.mu.Unlock()
	if err != nil || next.entry == "" {
		return
	}
	res, err := b.send(ctx, next.action, "", nil, "", func(string, uint64) error {
		b.mu.Lock()
		defer b.mu.Unlock()
		now, err := b.relogNextLocked()
		if err == nil && now.entry != next.entry {
			err = errors.New("the state holds it already")
		}
		return err
	}, nil)
	b.mu.Lock()
	defer b.mu.Unlock()
	switch {
	case err == nil:
		b.log.Printf("logged again the %s of entry %s, as entry %s", next.what, next.entry, res.ID)
	case ctx.Err() == nil && err.Error() != c.said:
		c.said = err.Error()
		b.log.Printf("logging again the %s of entry %s: %v", next.what, next.entry, err)
	}
}

// relogStep is an entry to log again: its action, the entry that holds it, and whether it is a binding or an admission.
type relogStep struct {
	action      map[string]any
	entry, what string
}

// relogNextLocked is the first of b.relog's bindings, then of its admissions, the state doesn't hold, with why the
// state wouldn't apply it now; none, and no error, once it holds them all or the principal's binding has moved past
// them: a principal that changed its key under rules 7 admits anew, since its person signs an admission with the key
// bound. Call with b.mu held.
func (b *Bridge) relogNextLocked() (relogStep, error) {
	me := b.st.Members[b.cfg.Agent]
	if me == nil {
		return relogStep{}, nil
	}
	steps := b.relog.steps
	n, moved := relogged(b.st, me.Principal, steps)
	if n < len(steps) && !moved {
		return relogStep{personKeyAction(steps[n].action), steps[n].entry, "binding"},
			b.st.CanBind(b.cfg.Agent, steps[n].action)
	}
	if moved || b.st.People[me.Principal] == nil {
		return relogStep{}, nil
	}
	if a, ok := admitDue(b.st, me.Principal, b.relog.admits); ok {
		return relogStep{admitAction(a.principal, a.key), a.entry, "admission"},
			b.st.CanAdmit(b.cfg.Agent, a.principal, a.key)
	}
	return relogStep{}, nil
}

// admitsToRelog are r's admissions worth logging again: each whose key its principal's counted bindings bound, and each
// principal's last.
func admitsToRelog(r loggedBindings) []loggedAdmit {
	last := map[string]int{}
	for i, a := range r.admits {
		last[a.principal] = i
	}
	var out []loggedAdmit
	for i, a := range r.admits {
		if r.ever[a.principal][a.key] || last[a.principal] == i {
			out = append(out, a)
		}
	}
	return out
}

// admitDue is the first of q's admissions to log again: of a current member's principal with no binding in st, with a
// key st never bound, and with none of q's admissions of that principal standing.
func admitDue(st *state.State, q string, admits []loggedAdmit) (loggedAdmit, bool) {
	for _, a := range admits {
		k, err := person.ParseKey(a.key)
		if err != nil || st.PersonKeys[k.Fingerprint()] != nil || st.People[a.principal] != nil ||
			st.People[q].Admits[a.principal] != "" {
			continue
		}
		for _, m := range st.Members {
			if m.Principal == a.principal && !m.Left && !m.Removed {
				return a, true
			}
		}
	}
	return loggedAdmit{}, false
}

// relogged is how many of steps st holds: the longest run from the first whose keys st binds to p, ending at the one
// whose binding is p's binding in st. moved says st binds p something none of them leaves.
func relogged(st *state.State, p string, steps []loggedAction) (n int, moved bool) {
	var cur person.Binding
	if b := st.People[p]; b != nil {
		cur = person.Binding{Key: b.Key, Recovery: b.Recovery}
	}
	var prev person.Binding
	held, seen := true, false
	for i, s := range steps {
		next := s.action.Next()
		for _, text := range []string{next.Key, next.Recovery} {
			if text == "" || text == prev.Key || text == prev.Recovery {
				continue
			}
			k, err := person.ParseKey(text)
			if err != nil {
				held = false
			} else if pk := st.PersonKeys[k.Fingerprint()]; pk == nil || pk.Principal != p {
				held = false
			}
		}
		if next == cur {
			seen = true
			if held {
				n = i + 1
			}
		}
		prev = next
	}
	return n, !cur.Empty() && !seen
}

// bindingCarrierLocked says whether this member logs its principal's bindings again: it is the principal's first
// current agent, by when it joined, that isn't custodial, since a custodial agent sends no binding. Call with b.mu
// held.
func (b *Bridge) bindingCarrierLocked() bool {
	me := b.st.Members[b.cfg.Agent]
	if me == nil || me.Left || me.Removed || me.Custodial {
		return false
	}
	for _, m := range b.st.Members {
		if m.Principal == me.Principal && !m.Left && !m.Removed && !m.Custodial &&
			(m.JoinedAt < me.JoinedAt || m.JoinedAt == me.JoinedAt && m.ID < me.ID) {
			return false
		}
	}
	return true
}
