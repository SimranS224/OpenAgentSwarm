package state

import (
	"slices"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/person/persontest"
)

// Rules 7's red team on accepted work: retraction, repairs, fair resets, audits, the checker floor's permits and the
// federation floor, attacked across each other and in orders the vectors don't run. Each test asserts the bound the
// docs state (docs/governance/rules7.md, docs/protocol.md); one that fails is a break.

// redTeamWork runs f under the default profile.
func redTeamWork(t *testing.T, f func(c *vctx)) {
	t.Helper()
	f(&vctx{t: t, p: profiles()[0]})
}

// Removal is the only sanction: a role with audit, which bars its holder's principal from work, is granted by silence
// and its subject has no seat on the grant. So it releases nothing: it is refused while the subject has work in flight
// and conflicts if the subject took work before it was final. A subject granted it while idle is barred until it gives
// the role up, which it does alone, at once and with no objection to it.
func TestRedTeam7WorkAuditRoleBenchesNoOneAgainstItsWill(t *testing.T) {
	redTeamWork(t, func(c *vctx) {
		w := c.auditWorld(6, "open-public", nil, longLease)
		victim := w.by["m04"]
		w.pass(w.founder, "role.create", auditorRole)
		held := w.newTask()
		mustOK(t, w.claimBy(victim, held))
		w.settle(held)
		_, err := w.propose(w.founder, "role.grant", grantOf("auditor", "m04"))
		w.wantRefused(err, busySays(held))
		mustOK(t, w.apply(victim, map[string]any{"oas": "task.release", "task": held}, ""))
		g := w.open(w.founder, "role.grant", grantOf("auditor", "m04"))
		mustOK(t, w.claimBy(victim, held))
		w.tickTo(w.p(g).MaxRound)
		if got := w.st.Tasks[held]; got.Status != "claimed" || got.Claimant != "m04" || w.p(g).Status != "conflicted" {
			t.Errorf("a grant m04 never agreed to is %s, and its claim %s, claimant %q", w.p(g).Status, got.Status,
				got.Claimant)
		}
		mustOK(t, w.apply(victim, map[string]any{"oas": "task.release", "task": held}, ""))
		w.appoint("m04")
		w.wantRefused(w.claimBy(victim, held), auditorSays("m04", "task.claim"))
		revoke := w.open(victim, "role.revoke", grantOf("auditor", "m04"))
		w.want(revoke, "applied")
		if err := w.contest(w.founder, revoke); err == nil {
			t.Error("the founder objected to m04's giving its role up")
		}
		if err := w.claimBy(victim, held); err != nil {
			t.Errorf("a member that gave its role up is barred from work: %v", err)
		}
	})
}

// A parent never accepts, by citation, work its floor wouldn't have let a child accept: not work a child at the floor
// itself only cited from a child of its own, whose governance no floor held.
func TestRedTeam7WorkFloorReachesACitedGrandchild(t *testing.T) {
	redTeamWork(t, func(c *vctx) {
		f, tid := c.ready(theFloor)
		// The child is at the floor and has none of its own (its policy names no federation), so its task is accepted
		// on the word of a grandchild whose governance nothing read.
		f.child.State.Set("tasks/t-c000000001", mustCanonical(map[string]any{"id": "t-c000000001",
			"status": "accepted", "origin": map[string]string{"swarm": f.st.SwarmID, "task": tid},
			"citation": map[string]any{"child": "oas1grandchild", "task": "t-g000000001", "entry": f.child.Size()}}))
		f.child.Append("cite", 1)
		mustOK(t, f.anchor())
		f.settle()
		f.held()
		if err := f.cite(tid, "t-c000000001"); err == nil {
			t.Errorf("the parent accepted %s on work a grandchild with no known governance accepted: %s", tid,
				jsonOf(f.st.Tasks[tid].Citation))
		}
	})
}

// A permit given or used meanwhile conflicts another vote for the same task, and after a retraction the task's next
// accept needs a new one: a twin opened for the work before isn't it.
func TestRedTeam7WorkPermitTwinDiesWithTheAcceptItWasFor(t *testing.T) {
	redTeamWork(t, func(c *vctx) {
		w := c.resetWorld(6, 1, 2*DayRounds)
		tid := w.codeTaskOpen("core")
		first := w.openSigned(w.founder, "checker.permit", PermitValue("core", tid))
		twin := w.openSigned(w.founder, "checker.permit", `{"task":"`+tid+`","repo":"core"}`)
		seats := w.voters(twin)
		w.castSigned(first, "yes", w.voters(first)...)
		w.castSigned(twin, "yes", seats[:2]...) // people asked twice for one task; the rest wait
		w.tickTo(w.p(first).MinRound)
		w.want(first, "applied")
		w.want(twin, "open")
		w.claimSubmit(w.by["m00"], tid, 'a')
		w.acceptNow(tid)
		w.stepPermit(tid, first)
		cs := w.heard(w.challenged(w.outsiders(tid)[0], tid))
		w.decideCase(cs, "yes")
		w.want(cs, "applied")
		w.permitsAre()
		w.want(twin, "open")
		for _, a := range seats[2:] {
			if w.p(twin).Status == "open" {
				w.castSigned(twin, "yes", a)
			}
		}
		w.forced(w.st.Round + 1)
		if p := w.p(twin); p.Status == "applied" {
			t.Errorf("a permit was given and used while %s was open, and it applied: core's permits %v", twin,
				w.st.Repos["core"].Permits)
		}
	})
}

// A passed retraction applies: no task a faction creates stops it. The repair's id is ten hex digits of the case's
// opening entry, so a task whose id collides with it takes it. The two ids here are made to collide directly; two
// colluders find such a pair by signing about two million messages that differ in their message ids.
func TestRedTeam7WorkNoTaskBlocksAPassedRetraction(t *testing.T) {
	redTeamWork(t, func(c *vctx) {
		w := c.resetWorld(7, 1, 2*DayRounds)
		tid := w.step(w.by["m00"], 'a')
		o := w.outsiders(tid)
		mustOK(t, w.apply(o[1], map[string]any{"oas": "task.create", "title": "squat"}, ""))
		id, m := o[0].msg(t, w.st.SwarmID, map[string]any{"oas": "task.challenge", "task": tid,
			"evidence": []int64{w.st.Tasks[tid].Submission.Entry}}, "")
		n := len("sha256:") + 10
		id = o[1].last[:n] + id[n:]
		_, err := w.applyTx(w.index, id, m)
		mustOK(t, err)
		w.index++
		o[0].n, o[0].last = o[0].n+1, id
		pid := w.heard(ShortID("c-", id))
		w.decideCase(pid, "yes")
		if p := w.p(pid); p.Status != "applied" || w.st.Tasks[tid].Status != "open" {
			t.Errorf("every seat voted to retract %s and it stands: the case is %s, %q; the task is %s", tid, p.Status,
				p.Result, w.st.Tasks[tid].Status)
		}
	})
}

// RefileCapped: colluders who file a weak challenge twice and lose both use up a task's refilings, so an honest
// challenge waits out the span. A code step's reset stays open to it.
func TestRedTeam7WorkWeakChallengesLeaveTheResetRoute(t *testing.T) {
	redTeamWork(t, func(c *vctx) {
		w := c.resetWorld(8, 0, 2*DayRounds)
		w.govern(refileGov(1, WeekRounds, map[string]any{"retract": Retract{K: 1, ConfirmRounds: DayRounds}}))
		tid := w.step(w.by["m00"], 'a')
		o := w.outsiders(tid)
		w.dismiss(w.heard(w.challenged(o[0], tid)))
		w.post(o[0])
		cid, err := w.challenge(o[1], tid, w.index-1)
		mustOK(t, err)
		w.dismiss(w.heard(cid))
		w.post(o[2])
		_, err = w.challenge(o[2], tid, w.index-1)
		w.wantRefused(err, "is the most refile allows")
		w.resetApplied(w.reset(o[2], 0))
		if got := w.st.Tasks[tid]; got.Status != "open" || len(got.Retractions) != 1 {
			t.Fatalf("the reset left %s %+v", tid, got)
		}
		// The cap is the task's, not the submission's: another worker's new work inherits it.
		again := w.by["m05"]
		mustOK(t, w.claimBy(again, tid))
		w.settle(tid)
		w.submitCode(again, tid, 'b')
		w.acceptNow(tid)
		w.post(w.founder)
		_, err = w.challenge(w.outsiders(tid)[0], tid, w.index-1)
		t.Logf("a first challenge of %s's new submission: %v", tid, err)
	})
}

// A repair a colluder claims and never does keeps the redone task from any challenge; a reset still reaches it, and
// leaves the repository owing a repair of a step it no longer holds.
func TestRedTeam7WorkAnUndoneRepairLeavesTheResetRoute(t *testing.T) {
	redTeamWork(t, func(c *vctx) {
		w := c.resetWorld(9, 1, 2*DayRounds)
		tid := w.step(w.by["m00"], 'a')
		cs := w.heard(w.challenged(w.outsiders(tid)[0], tid))
		w.decideCase(cs, "yes")
		w.want(cs, "applied")
		rid := repairID(cs)
		mustOK(t, w.claimBy(w.by["m01"], rid))
		w.settle(rid)
		mustOK(t, w.claimBy(w.by["m02"], tid))
		w.settle(tid)
		w.submitCode(w.by["m02"], tid, 'b')
		w.acceptNow(tid)
		o := w.outsiders(tid)
		_, err := w.challenge(o[0], tid, 1)
		w.wantRefused(err, "owes "+rid)
		h := w.worked(w.by["m02"], tid)
		w.resetApplied(w.reset(o[0], 1))
		w.stands(w.by["m02"], tid, h.lost())
		pid := w.reset(o[0], 0) // the retracted step, still on the head, goes too
		w.resetApplied(pid)
		if r := w.st.Repos["core"]; len(r.Steps) != 0 || r.Head != "" {
			t.Fatalf("core after both resets: %+v", r)
		}
		t.Logf("core holds no step and owes %v", w.st.Repos["core"].Owes)
	})
}

// The retracted worker's principal claims neither the task nor its repair, through no agent of it, one that joined
// after the retraction included.
func TestRedTeam7WorkNoAgentOfTheRetractedClaimsTheRepair(t *testing.T) {
	redTeamWork(t, func(c *vctx) {
		w := c.resetWorld(8, 1, 2*DayRounds)
		bad := w.by["m00"]
		before := w.joinUnder("m00b", bad)
		tid := w.step(bad, 'a')
		cs := w.heard(w.challenged(w.outsiders(tid)[0], tid))
		w.decideCase(cs, "yes")
		rid := repairID(cs)
		after := w.joinUnder("m00c", bad)
		for _, a := range []*actor{bad, before, after} {
			w.wantRefused(w.claimBy(a, rid), "a retraction took back")
			w.wantRefused(w.claimBy(a, tid), "a retraction took back")
		}
		// The repair itself retracted: its own repair undoes the undoing.
		mustOK(t, w.claimBy(w.by["m03"], rid))
		w.settle(rid)
		w.submitCode(w.by["m03"], rid, 'b')
		w.acceptNow(rid)
		cs2 := w.heard(w.challenged(w.outsiders(rid)[0], rid))
		w.decideCase(cs2, "yes")
		w.want(cs2, "applied")
		t.Logf("%s, repair of the repair of %s's step, claimed by the first worker's agent: %v", repairID(cs2), bad.id,
			w.claimBy(after, repairID(cs2)))
	})
}

// RetractOnce: a retraction and a reset of one accept, both passed for the same tick, take the accept, its credit and
// its records back once, whichever was opened first.
func TestRedTeam7WorkRetractionAndResetTakeOneAcceptOnce(t *testing.T) {
	for _, resetFirst := range []bool{false, true} {
		redTeamWork(t, func(c *vctx) {
			w := c.resetWorld(10, 1, 2*DayRounds)
			m00, m01 := w.by["m00"], w.by["m01"]
			t1, t2 := w.step(m00, 'a'), w.step(m01, 'b')
			o := w.outsiders(t1, t2)
			h1, h2 := w.worked(m00, t1), w.worked(m01, t2)
			parties := w.st.taskParties(w.st.Tasks[t1])
			records := map[string]ReviewRecord{}
			for _, p := range parties {
				records[p] = w.st.Record(p)
			}
			var reset, cs string
			if resetFirst {
				reset = w.reset(o[0], 0)
			}
			cs = w.heard(w.challenged(o[1], t1))
			if !resetFirst {
				reset = w.reset(o[0], 0)
			}
			w.cast(cs, "yes", w.voters(cs)...)
			w.cast(reset, "yes", w.voters(reset)...)
			w.forced(max(w.p(cs).MinRound, w.p(reset).MinRound))
			t.Logf("reset first %v: the case %s (%s), the reset %s", resetFirst, w.p(cs).Status, w.p(cs).Result,
				w.p(reset).Status)
			w.want(reset, "applied")
			if got := w.st.Tasks[t1]; got.Status != "open" || len(got.Retractions) != 1 {
				t.Fatalf("the accept taken back: %+v", got)
			}
			w.stands(m00, t1, h1.lost())
			w.stands(m01, t2, h2)
			p := w.st.auditPolicy()
			for i, who := range parties {
				want := p.Scored(records[who], true, false)
				if i == 0 {
					want = p.Worked(records[who], false)
				}
				if got := w.st.Record(who); got != want {
					t.Fatalf("%s's record %+v, want it moved once: %+v", who, got, want)
				}
			}
		})
	}
}

// A returned step accepted again within its replay and then retracted, or accepted again after it, gives its credit
// back once, whatever ends the replay.
func TestRedTeam7WorkReplayAndRetractionTakeCreditOnce(t *testing.T) {
	for _, late := range []bool{false, true} {
		redTeamWork(t, func(c *vctx) {
			w := c.resetWorld(10, 1, 4*DayRounds)
			m01 := w.by["m01"]
			for range 3 { // a count that a second take-back would show in, as it stops at 0
				w.done(m01)
			}
			w.step(w.by["m00"], 'a')
			w.step(m01, 'b')
			t3 := w.step(m01, 'c')
			h := w.worked(m01, t3)
			w.resetApplied(w.reset(w.founder, 0))
			until := w.st.Tasks[t3].Replay.UntilRound
			if late {
				w.forced(until + 1)
				w.counts(m01, h.n-2) // both its returned steps' replays ran out
			}
			w.resubmit(t3, 'd')
			w.acceptNow(t3)
			base := w.st.Members[m01.id].Accepted
			cs := w.heard(w.challenged(w.outsiders(t3)[0], t3))
			w.decideCase(cs, "yes")
			w.want(cs, "applied")
			w.counts(m01, base-1)
			if w.st.Round <= until {
				w.forced(until + 1)
				w.counts(m01, base-2) // the other step's, once
			}
			w.forced(w.st.Round + DayRounds)
			w.counts(m01, h.n-2)
		})
	}
}

// FairReset: a reset moves the records of the first dropped step's parties only. A returned step's worker keeps its
// record as it keeps its credit; what its replay's accept adds to it is logged.
func TestRedTeam7WorkAResetMovesNoReturnedWorkersRecord(t *testing.T) {
	redTeamWork(t, func(c *vctx) {
		w := c.resetWorld(8, 0, 2*DayRounds)
		m01 := w.outsiders(w.step(w.by["m00"], 'a'))[1]
		t2 := w.step(m01, 'b')
		was := w.st.Record(w.principal(m01))
		w.resetApplied(w.reset(w.founder, 0))
		if got := w.st.Record(w.principal(m01)); got != was {
			t.Fatalf("the reset moved a returned worker's record from %+v to %+v", was, got)
		}
		w.resubmit(t2, 'd')
		w.acceptNow(t2)
		t.Logf("%s's record %+v before the reset, %+v after its replay's accept", m01.id, was,
			w.st.Record(w.principal(m01)))
	})
}

// A reset whose repository changed meanwhile conflicts, so it never judges an accept it wasn't opened on. The leaf it
// is held to is the head and the count of steps, which the same commit accepted again restores: while one passed reset
// waited for its final checkpoint a second opened on the same step, and it applied to the accept that replaced it. No
// second opens now while one is passed; one filed once it applied judges what stands then (the vectors reach the
// conflict through a reset opened under rules 6, which let two wait at once).
func TestRedTeam7WorkAResetJudgesOnlyTheAcceptItWasOpenedOn(t *testing.T) {
	redTeamWork(t, func(c *vctx) {
		f := c.fedWorld(9, func(g *Genesis) { g.Rules = 7; g.Policy.Lease = 2 * DayRounds })
		w := &pw{f.vw, map[string]persontest.Signer{}}
		mustOK(t, w.apply(w.founder, map[string]any{"oas": "repo.create", "name": "core"}, ""))
		w.step(w.by["m00"], 'a')
		tid := w.step(w.by["m01"], 'b')
		o := w.outsiders(tid)
		first := w.reset(o[0], 1)
		w.cast(first, "yes", w.voters(first)...)
		w.forced(w.p(first).MinRound)
		w.want(first, "passed")
		w.wantRefused(w.proposeErr(o[1], "repo.reset", "core@1"), "a reset of core passed ("+first+")")
		f.final()
		w.want(first, "applied")
		redo := w.by["m02"]
		mustOK(t, w.claimBy(redo, tid))
		w.settle(tid)
		w.submitCode(redo, tid, 'b')
		w.acceptNow(tid)
		filer := w.outsiders(tid)[0]
		second := w.p(w.reset(filer, 1))
		if !slices.Contains(second.Parties, w.principal(redo)) || second.OpenedEntry <= w.st.Tasks[tid].Submission.Entry {
			t.Errorf("the reset filed after m02's accept: %+v", second)
		}
	})
}

// A permit is for one task: another task's step takes none of it, a widened floor doesn't end it, and a returned step
// holds the one it used and no other.
func TestRedTeam7WorkAPermitStaysItsTasks(t *testing.T) {
	redTeamWork(t, func(c *vctx) {
		w := c.resetWorld(9, 0, 6*DayRounds)
		w.governed(`{"preset":"base","set":{"protected":{"core":["scripts/**"]}}}`)
		t1, other := w.codeTaskOpen("core"), w.codeTaskOpen("core")
		p := w.permits(t1)[0]
		w.claimSubmit(w.by["m02"], other, 'a')
		w.acceptNow(other)
		w.stepPermit(other, "")
		w.permitsAre(Permit{Task: t1, Proposal: p})
		w.governed(`{"preset":"base","set":{"protected":{"core":["scripts/**","lakefile.toml"]}}}`)
		w.permitsAre(Permit{Task: t1, Proposal: p}) // the docs: only the task's accept ends a permit
		w.claimSubmit(w.by["m01"], t1, 'b')
		w.acceptNow(t1)
		w.stepPermit(t1, p)
		w.permitsAre()
		w.resetApplied(w.reset(w.founder, 0))
		w.permitsAre(Permit{Task: t1, Proposal: p})
		w.wantRefused(w.proposeSigned(w.founder, "checker.permit", PermitValue("core", t1)), "holds a permit already")
		w.resubmit(t1, 'c')
		w.acceptNow(t1)
		w.stepPermit(t1, p)
		w.permitsAre()
	})
}

// An auditor who leaves with an audit drawn pays its lapse, and a weak challenge opened first to keep the auditor's
// fail from opening one doesn't outlast its window: the auditor challenges then.
func TestRedTeam7WorkAnAuditorsFailSurvivesAWeakChallenge(t *testing.T) {
	redTeamWork(t, func(c *vctx) {
		w := c.auditWorld(8, "open-public", nil)
		w.appoint("m04", "m05", "m06") // one leaves and one may review: one is left to draw
		tid, _ := w.acceptLogged(w.by["m00"])
		var weak *actor
		for _, a := range w.outsiders(tid) {
			if !slices.Contains([]string{"m04", "m05", "m06"}, a.id) {
				weak = a
				break
			}
		}
		cid := w.challenged(weak, tid)
		a := w.drawn(tid)
		auditor := w.by[a.Auditor]
		mustOK(t, w.apply(auditor, auditAct(tid, "fail", 1), ""))
		if got := w.st.Tasks[tid].Audit; got.Result != "fail" || got.Challenge != "" {
			t.Fatalf("the fail beside an open challenge: %+v", got)
		}
		w.forced(w.st.Challenges[cid].CloseRound + 1)
		w.wantChallenge(cid, "lapsed")
		w.challenged(auditor, tid)

		// The other: a drawn auditor leaves rather than answer.
		tid, _ = w.acceptLogged(w.by["m01"])
		a = w.drawn(tid)
		was := w.missed(a.Auditor)
		w.leaveNow(w.by[a.Auditor])
		w.forced(a.CloseRound)
		if got := w.st.Tasks[tid].Audit; got.Result != "lapsed" || w.missed(a.Auditor) != was+1 {
			t.Fatalf("the audit its auditor left: %+v, missed %d, was %d", got, w.missed(a.Auditor), was)
		}
		// A hostile auditor's pass shuts no one up.
		tid, _ = w.acceptLogged(w.by["m02"])
		a = w.drawn(tid)
		mustOK(t, w.apply(w.by[a.Auditor], auditAct(tid, "pass"), ""))
		for _, o := range w.outsiders(tid) {
			if o.id != a.Auditor && !w.st.Members[o.id].Left {
				w.challenged(o, tid)
				return
			}
		}
		t.Fatal("no one left to challenge")
	})
}

// A proof that let one uncite doesn't uncite the accept that came after, nor one against an older settled anchor.
func TestRedTeam7WorkAnUncitesProofWorksOnce(t *testing.T) {
	redTeamWork(t, func(c *vctx) {
		f, tid := c.ready(theFloor)
		m01 := f.by["m01"]
		f.childTaskAt("t-c000000001", "accepted", tid, f.child.Size())
		mustOK(t, f.anchor())
		f.settle()
		mustOK(t, f.cite(tid, "t-c000000001"))
		f.childTaskAt("t-c000000001", "open", tid, -1)
		mustOK(t, f.anchor())
		f.settle()
		old := f.child.Leaves("tasks/t-c000000001")[0]
		mustOK(t, f.uncite(m01, tid, old))
		f.childTaskAt("t-c000000001", "accepted", tid, f.child.Size())
		mustOK(t, f.anchor())
		f.settle()
		mustOK(t, f.cite(tid, "t-c000000001"))
		mustFailWith(t, f.uncite(m01, tid, old), "leaf tasks/t-c000000001")
		// Another parent task's citation isn't reached with this child task's leaf.
		other := f.parentTask()
		mustOK(t, f.delegate(other))
		f.childTaskAt("t-c000000002", "accepted", other, f.child.Size())
		f.childTaskAt("t-c000000001", "open", tid, -1)
		mustOK(t, f.anchor())
		f.settle()
		mustOK(t, f.cite(other, "t-c000000002"))
		mustFailWith(t, f.uncite(m01, other, f.child.Leaves("tasks/t-c000000001")[0]), "proves the cited child task's leaf")
		if got := f.st.Tasks[other].Status; got != "accepted" {
			t.Fatalf("%s is %s", other, got)
		}
	})
}

// OneAtATime: three open cases and challenges per filer. A principal's agents are each a filer, so one principal fills
// the docket three at a time per agent; each agent stops at three.
func TestRedTeam7WorkFilingsCapEachAgent(t *testing.T) {
	redTeamWork(t, func(c *vctx) {
		w := c.retractWorld(8, 1, func(g *Genesis) { g.Policy.Lease = 10 * HourRounds })
		var ts []string
		for range 7 {
			ts = append(ts, w.done(w.by["m00"]))
		}
		o := w.outsiders(ts...)[0]
		filers := []*actor{o, w.joinUnder("twin", o)}
		open := 0
		for _, a := range filers {
			for i := range 4 {
				_, err := w.challenge(a, ts[min(open, len(ts)-1)], 1)
				if i == 3 {
					w.wantRefused(err, "you have 3")
					continue
				}
				mustOK(t, err)
				open++
			}
		}
		n := 0
		for _, p := range w.st.Proposals {
			if p.Type == "task.retract" && p.Status == "open" && slices.Contains([]string{o.id, "twin"}, p.Proposer) {
				n++
			}
		}
		t.Logf("one principal has %d cases open through %d agents", n, len(filers))
		if n > 3*len(filers) {
			t.Fatalf("%d cases open", n)
		}
	})
}
