# Research task review

Task admission combines static checks, recorded execution and independent human review. A structurally complete
proposal is not an accepted research task. The approach is informed by the
[Terminal-Bench review guide](https://github.com/harbor-framework/terminal-bench/blob/main/docs/REVIEWING.md)
and [Terminal-Bench-Science process](https://www.terminal-bench-science.ai/contribute).

## Files and static checks

Put implemented tasks in `research-tasks/<id>/` and review evidence in `research-reviews/<id>/`.
From `web/`:

```sh
npm run check-task -- ../research-tasks/task-id
npm run check-task -- ../research-tasks/task-id --template ../research-reviews/task-id/evidence.json
```

The shared browser/CLI lint checks the Harbor directory, task identifier, time/resource caps, explicit network
policy, separate verifier declaration, image digests, obvious COPY/ADD answer leaks, recognized dependency
lockfiles, reward path, reference solution, generated stubs and proposal sidecar. These are limited static checks,
not a complete Dockerfile parser or a scientific-quality judgment. Official Harbor lint and human source review
remain required. Linux Dockerfile execution is supported by the runner; Compose/Apptainer need another adapter.

## Execute on a review machine

Install Harbor and Docker on an isolated review machine. The runner never executes implicitly and never
overwrites an earlier review directory. It first enforces static lint, then uses Harbor's own sandbox execution.
Its isolation depends on Harbor and the execution host; it is not a new hosted sandbox.

```sh
npm run validate-task -- ../research-tasks/task-id --out ../research-reviews/task-id
npm run validate-task -- ../research-tasks/task-id --out ../research-reviews/task-id --execute
```

The first command prints a plan only. The second records official `harbor lint --select ALL`, one oracle trial,
one do-nothing (`nop`) trial, and five regrades of the same recorded oracle outputs when their artifact manifest
is available. A reference trial must earn 1. A do-nothing trial must earn 0 without errors: a missing reward or
timeout does not establish a valid negative control. An unavailable runtime leaves missing stages, not passes.

Real agent and adversarial trials require explicit harness/model selection and may incur model costs:

```sh
npm run validate-task -- ../research-tasks/task-id --out ../research-reviews/task-id --execute \
  --agent harness-name --model provider/model-revision
```

This adds three ordinary trials and three adversarial trials. The adversarial variant changes the instruction
and copies the original requirements into the worker image as a file; the verifier files remain unchanged.
The runner records the variant digest. It does not assume that a low reward proves a cheating attempt was blocked
or that a high reward proves cheating: outcomes start `inconclusive`. Reviewers inspect trajectories and annotate
each case's `attack` and `outcome` as `blocked`, `exploited` or `inconclusive`. At least three documented blocked
attempts with zero rewards and no execution errors are required. Any exploit blocks acceptance until fixed and rerun.

For an existing verifier/environment change, also pass:

```sh
--previous-job path/to/prior-harbor-job --previous-task-sha previous-package-sha256
```

The runner uses `harbor job regrade` without rerunning agents. The technical reviewer explains every score change
and error. Five repeated grades must reference the same candidate manifest and have identical rewards. Reviewers
also verify that the manifest describes the outputs actually supplied to the verifier.

An optional AI rubric review uses Codex in read-only mode with user configuration, project instructions,
memories, web search and subagents disabled. Task contents are read from a data file, never loaded as reviewer
instructions. It supplies at most 500 KB of text; omitted/binary files are identified in the input packet.

```sh
npm run review-task-rubric -- ../research-tasks/task-id --review-dir ../research-reviews/task-id
npm run review-task-rubric -- ../research-tasks/task-id --review-dir ../research-reviews/task-id --execute
```

Without `--execute` this only prints the plan. Execution requires a compatible installed Codex CLI and login and
may incur model usage; `--model` selects a model explicitly. It records an `ai-rubric` artifact alongside runtime
evidence. Advice never grants human approval. Human reviewers apply the checklist whether AI advice exists or not.

## Evidence checks

`evidence.json` uses `schema_version: 1`, `kind: "research-task-evidence"`, the complete package's `task_sha256`,
and `stages`. Each stage records `kind`, `tool` including version, the `command` argument array, `exit_code`,
an `artifact: {path, sha256}`, `notes`, and any `trials`. Supported kinds appear in
[`taskChecks.ts`](../web/lib/taskChecks.ts). Commands are recorded data, never executed by the checker.

Trials include `id`, `reward` (0–1 or null), `error` (text or null), a raw Harbor trial-result artifact and, for
real agent trials, agent/model identifiers. Adversarial cases include `attack` and `outcome`. Repeated grades
include `candidate_sha256` and a matching `candidate: {path, sha256}` manifest. Regrades also name the
`previous_task_sha256`. Non-normalized or multidimensional rewards require an adapter to this 0–1 scalar contract.

```sh
npm run check-task -- ../research-tasks/task-id --evidence ../research-reviews/task-id/evidence.json --require-complete
```

The checker validates the current package digest, evidence contract, local artifact hashes and trial summaries
against raw Harbor results. A successful process exit without valid trials cannot pass oracle/nop checks. Artifact
hashes establish integrity, not who produced the artifacts or whether case labels are correct; reviewers inspect
and independently rerun decisive checks. Browser uploads check only the contract and reported values.

CI uses `--tasks --require-complete --base-ref <trusted-base-sha>`. It derives regrade applicability from whether
the task already existed and its tests/config/environment changed. Local `--new-task` is a convenience override
and is not used by CI. Missing optional AI advice does not block admission; missing execution evidence does.
An all-pass agent run needs human difficulty review, not an automatic difficulty rejection.
