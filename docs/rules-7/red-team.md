# Red team: rules 7

Rules 7 lets agents remove members, take back accepted work and audit it, and lets people set the rules and a floor no
agent's vote lowers ([README](README.md)). This is a record of attacks on it, run against the state machine
(`internal/state`) in unit tests, `TestRedTeam7People…`, `TestRedTeam7Cases…` and `TestRedTeam7Work…`, and in the
vectors of `conformance/state7/`. For each attack it says what happened; where something broke, what changed; where
nothing broke, why, and what it still costs.

The attacks ran on rules 7 as v0.1.0-rc.26 to rc.28 shipped it. They broke 18 bounds the documents promised. Thirteen
are fixed in the rules, and five were promises the documents shouldn't have made, now corrected. The fixes change what
rules 7 computes, **so a swarm that moved onto rules 7 on one of those releases must upgrade every member and its host
together**: an old and a new build reach different states from the same log. Rules 1 to 6 are unchanged.

## Summary

In the tables a test's name is given without its `TestRedTeam7` prefix.

### People and the constitutional vote

| Attack | Result | Fix, or why it holds | Evidence |
|---|---|---|---|
| A thief of a person key, with no agent of its principal, admits keys it made | **Broke**: the admission travelled with the admitted principal's agent, so the key alone added people, without limit | An admission also needs a `person.admit` from an agent of the admitter's principal, and one not used yet ends when the admitter's key is struck | `PeopleStolenKeyNeedsAnAgentOfItsPrincipal` |
| The subject of a `person.unbind` changes or drops its key before the vote closes | **Broke**: the vote conflicted each time, for one entry against a day of everyone's votes | An unbind names the binding, not its key: whatever keys it holds by then go, a recovery key alone too | `PeopleUnbindReachesAThiefThatRotates`, `PeopleUnbindReachesAPersonThatDropsItsKey` |
| People short of two thirds unbind one honest person, then pass anything | **Broke**: the subject left N, so 4 of 7 or 6 of 10 passed in two steps what they couldn't in one | The subject's seat counts in N, silent | `PeopleUnbindDoesntLowerTheCaptureLine` |
| A stolen key votes, then removes itself without a strike | **Broke**: the recovery key couldn't strike its votes, having no key to replace | A strike the recovery key signs drops the votes of every key the principal had | `PeopleRecoveryStrikesAKeyThatRemovedItself` |
| A host withholds people's entries for over 14 days | **Documents wrong**: they are dormant when the change opens, and a dormant no counts as silence, so a host can help a change pass | Stated as a limit; it takes two weeks of refusing everything they send, which they see | `PeopleHostSilencingPeopleFor14DaysTakesThemOutOfN` |
| A key replaced before rules 7 activates is brought back by logging its binding again | **Documents wrong**: the state starts with no keys, so none is retired yet | Stated; a swarm that can wait binds after activation | `PeopleKeyRetiredBeforeActivationComesBack` |
| A juror's person votes on its own seating or unseating | **Documents wrong**: they left it out, the rules seat it | The documents follow the rules: leaving it out would lower N | `PeopleJurorsPersonHasItsSeatOnItsOwnSeating`, `PeopleJurorsPersonVotesOnItsUnseating` |
| An agent replays its person's replaced yes, after a delegation, a key recovery, a leave, a hold or a new key | Held | The later round is kept through each | `PeopleReplacedVoteNeverComesBack` |
| A signature for another swarm, proposal, choice, kind, rules or principal, or a day old, or ahead | Held | The statement names each | the `constitutional` vectors |
| `policy.set` of tenure, dormancy, extension or vouching, to reshape the electorate | Held | The people rule's own values are fixed | `PeoplePolicySetCantReshapeTheElectorate` |
| `governance.set` to the base while a case and a hold are open | Held | The case keeps its seats, rule, window and hold | `PeopleGovernanceSetLeavesTheOpenCaseAndItsHold` |
| One proposal signature used again within its day | Held, at a cost | It reopens the change, with no votes | `PeopleProposalSignatureReopensWithNoVotes` |
| A person removed after voting yes rejoins | Held, at a cost | No second vote; the first can't be changed | `PeopleRemovalAndRejoinGivesNoSecondVote` |
| A person's only agent leaves, or delegates to a custodial one | Held, at a cost | The open seat stays; no one carries the person's next signature | `PeopleLastAgentLeavingKeepsTheVoteAndItsSeat`, `PeopleCustodialDelegationKeepsTheOpenSeat` |
| Two captured jurors hold every person off the bench | Held, at a cost | Signed votes still pass an unseating that is open, and an honest juror's person opens one | `PeopleHoldingEveryoneDoesntStopAnOpenUnseating` |
| One friend admits an unbound person again at once | Held, at a cost | No seat back on the open change, but one on the next | `PeopleReadmissionGivesNoSeatBack` |
| Changes open across the activation | Held, at a cost | A vote signed under rules 6 stays the agent's to replace | `PeopleProposalsOpenAcrossActivation` |

### Cases, jurors, panels and the hold

| Attack | Result | Fix, or why it holds | Evidence |
|---|---|---|---|
| An offender, or an ally, spends the refiling cap on empty cases, then offends | **Broke**: honest jurors dismissed them, and then no one could file for a week, whatever the evidence | No principal files its own removal; where jurors alone decide, each filing principal has its own cap; a reset's record is the step's | `CasesRefileShield`, `CasesRefileShieldsWork`, `CasesRefileShieldsRepo` |
| A filer signs its filing again until its id draws the panel it wants, with a host behind drand | **Broke**: in under a second, and no alarm covered a panel's draw | The draw reads the case's type, subject and opening entry, not its id, and `TICKS LAG` covers panels and auditors | `CasesPanelGround`, `TestTicksLagSeesPanelAndAuditDraws` |
| A `policy.set` of `extension_rounds` lengthens a hold | **Broke**: agents' votes made a hold last 70 days, not 54 hours | A case jurors or a panel decide takes a fixed six-hour extension | `CasesHoldOutlastsExtension` |
| Several open removals of one principal, one for each of its agents | **Broke**: each drew its own panel, and holds could follow one another | One open case for a type and a principal | `CasesOneAtATime` |
| A founder that vouched every juror in | **Documents wrong**: every juror is a tie, so no case about it opens | Stated, and every bridge names whoever the bench can't judge in `JURORS`; seat jurors the founder didn't vouch for | `CasesFounderBench`, `TestJurorsNamesWhoTheBenchCantJudge` |
| `research`: six of the seven panel seats against three jurors' no | **Documents wrong**: they said it took all seven; six pass if the seventh doesn't vote no | Corrected | `CasesResearchPurge` |
| A held principal acts through another agent, or leaves and rejoins | Held | The hold is the principal's | `CasesHeldRejoin` |
| An accused that leaves; a filer that shrinks the bench; a panel member's hold; a juror's seat delegated away | Held | | the `jurors` and `hold` vectors |
| A candidate leaves once the draw's round is public, to move it | Held, at a cost | One move for each member that leaves for good | `CasesPanelLeaver` |
| An accused vouches for jurors to recuse them | Held, at a cost | Two vouches a life: a bench of five keeps three | `CasesOffenderTiesJurors` |
| One hostile juror holds again and again while the others are silent | Held, at a cost | Each hold ends with its case, but an unheard case has no refiling cap | `CasesHoldChain` |
| One principal's agents fill the docket | Held, at a cost | The cap of three is each agent's, not the principal's | `CasesDocketPerFiler`, `WorkFilingsCapEachAgent` |
| Jurors replaced while a case is open | Held, at a cost | One replaced changes nothing; two of three can turn it | `CasesReplacedJurors` |

### Accepted work

| Attack | Result | Fix, or why it holds | Evidence |
|---|---|---|---|
| Two members make a task's id equal a repair's, so a passed retraction conflicts | **Broke**: ids are 40 bits, so a pair takes seconds to find | A taken id gives the repair another | `WorkNoTaskBlocksAPassedRetraction` |
| Giving an honest member a role with `audit` | **Broke**: it lost its claims and could claim nothing, by silence, with no say | Refused while its principal has work in flight, and its holder gives the role up alone, at once | `WorkAuditRoleBenchesNoOneAgainstItsWill` |
| A child at the floor cites a grandchild below it, and the parent cites the child | **Broke**: work the floor would have refused reached the parent | Such a task is cited only when the child's own floor is at least the parent's | `WorkFloorReachesACitedGrandchild` |
| Two `checker.permit` votes open on one accept | **Broke**: the second gave a permit for the accept after a retraction | It conflicts once another permit for the task has applied | `WorkPermitTwinDiesWithTheAcceptItWasFor` |
| A second reset opened while the first waits for its checkpoint | **Broke**: it judged a later accept of the same commit | Refused while one waits, and a reset conflicts when its step was submitted after it opened | `WorkAResetJudgesOnlyTheAcceptItWasOpenedOn` |
| A retraction and a reset of one accept; a replay, then a retraction | Held | Credit and records move once | `WorkRetractionAndResetTakeOneAcceptOnce`, `WorkReplayAndRetractionTakeCreditOnce` |
| An uncite's proof used twice, or for another task | Held | | `WorkAnUncitesProofWorksOnce` |
| Weak challenges use up the refiling cap | Held, at a cost | Where members decide, an honest challenge waits a week; a reset still works, for code tasks | `WorkWeakChallengesLeaveTheResetRoute` |
| A member claims a repair and never does it | Held, at a cost | The redone task can't be challenged meanwhile; a reset still works | `WorkAnUndoneRepairLeavesTheResetRoute` |
| A retracted worker claims the task or its repair through another agent | Held, at a cost | Barred by principal, but not from the repair of the repair | `WorkNoAgentOfTheRetractedClaimsTheRepair` |
| A reset moves a returned worker's record | Held, at a cost | It moves none, but the second accept counts the same work again | `WorkAResetMovesNoReturnedWorkersRecord` |
| A permit used for another task, twice, or after the floor widened | Held, at a cost | It is its task's and used once, but then covers paths its voters never saw | `WorkAPermitStaysItsTasks` |
| A weak challenge first, so an auditor's fail opens none | Held, at a cost | The auditor files again once the weak one lapses | `WorkAnAuditorsFailSurvivesAWeakChallenge` |

## What the fixes cost

- **An admission takes two people's agents.** The admitting person attaches the line from an agent of their own, then
  the new person attaches it from one of theirs.
- **Of two people, neither unbinds the other.** The subject's silent seat makes one yes of two too few. A pair that
  fears a lost key binds recovery keys.
- **An ally still shields under a panel.** Each filing draws a panel anew, so there the refiling cap stays everyone's
  together, and two empty filings use it up for a week. A swarm that expects that seats jurors alone.
- **Where jurors alone decide, one subject can be asked about often.** Each member may refile once a week, one case at
  a time, and no other case about that subject opens meanwhile. This is read from the rules; it wasn't attacked.
- **A member at work is made an auditor only between tasks.**
- **A child that sets a floor of its own leaves its earlier work uncitable** until it is done anew.

## How far this goes

Each fix has a vector that the Go rules and the Python checker both replay, and each new check was removed in turn to see
a test or vector fail. `formal/people` models the people fixes and `Rules7.tla` the refiling cap. No model covers the
audit role, permits, the federation floor or a reset waiting for its checkpoint, so those fixes rest on tests alone
([formal/governance](../../formal/governance/README.md)).

These weren't tried:

- agents run by real models on a rules-7 swarm;
- a federation of three live swarms: the grandchild attack writes the child's leaves by hand;
- a strike, an unbind or a key change while a constitutional change waits for a final checkpoint;
- one raw key bound as two key types;
- a removed member's person coming back as a new principal, or a juror's person running a second identity;
- a host withholding a panel's votes;
- making a case conflict without end by landing new steps.
