package state

import (
	"fmt"
	"slices"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/person"
	"github.com/earakely-scale/OpenAgentSwarm/internal/person/persontest"
)

// A red team of rules 7's people and constitutional votes (docs/governance/constitutional.md), on the real state: an
// agent acting against its person, one hostile person, a thief of a person key, a faction of people below two-thirds,
// and a host that orders, delays and withholds. Each test asserts the bound the docs state, so one that fails is a
// bound that doesn't hold.

func rtKey(name string) persontest.Signer { return personKey("rt7 " + name) }

func rtText(s persontest.Signer) string { return s.Key.String() }

// redTeam7People runs f under the default and the test profile.
func redTeam7People(t *testing.T, f func(*vctx)) {
	t.Helper()
	for _, p := range profiles() {
		t.Run(p.name, func(t *testing.T) { f(&vctx{t: t, p: p}) })
	}
}

// boundWorld is a rules-7 swarm of the founder and n members who all vote, every principal bound with no recovery key.
func (c *vctx) boundWorld(n int, mutate ...func(*Genesis)) *pw {
	c.t.Helper()
	w := c.peopleWorld("all", n, mutate...)
	w.bindAll(rtKey, w.m...)
	return w
}

// A thief of an admitter's key, with no agent of the admitter's principal, admits a key it made for its own principal.
// "A stolen person key can't be used without an agent of its principal" (constitutional.md, "A signature every replica
// verifies"; Threats, "The person key is stolen"). An agent of the admitter's logs a person.admit for an admission that
// counts, so the thief sends only the bindings.
func TestRedTeam7PeopleStolenKeyNeedsAnAgentOfItsPrincipal(t *testing.T) {
	redTeam7People(t, func(c *vctx) {
		w := c.peopleWorld("all", 4)
		w.bindAll(rtKey, w.by["m01"])
		stolen, rec := rtKey("m00"), rtKey("m00 rec")
		mustOK(c.t, w.admit(w.by["m00"], stolen, w.founder, rtKey("root"), rec))
		// m02 and m03 are the thief's own voters; no agent of m00's principal sends anything
		var admitted []string
		for _, id := range []string{"m02", "m03"} {
			if err := w.bindAdmitted(w.by[id], rtKey("minted "+id), w.by["m00"], stolen); err == nil {
				admitted = append(admitted, id)
			}
		}
		if len(admitted) > 0 {
			// the person finds out, and replaces the key with a strike by the recovery key
			mustOK(c.t, w.bind(w.by["m00"], person.Action{Key: rtText(rtKey("m00 2")), Recovery: rtText(rec),
				Strike: true}, "", true, rtKey("m00 2"), rec))
			pid := w.openSigned(w.by["m02"], "governance.set", gov("open-public", nil))
			c.t.Fatalf("a stolen key, used with no agent of its principal, admitted %v; after the "+
				"recovery's strike the next constitutional proposal's seats are %v", admitted, w.p(pid).Electorate)
		}
	})
}

// A thief of a key with no recovery key, holding an agent of its principal, binds a key of its own. The person's only
// way back is person.unbind, which the people pass unanimously; the thief changes its key before each can apply.
// ("The key and the recovery key are lost or stolen: asks people for person.unbind"; "the person's only way back is
// person.unbind".)
func TestRedTeam7PeopleUnbindReachesAThiefThatRotates(t *testing.T) {
	redTeam7People(t, func(c *vctx) {
		w := c.boundWorld(4)
		f, victim := w.founder, w.by["m03"]
		rotate := func(from, to string) {
			mustOK(c.t, w.bind(victim, person.Action{Key: rtText(rtKey(to))}, "", true, rtKey(to), rtKey(from)))
		}
		rotate("m03", "thief 0")
		for i := range 3 {
			pid := w.openSigned(f, "person.unbind", w.principal(victim))
			w.castSigned(pid, "yes", f, w.by["m00"], w.by["m01"], w.by["m02"])
			w.tickTo(w.p(pid).MinRound - 1)
			rotate(fmt.Sprintf("thief %d", i), fmt.Sprintf("thief %d", i+1))
			w.tickBy(1)
			if w.p(pid).Status == "applied" {
				return
			}
		}
		c.t.Fatalf("three unbinds every other person signed left the thief's key bound: %+v",
			w.st.People[w.principal(victim)])
	})
}

// The same, by a hostile person that keeps a recovery key: it drops its key as an unbind closes and binds another with
// the recovery key afterwards, with no new admission.
func TestRedTeam7PeopleUnbindReachesAPersonThatDropsItsKey(t *testing.T) {
	redTeam7People(t, func(c *vctx) {
		w := c.peopleWorld("all", 4)
		w.bindAll(rtKey, w.by["m00"], w.by["m01"], w.by["m02"])
		f, bad, rec := w.founder, w.by["m03"], rtKey("bad rec")
		mustOK(c.t, w.admit(bad, rtKey("bad 0"), f, rtKey("root"), rec))
		pid := w.openSigned(f, "person.unbind", w.principal(bad))
		w.castSigned(pid, "yes", f, w.by["m00"], w.by["m01"], w.by["m02"])
		w.tickTo(w.p(pid).MinRound - 1)
		mustOK(c.t, w.bind(bad, person.Action{Recovery: rtText(rec)}, "", true, rtKey("bad 0")))
		w.tickBy(1)
		// while it holds no key nothing can be proposed against its recovery key either
		if err := w.proposeSigned(f, "person.unbind", w.principal(bad)); err != nil {
			c.t.Logf("a second unbind: %v", err)
		}
		if err := w.bind(bad, person.Action{Key: rtText(rtKey("bad 1")), Recovery: rtText(rec)}, "", true,
			rtKey("bad 1"), rec); err == nil {
			next := w.openSigned(f, "governance.set", gov("open-public", nil))
			c.t.Fatalf("the unbind every other person signed is %s, and its subject sits again with no admission: %v",
				w.p(pid).Status, w.p(next).Electorate)
		}
	})
}

// A thief of a key whose person kept a recovery key votes with it, then removes the key itself, without a strike. The
// recovery key "can strike the votes it signed" and "replaces the key and strikes its votes".
func TestRedTeam7PeopleRecoveryStrikesAKeyThatRemovedItself(t *testing.T) {
	redTeam7People(t, func(c *vctx) {
		w := c.peopleWorld("all", 3)
		w.bindAll(rtKey, w.by["m00"], w.by["m01"])
		f, victim, rec := w.founder, w.by["m02"], rtKey("m02 rec")
		mustOK(c.t, w.admit(victim, rtKey("m02"), f, rtKey("root"), rec))
		pid := w.openSigned(f, "governance.set", gov("open-public", nil))
		goal := w.open(f, "goal.set", "A goal the thief signs for")
		w.castSigned(pid, "yes", victim)
		w.castSigned(goal, "yes", victim)
		mustOK(c.t, w.bind(victim, person.Action{Recovery: rtText(rec)}, "", true, rtKey("m02")))
		next := person.Action{Key: rtText(rtKey("m02 2")), Recovery: rtText(rec), Strike: true}
		err := w.bind(victim, next, "", true, rtKey("m02 2"), rec)
		if v, g := w.p(pid).Votes["m02"], w.p(goal).Votes["m02"]; err != nil || v != "" || g != "" {
			c.t.Fatalf("the recovery key's strike: %v; the thief's votes stand: %q on the governance, %q on the goal",
				err, v, g)
		}
	})
}

// A host withholds every entry of three of five people for longer than the people rule's dormancy, then logs all they
// send, their no votes too. Documented as a residual (constitutional.md, "Threats"; capture.md): a dormant seat's no
// counts as its silence, since counting it would let whoever withholds that no pass a change (formal/people's
// WithholdingOnlyBlocks), so a host that silences people for 14 days takes them out of N. The answer is to leave it.
func TestRedTeam7PeopleHostSilencingPeopleFor14DaysTakesThemOutOfN(t *testing.T) {
	run := func(c *vctx, withheld bool) string {
		w := c.boundWorld(4)
		faction, honest := []*actor{w.founder, w.by["m00"]}, w.actors("m01", "m02", "m03")
		for range 3 { // everyone posts every five days
			w.tickBy(5 * DayRounds)
			w.post(faction...)
			if !withheld {
				w.post(honest...)
			}
		}
		pid := w.openSigned(w.founder, "governance.set", gov("open-public", nil))
		w.post(honest...)
		w.castSigned(pid, "yes", faction...)
		w.castSigned(pid, "no", honest...)
		w.tickTo(w.p(pid).MaxRound)
		return w.p(pid).Status
	}
	redTeam7People(t, func(c *vctx) {
		if s := run(c, false); s != "rejected" {
			c.t.Fatalf("two yes and three no with every post logged: %s", s)
		}
		if s := run(c, true); s != "applied" {
			c.t.Fatalf("the same change and votes, the honest people's posts withheld for 15 days before it opened: %s, "+
				"where the docs say it passes", s)
		}
	})
}

// A faction short of two-thirds of the people unbinds one honest person, whose own seat the unbind leaves out, and so
// holds two-thirds of the people left. "People deciding a constitutional change are captured only by two-thirds of the
// seats not dormant, whatever the others do" (capture.md; Table 7: 7 of 10).
func TestRedTeam7PeopleUnbindDoesntLowerTheCaptureLine(t *testing.T) {
	for _, tc := range []struct{ people, faction int }{{2, 1}, {4, 2}, {7, 4}, {10, 6}} {
		t.Run(fmt.Sprintf("%d of %d", tc.faction, tc.people), func(t *testing.T) {
			redTeam7People(t, func(c *vctx) {
				if 3*tc.faction >= 2*tc.people {
					c.t.Fatal("not a faction below the line")
				}
				w := c.boundWorld(tc.people - 1)
				people := append([]*actor{w.founder}, w.m...)
				faction, honest := people[:tc.faction], people[tc.faction:]
				vote := func(pid string) {
					for _, h := range honest {
						if slices.Contains(w.p(pid).Electorate, h.id) {
							w.castSigned(pid, "no", h)
						}
					}
					w.castSigned(pid, "yes", faction...)
					w.tickTo(w.p(pid).MinRound)
				}
				straight := w.openSigned(w.founder, "governance.set", gov("open-public", nil))
				vote(straight)
				w.want(straight, "rejected")
				unbind := w.openSigned(w.founder, "person.unbind", w.principal(honest[0]))
				vote(unbind)
				change := w.openSigned(w.founder, "governance.set", gov("open-public", nil))
				vote(change)
				if s := w.p(change).Status; s == "applied" {
					c.t.Fatalf("a change rejected over %d seats passed two days later over %d, every honest person voting no: "+
						"the unbind is %s", tc.people, len(w.p(change).Electorate), w.p(unbind).Status)
				}
			})
		})
	}
}

// constitutional.md, "Seats": a juror's own person, and the replaced juror's, has its seat on juror.seat and
// juror.unseat like any other. Leaving it out would lower N by the person it is about.
func TestRedTeam7PeopleJurorsPersonHasItsSeatOnItsOwnSeating(t *testing.T) {
	redTeam7People(t, func(c *vctx) {
		w := c.boundWorld(4)
		w.passSigned("juror.seat", seatValue("m00", ""))
		for _, ch := range [][2]string{{"juror.seat", seatValue("m01", "")}, {"juror.seat", seatValue("m02", "m00")},
			{"juror.unseat", `{"member":"m00"}`}} {
			p := w.p(w.openSigned(w.founder, ch[0], ch[1]))
			if !slices.Equal(p.Electorate, []string{"founder", "m00", "m01", "m02", "m03"}) || p.SubjectSeat {
				c.t.Errorf("%s %s: %+v", ch[0], ch[1], p)
			}
		}
	})
}

// The same, as it decides, documented there too: of four people a juror's unseating needs three yes, and the juror's
// own person may vote no; two don't pass it, and the three others do.
func TestRedTeam7PeopleJurorsPersonVotesOnItsUnseating(t *testing.T) {
	redTeam7People(t, func(c *vctx) {
		for yes, status := range map[int]string{2: "rejected", 3: "applied"} {
			w := c.boundWorld(3)
			w.passSigned("juror.seat", seatValue("m00", ""))
			pid := w.openSigned(w.founder, "juror.unseat", `{"member":"m00"}`)
			w.castSigned(pid, "yes", w.actors("founder", "m01", "m02")[:yes]...)
			w.castSigned(pid, "no", w.by["m00"])
			w.tickTo(w.p(pid).MaxRound)
			w.want(pid, status)
		}
	})
}

// A person replaced a stolen key before rules 7 activated. After it, an agent of the principal that holds the old key
// logs the first binding again, which still checks, and replaces its key with the thief's before the person's own
// replacement is logged again. Documented (constitutional.md, "Bootstrapping"): rules 6 never read a binding, so a key
// replaced before activation isn't retired by it, and a person binds, or replaces a key it no longer trusts, after
// activation. A key retired under rules 7 stays retired.
func TestRedTeam7PeopleKeyRetiredBeforeActivationComesBack(t *testing.T) {
	redTeam7People(t, func(c *vctx) {
		w := &pw{c.world("all", 2, func(g *Genesis) { g.Rules = 6 }), map[string]persontest.Signer{}}
		m0 := w.by["m00"]
		pf, pm := w.principal(w.founder), w.principal(m0)
		old, now := rtKey("old"), rtKey("now")
		root := personBinding(w.st.SwarmID, pf, person.Binding{}, person.Action{Key: rtText(rtKey("root"))}, "", true,
			rtKey("root"))
		first := personBinding(w.st.SwarmID, pm, person.Binding{}, person.Action{Key: rtText(old), AdmittedBy: pf},
			rtText(rtKey("root")), true, old, rtKey("root"))
		second := personBinding(w.st.SwarmID, pm, person.Binding{Key: rtText(old)}, person.Action{Key: rtText(now)}, "",
			true, now, old)
		mustOK(c.t, w.apply(w.founder, root, ""))
		mustOK(c.t, w.apply(m0, first, ""))
		mustOK(c.t, w.apply(m0, second, "")) // the old key is retired, as far as the log alone says
		w.pass(w.founder, "rules.set", "7")
		mustOK(c.t, w.support(w.founder, 7))
		mustOK(c.t, w.support(m0, 7))
		mustOK(c.t, w.apply(w.founder, root, ""))
		mustOK(c.t, w.admission(w.founder, m0, old))
		mustOK(c.t, w.apply(m0, first, ""))
		mustOK(c.t, w.bind(m0, person.Action{Key: rtText(rtKey("thief"))}, "", true, rtKey("thief"), old))
		mustFailWith(c.t, w.apply(m0, second, ""), "")
		if b := w.st.People[pm]; b == nil || b.Key != rtText(rtKey("thief")) {
			c.t.Fatalf("the key replaced before activation: %+v, where the docs say it counts again", b)
		}
		// under rules 7 the retired key never comes back
		mustFailWith(c.t, w.bind(m0, person.Action{Key: rtText(old)}, "", true, old, rtKey("thief")),
			"bound in this swarm before")
	})
}

// An agent holds every signature its person gave it. The person said yes, then no; the agent replays the yes after each
// thing it or anyone can do to the seat: a delegation, a leave, a key recovery, a change of person key and a hold.
func TestRedTeam7PeopleReplacedVoteNeverComesBack(t *testing.T) {
	redTeam7People(t, func(c *vctx) {
		w := c.boundWorld(6)
		f, m0 := w.founder, w.by["m00"]
		b := w.joinUnder("m00-b", m0)
		d := w.joinUnder("m00-c", m0)
		w.jurors("m03", "m04", "m05")
		w.govern(gov("small-trusted", map[string]any{"window": caseWindow}))
		w.posted()
		pid := w.openSigned(f, "governance.set", gov("base", nil))
		goal := w.open(f, "goal.set", "A goal the person turns against")
		r := w.st.Round
		key := rtKey("m00")
		sigs := map[string]map[string]any{}
		for _, id := range []string{pid, goal} {
			sigs[id] = w.voteSig(m0, key, id, "yes", r)
			mustOK(c.t, w.voteWith(m0, id, "yes", sigs[id]))
		}
		w.tickBy(1)
		for _, id := range []string{pid, goal} {
			mustOK(c.t, w.voteWith(m0, id, "no", w.voteSig(m0, key, id, "no", r+1)))
		}
		replay := func(after string, a *actor) {
			c.t.Helper()
			for _, id := range []string{pid, goal} {
				if err := w.voteWith(a, id, "yes", sigs[id]); err == nil || w.p(id).Votes[a.id] != "no" {
					c.t.Fatalf("after %s the replaced yes counts again on %s: %v, votes %v", after, w.p(id).Type, err,
						w.p(id).Votes)
				}
			}
		}
		replay("nothing", m0)
		mustOK(c.t, w.apply(m0, map[string]any{"oas": "principal.delegate", "agent": b.id}, ""))
		replay("a delegation", b)
		fresh := newKey()
		mustOK(c.t, w.apply(b, w.rotation(b, d.id, fresh), ""))
		d.key = fresh
		replay("a key recovery", b)
		w.leaveNow(b)
		replay("a leave", m0)
		cid := w.removal(f, "m00")
		mustOK(c.t, w.vote(w.by["m03"], cid, "yes"))
		w.heldBy("m00", cid, w.st.Round)
		replay("a hold", m0)
		mustOK(c.t, w.bind(m0, person.Action{Key: rtText(rtKey("m00 2"))}, "", true, rtKey("m00 2"), key))
		replay("a change of person key", m0)
	})
}

// A person's proposal.create signature opens a proposal again only within its day and never beside itself, and a
// proposal it opens again needs votes of its own: none signed for the first counts on it.
func TestRedTeam7PeopleProposalSignatureReopensWithNoVotes(t *testing.T) {
	redTeam7People(t, func(c *vctx) {
		w := c.boundWorld(2)
		f, m0 := w.founder, w.by["m00"]
		value := gov("open-public", nil)
		r := w.st.Round
		ps := map[string]any{"person_sig": w.proposalSig(f, rtKey("root"), "governance.set", value, r)}
		first := w.open(f, "governance.set", value, ps)
		mustFailWith(c.t, w.proposeErr(f, "governance.set", value, ps), "identical proposal")
		w.castSigned(first, "no", f, m0) // fails at min_round, the last round the signature counts at
		w.tickTo(w.p(first).MinRound - 1)
		late := w.voteSig(m0, rtKey("m00"), first, "yes", w.st.Round)
		w.tickBy(1)
		w.want(first, "rejected")
		second := w.open(f, "governance.set", value, ps)
		if p := w.p(second); len(p.Votes) != 0 || len(p.Signed) != 0 {
			c.t.Fatalf("the change opened again with votes: %+v", p)
		}
		mustFailWith(c.t, w.voteWith(m0, second, "yes", late), "doesn't verify")
		w.tickTo(w.p(second).MaxRound)
		w.want(second, "rejected")
		mustFailWith(c.t, w.proposeErr(f, "governance.set", value, ps), "more than a day")
	})
}

// A captured bench removes a person as soon as it has said yes, so it can't turn against the change; the person joins
// again and is admitted again. The vote stands, as documented, and gains nothing: the seat stays in N and the new
// principal has none on the open change.
func TestRedTeam7PeopleRemovalAndRejoinGivesNoSecondVote(t *testing.T) {
	redTeam7People(t, func(c *vctx) {
		w := c.boundWorld(6)
		f, m0 := w.founder, w.by["m00"]
		w.jurors("m03", "m04", "m05")
		w.govern(gov("small-trusted", nil))
		w.posted()
		pid := w.openSigned(f, "governance.set", gov("base", nil))
		w.castSigned(pid, "yes", f, m0)
		cid := w.removal(w.by["m01"], "m00")
		w.cast(cid, "yes", w.actors("m03", "m04", "m05")...)
		w.tickTo(w.p(cid).MinRound)
		w.want(cid, "applied")
		if err := w.voteWith(m0, pid, "no", w.voteSig(m0, rtKey("m00"), pid, "no", w.st.Round)); err == nil {
			c.t.Fatal("a removed member votes")
		}
		again := w.join("m00-again")
		mustOK(c.t, w.admit(again, rtKey("m00 again"), f, rtKey("root")))
		mustFailWith(c.t, w.voteSigned(again, pid, "yes"), "not in this proposal's electorate")
		if p := w.p(pid); len(p.Electorate) != 7 || p.Votes["m00"] != "yes" {
			c.t.Fatalf("the change after the removal: %+v", p)
		}
		w.castSigned(pid, "yes", w.by["m01"], w.by["m02"]) // four of seven: short of five
		w.tickTo(w.p(pid).MaxRound)
		w.want(pid, "rejected")
	})
}

// An agent acts against its person: the only agent of its principal leaves after the person's yes. The vote stands and
// moves nothing, as documented; the cost is that no one can carry the person's next signature.
func TestRedTeam7PeopleLastAgentLeavingKeepsTheVoteAndItsSeat(t *testing.T) {
	redTeam7People(t, func(c *vctx) {
		w := c.boundWorld(3)
		f, m0 := w.founder, w.by["m00"]
		pid := w.openSigned(f, "governance.set", gov("open-public", nil))
		w.castSigned(pid, "yes", f, m0)
		w.leaveNow(m0)
		if p := w.p(pid); len(p.Electorate) != 4 || p.Votes["m00"] != "yes" || p.Signed["m00"].Round == 0 {
			c.t.Fatalf("the change after the leave: %+v", p)
		}
		w.tickBy(1)
		// no agent of the principal is left to carry a no, or to join another under it
		mustFailWith(c.t, w.voteWith(m0, pid, "no", w.voteSig(m0, rtKey("m00"), pid, "no", w.st.Round)),
			"no longer a member")
		b := &actor{id: "m00-b", key: newKey()}
		mustFailWith(c.t, w.apply(b, map[string]any{"oas": "member.join", "harness": "test",
			"principal": w.claim(m0, b.key)}, ""), "not a current agent")
		w.tickTo(w.p(pid).MinRound) // two of four
		w.want(pid, "open")
	})
}

// An agent acts against its person: it delegates to a custodial agent. Its person's open seat and vote stay; the cost
// is that its person has no seat on the next constitutional proposal, whose N is one less, and admits no one.
func TestRedTeam7PeopleCustodialDelegationKeepsTheOpenSeat(t *testing.T) {
	redTeam7People(t, func(c *vctx) {
		w := c.boundWorld(3)
		f, m0 := w.founder, w.by["m00"]
		pid := w.openSigned(f, "governance.set", gov("open-public", nil))
		w.castSigned(pid, "no", m0)
		guard := w.joinCustodialUnder("m00-guard", m0)
		mustOK(c.t, w.apply(m0, map[string]any{"oas": "principal.delegate", "agent": guard.id}, ""))
		if p := w.p(pid); len(p.Electorate) != 4 || p.Votes["m00-guard"] != "no" {
			c.t.Fatalf("the open change after the delegation: %+v", p)
		}
		next := w.openSigned(f, "governance.set", gov("research", nil))
		w.electorateIs(next, "founder", "m01", "m02")
	})
}

// The people change the governance to the base while a case under open-public is open and holds its subject. The case
// keeps its seats, rule, window and hold, the hold lifts with it, and the next case is the base's.
func TestRedTeam7PeopleGovernanceSetLeavesTheOpenCaseAndItsHold(t *testing.T) {
	redTeam7People(t, func(c *vctx) {
		w := c.boundWorld(8)
		f := w.founder
		w.jurors("m00", "m01", "m02", "m03", "m04")
		w.govern(gov("open-public", map[string]any{"window": Window{Min: 2 * DayRounds, Max: 3 * DayRounds}}))
		w.posted()
		pid := w.openSigned(f, "governance.set", gov("base", nil))
		cid := w.removal(f, "m07")
		w.cast(cid, "yes", w.actors("m00", "m01")...)
		at := w.st.Round
		w.heldBy("m07", cid, at)
		before := *w.p(cid)
		// the held person's signed vote is the one that brings the change its two-thirds
		w.castSigned(pid, "yes", f, w.by["m00"], w.by["m01"], w.by["m05"], w.by["m06"], w.by["m07"])
		w.tickTo(w.p(pid).MinRound)
		w.want(pid, "applied")
		if w.st.Policy.Governance != nil {
			c.t.Fatalf("the governance %+v, want the base", w.st.Policy.Governance)
		}
		p := w.p(cid)
		if p.Status != "open" || p.Adjudicator != adjJurors || p.Rule != before.Rule || p.Hold != 2 ||
			p.MinRound != before.MinRound || p.MaxRound != before.MaxRound ||
			!slices.Equal(p.Electorate, before.Electorate) {
			c.t.Fatalf("the case after the governance changed: %+v, before %+v", p, before)
		}
		w.heldBy("m07", cid, at)
		next := w.removal(f, "m06")
		w.wantCase(next, adjElectorate, ruleMargin, false)
		w.cast(cid, "no", w.actors("m02", "m03", "m04")...)
		w.tickTo(p.MinRound)
		w.want(cid, "rejected")
		w.noHolds()
	})
}

// Agents who win every policy.set change nothing of who decides a constitutional change, or when: not on one open, nor
// on the next.
func TestRedTeam7PeoplePolicySetCantReshapeTheElectorate(t *testing.T) {
	redTeam7People(t, func(c *vctx) {
		w := c.boundWorld(4)
		f := w.founder
		open := w.openSigned(f, "governance.set", gov("open-public", nil))
		want := *w.p(open)
		mustFailWith(c.t, w.proposeErr(f, "policy.set", `{"windows":{"governance.set":{"min":1,"max":2}}}`),
			"no window")
		mustFailWith(c.t, w.proposeErr(f, "policy.set", `{"governance":{"preset":"base"}}`), "")
		for _, v := range []string{
			`{"tenure_rounds":2016000}`, `{"dormancy_rounds":28800}`, `{"extension_rounds":1200}`,
			`{"vouching":{"vouches":2}}`,
		} {
			if err := w.proposeErr(f, "policy.set", v); err != nil {
				c.t.Logf("policy.set %s: %v", v, err)
				continue
			}
			pid := ShortID("p-", f.last)
			w.allVote(pid, "yes")
			w.tickTo(w.p(pid).MinRound)
			w.want(pid, "applied")
		}
		if w.st.VouchingOn() == nil {
			c.t.Fatal("vouching isn't on")
		}
		if p := w.p(open); !slices.Equal(p.Electorate, want.Electorate) || p.MinRound != want.MinRound ||
			p.MaxRound != want.MaxRound || len(p.Dormant) != 0 {
			c.t.Fatalf("the open change after the policy changes: %+v, before %+v", p, want)
		}
		next := w.p(w.openSigned(f, "governance.set", gov("research", nil)))
		if !slices.Equal(next.Electorate, want.Electorate) || next.MinRound != w.st.Round+DayRounds ||
			next.MaxRound != w.st.Round+WeekRounds || len(next.Dormant) != 0 {
			c.t.Fatalf("the next change: %+v", next)
		}
	})
}

// Two captured jurors and one filer hold every person off the bench. The unseating already open is decided all the
// same, on the held people's signed votes; the cost, as documented, is that none of them opens one while held. An
// honest juror's person still does, since a removal of a juror holds no one.
func TestRedTeam7PeopleHoldingEveryoneDoesntStopAnOpenUnseating(t *testing.T) {
	redTeam7People(t, func(c *vctx) {
		w := c.boundWorld(8)
		f, filer := w.founder, w.by["m07"]
		captured := w.actors("m00", "m01")
		w.jurors("m00", "m01", "m02", "m03", "m04")
		w.govern(gov("open-public", nil))
		w.posted()
		pid := w.openSigned(f, "juror.unseat", `{"member":"m00"}`)
		for _, subject := range []string{"founder", "m05", "m06"} {
			cid := w.removal(filer, subject)
			w.cast(cid, "yes", captured...)
			w.heldBy(subject, cid, w.st.Round)
		}
		w.castSigned(pid, "yes", w.actors("founder", "m05", "m06", "m02", "m03", "m04")...)
		w.castSigned(pid, "no", w.actors("m00", "m01", "m07")...)
		mustFailWith(c.t, w.proposeSigned(f, "juror.unseat", `{"member":"m01"}`), "is held by case")
		w.openSigned(w.by["m02"], "juror.unseat", `{"member":"m01"}`)
		w.tickTo(w.p(pid).MinRound)
		w.want(pid, "applied")
		if len(w.st.Holds) != 3 || w.st.Jurors["m00"] != nil {
			c.t.Fatalf("holds %v, jurors %v: want the three held still, and m00 off the bench", w.st.Holds, w.st.Jurors)
		}
	})
}

// The people unbind a person, and one friend admits it again in the next entry with a new key. The unbind took its seat
// from the change open then, and the new binding gives none back; the cost is a seat on the next one.
func TestRedTeam7PeopleReadmissionGivesNoSeatBack(t *testing.T) {
	redTeam7People(t, func(c *vctx) {
		w := c.boundWorld(4)
		f, friend, bad := w.founder, w.by["m02"], w.by["m03"]
		unbind := w.openSigned(f, "person.unbind", w.principal(bad))
		change := w.openSigned(f, "governance.set", gov("open-public", nil))
		w.castSigned(change, "yes", bad)
		w.castSigned(unbind, "yes", f, w.by["m00"], w.by["m01"], friend) // four of five, the subject silent
		w.tickTo(w.p(unbind).MinRound)
		w.want(unbind, "applied")
		mustFailWith(c.t, w.admit(bad, rtKey("m03"), friend, rtKey("m02")), "a key is bound once")
		mustOK(c.t, w.admit(bad, rtKey("m03 2"), friend, rtKey("m02")))
		mustFailWith(c.t, w.voteSigned(bad, change, "yes"), "not in this proposal's electorate")
		w.electorateIs(change, "founder", "m00", "m01", "m02")
		w.electorateIs(w.openSigned(f, "governance.set", gov("research", nil)), "founder", "m00", "m01", "m02", "m03")
	})
}

// A goal is open across rules 7's activation with a vote its person signed, which rules 6 counts as the agent's. No
// constitutional proposal can be: rules 6 refuses each type, and the signature that filed one opens it after
// activation only within its day. The person's signature then binds its agent, from the first one logged under rules 7.
func TestRedTeam7PeopleProposalsOpenAcrossActivation(t *testing.T) {
	redTeam7People(t, func(c *vctx) {
		w := &pw{c.world("all", 2, func(g *Genesis) { g.Rules = 6 }), map[string]persontest.Signer{}}
		f, m0 := w.founder, w.by["m00"]
		value := gov("open-public", nil)
		ps := map[string]any{"person_sig": w.proposalSig(f, rtKey("root"), "governance.set", value, w.st.Round)}
		mustFailWith(c.t, w.proposeErr(f, "governance.set", value, ps), "not supported")
		w.pass(f, "rules.set", "7")
		mustOK(c.t, w.support(f, 7))
		goal := w.open(f, "goal.set", "A goal open across the activation")
		mustOK(c.t, w.voteWith(m0, goal, "no", w.voteSig(m0, rtKey("m00"), goal, "no", w.st.Round)))
		if len(w.p(goal).Signed) != 0 {
			c.t.Fatal("rules 6 read a person's signature")
		}
		mustOK(c.t, w.support(m0, 7))
		if w.st.RulesIn() != 7 {
			c.t.Fatalf("rules %d", w.st.RulesIn())
		}
		mustFailWith(c.t, w.proposeErr(f, "governance.set", value, ps), "person key")
		w.root(rtKey("root"))
		mustOK(c.t, w.admit(m0, rtKey("m00"), f, rtKey("root")))
		mustOK(c.t, w.vote(m0, goal, "yes")) // the cost: a vote signed under rules 6 is its agent's
		mustOK(c.t, w.voteSigned(m0, goal, "no"))
		mustFailWith(c.t, w.vote(m0, goal, "yes"), "only a later signature of the person's replaces it")
	})
}
