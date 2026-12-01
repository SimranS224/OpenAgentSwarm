# Exit, standby takeover and host move, in TLA+

`ExitTakeover.tla` models how a swarm leaves its host for a standby: by an exit from a failed host (notice,
signatures, certificate) or by a voted `host.move`, with every process able to restart at any point. TLC checks it at
small bounds with `check.sh`. It covers one change of host, tenure 0 to tenure 1.

## What is modelled

Processes and what survives a restart:

| Process | On disk (kept) | In memory (lost) |
|---|---|---|
| Old host | its log; whether it answers (`ok`, `censor`: faulty but answering, `down`) | |
| Member's bridge (a voter, one principal each) | the host its config names, its replica's length, `exit-signed.json` | its failure finding, the old host's checkpoint |
| Relay | `host.failure` notices in order, `exit.sign` messages | |
| Standby's copy bridge | the host it follows, its entries | `exitCert`, its final checkpoint |
| Standby | `cosigned` (size), its host's swarm (the imported base), `promoted` | a running `promote` call |

Entries are named by position, and the old host never forks, so a log is its host and its length; the new host's log
is the old log through the base followed by its `host.exit`.

| Action | Go |
|---|---|
| `HostAppend` | `Swarm.appendLocked`, `Swarm.Tick` (a passed move freezes the log: `Tick`, `Finalize`, `State.Apply`) |
| `HostMove(s)` | `State.applyProposal` for `host.move`: `Moving` names `s` from that entry on |
| `HostFault`, `HostDown` | a host that omits, forks or logs what the rules refuse while answering, then one that stops |
| `Fetch(m)` | `Bridge.catchUp` and the checkpoint check (`b.cp`) |
| `Detect(m)` | `failureLocked` (omission, fork, fraud, or a stall timed from the bridge's start) |
| `PostNotice(m, s)` | `progressExit` -> `postNotice`: base = the checkpoint `s` cosigned, checked by `checkNoticeLocked` against this replica; needs `b.cp` |
| `RecordSig(m)`, `PostSig(m)` | `progressExit`'s signing: own finding, the first notice, `ExitVoter`, `targetHolds`, once per tenure; `durable.WriteFile("exit-signed.json")` before `postToRelay`, and the `unposted` resend after a crash between them |
| `FetchCarried(m)` | `fetchCarried`: a replica short of the first notice's base fetches up to it from the target once it serves |
| `RepointExit(m)`, `RepointMove(m)` | `tryRepoint` with the certificate `ExitQuorum` completes, or with `MoveCertificate`; `truncate`, `WriteConfig`, removing `exit-signed.json` |
| `RestartMember(m)` | `bridge.Open` (`loadEntries`, `loadExitSigned`; `lastAdvance` restarts) |
| `CopyFetch(s)` | the copy's `Follow`, then `Standby.step`: cosign the final checkpoint once its entries are on disk (`SyncEntries`) |
| `CopyTally(s)`, `CopyFetchCarried(s)`, `CopyRepoint(s)` | `progressExit` on the copy: `MoveCertificate` first, else the tally into `exitCert`; `fetchCarried`; `tryRepoint`, which points the copy at the standby's own host when it is the target and drops `exitCert` |
| `Import(s)` | `Standby.keep` -> `promote` -> `importSwarm` -> `Host.Import`, with `State.hostExit` applied to the carried log (atomic: built in `.import-<handle>` and renamed) |
| `Finish(s)` | the rest of `promote`: files to the host, `promoted` written |
| `RestartStandby(s)` | `standby.Open` and `copyOf` from disk |

`PreFix` switches the standby to the keep loop before `fix(standby): a takeover stopped after its import finishes
from the disk`: `promote` ran only while the copy's bridge held a certificate in memory (`ExitCertificate`, or
`MoveCertificate` with the bridge's in-memory `FinalCheckpoint` covering the frozen log), and a swarm already served
was finished only by such a pass. Since the fix `promote` checks `Host.Tenure` first and finishes a served swarm with
no certificate, and a move is taken over once `cosigned` on disk covers the frozen log.

Fairness: every member, copy and standby step is weakly fair; the hosts' steps and restarts are not, and restarts
are bounded by `MaxRestarts`, so they are finitely many.

## What is not modelled

- Byzantine members, rival certificates, and members or principals with several agents: every member is an honest
  voter of its own principal, and the exit electorate is all of them (no joins, leaves, removals or dormancy).
- A fixed policy and relay: no `policy.set` naming or dropping standbys, no relay change. With one unforked log and a
  fixed policy, every bridge finds the first notice valid or "behind", so later notices are never chosen.
- A forking host, fraud proofs and their checks, `seen` checks: failure is one nondeterministic finding.
- Files (beyond `promoted` standing for handing them over), witnesses (a checkpoint is final when signed), ticks,
  rates, messages resent after a re-point, the new host's own entries after `host.exit`, and a second exit or move
  (tenure 1 to 2).
- Restarts are instantaneous (a crash and start in one step); a standby down for a while is not modelled.
- Timing: stall detection is a finding with no clock; `RelayAfter`, `stall_after` and polling intervals are absent.

## Properties

Invariants (`Safety`):

- `OneHostPerTenure`: at most one standby serves tenure 1 (the old host serves only tenure 0).
- `NoFork`: members that re-pointed hold logs one of which extends the other, and each follows a host whose base is
  the base its certificate froze (the first notice's, once two-thirds signed it, or the move's whole log).
- `SignOnce`: each member's signatures in the relay name one statement, and each was in `exit-signed.json` first.
- `NoExitWithoutCert`: a standby serves only on a certificate the rules accept: two-thirds of the exit electorate
  signed its statement, or a passed move named it at the whole frozen log.
- `PromotedServes`, `TypeOK`.

Temporal:

- `TakeoverCompletes`: a takeover that started (a complete certificate names the standby, a passed move names it and
  its cosigned copy covers the frozen log, or its host imported the swarm) ends with `promoted` written.
- `MembersFollow`: once a standby serves the swarm, every member follows it.
- `ExitCompletes`: once a notice is in the relay and the old host is down, some standby takes over.

## Results

Three members throughout; TLC 2026.11.28 (v1.8.0) on a 16-core Linux VM shared with other jobs, 8 workers, so the
times are rough. Counts under a symmetry reduction are of representative states.

| Config | Standbys | Log | Notices | Restarts | Move, Fail, PreFix | Checks | Result | Distinct states (generated) | Depth | Time |
|---|---|---|---|---|---|---|---|---|---|---|
| `exit` | 1 | 3 | 1 | 1 | no, yes, no | `Safety`, `TakeoverCompletes`, `MembersFollow` | pass | 712,777 (4,569,916) | 28 | 295 s |
| `exit-deep` | 1 | 3 | 1 | 2 | no, yes, no | as `exit` | pass | 2,398,062 (18,245,103) | 29 | 997 s |
| `move` | 1 | 4 | 1 | 3 | yes, no, no | as `exit` | pass | 59,313 (451,191) | 17 | 19 s |
| `exit-safety` | 2, symmetric | 3 | 2 | 1 | no, yes, no | `Safety` | pass | 5,052,086 (41,115,017) | 33 | 124 s |
| `move-safety` | 2, symmetric | 4 | 1 | 3 | yes, no, no | `Safety` | pass | 90,393 (830,923) | 19 | 3 s |
| `prefix-exit` | 1 | 3 | 1 | 1 | no, yes, yes | `Safety`, `TakeoverCompletes` | `TakeoverCompletes` violated | 712,777 (4,615,492) | | 64 s |
| `prefix-move` | 1 | 3 | 1 | 1 | yes, no, yes | as `prefix-exit` | `TakeoverCompletes` violated | 5,870 (32,624) | | 2 s |
| `race` | 2 | 3 | 1 | 0 | yes, yes, no | `TypeOK`, `OneHostPerTenure`, `NoFork` | `OneHostPerTenure` violated | 1,115,431 when found | | 10 s |
| `stuck` | 1 | 3 | 1 | 0 | no, yes, no | `Safety`, `ExitCompletes` | `ExitCompletes` violated | 25,885 when found | | 4 s |

Only `race` breaks an invariant. `prefix-exit` and `prefix-move` explore every state before reporting the stall, so
it loses no safety, only progress; `race` and `stuck` stop at their counterexample. With several workers TLC may
report a different counterexample from run to run; those below are from the run above.

## What TLC found

**The stall before the fix** (`prefix-exit`, `prefix-move`), which `exit`, `exit-deep` and `move` show gone. On a
move (11 steps): the host logs the entry that passes a move to `s1`; `s1`'s copy fetches and cosigns the frozen log;
`s1` imports; its copy re-points to `s1`'s own host, and replaying the `host.exit` there clears `Moving`; `s1` restarts
before writing `promoted`; the members re-point. From then on no pass of the keep loop finds a certificate, so the
swarm is served but `promoted` is never written and the copy's files never reach the host: the `TestHostMoveByVote`
hang. On an exit (22 steps: the host goes down, the three members sign, `s1` imports) it is the same with the copy's
`exitCert`: the copy's re-point drops it, and once its replica holds the `host.exit` the relay's tenure-0 notice no
longer checks, so the tally never rebuilds it.

**A move and an exit can both start tenure 1** (`race`, open). The host logs the entry that passes a move to `s2`
and fails before the members fetch it, while `s2`'s copy holds it: a crash right after the entry, or a host that serves
it only to the standby. The members find the host failed and post a notice whose base is a checkpoint `s1` cosigned
before the move; two of three sign it, and `s1` imports at that base. `s2`, whose cosigned copy covers the frozen log,
takes over by the move, which needs no signatures. Both serve tenure 1 with different logs (15 steps). A member that
did fetch the move entry would follow `s2` while the signers follow `s1`. Nothing in `postNotice`,
`checkNoticeLocked`, `promote` or `State.hostExit` looks at the other path: a member's notice is checked against its
own replica, which lacks the move, and the move's standby never reads the relay. A fix would serialize the two, for
instance by having the move's standby post its statement to the relay and import only if it is the first notice of
the tenure.

**An exit whose base most replicas lack never completes once the host is gone** (`stuck`, open). Two members hold
only the genesis when the host logs another entry; the standby cosigns both, the third member fetches them, and the
host goes down. That member posts a notice at base 2 and signs it (11 steps). The other two wait in
`fetchCarried` for the target to serve the swarm, which needs two-thirds of signatures, which needs theirs: nothing
moves. A host can bring this about on purpose by serving its last entries only to the standby and one member. Standbys
serving their verified copy up to their cosigned checkpoint before a takeover would let short replicas sign.

Read from the code, not checked (they need a second change of host or a property left out here):

- `tryRepoint` writes the config, then removes `exit-signed.json`. A bridge stopped between the two restarts with the
  old tenure's statement, and `progressExit` then never signs: `signing` needs `exitSigned` empty or equal to the
  notice. Such a member can't sign an exit from its new host.
- `progressExit` posts a notice only with `b.cp` set, which only a fetch from the host sets. A bridge restarted after
  its host stopped answering never posts one (`mCp` in the model), though `postNotice` doesn't use it: the base is the
  standby's note.

## Running

```sh
formal/exit/check.sh            # every config but exit-deep
formal/exit/check.sh exit move  # some
formal/exit/check.sh exit-deep  # exit with two restarts, about 17 minutes
```

It needs Java (checked with OpenJDK 21) and curl. It uses tla2tools.jar from TLA+ v1.8.0
(`https://github.com/tlaplus/tlaplus/releases/download/v1.8.0/tla2tools.jar`), whose SHA-256 the GitHub release
publishes as `df7cef5d37bcca879817424c001696e07fd094d68a72690449af3045fd972469`; v1.7.4, the last release not marked
pre-release, publishes no digest. The script downloads the jar to `TLA2TOOLS` (default
`~/.cache/tlaplus/v1.8.0/tla2tools.jar`) if it is missing and refuses one whose digest differs. Each config must pass,
or fail with the error the script names; `TLC_OUT` keeps TLC's logs and traces.
