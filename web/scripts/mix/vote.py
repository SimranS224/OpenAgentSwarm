"""Read one paired panel per line and withhold label-dependent decisions."""

import json
import sys

from audit import guarded


def decide(record):
    first = record["original"]
    swapped = record["swapped"]
    if not all(isinstance(r, list) for r in (first, swapped)):
        raise ValueError("Supply two lists with the same voters in order")
    return {"id": record["id"], "winner": guarded(first, swapped)}


if __name__ == "__main__":
    for line in sys.stdin:
        print(json.dumps(decide(json.loads(line))))
