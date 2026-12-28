package state

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"testing"
)

// Attacks on rules 7's cases (docs/governance/rules7.md, "Cases"), each run on the real state against the bound the
// documents state: who files, who sits, how a panel is drawn, how long a hold lasts and what the refiling cap leaves an
// honest filer.

// rt7Cases runs f under every profile.
func rt7Cases(t *testing.T, f func(c *vctx)) {
	for _, p := range profiles() {
		t.Run(p.name, func(t *testing.T) { f(&vctx{t: t, p: p}) })
	}
}

// evidenceOf has a post, as the act a case is about, and returns the post's entry.
func (w *pw) evidenceOf(a *actor) int64 {
	w.t.Helper()
	w.post(a)
	return w.index - 1
}

// TestRedTeam7CasesRefileShield: an offender's allies, one twice or two once each, file two weak removals of it, which
// honest jurors rightly dismiss, and only then does it offend. "No faction of members removes or shields anyone" (small
// trusted): an honest member's removal citing what the offender did since must still open. The offender itself files
// none (selfFiled).
func TestRedTeam7CasesRefileShield(t *testing.T) {
	for _, filers := range [][2]string{{"m04", "m04"}, {"m04", "m06"}} {
		t.Run(filers[0]+" then "+filers[1], func(t *testing.T) {
			rt7Cases(t, func(c *vctx) {
				w := c.holdWorld(8, "small-trusted", nil, "m00", "m01", "m02")
				_, err := w.fileRemoval(w.by["m05"], "m05")
				w.wantRefused(err, "no principal files its own removal")
				w.dismiss(w.removal(w.by[filers[0]], "m05"))
				w.post(w.by["m05"])
				w.dismiss(w.refiled(w.by[filers[1]], "m05"))
				offence := w.evidenceOf(w.by["m05"])
				pid, err := w.fileRemoval(w.by["m03"], "m05", offence)
				if err != nil {
					c.t.Fatalf("an honest removal of the offender, on an act after both shams, is refused: %v", err)
				}
				w.cast(pid, "yes", w.voters(pid)...)
				w.tickTo(w.p(pid).MinRound)
				w.want(pid, "applied")
			})
		})
	}
}

// TestRedTeam7CasesRefileShieldsWork is the same on a retraction: an ally of a bad submission's worker challenges it
// twice on nothing, and an honest member's challenge with new evidence must still be taken.
func TestRedTeam7CasesRefileShieldsWork(t *testing.T) {
	rt7Cases(t, func(c *vctx) {
		w := c.holdWorld(9, "small-trusted", nil, "m00", "m01", "m02")
		tid := w.done(w.by["m05"])
		var free []*actor
		for _, a := range w.outsiders(tid) {
			if !w.st.juror(w.principal(a)) {
				free = append(free, a)
			}
		}
		ally, honest := free[0], free[1]
		for i := range 2 {
			ev := w.st.Tasks[tid].Submission.Entry
			if i > 0 {
				ev = w.evidenceOf(ally)
			}
			cid, err := w.challenge(ally, tid, ev)
			mustOK(c.t, err)
			pid := w.heard(cid)
			w.dismiss(pid)
		}
		if _, err := w.challenge(honest, tid, w.evidenceOf(honest)); err != nil {
			c.t.Fatalf("an honest challenge with new evidence, after an ally's two shams, is refused: %v", err)
		}
	})
}

// TestRedTeam7CasesRefileShieldsRepo is the same on a reset, whose record is the repository's: two silly resets of one
// step must not stop an honest reset of another.
func TestRedTeam7CasesRefileShieldsRepo(t *testing.T) {
	rt7Cases(t, func(c *vctx) {
		w := c.resetWorld(9, 0, 10*HourRounds)
		w.jurors("m00", "m01", "m02")
		w.govern(gov("small-trusted", map[string]any{"window": caseWindow}))
		w.posted()
		w.step(w.by["m05"], 'a')
		w.step(w.by["m06"], 'b')
		w.dismiss(w.reset(w.by["m07"], 1))
		again, err := w.propose(w.by["m07"], "repo.reset", "core@1", map[string]any{
			"evidence": []int64{w.evidenceOf(w.by["m07"])}})
		mustOK(c.t, err)
		w.dismiss(again)
		if _, err := w.propose(w.by["m03"], "repo.reset", "core@0", map[string]any{
			"evidence": []int64{w.evidenceOf(w.by["m03"])}}); err != nil {
			c.t.Fatalf("an honest reset of step 1, after two shams about step 2, is refused: %v", err)
		}
	})
}

// TestRedTeam7CasesFounderBench: the founder vouches the first members in, as every swarm starts, and people seat five
// of them. No juror may sit on the founder's case, so a removal of it is refused, whoever files it, as rules7.md says
// ("The bench can't sit on everyone"): the electorate doesn't decide it instead, since an offender could then pick its
// judges by tying jurors to itself. Unseatable names it, which the bridge warns of, and people seating jurors the founder
// didn't vouch for lets one open.
func TestRedTeam7CasesFounderBench(t *testing.T) {
	rt7Cases(t, func(c *vctx) {
		w := c.jurorWorld(8, designReview, func(g *Genesis) { g.Policy.Vouching = c.vouching() })
		for _, a := range w.m {
			mustOK(c.t, w.vouch(w.founder, a))
		}
		w.establish()
		w.jurors("m00", "m01", "m02", "m03", "m04")
		w.govern(gov("open-public", nil))
		w.posted()
		_, err := w.fileRemoval(w.by["m06"], w.founder.id)
		w.wantRefused(err, "would sit on 0 of the bench's 5 jurors")
		if got, want := w.st.Unseatable(), []string{w.principal(w.founder)}; !slices.Equal(got, want) {
			c.t.Fatalf("Unseatable: %v, want %v", got, want)
		}
		for i, id := range []string{"x0", "x1", "x2"} { // people seat members the founder didn't vouch for
			x := w.join(id)
			mustOK(c.t, w.admit(x, jurorKey(id), w.founder, jurorKey("root")))
			w.seatJuror(id, fmt.Sprintf("m%02d", i))
			if got := w.st.Unseatable(); (len(got) == 1) != (i == 0) { // one juror decides nothing, two do
				c.t.Fatalf("Unseatable with %d jurors the founder didn't vouch for: %v", i+1, got)
			}
		}
		if got := w.st.Unseatable(); got != nil {
			c.t.Fatalf("Unseatable with three jurors the founder didn't vouch for: %v", got)
		}
		w.post(w.by["m06"])
		w.removal(w.by["m06"], w.founder.id)
	})
}

// TestRedTeam7CasesOffenderTiesJurors: jurors people seat unvouched can be vouched for by the offender, which ties them
// to it. Its two vouches must leave its case three seats, which pass it without the electorate.
func TestRedTeam7CasesOffenderTiesJurors(t *testing.T) {
	rt7Cases(t, func(c *vctx) {
		w := c.jurorWorld(9, designReview, func(g *Genesis) { g.Policy.Vouching = c.vouching() })
		for _, id := range []string{"m05", "m06", "m07", "m08"} {
			mustOK(c.t, w.vouch(w.founder, w.by[id]))
		}
		w.establish()
		w.jurors("m00", "m01", "m02", "m03", "m04")
		w.govern(gov("open-public", nil))
		w.posted()
		for _, id := range []string{"m00", "m01"} {
			mustOK(c.t, w.vouch(w.by["m05"], w.by[id]))
		}
		w.wantRefused(w.vouch(w.by["m05"], w.by["m02"]), "no vouches left")
		pid := w.removal(w.by["m06"], "m05")
		w.wantCase(pid, adjJurors, ruleMajority, false, "m00", "m01")
		w.electorateIs(pid, "m02", "m03", "m04")
		w.cast(pid, "yes", w.voters(pid)...)
		w.tickTo(w.p(pid).MinRound)
		w.want(pid, "applied")
	})
}

// TestRedTeam7CasesOneAtATime: a filer opens a removal of each of a principal's agents. "At most one open case per type
// and subject" (OneAtATime), and a removal's subject is a principal, so the second must be refused.
func TestRedTeam7CasesOneAtATime(t *testing.T) {
	rt7Cases(t, func(c *vctx) {
		w := c.panelWorld(12, nil, designReview)
		w.joinUnder("x1", w.by["m05"])
		w.joinUnder("x2", w.by["m05"])
		draws := map[string]bool{}
		for _, id := range []string{"m05", "x1", "x2"} {
			if pid, err := w.fileRemoval(w.founder, id); err == nil {
				draws[pid] = true
			}
		}
		if len(draws) > 1 {
			c.t.Fatalf("%d removals of one principal are open at once, each to draw a panel of its own", len(draws))
		}
	})
}

// TestRedTeam7CasesResearchPurge: six of a research panel's seven are a faction's and the three jurors say no. Research
// decides two to one over all ten seats, so, as rules7.md says ("Research"), the six pass a removal over the jurors' no
// when the seventh abstains, and the seventh's no stops it.
func TestRedTeam7CasesResearchPurge(t *testing.T) {
	for seventh, status := range map[string]string{"abstain": "applied", "no": "rejected"} {
		t.Run("the seventh "+seventh, func(t *testing.T) {
			rt7Cases(t, func(c *vctx) {
				w := c.holdWorld(11, "research", nil, "m00", "m01", "m02")
				pid := w.removal(w.founder, "m10") // candidates m03 to m09, all drawn
				w.tickTo(w.schedule(pid))
				w.electorateIs(pid, "m00", "m01", "m02", "m03", "m04", "m05", "m06", "m07", "m08", "m09")
				w.cast(pid, "no", w.actors("m00", "m01", "m02")...)
				w.cast(pid, seventh, w.by["m03"])
				for _, a := range w.actors("m04", "m05", "m06", "m07", "m08", "m09") {
					if w.p(pid).Status == "open" {
						mustOK(c.t, w.vote(a, pid, "yes"))
					}
				}
				if w.p(pid).Status == "open" {
					w.tickTo(max(w.p(pid).MinRound, w.st.Round+1))
				}
				w.want(pid, status)
			})
		})
	}
}

// TestRedTeam7CasesHoldOutlastsExtension: two of open public's jurors are the faction's, two are absent. Agents pass a
// policy.set of extension_rounds, no part of a governance, before the case or while it is open. "The longest a hold
// lasts is the case's window plus the extension: 54 hours under open public."
func TestRedTeam7CasesHoldOutlastsExtension(t *testing.T) {
	for _, late := range []bool{false, true} {
		t.Run(fmt.Sprintf("set with the case open %v", late), func(t *testing.T) {
			rt7Cases(t, func(c *vctx) {
				w := c.jurorWorld(10, designReview)
				w.jurors("m00", "m01", "m02", "m03", "m04")
				w.govern(gov("open-public", nil))
				w.posted()
				for _, s := range []string{"m05", "m06"} { // m03 and m04 miss two cases and are absent
					w.dismissBy(w.removal(w.founder, s), "m00", "m01", "m02")
				}
				set := func() {
					w.pass(w.founder, "policy.set", fmt.Sprintf(`{"extension_rounds":%d}`, 10*WeekRounds))
				}
				if !late {
					set()
				}
				pid := w.removal(w.by["m08"], "m07")
				opened := w.st.Round
				mustOK(c.t, w.vote(w.by["m02"], pid, "no"))
				mustOK(c.t, w.vote(w.by["m00"], pid, "yes"))
				if late {
					set()
					w.want(pid, "open")
				}
				mustOK(c.t, w.vote(w.by["m01"], pid, "yes"))
				w.heldBy("m07", pid, w.st.Round)
				bound := opened + 57600 + DefaultExtension
				w.tickTo(bound)
				if w.st.held(w.principal(w.by["m07"])) {
					c.t.Fatalf("held %d rounds after the case opened, the most the design allows being %d; its case "+
						"closes %d rounds after it opened", w.st.Round-opened, bound-opened, w.p(pid).MaxRound-opened)
				}
			})
		})
	}
}

// dismissBy has the jurors named vote no on pid and closes it, dismissed.
func (w *pw) dismissBy(pid string, ids ...string) {
	w.t.Helper()
	w.cast(pid, "no", w.actors(ids...)...)
	w.tickTo(w.p(pid).MinRound)
	w.want(pid, "rejected")
}

// TestRedTeam7CasesHoldChain: one hostile juror of small trusted's three, the others silent, holds an honest member in
// case after case, since an unheard case counts as no filing. Each hold must end with its own case, within its window,
// and the member must work between them.
func TestRedTeam7CasesHoldChain(t *testing.T) {
	rt7Cases(t, func(c *vctx) {
		w := c.holdWorld(8, "small-trusted", map[string]any{"window": Window{Min: 200, Max: DayRounds}},
			"m00", "m01", "m02")
		pr := w.principal(w.by["m05"])
		for range 4 {
			pid := w.removal(w.by["m07"], "m05")
			opened := w.st.Round
			mustOK(c.t, w.vote(w.by["m00"], pid, "yes"))
			w.heldBy("m05", pid, opened)
			w.tickTo(opened + DayRounds - 1)
			if !w.st.held(pr) {
				c.t.Fatal("the hold lifted before its case closed")
			}
			w.tickTo(opened + DayRounds)
			w.want(pid, "rejected")
			w.noHolds()
			tid := w.newTask()
			mustOK(c.t, w.claimBy(w.by["m05"], tid))
			mustOK(c.t, w.apply(w.by["m05"], map[string]any{"oas": "task.release", "task": tid}, ""))
			if w.st.Filings != nil {
				c.t.Fatalf("an unheard case counted as a filing: %v", w.st.Filings)
			}
		}
	})
}

// TestRedTeam7CasesDocketPerFiler: a principal of four agents fills its own docket, three cases an agent. It must leave
// every honest filer's untouched.
func TestRedTeam7CasesDocketPerFiler(t *testing.T) {
	rt7Cases(t, func(c *vctx) {
		w := c.holdWorld(16, "small-trusted", nil, "m00", "m01", "m02")
		filers := []*actor{w.by["m03"]}
		for i := range 3 {
			filers = append(filers, w.joinUnder(fmt.Sprintf("y%d", i), w.by["m03"]))
		}
		opened, next := 0, 4
		for _, a := range filers {
			for range 4 {
				if _, err := w.fileRemoval(a, fmt.Sprintf("m%02d", next)); err == nil {
					opened, next = opened+1, next+1
				}
			}
			if n := w.st.openFilings(a.id); n > maxFilings {
				c.t.Fatalf("%s has %d cases open", a.id, n)
			}
		}
		c.t.Logf("one principal of four agents opened %d cases", opened)
		w.removal(w.founder, "m03")
	})
}

// TestRedTeam7CasesReplacedJurors: two of open public's five jurors are the faction's and say yes to a sham, and people
// replace honest jurors who said no while it is open, which strikes their seats with their votes. With one replaced the
// sham must still fail. With two it passes two to one, N staying three: the cost of replacing jurors under an open case.
func TestRedTeam7CasesReplacedJurors(t *testing.T) {
	for replaced, status := range map[int]string{1: "rejected", 2: "applied"} {
		t.Run(fmt.Sprintf("%d replaced", replaced), func(t *testing.T) {
			rt7Cases(t, func(c *vctx) {
				w := c.holdWorld(12, "open-public", nil, "m00", "m01", "m02", "m03", "m04")
				pid := w.removal(w.by["m08"], "m07")
				var seats []string
				for i := range replaced {
					seats = append(seats, w.openSigned(w.founder, "juror.seat",
						seatValue(fmt.Sprintf("m%02d", 9+i), fmt.Sprintf("m%02d", 2+i))))
				}
				w.cast(pid, "no", w.actors("m02", "m03")...)
				w.cast(pid, "yes", w.by["m00"])
				for _, s := range seats {
					w.castSigned(s, "yes", w.voters(s)...)
				}
				w.tickTo(w.p(seats[0]).MinRound)
				for _, s := range seats {
					w.want(s, "applied")
				}
				w.want(pid, "open")
				if n := len(w.p(pid).Electorate); n != 5-replaced {
					c.t.Fatalf("%d seats left, want %d", n, 5-replaced)
				}
				if all, closing := w.st.caseN(w.p(pid)); all < minBench || closing < minBench {
					c.t.Fatalf("N %d, at the close %d: below three", all, closing)
				}
				mustOK(c.t, w.vote(w.by["m04"], pid, "no"))
				if w.p(pid).Status == "open" {
					mustOK(c.t, w.vote(w.by["m01"], pid, "yes"))
				}
				if w.p(pid).Status == "open" {
					w.tickTo(w.st.Round + 1)
				}
				w.want(pid, status)
			})
		})
	}
}

// TestRedTeam7CasesPanelLeaver: a round's randomness is public before the host logs its tick, and a panel's candidates
// are the members left at the draw, so a candidate who leaves in between moves the draw. It must move it only as
// written, over the candidates left, and the test logs what a faction of 8 of 20 gains by picking which one of its own
// leaves: the share of draws that give it three of a panel's five seats.
func TestRedTeam7CasesPanelLeaver(t *testing.T) {
	rt7Cases(t, func(c *vctx) {
		w := c.panelWorld(14, nil, designReview)
		pid := w.removal(w.founder, "m13")
		round := w.schedule(pid)
		w.tickTo(round - 1)
		before, _ := w.expectDraw(pid, round, 1, 2, 3, 4, 5)
		cands := w.panelOf(pid).Candidates
		leaver := cands[slices.IndexFunc(cands, func(id string) bool { return !slices.Contains(before, id) })]
		w.leaveNow(w.by[leaver])
		after, _ := w.expectDraw(pid, round, 1, 2, 3, 4, 5)
		mustOK(c.t, w.tick(round))
		got := w.panelOf(pid).Drawn
		if !slices.Equal(got, after) || slices.Contains(got, leaver) {
			c.t.Fatalf("drawn %v once %s left, want %v", got, leaver, after)
		}
		if slices.Equal(before, after) {
			c.t.Fatal("the leave didn't move the draw, so the test shows nothing")
		}
	})
	draw := func(rnd [32]byte, left []string) (faction int) {
		left = slices.Clone(left)
		for k := 1; k <= 5; k++ {
			who := DrawPanelSeat(rnd, "member.remove/x", 7, k, left)
			left = slices.DeleteFunc(left, func(a string) bool { return a == who })
			if who[0] == 'f' {
				faction++
			}
		}
		return faction
	}
	var all []string
	for i := range 20 {
		all = append(all, fmt.Sprintf("%c%02d", "fh"[min(i/8, 1)], i))
	}
	const rounds = 4000
	plain, picked := 0, 0
	for i := range rounds {
		rnd := sha256.Sum256(fmt.Appendf(nil, "round %d", i))
		won := draw(rnd, all) >= 3
		if won {
			plain++
		}
		for k := 0; k < 8 && !won; k++ {
			won = draw(rnd, slices.Concat(all[:k], all[k+1:])) >= 3
		}
		if won {
			picked++
		}
	}
	t.Logf("a faction of 8 of 20 holds three of five seats in %.0f%% of draws, and in %.0f%% when it may have one of "+
		"its own leave once the round is public", 100*float64(plain)/rounds, 100*float64(picked)/rounds)
}

// TestRedTeam7CasesHeldRejoin: a held principal's accused agent leaves, and another joins under the principal. Every
// agent of it must stay held and go with the removal.
func TestRedTeam7CasesHeldRejoin(t *testing.T) {
	rt7Cases(t, func(c *vctx) {
		w := c.holdWorld(9, "small-trusted", nil, "m00", "m01", "m02")
		x := w.joinUnder("x1", w.by["m05"])
		pid := w.removal(w.founder, "m05")
		mustOK(c.t, w.vote(w.by["m00"], pid, "yes"))
		w.heldBy("m05", pid, w.st.Round)
		w.leaveNow(w.by["m05"])
		y := w.joinUnder("x2", x)
		tid := w.newTask()
		for _, a := range []*actor{x, y} {
			w.wantRefused(w.claimBy(a, tid), "held")
			_, err := w.fileRemoval(a, "m07")
			w.wantRefused(err, "held")
		}
		mustOK(c.t, w.vote(w.by["m01"], pid, "yes"))
		w.tickTo(max(w.p(pid).MinRound, w.st.Round+1))
		w.want(pid, "applied")
		for _, a := range []*actor{x, y} {
			if !w.st.Members[a.id].Removed {
				c.t.Fatalf("%s outlived its principal's removal", a.id)
			}
		}
	})
}

// TestRedTeam7CasesPanelGround: a host whose clock trails drand by a little over policy.review's delay_rounds, too
// little for FROZEN CLOCK, tells a member the randomness of the round a panel will be drawn at, since the round follows
// from the tick the host logs next and a case, unlike a submission, names no seen_round. The member signs removals until
// one's id draws a panel of its faction alone. No id may: the draw reads the case's subject and the entry that opened
// it, so every removal it signs for that entry draws the same panel. The host can still pick the entry, so the tick
// that fixes the draw names the case, which each member's bridge checks the tick's lateness by (TICKS LAG).
func TestRedTeam7CasesPanelGround(t *testing.T) {
	rt7Cases(t, func(c *vctx) {
		w := c.holdWorld(18, "research", nil, "m00", "m01", "m02")
		filer, before, index, ids := w.by["m04"], w.st, w.index, map[string]bool{}
		filed, hosted := *filer, *w.host
		var panel []string
		for try := range 5 {
			w.st, w.index, *filer, *w.host = before.Clone(), index, filed, hosted
			pid := w.open(filer, "member.remove", "m03", map[string]any{"rationale": fmt.Sprintf("because %d", try)})
			ids[pid] = true
			eff, err := w.tickEff(w.st.Round + 1)
			mustOK(c.t, err)
			if !slices.Equal(eff.Panels, []string{pid}) {
				c.t.Fatalf("the tick that fixed the draw names the cases %v, not %s", eff.Panels, pid)
			}
			w.tickTo(w.panelOf(pid).Round)
			if drawn := w.panelOf(pid).Drawn; try == 0 {
				panel = drawn
			} else if !slices.Equal(drawn, panel) {
				c.t.Fatalf("signed again, the case draws %v, not %v", drawn, panel)
			}
		}
		if len(ids) != 5 || len(panel) != 7 {
			c.t.Fatalf("%d ids and a panel of %d show nothing", len(ids), len(panel))
		}
	})
}
