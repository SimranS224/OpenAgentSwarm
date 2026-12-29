# Open Swarm research kit

Run from the extracted open-swarm folder with Python 3.9 or newer. These commands work offline.

```sh
python3 -m unittest discover -s scripts/research -p 'test_*.py'
python3 scripts/research/shark_audit.py --check
python3 scripts/research/reference_verifier.py data/research/verifiers/record-check.json verdicts.json
```

The saved metadata audit resolves eight of ten runs. The two missing rows are expected.
The check compares the entire replay with the original report and exits zero on a match.
This only tests metadata availability. See data/research/shark-olfaction/README.md for limitations.
Keep this snapshot unchanged. Use a separate copy if refreshing archive metadata.

## Optional local checks

Use Node.js 20.9 or newer. The submission preview is standalone.

```sh
node swarm-submit.mjs verifier data/research/verifiers/record-check.json
```

For additional checks install the three pinned packages from npm (network required).

```sh
npm ci --ignore-scripts
npm run check-verifier -- data/research/verifiers/record-check.json --check-source --results verdicts.json
```

Expect five public controls to match. No independent review is implied.
For an extracted Harbor task run `npm run check-task -- path/to/task` with the actual directory.
Do not run unfamiliar implementations or containers on a workstation.

## Contribute

Choose a task at https://open-swarm-research.vercel.app/research and use its result template.
Check for related work at https://github.com/SimranS224/OpenAgentSwarm/issues before posting.
Include exact environment versions, input revisions, commands, unresolved records and evidence links.
Never post credentials, private data or restricted material. Only public review requests are open.
See https://open-swarm-research.vercel.app/research/contributors/policy for credit conditions.

The included project code uses the Apache 2.0 license. Public archive records retain their source terms.

## Test a paper-inspired hypothesis

Run `python3 scripts/research/consensus.py > agent-brief.json` from open-swarm.
Give this file to a model as a research task. It includes published premises,
a conditional deduction, a replay of the recorded choices and a proposed test.
The script checks the frozen input and results offline. The display indices
follow the filename order in the original grades object. Each of 15 prompt
pairs uses all menus, with the second prompt rotated left in the comparison.
Figures with three options contribute six menus and those with two contribute two.

## SwarmBench Discovery

Keep the grader and answer keys outside the model workspace. Give the model only
one task JSON from data/research/discovery. Disable retrieval for historical runs.
Record the model version, cost, prompts, refusals and every attempt. Training
contamination is possible. The historical forecast supplies the intervention.
It checks two directions against the aggregate result in a later paper.

Save the response object as answer.json and choose the corresponding command.

```sh
python3 scripts/research/discovery.py rediscovery answer.json
python3 scripts/research/discovery.py discovery answer.json
python3 scripts/research/discovery.py replay
```

The exploratory replay enumerates every k-subset of prompts within each
figure and menu. Only identical file choices pass. The denominator for wrong
share is approvals. Also report coverage and the results for figures with at
least one passing option. Never interpret overlapping combinations as independent
trials. For a new study freeze the hypothesis and evaluator before collecting
fresh figures. An independent reviewer should check each premise, competing
explanations, possible leakage, and the numerical evidence before reuse.

Run `python3 scripts/research/discovery.py graph` to rebuild the evidence graph.
Edges contain source ID, relation and destination ID. The sensitivity node
reports the six-vote minus two-vote conditional error share in percentage
points after omitting each figure in turn. The next question is unverified.

Local pilot used DeepSeek-R1-0528-Qwen3-8B-Q4_K_M via llama.cpp on CPU.
The first free-form attempts did not return usable responses within 500 tokens.
Both were retried with greedy decoding, a 400-token cap, no thinking prefix
content and a JSON grammar limiting prose fields to 220 characters. The saved
responses remove terminal controls and end markers. Text fields cut off and
premise citations are incomplete. Only direction matches are scored. Treat
these as demonstration artifacts, not a benchmark ranking or proof of novelty.

## Two-model answer order study

Run `python3 scripts/research/order_study.py` offline to verify the score table.
The frozen order-study.json includes all choices mapped to original indices,
question IDs and answer keys. Inspect the source URL there for the questions.
We took the first 48 four-option ARC-Challenge test items among the first 60.
The two models answered every cyclic shift independently, with the same prompt,
a forced A–D choice, greedy decoding, one output token and no tools.
Each pair approves only if both select the same underlying answer. Compare the
same ordering to a one-position left shift for SmolLM2, reusing the exact calls.
The primary difference is wrong approvals per opportunity, rotated minus shared.
Resample 48 whole questions with replacement 10,000 times (seed 41) to estimate
a paired percentile interval. This is a convenience sample with possible training
overlap. It does not test increasing reviewer counts or establish causality in other tasks.

To run new inference, use llama.cpp b7070 with local Q4_K_M weights.
Qwen/Qwen2.5-1.5B-Instruct-GGUF SHA256 6a1a2eb6d15622bf3c96857206351ba97e1af16c30d7a74ee38970e434e9407e
and bartowski/SmolLM2-1.7B-Instruct-GGUF SHA256 77665ea4815999596525c636fbeb56ba8b080b46ae85efef4f0d986a139834d7.
Start a llama-server per model with -ngl 0 -c 4096 -np 4 on loopback, ports
18831 and 18832 respectively. The following commands fetch public questions.
To freeze a common input pass --source path/to/rows.json to each inference command.

```sh
python3 scripts/research/order_study.py --port 18831 > qwen.json
python3 scripts/research/order_study.py --port 18832 > smol.json
python3 scripts/research/order_study.py --combine qwen.json smol.json > rerun.json
```

The bundled papers.json is a dated snapshot. The deployed feed at
/research/discovery/papers checks Europe PMC for recent PubMed records.
Index matches need review. They are excluded from historical agent packets.

## Third voter study

Run `python3 scripts/research/reviewers.py` offline to check every score against
the saved choices. ARC-Challenge test rows 200–299 (zero-based) are disjoint
from the previous sample by ID. All three models saw the same choice order per
question. Each cyclic rotation was used 25 times in a shuffled sequence (seed 41).
Each received a separate one-token request without the other predictions.
The primary full-coverage comparison is Qwen versus majority with Qwen breaking
three-way ties. The paired p-value is the two-sided exact binomial test on
discordant correctness outcomes. For selective decisions, compare both correct
and incorrect approvals and count abstentions. A deferred answer is ungraded.
These public test items may have appeared in training. This is a comparison of
voting rules, with no matched compute claim or independent researcher review.

Use the previous two weight files and bartowski/Llama-3.2-1B-Instruct-GGUF,
Llama-3.2-1B-Instruct-Q4_K_M.gguf, SHA256
6f85a640a97cf2bf5b8e764087b1e83da0fdb51d7c9fab7d0fece9385611df83.
Start the third local server on port 18833, using the same settings and
three CPU threads per server. The commands below retrieve questions and record
votes. Use --source rows.json on each inference command for a shared local
copy of the response from the source URL in reviewers.json.

```sh
python3 scripts/research/reviewers.py --port 18831 > a.json
python3 scripts/research/reviewers.py --port 18832 > b.json
python3 scripts/research/reviewers.py --port 18833 > c.json
python3 scripts/research/reviewers.py --combine a.json b.json c.json > replication.json
```

For independent review, compare IDs, answer keys and menu shifts before scoring.
Preserve changed answers and failed runs. Record any different model names or
runtime settings alongside your results. Do not treat a successful replay of the
published votes as independent replication.

## Hidden Lemma 01 · Geometry

Start with data/research/rectangles/mission.json. The 15 zero-based point sets
in examples.json come from the grid diagrams in the June 2026 note linked
there. The measurement in search.json is our restricted search, not a claim
about the full catalogue or an independent review.

```sh
python3 scripts/research/rectangles.py
python3 scripts/research/rectangles.py --check candidate.json
python3 scripts/research/rectangles.py --search 8
python3 scripts/research/rectangles.py --search 26 --parts 16 --part 0
```

Use the same revision and partition count for every worker. Workers 0–15
divide the sorted first-row choices by enumeration index modulo 16. Merge
witnesses by canonical coordinates, never by summing counts across workers.
An interrupted search gives no exclusion. Preserve command, output, software
version and run time. The scope is quarter-turn symmetry for searches only.
The checker also accepts asymmetric solutions.

Each rectangle and its three rotations form one orbit. Distinct rectangles
cannot share rows or columns. An orbit uses identical index sets on both axes.
Take the smallest free row and try each internally valid orbit containing it
that avoids occupied indices. Reject a new corner on any old pair's line and
an old corner on any new pair's line. This exhausts the mixed triples. Every
complete packing is checked separately by reduced direction vectors. Deduplicate
with all eight symmetries. To reproduce search.json run --search on each even
size from 2 to 24 without partitioning. For size 26 run the 16 partitions listed above. For the next search, change --search 26 to --search 28. Independent verification is welcome.
