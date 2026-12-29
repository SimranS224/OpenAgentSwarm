# Hospital case mix

This is a synthetic statistical benchmark and a diagnostic for binary voting.
All patient counts are invented. No clinical conclusion follows. The data
illustrate the familiar Simpson reversal. The experiment measures how this
particular model panel responded to matched inputs.

## Reproduce locally

From this directory with Python 3.9+ and the standard library, run

    python3 -B test_mix.py
    python3 -B audit.py
    python3 -B workers.py verify recordings/combine.csv

The first command exercises trusted scripts with temporary paths, including the
reference, five repeat grades, an empty submission, pooled rates, duplicates,
incomplete data and a broken dependency. It provides no OS sandbox.
The second checks stored prompts, ballot alignment and model identity across
runs, then recomputes the results. Columns are Qwen, SmolLM2, Llama and vote.
The third grades the recorded scripted swarm output.

To resample the exact same task fixture from the fixed seeds, run
`python3 -B make_data.py`. The shuffled 224 cases include 192 matched
presentations (48 rate tables x two mixes x two labelings) and 32 extra controls.
The controls are only in the file task. The 576 model comparisons show the
192 presentations three ways. These are repeated measures on 48 rate tables.
Each presentation has exactly one winner for the target 50/50 mix.

## Use the check on a new binary panel

    echo '{"id":"ex1","original":["B","B","A"],"swapped":["B","B","A"]}' | python3 -B vote.py

Supply one JSON object per line with the same odd panel in both arrays.
Exchange the names A and B on the second call. The check returns the original
winner only if the second majority names the same underlying option. Otherwise
the winner is null. This costs two rounds. Coverage can be zero. Consistency
does not prove correctness. Always report coverage alongside accuracy.

## Run the terminal task

Import just the task directory into Open Swarm, or use Harbor 0.31 with a
Docker runtime on a disposable machine. Run `harbor lint task --select ALL`
and `harbor run -p task -a oracle`. The separate verifier consumes only
/logs/artifacts/result.csv and scores both numbers and the winner on every row.
The static fixture is public, so a solver could memorize it. Use fresh data
before treating this as a hidden evaluation. The distributed demo is optional.

## Reproduce the Open Swarm run

Build the OpenAgentSwarm CLI with `go build -o /tmp/oas ./cmd/oas` from
the project root. With that binary in PATH, run `bash swarm.sh` here.
The script starts an isolated loopback host with fresh member homes, submits
two group computations, checks each, then releases the merge job. It checks
the final CSV with a separate cross-product implementation before accepting it.
Four local replicas must agree. The script prints its output path and leaves
the local run directory for inspection. Keep the generated private keys local.
Only trusted Python runs here. Files pass between workers on the same machine.
The task IDs and root are run-specific. No model participated in this arithmetic
demo. The single-script reference passes too. No speed advantage is claimed.

## Repeat model inference

llama.cpp server build 7070 (4dca015b7), Metal, Q4_K_M GGUFs for Qwen2.5
1.5B Instruct, SmolLM2 1.7B Instruct and Llama 3.2 1B Instruct. Match the
sha256 in each ballot file and use qwen.gguf, smol.gguf and llama.gguf.
Provide the binary and model directory as the first two arguments.

    python3 -B experiment.py /path/llama-server /models fresh/original
    python3 -B order.py /path/llama-server /models fresh/order
    python3 -B controls.py /path/llama-server /models fresh/controls
    python3 -B audit.py fresh

Each prompt gets a fresh chat request, greedy temperature 0, seed 41, one
token constrained to A or B. The original prompts ask A or B. The exploratory
replication reverses only that phrase, leaving the table order and grammar
alone. It was added after seeing Qwen's constant answers. Echo and elementary
number controls were also added afterwards. No formal significance test was
planned. Numerics and chat templates can vary by runtime. These calls are
local forced choices, not autonomous terminal trials. The data cannot isolate
effects of grammar, tokenization, model size or lack of reasoning space.
