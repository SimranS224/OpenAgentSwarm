package state

import (
	"fmt"
	"maps"
	"slices"
)

// Rules 7's bounds on filing and closing a case (docs/governance/rules7.md, "Cases"): no removal by the subject's own
// principal, one open case per type and subject, the refiling cap counted per filing principal where a bench decides
// and for all of them where members do, and the fixed late-quorum extension of a case jurors or a panel decide.

// caseExtension is the late-quorum extension of a case jurors or a panel decide: six hours, fixed by rules 7's text, so
// no policy.set lengthens a hold.
const caseExtension = 6 * HourRounds

// extension is the late-quorum extension of proposal p: caseExtension for a case jurors or a panel decide, and
// policy.extension_rounds for any other, a case the electorate decides among them.
func (s *State) extension(p *Proposal) uint64 {
	switch p.Adjudicator {
	case adjJurors, adjPanel, adjPanelJurors:
		return caseExtension
	}
	return s.extensionRounds()
}

// FilerFiling is a filing's record of one principal that filed a dismissed case: the refilings it filed since a
// dismissal of its own, and the round of the last.
type FilerFiling struct {
	Count      int    `json:"count"`
	SinceRound uint64 `json:"since_round"`
}

// capByFiler says whether the refiling cap counts each filing principal's own cases: while a bench decides alone, whose
// judgement no filing redraws. A panel or the electorate is asked refile.max times whoever asks.
func (s *State) capByFiler() bool {
	return s.governance().Adjudicator == adjJurors && len(s.Jurors) >= minBench
}

// refileCapped refuses a refiling against f, a dismissal within r.Rounds, by the principals filers while the cap is
// reached: under capByFiler by one of them, else by all filers together.
func (s *State) refileCapped(typ, key string, f *Filing, r *Refile, filers []string) error {
	subject := key[len(typ)+1:]
	if !s.capByFiler() {
		if f.Count < r.Max {
			return nil
		}
		return fmt.Errorf("a %s case about %s was dismissed at round %d, and %d refiling(s) within %d rounds "+
			"of a dismissal is the most refile allows: one opens again from round %d", typ, subject, f.SinceRound, r.Max,
			r.Rounds, satAdd(f.SinceRound, r.Rounds))
	}
	for _, pr := range filers {
		if o, ok := f.Filers[pr]; ok && o.Count >= r.Max && s.Round < satAdd(o.SinceRound, r.Rounds) {
			return fmt.Errorf("a %s case about %s that %s stood behind was dismissed at round %d, and %d refiling(s) "+
				"within %d rounds of a dismissal is the most refile allows a principal: it files again from round %d, and "+
				"another principal may now", typ, subject, pr, o.SinceRound, r.Max, r.Rounds,
				satAdd(o.SinceRound, r.Rounds))
		}
	}
	return nil
}

// caseFilers are the principals that filed case p, sorted: its proposer's, and for a retraction everyone's behind its
// challenge.
func (s *State) caseFilers(p *Proposal) []string {
	out := []string{s.Members[p.Proposer].Principal}
	for _, c := range s.Challenges { // sorted below
		if c.Case == p.ID {
			out = append(out, s.behind(c)...)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// refiledBy is old's filers with a refiling counted for each of filers that had one dismissed within r.Rounds.
func (s *State) refiledBy(old map[string]FilerFiling, filers []string, r *Refile) map[string]FilerFiling {
	out := maps.Clone(old)
	for _, pr := range filers {
		if o, ok := out[pr]; ok && r != nil && s.Round < satAdd(o.SinceRound, r.Rounds) {
			o.Count++
			out[pr] = o
		}
	}
	return out
}

// dismissedFor is a filing's filers as a case filers filed is dismissed: those of old still within refile.rounds of
// their own dismissal, and each of filers from this round, its count kept if it was among them.
func (s *State) dismissedFor(old map[string]FilerFiling, filers []string) map[string]FilerFiling {
	out := map[string]FilerFiling{}
	if r := s.governance().Refile; r != nil {
		for pr, o := range old { // a set: the order doesn't matter
			if s.Round < satAdd(o.SinceRound, r.Rounds) {
				out[pr] = o
			}
		}
	}
	for _, pr := range filers {
		out[pr] = FilerFiling{Count: out[pr].Count, SinceRound: s.Round}
	}
	return out
}

// selfFiled refuses a removal of value filed by an agent of its own principal: dismissed, it would spend the subject's
// refilings for it, and a member that means it leaves.
func (s *State) selfFiled(mem *Member, typ, value string) error {
	if typ == "member.remove" && s.Members[value].Principal == mem.Principal {
		return fmt.Errorf("%s is of your own principal: no principal files its own removal, and an agent that wants "+
			"out leaves", value)
	}
	return nil
}

// caseOpenOn refuses a case of typ about value while one of its type about its subject is open (OneAtATime): a
// principal has one removal open whichever of its agents it names. A removal opened under rules 6 is no case, so it
// stops none.
func (s *State) caseOpenOn(typ, value string) error {
	key := s.filingKey(typ, value)
	for _, pid := range slices.Sorted(maps.Keys(s.Proposals)) {
		if p := s.Proposals[pid]; p.Status == "open" && p.Type == typ && p.Adjudicator != "" &&
			s.filingKey(typ, p.Value) == key {
			return fmt.Errorf("case %s, a %s about %s, is open: a subject has one case of a type open at a time", pid, typ,
				key[len(typ)+1:])
		}
	}
	return nil
}

// Unseatable are the principals a removal of which the bench couldn't pass even all saying yes when a member files it,
// so that none opens: those that, with their ties and vouchers, leave fewer than two jurors. It is nil unless jurors
// alone decide cases and three or more sit.
func (s *State) Unseatable() []string {
	g := s.governance()
	if s.RulesIn() < 7 || g.Adjudicator != adjJurors || len(s.Jurors) < minBench {
		return nil
	}
	linked := map[string]bool{} // to a juror by a vouch, or a juror's: any other's case seats the whole bench
	for _, m := range s.Members {
		if s.juror(m.Principal) {
			linked[m.Principal] = true
		}
		for _, by := range m.Vouchers {
			if v := s.Members[by]; v != nil && s.juror(v.Principal) {
				linked[m.Principal] = true
			} else if v != nil && s.juror(m.Principal) {
				linked[v.Principal] = true
			}
		}
	}
	seen := map[string]bool{}
	var out []string
	for _, m := range s.Members { // sorted below
		if m.Left || m.Removed || seen[m.Principal] || !linked[m.Principal] {
			continue
		}
		seen[m.Principal] = true
		p := &Proposal{Parties: []string{m.Principal}}
		s.benchSeats(p, g, m.Principal, s.ties(m.Principal))
		if n := len(p.Electorate); !passes4(p.Rule, n, 0, max(n, minBench)) {
			out = append(out, m.Principal)
		}
	}
	slices.Sort(out)
	return out
}
