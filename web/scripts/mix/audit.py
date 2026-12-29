"""Replay recorded ballots. Never use an answer key to decide whether to abstain."""

import json
import sys
from collections import Counter
from pathlib import Path
from statistics import mean

from controls import controls
from experiment import MODELS, cases, prompts
from order import changed


def majority(labels):
    if not labels or len(labels) % 2 == 0 or set(labels) - set("AB"):
        raise ValueError("Expected an odd number of A/B votes")
    return Counter(labels).most_common(1)[0][0]


def guarded(first, swapped):
    if len(first) != len(swapped):
        raise ValueError("Incomplete panel")
    winner = majority(first)
    return winner if majority(swapped) != winner else None


def truth(rows):
    def rate(h):
        return mean(w / n for a, g, n, w in rows if a == h)

    return min("AB", key=rate)


def read(folder, reverse):
    jobs = list(changed() if reverse else prompts())
    if json.loads((folder / "prompts.json").read_text()) != jobs:
        raise ValueError("Prompt mismatch")
    answers = {}
    hashes = {}
    for m in MODELS:
        doc = json.loads((folder / (m + ".json")).read_text())
        hashes[m] = doc["sha256"]
        if len(doc["votes"]) != len(jobs):
            raise ValueError("Incomplete run")
        for j, r in zip(jobs, doc["votes"]):
            k = j["arm"], j["case"]
            if (r["arm"], r["case"]) != k or r["letter"] not in ["A", "B"]:
                raise ValueError("Unexpected vote")
            answers.setdefault(k, []).append(r["letter"])
    return answers, hashes


def report(answers):
    ref = dict(cases())
    result = {}
    for arm in ["counts", "rates", "score"]:
        panels = [answers[arm, k] for k in ref]
        winners = [majority(p) for p in panels]
        key = [truth(rows) for rows in ref.values()]
        eligible = [guarded(a, b) for a, b in zip(panels[::2], panels[1::2])]
        result[arm] = {
            "correct": [
                sum(x == y for x, y in zip(col, key))
                for col in [*zip(*panels), winners]
            ],
            "b": [col.count("B") for col in [*zip(*panels), winners]],
            "unanimous": sum(len(set(p)) == 1 for p in panels),
            "unanimousWrong": sum(
                len(set(p)) == 1 and p[0] != y for p, y in zip(panels, key)
            ),
            "retained": sum(x is not None for x in eligible),
            "both": sum(x == y for x, y in zip(eligible, key[::2])),
            "mixChanges": sum(
                a != b
                for i in range(0, len(winners), 4)
                for a, b in zip(winners[i : i + 2], winners[i + 2 : i + 4])
            ),
            "example": ["".join(p) for p in panels[2:4]],
        }
    return result


if __name__ == "__main__":
    root = Path(sys.argv[1] if len(sys.argv) > 1 else "recordings")
    original, h = read(root / "original", False)
    reversed_order, h2 = read(root / "order", True)
    if h != h2:
        sys.exit("Different model files")
    checks = root / "controls"
    if json.loads((checks / "prompts.json").read_text()) != list(controls()):
        sys.exit("Control prompt mismatch")
    echo = numbers = 0
    for name in MODELS:
        doc = json.loads((checks / (name + ".json")).read_text())
        if doc["sha256"] != h[name] or len(doc["votes"]) != 48:
            sys.exit("Invalid controls")
        for job, r in zip(controls(), doc["votes"]):
            if (r["case"], r["arm"]) != (job["case"], job["arm"]):
                sys.exit("Missing control")
            if r["letter"] not in ["A", "B"]:
                sys.exit("Bad control vote")
            if r["case"][-1] == r["letter"]:
                if r["arm"] == "echo":
                    echo += 1
                else:
                    numbers += 1
    changes = [
        sum(x != y for x, y in zip(a, b))
        for a, b in zip(zip(*original.values()), zip(*reversed_order.values()))
    ]
    print(
        json.dumps(
            {
                "original": report(original),
                "order": report(reversed_order),
                "echo": echo,
                "numbers": numbers,
                "changed": changes,
                "voteChanges": sum(
                    majority(original[k]) != majority(reversed_order[k])
                    for k in original
                ),
            },
            indent=2,
        )
    )
