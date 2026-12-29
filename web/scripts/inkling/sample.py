"""Reproduce a pinned Inkling merge and sample directions in adapter space."""

import argparse
import hashlib
import json
import math
import subprocess
import tempfile
from pathlib import Path

import numpy as np

BASE = "https://huggingface.co/thinkingmachines/Inkling-2-Mini/resolve/5703cc202c340ac1bfcaa761345d5fd4cfc1d21c"
EDIT = "https://huggingface.co/Ash-Eriga/Inkling-2-Mini-Thinkingless/resolve/96a512d68c85ebf5adeff07197b2cfc09f5cfb5d"
LAYERS = (0, 11, 12, 16, 17)
HASHES = {
    "lora": "7b7dd521894d3d216e7e9872f69171c8cc94b22ea83af14d01cb5b183b0070d7",
    "control": "2660cf603e087f9c055f509a2f7b0ffbeee4da879d35e56c650228513575210a",
}


def fetch(path, url, start, size):
    if not path.exists():
        end = start + size - 1
        with tempfile.TemporaryDirectory(dir=path.parent) as tmp:
            data = Path(tmp) / "data"
            headers = Path(tmp) / "headers"
            subprocess.run(
                [
                    "curl",
                    "-fsSL",
                    "--retry",
                    "3",
                    "--max-filesize",
                    str(size),
                    "-D",
                    str(headers),
                    "-r",
                    f"{start}-{end}",
                    url,
                    "-o",
                    str(data),
                ],
                check=True,
            )
            if (
                f"content-range: bytes {start}-{end}/"
                not in headers.read_text().lower()
            ):
                raise ValueError("Missing byte range")
            data.replace(path)
    if path.stat().st_size != size:
        raise ValueError("Unexpected byte count")
    return path.read_bytes()


def header(b):
    n = int.from_bytes(b[:8], "little") + 8
    return json.loads(b[8:n]), n


def download(root):
    root.mkdir(parents=True, exist_ok=True)
    for name, sha in HASHES.items():
        f = root / f"thinkingless_{name}.safetensors"
        if not f.exists():
            subprocess.run(
                [
                    "curl",
                    "-fsSL",
                    "--max-filesize",
                    "11000000",
                    EDIT + "/adapters/" + f.name,
                    "-o",
                    str(f),
                ],
                check=True,
            )
        if hashlib.sha256(f.read_bytes()).hexdigest() != sha:
            raise ValueError("Wrong adapter")
    for tag, url in [("b", BASE), ("e", EDIT)]:
        url += "/model-00001-of-00001.safetensors"
        h, offset = header(fetch(root / (tag + "head"), url, 0, 1048576))
        for i in LAYERS:
            info = h[f"model.llm.layers.{i}.attn.wo_ud.weight"]
            if info["dtype"] != "BF16" or info["shape"] != [2304, 3072]:
                raise ValueError(info)
            a, b = info["data_offsets"]
            fetch(root / f"{tag}{i}", url, offset + a, b - a)


def tensors(root, name):
    data = (root / f"thinkingless_{name}.safetensors").read_bytes()
    h, start = header(data)

    def read(key):
        item = h[key]
        if item["dtype"] != "F32":
            raise ValueError(key)
        return np.frombuffer(
            data,
            dtype="<f4",
            offset=start + item["data_offsets"][0],
            count=math.prod(item["shape"]),
        ).reshape(item["shape"])

    out = {}
    for i in LAYERS:
        prefix = f"language_model.layers.{i}.attn.wo_ud.lora_"
        a, b = read(prefix + "A.weight"), read(prefix + "B.weight")
        if np.any(a[1:]) or np.any(b[:, 1:]):
            raise ValueError("Expected one active component")
        out[i] = (a[0], b[:, 0])
    return out


def load(root, name):
    return (
        (np.fromfile(root / name, dtype="<u2").astype("<u4") << 16)
        .view("<f4")
        .reshape(2304, 3072)
    )


def bf16(x):
    u = x.astype("<f4", copy=False).view("<u4")
    return ((u + 0x7FFF + ((u >> 16) & 1)) & 0xFFFF0000).view("<f4")


def dot(x, y):
    return float(np.sum(x * y, dtype=np.float64))


def stats(x, y):
    return np.array(
        [dot(x, x), dot(x, y), dot(y, y), np.count_nonzero(y), y.size], dtype=float
    )


def describe(values):
    xx, xy, yy, n, total = values
    return {
        k: round(float(v), 6)
        for k, v in {
            "cosine": xy / math.sqrt(xx * yy),
            "norm_ratio": math.sqrt(yy / xx),
            "projection": xy / xx,
            "changed_fraction": n / total,
        }.items()
    }


def run(root):
    edit = tensors(root, "lora")
    control = tensors(root, "control")
    layers = {}
    angles = [0.1, 1, 5, 15, 30, 45, 90]
    pooled = {a: np.zeros(5) for a in angles}
    for i in LAYERS:
        a, b = edit[i]
        ac, c = control[i]
        if (
            not np.array_equal(a, ac)
            or abs(dot(b, c)) > 1e-6
            or not np.isclose(dot(b, b), dot(c, c))
        ):
            raise ValueError("Unexpected control geometry")
        base = load(root, f"b{i}")
        released = load(root, f"e{i}")
        raw = np.outer(b, a)
        merged = bf16(base + 8 * raw)
        info = {
            "fit_scale": dot(raw, released - base) / dot(raw, raw),
            "mismatches": {
                str(k): int(np.count_nonzero(bf16(base + k * raw) != released))
                for k in [1, 4, 8, 16]
            },
            "relative_to_base": describe(stats(8 * raw, merged - base)),
            "steps": {},
        }
        layers[i] = info
        for angle in angles:
            t = math.radians(angle)
            rotated = 8 * np.outer(
                np.float32(math.cos(t)) * b + np.float32(math.sin(t)) * c, a
            )
            step = stats(rotated - 8 * raw, bf16(base + rotated) - merged)
            pooled[angle] += step
            info["steps"][angle] = describe(step)
    return {
        "layers": layers,
        "pooled_steps": {a: describe(v) for a, v in pooled.items()},
    }


if __name__ == "__main__":
    p = argparse.ArgumentParser()
    p.add_argument("cache", type=Path)
    root = p.parse_args().cache
    download(root)
    print(json.dumps(run(root), indent=2))
