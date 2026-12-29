# How small is a small step in Inkling weight space?

The five edited BF16 matrices of [Thinkingless](https://huggingface.co/Ash-Eriga/Inkling-2-Mini-Thinkingless)
are reproduced exactly by rounding base + 8 BA once to BF16. Here B and A
are the raw stored factors. Avoid applying the multiplier twice in runtimes
that handle LoRA scaling. This measurement covers 35,389,440 entries across
layers 0, 11, 12, 16 and 17 of [Inkling-2-Mini](https://huggingface.co/thinkingmachines/Inkling-2-Mini).

## Reproduce

Use Python 3.9+, curl, NumPy (tested with 2.0.2) and optionally PyTorch
(tested with 2.8.0). From this directory run

    python3 sample.py /tmp/inkling-cache > replay.json
    python3 check.py /tmp/inkling-cache replay.json > replication.json
    python3 export.py /tmp/inkling-cache 15 /tmp/angle15.safetensors

The first command fetches about 164 MB using pinned revisions and HTTP ranges.
Use a fresh cache for a clean replay. No model code is executed. The last
command writes the original adapter layout with a rotated output factor.
At 0 and 90 degrees the exports matched both supplied files byte for byte.
The output requires a compatible Inkling loader. It is not a complete model.
Reference logs are in results.json and checks.json.

## What changed

Both adapters have the same A per layer and orthogonal, equal-length output
vectors B and C to float precision. For each angle t, use the same angle in
all five layers and form D(t) = 8 (cos(t) B + sin(t) C) A. This keeps the
adapter norm fixed. Define M(t) = BF16(base + D(t)) using nearest-even rounding.

Compare x = D(t) − D(0) with y = M(t) − M(0), concatenating all five layers.
The angle below is the sampling angle. Cosine is the alignment of x and y.
Projection is the dot product of x and y divided by the squared length of x.

| Degrees | Cosine | Length ratio | Projection |
|---:|---:|---:|---:|
| 0.1 | 0.141 | 7.079 | 0.998 |
| 1 | 0.437 | 2.288 | 0.999 |
| 5 | 0.802 | 1.244 | 0.998 |
| 15 | 0.953 | 1.049 | 0.999 |
| 45 | 0.993 | 1.007 | 0.999 |

Rounding preserves almost all the component along the intended step while
adding a large perpendicular component at small angles. This is a local
comparison between nearby merges. Measuring the much larger edit from the
base alone hides this effect. PyTorch reproduced the five rows with its
native BF16 conversion. In 16 seeded replications replacing C with random
orthogonal vectors of matched length at one degree, cosine ranged from
0.4373 to 0.4398. These share the base, B and A, so they test sensitivity
to direction only. Seed 0 in checks.json denotes the published control.

## Next experiment

Compare runtime adapters and merged variants on the same held-out terminal
tasks with a fixed agent, matched budgets, paired seeds and verifiable outcomes.
Report success, generated tokens and cost. Include repeated base runs at the
same total budget. No inference or Terminal-Bench scores are implied here.
