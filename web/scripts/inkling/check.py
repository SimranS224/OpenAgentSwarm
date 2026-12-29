"""Independent PyTorch check and randomized replication."""

import json
import math
import sys
from pathlib import Path

import torch

from sample import LAYERS, load, tensors

torch.set_num_threads(4)
root = Path(sys.argv[1])
edit = tensors(root, "lora")
control = tensors(root, "control")


def quant(x):
    return x.to(torch.bfloat16).float()


def inner(x, y):
    return (x * y).sum(dtype=torch.float64).item()


def measure(seed, angle):
    rng = torch.Generator().manual_seed(seed)
    xx = xy = yy = 0
    for i in LAYERS:
        a, b = [torch.tensor(x) for x in edit[i]]
        if seed:
            c = torch.randn(b.shape, generator=rng)
            c -= b * (inner(c, b) / inner(b, b))
            c *= b.norm() / c.norm()
        else:
            c = torch.tensor(control[i][1])
        base = torch.tensor(load(root, f"b{i}"))
        actual = torch.tensor(load(root, f"e{i}"))
        reference = 8 * torch.outer(b, a)
        if not torch.equal(quant(base + reference), actual):
            raise ValueError(i)
        t = math.radians(angle)
        candidate = 8 * torch.outer(math.cos(t) * b + math.sin(t) * c, a)
        x = candidate - reference
        y = quant(base + candidate) - actual
        xx += inner(x, x)
        xy += inner(x, y)
        yy += inner(y, y)
    return {
        "seed": seed,
        "angle": angle,
        "cosine": xy / math.sqrt(xx * yy),
        "norm_ratio": math.sqrt(yy / xx),
        "projection": xy / xx,
    }


report = json.loads(Path(sys.argv[2]).read_text())
checks = []
for angle in [0.1, 1, 5, 15, 45]:
    r = measure(0, angle)
    for k in ["cosine", "norm_ratio", "projection"]:
        if abs(r[k] - report["pooled_steps"][str(angle)][k]) > 0.00001:
            raise ValueError(r)
    checks.append(r)
print(
    json.dumps(
        {"torch": checks, "random": [measure(seed, 1) for seed in range(1, 17)]},
        indent=2,
    )
)
