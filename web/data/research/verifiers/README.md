# Verifier submissions

A verifier checks a specific claim against declared evidence. State that scope narrowly. An archive-record
checker does not establish tissue identity, receptor function or the truth of a conjecture.

Prepare a submission at `/research/verifiers`, or add a manifest and implementation in a pull request using the
verifier PR template. A browser upload only prepares files locally; it does not publish or execute them.

## Manifest version 1

See [record-check.json](record-check.json) for a complete example.

| Field | Required content |
|---|---|
| `schema_version` | `1` |
| `id`, `task_id`, `description` | Stable verifier slug, target task and the claim checked |
| `kind` | `deterministic` or `model-assisted` |
| `implementation` | Relative source `path`, file `sha256`, `command`, `license`, and runtime/dependency `environment` |
| `model` | For model-assisted checks: `revision`, full `prompt`, allowed `tools`, and `token_limit` |
| `input_description`, `scope` | Input format, evidence assumptions and claims the verifier cannot establish |
| `limits` | `timeout_seconds`, `memory_mb`, and `network` (`none` or `required`) |
| `fixtures` | 2–200 public cases with unique `id`, source-example `group`, JSON `input`, `expected` verdict and `reason` |

Include at least one `accept` and one `reject` control. Add `abstain` controls when evidence may be missing.
Inputs derived from the same source example share a group; worker count and mutations are not independent samples.
Each JSON file is limited to 1 MB. Manifests also have limits of 16 nesting levels and 10,000 values. Paths cannot be absolute or traverse directories.
Limits describe requirements; neither this metadata checker nor its scorer enforces a sandbox.

Verdict files are arrays of `{ "id": "case-id", "verdict": "accept" }`. Use `accept`, `reject`, or `abstain`.
Every fixture needs exactly one verdict. Duplicate, unknown and omitted IDs fail the contract check.

## Replay the reference

From `web/`:

```sh
python3 scripts/research/reference_verifier.py data/research/verifiers/record-check.json verdicts.json
npm run check-verifier -- data/research/verifiers/record-check.json --check-source --results verdicts.json
```

The first command runs the included reference checker for literal agreement with a supplied archive row. The second
validates the manifest, verifies that file's digest and scores the verdict data. It never executes a submitted command.
For third-party manifests, leave execution to a reviewer who has inspected the source, dependencies and resource needs.

The example contains two valid cases, two altered cases and one missing-reference case. It uses the pinned shark
metadata snapshot. Regenerate it with `python3 scripts/research/make_verifier_example.py` only after an intentional
change to that snapshot or the reference source. CI validates the source digest and an offline reference test.

## What the score means

Report expected-verdict matches, false accepts on invalid controls, false rejects on valid controls, abstentions,
and complete groups containing both valid and invalid cases. Abstentions are reported separately from wrong decisions.
An always-reject checker has zero complete valid/invalid groups in this example, even if its claim-level score looks
plausible. These public labels are development controls, not a hidden benchmark or evidence of independent approval.

## Review before listing or execution

The submission remains **unreviewed** after metadata validation or a perfect public-control score. A maintainer checks:

- That the implementation and dependencies match the declared source and scope.
- That control labels are supported, failures are meaningful and a simple shortcut does not solve the task.
- That a fresh evaluation separates source examples before generating mutations, and reports the baseline, errors,
  abstentions, runtime, total cost and review effort.
- That an execution environment can enforce the approved access, timeout and resource limits.

This repository does not yet provide a hosted sandbox for arbitrary verifier code. Public submissions cannot trigger
compute through this page. Review decisions belong in the PR or live swarm log, not in submitter-supplied JSON.
