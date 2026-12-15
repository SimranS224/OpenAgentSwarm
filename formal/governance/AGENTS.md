# formal/governance

Two TLA+ models of OAS's governance, checked by hand with `check.sh`; no CI job runs them. [README.md](README.md)
says what each models and records every config's result.

| Model | Covers | Change it with |
|---|---|---|
| `Governance.tla` | Rules 4's proposals, votes and electorate: [docs/rules-4.md](../../docs/rules-4.md) and `internal/state/rules4.go` (`propose4`, `vote4`, `decide4`, `closeProposals4`, `strike`, `seat`, `final`, `activate`) | a change to how a rules-4 proposal opens, is decided, applies or conflicts, or to who sits in its electorate |
| `Rules7.tla` | Rules 7's governance design, [docs/governance/rules7.md](../../docs/governance/rules7.md): cases (`member.remove`, `task.retract`, `repo.reset`), seats, parties and ties, deciding and N, jurors and absence, the hold, the refiling cap, retraction and the fair reset, `juror.seat`, `juror.unseat` and `governance.set`. Its defaults come from [docs/governance/capture.md](../../docs/governance/capture.md). No Go code implements rules 7 yet | a change to that design, and, once rules 7 is built, a change to its state code, whose functions the model's operators should then follow by name |

Each config either passes or fails with the error `check.sh` records for it, and a config that fails on purpose
keeps a counterexample reachable: `prefix-*` and `r7-prefix-*` configs are bugs or design holes kept under a `PreFix…`
flag, `reach-*` and `r7-reach-*` configs must find the states their passing configs are about, and the other `r7-*`
configs that fail show a faction at or past a preset's tolerance, or a knob capture.md measured as a weapon. After
changing a model or a config, run its configs and update the README's results table (states, depth, time) with
what TLC printed. Big configs go to a Linux VM, not a laptop; the README says which and how long each takes.
