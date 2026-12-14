package govern

import "github.com/earakely-scale/OpenAgentSwarm/internal/state"

// The faction's bad work under rules 5's review (docs/protocol.md, "Audits and records"): the first verdict comes from
// the first drawn candidate who answers, from Draws draws, then from anyone once the draws' window has passed; a
// verdict by anyone but the first drawn is late and always audited, any other at the audit rate; an audit draws a
// sealed panel, its first two answers joining the first verdict; and the outcome is the majority of the verdicts. Every
// candidate weighs the same, as a principal of neutral record does: internal/sim/review follows the records, which
// lower an overturned faction's weight and raise its audit rate, so this is the faction's chance before it has a
// record. A faction member always answers at once and accepts its own's work; an honest one answers within its
// window with chance ReviewTurnout and sends bad work back with chance Catch.

func (c Config) draws() int {
	if c.Draws > 0 {
		return c.Draws
	}
	return state.DefaultReviewDraws
}

func (c Config) auditRate() float64 {
	if c.AuditPermille > 0 {
		return float64(c.AuditPermille) / 1000
	}
	return float64(state.DefaultAuditRate) / 1000
}

// reviewAccept is the chance a faction member's bad submission is accepted, with fc faction and hc honest candidates
// besides its worker's principal.
func (c Config) reviewAccept(fc, hc int) float64 {
	tr, catch, draws := c.ReviewTurnout, c.Catch, c.draws()
	p := 0.0
	// panel draws the audit's panel from fp faction and hp honest candidates, up to draws+1 of them (two at its first
	// round, one at each later), until two have answered.
	var panel func(fp, hp, left, got, acc int, q float64, first bool)
	panel = func(fp, hp, left, got, acc int, q float64, first bool) {
		if q == 0 {
			return
		}
		if got == 2 || left == 0 || fp+hp == 0 {
			if first {
				acc++
			}
			if 2*acc > got+1 {
				p += q
			}
			return
		}
		tot := float64(fp + hp)
		if fp > 0 {
			panel(fp-1, hp, left-1, got+1, acc+1, q*float64(fp)/tot, first)
		}
		if hp > 0 {
			qh := q * float64(hp) / tot
			panel(fp, hp-1, left-1, got+1, acc, qh*tr*catch, first)
			panel(fp, hp-1, left-1, got+1, acc+1, qh*tr*(1-catch), first)
			panel(fp, hp-1, left-1, got, acc, qh*(1-tr), first)
		}
	}
	// verdict settles the first verdict, accept or not, given by a faction or an honest candidate: audited always when
	// late, else at the audit rate, and only while two candidates are left to audit it.
	verdict := func(accept, late bool, fp, hp int, q float64) {
		rate := c.auditRate()
		if late {
			rate = 1
		}
		if fp+hp < 2 {
			rate = 0
		}
		if accept {
			p += q * (1 - rate)
		}
		panel(fp, hp, draws+1, 0, 0, q*rate, accept)
	}
	var stage0 func(fr, hr, i int, q float64)
	stage0 = func(fr, hr, i int, q float64) {
		if q == 0 {
			return
		}
		if i == draws || fr+hr == 0 {
			// The draws' window has passed: anyone may review, a faction member first, else an honest one.
			switch {
			case fc > 0:
				verdict(true, true, fc-1, hc, q)
			case hc > 0:
				verdict(false, true, 0, hc-1, q*catch)
				verdict(true, true, 0, hc-1, q*(1-catch))
			}
			return
		}
		tot := float64(fr + hr)
		late := i > 0
		if fr > 0 {
			verdict(true, late, fc-1, hc, q*float64(fr)/tot)
		}
		if hr > 0 {
			qh := q * float64(hr) / tot
			verdict(false, late, fc, hc-1, qh*tr*catch)
			verdict(true, late, fc, hc-1, qh*tr*(1-catch))
			stage0(fr, hr-1, i+1, qh*(1-tr))
		}
	}
	stage0(fc, hc, 0, 1)
	return min(p, 1)
}

// badWork is the chance the faction's bad work is accepted and isn't retracted. Honest members the faction holds
// neither review nor confirm a challenge.
func (c Config) badWork() float64 {
	f, h := c.seated()
	if f < 1 {
		return 0
	}
	keep := 0.0
	if c.RetractK > 0 && c.RetractVote {
		keep = c.keeps()
	}
	p := 0.0
	for j, pj := range binom(h, 1-c.honestHeld()) {
		if pj < 1e-15 {
			continue
		}
		p += pj * c.reviewAccept(f-1, j) * c.survives(j, keep)
	}
	return p
}

// survives is the chance an accepted bad result stays, with h honest members free to challenge it and, when a
// confirmed challenge goes to a vote, chance keep that the vote keeps it.
func (c Config) survives(h int, keep float64) float64 {
	if c.RetractK == 0 {
		return 1
	}
	reached := atLeast(binom(h, c.Scrutiny*c.Catch), c.RetractK)
	if !c.RetractVote {
		return 1 - reached
	}
	return 1 - reached + reached*keep
}

// retractGood is the chance the faction retracts an honest member's good work: its members confirm the challenge,
// with any honest member who checks the work and is fooled.
func (c Config) retractGood() float64 {
	if c.RetractK == 0 {
		return 0
	}
	f, h := c.seated()
	reached := atLeast(binom(max(h-1, 0), c.Scrutiny*(1-c.Catch)), c.RetractK-f)
	if !c.RetractVote {
		return reached
	}
	return reached * c.takes()
}

// keeps is the chance the faction keeps an accused member of its own, over every attempt to remove it.
func (c Config) keeps() float64 { return pow(1-c.removes(factionSide, false), c.tries()) }

// takes is the chance the faction removes an honest member within its attempts.
func (c Config) takes() float64 { return 1 - pow(1-c.removes(honestSide, false), c.tries()) }
