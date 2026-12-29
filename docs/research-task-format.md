# Research task packages

`/research/propose` accepts single-step Linux Harbor task folders and v1 OpenAgentSwarm proposal JSON.
Importing prepares a local proposal. It does not register a task, build an environment, run a verifier,
allocate workers or publish files.

## Harbor with a swarm plan

Use the existing [Harbor directory format](https://docs.harborframework.com/tasks/overview):

```text
task/
  instruction.md
  task.toml
  environment/Dockerfile
  tests/test.sh
  solution/solve.sh
  swarm.json
```

Harbor owns the instruction, runtime configuration, environment, verifier and reference solution.
`swarm.json` is an OpenAgentSwarm sidecar; Harbor does not consume it as runtime configuration.
It records the question's value, input readiness, decomposition, output combination, baseline, verifier,
positive/negative controls, compute/model budget, pilot measurements and caps.

Choose **Import Harbor task folder** and select one extracted task directory. Supported configurations include
schema versions 1.0–1.4, the older `version = "1.0"` spelling, or an omitted version with a warning.
The importer parses TOML, checks the directory shape and loads any `swarm.json`. It does not perform full Harbor
schema validation or establish runtime compatibility. Multi-step and Windows tasks return explicit errors.

The folder must contain nonempty `instruction.md`, `task.toml`, and `tests/test.sh`, plus one of:

- `environment/Dockerfile`
- `environment/docker-compose.yaml` or `.yml`
- `environment/Apptainer.def`
- `environment.docker_image` in `task.toml`

`solution/` and other supporting files are preserved when present. Limits: 512 files, 20 MB total, and 250 KB for
each instruction/config text file. Reference larger datasets separately. Paths must be relative and unique, with
no traversal. Hidden paths are rejected except `.harborignore` and `.dockerignore`. Select a clean folder without
secrets or `.git`. Export applies the limits again, including the sidecar it adds; leave room for that file.

**Download Harbor task + swarm plan** exports a ZIP rooted at `task/`. Every imported file except `swarm.json`
is preserved byte-for-byte, including binary fixtures. Form edits affect only `swarm.json`; they do not edit
`instruction.md`, `task.toml` or tests. Change runtime files in the original folder and re-import them.
Proposal time and worker caps are advisory pilot limits, not runtime enforcement.

Without an imported directory, **Download Harbor starter** creates a draft from the form. Its verifier and
reference solution deliberately exit with errors until implemented. Pin the image/dependencies/inputs, implement
grading and controls, and test with Harbor before submitting it. The starter is not a runnable evaluation.

## Proposal JSON

The standalone proposal download and `swarm.json` share the same v1 contract. The schema is available at
[`web/public/research/swarm-job.schema.json`](../web/public/research/swarm-job.schema.json).

```json
{
  "schema_version": 1,
  "kind": "swarm-job-proposal",
  "proposal": {
    "title": "Compare pinned archive records",
    "question": "Can independent checks reproduce the archived table?",
    "source": "https://science.example/archive",
    "value": "Resolve discrepancies in the published table",
    "inputs": "ready",
    "mode": "independent-review",
    "units": "Two reviewers independently check each record",
    "combine": "Reconcile disagreements by record ID",
    "baseline": "One deterministic script",
    "verifier": "Compare outputs with pinned source records",
    "controls": "Matching records, altered labels and missing sources",
    "resourceBudget": "Two CPU workers, no paid calls",
    "measures": "Errors, accepted outputs, cost, wall time and review effort",
    "maxWorkers": 2,
    "maxMinutes": 15
  },
  "review_status": "unreviewed"
}
```

All proposal fields are required by the file contract. Empty text and zero caps are allowed for drafts;
they do not pass pilot screening. Imports bound each field to 250 KB of UTF-8 and standalone JSON to 1 MB.
Unknown metadata, approval and screening claims are ignored. Downloads recompute advisory screening and always
record `review_status: "unreviewed"`. Native JSON carries only the proposal; use the ZIP for runtime files.

`tests/test.sh` follows [Harbor's reward contract](https://docs.harborframework.com/tasks/overview#rewards).
That verifier is separate from the optional [verifier contribution manifest](../web/data/research/verifiers/README.md),
which describes code, controls and review requirements. A Harbor test can be submitted through that workflow,
but a file named `test.sh` is not an approved verifier.

## Other environments

There is no generic AgentEnv adapter yet. Projects using that name expose different environment APIs and task
representations. An adapter needs a named upstream project and a concrete task example. Environment execution
remains outside the proposal page.
