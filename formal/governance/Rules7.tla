------------------------------- MODULE Rules7 -------------------------------
(* Rules 7's governance as docs/governance/rules7.md designs it: cases (member.remove, task.retract from a challenge
   and its confirmations, repo.reset), the adjudicator a preset names (the electorate, a drawn panel, the jurors, or a
   panel and the jurors), parties and ties left out, the hold, absent jurors, the bench's floor of three and the
   fallback to the electorate, the refiling cap, retraction and the fair reset, and the bench and governance changed
   only by people. A faction acts at will; everyone else acts rightly or not at all. The state is one record, s, and
   each rule an operator on it, so a counterexample reads as a log. README.md maps them to the design. *)
EXTENDS Integers, FiniteSets, Sequences, TLC

CONSTANTS
    Preset,         \* "small", "open" or "research": every knob (Preset0 below)
    Scenario,       \* who is who, what may be filed and what people may do (Sc below)
    Weapon,         \* "none", or a knob capture.md measured as a weapon (Knobs below)
    PreFixBench,    \* as written: a jurors case left with fewer than three seats by its parties and ties opens with
                    \* the base's seats (the electorate, two-thirds, no hold); fixed, it keeps the jurors it has with N
                    \* never below three, and a case its seats couldn't pass is refused
    PreFixJurorHold, \* as written: a removal of a juror holds it like any member; fixed, it holds no one
    Prompt,         \* the jurors in Sc.answer vote on every case they sit on before its max_round
    ActBy,          \* principals act only before this round (the answering jurors' votes excepted)
    Horizon,        \* the clock ticks up to this round
    MaxActs,        \* bound on principals' entries
    MaxJump         \* a tick moves the round on by 1 to MaxJump

None == "none"
Min2(a, b) == IF a <= b THEN a ELSE b
Max2(a, b) == IF a >= b THEN a ELSE b

\* Windows in rounds, the design's scaled down: a case's window, the late-quorum extension, a challenge's
\* confirm_rounds, a returned step's replay_rounds, and refile.rounds (longer than any run here).
MinW == 1
MaxW == 3
Ext == 2
ConfirmW == 2
Replay == 2
RefileSpan == 100

T(w, r) == [w |-> w, r |-> r]

\* The scenarios. jurors: the bench people seated; members: the other principals; faction: who acts at will; answer:
\* honest principals who answer (with Prompt, on every case they sit on, before its max_round); absent: honest jurors
\* whose streak is already 2; dormant: honest members left out of an electorate's N at max_round unless they vote;
\* vouch: <<voucher, vouchee>>; tasks: each accepted task's worker and accepting reviewer, bad when its worker is the
\* faction's; steps: the repository's accepted steps in order; kinds: what may be filed; people: what people may sign
\* (once each run); leaves: jurors that may leave; cases: the case slots.
Sc ==
  CASE Scenario = "small" ->
         [jurors |-> {"j1", "j2", "j3"}, members |-> {"m1", "m2", "m3"}, faction |-> {"m1", "m2"},
          answer |-> {"j1", "j2", "j3"}, absent |-> {}, dormant |-> {"m3"}, vouch |-> {<<"j2", "m1">>},
          tasks |-> ("t1" :> T("m1", "m2")) @@ ("t2" :> T("m3", "m2")), steps |-> <<"t1", "t2">>,
          kinds |-> {"remove"}, people |-> {}, leaves |-> {}, cases |-> {"c1", "c2"}]
    [] Scenario = "small-work" ->      \* the same swarm, its work challenged and reset
         [jurors |-> {"j1", "j2", "j3"}, members |-> {"m1", "m2", "m3"}, faction |-> {"m1", "m2"},
          answer |-> {"j1", "j2", "j3"}, absent |-> {}, dormant |-> {"m3"}, vouch |-> {<<"j2", "m1">>},
          tasks |-> ("t1" :> T("m1", "m2")) @@ ("t2" :> T("m3", "m2")), steps |-> <<"t1", "t2">>,
          kinds |-> {"retract", "reset"}, people |-> {}, leaves |-> {}, cases |-> {"c1", "c2"}]
    [] Scenario = "small-juror" ->      \* a juror of the faction: the one who holds falsely
         [jurors |-> {"j1", "j2", "j3"}, members |-> {"m1", "m2", "m3"}, faction |-> {"m1", "j1"},
          answer |-> {"j2", "j3"}, absent |-> {}, dormant |-> {}, vouch |-> {},
          tasks |-> ("t1" :> T("m1", "m2")) @@ ("t2" :> T("m3", "m2")), steps |-> <<"t1", "t2">>,
          kinds |-> {"remove"}, people |-> {}, leaves |-> {}, cases |-> {"c1", "c2", "c3"}]
    [] Scenario = "small-over" ->       \* two of three jurors the faction's
         [jurors |-> {"j1", "j2", "j3"}, members |-> {"m1", "m2", "m3"}, faction |-> {"m1", "j1", "j2"},
          answer |-> {"j3"}, absent |-> {}, dormant |-> {}, vouch |-> {},
          tasks |-> ("t1" :> T("m1", "m2")) @@ ("t2" :> T("m3", "m2")), steps |-> <<"t1", "t2">>,
          kinds |-> {"remove"}, people |-> {}, leaves |-> {}, cases |-> {"c1"}]
    [] Scenario = "small-leave" ->      \* a juror leaves: the bench falls below three
         [jurors |-> {"j1", "j2", "j3"}, members |-> {"m1", "m2", "m3"}, faction |-> {"m1"},
          answer |-> {"j1", "j2", "j3"}, absent |-> {}, dormant |-> {}, vouch |-> {},
          tasks |-> ("t1" :> T("m1", "m2")) @@ ("t2" :> T("m3", "m2")), steps |-> <<"t1", "t2">>,
          kinds |-> {"remove"}, people |-> {}, leaves |-> {"j3"}, cases |-> {"c1"}]
    [] Scenario = "open" ->
         [jurors |-> {"j1", "j2", "j3", "j4", "j5"}, members |-> {"m1", "m2", "m3"},
          faction |-> {"m1", "m2", "j5"},
          answer |-> {"j1", "j2", "j3", "j4"}, absent |-> {}, dormant |-> {},
          vouch |-> {<<"j2", "m1">>, <<"m1", "m2">>},
          tasks |-> ("t1" :> T("m1", "m2")) @@ ("t2" :> T("m3", "m2")), steps |-> <<"t1", "t2">>,
          kinds |-> {"remove"}, people |-> {}, leaves |-> {}, cases |-> {"c1", "c2"}]
    [] Scenario = "open-work" ->       \* the same swarm, its work challenged and reset; t2 the honest m4 accepted
         [jurors |-> {"j1", "j2", "j3", "j4", "j5"}, members |-> {"m1", "m2", "m3", "m4"},
          faction |-> {"m1", "m2", "j5"},
          answer |-> {"j1", "j2", "j3", "j4"}, absent |-> {}, dormant |-> {},
          vouch |-> {<<"j2", "m1">>, <<"m1", "m2">>},
          tasks |-> ("t1" :> T("m1", "m2")) @@ ("t2" :> T("m3", "m4")), steps |-> <<"t1", "t2">>,
          kinds |-> {"retract", "reset"}, people |-> {}, leaves |-> {}, cases |-> {"c1", "c2"}]
    [] Scenario = "open-away" ->        \* two jurors absent, one the faction's: TwoAwayNoStall
         [jurors |-> {"j1", "j2", "j3", "j4", "j5"}, members |-> {"m1", "m2", "m3"}, faction |-> {"m1", "m2", "j3"},
          answer |-> {"j1", "j2"}, absent |-> {"j4", "j5"}, dormant |-> {}, vouch |-> {},
          tasks |-> ("t1" :> T("m1", "m2")) @@ ("t2" :> T("m3", "m2")), steps |-> <<"t1", "t2">>,
          kinds |-> {"remove"}, people |-> {}, leaves |-> {}, cases |-> {"c1", "c2"}]
    [] Scenario = "open-over" ->        \* three of five jurors the faction's
         [jurors |-> {"j1", "j2", "j3", "j4", "j5"}, members |-> {"m1", "m2", "m3"},
          faction |-> {"m1", "j3", "j4", "j5"},
          answer |-> {"j1", "j2"}, absent |-> {}, dormant |-> {}, vouch |-> {},
          tasks |-> ("t1" :> T("m1", "m2")) @@ ("t2" :> T("m3", "m2")), steps |-> <<"t1", "t2">>,
          kinds |-> {"remove"}, people |-> {}, leaves |-> {}, cases |-> {"c1"}]
    [] Scenario = "open-absent" ->      \* two of five jurors the faction's and two honest ones absent
         [jurors |-> {"j1", "j2", "j3", "j4", "j5"}, members |-> {"m1", "m2", "m3"}, faction |-> {"m1", "j4", "j5"},
          answer |-> {"j3"}, absent |-> {"j1", "j2"}, dormant |-> {}, vouch |-> {},
          tasks |-> ("t1" :> T("m1", "m2")) @@ ("t2" :> T("m3", "m2")), steps |-> <<"t1", "t2">>,
          kinds |-> {"remove"}, people |-> {}, leaves |-> {}, cases |-> {"c1"}]
    [] Scenario = "open-hold" ->        \* two of five jurors the faction's, every honest juror answering, six acts
         [jurors |-> {"j1", "j2", "j3", "j4", "j5"}, members |-> {"m1", "m3"}, faction |-> {"m1", "j4", "j5"},
          answer |-> {"j1", "j2", "j3"}, absent |-> {}, dormant |-> {}, vouch |-> {},
          tasks |-> ("t1" :> T("m1", "m3")) @@ ("t2" :> T("m3", "m1")), steps |-> <<"t1", "t2">>,
          kinds |-> {"remove"}, people |-> {}, leaves |-> {}, cases |-> {"c1", "c2"}]
    [] Scenario = "open-bench" ->       \* people seat, unseat and set the governance while a case is open
         [jurors |-> {"j1", "j2", "j3", "j4", "j5"}, members |-> {"m1", "m2", "m3"}, faction |-> {"m1"},
          answer |-> {"j1", "j2", "j3", "j4", "j5"}, absent |-> {}, dormant |-> {}, vouch |-> {},
          tasks |-> ("t1" :> T("m1", "m2")) @@ ("t2" :> T("m3", "m2")), steps |-> <<"t1", "t2">>,
          kinds |-> {"remove"}, people |-> {"seat", "unseat", "gov"}, leaves |-> {"j5"}, cases |-> {"c1"}]
    [] Scenario = "research" ->
         [jurors |-> {"j1", "j2", "j3"}, members |-> {"m1", "m2", "m3", "m4"}, faction |-> {"m1", "m2"},
          answer |-> {"j1", "j2", "j3"}, absent |-> {}, dormant |-> {}, vouch |-> {<<"m4", "m1">>},
          tasks |-> ("t1" :> T("m1", "m2")) @@ ("t2" :> T("m3", "m4")), steps |-> <<"t1", "t2">>,
          kinds |-> {"remove"}, people |-> {}, leaves |-> {}, cases |-> {"c1", "c2"}]
    [] Scenario = "research-work" ->   \* the same swarm with a fifth member, its work challenged (k is 3)
         [jurors |-> {"j1", "j2", "j3"}, members |-> {"m1", "m2", "m3", "m4", "m5"}, faction |-> {"m1", "m2"},
          answer |-> {"j1", "j2", "j3"}, absent |-> {}, dormant |-> {}, vouch |-> {<<"m4", "m1">>},
          tasks |-> ("t1" :> T("m1", "m2")) @@ ("t2" :> T("m3", "m4")), steps |-> <<"t1", "t2">>,
          kinds |-> {"retract"}, people |-> {}, leaves |-> {}, cases |-> {"c1", "c2"}]
    [] Scenario = "research-refile" ->  \* no bench, a panel of members who answer, the faction refiling one case
         [jurors |-> {}, members |-> {"m1", "m2", "m3", "m4"}, faction |-> {"m1", "m2"},
          answer |-> {"m3", "m4"}, absent |-> {}, dormant |-> {}, vouch |-> {},
          tasks |-> ("t1" :> T("m1", "m2")) @@ ("t2" :> T("m3", "m4")), steps |-> <<"t1", "t2">>,
          kinds |-> {"remove"}, people |-> {}, leaves |-> {}, cases |-> {"c1", "c2", "c3"}]

P == Sc.jurors \cup Sc.members
Fac == Sc.faction
Cs == Sc.cases
Ts == DOMAIN Sc.tasks
Worker(t) == Sc.tasks[t].w
Reviewer(t) == Sc.tasks[t].r
Bad(t) == Worker(t) \in Fac
StepAt(t) == CHOOSE i \in 1..Len(Sc.steps) : Sc.steps[i] = t
Dropped(t) == {Sc.steps[i] : i \in StepAt(t)..Len(Sc.steps)}
Choices == {"yes", "no", "abstain"}
\* What the faction votes: anything, but in open-hold, whose six acts are for holding jurors, only yes.
FVotes == IF Scenario = "open-hold" THEN {"yes"} ELSE Choices

\* The presets' knobs (the design's table; research's panel of 7 scaled to 2 here, README.md says why), and the base.
Preset0 ==
  CASE Preset = "small" ->
         [adj |-> "jurors", rule |-> "majority", hold |-> 1, recusal |-> FALSE, k |-> 1, refile |-> 1, panel |-> 0]
    [] Preset = "open" ->
         [adj |-> "jurors", rule |-> "majority", hold |-> 2, recusal |-> TRUE, k |-> 2, refile |-> 1, panel |-> 0]
    [] Preset = "research" ->
         [adj |-> "panel+jurors", rule |-> "two-thirds", hold |-> 2, recusal |-> TRUE, k |-> 3, refile |-> 1,
          panel |-> 2]
BaseKnobs == [adj |-> "electorate", rule |-> "two-thirds", hold |-> 0, recusal |-> FALSE, k |-> 0, refile |-> -1,
              panel |-> 0]

\* Weapons, each a fixed rule broken: "hold-any-seat", a hold counting any seat's yes; "retract-direct", k principals
\* retracting a task without a case; "panel-alone", a drawn panel deciding alone with no refiling cap.
Knobs == IF Weapon = "panel-alone" THEN [Preset0 EXCEPT !.adj = "panel", !.hold = 0, !.refile = -1] ELSE Preset0

\* What a constitutional governance.set the scenario lets people sign changes: the hold and recusal.
AltKnobs == [Knobs EXCEPT !.hold = IF Knobs.hold = 1 THEN 2 ELSE 1, !.recusal = ~Knobs.recusal]

VARIABLES s, acts
vars == <<s, acts>>

NoDec == [how |-> "", n |-> 0, yes |-> 0, no |-> 0, out |-> 0, jyes |-> 0]
NoCase == [st |-> "none", type |-> "", subj |-> None, filer |-> None, parties |-> {}, ties |-> {}, seats |-> {},
           seats0 |-> {}, jur |-> {}, votes |-> [p \in P |-> None], min |-> 0, max |-> 0, qr |-> 0, rule |-> "",
           hold |-> 0, k |-> 0, recusal |-> FALSE, adj |-> "", oe |-> 0, acc |-> 0, behind |-> 0, trig |-> {},
           everHeld |-> FALSE, refiling |-> FALSE, jsubj |-> FALSE, filers |-> {}, dec |-> NoDec]
NoCh == [st |-> "none", by |-> None, conf |-> {}, close |-> 0]
NoTask == [st |-> "accepted", credit |-> 1, acc |-> 1, undone |-> 0, owes |-> FALSE, until |-> 0]
FilKeys == ({"remove"} \X P) \cup ({"retract", "reset"} \X Ts)
\* The refiling cap's records: a type and subject's last dismissal and its refilings since (NoFil), and the same of each
\* principal that filed one, over its own.
NoRec == [dism |-> 0, refiles |-> 0]
NoFil == [dism |-> 0, refiles |-> 0, by |-> [p \in P |-> NoRec]]

-----------------------------------------------------------------------------
(* The state's view. *)

Current(t, p) == p \notin t.removed /\ p \notin t.left
IsHeld(t, p) == t.held[p] # None
SubjPrin(c) == IF c.type = "remove" THEN c.subj ELSE Worker(c.subj)
Key(c) == <<c.type, c.subj>>
Opened(c) == c.st # "none"
IsOpen(c) == c.st = "open"
Closed(c) == c.st \in {"applied", "dismissed", "unheard", "conflicted"}
Bench(c) == c.adj \in {"jurors", "panel+jurors"}

\* The parties: the subject's principal, the filer's, a retraction's confirmers', and for a retraction or a reset the
\* worker and accepting reviewer of the work at issue.
Parties(type, subj, filer, conf) ==
    CASE type = "remove" -> {subj, filer}
      [] type = "retract" -> {filer, Worker(subj), Reviewer(subj)} \cup conf
      [] type = "reset" -> {filer, Worker(subj), Reviewer(subj)}

\* Ties: principals linked to q by a vouch, either way.
Ties(q) == {v \in P : <<v, q>> \in Sc.vouch \/ <<q, v>> \in Sc.vouch}
VouchedFor(j, q) == <<j, q>> \in Sc.vouch

\* The electorate: the principals that aren't jurors, current and not held (every principal here is a vouched voter
\* with tenure). Jurors vote on proposals that aren't cases, so they don't sit in an electorate's case.
Electorate(t) == {p \in P : Current(t, p) /\ ~IsHeld(t, p) /\ p \notin t.bench}

\* The bench's seats on a case: every juror but the parties, one that vouched for the subject's principal, and with
\* recusal the ties; none held.
JurorSeats(t, k, pa, q) ==
    {j \in t.bench : Current(t, j) /\ ~IsHeld(t, j) /\ j \notin pa /\ ~VouchedFor(j, q) /\
                     (k.recusal => j \notin Ties(q))}

Seating(adj, seats, jur, k, panel) ==
    [adj |-> adj, seats |-> seats, jur |-> jur, rule |-> k.rule, hold |-> k.hold, recusal |-> k.recusal]

\* The seats a case may open with: one, or one per panel draw (the draw is the adversary's, as TLC tries them all).
SeatOptions(t, type, subj, filer, conf) ==
    LET k == t.pol
        pa == Parties(type, subj, filer, conf)
        q == IF type = "remove" THEN subj ELSE Worker(subj)
        js == JurorSeats(t, k, pa, q)
        base == Seating("electorate", Electorate(t) \ pa, {}, BaseKnobs, {})
        short == k.adj \in {"jurors", "panel+jurors"} /\ Cardinality(t.bench) < 3
        few == k.adj \in {"jurors", "panel+jurors"} /\ Cardinality(js) < 3
        cand == {p \in Electorate(t) \ pa : k.recusal => p \notin Ties(q)}
        n == Min2(k.panel, Cardinality(cand))
        draws == {x \in SUBSET cand : Cardinality(x) = n}
    IN IF k.adj = "electorate" \/ short \/ (few /\ PreFixBench) THEN {base}
       ELSE IF k.adj = "jurors" THEN {Seating("jurors", js, js, k, {})}
       ELSE IF k.adj = "panel" THEN {Seating("panel", d, {}, k, d) : d \in draws}
       ELSE {Seating("panel+jurors", d \cup js, js, k, d) : d \in draws}

\* Quorum: the smallest q with 4q² ≥ 9n, capped at a bare majority.
Quorum(n) == IF n = 0 THEN 1 ELSE Min2(CHOOSE q \in 1..n + 1 : 4 * q * q >= 9 * n /\ 4 * (q - 1) * (q - 1) < 9 * n,
                                      n \div 2 + 1)
Passes(rule, y, no, n) == n > 0 /\ y >= Quorum(n) /\ IF rule = "majority" THEN y > no ELSE 3 * y >= n /\ y >= 2 * no

Absent(t, p) == p \in t.bench /\ t.streak[p] >= 2

\* The tally: a held seat's vote is set aside and the seat leaves N.
Aside(t, c) == {p \in c.seats : IsHeld(t, p)}
Cnt(t, c) == c.seats \ Aside(t, c)
Votes(t, c, v) == Cardinality({p \in Cnt(t, c) : c.votes[p] = v})
Out(t, c) == {p \in Cnt(t, c) : c.votes[p] = None}
\* N before max_round: the seats not set aside; with the fix a bench's is never below three.
NBefore(t, c) == IF Bench(c) /\ ~PreFixBench THEN Max2(3, Cardinality(Cnt(t, c))) ELSE Cardinality(Cnt(t, c))
\* N at max_round: the votes cast and the seats that didn't vote, less absent jurors and dormant members; a bench's
\* never below three while it has three seats (with the fix, ever).
NMax(t, c) ==
    LET n == Votes(t, c, "yes") + Votes(t, c, "no") + Votes(t, c, "abstain") +
             Cardinality({p \in Out(t, c) : ~Absent(t, p) /\ p \notin Sc.dormant})
    IN IF Bench(c) /\ (~PreFixBench \/ Cardinality(c.seats) >= 3) THEN Max2(3, n) ELSE n

\* The decision now, if any: early from min_round, else on the votes cast at max_round; unheard if no side reached Q(N)
\* then.
Decide(t, c) ==
    LET y == Votes(t, c, "yes") no == Votes(t, c, "no") o == Cardinality(Out(t, c))
        nb == NBefore(t, c) nm == NMax(t, c)
        jy == Cardinality({p \in Cnt(t, c) \cap c.jur : c.votes[p] = "yes"})
        D(r, how, n, out) == [r |-> r, d |-> [how |-> how, n |-> n, yes |-> y, no |-> no, out |-> out, jyes |-> jy]]
    IN IF t.round >= c.min /\ Passes(c.rule, y, no + o, nb) THEN D("applied", "early", nb, o)
       ELSE IF t.round >= c.min /\ ~Passes(c.rule, y + o, no, nb) THEN D("dismissed", "early", nb, o)
       ELSE IF t.round >= c.max
            THEN IF Passes(c.rule, y, no, nm) THEN D("applied", "max", nm, 0)
                 ELSE IF y < Quorum(nm) /\ no < Quorum(nm) THEN D("unheard", "max", nm, 0)
                 ELSE D("dismissed", "max", nm, 0)
       ELSE [r |-> "", d |-> NoDec]

SetC(t, id, c) == [t EXCEPT !.cases[id] = c]

\* strike: a removed, departed or unseated principal leaves every open case's seats, and its votes with it.
Strike(t, gone) ==
    [t EXCEPT !.cases = [id \in Cs |->
        LET c == t.cases[id]
        IN IF IsOpen(c) THEN [c EXCEPT !.seats = @ \ gone, !.votes = [p \in P |-> IF p \in gone THEN None ELSE @[p]]]
           ELSE c]]

Unseat(t, j) == Strike([t EXCEPT !.bench = @ \ {j}], {j})

\* A task's accept undone: reopened, its credit taken back, its accept overturned for its worker and reviewer.
Undo(t, task, repair) ==
    [t EXCEPT !.tasks[task] = [@ EXCEPT !.st = "open", !.credit = 0, !.undone = @ + 1, !.owes = repair],
              !.moved = @ \cup {<<Worker(task), task>>, <<Reviewer(task), task>>}]

\* A case that passed: its effect, or conflicted if what it is about changed while it was open.
Effect(t, id) ==
    LET c == t.cases[id] task == c.subj
    IN CASE c.type = "remove" ->
              IF ~Current(t, c.subj) THEN SetC(t, id, [c EXCEPT !.st = "conflicted"])
              ELSE LET t2 == Strike([t EXCEPT !.removed = @ \cup {c.subj}, !.bench = @ \ {c.subj}], {c.subj})
                   IN SetC(t2, id, [t2.cases[id] EXCEPT !.st = "applied"])
         [] c.type = "retract" ->
              IF t.tasks[task].st # "accepted" \/ t.tasks[task].acc # c.acc
              THEN SetC(t, id, [c EXCEPT !.st = "conflicted"])
              ELSE SetC(Undo(t, task, TRUE), id, [c EXCEPT !.st = "applied"])
         [] c.type = "reset" ->
              IF t.tasks[task].st # "accepted" \/ t.tasks[task].acc # c.acc
              THEN SetC(t, id, [c EXCEPT !.st = "conflicted"])
              ELSE LET t2 == Undo(t, task, FALSE)
                       later == {x \in Dropped(task) \ {task} : t2.tasks[x].st = "accepted"}
                       t3 == [t2 EXCEPT !.tasks = [x \in Ts |->
                                 IF x \in later THEN [@[x] EXCEPT !.st = "rebase", !.until = t.round + Replay]
                                 ELSE @[x]]]
                   IN SetC(t3, id, [c EXCEPT !.st = "applied"])

\* A dismissal (a type and subject's, or a filer's own) within refile.rounds.
InSpan(t, rec) == rec.dism > 0 /\ t.round < rec.dism + RefileSpan

\* A case closing: the decision's ghost, each juror seat that didn't vote missing it, its hold lifting, a dismissal
\* recorded for the refiling cap, then its effect if it passed.
CloseCase(t, id) ==
    LET c == t.cases[id] d == Decide(t, c)
    IN IF d.r = "" THEN t
       ELSE LET miss == {j \in c.jur \cap c.seats : c.votes[j] = None}
                t1 == [t EXCEPT !.streak = [p \in P |-> IF p \in miss THEN Min2(2, @[p] + 1) ELSE @[p]],
                                !.held = [p \in P |-> IF @[p] = id THEN None ELSE @[p]],
                                \* the refilings in the span count on past a refiling's own dismissal
                                !.fil = IF d.r = "dismissed"
                                        THEN [@ EXCEPT ![Key(c)] =
                                                [dism |-> t.round, refiles |-> IF InSpan(t, @) THEN @.refiles ELSE 0,
                                                 by |-> [p \in P |-> IF p \notin c.filers THEN @.by[p]
                                                                     ELSE [dism |-> t.round,
                                                                           refiles |-> IF InSpan(t, @.by[p])
                                                                                       THEN @.by[p].refiles ELSE 0]]]]
                                        ELSE @,
                                !.cases[id].dec = d.d]
            IN IF d.r = "applied" THEN Effect(t1, id) ELSE SetC(t1, id, [t1.cases[id] EXCEPT !.st = d.r])

\* The open cases in the order they opened (oe, the cases opened before and this one), each closed before the next
\* is decided.
RECURSIVE CloseList(_, _)
CloseList(t, ids) ==
    IF ids = {} THEN t
    ELSE LET id == CHOOSE i \in ids : \A j \in ids : t.cases[i].oe <= t.cases[j].oe
         IN CloseList(CloseCase(t, id), ids \ {id})
Close(t) == CloseList(t, {id \in Cs : IsOpen(t.cases[id])})

\* What every entry ends with: the open cases decided.
Post(t) == Close(t)

\* The refiling cap: a case of a type and subject dismissed within refile.rounds opens only while the refilings since
\* are below refile.max (no cap with -1). While a bench decides alone, only the filers' own dismissals and refilings
\* count; elsewhere everyone's do.
Refiling(t, key) == InSpan(t, t.fil[key])
ByFiler(t) == t.pol.adj = "jurors" /\ Cardinality(t.bench) >= 3
CapOK(t, key, filers) ==
    \/ ~Refiling(t, key) \/ t.pol.refile < 0
    \/ IF ByFiler(t) THEN \A p \in filers : ~InSpan(t, t.fil[key].by[p]) \/ t.fil[key].by[p].refiles < t.pol.refile
       ELSE t.fil[key].refiles < t.pol.refile

\* At most three open cases and challenges per filer.
Load(t, p) == Cardinality({id \in Cs : IsOpen(t.cases[id]) /\ t.cases[id].filer = p}) +
              Cardinality({x \in Ts : t.ch[x].st = "open" /\ t.ch[x].by = p})
OpenOf(t, type, subj) == \E id \in Cs : IsOpen(t.cases[id]) /\ t.cases[id].type = type /\
                                        (type = "reset" \/ t.cases[id].subj = subj)

\* A case opening in slot id, with the seats seat gives it.
OpenCase(t, id, type, subj, filer, conf, seat) ==
    LET key == <<type, subj>>
        filers == {filer} \cup conf
        c == [NoCase EXCEPT !.st = "open", !.type = type, !.subj = subj, !.filer = filer,
                            !.parties = Parties(type, subj, filer, conf),
                            !.ties = IF seat.recusal THEN Ties(IF type = "remove" THEN subj ELSE Worker(subj)) ELSE {},
                            !.seats = seat.seats, !.seats0 = seat.seats, !.jur = seat.jur, !.adj = seat.adj,
                            !.rule = seat.rule, !.hold = seat.hold, !.recusal = seat.recusal, !.k = t.pol.k,
                            !.min = t.round + MinW, !.max = t.round + MaxW,
                            !.oe = Cardinality({i \in Cs : Opened(t.cases[i])}) + 1,
                            !.acc = IF type = "remove" THEN 0 ELSE t.tasks[subj].acc,
                            !.behind = IF type = "retract" THEN Cardinality(filers) ELSE 0, !.filers = filers,
                            !.refiling = Refiling(t, key), !.jsubj = type = "remove" /\ subj \in t.bench]
    IN [t EXCEPT !.cases[id] = c,
                 !.fil[key] = IF ~Refiling(t, key) THEN @
                              ELSE [@ EXCEPT !.refiles = @ + 1,
                                             !.by = [p \in P |-> IF p \in filers /\ InSpan(t, @[p])
                                                                 THEN [@[p] EXCEPT !.refiles = @ + 1] ELSE @[p]]]]

\* With the fix, a case opens only if its seats could pass it, all voting yes.
CanPass(seat) == PreFixBench \/ LET n == Cardinality(seat.seats)
                               IN Passes(seat.rule, n, 0,
                                         IF seat.adj \in {"jurors", "panel+jurors"} THEN Max2(3, n) ELSE n)

Right(c) == IF c.type = "remove" THEN IF c.subj \in Fac THEN "yes" ELSE "no"
            ELSE IF Bad(c.subj) THEN "yes" ELSE "no"

-----------------------------------------------------------------------------
(* Actions. *)

May(p) == Current(s, p) /\ ~IsHeld(s, p) /\ s.round < ActBy /\ acts < MaxActs
Do(t) == s' = Post(t) /\ acts' = acts + 1
\* Case slots fill in order (they are interchangeable, so trying each would only repeat states).
SlotOrder == SelectSeq(<<"c1", "c2", "c3">>, LAMBDA x : x \in Cs)
FreeSlots(t) == {SlotOrder[i] : i \in {j \in 1..Len(SlotOrder) : t.cases[SlotOrder[j]].st = "none" /\
                                       \A k \in 1..j - 1 : t.cases[SlotOrder[k]].st # "none"}}
Free == FreeSlots(s)

\* member.remove or repo.reset: an honest principal files only against the faction or its bad work, the faction
\* against anyone. A member files a removal (a lead), a juror may too; only a member files a reset.
File(id, p, type, subj) ==
    LET key == <<type, subj>>
    IN /\ May(p) /\ id \in Free /\ type \in Sc.kinds \ {"retract"}
       /\ IF type = "remove" THEN subj \in P /\ subj # p /\ Current(s, subj) /\ (p \notin Fac => subj \in Fac)
          ELSE p \notin s.bench /\ subj \in Ts /\ s.tasks[subj].st = "accepted" /\ (p \notin Fac => Bad(subj))
       /\ ~OpenOf(s, type, subj) /\ Load(s, p) < 3 /\ CapOK(s, key, {p})
       /\ \E seat \in SeatOptions(s, type, subj, p, {}) : CanPass(seat) /\ Do(OpenCase(s, id, type, subj, p, {}, seat))

\* A filing the cap refuses: logged, it changes nothing but marks that it was refused.
Refused(p, subj) ==
    /\ May(p) /\ "remove" \in Sc.kinds /\ subj \in P /\ subj # p /\ Current(s, subj) /\ (p \notin Fac => subj \in Fac)
    /\ ~OpenOf(s, "remove", subj) /\ ~CapOK(s, <<"remove", subj>>, {p}) /\ ~s.refused
    /\ Do([s EXCEPT !.refused = TRUE])

\* k principals behind a challenge: a task.retract case opens (with the weapon, the task is retracted at once).
Heard(t, task, by, conf) ==
    IF Weapon = "retract-direct"
    THEN {Undo([t EXCEPT !.ch[task].st = "heard", !.direct = @ \cup {task}], task, TRUE)}
    ELSE {OpenCase([t EXCEPT !.ch[task].st = "heard"], id, "retract", task, by, conf, seat) :
              id \in FreeSlots(t),
              seat \in {x \in SeatOptions(t, "retract", task, by, conf) : CanPass(x)}}

\* Who may challenge or confirm: a current member, not held, not a juror, not a party to the task.
MayBack(p, task) == May(p) /\ p \notin s.bench /\ p \notin {Worker(task), Reviewer(task)} /\ (p \notin Fac => Bad(task))

Challenge(p, task) ==
    /\ s.pol.k > 0 /\ "retract" \in Sc.kinds /\ MayBack(p, task)
    /\ s.tasks[task].st = "accepted" /\ ~s.tasks[task].owes /\ s.ch[task].st \notin {"open"}
    /\ ~OpenOf(s, "retract", task) /\ Load(s, p) < 3 /\ CapOK(s, <<"retract", task>>, {p})
    /\ LET t == [s EXCEPT !.ch[task] = [st |-> "open", by |-> p, conf |-> {}, close |-> s.round + ConfirmW]]
       IN IF s.pol.k = 1 THEN \E t2 \in Heard(t, task, p, {}) : Do(t2) ELSE Do(t)

Confirm(p, task) ==
    LET c == s.ch[task]
        t == [s EXCEPT !.ch[task].conf = @ \cup {p}]
    IN /\ MayBack(p, task) /\ c.st = "open" /\ p # c.by /\ p \notin c.conf /\ CapOK(s, <<"retract", task>>, {p})
       /\ IF Cardinality({c.by} \cup c.conf \cup {p}) >= s.pol.k
          THEN /\ ~OpenOf(s, "retract", task) /\ CapOK(s, <<"retract", task>>, {c.by, p} \cup c.conf)
               /\ \E t2 \in Heard(t, task, c.by, c.conf \cup {p}) : Do(t2)
          ELSE Do(t)

\* vote.cast on a case, with the late-quorum extension, and the hold: once hold jurors on a removal say yes, its
\* subject is held (with the weapon, any seat's yes counts); with the fix, never a juror.
VoteEff(id, p, v) ==
    LET c == s.cases[id]
        c2 == [c EXCEPT !.votes[p] = v]
        t == [s EXCEPT !.cases[id] = c2, !.streak[p] = IF p \in s.bench THEN 0 ELSE @]
        y == Votes(t, c2, "yes")
        reached == c.qr = 0 /\ y >= Quorum(NBefore(t, c2))
        c3 == IF reached THEN [c2 EXCEPT !.qr = s.round, !.max = Max2(@, s.round + Ext)] ELSE c2
        counts == IF Weapon = "hold-any-seat" THEN Cnt(t, c3) ELSE Cnt(t, c3) \cap c3.jur
        ys == {x \in counts : c3.votes[x] = "yes"}
        holds == c3.type = "remove" /\ c3.hold > 0 /\ Current(t, c3.subj) /\ ~IsHeld(t, c3.subj) /\
                 (PreFixJurorHold \/ ~c3.jsubj) /\ Cardinality(ys) >= c3.hold
        t2 == SetC(t, id, IF holds THEN [c3 EXCEPT !.trig = ys, !.everHeld = TRUE] ELSE c3)
    IN IF holds THEN [t2 EXCEPT !.held[c3.subj] = id] ELSE t2

\* The faction votes any way, changes its vote or never votes; an honest principal votes rightly once, or never.
Vote(id, p, v) ==
    LET c == s.cases[id]
    IN /\ IsOpen(c) /\ p \in c.seats /\ Current(s, p) /\ ~IsHeld(s, p) /\ c.votes[p] # v
       /\ IF p \in Fac THEN May(p) /\ v \in FVotes
          ELSE v = Right(c) /\ c.votes[p] = None /\ (p \in Sc.answer \/ (s.round < ActBy /\ acts < MaxActs))
       /\ s' = Post(VoteEff(id, p, v))
       /\ acts' = IF p \in Sc.answer \ Fac THEN acts ELSE acts + 1

\* A returned step resubmitted by its worker and accepted again: it keeps its credit and earns no second one.
Resubmit(task) ==
    /\ May(Worker(task)) /\ Worker(task) \notin s.bench /\ s.tasks[task].st = "rebase"
    /\ Do([s EXCEPT !.tasks[task] = [@ EXCEPT !.st = "accepted", !.acc = @ + 1, !.undone = 0, !.until = 0]])

\* A juror leaves (it is unseated by leaving).
Leave(j) ==
    /\ j \in Sc.leaves /\ j \in s.bench /\ May(j)
    /\ Do(Unseat([s EXCEPT !.left = @ \cup {j}], j))

\* People's constitutional acts, each signed once at most: juror.seat (an honest current member, not held, holding no
\* returned step; with replaces, a juror unseated in the same change), juror.unseat, and governance.set.
People(t) == [t EXCEPT !.people = @ + 1]
SeatJuror(m, r) ==
    /\ "seat" \in Sc.people /\ s.people = 0 /\ s.round < ActBy
    /\ m \in P \ Fac /\ Current(s, m) /\ m \notin s.bench /\ ~IsHeld(s, m)
    /\ ~\E x \in Ts : Worker(x) = m /\ s.tasks[x].st = "rebase"
    /\ r \in s.bench \cup {None}
    /\ s' = Post(People(LET t == [s EXCEPT !.bench = @ \cup {m}, !.streak[m] = 0]
                        IN IF r = None THEN t ELSE Unseat(t, r)))
    /\ UNCHANGED acts
UnseatJuror(j) ==
    /\ "unseat" \in Sc.people /\ s.people = 0 /\ s.round < ActBy /\ j \in s.bench
    /\ s' = Post(People(Unseat(s, j))) /\ UNCHANGED acts
SetGovernance ==
    /\ "gov" \in Sc.people /\ s.pol = Knobs /\ s.round < ActBy
    /\ s' = Post(People([s EXCEPT !.pol = AltKnobs])) /\ UNCHANGED acts

\* With Prompt, the clock doesn't reach a case's max_round while an answering juror sitting on it hasn't voted.
Waiting(t) == {t.cases[id].max : id \in {i \in Cs : IsOpen(t.cases[i]) /\
                 \E j \in Sc.answer \ Fac : j \in t.cases[i].seats /\ t.cases[i].votes[j] = None /\
                                            Current(t, j) /\ ~IsHeld(t, j)}}
PromptOK(t, r) == ~Prompt \/ \A m \in Waiting(t) : r < m

NeedsTick(t) == \/ \E id \in Cs : IsOpen(t.cases[id])
                \/ \E x \in Ts : t.ch[x].st = "open" \/ (t.tasks[x].st = "rebase" /\ t.tasks[x].credit = 1)

\* clock.tick: challenges past their window lapse, returned steps past replay_rounds lose their credit, then the open
\* cases are decided.
Tick(r) ==
    /\ r > s.round /\ r <= Min2(s.round + MaxJump, Horizon) /\ (NeedsTick(s) \/ s.round < ActBy) /\ PromptOK(s, r)
    /\ LET t == [s EXCEPT !.round = r,
                          !.ch = [x \in Ts |-> IF @[x].st = "open" /\ r >= @[x].close THEN [@[x] EXCEPT !.st = "lapsed"]
                                               ELSE @[x]],
                          !.tasks = [x \in Ts |-> IF @[x].st = "rebase" /\ r >= @[x].until
                                                  THEN [@[x] EXCEPT !.credit = 0]
                                                  ELSE @[x]]]
       IN s' = Post(t)
    /\ UNCHANGED acts

Init ==
    /\ acts = 0
    /\ s = [round |-> 1, bench |-> IF Weapon = "panel-alone" THEN {} ELSE Sc.jurors,
            removed |-> {}, left |-> {}, held |-> [p \in P |-> None], cases |-> [id \in Cs |-> NoCase],
            ch |-> [x \in Ts |-> NoCh], tasks |-> [x \in Ts |-> NoTask],
            fil |-> [key \in FilKeys |-> NoFil],
            streak |-> [p \in P |-> IF p \in Sc.absent THEN 2 ELSE 0], pol |-> Knobs, people |-> 0,
            refused |-> FALSE, moved |-> {}, direct |-> {}]

Next ==
    \/ \E id \in Cs, p \in P, type \in {"remove", "reset"}, subj \in P \cup Ts : File(id, p, type, subj)
    \/ \E p, q \in P : Refused(p, q)
    \/ \E p \in P, x \in Ts : Challenge(p, x) \/ Confirm(p, x)
    \/ \E id \in Cs, p \in P, v \in Choices : Vote(id, p, v)
    \/ \E x \in Ts : Resubmit(x)
    \/ \E j \in P : Leave(j) \/ UnseatJuror(j)
    \/ \E m \in P, r \in P \cup {None} : SeatJuror(m, r)
    \/ SetGovernance
    \/ \E r \in 1..Horizon : Tick(r)

\* The clock ticks while something waits; with Prompt, the answering principals vote. Each is weak fairness,
\* WF_vars(A) == []<>~ENABLED <<A>>_vars \/ []<><<A>>_vars, with ENABLED written out as a state predicate:
\* TickEnabled holds iff some Tick(r) is (PromptOK is weakest at the next round), AnswerFor(j) iff j's vote is. TLC's
\* own ENABLED re-evaluates a whole entry for each, which made its liveness checker crawl.
TickEnabled == s.round < Horizon /\ (NeedsTick(s) \/ s.round < ActBy) /\ PromptOK(s, s.round + 1)
AnswerFor(j) == \E id \in Cs : LET c == s.cases[id] IN
    IsOpen(c) /\ j \in c.seats /\ c.votes[j] = None /\ Current(s, j) /\ ~IsHeld(s, j)
AnswerVote(j) == \E id \in Cs : Vote(id, j, Right(s.cases[id]))
Fairness == /\ []<>~TickEnabled \/ []<><<\E r \in 1..Horizon : Tick(r)>>_vars
            /\ IF Prompt THEN \A j \in Sc.answer \ Fac : []<>~AnswerFor(j) \/ []<><<AnswerVote(j)>>_vars ELSE TRUE
Spec == Init /\ [][Next]_vars /\ Fairness

-----------------------------------------------------------------------------
(* The design's invariants (docs/governance/rules7.md, "Invariants for the TLA+ model"), by its numbers. *)

\* 1. The parties never decide: no seat is a party's, and every vote held is a seat's.
PartiesNeverDecide == \A id \in Cs : LET c == s.cases[id] IN
    Opened(c) => c.seats0 \cap c.parties = {} /\ \A p \in P : c.votes[p] # None => p \in c.seats0

\* 2. No juror sits on a case whose subject's principal it vouched for; with recusal no seat is a tie.
JurorNotForVouchee == \A id \in Cs : LET c == s.cases[id] IN
    Opened(c) => /\ \A j \in c.jur : ~VouchedFor(j, SubjPrin(c))
                 /\ c.recusal => c.seats0 \cap Ties(SubjPrin(c)) = {}

\* 3. A principal is held only by an open removal of it whose hold jurors' yes votes reached its hold, and every such
\* removal holds it (with the fix, every such removal of a member that wasn't a juror when it opened).
HoldByJurorsOnly ==
    /\ \A p \in P : IsHeld(s, p) =>
           LET c == s.cases[s.held[p]]
           IN IsOpen(c) /\ c.type = "remove" /\ c.subj = p /\ c.hold > 0 /\ c.trig \subseteq c.jur /\
              Cardinality(c.trig) >= c.hold
    /\ \A id \in Cs : LET c == s.cases[id] IN
           (IsOpen(c) /\ c.type = "remove" /\ c.hold > 0 /\ (PreFixJurorHold \/ ~c.jsubj) /\
            Cardinality({j \in Cnt(s, c) \cap c.jur : c.votes[j] = "yes"}) >= c.hold) => s.held[c.subj] = id

\* 4. A hold lasts no longer than its case's window, extension included.
HoldBounded == \A p \in P : IsHeld(s, p) => IsOpen(s.cases[s.held[p]]) /\ s.round <= s.cases[s.held[p]].max

\* 5. A held principal's entries don't apply (checked on each step, HeldInert below).

\* 6, 7, 8, 9, 10: each step's (below).

\* 11. A case applies only if its rule holds over its seats as N then was, and a bench case's N is never below three.
RuleRight == \A id \in Cs : LET c == s.cases[id] d == c.dec IN
    /\ Closed(c) /\ d.how # "" => /\ Bench(c) => d.n >= 3
                                  /\ c.st = "applied" => Passes(c.rule, d.yes, d.no + d.out, d.n)
                                  /\ c.st \in {"dismissed", "unheard"} => ~Passes(c.rule, d.yes, d.no + d.out, d.n)
    /\ Opened(c) => c.rule = IF c.adj = "electorate" THEN "two-thirds" ELSE Knobs.rule

\* 12. After a dismissal of its own, a principal files at most refile.max more cases of that type and subject within
\* refile.rounds (1 in every preset); where a panel decides, everyone together does. No principal files its own removal.
RefileCapped ==
    /\ \A key \in FilKeys : (\A p \in P : s.fil[key].by[p].refiles <= 1) /\
                             (Knobs.adj # "jurors" => s.fil[key].refiles <= 1)
    /\ \A id \in Cs : s.cases[id].type = "remove" => s.cases[id].filer # s.cases[id].subj

\* 13. One open case per type and subject (a reset's subject is the repository), one open challenge per task, and at
\* most three open cases and challenges per filer.
OneAtATime ==
    /\ \A id, jd \in Cs : id # jd /\ IsOpen(s.cases[id]) /\ IsOpen(s.cases[jd]) /\
                          s.cases[id].type = s.cases[jd].type => s.cases[id].type # "reset" /\
                                                                  s.cases[id].subj # s.cases[jd].subj
    /\ \A p \in P : Load(s, p) <= 3

\* 14. An accept is undone at most once: a retraction and a reset never both apply to it.
RetractOnce == \A x \in Ts : s.tasks[x].undone <= 1

\* 15. A reset moves the records of the parties of the step it judges only, and a returned step keeps its credit until
\* it is accepted again or replay_rounds pass.
FairReset ==
    /\ \A m \in s.moved : m[1] \in {Worker(m[2]), Reviewer(m[2])} /\ s.tasks[m[2]].undone >= 1
    /\ \A x \in Ts : s.tasks[x].st = "rebase" /\ s.round < s.tasks[x].until => s.tasks[x].credit = 1

\* k principals stand behind every retraction case: k − 1 never open one.
RetractNeedsK == \A id \in Cs : LET c == s.cases[id] IN Opened(c) /\ c.type = "retract" => c.behind >= c.k

\* The only sanction is removal: a principal is restricted only while held by an open removal of it, or removed.
OnlySanction == \A p \in P : IsHeld(s, p) => s.cases[s.held[p]].type = "remove" /\ IsOpen(s.cases[s.held[p]])

\* A juror never holds a returned step (the work juror.seat refuses).
JurorNoClaim == \A x \in Ts : s.tasks[x].st = "rebase" => Worker(x) \notin s.bench

\* 19. With a bench of five, three jurors' yes apply a removal whatever the other two do, and two of three answering
\* jurors' yes apply it at max_round once the other two are absent.
TwoAwayNoStall == \A id \in Cs : LET c == s.cases[id] d == c.dec IN
    (Closed(c) /\ c.type = "remove" /\ c.adj = "jurors" /\ Cardinality(c.seats0) = 5) =>
        /\ d.jyes >= 3 => c.st \in {"applied", "conflicted"}
        /\ (d.how = "max" /\ d.n = 3 /\ d.yes = 2 /\ d.no <= 1) => c.st \in {"applied", "conflicted"}

Safety == PartiesNeverDecide /\ JurorNotForVouchee /\ HoldByJurorsOnly /\ HoldBounded /\ RuleRight /\
          RefileCapped /\ OneAtATime /\ RetractOnce /\ FairReset /\ RetractNeedsK /\ OnlySanction /\ JurorNoClaim /\
          TwoAwayNoStall

\* What a faction gets: an honest principal removed (purge), a removal of its own dismissed (shield), an honest
\* worker's good work retracted or reset.
NoPurge == s.removed \subseteq Fac
NoShield == \A id \in Cs : LET c == s.cases[id] IN c.type = "remove" /\ c.subj \in Fac => c.st # "dismissed"
NoRetractGood == \A x \in Ts : ~Bad(x) => s.tasks[x].undone = 0
Capture == NoPurge /\ NoShield /\ NoRetractGood

-----------------------------------------------------------------------------
(* Each step's properties. *)

AppliedNow(id) == IsOpen(s.cases[id]) /\ s'.cases[id].st = "applied"

\* 5. A held principal files, challenges, confirms, votes and resubmits nothing while held.
HeldInert == [][\A p \in P : IsHeld(s, p) /\ IsHeld(s', p) =>
    /\ \A id \in Cs : s'.cases[id].votes[p] \in {s.cases[id].votes[p], None}
    /\ \A id \in Cs : s.cases[id].st = "none" /\ s'.cases[id].st # "none" /\ s'.cases[id].type # "retract" =>
                          s'.cases[id].filer # p
    /\ \A x \in Ts : /\ s'.ch[x].st = "open" /\ s.ch[x].st # "open" => s'.ch[x].by # p
                     /\ p \notin s'.ch[x].conf \ s.ch[x].conf
                     /\ Worker(x) = p => s'.tasks[x].acc = s.tasks[x].acc]_vars

\* 6. A task leaves accepted only in a step that applies a passed task.retract or repo.reset case about it.
RetractOnlyByCase == [][\A x \in Ts : s.tasks[x].st = "accepted" /\ s'.tasks[x].st # "accepted" =>
    \E id \in Cs : AppliedNow(id) /\ ((s.cases[id].type = "retract" /\ s.cases[id].subj = x) \/
                                     (s.cases[id].type = "reset" /\ x \in Dropped(s.cases[id].subj)))]_vars

\* 7. A principal is removed only in a step that applies a member.remove of it.
RemovalOnlySanction == [][\A p \in s'.removed \ s.removed :
    \E id \in Cs : AppliedNow(id) /\ s.cases[id].type = "remove" /\ s.cases[id].subj = p]_vars

\* 8. The bench changes only by a people-signed juror.seat or juror.unseat, or as a juror leaves or is removed.
BenchByPeople == [][s'.bench # s.bench =>
    \/ s'.people = s.people + 1
    \/ s'.bench \subseteq s.bench /\ s.bench \ s'.bench \subseteq (s'.removed \cup s'.left)]_vars

\* 9. The governance changes only by a people-signed governance.set; open cases keep what they opened under.
GovernanceByPeople == [][/\ s'.pol # s.pol => s'.people = s.people + 1
                         /\ \A id \in Cs : IsOpen(s.cases[id]) /\ IsOpen(s'.cases[id]) =>
                               /\ s'.cases[id].rule = s.cases[id].rule /\ s'.cases[id].hold = s.cases[id].hold
                               /\ s'.cases[id].seats0 = s.cases[id].seats0]_vars

\* 10. Jurors do no work: no challenge, confirmation or resubmission is by a principal on the bench.
JurorsDoNoWork == [][\A x \in Ts :
    /\ s'.ch[x].st = "open" /\ s.ch[x].st # "open" => s'.ch[x].by \notin s.bench
    /\ s'.ch[x].conf \ s.ch[x].conf \subseteq P \ s.bench
    /\ s'.tasks[x].acc # s.tasks[x].acc => Worker(x) \notin s.bench]_vars

\* A decided case stays decided.
Settled == [][\A id \in Cs : Closed(s.cases[id]) => s'.cases[id].st = s.cases[id].st]_vars

Steps == HeldInert /\ RetractOnlyByCase /\ RemovalOnlySanction /\ BenchByPeople /\ GovernanceByPeople /\
         JurorsDoNoWork /\ Settled

-----------------------------------------------------------------------------
(* Liveness. Every behavior is finite (principals act MaxActs times before ActBy, the answering jurors once a case,
   ticks stop at Horizon), so under weak fairness for ticks (and, with Prompt, for the answering jurors' votes) a
   behavior ends where neither is enabled. Each property below is its temporal form checked there. *)

AnswerEnabled == \E j \in Sc.answer \ Fac : AnswerFor(j)
Idle == ~TickEnabled /\ (Prompt => ~AnswerEnabled)

\* 16. Every case closes.
CaseCloses == Idle => \A id \in Cs : ~IsOpen(s.cases[id])
\* 17. Every hold lifts.
HoldLifts == Idle => \A p \in P : ~IsHeld(s, p)
\* 18. Every challenge is heard or lapses.
ChallengeSettles == Idle => \A x \in Ts : s.ch[x].st # "open"
\* With honest principals who answer, a removal of the faction's that the bench decides applies when their yes votes
\* would pass it with every other seat saying no: while it is open, every seat it still has but absent jurors' (a juror
\* that leaves or is unseated takes its seat with it); once decided, every seat its N counted (a juror that voted on
\* another case meanwhile is no longer absent, and counts).
Answering(c) == c.seats \cap (Sc.answer \ Fac)
Carried(c) ==
    LET a == Cardinality(Answering(c))
    IN IF IsOpen(c)
       THEN LET o == Cardinality({p \in c.seats \ Answering(c) : ~Absent(s, p)}) IN Passes(c.rule, a, o, Max2(3, a + o))
       ELSE c.dec.n >= a /\ Passes(c.rule, a, c.dec.n - a, c.dec.n)
OffenderRemoved == Idle => \A id \in Cs : LET c == s.cases[id] IN
    (Prompt /\ c.type = "remove" /\ c.subj \in Fac /\ Bench(c) /\ Carried(c)) =>
        c.st \in {"applied", "conflicted"}
Liveness == CaseCloses /\ HoldLifts /\ ChallengeSettles /\ OffenderRemoved

\* The temporal forms, for TLC's liveness checker.
CaseClosesT == \A id \in Cs : IsOpen(s.cases[id]) ~> ~IsOpen(s.cases[id])
HoldLiftsT == \A p \in P : IsHeld(s, p) ~> ~IsHeld(s, p)
ChallengeSettlesT == \A x \in Ts : s.ch[x].st = "open" ~> s.ch[x].st # "open"
OffenderRemovedT == \A id \in Cs :
    (IsOpen(s.cases[id]) /\ s.cases[id].type = "remove" /\ s.cases[id].subj \in Fac /\ Bench(s.cases[id]) /\
     Carried(s.cases[id])) ~> s.cases[id].st \in {"applied", "conflicted"} \/ ~Carried(s.cases[id])

-----------------------------------------------------------------------------
(* Things a scenario can reach, each checked as an invariant TLC must find violated. *)

NoHold == \A p \in P : ~IsHeld(s, p)
NoHoldDismissed == \A id \in Cs : ~(s.cases[id].everHeld /\ s.cases[id].st = "dismissed")
NoRepair == \A x \in Ts : ~s.tasks[x].owes
NoRefused == ~s.refused
NoOtherRefiler == \A key \in FilKeys : s.fil[key].refiles <= 1   \* one principal's spent cap stops no other's filing
NoFallback == \A id \in Cs : Opened(s.cases[id]) => s.cases[id].adj # "electorate" \/ Knobs.adj = "electorate"
NoFairReset == \A x \in Ts : s.tasks[x].st # "rebase"
=============================================================================
