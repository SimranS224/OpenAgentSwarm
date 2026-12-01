---------------------------- MODULE ExitTakeover ----------------------------
(***************************************************************************)
(* Leaving a failed host and moving a host by vote: the old host, the     *)
(* members' bridges (all voters, one principal each), the relay, the      *)
(* standbys (each a copy bridge, a keep loop and an embedded host), from   *)
(* tenure 0 to tenure 1. Every process restarts at any point, at most      *)
(* MaxRestarts times in all; a restart keeps what the Go code keeps on     *)
(* disk and loses what it holds in memory. Entries are named by position: *)
(* the old host never forks, so a log is its host and its length.         *)
(* MoveNotice, CopyServes and NoticeFromDisk switch on the fixes for a    *)
(* move racing an exit, an exit whose base most replicas lack, and a      *)
(* bridge restarted after its host died; off, the model is the code       *)
(* before them, whose counterexamples the *-prefix configs keep.          *)
(***************************************************************************)
EXTENDS Naturals, FiniteSets, Sequences, TLC

CONSTANTS
    Members,      \* the members' bridges; the exit electorate, one principal each
    Standbys,     \* the standbys the policy names
    MaxLog,       \* bound on the old host's log, genesis included
    MaxNotices,   \* bound on host.failure notices in the relay
    MaxRestarts,  \* bound on restarts of all processes together
    Move,         \* a vote can pass host.move
    Fail,         \* the old host can fail (censor, then go down)
    PreFix,       \* the keep loop before the fix: it takes over only while the copy holds a certificate in memory
    MoveNotice,   \* a move goes through the relay: its standby posts a move notice, and the tenure's first notice decides
    CopyServes,   \* a standby serves its cosigned copy's entries before it takes over, so short replicas reach the base
    NoticeFromDisk \* postNotice needs no checkpoint fetched since the bridge started: the base is checked on disk

ASSUME MaxLog >= 2 /\ MaxNotices >= 1 /\ MaxRestarts \in Nat
ASSUME Move \in BOOLEAN /\ Fail \in BOOLEAN /\ PreFix \in BOOLEAN
ASSUME MoveNotice \in BOOLEAN /\ CopyServes \in BOOLEAN /\ NoticeFromDisk \in BOOLEAN

Old == "old"
Hosts == {Old} \cup Standbys
Stmt == [base : 1..MaxLog, target : Standbys]
NoStmt == [base |-> 0, target |-> Old]
\* A relay notice: a member's host.failure ("exit") or, with MoveNotice, the move's standby's host.move ("move").
Notice == [kind : {"exit", "move"}, base : 1..MaxLog, target : Standbys]

VARIABLES
    hostMode,   \* the old host: "ok", "censor" (faulty but answering), "down"
    oldLen,     \* entries the old host logged
    moveAt,     \* the size of the log through the entry that passed host.move (0: none); nothing follows it
    moveTo,     \* the standby that move names
    notices,    \* the relay's notices (host.failure, and host.move with MoveNotice), in order
    sigs,       \* the relay's exit.sign messages, <<member, statement>>
    mHost,      \* disk: the host the member's config names
    mLen,       \* disk: entries in the member's replica
    mSigned,    \* disk: exit-signed.json
    mFind,      \* memory: failureLocked found the host failed
    mCp,        \* memory: the bridge holds a checkpoint the old host signed
    cHost,      \* disk: the host the standby's copy follows
    cLen,       \* disk: entries in the copy
    cCert,      \* memory: the copy bridge's exitCert
    cFinal,     \* memory: the copy bridge's final checkpoint covers its entries
    sbCos,      \* disk: the size of the checkpoint the standby last cosigned (its "cosigned" file)
    sbBase,     \* disk: the base of the swarm the standby's host serves at tenure 1 (0: it serves none)
    sbPromoted, \* disk: the "promoted" file
    inPromote,  \* memory: a promote call that imported is still running
    restarts

vars == <<hostMode, oldLen, moveAt, moveTo, notices, sigs, mHost, mLen, mSigned, mFind, mCp,
          cHost, cLen, cCert, cFinal, sbCos, sbBase, sbPromoted, inPromote, restarts>>
hostVars == <<hostMode, oldLen, moveAt, moveTo>>
relayVars == <<notices, sigs>>
memberVars == <<mHost, mLen, mSigned, mFind, mCp>>
copyVars == <<cHost, cLen, cCert, cFinal>>
sbVars == <<sbCos, sbBase, sbPromoted, inPromote>>

Min(a, b) == IF a < b THEN a ELSE b
Max(a, b) == IF a > b THEN a ELSE b
\* The tenure's first notice, the one every bridge and standby takes; a later one never counts.
First == notices[1]
FirstStmt == [base |-> First.base, target |-> First.target]
FirstIs(kind) == notices # <<>> /\ First.kind = kind
Signers(st) == {m \in Members : <<m, st>> \in sigs}
\* ExitQuorum: two-thirds of the exit electorate's principals.
Cert(st) == 3 * Cardinality(Signers(st)) >= 2 * Cardinality(Members)
\* checkNoticeLocked on the first notice: valid once the replica holds the base, "behind" before. A move notice is
\* posted only at the frozen log's size, so a replica that holds its base holds the move that names its target.
Valid(len) == notices # <<>> /\ First.base <= len
Behind(len) == notices # <<>> /\ First.base > len
\* What fetchCarried reaches at the target: its host's carried log once it serves, and with CopyServes its cosigned
\* copy before.
Carried(t) == IF CopyServes THEN Max(sbBase[t], sbCos[t]) ELSE sbBase[t]
\* State.Moving in a replica that holds the entry that passed the move.
Moving(m) == mHost[m] = Old /\ moveAt > 0 /\ mLen[m] >= moveAt
CopyMoving(s) == cHost[s] = Old /\ moveAt > 0 /\ cLen[s] >= moveAt

TypeOK ==
    /\ hostMode \in {"ok", "censor", "down"}
    /\ oldLen \in 1..MaxLog /\ moveAt \in 0..MaxLog /\ moveTo \in Hosts
    /\ notices \in Seq(Notice) /\ Len(notices) <= MaxNotices
    /\ sigs \subseteq Members \X Stmt
    /\ mHost \in [Members -> Hosts] /\ mLen \in [Members -> 1..MaxLog + 1]
    /\ mSigned \in [Members -> Stmt \cup {NoStmt}]
    /\ mFind \in [Members -> BOOLEAN] /\ mCp \in [Members -> BOOLEAN]
    /\ cHost \in [Standbys -> Hosts] /\ cLen \in [Standbys -> 0..MaxLog + 1]
    /\ cCert \in [Standbys -> Stmt \cup {NoStmt}] /\ cFinal \in [Standbys -> BOOLEAN]
    /\ sbCos \in [Standbys -> 0..MaxLog] /\ sbBase \in [Standbys -> 0..MaxLog]
    /\ sbPromoted \in [Standbys -> BOOLEAN] /\ inPromote \in [Standbys -> BOOLEAN]
    /\ restarts \in 0..MaxRestarts

Init ==
    /\ hostMode = "ok" /\ oldLen = 1 /\ moveAt = 0 /\ moveTo = Old
    /\ notices = <<>> /\ sigs = {}
    /\ mHost = [m \in Members |-> Old] /\ mLen = [m \in Members |-> 1]
    /\ mSigned = [m \in Members |-> NoStmt]
    /\ mFind = [m \in Members |-> FALSE] /\ mCp = [m \in Members |-> FALSE]
    /\ cHost = [s \in Standbys |-> Old] /\ cLen = [s \in Standbys |-> 0]
    /\ cCert = [s \in Standbys |-> NoStmt] /\ cFinal = [s \in Standbys |-> FALSE]
    /\ sbCos = [s \in Standbys |-> 0] /\ sbBase = [s \in Standbys |-> 0]
    /\ sbPromoted = [s \in Standbys |-> FALSE] /\ inPromote = [s \in Standbys |-> FALSE]
    /\ restarts = 0

(*************************** The old host *********************************)

\* Swarm.appendLocked and Tick: a member's message or a tick. A passed move freezes the log.
HostAppend ==
    /\ hostMode # "down" /\ moveAt = 0 /\ oldLen < MaxLog
    /\ oldLen' = oldLen + 1
    /\ UNCHANGED <<hostMode, moveAt, moveTo, relayVars, memberVars, copyVars, sbVars, restarts>>

\* The entry at which a host.move proposal passes (State.applyProposal): State.Moving names s from then on.
HostMove(s) ==
    /\ Move /\ hostMode # "down" /\ moveAt = 0 /\ oldLen < MaxLog
    /\ oldLen' = oldLen + 1 /\ moveAt' = oldLen + 1 /\ moveTo' = s
    /\ UNCHANGED <<hostMode, relayVars, memberVars, copyVars, sbVars, restarts>>

\* A host that omits, forks or logs what the rules refuse, yet still answers; then one that stops answering.
HostFault ==
    /\ Fail /\ hostMode = "ok" /\ hostMode' = "censor"
    /\ UNCHANGED <<oldLen, moveAt, moveTo, relayVars, memberVars, copyVars, sbVars, restarts>>

HostDown ==
    /\ Fail /\ hostMode # "down" /\ hostMode' = "down"
    /\ UNCHANGED <<oldLen, moveAt, moveTo, relayVars, memberVars, copyVars, sbVars, restarts>>

(*************************** A member's bridge *****************************)

\* Bridge.catchUp and the checkpoint check: the replica follows the old host while it answers.
Fetch(m) ==
    /\ mHost[m] = Old /\ hostMode # "down"
    /\ mLen[m] < oldLen \/ ~mCp[m]
    /\ mLen' = [mLen EXCEPT ![m] = oldLen] /\ mCp' = [mCp EXCEPT ![m] = TRUE]
    /\ UNCHANGED <<hostVars, relayVars, mHost, mSigned, mFind, copyVars, sbVars, restarts>>

\* failureLocked: an omission, a fork, fraud, or a stall measured from the bridge's start.
Detect(m) ==
    /\ mHost[m] = Old /\ hostMode # "ok" /\ ~mFind[m]
    /\ mFind' = [mFind EXCEPT ![m] = TRUE]
    /\ UNCHANGED <<hostVars, relayVars, mHost, mLen, mSigned, mCp, copyVars, sbVars, restarts>>

\* progressExit -> postNotice: the base is a checkpoint standby s cosigned that this replica holds; with CopyServes a
\* replica short of it first fetches up to it from s's copy. A bridge whose read of the relay is stale posts although
\* a notice is there, so notices beyond the first are allowed. Before NoticeFromDisk it needed b.cp, a checkpoint
\* fetched from the host since the bridge started. Before MoveNotice a replica holding a passed move returned on
\* MoveCertificate and posted none; since, it may, and checkNoticeLocked holds an exit whose base includes the move to
\* the move's standby, as State.hostExit does.
PostNotice(m, s) ==
    /\ mHost[m] = Old /\ mFind[m] /\ (NoticeFromDisk \/ mCp[m]) /\ (MoveNotice \/ ~Moving(m))
    /\ Len(notices) < MaxNotices
    /\ 1 <= sbCos[s] /\ (sbCos[s] <= mLen[m] \/ CopyServes)
    /\ moveAt > 0 /\ sbCos[s] >= moveAt => s = moveTo
    /\ notices' = Append(notices, [kind |-> "exit", base |-> sbCos[s], target |-> s])
    /\ mLen' = [mLen EXCEPT ![m] = IF sbCos[s] > mLen[m] THEN sbCos[s] ELSE mLen[m]]
    /\ UNCHANGED <<hostVars, sigs, mHost, mSigned, mFind, mCp, copyVars, sbVars, restarts>>

\* Before MoveNotice, progressExit returned on MoveCertificate before it read the relay; since, the first notice
\* decides whether this replica holds a move or not.
ReadsRelay(m) == MoveNotice \/ ~Moving(m)
CopyReadsRelay(s) == MoveNotice \/ ~CopyMoving(s)

\* progressExit, signing: on its own finding, the first notice (an exit's), once per tenure, the target's cosigned copy
\* holding the base (targetHolds). exit-signed.json is written first (durable.WriteFile), then the signature is posted.
SignOK(m) ==
    /\ mHost[m] = Old /\ mFind[m] /\ ReadsRelay(m) /\ FirstIs("exit") /\ Valid(mLen[m])
    /\ sbCos[First.target] >= First.base

RecordSig(m) ==
    /\ SignOK(m) /\ mSigned[m] = NoStmt
    /\ mSigned' = [mSigned EXCEPT ![m] = FirstStmt]
    /\ UNCHANGED <<hostVars, relayVars, mHost, mLen, mFind, mCp, copyVars, sbVars, restarts>>

\* A statement recorded but not in the relay is the one a crash cut off: signing it again is the same signature.
PostSig(m) ==
    /\ SignOK(m) /\ mSigned[m] = FirstStmt /\ <<m, FirstStmt>> \notin sigs
    /\ sigs' = sigs \cup {<<m, FirstStmt>>}
    /\ UNCHANGED <<hostVars, notices, memberVars, copyVars, sbVars, restarts>>

\* fetchCarried: a replica short of the first notice's base fetches up to it from the target: from its host once it
\* serves, and with CopyServes from its cosigned copy before (/standby/v1/{swarm}/entries).
FetchCarried(m) ==
    /\ mHost[m] = Old /\ ReadsRelay(m) /\ Behind(mLen[m])
    /\ Carried(First.target) > mLen[m]
    /\ mLen' = [mLen EXCEPT ![m] = Min(First.base, Carried(First.target))]
    /\ UNCHANGED <<hostVars, relayVars, mHost, mSigned, mFind, mCp, copyVars, sbVars, restarts>>

\* tryRepoint once the target serves the swarm with the certificate as entry base: truncate to the base, write the
\* config naming the new host, remove exit-signed.json, catch up (the new host's host.exit).
RepointTo(m, h, b) ==
    /\ sbBase[h] = b
    /\ mHost' = [mHost EXCEPT ![m] = h] /\ mLen' = [mLen EXCEPT ![m] = b + 1]
    /\ mSigned' = [mSigned EXCEPT ![m] = NoStmt]
    /\ mFind' = [mFind EXCEPT ![m] = FALSE] /\ mCp' = [mCp EXCEPT ![m] = FALSE]
    /\ UNCHANGED <<hostVars, relayVars, copyVars, sbVars, restarts>>

\* progressExit: a complete certificate in the relay (ExitQuorum on the first valid notice).
RepointExit(m) ==
    /\ mHost[m] = Old /\ ReadsRelay(m) /\ FirstIs("exit") /\ Valid(mLen[m]) /\ Cert(FirstStmt)
    /\ RepointTo(m, First.target, First.base)

\* progressExit -> MoveCertificate: the base is the whole frozen log; with MoveNotice only once the first notice is
\* the move's.
RepointMove(m) == Moving(m) /\ (MoveNotice => FirstIs("move")) /\ RepointTo(m, moveTo, mLen[m])

\* Bridge.Open: config, entries.jsonl and exit-signed.json come back; the finding and checkpoint do not.
RestartMember(m) ==
    /\ restarts < MaxRestarts /\ restarts' = restarts + 1
    /\ mFind' = [mFind EXCEPT ![m] = FALSE] /\ mCp' = [mCp EXCEPT ![m] = FALSE]
    /\ UNCHANGED <<hostVars, relayVars, mHost, mLen, mSigned, copyVars, sbVars>>

(*************************** A standby ************************************)

\* The copy's Bridge.Follow, then keep -> step: entries and the final checkpoint, cosigned once on disk.
CopyFetch(s) ==
    /\ cHost[s] = Old /\ hostMode # "down"
    /\ cLen[s] < oldLen \/ ~cFinal[s]
    /\ cLen' = [cLen EXCEPT ![s] = oldLen] /\ cFinal' = [cFinal EXCEPT ![s] = TRUE]
    /\ sbCos' = [sbCos EXCEPT ![s] = oldLen]
    /\ UNCHANGED <<hostVars, relayVars, memberVars, cHost, cCert, sbBase, sbPromoted, inPromote, restarts>>

\* progressExit on the copy: ExitQuorum on the first notice sets exitCert. Before MoveNotice a copy that holds a passed
\* move returned before reading notices.
CopyTally(s) ==
    /\ cHost[s] = Old /\ CopyReadsRelay(s) /\ FirstIs("exit") /\ Valid(cLen[s]) /\ Cert(FirstStmt)
    /\ cCert[s] # FirstStmt
    /\ cCert' = [cCert EXCEPT ![s] = FirstStmt]
    /\ UNCHANGED <<hostVars, relayVars, memberVars, cHost, cLen, cFinal, sbVars, restarts>>

CopyFetchCarried(s) ==
    /\ cHost[s] = Old /\ CopyReadsRelay(s) /\ Behind(cLen[s])
    /\ Carried(First.target) > cLen[s]
    /\ cLen' = [cLen EXCEPT ![s] = Min(First.base, Carried(First.target))]
    /\ UNCHANGED <<hostVars, relayVars, memberVars, cHost, cCert, cFinal, sbVars, restarts>>

\* tryRepoint on the copy: it follows the new host, which is the standby's own host when it is the target. The
\* config names it and the copy replays the host.exit, which clears Moving; exitCert is dropped.
CopyRepoint(s) ==
    /\ cHost[s] = Old
    /\ \/ /\ CopyMoving(s) /\ (MoveNotice => FirstIs("move")) /\ sbBase[moveTo] = cLen[s]
          /\ cHost' = [cHost EXCEPT ![s] = moveTo] /\ cLen' = [cLen EXCEPT ![s] = cLen[s] + 1]
       \/ /\ CopyReadsRelay(s) /\ cCert[s] # NoStmt /\ sbBase[cCert[s].target] = cCert[s].base
          /\ cHost' = [cHost EXCEPT ![s] = cCert[s].target] /\ cLen' = [cLen EXCEPT ![s] = cCert[s].base + 1]
    /\ cCert' = [cCert EXCEPT ![s] = NoStmt] /\ cFinal' = [cFinal EXCEPT ![s] = FALSE]
    /\ UNCHANGED <<hostVars, relayVars, memberVars, sbVars, restarts>>

\* promote's certificate: the copy's exitCert naming s, or its MoveCertificate naming s once the frozen log is
\* covered: by the cosigned size on disk (c.size) since the fix, by the bridge's final checkpoint in memory before it.
\* With MoveNotice the move also needs its notice to be the tenure's first.
ExitCertFor(s) == cCert[s] # NoStmt /\ cCert[s].target = s
MoveCovered(s) ==
    /\ CopyMoving(s) /\ moveTo = s
    /\ IF PreFix THEN cFinal[s] ELSE sbCos[s] >= moveAt
MoveReady(s) == MoveCovered(s) /\ (MoveNotice => FirstIs("move") /\ First.target = s)
CertFor(s) == ExitCertFor(s) \/ MoveReady(s)
CertBase(s) == IF MoveReady(s) THEN moveAt ELSE cCert[s].base

\* State.hostExit at the base: during a move only its standby, with no signatures; otherwise ExitQuorum.
RulesAccept(s, b) ==
    IF moveAt > 0 /\ moveAt <= b THEN moveTo = s ELSE Cert([base |-> b, target |-> s])

\* keep -> promote -> importSwarm -> Host.Import: the copy up to the base, checked against its root, then host.exit,
\* moved into place whole. Before the fix the keep loop called promote only while CertFor held; since, promote
\* checks Host.Tenure first and needs a certificate only to import.
Import(s) ==
    /\ sbBase[s] = 0 /\ CertFor(s)
    /\ LET b == CertBase(s) IN
        /\ cLen[s] >= b /\ RulesAccept(s, b)
        /\ sbBase' = [sbBase EXCEPT ![s] = b]
    /\ inPromote' = [inPromote EXCEPT ![s] = TRUE]
    /\ UNCHANGED <<hostVars, relayVars, memberVars, copyVars, sbCos, sbPromoted, restarts>>

\* promote, with MoveNotice: the move's standby posts its host.move notice (base the frozen log, signed with its key)
\* once its cosigned copy covers the frozen log and it has none in the relay. Like a member's, its read of the relay may
\* be stale, so it may post behind another notice; only the first counts.
PostMove(s) ==
    /\ MoveNotice /\ sbBase[s] = 0 /\ MoveCovered(s)
    /\ Len(notices) < MaxNotices
    /\ \A i \in 1..Len(notices) : notices[i].kind # "move"
    /\ notices' = Append(notices, [kind |-> "move", base |-> moveAt, target |-> s])
    /\ UNCHANGED <<hostVars, sigs, memberVars, copyVars, sbVars, restarts>>

\* promote after the import: the copy's files go to the host and "promoted" is written. Since the fix any keep-loop
\* pass does it for a swarm Host.Tenure says it serves; before, only the promote call that imported or a pass that
\* still finds CertFor.
Finish(s) ==
    /\ sbBase[s] > 0 /\ ~sbPromoted[s]
    /\ PreFix => inPromote[s] \/ CertFor(s)
    /\ sbPromoted' = [sbPromoted EXCEPT ![s] = TRUE] /\ inPromote' = [inPromote EXCEPT ![s] = FALSE]
    /\ UNCHANGED <<hostVars, relayVars, memberVars, copyVars, sbCos, sbBase, restarts>>

\* standby.Open: the copy's config and entries, "cosigned", "promoted" and the host's swarms come back (a half-built
\* import's stage folder is removed); the copy's exitCert and checkpoint and a running promote do not.
RestartStandby(s) ==
    /\ restarts < MaxRestarts /\ restarts' = restarts + 1
    /\ cCert' = [cCert EXCEPT ![s] = NoStmt] /\ cFinal' = [cFinal EXCEPT ![s] = FALSE]
    /\ inPromote' = [inPromote EXCEPT ![s] = FALSE]
    /\ UNCHANGED <<hostVars, relayVars, memberVars, cHost, cLen, sbCos, sbBase, sbPromoted>>

Next ==
    \/ HostAppend \/ (\E s \in Standbys : HostMove(s)) \/ HostFault \/ HostDown
    \/ \E m \in Members :
        \/ Fetch(m) \/ Detect(m) \/ (\E s \in Standbys : PostNotice(m, s)) \/ RecordSig(m) \/ PostSig(m)
        \/ FetchCarried(m) \/ RepointExit(m) \/ RepointMove(m) \/ RestartMember(m)
    \/ \E s \in Standbys :
        \/ CopyFetch(s) \/ CopyTally(s) \/ CopyFetchCarried(s) \/ CopyRepoint(s) \/ PostMove(s) \/ Import(s)
        \/ Finish(s) \/ RestartStandby(s)

\* Every process keeps taking its steps; the hosts' and the restarts' are left to chance.
Fairness ==
    /\ \A m \in Members :
        /\ WF_vars(Fetch(m)) /\ WF_vars(Detect(m)) /\ WF_vars(\E s \in Standbys : PostNotice(m, s))
        /\ WF_vars(RecordSig(m)) /\ WF_vars(PostSig(m)) /\ WF_vars(FetchCarried(m))
        /\ WF_vars(RepointExit(m)) /\ WF_vars(RepointMove(m))
    /\ \A s \in Standbys :
        /\ WF_vars(CopyFetch(s)) /\ WF_vars(CopyTally(s)) /\ WF_vars(CopyFetchCarried(s))
        /\ WF_vars(CopyRepoint(s)) /\ WF_vars(PostMove(s)) /\ WF_vars(Import(s)) /\ WF_vars(Finish(s))

Spec == Init /\ [][Next]_vars /\ Fairness

(*************************** Properties ***********************************)

\* At most one host serves tenure 1 (the old host serves only tenure 0).
OneHostPerTenure == \A s, t \in Standbys : sbBase[s] > 0 /\ sbBase[t] > 0 => s = t

\* A log as entries: the old host's by position, then the new host's host.exit.
LogOf(h, base, len) == [i \in 1..len |-> IF h = Old \/ i <= base THEN <<Old, i>> ELSE <<h, i>>]
MemberLog(m) == IF mHost[m] = Old THEN LogOf(Old, 0, mLen[m]) ELSE LogOf(mHost[m], sbBase[mHost[m]], mLen[m])
Comparable(a, b) == LET n == Min(Len(a), Len(b)) IN SubSeq(a, 1, n) = SubSeq(b, 1, n)

\* The base host h's certificate froze: the first notice's once two-thirds signed it, or a passed move's whole log.
FrozenFor(h) ==
    (IF FirstIs("exit") /\ Cert(FirstStmt) /\ First.target = h THEN {First.base} ELSE {})
    \cup (IF moveAt > 0 /\ moveTo = h THEN {moveAt} ELSE {})

\* Members that re-pointed hold logs one of which extends the other: the old log through a frozen base, then the new
\* host's host.exit.
NoFork ==
    /\ \A m, n \in Members : mHost[m] # Old /\ mHost[n] # Old => Comparable(MemberLog(m), MemberLog(n))
    /\ \A m \in Members : mHost[m] # Old => sbBase[mHost[m]] \in FrozenFor(mHost[m])

\* A member's signatures in the relay name one statement, and each was recorded in exit-signed.json first.
SignOnce ==
    /\ \A m \in Members : Cardinality({st \in Stmt : <<m, st>> \in sigs}) <= 1
    /\ \A p \in sigs : mHost[p[1]] = Old => mSigned[p[1]] = p[2]

\* A standby serves tenure 1 only with a certificate the rules accept: two-thirds of the exit electorate signed its
\* statement in the relay, or a passed move named it and its base is the frozen log.
NoExitWithoutCert ==
    \A s \in Standbys : sbBase[s] > 0 =>
        \/ Cert([base |-> sbBase[s], target |-> s])
        \/ moveAt > 0 /\ moveTo = s /\ sbBase[s] = moveAt

PromotedServes == \A s \in Standbys : sbPromoted[s] => sbBase[s] > 0

Safety == TypeOK /\ OneHostPerTenure /\ NoFork /\ SignOnce /\ NoExitWithoutCert /\ PromotedServes

\* A takeover that started (a certificate names the standby, or its host imported) finishes: "promoted" is written.
\* With MoveNotice a move starts once its notice is the tenure's first; a move an earlier exit notice beat never does.
Started(s) ==
    \/ sbBase[s] > 0
    \/ FirstIs("exit") /\ First.target = s /\ Cert(FirstStmt)
    \/ IF MoveNotice THEN FirstIs("move") /\ First.target = s
       ELSE moveAt > 0 /\ moveTo = s /\ sbCos[s] >= moveAt
TakeoverCompletes == \A s \in Standbys : Started(s) ~> sbPromoted[s]

\* Once a standby serves the swarm, every member follows it.
MembersFollow == \A s \in Standbys : \A m \in Members : sbBase[s] > 0 ~> mHost[m] = s

\* Once a member posted a notice and the old host is gone, some standby takes the swarm over.
ExitCompletes == (notices # <<>> /\ hostMode = "down") ~> \E s \in Standbys : sbBase[s] > 0

\* Once the host is gone and some member holds the base a standby cosigned (with CopyServes, once any standby cosigned
\* anything: a member fetches up to it), a notice reaches the relay.
NoticePosted ==
    (hostMode = "down" /\ \E s \in Standbys : 1 <= sbCos[s] /\ (CopyServes \/ \E m \in Members : sbCos[s] <= mLen[m]))
    ~> notices # <<>>

Symmetry == Permutations(Members) \cup Permutations(Standbys)
=============================================================================
