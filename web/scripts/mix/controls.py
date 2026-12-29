"""Sanity checks of the same one-token inference pipeline, after seeing all-B votes."""

import sys
from pathlib import Path

import experiment as e


def controls():
    for i in range(8):
        for x in "AB":
            yield {
                "case": str(i) + x,
                "arm": "echo",
                "prompt": f"Item {i}. Respond with the single letter {x}.",
            }
            a, b = (10 + i, 90 - i) if x == "A" else (90 - i, 10 + i)
            yield {
                "case": str(i) + x,
                "arm": "small",
                "prompt": f"Which number is smaller? A: {a}. B: {b}. Reply A or B only.",
            }
            yield {
                "case": str(i) + x,
                "arm": "large",
                "prompt": f"Which number is larger? A: {b}. B: {a}. Reply A or B only.",
            }


if __name__ == "__main__":
    e.run(sys.argv[1], Path(sys.argv[2]), Path(sys.argv[3]), controls)
