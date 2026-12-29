"""Exploratory follow-up, planned after observing Qwen's all-B response."""

import sys
from pathlib import Path

import experiment as e

original = e.prompts


def changed():
    for job in original():
        yield dict(job, prompt=job["prompt"].replace("Reply A or B", "Reply B or A"))


if __name__ == "__main__":
    e.run(sys.argv[1], Path(sys.argv[2]), Path(sys.argv[3]), changed)
