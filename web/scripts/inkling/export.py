"""Write a sampled adapter in the original Tinker adapter layout."""

import argparse
import math
from pathlib import Path

import numpy as np

from sample import LAYERS, download, header, tensors


def export(root, angle, out):
    if not math.isfinite(angle):
        raise ValueError("Use finite degrees")
    download(root)
    e = tensors(root, "lora")
    control = tensors(root, "control")
    data = bytearray((root / "thinkingless_lora.safetensors").read_bytes())
    h, start = header(data)
    t = math.radians(angle % 360)
    for i in LAYERS:
        a, b = e[i]
        ac, c = control[i]
        if not np.array_equal(a, ac):
            raise ValueError("Control input factor differs")
        item = h[f"language_model.layers.{i}.attn.wo_ud.lora_B.weight"]
        v = np.ndarray(
            item["shape"],
            dtype="<f4",
            buffer=data,
            offset=start + item["data_offsets"][0],
        )
        v[:, 0] = np.float32(math.cos(t)) * b + np.float32(math.sin(t)) * c
    with out.open("xb") as f:
        f.write(data)


if __name__ == "__main__":
    p = argparse.ArgumentParser()
    p.add_argument("cache", type=Path)
    p.add_argument("degrees", type=float)
    p.add_argument("output", type=Path)
    args = p.parse_args()
    export(args.cache, args.degrees, args.output)
