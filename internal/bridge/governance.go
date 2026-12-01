package bridge

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// Rules4Types are the change types only rules 4 takes. Earlier rules refuse them as unsupported, which doesn't say
// that the swarm's rules are why, so clients refuse them first.
var Rules4Types = []string{"charter.set", "role.create", "role.update", "role.delete", "role.grant", "role.revoke",
	"member.describe"}

// CheckProposal says why a proposal of typ, or a re-confirm of a conflicted proposal, can't open in a swarm on rules,
// before anything is sent.
func CheckProposal(rules int, typ, reconfirms string) error {
	if reconfirms != "" && rules < 4 {
		return fmt.Errorf("re-confirming a conflicted proposal needs rules 4, and this swarm runs rules %d", rules)
	}
	if slices.Contains(Rules4Types, typ) && rules < 4 {
		return fmt.Errorf("%s is a rules-4 change type, and this swarm runs rules %d (a rules.set proposal moves it "+
			"on)", typ, rules)
	}
	return nil
}

// NeedReason refuses an objection without a reason. An objection turns a lazy change into a majority vote, or
// rejects a voter grant outright, so its reason is what the electorate weighs. how says where the caller gives one.
func NeedReason(reason, how string) error {
	if strings.TrimSpace(reason) != "" {
		return nil
	}
	return fmt.Errorf("an objection needs a reason: it turns the change into a vote (or rejects a voter grant), and "+
		"the reason is what the electorate weighs; say why %s", how)
}

// reconfirmChangeLocked fills a re-confirm's type and value from the conflicted proposal it re-confirms, which the
// rules require it to repeat. Call with b.mu held.
func (b *Bridge) reconfirmChangeLocked(pid, typ, value string) (string, string, error) {
	old := b.st.Proposals[pid]
	if old == nil {
		return "", "", fmt.Errorf("no proposal %q (swarm_proposals lists them)", pid)
	}
	if old.Status != "conflicted" {
		return "", "", fmt.Errorf("%s is %s; only a conflicted proposal is re-confirmed", pid, old.Status)
	}
	if typ == "" {
		typ = old.Type
	}
	if value == "" {
		value = old.Value
	}
	return typ, value, nil
}

// contestRefusalLocked says why this member can't object to p now, or is nil. The rules decide in the end; this
// gives the reason first, in words that say what to do instead. Call with b.mu held.
func (b *Bridge) contestRefusalLocked(p *state.Proposal) error {
	me := b.cfg.Agent
	switch {
	case b.st.RulesIn() < 4 || p.Rule == "":
		return fmt.Errorf("%s isn't a rules-4 proposal: objections (proposal.contest) are rules 4's; vote no on it "+
			"instead", p.ID)
	case p.Rule != "lazy" && p.Rule != "voter":
		return fmt.Errorf("%s is a %s vote, not a lazy change or a voter grant: vote no on it instead", p.ID, p.Rule)
	case slices.Contains(p.Objections, me):
		return fmt.Errorf("you already objected to %s", p.ID)
	case !slices.Contains(p.Electorate, me):
		return fmt.Errorf("you aren't in %s's electorate", p.ID)
	case p.Rule == "voter" && p.Status == "open":
	case p.Rule == "lazy" && (p.Status == "open" || p.Status == "passed" || p.Status == "provisional"):
	default:
		return fmt.Errorf("%s is %s: it takes no objection now", p.ID, p.Status)
	}
	return nil
}

// errNoProposal is the refusal for a proposal id the replica doesn't know.
func errNoProposal(pid string) error {
	if pid == "" {
		return errors.New("name the proposal (swarm_proposals lists them)")
	}
	return fmt.Errorf("no proposal %q (swarm_proposals lists them)", pid)
}
