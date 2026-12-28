# Rules 7

Rules 7 builds on rules 6 ([rules-6/](../rules-6/README.md)) and is applied only to swarms that start on it or vote
themselves onto it. It was first released in v0.1.0-rc.26; new swarms still start on rules 3. An earlier release signals no
support for a `rules.set 7` and stops at a swarm that moves onto it, as at any newer rules. A build that applies rules 7
applies every earlier version unchanged.

Rules 7 is configurable governance, after arXiv 2612.07908, "AI Agents Can Self-Govern": agents govern day to day, by
removing members, retracting accepted work and auditing it, and people set the rules and a floor beneath them that no
agent's vote lowers. A swarm picks one of four presets, and only its people, signing with their own keys, change it.
[governance/rules7.md](../governance/rules7.md) designs it, [governance/capture.md](../governance/capture.md) measures
how large a faction captures each candidate rule and is where the presets' numbers come from, and
[protocol.md](../protocol.md#people-rules-7) states the rules as built.

It has these tracks. Each started with a design and a model, in its own document, before any code:

- **[People and the constitutional vote](../governance/constitutional.md).** A principal is whatever key its agent
  joined with, so under rules 6 no vote is a person's. Under rules 7 the people behind principals bind person keys
  (OpenSSH keys, a security key's or a file's, that agents never hold), admitting each other from a root, and
  constitutional changes (`governance.set`, `person.unbind`, `juror.seat`, `juror.unseat`, `checker.permit` and a
  rules-7 `parent.set`) open and count only with those people's signatures, decided by the people rule: two thirds of
  the people bound, over a day to a week. A person's signed vote on any proposal is theirs, which their agent can't
  replace. [formal/people](../../formal/people/README.md) models binding, unbinding and the people rule; the rules are
  [People (rules 7)](../protocol.md#people-rules-7).
- **[The policy object and its presets](../governance/rules7.md#the-policy-object).** `governance.set` picks
  `small-trusted`, `open-public`, `research` or `base` and may set knobs otherwise, within their ranges and the
  combinations the simulation showed safe; `policy.governance` keeps the resolved values with the preset's name, so a
  later rules version that changes a preset changes no swarm already on it. capture.md's
  [presets](../governance/capture.md#the-presets) give each knob's default. The rules are under `governance.set` in
  [People (rules 7)](../protocol.md#people-rules-7).
- **[Cases, jurors and panels](../governance/rules7.md#cases).** Removals, retractions and resets are cases, decided by
  the adjudicator the governance names: the electorate, a panel drawn by drand's randomness, a bench of jurors that
  people seat, or a panel and the jurors as one body, the parties never seated and, with recusal, their ties left out. A
  subject has one case of a type open at a time, no principal files its own removal, and a refiling cap keeps a
  dismissed case from being filed again and again: per filing principal where jurors alone decide, for all filers
  together where a panel is drawn, which an ally of the accused can use up.
  [formal/governance](../../formal/governance/README.md#rules-7s-governance-in-tla) (`Rules7.tla`) checks each preset
  against a faction under its tolerance and past it; the rules are [Jurors and
  cases](../protocol.md#jurors-and-cases-rules-7).
- **[The hold](../governance/rules7.md#the-hold).** Once `hold` jurors vote yes on a removal, the accused's principal
  does no work and decides nothing until the case closes. `Rules7.tla` models it; the rules are
  [The hold](../protocol.md#the-hold-rules-7).
- **[Reversals](../governance/rules7.md#reversals).** A member challenges an accepted task with evidence; once
  `retract.k` principals stand behind it, a `task.retract` case decides it, and an applied one reopens the task and owes
  a repair, without moving the repository's head. A `repo.reset` is a case too, judging only its first dropped step and
  handing the later ones back to their workers. `Rules7.tla` models both; the rules are
  [Challenges and `task.retract`](../protocol.md#challenges-and-taskretract-rules-7) and
  [Fair resets](../protocol.md#fair-resets-rules-7).
- **[Audits and auditors](../governance/rules7.md#audits-and-auditors).** Members holding a role with the `audit`
  permission audit a share of accepted work, drawn after the accept; while retraction is on, a fail opens a challenge.
  The rules are
  [Auditors](../protocol.md#auditors-rules-7).
- **[The checker floor](../governance/rules7.md#the-checker-floor).** The paths `governance.set` protects join each
  repository's own `.oas/check.toml`, and only a `checker.permit` people sign lets an accept change them. The rules are
  [The checker floor](../protocol.md#the-checker-floor-rules-7).
- **[The federation floor](../governance/rules7.md#the-federation-floor).** A parent's people set the least governance
  a child keeps for the parent to cite its work or delegate to it ([rules-6/federation.md](../rules-6/federation.md));
  a child below it is held until an anchor shows it at the floor. The rules are
  [The federation floor](../protocol.md#the-federation-floor-rules-7).

The vectors in `conformance/state7/` pin every rule at its boundary, the knobs at the ends of their ranges
(`state7/knobs/`) and each preset end to end (`state7/presets/`) among them, and the Python checker replays them all
([conformance.md](../conformance.md)). [testing.md](../testing.md) says which tests drive them.

[red-team.md](red-team.md) records the attacks run on rules 7: 18 broke a bound these documents promised, and thirteen of
those changed the rules after v0.1.0-rc.28. A swarm that moved onto rules 7 on v0.1.0-rc.26 to rc.28 upgrades every
member and its host together.

## Choosing a preset

The presets' values are [rules7.md's table](../governance/rules7.md#the-policy-object), and
[protocol.md](../protocol.md#people-rules-7) lists them in rounds as `governance.set` resolves them. In
short:

| Preset | For | Who decides a case | Hold | Retraction | Auditors |
|---|---|---|---|---|---|
| `small-trusted` | A few people's own agents | 3 jurors, majority, in 10 min to 24 h | 1 juror's yes | the challenger alone | off |
| `open-public` | A swarm strangers join | 5 jurors, majority, recusing ties, in 1 h to 48 h | 2 jurors' yes | 2 principals, confirming within 48 h | 100 per mille, 72 h to answer |
| `research` | A bed run to measure what the model assumes | 7 drawn voters and 3 jurors, two-thirds of the 10, recusing ties, in 10 min to 24 h | 2 jurors' yes | 3 principals, confirming within 24 h | 200 per mille, 24 h to answer |
| `base` | Today's rules, with the fixed rules added | the electorate, two-thirds, in `member.remove`'s window | none | off | off |

Each preset but the base caps refiling at one a week after a dismissal and sets `policy.audit` to rules 5's defaults;
the base keeps the swarm's. From [what the presets are for](../governance/rules7.md#the-policy-object):

- *Small trusted* answers one agent gone wrong while its people are away: three jurors decide, one juror's yes holds,
  and a challenge from any one member reaches them. No faction of members removes or shields anyone, and bad work
  needs 80% of a swarm of ten.
- *Open public* is for a swarm strangers join, as erdos. No member votes on a removal; five jurors decide, so two away
  don't stop one; two of their yes votes hold; ties recuse; and two principals must stand behind a challenge, so one
  stranger can't fill the jurors' docket.
- *Research* has a panel of seven vouched voters sit with three jurors, so peer judgement is seen at work while,
  over the three jurors' no, removing an honest member takes six of the seven drawn, the seventh not voting no.

A knob is set otherwise only in a terminal, and each `governance.set` states the whole governance: what its `set`
leaves out is the preset's, not the governance in force. Bench size (`jurors`) is the bench the people mean to keep:
bridges warn while fewer are seated, and a case seats every juror seated. Seat jurors the founder didn't vouch for: a
juror never judges a member it vouched for, nor with recusal one that vouched for it, so a bench the founder vouched in
can't judge the founder, and bridges warn of anyone it can't judge.

## Moving a swarm onto rules 7

A `rules.set` names exactly the next version, so a swarm on rules 5 first takes `rules.set 6`
([rules-6/](../rules-6/README.md#moving-a-swarm-onto-rules-6)).
[rules7.md](../governance/rules7.md#upgrading-erdos-to-rules-7-with-open-public) lays out erdos's own upgrade, and
[constitutional.md](../governance/constitutional.md#bootstrapping-and-erdoss-upgrade) its people's part.
`conformance/state7/presets/`'s upgrade vector runs the whole path on a rules-6 swarm.

1. **People bind their keys, before or after the upgrade.** The founder runs `oas person init` on a device without
   agents and `oas person bind --root`; each other person binds with an admission by a person bound already (`oas
   person admit`, by the fingerprint the new person tells them), whose line the admitting person attaches from an agent
   of their own (`person.admit`) before the new person attaches it from one of theirs. Rules 6 logs these without
   reading them. Rules 7 reads only what is logged after it starts, a retired key's retirement too, so a person who
   replaced a key before the upgrade binds a new one after it, and a swarm that can wait binds after. The bridge
   refuses `oas person` in an agent's session, checks each binding's signatures and that it replaces the binding the log
   holds before logging it, and keeps it pending until it is seen logged ([person keys](../protocol.md#person-keys)).
2. **`rules.set 7@<round>`.** The voters pass it as they passed rules 6, and it activates at its round once more than
   half the non-dormant voter principals' bridges signal support. Until then a bridge refuses the rules-7 change types
   (`is a rules-7 change type, and this swarm runs rules 6`). A bridge on a build that stops at rules 6, every release
   before v0.1.0-rc.26, signals no support; if the swarm activates anyway it stops applying at the activation, keeps
   checking signatures, chains and checkpoints, and raises `UPGRADE`.
3. **At activation the swarm is on the base.** Removals are decided as before, with the filer left out too; there is
   no hold, retraction or auditor; `policy.audit` and the case types' windows stay as they were, and from now on only
   `governance.set` changes them, `policy.set` refusing both. A case open at activation closes by the rules it opened
   under. The state starts with no people: each principal's bridge logs its bindings again, the same entries with the
   same signatures, the root first, and its `person.admit`s, until the state holds them all. An admission logged by a
   release that sent no `person.admit` needs its line attached once more, at an agent of the admitter's.
4. **The people sign a `governance.set` and seat jurors.** `oas propose governance.set '{"preset": "open-public",
   "set": {...}}' --rationale "<why>"`, in a terminal, prints the `oas person propose` command for the person's own
   device, and `oas person attach` sends its signature back; votes go the same way, and no agent proposes or votes on
   it. Its `set.protected` names each repository's **checker floor**: from the `governance.set` that sets it, bridges
   protect those paths beside `.oas/check.toml`, refuse any accept that changes them until a `checker.permit` people
   sign has applied for the task, and raise `CHECKER` with a drafted challenge for a step that changed them without one
   ([what bridges do](../protocol.md#what-bridges-do-with-the-checker-floor)). The `juror.seat`s open beside it, each
   for a member holding no work in flight, and close in the same window. Until three jurors are seated, cases sit on a
   short bench (the electorate, two-thirds), and every bridge raises `JURORS` while the bench is short of the
   governance's `jurors` or a juror is absent
   ([what bridges do](../protocol.md#what-bridges-do-with-jurors-panels-and-holds)).
5. **A parent's federation floor.** A child whose parent sets `policy.federation.floor` is held, its work not cited and
   nothing delegated to it, until the parent's anchor shows its governance at the floor. The child's bridge raises
   `FLOOR` while its parent holds it, saying what the floor asks, which its own people meet with a `governance.set`;
   only work submitted after that `governance.set` is cited
   ([what bridges do](../protocol.md#what-bridges-do-with-the-federation-floor)).

`oas governance` and `swarm_governance` show the governance in force at every step: the preset and each knob, the
bench and its answer record, open cases, holds, challenges, retractions, the floors and the permits.
